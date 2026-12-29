package service_test

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// Characterization of the share links the panel hands out for VLESS clients
// (admin QR/copy, /me, export-all). The expected strings were recorded from the
// subscription-server builder and must survive its removal unchanged.

func seedCharVless(t *testing.T, tag string, port int, stream string) (*model.Inbound, string) {
	t.Helper()
	db := database.GetDB()
	uuid := "11111111-2222-4333-8444-" + fmt.Sprintf("%012d", port)
	email := tag + "@e"
	subId := "sub-" + tag
	settings := fmt.Sprintf(`{"clients":[{"id":%q,"email":%q,"subId":%q,"enable":true}],"decryption":"none","encryption":"none"}`, uuid, email, subId)
	ib := &model.Inbound{
		UserId: 1, Tag: tag, Enable: true, Listen: "203.0.113.5", Port: port,
		Protocol: model.VLESS, Remark: tag, Settings: settings, StreamSettings: stream,
	}
	if err := db.Create(ib).Error; err != nil {
		t.Fatal(err)
	}
	client := &model.ClientRecord{Email: email, SubID: subId, UUID: uuid, Enable: true}
	if err := db.Create(client).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ClientInbound{ClientId: client.Id, InboundId: ib.Id}).Error; err != nil {
		t.Fatal(err)
	}
	return ib, email
}

func TestVlessLinkCharacterization(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dir)
	dbtest.InitDB(t, filepath.Join(dir, "x-ui.db"))

	cases := []struct {
		name, stream, want string
	}{
		{
			"ws-tls-externalProxy",
			`{"network":"ws","security":"tls","wsSettings":{"path":"/ws","host":"ws.example.com"},"tlsSettings":{"serverName":"base.sni","alpn":["h2"],"settings":{"fingerprint":"chrome"}},"externalProxy":[{"forceTls":"tls","dest":"cdn.example.com","port":8443,"remark":"R1","sni":"cdn.sni"}]}`,
			"vless://11111111-2222-4333-8444-000000004400@cdn.example.com:8443?alpn=h2&encryption=none&fp=chrome&host=ws.example.com&path=%2Fws&security=tls&sni=cdn.sni&type=ws#ws-tls-externalProxy-ws-tls-externalProxy%40e",
		},
		{
			"tcp-reality",
			`{"network":"tcp","security":"reality","tcpSettings":{"header":{"type":"none"}},"realitySettings":{"serverNames":["reality.example.com"],"shortIds":["ab12cd"],"settings":{"publicKey":"PBKvalue","fingerprint":"firefox","spiderX":"/"}}}`,
			"vless://11111111-2222-4333-8444-000000004401@203.0.113.5:4401?encryption=none&fp=firefox&pbk=PBKvalue&security=reality&sid=ab12cd&sni=reality.example.com&spx=%2F243daf46827f598&support-x25519mlkem768=true&type=tcp#tcp-reality-tcp-reality%40e",
		},
		{
			"grpc-none",
			`{"network":"grpc","security":"none","grpcSettings":{"serviceName":"svc","multiMode":true}}`,
			"vless://11111111-2222-4333-8444-000000004402@203.0.113.5:4402?authority=&encryption=none&mode=multi&security=none&serviceName=svc&type=grpc#grpc-none-grpc-none%40e",
		},
	}
	svc := &service.InboundService{}
	var all []string
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, email := seedCharVless(t, c.name, 4400+i, c.stream)
			got, err := svc.GetAllClientLinks("req.example.com", email)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0] != c.want {
				t.Fatalf("links = %q\nwant   %q", got, c.want)
			}
			bySub, err := svc.GetSubLinks("req.example.com", "sub-"+c.name)
			if err != nil {
				t.Fatal(err)
			}
			if len(bySub) != 1 || bySub[0] != c.want {
				t.Fatalf("by subId = %q\nwant   %q", bySub, c.want)
			}
			all = append(all, c.want)
		})
	}
	exported, err := svc.GetAllInboundLinks("req.example.com", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(exported) != len(all) {
		t.Fatalf("export-all = %q, want %d links", exported, len(all))
	}
	for i := range all {
		if exported[i] != all[i] {
			t.Fatalf("export-all[%d] = %q\nwant %q", i, exported[i], all[i])
		}
	}
}
