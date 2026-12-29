package service

import (
	"encoding/json"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

const sharedHostStream = `{"network":"ws","security":"none","wsSettings":{"path":"/vless","host":"vpn.example.com"},` +
	`"externalProxy":[{"forceTls":"tls","dest":"vpn.example.com","port":443}]}`

func hostOf(t *testing.T, stream []byte) string {
	t.Helper()
	var parsed struct {
		WS struct {
			Host string `json:"host"`
		} `json:"wsSettings"`
	}
	if err := json.Unmarshal(stream, &parsed); err != nil {
		t.Fatalf("stream %s: %v", stream, err)
	}
	return parsed.WS.Host
}

// A reverse proxy picks its site by the Host header, so an address must not send another one's name.
func TestConnectionLinkSendsItsOwnHost(t *testing.T) {
	inbound := &model.Inbound{Id: 1, Protocol: model.VLESS, Port: 10000, Settings: `{"decryption":"none"}`, StreamSettings: sharedHostStream}
	for _, tc := range []struct{ name, address, want string }{
		{"the inbound's own endpoint keeps its Host", "vpn.example.com", "vpn.example.com"},
		{"another address sends its own name", "home.example.org", "home.example.org"},
		{"an IP address has no name to send", "203.0.113.7", "vpn.example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outbound, ok := SingboxOutbound(connectionLink(VPNProfile{Address: tc.address, Port: 443, SNI: tc.address, UUID: "id-1", Email: "a@x"}, inbound))
			if !ok {
				t.Fatal("link is not usable")
			}
			headers := outbound["transport"].(map[string]any)["headers"].(map[string]string)
			if headers["Host"] != tc.want {
				t.Fatalf("Host = %q, want %q", headers["Host"], tc.want)
			}
		})
	}
}

// The core answers 404 to any Host but the inbound's, so a second name must lift that check.
func TestCoreAcceptsEveryConnectionHost(t *testing.T) {
	setupBulkDB(t)
	ws := mkInboundStream(t, 30611, model.VLESS, `{"clients": []}`, sharedHostStream)
	running := func() string {
		t.Helper()
		cfg, err := (&XrayService{}).GetXrayConfig()
		if err != nil {
			t.Fatal(err)
		}
		var full string
		found := false
		for _, in := range cfg.InboundConfigs {
			if in.Tag == ws.Tag {
				full, found = hostOf(t, in.StreamSettings), true
			}
		}
		if !found {
			t.Fatal("inbound missing from the config")
		}
		stored := mustInbound(t, ws.Id)
		hot, err := (&InboundService{}).buildInboundForLocalRuntime(database.GetDB(), &stored)
		if err != nil {
			t.Fatal(err)
		}
		if got := hostOf(t, []byte(hot.StreamSettings)); got != full {
			t.Fatalf("live update Host = %q, full config Host = %q", got, full)
		}
		return full
	}
	svc := &ConnectionService{}

	_, restart, err := svc.Add(&InboundService{}, 1, wsConnectionInput("cloudflare", ws.Id))
	if err != nil || restart || running() != "vpn.example.com" {
		t.Fatalf("same name: restart %v, Host %q, %v", restart, running(), err)
	}

	in := wsConnectionInput("direct", ws.Id)
	in.Type, in.Address, in.Enabled = model.ConnectionWSDirect, "home.example.org", false
	view, restart, err := svc.Add(&InboundService{}, 1, in)
	if err != nil || !restart || running() != "" {
		t.Fatalf("second name: restart %v, Host %q, %v", restart, running(), err)
	}

	in.Enabled = true
	if _, restart, err = svc.Update(&InboundService{}, view.Id, in); err != nil || restart {
		t.Fatalf("switching on: restart %v, %v; the core already accepts it", restart, err)
	}
	stored := mustInbound(t, ws.Id)
	if hostOf(t, []byte(stored.StreamSettings)) != "vpn.example.com" {
		t.Fatal("the stored inbound lost its Host")
	}
}
