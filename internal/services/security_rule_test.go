package services

import (
	"context"
	"errors"
	"testing"

	"github.com/oracle/oci-go-sdk/v65/core"
)

func TestNormalizeAllPortsProtocol(t *testing.T) {
	cases := []struct {
		protocol string
		min      int
		max      int
		want     string
	}{
		{protocol: "6", min: 1, max: 65535, want: "all"},
		{protocol: "17", min: 1, max: 65535, want: "all"},
		{protocol: "6", min: 0, max: 65535, want: "all"},
		{protocol: "6", min: 22, max: 22, want: "6"},
		{protocol: "6", min: 1, max: 65534, want: "6"},
		{protocol: "1", min: 1, max: 65535, want: "1"},
		{protocol: "all", min: 1, max: 65535, want: "all"},
	}
	for _, tc := range cases {
		if got := normalizeAllPortsProtocol(tc.protocol, tc.min, tc.max); got != tc.want {
			t.Fatalf("protocol=%s ports=%d-%d: got %q want %q", tc.protocol, tc.min, tc.max, got, tc.want)
		}
	}
}

// fakeSecurityListClient 模拟安全列表读写，用于验证真实使用的追加逻辑。
type fakeSecurityListClient struct {
	lists       map[string]core.SecurityList
	getErr      error
	updateErr   error
	getCalls    int
	updateCalls int
}

func (f *fakeSecurityListClient) GetSecurityList(_ context.Context, request core.GetSecurityListRequest) (core.GetSecurityListResponse, error) {
	f.getCalls++
	if f.getErr != nil {
		return core.GetSecurityListResponse{}, f.getErr
	}
	list, ok := f.lists[*request.SecurityListId]
	if !ok {
		return core.GetSecurityListResponse{}, errors.New("security list not found")
	}
	return core.GetSecurityListResponse{SecurityList: list}, nil
}

func (f *fakeSecurityListClient) UpdateSecurityList(_ context.Context, request core.UpdateSecurityListRequest) (core.UpdateSecurityListResponse, error) {
	f.updateCalls++
	if f.updateErr != nil {
		return core.UpdateSecurityListResponse{}, f.updateErr
	}
	list := f.lists[*request.SecurityListId]
	list.IngressSecurityRules = request.UpdateSecurityListDetails.IngressSecurityRules
	list.EgressSecurityRules = request.UpdateSecurityListDetails.EgressSecurityRules
	f.lists[*request.SecurityListId] = list
	return core.UpdateSecurityListResponse{SecurityList: list}, nil
}

func ingressAllProtocolSources(rules []core.IngressSecurityRule) map[string]int {
	counts := make(map[string]int)
	for _, rule := range rules {
		if rule.Source != nil && isAllProtocolRule(rule.Protocol) {
			counts[*rule.Source]++
		}
	}
	return counts
}

func egressAllProtocolDestinations(rules []core.EgressSecurityRule) map[string]int {
	counts := make(map[string]int)
	for _, rule := range rules {
		if rule.Destination != nil && isAllProtocolRule(rule.Protocol) {
			counts[*rule.Destination]++
		}
	}
	return counts
}

func TestEnsureSecurityListRulesForListAppendsAndPreserves(t *testing.T) {
	listID := "ocid1.securitylist.oc1..test"
	existingIngress := core.IngressSecurityRule{Protocol: stringPtr("6"), Source: stringPtr("10.0.0.0/8")}
	existingEgress := core.EgressSecurityRule{Protocol: stringPtr("6"), Destination: stringPtr("10.0.0.0/8")}
	client := &fakeSecurityListClient{lists: map[string]core.SecurityList{
		listID: {
			Id:                   &listID,
			IngressSecurityRules: []core.IngressSecurityRule{existingIngress},
			EgressSecurityRules:  []core.EgressSecurityRule{existingEgress},
		},
	}}
	service := &OCIService{}

	if err := service.ensureSecurityListRulesForList(context.Background(), client, &listID, true, true); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if client.updateCalls != 1 {
		t.Fatalf("update calls = %d, want 1", client.updateCalls)
	}
	list := client.lists[listID]
	if len(list.IngressSecurityRules) != 3 {
		t.Fatalf("ingress rules = %d, want 3", len(list.IngressSecurityRules))
	}
	if len(list.EgressSecurityRules) != 3 {
		t.Fatalf("egress rules = %d, want 3", len(list.EgressSecurityRules))
	}
	// 已有规则必须原样保留。
	if list.IngressSecurityRules[0].Source == nil || *list.IngressSecurityRules[0].Source != "10.0.0.0/8" {
		t.Fatalf("existing ingress rule was modified: %+v", list.IngressSecurityRules[0])
	}
	if list.EgressSecurityRules[0].Destination == nil || *list.EgressSecurityRules[0].Destination != "10.0.0.0/8" {
		t.Fatalf("existing egress rule was modified: %+v", list.EgressSecurityRules[0])
	}
	if got := ingressAllProtocolSources(list.IngressSecurityRules); got["0.0.0.0/0"] != 1 || got["::/0"] != 1 {
		t.Fatalf("ingress all-protocol rules = %v", got)
	}
	if got := egressAllProtocolDestinations(list.EgressSecurityRules); got["0.0.0.0/0"] != 1 || got["::/0"] != 1 {
		t.Fatalf("egress all-protocol rules = %v", got)
	}
	if _, exists := ingressAllProtocolSources(list.IngressSecurityRules)["10.0.0.0/16"]; exists {
		t.Fatal("hardcoded 10.0.0.0/16 rule must not be added")
	}

	// 幂等：第二次调用不再写回，也不会产生重复规则。
	if err := service.ensureSecurityListRulesForList(context.Background(), client, &listID, true, true); err != nil {
		t.Fatalf("second call error: %v", err)
	}
	if client.updateCalls != 1 {
		t.Fatalf("update calls after second run = %d, want 1", client.updateCalls)
	}
}

func TestEnsureSecurityListRulesForListIpv4Only(t *testing.T) {
	listID := "ocid1.securitylist.oc1..ipv4"
	client := &fakeSecurityListClient{lists: map[string]core.SecurityList{listID: {Id: &listID}}}
	service := &OCIService{}

	if err := service.ensureSecurityListRulesForList(context.Background(), client, &listID, true, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	list := client.lists[listID]
	if len(list.IngressSecurityRules) != 1 || list.IngressSecurityRules[0].Source == nil || *list.IngressSecurityRules[0].Source != "0.0.0.0/0" {
		t.Fatalf("unexpected ingress rules: %+v", list.IngressSecurityRules)
	}
	if len(list.EgressSecurityRules) != 1 || list.EgressSecurityRules[0].Destination == nil || *list.EgressSecurityRules[0].Destination != "0.0.0.0/0" {
		t.Fatalf("unexpected egress rules: %+v", list.EgressSecurityRules)
	}
}

func TestEnsureSecurityListRulesForListNoopCases(t *testing.T) {
	service := &OCIService{}
	client := &fakeSecurityListClient{lists: map[string]core.SecurityList{}}

	if err := service.ensureSecurityListRulesForList(context.Background(), client, nil, true, true); err != nil {
		t.Fatalf("nil security list id must be a no-op: %v", err)
	}
	empty := ""
	if err := service.ensureSecurityListRulesForList(context.Background(), client, &empty, true, true); err != nil {
		t.Fatalf("empty security list id must be a no-op: %v", err)
	}
	if client.getCalls != 0 || client.updateCalls != 0 {
		t.Fatalf("expected no API calls, got get=%d update=%d", client.getCalls, client.updateCalls)
	}

	listID := "ocid1.securitylist.oc1..none"
	client.lists[listID] = core.SecurityList{Id: &listID}
	if err := service.ensureSecurityListRulesForList(context.Background(), client, &listID, false, false); err != nil {
		t.Fatalf("no wanted rules must be a no-op: %v", err)
	}
	if client.updateCalls != 0 {
		t.Fatalf("update calls = %d, want 0", client.updateCalls)
	}
}

func TestEnsureSecurityListRulesForListErrors(t *testing.T) {
	service := &OCIService{}
	listID := "ocid1.securitylist.oc1..errors"

	getErr := errors.New("get failed")
	client := &fakeSecurityListClient{lists: map[string]core.SecurityList{}, getErr: getErr}
	if err := service.ensureSecurityListRulesForList(context.Background(), client, &listID, true, true); !errors.Is(err, getErr) {
		t.Fatalf("err = %v, want wrapped %v", err, getErr)
	}

	updateErr := errors.New("update failed")
	client = &fakeSecurityListClient{
		lists:     map[string]core.SecurityList{listID: {Id: &listID}},
		updateErr: updateErr,
	}
	if err := service.ensureSecurityListRulesForList(context.Background(), client, &listID, true, true); !errors.Is(err, updateErr) {
		t.Fatalf("err = %v, want wrapped %v", err, updateErr)
	}
}

func TestSecurityListIdsForSubnet(t *testing.T) {
	defaultList := "ocid1.securitylist.oc1..default"
	vcn := &core.Vcn{DefaultSecurityListId: &defaultList}

	subnetWithLists := &core.Subnet{SecurityListIds: []string{"list-a", "list-b"}}
	if got := securityListIdsForSubnet(vcn, subnetWithLists); len(got) != 2 || got[0] != "list-a" || got[1] != "list-b" {
		t.Fatalf("subnet security lists = %v, want [list-a list-b]", got)
	}
	if got := securityListIdsForSubnet(vcn, &core.Subnet{}); len(got) != 1 || got[0] != defaultList {
		t.Fatalf("fallback security lists = %v, want [%s]", got, defaultList)
	}
	if got := securityListIdsForSubnet(nil, nil); got != nil {
		t.Fatalf("nil vcn/subnet = %v, want nil", got)
	}
}
