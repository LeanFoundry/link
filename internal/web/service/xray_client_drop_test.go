package service

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const droppedEmail = "live@example.com"

// startStubCore starts the real XrayService against a shell stand-in for the core,
// then adds a client the way the panel does: live, so the core's snapshot lacks it.
func startStubCore(t *testing.T) (*XrayService, *InboundService, *model.Inbound) {
	t.Helper()
	return startStubCoreVersion(t, "26.10.21")
}

func startStubCoreVersion(t *testing.T, version string) (*XrayService, *InboundService, *model.Inbound) {
	t.Helper()
	setupBulkDB(t)
	setupLocalRuntime(t)
	t.Setenv("XUI_BIN_FOLDER", t.TempDir())
	t.Setenv("XUI_LOG_FOLDER", t.TempDir())
	stub := "#!/bin/sh\n[ \"$1\" = -version ] && { echo Xray " + version + " stub; exit 0; }\nexec sleep 60\n"
	if err := os.WriteFile(xray.GetBinaryPath(), []byte(stub), 0o700); err != nil {
		t.Fatal(err)
	}
	svc, inboundSvc := &XrayService{}, &InboundService{}
	ib := mkInbound(t, 30401, model.VLESS, clientsSettings(t, []model.Client{}))
	t.Cleanup(func() {
		_ = svc.StopXray()
		isManuallyStopped.Store(false)
		isNeedXrayRestart.Store(false)
		xrayState.replace(nil)
	})
	if err := svc.RestartXray(true); err != nil {
		t.Fatalf("start stub core: %v", err)
	}
	c := model.Client{Email: droppedEmail, ID: "33333333-3333-3333-3333-333333333333", SubID: "live", Enable: true}
	data := &model.Inbound{Id: ib.Id, Settings: clientsSettings(t, []model.Client{c})}
	if needRestart, err := inboundSvc.clientService.AddInboundClient(inboundSvc, data); err != nil || needRestart {
		t.Fatalf("add client live: needRestart=%v err=%v", needRestart, err)
	}
	return svc, inboundSvc, ib
}

func depleteDroppedClient(t *testing.T) {
	t.Helper()
	if err := database.GetDB().Model(&xray.ClientTraffic{}).Where("email = ?", droppedEmail).
		Updates(map[string]any{"total": 10, "up": 20}).Error; err != nil {
		t.Fatal(err)
	}
}

var clientDrops = []struct {
	name string
	drop func(t *testing.T, s *InboundService, ib *model.Inbound) (needRestart bool, err error)
}{
	{"single delete", func(_ *testing.T, s *InboundService, ib *model.Inbound) (bool, error) {
		return s.clientService.DelInboundClientByEmail(s, ib.Id, droppedEmail, false, true)
	}},
	{"bulk disable", func(_ *testing.T, s *InboundService, _ *model.Inbound) (bool, error) {
		_, needRestart, err := s.clientService.BulkSetEnable(s, []string{droppedEmail}, false)
		return needRestart, err
	}},
	{"bulk delete", func(_ *testing.T, s *InboundService, _ *model.Inbound) (bool, error) {
		_, needRestart, err := s.clientService.BulkDelete(s, []string{droppedEmail}, false)
		return needRestart, err
	}},
	{"bulk detach", func(_ *testing.T, s *InboundService, ib *model.Inbound) (bool, error) {
		_, needRestart, err := s.clientService.BulkDetach(s, []string{droppedEmail}, []int{ib.Id})
		return needRestart, err
	}},
	{"traffic auto-disable", func(t *testing.T, s *InboundService, _ *model.Inbound) (bool, error) {
		depleteDroppedClient(t)
		_, _, err := s.AddTraffic(nil, nil)
		// The traffic job restarts on clientsDisabled, not on needRestart.
		return true, err
	}},
}

// Catches a removed client keeping its sessions because the restart compares equal
// to a start snapshot that never contained it.
func TestRestartXrayAfterDroppingClientAddedLive(t *testing.T) {
	for _, tc := range clientDrops {
		for _, setting := range []bool{true, false} {
			t.Run(tc.name+map[bool]string{true: " setting on", false: " setting off"}[setting], func(t *testing.T) {
				svc, inboundSvc, ib := startStubCore(t)
				setRestartOnClientDisable(t, setting)
				before := currentXrayProcess()

				needRestart, err := tc.drop(t, inboundSvc, ib)
				if err != nil {
					t.Fatal(err)
				}
				if tc.name != "traffic auto-disable" && needRestart != setting {
					t.Fatalf("needRestart = %v, want %v", needRestart, setting)
				}
				if err := svc.RestartXray(false); err != nil {
					t.Fatal(err)
				}
				if restarted := currentXrayProcess() != before; restarted != setting {
					t.Fatalf("core restarted = %v, want %v", restarted, setting)
				}
			})
		}
	}
}

// Catches one removed device disconnecting everybody: this core ends the dropped
// client's sessions itself (TestXrayAPI_E2E_RemoveUserEndsOnlyItsSessions).
func TestDroppingClientKeepsCoreThatEndsSessionsRunning(t *testing.T) {
	for _, tc := range clientDrops {
		t.Run(tc.name, func(t *testing.T) {
			svc, inboundSvc, ib := startStubCoreVersion(t, "26.12.22")
			setRestartOnClientDisable(t, true)
			before := currentXrayProcess()

			needRestart, err := tc.drop(t, inboundSvc, ib)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name != "traffic auto-disable" && needRestart {
				t.Fatal("needRestart = true, want false")
			}
			if err := svc.RestartXray(false); err != nil {
				t.Fatal(err)
			}
			if currentXrayProcess() != before {
				t.Fatal("the core was restarted")
			}
		})
	}
}

func TestCoreEndsDroppedSessions(t *testing.T) {
	for version, want := range map[string]bool{
		"26.10.21": false, "26.12.22": true, "27.1.1": true, "Unknown": false,
	} {
		if got := coreEndsDroppedSessions(version); got != want {
			t.Errorf("coreEndsDroppedSessions(%q) = %v, want %v", version, got, want)
		}
	}
}

// Catches the drop found while RestartXray builds its own config being left pending.
func TestRestartXrayDropsClientDepletedDuringConfigBuild(t *testing.T) {
	svc, _, _ := startStubCore(t)
	before := currentXrayProcess()
	depleteDroppedClient(t)
	if err := svc.RestartXray(false); err != nil {
		t.Fatal(err)
	}
	if currentXrayProcess() == before {
		t.Fatal("the depleted client's sessions survive: the core was not restarted")
	}
}

// Catches the pending drop being lost when the restart fails, or reviving a stopped core.
func TestPendingClientDropSurvivesFailureAndManualStop(t *testing.T) {
	svc, inboundSvc, ib := startStubCore(t)
	before := currentXrayProcess()
	if _, err := inboundSvc.clientService.DelInboundClientByEmail(inboundSvc, ib.Id, droppedEmail, false, true); err != nil {
		t.Fatal(err)
	}

	clash := mkInbound(t, ib.Port, model.VLESS, clientsSettings(t, []model.Client{}))
	if err := svc.RestartXray(false); err == nil {
		t.Fatal("setup: a config with two inbounds on one port must be refused")
	}
	if err := database.GetDB().Delete(clash).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.RestartXray(false); err != nil {
		t.Fatal(err)
	}
	after := currentXrayProcess()
	if after == before {
		t.Fatal("the drop was forgotten after a failed restart")
	}

	if err := svc.StopXray(); err != nil {
		t.Fatal(err)
	}
	xrayClientDropPending.Store(true)
	t.Cleanup(func() { xrayClientDropPending.Store(false) })
	if err := svc.RestartXray(false); err != nil {
		t.Fatal(err)
	}
	if currentXrayProcess() != after || svc.IsXrayRunning() {
		t.Fatal("a manually stopped core must stay stopped")
	}
}

type refusingRemoveRuntime struct{ fakeRuntime }

func (*refusingRemoveRuntime) RemoveUser(context.Context, *model.Inbound, string) error {
	return errors.New("core unreachable")
}

// Catches a credential the core refused to remove staying live behind an equal snapshot.
func TestRestartXrayAfterRefusedRemoval(t *testing.T) {
	for _, tc := range clientDrops {
		t.Run(tc.name, func(t *testing.T) {
			svc, inboundSvc, ib := startStubCore(t)
			useTestRuntimeManager(t).SetLocalRuntimeOverride(&refusingRemoveRuntime{})
			setRestartOnClientDisable(t, false)
			before := currentXrayProcess()
			if _, err := tc.drop(t, inboundSvc, ib); err != nil {
				t.Fatal(err)
			}
			if err := svc.RestartXray(false); err != nil {
				t.Fatal(err)
			}
			if currentXrayProcess() == before {
				t.Fatal("the credential stays live: the core was not restarted")
			}
		})
	}
}
