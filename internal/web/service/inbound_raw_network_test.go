package service

import "testing"

// Catches an inbound posted as "raw" losing Vision flow and fallbacks.
func TestPostedRawNetworkKeepsVisionAndFallbacks(t *testing.T) {
	for _, posted := range []string{
		`{"network":"raw","security":"reality"}`,
		`{"method":"RAW","security":"reality"}`,
	} {
		stored := canonicalizeStreamNetworkKey(posted)
		if !inboundCanEnableTlsFlow("vless", stored, `{}`) || !streamSupportsFallbacks(stored) {
			t.Fatalf("%s stored as %s: flow and fallbacks must stay available", posted, stored)
		}
	}
}
