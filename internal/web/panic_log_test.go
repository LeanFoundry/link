package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/robfig/cron/v3"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/global"
)

func TestHandlerPanicReachesThePanelLog(t *testing.T) {
	t.Setenv("XUI_DEBUG", "")
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	server := NewServer()
	server.cron = cron.New()
	global.SetWebServer(server)
	t.Cleanup(server.cancel)
	engine, err := server.initRouter()
	if err != nil {
		t.Fatal(err)
	}
	engine.GET("/boom/:token", func(*gin.Context) { panic("kaboom-marker") })

	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boom/secret-value", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	var entry string
	for _, line := range logger.GetLogs(100, "error") {
		if strings.Contains(line, "kaboom-marker") {
			entry = line
		}
	}
	if !strings.Contains(entry, "GET /boom/:token") || !strings.Contains(entry, "panic_log_test.go") {
		t.Fatalf("panic entry lacks the route or stack: %q", entry)
	}
	if strings.Contains(entry, "secret-value") {
		t.Fatalf("panic entry logs the raw path: %q", entry)
	}
}
