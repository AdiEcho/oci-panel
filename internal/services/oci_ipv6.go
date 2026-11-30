package services

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/oracle/oci-go-sdk/v65/core"
)

// 本文件集中处理 VCN / 子网 / 实例的 IPv6 开通步骤。
// 新建 VCN 与「复用已有 VCN」两条路径共用这里的逻辑，避免 IPv6 只开一半：
// VCN 有 /56 但子网没有 /64、路由表没有 ::/0、安全列表没有放行 ::/0。

// FreeSubnetIpv6Cidr 从 VCN 的 IPv6 网段中挑一个未使用的 /64 作为子网前缀。
// used 传已分配给其它子网的前缀，函数会跳过它们；首个 /64 保留给 VCN 自身。
func FreeSubnetIpv6Cidr(vcnCidrs, used []string) (string, error) {
	var vcnPrefix netip.Prefix
	for _, cidr := range vcnCidrs {
		p, err := netip.ParsePrefix(strings.TrimSpace(cidr))
		if err != nil || !p.Addr().Is6() || p.Addr().Is4In6() {
			continue
		}
		vcnPrefix = p
		break
	}
	if !vcnPrefix.IsValid() {
		return "", fmt.Errorf("VCN 未分配 IPv6 网段")
	}
	bits := vcnPrefix.Bits()
	if bits > 64 {
		return "", fmt.Errorf("VCN IPv6 网段 %s 小于 /64，无法划分子网", vcnPrefix)
	}
	total := 1 << (64 - bits)
	if total > 1<<16 {
		return "", fmt.Errorf("VCN IPv6 网段 %s 过大，无法自动划分子网", vcnPrefix)
	}

	usedSet := make(map[netip.Prefix]bool, len(used))
	for _, cidr := range used {
		p, err := netip.ParsePrefix(strings.TrimSpace(cidr))
		if err == nil && p.Addr().Is6() {
			usedSet[p.Masked()] = true
		}
	}

	base := vcnPrefix.Masked().Addr().As16()
	for i := 1; i < total; i++ {
		candidate := netip.PrefixFrom(netip.AddrFrom16(addSubnetIndex(base, uint32(i))), 64)
		if candidate.IsValid() && !usedSet[candidate] {
			return candidate.String(), nil
		}
	}
	return "", fmt.Errorf("VCN IPv6 地址空间已无可用 /64 子网前缀")
}

// addSubnetIndex 在 /56（或更短）前缀上增加子网序号，只在低 64 位之前进位。
func addSubnetIndex(base [16]byte, index uint32) [16]byte {
	out := base
	carry := index
	for pos := 7; pos >= 0 && carry > 0; pos-- {
		sum := uint32(out[pos]) + (carry & 0xff)
		out[pos] = byte(sum)
		carry = (carry >> 8) + (sum >> 8)
	}
	for pos := 8; pos < 16; pos++ {
		out[pos] = 0
	}
	return out
}

func vcnIpv6Cidr(vcn *core.Vcn) string {
	if vcn == nil || len(vcn.Ipv6CidrBlocks) == 0 {
		return ""
	}
	return vcn.Ipv6CidrBlocks[0]
}

func subnetIpv6Prefix(subnet *core.Subnet) string {
	if subnet == nil {
		return ""
	}
	if len(subnet.Ipv6CidrBlocks) > 0 {
		return subnet.Ipv6CidrBlocks[0]
	}
	if subnet.Ipv6CidrBlock != nil {
		return *subnet.Ipv6CidrBlock
	}
	return ""
}

// EnsureVcnIpv6 确保 VCN 已分配 Oracle GUA 的 /56 网段，返回刷新后的 VCN。
func (s *OCIService) EnsureVcnIpv6(ctx context.Context, vnClient core.VirtualNetworkClient, vcn *core.Vcn) (*core.Vcn, error) {
	if vcn == nil || vcn.Id == nil {
		return nil, fmt.Errorf("VCN 信息不完整")
	}
	if len(vcn.Ipv6CidrBlocks) > 0 {
		return vcn, nil
	}

	enabled := true
	_, err := vnClient.AddIpv6VcnCidr(ctx, core.AddIpv6VcnCidrRequest{
		VcnId: vcn.Id,
		AddVcnIpv6CidrDetails: core.AddVcnIpv6CidrDetails{
			IsOracleGuaAllocationEnabled: &enabled,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("为VCN启用IPv6失败: %w", err)
	}

	resp, ok := waitForState(ctx, 60, time.Second,
		func() (core.GetVcnResponse, error) {
			return vnClient.GetVcn(ctx, core.GetVcnRequest{VcnId: vcn.Id})
		},
		func(r core.GetVcnResponse) bool { return len(r.Ipv6CidrBlocks) > 0 })
	if !ok {
		return nil, fmt.Errorf("等待VCN分配IPv6网段超时")
	}
	return &resp.Vcn, nil
}

// ensureInternetGateway 返回 VCN 的 Internet 网关，缺失时创建。
func (s *OCIService) ensureInternetGateway(ctx context.Context, vnClient core.VirtualNetworkClient, compartmentId string, vcn *core.Vcn) (*string, error) {
	resp, err := vnClient.ListInternetGateways(ctx, core.ListInternetGatewaysRequest{
		CompartmentId:  &compartmentId,
		VcnId:          vcn.Id,
		LifecycleState: core.InternetGatewayLifecycleStateAvailable,
	})
	if err != nil {
		return nil, fmt.Errorf("获取Internet网关列表失败: %w", err)
	}
	for i := range resp.Items {
		if resp.Items[i].Id != nil {
			return resp.Items[i].Id, nil
		}
	}

	name := "oci-panel-gateway"
	if vcn.DisplayName != nil && *vcn.DisplayName != "" {
		name = *vcn.DisplayName + "-igw"
	}
	enabled := true
	createResp, err := vnClient.CreateInternetGateway(ctx, core.CreateInternetGatewayRequest{
		CreateInternetGatewayDetails: core.CreateInternetGatewayDetails{
			CompartmentId: &compartmentId,
			VcnId:         vcn.Id,
			DisplayName:   &name,
			IsEnabled:     &enabled,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("创建Internet网关失败: %w", err)
	}
	_, ok := waitForState(ctx, 30, time.Second,
		func() (core.GetInternetGatewayResponse, error) {
			return vnClient.GetInternetGateway(ctx, core.GetInternetGatewayRequest{IgId: createResp.Id})
		},
		func(r core.GetInternetGatewayResponse) bool {
			return r.LifecycleState == core.InternetGatewayLifecycleStateAvailable
		})
	if !ok {
		return nil, fmt.Errorf("等待Internet网关创建超时")
	}
	return createResp.Id, nil
}

// ensureIpv6Route 在默认路由表补 ::/0 指向 Internet 网关，已有则跳过。
func (s *OCIService) ensureIpv6Route(ctx context.Context, vnClient core.VirtualNetworkClient, vcn *core.Vcn, internetGatewayId *string) error {
	if vcn.DefaultRouteTableId == nil || internetGatewayId == nil {
		return nil
	}
	resp, err := vnClient.GetRouteTable(ctx, core.GetRouteTableRequest{RtId: vcn.DefaultRouteTableId})
	if err != nil {
		return fmt.Errorf("获取路由表失败: %w", err)
	}

	rules := make([]core.RouteRule, 0, len(resp.RouteRules)+1)
	for _, rule := range resp.RouteRules {
		if rule.Destination != nil && *rule.Destination == "::/0" {
			if rule.NetworkEntityId != nil && *rule.NetworkEntityId == *internetGatewayId {
				return nil
			}
			continue
		}
		rules = append(rules, rule)
	}
	destination := "::/0"
	rules = append(rules, core.RouteRule{
		Destination:     &destination,
		DestinationType: core.RouteRuleDestinationTypeCidrBlock,
		NetworkEntityId: internetGatewayId,
	})
	_, err = vnClient.UpdateRouteTable(ctx, core.UpdateRouteTableRequest{
		RtId:                    vcn.DefaultRouteTableId,
		UpdateRouteTableDetails: core.UpdateRouteTableDetails{RouteRules: rules},
	})
	if err != nil {
		return fmt.Errorf("更新IPv6路由失败: %w", err)
	}
	return nil
}

// ensureIpv6SecurityList 向默认安全列表追加 ::/0 放行，保留已有规则。
func (s *OCIService) ensureIpv6SecurityList(ctx context.Context, vnClient core.VirtualNetworkClient, vcn *core.Vcn) error {
	return s.ensureSecurityListRules(ctx, vnClient, vcn, false, true)
}

// ensureOpenSecurityList 向默认安全列表放行全部协议（IPv4 + 可选 IPv6），保留已有规则。
func (s *OCIService) ensureOpenSecurityList(ctx context.Context, vnClient core.VirtualNetworkClient, vcn *core.Vcn, ipv6Enabled bool) error {
	return s.ensureSecurityListRules(ctx, vnClient, vcn, true, ipv6Enabled)
}

func (s *OCIService) ensureSecurityListRules(ctx context.Context, vnClient core.VirtualNetworkClient, vcn *core.Vcn, ipv4Enabled, ipv6Enabled bool) error {
	if vcn.DefaultSecurityListId == nil {
		return nil
	}
	resp, err := vnClient.GetSecurityList(ctx, core.GetSecurityListRequest{SecurityListId: vcn.DefaultSecurityListId})
	if err != nil {
		return fmt.Errorf("获取安全列表失败: %w", err)
	}

	allProtocol := "all"
	missingIngress := make([]string, 0, 2)
	missingEgress := make([]string, 0, 2)
	if ipv4Enabled {
		missingIngress = append(missingIngress, "0.0.0.0/0")
		missingEgress = append(missingEgress, "0.0.0.0/0")
	}
	if ipv6Enabled {
		missingIngress = append(missingIngress, "::/0")
		missingEgress = append(missingEgress, "::/0")
	}

	filterIngress := func(cidrs []string) []string {
		missing := cidrs[:0]
		for _, cidr := range cidrs {
			found := false
			for _, rule := range resp.IngressSecurityRules {
				if rule.Source != nil && *rule.Source == cidr && isAllProtocolRule(rule.Protocol) {
					found = true
					break
				}
			}
			if !found {
				missing = append(missing, cidr)
			}
		}
		return missing
	}
	filterEgress := func(cidrs []string) []string {
		missing := cidrs[:0]
		for _, cidr := range cidrs {
			found := false
			for _, rule := range resp.EgressSecurityRules {
				if rule.Destination != nil && *rule.Destination == cidr && isAllProtocolRule(rule.Protocol) {
					found = true
					break
				}
			}
			if !found {
				missing = append(missing, cidr)
			}
		}
		return missing
	}
	missingIngress = filterIngress(missingIngress)
	missingEgress = filterEgress(missingEgress)
	if len(missingIngress) == 0 && len(missingEgress) == 0 {
		return nil
	}

	ingress := append([]core.IngressSecurityRule{}, resp.IngressSecurityRules...)
	egress := append([]core.EgressSecurityRule{}, resp.EgressSecurityRules...)
	for _, cidr := range missingIngress {
		cidr := cidr
		ingress = append(ingress, core.IngressSecurityRule{Protocol: &allProtocol, Source: &cidr})
	}
	for _, cidr := range missingEgress {
		cidr := cidr
		egress = append(egress, core.EgressSecurityRule{Protocol: &allProtocol, Destination: &cidr})
	}
	_, err = vnClient.UpdateSecurityList(ctx, core.UpdateSecurityListRequest{
		SecurityListId: vcn.DefaultSecurityListId,
		UpdateSecurityListDetails: core.UpdateSecurityListDetails{
			IngressSecurityRules: ingress,
			EgressSecurityRules:  egress,
		},
	})
	if err != nil {
		return fmt.Errorf("放行安全列表失败: %w", err)
	}
	return nil
}

// isAllProtocolRule 判断安全列表规则是否放行全部协议（Protocol 为 "all" 或未设置）。
func isAllProtocolRule(protocol *string) bool {
	return protocol == nil || *protocol == "" || *protocol == "all"
}

// EnsureSubnetIpv6 确保子网拥有 /64 前缀，返回该前缀。已有前缀直接复用。
func (s *OCIService) EnsureSubnetIpv6(ctx context.Context, vnClient core.VirtualNetworkClient, compartmentId string, vcn *core.Vcn, subnet *core.Subnet) (string, error) {
	if prefix := subnetIpv6Prefix(subnet); prefix != "" {
		return prefix, nil
	}
	if subnet == nil || subnet.Id == nil {
		return "", fmt.Errorf("子网信息不完整")
	}
	if vcn.CompartmentId != nil && *vcn.CompartmentId != "" {
		compartmentId = *vcn.CompartmentId
	}

	used := make([]string, 0)
	subnets, err := paginate(func(page *string) ([]core.Subnet, *string, error) {
		resp, err := vnClient.ListSubnets(ctx, core.ListSubnetsRequest{
			CompartmentId: &compartmentId,
			VcnId:         vcn.Id,
			Page:          page,
		})
		if err != nil {
			return nil, nil, err
		}
		return resp.Items, resp.OpcNextPage, nil
	})
	if err != nil {
		return "", fmt.Errorf("获取子网列表失败: %w", err)
	}
	for i := range subnets {
		if prefix := subnetIpv6Prefix(&subnets[i]); prefix != "" {
			used = append(used, prefix)
		}
	}

	cidr, err := FreeSubnetIpv6Cidr(vcn.Ipv6CidrBlocks, used)
	if err != nil {
		return "", err
	}
	_, err = vnClient.AddIpv6SubnetCidr(ctx, core.AddIpv6SubnetCidrRequest{
		SubnetId: subnet.Id,
		AddSubnetIpv6CidrDetails: core.AddSubnetIpv6CidrDetails{
			Ipv6CidrBlock: &cidr,
		},
	})
	if err != nil {
		return "", fmt.Errorf("为子网分配IPv6前缀失败: %w", err)
	}

	resp, ok := waitForState(ctx, 60, time.Second,
		func() (core.GetSubnetResponse, error) {
			return vnClient.GetSubnet(ctx, core.GetSubnetRequest{SubnetId: subnet.Id})
		},
		func(r core.GetSubnetResponse) bool { return subnetIpv6Prefix(&r.Subnet) != "" })
	if !ok {
		return "", fmt.Errorf("等待子网分配IPv6前缀超时")
	}
	return subnetIpv6Prefix(&resp.Subnet), nil
}

// PrepareInstanceIpv6 为「即将在既有子网中创建实例」打通整条 IPv6 链路，
// 返回创建 VNIC 时应使用的子网 IPv6 前缀。
func (s *OCIService) PrepareInstanceIpv6(ctx context.Context, vnClient core.VirtualNetworkClient, compartmentId string, vcn *core.Vcn, subnet *core.Subnet) (string, error) {
	vcn, err := s.EnsureVcnIpv6(ctx, vnClient, vcn)
	if err != nil {
		return "", err
	}
	if vcn.CompartmentId != nil && *vcn.CompartmentId != "" {
		compartmentId = *vcn.CompartmentId
	}
	gatewayId, err := s.ensureInternetGateway(ctx, vnClient, compartmentId, vcn)
	if err != nil {
		return "", err
	}
	if err := s.ensureIpv6Route(ctx, vnClient, vcn, gatewayId); err != nil {
		return "", err
	}
	if err := s.ensureIpv6SecurityList(ctx, vnClient, vcn); err != nil {
		return "", err
	}
	return s.EnsureSubnetIpv6(ctx, vnClient, compartmentId, vcn, subnet)
}
