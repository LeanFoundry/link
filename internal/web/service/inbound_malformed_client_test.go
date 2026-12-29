package service

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// Catches one entry that is not a client object stopping every client's expiry handling.
func TestMalformedClientEntryDoesNotStopTheOthers(t *testing.T) {
	const email = "healthy@example.com"
	now := time.Now().UnixMilli()
	for _, tc := range []struct {
		name   string
		expiry int64
	}{
		{"renewal", now - 48*3600*1000},
		{"start after first use", -7 * 24 * 3600 * 1000},
		{"database migration", now + 24*3600*1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupBulkDB(t)
			svc := &InboundService{}
			ibID := seedRenewingClient(t, svc, 30601, email, true)
			db := database.GetDB()
			for _, table := range []any{&model.ClientRecord{}, &xray.ClientTraffic{}} {
				if err := db.Model(table).Where("email = ?", email).UpdateColumn("expiry_time", tc.expiry).Error; err != nil {
					t.Fatal(err)
				}
			}
			rec := lookupClientRecord(t, email)
			client := rec.ToClient()
			settings, err := json.Marshal(map[string]any{"clients": []any{"not an object", nil, client}})
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.Inbound{}).Where("id = ?", ibID).Update("settings", string(settings)).Error; err != nil {
				t.Fatal(err)
			}

			if tc.name == "database migration" {
				err = svc.MigrationRequirements()
			} else {
				_, _, err = svc.AddTraffic(nil, []*xray.ClientTraffic{{Email: email, Up: 100}})
			}
			if err != nil {
				t.Fatal(err)
			}

			if got := lookupClientRecord(t, email).ExpiryTime; got <= now {
				t.Fatalf("client expiry = %d, want a date after now", got)
			}
			ib, err := svc.GetInbound(ibID)
			if err != nil {
				t.Fatal(err)
			}
			clients, err := svc.GetClients(ib)
			if err != nil || len(clients) != 1 || clients[0].Email != email || clients[0].ExpiryTime <= now {
				t.Fatalf("stored clients = %+v, %v, want only the healthy one with a date after now", clients, err)
			}
		})
	}
}
