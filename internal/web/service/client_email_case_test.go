package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func seedAlice(t *testing.T) (*InboundService, *model.Inbound) {
	t.Helper()
	setupBulkDB(t)
	svc := &InboundService{}
	a := model.Client{Email: "Alice", ID: "11111111-1111-1111-1111-111111111111", SubID: "suba", Enable: true}
	ib := mkInbound(t, 30204, model.VLESS, clientsSettings(t, []model.Client{a}))
	if err := svc.clientService.SyncInbound(nil, ib.Id, []model.Client{a}); err != nil {
		t.Fatal(err)
	}
	return svc, ib
}

func emailsLike(t *testing.T, lower string) []string {
	t.Helper()
	var emails []string
	if err := database.GetDB().Model(&model.ClientRecord{}).Where("LOWER(email) = ?", lower).Pluck("email", &emails).Error; err != nil {
		t.Fatal(err)
	}
	return emails
}

// Catches one case-variant email failing every other client of the same inbound.
func TestBulkCreate_CaseVariantSkipsOnlyThatClient(t *testing.T) {
	svc, ib := seedAlice(t)
	var payloads []ClientCreatePayload
	for _, email := range []string{"bob", "alice", "carl"} {
		payloads = append(payloads, ClientCreatePayload{Client: model.Client{Email: email, Enable: true}, InboundIds: []int{ib.Id}})
	}

	res, _, err := svc.clientService.BulkCreate(svc, payloads)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 2 || len(res.Skipped) != 1 || res.Skipped[0].Email != "alice" {
		t.Fatalf("created=%d skipped=%+v, want 2 created and only alice skipped", res.Created, res.Skipped)
	}
}

// Catches a reused client (same subId) being duplicated under another spelling.
func TestBulkCreate_CaseVariantReusesExistingClient(t *testing.T) {
	svc, _ := seedAlice(t)
	other := mkInbound(t, 30205, model.VLESS, clientsSettings(t, nil))

	res, _, err := svc.clientService.BulkCreate(svc, []ClientCreatePayload{
		{Client: model.Client{Email: "alice", SubID: "suba", Enable: true}, InboundIds: []int{other.Id}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := emailsLike(t, "alice"); res.Created != 1 || len(got) != 1 || got[0] != "Alice" {
		t.Fatalf("created=%d skipped=%+v records=%v, want the existing Alice attached", res.Created, res.Skipped, got)
	}
}

// Catches an orphan import creating 'alice' beside 'Alice'.
func TestImportClients_OrphanCaseVariantIsSkipped(t *testing.T) {
	svc, _ := seedAlice(t)

	res, _, err := svc.clientService.ImportClients(svc, []ClientCreatePayload{{Client: model.Client{Email: "alice", Enable: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := emailsLike(t, "alice"); res.Created != 0 || len(got) != 1 {
		t.Fatalf("created=%d records=%v, want the case variant skipped", res.Created, got)
	}
}
