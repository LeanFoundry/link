package database

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// Catches a stored or restored "raw" inbound staying invisible to the "tcp" checks.
func TestInitDBStoresRawNetworkAsTCP(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x-ui.db")
	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = CloseDB() })
	legacy := &model.Inbound{
		UserId: 1, Tag: "raw", Port: 31020, Protocol: model.VLESS,
		StreamSettings: `{"network":"raw","security":"reality","rawSettings":{"acceptProxyProtocol":true}}`,
	}
	if err := db.Create(legacy).Error; err != nil {
		t.Fatal(err)
	}

	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}

	var got model.Inbound
	if err := db.First(&got, legacy.Id).Error; err != nil {
		t.Fatal(err)
	}
	var stream struct {
		Network     string          `json:"network"`
		TCPSettings map[string]bool `json:"tcpSettings"`
		RawSettings map[string]bool `json:"rawSettings"`
	}
	if err := json.Unmarshal([]byte(got.StreamSettings), &stream); err != nil {
		t.Fatal(err)
	}
	if stream.Network != "tcp" || !stream.TCPSettings["acceptProxyProtocol"] || stream.RawSettings != nil {
		t.Fatalf("stream = %s, want network tcp with the raw settings under tcpSettings", got.StreamSettings)
	}
}
