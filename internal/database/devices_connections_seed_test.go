package database

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

const (
	wsStream  = `{"network":"ws","security":"none","externalProxy":[{"forceTls":"tls","dest":"vpn.example.com","port":443,"remark":""}],"wsSettings":{"path":"/vless","host":"vpn.example.com"}}`
	tcpStream = `{"network":"tcp","security":"none","externalProxy":[{"forceTls":"tls","dest":"tcp.example.com","port":8443}]}`
)

// openSeedDB opens a fresh panel database, in its own schema on Postgres, and
// returns a restart that reopens it and so reruns the startup migrations.
func openSeedDB(t *testing.T) (restart func()) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x-ui.db")
	if dsn := strings.TrimSpace(os.Getenv("XUI_DB_DSN")); dsn != "" && os.Getenv("XUI_DB_TYPE") == "postgres" {
		admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		handle, err := admin.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = handle.Close() })
		schema := fmt.Sprintf("devices_seed_%d", time.Now().UnixNano())
		if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
				t.Error(err)
			}
		})
		scoped := dsn + " search_path=" + schema
		if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
			u, err := url.Parse(dsn)
			if err != nil {
				t.Fatal(err)
			}
			query := u.Query()
			query.Set("search_path", schema)
			u.RawQuery = query.Encode()
			scoped = u.String()
		}
		t.Setenv("XUI_DB_DSN", scoped)
	}
	restart = func() {
		t.Helper()
		if err := CloseDB(); err != nil {
			t.Fatal(err)
		}
		if err := InitDB(path); err != nil {
			t.Fatal(err)
		}
	}
	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = CloseDB() })
	return restart
}

// forgetDeviceUpgrade turns the database back into one from before devices existed.
func forgetDeviceUpgrade(t *testing.T) {
	t.Helper()
	if err := db.Migrator().DropTable(&model.Device{}, &model.Connection{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Where("seeder_name IN ?", []string{"DevicesBackfill", "DefaultConnectionSeed"}).
		Delete(&model.HistoryOfSeeders{}).Error; err != nil {
		t.Fatal(err)
	}
}

func mustCreate(t *testing.T, value any) {
	t.Helper()
	if err := db.Create(value).Error; err != nil {
		t.Fatal(err)
	}
}

func allRows[T any](t *testing.T) []T {
	t.Helper()
	var rows []T
	if err := db.Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

// Catches an upgrade that leaves existing people without a device or connection,
// rewrites their credentials, or adds rows again at the next start.
func TestUpgradeAddsDeviceAndConnectionWithoutTouchingTheClient(t *testing.T) {
	restart := openSeedDB(t)
	settings := `{"clients":[{"id":"11111111-2222-3333-4444-555555555555","email":"Ann@Example.com","subId":"annsub","enable":true}],"decryption":"none"}`
	inbound := &model.Inbound{Tag: "in-ws", Enable: true, Port: 10000, Protocol: model.VLESS, Settings: settings, StreamSettings: wsStream}
	mustCreate(t, inbound)
	client := &model.ClientRecord{Email: "Ann@Example.com", UUID: "11111111-2222-3333-4444-555555555555", SubID: "annsub", Enable: true}
	mustCreate(t, client)
	mustCreate(t, &model.ClientInbound{ClientId: client.Id, InboundId: inbound.Id})
	forgetDeviceUpgrade(t)
	before := allRows[model.ClientRecord](t)[0]

	restart()
	restart()

	devices := allRows[model.Device](t)
	if len(devices) != 1 {
		t.Fatalf("devices = %+v, want exactly one", devices)
	}
	if d := devices[0]; d.OwnerEmail != "ann@example.com" || d.Name != "First device" || d.ClientId != client.Id || d.CreatedAt == 0 {
		t.Errorf("device = %+v, want First device of ann@example.com on client %d", d, client.Id)
	}
	connections := allRows[model.Connection](t)
	if len(connections) != 1 {
		t.Fatalf("connections = %+v, want exactly one", connections)
	}
	got := connections[0]
	got.Id = 0
	want := model.Connection{Name: "Cloudflare", Slug: "cloudflare", Type: model.ConnectionWSCDN, Enabled: true, InboundId: inbound.Id, Address: "vpn.example.com", Port: 443}
	if got != want {
		t.Errorf("connection = %+v, want %+v", got, want)
	}
	if after := allRows[model.ClientRecord](t)[0]; after != before {
		t.Errorf("client row changed:\n before %+v\n after  %+v", before, after)
	}
	if after := allRows[model.Inbound](t)[0]; after.Settings != settings || after.StreamSettings != wsStream {
		t.Errorf("inbound JSON changed: settings=%s stream=%s", after.Settings, after.StreamSettings)
	}
}

// Catches one person's clients colliding on a device name, and clients that
// belong to nobody becoming somebody's device.
func TestUpgradeNamesDevicesPerOwner(t *testing.T) {
	restart := openSeedDB(t)
	for i, email := range []string{"Bob@x.com", "no-owner", "cat@x.com", "bob@x.com"} {
		mustCreate(t, &model.ClientRecord{Email: email, SubID: fmt.Sprint("sub", i)})
	}
	forgetDeviceUpgrade(t)

	restart()

	var got []string
	for _, d := range allRows[model.Device](t) {
		got = append(got, d.OwnerEmail+"/"+d.Name)
	}
	want := []string{"bob@x.com/First device", "cat@x.com/First device", "bob@x.com/Device 2"}
	if !slices.Equal(got, want) {
		t.Errorf("devices = %q, want %q", got, want)
	}
}

// Catches the seeded connection pointing at an inbound that new clients would not
// use, or at one that cannot serve a WebSocket CDN connection.
func TestUpgradeChoosesTheConnectionInbound(t *testing.T) {
	ws := func(remark string) model.Inbound {
		return model.Inbound{Remark: remark, Enable: true, Protocol: model.VLESS, StreamSettings: wsStream}
	}
	tcp := model.Inbound{Remark: "tcp", Enable: true, Protocol: model.VLESS, StreamSettings: tcpStream}
	off := ws("off")
	off.Enable = false
	remote := ws("remote")
	remote.NodeID = new(int)
	bare := ws("bare")
	bare.StreamSettings = `{"network":"ws"}`

	cases := []struct {
		name     string
		saved    string
		env      string
		inbounds []model.Inbound
		want     string
	}{
		{"first enabled websocket", "", "", []model.Inbound{off, remote, tcp, ws("a"), ws("b")}, "a"},
		{"saved default wins over env", `{"defaultInboundRemark":" B "}`, "c", []model.Inbound{ws("a"), ws("b"), ws("c")}, "b"},
		{"env default when nothing is saved", "", "b", []model.Inbound{ws("a"), ws("b")}, "b"},
		{"default that is not websocket", "", "tcp", []model.Inbound{tcp, ws("a")}, "a"},
		{"no websocket inbound", "", "", []model.Inbound{off, tcp}, ""},
		{"no public endpoint", "", "", []model.Inbound{bare}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XUI_OIDC_DEFAULT_INBOUND_REMARK", tc.env)
			restart := openSeedDB(t)
			ids := map[int]string{}
			for i, ib := range tc.inbounds {
				ib.Tag = fmt.Sprint("in-", i)
				mustCreate(t, &ib)
				ids[ib.Id] = ib.Remark
			}
			if tc.saved != "" {
				mustCreate(t, &model.Setting{Key: "oidcConfig", Value: tc.saved})
			}
			forgetDeviceUpgrade(t)

			restart()

			got := ""
			for _, c := range allRows[model.Connection](t) {
				got += ids[c.InboundId]
			}
			if got != tc.want {
				t.Errorf("connection inbound = %q, want %q", got, tc.want)
			}
		})
	}
}

// Catches a new installation running the upgrade seeders on its second start.
func TestFreshDatabaseNeverRunsTheDeviceUpgrade(t *testing.T) {
	restart := openSeedDB(t)
	mustCreate(t, &model.Inbound{Tag: "in-ws", Enable: true, Protocol: model.VLESS, StreamSettings: wsStream})
	mustCreate(t, &model.ClientRecord{Email: "new@x.com", SubID: "new"})

	restart()

	if devices, connections := allRows[model.Device](t), allRows[model.Connection](t); len(devices)+len(connections) != 0 {
		t.Errorf("fresh database gained devices %+v and connections %+v", devices, connections)
	}
}

// Catches a device row outliving its client.
func TestStartupPrunesDevicesWithoutAClient(t *testing.T) {
	restart := openSeedDB(t)
	client := &model.ClientRecord{Email: "live@x.com", SubID: "live"}
	mustCreate(t, client)
	mustCreate(t, &model.Device{OwnerEmail: "live@x.com", Name: "kept", ClientId: client.Id})
	mustCreate(t, &model.Device{OwnerEmail: "gone@x.com", Name: "orphan", ClientId: client.Id + 1})

	restart()

	devices := allRows[model.Device](t)
	if len(devices) != 1 || devices[0].Name != "kept" {
		t.Errorf("devices = %+v, want only the one with a client", devices)
	}
}
