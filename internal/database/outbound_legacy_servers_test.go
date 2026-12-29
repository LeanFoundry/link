package database

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func TestRewriteLegacyOutboundServers(t *testing.T) {
	const id = "a17e367c-2074-4d3e-aaeb-fbef5dfde7e7"
	tests := []struct {
		name         string
		protocol     string
		settings     string
		wantSettings string
	}{
		{"socks with a user", "socks", `{"servers":[{"address":"10.0.0.2","port":1080,"users":[{"user":"u","pass":"p","level":1}]}]}`, `{"address":"10.0.0.2","port":1080,"user":"u","pass":"p","level":1}`},
		{"http without users keeps its headers", "http", `{"servers":[{"address":"10.0.0.2","port":8080,"users":[]}],"headers":{"X-A":"b"}}`, `{"address":"10.0.0.2","port":8080,"headers":{"X-A":"b"}}`},
		{"trojan", "trojan", `{"servers":[{"address":"10.0.0.2","port":443,"password":"p","email":"e"}]}`, `{"address":"10.0.0.2","port":443,"password":"p","email":"e"}`},
		{"shadowsocks", "shadowsocks", `{"servers":[{"address":"10.0.0.2","port":8388,"method":"aes-256-gcm","password":"p"}]}`, `{"address":"10.0.0.2","port":8388,"method":"aes-256-gcm","password":"p"}`},
		{"vmess", "vmess", `{"vnext":[{"address":"10.0.0.2","port":443,"users":[{"id":"` + id + `","security":"auto"}]}]}`, `{"address":"10.0.0.2","port":443,"id":"` + id + `","security":"auto"}`},
		{"vless in upper case", "VLESS", `{"vnext":[{"address":"10.0.0.2","port":443,"users":[{"id":"` + id + `","encryption":"none","flow":"xtls-rprx-vision"}]}]}`, `{"address":"10.0.0.2","port":443,"id":"` + id + `","encryption":"none","flow":"xtls-rprx-vision"}`},
		{"a flat address wins over leftover servers", "socks", `{"address":"10.0.0.9","port":1,"servers":[{"address":"10.0.0.2","port":1080}]}`, `{"address":"10.0.0.9","port":1}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{"outbounds":[{"protocol":"` + tc.protocol + `","tag":"up","settings":` + tc.settings + `}]}`
			if err := xray.ValidateOutboundConfig(onlyOutbound(t, raw)); err == nil {
				t.Fatal("the vendored core accepts this format, so the case proves nothing")
			}
			updated, changed, err := RewriteLegacyOutboundServers(raw)
			if err != nil || !changed {
				t.Fatalf("rewrite: changed=%v err=%v", changed, err)
			}
			outbound := onlyOutbound(t, updated)
			var got struct {
				Settings map[string]any `json:"settings"`
			}
			var want map[string]any
			if err := json.Unmarshal(outbound, &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tc.wantSettings), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Settings, want) {
				t.Fatalf("settings = %v, want %v", got.Settings, want)
			}
			if err := xray.ValidateOutboundConfig(outbound); err != nil {
				t.Fatalf("xray-core refuses the rewritten outbound: %v", err)
			}
		})
	}
}

func TestRewriteLegacyOutboundServersLeavesOthersAlone(t *testing.T) {
	for name, outbound := range map[string]string{
		"several servers have no flat form": `{"protocol":"socks","settings":{"servers":[{"address":"10.0.0.2","port":1},{"address":"10.0.0.3","port":1}]}}`,
		"dns servers are another setting":   `{"protocol":"freedom","settings":{"servers":[{"address":"10.0.0.2"}]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			raw := `{"outbounds":[` + outbound + `]}`
			updated, changed, err := RewriteLegacyOutboundServers(raw)
			if err != nil || changed || updated != raw {
				t.Fatalf("changed=%v err=%v template=%s", changed, err, updated)
			}
		})
	}
}

func TestSeedersFlattenStoredLegacyOutboundServers(t *testing.T) {
	if err := InitDB(filepath.Join(t.TempDir(), "x-ui.db")); err != nil {
		t.Fatalf("init db: %v", err)
	}
	t.Cleanup(func() { _ = CloseDB() })
	legacy := `{"outbounds":[{"protocol":"socks","tag":"up","settings":{"servers":[{"address":"10.0.0.2","port":1080}]}}]}`
	// The second round is a backup restored after the first upgrade.
	for round := 1; round <= 2; round++ {
		seedTemplate(t, legacy)
		if err := runSeeders(false); err != nil {
			t.Fatalf("round %d: runSeeders: %v", round, err)
		}
		if err := xray.ValidateOutboundConfig(onlyOutbound(t, storedTemplate(t))); err != nil {
			t.Fatalf("round %d: xray-core refuses the stored outbound: %v", round, err)
		}
	}
}

func onlyOutbound(t *testing.T, template string) json.RawMessage {
	t.Helper()
	var cfg struct {
		Outbounds []json.RawMessage `json:"outbounds"`
	}
	if err := json.Unmarshal([]byte(template), &cfg); err != nil || len(cfg.Outbounds) != 1 {
		t.Fatalf("template unreadable (%v): %s", err, template)
	}
	return cfg.Outbounds[0]
}
