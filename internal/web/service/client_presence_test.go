package service

import (
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// Catches "connected since" resetting on a short gap, or surviving a long one.
func TestConnectedSinceHonoursGracePeriod(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	if err := database.GetDB().Create(&model.ClientRecord{Email: "since@x", Enable: true}).Error; err != nil {
		t.Fatal(err)
	}
	newProcess := func() {
		p := xray.NewTestProcess(&xray.Config{}, filepath.Join(t.TempDir(), "config.json"))
		t.Cleanup(SetXrayProcessForTest(p))
	}
	newProcess()
	inbounds := &InboundService{}
	active := []string{"since@x"}
	for _, step := range []struct {
		name      string
		now       int64
		active    []string
		restart   bool
		wantSince int64
	}{
		{name: "first poll", now: 1000, active: active, wantSince: 1000},
		{name: "next poll", now: 6000, active: active, wantSince: 1000},
		{name: "idle poll inside grace", now: 11000, wantSince: 1000},
		{name: "back just inside grace", now: 6000 + onlineGracePeriodMs - 1, active: active, wantSince: 1000},
		{name: "xray restarted inside grace", now: 30000, active: active, restart: true, wantSince: 1000},
		{name: "gone for the whole grace", now: 30000 + onlineGracePeriodMs},
		{name: "back after the gap", now: 60000, active: active, wantSince: 60000},
		{name: "gap with no poll in between", now: 60000 + onlineGracePeriodMs, active: active, wantSince: 60000 + onlineGracePeriodMs},
	} {
		if step.restart {
			newProcess()
		}
		inbounds.refreshLocalOnline(step.active, nil, nil, step.now)
		got, err := inbounds.connectedDevices(step.now)
		if err != nil {
			t.Fatal(err)
		}
		if step.wantSince == 0 {
			if len(got) != 0 {
				t.Fatalf("%s: got %+v, want nobody connected", step.name, got)
			}
			continue
		}
		if len(got) != 1 || got[0].ConnectedSince != step.wantSince {
			t.Fatalf("%s: got %+v, want connected since %d", step.name, got, step.wantSince)
		}
	}
}
