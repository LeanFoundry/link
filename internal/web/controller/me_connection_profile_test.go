package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const (
	bobToken   = "existing12345678"
	bobUUID    = "11111111-2222-3333-4444-555555555555"
	profilePin = "bGl2ZS1wdWJsaWMta2V5LXNoYTI1Ni1waW4tMDAwMDA="
)

func seedConnection(t *testing.T, slug string, kind model.ConnectionType, inboundID, order int, address string, port int) *model.Connection {
	t.Helper()
	conn := &model.Connection{
		Name: slug, Slug: slug, Type: kind, Enabled: true,
		InboundId: inboundID, SortOrder: order, Address: address, Port: port,
	}
	if kind == model.ConnectionHysteria2 {
		conn.PublicKeySha256 = profilePin
	}
	if err := database.GetDB().Create(conn).Error; err != nil {
		t.Fatalf("seed connection: %v", err)
	}
	return conn
}

// seedThreeConnections offers bob Cloudflare and Direct on his WebSocket inbound, and Hysteria2.
func seedThreeConnections(t *testing.T) (hysteriaInboundID int) {
	t.Helper()
	settings, _ := json.Marshal(map[string]any{
		"version": 2,
		"clients": []map[string]any{{"id": bobUUID, "email": "bob@example.com", "enable": true, "subId": bobToken}},
	})
	ib := &model.Inbound{
		UserId: 1, Remark: "udp", Enable: true, Port: 8443, Protocol: model.Hysteria, Tag: "inbound-8443",
		Settings: string(settings), StreamSettings: `{"network":"hysteria","security":"tls"}`,
	}
	if err := database.GetDB().Create(ib).Error; err != nil {
		t.Fatalf("seed hysteria inbound: %v", err)
	}
	seedConnection(t, "cloudflare", model.ConnectionWSCDN, 1, 1, "cdn.example.com", 443)
	seedConnection(t, "direct", model.ConnectionWSDirect, 1, 2, "direct.example.com", 2096)
	seedConnection(t, "udp", model.ConnectionHysteria2, ib.Id, 3, "udp.example.com", 8443)
	return ib.Id
}

func compactJSON(t *testing.T, raw []byte) string {
	t.Helper()
	var out bytes.Buffer
	if err := json.Compact(&out, raw); err != nil {
		t.Fatalf("compact %s: %v", raw, err)
	}
	return out.String()
}

type servedProfile struct {
	Outbounds []struct {
		Type       string `json:"type"`
		Server     string `json:"server"`
		ServerPort int    `json:"server_port"`
		UUID       string `json:"uuid"`
		Password   string `json:"password"`
		TLS        struct {
			ServerName string   `json:"server_name"`
			Pins       []string `json:"certificate_public_key_sha256"`
		} `json:"tls"`
	} `json:"outbounds"`
	Route struct {
		Final string `json:"final"`
	} `json:"route"`
}

// summary is what tells one profile from another: protocol, endpoint, credential, trust and mode.
func summary(t *testing.T, url string) string {
	t.Helper()
	status, header, body := getBody(t, &http.Client{}, url)
	var p servedProfile
	if status != http.StatusOK || json.Unmarshal(body, &p) != nil || len(p.Outbounds) == 0 {
		t.Fatalf("GET %s = %d %s", url, status, body)
	}
	if header.Get("Cache-Control") != "no-store" || header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("GET %s: headers %v", url, header)
	}
	out := p.Outbounds[0]
	got, _ := json.Marshal([]any{out.Type, out.Server, out.ServerPort, out.UUID + out.Password, out.TLS.ServerName, out.TLS.Pins, p.Route.Final})
	return string(got)
}

func TestEachConnectionURLServesItsOwnServerAndMode(t *testing.T) {
	idp := newMockOIDCProvider(t)
	srv := newOIDCTestServer(t, idp)
	seedThreeConnections(t)

	for slug, want := range map[string]string{
		"cloudflare": `["vless","cdn.example.com",443,"` + bobUUID + `","cdn.example.com",null,`,
		"direct":     `["vless","direct.example.com",2096,"` + bobUUID + `","direct.example.com",null,`,
		"udp":        `["hysteria2","udp.example.com",8443,"` + bobUUID + `","udp.example.com",["` + profilePin + `"],`,
	} {
		for file, final := range map[string]string{"split.json": `"direct"]`, "full.json": `"vpn"]`} {
			t.Run(slug+"/"+file, func(t *testing.T) {
				if got := summary(t, srv.URL+"/p/"+bobToken+"/"+slug+"/"+file); got != want+final {
					t.Fatalf("profile = %s, want %s", got, want+final)
				}
			})
		}
	}
}

func TestSingboxJSONServesTheFirstEnabledConnectionInSplitMode(t *testing.T) {
	idp := newMockOIDCProvider(t)
	srv := newOIDCTestServer(t, idp)
	seedThreeConnections(t)
	url := srv.URL + "/p/" + bobToken + "/singbox.json"
	set := func(slug, column string, value any) {
		t.Helper()
		if err := database.GetDB().Model(&model.Connection{}).Where("slug = ?", slug).Update(column, value).Error; err != nil {
			t.Fatal(err)
		}
	}
	serves := func(server string) {
		t.Helper()
		if got := summary(t, url); !strings.Contains(got, `"`+server+`"`) || !strings.HasSuffix(got, `"direct"]`) {
			t.Fatalf("singbox.json = %s, want %s in split mode", got, server)
		}
	}

	serves("cdn.example.com")
	set("udp", "sort_order", 0)
	serves("udp.example.com")
	set("udp", "enabled", false)
	serves("cdn.example.com")
	set("direct", "sort_order", 1)
	serves("cdn.example.com") // equal order: the lower id wins
	set("cloudflare", "enabled", false)
	serves("direct.example.com")
}

// Every refusal must look the same, so an answer does not reveal what is wrong.
func TestProfileURLRefusalsAreIndistinguishable(t *testing.T) {
	update := func(t *testing.T, table any, where string, values map[string]any) {
		t.Helper()
		result := database.GetDB().Model(table).Where(where).Updates(values)
		if result.Error != nil || result.RowsAffected == 0 {
			t.Fatalf("update %s: %v, %d rows", where, result.Error, result.RowsAffected)
		}
	}
	bobRecord, bobUsage := "email = 'bob@example.com'", &xray.ClientTraffic{}
	past := time.Now().Add(-time.Hour).UnixMilli()
	cases := []struct {
		name, token, slug string
		handsOver         bool // singbox.json moves on to the next connection
		change            func(t *testing.T)
	}{
		{name: "unknown connection", slug: "nowhere"},
		{name: "disabled connection", handsOver: true, change: func(t *testing.T) {
			update(t, &model.Connection{}, "slug = 'cloudflare'", map[string]any{"enabled": false})
		}},
		{name: "disabled client", change: func(t *testing.T) {
			update(t, &model.ClientRecord{}, bobRecord, map[string]any{"enable": false})
		}},
		{name: "expired client", change: func(t *testing.T) {
			update(t, &model.ClientRecord{}, bobRecord, map[string]any{"expiry_time": past})
		}},
		{name: "expired usage row", change: func(t *testing.T) {
			update(t, bobUsage, bobRecord, map[string]any{"expiry_time": past})
		}},
		{name: "over-quota client", change: func(t *testing.T) {
			update(t, bobUsage, bobRecord, map[string]any{"total": 100, "up": 60, "down": 40})
		}},
		{name: "not attached to the inbound", handsOver: true, change: func(t *testing.T) {
			update(t, &model.Inbound{}, "id = 1", map[string]any{"settings": `{"clients":[],"decryption":"none"}`})
		}},
		{name: "switched off on the inbound", handsOver: true, change: func(t *testing.T) {
			update(t, &model.Inbound{}, "id = 1", map[string]any{
				"settings": `{"clients":[{"id":"` + bobUUID + `","email":"bob@example.com","enable":false}],"decryption":"none"}`,
			})
		}},
		{name: "disabled inbound", handsOver: true, change: func(t *testing.T) {
			update(t, &model.Inbound{}, "id = 1", map[string]any{"enable": false})
		}},
		{name: "unknown token", token: "unknown-token-0001"},
		{name: "long unknown token", token: strings.Repeat("x", 40)},
		{name: "short token", token: "short"},
		{name: "stored short subId", token: "short-sub-0001", change: func(t *testing.T) {
			update(t, &model.ClientRecord{}, bobRecord, map[string]any{"sub_id": "short-sub-0001"})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			idp := newMockOIDCProvider(t)
			srv := newOIDCTestServer(t, idp)
			seedThreeConnections(t)
			token, slug := bobToken, "cloudflare"
			if tc.token != "" {
				token = tc.token
			}
			if tc.slug != "" {
				slug = tc.slug
			}
			urls := []string{srv.URL + "/p/" + token + "/" + slug + "/split.json", srv.URL + "/p/" + token + "/" + slug + "/full.json"}
			unnamed := srv.URL + "/p/" + token + "/singbox.json"
			if tc.slug == "" && !tc.handsOver {
				urls = append(urls, unnamed)
			}
			if tc.change != nil {
				summary(t, srv.URL+"/p/"+bobToken+"/cloudflare/split.json")
				tc.change(t)
			}
			for _, url := range urls {
				status, header, body := getBody(t, &http.Client{}, url)
				if status != http.StatusNotFound || len(body) != 0 || header.Get("Cache-Control") != "no-store" {
					t.Errorf("GET %s = %d %q %v, want an empty uncached 404", url, status, body, header)
				}
			}
			if tc.handsOver {
				if got := summary(t, unnamed); strings.Contains(got, "cdn.example.com") {
					t.Errorf("singbox.json = %s, want another connection", got)
				}
			}
		})
	}
}

// Catches an upgrade breaking installed singbox.json URLs: on inbounds the seeded connection does
// not cover, and where the public address differs from the certificate's name.
func TestSingboxJSONKeepsServingClientsFromBeforeConnections(t *testing.T) {
	const reality = `{"network":"grpc","security":"reality","grpcSettings":{"serviceName":"vpn"},"realitySettings":{"serverNames":["www.example.com"],"shortIds":["ab"],"settings":{"publicKey":"pk","fingerprint":"chrome"}}}`
	for _, tc := range []struct {
		name, stream, address string
		enabled               bool
		want                  string // "" is a 404
	}{
		{"gRPC and REALITY", reality, "", false, `["vless","localhost",10000,"` + bobUUID + `","www.example.com",null,"direct"]`},
		{"WebSocket behind its own proxy", `{"network":"ws","security":"none","externalProxy":[{"forceTls":"tls","dest":"second.example.com","port":443}]}`, "", false, `["vless","second.example.com",443,"` + bobUUID + `","second.example.com",null,"direct"]`},
		{"WebSocket with its own TLS", `{"network":"ws","security":"tls","tlsSettings":{"serverName":"own.example.com"}}`, "", false, `["vless","localhost",10000,"` + bobUUID + `","own.example.com",null,"direct"]`},
		{"address that is not the certificate's name", `{"network":"ws","security":"none","externalProxy":[{"forceTls":"tls","dest":"104.16.0.1","port":443,"sni":"vpn.example.com"}]}`, "104.16.0.1", true, `["vless","104.16.0.1",443,"` + bobUUID + `","vpn.example.com",null,"direct"]`},
		{"connection switched off", `{"network":"ws","security":"none","externalProxy":[{"forceTls":"tls","dest":"cdn.example.com","port":443}]}`, "cdn.example.com", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idp := newMockOIDCProvider(t)
			srv := newOIDCTestServer(t, idp)
			db := database.GetDB()
			if err := db.Model(&model.Inbound{}).Where("id = 1").Updates(map[string]any{"stream_settings": tc.stream, "port": 10000}).Error; err != nil {
				t.Fatal(err)
			}
			other := &model.Inbound{UserId: 1, Enable: true, Port: 10001, Protocol: model.VLESS, Tag: "other", Settings: `{"clients":[]}`, StreamSettings: `{"network":"ws"}`}
			if err := db.Create(other).Error; err != nil {
				t.Fatal(err)
			}
			seedConnection(t, "cloudflare", model.ConnectionWSCDN, other.Id, 1, "cdn.example.com", 443)
			if tc.address != "" {
				own := seedConnection(t, "own", model.ConnectionWSCDN, 1, 2, tc.address, 443)
				if err := db.Model(own).Update("enabled", tc.enabled).Error; err != nil {
					t.Fatal(err)
				}
			}

			url := srv.URL + "/p/" + bobToken + "/singbox.json"
			if tc.want == "" {
				if status, _, body := getBody(t, &http.Client{}, url); status != http.StatusNotFound {
					t.Fatalf("status = %d %s, want 404", status, body)
				}
				return
			}
			if got := summary(t, url); got != tc.want {
				t.Fatalf("profile = %s, want %s", got, tc.want)
			}
		})
	}
}

// Catches the portal offering a URL that sing-box cannot use, which used to answer 500.
func TestPortalWithholdsAConnectionSingboxCannotUse(t *testing.T) {
	_, base, bob := portal(t)
	var ib model.Inbound
	if err := database.GetDB().First(&ib, 1).Error; err != nil {
		t.Fatal(err)
	}
	settings := map[string]any{}
	if err := json.Unmarshal([]byte(ib.Settings), &settings); err != nil {
		t.Fatal(err)
	}
	settings["encryption"] = "mlkem768x25519plus.native.0rtt.key"
	raw, _ := json.Marshal(settings)
	if err := database.GetDB().Model(&ib).Update("settings", string(raw)).Error; err != nil {
		t.Fatal(err)
	}

	if device := onlyDevice(t, portalOf(t, bob, base)); len(device.Setup) != 0 {
		t.Fatalf("setup = %+v, want none", device.Setup)
	}
	if status, _, body := getBody(t, &http.Client{}, base+"/p/"+bobToken+"/cloudflare/split.json"); status != http.StatusNotFound {
		t.Fatalf("status = %d %s, want 404", status, body)
	}
}
