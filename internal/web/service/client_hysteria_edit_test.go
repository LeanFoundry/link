package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// Catches an unrelated edit cutting off a phone on Hysteria2: a removed user's open session
// carries nothing more, and the client does not notice that it must reconnect.
func TestEditingAHysteriaClientRemovesTheUserOnlyWhenTheKeyChanges(t *testing.T) {
	const otherID = "99999999-2222-4333-8444-555555555555"
	for _, tc := range []struct {
		name    string
		edit    func(*model.Client)
		removed int32
	}{
		{"traffic limit", func(c *model.Client) { c.TotalGB = 1 << 30 }, 0},
		{"new key", func(c *model.Client) { c.ID = otherID }, 1},
		{"switched off", func(c *model.Client) { c.Enable = false }, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupBulkDB(t)
			core := setupLocalRuntime(t)
			ib := mkInboundStream(t, 30701, model.Hysteria, `{"version":2,"clients": []}`, `{"network":"hysteria","security":"tls"}`)
			seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner, Enable: true})
			client := deviceTestRecord(t, deviceTestOwner)
			updated := *client.ToClient()
			tc.edit(&updated)
			core.removeUser.Store(0)

			if _, err := (&ClientService{}).UpdateByEmail(&InboundService{}, deviceTestOwner, updated); err != nil {
				t.Fatalf("update: %v", err)
			}
			if got := core.removeUser.Load(); got != tc.removed {
				t.Fatalf("removals = %d, want %d", got, tc.removed)
			}
		})
	}
}
