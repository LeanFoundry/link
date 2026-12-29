package controller

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

type mockOIDCProvider struct {
	server *httptest.Server
	key    *rsa.PrivateKey
	kid    string

	issuerSuffix string
	userInfo     map[string]any

	mu           sync.Mutex
	nextSubject  string
	nextEmail    string
	nextName     string
	nextVerified bool
	issuedCodes  map[string]mockAuthCode
}

type mockAuthCode struct {
	nonce         string
	codeChallenge string
	redirectURI   string
	subject       string
	email         string
	name          string
	emailVerified bool
}

func newMockOIDCProvider(t *testing.T) *mockOIDCProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	m := &mockOIDCProvider{
		key:          key,
		kid:          "test-key-1",
		nextSubject:  "sub-admin",
		nextEmail:    "admin@example.com",
		nextName:     "Ada Admin",
		nextVerified: true,
		issuedCodes:  make(map[string]mockAuthCode),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		iss := m.server.URL
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                iss + m.issuerSuffix,
			"authorization_endpoint":                iss + "/authorize",
			"token_endpoint":                        iss + "/token",
			"jwks_uri":                              iss + "/jwks",
			"userinfo_endpoint":                     iss + "/userinfo",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		n := base64.RawURLEncoding.EncodeToString(m.key.N.Bytes())
		e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(m.key.E)).Bytes())
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{{
				"kty": "RSA",
				"kid": m.kid,
				"use": "sig",
				"alg": "RS256",
				"n":   n,
				"e":   e,
			}},
		})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		m.mu.Lock()
		code := "code-" + q.Get("state")[:12]
		m.issuedCodes[code] = mockAuthCode{
			nonce:         q.Get("nonce"),
			codeChallenge: q.Get("code_challenge"),
			redirectURI:   q.Get("redirect_uri"),
			subject:       m.nextSubject,
			email:         m.nextEmail,
			name:          m.nextName,
			emailVerified: m.nextVerified,
		}
		m.mu.Unlock()
		redir, _ := url.Parse(q.Get("redirect_uri"))
		rq := redir.Query()
		rq.Set("code", code)
		rq.Set("state", q.Get("state"))
		redir.RawQuery = rq.Encode()
		http.Redirect(w, r, redir.String(), http.StatusFound)
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, _ *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.userInfo == nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(m.userInfo)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		code := r.FormValue("code")
		verifier := r.FormValue("code_verifier")
		m.mu.Lock()
		entry, ok := m.issuedCodes[code]
		m.mu.Unlock()
		if !ok {
			http.Error(w, "invalid code", http.StatusBadRequest)
			return
		}
		if r.FormValue("redirect_uri") != entry.redirectURI {
			http.Error(w, "redirect URI mismatch", http.StatusBadRequest)
			return
		}
		if entry.codeChallenge != "" {
			sum := sha256.Sum256([]byte(verifier))
			got := base64.RawURLEncoding.EncodeToString(sum[:])
			if got != entry.codeChallenge {
				http.Error(w, "pkce mismatch", http.StatusBadRequest)
				return
			}
		}
		idToken := m.signIDToken(t, r.FormValue("client_id"), entry)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "mock-access-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
			"id_token":     idToken,
		})
	})

	m.server = httptest.NewServer(mux)
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockOIDCProvider) signIDToken(t *testing.T, aud string, entry mockAuthCode) string {
	t.Helper()
	if aud == "" {
		aud = "test-client"
	}
	header, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": m.kid})
	now := time.Now().Unix()
	payload, _ := json.Marshal(map[string]any{
		"iss":            m.server.URL + m.issuerSuffix,
		"sub":            entry.subject,
		"aud":            aud,
		"iat":            now,
		"exp":            now + 3600,
		"nonce":          entry.nonce,
		"email":          entry.email,
		"name":           entry.name,
		"email_verified": entry.emailVerified,
	})
	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	sum := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, m.key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func seedTestVLESSInbound(t *testing.T, existingEmail, existingUUID string) {
	t.Helper()
	clients := []map[string]any{}
	if existingEmail != "" {
		clients = append(clients, map[string]any{
			"id":     existingUUID,
			"email":  existingEmail,
			"enable": true,
			"subId":  "existing12345678",
		})
	}
	settingsBytes, _ := json.Marshal(map[string]any{"clients": clients, "decryption": "none"})
	streamBytes, _ := json.Marshal(map[string]any{
		"network":  "ws",
		"security": "none",
		"externalProxy": []map[string]any{{
			"forceTls": "tls",
			"dest":     "vpn.example.com",
			"port":     443,
		}},
		"wsSettings": map[string]any{
			"path": "/vless",
			"host": "vpn.example.com",
		},
	})
	ib := &model.Inbound{
		UserId:         1,
		Remark:         "VLESS-WS-CF",
		Enable:         true,
		Port:           10000,
		Protocol:       model.VLESS,
		Tag:            "inbound-10000",
		Settings:       string(settingsBytes),
		StreamSettings: string(streamBytes),
		Sniffing:       `{"enabled":true}`,
	}
	if _, _, err := (&service.InboundService{}).AddInbound(ib); err != nil {
		t.Fatalf("seed inbound: %v", err)
	}
}

func newOIDCTestServer(t *testing.T, provider *mockOIDCProvider) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	oldDistFS := distFS
	SetDistFS(fstest.MapFS{"dist/index.html": {Data: []byte(`<!doctype html><html><head></head><body>spa shell</body></html>`)}})
	t.Cleanup(func() { SetDistFS(oldDistFS) })
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))
	seedTestVLESSInbound(t, "bob@example.com", "11111111-2222-3333-4444-555555555555")

	engine := gin.New()
	store := cookie.NewStore([]byte("oidc-test-session-secret"))
	engine.Use(sessions.Sessions("3x-ui", store))
	engine.Use(func(c *gin.Context) {
		c.Set("base_path", "/")
		c.Set("csp_nonce", "test-csp-nonce")
	})

	g := engine.Group("/")
	idx := NewIndexController(g)
	idx.oidc.httpClient = provider.server.Client()

	panelGroup := g.Group("/panel")
	panelGroup.Use(idx.checkLogin)
	panelGroup.GET("/", func(c *gin.Context) {
		u := session.GetLoginUser(c)
		c.JSON(http.StatusOK, gin.H{"username": u.Username})
	})
	apiGroup := panelGroup.Group("/api")
	NewSettingController(apiGroup)

	srv := httptest.NewServer(engine)
	t.Cleanup(srv.Close)

	t.Setenv("XUI_OIDC_ENABLED", "true")
	t.Setenv("XUI_OIDC_PROVIDER_NAME", "Example SSO")
	t.Setenv("XUI_OIDC_ISSUER_URL", provider.server.URL)
	t.Setenv("XUI_OIDC_CLIENT_ID", "test-client")
	t.Setenv("XUI_OIDC_CLIENT_SECRET", "test-secret")
	t.Setenv("XUI_OIDC_REDIRECT_URL", srv.URL+"/auth/oidc/callback")
	t.Setenv("XUI_OIDC_ADDITIONAL_REDIRECT_URLS", "")
	t.Setenv("XUI_OIDC_ADMIN_EMAILS", "admin@example.com")
	t.Setenv("XUI_OIDC_ALLOWED_DOMAINS", "example.com")
	t.Setenv("XUI_OIDC_AUTO_CREATE_CLIENT", "true")
	t.Setenv("XUI_OIDC_DEFAULT_INBOUND_REMARK", "VLESS-WS-CF")
	t.Setenv("XUI_OIDC_AUTO_REDIRECT", "true")
	return srv
}

func TestOIDCAdminVsNormalUserAutoMatchCreateAndToggle(t *testing.T) {
	idp := newMockOIDCProvider(t)
	srv := newOIDCTestServer(t, idp)

	// 1. Bootstrap admin (admin@example.com) lands on /panel/ and auto-creates a VPN client.
	adminJar, _ := cookiejar.New(nil)
	adminClient := &http.Client{Jar: adminJar}
	resp, err := adminClient.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("admin GET /: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Request.URL.Path != "/panel/" {
		t.Fatalf("expected admin to land on /panel/ (200), got %d %s", resp.StatusCode, resp.Request.URL.Path)
	}

	// 2. Normal user (alice@example.com) lands on My VPN, is blocked from /panel/, and gets an auto-created client.
	idp.mu.Lock()
	idp.nextSubject = "sub-alice"
	idp.nextEmail = "alice@example.com"
	idp.nextName = "Alice Dev"
	idp.mu.Unlock()

	aliceJar, _ := cookiejar.New(nil)
	aliceClient := &http.Client{Jar: aliceJar}
	resp, err = aliceClient.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("alice GET /: %v", err)
	}
	meBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Request.URL.Path != "/panel/my-vpn" {
		t.Fatalf("expected normal user to land on /panel/my-vpn (200), got %d %s", resp.StatusCode, resp.Request.URL.Path)
	}
	if !strings.Contains(string(meBody), `nonce="test-csp-nonce"`) {
		t.Fatalf("expected the My VPN page to carry the CSP nonce")
	}
	if !strings.Contains(string(meBody), "window.X_UI_IS_ADMIN=false") {
		t.Fatalf("a normal user's page must hide the admin menu: %s", meBody)
	}

	// Normal user trying to access admin API gets 401.
	reqAPI, _ := http.NewRequest(http.MethodGet, srv.URL+"/panel/api/setting/oidcUsers", nil)
	reqAPI.Header.Set("X-Requested-With", "XMLHttpRequest")
	apiResp, err := aliceClient.Do(reqAPI)
	if err != nil {
		t.Fatalf("alice admin API check: %v", err)
	}
	apiResp.Body.Close()
	if apiResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for normal user on admin API, got %d", apiResp.StatusCode)
	}

	// Normal user profile returns the auto-created device and its sing-box profile.
	seedProfileConnection(t)
	alice := onlyDevice(t, portalOf(t, aliceClient, srv.URL))
	status, _, body := getBody(t, aliceClient, alice.Setup["cloudflare"].Full.URL)
	var sb map[string]any
	if status != http.StatusOK || json.Unmarshal(body, &sb) != nil || sb["outbounds"] == nil {
		t.Fatalf("alice full profile: %d %s", status, body)
	}
	routeMap, _ := sb["route"].(map[string]any)
	rules, _ := routeMap["rules"].([]any)
	foundLAN := false
	for idx, r := range rules {
		rm, _ := r.(map[string]any)
		if rm["ip_cidr"] != nil && rm["outbound"] == "vpn" {
			foundLAN = true
		}
		if rm["ip_is_private"] == true && !foundLAN {
			t.Fatalf("expected ip_cidr vpn rule before ip_is_private direct rule (at idx %d)", idx)
		}
	}
	if !foundLAN {
		t.Fatalf("expected ip_cidr vpn rule in the profile route.rules: %+v", rules)
	}

	// 3. Auto-match: bob@example.com already has UUID 11111111-2222-3333-4444-555555555555 and must reuse it.
	idp.mu.Lock()
	idp.nextSubject = "sub-bob"
	idp.nextEmail = "bob@example.com"
	idp.nextName = "Bob Dev"
	idp.mu.Unlock()

	bobJar, _ := cookiejar.New(nil)
	bobClient := &http.Client{Jar: bobJar}
	resp, err = bobClient.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("bob GET /: %v", err)
	}
	resp.Body.Close()
	bobSetup := onlyDevice(t, portalOf(t, bobClient, srv.URL)).Setup["cloudflare"]
	if !strings.HasPrefix(bobSetup.VlessLink, "vless://11111111-2222-3333-4444-555555555555@") {
		t.Fatalf("expected bob auto-match UUID, got %q", bobSetup.VlessLink)
	}

	// 4. Admin lists OIDC users, toggles alice -> Admin, then revokes alice -> User (immediate revocation).
	listResp, err := adminClient.Get(srv.URL + "/panel/api/setting/oidcUsers")
	if err != nil {
		t.Fatalf("list oidcUsers: %v", err)
	}
	var listOut struct {
		Success bool             `json:"success"`
		Obj     []model.OIDCUser `json:"obj"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&listOut)
	listResp.Body.Close()
	var aliceID, adminID int
	for _, u := range listOut.Obj {
		if u.Email == "alice@example.com" {
			aliceID = u.Id
		}
		if u.Email == "admin@example.com" {
			adminID = u.Id
		}
	}
	if aliceID == 0 || adminID == 0 {
		t.Fatalf("expected both admin and alice in oidcUsers, got %+v", listOut.Obj)
	}

	// Cannot demote last remaining admin (admin).
	demoteLastResp, err := adminClient.Post(srv.URL+fmt.Sprintf("/panel/api/setting/oidcUsers/setAdmin/%d", adminID),
		"application/json", strings.NewReader(`{"isAdmin":false}`))
	if err != nil {
		t.Fatalf("demote last admin: %v", err)
	}
	var demoteLast struct {
		Success bool `json:"success"`
	}
	_ = json.NewDecoder(demoteLastResp.Body).Decode(&demoteLast)
	demoteLastResp.Body.Close()
	if demoteLast.Success {
		t.Fatalf("expected last-admin demotion to be rejected")
	}

	// Promote alice to Admin.
	promResp, err := adminClient.Post(srv.URL+fmt.Sprintf("/panel/api/setting/oidcUsers/setAdmin/%d", aliceID),
		"application/json", strings.NewReader(`{"isAdmin":true}`))
	if err != nil {
		t.Fatalf("promote alice: %v", err)
	}
	promResp.Body.Close()

	// Alice re-authenticates -> now gets /panel/ admin access.
	idp.mu.Lock()
	idp.nextSubject = "sub-alice"
	idp.nextEmail = "alice@example.com"
	idp.mu.Unlock()
	aliceAdminJar, _ := cookiejar.New(nil)
	aliceAdminClient := &http.Client{Jar: aliceAdminJar}
	resp, err = aliceAdminClient.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("promoted alice GET /: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Request.URL.Path != "/panel/" {
		t.Fatalf("expected promoted alice to land on /panel/, got %d %s", resp.StatusCode, resp.Request.URL.Path)
	}

	// Admin toggles alice back to normal User -> alice's existing admin session is revoked immediately!
	revResp, err := adminClient.Post(srv.URL+fmt.Sprintf("/panel/api/setting/oidcUsers/setAdmin/%d", aliceID),
		"application/json", strings.NewReader(`{"isAdmin":false}`))
	if err != nil {
		t.Fatalf("revoke alice: %v", err)
	}
	revResp.Body.Close()

	reqAPI2, _ := http.NewRequest(http.MethodGet, srv.URL+"/panel/api/setting/oidcUsers", nil)
	reqAPI2.Header.Set("X-Requested-With", "XMLHttpRequest")
	revokedResp, err := aliceAdminClient.Do(reqAPI2)
	if err != nil {
		t.Fatalf("revoked alice API check: %v", err)
	}
	revokedResp.Body.Close()
	if revokedResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected immediate 401 after revoking alice admin role, got %d", revokedResp.StatusCode)
	}

	// 5. Admin updates SSO config via UI API (/panel/api/setting/oidcConfig) keeping secret when blank.
	cfgResp, err := adminClient.Get(srv.URL + "/panel/api/setting/oidcConfig")
	if err != nil {
		t.Fatalf("GET oidcConfig: %v", err)
	}
	var cfgOut struct {
		Success bool `json:"success"`
		Obj     struct {
			ProviderName    string `json:"providerName"`
			ClientSecret    string `json:"clientSecret"`
			HasClientSecret bool   `json:"hasClientSecret"`
		} `json:"obj"`
	}
	_ = json.NewDecoder(cfgResp.Body).Decode(&cfgOut)
	cfgResp.Body.Close()
	if !cfgOut.Success || cfgOut.Obj.ClientSecret != "" || !cfgOut.Obj.HasClientSecret {
		t.Fatalf("expected redacted oidcConfig with hasClientSecret=true, got %+v", cfgOut)
	}

	savePayload := fmt.Sprintf(`{"enabled":true,"providerName":"SSO","issuerUrl":%q,"clientId":"test-client","clientSecret":"","redirectUrl":%q,"scopes":"openid email profile","adminEmails":"admin@example.com","allowedDomains":"example.com","autoCreateClient":true,"defaultInboundRemark":"VLESS-WS-CF","autoRedirect":false}`, idp.server.URL, srv.URL+"/auth/oidc/callback")
	saveResp, err := adminClient.Post(srv.URL+"/panel/api/setting/oidcConfig", "application/json", strings.NewReader(savePayload))
	if err != nil {
		t.Fatalf("POST oidcConfig: %v", err)
	}
	var saveOut struct {
		Success bool `json:"success"`
		Obj     struct {
			ProviderName    string `json:"providerName"`
			HasClientSecret bool   `json:"hasClientSecret"`
		} `json:"obj"`
	}
	_ = json.NewDecoder(saveResp.Body).Decode(&saveOut)
	saveResp.Body.Close()
	if !saveOut.Success || saveOut.Obj.ProviderName != "SSO" || !saveOut.Obj.HasClientSecret {
		t.Fatalf("unexpected save oidcConfig response: %+v", saveOut)
	}

	pubResp, err := http.Get(srv.URL + "/auth/oidc/config")
	if err != nil {
		t.Fatalf("GET /auth/oidc/config: %v", err)
	}
	var pubOut struct {
		Obj oidcPublicConfig `json:"obj"`
	}
	_ = json.NewDecoder(pubResp.Body).Decode(&pubOut)
	pubResp.Body.Close()
	if pubOut.Obj.ProviderName != "SSO" || pubOut.Obj.AutoRedirect {
		t.Fatalf("expected live /auth/oidc/config to reflect DB save, got %+v", pubOut.Obj)
	}
}

func TestOIDCUnauthorizedEmailDenied(t *testing.T) {
	idp := newMockOIDCProvider(t)
	idp.nextEmail = "intruder@evil.example"
	srv := newOIDCTestServer(t, idp)

	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if strings.Contains(req.URL.RawQuery, "oidc_error=") {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}

	resp, err := client.Get(srv.URL + "/auth/oidc/login")
	if err != nil {
		t.Fatalf("GET /auth/oidc/login: %v", err)
	}
	defer resp.Body.Close()
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusFound || !strings.Contains(loc, "oidc_error=") {
		t.Fatalf("expected redirect with oidc_error, got status=%d location=%q", resp.StatusCode, loc)
	}
}

type oidcPanelTestTransport struct{ upstream *url.URL }

func (tr oidcPanelTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme == "https" {
		// The client and jar see distinct HTTPS origins, routed to the same HTTP test panel.
		forward := req.Clone(req.Context())
		forward.Host = req.URL.Host
		forward.URL.Scheme = tr.upstream.Scheme
		forward.URL.Host = tr.upstream.Host
		return http.DefaultTransport.RoundTrip(forward)
	}
	return http.DefaultTransport.RoundTrip(req)
}

func TestOIDCDualHostCallbacks(t *testing.T) {
	const defaultURI = "https://panel.example/auth/oidc/callback"
	const aliasURI = "https://vpn.example/auth/oidc/callback?tenant=team%2Fvpn"
	idp := newMockOIDCProvider(t)
	srv := newOIDCTestServer(t, idp)
	upstream, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XUI_OIDC_REDIRECT_URL", "https://env-default.example/auth/oidc/callback")
	t.Setenv("XUI_OIDC_ADDITIONAL_REDIRECT_URLS", aliasURI)
	settings := panel.OIDCSettingsService{}
	dto := settings.GetRedacted()
	dto.RedirectURL = defaultURI
	if _, err := settings.Save(dto); err != nil {
		t.Fatalf("save DB default redirect URI: %v", err)
	}

	newClient := func(t *testing.T) *http.Client {
		t.Helper()
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Client{
			Transport:     oidcPanelTestTransport{upstream: upstream},
			Jar:           jar,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	send := func(t *testing.T, client *http.Client, target, forwardedHost string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if forwardedHost != "" {
			req.Header.Set("X-Forwarded-Host", forwardedHost)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", target, err)
		}
		resp.Body.Close()
		return resp
	}
	redirect := func(t *testing.T, resp *http.Response) *url.URL {
		t.Helper()
		if resp.StatusCode != http.StatusFound {
			t.Fatalf("expected redirect, got %d", resp.StatusCode)
		}
		u, err := url.Parse(resp.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	startLogin := func(t *testing.T, client *http.Client, wantURI string) *url.URL {
		t.Helper()
		origin, err := url.Parse(wantURI)
		if err != nil {
			t.Fatal(err)
		}
		login := origin.Scheme + "://" + origin.Host + "/auth/oidc/login"
		auth := redirect(t, send(t, client, login, ""))
		q := auth.Query()
		if auth.Path != "/authorize" || q.Get("redirect_uri") != wantURI {
			t.Fatalf("expected authorization with exact redirect URI %q, got %s", wantURI, auth)
		}
		if q.Get("state") == "" || q.Get("nonce") == "" || q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" {
			t.Fatal("authorization must send state, nonce, and an S256 PKCE challenge")
		}
		return redirect(t, send(t, client, auth.String(), ""))
	}

	for _, tc := range []struct{ name, uri string }{{"primary", defaultURI}, {"alias", aliasURI}} {
		t.Run(tc.name, func(t *testing.T) {
			client := newClient(t)
			callback := startLogin(t, client, tc.uri)
			if dest := redirect(t, send(t, client, callback.String(), "")); dest.Path != "/panel/" || dest.RawQuery != "" {
				t.Fatalf("expected successful callback, got redirect to %s", dest)
			}
			if resp := send(t, client, "https://"+callback.Host+"/panel/", ""); resp.StatusCode != http.StatusOK {
				t.Fatalf("expected authenticated panel, got %d", resp.StatusCode)
			}
		})
	}
	t.Run("forwarded host ignored and DB default supersedes env", func(t *testing.T) {
		resp := send(t, newClient(t), "https://env-default.example/auth/oidc/login", "vpn.example")
		if dest := redirect(t, resp); dest.Query().Get("oidc_error") != "hostNotAllowed" {
			t.Fatalf("expected unknown host to be rejected, got %s", dest)
		}
	})
	t.Run("callback cannot switch hosts with a valid transaction cookie", func(t *testing.T) {
		client := newClient(t)
		callback := startLogin(t, client, aliasURI)
		wrongHost := *callback
		wrongHost.Host = "panel.example"
		cookies := client.Jar.Cookies(callback)
		if len(cookies) == 0 {
			t.Fatal("missing login transaction cookie")
		}
		for _, c := range cookies {
			c.Path = "/"
		}
		client.Jar.SetCookies(&wrongHost, cookies)
		if dest := redirect(t, send(t, client, wrongHost.String(), "vpn.example")); dest.Query().Get("oidc_error") != "hostMismatch" {
			t.Fatalf("expected host mismatch, got %s", dest)
		}
		if dest := redirect(t, send(t, client, wrongHost.String(), "")); dest.Query().Get("oidc_error") != "sessionExpired" {
			t.Fatalf("expected rejected callback to clear transaction keys, got %s", dest)
		}
	})
}

func TestSelectOIDCRedirectURL(t *testing.T) {
	const defaultURI = "https://panel.example/auth/oidc/callback"
	const aliasURI = "https://VPN.example:8443/Auth/callback?tenant=Case%2FPath"
	const ipv6URI = "https://[2001:db8::1]/auth/oidc/callback"
	additional := []string{
		aliasURI, ipv6URI, "http://insecure.example/callback", "//relative.example/callback",
		"https://user@userinfo.example/callback", "https://fragment.example/callback#", "https://invalid.example:65536/callback",
		"https://invalid..example/callback", "https://trailing-colon.example:/callback",
	}
	for _, tc := range []struct{ host, want string }{
		{"PANEL.EXAMPLE", defaultURI},
		{"vpn.EXAMPLE:8443", aliasURI},
		{"[2001:DB8::1]", ipv6URI},
		{"vpn.example", ""},
		{"panel.example:443", ""},
		{"panel.example.", ""},
		{"panel.example,other.example", ""},
		{" panel.example", ""},
		{"panel.example/", ""},
		{"insecure.example", ""},
		{"relative.example", ""},
		{"userinfo.example", ""},
		{"fragment.example", ""},
		{"invalid.example:65536", ""},
		{"invalid..example", ""},
		{"trailing-colon.example:", ""},
	} {
		if got := selectOIDCRedirectURL(tc.host, defaultURI, additional); got != tc.want {
			t.Errorf("host %q selected %q, want %q", tc.host, got, tc.want)
		}
	}
	if got := selectOIDCRedirectURL("panel.example", defaultURI, []string{"https://panel.example/different"}); got != "" {
		t.Errorf("ambiguous authority unexpectedly selected %q", got)
	}
	const legacyURI = "http://127.0.0.1:12345/auth/oidc/callback"
	if got := selectOIDCRedirectURL("host-not-rewritten.example", legacyURI, nil); got != legacyURI {
		t.Errorf("single-host behavior changed: got %q, want %q", got, legacyURI)
	}
}
