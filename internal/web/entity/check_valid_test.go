package entity

import (
	"strings"
	"testing"
)

func TestCheckValidTrustedProxyCIDRs(t *testing.T) {
	s := &AllSetting{WebPort: 2053}
	s.TrustedProxyCIDRs = "127.0.0.1/32, bogus"
	err := s.CheckValid()
	if err == nil || !strings.Contains(err.Error(), "trusted proxy CIDR is not valid: bogus") {
		t.Errorf("trustedProxyCIDRs error = %v, want it to name the trusted-proxy list and the bad entry", err)
	}
}
