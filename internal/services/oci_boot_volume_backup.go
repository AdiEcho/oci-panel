package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/adiecho/oci-panel/internal/models"
	"github.com/oracle/oci-go-sdk/v65/common"
	"github.com/oracle/oci-go-sdk/v65/core"
)

// oci_boot_volume_backup.go — 引导卷（系统盘）备份：列表、创建、删除、由备份恢复为新的引导卷。

func bootVolumeBackupInfo(backup core.BootVolumeBackup) models.BootVolumeBackupInfo {
	info := models.BootVolumeBackupInfo{
		ID:             stringValue(backup.Id),
		DisplayName:    stringValue(backup.DisplayName),
		LifecycleState: string(backup.LifecycleState),
		Type:           string(backup.Type),
		SourceType:     string(backup.SourceType),
		BootVolumeID:   stringValue(backup.BootVolumeId),
		CompartmentID:  stringValue(backup.CompartmentId),
		SourceBackupID: stringValue(backup.SourceBootVolumeBackupId),
	}
	if backup.SizeInGBs != nil {
		info.SizeInGBs = *backup.SizeInGBs
	}
	if backup.UniqueSizeInGBs != nil {
		info.UniqueSizeInGBs = *backup.UniqueSizeInGBs
	}
	if backup.TimeCreated != nil {
		info.TimeCreated = backup.TimeCreated.Format("2006-01-02 15:04:05")
	}
	if backup.ExpirationTime != nil {
		info.ExpirationTime = backup.ExpirationTime.Format("2006-01-02 15:04:05")
	}
	return info
}

// ListBootVolumeBackups 列出系统盘备份。bootVolumeID 为空时返回整个租户的备份。
func (s *OCIService) ListBootVolumeBackups(ctx context.Context, user *models.OciUser, bootVolumeID string) ([]models.BootVolumeBackupInfo, error) {
	client, err := s.GetBlockstorageClient(user)
	if err != nil {
		return nil, fmt.Errorf("获取块存储客户端失败: %w", err)
	}
	compartmentID := user.OciTenantID
	req := core.ListBootVolumeBackupsRequest{CompartmentId: &compartmentID}
	if strings.TrimSpace(bootVolumeID) != "" {
		req.BootVolumeId = &bootVolumeID
	}

	items, err := paginate(func(page *string) ([]core.BootVolumeBackup, *string, error) {
		req.Page = page
		resp, err := client.ListBootVolumeBackups(ctx, req)
		if err != nil {
			return nil, nil, err
		}
		return resp.Items, resp.OpcNextPage, nil
	})
	if err != nil {
		return nil, fmt.Errorf("获取系统盘备份列表失败: %w", err)
	}

	result := make([]models.BootVolumeBackupInfo, 0, len(items))
	for _, item := range items {
		if item.LifecycleState == core.BootVolumeBackupLifecycleStateTerminated || item.LifecycleState == core.BootVolumeBackupLifecycleStateTerminating {
			continue
		}
		result = append(result, bootVolumeBackupInfo(item))
	}
	return result, nil
}

// CreateBootVolumeBackup 创建系统盘备份，type 仅支持 FULL / INCREMENTAL。
func (s *OCIService) CreateBootVolumeBackup(ctx context.Context, user *models.OciUser, bootVolumeID, displayName, backupType string) (models.BootVolumeBackupInfo, error) {
	if strings.TrimSpace(bootVolumeID) == "" {
		return models.BootVolumeBackupInfo{}, fmt.Errorf("请选择需要备份的引导卷")
	}
	client, err := s.GetBlockstorageClient(user)
	if err != nil {
		return models.BootVolumeBackupInfo{}, fmt.Errorf("获取块存储客户端失败: %w", err)
	}

	details := core.CreateBootVolumeBackupDetails{BootVolumeId: &bootVolumeID}
	if name := strings.TrimSpace(displayName); name != "" {
		details.DisplayName = &name
	}
	if strings.EqualFold(strings.TrimSpace(backupType), "INCREMENTAL") {
		details.Type = core.CreateBootVolumeBackupDetailsTypeIncremental
	} else {
		details.Type = core.CreateBootVolumeBackupDetailsTypeFull
	}

	resp, err := client.CreateBootVolumeBackup(ctx, core.CreateBootVolumeBackupRequest{CreateBootVolumeBackupDetails: details})
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) {
			return models.BootVolumeBackupInfo{}, fmt.Errorf("创建系统盘备份失败: %s", svcErr.GetMessage())
		}
		return models.BootVolumeBackupInfo{}, fmt.Errorf("创建系统盘备份失败: %w", err)
	}
	return bootVolumeBackupInfo(resp.BootVolumeBackup), nil
}

// DeleteBootVolumeBackup 删除系统盘备份；备份仍被恢复中的引导卷引用时返回可读错误。
func (s *OCIService) DeleteBootVolumeBackup(ctx context.Context, user *models.OciUser, backupID string) error {
	if strings.TrimSpace(backupID) == "" {
		return fmt.Errorf("备份 ID 不能为空")
	}
	client, err := s.GetBlockstorageClient(user)
	if err != nil {
		return fmt.Errorf("获取块存储客户端失败: %w", err)
	}
	_, err = client.DeleteBootVolumeBackup(ctx, core.DeleteBootVolumeBackupRequest{BootVolumeBackupId: &backupID})
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) && svcErr.GetHTTPStatusCode() == 409 {
			return fmt.Errorf("备份正在被使用，暂时无法删除: %s", svcErr.GetMessage())
		}
		return fmt.Errorf("删除系统盘备份失败: %w", err)
	}
	return nil
}

// RestoreBootVolumeBackup 用备份创建一块新的引导卷。availabilityDomain 为空时从源引导卷推导。
func (s *OCIService) RestoreBootVolumeBackup(ctx context.Context, user *models.OciUser, backupID, displayName, availabilityDomain string) (models.VolumeInfo, error) {
	if strings.TrimSpace(backupID) == "" {
		return models.VolumeInfo{}, fmt.Errorf("备份 ID 不能为空")
	}
	client, err := s.GetBlockstorageClient(user)
	if err != nil {
		return models.VolumeInfo{}, fmt.Errorf("获取块存储客户端失败: %w", err)
	}

	if strings.TrimSpace(availabilityDomain) == "" {
		backupResp, err := client.GetBootVolumeBackup(ctx, core.GetBootVolumeBackupRequest{BootVolumeBackupId: &backupID})
		if err != nil {
			return models.VolumeInfo{}, fmt.Errorf("获取备份详情失败: %w", err)
		}
		if backupResp.BootVolumeId == nil || *backupResp.BootVolumeId == "" {
			return models.VolumeInfo{}, fmt.Errorf("源引导卷已不存在，请手动指定可用域")
		}
		volumeResp, err := client.GetBootVolume(ctx, core.GetBootVolumeRequest{BootVolumeId: backupResp.BootVolumeId})
		if err != nil {
			return models.VolumeInfo{}, fmt.Errorf("获取源引导卷失败，请手动指定可用域: %w", err)
		}
		if volumeResp.AvailabilityDomain == nil {
			return models.VolumeInfo{}, fmt.Errorf("源引导卷缺少可用域，请手动指定可用域")
		}
		availabilityDomain = *volumeResp.AvailabilityDomain
	}

	compartmentID := user.OciTenantID
	name := strings.TrimSpace(displayName)
	if name == "" {
		name = "restored-boot-volume-" + time.Now().Format("20060102-150405")
	}
	details := core.CreateBootVolumeDetails{
		CompartmentId:      &compartmentID,
		AvailabilityDomain: &availabilityDomain,
		DisplayName:        &name,
		SourceDetails:      core.BootVolumeSourceFromBootVolumeBackupDetails{Id: &backupID},
	}
	resp, err := client.CreateBootVolume(ctx, core.CreateBootVolumeRequest{CreateBootVolumeDetails: details})
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) {
			return models.VolumeInfo{}, fmt.Errorf("由备份创建引导卷失败: %s", svcErr.GetMessage())
		}
		return models.VolumeInfo{}, fmt.Errorf("由备份创建引导卷失败: %w", err)
	}

	info := models.VolumeInfo{
		ID:          stringValue(resp.Id),
		DisplayName: stringValue(resp.DisplayName),
		State:       string(resp.LifecycleState),
	}
	if resp.SizeInGBs != nil {
		info.SizeInGBs = *resp.SizeInGBs
	}
	if resp.VpusPerGB != nil {
		info.VpusPerGB = *resp.VpusPerGB
	}
	if resp.AvailabilityDomain != nil {
		info.AvailabilityDomain = *resp.AvailabilityDomain
	}
	if resp.TimeCreated != nil {
		info.CreateTime = resp.TimeCreated.Format("2006-01-02 15:04:05")
	}
	return info, nil
}
