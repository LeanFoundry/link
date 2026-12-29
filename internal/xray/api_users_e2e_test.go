package xray

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xtls/xray-core/app/proxyman/command"
	"github.com/xtls/xray-core/common/protocol/tls/cert"
	hysteriaaccount "github.com/xtls/xray-core/proxy/hysteria/account"
)

// e2eCore is a real xray-core process plus a connected panel API client.
type e2eCore struct {
	api  *XrayAPI
	cmd  *exec.Cmd
	port int
}

// alive reports whether the core is still serving its API port. A gRPC call
// that hands the core an account type its inbound does not expect takes the
// whole process down, so every user probe checks this.
func (c *e2eCore) alive() bool {
	if c.cmd.ProcessState != nil {
		return false
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", c.port), time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// startE2ECore boots xray-core with the given inbounds plus the api inbound the
// panel talks through, and returns a connected client. Skips unless
// XRAY_E2E_BINARY points at an xray built from the version go.mod pins.
func startE2ECore(t *testing.T, inbounds []any) *e2eCore {
	t.Helper()
	bin := os.Getenv("XRAY_E2E_BINARY")
	if bin == "" {
		t.Skip("set XRAY_E2E_BINARY to an xray binary to run this test")
	}

	apiPort := freePort(t)
	all := []any{
		map[string]any{
			"listen":   "127.0.0.1",
			"port":     apiPort,
			"protocol": "tunnel",
			"settings": map[string]any{"rewriteAddress": "127.0.0.1"},
			"tag":      "api",
		},
	}
	all = append(all, inbounds...)

	cfg := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"api": map[string]any{
			"services": []string{"HandlerService", "StatsService", "RoutingService"},
			"tag":      "api",
		},
		"inbounds": all,
		"outbounds": []any{
			// Test targets are on loopback, which freedom blocks for VLESS users by default.
			map[string]any{"protocol": "freedom", "settings": map[string]any{
				"finalRules": []any{map[string]any{"action": "allow"}},
			}, "tag": "direct"},
			map[string]any{"protocol": "blackhole", "settings": map[string]any{}, "tag": "blocked"},
		},
		"routing": map[string]any{
			"domainStrategy": "AsIs",
			"rules": []any{
				map[string]any{"type": "field", "inboundTag": []string{"api"}, "outboundTag": "api"},
			},
		},
		"policy": map[string]any{
			"levels": map[string]any{
				"0": map[string]any{"statsUserUplink": true, "statsUserDownlink": true, "statsUserOnline": true},
			},
			"system": map[string]any{"statsInboundUplink": true, "statsInboundDownlink": true},
		},
		"stats": map[string]any{},
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(cfgPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "-c", cfgPath)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start xray: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	waitForPort(t, apiPort)

	api := &XrayAPI{}
	if err := api.Init(apiPort); err != nil {
		t.Fatalf("api init: %v", err)
	}
	t.Cleanup(api.Close)
	waitForXrayAPIReady(t, api, apiPort)
	return &e2eCore{api: api, cmd: cmd, port: apiPort}
}

// panelUser mirrors the map shape the panel's client-apply paths hand to
// AddUser: every field is always present, unused ones are empty.
func panelUser(email string, fields map[string]any) map[string]any {
	user := map[string]any{
		"email":        email,
		"id":           "",
		"auth":         "",
		"security":     "",
		"flow":         "",
		"password":     "",
		"cipher":       "",
		"publicKey":    "",
		"allowedIPs":   nil,
		"preSharedKey": "",
		"keepAlive":    "",
	}
	maps.Copy(user, fields)
	return user
}

// TestXrayAPI_E2E_Users runs the panel's add/remove user surface against a live
// core for every protocol it builds accounts for, pinning the error texts
// IsUserExistsErr, IsMissingHandlerErr and IsMissingUserErr match on.
func TestXrayAPI_E2E_Users(t *testing.T) {
	generated, _ := cert.MustGenerate(nil)
	certPEM, keyPEM := generated.ToPEM()
	c := startE2ECore(t, []any{
		map[string]any{
			"listen": "127.0.0.1", "port": freePort(t), "protocol": "hysteria", "tag": "hy-in",
			"settings": map[string]any{"version": 2, "clients": []any{}},
			"streamSettings": map[string]any{
				"network": "hysteria", "security": "tls",
				"tlsSettings": map[string]any{
					"alpn": []string{"h3"},
					"certificates": []any{map[string]any{
						"certificate": strings.Split(strings.TrimSpace(string(certPEM)), "\n"),
						"key":         strings.Split(strings.TrimSpace(string(keyPEM)), "\n"),
					}},
				},
				"hysteriaSettings": map[string]any{"version": 2},
			},
		},
		map[string]any{
			"listen": "127.0.0.1", "port": freePort(t), "protocol": "vless", "tag": "vless-in",
			"settings": map[string]any{"clients": []any{
				map[string]any{"id": "b831381d-6324-4d53-ad4f-8cda48b30812", "email": "seed-vless"},
			}, "decryption": "none"},
		},
	})

	tests := []struct {
		name     string
		protocol string
		tag      string
		user     map[string]any
	}{
		{
			name: "vless", protocol: "vless", tag: "vless-in",
			user: panelUser("e2e-vless", map[string]any{"id": "b831381d-6324-4d53-ad4f-8cda48b30822", "flow": "xtls-rprx-vision"}),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			email := tt.user["email"].(string)
			if err := c.api.AddUser(tt.protocol, tt.tag, tt.user); err != nil {
				t.Fatalf("AddUser: %v", err)
			}
			if !c.alive() {
				t.Fatal("core died on AddUser: the account type does not match the running inbound")
			}

			err := c.api.AddUser(tt.protocol, tt.tag, tt.user)
			if err == nil {
				t.Fatal("adding a user whose email is taken must fail")
			}
			if !IsUserExistsErr(err) {
				t.Fatalf("duplicate-email error not matched by IsUserExistsErr: %q", err)
			}

			if err := c.api.RemoveUser(tt.tag, email); err != nil {
				t.Fatalf("RemoveUser: %v", err)
			}
			err = c.api.RemoveUser(tt.tag, email)
			if err == nil {
				t.Fatal("the user is still registered after RemoveUser")
			}
			if !IsMissingHandlerErr(err) {
				t.Fatalf("missing-user error not matched by IsMissingHandlerErr: %q", err)
			}
			if !IsMissingUserErr(err) {
				t.Fatalf("missing-user error not matched by IsMissingUserErr: %q", err)
			}
		})
	}

	// The hysteria validator reports neither duplicates nor missing users, so ask the core what it holds.
	t.Run("hysteria", func(t *testing.T) {
		const email, uuid = "e2e-hy", "b831381d-6324-4d53-ad4f-8cda48b30833"
		held := func() []string {
			t.Helper()
			resp, err := (*c.api.HandlerServiceClient).GetInboundUsers(context.Background(),
				&command.GetInboundUserRequest{Tag: "hy-in"})
			if err != nil {
				t.Fatalf("GetInboundUsers: %v", err)
			}
			var auths []string
			for _, user := range resp.Users {
				account, err := user.Account.GetInstance()
				if err != nil {
					t.Fatalf("account: %v", err)
				}
				auths = append(auths, user.Email+"="+account.(*hysteriaaccount.Account).Auth)
			}
			return auths
		}
		if err := c.api.AddUser("hysteria", "hy-in", panelUser(email, map[string]any{"id": uuid})); err != nil {
			t.Fatalf("AddUser: %v", err)
		}
		if got := held(); !slices.Equal(got, []string{email + "=" + uuid}) {
			t.Fatalf("users after add = %v", got)
		}
		if err := c.api.RemoveUser("hy-in", email); err != nil {
			t.Fatalf("RemoveUser: %v", err)
		}
		if got := held(); len(got) != 0 {
			t.Fatalf("users after remove = %v", got)
		}
	})

	t.Run("remove an inbound the core does not hold", func(t *testing.T) {
		if err := c.api.DelInbound("no-such-tag"); !IsMissingHandlerErr(err) {
			t.Fatalf("DelInbound = %v, want a missing handler", err)
		}
	})

	t.Run("unknown inbound tag", func(t *testing.T) {
		err := c.api.AddUser("vless", "no-such-tag", panelUser("e2e-ghost", map[string]any{"id": "b831381d-6324-4d53-ad4f-8cda48b30899"}))
		if err == nil {
			t.Fatal("AddUser on an unknown tag must fail")
		}
		if !IsMissingHandlerErr(err) {
			t.Fatalf("unknown-tag error not matched by IsMissingHandlerErr: %q", err)
		}
		err = c.api.RemoveUser("no-such-tag", "e2e-ghost")
		if err == nil {
			t.Fatal("RemoveUser on an unknown tag must fail")
		}
		if IsMissingUserErr(err) {
			t.Fatalf("a missing handler must not read as a missing user: %q", err)
		}
	})
}

func TestXrayAPI_E2E_NewClientTrafficIsCounted(t *testing.T) {
	const payload = 64 * 1024

	backendLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	backend := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, payload))
	})}
	go func() { _ = backend.Serve(backendLn) }()
	t.Cleanup(func() { _ = backend.Close() })

	proxyPort := freePort(t)
	c := startE2ECore(t, []any{
		map[string]any{
			"listen": "127.0.0.1", "port": proxyPort, "protocol": "http", "tag": "http-in",
			"settings": map[string]any{
				"accounts": []any{map[string]any{"user": "e2e-fresh", "pass": "e2e-pass"}},
			},
		},
	})

	// Baseline poll: the client's counter does not exist yet.
	if _, _, err := c.api.GetTraffic(); err != nil {
		t.Fatalf("GetTraffic (baseline): %v", err)
	}

	proxyURL, err := url.Parse(fmt.Sprintf("http://e2e-fresh:e2e-pass@127.0.0.1:%d", proxyPort))
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	resp, err := client.Get(fmt.Sprintf("http://%s/", backendLn.Addr().String()))
	if err != nil {
		t.Fatalf("proxied request: %v", err)
	}
	n, err := io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("reading the proxied response: %v", err)
	}
	if n != payload {
		t.Fatalf("proxied %d bytes, want %d", n, payload)
	}
	time.Sleep(500 * time.Millisecond)

	_, clients, err := c.api.GetTraffic()
	if err != nil {
		t.Fatalf("GetTraffic: %v", err)
	}
	var got *ClientTraffic
	for _, ct := range clients {
		if ct.Email == "e2e-fresh" {
			got = ct
		}
	}
	if got == nil {
		t.Fatalf("the new client's traffic was dropped; reported clients: %+v", clients)
	}
	if got.Down < payload {
		t.Fatalf("downlink = %d, want at least the %d bytes that were proxied", got.Down, payload)
	}
}

// The panel skips its restart on removal because the core ends that user's sessions,
// and only those.
func TestXrayAPI_E2E_RemoveUserEndsOnlyItsSessions(t *testing.T) {
	echoLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = echoLn.Close() })
	go func() {
		for {
			conn, err := echoLn.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(conn, conn); conn.Close() }()
		}
	}()

	const removedID, keptID = "b831381d-6324-4d53-ad4f-8cda48b30841", "b831381d-6324-4d53-ad4f-8cda48b30842"
	port := freePort(t)
	c := startE2ECore(t, []any{map[string]any{
		"listen": "127.0.0.1", "port": port, "protocol": "vless", "tag": "vless-in",
		"settings": map[string]any{"clients": []any{
			map[string]any{"id": removedID, "email": "removed"}, map[string]any{"id": keptID, "email": "kept"},
		}, "decryption": "none"},
	}})
	removed := dialVless(t, port, removedID, echoLn.Addr().(*net.TCPAddr))
	kept := dialVless(t, port, keptID, echoLn.Addr().(*net.TCPAddr))
	if !echoes(removed) || !echoes(kept) {
		t.Fatal("a session does not carry data before the removal")
	}

	if err := c.api.RemoveUser("vless-in", "removed"); err != nil {
		t.Fatalf("RemoveUser: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	if echoes(removed) {
		t.Error("the removed user's open session still carries data")
	}
	if !echoes(kept) {
		t.Error("another user's session was closed too")
	}
}

// A user added live is added again by the next config change; Hysteria2 accepts that silently,
// and a session opened in between must still end when the user is removed.
func TestXrayAPI_E2E_RemovedHysteriaUserLosesSessionOpenedBeforeAReadd(t *testing.T) {
	echoLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = echoLn.Close() })
	go func() {
		for {
			conn, err := echoLn.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(conn, conn); conn.Close() }()
		}
	}()

	generated, hash := cert.MustGenerate(nil)
	certPEM, keyPEM := generated.ToPEM()
	port := freePort(t)
	server := startE2ECore(t, []any{map[string]any{
		"listen": "127.0.0.1", "port": port, "protocol": "hysteria", "tag": "hy-in",
		"settings": map[string]any{"version": 2, "clients": []any{}},
		"streamSettings": map[string]any{
			"network": "hysteria", "security": "tls",
			"tlsSettings": map[string]any{"alpn": []string{"h3"}, "certificates": []any{map[string]any{
				"certificate": strings.Split(strings.TrimSpace(string(certPEM)), "\n"),
				"key":         strings.Split(strings.TrimSpace(string(keyPEM)), "\n"),
			}}},
			"hysteriaSettings": map[string]any{"version": 2},
		},
	}})
	const id = "b831381d-6324-4d53-ad4f-8cda48b30843"
	user := panelUser("phone", map[string]any{"id": id})
	if err := server.api.AddUser("hysteria", "hy-in", user); err != nil {
		t.Fatalf("AddUser: %v", err)
	}

	entry := freePort(t)
	client := startE2ECore(t, []any{map[string]any{
		"listen": "127.0.0.1", "port": entry, "protocol": "tunnel", "tag": "entry",
		"settings": map[string]any{"rewriteAddress": "127.0.0.1", "rewritePort": echoLn.Addr().(*net.TCPAddr).Port},
	}})
	outbound, _ := json.Marshal(map[string]any{
		"protocol": "hysteria", "tag": "hy-out",
		"settings": map[string]any{"version": 2, "address": "127.0.0.1", "port": port},
		"streamSettings": map[string]any{
			"network": "hysteria", "security": "tls",
			"tlsSettings":      map[string]any{"serverName": "localhost", "alpn": []string{"h3"}, "pinnedPeerCertSha256": hex.EncodeToString(hash[:])},
			"hysteriaSettings": map[string]any{"version": 2, "auth": id},
		},
	})
	if err := client.api.AddOutbound(outbound); err != nil {
		t.Fatalf("AddOutbound: %v", err)
	}
	if err := client.api.ApplyRoutingConfig([]byte(`{"rules":[{"type":"field","inboundTag":["api"],"outboundTag":"api"},{"type":"field","inboundTag":["entry"],"outboundTag":"hy-out"}]}`)); err != nil {
		t.Fatalf("ApplyRoutingConfig: %v", err)
	}
	session := func() net.Conn {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", entry), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}
	if !echoes(session()) {
		t.Fatal("the Hysteria2 session does not carry data")
	}

	if err := server.api.AddUser("hysteria", "hy-in", user); err != nil {
		t.Fatalf("second AddUser: %v", err)
	}
	if !echoes(session()) {
		t.Fatal("adding the same user again cut off their open session")
	}
	if err := server.api.RemoveUser("hy-in", "phone"); err != nil {
		t.Fatalf("RemoveUser: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	for range 3 {
		if echoes(session()) {
			t.Fatal("the removed user still has a working connection")
		}
	}
}

// dialVless opens a VLESS TCP session to target and consumes the response header
// together with the first echoed byte.
func dialVless(t *testing.T, port int, id string, target *net.TCPAddr) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	rawID, err := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
	if err != nil {
		t.Fatal(err)
	}
	// Version, user, no addons, TCP command, port, IPv4 address, first payload byte.
	request := slices.Concat([]byte{0}, rawID, []byte{0, 1, byte(target.Port >> 8), byte(target.Port), 1}, target.IP.To4(), []byte{'x'})
	if _, err := conn.Write(request); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.ReadFull(conn, make([]byte, 3)); err != nil {
		t.Fatalf("vless session for %s: %v", id, err)
	}
	return conn
}

func echoes(conn net.Conn) bool {
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	if _, err := conn.Write([]byte("ping")); err != nil {
		return false
	}
	reply := make([]byte, 4)
	_, err := io.ReadFull(conn, reply)
	return err == nil && string(reply) == "ping"
}

// TestXrayAPI_E2E_TestRoutePortRange keeps TestRoute from wrapping an
// out-of-range port into the uint32 the core is asked about.
func TestXrayAPI_E2E_TestRoutePortRange(t *testing.T) {
	c := startE2ECore(t, nil)

	for _, port := range []int{-1, 65536, 70000} {
		if _, err := c.api.TestRoute(RouteTestRequest{Domain: "example.com", Port: port}); err == nil {
			t.Fatalf("TestRoute accepted the out-of-range port %d", port)
		}
	}
	if _, err := c.api.TestRoute(RouteTestRequest{Domain: "example.com", Port: 65535}); err != nil {
		t.Fatalf("TestRoute rejected the valid port 65535: %v", err)
	}
}
