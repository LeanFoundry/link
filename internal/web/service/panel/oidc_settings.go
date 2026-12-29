package panel

import (
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

const oidcConfigSettingKey = "oidcConfig"

// OIDCSettingsDTO is the browser-facing payload for configuring OIDC/SSO from the admin UI.
type OIDCSettingsDTO struct {
	Enabled              bool   `json:"enabled" form:"enabled"`
	ProviderName         string `json:"providerName" form:"providerName"`
	IssuerURL            string `json:"issuerUrl" form:"issuerUrl"`
	ClientID             string `json:"clientId" form:"clientId"`
	ClientSecret         string `json:"clientSecret" form:"clientSecret"`
	HasClientSecret      bool   `json:"hasClientSecret" form:"hasClientSecret"`
	ClearClientSecret    bool   `json:"clearClientSecret,omitempty" form:"clearClientSecret"`
	RedirectURL          string `json:"redirectUrl" form:"redirectUrl"`
	Scopes               string `json:"scopes" form:"scopes"`
	AdminEmails          string `json:"adminEmails" form:"adminEmails"`
	AllowedEmails        string `json:"allowedEmails" form:"allowedEmails"`
	AllowedDomains       string `json:"allowedDomains" form:"allowedDomains"`
	AllowedSubjects      string `json:"allowedSubjects" form:"allowedSubjects"`
	AllowAll             bool   `json:"allowAll" form:"allowAll"`
	AdminUsername        string `json:"adminUsername" form:"adminUsername"`
	AutoRedirect         bool   `json:"autoRedirect" form:"autoRedirect"`
	AllowUnverifiedEmail bool   `json:"allowUnverifiedEmail" form:"allowUnverifiedEmail"`
	AutoCreateClient     bool   `json:"autoCreateClient" form:"autoCreateClient"`
	DefaultInboundRemark string `json:"defaultInboundRemark" form:"defaultInboundRemark"`
}

type storedOIDCConfig struct {
	Enabled              bool     `json:"enabled"`
	ProviderName         string   `json:"providerName"`
	IssuerURL            string   `json:"issuerUrl"`
	ClientID             string   `json:"clientId"`
	ClientSecret         string   `json:"clientSecret"`
	RedirectURL          string   `json:"redirectUrl"`
	Scopes               []string `json:"scopes"`
	AdminEmails          []string `json:"adminEmails"`
	AllowedEmails        []string `json:"allowedEmails"`
	AllowedDomains       []string `json:"allowedDomains"`
	AllowedSubjects      []string `json:"allowedSubjects"`
	AllowAll             bool     `json:"allowAll"`
	AdminUsername        string   `json:"adminUsername"`
	AutoRedirect         bool     `json:"autoRedirect"`
	AllowUnverifiedEmail bool     `json:"allowUnverifiedEmail"`
	AutoCreateClient     bool     `json:"autoCreateClient"`
	DefaultInboundRemark string   `json:"defaultInboundRemark"`
}

// OIDCSettingsService persists OIDC settings in the panel settings table, overlaying XUI_OIDC_* env defaults.
type OIDCSettingsService struct {
	oidcUserService OIDCUserService
}

// GetEffectiveConfig returns DB-saved OIDC settings if present, falling back to XUI_OIDC_* env vars.
func (s *OIDCSettingsService) GetEffectiveConfig() config.OIDCConfig {
	cfg, _ := s.LoadEffectiveConfig()
	return cfg
}

// LoadEffectiveConfig is GetEffectiveConfig for callers that must not mistake the
// environment fallback for the saved settings: err says those could not be read.
func (s *OIDCSettingsService) LoadEffectiveConfig() (config.OIDCConfig, error) {
	envCfg := config.GetOIDCConfig()
	db := database.GetDB()
	if db == nil {
		return envCfg, nil
	}
	_, stored, saved, err := loadStoredOIDC(db)
	if err != nil || !saved {
		return envCfg, err
	}
	providerName := strings.TrimSpace(stored.ProviderName)
	if providerName == "" {
		providerName = "SSO"
	}
	scopes := normalizeOIDCScopes(stored.Scopes)
	secret := stored.ClientSecret
	if secret == "" {
		secret = envCfg.ClientSecret
	}
	return config.OIDCConfig{
		Enabled:              stored.Enabled,
		ProviderName:         providerName,
		IssuerURL:            strings.TrimSpace(stored.IssuerURL),
		ClientID:             strings.TrimSpace(stored.ClientID),
		ClientSecret:         strings.TrimSpace(secret),
		RedirectURL:          strings.TrimSpace(stored.RedirectURL),
		Scopes:               scopes,
		AdminEmails:          stored.AdminEmails,
		AllowedEmails:        stored.AllowedEmails,
		AllowedDomains:       stored.AllowedDomains,
		AllowedSubjects:      stored.AllowedSubjects,
		AllowAll:             stored.AllowAll,
		AdminUsername:        strings.TrimSpace(stored.AdminUsername),
		AutoRedirect:         stored.AutoRedirect,
		AllowUnverifiedEmail: stored.AllowUnverifiedEmail,
		AutoCreateClient:     stored.AutoCreateClient,
		DefaultInboundRemark: strings.TrimSpace(stored.DefaultInboundRemark),

		AdditionalRedirectURLs: envCfg.AdditionalRedirectURLs,
	}, nil
}

// AccessGranted re-applies the current SSO settings to an identity that signed in
// earlier. An error means they could not be read, which is no reason to end a session.
func (s *OIDCSettingsService) AccessGranted(subject, email string, emailVerified bool) (bool, error) {
	cfg, err := s.LoadEffectiveConfig()
	if err != nil || !cfg.IsConfigured() {
		return false, err
	}
	allowed, _ := cfg.AuthorizeLogin(subject, email, emailVerified)
	return allowed, nil
}

// RenameAdminUsername follows a panel account rename in the SSO settings; fromEnv reports
// a name pinned by XUI_OIDC_ADMIN_USERNAME, which only the operator can change.
func (s *OIDCSettingsService) RenameAdminUsername(oldName, newName string) (fromEnv bool, err error) {
	if oldName == newName || s.GetEffectiveConfig().AdminUsername != oldName {
		return false, nil
	}
	db := database.GetDB()
	row, stored, saved, err := loadStoredOIDC(db)
	if err != nil || !saved {
		return err == nil, err
	}
	stored.AdminUsername = newName
	raw, err := json.Marshal(stored)
	if err != nil {
		return false, err
	}
	row.Value = string(raw)
	return false, db.Save(&row).Error
}

// loadStoredOIDC returns the settings saved in the database; saved is false when there are none.
func loadStoredOIDC(db *gorm.DB) (row model.Setting, stored storedOIDCConfig, saved bool, err error) {
	err = db.Where("key = ?", oidcConfigSettingKey).First(&row).Error
	if database.IsNotFound(err) || (err == nil && strings.TrimSpace(row.Value) == "") {
		return row, stored, false, nil
	} else if err != nil {
		return row, stored, false, err
	}
	err = json.Unmarshal([]byte(row.Value), &stored)
	return row, stored, err == nil, err
}

// GetRedacted returns the current effective OIDC configuration with ClientSecret stripped.
func (s *OIDCSettingsService) GetRedacted() OIDCSettingsDTO {
	return toOIDCDTO(s.GetEffectiveConfig())
}

// Save validates and stores OIDC settings in the panel database.
// Leaving ClientSecret empty preserves the existing secret unless ClearClientSecret is true.
func (s *OIDCSettingsService) Save(dto OIDCSettingsDTO) (OIDCSettingsDTO, error) {
	db := database.GetDB()
	if db == nil {
		return OIDCSettingsDTO{}, errors.New("database not initialized")
	}

	// A blank field keeps what the database holds; the environment fallback stays a fallback.
	secret := strings.TrimSpace(dto.ClientSecret)
	if dto.ClearClientSecret {
		secret = ""
	} else if secret == "" {
		_, current, _, err := loadStoredOIDC(db)
		if err != nil {
			return OIDCSettingsDTO{}, err
		}
		secret = current.ClientSecret
	}

	providerName := strings.TrimSpace(dto.ProviderName)
	if providerName == "" {
		providerName = "SSO"
	}
	issuerURL := strings.TrimSpace(dto.IssuerURL)
	clientID := strings.TrimSpace(dto.ClientID)
	redirectURL := strings.TrimSpace(dto.RedirectURL)
	if dto.Enabled && (issuerURL == "" || clientID == "" || redirectURL == "") {
		return OIDCSettingsDTO{}, errors.New("issuer URL, client ID, and redirect URL are required when SSO is enabled")
	}

	stored := storedOIDCConfig{
		Enabled:              dto.Enabled,
		ProviderName:         providerName,
		IssuerURL:            issuerURL,
		ClientID:             clientID,
		ClientSecret:         secret,
		RedirectURL:          redirectURL,
		Scopes:               normalizeOIDCScopes(splitOIDCList(dto.Scopes, false)),
		AdminEmails:          splitOIDCList(dto.AdminEmails, true),
		AllowedEmails:        splitOIDCList(dto.AllowedEmails, true),
		AllowedDomains:       splitOIDCList(dto.AllowedDomains, true),
		AllowedSubjects:      splitOIDCList(dto.AllowedSubjects, false),
		AllowAll:             dto.AllowAll,
		AdminUsername:        strings.TrimSpace(dto.AdminUsername),
		AutoRedirect:         dto.AutoRedirect,
		AllowUnverifiedEmail: dto.AllowUnverifiedEmail,
		AutoCreateClient:     dto.AutoCreateClient,
		DefaultInboundRemark: strings.TrimSpace(dto.DefaultInboundRemark),
	}

	raw, err := json.Marshal(stored)
	if err != nil {
		return OIDCSettingsDTO{}, err
	}

	var row model.Setting
	err = db.Where("key = ?", oidcConfigSettingKey).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = model.Setting{Key: oidcConfigSettingKey, Value: string(raw)}
		if createErr := db.Create(&row).Error; createErr != nil {
			return OIDCSettingsDTO{}, createErr
		}
	} else if err != nil {
		return OIDCSettingsDTO{}, err
	} else {
		row.Value = string(raw)
		if saveErr := db.Save(&row).Error; saveErr != nil {
			return OIDCSettingsDTO{}, saveErr
		}
	}

	if len(stored.AdminEmails) > 0 {
		_ = s.oidcUserService.EnsureBootstrapAdmins(stored.AdminEmails)
	}

	return s.GetRedacted(), nil
}

func toOIDCDTO(cfg config.OIDCConfig) OIDCSettingsDTO {
	return OIDCSettingsDTO{
		Enabled:              cfg.Enabled,
		ProviderName:         cfg.ProviderName,
		IssuerURL:            cfg.IssuerURL,
		ClientID:             cfg.ClientID,
		ClientSecret:         "",
		HasClientSecret:      cfg.ClientSecret != "",
		RedirectURL:          cfg.RedirectURL,
		Scopes:               strings.Join(cfg.Scopes, " "),
		AdminEmails:          strings.Join(cfg.AdminEmails, ", "),
		AllowedEmails:        strings.Join(cfg.AllowedEmails, ", "),
		AllowedDomains:       strings.Join(cfg.AllowedDomains, ", "),
		AllowedSubjects:      strings.Join(cfg.AllowedSubjects, ", "),
		AllowAll:             cfg.AllowAll,
		AdminUsername:        cfg.AdminUsername,
		AutoRedirect:         cfg.AutoRedirect,
		AllowUnverifiedEmail: cfg.AllowUnverifiedEmail,
		AutoCreateClient:     cfg.AutoCreateClient,
		DefaultInboundRemark: cfg.DefaultInboundRemark,
	}
}

func splitOIDCList(raw string, lower bool) []string {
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

func normalizeOIDCScopes(scopes []string) []string {
	if len(scopes) == 0 {
		return []string{"openid", "email", "profile"}
	}
	for _, s := range scopes {
		if s == "openid" {
			return scopes
		}
	}
	return append([]string{"openid"}, scopes...)
}
