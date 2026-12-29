package database

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func requireOwnerOnly(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("%s perm = %o, want 600", filepath.Base(path), perm)
	}
}

func TestRestoreSQLiteCreatesOwnerOnlyFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not meaningful on Windows")
	}
	dir := t.TempDir()
	dump := filepath.Join(dir, "x.dump")
	if err := os.WriteFile(dump, []byte("CREATE TABLE t(v TEXT);"), 0o600); err != nil {
		t.Fatalf("write dump: %v", err)
	}
	dst := filepath.Join(dir, "new.db")
	if err := RestoreSQLite(dump, dst); err != nil {
		t.Fatalf("RestoreSQLite: %v", err)
	}
	requireOwnerOnly(t, dst)
}

// The export fails on the unreachable source, so the file left is the one SQLite would have filled.
func TestExportPostgresToSQLiteKeepsDestinationOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not meaningful on Windows")
	}
	dst := filepath.Join(t.TempDir(), "migration.db")
	if err := os.WriteFile(dst, []byte("stale"), 0o644); err != nil {
		t.Fatalf("write destination: %v", err)
	}
	if err := ExportPostgresToSQLite("postgres://x@127.0.0.1:1/x?sslmode=disable&connect_timeout=2", dst); err == nil {
		t.Fatal("ExportPostgresToSQLite reached a server on port 1")
	}
	requireOwnerOnly(t, dst)
	if data, err := os.ReadFile(dst); err != nil || len(data) != 0 {
		t.Fatalf("destination = %q, %v; want it truncated", data, err)
	}
}
