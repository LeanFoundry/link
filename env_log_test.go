package main

import (
	"os"
	"testing"

	"github.com/op/go-logging"
)

func TestPanelLogLevelHonoursDebugFromDotEnv(t *testing.T) {
	for _, key := range []string{"XUI_DEBUG", "XUI_LOG_LEVEL"} {
		t.Setenv(key, "")
		_ = os.Unsetenv(key)
	}
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".env", []byte("XUI_DEBUG=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if got := panelLogLevel(); got != logging.DEBUG {
		t.Fatalf("panel log level = %v, want DEBUG from .env", got)
	}
}
