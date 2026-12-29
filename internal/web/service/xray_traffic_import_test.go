package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
)

// Catches bytes of the replaced database being added to clients of the imported one.
func TestImportDBDropsUnsavedTrafficOfTheReplacedDatabase(t *testing.T) {
	svc, counters := startCountingCore(t)
	counters.set(100)
	pollTraffic(t, svc)
	uploadPath := filepath.Join(t.TempDir(), "upload.db")
	if err := database.BackupSQLite(uploadPath); err != nil {
		t.Fatal(err)
	}
	upload, err := os.Open(uploadPath)
	if err != nil {
		t.Fatal(err)
	}
	defer upload.Close()
	imported := countedUp(t)

	if err := database.GetDB().Callback().Raw().Before("gorm:raw").Register("test:refuse", func(tx *gorm.DB) {
		tx.AddError(errors.New("database is busy"))
	}); err != nil {
		t.Fatal(err)
	}
	counters.set(150)
	if poll, err := svc.CollectTraffic(); err != nil || poll.SaveErr == nil {
		t.Fatalf("setup: the traffic write was not refused: %v", err)
	}

	if err := (&ServerService{}).ImportDB(upload, false); err != nil {
		t.Fatal(err)
	}
	counters.set(7)
	pollTraffic(t, svc)
	if got := countedUp(t) - imported; got != 7 {
		t.Fatalf("imported client gained %d bytes, want only the 7 of the new core", got)
	}
}
