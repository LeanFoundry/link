package service

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray/egress"
)

// The private-space rules of the live server, without its hosts and keys.
const liveShapedTemplate = `{"api":{"services":["HandlerService","StatsService"],"tag":"api"},
"routing":{"domainStrategy":"AsIs","rules":[
 {"type":"field","inboundTag":["api"],"outboundTag":"api"},
 {"type":"field","ip":["192.168.10.0/24"],"outboundTag":"direct"},
 {"type":"field","ip":["geoip:private"],"outboundTag":"blocked"},
 {"type":"field","protocol":["bittorrent"],"outboundTag":"blocked"}]},
"outbounds":[
 {"tag":"direct","protocol":"freedom","settings":{"finalRules":[
  {"action":"allow","ip":["192.168.10.0/24"]},{"action":"block","ip":["geoip:private"]},{"action":"allow"}]}},
 {"tag":"blocked","protocol":"blackhole","settings":{}}]}`

func storeSetting(t *testing.T, key, value string) {
	t.Helper()
	err := database.GetDB().Where(model.Setting{Key: key}).Assign(model.Setting{Value: value}).FirstOrCreate(&model.Setting{}).Error
	if err != nil {
		t.Fatal(err)
	}
}

func generatedConfig(t *testing.T) string {
	t.Helper()
	cfg, err := (&XrayService{}).GetXrayConfig()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func wantPrivateAccess(t *testing.T, config string, want ...string) {
	t.Helper()
	got, err := egress.CurrentRanges(config)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("generated config allows private ranges %v, want %v\n%s", got, want, config)
	}
}

// Catches an upgrade changing which private addresses the server reaches.
func TestUpgradedDatabaseKeepsItsPrivateAccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x-ui.db")
	if err := database.InitDB(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.CloseDB() })
	if _, _, err := database.EnsureFirstUser(); err != nil {
		t.Fatal(err)
	}
	storeSetting(t, "xrayTemplateConfig", liveShapedTemplate)
	for _, forget := range []error{
		database.GetDB().Where(&model.Setting{Key: "vpnRangeMode"}).Delete(&model.Setting{}).Error,
		database.GetDB().Where("seeder_name = ?", "VPNRangesSeed").Delete(&model.HistoryOfSeeders{}).Error,
		database.CloseDB(),
		database.InitDB(path),
	} {
		if forget != nil {
			t.Fatal(forget)
		}
	}

	for key, want := range map[string]string{"vpnRangeMode": "custom", "vpnPrivateRanges": `["192.168.10.0/24"]`} {
		var row model.Setting
		if err := database.GetDB().Where(&model.Setting{Key: key}).First(&row).Error; err != nil || row.Value != want {
			t.Errorf("seeded %s = %q (%v), want %q", key, row.Value, err, want)
		}
	}

	var generated struct {
		Outbounds []struct {
			Settings struct {
				FinalRules json.RawMessage `json:"finalRules"`
			} `json:"settings"`
		} `json:"outbounds"`
		Routing struct {
			Rules []struct {
				IP          []string `json:"ip"`
				OutboundTag string   `json:"outboundTag"`
			} `json:"rules"`
		} `json:"routing"`
	}
	config := generatedConfig(t)
	if err := json.Unmarshal([]byte(config), &generated); err != nil {
		t.Fatal(err)
	}
	wantPrivateAccess(t, config, "192.168.10.0/24")

	want := `[{"action":"block","ip":["0.0.0.0/8","127.0.0.0/8","169.254.0.0/16","::/128","::1/128","fe80::/10"]},` +
		`{"action":"allow","ip":["192.168.10.0/24"]},{"action":"block","ip":["geoip:private"]},{"action":"allow"}]`
	var final any
	if err := json.Unmarshal(generated.Outbounds[0].Settings.FinalRules, &final); err != nil {
		t.Fatal(err)
	}
	if got, _ := json.Marshal(final); string(got) != want {
		t.Errorf("finalRules = %s\nwant %s", got, want)
	}
	routes, _ := json.Marshal(generated.Routing.Rules)
	wantRoutes := `[{"ip":null,"outboundTag":"api"},{"ip":["192.168.10.0/24"],"outboundTag":"direct"},` +
		`{"ip":["geoip:private"],"outboundTag":"blocked"},{"ip":null,"outboundTag":"blocked"}]`
	if string(routes) != wantRoutes {
		t.Errorf("routing rules = %s\nwant %s", routes, wantRoutes)
	}
}

// Catches a new installation without private access, and a settings reset widening it.
func TestResettingSettingsDoesNotKeepOrWidenPrivateAccess(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	wantPrivateAccess(t, generatedConfig(t), "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")

	if err := (&SettingService{}).ResetSettings(); err != nil {
		t.Fatal(err)
	}

	wantPrivateAccess(t, generatedConfig(t))
}

// Catches the generated config ignoring the setting, or the setting rewriting the stored template.
func TestStoredRangesReplaceTheTemplatesPrivateAllows(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	storeSetting(t, "xrayTemplateConfig", liveShapedTemplate)
	storeSetting(t, "vpnRangeMode", "custom")
	storeSetting(t, "vpnPrivateRanges", `["10.1.0.0/16"]`)

	wantPrivateAccess(t, generatedConfig(t), "10.1.0.0/16")

	stored, err := (&SettingService{}).GetXrayConfigTemplate()
	if err != nil || stored != liveShapedTemplate {
		t.Errorf("stored template changed (%v): %s", err, stored)
	}
}

// Catches an unreadable setting leaving the template's own, possibly wider, allows in force.
func TestUnusableRangeSettingsAllowNoPrivateRange(t *testing.T) {
	cases := []struct{ name, mode, ranges string }{
		{"unknown mode", "everything", `["192.168.10.0/24"]`},
		{"not JSON", "custom", "192.168.10.0/24"},
		{"public range", "custom", `["192.168.10.0/24","8.8.8.0/24"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
			storeSetting(t, "xrayTemplateConfig", liveShapedTemplate)
			storeSetting(t, "vpnRangeMode", tc.mode)
			storeSetting(t, "vpnPrivateRanges", tc.ranges)

			wantPrivateAccess(t, generatedConfig(t))
		})
	}
}
