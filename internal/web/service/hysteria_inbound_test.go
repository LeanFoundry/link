package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/xtls/xray-core/common/protocol/tls/cert"
	"github.com/xtls/xray-core/infra/conf"
	hysteriaproxy "github.com/xtls/xray-core/proxy/hysteria"
	hysteriaaccount "github.com/xtls/xray-core/proxy/hysteria/account"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func hysteriaStream(t *testing.T) string {
	t.Helper()
	generated, _ := cert.MustGenerate(nil)
	certPEM, keyPEM := generated.ToPEM()
	raw, err := json.Marshal(map[string]any{
		"network":  "hysteria",
		"security": "tls",
		"tlsSettings": map[string]any{
			"alpn": []string{"h3"},
			"certificates": []any{map[string]any{
				"certificate": strings.Split(strings.TrimSpace(string(certPEM)), "\n"),
				"key":         strings.Split(strings.TrimSpace(string(keyPEM)), "\n"),
			}},
		},
		"hysteriaSettings": map[string]any{"version": 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func hysteriaInbound(t *testing.T, port int) *model.Inbound {
	t.Helper()
	return &model.Inbound{
		Enable:         true,
		Port:           port,
		Protocol:       "hysteria",
		Settings:       `{"version":2,"clients":[{"id":"b831381d-6324-4d53-ad4f-8cda48b30812","email":"hy@x","enable":true}]}`,
		StreamSettings: hysteriaStream(t),
	}
}

func storedStreamNetwork(t *testing.T, id int) string {
	t.Helper()
	var row model.Inbound
	if err := database.GetDB().First(&row, id).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	var stream struct {
		Network string `json:"network"`
	}
	_ = json.Unmarshal([]byte(row.StreamSettings), &stream)
	return stream.Network
}

// Clearing the stream on save leaves a hysteria inbound Xray cannot start.
func TestHysteriaStreamSettingsSurviveSave(t *testing.T) {
	setupConflictDB(t)
	svc := &InboundService{}
	added, _, err := svc.AddInbound(hysteriaInbound(t, 8443))
	if err != nil {
		t.Fatalf("AddInbound: %v", err)
	}
	if got := storedStreamNetwork(t, added.Id); got != "hysteria" {
		t.Fatalf("network after add = %q, want hysteria", got)
	}

	update := *added
	update.StreamSettings = hysteriaStream(t)
	update.Remark = "renamed"
	if _, _, err := svc.UpdateInbound(&update); err != nil {
		t.Fatalf("UpdateInbound: %v", err)
	}
	if got := storedStreamNetwork(t, added.Id); got != "hysteria" {
		t.Fatalf("network after update = %q, want hysteria", got)
	}
}

// Hysteria is QUIC: it shares a port number with a TCP inbound without a conflict.
func TestHysteriaSharesPortWithTCP(t *testing.T) {
	setupConflictDB(t)
	seedInboundConflict(t, "in-8443-tcp", "", 8443, model.VLESS, `{"network":"tcp"}`, `{"clients":[]}`)

	added, _, err := (&InboundService{}).AddInbound(hysteriaInbound(t, 8443))
	if err != nil {
		t.Fatalf("AddInbound: %v", err)
	}
	if added.Tag != "in-8443-udp" {
		t.Fatalf("tag = %q, want in-8443-udp", added.Tag)
	}
}

// The generated inbound must be built, and accepted by xray-core's own config loader.
func TestGetXrayConfigHysteriaLoadsInCore(t *testing.T) {
	setupSettingTestDB(t)
	ib := hysteriaInbound(t, 8443)
	ib.Tag = "in-8443-udp"
	if err := database.GetDB().Create(ib).Error; err != nil {
		t.Fatalf("create: %v", err)
	}
	clients := []model.Client{{Email: "hy@x", ID: "b831381d-6324-4d53-ad4f-8cda48b30812", Enable: true}}
	if err := (&ClientService{}).SyncInbound(nil, ib.Id, clients); err != nil {
		t.Fatalf("SyncInbound: %v", err)
	}

	cfg, err := (&XrayService{}).GetXrayConfig()
	if err != nil {
		t.Fatalf("GetXrayConfig: %v", err)
	}
	var generated []byte
	for i := range cfg.InboundConfigs {
		if cfg.InboundConfigs[i].Tag == ib.Tag {
			if generated, err = json.Marshal(cfg.InboundConfigs[i]); err != nil {
				t.Fatalf("marshal: %v", err)
			}
		}
	}
	if generated == nil {
		t.Fatal("hysteria inbound missing from the generated config")
	}
	var detour conf.InboundDetourConfig
	if err := json.NewDecoder(strings.NewReader(string(generated))).Decode(&detour); err != nil {
		t.Fatalf("decode: %v", err)
	}
	built, err := detour.Build()
	if err != nil {
		t.Fatalf("xray-core refused the inbound: %v", err)
	}
	proxy, err := built.ProxySettings.GetInstance()
	if err != nil {
		t.Fatalf("proxy settings: %v", err)
	}
	server, ok := proxy.(*hysteriaproxy.ServerConfig)
	if !ok || len(server.Users) != 1 {
		t.Fatalf("proxy config = %T %v, want one hysteria user", proxy, proxy)
	}
	account, err := server.Users[0].Account.GetInstance()
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if got := account.(*hysteriaaccount.Account).Auth; got != clients[0].ID {
		t.Fatalf("auth = %q, want the client UUID", got)
	}
}
