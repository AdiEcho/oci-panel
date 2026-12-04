package services

import (
	"testing"
	"time"

	"github.com/oracle/oci-go-sdk/v65/common"
	"github.com/oracle/oci-go-sdk/v65/core"
	"github.com/oracle/oci-go-sdk/v65/mysql"
)

// 备份/MySQL 展示模型的字段映射测试：不触网，只验证 SDK 结构到前端契约的转换。

func TestBootVolumeBackupInfoMapping(t *testing.T) {
	created := common.SDKTime{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	expires := common.SDKTime{Time: time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)}
	size := int64(100)
	unique := int64(12)
	id := "ocid1.bootvolumebackup.oc1..aaa"
	name := "daily"
	volumeID := "ocid1.bootvolume.oc1..bbb"
	compartment := "ocid1.tenancy.oc1..ccc"
	source := "ocid1.bootvolumebackup.oc1..ddd"

	info := bootVolumeBackupInfo(core.BootVolumeBackup{
		Id:                       &id,
		DisplayName:              &name,
		LifecycleState:           core.BootVolumeBackupLifecycleStateAvailable,
		Type:                     core.BootVolumeBackupTypeFull,
		BootVolumeId:             &volumeID,
		CompartmentId:            &compartment,
		SourceBootVolumeBackupId: &source,
		SizeInGBs:                &size,
		UniqueSizeInGBs:          &unique,
		TimeCreated:              &created,
		ExpirationTime:           &expires,
	})

	if info.ID != id || info.DisplayName != name || info.Type != "FULL" {
		t.Fatalf("unexpected identity mapping: %+v", info)
	}
	if info.LifecycleState != "AVAILABLE" || info.SizeInGBs != 100 || info.UniqueSizeInGBs != 12 {
		t.Fatalf("unexpected state/size mapping: %+v", info)
	}
	if info.TimeCreated != "2026-01-02 03:04:05" || info.ExpirationTime != "2026-02-03 04:05:06" {
		t.Fatalf("unexpected time formatting: %+v", info)
	}
	if info.SourceBackupID != source {
		t.Fatalf("source backup = %q, want %q", info.SourceBackupID, source)
	}
}

func TestMysqlDbSystemInfoMapping(t *testing.T) {
	created := common.SDKTime{Time: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)}
	id := "ocid1.mysqldbsystem.oc1..aaa"
	name := "heatwave-demo"
	compartment := "ocid1.tenancy.oc1..ccc"
	subnet := "ocid1.subnet.oc1..ddd"
	version := "8.4.0"
	shape := "MySQL.4"
	ad := "Abcd:US-ASHBURN-AD-1"
	storage := 100
	ha := true
	attached := true
	hwShape := "MySQL.HeatWave.VM.Standard.E3"
	hwSize := 4
	hwState := mysql.HeatWaveClusterLifecycleStateActive
	lakehouse := true
	ip := "10.0.0.10"
	port := 3306
	portX := 33060

	info := mysqlDbSystemInfo(mysql.DbSystem{
		Id:                        &id,
		DisplayName:               &name,
		CompartmentId:             &compartment,
		SubnetId:                  &subnet,
		MysqlVersion:              &version,
		ShapeName:                 &shape,
		AvailabilityDomain:        &ad,
		DataStorageSizeInGBs:      &storage,
		LifecycleState:            mysql.DbSystemLifecycleStateActive,
		TimeCreated:               &created,
		IsHighlyAvailable:         &ha,
		IsHeatWaveClusterAttached: &attached,
		HeatWaveCluster: &mysql.HeatWaveClusterSummary{
			ShapeName:          &hwShape,
			ClusterSize:        &hwSize,
			LifecycleState:     hwState,
			IsLakehouseEnabled: &lakehouse,
		},
		Endpoints: []mysql.DbSystemEndpoint{{
			IpAddress: &ip,
			Port:      &port,
			PortX:     &portX,
			Status:    mysql.DbSystemEndpointStatusActive,
		}},
	})

	if info.ID != id || info.SubnetID != subnet || info.DataStorageSizeInGBs != 100 {
		t.Fatalf("unexpected identity mapping: %+v", info)
	}
	if info.LifecycleState != "ACTIVE" || !info.IsHighlyAvailable || !info.IsHeatWaveClusterAttached {
		t.Fatalf("unexpected state mapping: %+v", info)
	}
	if info.HeatWaveCluster == nil || info.HeatWaveCluster.ClusterSize != 4 || !info.HeatWaveCluster.IsLakehouseEnabled {
		t.Fatalf("unexpected heatwave mapping: %+v", info.HeatWaveCluster)
	}
	if len(info.Endpoints) != 1 || info.Endpoints[0].IPAddress != ip || info.Endpoints[0].Port != 3306 {
		t.Fatalf("unexpected endpoint mapping: %+v", info.Endpoints)
	}
	if info.TimeCreated != "2026-03-04 05:06:07" {
		t.Fatalf("time created = %q", info.TimeCreated)
	}
}

func TestMysqlDbSystemSummaryMappingOmitsFullFields(t *testing.T) {
	id := "ocid1.mysqldbsystem.oc1..aaa"
	name := "summary"
	shape := "MySQL.2"

	info := mysqlDbSystemSummaryInfo(mysql.DbSystemSummary{
		Id:             &id,
		DisplayName:    &name,
		ShapeName:      &shape,
		LifecycleState: mysql.DbSystemLifecycleStateInactive,
	})

	if info.ID != id || info.DisplayName != name || info.LifecycleState != "INACTIVE" {
		t.Fatalf("unexpected summary mapping: %+v", info)
	}
	if info.DataStorageSizeInGBs != 0 || info.SubnetID != "" {
		t.Fatalf("summary should not invent detail fields: %+v", info)
	}
}
