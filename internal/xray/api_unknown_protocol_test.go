package xray

import (
	"strings"
	"testing"
)

// A nil account with no error made a live add report success while doing nothing.
func TestBuildUserAccountUnknownProtocolFails(t *testing.T) {
	_, err := buildUserAccount("mtproto", map[string]any{"email": "x@example.test"})
	if err == nil || !strings.Contains(err.Error(), "mtproto") {
		t.Fatalf("error = %v, want one naming the protocol", err)
	}
}
