package database

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// Catches clients an admin switched off before the marker existed coming back at renewal.
func TestInitDBMarksClientsDisabledBeforeTheMarkerExisted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x-ui.db")
	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = CloseDB() })
	past, future := time.Now().Add(-time.Hour).UnixMilli(), time.Now().Add(time.Hour).UnixMilli()
	cases := []struct {
		email   string
		enable  bool
		expiry  int64
		used    int64
		stats   bool
		blocked bool
	}{
		{"by-hand", false, future, 10, true, true},
		{"by-hand-never-expires", false, 0, 10, true, true},
		{"by-hand-delayed-start", false, -86400000, 0, true, true},
		{"by-hand-no-stats", false, future, 0, false, true},
		{"expired", false, past, 10, true, false},
		{"over-quota", false, future, 100, true, false},
		{"enabled", true, future, 10, true, false},
	}
	for _, tc := range cases {
		rec := &model.ClientRecord{Email: tc.email, SubID: tc.email, TotalGB: 100, ExpiryTime: tc.expiry}
		if err := db.Create(rec).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(rec).UpdateColumn("enable", tc.enable).Error; err != nil {
			t.Fatal(err)
		}
		if tc.stats {
			if err := db.Create(&xray.ClientTraffic{Email: tc.email, Enable: tc.enable, Total: 100, Up: tc.used, ExpiryTime: tc.expiry}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := db.Where("seeder_name = ?", "OperatorDisabledBackfill").Delete(&model.HistoryOfSeeders{}).Error; err != nil {
		t.Fatal(err)
	}

	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		var got model.ClientRecord
		if err := db.Where("email = ?", tc.email).First(&got).Error; err != nil {
			t.Fatal(err)
		}
		if got.DisabledByOperator != tc.blocked {
			t.Errorf("%s: disabled_by_operator = %v, want %v", tc.email, got.DisabledByOperator, tc.blocked)
		}
	}

	// Later starts must not mark a client the system disabled and an admin then extended.
	if err := db.Model(&model.ClientRecord{}).Where("email = ?", "expired").UpdateColumn("expiry_time", future).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&xray.ClientTraffic{}).Where("email = ?", "expired").UpdateColumn("expiry_time", future).Error; err != nil {
		t.Fatal(err)
	}
	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}
	var later model.ClientRecord
	if err := db.Where("email = ?", "expired").First(&later).Error; err != nil {
		t.Fatal(err)
	}
	if later.DisabledByOperator {
		t.Error("the backfill ran again on a later start")
	}
}
