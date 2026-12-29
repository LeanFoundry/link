package panel

import (
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// Catches saved SSO settings becoming unreadable because they carry a retired key.
func TestSavedOIDCConfigWithRetiredKeyStillLoads(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	saved := `{"enabled":true,"clientId":"saved-client","vpnLanCidrs":["192.168.10.0/24"]}`
	if err := database.GetDB().Create(&model.Setting{Key: oidcConfigSettingKey, Value: saved}).Error; err != nil {
		t.Fatal(err)
	}

	cfg, err := (&OIDCSettingsService{}).LoadEffectiveConfig()

	if err != nil || !cfg.Enabled || cfg.ClientID != "saved-client" {
		t.Fatalf("config = %+v, err = %v", cfg, err)
	}
}
