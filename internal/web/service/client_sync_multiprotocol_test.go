package service

import (
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestSyncInbound_AllowsClearingFlow(t *testing.T) {
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))

	db := database.GetDB()

	vless := &model.Inbound{Tag: "vless-in", Enable: true, Port: 10003, Protocol: model.VLESS}
	if err := db.Create(vless).Error; err != nil {
		t.Fatalf("create vless inbound: %v", err)
	}

	svc := ClientService{}
	const email = "alice@example.com"
	const uid = "ce8d33df-3a64-4f10-8f9b-91c3a8e0c002"

	withFlow := model.Client{Email: email, ID: uid, Enable: true, Flow: "xtls-rprx-vision"}
	if err := svc.SyncInbound(nil, vless.Id, []model.Client{withFlow}); err != nil {
		t.Fatalf("vless SyncInbound (set flow): %v", err)
	}

	cleared := model.Client{Email: email, ID: uid, Enable: true, Flow: ""}
	if err := svc.SyncInbound(nil, vless.Id, []model.Client{cleared}); err != nil {
		t.Fatalf("vless SyncInbound (clear flow): %v", err)
	}

	list, err := svc.ListForInbound(nil, vless.Id)
	if err != nil {
		t.Fatalf("ListForInbound: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 client, got %d", len(list))
	}
	if list[0].Flow != "" {
		t.Errorf("flow should be clearable on the owning inbound, got %q (Copilot review on #4545)", list[0].Flow)
	}
}
