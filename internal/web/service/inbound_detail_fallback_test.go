package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// Catches the export of a fallback child linking to its own loopback port.
func TestGetInboundDetail_ReportsFallbackParent(t *testing.T) {
	setupBulkDB(t)
	svc := &InboundService{}
	master := mkInbound(t, 30206, model.VLESS, clientsSettings(t, nil))
	child := mkInbound(t, 30207, model.VLESS, clientsSettings(t, nil))
	row := &model.InboundFallback{MasterId: master.Id, ChildId: child.Id, Path: "/ws"}
	if err := database.GetDB().Create(row).Error; err != nil {
		t.Fatal(err)
	}

	got, err := svc.GetInboundDetail(child.Id)
	if err != nil {
		t.Fatal(err)
	}
	if p := got.FallbackParent; p == nil || p.MasterId != master.Id || p.Path != "/ws" {
		t.Fatalf("fallbackParent = %+v, want master %d path /ws", p, master.Id)
	}
}
