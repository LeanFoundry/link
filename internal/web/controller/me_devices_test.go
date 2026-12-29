package controller

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func portalOf(t *testing.T, client *http.Client, baseURL string) portalProfile {
	t.Helper()
	status, _, body := getBody(t, client, baseURL+"/me/api/profile")
	var out struct {
		Success bool          `json:"success"`
		Obj     portalProfile `json:"obj"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &out) != nil || !out.Success {
		t.Fatalf("profile failed: %d %s", status, body)
	}
	return out.Obj
}

func csrfOf(t *testing.T, client *http.Client, baseURL string) string {
	t.Helper()
	_, _, raw := getBody(t, client, baseURL+"/csrf-token")
	var token struct {
		Obj string `json:"obj"`
	}
	if err := json.Unmarshal(raw, &token); err != nil || token.Obj == "" {
		t.Fatalf("csrf token: %v %s", err, raw)
	}
	return token.Obj
}

// post sends a portal write; an empty token sends none.
func post(t *testing.T, client *http.Client, target, token, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-CSRF-Token", token)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func deviceURL(baseURL string, id int, action string) string {
	return baseURL + "/me/api/devices/" + strconv.Itoa(id) + "/" + action
}

func qrURL(baseURL string, id int, slug, mode string) string {
	return baseURL + "/me/api/qr?device=" + strconv.Itoa(id) + "&connection=" + slug + "&mode=" + mode
}

func onlyDevice(t *testing.T, view portalProfile) portalDevice {
	t.Helper()
	if len(view.Devices) != 1 {
		t.Fatalf("devices = %+v, want exactly one", view.Devices)
	}
	return view.Devices[0]
}

func storedDevices(t *testing.T) []model.Device {
	t.Helper()
	var devices []model.Device
	if err := database.GetDB().Order("id").Find(&devices).Error; err != nil {
		t.Fatal(err)
	}
	return devices
}

func clientRecords(t *testing.T) []model.ClientRecord {
	t.Helper()
	var records []model.ClientRecord
	if err := database.GetDB().Order("id").Find(&records).Error; err != nil {
		t.Fatal(err)
	}
	return records
}

func setSetting(t *testing.T, key, value string) {
	t.Helper()
	db := database.GetDB()
	if err := db.Where("key = ?", key).Delete(&model.Setting{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Setting{Key: key, Value: value}).Error; err != nil {
		t.Fatal(err)
	}
}

// portal starts a server with one connection and signs bob in.
func portal(t *testing.T) (*mockOIDCProvider, string, *http.Client) {
	t.Helper()
	idp := newMockOIDCProvider(t)
	srv := newOIDCTestServer(t, idp)
	seedProfileConnection(t)
	return idp, srv.URL, oidcLogin(t, idp, srv.URL, "sub-bob", "bob@example.com")
}

func TestPortalAdoptsAnExistingClientUnchanged(t *testing.T) {
	_, base, bob := portal(t)
	before := clientRecords(t)
	settings := inboundSettingsOf(t, 1)

	device := onlyDevice(t, portalOf(t, bob, base))

	after := clientRecords(t)
	if len(after) != 1 || after[0].UUID != bobUUID || after[0].Email != "bob@example.com" || after[0].SubID != bobToken ||
		after[0].UpdatedAt != before[0].UpdatedAt || inboundSettingsOf(t, 1) != settings {
		t.Fatalf("adoption changed the client: %+v", after)
	}
	if got := storedDevices(t); len(got) != 1 || got[0].ClientId != after[0].Id || got[0].OwnerEmail != "bob@example.com" {
		t.Fatalf("device rows = %+v", got)
	}
	setup := device.Setup["cloudflare"]
	if want := base + "/p/" + bobToken + "/cloudflare/split.json"; setup.Split.URL != want {
		t.Fatalf("split url = %q, want %q", setup.Split.URL, want)
	}
	if want := base + "/p/" + bobToken + "/cloudflare/full.json"; setup.Full.URL != want {
		t.Fatalf("full url = %q, want %q", setup.Full.URL, want)
	}
	if !strings.HasPrefix(setup.VlessLink, "vless://"+bobUUID+"@cdn.example.com:443?") {
		t.Fatalf("vless link = %q", setup.VlessLink)
	}
}

func inboundSettingsOf(t *testing.T, id int) string {
	t.Helper()
	ib, err := (&service.InboundService{}).GetInbound(id)
	if err != nil {
		t.Fatal(err)
	}
	return ib.Settings
}

// Each mode has its own import link, named so two installed profiles can be told apart.
func TestPortalQREncodesTheSelectedImportLink(t *testing.T) {
	_, base, bob := portal(t)
	device := onlyDevice(t, portalOf(t, bob, base))
	setup := device.Setup["cloudflare"]

	for mode, link := range map[string]service.ProfileMode{"split": setup.Split, "full": setup.Full} {
		name := map[string]string{"split": "cloudflare%20%28private%20only%29", "full": "cloudflare%20%28all%20traffic%29"}[mode]
		want := "sing-box://import-remote-profile?url=" + url.QueryEscape(link.URL) + "#" + name
		if link.ImportURL != want {
			t.Fatalf("%s import link = %q, want %q", mode, link.ImportURL, want)
		}
		png, err := qrcode.Encode(want, qrcode.Medium, 256)
		if err != nil {
			t.Fatal(err)
		}
		status, header, got := getBody(t, bob, qrURL(base, device.ID, "cloudflare", mode))
		if status != http.StatusOK || header.Get("Cache-Control") != "no-store" || !slices.Equal(got, png) {
			t.Fatalf("%s QR: status %d does not encode the import link", mode, status)
		}
	}
	for _, bad := range []string{qrURL(base, device.ID, "cloudflare", "other"), qrURL(base, device.ID, "nowhere", "split"), qrURL(base, device.ID, "", "split")} {
		if status, _, _ := getBody(t, bob, bad); status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", bad, status)
		}
	}
}

func TestPortalKeepsDevicesPrivateToTheirOwner(t *testing.T) {
	idp, base, bob := portal(t)
	bobDevice := onlyDevice(t, portalOf(t, bob, base))
	alice := oidcLogin(t, idp, base, "sub-alice", "alice@example.com")
	token := csrfOf(t, alice, base)

	_, _, body := getBody(t, alice, base+"/me/api/profile")
	for _, secret := range []string{bobToken, bobUUID, "bob@example.com"} {
		if strings.Contains(string(body), secret) {
			t.Errorf("alice's profile carries bob's %q: %s", secret, body)
		}
	}
	if status, _ := post(t, alice, deviceURL(base, bobDevice.ID, "rename"), token, `{"name":"mine now"}`); status != http.StatusNotFound {
		t.Errorf("alice renaming bob's device = %d, want 404", status)
	}
	if status, _ := post(t, alice, deviceURL(base, bobDevice.ID, "remove"), token, ``); status != http.StatusNotFound {
		t.Errorf("alice removing bob's device = %d, want 404", status)
	}
	if status, _, _ := getBody(t, alice, qrURL(base, bobDevice.ID, "cloudflare", "split")); status != http.StatusNotFound {
		t.Errorf("alice reading bob's QR = %d, want 404", status)
	}
	if status, _, _ := getBody(t, &http.Client{}, qrURL(base, bobDevice.ID, "cloudflare", "split")); status != http.StatusUnauthorized {
		t.Errorf("anonymous QR = %d, want 401", status)
	}
	if got := onlyDevice(t, portalOf(t, bob, base)); got.ID != bobDevice.ID || got.Name != bobDevice.Name {
		t.Errorf("bob's device changed: %+v", got)
	}
}

func TestPortalWritesNeedASessionAndItsCSRFToken(t *testing.T) {
	_, base, bob := portal(t)
	device := onlyDevice(t, portalOf(t, bob, base))
	writes := map[string]string{
		base + "/me/api/devices":             `{"name":"Phone"}`,
		deviceURL(base, device.ID, "rename"): `{"name":"Phone"}`,
		deviceURL(base, device.ID, "remove"): ``,
	}

	for target, body := range writes {
		for _, token := range []string{"", strings.Repeat("A", 43)} {
			if status, raw := post(t, bob, target, token, body); status != http.StatusForbidden {
				t.Errorf("POST %s with token %q = %d %s, want 403", target, token, status, raw)
			}
		}
		if status, _ := post(t, &http.Client{}, target, "", body); status != http.StatusUnauthorized {
			t.Errorf("anonymous POST %s = %d, want 401", target, status)
		}
	}
	if got := onlyDevice(t, portalOf(t, bob, base)); got.ID != device.ID || got.Name != device.Name {
		t.Fatalf("a refused write changed the device: %+v", got)
	}
}

func TestPortalAddsRenamesAndRemovesDevices(t *testing.T) {
	_, base, bob := portal(t)
	first := onlyDevice(t, portalOf(t, bob, base))
	token := csrfOf(t, bob, base)
	xrayService := service.XrayService{}
	xrayService.IsNeedRestartAndSetFalse()

	if status, raw := post(t, bob, base+"/me/api/devices", token, `{"name":" Phone ","email":"alice@example.com"}`); status != http.StatusOK {
		t.Fatalf("add = %d %s", status, raw)
	}
	if !xrayService.IsNeedRestartAndSetFalse() {
		t.Error("adding a device left Xray unflagged for restart")
	}
	view := portalOf(t, bob, base)
	if len(view.Devices) != 2 || view.Devices[1].Name != "Phone" {
		t.Fatalf("devices after add = %+v", view.Devices)
	}
	added := view.Devices[1]
	if owner := storedDevices(t)[1].OwnerEmail; owner != "bob@example.com" {
		t.Fatalf("new device belongs to %q, want the session identity", owner)
	}
	if status, raw := post(t, bob, deviceURL(base, added.ID, "rename"), token, `{"name":"  "}`); status != http.StatusBadRequest {
		t.Errorf("blank name = %d %s, want 400", status, raw)
	}
	if status, raw := post(t, bob, deviceURL(base, added.ID, "rename"), token, `{"name":"Tablet"}`); status != http.StatusOK {
		t.Fatalf("rename = %d %s", status, raw)
	}
	if got := portalOf(t, bob, base).Devices[1].Name; got != "Tablet" {
		t.Fatalf("name after rename = %q", got)
	}
	if status, raw := post(t, bob, deviceURL(base, added.ID, "remove"), token, ``); status != http.StatusOK || !strings.Contains(raw, `"remaining":1`) {
		t.Fatalf("remove = %d %s", status, raw)
	}
	if status, _, _ := getBody(t, &http.Client{}, added.Setup["cloudflare"].Split.URL); status != http.StatusNotFound {
		t.Errorf("removed device's URL = %d, want 404", status)
	}

	status, raw := post(t, bob, deviceURL(base, first.ID, "remove"), token, ``)
	if status != http.StatusOK || !strings.Contains(raw, `"remaining":0`) || !strings.Contains(raw, `"newOnNextVisit":true`) {
		t.Fatalf("removing the last device = %d %s", status, raw)
	}
	if got := storedDevices(t); len(got) != 0 {
		t.Fatalf("the remove itself created a device: %+v", got)
	}
	next := onlyDevice(t, portalOf(t, bob, base))
	url := next.Setup["cloudflare"].Split.URL
	if next.Name != "First device" || url == "" || url == first.Setup["cloudflare"].Split.URL || clientRecords(t)[0].UUID == bobUUID {
		t.Fatalf("the next visit did not create a fresh device: %+v", next)
	}
}

func TestPortalRefusesAddingPastTheDeviceLimit(t *testing.T) {
	_, base, bob := portal(t)
	portalOf(t, bob, base)
	token := csrfOf(t, bob, base)

	for _, limit := range []string{"1", "not a number"} {
		t.Run(limit, func(t *testing.T) {
			setSetting(t, "deviceLimit", limit)
			status, raw := post(t, bob, base+"/me/api/devices", token, `{"name":"Phone"}`)
			if status < 400 {
				t.Fatalf("add with limit %q = %d %s, want a refusal", limit, status, raw)
			}
			if limit == "1" && status != http.StatusConflict {
				t.Errorf("status = %d, want 409", status)
			}
			if view := portalOf(t, bob, base); view.AddBlocked == "" || len(view.Devices) != 1 {
				t.Errorf("profile = %+v, want one device and a reason adding is refused", view)
			}
		})
	}
}

func TestPortalShowsWhyABlockedDeviceAllowsNoChanges(t *testing.T) {
	_, base, bob := portal(t)
	device := onlyDevice(t, portalOf(t, bob, base))
	token := csrfOf(t, bob, base)
	if err := database.GetDB().Model(&model.ClientRecord{}).Where("email = ?", "bob@example.com").
		Updates(map[string]any{"enable": false, "disabled_by_operator": true}).Error; err != nil {
		t.Fatal(err)
	}

	view := portalOf(t, bob, base)
	got := onlyDevice(t, view)
	if got.Status != "disabled" || got.CanRemove || got.RemoveBlocked == "" || view.AddBlocked == "" || len(got.Setup) != 0 {
		t.Fatalf("blocked device = %+v, add blocked %q", got, view.AddBlocked)
	}
	for target, body := range map[string]string{base + "/me/api/devices": `{"name":"Phone"}`, deviceURL(base, device.ID, "remove"): ``} {
		if status, raw := post(t, bob, target, token, body); status != http.StatusForbidden || !strings.Contains(raw, "administrator") {
			t.Errorf("POST %s = %d %s, want 403 with the reason", target, status, raw)
		}
	}
	if status, _, _ := getBody(t, bob, qrURL(base, device.ID, "cloudflare", "split")); status != http.StatusNotFound {
		t.Errorf("QR of a blocked device = %d, want 404", status)
	}
	if len(storedDevices(t)) != 1 {
		t.Fatalf("devices = %+v", storedDevices(t))
	}
}

func TestPortalOffersOnlyEnabledConnectionsInOrder(t *testing.T) {
	idp := newMockOIDCProvider(t)
	srv := newOIDCTestServer(t, idp)
	seedThreeConnections(t)
	db := database.GetDB()
	if err := db.Model(&model.Connection{}).Where("slug = ?", "direct").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Connection{}).Where("slug = ?", "udp").Update("sort_order", 0).Error; err != nil {
		t.Fatal(err)
	}
	bob := oidcLogin(t, idp, srv.URL, "sub-bob", "bob@example.com")

	view := portalOf(t, bob, srv.URL)

	var slugs []string
	for _, c := range view.Connections {
		slugs = append(slugs, c.Slug)
	}
	setup := onlyDevice(t, view).Setup
	if !slices.Equal(slugs, []string{"udp", "cloudflare"}) || len(setup) != 2 {
		t.Fatalf("connections = %v, setup = %+v", slugs, setup)
	}
	if setup["udp"].VlessLink != "" || setup["udp"].Split.URL == "" || setup["cloudflare"].VlessLink == "" {
		t.Fatalf("setup = %+v, want a vless link for WebSocket only", setup)
	}
	if status, _, _ := getBody(t, bob, qrURL(srv.URL, view.Devices[0].ID, "direct", "split")); status != http.StatusNotFound {
		t.Errorf("QR of a disabled connection = %d, want 404", status)
	}
}

// A subId shared with someone else's older client must not hand out that client's profile.
func TestPortalWithholdsAURLThatServesAnotherClient(t *testing.T) {
	_, base, bob := portal(t)
	other := &model.ClientRecord{Email: "carol@example.com", SubID: "shared-token-0001", UUID: "x", Enable: true}
	if err := database.GetDB().Create(other).Error; err != nil {
		t.Fatal(err)
	}
	later := &model.ClientRecord{Email: "dan@example.com", SubID: "shared-token-0001", UUID: bobUUID, Enable: true}
	if err := database.GetDB().Create(later).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Create(&model.Device{OwnerEmail: "bob@example.com", Name: "Shared", ClientId: later.Id}).Error; err != nil {
		t.Fatal(err)
	}

	for _, device := range portalOf(t, bob, base).Devices {
		if device.Name == "Shared" && len(device.Setup) != 0 {
			t.Fatalf("setup = %+v, want none", device.Setup)
		}
	}
}

func TestFirstVisitCreatesOneDeviceOnEveryConnectionInbound(t *testing.T) {
	idp := newMockOIDCProvider(t)
	srv := newOIDCTestServer(t, idp)
	inbounds := &service.InboundService{}
	add := func(port int) int {
		ib := &model.Inbound{
			UserId: 1, Remark: "extra-" + strconv.Itoa(port), Enable: true, Port: port, Protocol: model.VLESS,
			Tag: "inbound-" + strconv.Itoa(port), Settings: `{"clients":[],"decryption":"none"}`,
			StreamSettings: `{"network":"ws","security":"none"}`, Sniffing: `{"enabled":true}`,
		}
		if _, _, err := inbounds.AddInbound(ib); err != nil {
			t.Fatal(err)
		}
		return ib.Id
	}
	offID, unusedID := add(10002), add(10003)
	seedProfileConnection(t)
	seedConnection(t, "off", model.ConnectionWSDirect, offID, 2, "off.example.com", 443)
	if err := database.GetDB().Model(&model.Connection{}).Where("slug = ?", "off").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("XUI_OIDC_AUTO_CREATE_CLIENT", "false")
	carol := oidcLogin(t, idp, srv.URL, "sub-carol", "carol@example.com")
	if got := portalOf(t, carol, srv.URL); len(got.Devices) != 0 {
		t.Fatalf("auto-create off still made %+v", got.Devices)
	}
	t.Setenv("XUI_OIDC_AUTO_CREATE_CLIENT", "true")

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := carol.Get(srv.URL + "/me/api/profile")
			if err != nil {
				t.Error(err)
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("parallel visit = %d", resp.StatusCode)
			}
		}()
	}
	wg.Wait()

	if got := storedDevices(t); len(got) != 1 || got[0].OwnerEmail != "carol@example.com" || got[0].Name != "First device" {
		t.Fatalf("device rows = %+v, want one", got)
	}
	record, err := (&service.ClientService{}).GetRecordByEmail(nil, onlyClientEmail(t, "carol@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	attached, err := (&service.ClientService{}).GetInboundIdsForRecord(record.Id)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(attached, []int{1, offID}) || slices.Contains(attached, unusedID) {
		t.Fatalf("attached to %v, want the connection inbounds [1 %d]", attached, offID)
	}
}

// onlyClientEmail is the one client belonging to owner, whatever suffix it got.
func onlyClientEmail(t *testing.T, owner string) string {
	t.Helper()
	var emails []string
	for _, r := range clientRecords(t) {
		if r.Email == owner || strings.HasPrefix(r.Email, owner+"~") {
			emails = append(emails, r.Email)
		}
	}
	if len(emails) != 1 {
		t.Fatalf("clients of %s = %v, want one", owner, emails)
	}
	return emails[0]
}

// A panel user name is not an address: nothing is created for it, as before.
func TestPortalCreatesNothingForAPanelUserName(t *testing.T) {
	_, srv := newAccessTestServer(t)
	seedProfileConnection(t)
	t.Setenv("XUI_OIDC_ENABLED", "false")
	jar, _ := cookiejar.New(nil)
	admin := &http.Client{Jar: jar}
	localLogin(t, admin, srv.URL)

	view := portalOf(t, admin, srv.URL)
	status, raw := post(t, admin, srv.URL+"/me/api/devices", csrfOf(t, admin, srv.URL), `{"name":"Phone"}`)

	if len(view.Devices) != 0 || view.AddBlocked == "" || status != http.StatusForbidden || len(storedDevices(t)) != 0 {
		t.Fatalf("view = %+v, add = %d %s", view, status, raw)
	}
}
