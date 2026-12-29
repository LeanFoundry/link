package service

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func seedRenewingClient(t *testing.T, svc *InboundService, port int, email string, enable bool) int {
	t.Helper()
	past := time.Now().Add(-48 * time.Hour).UnixMilli()
	c := model.Client{Email: email, ID: "22222222-2222-2222-2222-222222222222", SubID: "sub-" + email, Enable: enable, Reset: 30, ExpiryTime: past}
	ib := mkInbound(t, port, model.VLESS, clientsSettings(t, []model.Client{c}))
	if err := svc.clientService.SyncInbound(nil, ib.Id, []model.Client{c}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddClientStat(database.GetDB(), ib.Id, &c); err != nil {
		t.Fatal(err)
	}
	return ib.Id
}

func renewAndReadEnable(t *testing.T, svc *InboundService, email string) (record, traffic bool, expiry int64) {
	t.Helper()
	db := database.GetDB()
	if _, _, err := svc.autoRenewClients(db, newTrafficMutationBatch()); err != nil {
		t.Fatal(err)
	}
	var tr xray.ClientTraffic
	if err := db.Where("email = ?", email).First(&tr).Error; err != nil {
		t.Fatal(err)
	}
	return lookupClientRecord(t, email).Enable, tr.Enable, tr.ExpiryTime
}

// Catches auto-renew switching a client back on after an admin switched it off.
func TestAutoRenewKeepsOperatorDisabledClientOff(t *testing.T) {
	const email = "blocked@example.com"
	for _, tc := range []struct {
		name    string
		disable func(t *testing.T, svc *InboundService)
	}{
		{"bulk disable", func(t *testing.T, svc *InboundService) {
			if _, _, err := svc.clientService.BulkSetEnable(svc, []string{email}, false); err != nil {
				t.Fatal(err)
			}
		}},
		{"toggle", func(t *testing.T, svc *InboundService) {
			if _, _, err := svc.clientService.SetClientEnableByEmail(svc, email, false); err != nil {
				t.Fatal(err)
			}
		}},
		{"edit form", func(t *testing.T, svc *InboundService) {
			rec := lookupClientRecord(t, email)
			updated := rec.ToClient()
			updated.Enable = false
			if _, err := svc.clientService.Update(svc, rec.Id, *updated); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupBulkDB(t)
			svc := &InboundService{}
			seedRenewingClient(t, svc, 30301, email, true)
			tc.disable(t, svc)

			record, traffic, expiry := renewAndReadEnable(t, svc, email)
			if record || traffic {
				t.Fatalf("renewal re-enabled an operator-disabled client: record=%v traffic=%v", record, traffic)
			}
			if expiry <= time.Now().UnixMilli() {
				t.Fatalf("the schedule must still advance, expiry = %d", expiry)
			}
		})
	}
}

// Catches the marker outliving the admin's re-enable, which would block later renewals.
func TestAutoRenewAfterOperatorReEnable(t *testing.T) {
	const email = "back@example.com"
	setupBulkDB(t)
	svc := &InboundService{}
	seedRenewingClient(t, svc, 30302, email, true)
	for _, enable := range []bool{false, true} {
		if _, _, err := svc.clientService.BulkSetEnable(svc, []string{email}, enable); err != nil {
			t.Fatal(err)
		}
	}
	// The system switches it off at expiry; the renewal must bring it back.
	if _, _, err := svc.disableInvalidClients(database.GetDB(), newTrafficMutationBatch()); err != nil {
		t.Fatal(err)
	}
	if record, traffic, _ := renewAndReadEnable(t, svc, email); !record || !traffic {
		t.Fatalf("renewal must re-enable: record=%v traffic=%v", record, traffic)
	}
}

// Catches saving the form of a system-disabled client being read as a manual disable.
func TestAutoRenewAfterSavingSystemDisabledClient(t *testing.T) {
	const email = "expired@example.com"
	setupBulkDB(t)
	svc := &InboundService{}
	seedRenewingClient(t, svc, 30303, email, true)
	if _, _, err := svc.disableInvalidClients(database.GetDB(), newTrafficMutationBatch()); err != nil {
		t.Fatal(err)
	}
	rec := lookupClientRecord(t, email)
	updated := rec.ToClient()
	updated.Comment = "note"
	if _, err := svc.clientService.Update(svc, rec.Id, *updated); err != nil {
		t.Fatal(err)
	}
	if record, traffic, _ := renewAndReadEnable(t, svc, email); !record || !traffic {
		t.Fatalf("renewal must re-enable: record=%v traffic=%v", record, traffic)
	}
}

// Catches the quota-restore paths re-enabling an operator-disabled client that also used up its quota.
func TestQuotaRestoreSkipsOperatorDisabledClient(t *testing.T) {
	const email = "full@example.com"
	setupBulkDB(t)
	svc := &InboundService{}
	seedRenewingClient(t, svc, 30304, email, true)
	if _, _, err := svc.clientService.BulkSetEnable(svc, []string{email}, false); err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Model(&xray.ClientTraffic{}).Where("email = ?", email).
		Updates(map[string]any{"total": 10, "up": 20}).Error; err != nil {
		t.Fatal(err)
	}
	emails, err := quotaDisabledEmails(database.GetDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(emails) != 0 {
		t.Fatalf("quota restore would re-enable %v", emails)
	}
}

// Catches export/import dropping the manual disable, so the restored client renews itself on.
func TestImportKeepsOperatorDisable(t *testing.T) {
	const email = "moved@example.com"
	for _, attached := range []bool{true, false} {
		setupBulkDB(t)
		svc := &InboundService{}
		ibID := seedRenewingClient(t, svc, 30305, email, true)
		if _, _, err := svc.clientService.BulkSetEnable(svc, []string{email}, false); err != nil {
			t.Fatal(err)
		}
		items, err := svc.clientService.ExportAll()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(items)
		if err != nil {
			t.Fatal(err)
		}
		var restored []ClientCreatePayload
		if err := json.Unmarshal(raw, &restored); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.clientService.Delete(svc, lookupClientRecord(t, email).Id, false); err != nil {
			t.Fatal(err)
		}
		restored[0].InboundIds = nil
		if attached {
			restored[0].InboundIds = []int{ibID}
		}
		if _, _, err := svc.clientService.ImportClients(svc, restored); err != nil {
			t.Fatal(err)
		}
		if !attached {
			// An orphan renews only once it is attached to an inbound again.
			if _, err := svc.clientService.Attach(svc, lookupClientRecord(t, email).Id, []int{ibID}); err != nil {
				t.Fatal(err)
			}
		}
		if record, traffic, _ := renewAndReadEnable(t, svc, email); record || traffic {
			t.Fatalf("attached=%v: imported client was re-enabled: record=%v traffic=%v", attached, record, traffic)
		}
	}
}

func disabledRenewingPayload(email string, inboundIds ...int) ClientCreatePayload {
	past := time.Now().Add(-48 * time.Hour).UnixMilli()
	return ClientCreatePayload{
		Client:     model.Client{Email: email, SubID: "sub-" + email, Reset: 30, ExpiryTime: past},
		InboundIds: inboundIds,
	}
}

// Catches a client created switched off being switched on by its first renewal.
func TestAutoRenewKeepsClientCreatedDisabledOff(t *testing.T) {
	const email = "parked@example.com"
	for name, create := range map[string]func(svc *InboundService, p ClientCreatePayload) error{
		"create": func(svc *InboundService, p ClientCreatePayload) error {
			_, err := svc.clientService.Create(svc, &p)
			return err
		},
		"bulk create": func(svc *InboundService, p ClientCreatePayload) error {
			_, _, err := svc.clientService.BulkCreate(svc, []ClientCreatePayload{p})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			setupBulkDB(t)
			svc := &InboundService{}
			ib := mkInbound(t, 30306, model.VLESS, clientsSettings(t, nil))
			if err := create(svc, disabledRenewingPayload(email, ib.Id)); err != nil {
				t.Fatal(err)
			}
			if record, traffic, _ := renewAndReadEnable(t, svc, email); record || traffic {
				t.Fatalf("renewal enabled a client created disabled: record=%v traffic=%v", record, traffic)
			}
		})
	}
}

// Catches an import without the marker being read as a manual disable.
func TestImportOfDisabledClientWithoutMarkerStillRenews(t *testing.T) {
	const email = "restored@example.com"
	setupBulkDB(t)
	svc := &InboundService{}
	ib := mkInbound(t, 30307, model.VLESS, clientsSettings(t, nil))
	items := []ClientCreatePayload{disabledRenewingPayload(email, ib.Id)}
	if _, _, err := svc.clientService.ImportClients(svc, items); err != nil {
		t.Fatal(err)
	}
	if record, traffic, _ := renewAndReadEnable(t, svc, email); !record || !traffic {
		t.Fatalf("renewal must re-enable: record=%v traffic=%v", record, traffic)
	}
}

// Catches attaching a system-disabled client through create marking it as operator-disabled.
func TestReAddingSystemDisabledClientDoesNotMarkIt(t *testing.T) {
	const email = "known@example.com"
	for name, spelling := range map[string]string{"create": email, "bulk create, other case": "Known@example.com"} {
		t.Run(name, func(t *testing.T) {
			setupBulkDB(t)
			svc := &InboundService{}
			seedRenewingClient(t, svc, 30308, email, true)
			if _, _, err := svc.disableInvalidClients(database.GetDB(), newTrafficMutationBatch()); err != nil {
				t.Fatal(err)
			}
			other := mkInbound(t, 30309, model.VLESS, clientsSettings(t, nil))
			p := disabledRenewingPayload(email, other.Id)
			p.Client.Email = spelling
			var err error
			if name == "create" {
				_, err = svc.clientService.Create(svc, &p)
			} else {
				_, _, err = svc.clientService.BulkCreate(svc, []ClientCreatePayload{p})
			}
			if err != nil {
				t.Fatal(err)
			}
			if lookupClientRecord(t, email).DisabledByOperator {
				t.Fatal("re-adding a system-disabled client marked it operator-disabled")
			}
		})
	}
}
