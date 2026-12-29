package service

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/xtls/xray-core/common"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const connectionWSStream = `{"network":"ws","security":"none","wsSettings":{"path":"/vless?ed=2048","host":"vpn.example.com"}}`

func wsConnectionInput(slug string, inboundId int) ConnectionInput {
	return ConnectionInput{
		Name: slug, Enabled: true, Slug: slug, Type: model.ConnectionWSCDN,
		InboundId: inboundId, Address: "vpn.example.com", Port: 443,
	}
}

func hysteriaConnectionInput(port int) ConnectionInput {
	return ConnectionInput{
		Name: "Direct UDP", Enabled: true, Slug: "udp", Type: model.ConnectionHysteria2,
		Address: "udp.example.com", Port: port, CertMode: CertModeSelfSigned,
	}
}

func addConnection(t *testing.T, in ConnectionInput) ConnectionView {
	t.Helper()
	view, _, err := (&ConnectionService{}).Add(&InboundService{}, 1, in)
	if err != nil {
		t.Fatalf("add %s: %v", in.Slug, err)
	}
	return view
}

func mustInbound(t *testing.T, id int) model.Inbound {
	t.Helper()
	ib, err := (&InboundService{}).GetInbound(id)
	if err != nil {
		t.Fatalf("inbound %d: %v", id, err)
	}
	return *ib
}

type hysteriaStored struct {
	Network  string `json:"network"`
	Security string `json:"security"`
	TLS      struct {
		ALPN         []string `json:"alpn"`
		Certificates []struct {
			Certificate     []string `json:"certificate"`
			Key             []string `json:"key"`
			CertificateFile string   `json:"certificateFile"`
			KeyFile         string   `json:"keyFile"`
		} `json:"certificates"`
	} `json:"tlsSettings"`
	Hysteria struct {
		Version int `json:"version"`
	} `json:"hysteriaSettings"`
}

func storedHysteria(t *testing.T, ib model.Inbound) hysteriaStored {
	t.Helper()
	var stream hysteriaStored
	if err := json.Unmarshal([]byte(ib.StreamSettings), &stream); err != nil || len(stream.TLS.Certificates) != 1 {
		t.Fatalf("stream settings %s: %v", ib.StreamSettings, err)
	}
	return stream
}

func seedTwoOwnersDevices(t *testing.T) (ws *model.Inbound, emails []string) {
	t.Helper()
	ws = mkInboundStream(t, 30601, model.VLESS, `{"clients": []}`, connectionWSStream)
	emails = []string{"alice@example.com", "bob@example.com"}
	for _, email := range emails {
		seedDevice(t, email, ws.Id, model.Client{Email: email})
	}
	return ws, emails
}

func TestHysteriaConnectionCarriesEveryDevice(t *testing.T) {
	setupBulkDB(t)
	runtime := setupLocalRuntime(t)
	_, emails := seedTwoOwnersDevices(t)
	before := map[string]model.ClientRecord{}
	for _, email := range emails {
		before[email] = deviceTestRecord(t, email)
	}
	runtime.addUser.Store(0)

	view, needRestart, err := (&ConnectionService{}).Add(&InboundService{}, 1, hysteriaConnectionInput(8443))
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if needRestart || runtime.addInbound.Load() != 1 || runtime.addUser.Load() != 2 {
		t.Fatalf("needRestart=%v addInbound=%d addUser=%d", needRestart, runtime.addInbound.Load(), runtime.addUser.Load())
	}

	ib := mustInbound(t, view.InboundId)
	if ib.Protocol != model.Hysteria || ib.Port != 8443 || view.ListenPort != 8443 || !ib.Enable || ib.UserId != 1 {
		t.Fatalf("inbound = %+v, listenPort %d", ib, view.ListenPort)
	}
	stream := storedHysteria(t, ib)
	if stream.Network != "hysteria" || stream.Security != "tls" || !slices.Equal(stream.TLS.ALPN, []string{"h3"}) || stream.Hysteria.Version != 2 {
		t.Fatalf("stream = %+v", stream)
	}
	// Domain and protocol routing rules see only what sniffing finds.
	var sniffing struct {
		Enabled      bool     `json:"enabled"`
		DestOverride []string `json:"destOverride"`
		RouteOnly    bool     `json:"routeOnly"`
	}
	if err := json.Unmarshal([]byte(ib.Sniffing), &sniffing); err != nil || !sniffing.Enabled || !sniffing.RouteOnly ||
		!slices.Equal(sniffing.DestOverride, []string{"http", "tls", "quic"}) {
		t.Fatalf("sniffing = %s, %v", ib.Sniffing, err)
	}
	clients, err := (&InboundService{}).GetClients(&ib)
	if err != nil || len(clients) != 2 {
		t.Fatalf("clients = %+v, %v", clients, err)
	}
	for _, client := range clients {
		record := before[client.Email]
		if record.UUID == "" || client.ID != record.UUID || deviceTestRecord(t, client.Email).UUID != record.UUID {
			t.Fatalf("%s: uuid %q, was %q", client.Email, client.ID, record.UUID)
		}
	}
}

// sing-box pins the SHA-256 of the certificate's SubjectPublicKeyInfo.
func TestHysteriaPinMatchesGeneratedKey(t *testing.T) {
	setupBulkDB(t)
	view := addConnection(t, hysteriaConnectionInput(8443))

	cert := storedHysteria(t, mustInbound(t, view.InboundId)).TLS.Certificates[0]
	pair, err := tls.X509KeyPair([]byte(strings.Join(cert.Certificate, "\n")), []byte(strings.Join(cert.Key, "\n")))
	if err != nil {
		t.Fatalf("stored pair does not load: %v", err)
	}
	leaf := pair.Leaf
	sum := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
	if want := base64.StdEncoding.EncodeToString(sum[:]); view.PublicKeySha256 != want {
		t.Fatalf("pin = %q, want %q", view.PublicKeySha256, want)
	}
	key, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok || key.Curve != elliptic.P256() {
		t.Fatalf("key = %T, want ECDSA P-256", leaf.PublicKey)
	}
	if err := leaf.VerifyHostname("udp.example.com"); err != nil {
		t.Fatal(err)
	}
	if leaf.NotAfter.Before(time.Now().AddDate(5, 0, 0)) {
		t.Fatalf("expires %v", leaf.NotAfter)
	}
}

func TestHysteriaEditKeepsCertificateAndFollowsEnable(t *testing.T) {
	setupBulkDB(t)
	runtime := setupLocalRuntime(t)
	in := hysteriaConnectionInput(8443)
	view := addConnection(t, in)
	before := mustInbound(t, view.InboundId)
	cert := storedHysteria(t, before).TLS.Certificates[0]

	for _, step := range []struct {
		name   string
		change func()
		enable bool
		listen int
	}{
		{"rename", func() { in.Name = "Fast" }, true, 8443},
		{"address", func() { in.Address = "203.0.113.7" }, true, 8443},
		{"public port only", func() { in.Port = 9443 }, true, 8443},
		{"listen port", func() { in.ListenPort = 8500 }, true, 8500},
		{"disable", func() { in.Enabled = false; in.ListenPort = 0 }, false, 8500},
		{"enable", func() { in.Enabled = true }, true, 8500},
	} {
		step.change()
		got, needRestart, err := (&ConnectionService{}).Update(&InboundService{}, view.Id, in)
		if err != nil || needRestart {
			t.Fatalf("%s: needRestart=%v err=%v", step.name, needRestart, err)
		}
		ib := mustInbound(t, view.InboundId)
		now := storedHysteria(t, ib).TLS.Certificates[0]
		if got.PublicKeySha256 != view.PublicKeySha256 || !slices.Equal(now.Certificate, cert.Certificate) || !slices.Equal(now.Key, cert.Key) {
			t.Fatalf("%s replaced the certificate", step.name)
		}
		if ib.Enable != step.enable || got.Enabled != step.enable || ib.Port != step.listen || got.ListenPort != step.listen || got.Port != in.Port {
			t.Fatalf("%s: inbound enable=%v port=%d, view %+v", step.name, ib.Enable, ib.Port, got)
		}
	}
	if runtime.addInbound.Load() < 3 || runtime.delInbound.Load() < 3 {
		t.Fatalf("runtime add=%d del=%d", runtime.addInbound.Load(), runtime.delInbound.Load())
	}
}

func TestDisabledHysteriaConnectionNeedsNoRestart(t *testing.T) {
	setupBulkDB(t)
	mgr := useTestRuntimeManager(t)
	_, _ = seedTwoOwnersDevices(t)
	mgr.SetLocalRuntimeOverride(&missingHandlerRuntime{})
	in := hysteriaConnectionInput(8443)
	in.Enabled = false

	view, needRestart, err := (&ConnectionService{}).Add(&InboundService{}, 1, in)
	if err != nil || needRestart {
		t.Fatalf("needRestart=%v err=%v", needRestart, err)
	}
	if mustInbound(t, view.InboundId).Enable {
		t.Fatal("inbound must start disabled")
	}

	in.Enabled = true
	if _, needRestart, err := (&ConnectionService{}).Update(&InboundService{}, view.Id, in); err != nil || needRestart {
		t.Fatalf("enable: needRestart=%v err=%v", needRestart, err)
	}
}

// missingHandlerRuntime refuses users, as the core does for an inbound it does not hold.
type missingHandlerRuntime struct{ fakeRuntime }

func (*missingHandlerRuntime) AddUser(context.Context, *model.Inbound, map[string]any) error {
	return errors.New("handler not found")
}

// The core's own text for removing an inbound it does not hold (TestXrayAPI_E2E_Users).
func (*missingHandlerRuntime) DelInbound(context.Context, *model.Inbound) error {
	return errors.New("rpc error: code = Unknown desc = " + common.ErrNoClue.Error())
}

func TestConnectionInputRefused(t *testing.T) {
	setupBulkDB(t)
	ws := mkInboundStream(t, 30601, model.VLESS, `{"clients": []}`, connectionWSStream)
	tcp := mkInboundStream(t, 30602, model.VLESS, `{"clients": []}`, `{"network":"tcp"}`)
	off := mkInboundStream(t, 30603, model.VLESS, `{"clients": []}`, connectionWSStream)
	if err := database.GetDB().Model(off).Update("enable", false).Error; err != nil {
		t.Fatal(err)
	}
	addConnection(t, wsConnectionInput("cloudflare", ws.Id))

	for _, tc := range []struct {
		name   string
		change func(*ConnectionInput)
		want   error
	}{
		{"empty name", func(in *ConnectionInput) { in.Name = "  " }, ErrConnectionName},
		{"long name", func(in *ConnectionInput) { in.Name = strings.Repeat("é", 41) }, ErrConnectionName},
		{"slug with dot", func(in *ConnectionInput) { in.Slug = "singbox.json" }, ErrConnectionSlug},
		{"upper-case slug", func(in *ConnectionInput) { in.Slug = "Direct" }, ErrConnectionSlug},
		{"double hyphen", func(in *ConnectionInput) { in.Slug = "a--b" }, ErrConnectionSlug},
		{"long slug", func(in *ConnectionInput) { in.Slug = strings.Repeat("a", 41) }, ErrConnectionSlug},
		{"duplicate slug", func(in *ConnectionInput) { in.Slug = "cloudflare" }, ErrConnectionSlugTaken},
		{"unknown type", func(in *ConnectionInput) { in.Type = "grpc" }, ErrConnectionType},
		{"scheme", func(in *ConnectionInput) { in.Address = "https://vpn.example.com" }, ErrConnectionAddress},
		{"path", func(in *ConnectionInput) { in.Address = "vpn.example.com/vless" }, ErrConnectionAddress},
		{"host and port", func(in *ConnectionInput) { in.Address = "vpn.example.com:443" }, ErrConnectionAddress},
		{"bracketed IPv6", func(in *ConnectionInput) { in.Address = "[2001:db8::1]" }, ErrConnectionAddress},
		{"port 0", func(in *ConnectionInput) { in.Port = 0 }, ErrConnectionPort},
		{"port 65536", func(in *ConnectionInput) { in.Port = 65536 }, ErrConnectionPort},
		{"missing inbound", func(in *ConnectionInput) { in.InboundId = 999 }, ErrConnectionInbound},
		{"tcp inbound", func(in *ConnectionInput) { in.InboundId = tcp.Id }, ErrConnectionInbound},
		{"disabled inbound", func(in *ConnectionInput) { in.InboundId = off.Id }, ErrConnectionInbound},
		{"certificate mode", func(in *ConnectionInput) {
			in.Type, in.CertMode = model.ConnectionHysteria2, "acme"
		}, ErrConnectionCertMode},
		{"listen port", func(in *ConnectionInput) {
			in.Type, in.CertMode, in.ListenPort = model.ConnectionHysteria2, CertModeSelfSigned, -1
		}, ErrConnectionPort},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := wsConnectionInput("direct", ws.Id)
			tc.change(&in)
			if _, _, err := (&ConnectionService{}).Add(&InboundService{}, 1, in); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
	if n := countRows(t, &model.Connection{}); n != 1 {
		t.Fatalf("connections = %d, want 1", n)
	}
	if n := countRows(t, &model.Inbound{}); n != 3 {
		t.Fatalf("inbounds = %d, want 3", n)
	}

	direct := addConnection(t, wsConnectionInput("direct", ws.Id))
	change := wsConnectionInput("direct", ws.Id)
	change.Type = model.ConnectionWSDirect
	if _, _, err := (&ConnectionService{}).Update(&InboundService{}, direct.Id, change); !errors.Is(err, ErrConnectionTypeChange) {
		t.Fatalf("type change: %v", err)
	}
	change = wsConnectionInput("cloudflare", ws.Id)
	if _, _, err := (&ConnectionService{}).Update(&InboundService{}, direct.Id, change); !errors.Is(err, ErrConnectionSlugTaken) {
		t.Fatalf("taken slug: %v", err)
	}
}

func TestDeleteWSConnectionLeavesSharedInbound(t *testing.T) {
	setupBulkDB(t)
	runtime := setupLocalRuntime(t)
	ws, _ := seedTwoOwnersDevices(t)
	cdn := addConnection(t, wsConnectionInput("cloudflare", ws.Id))
	in := wsConnectionInput("direct", ws.Id)
	in.Type = model.ConnectionWSDirect
	direct := addConnection(t, in)
	before := mustInbound(t, ws.Id)

	cdnIn := wsConnectionInput("cloudflare", ws.Id)
	cdnIn.Enabled = false
	if _, _, err := (&ConnectionService{}).Update(&InboundService{}, cdn.Id, cdnIn); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, err := (&ConnectionService{}).Delete(&InboundService{}, direct.Id); err != nil {
		t.Fatalf("delete: %v", err)
	}

	after := mustInbound(t, ws.Id)
	if !after.Enable || after.Settings != before.Settings || after.StreamSettings != before.StreamSettings || runtime.delInbound.Load() != 0 {
		t.Fatalf("shared inbound changed: %+v", after)
	}
	views, err := (&ConnectionService{}).List()
	if err != nil || len(views) != 1 || views[0].Id != cdn.Id || views[0].Enabled || views[0].ListenPort != ws.Port {
		t.Fatalf("list = %+v, %v", views, err)
	}
}

func TestDeleteHysteriaConnectionKeepsClients(t *testing.T) {
	setupBulkDB(t)
	runtime := setupLocalRuntime(t)
	_, emails := seedTwoOwnersDevices(t)
	view := addConnection(t, hysteriaConnectionInput(8443))

	needRestart, err := (&ConnectionService{}).Delete(&InboundService{}, view.Id)
	if err != nil || needRestart {
		t.Fatalf("needRestart=%v err=%v", needRestart, err)
	}
	if runtime.delInbound.Load() != 1 {
		t.Fatalf("runtime delInbound = %d", runtime.delInbound.Load())
	}
	if n := countRows(t, &model.Inbound{}); n != 1 {
		t.Fatalf("inbounds = %d, want only the WebSocket one", n)
	}
	for name, table := range map[string]any{"clients": &model.ClientRecord{}, "devices": &model.Device{}, "traffic": &xray.ClientTraffic{}} {
		if n := countRows(t, table); n != int64(len(emails)) {
			t.Fatalf("%s = %d, want %d", name, n, len(emails))
		}
	}
	if n := countRows(t, &model.Connection{}); n != 0 {
		t.Fatalf("connections = %d", n)
	}
}

func TestHysteriaConnectionFailureLeavesNothing(t *testing.T) {
	for name, trigger := range map[string]string{
		"attaching clients": "BEFORE INSERT ON client_inbounds",
		"saving connection": "BEFORE INSERT ON connections",
	} {
		t.Run(name, func(t *testing.T) {
			setupBulkDB(t)
			runtime := setupLocalRuntime(t)
			ws, _ := seedTwoOwnersDevices(t)
			links := countRows(t, &model.ClientInbound{})
			abortOn(t, trigger)

			_, _, err := (&ConnectionService{}).Add(&InboundService{}, 1, hysteriaConnectionInput(8443))
			if err == nil || !strings.Contains(err.Error(), "injected failure") {
				t.Fatalf("err = %v", err)
			}
			if runtime.addInbound.Load() != 1 || runtime.delInbound.Load() != 1 {
				t.Fatalf("runtime add=%d del=%d", runtime.addInbound.Load(), runtime.delInbound.Load())
			}
			if n := countRows(t, &model.Connection{}); n != 0 {
				t.Fatalf("connections = %d", n)
			}
			if n := countRows(t, &model.Inbound{}); n != 1 {
				t.Fatalf("inbounds = %d", n)
			}
			if n := countRows(t, &model.ClientInbound{}); n != links || len(ownedDevices(t, "alice@example.com")) != 1 {
				t.Fatalf("client links = %d, want %d", n, links)
			}
			mustInbound(t, ws.Id)
		})
	}
}

func TestHysteriaUpdateFailureChangesNothing(t *testing.T) {
	setupBulkDB(t)
	addConnection(t, hysteriaConnectionInput(8443))
	in := hysteriaConnectionInput(8444)
	in.Name, in.Slug = "Second", "second"
	view := addConnection(t, in)
	before := mustInbound(t, view.InboundId)

	in.Name, in.ListenPort = "Renamed", 8443
	if _, _, err := (&ConnectionService{}).Update(&InboundService{}, view.Id, in); err == nil || !strings.Contains(err.Error(), "already used") {
		t.Fatalf("err = %v, want a port conflict", err)
	}
	stored, err := findConnection(view.Id)
	if err != nil || stored != view.Connection {
		t.Fatalf("connection = %+v, %v; want %+v", stored, err, view.Connection)
	}
	if after := mustInbound(t, view.InboundId); after.Port != 8444 || after.Remark != before.Remark {
		t.Fatalf("inbound port=%d remark=%q", after.Port, after.Remark)
	}
}

func writeCertificate(t *testing.T, name string, notAfter time.Time) (certFile, keyFile string) {
	t.Helper()
	certPEM, keyPEM, err := selfSignedCertificate(name, notAfter)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certFile, keyFile = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	for file, data := range map[string][]byte{certFile: certPEM, keyFile: keyPEM} {
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return certFile, keyFile
}

func TestHysteriaCertificateFiles(t *testing.T) {
	setupBulkDB(t)
	certFile, keyFile := writeCertificate(t, "udp.example.com", time.Now().AddDate(1, 0, 0))
	_, otherKey := writeCertificate(t, "udp.example.com", time.Now().AddDate(1, 0, 0))

	in := hysteriaConnectionInput(8443)
	in.CertMode, in.CertFile, in.KeyFile = CertModeFiles, certFile, otherKey
	if _, _, err := (&ConnectionService{}).Add(&InboundService{}, 1, in); !errors.Is(err, ErrConnectionCertificate) {
		t.Fatalf("mismatched pair: %v", err)
	}
	if n := countRows(t, &model.Inbound{}); n != 0 {
		t.Fatalf("inbounds = %d", n)
	}

	in.KeyFile = keyFile
	view := addConnection(t, in)
	cert := storedHysteria(t, mustInbound(t, view.InboundId)).TLS.Certificates[0]
	if cert.CertificateFile != certFile || cert.KeyFile != keyFile || cert.Key != nil || view.PublicKeySha256 != "" {
		t.Fatalf("certificate = %+v, pin %q", cert, view.PublicKeySha256)
	}

	in.CertMode = CertModeSelfSigned
	got, _, err := (&ConnectionService{}).Update(&InboundService{}, view.Id, in)
	if err != nil {
		t.Fatalf("switch to self-signed: %v", err)
	}
	cert = storedHysteria(t, mustInbound(t, view.InboundId)).TLS.Certificates[0]
	if got.PublicKeySha256 == "" || cert.CertificateFile != "" || len(cert.Key) == 0 || got.CertFile != "" || got.KeyFile != "" {
		t.Fatalf("certificate = %+v, view %+v", cert, got)
	}
}

func TestReorderConnections(t *testing.T) {
	setupBulkDB(t)
	ws := mkInboundStream(t, 30601, model.VLESS, `{"clients": []}`, connectionWSStream)
	var ids []int
	for _, slug := range []string{"one", "two", "three"} {
		ids = append(ids, addConnection(t, wsConnectionInput(slug, ws.Id)).Id)
	}
	order := func() (got []int) {
		views, err := (&ConnectionService{}).List()
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range views {
			got = append(got, v.Id)
		}
		return got
	}
	if !slices.Equal(order(), ids) {
		t.Fatalf("order = %v, want %v", order(), ids)
	}
	for name, bad := range map[string][]int{
		"incomplete": {ids[0], ids[1]},
		"duplicate":  {ids[0], ids[1], ids[1]},
		"unknown":    {ids[0], ids[1], 999},
	} {
		if err := (&ConnectionService{}).Reorder(bad); !errors.Is(err, ErrConnectionOrder) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	want := []int{ids[2], ids[0], ids[1]}
	if err := (&ConnectionService{}).Reorder(want); err != nil {
		t.Fatal(err)
	}
	last := addConnection(t, wsConnectionInput("four", ws.Id))
	if want = append(want, last.Id); !slices.Equal(order(), want) {
		t.Fatalf("order = %v, want %v", order(), want)
	}
}

func TestGenericInboundPathsKeepConnections(t *testing.T) {
	setupBulkDB(t)
	svc := &InboundService{}
	ws, emails := seedTwoOwnersDevices(t)
	addConnection(t, wsConnectionInput("cloudflare", ws.Id))
	udp := addConnection(t, hysteriaConnectionInput(8443))

	for _, id := range []int{ws.Id, udp.InboundId} {
		if _, err := svc.DelInbound(id); !errors.Is(err, ErrInboundHasConnection) {
			t.Fatalf("DelInbound(%d): %v", id, err)
		}
	}
	result, _, err := svc.DelInbounds([]int{ws.Id, udp.InboundId})
	if err != nil || result.Deleted != 0 || len(result.Skipped) != 2 {
		t.Fatalf("DelInbounds = %+v, %v", result, err)
	}

	hysteria := mustInbound(t, udp.InboundId)
	hysteria.Port = 9999
	if _, _, err := svc.UpdateInbound(&hysteria); !errors.Is(err, ErrInboundHasConnection) {
		t.Fatalf("UpdateInbound hysteria: %v", err)
	}
	if _, err := svc.SetInboundEnable(udp.InboundId, false); !errors.Is(err, ErrInboundHasConnection) {
		t.Fatalf("SetInboundEnable hysteria: %v", err)
	}

	shared := mustInbound(t, ws.Id)
	shared.Remark = "renamed"
	if _, _, err := svc.UpdateInbound(&shared); err != nil {
		t.Fatalf("an edit that keeps WebSocket must work: %v", err)
	}
	shared = mustInbound(t, ws.Id)
	shared.StreamSettings = `{"network":"tcp","security":"none"}`
	if _, _, err := svc.UpdateInbound(&shared); !errors.Is(err, ErrInboundHasConnection) {
		t.Fatalf("UpdateInbound to tcp: %v", err)
	}

	// Deleting depleted clients removes emptied inbounds, but not one a connection uses.
	if err := database.GetDB().Model(&xray.ClientTraffic{}).Where("email IN ?", emails).
		Updates(map[string]any{"total": 1, "up": 2, "reset": 0}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DelDepletedClients(-1); err != nil {
		t.Fatalf("DelDepletedClients: %v", err)
	}
	for _, id := range []int{ws.Id, udp.InboundId} {
		ib := mustInbound(t, id)
		if clients, err := svc.GetClients(&ib); err != nil || len(clients) != 0 {
			t.Fatalf("inbound %d clients = %+v, %v", id, clients, err)
		}
	}
}

// wsEndpoint is a TLS server that upgrades only the given Host and path.
func wsEndpoint(t *testing.T) (*ConnectionService, string, int) {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/vless" || r.Host != "vpn.example.com" {
			http.Error(w, "secret body", http.StatusNotFound)
			return
		}
		if conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil); err == nil {
			conn.Close()
		}
	}))
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	host, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	p, _ := strconv.Atoi(port)
	return &ConnectionService{rootCAs: roots}, host, p
}

func testConnection(t *testing.T, svc *ConnectionService, id int) ConnectionTestResult {
	t.Helper()
	result, err := svc.Test(t.Context(), id)
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	return result
}

func TestWebSocketConnectionTest(t *testing.T) {
	setupBulkDB(t)
	svc, host, port := wsEndpoint(t)
	ws := mkInboundStream(t, 30601, model.VLESS, `{"clients": []}`, connectionWSStream)
	other := mkInboundStream(t, 30602, model.VLESS, `{"clients": []}`, strings.Replace(connectionWSStream, "/vless", "/other", 1))
	in := wsConnectionInput("cloudflare", ws.Id)
	in.Address, in.Port = host, port
	view := addConnection(t, in)

	if got := testConnection(t, svc, view.Id); got != (ConnectionTestResult{Ok: true, Status: "ok"}) {
		t.Fatalf("upgrade = %+v", got)
	}
	if got := testConnection(t, &ConnectionService{}, view.Id); got != (ConnectionTestResult{Status: "TLS certificate rejected"}) {
		t.Fatalf("untrusted certificate = %+v", got)
	}
	in.InboundId = other.Id
	if _, _, err := svc.Update(&InboundService{}, view.Id, in); err != nil {
		t.Fatal(err)
	}
	if got := testConnection(t, svc, view.Id); got != (ConnectionTestResult{Status: "HTTP 404"}) {
		t.Fatalf("wrong path = %+v", got)
	}
}

func freeUDPPort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).Port
}

func TestHysteriaConnectionTest(t *testing.T) {
	setupBulkDB(t)
	core := &ConnectionService{corePID: os.Getpid}
	port := freeUDPPort(t)
	view := addConnection(t, hysteriaConnectionInput(port))
	check := func(name string, svc *ConnectionService, want ConnectionTestResult) {
		t.Helper()
		if got := testConnection(t, svc, view.Id); got != want {
			t.Fatalf("%s = %+v, want %+v", name, got, want)
		}
	}

	check("no core", &ConnectionService{corePID: func() int { return 0 }}, ConnectionTestResult{Status: "Xray is not running"})
	check("nothing listening", core, ConnectionTestResult{Status: "Xray does not have the UDP port open"})
	conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: port})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	check("listening", core, ConnectionTestResult{Ok: true, Status: "port open and certificate valid; reachability from outside not tested"})

	in := hysteriaConnectionInput(port)
	in.CertMode = CertModeFiles
	in.CertFile, in.KeyFile = writeCertificate(t, in.Address, time.Now().Add(-time.Hour))
	if _, _, err := (&ConnectionService{}).Update(&InboundService{}, view.Id, in); err != nil {
		t.Fatal(err)
	}
	check("expired", core, ConnectionTestResult{Status: "certificate has expired"})
	if err := os.Remove(in.KeyFile); err != nil {
		t.Fatal(err)
	}
	check("key gone", core, ConnectionTestResult{Status: "certificate does not load"})
	in.Enabled = false
	in.CertMode = CertModeSelfSigned
	if _, _, err := (&ConnectionService{}).Update(&InboundService{}, view.Id, in); err != nil {
		t.Fatal(err)
	}
	check("disabled", core, ConnectionTestResult{Status: "the inbound is disabled"})
}

// Catches existing devices getting a 404 for a WebSocket connection on another inbound.
func TestWebSocketConnectionCarriesEveryDevice(t *testing.T) {
	setupBulkDB(t)
	_, emails := seedTwoOwnersDevices(t)
	second := mkInboundStream(t, 30602, model.VLESS, `{"clients": []}`, connectionWSStream)
	third := mkInboundStream(t, 30603, model.VLESS, `{"clients": []}`, connectionWSStream)
	carriesAll := func(id int) {
		t.Helper()
		settings := inboundSettings(t, id)
		for _, email := range emails {
			if strings.Count(settings, `"`+email+`"`) != 1 {
				t.Errorf("inbound %d must carry %s once: %s", id, email, settings)
			}
		}
	}

	view := addConnection(t, wsConnectionInput("direct", second.Id))
	carriesAll(second.Id)
	if _, _, err := (&ConnectionService{}).Update(&InboundService{}, view.Id, wsConnectionInput("direct", third.Id)); err != nil {
		t.Fatalf("Update: %v", err)
	}
	carriesAll(third.Id)
}
