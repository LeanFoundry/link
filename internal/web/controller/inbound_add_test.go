package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/entity"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

// A client-supplied nodeId must never reach the stored row: there are no remote nodes to run it on.
func TestAddInboundIgnoresNodeID(t *testing.T) {
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))

	gin.SetMode(gin.TestMode)
	body, _ := json.Marshal(map[string]any{
		"remark": "node-ignored", "enable": true, "port": 43410, "protocol": "vless", "nodeId": 5,
		"settings":       `{"clients":[],"decryption":"none"}`,
		"streamSettings": `{"network":"tcp","security":"none"}`,
		"sniffing":       `{"enabled":false}`,
	})
	engine := gin.New()
	engine.Use(sessions.Sessions("3x-ui", cookie.NewStore([]byte("add-inbound-test"))))
	engine.POST("/", func(c *gin.Context) {
		if err := session.SetLoginUser(c, &model.User{Id: 1}); err != nil {
			t.Errorf("set login user: %v", err)
		}
		(&InboundController{}).addInbound(c)
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(w, req)

	var msg entity.Msg
	if err := json.Unmarshal(w.Body.Bytes(), &msg); err != nil || !msg.Success {
		t.Fatalf("addInbound failed: %v %s", err, w.Body.String())
	}
	var stored model.Inbound
	if err := database.GetDB().Where("remark = ?", "node-ignored").First(&stored).Error; err != nil {
		t.Fatalf("load inbound: %v", err)
	}
	if stored.NodeID != nil {
		t.Fatalf("stored NodeID = %d, want nil", *stored.NodeID)
	}
}
