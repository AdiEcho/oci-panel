package services

import (
	"testing"

	"github.com/oracle/oci-go-sdk/v65/core"
)

func TestIsManagedVcn(t *testing.T) {
	tests := []struct {
		name string
		vcn  *core.Vcn
		want bool
	}{
		{name: "name prefix", vcn: &core.Vcn{DisplayName: stringPtr("oci-panel-vcn-123")}, want: true},
		{name: "exact managed name", vcn: &core.Vcn{DisplayName: stringPtr("oci-panel-vcn")}, want: true},
		{name: "managed freeform tag", vcn: &core.Vcn{DisplayName: stringPtr("my-vcn"), FreeformTags: map[string]string{managedVcnTagKey: "true"}}, want: true},
		{name: "external vcn", vcn: &core.Vcn{DisplayName: stringPtr("production-vcn"), FreeformTags: map[string]string{"team": "infra"}}, want: false},
		{name: "tag value not true", vcn: &core.Vcn{FreeformTags: map[string]string{managedVcnTagKey: "false"}}, want: false},
		{name: "nil vcn", vcn: nil, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isManagedVcn(tt.vcn); got != tt.want {
				t.Fatalf("isManagedVcn() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestShapeConfigReached(t *testing.T) {
	tests := []struct {
		name   string
		config *core.InstanceShapeConfig
		ocpus  float32
		memory float32
		want   bool
	}{
		{
			name:   "matches target",
			config: &core.InstanceShapeConfig{Ocpus: float32Ptr(2), MemoryInGBs: float32Ptr(12)},
			ocpus:  2,
			memory: 12,
			want:   true,
		},
		{
			name:   "old config",
			config: &core.InstanceShapeConfig{Ocpus: float32Ptr(1), MemoryInGBs: float32Ptr(6)},
			ocpus:  2,
			memory: 12,
			want:   false,
		},
		{
			name:   "nil config",
			config: nil,
			ocpus:  2,
			memory: 12,
			want:   false,
		},
		{
			name:   "missing memory",
			config: &core.InstanceShapeConfig{Ocpus: float32Ptr(2)},
			ocpus:  2,
			memory: 12,
			want:   false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shapeConfigReached(tt.config, tt.ocpus, tt.memory); got != tt.want {
				t.Fatalf("shapeConfigReached() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestVcnIpv4Cidrs(t *testing.T) {
	tests := []struct {
		name string
		vcn  *core.Vcn
		want []string
	}{
		{name: "cidr blocks", vcn: &core.Vcn{CidrBlocks: []string{"10.0.0.0/16"}}, want: []string{"10.0.0.0/16"}},
		{name: "fallback to deprecated field", vcn: &core.Vcn{CidrBlock: stringPtr("10.1.0.0/16")}, want: []string{"10.1.0.0/16"}},
		{name: "nil vcn", vcn: nil, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := vcnIpv4Cidrs(tt.vcn)
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Fatalf("got %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func float32Ptr(v float32) *float32 {
	return &v
}
