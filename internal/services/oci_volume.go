package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/adiecho/oci-panel/internal/models"
	"github.com/oracle/oci-go-sdk/v65/common"
	"github.com/oracle/oci-go-sdk/v65/core"
)

func (s *OCIService) ListBootVolumes(ctx context.Context, user *models.OciUser, compartmentId string) ([]models.VolumeInfo, error) {
	client, err := s.GetBlockstorageClient(user)
	if err != nil {
		return nil, err
	}

	computeClient, err := s.GetComputeClient(user)
	if err != nil {
		return nil, err
	}

	// 全量分页：消除只取首页导致的引导卷截断。
	bootVolumes, err := paginate(func(page *string) ([]core.BootVolume, *string, error) {
		resp, err := client.ListBootVolumes(ctx, core.ListBootVolumesRequest{
			CompartmentId: &compartmentId,
			Page:          page,
		})
		if err != nil {
			return nil, nil, err
		}
		return resp.Items, resp.OpcNextPage, nil
	})
	if err != nil {
		return nil, err
	}

	volumes := make([]models.VolumeInfo, 0, len(bootVolumes))
	for _, bv := range bootVolumes {
		// 正在终止的卷已不可操作，不再展示，避免删除后仍以缓存形式残留。
		if bv.LifecycleState == core.BootVolumeLifecycleStateTerminating || bv.LifecycleState == core.BootVolumeLifecycleStateTerminated {
			continue
		}

		volume := models.VolumeInfo{
			ID:          *bv.Id,
			DisplayName: *bv.DisplayName,
			State:       string(bv.LifecycleState),
		}
		if bv.SizeInGBs != nil {
			volume.SizeInGBs = *bv.SizeInGBs
		}
		if bv.VpusPerGB != nil {
			volume.VpusPerGB = *bv.VpusPerGB
		}
		if bv.AvailabilityDomain != nil {
			volume.AvailabilityDomain = *bv.AvailabilityDomain
		}
		if bv.TimeCreated != nil {
			volume.CreateTime = bv.TimeCreated.Format("2006-01-02 15:04:05")
		}

		// 检查是否已附加到实例
		attachReq := core.ListBootVolumeAttachmentsRequest{
			CompartmentId:      &compartmentId,
			BootVolumeId:       bv.Id,
			AvailabilityDomain: bv.AvailabilityDomain,
		}
		attachResp, err := computeClient.ListBootVolumeAttachments(ctx, attachReq)
		if err == nil && len(attachResp.Items) > 0 {
			volume.Attached = true
			if attachResp.Items[0].InstanceId != nil {
				// 获取实例名称
				instReq := core.GetInstanceRequest{InstanceId: attachResp.Items[0].InstanceId}
				instResp, err := computeClient.GetInstance(ctx, instReq)
				if err == nil && instResp.DisplayName != nil {
					volume.InstanceName = *instResp.DisplayName
				}
			}
		}

		volumes = append(volumes, volume)
	}

	return volumes, nil
}

// DeleteBootVolume 删除引导卷。OCI 删除是异步的，这里短暂等待卷离开 AVAILABLE，
// 保证调用方随后刷新列表时不会再次读到已被删除的卷。
func (s *OCIService) DeleteBootVolume(ctx context.Context, user *models.OciUser, bootVolumeId string) error {
	client, err := s.GetBlockstorageClient(user)
	if err != nil {
		return fmt.Errorf("failed to get blockstorage client: %w", err)
	}

	_, err = client.DeleteBootVolume(ctx, core.DeleteBootVolumeRequest{BootVolumeId: &bootVolumeId})
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) && svcErr.GetHTTPStatusCode() == 409 {
			return fmt.Errorf("引导卷仍被实例或备份占用，无法删除: %s", svcErr.GetMessage())
		}
		return fmt.Errorf("failed to delete boot volume: %w", err)
	}

	// 删除请求已受理，最多等待 15 秒让状态离开 AVAILABLE；超时不算失败。
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		resp, getErr := client.GetBootVolume(ctx, core.GetBootVolumeRequest{BootVolumeId: &bootVolumeId})
		if getErr != nil {
			return nil // 404 表示已删除；其他错误也说明删除请求已提交，不再拦截成功返回
		}
		state := resp.LifecycleState
		if state == core.BootVolumeLifecycleStateTerminating || state == core.BootVolumeLifecycleStateTerminated {
			return nil
		}
		time.Sleep(1 * time.Second)
	}

	return nil
}
