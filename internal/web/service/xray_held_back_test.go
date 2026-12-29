package service

import (
	"context"
	"strings"
	"testing"

	handlerService "github.com/xtls/xray-core/app/proxyman/command"
)

// acceptingHandler lets the stand-in core take a hot-added outbound.
type acceptingHandler struct {
	handlerService.UnimplementedHandlerServiceServer
}

func (acceptingHandler) AddOutbound(context.Context, *handlerService.AddOutboundRequest) (*handlerService.AddOutboundResponse, error) {
	return &handlerService.AddOutboundResponse{}, nil
}

// Catches the status page still reporting a refused config after the running core
// already serves the pending one, with no restart needed to get there.
func TestHeldBackReasonClearsWhenPendingConfigApplies(t *testing.T) {
	svc, _ := startCountingCore(t)
	first := currentXrayProcess()

	for _, change := range []struct {
		name  string
		apply func(t *testing.T)
	}{
		{"config unchanged", func(*testing.T) {}},
		{"hot applied", func(t *testing.T) {
			settings := &SettingService{}
			template, err := settings.GetXrayConfigTemplate()
			if err != nil {
				t.Fatal(err)
			}
			// Appended: a change of the first (default) outbound needs a restart.
			template = strings.Replace(template, `"tag": "blocked"
    }`, `"tag": "blocked"
    }, {"tag": "added", "protocol": "blackhole", "settings": {}}`, 1)
			if err := settings.saveSetting("xrayTemplateConfig", template); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		change.apply(t)
		xrayState.holdBack("config refused: port taken")
		if err := svc.RestartXray(false); err != nil {
			t.Fatal(err)
		}
		if currentXrayProcess() != first {
			t.Fatalf("%s: setup: the core must not restart", change.name)
		}
		if got := svc.GetHeldBackConfig(); got != "" {
			t.Fatalf("%s: still held back: %q", change.name, got)
		}
	}
}
