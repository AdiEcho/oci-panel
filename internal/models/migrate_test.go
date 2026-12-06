package models

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "migrate.db")), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	return db
}

func TestAutoMigrateBackfillsEnableIpv6ForLegacyTasks(t *testing.T) {
	db := openTestDB(t)
	if err := db.Exec("CREATE TABLE oci_create_task (id text primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO oci_create_task (id) VALUES ('legacy')").Error; err != nil {
		t.Fatal(err)
	}

	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}

	var legacy OciCreateTask
	if err := db.First(&legacy, "id = ?", "legacy").Error; err != nil {
		t.Fatal(err)
	}
	if !legacy.EnableIpv6 {
		t.Fatalf("legacy task should default to IPv6 enabled")
	}

	disabled := OciCreateTask{ID: "disabled", EnableIpv6: false}
	if err := db.Create(&disabled).Error; err != nil {
		t.Fatal(err)
	}
	var reloaded OciCreateTask
	if err := db.First(&reloaded, "id = ?", "disabled").Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.EnableIpv6 {
		t.Fatalf("explicit enableIpv6=false should persist as false")
	}
}

func TestAutoMigrateBackfillsEnabledForLegacyConfigs(t *testing.T) {
	db := openTestDB(t)
	if err := db.Exec("CREATE TABLE oci_user (id text primary key, username text)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO oci_user (id, username) VALUES ('legacy', 'legacy')").Error; err != nil {
		t.Fatal(err)
	}

	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}

	var legacy OciUser
	if err := db.First(&legacy, "id = ?", "legacy").Error; err != nil {
		t.Fatal(err)
	}
	if !legacy.Enabled {
		t.Fatalf("legacy config should default to enabled")
	}

	disabled := OciUser{ID: "disabled"}
	if err := db.Create(&disabled).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&disabled).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	var reloaded OciUser
	if err := db.First(&reloaded, "id = ?", "disabled").Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.Enabled {
		t.Fatalf("explicit enabled=false should persist as false")
	}
}
