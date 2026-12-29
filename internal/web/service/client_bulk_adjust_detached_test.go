package service

import (
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// Catches an adjustment of a detached client that the next attach would overwrite.
func TestBulkAdjustUpdatesRecordOfClientWithoutInbound(t *testing.T) {
	setupBulkDB(t)
	db := database.GetDB()
	const day = int64(24 * time.Hour / time.Millisecond)
	expiry := time.Now().UnixMilli() + day
	rec := &model.ClientRecord{Email: "bob", SubID: "bob-sub", Enable: true, ExpiryTime: expiry, TotalGB: 100}
	for _, row := range []any{rec, &xray.ClientTraffic{Email: "bob", Enable: true, ExpiryTime: expiry, Total: 100}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	res, _, err := (&ClientService{}).BulkAdjust(&InboundService{}, []string{"bob"}, 30, 50, "")
	if err != nil || res.Adjusted != 1 {
		t.Fatalf("BulkAdjust: adjusted=%d err=%v", res.Adjusted, err)
	}

	var got model.ClientRecord
	if err := db.First(&got, rec.Id).Error; err != nil {
		t.Fatal(err)
	}
	if got.ExpiryTime != expiry+30*day || got.TotalGB != 150 {
		t.Fatalf("record expiry=%d total=%d, want %d and 150", got.ExpiryTime, got.TotalGB, expiry+30*day)
	}
}
