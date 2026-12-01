package services

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"strings"
)

// 默认子网 IPv4 前缀长度。/16 的 VCN 会被切成 256 个 /24 子网。
const defaultSubnetIpv4PrefixLen = 24

// FreeSubnetIpv4Cidr 从 VCN 的 IPv4 网段中切出一个未被占用的子网网段。
// prefixLen 是期望的子网前缀长度（本项目固定 /24）；若 VCN 前缀比它更长，
// 则使用 VCN 自身的长度，避免产生不属于该 VCN 的网段。
// used 传已有子网（或其它已占用）的 CIDR，函数跳过任何与其重叠的前缀；
// 非法/非 IPv4 的 used 条目会被忽略。
func FreeSubnetIpv4Cidr(vcnCidrs, used []string, prefixLen int) (string, error) {
	if prefixLen < 1 || prefixLen > 32 {
		return "", fmt.Errorf("子网 IPv4 前缀长度不合法: %d", prefixLen)
	}

	vcnPrefix, err := firstIpv4Prefix(vcnCidrs)
	if err != nil {
		return "", err
	}
	bits := vcnPrefix.Bits()
	targetBits := prefixLen
	if bits > targetBits {
		// VCN 本身比目标前缀更长时没有继续细分的空间，只能沿用 VCN 长度。
		targetBits = bits
	}

	usedPrefixes := parseIpv4Prefixes(used)
	base := vcnPrefix.Masked().Addr()
	step := uint32(1) << (32 - targetBits)
	count := 1 << (targetBits - bits)
	for i := 0; i < count; i++ {
		candidate := netip.PrefixFrom(offsetIpv4(base, uint32(i)*step), targetBits)
		if prefixOverlapsAny(candidate, usedPrefixes) {
			continue
		}
		return candidate.String(), nil
	}
	return "", fmt.Errorf("VCN 网段 %s 中已无可用 /%d 子网", vcnPrefix, targetBits)
}

// parseVcnIpv4Cidr 校验用户输入的 VCN IPv4 网段：仅 IPv4、必须已掩码、长度 /16~/30。
func parseVcnIpv4Cidr(cidr string) (netip.Prefix, error) {
	trimmed := strings.TrimSpace(cidr)
	prefix, err := netip.ParsePrefix(trimmed)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("CIDR 格式不正确: %w", err)
	}
	if !prefix.Addr().Is4() {
		return netip.Prefix{}, fmt.Errorf("CIDR 必须是 IPv4 网段: %s", trimmed)
	}
	if prefix != prefix.Masked() {
		return netip.Prefix{}, fmt.Errorf("CIDR 不能包含主机位，请使用网络地址: %s", trimmed)
	}
	if prefix.Bits() < 16 || prefix.Bits() > 30 {
		return netip.Prefix{}, fmt.Errorf("CIDR 前缀长度必须在 /16~/30 之间: %s", trimmed)
	}
	return prefix, nil
}

// ensureDistinctSubnetCidr 校验自动创建的子网网段与 VCN 的关系。
// 子网必须落在 VCN 内，且不得比 VCN 更宽（只允许部分重叠即为越界）。
// VCN 前缀长度 >= /24 时允许子网直接等于 VCN：此时已无法再切出更小的 /24 子网。
func ensureDistinctSubnetCidr(vcnCidrs []string, subnetCidr string) error {
	subnetPrefix, err := netip.ParsePrefix(strings.TrimSpace(subnetCidr))
	if err != nil {
		return fmt.Errorf("子网 CIDR 格式不正确: %w", err)
	}
	if !subnetPrefix.Addr().Is4() {
		return fmt.Errorf("子网 CIDR 必须是 IPv4 网段: %s", subnetCidr)
	}
	subnetPrefix = subnetPrefix.Masked()

	contained := false
	for _, cidr := range vcnCidrs {
		vcnPrefix, err := netip.ParsePrefix(strings.TrimSpace(cidr))
		if err != nil || !vcnPrefix.Addr().Is4() {
			continue
		}
		vcnPrefix = vcnPrefix.Masked()
		if vcnPrefix == subnetPrefix {
			if vcnPrefix.Bits() < defaultSubnetIpv4PrefixLen {
				return fmt.Errorf("子网网段 %s 不能等于整个 VCN 网段 %s，请使用 /24 或更小的 VCN 网段", subnetPrefix, vcnPrefix)
			}
			contained = true
			continue
		}
		if vcnPrefix.Overlaps(subnetPrefix) {
			if subnetPrefix.Bits() < vcnPrefix.Bits() || !vcnPrefix.Contains(subnetPrefix.Addr()) {
				return fmt.Errorf("子网网段 %s 超出 VCN 网段 %s 的范围", subnetPrefix, vcnPrefix)
			}
			contained = true
			continue
		}
		if vcnPrefix.Contains(subnetPrefix.Addr()) {
			return fmt.Errorf("子网网段 %s 超出 VCN 网段 %s 的范围", subnetPrefix, vcnPrefix)
		}
	}
	if !contained {
		return fmt.Errorf("子网网段 %s 不在 VCN 网段 %v 内", subnetPrefix, vcnCidrs)
	}
	return nil
}

// planVcnSubnetCidrs 计算新建 VCN 时使用的规范化 VCN 网段与首个可用子网网段。
// 与实例创建路径共用 FreeSubnetIpv4Cidr + ensureDistinctSubnetCidr，保证 /24~/30
// 的 VCN 可以正常创建，并且不会出现「实例路径允许、新建 VCN 路径却拒绝」的差异。
func planVcnSubnetCidrs(cidrBlock string) (string, string, error) {
	vcnPrefix, err := parseVcnIpv4Cidr(cidrBlock)
	if err != nil {
		return "", "", err
	}
	subnetCidr, err := FreeSubnetIpv4Cidr([]string{vcnPrefix.String()}, nil, defaultSubnetIpv4PrefixLen)
	if err != nil {
		return "", "", fmt.Errorf("无法为子网分配 IPv4 网段: %w", err)
	}
	subnetPrefix, err := netip.ParsePrefix(subnetCidr)
	if err != nil {
		return "", "", fmt.Errorf("子网 CIDR 格式不正确: %w", err)
	}
	if err := ensureDistinctSubnetCidr([]string{vcnPrefix.String()}, subnetPrefix.Masked().String()); err != nil {
		return "", "", err
	}
	return vcnPrefix.String(), subnetPrefix.Masked().String(), nil
}

// firstIpv4Prefix 返回第一个可用的 IPv4 前缀（已归一化为网络地址）。
func firstIpv4Prefix(cidrs []string) (netip.Prefix, error) {
	for _, cidr := range cidrs {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(cidr))
		if err != nil || !prefix.Addr().Is4() {
			continue
		}
		return prefix.Masked(), nil
	}
	return netip.Prefix{}, fmt.Errorf("VCN 未配置有效的 IPv4 网段")
}

func parseIpv4Prefixes(cidrs []string) []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(cidrs))
	for _, cidr := range cidrs {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(cidr))
		if err != nil || !prefix.Addr().Is4() {
			continue
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes
}

func prefixOverlapsAny(candidate netip.Prefix, used []netip.Prefix) bool {
	for _, prefix := range used {
		if candidate.Overlaps(prefix) {
			return true
		}
	}
	return false
}

// offsetIpv4 在 IPv4 地址上增加偏移量；调用方保证结果仍落在同一 VCN 网段内。
func offsetIpv4(base netip.Addr, offset uint32) netip.Addr {
	bytes := base.As4()
	value := binary.BigEndian.Uint32(bytes[:]) + offset
	var out [4]byte
	binary.BigEndian.PutUint32(out[:], value)
	return netip.AddrFrom4(out)
}
