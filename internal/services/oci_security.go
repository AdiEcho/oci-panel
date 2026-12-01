package services

import (
	"context"
	"fmt"
	"time"

	"github.com/adiecho/oci-panel/internal/models"
	"github.com/oracle/oci-go-sdk/v65/core"
)

func (s *OCIService) GetSecurityListByVcnId(ctx context.Context, user *models.OciUser, vcnId string) (*models.SecurityListInfo, error) {
	vnClient, err := s.GetVirtualNetworkClient(user)
	if err != nil {
		return nil, fmt.Errorf("failed to get virtual network client: %w", err)
	}

	// 获取VCN
	vcnResp, err := vnClient.GetVcn(ctx, core.GetVcnRequest{VcnId: &vcnId})
	if err != nil {
		return nil, fmt.Errorf("failed to get VCN: %w", err)
	}

	// 获取默认安全列表
	secListResp, err := vnClient.GetSecurityList(ctx, core.GetSecurityListRequest{
		SecurityListId: vcnResp.DefaultSecurityListId,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get security list: %w", err)
	}

	secList := secListResp.SecurityList
	result := &models.SecurityListInfo{
		ID:           *secList.Id,
		DisplayName:  *secList.DisplayName,
		VcnId:        vcnId,
		IngressRules: []models.SecurityRule{},
		EgressRules:  []models.SecurityRule{},
	}

	// 解析入站规则
	for _, rule := range secList.IngressSecurityRules {
		sr := models.SecurityRule{
			IsStateless: false,
			Protocol:    *rule.Protocol,
			Source:      *rule.Source,
		}
		if rule.IsStateless != nil {
			sr.IsStateless = *rule.IsStateless
		}
		if rule.Description != nil {
			sr.Description = *rule.Description
		}
		sr.ProtocolName = getProtocolName(*rule.Protocol)
		// TCP端口
		if *rule.Protocol == "6" && rule.TcpOptions != nil {
			if rule.TcpOptions.DestinationPortRange != nil {
				sr.PortRangeMin = *rule.TcpOptions.DestinationPortRange.Min
				sr.PortRangeMax = *rule.TcpOptions.DestinationPortRange.Max
			}
		}
		// UDP端口
		if *rule.Protocol == "17" && rule.UdpOptions != nil {
			if rule.UdpOptions.DestinationPortRange != nil {
				sr.PortRangeMin = *rule.UdpOptions.DestinationPortRange.Min
				sr.PortRangeMax = *rule.UdpOptions.DestinationPortRange.Max
			}
		}
		// ICMP
		if *rule.Protocol == "1" && rule.IcmpOptions != nil {
			sr.IcmpType = rule.IcmpOptions.Type
			sr.IcmpCode = rule.IcmpOptions.Code
		}
		result.IngressRules = append(result.IngressRules, sr)
	}

	// 解析出站规则
	for _, rule := range secList.EgressSecurityRules {
		sr := models.SecurityRule{
			IsStateless: false,
			Protocol:    *rule.Protocol,
			Destination: *rule.Destination,
		}
		if rule.IsStateless != nil {
			sr.IsStateless = *rule.IsStateless
		}
		if rule.Description != nil {
			sr.Description = *rule.Description
		}
		sr.ProtocolName = getProtocolName(*rule.Protocol)
		// TCP端口
		if *rule.Protocol == "6" && rule.TcpOptions != nil {
			if rule.TcpOptions.DestinationPortRange != nil {
				sr.PortRangeMin = *rule.TcpOptions.DestinationPortRange.Min
				sr.PortRangeMax = *rule.TcpOptions.DestinationPortRange.Max
			}
		}
		// UDP端口
		if *rule.Protocol == "17" && rule.UdpOptions != nil {
			if rule.UdpOptions.DestinationPortRange != nil {
				sr.PortRangeMin = *rule.UdpOptions.DestinationPortRange.Min
				sr.PortRangeMax = *rule.UdpOptions.DestinationPortRange.Max
			}
		}
		// ICMP
		if *rule.Protocol == "1" && rule.IcmpOptions != nil {
			sr.IcmpType = rule.IcmpOptions.Type
			sr.IcmpCode = rule.IcmpOptions.Code
		}
		result.EgressRules = append(result.EgressRules, sr)
	}

	return result, nil
}

// getProtocolName 获取协议名称
func getProtocolName(protocol string) string {
	switch protocol {
	case "all":
		return "所有协议"
	case "1":
		return "ICMP"
	case "6":
		return "TCP"
	case "17":
		return "UDP"
	case "58":
		return "ICMPv6"
	default:
		return protocol
	}
}

// normalizeAllPortsProtocol 将 1-65535 全端口的 TCP/UDP 规则视为所有协议，
// 避免「放开所有端口」只放行 TCP 而拦下 UDP/ICMP。
func normalizeAllPortsProtocol(protocol string, portMin, portMax int) string {
	if (protocol == "6" || protocol == "17") && portMin <= 1 && portMax >= 65535 {
		return "all"
	}
	return protocol
}

// AddSecurityRule 添加安全规则
func (s *OCIService) AddSecurityRule(ctx context.Context, user *models.OciUser, vcnId string, rule *models.SecurityRule, isIngress bool) error {
	vnClient, err := s.GetVirtualNetworkClient(user)
	if err != nil {
		return fmt.Errorf("failed to get virtual network client: %w", err)
	}

	// 获取VCN
	vcnResp, err := vnClient.GetVcn(ctx, core.GetVcnRequest{VcnId: &vcnId})
	if err != nil {
		return fmt.Errorf("failed to get VCN: %w", err)
	}

	// 获取当前安全列表
	secListResp, err := vnClient.GetSecurityList(ctx, core.GetSecurityListRequest{
		SecurityListId: vcnResp.DefaultSecurityListId,
	})
	if err != nil {
		return fmt.Errorf("failed to get security list: %w", err)
	}

	ingressRules := secListResp.IngressSecurityRules
	egressRules := secListResp.EgressSecurityRules
	rule.Protocol = normalizeAllPortsProtocol(rule.Protocol, rule.PortRangeMin, rule.PortRangeMax)

	if isIngress {
		newRule := core.IngressSecurityRule{
			Protocol:    &rule.Protocol,
			Source:      &rule.Source,
			IsStateless: &rule.IsStateless,
		}
		if rule.Description != "" {
			newRule.Description = &rule.Description
		}
		// TCP
		if rule.Protocol == "6" && (rule.PortRangeMin > 0 || rule.PortRangeMax > 0) {
			newRule.TcpOptions = &core.TcpOptions{
				DestinationPortRange: &core.PortRange{
					Min: &rule.PortRangeMin,
					Max: &rule.PortRangeMax,
				},
			}
		}
		// UDP
		if rule.Protocol == "17" && (rule.PortRangeMin > 0 || rule.PortRangeMax > 0) {
			newRule.UdpOptions = &core.UdpOptions{
				DestinationPortRange: &core.PortRange{
					Min: &rule.PortRangeMin,
					Max: &rule.PortRangeMax,
				},
			}
		}
		// ICMP
		if rule.Protocol == "1" && rule.IcmpType != nil {
			newRule.IcmpOptions = &core.IcmpOptions{
				Type: rule.IcmpType,
				Code: rule.IcmpCode,
			}
		}
		ingressRules = append(ingressRules, newRule)
	} else {
		newRule := core.EgressSecurityRule{
			Protocol:    &rule.Protocol,
			Destination: &rule.Destination,
			IsStateless: &rule.IsStateless,
		}
		if rule.Description != "" {
			newRule.Description = &rule.Description
		}
		// TCP
		if rule.Protocol == "6" && (rule.PortRangeMin > 0 || rule.PortRangeMax > 0) {
			newRule.TcpOptions = &core.TcpOptions{
				DestinationPortRange: &core.PortRange{
					Min: &rule.PortRangeMin,
					Max: &rule.PortRangeMax,
				},
			}
		}
		// UDP
		if rule.Protocol == "17" && (rule.PortRangeMin > 0 || rule.PortRangeMax > 0) {
			newRule.UdpOptions = &core.UdpOptions{
				DestinationPortRange: &core.PortRange{
					Min: &rule.PortRangeMin,
					Max: &rule.PortRangeMax,
				},
			}
		}
		// ICMP
		if rule.Protocol == "1" && rule.IcmpType != nil {
			newRule.IcmpOptions = &core.IcmpOptions{
				Type: rule.IcmpType,
				Code: rule.IcmpCode,
			}
		}
		egressRules = append(egressRules, newRule)
	}

	// 更新安全列表
	_, err = vnClient.UpdateSecurityList(ctx, core.UpdateSecurityListRequest{
		SecurityListId: vcnResp.DefaultSecurityListId,
		UpdateSecurityListDetails: core.UpdateSecurityListDetails{
			IngressSecurityRules: ingressRules,
			EgressSecurityRules:  egressRules,
		},
	})
	return err
}

// DeleteVcn 删除VCN及其相关资源
func (s *OCIService) DeleteVcn(ctx context.Context, user *models.OciUser, vcnId string) error {
	vnClient, err := s.GetVirtualNetworkClient(user)
	if err != nil {
		return fmt.Errorf("failed to get virtual network client: %w", err)
	}

	// 获取VCN
	vcnResp, err := vnClient.GetVcn(ctx, core.GetVcnRequest{VcnId: &vcnId})
	if err != nil {
		// 已不存在视为删除成功，保持幂等
		if isNotFoundError(err) {
			return nil
		}
		return fmt.Errorf("failed to get VCN: %w", err)
	}
	vcn := vcnResp.Vcn
	if vcn.LifecycleState == core.VcnLifecycleStateTerminating || vcn.LifecycleState == core.VcnLifecycleStateTerminated {
		return nil
	}

	// 1. 删除所有子网（删除是异步的，最后统一重试等 VCN 删除受理）
	subnetsResp, err := vnClient.ListSubnets(ctx, core.ListSubnetsRequest{
		CompartmentId: vcn.CompartmentId,
		VcnId:         &vcnId,
	})
	if err != nil {
		return fmt.Errorf("获取子网列表失败: %w", err)
	}
	for _, subnet := range subnetsResp.Items {
		subnetID := subnet.Id
		if _, err := vnClient.DeleteSubnet(ctx, core.DeleteSubnetRequest{SubnetId: subnetID}); err != nil && !isNotFoundError(err) {
			return fmt.Errorf("删除子网 %s 失败: %w", derefString(subnet.DisplayName), err)
		}
	}

	// 2. 删除Internet网关
	igwsResp, err := vnClient.ListInternetGateways(ctx, core.ListInternetGatewaysRequest{
		CompartmentId: vcn.CompartmentId,
		VcnId:         &vcnId,
	})
	if err != nil {
		return fmt.Errorf("获取Internet网关列表失败: %w", err)
	}
	for _, igw := range igwsResp.Items {
		if _, err := vnClient.DeleteInternetGateway(ctx, core.DeleteInternetGatewayRequest{IgId: igw.Id}); err != nil && !isNotFoundError(err) {
			return fmt.Errorf("删除Internet网关失败: %w", err)
		}
	}

	// 3. 删除NAT网关
	natGwsResp, err := vnClient.ListNatGateways(ctx, core.ListNatGatewaysRequest{
		CompartmentId: vcn.CompartmentId,
		VcnId:         &vcnId,
	})
	if err != nil {
		return fmt.Errorf("获取NAT网关列表失败: %w", err)
	}
	for _, natGw := range natGwsResp.Items {
		if _, err := vnClient.DeleteNatGateway(ctx, core.DeleteNatGatewayRequest{NatGatewayId: natGw.Id}); err != nil && !isNotFoundError(err) {
			return fmt.Errorf("删除NAT网关失败: %w", err)
		}
	}

	// 4. 删除服务网关
	sgwsResp, err := vnClient.ListServiceGateways(ctx, core.ListServiceGatewaysRequest{
		CompartmentId: vcn.CompartmentId,
		VcnId:         &vcnId,
	})
	if err != nil {
		return fmt.Errorf("获取服务网关列表失败: %w", err)
	}
	for _, sgw := range sgwsResp.Items {
		if _, err := vnClient.DeleteServiceGateway(ctx, core.DeleteServiceGatewayRequest{ServiceGatewayId: sgw.Id}); err != nil && !isNotFoundError(err) {
			return fmt.Errorf("删除服务网关失败: %w", err)
		}
	}

	// 5. 删除网络安全组
	nsgsResp, err := vnClient.ListNetworkSecurityGroups(ctx, core.ListNetworkSecurityGroupsRequest{
		CompartmentId: vcn.CompartmentId,
		VcnId:         &vcnId,
	})
	if err != nil {
		return fmt.Errorf("获取网络安全组列表失败: %w", err)
	}
	for _, nsg := range nsgsResp.Items {
		nsgID := nsg.Id
		// 先清空安全规则
		if _, err := vnClient.UpdateNetworkSecurityGroupSecurityRules(ctx, core.UpdateNetworkSecurityGroupSecurityRulesRequest{
			NetworkSecurityGroupId: nsgID,
			UpdateNetworkSecurityGroupSecurityRulesDetails: core.UpdateNetworkSecurityGroupSecurityRulesDetails{
				SecurityRules: []core.UpdateSecurityRuleDetails{},
			},
		}); err != nil && !isNotFoundError(err) {
			return fmt.Errorf("清空网络安全组规则失败: %w", err)
		}
		if _, err := vnClient.DeleteNetworkSecurityGroup(ctx, core.DeleteNetworkSecurityGroupRequest{NetworkSecurityGroupId: nsgID}); err != nil && !isNotFoundError(err) {
			return fmt.Errorf("删除网络安全组失败: %w", err)
		}
	}

	// 6. 清空默认路由表：必须放在所有关联资源删除之后，避免删除过程中路由依赖提前失效。
	if vcn.DefaultRouteTableId != nil {
		_, err = vnClient.UpdateRouteTable(ctx, core.UpdateRouteTableRequest{
			RtId: vcn.DefaultRouteTableId,
			UpdateRouteTableDetails: core.UpdateRouteTableDetails{
				RouteRules: []core.RouteRule{},
			},
		})
		if err != nil && !isNotFoundError(err) {
			return fmt.Errorf("failed to clear route table: %w", err)
		}
	}

	// 7. 删除VCN。子网/网关/NSG 的删除是异步的，依赖未终止时 OCI 返回 409，
	// 轮询重试直到删除请求被受理，避免刷新后仍显示 AVAILABLE。
	var lastErr error
	accepted := false
	for attempt := 0; attempt < 30; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, err := vnClient.DeleteVcn(ctx, core.DeleteVcnRequest{VcnId: &vcnId}); err != nil {
			if isNotFoundError(err) {
				return nil
			}
			if !isConflictError(err) {
				return fmt.Errorf("删除VCN失败: %w", err)
			}
			lastErr = err
			time.Sleep(2 * time.Second)
			continue
		}
		accepted = true
		break
	}
	if !accepted {
		return fmt.Errorf("VCN 仍被关联资源占用，删除未完成: %w", lastErr)
	}

	// 删除已受理，短暂等待离开 AVAILABLE，保证调用方随后刷新不会读到旧状态。
	waitForDeleted(ctx, 10, time.Second,
		func() (core.GetVcnResponse, error) {
			return vnClient.GetVcn(ctx, core.GetVcnRequest{VcnId: &vcnId})
		},
		func(r core.GetVcnResponse) bool {
			return r.LifecycleState == core.VcnLifecycleStateTerminating || r.LifecycleState == core.VcnLifecycleStateTerminated
		})

	return nil
}
