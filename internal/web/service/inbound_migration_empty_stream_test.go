package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// Catches one inbound without stream settings rolling back the whole migration.
func TestMigrationRequirementsAcceptsEmptyStreamSettings(t *testing.T) {
	setupBulkDB(t)
	ib := &model.Inbound{
		UserId: 1, Tag: "no-stream", Port: 31011, Protocol: model.VLESS,
		Settings: `{"clients":[{"email":"kept@example.com","id":"id-1"}]}`, StreamSettings: "",
	}
	if err := database.GetDB().Create(ib).Error; err != nil {
		t.Fatal(err)
	}

	if err := (&InboundService{}).MigrationRequirements(); err != nil {
		t.Fatalf("MigrationRequirements: %v", err)
	}
	readTraffic(t, database.GetDB(), "kept@example.com")
}
