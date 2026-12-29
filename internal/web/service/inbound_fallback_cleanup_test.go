package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func seedFallback(t *testing.T, masterId, childId int, dest string) {
	t.Helper()
	row := &model.InboundFallback{MasterId: masterId, ChildId: childId, Dest: dest}
	if err := database.GetDB().Create(row).Error; err != nil {
		t.Fatal(err)
	}
}

func fallbackRows(t *testing.T) []model.InboundFallback {
	t.Helper()
	var rows []model.InboundFallback
	if err := database.GetDB().Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

// Catches a deleted inbound leaving fallback rows that later share links follow.
func TestDelInbound_RemovesItsFallbackRows(t *testing.T) {
	setupBulkDB(t)
	svc := &InboundService{}
	master := mkInbound(t, 30208, model.VLESS, clientsSettings(t, nil))
	child := mkInbound(t, 30209, model.VLESS, clientsSettings(t, nil))
	other := mkInbound(t, 30210, model.VLESS, clientsSettings(t, nil))
	seedFallback(t, master.Id, child.Id, "")
	seedFallback(t, other.Id, child.Id, "")
	seedFallback(t, other.Id, master.Id, "")

	if _, err := svc.DelInbound(child.Id); err != nil {
		t.Fatal(err)
	}
	if rows := fallbackRows(t); len(rows) != 1 || rows[0].ChildId != master.Id {
		t.Fatalf("after deleting the child, rows = %+v, want only the one to the master", rows)
	}
	if _, err := svc.DelInbound(other.Id); err != nil {
		t.Fatal(err)
	}
	if rows := fallbackRows(t); len(rows) != 0 {
		t.Fatalf("after deleting the master, rows = %+v, want none", rows)
	}
}

// Catches a hand-typed destination being lost with the child it was labelled with.
func TestDelInbound_KeepsExplicitDestFallback(t *testing.T) {
	setupBulkDB(t)
	svc := &InboundService{}
	master := mkInbound(t, 30211, model.VLESS, clientsSettings(t, nil))
	child := mkInbound(t, 30212, model.VLESS, clientsSettings(t, nil))
	seedFallback(t, master.Id, child.Id, "127.0.0.1:80")

	if _, err := svc.DelInbound(child.Id); err != nil {
		t.Fatal(err)
	}
	if rows := fallbackRows(t); len(rows) != 1 || rows[0].ChildId != 0 || rows[0].Dest != "127.0.0.1:80" {
		t.Fatalf("rows = %+v, want the destination kept without a child", rows)
	}
}

// Catches the same leftovers when emptying an inbound deletes it.
func TestDelDepletedClients_RemovesFallbackRowsOfDeletedInbound(t *testing.T) {
	setupBulkDB(t)
	svc := &InboundService{}
	master := mkInbound(t, 30213, model.VLESS, clientsSettings(t, nil))
	child := mkInbound(t, 30214, model.VLESS, `{"clients":[{"email":"gone","enable":true}]}`)
	seedFallback(t, master.Id, child.Id, "")
	row := &xray.ClientTraffic{InboundId: child.Id, Email: "gone", Enable: true, Up: 100, Total: 100}
	if err := database.GetDB().Create(row).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.DelDepletedClients(-1); err != nil {
		t.Fatal(err)
	}
	if rows := fallbackRows(t); len(rows) != 0 {
		t.Fatalf("rows = %+v, want none", rows)
	}
}
