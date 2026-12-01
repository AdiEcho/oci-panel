package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/oracle/oci-go-sdk/v65/core"
)

func TestSelectPrimaryPrivateIp(t *testing.T) {
	primary := true
	secondary := false
	tests := []struct {
		name  string
		items []core.PrivateIp
		want  string
	}{
		{
			name: "primary is not the first item",
			items: []core.PrivateIp{
				{Id: stringPtr("pip-secondary"), IsPrimary: &secondary},
				{Id: stringPtr("pip-primary"), IsPrimary: &primary},
			},
			want: "pip-primary",
		},
		{
			name:  "fallback to first item without primary flag",
			items: []core.PrivateIp{{Id: stringPtr("pip-first")}, {Id: stringPtr("pip-second")}},
			want:  "pip-first",
		},
		{
			name: "skip entries without id",
			items: []core.PrivateIp{
				{IsPrimary: &primary},
				{Id: stringPtr("pip-valid"), IsPrimary: &secondary},
			},
			want: "pip-valid",
		},
		{
			name:  "no usable private ip",
			items: []core.PrivateIp{{}, {Id: stringPtr("")}},
			want:  "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := selectPrimaryPrivateIp(tt.items)
			if tt.want == "" {
				if got != nil {
					t.Fatalf("got %q, want nil", *got.Id)
				}
				return
			}
			if got == nil || got.Id == nil || *got.Id != tt.want {
				t.Fatalf("got %+v, want id %q", got, tt.want)
			}
		})
	}
}

func TestResolveInstanceIpv6Strategy(t *testing.T) {
	tests := []struct {
		name        string
		vcn         *core.Vcn
		subnet      *core.Subnet
		wantPrepare bool
		wantPrefix  string
		wantErr     bool
	}{
		{
			name:        "managed vcn keeps full preparation even without ipv6",
			vcn:         &core.Vcn{DisplayName: stringPtr("oci-panel-vcn")},
			subnet:      &core.Subnet{},
			wantPrepare: true,
		},
		{
			name:        "managed vcn by tag",
			vcn:         &core.Vcn{FreeformTags: map[string]string{managedVcnTagKey: managedVcnTagValue}},
			subnet:      &core.Subnet{},
			wantPrepare: true,
		},
		{
			name:       "external vcn with complete ipv6 reuses prefix",
			vcn:        &core.Vcn{Ipv6CidrBlocks: []string{"2603:c024:1234:5600::/56"}},
			subnet:     &core.Subnet{Ipv6CidrBlocks: []string{"2603:c024:1234:5601::/64"}},
			wantPrefix: "2603:c024:1234:5601::/64",
		},
		{
			name:    "external vcn without vcn ipv6 is rejected",
			vcn:     &core.Vcn{},
			subnet:  &core.Subnet{Ipv6CidrBlocks: []string{"2603:c024:1234:5601::/64"}},
			wantErr: true,
		},
		{
			name:    "external vcn without subnet ipv6 is rejected",
			vcn:     &core.Vcn{Ipv6CidrBlocks: []string{"2603:c024:1234:5600::/56"}},
			subnet:  &core.Subnet{},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prepare, prefix, err := resolveInstanceIpv6Strategy(tt.vcn, tt.subnet)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				if !strings.Contains(err.Error(), "外部 VCN 未启用 IPv6") {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if prepare != tt.wantPrepare || prefix != tt.wantPrefix {
				t.Fatalf("prepare=%v prefix=%q, want prepare=%v prefix=%q", prepare, prefix, tt.wantPrepare, tt.wantPrefix)
			}
		})
	}
}

// fakePublicIPChangeClient 记录调用顺序，用于验证 compartment 解析失败时不会删除旧 IP。
type fakePublicIPChangeClient struct {
	calls       []string
	vnic        core.Vnic
	privateIP   core.PrivateIp
	publicIP    core.PublicIp
	subnet      core.Subnet
	subnetErr   error
	newIP       string
	deleteCalls int
	createCalls int
}

func (f *fakePublicIPChangeClient) record(name string) { f.calls = append(f.calls, name) }

func (f *fakePublicIPChangeClient) GetVnic(ctx context.Context, request core.GetVnicRequest) (core.GetVnicResponse, error) {
	f.record("GetVnic")
	return core.GetVnicResponse{Vnic: f.vnic}, nil
}

func (f *fakePublicIPChangeClient) ListPrivateIps(ctx context.Context, request core.ListPrivateIpsRequest) (core.ListPrivateIpsResponse, error) {
	f.record("ListPrivateIps")
	return core.ListPrivateIpsResponse{Items: []core.PrivateIp{f.privateIP}}, nil
}

func (f *fakePublicIPChangeClient) GetPrivateIp(ctx context.Context, request core.GetPrivateIpRequest) (core.GetPrivateIpResponse, error) {
	f.record("GetPrivateIp")
	return core.GetPrivateIpResponse{PrivateIp: f.privateIP}, nil
}

func (f *fakePublicIPChangeClient) GetPublicIpByIpAddress(ctx context.Context, request core.GetPublicIpByIpAddressRequest) (core.GetPublicIpByIpAddressResponse, error) {
	f.record("GetPublicIpByIpAddress")
	return core.GetPublicIpByIpAddressResponse{PublicIp: f.publicIP}, nil
}

func (f *fakePublicIPChangeClient) DeletePublicIp(ctx context.Context, request core.DeletePublicIpRequest) (core.DeletePublicIpResponse, error) {
	f.record("DeletePublicIp")
	f.deleteCalls++
	return core.DeletePublicIpResponse{}, nil
}

func (f *fakePublicIPChangeClient) GetSubnet(ctx context.Context, request core.GetSubnetRequest) (core.GetSubnetResponse, error) {
	f.record("GetSubnet")
	if f.subnetErr != nil {
		return core.GetSubnetResponse{}, f.subnetErr
	}
	return core.GetSubnetResponse{Subnet: f.subnet}, nil
}

func (f *fakePublicIPChangeClient) CreatePublicIp(ctx context.Context, request core.CreatePublicIpRequest) (core.CreatePublicIpResponse, error) {
	f.record("CreatePublicIp")
	f.createCalls++
	return core.CreatePublicIpResponse{PublicIp: core.PublicIp{IpAddress: &f.newIP}}, nil
}

func TestChangePublicIPResolvesCompartmentBeforeDelete(t *testing.T) {
	client := &fakePublicIPChangeClient{
		vnic:      core.Vnic{PublicIp: stringPtr("203.0.113.10")},
		privateIP: core.PrivateIp{Id: stringPtr("pip-1"), SubnetId: stringPtr("subnet-1")}, // 无 CompartmentId，必须回退子网
		publicIP:  core.PublicIp{Id: stringPtr("public-ip-1"), Lifetime: core.PublicIpLifetimeEphemeral},
		subnetErr: errors.New("subnet lookup failed"),
	}

	_, err := (&OCIService{}).changePublicIPWithClient(context.Background(), client, "vnic-1")
	if err == nil {
		t.Fatal("expected compartment resolution error")
	}
	if client.deleteCalls != 0 {
		t.Fatalf("old public IP must not be deleted on resolution failure, delete calls = %d", client.deleteCalls)
	}
	if client.createCalls != 0 {
		t.Fatalf("new public IP must not be created on resolution failure, create calls = %d", client.createCalls)
	}
	if len(client.calls) == 0 || client.calls[len(client.calls)-1] != "GetSubnet" {
		t.Fatalf("expected last call to be GetSubnet, got %v", client.calls)
	}
}

func TestChangePublicIPDeletesAfterCompartmentResolved(t *testing.T) {
	client := &fakePublicIPChangeClient{
		vnic:      core.Vnic{PublicIp: stringPtr("203.0.113.10")},
		privateIP: core.PrivateIp{Id: stringPtr("pip-1"), CompartmentId: stringPtr("compartment-1")},
		publicIP:  core.PublicIp{Id: stringPtr("public-ip-1"), Lifetime: core.PublicIpLifetimeEphemeral},
		newIP:     "198.51.100.20",
	}

	got, err := (&OCIService{}).changePublicIPWithClient(context.Background(), client, "vnic-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "198.51.100.20" {
		t.Fatalf("got %q, want new IP", got)
	}
	deleteIndex, createIndex := -1, -1
	for i, call := range client.calls {
		switch call {
		case "DeletePublicIp":
			deleteIndex = i
		case "CreatePublicIp":
			createIndex = i
		}
	}
	if deleteIndex < 0 || createIndex < 0 || deleteIndex > createIndex {
		t.Fatalf("expected DeletePublicIp before CreatePublicIp, calls = %v", client.calls)
	}
	if client.deleteCalls != 1 || client.createCalls != 1 {
		t.Fatalf("delete=%d create=%d, want 1/1", client.deleteCalls, client.createCalls)
	}
}
