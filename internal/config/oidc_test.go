package config

import (
	"slices"
	"testing"
)

func TestGetOIDCConfigDefaults(t *testing.T) {
	t.Setenv("XUI_OIDC_ENABLED", "")
	t.Setenv("XUI_OIDC_PROVIDER_NAME", "")
	t.Setenv("XUI_OIDC_ISSUER_URL", "")
	t.Setenv("XUI_OIDC_CLIENT_ID", "")
	t.Setenv("XUI_OIDC_REDIRECT_URL", "")
	t.Setenv("XUI_OIDC_ADDITIONAL_REDIRECT_URLS", "")
	t.Setenv("XUI_OIDC_SCOPES", "")

	cfg := GetOIDCConfig()
	if cfg.IsConfigured() {
		t.Fatalf("expected OIDC to be unconfigured by default")
	}
	if cfg.ProviderName != "SSO" {
		t.Fatalf("expected default provider name SSO, got %q", cfg.ProviderName)
	}
	if len(cfg.Scopes) != 3 || cfg.Scopes[0] != "openid" {
		t.Fatalf("unexpected default scopes: %v", cfg.Scopes)
	}
}

func TestGetOIDCAdditionalRedirectURLs(t *testing.T) {
	t.Setenv("XUI_OIDC_REDIRECT_URL", "https://panel.example/auth/oidc/callback")
	t.Setenv("XUI_OIDC_ADDITIONAL_REDIRECT_URLS", " https://VPN.example/Auth/callback?tenant=Group%2fA,\nhttps://second.example/callback\r\nhttps://third.example/callback ")
	cfg := GetOIDCConfig()
	if cfg.RedirectURL != "https://panel.example/auth/oidc/callback" {
		t.Fatalf("default redirect URI changed: %q", cfg.RedirectURL)
	}
	want := []string{"https://VPN.example/Auth/callback?tenant=Group%2fA", "https://second.example/callback", "https://third.example/callback"}
	if !slices.Equal(cfg.AdditionalRedirectURLs, want) {
		t.Fatalf("additional redirect URIs = %q, want %q", cfg.AdditionalRedirectURLs, want)
	}
}

func TestOIDCConfigIsAuthorized(t *testing.T) {
	t.Run("fail closed without policy", func(t *testing.T) {
		cfg := OIDCConfig{Enabled: true}
		ok, _ := cfg.IsAuthorized("sub-1", "alice@example.com", true)
		if ok {
			t.Fatalf("expected fail-closed denial when no allowlist or AllowAll is set")
		}
	})

	t.Run("allowed domain requires verified email unless insecure flag set", func(t *testing.T) {
		cfg := OIDCConfig{Enabled: true, AllowedDomains: []string{"example.com"}}
		if ok, _ := cfg.IsAuthorized("sub-1", "alice@example.com", false); ok {
			t.Fatalf("expected unverified email to be denied")
		}
		if ok, _ := cfg.IsAuthorized("sub-1", "alice@example.com", true); !ok {
			t.Fatalf("expected verified domain email to be allowed")
		}
		if ok, _ := cfg.IsAuthorized("sub-1", "alice@other.example", true); ok {
			t.Fatalf("expected other domain to be denied")
		}
		cfg.AllowUnverifiedEmail = true
		if ok, _ := cfg.IsAuthorized("sub-1", "ALICE@EXAMPLE.COM", false); !ok {
			t.Fatalf("expected unverified email to be allowed when AllowUnverifiedEmail is true")
		}
	})

	t.Run("allowed email and subject", func(t *testing.T) {
		cfg := OIDCConfig{
			Enabled:         true,
			AllowedEmails:   []string{"ops@example.com"},
			AllowedSubjects: []string{"uid-42"},
		}
		if ok, _ := cfg.IsAuthorized("uid-42", "", false); !ok {
			t.Fatalf("expected explicit subject match to succeed without email")
		}
		if ok, _ := cfg.IsAuthorized("uid-99", "ops@example.com", true); !ok {
			t.Fatalf("expected explicit email match to succeed")
		}
		if ok, _ := cfg.IsAuthorized("uid-99", "nobody@example.com", true); ok {
			t.Fatalf("expected unlisted identity to be denied")
		}
	})
}
