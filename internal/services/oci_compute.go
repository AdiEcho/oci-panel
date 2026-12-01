package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/adiecho/oci-panel/internal/models"
	"github.com/oracle/oci-go-sdk/v65/core"
	"github.com/oracle/oci-go-sdk/v65/identity"
)

func (s *OCIService) ListInstances(ctx context.Context, user *models.OciUser, compartmentId string) ([]core.Instance, error) {
	client, err := s.GetComputeClient(user)
	if err != nil {
		return nil, err
	}

	// 全量分页：此前只取首页、忽略 OpcNextPage，实例较多时结果被截断。
	items, err := paginate(func(page *string) ([]core.Instance, *string, error) {
		resp, err := client.ListInstances(ctx, core.ListInstancesRequest{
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

	// 正在终止/已终止的实例不再展示，避免删除成功后刷新仍看到旧实例。
	instances := make([]core.Instance, 0, len(items))
	for _, inst := range items {
		if inst.LifecycleState == core.InstanceLifecycleStateTerminating || inst.LifecycleState == core.InstanceLifecycleStateTerminated {
			continue
		}
		instances = append(instances, inst)
	}
	return instances, nil
}

func (s *OCIService) GetInstance(ctx context.Context, user *models.OciUser, instanceId string) (*core.Instance, error) {
	client, err := s.GetComputeClient(user)
	if err != nil {
		return nil, err
	}

	req := core.GetInstanceRequest{
		InstanceId: &instanceId,
	}

	resp, err := client.GetInstance(ctx, req)
	if err != nil {
		return nil, err
	}

	return &resp.Instance, nil
}

func (s *OCIService) InstanceAction(ctx context.Context, user *models.OciUser, instanceId string, action string) error {
	client, err := s.GetComputeClient(user)
	if err != nil {
		return err
	}

	req := core.InstanceActionRequest{
		InstanceId: &instanceId,
		Action:     core.InstanceActionActionEnum(action),
	}

	_, err = client.InstanceAction(ctx, req)
	return err
}

func (s *OCIService) TerminateInstance(ctx context.Context, user *models.OciUser, instanceId string) error {
	client, err := s.GetComputeClient(user)
	if err != nil {
		return err
	}

	req := core.TerminateInstanceRequest{
		InstanceId: &instanceId,
	}

	_, err = client.TerminateInstance(ctx, req)
	return err
}

func (s *OCIService) UpdateInstance(ctx context.Context, user *models.OciUser, instanceId string, displayName string) error {
	client, err := s.GetComputeClient(user)
	if err != nil {
		return err
	}

	req := core.UpdateInstanceRequest{
		InstanceId: &instanceId,
		UpdateInstanceDetails: core.UpdateInstanceDetails{
			DisplayName: &displayName,
		},
	}

	_, err = client.UpdateInstance(ctx, req)
	return err
}

type LaunchInstanceParams struct {
	CompartmentId      string
	AvailabilityDomain string
	DisplayName        string
	ImageId            string
	Shape              string
	SubnetId           string
	Ocpus              float32
	MemoryInGBs        float32
	SshPublicKey       string
	BootVolumeSizeGBs  int64
	BootVolumeVpuPerGB int64
	AssignIpv6Ip       bool
	Ipv6SubnetCidr     string
}

func (s *OCIService) LaunchInstance(ctx context.Context, user *models.OciUser, params LaunchInstanceParams) (*core.Instance, error) {
	client, err := s.GetComputeClient(user)
	if err != nil {
		return nil, err
	}

	sourceDetails := core.InstanceSourceViaImageDetails{
		ImageId: &params.ImageId,
	}
	if params.BootVolumeSizeGBs > 0 {
		sourceDetails.BootVolumeSizeInGBs = &params.BootVolumeSizeGBs
	}
	if params.BootVolumeVpuPerGB > 0 {
		sourceDetails.BootVolumeVpusPerGB = &params.BootVolumeVpuPerGB
	}

	req := core.LaunchInstanceRequest{
		LaunchInstanceDetails: core.LaunchInstanceDetails{
			CompartmentId:      &params.CompartmentId,
			AvailabilityDomain: &params.AvailabilityDomain,
			DisplayName:        &params.DisplayName,
			SourceDetails:      &sourceDetails,
			Shape:              &params.Shape,
			Metadata: map[string]string{
				"ssh_authorized_keys": params.SshPublicKey,
			},
		},
	}
	vnicDetails := &core.CreateVnicDetails{SubnetId: &params.SubnetId}
	if params.AssignIpv6Ip {
		assignIpv6 := true
		vnicDetails.AssignIpv6Ip = &assignIpv6
		if params.Ipv6SubnetCidr != "" {
			vnicDetails.Ipv6AddressIpv6SubnetCidrPairDetails = []core.Ipv6AddressIpv6SubnetCidrPairDetails{
				{Ipv6SubnetCidr: &params.Ipv6SubnetCidr},
			}
		}
	}
	req.LaunchInstanceDetails.CreateVnicDetails = vnicDetails
	// 固定规格不接受自定义 CPU/内存；仅在 Flex 规格下下发 ShapeConfig。
	if params.Ocpus > 0 && params.MemoryInGBs > 0 {
		req.LaunchInstanceDetails.ShapeConfig = &core.LaunchInstanceShapeConfigDetails{
			Ocpus:       &params.Ocpus,
			MemoryInGBs: &params.MemoryInGBs,
		}
	}

	resp, err := client.LaunchInstance(ctx, req)
	if err != nil {
		return nil, err
	}

	return &resp.Instance, nil
}

// 受管 VCN 的命名与标记：只有这类 VCN 才允许被自动补齐网关/路由/安全列表/子网。
const (
	managedVcnName     = "oci-panel-vcn"
	managedVcnTagKey   = "oci-panel-managed"
	managedVcnTagValue = "true"
)

// isManagedVcn 判断 VCN 是否由 oci-panel 创建/管理：名称前缀或 freeform tag 命中其一即可。
func isManagedVcn(vcn *core.Vcn) bool {
	if vcn == nil {
		return false
	}
	if vcn.DisplayName != nil && strings.HasPrefix(*vcn.DisplayName, managedVcnName) {
		return true
	}
	return vcn.FreeformTags[managedVcnTagKey] == managedVcnTagValue
}

type publicSubnetSelection struct {
	Vcn    *core.Vcn
	Subnet *core.Subnet
}

// findReusablePublicSubnet 分页遍历 compartment 内可用 VCN，返回首个允许公网 IP 的子网，
// 以及首个受管 VCN（用于无公有子网时是否需要新建 VCN）。列表失败必须返回错误，
// 否则可能误判为「无子网」而重复建网。
func (s *OCIService) findReusablePublicSubnet(ctx context.Context, vnClient core.VirtualNetworkClient, compartmentId string) (*publicSubnetSelection, *core.Vcn, error) {
	vcns, err := paginate(func(page *string) ([]core.Vcn, *string, error) {
		resp, err := vnClient.ListVcns(ctx, core.ListVcnsRequest{
			CompartmentId:  &compartmentId,
			LifecycleState: core.VcnLifecycleStateAvailable,
			Page:           page,
		})
		if err != nil {
			return nil, nil, err
		}
		return resp.Items, resp.OpcNextPage, nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("获取VCN列表失败: %w", err)
	}

	var managedVcn *core.Vcn
	for i := range vcns {
		vcn := &vcns[i]
		if vcn.Id == nil || vcn.LifecycleState != core.VcnLifecycleStateAvailable {
			continue
		}
		if managedVcn == nil && isManagedVcn(vcn) {
			managedVcn = vcn
		}
		subnets, err := paginate(func(page *string) ([]core.Subnet, *string, error) {
			resp, err := vnClient.ListSubnets(ctx, core.ListSubnetsRequest{
				CompartmentId:  &compartmentId,
				VcnId:          vcn.Id,
				LifecycleState: core.SubnetLifecycleStateAvailable,
				Page:           page,
			})
			if err != nil {
				return nil, nil, err
			}
			return resp.Items, resp.OpcNextPage, nil
		})
		if err != nil {
			return nil, nil, fmt.Errorf("获取VCN %s 的子网列表失败: %w", derefString(vcn.DisplayName), err)
		}
		for j := range subnets {
			subnet := &subnets[j]
			if subnet.Id == nil {
				continue
			}
			if subnet.ProhibitPublicIpOnVnic != nil && !*subnet.ProhibitPublicIpOnVnic {
				return &publicSubnetSelection{Vcn: vcn, Subnet: subnet}, managedVcn, nil
			}
		}
	}
	return nil, managedVcn, nil
}

// createManagedVcn 新建带受管标记的 VCN，后续自动建网只允许操作这类 VCN。
func (s *OCIService) createManagedVcn(ctx context.Context, vnClient core.VirtualNetworkClient, compartmentId string, enableIpv6 bool) (*core.Vcn, error) {
	cidrBlock := "10.0.0.0/16"
	vcnName := managedVcnName
	createVcnResp, err := vnClient.CreateVcn(ctx, core.CreateVcnRequest{
		CreateVcnDetails: core.CreateVcnDetails{
			CompartmentId: &compartmentId,
			DisplayName:   &vcnName,
			CidrBlock:     &cidrBlock,
			IsIpv6Enabled: &enableIpv6,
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
	return &vcnResp.Vcn, nil
}

// vcnIpv4Cidrs 返回 VCN 的 IPv4 网段列表；兼容仅填充已弃用 CidrBlock 字段的响应。
func vcnIpv4Cidrs(vcn *core.Vcn) []string {
	if vcn == nil {
		return nil
	}
	if len(vcn.CidrBlocks) > 0 {
		return vcn.CidrBlocks
	}
	if vcn.CidrBlock != nil && *vcn.CidrBlock != "" {
		return []string{*vcn.CidrBlock}
	}
	return nil
}

// shapeConfigReached 判断实例的 ShapeConfig 是否已到达目标 CPU/内存。
func shapeConfigReached(config *core.InstanceShapeConfig, ocpus, memoryInGBs float32) bool {
	if config == nil || config.Ocpus == nil || config.MemoryInGBs == nil {
		return false
	}
	return float32Near(*config.Ocpus, ocpus) && float32Near(*config.MemoryInGBs, memoryInGBs)
}

func float32Near(a, b float32) bool {
	return math.Abs(float64(a-b)) < 0.01
}

// instanceWaitFailure 把轮询超时与最后状态/最后错误一起返回，避免只暴露 context deadline exceeded。
func instanceWaitFailure(prefix string, state core.InstanceLifecycleStateEnum, lastErr error) error {
	details := make([]string, 0, 2)
	if state != "" {
		details = append(details, "最后状态: "+string(state))
	}
	if lastErr != nil {
		details = append(details, "最后错误: "+lastErr.Error())
	}
	if len(details) == 0 {
		details = append(details, "未获取到实例状态")
	}
	return fmt.Errorf("%s（%s）", prefix, strings.Join(details, "，"))
}

// CreateInstance creates an instance with auto VCN/subnet setup. Uses region-specific clients for thread safety.
func (s *OCIService) CreateInstance(ctx context.Context, user *models.OciUser, region, shape, architecture, operationSystem string, ocpus, memory float64, disk int, vpusPerGB int64, sshPublicKey string, imageIdParam string, enableIpv6 bool) error {
	compartmentId := user.OciTenantID

	identityClient, err := s.GetIdentityClientForRegion(user, region)
	if err != nil {
		return fmt.Errorf("获取身份客户端失败: %w", err)
	}

	adResp, err := identityClient.ListAvailabilityDomains(ctx, identity.ListAvailabilityDomainsRequest{
		CompartmentId: &compartmentId,
	})
	if err != nil {
		return fmt.Errorf("获取可用域失败: %w", err)
	}
	if len(adResp.Items) == 0 {
		return fmt.Errorf("没有可用的可用域")
	}
	availabilityDomain := *adResp.Items[0].Name

	vnClient, err := s.GetVirtualNetworkClientForRegion(user, region)
	if err != nil {
		return fmt.Errorf("获取网络客户端失败: %w", err)
	}

	selection, managedVcn, err := s.findReusablePublicSubnet(ctx, vnClient, compartmentId)
	if err != nil {
		return err
	}

	var subnetId string
	var selectedVcn *core.Vcn
	var selectedSubnet *core.Subnet
	ipv6SubnetCidr := ""
	assignIpv6 := enableIpv6
	if selection != nil {
		subnetId = *selection.Subnet.Id
		selectedVcn = selection.Vcn
		selectedSubnet = selection.Subnet
	}

	if subnetId == "" {
		// 没有公有子网时，只允许在受管 VCN 内自动建网；外部 VCN 绝不被修改。
		targetVcn := managedVcn
		if targetVcn == nil {
			targetVcn, err = s.createManagedVcn(ctx, vnClient, compartmentId, enableIpv6)
			if err != nil {
				return err
			}
		}

		// 已用网段必须全量收集；列表失败直接返回，避免分配出冲突的子网。
		existingSubnets, err := paginate(func(page *string) ([]core.Subnet, *string, error) {
			resp, err := vnClient.ListSubnets(ctx, core.ListSubnetsRequest{
				CompartmentId: &compartmentId,
				VcnId:         targetVcn.Id,
				Page:          page,
			})
			if err != nil {
				return nil, nil, err
			}
			return resp.Items, resp.OpcNextPage, nil
		})
		if err != nil {
			return fmt.Errorf("获取子网列表失败: %w", err)
		}
		usedIpv4 := make([]string, 0, len(existingSubnets))
		usedIpv6 := make([]string, 0, len(existingSubnets))
		for i := range existingSubnets {
			usedIpv4 = append(usedIpv4, existingSubnets[i].Ipv4CidrBlocks...)
			if prefix := subnetIpv6Prefix(&existingSubnets[i]); prefix != "" {
				usedIpv6 = append(usedIpv6, prefix)
			}
		}

		subnetCidr, err := FreeSubnetIpv4Cidr(vcnIpv4Cidrs(targetVcn), usedIpv4, defaultSubnetIpv4PrefixLen)
		if err != nil {
			return fmt.Errorf("为子网分配 IPv4 网段失败: %w", err)
		}
		if err := ensureDistinctSubnetCidr(vcnIpv4Cidrs(targetVcn), subnetCidr); err != nil {
			return err
		}

		if enableIpv6 {
			targetVcn, err = s.EnsureVcnIpv6(ctx, vnClient, targetVcn)
			if err != nil {
				return fmt.Errorf("配置VCN IPv6失败: %w", err)
			}
			ipv6SubnetCidr, err = FreeSubnetIpv6Cidr(targetVcn.Ipv6CidrBlocks, usedIpv6)
			if err != nil {
				return fmt.Errorf("分配子网IPv6前缀失败: %w", err)
			}
		}

		internetGatewayId, err := s.ensureInternetGateway(ctx, vnClient, compartmentId, targetVcn)
		if err != nil {
			return err
		}

		if targetVcn.DefaultRouteTableId != nil {
			getRtResp, err := vnClient.GetRouteTable(ctx, core.GetRouteTableRequest{RtId: targetVcn.DefaultRouteTableId})
			if err != nil {
				return fmt.Errorf("获取路由表失败: %w", err)
			}
			hasDefaultRoute := false
			for _, rule := range getRtResp.RouteRules {
				if rule.Destination != nil && *rule.Destination == "0.0.0.0/0" {
					hasDefaultRoute = true
					break
				}
			}
			if !hasDefaultRoute {
				destination := "0.0.0.0/0"
				newRule := core.RouteRule{
					Destination:     &destination,
					DestinationType: core.RouteRuleDestinationTypeCidrBlock,
					NetworkEntityId: internetGatewayId,
				}
				updatedRules := append(append([]core.RouteRule{}, getRtResp.RouteRules...), newRule)
				_, err = vnClient.UpdateRouteTable(ctx, core.UpdateRouteTableRequest{
					RtId: targetVcn.DefaultRouteTableId,
					UpdateRouteTableDetails: core.UpdateRouteTableDetails{
						RouteRules: updatedRules,
					},
				})
				if err != nil {
					return fmt.Errorf("更新路由表失败: %w", err)
				}
			}
		}
		if enableIpv6 {
			if err := s.ensureIpv6Route(ctx, vnClient, targetVcn, nil, internetGatewayId); err != nil {
				return err
			}
		}

		subnetName := "oci-panel-subnet"
		prohibitPublicIp := false
		subnetDetails := core.CreateSubnetDetails{
			CompartmentId:          &compartmentId,
			VcnId:                  targetVcn.Id,
			DisplayName:            &subnetName,
			CidrBlock:              &subnetCidr,
			RouteTableId:           targetVcn.DefaultRouteTableId,
			ProhibitPublicIpOnVnic: &prohibitPublicIp,
		}
		if ipv6SubnetCidr != "" {
			subnetDetails.Ipv6CidrBlock = &ipv6SubnetCidr
		}
		createSubnetResp, err := vnClient.CreateSubnet(ctx, core.CreateSubnetRequest{
			CreateSubnetDetails: subnetDetails,
		})
		if err != nil {
			return fmt.Errorf("创建子网失败: %w", err)
		}
		_, ok := waitForState(ctx, 30, time.Second,
			func() (core.GetSubnetResponse, error) {
				return vnClient.GetSubnet(ctx, core.GetSubnetRequest{SubnetId: createSubnetResp.Id})
			},
			func(r core.GetSubnetResponse) bool { return r.LifecycleState == core.SubnetLifecycleStateAvailable })
		if !ok {
			return fmt.Errorf("等待子网创建超时")
		}
		if err := s.ensureOpenSecurityList(ctx, vnClient, targetVcn, enableIpv6); err != nil {
			return err
		}
		subnetId = *createSubnetResp.Id
	} else if enableIpv6 && selectedVcn != nil && selectedSubnet != nil {
		if isManagedVcn(selectedVcn) {
			// 受管 VCN：保持自动补齐 IGW/路由/安全列表/子网前缀。
			ipv6SubnetCidr, err = s.PrepareInstanceIpv6(ctx, vnClient, compartmentId, selectedVcn, selectedSubnet)
			if err != nil {
				return fmt.Errorf("配置IPv6失败: %w", err)
			}
		} else if vcnIpv6Cidr(selectedVcn) != "" && subnetIpv6Prefix(selectedSubnet) != "" {
			// 外部 VCN 已有完整 IPv6 链路时直接复用，不修改其任何配置。
			ipv6SubnetCidr = subnetIpv6Prefix(selectedSubnet)
		} else {
			assignIpv6 = false
			log.Printf("Warning: 子网 %s 所属 VCN 非受管且未同时具备 VCN IPv6 网段与子网 IPv6 前缀，实例将以 IPv4 创建", derefString(selectedSubnet.DisplayName))
		}
	}

	// 复用子网时以子网的可用域为准，避免实例与子网不在同一 AD。
	if selectedSubnet != nil && selectedSubnet.AvailabilityDomain != nil && *selectedSubnet.AvailabilityDomain != "" {
		availabilityDomain = *selectedSubnet.AvailabilityDomain
	}

	resolvedShape := shape
	if resolvedShape == "" {
		resolvedShape = "VM.Standard.A1.Flex"
		if architecture == "AMD" {
			resolvedShape = "VM.Standard.E2.1.Micro"
		}
	}
	if architecture == "" {
		if strings.Contains(resolvedShape, ".A1.") || strings.Contains(resolvedShape, ".A2.") || strings.Contains(resolvedShape, ".A3.") {
			architecture = "ARM"
		} else {
			architecture = "AMD"
		}
	}
	if !strings.Contains(resolvedShape, ".Flex") {
		// 固定规格不支持自定义 CPU/内存，交给 OCI 使用规格默认值
		ocpus, memory = 0, 0
	}

	var imageId string
	if imageIdParam != "" {
		imageId = imageIdParam
	} else {
		computeClient, err := s.GetComputeClientForRegion(user, region)
		if err != nil {
			return fmt.Errorf("获取计算客户端失败: %w", err)
		}

		osName := "Canonical Ubuntu"
		if operationSystem == "CentOS" {
			osName = "CentOS"
		} else if operationSystem == "Oracle Linux" {
			osName = "Oracle Linux"
		}

		imageResp, err := computeClient.ListImages(ctx, core.ListImagesRequest{
			CompartmentId:   &compartmentId,
			OperatingSystem: &osName,
			Shape:           &resolvedShape,
			SortBy:          core.ListImagesSortByTimecreated,
			SortOrder:       core.ListImagesSortOrderDesc,
		})
		if err != nil {
			return fmt.Errorf("获取镜像列表失败: %w", err)
		}
		if len(imageResp.Items) == 0 {
			return fmt.Errorf("没有找到合适的镜像")
		}
		imageId = *imageResp.Items[0].Id
	}

	displayName := fmt.Sprintf("instance-%s-%d", architecture, time.Now().Unix())

	params := LaunchInstanceParams{
		CompartmentId:      compartmentId,
		AvailabilityDomain: availabilityDomain,
		DisplayName:        displayName,
		ImageId:            imageId,
		Shape:              resolvedShape,
		SubnetId:           subnetId,
		Ocpus:              float32(ocpus),
		MemoryInGBs:        float32(memory),
		SshPublicKey:       sshPublicKey,
		BootVolumeSizeGBs:  int64(disk),
		BootVolumeVpuPerGB: vpusPerGB,
		AssignIpv6Ip:       assignIpv6,
		Ipv6SubnetCidr:     ipv6SubnetCidr,
	}

	_, err = s.LaunchInstance(ctx, user, params)
	if err != nil {
		return fmt.Errorf("创建实例失败: %w", err)
	}

	return nil
}

func (s *OCIService) GetInstanceDetails(ctx context.Context, user *models.OciUser, instanceId string) (*models.InstanceInfo, error) {
	computeClient, err := s.GetComputeClient(user)
	if err != nil {
		return nil, err
	}

	instance, err := s.GetInstance(ctx, user, instanceId)
	if err != nil {
		return nil, err
	}

	info := &models.InstanceInfo{
		ID:                 *instance.Id,
		DisplayName:        *instance.DisplayName,
		State:              string(instance.LifecycleState),
		Shape:              *instance.Shape,
		Region:             user.OciRegion,
		AvailabilityDomain: *instance.AvailabilityDomain,
		CreateTime:         instance.TimeCreated.Format("2006-01-02 15:04:05"),
		PublicIPs:          []string{},
		PrivateIPs:         []string{},
		VnicList:           []models.VnicInfo{},
	}

	if instance.ShapeConfig != nil {
		if instance.ShapeConfig.Ocpus != nil {
			info.Ocpus = *instance.ShapeConfig.Ocpus
		}
		if instance.ShapeConfig.MemoryInGBs != nil {
			info.Memory = *instance.ShapeConfig.MemoryInGBs
		}
	}

	// 此前这里是串行的 N+1：GetImage → ListBootVolumeAttachments+GetBootVolume →
	// ListVnicAttachments + 每 VNIC(GetVnic+ListIpv6s)。这三组互不依赖，且每个 VNIC 的查询也互不依赖，
	// 故并发执行。注意：各分支写入的是 info 的「不同字段」（ImageName / BootVolume* / Vnic*），
	// 每个 VNIC 写入 results 的「不同下标」，均为不同内存地址，无数据竞争；
	// VnicList 等切片的最终汇总只在 VNIC 分支内串行进行（单一写者）。
	var wg sync.WaitGroup

	// 分支 1：镜像名
	if instance.SourceDetails != nil {
		if sourceDetails, ok := instance.SourceDetails.(core.InstanceSourceViaImageDetails); ok && sourceDetails.ImageId != nil {
			wg.Add(1)
			go func() {
				defer wg.Done()
				imageResp, err := computeClient.GetImage(ctx, core.GetImageRequest{ImageId: sourceDetails.ImageId})
				if err == nil && imageResp.DisplayName != nil {
					info.ImageName = *imageResp.DisplayName
				}
			}()
		}
	}

	// 分支 2：引导卷大小/VPU
	wg.Add(1)
	go func() {
		defer wg.Done()
		bootVolumeClient, err := s.GetBlockstorageClient(user)
		if err != nil {
			return
		}
		bootVolumeResp, err := computeClient.ListBootVolumeAttachments(ctx, core.ListBootVolumeAttachmentsRequest{
			CompartmentId:      instance.CompartmentId,
			InstanceId:         instance.Id,
			AvailabilityDomain: instance.AvailabilityDomain,
		})
		if err != nil || len(bootVolumeResp.Items) == 0 {
			return
		}
		bvId := bootVolumeResp.Items[0].BootVolumeId
		if bvId == nil {
			return
		}
		bvResp, err := bootVolumeClient.GetBootVolume(ctx, core.GetBootVolumeRequest{BootVolumeId: bvId})
		if err != nil {
			return
		}
		if bvResp.SizeInGBs != nil {
			info.BootVolumeSize = *bvResp.SizeInGBs
		}
		if bvResp.VpusPerGB != nil {
			info.BootVolumeVpu = *bvResp.VpusPerGB
		}
	}()

	// 分支 3：VNIC 列表（每个 VNIC 的 GetVnic + ListIpv6s 并发，按附件顺序稳定汇总）
	wg.Add(1)
	go func() {
		defer wg.Done()
		vnicResp, err := computeClient.ListVnicAttachments(ctx, core.ListVnicAttachmentsRequest{
			CompartmentId: instance.CompartmentId,
			InstanceId:    instance.Id,
		})
		if err != nil {
			return
		}
		vnClient, err := s.GetVirtualNetworkClient(user)
		if err != nil {
			return
		}

		type vnicResult struct {
			info  models.VnicInfo
			ipv6  string
			valid bool
		}
		results := make([]vnicResult, len(vnicResp.Items))
		var vwg sync.WaitGroup
		for i, vnicAttachment := range vnicResp.Items {
			if vnicAttachment.VnicId == nil {
				continue
			}
			vwg.Add(1)
			go func(idx int, vnicID *string) {
				defer vwg.Done()
				vnic, err := vnClient.GetVnic(ctx, core.GetVnicRequest{VnicId: vnicID})
				if err != nil {
					return
				}
				r := vnicResult{valid: true}
				r.info.VnicID = *vnicID
				if vnic.DisplayName != nil {
					r.info.Name = *vnic.DisplayName
				}
				if vnic.SubnetId != nil {
					r.info.SubnetID = *vnic.SubnetId
				}
				if vnic.PublicIp != nil && *vnic.PublicIp != "" {
					r.info.PublicIP = *vnic.PublicIp
				}
				if vnic.PrivateIp != nil && *vnic.PrivateIp != "" {
					r.info.PrivateIP = *vnic.PrivateIp
				}
				if ipv6Resp, err := vnClient.ListIpv6s(ctx, core.ListIpv6sRequest{VnicId: vnicID}); err == nil && len(ipv6Resp.Items) > 0 {
					if ipv6Resp.Items[0].IpAddress != nil {
						r.ipv6 = *ipv6Resp.Items[0].IpAddress
					}
				}
				results[idx] = r
			}(i, vnicAttachment.VnicId)
		}
		vwg.Wait()

		// 按原始顺序汇总（仅本 goroutine 写这些字段）
		for _, r := range results {
			if !r.valid {
				continue
			}
			info.VnicList = append(info.VnicList, r.info)
			if r.info.PublicIP != "" {
				info.PublicIPs = append(info.PublicIPs, r.info.PublicIP)
			}
			if r.info.PrivateIP != "" {
				info.PrivateIPs = append(info.PrivateIPs, r.info.PrivateIP)
			}
			if info.IPv6 == "" && r.ipv6 != "" {
				info.IPv6 = r.ipv6
			}
		}
	}()

	wg.Wait()
	return info, nil
}

// GetInstancesDetailsConcurrent 并发获取多个实例的详情（并发上限 instanceDetailConcurrency），
// 结果保持与输入实例相同的顺序，获取失败的实例被跳过（与此前 `if err == nil` 行为一致）。
// 替代调用方按实例串行调用 GetInstanceDetails 的 N×(6~8) 往返模式。
func (s *OCIService) GetInstancesDetailsConcurrent(ctx context.Context, user *models.OciUser, instances []core.Instance) []models.InstanceInfo {
	results := make([]*models.InstanceInfo, len(instances))
	sem := make(chan struct{}, instanceDetailConcurrency)
	var wg sync.WaitGroup
	for i, inst := range instances {
		if inst.Id == nil {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, instanceID string) {
			defer wg.Done()
			defer func() { <-sem }()
			if detail, err := s.GetInstanceDetails(ctx, user, instanceID); err == nil {
				results[idx] = detail
			}
		}(i, *inst.Id)
	}
	wg.Wait()

	infos := make([]models.InstanceInfo, 0, len(instances))
	for _, r := range results {
		if r != nil {
			infos = append(infos, *r)
		}
	}
	return infos
}

// instanceDetailConcurrency 限制同时获取实例详情的数量，避免对 OCI API 造成过高并发（触发限流）。
const instanceDetailConcurrency = 6

func (s *OCIService) GetInstanceById(user *models.OciUser, instanceID string) (*core.Instance, error) {
	ctx := context.Background()
	client, err := s.GetComputeClient(user)
	if err != nil {
		return nil, err
	}

	resp, err := client.GetInstance(ctx, core.GetInstanceRequest{InstanceId: &instanceID})
	if err != nil {
		return nil, err
	}

	return &resp.Instance, nil
}

func (s *OCIService) GetBootVolumeByInstanceId(user *models.OciUser, instanceID string) (*core.BootVolume, error) {
	ctx := context.Background()

	computeClient, err := s.GetComputeClient(user)
	if err != nil {
		return nil, err
	}

	blockClient, err := s.GetBlockstorageClient(user)
	if err != nil {
		return nil, err
	}

	instance, err := computeClient.GetInstance(ctx, core.GetInstanceRequest{InstanceId: &instanceID})
	if err != nil {
		return nil, err
	}

	bvaResp, err := computeClient.ListBootVolumeAttachments(ctx, core.ListBootVolumeAttachmentsRequest{
		CompartmentId:      instance.CompartmentId,
		AvailabilityDomain: instance.AvailabilityDomain,
		InstanceId:         &instanceID,
	})
	if err != nil {
		return nil, err
	}

	if len(bvaResp.Items) == 0 {
		return nil, fmt.Errorf("no boot volume attachment found")
	}

	bvResp, err := blockClient.GetBootVolume(ctx, core.GetBootVolumeRequest{
		BootVolumeId: bvaResp.Items[0].BootVolumeId,
	})
	if err != nil {
		return nil, err
	}

	return &bvResp.BootVolume, nil
}

// UpdateInstanceShape updates instance CPU/memory config with timeout-protected polling
func (s *OCIService) UpdateInstanceShape(ctx context.Context, user *models.OciUser, instanceId string, ocpus float32, memoryInGBs float32, autoRestart bool) error {
	client, err := s.GetComputeClient(user)
	if err != nil {
		return err
	}

	instance, err := s.GetInstance(ctx, user, instanceId)
	if err != nil {
		return fmt.Errorf("failed to get instance: %w", err)
	}

	wasRunning := instance.LifecycleState == core.InstanceLifecycleStateRunning

	if instance.LifecycleState == core.InstanceLifecycleStateRunning {
		_, err = client.InstanceAction(ctx, core.InstanceActionRequest{
			InstanceId: instance.Id,
			Action:     core.InstanceActionActionStop,
		})
		if err != nil {
			return fmt.Errorf("failed to stop instance: %w", err)
		}

		timeoutCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		last, stopped, lastErr := waitForStateDetailed(timeoutCtx, 200, 3*time.Second,
			func() (core.GetInstanceResponse, error) {
				return client.GetInstance(timeoutCtx, core.GetInstanceRequest{InstanceId: instance.Id})
			},
			func(r core.GetInstanceResponse) bool {
				return r.LifecycleState == core.InstanceLifecycleStateStopped
			})
		if !stopped {
			if last.LifecycleState == core.InstanceLifecycleStateTerminated {
				return fmt.Errorf("实例在等待停止期间被终止")
			}
			return instanceWaitFailure("等待实例停止超时", last.LifecycleState, lastErr)
		}
	} else if instance.LifecycleState != core.InstanceLifecycleStateStopped {
		return fmt.Errorf("instance is in %s state, cannot update config", instance.LifecycleState)
	}

	req := core.UpdateInstanceRequest{
		InstanceId: &instanceId,
		UpdateInstanceDetails: core.UpdateInstanceDetails{
			ShapeConfig: &core.UpdateInstanceShapeConfigDetails{
				Ocpus:       &ocpus,
				MemoryInGBs: &memoryInGBs,
			},
		},
	}

	_, err = client.UpdateInstance(ctx, req)
	if err != nil {
		return fmt.Errorf("failed to update instance config: %w", err)
	}

	if autoRestart && wasRunning {
		// 必须等 OCI 回写 ShapeConfig 后再启动，否则可能以旧规格启动并让变更静默丢失。
		waitCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		last, applied, lastErr := waitForStateDetailed(waitCtx, 100, 3*time.Second,
			func() (core.GetInstanceResponse, error) {
				return client.GetInstance(waitCtx, core.GetInstanceRequest{InstanceId: instance.Id})
			},
			func(r core.GetInstanceResponse) bool {
				return shapeConfigReached(r.ShapeConfig, ocpus, memoryInGBs)
			})
		if !applied {
			if last.LifecycleState == core.InstanceLifecycleStateTerminated {
				return fmt.Errorf("实例在等待规格生效期间被终止")
			}
			prefix := fmt.Sprintf("配置已提交，但等待规格生效超时（ShapeConfig 目标 %.2f OCPU / %.2f GB），实例未启动", ocpus, memoryInGBs)
			return instanceWaitFailure(prefix, last.LifecycleState, lastErr)
		}
		if _, err := client.InstanceAction(ctx, core.InstanceActionRequest{
			InstanceId: instance.Id,
			Action:     core.InstanceActionActionStart,
		}); err != nil {
			return fmt.Errorf("配置已更新、实例未启动，请手动启动: %w", err)
		}
	}

	return nil
}

func (s *OCIService) UpdateBootVolume(ctx context.Context, user *models.OciUser, bootVolumeId string, sizeInGBs int64, vpusPerGB int64) error {
	client, err := s.GetBlockstorageClient(user)
	if err != nil {
		return err
	}

	req := core.UpdateBootVolumeRequest{
		BootVolumeId: &bootVolumeId,
		UpdateBootVolumeDetails: core.UpdateBootVolumeDetails{
			SizeInGBs: &sizeInGBs,
			VpusPerGB: &vpusPerGB,
		},
	}

	resp, err := client.UpdateBootVolume(ctx, req)
	if err != nil {
		return err
	}
	if resp.Id == nil {
		return fmt.Errorf("更新引导卷失败: 响应缺少 OCID")
	}

	// 调整是异步的：最多等待 5 分钟回到 AVAILABLE 且容量已生效；VPU 回写较慢，不作为失败条件。
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	last, applied, lastErr := waitForStateDetailed(waitCtx, 100, 3*time.Second,
		func() (core.GetBootVolumeResponse, error) {
			return client.GetBootVolume(waitCtx, core.GetBootVolumeRequest{BootVolumeId: resp.Id})
		},
		func(r core.GetBootVolumeResponse) bool {
			return r.LifecycleState == core.BootVolumeLifecycleStateAvailable &&
				r.SizeInGBs != nil && *r.SizeInGBs == sizeInGBs
		})
	if applied {
		return nil
	}

	switch last.LifecycleState {
	case core.BootVolumeLifecycleStateFaulty,
		core.BootVolumeLifecycleStateTerminating,
		core.BootVolumeLifecycleStateTerminated:
		return fmt.Errorf("引导卷状态异常（%s），扩容可能未成功，请检查卷状态", last.LifecycleState)
	}

	if last.LifecycleState == "" {
		if lastErr != nil && !errors.Is(lastErr, context.DeadlineExceeded) && !errors.Is(lastErr, context.Canceled) {
			return fmt.Errorf("查询引导卷状态失败，无法确认扩容结果: %w", lastErr)
		}
		log.Printf("UpdateBootVolume: 扩容已提交，但尚未获得引导卷状态，将在后台继续生效（目标 %d GB）", sizeInGBs)
		return nil
	}
	// 最后一次查询明确失败（非超时/取消）时仍返回错误，避免把权限/404 伪装成成功。
	if lastErr != nil && !errors.Is(lastErr, context.DeadlineExceeded) && !errors.Is(lastErr, context.Canceled) {
		return fmt.Errorf("查询引导卷状态失败，无法确认扩容结果: %w", lastErr)
	}

	// 请求已被 OCI 受理，容量最终会生效；超时不应报错，避免用户重试相同变更。
	log.Printf("UpdateBootVolume: 扩容已提交但尚未生效（当前状态 %s，目标 %d GB），不视为失败", last.LifecycleState, sizeInGBs)
	return nil
}

func (s *OCIService) CreateConsoleConnection(ctx context.Context, user *models.OciUser, instanceId string, publicKey string) (string, error) {
	client, err := s.GetComputeClient(user)
	if err != nil {
		return "", err
	}

	req := core.CreateInstanceConsoleConnectionRequest{
		CreateInstanceConsoleConnectionDetails: core.CreateInstanceConsoleConnectionDetails{
			InstanceId: &instanceId,
			PublicKey:  &publicKey,
		},
	}

	resp, err := client.CreateInstanceConsoleConnection(ctx, req)
	if err != nil {
		return "", fmt.Errorf("failed to create console connection: %w", err)
	}

	if resp.Id == nil {
		return "", fmt.Errorf("console connection ID is nil")
	}

	return *resp.Id, nil
}

func (s *OCIService) GetConsoleConnectionString(ctx context.Context, user *models.OciUser, connectionId string) (string, error) {
	client, err := s.GetComputeClient(user)
	if err != nil {
		return "", err
	}

	var connectionString string
	maxRetries := 30
	for i := 0; i < maxRetries; i++ {
		req := core.GetInstanceConsoleConnectionRequest{
			InstanceConsoleConnectionId: &connectionId,
		}
		resp, err := client.GetInstanceConsoleConnection(ctx, req)
		if err != nil {
			return "", fmt.Errorf("failed to get console connection: %w", err)
		}

		if resp.LifecycleState == core.InstanceConsoleConnectionLifecycleStateActive {
			if resp.ConnectionString != nil {
				connectionString = *resp.ConnectionString
				break
			}
		}

		time.Sleep(2 * time.Second)
	}

	if connectionString == "" {
		return "", fmt.Errorf("console connection did not become active within timeout")
	}

	return connectionString, nil
}
