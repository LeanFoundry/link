package service

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
)

func TestSaveXraySettingAcceptsLegacyOutboundServers(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	pasted := `{"outbounds":[{"protocol":"socks","tag":"up","settings":{"servers":[{"address":"10.0.0.2","port":1080}]}}]}`
	svc := &XraySettingService{}
	if err := svc.SaveXraySetting(pasted); err != nil {
		t.Fatalf("save: %v", err)
	}
	stored, err := svc.GetXrayConfigTemplate()
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Outbounds []struct {
			Settings map[string]any `json:"settings"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal([]byte(stored), &cfg); err != nil || len(cfg.Outbounds) != 1 {
		t.Fatalf("stored template unreadable (%v): %s", err, stored)
	}
	if got := cfg.Outbounds[0].Settings["address"]; got != "10.0.0.2" {
		t.Fatalf("stored address = %v, want 10.0.0.2", got)
	}
}
