package session

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
)

// A database outage must refuse the request without signing the administrator out.
func TestLoginSurvivesADatabaseError(t *testing.T) {
	for _, name := range []string{"User", "OIDCUser", "Setting"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("XUI_OIDC_ENABLED", "true")
			t.Setenv("XUI_OIDC_ISSUER_URL", "https://idp.example.com")
			t.Setenv("XUI_OIDC_CLIENT_ID", "test-client")
			t.Setenv("XUI_OIDC_REDIRECT_URL", "https://panel.example.com/auth/oidc/callback")
			t.Setenv("XUI_OIDC_ADMIN_EMAILS", "admin@example.com")
			dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
			db := database.GetDB()
			table := db.NamingStrategy.TableName(name)
			user := &model.User{Username: "root", Password: "hash"}
			if err := db.Create(user).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&model.OIDCUser{Email: "admin@example.com", IsAdmin: true}).Error; err != nil {
				t.Fatal(err)
			}
			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.Use(sessions.Sessions(sessionCookieName, cookie.NewStore([]byte("db-error-test-secret"))))
			router.GET("/login", func(c *gin.Context) {
				if err := SetOIDCIdentity(c, "admin@example.com", "Admin", "sub", true); err != nil {
					t.Error(err)
				}
				if err := SetLoginUser(c, user); err != nil {
					t.Error(err)
				}
			})
			router.GET("/check", func(c *gin.Context) { c.String(http.StatusOK, strconv.FormatBool(IsLogin(c))) })
			srv := httptest.NewServer(router)
			t.Cleanup(srv.Close)
			jar, _ := cookiejar.New(nil)
			client := &http.Client{Jar: jar}
			get := func(path string) string {
				resp, err := client.Get(srv.URL + path)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				body := make([]byte, 8)
				n, _ := resp.Body.Read(body)
				return string(body[:n])
			}
			get("/login")

			if err := db.Exec("ALTER TABLE " + table + " RENAME TO unavailable").Error; err != nil {
				t.Fatal(err)
			}
			if got := get("/check"); got != "false" {
				t.Fatalf("logged in while %s is unreadable: %q", table, got)
			}
			if err := db.Exec("ALTER TABLE unavailable RENAME TO " + table).Error; err != nil {
				t.Fatal(err)
			}
			if got := get("/check"); got != "true" {
				t.Fatalf("login after %s recovered = %q, want true", table, got)
			}
		})
	}
}
