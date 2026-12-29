package service

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const deviceTestOwner = "alice@example.com"

// seedDevice creates a client through the real create path and links a device to it.
func seedDevice(t *testing.T, owner string, inboundId int, client model.Client) model.Device {
	t.Helper()
	client.Enable = true
	if _, err := (&ClientService{}).CreateOne(&InboundService{}, inboundId, client); err != nil {
		t.Fatalf("create %s: %v", client.Email, err)
	}
	record := deviceTestRecord(t, client.Email)
	device := model.Device{OwnerEmail: owner, Name: "First device", ClientId: record.Id}
	if err := database.GetDB().Create(&device).Error; err != nil {
		t.Fatalf("create device: %v", err)
	}
	return device
}

func deviceTestRecord(t *testing.T, email string) model.ClientRecord {
	t.Helper()
	record, err := (&ClientService{}).GetRecordByEmail(nil, email)
	if err != nil {
		t.Fatalf("client %s: %v", email, err)
	}
	return *record
}

func countRows(t *testing.T, table any) int64 {
	t.Helper()
	var n int64
	if err := database.GetDB().Model(table).Count(&n).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func inboundSettings(t *testing.T, id int) string {
	t.Helper()
	ib, err := (&InboundService{}).GetInbound(id)
	if err != nil {
		t.Fatalf("inbound %d: %v", id, err)
	}
	return ib.Settings
}

func ownedDevices(t *testing.T, owner string) []OwnedDevice {
	t.Helper()
	owned, err := (&DeviceService{}).List(owner)
	if err != nil {
		t.Fatalf("list %s: %v", owner, err)
	}
	return owned
}

func abortOn(t *testing.T, trigger string) {
	t.Helper()
	if config.GetDBKind() == "postgres" {
		t.Skip("injects the failure with a SQLite trigger")
	}
	sql := "CREATE TRIGGER injected_failure " + trigger + " BEGIN SELECT RAISE(ABORT, 'injected failure'); END"
	if err := database.GetDB().Exec(sql).Error; err != nil {
		t.Fatalf("create trigger: %v", err)
	}
}

func TestDeviceAddCopiesFirstDeviceWithZeroUsage(t *testing.T) {
	setupBulkDB(t)
	ib := mkInbound(t, 30501, model.VLESS, `{"clients": []}`)
	expiry := time.Now().Add(30 * 24 * time.Hour).UnixMilli()
	seedDevice(t, deviceTestOwner, ib.Id, model.Client{
		Email: deviceTestOwner, TotalGB: 1 << 30, ExpiryTime: expiry, LimitIP: 2,
		ResetDay: 5, ResetMax: 3, TrafficReset: "monthly", TrafficResetDay: 7,
	})
	if err := database.GetDB().Model(&xray.ClientTraffic{}).Where("email = ?", deviceTestOwner).
		Updates(map[string]any{"up": 100, "down": 200}).Error; err != nil {
		t.Fatalf("seed usage: %v", err)
	}

	device, needRestart, err := (&DeviceService{}).Add(&InboundService{}, " Alice@Example.com ", "Phone", 2, []int{ib.Id})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if !needRestart {
		t.Fatal("no runtime to push to, so Add must pass Create's restart request on")
	}

	owned := ownedDevices(t, "ALICE@example.com")
	if len(owned) != 2 || owned[1].Device.Id != device.Id || owned[1].Device.Name != "Phone" || device.OwnerEmail != deviceTestOwner {
		t.Fatalf("devices = %+v", owned)
	}
	first, added := owned[0].Client, owned[1].Client
	if !regexp.MustCompile(`^alice@example\.com~[a-z0-9]{4}$`).MatchString(added.Email) {
		t.Fatalf("email = %q", added.Email)
	}
	u, err := url.Parse("/panel/api/clients/ips/" + added.Email)
	if err != nil || u.Path != "/panel/api/clients/ips/"+added.Email {
		t.Fatalf("an unencoded URL path loses part of %q: %v %v", added.Email, u, err)
	}
	if added.UUID == first.UUID || added.SubID == first.SubID || added.UUID == "" || added.SubID == "" {
		t.Fatalf("credentials must be the device's own: %q %q", added.UUID, added.SubID)
	}
	type limits struct {
		total, expiry                             int64
		ip, reset, resetDay, weekday, max, cycDay int
		cycle                                     string
	}
	of := func(c model.ClientRecord) limits {
		return limits{c.TotalGB, c.ExpiryTime, c.LimitIP, c.Reset, c.ResetDay, c.ResetWeekday, c.ResetMax, c.TrafficResetDay, c.TrafficReset}
	}
	if of(added) != of(first) || !added.Enable {
		t.Fatalf("limits = %+v enable=%v, want %+v", of(added), added.Enable, of(first))
	}
	var traffic xray.ClientTraffic
	if err := database.GetDB().Where("email = ?", added.Email).First(&traffic).Error; err != nil {
		t.Fatalf("traffic row: %v", err)
	}
	if traffic.Up != 0 || traffic.Down != 0 || traffic.Total != 1<<30 {
		t.Fatalf("traffic = %+v", traffic)
	}
	if !strings.Contains(inboundSettings(t, ib.Id), added.Email) {
		t.Fatal("the inbound does not carry the new client")
	}
}

// A keepTraffic delete leaves a traffic row behind; reusing its email would inherit the usage.
func TestDeviceAddSkipsTakenSuffix(t *testing.T) {
	setupBulkDB(t)
	ib := mkInbound(t, 30502, model.VLESS, `{"clients": []}`)
	seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner + "~aaaa"})
	if err := database.GetDB().Create(&xray.ClientTraffic{Email: deviceTestOwner + "~bbbb", Up: 9}).Error; err != nil {
		t.Fatalf("seed leftover traffic: %v", err)
	}
	suffixes := []string{"aaaa", "bbbb", "cccc"}
	generate := newDeviceSuffix
	t.Cleanup(func() { newDeviceSuffix = generate })
	newDeviceSuffix = func() string {
		next := suffixes[0]
		suffixes = suffixes[1:]
		return next
	}

	if _, _, err := (&DeviceService{}).Add(&InboundService{}, deviceTestOwner, "Phone", 5, []int{ib.Id}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	owned := ownedDevices(t, deviceTestOwner)
	if len(owned) != 2 || owned[1].Client.Email != deviceTestOwner+"~cccc" {
		t.Fatalf("devices = %+v", owned)
	}
}

func TestDeviceAddParallelRespectsLimit(t *testing.T) {
	setupBulkDB(t)
	ib := mkInbound(t, 30503, model.VLESS, `{"clients": []}`)
	seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner})

	errs := make([]error, 2)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, owner := range []string{deviceTestOwner, strings.ToUpper(deviceTestOwner)} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, _, errs[i] = (&DeviceService{}).Add(&InboundService{}, owner, "Phone", 2, []int{ib.Id})
		}()
	}
	close(start)
	wg.Wait()

	if (errs[0] == nil) == (errs[1] == nil) || !errors.Is(errors.Join(errs...), ErrDeviceLimit) {
		t.Fatalf("errors = %v, want one success and one ErrDeviceLimit", errs)
	}
	if devices, clients := countRows(t, &model.Device{}), countRows(t, &model.ClientRecord{}); devices != 2 || clients != 2 {
		t.Fatalf("devices = %d, clients = %d, want 2 and 2", devices, clients)
	}
}

func TestDeviceRenameChangesOnlyTheName(t *testing.T) {
	setupBulkDB(t)
	ib := mkInbound(t, 30504, model.VLESS, `{"clients": []}`)
	device := seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner})
	record := func() string {
		b, err := json.Marshal(deviceTestRecord(t, deviceTestOwner))
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return string(b) + inboundSettings(t, ib.Id)
	}
	before := record()

	longest := strings.Repeat("é", 40)
	for _, tc := range []struct {
		in, want string
		err      error
	}{
		{"  Laptop  ", "Laptop", nil},
		{longest, longest, nil},
		{"   ", longest, ErrDeviceName},
		{longest + "é", longest, ErrDeviceName},
		{"two\nlines", longest, ErrDeviceName},
	} {
		if err := (&DeviceService{}).Rename(strings.ToUpper(deviceTestOwner), device.Id, tc.in); !errors.Is(err, tc.err) {
			t.Fatalf("Rename(%q) = %v, want %v", tc.in, err, tc.err)
		}
		if got := ownedDevices(t, deviceTestOwner)[0].Device.Name; got != tc.want {
			t.Fatalf("after Rename(%q) name = %q, want %q", tc.in, got, tc.want)
		}
	}
	if _, _, err := (&DeviceService{}).Add(&InboundService{}, deviceTestOwner, " ", 5, []int{ib.Id}); !errors.Is(err, ErrDeviceName) {
		t.Fatalf("Add with a blank name = %v", err)
	}
	if after := record(); after != before {
		t.Fatalf("client changed:\n%s\nwant\n%s", after, before)
	}
}

func TestDeviceOfAnotherOwnerIsUnknown(t *testing.T) {
	setupBulkDB(t)
	ib := mkInbound(t, 30505, model.VLESS, `{"clients": []}`)
	device := seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner})

	for _, id := range []int{device.Id, device.Id + 1000} {
		if err := (&DeviceService{}).Rename("bob@example.com", id, "Mine"); !errors.Is(err, ErrDeviceNotFound) {
			t.Fatalf("Rename(%d) = %v", id, err)
		}
		if _, err := (&DeviceService{}).Remove(&InboundService{}, "bob@example.com", id); !errors.Is(err, ErrDeviceNotFound) {
			t.Fatalf("Remove(%d) = %v", id, err)
		}
	}
	if got := ownedDevices(t, "bob@example.com"); len(got) != 0 {
		t.Fatalf("bob sees %+v", got)
	}
	owned := ownedDevices(t, deviceTestOwner)
	if len(owned) != 1 || owned[0].Device.Name != "First device" {
		t.Fatalf("alice's devices = %+v", owned)
	}
}

// Deleting and re-adding would otherwise undo a block or reset a used-up quota.
func TestDeviceAddAndRemoveRefusedWhileAnyDeviceIsBlocked(t *testing.T) {
	const blockedEmail = deviceTestOwner + "~blkd"
	past := time.Now().Add(-time.Hour).UnixMilli()
	for _, tc := range []struct {
		name  string
		block func() error
		want  error
	}{
		{"disabled by operator", func() error {
			_, _, err := (&ClientService{}).SetClientEnableByEmail(&InboundService{}, blockedEmail, false)
			return err
		}, ErrDeviceDisabled},
		{"expired", func() error {
			return database.GetDB().Model(&xray.ClientTraffic{}).Where("email = ?", blockedEmail).
				Update("expiry_time", past).Error
		}, ErrDeviceExpired},
		{"over quota", func() error {
			return database.GetDB().Model(&xray.ClientTraffic{}).Where("email = ?", blockedEmail).
				Updates(map[string]any{"total": 10, "up": 4, "down": 6}).Error
		}, ErrDeviceOverQuota},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupBulkDB(t)
			ib := mkInbound(t, 30506, model.VLESS, `{"clients": []}`)
			healthy := seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner})
			blocked := seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: blockedEmail})
			if err := tc.block(); err != nil {
				t.Fatalf("block: %v", err)
			}

			if _, _, err := (&DeviceService{}).Add(&InboundService{}, deviceTestOwner, "Phone", 5, []int{ib.Id}); !errors.Is(err, tc.want) {
				t.Fatalf("Add = %v, want %v", err, tc.want)
			}
			for _, id := range []int{healthy.Id, blocked.Id} {
				if _, err := (&DeviceService{}).Remove(&InboundService{}, deviceTestOwner, id); !errors.Is(err, tc.want) {
					t.Fatalf("Remove(%d) = %v, want %v", id, err, tc.want)
				}
			}
			if err := (&DeviceService{}).Rename(deviceTestOwner, blocked.Id, "Old phone"); err != nil {
				t.Fatalf("Rename = %v", err)
			}
			if devices, clients := countRows(t, &model.Device{}), countRows(t, &model.ClientRecord{}); devices != 2 || clients != 2 {
				t.Fatalf("devices = %d, clients = %d, want 2 and 2", devices, clients)
			}
		})
	}
}

func TestDeviceRemoveLastDevice(t *testing.T) {
	setupBulkDB(t)
	ib := mkInbound(t, 30507, model.VLESS, `{"clients": []}`)
	device := seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner})

	needRestart, err := (&DeviceService{}).Remove(&InboundService{}, deviceTestOwner, device.Id)
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if !needRestart {
		t.Fatal("no runtime to push to, so Remove must pass Delete's restart request on")
	}
	for _, table := range []any{&model.Device{}, &model.ClientRecord{}, &xray.ClientTraffic{}} {
		if n := countRows(t, table); n != 0 {
			t.Fatalf("%T rows = %d", table, n)
		}
	}
	if s := inboundSettings(t, ib.Id); strings.Contains(s, deviceTestOwner) {
		t.Fatalf("inbound still carries the client: %s", s)
	}
}

// Catches a person shedding a limit: a re-added device starts at zero usage, and
// with no device left to copy it would have no limits at all.
func TestDeviceRemoveCannotShedLimits(t *testing.T) {
	future := time.Now().Add(24 * time.Hour).UnixMilli()
	for _, tc := range []struct {
		name   string
		limits model.Client
		last   bool
		want   error
	}{
		{"traffic limit", model.Client{TotalGB: 1 << 30}, false, ErrDeviceHasLimits},
		{"last with traffic limit", model.Client{TotalGB: 1 << 30}, true, ErrDeviceHasLimits},
		{"last with expiry", model.Client{ExpiryTime: future}, true, ErrDeviceHasLimits},
		{"last with IP limit", model.Client{LimitIP: 1}, true, ErrDeviceHasLimits},
		{"expiry and IP limit kept by another device", model.Client{ExpiryTime: future, LimitIP: 1}, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupBulkDB(t)
			ib := mkInbound(t, 30511, model.VLESS, `{"clients": []}`)
			client := tc.limits
			client.Email = deviceTestOwner
			want := 0
			if !tc.last {
				seedDevice(t, deviceTestOwner, ib.Id, client)
				client.Email = deviceTestOwner + "~scnd"
				want = 1
			}
			device := seedDevice(t, deviceTestOwner, ib.Id, client)
			if tc.want != nil {
				want++
			}

			if _, err := (&DeviceService{}).Remove(&InboundService{}, deviceTestOwner, device.Id); !errors.Is(err, tc.want) {
				t.Fatalf("Remove = %v, want %v", err, tc.want)
			}
			if got := len(ownedDevices(t, deviceTestOwner)); got != want {
				t.Fatalf("devices left = %d, want %d", got, want)
			}
		})
	}
}

// Catches the former owner keeping sight of, and the keys to, a client an admin gave
// to someone else by renaming it.
func TestRenamedClientMovesToItsNewOwner(t *testing.T) {
	const newOwner = "bob@example.com"
	for _, attached := range []bool{true, false} {
		t.Run(map[bool]string{true: "attached", false: "detached"}[attached], func(t *testing.T) {
			setupBulkDB(t)
			ib := mkInbound(t, 30512, model.VLESS, `{"clients": []}`)
			seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner})
			seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner + "~scnd"})
			record := deviceTestRecord(t, deviceTestOwner)
			if !attached {
				if _, err := (&ClientService{}).Detach(&InboundService{}, record.Id, []int{ib.Id}); err != nil {
					t.Fatalf("Detach: %v", err)
				}
			}
			updated := *record.ToClient()
			updated.Email = "Bob@example.com"
			if _, err := (&ClientService{}).UpdateByEmail(&InboundService{}, deviceTestOwner, updated); err != nil {
				t.Fatalf("rename: %v", err)
			}

			old, moved := ownedDevices(t, deviceTestOwner), ownedDevices(t, newOwner)
			if len(old) != 1 || old[0].Client.Email != deviceTestOwner+"~scnd" {
				t.Fatalf("former owner's devices = %+v", old)
			}
			if len(moved) != 1 || moved[0].Client.Id != record.Id {
				t.Fatalf("new owner's devices = %+v", moved)
			}
		})
	}
}

// A client id can be reused, so a row left behind would hand a stranger's client to the owner.
func TestClientDeletePathsRemoveDeviceRow(t *testing.T) {
	for name, del := range map[string]func(record model.ClientRecord) error{
		"Delete keeping traffic": func(record model.ClientRecord) error {
			_, err := (&ClientService{}).Delete(&InboundService{}, record.Id, true)
			return err
		},
		"BulkDelete": func(record model.ClientRecord) error {
			_, _, err := (&ClientService{}).BulkDelete(&InboundService{}, []string{record.Email}, false)
			return err
		},
		"DeleteOrphans": func(record model.ClientRecord) error {
			if _, err := (&ClientService{}).Detach(&InboundService{}, record.Id, []int{1}); err != nil {
				return err
			}
			_, err := (&ClientService{}).DeleteOrphans()
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			setupBulkDB(t)
			ib := mkInbound(t, 30508, model.VLESS, `{"clients": []}`)
			seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner})
			kept := seedDevice(t, "bob@example.com", ib.Id, model.Client{Email: "bob@example.com"})

			if err := del(deviceTestRecord(t, deviceTestOwner)); err != nil {
				t.Fatalf("delete: %v", err)
			}
			var ids []int
			if err := database.GetDB().Model(&model.Device{}).Pluck("id", &ids).Error; err != nil {
				t.Fatalf("pluck: %v", err)
			}
			if len(ids) != 1 || ids[0] != kept.Id {
				t.Fatalf("device rows = %v, want only %d", ids, kept.Id)
			}
		})
	}
}

func TestDeviceAddLeavesNothingHalfDone(t *testing.T) {
	for name, trigger := range map[string]string{
		"device row fails":  "BEFORE INSERT ON devices",
		"one inbound fails": "BEFORE INSERT ON client_inbounds WHEN NEW.inbound_id = 2",
	} {
		t.Run(name, func(t *testing.T) {
			setupBulkDB(t)
			first := mkInbound(t, 30509, model.VLESS, `{"clients": []}`)
			second := mkInbound(t, 30510, model.VLESS, `{"clients": []}`)
			abortOn(t, trigger)

			_, _, err := (&DeviceService{}).Add(&InboundService{}, deviceTestOwner, "Phone", 5, []int{first.Id, second.Id})
			if err == nil || !strings.Contains(err.Error(), "injected failure") {
				t.Fatalf("Add = %v, want the injected failure", err)
			}
			for _, table := range []any{&model.Device{}, &model.ClientRecord{}, &model.ClientInbound{}, &xray.ClientTraffic{}} {
				if n := countRows(t, table); n != 0 {
					t.Fatalf("%T rows = %d", table, n)
				}
			}
			for _, id := range []int{first.Id, second.Id} {
				if s := inboundSettings(t, id); strings.Contains(s, deviceTestOwner) {
					t.Fatalf("inbound %d still carries the client: %s", id, s)
				}
			}
		})
	}
}

func TestDeviceRemoveKeepsClientWhenRowStays(t *testing.T) {
	setupBulkDB(t)
	ib := mkInbound(t, 30511, model.VLESS, `{"clients": []}`)
	device := seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner})
	abortOn(t, "BEFORE DELETE ON devices")

	if _, err := (&DeviceService{}).Remove(&InboundService{}, deviceTestOwner, device.Id); err == nil {
		t.Fatal("Remove reported success although the device row could not be deleted")
	}
	if owned := ownedDevices(t, deviceTestOwner); len(owned) != 1 {
		t.Fatalf("devices = %+v, want the client and its row kept for a retry", owned)
	}
}

// Catches someone renewing a "days after first use" expiry: by removing the device whose time
// runs out, or by adding one that copies the unstarted time of another.
func TestStartedExpiryCannotBeRenewed(t *testing.T) {
	setupBulkDB(t)
	ib := mkInbound(t, 30513, model.VLESS, `{"clients": []}`)
	unstarted := -30 * 24 * time.Hour.Milliseconds()
	ends := time.Now().Add(time.Hour).UnixMilli()
	seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner, ExpiryTime: unstarted})
	started := seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner + "~scnd", ExpiryTime: ends})
	svc := &DeviceService{}

	if _, err := svc.Remove(&InboundService{}, deviceTestOwner, started.Id); !errors.Is(err, ErrDeviceHasLimits) {
		t.Fatalf("Remove = %v, want %v", err, ErrDeviceHasLimits)
	}
	if _, _, err := svc.Add(&InboundService{}, deviceTestOwner, "Phone", 5, []int{ib.Id}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if got := ownedDevices(t, deviceTestOwner)[2].Client.ExpiryTime; got != ends {
		t.Fatalf("new device's expiry = %d, want the started one's %d", got, ends)
	}
	// Another device now carries the running time, so nothing is renewed.
	if _, err := svc.Remove(&InboundService{}, deviceTestOwner, started.Id); err != nil {
		t.Fatalf("Remove with the time kept: %v", err)
	}
}

// Catches an expired client without a usage row still letting its owner add devices.
func TestExpiredDeviceWithoutUsageBlocksChanges(t *testing.T) {
	setupBulkDB(t)
	ib := mkInbound(t, 30514, model.VLESS, `{"clients": []}`)
	seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner, ExpiryTime: time.Now().Add(-time.Hour).UnixMilli()})
	if err := database.GetDB().Where("email = ?", deviceTestOwner).Delete(&xray.ClientTraffic{}).Error; err != nil {
		t.Fatal(err)
	}

	if err := AddRefusal(ownedDevices(t, deviceTestOwner), 5); !errors.Is(err, ErrDeviceExpired) {
		t.Fatalf("AddRefusal = %v, want %v", err, ErrDeviceExpired)
	}
}

// Catches a rename to a device-style email making that whole email the owner.
func TestRenameToADeviceEmailKeepsTheOwner(t *testing.T) {
	for newEmail, owner := range map[string]string{
		deviceTestOwner + "~abcd": deviceTestOwner,
		"bob@example.com~abcd":    "bob@example.com",
		"b~ob@example.com":        "b~ob@example.com",
	} {
		t.Run(newEmail, func(t *testing.T) {
			setupBulkDB(t)
			ib := mkInbound(t, 30515, model.VLESS, `{"clients": []}`)
			seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner})
			record := deviceTestRecord(t, deviceTestOwner)
			updated := *record.ToClient()
			updated.Email = newEmail
			if _, err := (&ClientService{}).UpdateByEmail(&InboundService{}, deviceTestOwner, updated); err != nil {
				t.Fatalf("rename: %v", err)
			}
			if got := ownedDevices(t, owner); len(got) != 1 || got[0].Client.Email != newEmail {
				t.Fatalf("devices of %s = %+v", owner, got)
			}
		})
	}
}

// Catches one person's change restarting the core for everyone while a connection is off: the
// core holds no disabled inbound, so there is nothing to tell it.
func TestDeviceChangesOnADisabledInboundNeedNoRestart(t *testing.T) {
	setupBulkDB(t)
	unreachable := runtime.NewLocal(runtime.LocalDeps{APIPort: func() int { return 0 }})
	useTestRuntimeManager(t).SetLocalRuntimeOverride(unreachable)
	ib := mkInbound(t, 30516, model.VLESS, `{"clients": []}`)
	seedDevice(t, deviceTestOwner, ib.Id, model.Client{Email: deviceTestOwner})
	if err := database.GetDB().Model(ib).Update("enable", false).Error; err != nil {
		t.Fatal(err)
	}
	setRestartOnClientDisable(t, false) // as on a core that ends a removed user's sessions itself
	svc := &DeviceService{}

	device, needRestart, err := svc.Add(&InboundService{}, deviceTestOwner, "Phone", 5, []int{ib.Id})
	if err != nil || needRestart {
		t.Fatalf("Add: needRestart=%v err=%v", needRestart, err)
	}
	if needRestart, err := svc.Remove(&InboundService{}, deviceTestOwner, device.Id); err != nil || needRestart {
		t.Fatalf("Remove: needRestart=%v err=%v", needRestart, err)
	}
}

// Catches an adopted client missing from the other connections, and an admin's full detach undone.
func TestAdoptedClientJoinsEveryConnection(t *testing.T) {
	for _, attached := range []bool{true, false} {
		t.Run(map[bool]string{true: "attached", false: "detached"}[attached], func(t *testing.T) {
			setupBulkDB(t)
			home := mkInbound(t, 30517, model.VLESS, `{"clients": []}`)
			other := mkInboundStream(t, 30518, model.VLESS, `{"clients": []}`, connectionWSStream)
			addConnection(t, wsConnectionInput("direct", other.Id))
			device := seedDevice(t, deviceTestOwner, home.Id, model.Client{Email: deviceTestOwner})
			if err := database.GetDB().Delete(&device).Error; err != nil {
				t.Fatal(err)
			}
			if !attached {
				if _, err := (&ClientService{}).Detach(&InboundService{}, device.ClientId, []int{home.Id}); err != nil {
					t.Fatal(err)
				}
			}

			if _, err := (&DeviceService{}).EnsureFirst(&InboundService{}, deviceTestOwner, false, nil); err != nil {
				t.Fatalf("EnsureFirst: %v", err)
			}
			if got := strings.Contains(inboundSettings(t, other.Id), deviceTestOwner); got != attached {
				t.Fatalf("on the connection's inbound = %v, want %v", got, attached)
			}
		})
	}
}
