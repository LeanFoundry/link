package xray

import (
	"testing"

	hysteriaaccount "github.com/xtls/xray-core/proxy/hysteria/account"

	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
)

// The panel hands AddUser either a VLESS-shaped client (id) or a generated one (auth).
func TestBuildUserAccountHysteria(t *testing.T) {
	cases := []struct {
		name string
		user map[string]any
		want string
	}{
		{"id wins, as in the generated config and the profiles", map[string]any{"auth": "secret", "id": "uuid"}, "uuid"},
		{"auth without id", map[string]any{"auth": "secret"}, "secret"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tm, err := buildUserAccount("hysteria", tc.user)
			if err != nil {
				t.Fatalf("buildUserAccount: %v", err)
			}
			if tm == nil {
				t.Fatal("no account built, so the live add would silently do nothing")
			}
			msg, err := tm.GetInstance()
			if err != nil {
				t.Fatalf("GetInstance: %v", err)
			}
			acc, ok := msg.(*hysteriaaccount.Account)
			if !ok {
				t.Fatalf("account type = %T, want hysteria", msg)
			}
			if acc.Auth != tc.want {
				t.Fatalf("auth = %q, want %q", acc.Auth, tc.want)
			}
		})
	}
}

// A user change that rebuilds the hysteria inbound drops every live session on it.
func TestInboundUserOpsHysteriaKeepsTheHandler(t *testing.T) {
	ib := func(clients string) *InboundConfig {
		return &InboundConfig{
			Port:     8443,
			Protocol: "hysteria",
			Tag:      "hy",
			Settings: json_util.RawMessage(`{"clients":[` + clients + `],"version":2}`),
		}
	}
	const a = `{"auth":"a","email":"a@x","level":0}`
	diff, ok := InboundUserOps(ib(a), ib(a+`,{"auth":"b","email":"b@x","level":0}`))
	if !ok {
		t.Fatal("a user-only change asked for an inbound rebuild")
	}
	if len(diff.RemovedUsers) != 0 || len(diff.AddedUsers) != 1 {
		t.Fatalf("ops = -%d +%d, want only one add", len(diff.RemovedUsers), len(diff.AddedUsers))
	}
	if got := diff.AddedUsers[0]; got.Protocol != "hysteria" || got.Email != "b@x" || got.User["auth"] != "b" {
		t.Fatalf("added user = %+v", got)
	}
}
