package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// Importing a .db into a PostgreSQL panel replaces every settings row, so the
// "keep this machine's settings" choice has to survive that path too.
func TestImportSQLiteIntoPostgresHonoursKeepHostSettings(t *testing.T) {
	for _, tc := range []struct {
		name string
		keep bool
		want string
	}{
		{name: "keep", keep: true, want: "2053"},
		{name: "clone", keep: false, want: "8443"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupConflictDB(t)
			t.Cleanup(resetXrayGlobals)
			t.Setenv("XUI_BIN_FOLDER", t.TempDir())
			t.Setenv("XUI_LOG_FOLDER", t.TempDir())
			if err := database.GetDB().Create(&model.Setting{Key: "webPort", Value: "2053"}).Error; err != nil {
				t.Fatal(err)
			}

			uploadPath := filepath.Join(t.TempDir(), "upload.db")
			if err := database.BackupSQLite(uploadPath); err != nil {
				t.Fatalf("build upload: %v", err)
			}
			upload, err := os.Open(uploadPath)
			if err != nil {
				t.Fatal(err)
			}
			defer upload.Close()

			// Stands in for the PostgreSQL copy: the file's rows replace this panel's.
			realMigrate := migrateIntoPostgres
			t.Cleanup(func() { migrateIntoPostgres = realMigrate })
			migrateIntoPostgres = func(string, string) error {
				if err := database.InitDB(config.GetDBPath()); err != nil {
					return err
				}
				defer func() { _ = database.CloseDB() }()
				return database.GetDB().Model(&model.Setting{}).Where("key = ?", "webPort").Update("value", "8443").Error
			}

			// The start error is expected: this test installs no Xray binary.
			_ = (&ServerService{}).importPostgresDB(upload, tc.keep)

			var got model.Setting
			if err := database.GetDB().Where("key = ?", "webPort").First(&got).Error; err != nil {
				t.Fatal(err)
			}
			if got.Value != tc.want {
				t.Fatalf("webPort = %s after import, want %s", got.Value, tc.want)
			}
		})
	}
}
