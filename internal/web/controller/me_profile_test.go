package controller

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"regexp"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// seedProfileConnection offers bob's seeded inbound as the "cloudflare" connection.
func seedProfileConnection(t *testing.T) {
	t.Helper()
	seedConnection(t, "cloudflare", model.ConnectionWSCDN, 1, 1, "cdn.example.com", 443)
}

func oidcLogin(t *testing.T, idp *mockOIDCProvider, baseURL, subject, email string) *http.Client {
	t.Helper()
	idp.mu.Lock()
	idp.nextSubject, idp.nextEmail, idp.nextName = subject, email, "Test User"
	idp.mu.Unlock()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	resp, err := client.Get(baseURL + "/")
	if err != nil {
		t.Fatalf("login %s: %v", email, err)
	}
	resp.Body.Close()
	return client
}

func getBody(t *testing.T, client *http.Client, url string) (int, http.Header, []byte) {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, body
}

// splitURLOf is the split profile URL of the person's first device, "" when it has none.
func splitURLOf(t *testing.T, client *http.Client, baseURL string) string {
	t.Helper()
	return onlyDevice(t, portalOf(t, client, baseURL)).Setup["cloudflare"].Split.URL
}

func TestSecretProfileURLDownloadsAsAFile(t *testing.T) {
	_, base, bob := portal(t)

	status, header, body := getBody(t, &http.Client{}, splitURLOf(t, bob, base))

	if status != http.StatusOK || header.Get("Content-Disposition") != `attachment; filename="vpn-bob-example-com.json"` {
		t.Fatalf("token URL = %d %q %s", status, header.Get("Content-Disposition"), body)
	}
}

// Catches the portal handing out a profile URL that answers 404.
func TestMeOffersNoSetupWithoutAConnection(t *testing.T) {
	idp := newMockOIDCProvider(t)
	srv := newOIDCTestServer(t, idp)
	bob := oidcLogin(t, idp, srv.URL, "sub-bob", "bob@example.com")

	view := portalOf(t, bob, srv.URL)

	if device := onlyDevice(t, view); len(view.Connections) != 0 || len(device.Setup) != 0 {
		t.Fatalf("connections %+v, setup %+v, want none", view.Connections, device.Setup)
	}
}

func TestMeBackfillsAnEmptySubID(t *testing.T) {
	_, base, user := portal(t)
	if err := database.GetDB().Model(&model.ClientRecord{}).Where("email = ?", "bob@example.com").Update("sub_id", "").Error; err != nil {
		t.Fatalf("clear sub_id: %v", err)
	}
	xrayService := service.XrayService{}
	xrayService.IsNeedRestartAndSetFalse()

	profileURL := splitURLOf(t, user, base)

	m := regexp.MustCompile(`^` + regexp.QuoteMeta(base) + `/p/([0-9a-z]{16})/cloudflare/split\.json$`).FindStringSubmatch(profileURL)
	if m == nil {
		t.Fatalf("url %q does not carry a 16-character token", profileURL)
	}
	var rec model.ClientRecord
	if err := database.GetDB().Where("email = ?", "bob@example.com").First(&rec).Error; err != nil || rec.SubID != m[1] {
		t.Fatalf("stored sub_id = %q (err %v), want %q", rec.SubID, err, m[1])
	}
	if status, _, body := getBody(t, &http.Client{}, profileURL); status != http.StatusOK {
		t.Fatalf("backfilled token URL status = %d, body %s", status, body)
	}
	if !xrayService.IsNeedRestartAndSetFalse() {
		t.Fatal("the subId backfill changed the client but left Xray unflagged for restart")
	}
}

func TestProfileURLUsesTheConfiguredRedirectOrigin(t *testing.T) {
	_, base, bob := portal(t)
	t.Setenv("XUI_OIDC_REDIRECT_URL", "https://vpn.example.com/auth/oidc/callback")

	got, want := splitURLOf(t, bob, base), "https://vpn.example.com/p/existing12345678/cloudflare/split.json"

	if got != want {
		t.Fatalf("url = %q, want %q", got, want)
	}
}

func TestMeAutoCreatedClientFlagsXrayRestart(t *testing.T) {
	idp, base, _ := portal(t)
	xrayService := service.XrayService{}
	xrayService.IsNeedRestartAndSetFalse()

	oidcLogin(t, idp, base, "sub-fresh", "fresh@example.com")

	if !xrayService.IsNeedRestartAndSetFalse() {
		t.Fatal("auto-creating the client left Xray unflagged for restart")
	}
}
