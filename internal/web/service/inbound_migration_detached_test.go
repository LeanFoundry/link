package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// Catches a restore erasing the usage of a client that has no inbound yet.
func TestMigrateDBKeepsUsageOfClientWithoutInbound(t *testing.T) {
	setupBulkDB(t)
	db := database.GetDB()
	for _, row := range []any{
		&model.ClientRecord{Email: "imported@example.com", SubID: "imported", Enable: true},
		&xray.ClientTraffic{Email: "imported@example.com", Enable: true, Up: 40, Total: 50},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	mkInboundStream(t, 31013, model.VLESS, `{"clients":[]}`, `{"network":"tcp"}`)

	(&InboundService{}).MigrateDB()

	if row := readTraffic(t, db, "imported@example.com"); row.Up != 40 {
		t.Fatalf("usage after migrate = %d, want 40", row.Up)
	}
}
