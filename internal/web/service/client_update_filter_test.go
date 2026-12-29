package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// Catches a filtered update changing the shared client on some inbounds only,
// or reporting success when the filter selects none.
func TestUpdateWithInboundFilterKeepsSharedFieldsConsistent(t *testing.T) {
	setupBulkDB(t)
	setupLocalRuntime(t)
	svc, inboundSvc := &ClientService{}, &InboundService{}
	alice := model.Client{Email: "alice@example.com", ID: "66666666-6666-6666-6666-666666666666", SubID: "alice", Enable: true}
	var ids []int
	for _, port := range []int{31031, 31032} {
		ib := mkInbound(t, port, model.VLESS, clientsSettings(t, []model.Client{alice}))
		if err := svc.SyncInbound(nil, ib.Id, []model.Client{alice}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, ib.Id)
	}
	var rec model.ClientRecord
	if err := database.GetDB().Where("email = ?", alice.Email).First(&rec).Error; err != nil {
		t.Fatal(err)
	}

	for name, mutate := range map[string]func(*model.Client){
		"rename": func(c *model.Client) { c.Email = "alice2@example.com" },
		"new id": func(c *model.Client) { c.ID = "77777777-7777-7777-7777-777777777777" },
		"quota":  func(c *model.Client) { c.TotalGB = 5 },
	} {
		updated := *rec.ToClient()
		mutate(&updated)
		if _, err := svc.Update(inboundSvc, rec.Id, updated, ids[0]); err == nil {
			t.Fatalf("%s through one of two inbounds was accepted", name)
		}
	}
	if _, err := svc.Update(inboundSvc, rec.Id, *rec.ToClient(), ids[1]+100); err == nil {
		t.Fatal("a filter selecting no inbound of the client was accepted")
	}
	var after model.ClientRecord
	if err := database.GetDB().First(&after, rec.Id).Error; err != nil {
		t.Fatal(err)
	}
	if after.Email != alice.Email || after.UUID != alice.ID || after.TotalGB != 0 {
		t.Fatalf("a refused update changed the record: %+v", after)
	}

	if _, err := svc.Update(inboundSvc, rec.Id, *rec.ToClient(), ids[0]); err != nil {
		t.Fatalf("an update leaving the shared fields alone: %v", err)
	}
}
