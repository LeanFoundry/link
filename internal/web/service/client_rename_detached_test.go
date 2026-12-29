package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// Catches a detached client's usage and IPs staying under the email it no longer has.
func TestUpdateRenameDetachedClientMovesUsageAndIPs(t *testing.T) {
	setupBulkDB(t)
	db := database.GetDB()
	rec := &model.ClientRecord{Email: "bob", UUID: "55555555-5555-5555-5555-555555555555", SubID: "bob-sub", Enable: true}
	for _, row := range []any{
		rec,
		&xray.ClientTraffic{Email: "bob", Enable: true, Up: 90},
		&model.InboundClientIps{ClientEmail: "bob", Ips: `["192.0.2.1"]`},
		// Left behind by an earlier client of the new name; it must not block the rename.
		&xray.ClientTraffic{Email: "bob2", Up: 7},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	updated := *rec.ToClient()
	updated.Email = "bob2"
	if _, err := (&ClientService{}).Update(&InboundService{}, rec.Id, updated); err != nil {
		t.Fatalf("Update: %v", err)
	}

	var traffics []xray.ClientTraffic
	if err := db.Find(&traffics).Error; err != nil {
		t.Fatal(err)
	}
	if len(traffics) != 1 || traffics[0].Email != "bob2" || traffics[0].Up != 90 {
		t.Fatalf("traffic rows = %+v, want bob2 alone with up 90", traffics)
	}
	var ips []model.InboundClientIps
	if err := db.Find(&ips).Error; err != nil {
		t.Fatal(err)
	}
	if len(ips) != 1 || ips[0].ClientEmail != "bob2" {
		t.Fatalf("ip rows = %+v, want one for bob2", ips)
	}
}
