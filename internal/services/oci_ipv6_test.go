package services

import (
	"testing"
)

func TestFreeSubnetIpv6Cidr(t *testing.T) {
	tests := []struct {
		name    string
		vcn     []string
		used    []string
		want    string
		wantErr bool
	}{
		{
			name: "first free /64 after reserved prefix",
			vcn:  []string{"2603:c024:1234:5600::/56"},
			want: "2603:c024:1234:5601::/64",
		},
		{
			name: "skip prefixes used by other subnets",
			vcn:  []string{"2603:c024:1234:5600::/56"},
			used: []string{"2603:c024:1234:5601::/64", "2603:c024:1234:5602::/64"},
			want: "2603:c024:1234:5603::/64",
		},
		{
			name: "ignore ipv4 and malformed used entries",
			vcn:  []string{"10.0.0.0/16", "2603:c024:1234:5600::/56"},
			used: []string{"10.0.0.0/16", "not-a-cidr"},
			want: "2603:c024:1234:5601::/64",
		},
		{
			name:    "no ipv6 space",
			vcn:     []string{"10.0.0.0/16"},
			wantErr: true,
		},
		{
			name:    "single /64 has no room for another subnet",
			vcn:     []string{"2603:c024:1234:5601::/64"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FreeSubnetIpv6Cidr(tt.vcn, tt.used)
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
