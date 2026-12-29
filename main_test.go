package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// The firewall installer reads this line to tell the admin which VPN ports are
// still closed; a missing port there leaves that inbound unreachable.
func TestShowSettingListsPublicInboundPorts(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	for _, in := range []model.Inbound{
		{Tag: "b", Port: 8443, Enable: true},
		{Tag: "a", Port: 443, Enable: true},
		{Tag: "a2", Port: 443, Listen: "203.0.113.9", Enable: true},
		{Tag: "off", Port: 9000},
		{Tag: "local", Port: 10000, Listen: "127.0.0.1", Enable: true},
		{Tag: "socket", Port: 0, Listen: "@fallback", Enable: true},
	} {
		in.Protocol = model.VLESS
		if err := database.GetDB().Create(&in).Error; err != nil {
			t.Fatalf("create %s: %v", in.Tag, err)
		}
	}

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = writer
	showSetting(true)
	os.Stdout = stdout
	_ = writer.Close()
	out, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(out), "\ninboundPorts: 443,8443\n") {
		t.Fatalf("settings output lacks the public inbound ports:\n%s", out)
	}
}

// x-ui.sh trusts the exit code before it prints new credentials or a new port.
func TestSettingCommandExitsNonZeroWhenNothingCouldBeSaved(t *testing.T) {
	if args := os.Getenv("XUI_TEST_ARGS"); args != "" {
		os.Args = append([]string{"x-ui"}, strings.Fields(args)...)
		main()
		return
	}
	notADir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notADir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, dbFolder, args string }{
		{"port out of range", t.TempDir(), "setting -port 70000"},
		{"setter fails", t.TempDir(), "setting -username someone"},
		{"database unreachable", notADir, "setting -port 2053"},
		{"reset without database", notADir, "setting -reset"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestSettingCommandExitsNonZeroWhenNothingCouldBeSaved$")
			cmd.Env = append(os.Environ(), "XUI_TEST_ARGS="+tc.args, "XUI_DB_FOLDER="+tc.dbFolder, "XUI_LOG_FOLDER="+t.TempDir())
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Fatalf("x-ui %s: %v, want exit status 1\n%s", tc.args, err, out)
			}
		})
	}
}

// DockerEntrypoint.sh exempts the printed port from the IP-limit ban, so it must be the listening one.
func TestShowSettingPrintsThePortTheServerListensOn(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	for override, want := range map[string]string{"8080": "8080", "": "2053", "70000": "2053"} {
		t.Setenv("XUI_PORT", override)
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		stdout := os.Stdout
		os.Stdout = writer
		showSetting(true)
		os.Stdout = stdout
		_ = writer.Close()
		out, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), "\nport: "+want+"\n") {
			t.Fatalf("XUI_PORT=%q: want port %s in\n%s", override, want, out)
		}
	}
}
