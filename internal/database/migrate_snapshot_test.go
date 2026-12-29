package database

import (
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openTestSQLite(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard, DisableForeignKeyConstraintWhenMigrating: true})
	if err != nil {
		t.Fatalf("open %s: %v", dsn, err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		t.Fatalf("pool %s: %v", dsn, err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return gdb
}

// SQLite in WAL mode stands in for PostgreSQL: a transaction reads one snapshot in both.
func TestCopySnapshotIgnoresWritesMadeDuringTheCopy(t *testing.T) {
	dir := t.TempDir()
	srcDSN := filepath.Join(dir, "src.db") + "?_journal_mode=WAL&_busy_timeout=2000"
	writer := openTestSQLite(t, srcDSN)
	if err := writer.AutoMigrate(migrationModels()...); err != nil {
		t.Fatalf("migrate source: %v", err)
	}
	if err := writer.Create(&model.ClientRecord{Email: "before"}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := writer.Create(&model.Setting{Key: "k", Value: "v"}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}

	src := openTestSQLite(t, srcDSN)
	dst := openTestSQLite(t, filepath.Join(dir, "dst.db"))
	written := false
	// Settings are copied before clients, so this client arrives in the middle of the export.
	err := dst.Callback().Create().After("gorm:create").Register("test:concurrent_write", func(tx *gorm.DB) {
		if tx.Statement.Table != "settings" || written {
			return
		}
		written = true
		if err := writer.Create(&model.ClientRecord{Email: "during"}).Error; err != nil {
			t.Errorf("concurrent write: %v", err)
		}
	})
	if err != nil {
		t.Fatalf("register callback: %v", err)
	}

	if err := copySnapshot(src, dst); err != nil {
		t.Fatalf("copySnapshot: %v", err)
	}
	if !written {
		t.Fatal("the concurrent write never happened")
	}
	var emails []string
	if err := dst.Model(&model.ClientRecord{}).Order("email").Pluck("email", &emails).Error; err != nil {
		t.Fatalf("read copy: %v", err)
	}
	if len(emails) != 1 || emails[0] != "before" {
		t.Fatalf("copied clients = %q, want only the one present when the export started", emails)
	}
}
