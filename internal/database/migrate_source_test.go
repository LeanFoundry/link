package database

import (
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// `migrate-db --src` gets files this version never opened, such as an upstream
// database without oidc_users, which the row copy must still be able to read.
func TestMigrationSourceUpgradesACopyOfAnUpstreamDatabase(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "upstream.db")
	if err := InitDB(srcPath); err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = CloseDB() })
	if err := db.Create(&model.Setting{Key: "remarkTemplate", Value: "carried"}).Error; err != nil {
		t.Fatalf("seed setting: %v", err)
	}
	if err := db.Migrator().DropTable(&model.OIDCUser{}); err != nil {
		t.Fatalf("drop oidc_users: %v", err)
	}
	if err := CloseDB(); err != nil {
		t.Fatalf("CloseDB: %v", err)
	}

	src, closeSrc, err := openMigrationSource(srcPath)
	if err != nil {
		t.Fatalf("openMigrationSource: %v", err)
	}
	defer closeSrc()
	dst, err := gorm.Open(sqlite.Open(filepath.Join(dir, "dst.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open destination: %v", err)
	}
	dstSQL, err := dst.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer dstSQL.Close()

	if err := copyAllModels(src, dst); err != nil {
		t.Fatalf("copyAllModels: %v", err)
	}
	var got model.Setting
	if err := dst.Where("key = ?", "remarkTemplate").First(&got).Error; err != nil || got.Value != "carried" {
		t.Fatalf("copied setting = %q (%v), want carried", got.Value, err)
	}

	original, err := gorm.Open(sqlite.Open(srcPath), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("reopen source: %v", err)
	}
	originalSQL, err := original.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer originalSQL.Close()
	if original.Migrator().HasTable(&model.OIDCUser{}) {
		t.Fatal("the source file was upgraded in place; only a copy may change")
	}
}
