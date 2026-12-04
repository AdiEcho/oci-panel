package models

// 扩展资源域（系统盘备份 / 对象存储 / MySQL HeatWave）的传输模型。
// 统一使用 JSON 字段，避免把 OCI SDK 的指针与枚举直接暴露给前端。

// BootVolumeBackupInfo 引导卷（系统盘）备份。
type BootVolumeBackupInfo struct {
	ID              string `json:"id"`
	DisplayName     string `json:"displayName"`
	LifecycleState  string `json:"lifecycleState"`
	Type            string `json:"type"`
	SourceType      string `json:"sourceType"`
	BootVolumeID    string `json:"bootVolumeId"`
	SizeInGBs       int64  `json:"sizeInGBs"`
	UniqueSizeInGBs int64  `json:"uniqueSizeInGBs"`
	TimeCreated     string `json:"timeCreated"`
	ExpirationTime  string `json:"expirationTime"`
	SourceBackupID  string `json:"sourceBackupId,omitempty"`
	CompartmentID   string `json:"compartmentId"`
}

// ObjectStorageBucketInfo 对象存储桶。
type ObjectStorageBucketInfo struct {
	Name             string `json:"name"`
	Namespace        string `json:"namespace"`
	CompartmentID    string `json:"compartmentId"`
	PublicAccessType string `json:"publicAccessType"`
	StorageTier      string `json:"storageTier"`
	TimeCreated      string `json:"timeCreated"`
	ApproximateCount int64  `json:"approximateCount"`
	ApproximateSize  int64  `json:"approximateSize"`
}

// ObjectStorageObjectInfo 对象存储对象。
type ObjectStorageObjectInfo struct {
	Name          string `json:"name"`
	Size          int64  `json:"size"`
	ETag          string `json:"etag"`
	StorageTier   string `json:"storageTier"`
	ArchivalState string `json:"archivalState"`
	TimeCreated   string `json:"timeCreated"`
	TimeModified  string `json:"timeModified"`
}

// MysqlEndpointInfo MySQL 数据库系统端点。
type MysqlEndpointInfo struct {
	IPAddress    string `json:"ipAddress"`
	Hostname     string `json:"hostname"`
	Port         int    `json:"port"`
	PortX        int    `json:"portX"`
	Status       string `json:"status"`
	ResourceType string `json:"resourceType"`
}

// MysqlHeatWaveClusterInfo HeatWave 集群概要。
type MysqlHeatWaveClusterInfo struct {
	ShapeName          string `json:"shapeName"`
	ClusterSize        int    `json:"clusterSize"`
	LifecycleState     string `json:"lifecycleState"`
	IsLakehouseEnabled bool   `json:"isLakehouseEnabled"`
	TimeCreated        string `json:"timeCreated"`
	TimeUpdated        string `json:"timeUpdated"`
}

// MysqlDbSystemInfo MySQL 数据库系统（HeatWave 挂载信息内联）。
type MysqlDbSystemInfo struct {
	ID                        string                    `json:"id"`
	DisplayName               string                    `json:"displayName"`
	CompartmentID             string                    `json:"compartmentId"`
	LifecycleState            string                    `json:"lifecycleState"`
	MySQLVersion              string                    `json:"mysqlVersion"`
	ShapeName                 string                    `json:"shapeName"`
	AvailabilityDomain        string                    `json:"availabilityDomain"`
	SubnetID                  string                    `json:"subnetId"`
	Description               string                    `json:"description"`
	DataStorageSizeInGBs      int                       `json:"dataStorageSizeInGBs"`
	IsHighlyAvailable         bool                      `json:"isHighlyAvailable"`
	IsHeatWaveClusterAttached bool                      `json:"isHeatWaveClusterAttached"`
	HeatWaveCluster           *MysqlHeatWaveClusterInfo `json:"heatWaveCluster,omitempty"`
	Endpoints                 []MysqlEndpointInfo       `json:"endpoints"`
	TimeCreated               string                    `json:"timeCreated"`
	TimeUpdated               string                    `json:"timeUpdated"`
}

// MysqlShapeInfo MySQL / HeatWave 可用规格。
type MysqlShapeInfo struct {
	Name             string   `json:"name"`
	CpuCoreCount     int      `json:"cpuCoreCount"`
	MemorySizeInGBs  int      `json:"memorySizeInGBs"`
	IsSupportedFor   []string `json:"isSupportedFor"`
	SupportsHeatWave bool     `json:"supportsHeatWave"`
}

// MysqlCreateParams MySQL 数据库系统创建参数（服务层入参）。
type MysqlCreateParams struct {
	DisplayName          string
	Description          string
	ShapeName            string
	SubnetID             string
	AvailabilityDomain   string
	AdminUsername        string
	AdminPassword        string
	DataStorageSizeInGBs int
	MySQLVersion         string
	IsHighlyAvailable    bool
}
