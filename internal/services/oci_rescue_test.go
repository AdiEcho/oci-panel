package services

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/oracle/oci-go-sdk/v65/core"
)

// TestAutoRescueStepLayout 验证 9 步状态机编号连续且与总步骤数一致：
// 顺序一旦被改动（例如把删除原卷放到挂载新卷之前），这个测试先失败。
func TestAutoRescueStepLayout(t *testing.T) {
	steps := []int{
		autoRescueStepStop,
		autoRescueStepBackup,
		autoRescueStepCreateVolume,
		autoRescueStepDetachOriginal,
		autoRescueStepAttachNew,
		autoRescueStepDeleteOriginal,
		autoRescueStepPreflight,
		autoRescueStepStart,
		autoRescueStepConfirmRunning,
	}
	if autoRescueTotalSteps != len(steps) {
		t.Fatalf("autoRescueTotalSteps = %d, want %d", autoRescueTotalSteps, len(steps))
	}
	for i, step := range steps {
		if step != i+1 {
			t.Errorf("steps[%d] = %d, want %d", i, step, i+1)
		}
	}
	if autoRescueStepConfirmRunning != autoRescueTotalSteps {
		t.Errorf("confirm-running step = %d, want final step %d", autoRescueStepConfirmRunning, autoRescueTotalSteps)
	}
	// 顺序约束：创建新卷 < 分离原卷 < 挂载新卷 < 删除原卷 < 确认 RUNNING。
	if !(autoRescueStepCreateVolume < autoRescueStepDetachOriginal &&
		autoRescueStepDetachOriginal < autoRescueStepAttachNew &&
		autoRescueStepAttachNew < autoRescueStepDeleteOriginal &&
		autoRescueStepDeleteOriginal < autoRescueStepConfirmRunning) {
		t.Fatal("state machine order broken: new volume must be created/attached before the original is deleted")
	}
}

// TestAutoRescuePollingBounds 验证轮询/重试参数有界且非零，避免固定 sleep 或无限循环。
func TestAutoRescuePollingBounds(t *testing.T) {
	if autoRescueMaxAttempts <= 0 || autoRescueMaxAttempts > 1000 {
		t.Errorf("autoRescueMaxAttempts = %d, want 1..1000", autoRescueMaxAttempts)
	}
	if autoRescueDetachAttempts <= 0 || autoRescueDetachAttempts > 100 {
		t.Errorf("autoRescueDetachAttempts = %d, want 1..100", autoRescueDetachAttempts)
	}
	if autoRescuePollInterval <= 0 || autoRescueDetachInterval <= 0 {
		t.Errorf("poll intervals must be positive, got %v / %v", autoRescuePollInterval, autoRescueDetachInterval)
	}
	if autoRescueTargetSizeGB <= 0 {
		t.Errorf("autoRescueTargetSizeGB = %d, want > 0", autoRescueTargetSizeGB)
	}
}

// TestAutoRescueStopSettled 验证关机轮询只在 STOPPED（成功）或 TERMINATING/TERMINATED（失败）时结束。
func TestAutoRescueStopSettled(t *testing.T) {
	cases := map[core.InstanceLifecycleStateEnum]bool{
		core.InstanceLifecycleStateStopped:     true,
		core.InstanceLifecycleStateTerminating: true,
		core.InstanceLifecycleStateTerminated:  true,
		core.InstanceLifecycleStateRunning:     false,
		core.InstanceLifecycleStateStopping:    false,
		core.InstanceLifecycleStateStarting:    false,
		"":                                     false,
	}
	for state, want := range cases {
		if got := autoRescueStopSettled(state); got != want {
			t.Errorf("autoRescueStopSettled(%q) = %v, want %v", state, got, want)
		}
	}
}

// TestAutoRescueRunningSettled 验证启动轮询不会在 STARTING 等中间状态提前结束。
func TestAutoRescueRunningSettled(t *testing.T) {
	cases := map[core.InstanceLifecycleStateEnum]bool{
		core.InstanceLifecycleStateRunning:     true,
		core.InstanceLifecycleStateTerminating: true,
		core.InstanceLifecycleStateTerminated:  true,
		core.InstanceLifecycleStateStarting:    false,
		core.InstanceLifecycleStateStopping:    false,
		core.InstanceLifecycleStateStopped:     false,
		"":                                     false,
	}
	for state, want := range cases {
		if got := autoRescueRunningSettled(state); got != want {
			t.Errorf("autoRescueRunningSettled(%q) = %v, want %v", state, got, want)
		}
	}
}

// TestAutoRescueCanContinueStart 验证启动请求报错后只有实例确实已在启动才继续。
func TestAutoRescueCanContinueStart(t *testing.T) {
	cases := map[core.InstanceLifecycleStateEnum]bool{
		core.InstanceLifecycleStateRunning:    true,
		core.InstanceLifecycleStateStarting:   true,
		core.InstanceLifecycleStateStopped:    false,
		core.InstanceLifecycleStateStopping:   false,
		core.InstanceLifecycleStateTerminated: false,
		"":                                    false,
	}
	for state, want := range cases {
		if got := autoRescueCanContinueStart(state); got != want {
			t.Errorf("autoRescueCanContinueStart(%q) = %v, want %v", state, got, want)
		}
	}
}

// TestAutoRescueVolumeSettled 验证新卷轮询会等待 PROVISIONING/RESTORING，并在 FAULTY/TERMINATED 时失败收尾。
func TestAutoRescueVolumeSettled(t *testing.T) {
	cases := map[core.BootVolumeLifecycleStateEnum]bool{
		core.BootVolumeLifecycleStateAvailable:    true,
		core.BootVolumeLifecycleStateFaulty:       true,
		core.BootVolumeLifecycleStateTerminated:   true,
		core.BootVolumeLifecycleStateProvisioning: false,
		core.BootVolumeLifecycleStateRestoring:    false,
		core.BootVolumeLifecycleStateTerminating:  false,
		"":                                        false,
	}
	for state, want := range cases {
		if got := autoRescueVolumeSettled(state); got != want {
			t.Errorf("autoRescueVolumeSettled(%q) = %v, want %v", state, got, want)
		}
	}
}

// TestAutoRescueBackupSettled 验证备份轮询等待 CREATING/REQUEST_RECEIVED，并在 FAULTY 时失败收尾。
func TestAutoRescueBackupSettled(t *testing.T) {
	cases := map[core.BootVolumeBackupLifecycleStateEnum]bool{
		core.BootVolumeBackupLifecycleStateAvailable:       true,
		core.BootVolumeBackupLifecycleStateFaulty:          true,
		core.BootVolumeBackupLifecycleStateTerminated:      true,
		core.BootVolumeBackupLifecycleStateCreating:        false,
		core.BootVolumeBackupLifecycleStateRequestReceived: false,
		core.BootVolumeBackupLifecycleStateTerminating:     false,
		"": false,
	}
	for state, want := range cases {
		if got := autoRescueBackupSettled(state); got != want {
			t.Errorf("autoRescueBackupSettled(%q) = %v, want %v", state, got, want)
		}
	}
}

// TestAutoRescueAttachmentSettled 验证附件轮询只在 ATTACHED/DETACHED 收尾，不会在 ATTACHING/DETACHING 提前结束。
func TestAutoRescueAttachmentSettled(t *testing.T) {
	cases := map[core.BootVolumeAttachmentLifecycleStateEnum]bool{
		core.BootVolumeAttachmentLifecycleStateAttached:  true,
		core.BootVolumeAttachmentLifecycleStateDetached:  true,
		core.BootVolumeAttachmentLifecycleStateAttaching: false,
		core.BootVolumeAttachmentLifecycleStateDetaching: false,
		"": false,
	}
	for state, want := range cases {
		if got := autoRescueAttachmentSettled(state); got != want {
			t.Errorf("autoRescueAttachmentSettled(%q) = %v, want %v", state, got, want)
		}
	}
}

// TestAutoRescueDetachWithRetrySucceedsAfterConflicts 验证 409 冲突会重试，成功后返回 nil。
func TestAutoRescueDetachWithRetrySucceedsAfterConflicts(t *testing.T) {
	calls := 0
	err := autoRescueDetachWithRetry(context.Background(), 5, 0, func() error {
		calls++
		if calls < 3 {
			return mockServiceError{statusCode: 409, code: "Conflict", message: "resource busy"}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 3 {
		t.Errorf("calls = %d, want 3", calls)
	}
}

// TestAutoRescueDetachWithRetryStopsOnNonConflict 验证非 409 错误立即返回，不做无意义重试。
func TestAutoRescueDetachWithRetryStopsOnNonConflict(t *testing.T) {
	calls := 0
	boom := errors.New("boom")
	err := autoRescueDetachWithRetry(context.Background(), 5, 0, func() error {
		calls++
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1", calls)
	}
}

// TestAutoRescueDetachWithRetryExhausts 验证冲突重试有上限并返回最后一次错误（不无限循环）。
func TestAutoRescueDetachWithRetryExhausts(t *testing.T) {
	calls := 0
	err := autoRescueDetachWithRetry(context.Background(), 4, 0, func() error {
		calls++
		return mockServiceError{statusCode: 409, code: "Conflict", message: "still attached"}
	})
	if err == nil {
		t.Fatal("expected error after exhausting retries")
	}
	if !strings.Contains(err.Error(), "still attached") {
		t.Errorf("error %q should wrap last conflict error", err.Error())
	}
	if calls != 4 {
		t.Errorf("calls = %d, want 4", calls)
	}
}

// TestAutoRescueDetachWithRetryHonorsCancellation 验证 ctx 取消会中断等待，不会卡死。
func TestAutoRescueDetachWithRetryHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	done := make(chan error, 1)
	go func() {
		done <- autoRescueDetachWithRetry(ctx, 30, time.Hour, func() error {
			calls++
			cancel() // 第一次调用后取消，重试前的等待必须响应取消
			return mockServiceError{statusCode: 409, code: "Conflict"}
		})
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected cancellation error")
		}
		if calls != 1 {
			t.Errorf("calls = %d, want 1", calls)
		}
	case <-time.After(time.Second):
		t.Fatal("cancellation did not interrupt detach retry wait")
	}
}

// TestAutoRescueStateLabel 验证空生命周期状态不会伪装成正常状态。
func TestAutoRescueStateLabel(t *testing.T) {
	if got := autoRescueStateLabel(core.InstanceLifecycleStateRunning); got != "RUNNING" {
		t.Errorf("label = %q, want RUNNING", got)
	}
	if got := autoRescueStateLabel(core.InstanceLifecycleStateEnum("")); got != "UNKNOWN" {
		t.Errorf("label = %q, want UNKNOWN", got)
	}
}

// TestAutoRescueWaitDetail 验证失败信息同时包含真实状态与最近一次查询错误。
func TestAutoRescueWaitDetail(t *testing.T) {
	detail := autoRescueWaitDetail("STARTING", "")
	if !strings.Contains(detail, "STARTING") || strings.Contains(detail, "错误") {
		t.Errorf("detail = %q, want state only", detail)
	}
	detail = autoRescueWaitDetail("UNKNOWN", "Unauthorized")
	if !strings.Contains(detail, "UNKNOWN") || !strings.Contains(detail, "Unauthorized") {
		t.Errorf("detail = %q, want state and error", detail)
	}
}
