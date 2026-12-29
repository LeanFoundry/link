package service

import (
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func salamanderStream(password string) string {
	return `{"network":"kcp","finalmask":{"udp":[{"type":"salamander","settings":{"password":"` + password + `"}}]}}`
}

func salamanderInbound(port int, stream string) *model.Inbound {
	return &model.Inbound{
		Enable: true, Listen: "127.0.0.1", Port: port, Protocol: model.VLESS,
		Settings:       `{"clients":[{"id":"ce8d33df-3a64-4f10-8f9b-91c3a8e0c099","email":"sal@example.test","enable":true}]}`,
		StreamSettings: stream,
	}
}

// xray-core loads a salamander mask whose password is under 4 bytes and refuses it only when the
// socket opens: on an inbound that stops every listener, so each save path must refuse it.
func TestSavePathsRefuseShortSalamanderPassword(t *testing.T) {
	const want = "salamander finalmask password must be at least 4 bytes"
	tests := []struct {
		name string
		save func(t *testing.T) error
	}{
		{"add inbound", func(t *testing.T) error {
			_, _, err := (&InboundService{}).AddInbound(salamanderInbound(18443, salamanderStream("")))
			return err
		}},
		{"update inbound", func(t *testing.T) error {
			in, _, err := (&InboundService{}).AddInbound(salamanderInbound(18444, salamanderStream("long-enough")))
			if err != nil {
				t.Fatalf("AddInbound: %v", err)
			}
			in.StreamSettings = salamanderStream("abc")
			_, _, err = (&InboundService{}).UpdateInbound(in)
			return err
		}},
		{"xray template inbound", func(t *testing.T) error {
			return (&XraySettingService{}).SaveXraySetting(`{"inbounds":[{"tag":"hy","port":18446,"protocol":"vless",
				"settings":{"clients":[],"decryption":"none"},"streamSettings":` + salamanderStream("") + `}],
				"outbounds":[{"protocol":"freedom","tag":"direct"}]}`)
		}},
		{"xray template outbound", func(t *testing.T) error {
			return (&XraySettingService{}).SaveXraySetting(`{"outbounds":[{"protocol":"freedom","tag":"direct"},
				{"protocol":"hysteria","tag":"hy-out","settings":{"version":2,"address":"hy.example.com","port":443},
				"streamSettings":{"network":"hysteria","security":"tls","hysteriaSettings":{"version":2,"auth":"a"},
					"finalmask":{"udp":[{"type":"salamander","settings":{"password":"abc"}}]}}}]}`)
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setupBulkDB(t)
			if err := tc.save(t); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("save err = %v, want one containing %q", err, want)
			}
		})
	}
}
