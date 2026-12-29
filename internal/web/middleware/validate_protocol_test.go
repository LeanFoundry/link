package middleware

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// The inbound add/update handlers validate the body with this validator, so the
// oneof on Inbound.Protocol is what keeps unsupported protocols out.
func TestValidateInboundProtocol(t *testing.T) {
	if err := validate.StructPartial(model.Inbound{Protocol: model.VLESS}, "Protocol"); err != nil {
		t.Fatalf("validate rejected a vless inbound: %v", err)
	}
	if err := validate.StructPartial(model.Inbound{Protocol: "hysteria"}, "Protocol"); err != nil {
		t.Fatalf("validate rejected a hysteria inbound: %v", err)
	}
	if err := validate.StructPartial(model.Inbound{Protocol: "vmess"}, "Protocol"); err == nil {
		t.Fatal("validate accepted a vmess inbound; the oneof no longer guards it")
	}
}
