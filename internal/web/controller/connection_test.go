package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

// The certificate and key live in the inbound; no connections response may carry the key.
func TestConnectionRoutes(t *testing.T) {
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))

	previous := runtime.GetManager()
	runtime.SetManager(runtime.NewManager(runtime.LocalDeps{APIPort: func() int { return 0 }}))
	t.Cleanup(func() { runtime.SetManager(previous) })

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(sessions.Sessions("3x-ui", cookie.NewStore([]byte("connection-test"))))
	engine.Use(func(c *gin.Context) {
		if err := session.SetLoginUser(c, &model.User{Id: 1}); err != nil {
			t.Errorf("set login user: %v", err)
		}
	})
	NewConnectionController(engine.Group("/connections"))

	call := func(method, path, body string, out any) string {
		t.Helper()
		req := httptest.NewRequest(method, "/connections"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		var msg struct {
			Success bool            `json:"success"`
			Msg     string          `json:"msg"`
			Obj     json.RawMessage `json:"obj"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &msg) != nil {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "PRIVATE KEY") {
			t.Fatalf("%s returned a private key", path)
		}
		if !msg.Success {
			return msg.Msg
		}
		if out != nil {
			if err := json.Unmarshal(msg.Obj, out); err != nil {
				t.Fatalf("%s obj %s: %v", path, msg.Obj, err)
			}
		}
		return ""
	}

	body := `{"name":"Direct UDP","enabled":true,"slug":"udp","type":"hysteria2","address":"udp.example.com","port":8443,"certMode":"self-signed"}`
	var added service.ConnectionView
	(&service.XrayService{}).IsNeedRestartAndSetFalse()
	if msg := call(http.MethodPost, "/add", body, &added); msg != "" {
		t.Fatalf("add: %s", msg)
	}
	if added.Slug != "udp" || added.ListenPort != 8443 || added.PublicKeySha256 == "" {
		t.Fatalf("added = %+v", added)
	}
	if !(&service.XrayService{}).IsNeedRestartAndSetFalse() {
		t.Fatal("the core is not running to take the new inbound, so a restart must be requested")
	}
	var inbound model.Inbound
	if err := database.GetDB().First(&inbound, added.InboundId).Error; err != nil || inbound.UserId != 1 {
		t.Fatalf("inbound owner = %d, %v", inbound.UserId, err)
	}
	if msg := call(http.MethodPost, "/add", body, nil); !strings.Contains(msg, service.ErrConnectionSlugTaken.Error()) {
		t.Fatalf("duplicate add: %q", msg)
	}

	id := strconv.Itoa(added.Id)
	var updated service.ConnectionView
	if msg := call(http.MethodPost, "/update/"+id, strings.Replace(body, "Direct UDP", "Fast", 1), &updated); msg != "" || updated.Name != "Fast" {
		t.Fatalf("update: %q %+v", msg, updated)
	}
	if msg := call(http.MethodPost, "/reorder", `{"ids":[`+id+`]}`, nil); msg != "" {
		t.Fatalf("reorder: %s", msg)
	}
	var result service.ConnectionTestResult
	if msg := call(http.MethodPost, "/test/"+id, "", &result); msg != "" || result != (service.ConnectionTestResult{Status: "Xray is not running"}) {
		t.Fatalf("test: %q %+v", msg, result)
	}
	var listed []service.ConnectionView
	if msg := call(http.MethodGet, "/list", "", &listed); msg != "" || len(listed) != 1 || listed[0].Name != "Fast" || listed[0].SortOrder != 1 {
		t.Fatalf("list: %q %+v", msg, listed)
	}
	if msg := call(http.MethodPost, "/del/"+id, "", nil); msg != "" {
		t.Fatalf("del: %s", msg)
	}
	var left int64
	if err := database.GetDB().Model(&model.Inbound{}).Count(&left).Error; err != nil || left != 0 {
		t.Fatalf("inbounds = %d, %v", left, err)
	}
}
