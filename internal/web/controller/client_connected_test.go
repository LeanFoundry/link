package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// Catches offline, deleted or turned-off clients being listed, wrong fields, and a null empty list.
func TestConnectedListsOnlyConnectedDevices(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	db := database.GetDB()
	for _, email := range []string{"zoe@x", "amy@x~1111", "offline@x", "off@x"} {
		client := model.ClientRecord{Email: email, Enable: true}
		if err := db.Create(&client).Error; err != nil {
			t.Fatal(err)
		}
		if email == "amy@x~1111" {
			if err := db.Create(&model.Device{OwnerEmail: "amy@x", Name: "Phone", ClientId: client.Id}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := db.Model(&model.ClientRecord{}).Where("email = ?", "off@x").Update("enable", false).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&xray.ClientTraffic{Email: "amy@x~1111", Enable: true, Up: 11, Down: 22}).Error; err != nil {
		t.Fatal(err)
	}
	process := xray.NewTestProcess(&xray.Config{}, filepath.Join(t.TempDir(), "config.json"))
	t.Cleanup(service.SetXrayProcessForTest(process))
	router := gin.New()
	NewClientController(router.Group("/panel/api/clients"))
	connected := func() string {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panel/api/clients/connected", nil))
		var body struct {
			Success bool            `json:"success"`
			Obj     json.RawMessage `json:"obj"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || !body.Success {
			t.Fatalf("GET connected: %d %s (%v)", rec.Code, rec.Body, err)
		}
		return string(body.Obj)
	}

	if got := connected(); got != "[]" {
		t.Fatalf("nobody online: obj = %s, want []", got)
	}

	(&service.InboundService{}).RefreshLocalOnlineClients(
		[]string{"zoe@x", "amy@x~1111", "deleted@x", "off@x"}, nil,
		[]xray.OnlineUser{{Email: "amy@x~1111", IPs: []xray.OnlineIP{{IP: "203.0.113.9"}, {IP: "198.51.100.4"}}}},
	)
	var got []service.ConnectedDevice
	if err := json.Unmarshal([]byte(connected()), &got); err != nil {
		t.Fatal(err)
	}
	for i := range got {
		if got[i].ConnectedSince <= 0 {
			t.Errorf("%s has no connectedSince", got[i].Email)
		}
		got[i].ConnectedSince = 0
	}
	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	const want = `[{"email":"amy@x~1111","ownerEmail":"amy@x","deviceName":"Phone","ips":["198.51.100.4","203.0.113.9"],"connectedSince":0,"up":11,"down":22},` +
		`{"email":"zoe@x","ownerEmail":"","deviceName":"","ips":[],"connectedSince":0,"up":0,"down":0}]`
	if string(gotJSON) != want {
		t.Fatalf("connected = %s\nwant %s", gotJSON, want)
	}
}
