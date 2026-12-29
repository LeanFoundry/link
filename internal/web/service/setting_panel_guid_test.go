package service

import (
	"testing"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
)

// Catches the status ticker rewriting the stored GUID on every call.
func TestGetPanelGuidWritesOnce(t *testing.T) {
	setupBulkDB(t)
	writes := 0
	count := func(tx *gorm.DB) {
		if tx.Statement.Table == "settings" {
			writes++
		}
	}
	db := database.GetDB()
	if err := db.Callback().Create().After("gorm:create").Register("test:count-create", count); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().After("gorm:update").Register("test:count-update", count); err != nil {
		t.Fatal(err)
	}

	svc := &SettingService{}
	first, err := svc.GetPanelGuid()
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.GetPanelGuid()
	if err != nil || second != first {
		t.Fatalf("guid changed from %q to %q (%v)", first, second, err)
	}
	if writes != 1 {
		t.Fatalf("settings written %d times, want once", writes)
	}
}
