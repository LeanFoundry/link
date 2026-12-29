package xray

import "testing"

// Xray 26.12.22 fills its transport table from package core; without that import
// building any mKCP stream panics inside the panel instead of returning an error.
func TestValidateOutboundConfig_BuildsMKCPStream(t *testing.T) {
	raw := []byte(`{"tag":"kcp-out","protocol":"vless","settings":{"address":"10.0.0.1","port":443,"id":"c9f0c2d0-0000-4000-8000-000000000000","encryption":"none"},"streamSettings":{"network":"kcp","kcpSettings":{"mtu":1200}}}`)
	if err := ValidateOutboundConfig(raw); err != nil {
		t.Fatalf("a valid mKCP outbound was refused: %v", err)
	}
}
