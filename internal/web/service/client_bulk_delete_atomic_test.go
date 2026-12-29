package service

import (
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// Catches a failed bulk delete committing half of it: a client gone from the
// settings but still kept, or kept without the traffic row that enforces limits.
func TestBulkDeletePurgeAndRemovalAreOneTransaction(t *testing.T) {
	for _, failing := range []struct{ name, table string }{
		{"purge fails", "client_traffics"},
		{"settings write fails", "inbounds"},
	} {
		t.Run(failing.name, func(t *testing.T) {
			setupBulkDB(t)
			setupLocalRuntime(t)
			db := database.GetDB()
			c := model.Client{Email: "gone@example.com", ID: "88888888-8888-8888-8888-888888888888", SubID: "gone", Enable: true}
			ib := mkInbound(t, 31041, model.VLESS, clientsSettings(t, []model.Client{c}))
			if err := (&ClientService{}).SyncInbound(nil, ib.Id, []model.Client{c}); err != nil {
				t.Fatal(err)
			}
			if err := (&InboundService{}).AddClientStat(db, ib.Id, &c); err != nil {
				t.Fatal(err)
			}
			fail := func(tx *gorm.DB) {
				if tx.Statement.Table == failing.table {
					tx.AddError(errors.New("injected failure"))
				}
			}
			if err := errors.Join(
				db.Callback().Delete().Before("gorm:delete").Register("test:fail-delete", fail),
				db.Callback().Update().Before("gorm:update").Register("test:fail-update", fail),
			); err != nil {
				t.Fatal(err)
			}

			res, _, err := (&ClientService{}).BulkDelete(&InboundService{}, []string{c.Email}, false)
			if err != nil || res.Deleted != 0 || len(res.Skipped) != 1 {
				t.Fatalf("BulkDelete = %+v, %v; want the client skipped", res, err)
			}
			var stored model.Inbound
			if err := db.First(&stored, ib.Id).Error; err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(stored.Settings, c.Email) {
				t.Fatalf("a skipped client left the settings: %s", stored.Settings)
			}
			var rows int64
			if err := db.Model(&xray.ClientTraffic{}).Where("email = ?", c.Email).Count(&rows).Error; err != nil || rows != 1 {
				t.Fatalf("traffic rows of the skipped client = %d (%v), want 1", rows, err)
			}
		})
	}
}
