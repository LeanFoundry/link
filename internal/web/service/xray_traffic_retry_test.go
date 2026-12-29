package service

import (
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// Catches the bytes of a poll whose database write failed never being counted.
func TestFailedTrafficWriteIsCountedByALaterPoll(t *testing.T) {
	svc, counters := startCountingCore(t)
	counters.set(100)
	pollTraffic(t, svc)
	start := countedUp(t)

	const cbName = "test:fail-traffic-write"
	db := database.GetDB()
	if err := db.Callback().Raw().Before("gorm:raw").Register(cbName, func(tx *gorm.DB) {
		tx.AddError(errors.New("database is busy"))
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Callback().Raw().Remove(cbName) })

	for _, uplink := range []int64{150, 180} {
		counters.set(uplink)
		poll, err := svc.CollectTraffic()
		if err != nil {
			t.Fatal(err)
		}
		if poll.SaveErr == nil {
			t.Fatal("setup: the traffic write was not refused")
		}
	}
	if err := db.Callback().Raw().Remove(cbName); err != nil {
		t.Fatal(err)
	}

	counters.set(200)
	for range 2 {
		pollTraffic(t, svc)
		if got := countedUp(t) - start; got != 100 {
			t.Fatalf("counted %d, want each of the 100 bytes once", got)
		}
	}
}

// Catches bytes that were committed being reported as unsaved, and so counted again
// on every poll, because the maintenance after the commit panicked.
func TestPanicAfterTrafficCommitDoesNotRepeatTheBytes(t *testing.T) {
	const email = "renewing@example.com"
	setupBulkDB(t)
	svc := &InboundService{}
	seedRenewingClient(t, svc, 30403, email, true)
	db := database.GetDB()
	// Only the renewal after the commit reads this table.
	if err := db.Callback().Query().Before("gorm:query").Register("test:panic", func(tx *gorm.DB) {
		if tx.Statement.Table == "client_inbounds" {
			panic("maintenance failed")
		}
	}); err != nil {
		t.Fatal(err)
	}

	_, _, err := svc.AddTraffic(nil, []*xray.ClientTraffic{{Email: email, Up: 100}})
	if err != nil {
		t.Fatalf("AddTraffic after its commit = %v, want nil", err)
	}
	if got := readTraffic(t, db, email).Up; got != 100 {
		t.Fatalf("up = %d, want the 100 committed bytes", got)
	}
}
