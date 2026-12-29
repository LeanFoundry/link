package config

import (
	"os"
	"strings"
	"unicode"
)

// OIDCConfig holds optional OpenID Connect configuration for panel SSO and self-service.
// When XUI_OIDC_ENABLED is not "true", OIDC routes stay disabled and stock local login is unchanged.
type OIDCConfig struct {
	Enabled              bool
	ProviderName         string
	IssuerURL            string
	ClientID             string
	ClientSecret         string
	RedirectURL          string
	Scopes               []string
	AdminEmails          []string
	AllowedEmails        []string
	AllowedDomains       []string
	AllowedSubjects      []string
	AllowAll             bool
	AdminUsername        string
	AutoRedirect         bool
	AllowUnverifiedEmail bool
	AutoCreateClient     bool
	DefaultInboundRemark string

	// AdditionalRedirectURLs is an environment-only list of HTTPS callbacks keyed by public host.
	AdditionalRedirectURLs []string
}

// GetOIDCConfig reads OIDC settings from XUI_OIDC_* environment variables.
func GetOIDCConfig() OIDCConfig {
	providerName := strings.TrimSpace(os.Getenv("XUI_OIDC_PROVIDER_NAME"))
	if providerName == "" {
		providerName = "SSO"
	}

	scopes := splitList(os.Getenv("XUI_OIDC_SCOPES"), false)
	if len(scopes) == 0 {
		scopes = []string{"openid", "email", "profile"}
	} else if !containsString(scopes, "openid") {
		scopes = append([]string{"openid"}, scopes...)
	}

	autoCreateRaw := strings.TrimSpace(os.Getenv("XUI_OIDC_AUTO_CREATE_CLIENT"))
	autoCreate := autoCreateRaw == "" || strings.EqualFold(autoCreateRaw, "true")
	additionalRedirectURLs := strings.FieldsFunc(os.Getenv("XUI_OIDC_ADDITIONAL_REDIRECT_URLS"), func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})

	return OIDCConfig{
		Enabled:              strings.EqualFold(strings.TrimSpace(os.Getenv("XUI_OIDC_ENABLED")), "true"),
		ProviderName:         providerName,
		IssuerURL:            strings.TrimSpace(os.Getenv("XUI_OIDC_ISSUER_URL")),
		ClientID:             strings.TrimSpace(os.Getenv("XUI_OIDC_CLIENT_ID")),
		ClientSecret:         strings.TrimSpace(os.Getenv("XUI_OIDC_CLIENT_SECRET")),
		RedirectURL:          strings.TrimSpace(os.Getenv("XUI_OIDC_REDIRECT_URL")),
		Scopes:               scopes,
		AdminEmails:          splitList(os.Getenv("XUI_OIDC_ADMIN_EMAILS"), true),
		AllowedEmails:        splitList(os.Getenv("XUI_OIDC_ALLOWED_EMAILS"), true),
		AllowedDomains:       splitList(os.Getenv("XUI_OIDC_ALLOWED_DOMAINS"), true),
		AllowedSubjects:      splitList(os.Getenv("XUI_OIDC_ALLOWED_SUBJECTS"), false),
		AllowAll:             strings.EqualFold(strings.TrimSpace(os.Getenv("XUI_OIDC_ALLOW_ALL")), "true"),
		AdminUsername:        strings.TrimSpace(os.Getenv("XUI_OIDC_ADMIN_USERNAME")),
		AutoRedirect:         strings.EqualFold(strings.TrimSpace(os.Getenv("XUI_OIDC_AUTO_REDIRECT")), "true"),
		AllowUnverifiedEmail: strings.EqualFold(strings.TrimSpace(os.Getenv("XUI_OIDC_INSECURE_ALLOW_UNVERIFIED_EMAIL")), "true"),
		AutoCreateClient:     autoCreate,
		DefaultInboundRemark: strings.TrimSpace(os.Getenv("XUI_OIDC_DEFAULT_INBOUND_REMARK")),

		AdditionalRedirectURLs: additionalRedirectURLs,
	}
}

// IsConfigured reports whether OIDC is enabled and has the required provider settings.
func (c OIDCConfig) IsConfigured() bool {
	return c.Enabled && c.IssuerURL != "" && c.ClientID != "" && c.RedirectURL != ""
}

// IsBootstrapAdmin reports whether email is listed in XUI_OIDC_ADMIN_EMAILS.
func (c OIDCConfig) IsBootstrapAdmin(email string) bool {
	return containsString(c.AdminEmails, strings.ToLower(strings.TrimSpace(email)))
}

// IsAuthorized checks whether an authenticated OIDC identity is allowed to sign in.
// Authorization fails closed unless an allowlist (admins, subjects, emails, domains) or AllowAll is configured.
func (c OIDCConfig) IsAuthorized(subject, email string, emailVerified bool) (bool, string) {
	if subject == "" {
		return false, "invalidIdToken"
	}

	hasPolicy := len(c.AdminEmails) > 0 || len(c.AllowedSubjects) > 0 || len(c.AllowedEmails) > 0 || len(c.AllowedDomains) > 0 || c.AllowAll
	if !hasPolicy {
		return false, "noAccessPolicy"
	}

	if containsString(c.AllowedSubjects, subject) {
		return true, ""
	}

	normEmail := strings.ToLower(strings.TrimSpace(email))
	if len(c.AdminEmails) > 0 || len(c.AllowedEmails) > 0 || len(c.AllowedDomains) > 0 {
		if normEmail != "" && (emailVerified || c.AllowUnverifiedEmail) {
			if containsString(c.AdminEmails, normEmail) || containsString(c.AllowedEmails, normEmail) {
				return true, ""
			}
			if at := strings.LastIndex(normEmail, "@"); at > 0 && at < len(normEmail)-1 {
				domain := normEmail[at+1:]
				if containsString(c.AllowedDomains, domain) {
					return true, ""
				}
			}
		}
	}

	if c.AllowAll {
		return true, ""
	}

	return false, "notAuthorized"
}

// AuthorizeLogin applies the access policy and requires a verified email, because
// the email selects the account and its admin role however the login was admitted.
func (c OIDCConfig) AuthorizeLogin(subject, email string, emailVerified bool) (bool, string) {
	if ok, reason := c.IsAuthorized(subject, email, emailVerified); !ok {
		return false, reason
	}
	if strings.TrimSpace(email) == "" {
		return false, "noEmail"
	}
	if !emailVerified && !c.AllowUnverifiedEmail {
		return false, "emailUnverified"
	}
	return true, ""
}

func splitList(raw string, lower bool) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if lower {
			f = strings.ToLower(f)
		}
		out = append(out, f)
	}
	return out
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
