package util

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

// ipguard.go — 代理测试的出站地址校验。
//
// 面板允许用户指定「测试地址」并由服务端发起请求，若不校验，用户可以把面板
// 当作 SSRF 跳板访问云元数据服务（169.254.169.254）或内网服务。
// 这里区分两类场景：
//   - 目标地址（target）：面板最终要访问的站点，内网/回环/元数据一律禁止；
//   - 拨号地址（dial）：自建 HTTP/SOCKS 代理常部署在 127.0.0.1 或局域网，
//     因此回环与 RFC1918 必须放行，但云元数据所在的链路本地段必须拦截。

const ipGuardResolveTimeout = 5 * time.Second

var (
	// 运营商级 NAT（CGNAT）段，云厂商内部服务常落在这里。
	cgnatCIDR = mustParseCIDR("100.64.0.0/10")
	// 0.0.0.0/8「本网络」段，不应作为出站目标。
	thisNetworkCIDR = mustParseCIDR("0.0.0.0/8")
)

func mustParseCIDR(raw string) *net.IPNet {
	_, network, err := net.ParseCIDR(raw)
	if err != nil {
		panic("ipguard: invalid CIDR " + raw)
	}
	return network
}

// IsBlockedTargetIP 判断目标地址是否禁止访问：
// 空值、回环、RFC1918 私网、fc00::/7 ULA、链路本地、CGNAT、未指定、
// 组播以及广播地址全部拦截。
func IsBlockedTargetIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		switch {
		case v4.IsLoopback(), v4.IsPrivate(), v4.IsLinkLocalUnicast(),
			v4.IsUnspecified(), v4.IsMulticast():
			return true
		case v4.Equal(net.IPv4bcast):
			return true
		case cgnatCIDR.Contains(v4), thisNetworkCIDR.Contains(v4):
			return true
		}
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	return false
}

// IsBlockedDialIP 判断代理拨号地址是否禁止：
// 只拦截空值、链路本地、未指定、组播与广播。
// 回环与 RFC1918 放行，因为自建 HTTP/SOCKS 代理通常就监听在 127.0.0.1
// 或局域网地址上；而云元数据服务位于 169.254.169.254（链路本地），必须拦截。
func IsBlockedDialIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		if v4.IsLinkLocalUnicast() || v4.IsUnspecified() || v4.IsMulticast() {
			return true
		}
		return v4.Equal(net.IPv4bcast)
	}
	return ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast()
}

// blockedTargetHosts 是云厂商元数据服务的固定主机名，解析前先按名称拦截。
var blockedTargetHosts = map[string]struct{}{
	"metadata":                 {},
	"metadata.google.internal": {},
	"instance-data":            {},
}

// ValidateTargetURL 校验代理测试的目标地址。
// 空字符串返回 ("", nil)，由调用方保留默认测试地址；校验通过返回去掉首尾空白的原始地址。
func ValidateTargetURL(raw string) (string, error) {
	target := strings.TrimSpace(raw)
	if target == "" {
		return "", nil
	}

	u, err := url.Parse(target)
	if err != nil {
		return "", fmt.Errorf("地址格式无效：%v", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("仅允许 http/https 协议")
	}

	host := u.Hostname()
	if host == "" {
		return "", fmt.Errorf("缺少目标主机")
	}
	if _, blocked := blockedTargetHosts[strings.ToLower(host)]; blocked {
		return "", fmt.Errorf("禁止访问云元数据服务")
	}

	if ip := net.ParseIP(host); ip != nil {
		if IsBlockedTargetIP(ip) {
			return "", fmt.Errorf("目标地址 %s 属于受限网段", host)
		}
		return target, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), ipGuardResolveTimeout)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		// 代理测试的域名由代理端解析（HTTP 代理收到绝对 URL 后自行出网），
		// 面板侧解析失败不代表目标非法，放行交由代理处理；已解析出的地址仍然校验。
		return target, nil
	}
	for _, addr := range addrs {
		if IsBlockedTargetIP(addr.IP) {
			return "", fmt.Errorf("目标域名 %s 解析到受限地址 %s", host, addr.IP)
		}
	}

	return target, nil
}

// ValidateProxyHost 校验代理拨号主机：解析结果中任一 IP 命中 IsBlockedDialIP 即拒绝。
// 回环与 RFC1918 允许，便于自建代理。
func ValidateProxyHost(ctx context.Context, host string) error {
	host = strings.TrimSpace(host)
	if host == "" {
		return fmt.Errorf("代理地址为空")
	}

	if ip := net.ParseIP(host); ip != nil {
		if IsBlockedDialIP(ip) {
			return fmt.Errorf("代理地址 %s 属于受限网段", host)
		}
		return nil
	}

	lookupCtx, cancel := context.WithTimeout(ctx, ipGuardResolveTimeout)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
	if err != nil {
		return fmt.Errorf("代理地址解析失败：%v", err)
	}
	for _, addr := range addrs {
		if IsBlockedDialIP(addr.IP) {
			return fmt.Errorf("代理地址 %s 解析到受限地址 %s", host, addr.IP)
		}
	}

	return nil
}
