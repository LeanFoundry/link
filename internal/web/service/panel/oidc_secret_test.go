package panel

import (
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
)

// A blank field must not copy the environment's secret into the database, where it would outlive a rotation.
func TestSavingSSOSettingsLeavesTheSecretInTheEnvironment(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	t.Setenv("XUI_OIDC_CLIENT_SECRET", "first-secret")
	s := &OIDCSettingsService{}

	for _, name := range []string{"One", "Two"} {
		if _, err := s.Save(OIDCSettingsDTO{ProviderName: name}); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("XUI_OIDC_CLIENT_SECRET", "rotated-secret")
	if got := s.GetEffectiveConfig().ClientSecret; got != "rotated-secret" {
		t.Fatalf("client secret = %q, want the rotated environment value", got)
	}

	for _, dto := range []OIDCSettingsDTO{{ClientSecret: "typed-secret"}, {ProviderName: "Three"}} {
		if _, err := s.Save(dto); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.GetEffectiveConfig().ClientSecret; got != "typed-secret" {
		t.Fatalf("client secret = %q, want the saved one kept by a blank field", got)
	}
}
