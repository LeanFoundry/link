package controller

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/web/entity"
	"github.com/mhsanaei/3x-ui/v3/internal/web/locale"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

// renameAdmin renames the panel account "localadmin" to "root" through the handler.
func renameAdmin(t *testing.T) entity.Msg {
	t.Helper()
	users := panel.UserService{}
	if err := users.UpdateFirstUser("localadmin", "old-password"); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(sessions.Sessions("3x-ui", cookie.NewStore([]byte("rename-test-secret"))))
	engine.Use(func(c *gin.Context) {
		c.Set("I18n", func(_ locale.I18nType, key string, _ ...string) string { return key })
	})
	engine.GET("/login", func(c *gin.Context) {
		u, err := users.GetFirstUser()
		if err == nil {
			err = session.SetLoginUser(c, u)
		}
		if err != nil {
			t.Error(err)
		}
	})
	NewSettingController(engine.Group("/panel/api"))
	srv := httptest.NewServer(engine)
	t.Cleanup(srv.Close)

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	resp, err := client.Get(srv.URL + "/login")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	resp, err = client.PostForm(srv.URL+"/panel/api/setting/updateUser", url.Values{
		"oldUsername": {"localadmin"}, "oldPassword": {"old-password"},
		"newUsername": {"root"}, "newPassword": {"new-password"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var msg entity.Msg
	if err := json.NewDecoder(resp.Body).Decode(&msg); err != nil || !msg.Success {
		t.Fatalf("rename failed: %v %+v", err, msg)
	}
	return msg
}

func TestRenamingTheAdminFollowsInSSOSettings(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	settings := panel.OIDCSettingsService{}
	if _, err := settings.Save(panel.OIDCSettingsDTO{AdminUsername: "localadmin"}); err != nil {
		t.Fatal(err)
	}

	msg := renameAdmin(t)

	if got := settings.GetEffectiveConfig().AdminUsername; got != "root" {
		t.Fatalf("SSO adminUsername = %q, want %q", got, "root")
	}
	if msg.Obj != nil {
		t.Fatalf("unexpected warning %v", msg.Obj)
	}
}

func TestRenamingTheAdminWarnsWhenTheEnvironmentPinsTheName(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	t.Setenv("XUI_OIDC_ADMIN_USERNAME", "localadmin")

	msg := renameAdmin(t)

	if msg.Obj != "pages.settings.toasts.oidcAdminUsernameFromEnv" {
		t.Fatalf("warning = %v, want the environment warning", msg.Obj)
	}
}
