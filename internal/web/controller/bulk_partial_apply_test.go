package controller

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

// The inbound writes land, then a later database step fails: the restart must still be flagged.
func TestBulkHandlersFlagRestartOnPartialApply(t *testing.T) {
	const email = "partial-bulk@example.com"
	abortOn := func(event string) func(*testing.T, *gorm.DB) {
		return func(t *testing.T, db *gorm.DB) {
			if err := db.Exec("CREATE TRIGGER injected BEFORE " + event + " BEGIN SELECT RAISE(ABORT, 'injected'); END").Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	bulk := map[string]any{"emails": []string{email}, "addBytes": 10, "flow": "xtls-rprx-vision"}
	cases := map[string]struct {
		inject func(*testing.T, *gorm.DB)
		body   any
		call   func(*gin.Context, int)
	}{
		"bulkDisable": {
			abortOn("UPDATE OF enable ON client_traffics"), bulk,
			func(c *gin.Context, _ int) { (&ClientController{}).bulkDisable(c) },
		},
		"bulkDelete": {
			abortOn("DELETE ON clients"), bulk,
			func(c *gin.Context, _ int) { (&ClientController{}).bulkDelete(c) },
		},
		"delDepleted": {
			abortOn("DELETE ON clients"), nil,
			func(c *gin.Context, _ int) { (&ClientController{}).delDepleted(c) },
		},
		"bulkAdjust": {func(t *testing.T, db *gorm.DB) {
			err := db.Callback().Query().After("gorm:query").Register("injected", func(tx *gorm.DB) {
				if strings.Contains(tx.Statement.SQL.String(), "enable = ? AND email IN") {
					_ = tx.AddError(errors.New("injected"))
				}
			})
			if err != nil {
				t.Fatal(err)
			}
		}, bulk, func(c *gin.Context, _ int) { (&ClientController{}).bulkAdjust(c) }},
		"delAllInboundClients": {
			abortOn("DELETE ON clients"), nil,
			func(c *gin.Context, id int) {
				c.Params = gin.Params{{Key: "id", Value: strconv.Itoa(id)}}
				(&InboundController{}).delAllInboundClients(c)
			},
		},
		"delInbound": {
			abortOn("DELETE ON inbounds"), nil,
			func(c *gin.Context, id int) {
				c.Params = gin.Params{{Key: "id", Value: strconv.Itoa(id)}}
				(&InboundController{}).delInbound(c)
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
			db := database.GetDB()
			ib := &model.Inbound{
				UserId: 1, Enable: true, Port: 43350, Tag: "in-bulk-partial", Protocol: model.VLESS,
				Settings: `{"clients": []}`, StreamSettings: `{"network":"tcp","security":"tls"}`,
			}
			if err := db.Create(ib).Error; err != nil {
				t.Fatal(err)
			}
			if _, err := (&service.ClientService{}).Create(&service.InboundService{}, &service.ClientCreatePayload{
				Client:     model.Client{Email: email, ID: "11111111-2222-3333-4444-555555555555", SubID: "sub-bulk", Enable: true, TotalGB: 1},
				InboundIds: []int{ib.Id},
			}); err != nil {
				t.Fatal(err)
			}
			if err := db.Exec("UPDATE client_traffics SET up = 2 WHERE email = ?", email).Error; err != nil {
				t.Fatal(err)
			}
			tc.inject(t, db)

			(&ClientController{}).xrayService.IsNeedRestartAndSetFalse()
			c, w := postCtx(t, email, tc.body)
			sessions.Sessions("3x-ui", cookie.NewStore([]byte("bulk-test-secret")))(c)
			if err := session.SetLoginUser(c, &model.User{Id: 1}); err != nil {
				t.Fatal(err)
			}
			tc.call(c, ib.Id)

			assertPartialApply(t, w)
			if !(&ClientController{}).xrayService.IsNeedRestartAndSetFalse() {
				t.Fatal("a partly-applied change left Xray unflagged for restart")
			}
		})
	}
}

// One inbound re-enables the depleted client, the other fails on its settings.
func TestResetTrafficHandlerFlagsRestartOnPartialApply(t *testing.T) {
	const email = "partial-reset@example.com"
	seedPartlyApplyingClient(t, email, 43360)
	if err := database.GetDB().Exec("UPDATE client_traffics SET enable = false WHERE email = ?", email).Error; err != nil {
		t.Fatal(err)
	}

	a := &ClientController{}
	a.xrayService.IsNeedRestartAndSetFalse()
	c, w := postCtx(t, email, nil)
	a.resetTrafficByEmail(c)

	assertPartialApply(t, w)
	if !a.xrayService.IsNeedRestartAndSetFalse() {
		t.Fatal("a partly-applied traffic reset left Xray unflagged for restart")
	}
}
