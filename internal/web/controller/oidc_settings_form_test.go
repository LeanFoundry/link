package controller

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
)

// The settings page used to post this form body; a cached bundle still does.
func TestSaveOIDCConfigBindsAFormBody(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	gin.SetMode(gin.TestMode)
	a := &SettingController{}
	r := gin.New()
	r.POST("/oidcConfig", a.saveOIDCConfig)
	form := url.Values{
		"enabled": {"true"}, "providerName": {"SSO"}, "issuerUrl": {"https://idp.example.com"},
		"clientId": {"c"}, "clientSecret": {"s"}, "redirectUrl": {"https://panel.example.com/auth/oidc/callback"},
		"allowedDomains": {"example.com"}, "autoCreateClient": {"true"},
	}
	req := httptest.NewRequest(http.MethodPost, "/oidcConfig", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")

	r.ServeHTTP(httptest.NewRecorder(), req)

	got := a.oidcSettingsService.GetEffectiveConfig()
	if !got.Enabled || got.IssuerURL != "https://idp.example.com" || got.ClientID != "c" ||
		len(got.AllowedDomains) != 1 || !got.AutoCreateClient {
		t.Fatalf("stored config after a form save: %+v", got)
	}
}
