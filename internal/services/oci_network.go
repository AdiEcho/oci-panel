package services

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/adiecho/oci-panel/internal/models"
	"github.com/oracle/oci-go-sdk/v65/core"
)

// ListVCNs 列出虚拟云网络
func (s *OCIService) ListVCNs(ctx context.Context, user *models.OciUser, compartmentId string) ([]models.VCNInfo, error) {
	client, err := s.GetVirtualNetworkClient(user)
	if err != nil {
		return nil, err
	}

	// 全量分页：消除只取首页导致的 VCN 截断。
	vcnItems, err := paginate(func(page *string) ([]core.Vcn, *string, error) {
		resp, err := client.ListVcns(ctx, core.ListVcnsRequest{
			CompartmentId: &compartmentId,
			Page:          page,
		})
		if err != nil {
			return nil, nil, err
		}
		return resp.Items, resp.OpcNextPage, nil
	})
	if err != nil {
		return nil, err
	}

	vcns := make([]models.VCNInfo, 0, len(vcnItems))
	for _, vcn := range vcnItems {
		// 正在终止的 VCN 已不可操作，不再展示，避免删除后仍以缓存形式残留。
		if vcn.LifecycleState == core.VcnLifecycleStateTerminating || vcn.LifecycleState == core.VcnLifecycleStateTerminated {
			continue
		}
		vcnInfo := models.VCNInfo{
			ID:            *vcn.Id,
			DisplayName:   *vcn.DisplayName,
			State:         string(vcn.LifecycleState),
			IPv6CIDRBlock: vcnIpv6Cidr(&vcn),
			Subnets:       []models.SubnetInfo{},
		}
		// 使用 CidrBlocks 替代已弃用的 CidrBlock
		if len(vcn.CidrBlocks) > 0 {
			vcnInfo.CIDRBlock = vcn.CidrBlocks[0]
		}
		if vcn.TimeCreated != nil {
			vcnInfo.CreateTime = vcn.TimeCreated.Format("2006-01-02 15:04:05")
		}

		// 获取子网列表（全量分页）
		vcnID := vcn.Id
		subnets, _ := paginate(func(page *string) ([]core.Subnet, *string, error) {
			resp, err := client.ListSubnets(ctx, core.ListSubnetsRequest{
				CompartmentId: &compartmentId,
				VcnId:         vcnID,
				Page:          page,
			})
			if err != nil {
				return nil, nil, err
			}
			return resp.Items, resp.OpcNextPage, nil
		})
		for _, subnet := range subnets {
			subnetInfo := models.SubnetInfo{
				ID:    *subnet.Id,
				State: string(subnet.LifecycleState),
			}
			if subnet.DisplayName != nil {
				subnetInfo.DisplayName = *subnet.DisplayName
			}
			// 使用 Ipv4CidrBlocks 替代已弃用的 CidrBlock
			if len(subnet.Ipv4CidrBlocks) > 0 {
				subnetInfo.CIDRBlock = subnet.Ipv4CidrBlocks[0]
			}
			if subnet.AvailabilityDomain != nil {
				subnetInfo.AvailabilityDomain = *subnet.AvailabilityDomain
			}
			if subnet.ProhibitPublicIpOnVnic != nil {
				subnetInfo.IsPublic = !*subnet.ProhibitPublicIpOnVnic
			}
			subnetInfo.IPv6CIDRBlock = subnetIpv6Prefix(&subnet)
			vcnInfo.Subnets = append(vcnInfo.Subnets, subnetInfo)
		}

		vcns = append(vcns, vcnInfo)
	}

	return vcns, nil
}

// CreateVcnParams 新建 VCN 参数（VCN + Internet 网关 + 默认路由 + 公有子网，与新建机器时的自动建网逻辑一致）。
type CreateVcnParams struct {
	DisplayName   string
	CidrBlock     string
	IsIpv6Enabled bool
}

// CreateVcnWithNetwork 创建 VCN 并配套 Internet 网关、默认路由与公有子网。
// 与新建机器时「无可用子网则自动建网」的路径共用同一套步骤（VCN → IGW → 0.0.0.0/0 路由 → 公有子网），
// 入口开放给 VCN 页面，允许自定义名称、CIDR 与 IPv6。
func (s *OCIService) CreateVcnWithNetwork(ctx context.Context, user *models.OciUser, params CreateVcnParams) (*models.VCNInfo, error) {
	vnClient, err := s.GetVirtualNetworkClient(user)
	if err != nil {
		return nil, fmt.Errorf("获取网络客户端失败: %w", err)
	}

	compartmentId := user.OciTenantID

	cidrBlock := params.CidrBlock
	if cidrBlock == "" {
		cidrBlock = "10.0.0.0/16"
	}
	cidrBlock, subnetCidr, err := planVcnSubnetCidrs(cidrBlock)
	if err != nil {
		return nil, err
	}

	displayName := params.DisplayName
	if displayName == "" {
		displayName = fmt.Sprintf("oci-panel-vcn-%d", time.Now().Unix())
	}

	// 1. 创建 VCN
	isIpv6Enabled := params.IsIpv6Enabled
	createVcnResp, err := vnClient.CreateVcn(ctx, core.CreateVcnRequest{
		CreateVcnDetails: core.CreateVcnDetails{
			CompartmentId: &compartmentId,
			DisplayName:   &displayName,
			CidrBlock:     &cidrBlock,
			IsIpv6Enabled: &isIpv6Enabled,
			FreeformTags:  map[string]string{managedVcnTagKey: managedVcnTagValue},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("创建VCN失败: %w", err)
	}
	vcnResp, ok := waitForState(ctx, 30, time.Second,
		func() (core.GetVcnResponse, error) {
			return vnClient.GetVcn(ctx, core.GetVcnRequest{VcnId: createVcnResp.Id})
		},
		func(r core.GetVcnResponse) bool { return r.LifecycleState == core.VcnLifecycleStateAvailable })
	if !ok {
		return nil, fmt.Errorf("等待VCN创建超时")
	}
	vcn := vcnResp.Vcn

	// 2. IPv6：新建 VCN 已带 /56，这里确认并预先划出子网 /64
	ipv6SubnetCidr := ""
	if isIpv6Enabled {
		vcnWithIpv6, err := s.EnsureVcnIpv6(ctx, vnClient, &vcn)
		if err != nil {
			return nil, err
		}
		vcn = *vcnWithIpv6
		ipv6SubnetCidr, err = FreeSubnetIpv6Cidr(vcn.Ipv6CidrBlocks, nil)
		if err != nil {
			return nil, err
		}
	}

	// 2. Internet 网关：新建 VCN 无网关，缺失即创建，已有则复用
	internetGatewayId, err := s.ensureInternetGateway(ctx, vnClient, compartmentId, &vcn)
	if err != nil {
		return nil, err
	}

	// 3. 默认路由表补 0.0.0.0/0（以及 IPv6 开启时的 ::/0）指向 Internet 网关
	if vcn.DefaultRouteTableId != nil {
		getRtResp, err := vnClient.GetRouteTable(ctx, core.GetRouteTableRequest{RtId: vcn.DefaultRouteTableId})
		if err != nil {
			return nil, fmt.Errorf("获取路由表失败: %w", err)
		}
		hasIpv4Route, hasIpv6Route := false, false
		for _, rule := range getRtResp.RouteRules {
			if rule.Destination == nil {
				continue
			}
			switch *rule.Destination {
			case "0.0.0.0/0":
				hasIpv4Route = true
			case "::/0":
				hasIpv6Route = true
			}
		}
		needsIpv6Route := isIpv6Enabled && !hasIpv6Route
		if !hasIpv4Route || needsIpv6Route {
			updatedRules := append([]core.RouteRule{}, getRtResp.RouteRules...)
			if !hasIpv4Route {
				destination := "0.0.0.0/0"
				updatedRules = append(updatedRules, core.RouteRule{
					Destination:     &destination,
					DestinationType: core.RouteRuleDestinationTypeCidrBlock,
					NetworkEntityId: internetGatewayId,
				})
			}
			if needsIpv6Route {
				destination := "::/0"
				updatedRules = append(updatedRules, core.RouteRule{
					Destination:     &destination,
					DestinationType: core.RouteRuleDestinationTypeCidrBlock,
					NetworkEntityId: internetGatewayId,
				})
			}
			_, err = vnClient.UpdateRouteTable(ctx, core.UpdateRouteTableRequest{
				RtId: vcn.DefaultRouteTableId,
				UpdateRouteTableDetails: core.UpdateRouteTableDetails{
					RouteRules: updatedRules,
				},
			})
			if err != nil {
				return nil, fmt.Errorf("更新路由表失败: %w", err)
			}
		}
	}

	// 4. 公有子网（允许公网 IP，IPv6 开启时同时携带 /64 前缀）
	subnetName := displayName + "-subnet"
	prohibitPublicIp := false
	subnetDetails := core.CreateSubnetDetails{
		CompartmentId:          &compartmentId,
		VcnId:                  vcn.Id,
		DisplayName:            &subnetName,
		CidrBlock:              &subnetCidr,
		RouteTableId:           vcn.DefaultRouteTableId,
		ProhibitPublicIpOnVnic: &prohibitPublicIp,
	}
	if ipv6SubnetCidr != "" {
		subnetDetails.Ipv6CidrBlock = &ipv6SubnetCidr
	}
	createSubnetResp, err := vnClient.CreateSubnet(ctx, core.CreateSubnetRequest{
		CreateSubnetDetails: subnetDetails,
	})
	if err != nil {
		return nil, fmt.Errorf("创建子网失败: %w", err)
	}
	subnetResp, ok := waitForState(ctx, 30, time.Second,
		func() (core.GetSubnetResponse, error) {
			return vnClient.GetSubnet(ctx, core.GetSubnetRequest{SubnetId: createSubnetResp.Id})
		},
		func(r core.GetSubnetResponse) bool { return r.LifecycleState == core.SubnetLifecycleStateAvailable })
	if !ok {
		return nil, fmt.Errorf("等待子网创建超时")
	}

	// 5. 默认安全列表：入站放行所有协议（含全部端口），IPv6 开启时同时放行 ::/0，保留已有规则
	if err := s.ensureOpenSecurityList(ctx, vnClient, &vcn, isIpv6Enabled); err != nil {
		return nil, err
	}

	info := &models.VCNInfo{
		ID:            *vcn.Id,
		DisplayName:   displayName,
		CIDRBlock:     cidrBlock,
		IPv6CIDRBlock: vcnIpv6Cidr(&vcn),
		State:         string(vcn.LifecycleState),
		Subnets: []models.SubnetInfo{
			{
				ID:            *subnetResp.Subnet.Id,
				DisplayName:   subnetName,
				CIDRBlock:     subnetCidr,
				IPv6CIDRBlock: ipv6SubnetCidr,
				State:         string(subnetResp.Subnet.LifecycleState),
				IsPublic:      true,
			},
		},
	}
	if vcn.TimeCreated != nil {
		info.CreateTime = vcn.TimeCreated.Format("2006-01-02 15:04:05")
	}
	if subnetResp.Subnet.AvailabilityDomain != nil {
		info.Subnets[0].AvailabilityDomain = *subnetResp.Subnet.AvailabilityDomain
	}

	return info, nil
}

// selectPrimaryPrivateIp 按 IsPrimary 选择主私有 IP，不能依赖 ListPrivateIps 的返回顺序。
// 没有 IsPrimary 标记时退回第一个带 OCID 的条目。
func selectPrimaryPrivateIp(items []core.PrivateIp) *core.PrivateIp {
	var fallback *core.PrivateIp
	for i := range items {
		item := &items[i]
		if item.Id == nil || *item.Id == "" {
			continue
		}
		if item.IsPrimary != nil && *item.IsPrimary {
			return item
		}
		if fallback == nil {
			fallback = item
		}
	}
	return fallback
}

// privateIPLister 是列出 VNIC 私有 IP 的最小接口，便于直接测试公网 IP 更换流程。
type privateIPLister interface {
	ListPrivateIps(ctx context.Context, request core.ListPrivateIpsRequest) (core.ListPrivateIpsResponse, error)
}

// subnetGetter 是读取子网的最小接口，供 compartment 解析使用。
type subnetGetter interface {
	GetSubnet(ctx context.Context, request core.GetSubnetRequest) (core.GetSubnetResponse, error)
}

// publicIPChangeClient 汇总更换公网 IP 所需的只读与写入接口。
type publicIPChangeClient interface {
	privateIPLister
	subnetGetter
	GetVnic(ctx context.Context, request core.GetVnicRequest) (core.GetVnicResponse, error)
	GetPrivateIp(ctx context.Context, request core.GetPrivateIpRequest) (core.GetPrivateIpResponse, error)
	GetPublicIpByIpAddress(ctx context.Context, request core.GetPublicIpByIpAddressRequest) (core.GetPublicIpByIpAddressResponse, error)
	DeletePublicIp(ctx context.Context, request core.DeletePublicIpRequest) (core.DeletePublicIpResponse, error)
	CreatePublicIp(ctx context.Context, request core.CreatePublicIpRequest) (core.CreatePublicIpResponse, error)
}

func getPrivateIpIdForVnic(ctx context.Context, client privateIPLister, vnicId string) (string, error) {
	privateIps, err := paginate(func(page *string) ([]core.PrivateIp, *string, error) {
		resp, err := client.ListPrivateIps(ctx, core.ListPrivateIpsRequest{
			VnicId: &vnicId,
			Page:   page,
		})
		if err != nil {
			return nil, nil, err
		}
		return resp.Items, resp.OpcNextPage, nil
	})
	if err != nil {
		return "", fmt.Errorf("failed to list private IPs: %w", err)
	}

	primary := selectPrimaryPrivateIp(privateIps)
	if primary == nil {
		return "", fmt.Errorf("no private IP found for VNIC: %s", vnicId)
	}
	return *primary.Id, nil
}

// GetPrivateIpIdForVnic 获取 VNIC 主私有 IP 的 OCID。
func (s *OCIService) GetPrivateIpIdForVnic(ctx context.Context, user *models.OciUser, vnicId string) (string, error) {
	vnClient, err := s.GetVirtualNetworkClient(user)
	if err != nil {
		return "", err
	}
	return getPrivateIpIdForVnic(ctx, vnClient, vnicId)
}

// resolvePrivateIpCompartment 返回私有 IP 所属 compartment：优先使用 PrivateIp.CompartmentId，
// 缺失时回退其子网的 compartment。禁止使用租户根 compartment 创建公网 IP。
func resolvePrivateIpCompartment(ctx context.Context, vnClient subnetGetter, privateIp *core.PrivateIp) (string, error) {
	if privateIp.CompartmentId != nil && *privateIp.CompartmentId != "" {
		return *privateIp.CompartmentId, nil
	}
	if privateIp.SubnetId != nil && *privateIp.SubnetId != "" {
		subnetResp, err := vnClient.GetSubnet(ctx, core.GetSubnetRequest{SubnetId: privateIp.SubnetId})
		if err != nil {
			return "", fmt.Errorf("failed to get subnet for private IP: %w", err)
		}
		if subnetResp.CompartmentId != nil && *subnetResp.CompartmentId != "" {
			return *subnetResp.CompartmentId, nil
		}
	}
	return "", fmt.Errorf("cannot resolve compartment for private IP")
}

// publicIPCreateRetryDelay 是旧临时 IP 释放后重建新 IP 前的退避时间。
// OCI 释放 ephemeral public IP 有可见性延迟，立即重试通常同一原因失败。
var publicIPCreateRetryDelay = 3 * time.Second

// ChangePublicIP 更改实例公网IP。
// 只更换临时（Ephemeral）公网 IP；预留（Reserved）地址是用户资产，直接拒绝且不删除。
func (s *OCIService) ChangePublicIP(ctx context.Context, user *models.OciUser, vnicId string) (string, error) {
	vnClient, err := s.GetVirtualNetworkClient(user)
	if err != nil {
		return "", err
	}
	return s.changePublicIPWithClient(ctx, vnClient, vnicId)
}

// changePublicIPWithClient 先完成所有只读解析（compartment/旧 IP 属主），再删除旧 IP。
// 任何解析失败都必须发生在删除之前，避免实例失去公网入口却无法补建。
func (s *OCIService) changePublicIPWithClient(ctx context.Context, vnClient publicIPChangeClient, vnicId string) (string, error) {
	// 获取当前VNIC信息
	vnicResp, err := vnClient.GetVnic(ctx, core.GetVnicRequest{VnicId: &vnicId})
	if err != nil {
		return "", fmt.Errorf("failed to get VNIC: %w", err)
	}

	// Step 1: 先解析主私有 IP（不能取列表第一项，也不能用 IP 地址字符串代替 OCID）。
	privateIpId, err := getPrivateIpIdForVnic(ctx, vnClient, vnicId)
	if err != nil {
		return "", fmt.Errorf("failed to get private IP ID: %w", err)
	}
	privateIpResp, err := vnClient.GetPrivateIp(ctx, core.GetPrivateIpRequest{PrivateIpId: &privateIpId})
	if err != nil {
		return "", fmt.Errorf("failed to get private IP: %w", err)
	}

	// Step 2: 确认现有公网 IP 属于可更换的临时地址，绝不删除用户预留地址。
	var oldPublicIPID *string
	oldPublicIPAddress := ""
	if vnicResp.PublicIp != nil && *vnicResp.PublicIp != "" {
		getPublicIpResp, err := vnClient.GetPublicIpByIpAddress(ctx, core.GetPublicIpByIpAddressRequest{
			GetPublicIpByIpAddressDetails: core.GetPublicIpByIpAddressDetails{
				IpAddress: vnicResp.PublicIp,
			},
		})
		if err != nil {
			return "", fmt.Errorf("failed to get public IP by address: %w", err)
		}
		if getPublicIpResp.Lifetime == core.PublicIpLifetimeReserved {
			return "", fmt.Errorf("当前公网 IP %s 为预留(Reserved)地址，不能自动更换；请先在 OCI 控制台释放该预留 IP", *vnicResp.PublicIp)
		}
		if getPublicIpResp.Id == nil {
			return "", fmt.Errorf("failed to get public IP OCID for %s", *vnicResp.PublicIp)
		}
		oldPublicIPID = getPublicIpResp.Id
		oldPublicIPAddress = *vnicResp.PublicIp
	}

	// Step 3: 公网 IP 的 compartment 必须来自私有 IP（缺失时回退子网）。
	// 这是纯读操作，必须放在删除旧 IP 之前；解析失败时旧 IP 保持不动。
	compartmentId, err := resolvePrivateIpCompartment(ctx, vnClient, &privateIpResp.PrivateIp)
	if err != nil {
		return "", fmt.Errorf("无法确定公网 IP 所属 compartment，旧公网 IP 未删除: %w", err)
	}

	// Step 4: 所有解析成功后才删除旧 IP。
	if oldPublicIPID != nil {
		if _, err := vnClient.DeletePublicIp(ctx, core.DeletePublicIpRequest{PublicIpId: oldPublicIPID}); err != nil {
			return "", fmt.Errorf("failed to delete public IP: %w", err)
		}
	}

	// Step 5: 创建新的临时公网 IP；旧 IP 已释放，失败时退避后重建一次。
	displayName := "publicIp"
	createPublicIP := func() (string, error) {
		createResp, err := vnClient.CreatePublicIp(ctx, core.CreatePublicIpRequest{
			CreatePublicIpDetails: core.CreatePublicIpDetails{
				CompartmentId: &compartmentId,
				Lifetime:      core.CreatePublicIpDetailsLifetimeEphemeral,
				DisplayName:   &displayName,
				PrivateIpId:   &privateIpId,
			},
		})
		if err != nil {
			return "", err
		}
		if createResp.IpAddress == nil || *createResp.IpAddress == "" {
			return "", fmt.Errorf("new public IP address is nil")
		}
		return *createResp.IpAddress, nil
	}

	newIP, createErr := createPublicIP()
	if createErr == nil {
		return newIP, nil
	}
	released := "旧公网IP已释放"
	if oldPublicIPAddress != "" {
		released = fmt.Sprintf("旧公网IP %s 已释放", oldPublicIPAddress)
	}
	log.Printf("ChangePublicIP: 创建新公网 IP 失败，%s 后重试一次: %v", publicIPCreateRetryDelay, createErr)
	timer := time.NewTimer(publicIPCreateRetryDelay)
	select {
	case <-ctx.Done():
		timer.Stop()
		return "", fmt.Errorf("%s，创建新公网IP失败且重试被取消，需人工在 OCI 控制台补建: %w", released, createErr)
	case <-timer.C:
	}
	newIP, retryErr := createPublicIP()
	if retryErr != nil {
		return "", fmt.Errorf("%s，但创建新公网IP失败（已退避重试1次），需人工在 OCI 控制台补建: %w", released, retryErr)
	}
	return newIP, nil
}

// resolveInstanceIpv6Strategy 决定「附加 IPv6」是否可以修改 VCN。
// 受管 VCN 允许自动补齐 IGW/路由/安全列表；外部 VCN 只用现成的 IPv6 配置，
// 必须同时已有 VCN IPv6 网段和子网 /64，否则返回明确错误，绝不为外部 VCN 新建/改写任何资源。
func resolveInstanceIpv6Strategy(vcn *core.Vcn, subnet *core.Subnet) (prepare bool, prefix string, err error) {
	if isManagedVcn(vcn) {
		return true, "", nil
	}
	vcnPrefix := vcnIpv6Cidr(vcn)
	subnetPrefix := subnetIpv6Prefix(subnet)
	if vcnPrefix == "" || subnetPrefix == "" {
		return false, "", fmt.Errorf("外部 VCN 未启用 IPv6，请先在 OCI 控制台为 VCN 与子网配置 IPv6 后再附加")
	}
	return false, subnetPrefix, nil
}

// CreateIpv6ByInstanceId 通过实例ID创建并附加IPv6地址
func (s *OCIService) CreateIpv6ByInstanceId(ctx context.Context, user *models.OciUser, instanceId string) (string, error) {
	computeClient, err := s.GetComputeClient(user)
	if err != nil {
		return "", err
	}

	vnClient, err := s.GetVirtualNetworkClient(user)
	if err != nil {
		return "", err
	}

	// 获取实例信息
	instance, err := s.GetInstance(ctx, user, instanceId)
	if err != nil {
		return "", fmt.Errorf("failed to get instance: %w", err)
	}

	// 获取VNIC附件
	listVnicReq := core.ListVnicAttachmentsRequest{
		CompartmentId: instance.CompartmentId,
		InstanceId:    instance.Id,
	}
	vnicResp, err := computeClient.ListVnicAttachments(ctx, listVnicReq)
	if err != nil {
		return "", fmt.Errorf("failed to list VNIC attachments: %w", err)
	}

	if len(vnicResp.Items) == 0 {
		return "", fmt.Errorf("no VNIC found for instance")
	}

	// 获取第一个VNIC
	vnicId := vnicResp.Items[0].VnicId
	if vnicId == nil {
		return "", fmt.Errorf("VNIC ID is nil")
	}

	// 获取VNIC详情
	vnicReq := core.GetVnicRequest{VnicId: vnicId}
	vnic, err := vnClient.GetVnic(ctx, vnicReq)
	if err != nil {
		return "", fmt.Errorf("failed to get VNIC: %w", err)
	}

	// 已有 IPv6 时直接返回，保证接口幂等
	ipv6ListReq := core.ListIpv6sRequest{VnicId: vnicId}
	ipv6ListResp, err := vnClient.ListIpv6s(ctx, ipv6ListReq)
	if err == nil && len(ipv6ListResp.Items) > 0 && ipv6ListResp.Items[0].IpAddress != nil {
		return *ipv6ListResp.Items[0].IpAddress, nil
	}

	// 获取子网信息
	subnetReq := core.GetSubnetRequest{SubnetId: vnic.SubnetId}
	subnetResp, err := vnClient.GetSubnet(ctx, subnetReq)
	if err != nil {
		return "", fmt.Errorf("failed to get subnet: %w", err)
	}

	// 获取VCN信息
	vcnReq := core.GetVcnRequest{VcnId: subnetResp.VcnId}
	vcnResp, err := vnClient.GetVcn(ctx, vcnReq)
	if err != nil {
		return "", fmt.Errorf("failed to get VCN: %w", err)
	}

	// 外部 VCN 只做只读检查，绝不补齐网关/路由/安全列表/子网前缀；
	// 受管 VCN 保持完整 PrepareInstanceIpv6。
	prepareVcn, prefix, err := resolveInstanceIpv6Strategy(&vcnResp.Vcn, &subnetResp.Subnet)
	if err != nil {
		return "", err
	}
	if prepareVcn {
		compartmentId := user.OciTenantID
		if instance.CompartmentId != nil && *instance.CompartmentId != "" {
			compartmentId = *instance.CompartmentId
		}
		prefix, err = s.PrepareInstanceIpv6(ctx, vnClient, compartmentId, &vcnResp.Vcn, &subnetResp.Subnet)
		if err != nil {
			return "", err
		}
	}

	createIpv6Req := core.CreateIpv6Request{
		CreateIpv6Details: core.CreateIpv6Details{
			VnicId: vnicId,
		},
	}
	// 只有子网存在多个前缀时才必须指定；单个前缀交给 OCI 自动分配。
	if freshSubnet, err := vnClient.GetSubnet(ctx, subnetReq); err == nil && len(freshSubnet.Ipv6CidrBlocks) > 1 && prefix != "" {
		createIpv6Req.CreateIpv6Details.Ipv6SubnetCidr = &prefix
	}
	createIpv6Resp, err := vnClient.CreateIpv6(ctx, createIpv6Req)
	if err != nil {
		return "", fmt.Errorf("failed to create IPv6: %w", err)
	}

	if createIpv6Resp.IpAddress == nil {
		return "", fmt.Errorf("IPv6 address is nil")
	}

	return *createIpv6Resp.IpAddress, nil
}

// GetVcnByInstanceId 根据实例ID获取VCN
func (s *OCIService) GetVcnByInstanceId(user *models.OciUser, instanceID string) (*core.Vcn, error) {
	ctx := context.Background()

	vnClient, err := s.GetVirtualNetworkClient(user)
	if err != nil {
		return nil, fmt.Errorf("failed to get virtual network client: %w", err)
	}

	vnic, err := s.GetVnicByInstanceId(user, instanceID)
	if err != nil {
		return nil, err
	}

	// 获取子网
	subnetResp, err := vnClient.GetSubnet(ctx, core.GetSubnetRequest{SubnetId: vnic.SubnetId})
	if err != nil {
		return nil, fmt.Errorf("failed to get subnet: %w", err)
	}

	// 获取VCN
	vcnResp, err := vnClient.GetVcn(ctx, core.GetVcnRequest{VcnId: subnetResp.VcnId})
	if err != nil {
		return nil, fmt.Errorf("failed to get VCN: %w", err)
	}

	return &vcnResp.Vcn, nil
}

// GetVnicByInstanceId 根据实例ID获取VNIC
func (s *OCIService) GetVnicByInstanceId(user *models.OciUser, instanceID string) (*core.Vnic, error) {
	ctx := context.Background()

	computeClient, err := s.GetComputeClient(user)
	if err != nil {
		return nil, fmt.Errorf("failed to get compute client: %w", err)
	}

	vnClient, err := s.GetVirtualNetworkClient(user)
	if err != nil {
		return nil, fmt.Errorf("failed to get virtual network client: %w", err)
	}

	// 获取实例
	instResp, err := computeClient.GetInstance(ctx, core.GetInstanceRequest{InstanceId: &instanceID})
	if err != nil {
		return nil, fmt.Errorf("failed to get instance: %w", err)
	}

	// 获取VNIC附件
	vnicAttachResp, err := computeClient.ListVnicAttachments(ctx, core.ListVnicAttachmentsRequest{
		CompartmentId: instResp.CompartmentId,
		InstanceId:    &instanceID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list VNIC attachments: %w", err)
	}

	if len(vnicAttachResp.Items) == 0 {
		return nil, fmt.Errorf("no VNIC attachment found")
	}

	// 获取VNIC
	vnicResp, err := vnClient.GetVnic(ctx, core.GetVnicRequest{VnicId: vnicAttachResp.Items[0].VnicId})
	if err != nil {
		return nil, fmt.Errorf("failed to get VNIC: %w", err)
	}

	return &vnicResp.Vnic, nil
}
