package services

import "testing"

func TestFreeSubnetIpv4Cidr(t *testing.T) {
	tests := []struct {
		name      string
		vcn       []string
		used      []string
		prefixLen int
		want      string
		wantErr   bool
	}{
		{
			name:      "first /24 of a /16",
			vcn:       []string{"10.0.0.0/16"},
			prefixLen: 24,
			want:      "10.0.0.0/24",
		},
		{
			name:      "skip used subnets",
			vcn:       []string{"10.0.0.0/16"},
			used:      []string{"10.0.0.0/24", "10.0.1.0/24"},
			prefixLen: 24,
			want:      "10.0.2.0/24",
		},
		{
			name:      "skip broader used prefix",
			vcn:       []string{"10.0.0.0/16"},
			used:      []string{"10.0.0.0/22"},
			prefixLen: 24,
			want:      "10.0.4.0/24",
		},
		{
			name:      "ignore ipv6 and malformed used entries",
			vcn:       []string{"10.0.0.0/16"},
			used:      []string{"2603:c024:1234:5600::/56", "not-a-cidr"},
			prefixLen: 24,
			want:      "10.0.0.0/24",
		},
		{
			name:      "pick ipv4 vcn block when ipv6 comes first",
			vcn:       []string{"2603:c024:1234:5600::/56", "172.16.0.0/16"},
			prefixLen: 24,
			want:      "172.16.0.0/24",
		},
		{
			name:      "normalize unmasked vcn cidr",
			vcn:       []string{"10.0.0.5/16"},
			prefixLen: 24,
			want:      "10.0.0.0/24",
		},
		{
			name:      "vcn /24 can only reuse the vcn cidr",
			vcn:       []string{"10.0.3.0/24"},
			prefixLen: 24,
			want:      "10.0.3.0/24",
		},
		{
			name:      "vcn longer than /24 uses vcn prefix length",
			vcn:       []string{"10.0.3.64/26"},
			prefixLen: 24,
			want:      "10.0.3.64/26",
		},
		{
			name:      "all /24 used",
			vcn:       []string{"10.0.0.0/24"},
			used:      []string{"10.0.0.0/24"},
			prefixLen: 24,
			wantErr:   true,
		},
		{
			name:      "no ipv4 vcn block",
			vcn:       []string{"2603:c024:1234:5600::/56"},
			prefixLen: 24,
			wantErr:   true,
		},
		{
			name:      "empty vcn",
			vcn:       nil,
			prefixLen: 24,
			wantErr:   true,
		},
		{
			name:      "invalid prefix length",
			vcn:       []string{"10.0.0.0/16"},
			prefixLen: 0,
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FreeSubnetIpv4Cidr(tt.vcn, tt.used, tt.prefixLen)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseVcnIpv4Cidr(t *testing.T) {
	tests := []struct {
		name    string
		cidr    string
		want    string
		wantErr bool
	}{
		{name: "valid /16", cidr: "10.0.0.0/16", want: "10.0.0.0/16"},
		{name: "valid /30", cidr: "10.0.0.0/30", want: "10.0.0.0/30"},
		{name: "trim spaces", cidr: " 10.1.0.0/16 ", want: "10.1.0.0/16"},
		{name: "ipv6 rejected", cidr: "2603:c024:1234::/56", wantErr: true},
		{name: "host bits rejected", cidr: "10.0.0.1/16", wantErr: true},
		{name: "too small", cidr: "10.0.0.0/15", wantErr: true},
		{name: "too large", cidr: "10.0.0.0/31", wantErr: true},
		{name: "garbage", cidr: "not-a-cidr", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseVcnIpv4Cidr(tt.cidr)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %s", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.String() != tt.want {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestEnsureDistinctSubnetCidr(t *testing.T) {
	tests := []struct {
		name       string
		vcn        []string
		subnetCidr string
		wantErr    bool
	}{
		{name: "subnet of /16", vcn: []string{"10.0.0.0/16"}, subnetCidr: "10.0.0.0/24"},
		{name: "vcn /24 exception", vcn: []string{"10.0.0.0/24"}, subnetCidr: "10.0.0.0/24"},
		{name: "vcn /25 exception", vcn: []string{"10.0.0.0/25"}, subnetCidr: "10.0.0.0/25"},
		{name: "vcn /30 exception", vcn: []string{"10.0.0.0/30"}, subnetCidr: "10.0.0.0/30"},
		{name: "smaller subnet inside /24 vcn", vcn: []string{"10.0.0.0/24"}, subnetCidr: "10.0.0.128/25"},
		{name: "subnet equals larger vcn", vcn: []string{"10.0.0.0/16"}, subnetCidr: "10.0.0.0/16", wantErr: true},
		{name: "subnet equals /23 vcn", vcn: []string{"10.0.0.0/23"}, subnetCidr: "10.0.0.0/23", wantErr: true},
		{name: "subnet broader than /24 vcn", vcn: []string{"10.0.0.0/24"}, subnetCidr: "10.0.0.0/23", wantErr: true},
		{name: "subnet outside vcn", vcn: []string{"10.0.0.0/16"}, subnetCidr: "10.1.0.0/24", wantErr: true},
		{name: "invalid subnet cidr", vcn: []string{"10.0.0.0/16"}, subnetCidr: "bad", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ensureDistinctSubnetCidr(tt.vcn, tt.subnetCidr)
			if tt.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestPlanVcnSubnetCidrs(t *testing.T) {
	tests := []struct {
		name       string
		cidr       string
		wantVcn    string
		wantSubnet string
		wantErr    bool
	}{
		{name: "/16 vcn gets first /24 subnet", cidr: "10.0.0.0/16", wantVcn: "10.0.0.0/16", wantSubnet: "10.0.0.0/24"},
		{name: "/24 vcn may reuse vcn as subnet", cidr: "10.0.3.0/24", wantVcn: "10.0.3.0/24", wantSubnet: "10.0.3.0/24"},
		{name: "/26 vcn may reuse vcn as subnet", cidr: "10.0.3.64/26", wantVcn: "10.0.3.64/26", wantSubnet: "10.0.3.64/26"},
		{name: "/30 vcn may reuse vcn as subnet", cidr: "10.0.3.0/30", wantVcn: "10.0.3.0/30", wantSubnet: "10.0.3.0/30"},
		{name: "invalid cidr", cidr: "10.0.0.0/31", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vcn, subnet, err := planVcnSubnetCidrs(tt.cidr)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got vcn=%q subnet=%q", vcn, subnet)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if vcn != tt.wantVcn || subnet != tt.wantSubnet {
				t.Fatalf("got vcn=%q subnet=%q, want vcn=%q subnet=%q", vcn, subnet, tt.wantVcn, tt.wantSubnet)
			}
		})
	}
}
