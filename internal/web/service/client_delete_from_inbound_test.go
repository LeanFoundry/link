package service

import (
	"slices"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// Catches emptying one inbound deleting clients that other inbounds still serve.
func TestDeleteAllFromInbound_KeepsClientsSharedWithOtherInbounds(t *testing.T) {
	setupBulkDB(t)
	svc := &InboundService{}
	shared := model.Client{Email: "shared", ID: "11111111-1111-1111-1111-111111111111", SubID: "s1", Enable: true}
	solo := model.Client{Email: "solo", ID: "22222222-2222-2222-2222-222222222222", SubID: "s2", Enable: true}
	target := mkInbound(t, 30215, model.VLESS, clientsSettings(t, []model.Client{shared, solo}))
	other := mkInbound(t, 30216, model.VLESS, clientsSettings(t, []model.Client{shared}))
	for _, seed := range []struct {
		ib      *model.Inbound
		clients []model.Client
	}{{target, []model.Client{shared, solo}}, {other, []model.Client{shared}}} {
		if err := svc.clientService.SyncInbound(nil, seed.ib.Id, seed.clients); err != nil {
			t.Fatal(err)
		}
	}

	res, _, err := svc.clientService.DeleteAllFromInbound(svc, target.Id)
	if err != nil {
		t.Fatal(err)
	}

	if res.Deleted != 2 || len(res.Skipped) != 0 {
		t.Fatalf("result = %+v, want both clients removed from the inbound", res)
	}
	var records []string
	if err := database.GetDB().Model(&model.ClientRecord{}).Order("email").Pluck("email", &records).Error; err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(records, []string{"shared"}) {
		t.Fatalf("records = %v, want only shared", records)
	}
	for id, want := range map[int][]string{target.Id: {}, other.Id: {"shared"}} {
		got, err := svc.EmailsByInbound(id)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("inbound %d clients = %v, want %v", id, got, want)
		}
	}
}
