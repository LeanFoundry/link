package service

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

type capturingRuntime struct {
	fakeRuntime
	added []string
}

func (r *capturingRuntime) AddInbound(_ context.Context, ib *model.Inbound) error {
	var settings struct {
		Clients []model.Client `json:"clients"`
	}
	if err := json.Unmarshal([]byte(ib.Settings), &settings); err != nil {
		return err
	}
	for _, c := range settings.Clients {
		r.added = append(r.added, c.Email)
	}
	return nil
}

// Catches an added or imported inbound registering its disabled clients with the core.
func TestAddInboundPushesOnlyEnabledClients(t *testing.T) {
	setupBulkDB(t)
	rt := &capturingRuntime{}
	useTestRuntimeManager(t).SetLocalRuntimeOverride(rt)
	clients := []model.Client{
		{Email: "on@example.com", ID: "11111111-1111-1111-1111-111111111111", Enable: true},
		{Email: "off@example.com", ID: "22222222-2222-2222-2222-222222222222", Enable: false},
	}

	_, _, err := (&InboundService{}).AddInbound(&model.Inbound{
		Tag: "imported", Enable: true, Port: 30501, Protocol: model.VLESS,
		Settings: clientsSettings(t, clients), StreamSettings: `{"network":"tcp"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rt.added, []string{"on@example.com"}) {
		t.Fatalf("core received clients %v", rt.added)
	}
}
