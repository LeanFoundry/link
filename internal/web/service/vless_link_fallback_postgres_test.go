package service

import (
	"fmt"
	"testing"
	"time"
)

// Catches a unix-socket child keeping its own endpoint in share links on PostgreSQL.
func TestUnixSocketFallbackProjectsThroughMasterOnPostgres(t *testing.T) {
	db := durablePostgresDB(t)
	suffix := time.Now().UnixNano()
	dest := fmt.Sprintf("@pg-fallback-%d", suffix)
	master := durableTestInbound(fmt.Sprintf("pg-master-%d", suffix), 20000+int(suffix%20000))
	master.Settings = fmt.Sprintf(`{"clients":[],"fallbacks":[{"dest":%q}]}`, dest)
	if err := db.Create(master).Error; err != nil {
		t.Fatalf("create master: %v", err)
	}
	t.Cleanup(func() { _ = db.Delete(master).Error })

	child := durableTestInbound(fmt.Sprintf("pg-child-%d", suffix), 1)
	child.Listen = dest
	if !newVlessLinkBuilder("example.com").projectThroughFallbackMaster(child) || child.Port != master.Port {
		t.Fatalf("child port = %d, want the master's %d", child.Port, master.Port)
	}
}
