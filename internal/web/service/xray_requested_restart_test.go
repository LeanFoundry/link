package service

import "testing"

// Catches a requested restart being consumed without restarting because the built
// config equals the process snapshot, and one request restarting the core twice.
func TestRequestedRestartHappensOnceOnUnchangedConfig(t *testing.T) {
	svc, _ := startCountingCore(t)
	first := currentXrayProcess()
	if err := svc.RestartXray(false); err != nil {
		t.Fatal(err)
	}
	if currentXrayProcess() != first {
		t.Fatal("setup: the config must be unchanged")
	}

	svc.SetToNeedRestart()
	svc.ApplyPendingRestart()
	second := currentXrayProcess()
	if second == first {
		t.Fatal("the requested restart did not happen")
	}

	svc.SetToNeedRestart()
	if err := svc.RestartXray(false); err != nil {
		t.Fatal(err)
	}
	third := currentXrayProcess()
	if third == second {
		t.Fatal("a direct reconcile ignored the pending request")
	}
	svc.ApplyPendingRestart()
	if currentXrayProcess() != third {
		t.Fatal("one request restarted the core twice")
	}
}
