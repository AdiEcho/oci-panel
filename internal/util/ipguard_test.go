package util

import (
	"context"
	"net"
	"testing"
)

func TestIsBlockedTargetIP(t *testing.T) {
	tests := []struct {
		name string
		ip   string
		want bool
	}{
		{"nil", "", true},
		{"云元数据", "169.254.169.254", true},
		{"回环 IPv4", "127.0.0.1", true},
		{"回环 IPv6", "::1", true},
		{"RFC1918", "10.0.0.5", true},
		{"CGNAT", "100.64.0.1", true},
		{"ULA", "fd00::1", true},
		{"链路本地 IPv6", "fe80::1", true},
		{"未指定", "0.0.0.0", true},
		{"广播", "255.255.255.255", true},
		{"组播", "224.0.0.1", true},
		{"公网", "93.184.216.34", false},
		{"公网 IPv6", "2606:2800:220:1:248:1893:25c8:1946", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsBlockedTargetIP(net.ParseIP(tt.ip)); got != tt.want {
				t.Fatalf("IsBlockedTargetIP(%q) = %v, want %v", tt.ip, got, tt.want)
			}
		})
	}
}

func TestIsBlockedDialIP(t *testing.T) {
	tests := []struct {
		name string
		ip   string
		want bool
	}{
		{"nil", "", true},
		{"云元数据", "169.254.169.254", true},
		{"回环 IPv4 放行", "127.0.0.1", false},
		{"回环 IPv6 放行", "::1", false},
		{"RFC1918 放行", "10.0.0.5", false},
		{"CGNAT 放行", "100.64.0.1", false},
		{"未指定", "0.0.0.0", true},
		{"广播", "255.255.255.255", true},
		{"组播", "224.0.0.1", true},
		{"链路本地 IPv6", "fe80::1", true},
		{"公网", "93.184.216.34", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsBlockedDialIP(net.ParseIP(tt.ip)); got != tt.want {
				t.Fatalf("IsBlockedDialIP(%q) = %v, want %v", tt.ip, got, tt.want)
			}
		})
	}
}

func TestValidateTargetURL(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr bool
	}{
		{"云元数据地址", "http://169.254.169.254/opc/v2/instance/identity", "", true},
		{"回环地址", "http://127.0.0.1:8080/", "", true},
		{"RFC1918 地址", "http://10.0.0.5/", "", true},
		{"localhost 解析到回环", "http://localhost:6379", "", true},
		{"非 http 协议", "ftp://x", "", true},
		{"缺少主机", "http:///path", "", true},
		{"元数据主机名", "http://metadata.google.internal/computeMetadata/v1/", "", true},
		{"公网地址", " http://93.184.216.34/ ", "http://93.184.216.34/", false},
		{"空值保留默认", "", "", false},
		{"空白值保留默认", "   ", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ValidateTargetURL(tt.raw)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateTargetURL(%q) err = %v, wantErr %v", tt.raw, err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("ValidateTargetURL(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestValidateProxyHost(t *testing.T) {
	tests := []struct {
		name    string
		host    string
		wantErr bool
	}{
		{"云元数据地址", "169.254.169.254", true},
		{"回环地址放行", "127.0.0.1", false},
		{"RFC1918 放行", "10.0.0.5", false},
		{"公网地址", "93.184.216.34", false},
		{"localhost 放行", "localhost", false},
		{"空地址", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ValidateProxyHost(context.Background(), tt.host); (err != nil) != tt.wantErr {
				t.Fatalf("ValidateProxyHost(%q) err = %v, wantErr %v", tt.host, err, tt.wantErr)
			}
		})
	}
}
