package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/crypto"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
)

func newAccessTestServer(t *testing.T) (*mockOIDCProvider, *httptest.Server) {
	t.Helper()
	idp := newMockOIDCProvider(t)
	idp.nextEmail = "admin@example.com"
	srv := newOIDCTestServer(t, idp)
	t.Setenv("XUI_OIDC_ADMIN_EMAILS", "admin@example.com")
	t.Setenv("XUI_OIDC_ALLOWED_DOMAINS", "example.com")
	return idp, srv
}

// signIn follows the login flow and stops before the error page, which has no build in tests.
func signIn(t *testing.T, idp *mockOIDCProvider, baseURL, subject, email string) (*http.Client, string) {
	t.Helper()
	idp.mu.Lock()
	idp.nextSubject, idp.nextEmail = subject, email
	idp.mu.Unlock()
	jar, _ := cookiejar.New(nil)
	loginError := ""
	client := &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, _ []*http.Request) error {
		if msg := req.URL.Query().Get("oidc_error"); msg != "" {
			loginError = msg
			return http.ErrUseLastResponse
		}
		return nil
	}}
	resp, err := client.Get(baseURL + "/auth/oidc/login")
	if err != nil {
		t.Fatalf("login %s: %v", email, err)
	}
	resp.Body.Close()
	return client, loginError
}

func TestOIDCUnverifiedEmailIsNotAnIdentity(t *testing.T) {
	cases := []struct {
		name, env, value, email, wantError string
	}{
		{"allow all", "XUI_OIDC_ALLOW_ALL", "true", "admin@example.com", "emailUnverified"},
		{"listed subject", "XUI_OIDC_ALLOWED_SUBJECTS", "sub-mallory", "admin@example.com", "emailUnverified"},
		{"no email", "XUI_OIDC_ALLOW_ALL", "true", "", "noEmail"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			idp, srv := newAccessTestServer(t)
			oidcLogin(t, idp, srv.URL, "sub-admin", "admin@example.com")
			t.Setenv(tc.env, tc.value)
			idp.mu.Lock()
			idp.nextVerified = false
			idp.mu.Unlock()

			mallory, loginError := signIn(t, idp, srv.URL, "sub-mallory", tc.email)

			if status, _, body := getBody(t, mallory, srv.URL+"/panel/"); strings.Contains(string(body), `"username"`) {
				t.Fatalf("unverified login reached the panel: %d %s", status, body)
			}
			if !strings.Contains(loginError, tc.wantError) {
				t.Fatalf("oidc_error = %q, want it to contain %q", loginError, tc.wantError)
			}
			var admin model.OIDCUser
			if err := database.GetDB().Where("email = ?", "admin@example.com").First(&admin).Error; err != nil || admin.Subject != "sub-admin" {
				t.Fatalf("stored admin subject = %q (err %v), want sub-admin", admin.Subject, err)
			}
		})
	}
}

func TestOIDCUserInfoEmailTrust(t *testing.T) {
	cases := []struct {
		name      string
		userInfo  map[string]any
		wantError string
	}{
		{"verified by userinfo", map[string]any{"sub": "sub-admin", "email": "admin@example.com", "email_verified": true}, ""},
		{"unverified by userinfo", map[string]any{"sub": "sub-admin", "email": "admin@example.com", "email_verified": false}, "emailUnverified"},
		{"another subject", map[string]any{"sub": "sub-other", "email": "admin@example.com", "email_verified": true}, "noEmail"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			idp, srv := newAccessTestServer(t)
			t.Setenv("XUI_OIDC_ALLOW_ALL", "true")
			idp.mu.Lock()
			idp.nextVerified, idp.userInfo = true, tc.userInfo
			idp.mu.Unlock()

			_, loginError := signIn(t, idp, srv.URL, "sub-admin", "")

			if (tc.wantError == "") != (loginError == "") || !strings.Contains(loginError, tc.wantError) {
				t.Fatalf("oidc_error = %q, want %q", loginError, tc.wantError)
			}
		})
	}
}

func TestMeRechecksAccessOnEveryRequest(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{"domain removed", map[string]string{"XUI_OIDC_ALLOWED_DOMAINS": "other.example"}},
		{"sso turned off", map[string]string{"XUI_OIDC_ENABLED": "false"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			idp, srv := newAccessTestServer(t)
			carol, _ := signIn(t, idp, srv.URL, "sub-carol", "carol@example.com")
			clients := &service.ClientService{}
			if _, _, err := clients.BulkDelete(&service.InboundService{}, []string{"carol@example.com"}, false); err != nil {
				t.Fatal(err)
			}
			for k, v := range tc.env {
				t.Setenv(k, v)
			}

			status, _, body := getBody(t, carol, srv.URL+"/me/api/profile")

			if status != http.StatusUnauthorized {
				t.Fatalf("profile after access removal = %d %s, want 401", status, body)
			}
			if rec, err := clients.GetRecordByEmail(nil, "carol@example.com"); err == nil {
				t.Fatalf("deleted client was re-created: %+v", rec)
			}
		})
	}
}

func TestMeAsksSessionsWithoutSubjectToSignInAgain(t *testing.T) {
	_, srv := newAccessTestServer(t)
	old := gin.New()
	old.Use(sessions.Sessions("3x-ui", cookie.NewStore([]byte("oidc-test-session-secret"))))
	old.GET("/", func(c *gin.Context) {
		s := sessions.Default(c)
		s.Set("OIDC_EMAIL", "carol@example.com")
		s.Set("OIDC_NAME", "Carol")
		if err := s.Save(); err != nil {
			t.Error(err)
		}
	})
	oldSrv := httptest.NewServer(old)
	t.Cleanup(oldSrv.Close)
	jar, _ := cookiejar.New(nil)
	carol := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	getBody(t, carol, oldSrv.URL+"/")

	status, header, _ := getBody(t, carol, srv.URL+"/me")

	if status != http.StatusFound || header.Get("Location") != "/auth/oidc/login" {
		t.Fatalf("/me with a pre-upgrade session = %d %q, want a redirect to sign in", status, header.Get("Location"))
	}
	if _, err := (&service.ClientService{}).GetRecordByEmail(nil, "carol@example.com"); err == nil {
		t.Fatal("a pre-upgrade session provisioned a client")
	}
}

const localAdminName, localAdminPass = "localadmin", "local-pass-1"

// localLogin sets the panel admin's password and signs client in with it.
func localLogin(t *testing.T, client *http.Client, baseURL string) {
	t.Helper()
	hash, err := crypto.HashPasswordAsBcrypt(localAdminPass)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Model(&model.User{}).Where("1 = 1").Updates(map[string]any{"username": localAdminName, "password": hash}).Error; err != nil {
		t.Fatal(err)
	}
	_, _, raw := getBody(t, client, baseURL+"/csrf-token")
	var token struct {
		Obj string `json:"obj"`
	}
	if err := json.Unmarshal(raw, &token); err != nil {
		t.Fatal(err)
	}
	form := url.Values{"username": {localAdminName}, "password": {localAdminPass}}
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", token.Obj)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

func TestMeServesALocalAdminWithSSOOff(t *testing.T) {
	_, srv := newAccessTestServer(t)
	t.Setenv("XUI_OIDC_ENABLED", "false")
	jar, _ := cookiejar.New(nil)
	admin := &http.Client{Jar: jar}
	localLogin(t, admin, srv.URL)

	if status, _, body := getBody(t, admin, srv.URL+"/me/api/profile"); status != http.StatusOK {
		t.Fatalf("local admin profile = %d %s", status, body)
	}
}

func TestDeletingAListedAdminEmailIsRefused(t *testing.T) {
	idp, srv := newAccessTestServer(t)
	t.Setenv("XUI_OIDC_ADMIN_EMAILS", "admin@example.com,boss@example.com")
	admin, _ := signIn(t, idp, srv.URL, "sub-admin", "admin@example.com")
	getBody(t, admin, srv.URL+"/panel/api/setting/oidcUsers")
	var boss model.OIDCUser
	if err := database.GetDB().Where("email = ?", "boss@example.com").First(&boss).Error; err != nil {
		t.Fatal(err)
	}
	post := func(path, body string) (success bool, msg string) {
		resp, err := admin.Post(srv.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			Success bool   `json:"success"`
			Msg     string `json:"msg"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out.Success, out.Msg
	}
	if ok, msg := post(fmt.Sprintf("/panel/api/setting/oidcUsers/setAdmin/%d", boss.Id), `{"isAdmin":false}`); !ok {
		t.Fatalf("demote: %s", msg)
	}

	ok, msg := post(fmt.Sprintf("/panel/api/setting/oidcUsers/delete/%d", boss.Id), "")

	want := "boss@example.com is in the admin email list; remove it from that list first"
	if ok || msg != want {
		t.Fatalf("delete = %v %q, want refusal %q", ok, msg, want)
	}
	if err := database.GetDB().Where("email = ?", "boss@example.com").First(&boss).Error; err != nil || boss.IsAdmin {
		t.Fatalf("row after refused delete: %+v (err %v)", boss, err)
	}
}

func TestLocalLoginReplacesANonAdminOIDCSession(t *testing.T) {
	idp, srv := newAccessTestServer(t)
	dave, _ := signIn(t, idp, srv.URL, "sub-dave", "dave@example.com")

	localLogin(t, dave, srv.URL)

	status, _, body := getBody(t, dave, srv.URL+"/panel/")
	if status != http.StatusOK || !strings.Contains(string(body), localAdminName) {
		t.Fatalf("/panel/ after local login = %d %s", status, body)
	}
}

func TestOIDCIssuerTrailingSlash(t *testing.T) {
	cases := []struct {
		name, issuerSuffix, entered string
		saved                       bool
	}{
		{"issuer with a slash, from the environment", "/", " %s/ ", false},
		{"issuer with a slash, saved in the panel", "/", " %s/ ", true},
		{"surplus slash on a slashless issuer still works", "", "%s/", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			idp, srv := newAccessTestServer(t)
			idp.issuerSuffix = tc.issuerSuffix
			entered := fmt.Sprintf(tc.entered, idp.server.URL)
			if tc.saved {
				settings := panel.OIDCSettingsService{}
				dto := settings.GetRedacted()
				dto.IssuerURL = entered
				if _, err := settings.Save(dto); err != nil {
					t.Fatal(err)
				}
			} else {
				t.Setenv("XUI_OIDC_ISSUER_URL", entered)
			}

			client, loginError := signIn(t, idp, srv.URL, "sub-admin", "admin@example.com")

			if status, _, body := getBody(t, client, srv.URL+"/panel/"); loginError != "" || status != http.StatusOK {
				t.Fatalf("login error %q, /panel/ = %d %s", loginError, status, body)
			}
		})
	}
}

// Catches a database error being read as revoked access, which signed the user out.
func TestMeKeepsTheSessionWhenSettingsCannotBeRead(t *testing.T) {
	idp, srv := newAccessTestServer(t)
	settings := &panel.OIDCSettingsService{}
	if _, err := settings.Save(settings.GetRedacted()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XUI_OIDC_ENABLED", "false")
	carol, loginError := signIn(t, idp, srv.URL, "sub-carol", "carol@example.com")
	if loginError != "" {
		t.Fatalf("setup: sign-in failed: %s", loginError)
	}
	db := database.GetDB()
	if err := db.Exec("ALTER TABLE settings RENAME TO unavailable").Error; err != nil {
		t.Fatal(err)
	}
	if status, _, body := getBody(t, carol, srv.URL+"/me/api/profile"); status != http.StatusUnauthorized {
		t.Fatalf("profile without readable settings = %d %s, want 401", status, body)
	}
	if err := db.Exec("ALTER TABLE unavailable RENAME TO settings").Error; err != nil {
		t.Fatal(err)
	}
	if status, _, body := getBody(t, carol, srv.URL+"/me/api/profile"); status != http.StatusOK {
		t.Fatalf("profile after the database recovered = %d %s, want 200", status, body)
	}
}

// Catches an SSO administrator keeping the open panel after SSO access was withdrawn.
func TestPanelRechecksSSOAccessOnEveryRequest(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
	}{
		{"sso turned off", map[string]string{"XUI_OIDC_ENABLED": "false"}},
		{"removed from the lists", map[string]string{"XUI_OIDC_ADMIN_EMAILS": "other@example.com", "XUI_OIDC_ALLOWED_DOMAINS": "other.example"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idp, srv := newAccessTestServer(t)
			admin, _ := signIn(t, idp, srv.URL, "sub-admin", "admin@example.com")
			admin.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			if status, _, body := getBody(t, admin, srv.URL+"/panel/"); status != http.StatusOK {
				t.Fatalf("setup: SSO admin cannot open the panel: %d %s", status, body)
			}
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if status, _, body := getBody(t, admin, srv.URL+"/panel/"); status != http.StatusFound {
				t.Fatalf("/panel/ after access was withdrawn = %d %s, want a redirect to /me", status, body)
			}
		})
	}
}
