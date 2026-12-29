package service

import (
	"errors"
	"testing"
)

// The tunnel monitor must not start an Xray the administrator stopped.
func TestRecoverXrayLeavesAManualStopAlone(t *testing.T) {
	t.Cleanup(func() { isManuallyStopped.Store(false) })
	s := &XrayService{}
	if err := s.StopXray(); !errors.Is(err, ErrXrayNotRunning) {
		t.Fatal(err)
	}

	err := s.RecoverXray()

	if err != nil || !isManuallyStopped.Load() {
		t.Fatalf("recovery overrode the manual stop: err=%v, stopped=%v", err, isManuallyStopped.Load())
	}
}
