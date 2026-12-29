package database

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func settingValue(t *testing.T, key string) string {
	t.Helper()
	var row model.Setting
	if err := db.Where(&model.Setting{Key: key}).First(&row).Error; err != nil {
		t.Fatalf("setting %s: %v", key, err)
	}
	return row.Value
}

// Catches the upgrade storing null, or keeping "all", for a database without a template,
// and staying silent when the profile's old variable never matched the server.
func TestVPNRangesUpgradeStoresTheServersAllowance(t *testing.T) {
	const template = `{"outbounds":[{"tag":"direct","protocol":"freedom","settings":{"finalRules":[` +
		`{"action":"allow","ip":["192.168.10.0/24"]},{"action":"block","ip":["geoip:private"]}]}}]}`
	cases := []struct {
		name, template, env, want string
		warns                     bool
	}{
		{"no stored template", "", "", `[]`, false},
		{"invalid template", "{", "", `[]`, false},
		{"variable agrees", template, "192.168.10.0/24", `["192.168.10.0/24"]`, false},
		{"variable differs", template, "10.0.0.0/8", `["192.168.10.0/24"]`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XUI_OIDC_VPN_LAN_CIDRS", tc.env)
			restart := openSeedDB(t)
			if tc.template != "" {
				mustCreate(t, &model.Setting{Key: "xrayTemplateConfig", Value: tc.template})
			}
			if err := db.Where("seeder_name = ?", "VPNRangesSeed").Delete(&model.HistoryOfSeeders{}).Error; err != nil {
				t.Fatal(err)
			}
			mustCreate(t, &model.User{Username: "admin", Password: "x"})
			var logged bytes.Buffer
			log.SetOutput(&logged)
			t.Cleanup(func() { log.SetOutput(os.Stderr) })

			restart()

			if mode, ranges := settingValue(t, "vpnRangeMode"), settingValue(t, "vpnPrivateRanges"); mode != "custom" || ranges != tc.want {
				t.Errorf("mode %q ranges %q, want custom %q", mode, ranges, tc.want)
			}
			if warned := strings.Contains(logged.String(), "XUI_OIDC_VPN_LAN_CIDRS"); warned != tc.warns {
				t.Errorf("warned = %v, want %v: %s", warned, tc.warns, logged.String())
			}
		})
	}
}

// Catches a new installation's second start replacing "all" with an upgraded server's list.
func TestFreshDatabaseKeepsAllRanges(t *testing.T) {
	restart := openSeedDB(t)

	restart()

	if mode := settingValue(t, "vpnRangeMode"); mode != "all" {
		t.Errorf("fresh database mode = %q, want all", mode)
	}
}
