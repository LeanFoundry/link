package service

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// resetXrayGlobals drops the process and stop flag a test leaves for the next one.
func resetXrayGlobals() {
	xrayState.replace(nil)
	isManuallyStopped.Store(false)
}

// A version switch must never leave the panel without a running core: the
// watchdog skips a core the switch stopped.
func TestUpdateXrayKeepsACoreRunning(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the fake core")
	}
	const oldCore = "#!/bin/sh\n[ \"$1\" = \"-version\" ] && exit 0\nexec sleep 60\n"
	const newCore = "#!/bin/sh\n# new\n[ \"$1\" = \"-version\" ] && exit 0\nexec sleep 60\n"

	for _, tc := range []struct {
		name       string
		archive    string // binary inside the release zip; empty fails the download
		wantErr    bool
		wantBinary string
	}{
		{name: "download fails", wantErr: true, wantBinary: oldCore},
		{name: "new binary cannot start", archive: "not an executable", wantErr: true, wantBinary: oldCore},
		{name: "switch succeeds", archive: newCore, wantBinary: newCore},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupConflictDB(t)
			t.Cleanup(resetXrayGlobals)
			binDir := t.TempDir()
			t.Setenv("XUI_BIN_FOLDER", binDir)
			t.Setenv("XUI_LOG_FOLDER", t.TempDir())
			if err := os.WriteFile(xray.GetBinaryPath(), []byte(oldCore), 0o755); err != nil {
				t.Fatal(err)
			}

			var zipped bytes.Buffer
			zw := zip.NewWriter(&zipped)
			entry, err := zw.Create("xray")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = entry.Write([]byte(tc.archive))
			if err := zw.Close(); err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(zipped.Bytes())

			realTransport := http.DefaultTransport
			http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				status, body := http.StatusOK, zipped.Bytes()
				switch {
				case r.URL.Host == "api.github.com":
					body = []byte(`[{"tag_name":"v99.0.0"}]`)
				case tc.archive == "":
					status = http.StatusBadGateway
				case strings.HasSuffix(r.URL.Path, ".dgst"):
					body = []byte("SHA2-256= " + hex.EncodeToString(sum[:]) + "\n")
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
			})
			t.Cleanup(func() { http.DefaultTransport = realTransport })

			s := &ServerService{}
			if err := s.RestartXrayService(); err != nil {
				t.Fatalf("start the old core: %v", err)
			}
			t.Cleanup(func() { _ = s.StopXrayService() })

			err = s.UpdateXray("v99.0.0")
			if (err != nil) != tc.wantErr {
				t.Fatalf("UpdateXray error = %v, want error %v", err, tc.wantErr)
			}
			if !s.xrayService.IsXrayRunning() {
				t.Fatal("no core is running after the version switch")
			}
			got, err := os.ReadFile(xray.GetBinaryPath())
			if err != nil || string(got) != tc.wantBinary {
				t.Fatalf("installed binary = %q (%v), want %q", got, err, tc.wantBinary)
			}
			leftovers, _ := filepath.Glob(filepath.Join(binDir, "*xray*"))
			hidden, _ := filepath.Glob(filepath.Join(binDir, ".xray*"))
			if len(leftovers) != 1 || len(hidden) != 0 {
				t.Fatalf("bin folder kept extra files: %v %v", leftovers, hidden)
			}
		})
	}
}
