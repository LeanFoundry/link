package service

import (
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func streamInbound(port int, stream string) *model.Inbound {
	return &model.Inbound{
		Enable: true, Listen: "127.0.0.1", Port: port, Protocol: model.VLESS,
		Settings: `{"clients":[],"decryption":"none"}`, StreamSettings: stream,
	}
}

// xray-core refuses REALITY outside RAW, XHTTP and gRPC, and with it the whole config.
func TestAddInboundRefusesSecurityTheTransportCannotCarry(t *testing.T) {
	tests := []struct {
		stream string
		refuse bool
	}{
		{`{"network":"ws","security":"reality"}`, true},
		{`{"network":"httpupgrade","security":"reality"}`, true},
		{`{"network":"kcp","security":"reality"}`, true},
		{`{"method":"websocket","security":"reality"}`, true},
		{`{"network":"kcp","security":"tls","tlsSettings":{"certificates":[{"certificateFile":"/c","keyFile":"/k"}]}}`, false},
		{`{"network":"tcp","security":"reality"}`, false},
		{`{"network":"xhttp","security":"reality"}`, false},
		{`{"network":"grpc","security":"reality"}`, false},
		{`{"network":"ws","security":"tls","tlsSettings":{"certificates":[{"certificateFile":"/c","keyFile":"/k"}]}}`, false},
	}
	for i, tc := range tests {
		t.Run(tc.stream, func(t *testing.T) {
			setupBulkDB(t)
			_, _, err := (&InboundService{}).AddInbound(streamInbound(18500+i, tc.stream))
			if tc.refuse && (err == nil || !strings.Contains(err.Error(), "does not support")) {
				t.Fatalf("AddInbound err = %v, want a transport refusal", err)
			}
			if !tc.refuse && err != nil {
				t.Fatalf("AddInbound: %v", err)
			}
		})
	}
}

func TestUpdateInboundRefusesOnlyANewUnsupportedCombination(t *testing.T) {
	tests := []struct {
		name, stored, posted string
		refuse               bool
	}{
		{"switching to ws keeps reality", `{"network":"tcp","security":"reality"}`, `{"network":"ws","security":"reality"}`, true},
		{"stored broken row stays editable", `{"network":"ws","security":"reality"}`, `{"network":"ws","security":"reality"}`, false},
		{"stored broken row moved to another broken transport", `{"network":"ws","security":"reality"}`, `{"network":"kcp","security":"reality"}`, true},
	}
	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setupBulkDB(t)
			stored := streamInbound(18520+i, tc.stored)
			stored.Tag = "stored"
			if err := database.GetDB().Create(stored).Error; err != nil {
				t.Fatalf("seed: %v", err)
			}
			posted := streamInbound(18520+i, tc.posted)
			posted.Id, posted.Tag, posted.Remark = stored.Id, stored.Tag, "renamed"
			_, _, err := (&InboundService{}).UpdateInbound(posted)
			if tc.refuse && (err == nil || !strings.Contains(err.Error(), "does not support")) {
				t.Fatalf("UpdateInbound err = %v, want a transport refusal", err)
			}
			if !tc.refuse && err != nil {
				t.Fatalf("UpdateInbound: %v", err)
			}
		})
	}
}
