package database

import (
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// Catches rows orphaned by earlier releases surviving the upgrade.
func TestStartupPrunesOrphanedInboundFallbacks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x-ui.db")
	if err := InitDB(path); err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = CloseDB() })

	inbound := &model.Inbound{Tag: "alive", Port: 443, Protocol: model.VLESS}
	if err := db.Create(inbound).Error; err != nil {
		t.Fatal(err)
	}
	const gone = 999
	for _, row := range []model.InboundFallback{
		{MasterId: gone, ChildId: inbound.Id},
		{MasterId: inbound.Id, ChildId: gone},
		{MasterId: inbound.Id, ChildId: 0, Dest: "80"},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := CloseDB(); err != nil {
		t.Fatal(err)
	}
	if err := InitDB(path); err != nil {
		t.Fatalf("reopen: %v", err)
	}

	var rows []model.InboundFallback
	if err := db.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Dest != "80" {
		t.Fatalf("rows = %+v, want only the live master's row", rows)
	}
}
