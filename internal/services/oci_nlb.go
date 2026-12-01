package services

import (
	"context"
	"fmt"

	"github.com/adiecho/oci-panel/internal/models"
	"github.com/oracle/oci-go-sdk/v65/core"
)

// oci-panel 为受管网络负载均衡器打的 FreeformTag 标记。
// 删除操作只针对带这些标记、且实例标签匹配的 NLB，绝不误删租户内无关的负载均衡器。
const (
	nlbManagedTagKey     = "oci-panel-managed"
	nlbManagedTagValue   = "true"
	nlbInstanceTagKey    = "oci-panel-instance"
	nlbManagedNamePrefix = "oci-panel-nlb-"
)

// managedNlbFreeformTags 返回为指定实例创建 NLB 时应附加的 FreeformTags。
func managedNlbFreeformTags(instanceID string) map[string]string {
	return map[string]string{
		nlbManagedTagKey:  nlbManagedTagValue,
		nlbInstanceTagKey: instanceID,
	}
}

// isManagedNlbForInstance 判断某个网络负载均衡器是否由 oci-panel 为指定实例创建。
// 只有返回 true 的 NLB 才允许被自动删除。判定严格基于 FreeformTags：
// 必须同时满足「受管标记为 true」且「实例标签等于该实例」，从而即使同一租户/compartment
// 内存在其他实例的受管 NLB 或用户自建 NLB，也不会被误删。
func isManagedNlbForInstance(freeformTags map[string]string, instanceID string) bool {
	if freeformTags == nil {
		return false
	}
	if freeformTags[nlbManagedTagKey] != nlbManagedTagValue {
		return false
	}
	return freeformTags[nlbInstanceTagKey] == instanceID && instanceID != ""
}

// ReleaseSecurityRules 放行安全规则：对 VCN 内每个安全列表「追加」缺失的 all 协议
// 入站 0.0.0.0/0、::/0 与出站 0.0.0.0/0、::/0，绝不覆盖用户已有规则。
// 保留给管理员手动放行调用，500Mbps 自动流程不再调用，避免破坏用户安全列表。
func (s *OCIService) ReleaseSecurityRules(user *models.OciUser, vcnId string) error {
	ctx := context.Background()

	vnClient, err := s.GetVirtualNetworkClient(user)
	if err != nil {
		return fmt.Errorf("failed to get virtual network client: %w", err)
	}

	// 获取VCN
	vcnResp, err := vnClient.GetVcn(ctx, core.GetVcnRequest{VcnId: &vcnId})
	if err != nil {
		return fmt.Errorf("failed to get VCN: %w", err)
	}

	// 全量分页：VCN 的安全列表可能超过一页，漏掉会导致放行不完整。
	securityLists, err := paginate(func(page *string) ([]core.SecurityList, *string, error) {
		resp, err := vnClient.ListSecurityLists(ctx, core.ListSecurityListsRequest{
			CompartmentId: vcnResp.CompartmentId,
			VcnId:         &vcnId,
			Page:          page,
		})
		if err != nil {
			return nil, nil, err
		}
		return resp.Items, resp.OpcNextPage, nil
	})
	if err != nil {
		return fmt.Errorf("failed to list security lists: %w", err)
	}

	for i := range securityLists {
		securityList := &securityLists[i]
		if err := s.ensureSecurityListRulesForList(ctx, vnClient, securityList.Id, true, true); err != nil {
			return fmt.Errorf("放行安全列表 %s 失败: %w", derefString(securityList.DisplayName), err)
		}
	}

	return nil
}
