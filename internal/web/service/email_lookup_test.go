package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// SQLite's LOWER leaves "И" alone, so a lowercased lookup misses the stored row.
const cyrillicEmail = "Иван@example.com"

func TestBulkCreateReusesClientWithNonASCIICapital(t *testing.T) {
	setupBulkDB(t)
	svc, inboundSvc := &ClientService{}, &InboundService{}
	first := mkInbound(t, 30501, model.VLESS, `{"clients":[]}`)
	second := mkInbound(t, 30502, model.VLESS, `{"clients":[]}`)
	client := model.Client{Email: cyrillicEmail, SubID: "sub-ivan", ID: "55555555-5555-5555-5555-555555555555", Enable: true}
	for _, id := range []int{first.Id, second.Id} {
		res, _, err := svc.BulkCreate(inboundSvc, []ClientCreatePayload{{Client: client, InboundIds: []int{id}}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Created != 1 || len(res.Skipped) != 0 {
			t.Fatalf("bulk create on inbound %d = %+v, want the client created or attached", id, res)
		}
	}

	res, _, err := svc.ImportClients(inboundSvc, []ClientCreatePayload{{Client: model.Client{Email: cyrillicEmail, SubID: "sub-other", Enable: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 0 || len(res.Skipped) != 1 || res.Skipped[0].Reason != "email already in use: "+cyrillicEmail {
		t.Fatalf("orphan import of a taken email = %+v, want it skipped as in use", res)
	}
}

func TestSharedClientWithNonASCIICapitalIsFound(t *testing.T) {
	setupBulkDB(t)
	svc, inboundSvc := &ClientService{}, &InboundService{}
	first := mkInbound(t, 30503, model.VLESS, `{"clients":[]}`)
	second := mkInbound(t, 30504, model.VLESS, `{"clients":[]}`)
	if _, err := svc.Create(inboundSvc, &ClientCreatePayload{
		Client:     model.Client{Email: cyrillicEmail, SubID: "sub-ivan", ID: "55555555-5555-5555-5555-555555555555", Enable: true},
		InboundIds: []int{first.Id, second.Id},
	}); err != nil {
		t.Fatal(err)
	}
	shared, err := inboundSvc.emailsUsedByOtherInbounds(database.GetDB(), []string{cyrillicEmail}, first.Id)
	if err != nil {
		t.Fatal(err)
	}
	if !shared["иван@example.com"] {
		t.Fatalf("shared = %v, want the client on the second inbound found", shared)
	}
	if one, err := inboundSvc.emailUsedByOtherInbounds(database.GetDB(), cyrillicEmail, first.Id); err != nil || !one {
		t.Fatalf("emailUsedByOtherInbounds = %v, %v, want true", one, err)
	}
}

func TestClientCreatedDisabledWithNonASCIICapitalIsMarked(t *testing.T) {
	setupBulkDB(t)
	ib := mkInbound(t, 30505, model.VLESS, `{"clients":[]}`)
	if _, err := (&ClientService{}).Create(&InboundService{}, &ClientCreatePayload{
		Client:     model.Client{Email: cyrillicEmail, SubID: "sub-ivan", ID: "55555555-5555-5555-5555-555555555555"},
		InboundIds: []int{ib.Id},
	}); err != nil {
		t.Fatal(err)
	}
	if !lookupClientRecord(t, cyrillicEmail).DisabledByOperator {
		t.Fatal("a client created switched off must stay off at its next renewal")
	}
}
