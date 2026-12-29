package database

import (
	"context"
	"path/filepath"
	"testing"
)

func TestInitDBSetsPragmasOnEveryPooledConnection(t *testing.T) {
	t.Setenv("XUI_DB_JOURNAL_MODE", "")
	t.Setenv("XUI_DB_CACHE_MB", "7")
	t.Setenv("XUI_DB_MMAP_MB", "3")
	if err := InitDB(filepath.Join(t.TempDir(), "x-ui.db")); err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = CloseDB() })
	sqlDB, err := GetDB().DB()
	if err != nil {
		t.Fatalf("pool: %v", err)
	}

	ctx := context.Background()
	// Holding each connection forces the pool to open a different one for the next.
	for i := range 4 {
		conn, err := sqlDB.Conn(ctx)
		if err != nil {
			t.Fatalf("conn %d: %v", i, err)
		}
		defer conn.Close()
		for pragma, want := range map[string]int64{"cache_size": -7 * 1024, "mmap_size": 3 << 20, "temp_store": 2} {
			var got int64
			if err := conn.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil {
				t.Fatalf("conn %d %s: %v", i, pragma, err)
			}
			if got != want {
				t.Errorf("conn %d: %s = %d, want %d", i, pragma, got, want)
			}
		}
	}
}
