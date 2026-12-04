package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/adiecho/oci-panel/internal/models"
	"github.com/oracle/oci-go-sdk/v65/common"
	"github.com/oracle/oci-go-sdk/v65/identity"
	"github.com/oracle/oci-go-sdk/v65/mysql"
)

// oci_mysql.go — MySQL HeatWave：DB System 列表/创建/生命周期/删除，形状与可用域，HeatWave 集群管理。

func mysqlEndpoints(endpoints []mysql.DbSystemEndpoint) []models.MysqlEndpointInfo {
	result := make([]models.MysqlEndpointInfo, 0, len(endpoints))
	for _, ep := range endpoints {
		info := models.MysqlEndpointInfo{
			IPAddress:    stringValue(ep.IpAddress),
			Hostname:     stringValue(ep.Hostname),
			Status:       string(ep.Status),
			ResourceType: string(ep.ResourceType),
		}
		if ep.Port != nil {
			info.Port = *ep.Port
		}
		if ep.PortX != nil {
			info.PortX = *ep.PortX
		}
		result = append(result, info)
	}
	return result
}

func mysqlHeatWaveInfo(cluster *mysql.HeatWaveClusterSummary) *models.MysqlHeatWaveClusterInfo {
	if cluster == nil {
		return nil
	}
	info := &models.MysqlHeatWaveClusterInfo{
		ShapeName:      stringValue(cluster.ShapeName),
		LifecycleState: string(cluster.LifecycleState),
	}
	if cluster.ClusterSize != nil {
		info.ClusterSize = *cluster.ClusterSize
	}
	if cluster.IsLakehouseEnabled != nil {
		info.IsLakehouseEnabled = *cluster.IsLakehouseEnabled
	}
	if cluster.TimeCreated != nil {
		info.TimeCreated = cluster.TimeCreated.Format("2006-01-02 15:04:05")
	}
	if cluster.TimeUpdated != nil {
		info.TimeUpdated = cluster.TimeUpdated.Format("2006-01-02 15:04:05")
	}
	return info
}

func mysqlDbSystemSummaryInfo(system mysql.DbSystemSummary) models.MysqlDbSystemInfo {
	info := models.MysqlDbSystemInfo{
		ID:                        stringValue(system.Id),
		DisplayName:               stringValue(system.DisplayName),
		CompartmentID:             stringValue(system.CompartmentId),
		LifecycleState:            string(system.LifecycleState),
		MySQLVersion:              stringValue(system.MysqlVersion),
		ShapeName:                 stringValue(system.ShapeName),
		AvailabilityDomain:        stringValue(system.AvailabilityDomain),
		Description:               stringValue(system.Description),
		IsHeatWaveClusterAttached: boolValue(system.IsHeatWaveClusterAttached),
		HeatWaveCluster:           mysqlHeatWaveInfo(system.HeatWaveCluster),
		Endpoints:                 mysqlEndpoints(system.Endpoints),
	}
	if system.IsHighlyAvailable != nil {
		info.IsHighlyAvailable = *system.IsHighlyAvailable
	}
	if system.TimeCreated != nil {
		info.TimeCreated = system.TimeCreated.Format("2006-01-02 15:04:05")
	}
	if system.TimeUpdated != nil {
		info.TimeUpdated = system.TimeUpdated.Format("2006-01-02 15:04:05")
	}
	return info
}

func mysqlDbSystemInfo(system mysql.DbSystem) models.MysqlDbSystemInfo {
	info := models.MysqlDbSystemInfo{
		ID:                        stringValue(system.Id),
		DisplayName:               stringValue(system.DisplayName),
		CompartmentID:             stringValue(system.CompartmentId),
		LifecycleState:            string(system.LifecycleState),
		MySQLVersion:              stringValue(system.MysqlVersion),
		ShapeName:                 stringValue(system.ShapeName),
		AvailabilityDomain:        stringValue(system.AvailabilityDomain),
		SubnetID:                  stringValue(system.SubnetId),
		Description:               stringValue(system.Description),
		IsHeatWaveClusterAttached: boolValue(system.IsHeatWaveClusterAttached),
		HeatWaveCluster:           mysqlHeatWaveInfo(system.HeatWaveCluster),
		Endpoints:                 mysqlEndpoints(system.Endpoints),
	}
	if system.DataStorageSizeInGBs != nil {
		info.DataStorageSizeInGBs = *system.DataStorageSizeInGBs
	}
	if system.IsHighlyAvailable != nil {
		info.IsHighlyAvailable = *system.IsHighlyAvailable
	}
	if system.TimeCreated != nil {
		info.TimeCreated = system.TimeCreated.Format("2006-01-02 15:04:05")
	}
	if system.TimeUpdated != nil {
		info.TimeUpdated = system.TimeUpdated.Format("2006-01-02 15:04:05")
	}
	return info
}

// ListMysqlDbSystems 列出当前租户的 MySQL HeatWave DB System。
func (s *OCIService) ListMysqlDbSystems(ctx context.Context, user *models.OciUser) ([]models.MysqlDbSystemInfo, error) {
	client, err := s.GetMysqlClient(user)
	if err != nil {
		return nil, fmt.Errorf("获取 MySQL 客户端失败: %w", err)
	}
	compartmentID := user.OciTenantID
	items, err := paginate(func(page *string) ([]mysql.DbSystemSummary, *string, error) {
		resp, err := client.ListDbSystems(ctx, mysql.ListDbSystemsRequest{
			CompartmentId: &compartmentID,
			Page:          page,
		})
		if err != nil {
			return nil, nil, err
		}
		return resp.Items, resp.OpcNextPage, nil
	})
	if err != nil {
		return nil, fmt.Errorf("获取 MySQL DB System 列表失败: %w", err)
	}

	result := make([]models.MysqlDbSystemInfo, 0, len(items))
	for _, item := range items {
		if item.LifecycleState == mysql.DbSystemLifecycleStateDeleted || item.LifecycleState == mysql.DbSystemLifecycleStateDeleting {
			continue
		}
		result = append(result, mysqlDbSystemSummaryInfo(item))
	}

	// 概要缺少数据盘容量与子网，逐个补全详情（限并发，失败保留概要）。
	var wg sync.WaitGroup
	sem := make(chan struct{}, 5)
	for i := range result {
		if result[i].ID == "" {
			continue
		}
		wg.Add(1)
		go func(idx int, id string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			resp, err := client.GetDbSystem(ctx, mysql.GetDbSystemRequest{DbSystemId: &id})
			if err != nil {
				return
			}
			result[idx] = mysqlDbSystemInfo(resp.DbSystem)
		}(i, result[i].ID)
	}
	wg.Wait()
	return result, nil
}

// ListMysqlAvailabilityDomains 列出可用域，供创建 DB System 选择。
func (s *OCIService) ListMysqlAvailabilityDomains(ctx context.Context, user *models.OciUser) ([]string, error) {
	client, err := s.GetIdentityClient(user)
	if err != nil {
		return nil, fmt.Errorf("获取身份客户端失败: %w", err)
	}
	compartmentID := user.OciTenantID
	resp, err := client.ListAvailabilityDomains(ctx, identity.ListAvailabilityDomainsRequest{CompartmentId: &compartmentID})
	if err != nil {
		return nil, fmt.Errorf("获取可用域失败: %w", err)
	}
	result := make([]string, 0, len(resp.Items))
	for _, ad := range resp.Items {
		if ad.Name != nil {
			result = append(result, *ad.Name)
		}
	}
	return result, nil
}

// ListMysqlShapes 列出可用于 DB System 的形状，并标记是否支持 HeatWave。
func (s *OCIService) ListMysqlShapes(ctx context.Context, user *models.OciUser, availabilityDomain string) ([]models.MysqlShapeInfo, error) {
	client, err := s.GetMysqlAASClient(user)
	if err != nil {
		return nil, fmt.Errorf("获取 MySQL 客户端失败: %w", err)
	}
	compartmentID := user.OciTenantID
	req := mysql.ListShapesRequest{CompartmentId: &compartmentID}
	if strings.TrimSpace(availabilityDomain) != "" {
		req.AvailabilityDomain = &availabilityDomain
	}
	resp, err := client.ListShapes(ctx, req)
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) {
			return nil, fmt.Errorf("获取 MySQL 形状失败: %s", svcErr.GetMessage())
		}
		return nil, fmt.Errorf("获取 MySQL 形状失败: %w", err)
	}
	result := make([]models.MysqlShapeInfo, 0, len(resp.Items))
	for _, shape := range resp.Items {
		info := models.MysqlShapeInfo{Name: stringValue(shape.Name)}
		if shape.CpuCoreCount != nil {
			info.CpuCoreCount = *shape.CpuCoreCount
		}
		if shape.MemorySizeInGBs != nil {
			info.MemorySizeInGBs = *shape.MemorySizeInGBs
		}
		for _, supported := range shape.IsSupportedFor {
			info.IsSupportedFor = append(info.IsSupportedFor, string(supported))
			if supported == mysql.ShapeSummaryIsSupportedForHeatwavecluster {
				info.SupportsHeatWave = true
			}
		}
		result = append(result, info)
	}
	return result, nil
}

// CreateMysqlDbSystem 创建 MySQL DB System。
func (s *OCIService) CreateMysqlDbSystem(ctx context.Context, user *models.OciUser, params models.MysqlCreateParams) (models.MysqlDbSystemInfo, error) {
	shapeName := strings.TrimSpace(params.ShapeName)
	subnetID := strings.TrimSpace(params.SubnetID)
	if shapeName == "" {
		return models.MysqlDbSystemInfo{}, fmt.Errorf("请选择 MySQL 形状")
	}
	if subnetID == "" {
		return models.MysqlDbSystemInfo{}, fmt.Errorf("请选择子网")
	}
	if strings.TrimSpace(params.AdminUsername) == "" {
		return models.MysqlDbSystemInfo{}, fmt.Errorf("管理员用户名不能为空")
	}
	if len(params.AdminPassword) < 8 || len(params.AdminPassword) > 32 {
		return models.MysqlDbSystemInfo{}, fmt.Errorf("管理员密码长度需为 8-32 位")
	}
	if params.DataStorageSizeInGBs != 0 && params.DataStorageSizeInGBs < 50 {
		return models.MysqlDbSystemInfo{}, fmt.Errorf("数据盘容量不能小于 50 GB")
	}
	client, err := s.GetMysqlClient(user)
	if err != nil {
		return models.MysqlDbSystemInfo{}, fmt.Errorf("获取 MySQL 客户端失败: %w", err)
	}

	compartmentID := user.OciTenantID
	adminUsername := strings.TrimSpace(params.AdminUsername)
	details := mysql.CreateDbSystemDetails{
		CompartmentId: &compartmentID,
		ShapeName:     &shapeName,
		SubnetId:      &subnetID,
		AdminUsername: &adminUsername,
		AdminPassword: &params.AdminPassword,
	}
	if name := strings.TrimSpace(params.DisplayName); name != "" {
		details.DisplayName = &name
	}
	if desc := strings.TrimSpace(params.Description); desc != "" {
		details.Description = &desc
	}
	if ad := strings.TrimSpace(params.AvailabilityDomain); ad != "" {
		details.AvailabilityDomain = &ad
	}
	if version := strings.TrimSpace(params.MySQLVersion); version != "" {
		details.MysqlVersion = &version
	}
	if params.DataStorageSizeInGBs > 0 {
		storage := params.DataStorageSizeInGBs
		details.DataStorageSizeInGBs = &storage
	}
	highlyAvailable := params.IsHighlyAvailable
	details.IsHighlyAvailable = &highlyAvailable

	resp, err := client.CreateDbSystem(ctx, mysql.CreateDbSystemRequest{CreateDbSystemDetails: details})
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) {
			return models.MysqlDbSystemInfo{}, fmt.Errorf("创建 MySQL DB System 失败: %s", svcErr.GetMessage())
		}
		return models.MysqlDbSystemInfo{}, fmt.Errorf("创建 MySQL DB System 失败: %w", err)
	}
	return mysqlDbSystemInfo(resp.DbSystem), nil
}

// MysqlDbSystemAction 执行 START / STOP / RESTART。
func (s *OCIService) MysqlDbSystemAction(ctx context.Context, user *models.OciUser, dbSystemID, action string) error {
	dbSystemID = strings.TrimSpace(dbSystemID)
	if dbSystemID == "" {
		return fmt.Errorf("DB System ID 不能为空")
	}
	client, err := s.GetMysqlClient(user)
	if err != nil {
		return fmt.Errorf("获取 MySQL 客户端失败: %w", err)
	}

	switch strings.ToUpper(strings.TrimSpace(action)) {
	case "START":
		_, err = client.StartDbSystem(ctx, mysql.StartDbSystemRequest{DbSystemId: &dbSystemID})
	case "STOP":
		_, err = client.StopDbSystem(ctx, mysql.StopDbSystemRequest{
			DbSystemId:          &dbSystemID,
			StopDbSystemDetails: mysql.StopDbSystemDetails{ShutdownType: mysql.InnoDbShutdownModeFast},
		})
	case "RESTART":
		_, err = client.RestartDbSystem(ctx, mysql.RestartDbSystemRequest{
			DbSystemId:             &dbSystemID,
			RestartDbSystemDetails: mysql.RestartDbSystemDetails{ShutdownType: mysql.InnoDbShutdownModeFast},
		})
	default:
		return fmt.Errorf("不支持的操作: %s", action)
	}
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) {
			return fmt.Errorf("操作 MySQL DB System 失败: %s", svcErr.GetMessage())
		}
		return fmt.Errorf("操作 MySQL DB System 失败: %w", err)
	}
	return nil
}

// DeleteMysqlDbSystem 删除 DB System。
func (s *OCIService) DeleteMysqlDbSystem(ctx context.Context, user *models.OciUser, dbSystemID string) error {
	dbSystemID = strings.TrimSpace(dbSystemID)
	if dbSystemID == "" {
		return fmt.Errorf("DB System ID 不能为空")
	}
	client, err := s.GetMysqlClient(user)
	if err != nil {
		return fmt.Errorf("获取 MySQL 客户端失败: %w", err)
	}
	_, err = client.DeleteDbSystem(ctx, mysql.DeleteDbSystemRequest{DbSystemId: &dbSystemID})
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) {
			return fmt.Errorf("删除 MySQL DB System 失败: %s", svcErr.GetMessage())
		}
		return fmt.Errorf("删除 MySQL DB System 失败: %w", err)
	}
	return nil
}

// AddMysqlHeatWaveCluster 为 DB System 添加 HeatWave 集群。
func (s *OCIService) AddMysqlHeatWaveCluster(ctx context.Context, user *models.OciUser, dbSystemID, shapeName string, clusterSize int, lakehouse bool) error {
	dbSystemID = strings.TrimSpace(dbSystemID)
	shapeName = strings.TrimSpace(shapeName)
	if dbSystemID == "" {
		return fmt.Errorf("DB System ID 不能为空")
	}
	if shapeName == "" {
		return fmt.Errorf("请选择 HeatWave 形状")
	}
	if clusterSize <= 0 {
		return fmt.Errorf("HeatWave 节点数必须大于 0")
	}
	client, err := s.GetMysqlClient(user)
	if err != nil {
		return fmt.Errorf("获取 MySQL 客户端失败: %w", err)
	}
	lakehouseEnabled := lakehouse
	_, err = client.AddHeatWaveCluster(ctx, mysql.AddHeatWaveClusterRequest{
		DbSystemId: &dbSystemID,
		AddHeatWaveClusterDetails: mysql.AddHeatWaveClusterDetails{
			ShapeName:          &shapeName,
			ClusterSize:        &clusterSize,
			IsLakehouseEnabled: &lakehouseEnabled,
		},
	})
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) {
			return fmt.Errorf("添加 HeatWave 集群失败: %s", svcErr.GetMessage())
		}
		return fmt.Errorf("添加 HeatWave 集群失败: %w", err)
	}
	return nil
}

// DeleteMysqlHeatWaveCluster 删除 HeatWave 集群。
func (s *OCIService) DeleteMysqlHeatWaveCluster(ctx context.Context, user *models.OciUser, dbSystemID string) error {
	dbSystemID = strings.TrimSpace(dbSystemID)
	if dbSystemID == "" {
		return fmt.Errorf("DB System ID 不能为空")
	}
	client, err := s.GetMysqlClient(user)
	if err != nil {
		return fmt.Errorf("获取 MySQL 客户端失败: %w", err)
	}
	_, err = client.DeleteHeatWaveCluster(ctx, mysql.DeleteHeatWaveClusterRequest{DbSystemId: &dbSystemID})
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) {
			return fmt.Errorf("删除 HeatWave 集群失败: %s", svcErr.GetMessage())
		}
		return fmt.Errorf("删除 HeatWave 集群失败: %w", err)
	}
	return nil
}

// MysqlHeatWaveAction 执行 HeatWave 集群 START / STOP / RESTART。
func (s *OCIService) MysqlHeatWaveAction(ctx context.Context, user *models.OciUser, dbSystemID, action string) error {
	dbSystemID = strings.TrimSpace(dbSystemID)
	if dbSystemID == "" {
		return fmt.Errorf("DB System ID 不能为空")
	}
	client, err := s.GetMysqlClient(user)
	if err != nil {
		return fmt.Errorf("获取 MySQL 客户端失败: %w", err)
	}
	switch strings.ToUpper(strings.TrimSpace(action)) {
	case "START":
		_, err = client.StartHeatWaveCluster(ctx, mysql.StartHeatWaveClusterRequest{DbSystemId: &dbSystemID})
	case "STOP":
		_, err = client.StopHeatWaveCluster(ctx, mysql.StopHeatWaveClusterRequest{DbSystemId: &dbSystemID})
	case "RESTART":
		_, err = client.RestartHeatWaveCluster(ctx, mysql.RestartHeatWaveClusterRequest{DbSystemId: &dbSystemID})
	default:
		return fmt.Errorf("不支持的操作: %s", action)
	}
	if err != nil {
		var svcErr common.ServiceError
		if errors.As(err, &svcErr) {
			return fmt.Errorf("操作 HeatWave 集群失败: %s", svcErr.GetMessage())
		}
		return fmt.Errorf("操作 HeatWave 集群失败: %w", err)
	}
	return nil
}
