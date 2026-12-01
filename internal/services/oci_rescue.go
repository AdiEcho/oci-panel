package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/adiecho/oci-panel/internal/models"
	"github.com/oracle/oci-go-sdk/v65/core"
)

// AutoRescueParams 自动救援参数
type AutoRescueParams struct {
	InstanceID       string
	InstanceName     string
	KeepBackupVolume bool
}

// AutoRescueProgress 自动救援进度
type AutoRescueProgress struct {
	Step        int    `json:"step"`
	TotalSteps  int    `json:"totalSteps"`
	Status      string `json:"status"`
	Message     string `json:"message"`
	PublicIP    string `json:"publicIp,omitempty"`
	SSHPassword string `json:"sshPassword,omitempty"`
}

// 自动救援状态机的步骤编号。顺序是硬约束：
// 新引导卷必须先创建并确认 AVAILABLE、原引导卷必须先分离并确认 DETACHED，
// 新引导卷 ATTACHED 之后才允许删除原引导卷，全部成功后才允许宣称救援成功。
const (
	autoRescueTotalSteps = 9

	autoRescueStepStop           = 1 // 关机并等待 STOPPED
	autoRescueStepBackup         = 2 // 备份原引导卷并等待 AVAILABLE
	autoRescueStepCreateVolume   = 3 // 从备份创建新引导卷并等待 AVAILABLE
	autoRescueStepDetachOriginal = 4 // 分离原引导卷并等待 DETACHED
	autoRescueStepAttachNew      = 5 // 挂载新引导卷并等待 ATTACHED
	autoRescueStepDeleteOriginal = 6 // 删除原引导卷（失败不阻断启动）
	autoRescueStepPreflight      = 7 // 启动前确认实例与新卷状态
	autoRescueStepStart          = 8 // 发送启动指令
	autoRescueStepConfirmRunning = 9 // 确认 RUNNING 后再删除备份并汇报最终结果
)

const (
	// 所有轮询都有上限：5s * 120 = 10 分钟，足以覆盖 OCI 引导卷/实例的状态切换，
	// 又不会像固定 sleep 或无限 for 那样挂死。
	autoRescuePollInterval = 5 * time.Second
	autoRescueMaxAttempts  = 120

	// 分离引导卷时遇到 409（附件仍被占用）的有限重试，避免"冲突即失败"或无限重试。
	autoRescueDetachAttempts = 12
	autoRescueDetachInterval = 5 * time.Second

	// 新引导卷目标容量（GB）。
	autoRescueTargetSizeGB = 47
)

// autoRescueStateLabel 把生命周期枚举转成可读状态；空值表示从未成功取到状态。
func autoRescueStateLabel[T ~string](state T) string {
	if state == "" {
		return "UNKNOWN"
	}
	return string(state)
}

// autoRescueWaitDetail 汇总轮询失败时的真实状态与最近一次查询错误，便于定位是"状态不对"还是"查询失败"。
func autoRescueWaitDetail(lastState, lastErr string) string {
	detail := "当前状态: " + lastState
	if lastErr != "" {
		detail += "；最近一次查询错误: " + lastErr
	}
	return detail
}

// autoRescueStopSettled 关机轮询的结束条件：STOPPED 为成功终态，TERMINATING/TERMINATED 为不可恢复失败。
func autoRescueStopSettled(state core.InstanceLifecycleStateEnum) bool {
	switch state {
	case core.InstanceLifecycleStateStopped,
		core.InstanceLifecycleStateTerminating,
		core.InstanceLifecycleStateTerminated:
		return true
	}
	return false
}

// autoRescueRunningSettled 启动/确认轮询的结束条件：RUNNING 为成功终态，TERMINATING/TERMINATED 为不可恢复失败。
// 其余状态（STARTING/PROVISIONING/STOPPED...）继续等待，由尝试次数上限兜底。
func autoRescueRunningSettled(state core.InstanceLifecycleStateEnum) bool {
	switch state {
	case core.InstanceLifecycleStateRunning,
		core.InstanceLifecycleStateTerminating,
		core.InstanceLifecycleStateTerminated:
		return true
	}
	return false
}

// autoRescueCanContinueStart 判断 InstanceAction(START) 返回错误后能否继续等待启动：
// 已经 RUNNING/STARTING 说明实例实际上正在启动（错误多为重复请求），可以继续；其余状态视为失败。
func autoRescueCanContinueStart(state core.InstanceLifecycleStateEnum) bool {
	return state == core.InstanceLifecycleStateRunning || state == core.InstanceLifecycleStateStarting
}

// autoRescueVolumeSettled 引导卷轮询的结束条件：AVAILABLE 可用，FAULTY/TERMINATED 失败终态。
func autoRescueVolumeSettled(state core.BootVolumeLifecycleStateEnum) bool {
	switch state {
	case core.BootVolumeLifecycleStateAvailable,
		core.BootVolumeLifecycleStateFaulty,
		core.BootVolumeLifecycleStateTerminated:
		return true
	}
	return false
}

// autoRescueBackupSettled 备份轮询的结束条件：AVAILABLE 可用，FAULTY/TERMINATED 失败终态。
func autoRescueBackupSettled(state core.BootVolumeBackupLifecycleStateEnum) bool {
	switch state {
	case core.BootVolumeBackupLifecycleStateAvailable,
		core.BootVolumeBackupLifecycleStateFaulty,
		core.BootVolumeBackupLifecycleStateTerminated:
		return true
	}
	return false
}

// autoRescueAttachmentSettled 引导卷附件轮询的结束条件：ATTACHED/DETACHED 都是稳定终态。
func autoRescueAttachmentSettled(state core.BootVolumeAttachmentLifecycleStateEnum) bool {
	return state == core.BootVolumeAttachmentLifecycleStateAttached ||
		state == core.BootVolumeAttachmentLifecycleStateDetached
}

// autoRescueDetachWithRetry 调用分离接口，遇到 409 冲突（附件仍被占用）时有限重试；
// 其他错误立即返回，重试耗尽返回最后一次错误。分离请求本身幂等，重试是安全的。
func autoRescueDetachWithRetry(ctx context.Context, attempts int, interval time.Duration, detach func() error) error {
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		if ctx.Err() != nil {
			if lastErr != nil {
				return fmt.Errorf("分离请求被取消（%v），最后一次错误: %w", ctx.Err(), lastErr)
			}
			return ctx.Err()
		}
		err := detach()
		if err == nil {
			return nil
		}
		lastErr = err
		if !isConflictError(err) {
			return err
		}
		if i+1 < attempts {
			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return fmt.Errorf("分离请求被取消（%v），最后一次错误: %w", ctx.Err(), lastErr)
			case <-timer.C:
			}
		}
	}
	return fmt.Errorf("分离引导卷在 %d 次冲突重试后仍失败: %w", attempts, lastErr)
}

// autoRescueAttachmentState 查询引导卷附件状态。404 表示附件已不存在，等价于 DETACHED；
// 否则 waitForState 会把"已分离"当成"尚未就绪"一直重试到超时。
func autoRescueAttachmentState(ctx context.Context, computeClient core.ComputeClient, attachmentID string) (core.BootVolumeAttachment, error) {
	resp, err := computeClient.GetBootVolumeAttachment(ctx, core.GetBootVolumeAttachmentRequest{
		BootVolumeAttachmentId: &attachmentID,
	})
	if err != nil {
		if isNotFoundError(err) {
			return core.BootVolumeAttachment{LifecycleState: core.BootVolumeAttachmentLifecycleStateDetached}, nil
		}
		return core.BootVolumeAttachment{}, err
	}
	return resp.BootVolumeAttachment, nil
}

// autoRescuePublicIP 尽力解析实例公网 IP。取不到 IP 不影响救援结果，但错误必须由调用方记录，
// 不能像旧实现那样静默丢弃。
func autoRescuePublicIP(ctx context.Context, computeClient core.ComputeClient, vnClient core.VirtualNetworkClient, instance *core.Instance) (string, error) {
	if instance.Id == nil || instance.CompartmentId == nil {
		return "", errors.New("实例缺少 id/compartmentId，无法查询公网 IP")
	}
	attachments, err := paginate(func(page *string) ([]core.VnicAttachment, *string, error) {
		resp, err := computeClient.ListVnicAttachments(ctx, core.ListVnicAttachmentsRequest{
			CompartmentId: instance.CompartmentId,
			InstanceId:    instance.Id,
			Page:          page,
		})
		if err != nil {
			return nil, nil, err
		}
		return resp.Items, resp.OpcNextPage, nil
	})
	if err != nil {
		return "", fmt.Errorf("列出实例 VNIC 附件失败: %w", err)
	}
	for _, attachment := range attachments {
		if attachment.VnicId == nil {
			continue
		}
		if attachment.LifecycleState != core.VnicAttachmentLifecycleStateAttached {
			continue
		}
		vnicResp, err := vnClient.GetVnic(ctx, core.GetVnicRequest{VnicId: attachment.VnicId})
		if err != nil {
			return "", fmt.Errorf("查询 VNIC %s 失败: %w", *attachment.VnicId, err)
		}
		if vnicResp.PublicIp != nil && *vnicResp.PublicIp != "" {
			return *vnicResp.PublicIp, nil
		}
	}
	return "", nil
}

// AutoRescue 自动救援/缩小硬盘（9 步状态机）。
//
// 失败语义：
//   - 任何早期失败都保留原引导卷与备份，只在进度与返回值里如实报告状态；
//   - 新卷已创建但还没挂上（步骤 3/4/5 失败）时，尽力清理新卷（分离后删除），并把清理结果写进错误；
//   - 新卷已 ATTACHED 后启动失败时保留新卷与备份，原引导卷不再回滚，错误里说明；
//   - 只有实例确认 RUNNING 后才会删除备份（KeepBackupVolume=false）。
func (s *OCIService) AutoRescue(user *models.OciUser, params AutoRescueParams, progressChan chan<- AutoRescueProgress) error {
	ctx := context.Background()

	computeClient, err := s.GetComputeClient(user)
	if err != nil {
		return fmt.Errorf("failed to get compute client: %w", err)
	}

	blockClient, err := s.GetBlockstorageClient(user)
	if err != nil {
		return fmt.Errorf("failed to get blockstorage client: %w", err)
	}

	vnClient, err := s.GetVirtualNetworkClient(user)
	if err != nil {
		return fmt.Errorf("failed to get virtual network client: %w", err)
	}

	sendProgress := func(step int, status, message string) {
		if progressChan != nil {
			progressChan <- AutoRescueProgress{
				Step:       step,
				TotalSteps: autoRescueTotalSteps,
				Status:     status,
				Message:    message,
			}
		}
	}

	// warnings 收敛"不阻断主流程但必须如实上报"的错误（删除原卷/备份失败、回滚失败等）。
	var warnings []string
	recordWarning := func(format string, args ...any) string {
		msg := fmt.Sprintf(format, args...)
		warnings = append(warnings, msg)
		return msg
	}
	withWarnings := func(msg string) string {
		if len(warnings) == 0 {
			return msg
		}
		return msg + "；附加信息: " + strings.Join(warnings, "；")
	}
	// fail 是唯一的失败出口：进度里写 failed，返回值带上全部附加信息，绝不返回 nil 假装成功。
	fail := func(step int, format string, args ...any) error {
		msg := withWarnings(fmt.Sprintf(format, args...))
		sendProgress(step, "failed", msg)
		return errors.New(msg)
	}

	// 获取实例信息
	instance, err := s.GetInstanceById(user, params.InstanceID)
	if err != nil {
		return fail(autoRescueStepStop, "获取实例信息失败: %v", err)
	}
	if instance.Id == nil || instance.CompartmentId == nil || instance.AvailabilityDomain == nil {
		return fail(autoRescueStepStop, "实例信息不完整（缺少 id/compartmentId/availabilityDomain），无法继续救援")
	}

	// 获取原引导卷
	bootVolume, err := s.GetBootVolumeByInstanceId(user, params.InstanceID)
	if err != nil {
		return fail(autoRescueStepStop, "获取原引导卷失败: %v", err)
	}
	if bootVolume.Id == nil {
		return fail(autoRescueStepStop, "原引导卷缺少 OCID，无法继续救援")
	}
	originalBootVolumeID := *bootVolume.Id

	// newVolumeID/newAttachmentID 由回滚逻辑共享：一旦新卷创建成功就记住它的 OCID，
	// 一旦发起挂载就记住附件 OCID，失败清理时先分离再删除。
	newVolumeID := ""
	newAttachmentID := ""
	cleanupNewVolume := func() {
		if newVolumeID == "" {
			return
		}
		volumeID := newVolumeID
		if newAttachmentID != "" {
			attachmentID := newAttachmentID
			if err := autoRescueDetachWithRetry(ctx, autoRescueDetachAttempts, autoRescueDetachInterval, func() error {
				_, err := computeClient.DetachBootVolume(ctx, core.DetachBootVolumeRequest{BootVolumeAttachmentId: &attachmentID})
				return err
			}); err != nil && !isNotFoundError(err) {
				recordWarning("回滚：分离新引导卷附件 %s 失败: %v", attachmentID, err)
			}
			_, detached := waitForState(ctx, autoRescueMaxAttempts, autoRescuePollInterval,
				func() (core.BootVolumeAttachment, error) {
					return autoRescueAttachmentState(ctx, computeClient, attachmentID)
				},
				func(attachment core.BootVolumeAttachment) bool {
					return attachment.LifecycleState == core.BootVolumeAttachmentLifecycleStateDetached
				})
			if !detached {
				recordWarning("回滚：新引导卷附件 %s 未在超时内分离", attachmentID)
			}
		}
		if _, err := blockClient.DeleteBootVolume(ctx, core.DeleteBootVolumeRequest{BootVolumeId: &volumeID}); err != nil {
			if !isNotFoundError(err) {
				recordWarning("回滚：删除新引导卷 %s 失败: %v（需人工清理）", volumeID, err)
			}
			return
		}
		if !waitForDeleted(ctx, autoRescueMaxAttempts, autoRescuePollInterval,
			func() (core.BootVolume, error) {
				resp, err := blockClient.GetBootVolume(ctx, core.GetBootVolumeRequest{BootVolumeId: &volumeID})
				if err != nil {
					return core.BootVolume{}, err
				}
				return resp.BootVolume, nil
			},
			func(volume core.BootVolume) bool {
				return volume.LifecycleState == core.BootVolumeLifecycleStateTerminated
			}) {
			recordWarning("回滚：新引导卷 %s 已提交删除但未确认删除完成", volumeID)
		}
	}

	// Step 1: 关机，并轮询确认 STOPPED
	sendProgress(autoRescueStepStop, "running", "正在关机...")
	instResp, err := computeClient.GetInstance(ctx, core.GetInstanceRequest{InstanceId: instance.Id})
	if err != nil {
		return fail(autoRescueStepStop, "获取实例状态失败: %v", err)
	}
	if instResp.LifecycleState == core.InstanceLifecycleStateTerminated {
		return fail(autoRescueStepStop, "实例已处于 TERMINATED 状态，无法救援")
	}
	if instResp.LifecycleState != core.InstanceLifecycleStateStopped {
		if _, err := computeClient.InstanceAction(ctx, core.InstanceActionRequest{
			InstanceId: instance.Id,
			Action:     core.InstanceActionActionStop,
		}); err != nil {
			return fail(autoRescueStepStop, "关机失败: %v", err)
		}
	}
	var stopErr error
	stoppedInst, stopSettled := waitForState(ctx, autoRescueMaxAttempts, autoRescuePollInterval,
		func() (core.Instance, error) {
			resp, err := computeClient.GetInstance(ctx, core.GetInstanceRequest{InstanceId: instance.Id})
			if err != nil {
				stopErr = err
			}
			return resp.Instance, err
		},
		func(inst core.Instance) bool { return autoRescueStopSettled(inst.LifecycleState) })
	if !stopSettled || stoppedInst.LifecycleState != core.InstanceLifecycleStateStopped {
		return fail(autoRescueStepStop, "实例未能进入 STOPPED（%s）",
			autoRescueWaitDetail(autoRescueStateLabel(stoppedInst.LifecycleState), autoRescueErrorText(stopErr)))
	}
	sendProgress(autoRescueStepStop, "completed", "关机成功")

	// Step 2: 备份原引导卷，并轮询确认备份 AVAILABLE
	// 先确认原卷处于 AVAILABLE，避免在卷不可用时创建备份。
	var volumeProbeErr error
	volumeProbe, volumeSettled := waitForState(ctx, autoRescueMaxAttempts, autoRescuePollInterval,
		func() (core.BootVolume, error) {
			resp, err := blockClient.GetBootVolume(ctx, core.GetBootVolumeRequest{BootVolumeId: &originalBootVolumeID})
			if err != nil {
				volumeProbeErr = err
			}
			return resp.BootVolume, err
		},
		func(volume core.BootVolume) bool { return autoRescueVolumeSettled(volume.LifecycleState) })
	if !volumeSettled || volumeProbe.LifecycleState != core.BootVolumeLifecycleStateAvailable {
		return fail(autoRescueStepBackup, "原引导卷未处于 AVAILABLE（%s）",
			autoRescueWaitDetail(autoRescueStateLabel(volumeProbe.LifecycleState), autoRescueErrorText(volumeProbeErr)))
	}

	sendProgress(autoRescueStepBackup, "running", "正在备份原引导卷...")
	backupName := "Old-BootVolume-Backup"
	backupResp, err := blockClient.CreateBootVolumeBackup(ctx, core.CreateBootVolumeBackupRequest{
		CreateBootVolumeBackupDetails: core.CreateBootVolumeBackupDetails{
			BootVolumeId: &originalBootVolumeID,
			DisplayName:  &backupName,
			Type:         core.CreateBootVolumeBackupDetailsTypeFull,
		},
	})
	if err != nil {
		return fail(autoRescueStepBackup, "创建引导卷备份失败: %v", err)
	}
	if backupResp.Id == nil {
		return fail(autoRescueStepBackup, "创建引导卷备份未返回 OCID，无法继续救援")
	}
	backupID := *backupResp.Id

	var backupPollErr error
	backupState, backupSettled := waitForState(ctx, autoRescueMaxAttempts, autoRescuePollInterval,
		func() (core.BootVolumeBackup, error) {
			resp, err := blockClient.GetBootVolumeBackup(ctx, core.GetBootVolumeBackupRequest{BootVolumeBackupId: &backupID})
			if err != nil {
				backupPollErr = err
			}
			return resp.BootVolumeBackup, err
		},
		func(backup core.BootVolumeBackup) bool { return autoRescueBackupSettled(backup.LifecycleState) })
	if !backupSettled || backupState.LifecycleState != core.BootVolumeBackupLifecycleStateAvailable {
		return fail(autoRescueStepBackup, "引导卷备份 %s 未就绪（%s），原引导卷未被改动",
			backupID, autoRescueWaitDetail(autoRescueStateLabel(backupState.LifecycleState), autoRescueErrorText(backupPollErr)))
	}
	sendProgress(autoRescueStepBackup, "completed", "备份原引导卷成功")

	// Step 3: 从备份创建新引导卷，并轮询确认 AVAILABLE。此步骤失败时原盘完全未动。
	sendProgress(autoRescueStepCreateVolume, "running", "正在从备份创建47GB新引导卷...")
	newVolumeName := "Restored-Boot-Volume-47GB"
	sizeInGBs := int64(autoRescueTargetSizeGB)
	newVolumeResp, err := blockClient.CreateBootVolume(ctx, core.CreateBootVolumeRequest{
		CreateBootVolumeDetails: core.CreateBootVolumeDetails{
			CompartmentId:      instance.CompartmentId,
			AvailabilityDomain: instance.AvailabilityDomain,
			DisplayName:        &newVolumeName,
			SizeInGBs:          &sizeInGBs,
			SourceDetails: core.BootVolumeSourceFromBootVolumeBackupDetails{
				Id: &backupID,
			},
		},
	})
	if err != nil {
		return fail(autoRescueStepCreateVolume, "从备份创建新引导卷失败: %v（原引导卷与备份均未改动）", err)
	}
	if newVolumeResp.Id == nil {
		return fail(autoRescueStepCreateVolume, "创建新引导卷未返回 OCID，无法继续救援（原引导卷与备份均未改动）")
	}
	newVolumeID = *newVolumeResp.Id

	var newVolumePollErr error
	newVolumeState, newVolumeSettled := waitForState(ctx, autoRescueMaxAttempts, autoRescuePollInterval,
		func() (core.BootVolume, error) {
			resp, err := blockClient.GetBootVolume(ctx, core.GetBootVolumeRequest{BootVolumeId: &newVolumeID})
			if err != nil {
				newVolumePollErr = err
			}
			return resp.BootVolume, err
		},
		func(volume core.BootVolume) bool { return autoRescueVolumeSettled(volume.LifecycleState) })
	if !newVolumeSettled || newVolumeState.LifecycleState != core.BootVolumeLifecycleStateAvailable {
		cleanupNewVolume()
		return fail(autoRescueStepCreateVolume, "新引导卷 %s 未就绪（%s），原引导卷未被改动",
			newVolumeID, autoRescueWaitDetail(autoRescueStateLabel(newVolumeState.LifecycleState), autoRescueErrorText(newVolumePollErr)))
	}
	sendProgress(autoRescueStepCreateVolume, "completed", "创建47GB引导卷成功")

	// Step 4: 分离原引导卷，并轮询确认 DETACHED。失败时清理新卷，原盘保留。
	sendProgress(autoRescueStepDetachOriginal, "running", "正在分离原引导卷...")
	attachments, err := paginate(func(page *string) ([]core.BootVolumeAttachment, *string, error) {
		resp, err := computeClient.ListBootVolumeAttachments(ctx, core.ListBootVolumeAttachmentsRequest{
			CompartmentId:      instance.CompartmentId,
			AvailabilityDomain: instance.AvailabilityDomain,
			InstanceId:         instance.Id,
			Page:               page,
		})
		if err != nil {
			return nil, nil, err
		}
		return resp.Items, resp.OpcNextPage, nil
	})
	if err != nil {
		cleanupNewVolume()
		return fail(autoRescueStepDetachOriginal, "列出引导卷附件失败: %v（原引导卷未被删除）", err)
	}
	originalAttachmentID := ""
	for _, attachment := range attachments {
		if attachment.BootVolumeId != nil && *attachment.BootVolumeId == originalBootVolumeID && attachment.Id != nil {
			originalAttachmentID = *attachment.Id
			break
		}
	}
	if originalAttachmentID == "" {
		cleanupNewVolume()
		return fail(autoRescueStepDetachOriginal, "未找到原引导卷 %s 的附件记录（原引导卷未被删除）", originalBootVolumeID)
	}

	if err := autoRescueDetachWithRetry(ctx, autoRescueDetachAttempts, autoRescueDetachInterval, func() error {
		_, err := computeClient.DetachBootVolume(ctx, core.DetachBootVolumeRequest{
			BootVolumeAttachmentId: &originalAttachmentID,
		})
		return err
	}); err != nil {
		cleanupNewVolume()
		return fail(autoRescueStepDetachOriginal, "分离原引导卷失败: %v（原引导卷未被删除，可在实例上重新挂载）", err)
	}

	var detachPollErr error
	detachState, detached := waitForState(ctx, autoRescueMaxAttempts, autoRescuePollInterval,
		func() (core.BootVolumeAttachment, error) {
			attachment, err := autoRescueAttachmentState(ctx, computeClient, originalAttachmentID)
			if err != nil {
				detachPollErr = err
			}
			return attachment, err
		},
		func(attachment core.BootVolumeAttachment) bool {
			return autoRescueAttachmentSettled(attachment.LifecycleState)
		})
	if !detached || detachState.LifecycleState != core.BootVolumeAttachmentLifecycleStateDetached {
		cleanupNewVolume()
		return fail(autoRescueStepDetachOriginal, "原引导卷未进入 DETACHED（%s）；原引导卷未被删除，可在实例上重新挂载",
			autoRescueWaitDetail(autoRescueStateLabel(detachState.LifecycleState), autoRescueErrorText(detachPollErr)))
	}
	sendProgress(autoRescueStepDetachOriginal, "completed", "分离原引导卷成功")

	// Step 5: 挂载新引导卷，并轮询确认 ATTACHED。失败时先分离再删除新卷，原盘保留。
	sendProgress(autoRescueStepAttachNew, "running", "正在挂载新引导卷...")
	attachName := "New-Boot-Volume"
	attachResp, err := computeClient.AttachBootVolume(ctx, core.AttachBootVolumeRequest{
		AttachBootVolumeDetails: core.AttachBootVolumeDetails{
			BootVolumeId: &newVolumeID,
			InstanceId:   instance.Id,
			DisplayName:  &attachName,
		},
	})
	if err != nil {
		cleanupNewVolume()
		return fail(autoRescueStepAttachNew, "挂载新引导卷失败: %v（原引导卷未被删除，可在实例上重新挂载）", err)
	}
	if attachResp.Id == nil {
		cleanupNewVolume()
		return fail(autoRescueStepAttachNew, "挂载新引导卷未返回附件 OCID（原引导卷未被删除，可在实例上重新挂载）")
	}
	newAttachmentID = *attachResp.Id

	var attachPollErr error
	attachState, attached := waitForState(ctx, autoRescueMaxAttempts, autoRescuePollInterval,
		func() (core.BootVolumeAttachment, error) {
			attachment, err := autoRescueAttachmentState(ctx, computeClient, newAttachmentID)
			if err != nil {
				attachPollErr = err
			}
			return attachment, err
		},
		func(attachment core.BootVolumeAttachment) bool {
			return autoRescueAttachmentSettled(attachment.LifecycleState)
		})
	if !attached || attachState.LifecycleState != core.BootVolumeAttachmentLifecycleStateAttached {
		cleanupNewVolume()
		return fail(autoRescueStepAttachNew, "新引导卷未进入 ATTACHED（%s）；已回滚新卷，原引导卷未被删除，可在实例上重新挂载",
			autoRescueWaitDetail(autoRescueStateLabel(attachState.LifecycleState), autoRescueErrorText(attachPollErr)))
	}
	sendProgress(autoRescueStepAttachNew, "completed", "挂载新引导卷成功")

	// Step 6: 删除原引导卷。只有新卷 ATTACHED 后才执行；删除失败不阻断启动，
	// 但错误会写入进度（warning）并且随最终消息/返回值上报。
	sendProgress(autoRescueStepDeleteOriginal, "running", "正在删除原引导卷...")
	if _, err := blockClient.DeleteBootVolume(ctx, core.DeleteBootVolumeRequest{BootVolumeId: &originalBootVolumeID}); err != nil {
		if isNotFoundError(err) {
			sendProgress(autoRescueStepDeleteOriginal, "completed", "原引导卷已不存在")
		} else {
			warn := recordWarning("删除原引导卷 %s 失败: %v", originalBootVolumeID, err)
			sendProgress(autoRescueStepDeleteOriginal, "warning", warn+"（不阻断启动，原引导卷保留）")
		}
	} else if !waitForDeleted(ctx, autoRescueMaxAttempts, autoRescuePollInterval,
		func() (core.BootVolume, error) {
			resp, err := blockClient.GetBootVolume(ctx, core.GetBootVolumeRequest{BootVolumeId: &originalBootVolumeID})
			if err != nil {
				return core.BootVolume{}, err
			}
			return resp.BootVolume, nil
		},
		func(volume core.BootVolume) bool {
			return volume.LifecycleState == core.BootVolumeLifecycleStateTerminated
		}) {
		warn := recordWarning("原引导卷 %s 已提交删除但未在超时内确认删除完成", originalBootVolumeID)
		sendProgress(autoRescueStepDeleteOriginal, "warning", warn+"（不阻断启动）")
	} else {
		sendProgress(autoRescueStepDeleteOriginal, "completed", "删除原引导卷成功")
	}

	// Step 7: 启动前确认实例仍处于可启动状态、新卷附件仍是 ATTACHED，
	// 避免并发操作（例如别人又挂了原盘）导致启动到错误配置上。
	sendProgress(autoRescueStepPreflight, "running", "正在确认实例与新引导卷状态...")
	preflightResp, err := computeClient.GetInstance(ctx, core.GetInstanceRequest{InstanceId: instance.Id})
	if err != nil {
		return fail(autoRescueStepPreflight, "启动前获取实例状态失败: %v；新引导卷已挂载并保留，原引导卷备份保留", err)
	}
	switch preflightResp.LifecycleState {
	case core.InstanceLifecycleStateTerminated, core.InstanceLifecycleStateTerminating:
		return fail(autoRescueStepPreflight, "实例在启动前进入 %s 状态，已停止救援；新引导卷与原引导卷备份保留",
			autoRescueStateLabel(preflightResp.LifecycleState))
	}
	preflightAttachment, err := autoRescueAttachmentState(ctx, computeClient, newAttachmentID)
	if err != nil {
		return fail(autoRescueStepPreflight, "启动前查询新引导卷附件失败: %v；新引导卷与原引导卷备份保留", err)
	}
	if preflightAttachment.LifecycleState != core.BootVolumeAttachmentLifecycleStateAttached {
		return fail(autoRescueStepPreflight, "启动前新引导卷附件状态异常: %s；新引导卷与原引导卷备份保留",
			autoRescueStateLabel(preflightAttachment.LifecycleState))
	}
	sendProgress(autoRescueStepPreflight, "completed", "实例与新引导卷状态确认完成")

	// Step 8: 启动实例。InstanceAction 的错误不允许丢弃。
	sendProgress(autoRescueStepStart, "running", "正在启动实例...")
	if _, err := computeClient.InstanceAction(ctx, core.InstanceActionRequest{
		InstanceId: instance.Id,
		Action:     core.InstanceActionActionStart,
	}); err != nil {
		// 请求报错仍要先确认实例是否其实已在启动（例如重复启动返回 IncorrectState/409）。
		current, getErr := computeClient.GetInstance(ctx, core.GetInstanceRequest{InstanceId: instance.Id})
		if getErr != nil {
			return fail(autoRescueStepStart, "启动实例失败: %v（查询实例状态也失败: %v）；新引导卷已挂载并保留，原引导卷备份保留", err, getErr)
		}
		if !autoRescueCanContinueStart(current.LifecycleState) {
			return fail(autoRescueStepStart, "启动实例失败: %v（%s）；新引导卷已挂载并保留，原引导卷备份保留",
				err, autoRescueWaitDetail(autoRescueStateLabel(current.LifecycleState), ""))
		}
		recordWarning("启动实例请求返回错误，但实例已处于 %s，继续等待 RUNNING: %v",
			autoRescueStateLabel(current.LifecycleState), err)
		sendProgress(autoRescueStepStart, "warning", "启动请求报错但实例已在启动，继续等待 RUNNING")
	} else {
		sendProgress(autoRescueStepStart, "completed", "已发送启动指令，等待实例进入 RUNNING")
	}

	// Step 9: 确认 RUNNING。只有确认 RUNNING 才算救援成功；否则如实上报真实状态。
	sendProgress(autoRescueStepConfirmRunning, "running", "正在等待实例进入 RUNNING...")
	var runningErr error
	runningInst, runningSettled := waitForState(ctx, autoRescueMaxAttempts, autoRescuePollInterval,
		func() (core.Instance, error) {
			resp, err := computeClient.GetInstance(ctx, core.GetInstanceRequest{InstanceId: instance.Id})
			if err != nil {
				runningErr = err
			}
			return resp.Instance, err
		},
		func(inst core.Instance) bool { return autoRescueRunningSettled(inst.LifecycleState) })
	if !runningSettled || runningInst.LifecycleState != core.InstanceLifecycleStateRunning {
		return fail(autoRescueStepConfirmRunning, "实例未能进入 RUNNING（%s）；新引导卷已挂载并保留，原引导卷备份保留",
			autoRescueWaitDetail(autoRescueStateLabel(runningInst.LifecycleState), autoRescueErrorText(runningErr)))
	}

	// 备份删除放在实例确认 RUNNING 之后：任何更早的失败都保留备份作为回滚保障。
	if params.KeepBackupVolume {
		sendProgress(autoRescueStepConfirmRunning, "skipped", "实例已进入 RUNNING，按设置保留原引导卷备份")
	} else {
		sendProgress(autoRescueStepConfirmRunning, "running", "实例已进入 RUNNING，正在删除原引导卷备份...")
		if _, err := blockClient.DeleteBootVolumeBackup(ctx, core.DeleteBootVolumeBackupRequest{
			BootVolumeBackupId: &backupID,
		}); err != nil {
			if isNotFoundError(err) {
				sendProgress(autoRescueStepConfirmRunning, "skipped", "原引导卷备份已不存在，跳过删除")
			} else {
				warn := recordWarning("删除原引导卷备份 %s 失败: %v", backupID, err)
				sendProgress(autoRescueStepConfirmRunning, "warning", warn+"（实例已 RUNNING，备份保留可手动清理）")
			}
		} else {
			sendProgress(autoRescueStepConfirmRunning, "completed", "删除原引导卷备份成功")
		}
	}

	// 公网 IP 只是附加信息：查询失败记录为 warning，不影响救援结果。
	publicIP := ""
	if ip, err := autoRescuePublicIP(ctx, computeClient, vnClient, instance); err != nil {
		recordWarning("获取实例公网 IP 失败: %v", err)
	} else {
		publicIP = ip
	}

	finalStatus := "completed"
	finalMessage := "实例救援成功，已进入 RUNNING"
	if len(warnings) > 0 {
		// 主流程成功但存在非致命问题：状态用 warning，消息里列出真实问题，不谎报全部完成。
		finalStatus = "warning"
		finalMessage = withWarnings("实例救援成功，已进入 RUNNING，但存在非致命问题")
	}
	if progressChan != nil {
		progressChan <- AutoRescueProgress{
			Step:       autoRescueStepConfirmRunning,
			TotalSteps: autoRescueTotalSteps,
			Status:     finalStatus,
			Message:    finalMessage,
			PublicIP:   publicIP,
		}
	}

	return nil
}

// autoRescueErrorText 把可能为 nil 的错误转成用于拼接消息的文本。
func autoRescueErrorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
