package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adiecho/oci-panel/internal/database"
	"github.com/adiecho/oci-panel/internal/models"
	"github.com/adiecho/oci-panel/internal/util"
	"github.com/google/uuid"
	"github.com/oracle/oci-go-sdk/v65/core"
)

const (
	SettingCacheEnabled  = "cache_enabled"
	SettingCacheInterval = "cache_interval"
)

type SchedulerService struct {
	ociService *OCIService
	stopChan   chan struct{}
	running    bool
	mutex      sync.Mutex
}

func NewSchedulerService(ociService *OCIService) *SchedulerService {
	return &SchedulerService{
		ociService: ociService,
		stopChan:   make(chan struct{}),
	}
}

func (s *SchedulerService) Start() {
	s.mutex.Lock()
	if s.running {
		s.mutex.Unlock()
		return
	}
	s.running = true
	s.stopChan = make(chan struct{})
	s.mutex.Unlock()

	go s.run()
	log.Println("Scheduler service started")
}

func (s *SchedulerService) Stop() {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if !s.running {
		return
	}
	close(s.stopChan)
	s.running = false
	log.Println("Scheduler service stopped")
}

func (s *SchedulerService) run() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopChan:
			return
		case <-ticker.C:
			s.checkAndRunTask()
		}
	}
}

func (s *SchedulerService) checkAndRunTask() {
	if !s.IsCacheEnabled() {
		return
	}

	interval := s.GetCacheInterval()
	if interval <= 0 {
		interval = 30
	}

	db := database.GetDB()
	var configs []models.OciUser
	db.Where("enabled = ?", true).Find(&configs)

	if len(configs) == 0 {
		return
	}

	now := time.Now()
	needUpdate := false

	for _, cfg := range configs {
		var cache models.OciConfigCache
		result := db.Where("config_id = ?", cfg.ID).First(&cache)
		if result.Error != nil || now.Sub(cache.UpdateTime).Minutes() >= float64(interval) {
			needUpdate = true
			break
		}
	}

	if needUpdate {
		go s.updateAllCaches(configs)
	}
}

func (s *SchedulerService) updateAllCaches(configs []models.OciUser) {
	enabled := make([]models.OciUser, 0, len(configs))
	for _, cfg := range configs {
		if cfg.Enabled {
			enabled = append(enabled, cfg)
		}
	}
	configs = enabled
	if len(configs) == 0 {
		return
	}

	rand.Shuffle(len(configs), func(i, j int) {
		configs[i], configs[j] = configs[j], configs[i]
	})

	semaphore := make(chan struct{}, 5)
	var wg sync.WaitGroup

	for _, cfg := range configs {
		wg.Add(1)
		semaphore <- struct{}{}

		go func(config models.OciUser) {
			defer wg.Done()
			defer func() { <-semaphore }()

			delay := time.Duration(1+rand.Intn(10)) * time.Second
			time.Sleep(delay)

			// 同步执行以保留并发上限（semaphore）；失败记录日志，不静默。
			if err := s.UpdateConfigCache(config.ID); err != nil {
				log.Printf("更新配置缓存失败 config=%s: %v", config.ID, err)
			}
		}(cfg)
	}

	wg.Wait()
	log.Println("All config caches updated")
}

// CacheRefreshError 汇总一次缓存刷新中各类资源的失败原因。
// 调用方可据此判断失败是否影响自己请求的资源，而不是让某一类资源失败拖垮全部接口。
type CacheRefreshError struct {
	Failures map[string]error
}

func (e *CacheRefreshError) Error() string {
	keys := make([]string, 0, len(e.Failures))
	for k := range e.Failures {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, e.Failures[k].Error())
	}
	return strings.Join(parts, "; ")
}

func (e *CacheRefreshError) Unwrap() []error {
	errs := make([]error, 0, len(e.Failures))
	for _, err := range e.Failures {
		errs = append(errs, err)
	}
	return errs
}

func (s *SchedulerService) UpdateConfigCache(configID string) error {
	db := database.GetDB()
	var user models.OciUser
	if err := db.Where("id = ?", configID).First(&user).Error; err != nil {
		return err
	}

	ctx := context.Background()
	compartmentId := user.OciTenantID

	var cache models.OciConfigCache
	result := db.Where("config_id = ?", configID).First(&cache)
	if result.Error != nil {
		cache = models.OciConfigCache{
			ID:       uuid.New().String(),
			ConfigID: configID,
		}
	}

	failures := map[string]error{}

	instances, err := s.ociService.ListInstances(ctx, &user, compartmentId)
	if err != nil {
		failures["instances"] = fmt.Errorf("获取实例列表失败: %w", err)
	} else {
		cache.InstanceCount = len(instances)
		cache.RunningInstances = 0
		for _, inst := range instances {
			if inst.LifecycleState == core.InstanceLifecycleStateRunning {
				cache.RunningInstances++
			}
		}

		instanceInfos := s.ociService.GetInstancesDetailsConcurrent(ctx, &user, instances)
		if data, err := json.Marshal(instanceInfos); err == nil {
			cache.InstancesData = string(data)
		}
	}

	volumes, err := s.ociService.ListBootVolumes(ctx, &user, compartmentId)
	if err != nil {
		failures["volumes"] = fmt.Errorf("获取引导卷列表失败: %w", err)
	} else if data, err := json.Marshal(volumes); err == nil {
		cache.VolumesData = string(data)
	}

	vcns, err := s.ociService.ListVCNs(ctx, &user, compartmentId)
	if err != nil {
		failures["vcns"] = fmt.Errorf("获取VCN列表失败: %w", err)
	} else if data, err := json.Marshal(vcns); err == nil {
		cache.VcnsData = string(data)
	}

	tenantInfo, err := s.ociService.GetTenantInfo(ctx, &user)
	if err != nil {
		failures["tenant"] = fmt.Errorf("获取租户信息失败: %w", err)
	} else {
		if data, err := json.Marshal(tenantInfo); err == nil {
			cache.TenantData = string(data)
		}
		// 同步更新 OciUser 表中的租户名称和创建时间
		updateFields := map[string]interface{}{}
		if tenantInfo.Name != "" && tenantInfo.Name != user.TenantName {
			updateFields["tenant_name"] = tenantInfo.Name
		}
		if tenantInfo.CreateTime != "" && user.TenantCreateTime == nil {
			if parsedTime, err := time.Parse("2006-01-02 15:04:05", tenantInfo.CreateTime); err == nil {
				updateFields["tenant_create_time"] = parsedTime
			}
		}
		if len(updateFields) > 0 {
			db.Model(&user).Updates(updateFields)
		}
	}

	// 无论成败都推进缓存时间：失败配置若每分钟重试会放大 OCI 调用与限流风险，
	// 错误仍返回给手动刷新调用方，后台调度按既有间隔重试。
	cache.UpdateTime = time.Now()

	if result.Error != nil {
		if err := db.Create(&cache).Error; err != nil {
			return err
		}
	} else if err := db.Save(&cache).Error; err != nil {
		return err
	}

	if len(failures) > 0 {
		return &CacheRefreshError{Failures: failures}
	}
	return nil
}

// RefreshCacheAsync 后台重建缓存并记录失败；用于写操作后的异步刷新，避免静默丢错误。
func (s *SchedulerService) RefreshCacheAsync(configID string) {
	util.Go("UpdateConfigCache", func() {
		if err := s.UpdateConfigCache(configID); err != nil {
			log.Printf("刷新配置缓存失败 config=%s: %v", configID, err)
		}
	})
}

func (s *SchedulerService) IsCacheEnabled() bool {
	db := database.GetDB()
	var setting models.SysSetting
	if err := db.Where("key = ?", SettingCacheEnabled).First(&setting).Error; err != nil {
		return false
	}
	return setting.Value == "true"
}

func (s *SchedulerService) GetCacheInterval() int {
	db := database.GetDB()
	var setting models.SysSetting
	if err := db.Where("key = ?", SettingCacheInterval).First(&setting).Error; err != nil {
		return 30
	}
	var interval int
	if _, err := json.Marshal(setting.Value); err == nil {
		json.Unmarshal([]byte(setting.Value), &interval)
	}
	if interval <= 0 {
		interval = 30
	}
	return interval
}

func (s *SchedulerService) SetCacheEnabled(enabled bool) error {
	value := "false"
	if enabled {
		value = "true"
	}
	return database.UpsertSysSetting(SettingCacheEnabled, value)
}

func (s *SchedulerService) SetCacheInterval(minutes int) error {
	value := "30"
	if minutes > 0 {
		data, _ := json.Marshal(minutes)
		value = string(data)
	}
	return database.UpsertSysSetting(SettingCacheInterval, value)
}

func (s *SchedulerService) GetConfigCache(configID string) (*models.OciConfigCache, error) {
	db := database.GetDB()
	var cache models.OciConfigCache
	if err := db.Where("config_id = ?", configID).First(&cache).Error; err != nil {
		return nil, err
	}
	return &cache, nil
}

func (s *SchedulerService) RefreshAllCaches() {
	db := database.GetDB()
	var configs []models.OciUser
	db.Where("enabled = ?", true).Find(&configs)

	if len(configs) > 0 {
		go s.updateAllCaches(configs)
	}
}
