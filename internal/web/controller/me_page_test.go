package controller

import (
	"net/http"
	"strings"
	"testing"
)

// Users and administrators open My VPN inside the same panel page; only administrators get the admin menu.
func TestMyVPNOpensInThePanelShell(t *testing.T) {
	idp, srv := newAccessTestServer(t)
	admin, _ := signIn(t, idp, srv.URL, "sub-admin", "admin@example.com")
	user, _ := signIn(t, idp, srv.URL, "sub-carol", "carol@example.com")

	for _, tc := range []struct {
		name, path, wantPath, wantFlag string
		client                         *http.Client
	}{
		{"admin", "/panel/my-vpn", "/panel/my-vpn", "window.X_UI_IS_ADMIN=true", admin},
		{"admin on the old address", "/me", "/panel/my-vpn", "window.X_UI_IS_ADMIN=true", admin},
		{"user on the old address", "/me", "/panel/my-vpn", "window.X_UI_IS_ADMIN=false", user},
		{"user on an admin page", "/panel/", "/panel/my-vpn", "window.X_UI_IS_ADMIN=false", user},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := tc.client.Get(srv.URL + tc.path)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			status, _, body := getBody(t, tc.client, srv.URL+tc.path)
			if status != http.StatusOK || resp.Request.URL.Path != tc.wantPath || !strings.Contains(string(body), tc.wantFlag) {
				t.Fatalf("%s ended on %s with %d %s, want %s with %s", tc.path, resp.Request.URL.Path, status, body, tc.wantPath, tc.wantFlag)
			}
		})
	}

	status, header, _ := getBody(t, &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, srv.URL+"/panel/my-vpn")
	if status != http.StatusFound || header.Get("Location") != "/auth/oidc/login" {
		t.Fatalf("a visitor got %d %q, want a redirect to sign in", status, header.Get("Location"))
	}
}
