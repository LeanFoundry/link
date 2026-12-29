package job

import (
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func seedScheduledInbound(t *testing.T, period string, resetDay int, marker int64) *model.Inbound {
	t.Helper()
	ib := &model.Inbound{
		UserId: 1, Enable: true, Port: 41300, Protocol: model.VLESS, Tag: "inbound-catchup",
		TrafficReset: period, TrafficResetDay: resetDay, Up: 600, Down: 500,
		LastScheduledResetTime: marker, Settings: `{"clients":[]}`,
	}
	if err := database.GetDB().Create(ib).Error; err != nil {
		t.Fatalf("create inbound: %v", err)
	}
	return ib
}

func reloadInbound(t *testing.T, id int) model.Inbound {
	t.Helper()
	var got model.Inbound
	if err := database.GetDB().First(&got, id).Error; err != nil {
		t.Fatalf("reload inbound: %v", err)
	}
	return got
}

// Catches a reset lost to downtime, and a catch-up that fires more than once.
func TestTrafficResetCatchUp_MissedPeriodResetsOnce(t *testing.T) {
	longAgo := time.Now().AddDate(0, -3, 0).UnixMilli()
	notToday := time.Now().UTC().AddDate(0, 0, -2).Day()
	for _, tc := range []struct {
		period string
		day    int
	}{{"hourly", 1}, {"daily", 1}, {"weekly", 1}, {"monthly", notToday}} {
		t.Run(tc.period, func(t *testing.T) {
			initResetJobDB(t)
			ib := seedScheduledInbound(t, tc.period, tc.day, longAgo)

			NewTrafficResetCatchUpJob(time.UTC).Run()
			if got := reloadInbound(t, ib.Id); got.Up != 0 || got.Down != 0 {
				t.Fatalf("missed reset not caught up: up=%d down=%d", got.Up, got.Down)
			}

			if err := database.GetDB().Model(ib).Update("up", 7).Error; err != nil {
				t.Fatal(err)
			}
			NewTrafficResetCatchUpJob(time.UTC).Run()
			if got := reloadInbound(t, ib.Id); got.Up != 7 {
				t.Fatalf("catch-up ran twice for one period: up=%d", got.Up)
			}
		})
	}
}

// Catches the upgrade wiping every counter: no marker yet means nothing is known to be missed.
func TestTrafficResetCatchUp_FirstRunOnlyInitialisesMarker(t *testing.T) {
	initResetJobDB(t)
	ib := seedScheduledInbound(t, "daily", 1, 0)

	NewTrafficResetCatchUpJob(time.UTC).Run()

	got := reloadInbound(t, ib.Id)
	if got.Up != 600 || got.Down != 500 {
		t.Fatalf("first run reset the counters: up=%d down=%d", got.Up, got.Down)
	}
	if got.LastScheduledResetTime == 0 {
		t.Fatal("marker not initialised")
	}
}

// Catches a newly chosen schedule being treated as already overdue.
func TestTrafficResetCatchUp_ScheduleChangeIsNotOverdue(t *testing.T) {
	initResetJobDB(t)
	ib := seedScheduledInbound(t, "never", 1, time.Now().AddDate(0, -3, 0).UnixMilli())

	edit := reloadInbound(t, ib.Id)
	edit.TrafficReset = "daily"
	if _, _, err := (&service.InboundService{}).UpdateInbound(&edit); err != nil {
		t.Fatalf("UpdateInbound: %v", err)
	}
	NewTrafficResetCatchUpJob(time.UTC).Run()

	if got := reloadInbound(t, ib.Id); got.Up != 600 {
		t.Fatalf("switching the schedule on reset the counters: up=%d", got.Up)
	}
}

// Catches a new inbound losing its first reset to downtime for lack of a marker.
func TestTrafficResetCatchUp_NewInboundIsTrackedFromCreation(t *testing.T) {
	initResetJobDB(t)
	before := time.Now().UnixMilli()

	ib, _, err := (&service.InboundService{}).AddInbound(&model.Inbound{
		UserId: 1, Port: 41301, Protocol: model.VLESS, TrafficReset: "daily",
		Settings: `{"clients":[],"decryption":"none"}`,
	})
	if err != nil {
		t.Fatalf("AddInbound: %v", err)
	}

	if got := reloadInbound(t, ib.Id).LastScheduledResetTime; got < before {
		t.Fatalf("marker = %d, want at least %d", got, before)
	}
}
