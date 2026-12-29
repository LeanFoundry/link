package service

import (
	"fmt"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// Catches the reset of one large inbound exceeding SQLite's bind variable limit.
func TestResetInboundTrafficAboveSQLiteVariableLimit(t *testing.T) {
	setupBulkDB(t)
	db := database.GetDB()
	const total = 33000
	records := make([]model.ClientRecord, total)
	traffics := make([]xray.ClientTraffic, total)
	for i := range total {
		email := fmt.Sprintf("u%d@example.com", i)
		records[i] = model.ClientRecord{Email: email, SubID: email, Enable: true}
		traffics[i] = xray.ClientTraffic{Email: email, Enable: true, Up: 1}
	}
	if err := db.CreateInBatches(records, 200).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.CreateInBatches(traffics, 200).Error; err != nil {
		t.Fatal(err)
	}
	ib := mkInbound(t, 31012, model.VLESS, `{"clients":[]}`)
	if err := db.Exec("INSERT INTO client_inbounds (client_id, inbound_id) SELECT id, ? FROM clients", ib.Id).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := (&ClientService{}).ResetAllClientTraffics(&InboundService{}, ib.Id); err != nil {
		t.Fatalf("ResetAllClientTraffics: %v", err)
	}

	var used int64
	if err := db.Model(&xray.ClientTraffic{}).Where("up <> 0").Count(&used).Error; err != nil {
		t.Fatal(err)
	}
	if used != 0 {
		t.Fatalf("%d clients kept their usage", used)
	}
}
