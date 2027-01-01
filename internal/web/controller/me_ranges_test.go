package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func postSettings(t *testing.T, admin *http.Client, baseURL string, patch map[string]any) {
	t.Helper()
	post := func(path string, body []byte) map[string]any {
		resp, err := admin.Post(baseURL+path, "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			Success bool           `json:"success"`
			Msg     string         `json:"msg"`
			Obj     map[string]any `json:"obj"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || !out.Success {
			t.Fatalf("POST %s: %v %s", path, err, out.Msg)
		}
		return out.Obj
	}
	settings := post("/panel/api/setting/all", nil)
	for key, value := range patch {
		settings[key] = value
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	post("/panel/api/setting/update", raw)
}

// Catches saved ranges or DNS server not reaching the profile, or Xray keeping the old ones.
func TestSavedRangesAndDNSReachTheProfileAndRestartXray(t *testing.T) {
	idp := newMockOIDCProvider(t)
	srv := newOIDCTestServer(t, idp)
	seedProfileConnection(t)
	admin := oidcLogin(t, idp, srv.URL, "sub-admin", "admin@example.com")
	xrayService := service.XrayService{}
	xrayService.IsNeedRestartAndSetFalse()

	changes := []map[string]any{
		{"vpnRangeMode": "custom", "vpnPrivateRanges": `["10.1.0.0/16"]`},
		{"vpnDnsServer": "192.168.10.53"},
	}
	for _, patch := range changes {
		postSettings(t, admin, srv.URL, patch)
		if !xrayService.IsNeedRestartAndSetFalse() {
			t.Errorf("saving %v did not ask for an Xray restart", patch)
		}
	}
	postSettings(t, admin, srv.URL, changes[0])
	if xrayService.IsNeedRestartAndSetFalse() {
		t.Error("saving unchanged ranges asked for an Xray restart")
	}

	status, _, body := getBody(t, &http.Client{}, srv.URL+"/p/existing12345678/cloudflare/full.json")
	var profile struct {
		DNS struct {
			Servers []map[string]any `json:"servers"`
		} `json:"dns"`
		Route struct {
			Rules []map[string]any `json:"rules"`
		} `json:"route"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &profile) != nil || len(profile.DNS.Servers) != 2 {
		t.Fatalf("profile: %d %s", status, body)
	}
	rules, _ := json.Marshal(profile.Route.Rules[2:])
	if want := `[{"ip_cidr":["10.1.0.0/16"],"outbound":"vpn"},{"ip_is_private":true,"outbound":"direct"}]`; string(rules) != want {
		t.Errorf("route rules = %s, want %s", rules, want)
	}
	_, _, body = getBody(t, &http.Client{}, srv.URL+"/p/existing12345678/singbox.json")
	if want := `"route_address":["10.1.0.0/16","192.168.10.53/32","76.76.2.11/32"]`; !strings.Contains(compactJSON(t, body), want) {
		t.Errorf("split profile lacks %s: %s", want, body)
	}
	// A private DNS server is reachable on port 53 only, so DoH would be refused.
	dns, _ := json.Marshal(profile.DNS.Servers[1])
	if want := `{"detour":"vpn","server":"192.168.10.53","tag":"remote-dns","type":"udp"}`; string(dns) != want {
		t.Errorf("remote DNS = %s, want %s", dns, want)
	}
}
