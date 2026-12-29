package service

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
)

// A reconnecting ppp link or a removed interface makes the summed counters drop.
func TestGetStatusNetRateWhenCountersGoBackwards(t *testing.T) {
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))

	last := &Status{T: time.Now().Add(-2 * time.Second)}
	last.NetTraffic.Sent = 1 << 63
	last.NetTraffic.Recv = 1 << 63

	status := (&ServerService{}).GetStatus(last)
	if status.NetIO.Up != 0 || status.NetIO.Down != 0 {
		t.Fatalf("net speed up=%d down=%d, want 0 when the counters went backwards", status.NetIO.Up, status.NetIO.Down)
	}
}
