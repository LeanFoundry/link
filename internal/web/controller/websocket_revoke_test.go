package controller

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	ws "github.com/gorilla/websocket"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
	"github.com/mhsanaei/3x-ui/v3/internal/web/websocket"
)

func TestWebSocketStopsWhenTheLoginIsRevoked(t *testing.T) {
	cases := []struct {
		name   string
		revoke func(t *testing.T)
	}{
		{"password changed", func(t *testing.T) {
			if err := (&panel.UserService{}).BumpLoginEpoch(); err != nil {
				t.Fatal(err)
			}
		}},
		{"oidc admin demoted", func(t *testing.T) {
			if err := database.GetDB().Model(&model.OIDCUser{}).Where("email = ?", "ops@example.com").Update("is_admin", false).Error; err != nil {
				t.Fatal(err)
			}
		}},
		{"sso turned off", func(t *testing.T) { t.Setenv("XUI_OIDC_ENABLED", "false") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XUI_OIDC_ENABLED", "true")
			t.Setenv("XUI_OIDC_ISSUER_URL", "https://idp.example.com")
			t.Setenv("XUI_OIDC_CLIENT_ID", "test-client")
			t.Setenv("XUI_OIDC_REDIRECT_URL", "https://panel.example.com/auth/oidc/callback")
			t.Setenv("XUI_OIDC_ADMIN_EMAILS", "ops@example.com")
			dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
			if _, err := (&panel.OIDCUserService{}).Add("ops@example.com", "Ops", true); err != nil {
				t.Fatal(err)
			}
			gin.SetMode(gin.TestMode)
			hub := websocket.NewHub()
			go hub.Run()
			t.Cleanup(hub.Stop)
			engine := gin.New()
			engine.Use(sessions.Sessions("3x-ui", cookie.NewStore([]byte("ws-test-session-secret"))))
			engine.GET("/signin", func(c *gin.Context) {
				user, err := (&panel.UserService{}).GetFirstUser()
				if err == nil {
					err = session.SetOIDCIdentity(c, "ops@example.com", "Ops", "sub-ops", true)
				}
				if err == nil {
					err = session.SetLoginUser(c, user)
				}
				if err != nil {
					t.Error(err)
				}
			})
			engine.GET("/ws", NewWebSocketController(panel.NewWebSocketService(hub)).HandleWebSocket)
			srv := httptest.NewServer(engine)
			t.Cleanup(srv.Close)

			resp, err := http.Get(srv.URL + "/signin")
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			cookies := resp.Cookies()
			latest := cookies[len(cookies)-1] // Each session save appends a cookie; the last one wins.
			header := http.Header{"Cookie": {latest.Name + "=" + latest.Value}}
			conn, _, err := ws.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", header)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { conn.Close() })
			for deadline := time.Now().Add(2 * time.Second); hub.GetClientCount() == 0; time.Sleep(5 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("socket never registered")
				}
			}
			_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			hub.Broadcast(websocket.MessageTypeNotification, "before")
			if _, msg, err := conn.ReadMessage(); err != nil || !strings.Contains(string(msg), "before") {
				t.Fatalf("live session got %q, %v", msg, err)
			}

			tc.revoke(t)
			hub.Broadcast(websocket.MessageTypeNotification, "secret")

			if _, msg, err := conn.ReadMessage(); !ws.IsCloseError(err, ws.ClosePolicyViolation) {
				t.Fatalf("revoked session got %q, %v, want a policy-violation close", msg, err)
			}
		})
	}
}
