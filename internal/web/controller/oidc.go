package controller

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"golang.org/x/oauth2"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

const (
	oidcSessionStateKey    = "OIDC_STATE"
	oidcSessionNonceKey    = "OIDC_NONCE"
	oidcSessionVerifierKey = "OIDC_VERIFIER"
	oidcSessionRedirectKey = "OIDC_REDIRECT_URI"
	oidcSessionExpiresKey  = "OIDC_EXPIRES"
	oidcTxTTL              = 10 * time.Minute
	oidcHTTPTimeout        = 15 * time.Second
)

// OIDCController handles native OpenID Connect admin and self-service authentication.
type OIDCController struct {
	userService         panel.UserService
	oidcUserService     panel.OIDCUserService
	oidcSettingsService panel.OIDCSettingsService
	me                  *MeController

	mu           sync.Mutex
	cachedIssuer string
	provider     *oidc.Provider
	httpClient   *http.Client
}

type oidcPublicConfig struct {
	Enabled      bool   `json:"enabled"`
	ProviderName string `json:"providerName"`
	LoginURL     string `json:"loginUrl"`
	AutoRedirect bool   `json:"autoRedirect"`
}

type oidcUserAgentTransport struct {
	base http.RoundTripper
}

func (t oidcUserAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if clone.Header.Get("User-Agent") == "" {
		clone.Header.Set("User-Agent", "link-oidc/1.0")
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

// NewOIDCController registers OIDC auth routes under the panel router group.
func NewOIDCController(g *gin.RouterGroup) *OIDCController {
	oc := &OIDCController{}
	oc.initRouter(g)
	return oc
}

func (a *OIDCController) initRouter(g *gin.RouterGroup) {
	g.GET("/auth/oidc/config", a.publicConfig)
	g.GET("/auth/oidc/login", a.login)
	g.GET("/auth/oidc/callback", a.callback)
}

func (a *OIDCController) client() *http.Client {
	if a.httpClient != nil {
		return a.httpClient
	}
	return &http.Client{
		Timeout:   oidcHTTPTimeout,
		Transport: oidcUserAgentTransport{base: http.DefaultTransport},
	}
}

func (a *OIDCController) getProvider(ctx context.Context, issuerURL string) (*oidc.Provider, error) {
	a.mu.Lock()
	if a.provider != nil && a.cachedIssuer == issuerURL {
		p := a.provider
		a.mu.Unlock()
		return p, nil
	}
	a.mu.Unlock()

	oidcCtx := oidc.ClientContext(ctx, a.client())
	p, err := oidc.NewProvider(oidcCtx, issuerURL)
	// Settings with a surplus slash worked while it was stripped, so keep accepting them.
	if trimmed := strings.TrimRight(issuerURL, "/"); err != nil && trimmed != issuerURL {
		p, err = oidc.NewProvider(oidcCtx, trimmed)
	}
	if err != nil {
		return nil, err
	}

	a.mu.Lock()
	a.provider = p
	a.cachedIssuer = issuerURL
	a.mu.Unlock()
	return p, nil
}

func (a *OIDCController) publicConfig(c *gin.Context) {
	cfg := a.oidcSettingsService.GetEffectiveConfig()
	basePath := c.GetString("base_path")
	if basePath == "" {
		basePath = "/"
	}
	c.Header("Cache-Control", "no-store")
	jsonObj(c, oidcPublicConfig{
		Enabled:      cfg.IsConfigured(),
		ProviderName: cfg.ProviderName,
		LoginURL:     basePath + "auth/oidc/login",
		AutoRedirect: cfg.IsConfigured() && cfg.AutoRedirect,
	}, nil)
}

func (a *OIDCController) login(c *gin.Context) {
	cfg := a.oidcSettingsService.GetEffectiveConfig()
	if !cfg.IsConfigured() {
		a.redirectError(c, "disabled")
		return
	}
	redirectURL := selectOIDCRedirectURL(c.Request.Host, cfg.RedirectURL, cfg.AdditionalRedirectURLs)
	if redirectURL == "" {
		a.redirectError(c, "hostNotAllowed")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), oidcHTTPTimeout)
	defer cancel()

	provider, err := a.getProvider(ctx, cfg.IssuerURL)
	if err != nil {
		logger.Warning("OIDC discovery failed:", err)
		a.redirectError(c, "providerUnreachable")
		return
	}

	state, err := randomToken(32)
	if err != nil {
		logger.Warning("OIDC state generation failed:", err)
		a.redirectError(c, "internal")
		return
	}
	nonce, err := randomToken(32)
	if err != nil {
		logger.Warning("OIDC nonce generation failed:", err)
		a.redirectError(c, "internal")
		return
	}
	verifier := oauth2.GenerateVerifier()

	s := sessions.Default(c)
	s.Set(oidcSessionStateKey, state)
	s.Set(oidcSessionNonceKey, nonce)
	s.Set(oidcSessionVerifierKey, verifier)
	s.Set(oidcSessionRedirectKey, redirectURL)
	s.Set(oidcSessionExpiresKey, time.Now().Add(oidcTxTTL).Unix())
	if err := s.Save(); err != nil {
		logger.Warning("OIDC session save failed:", err)
		a.redirectError(c, "sessionFailed")
		return
	}

	oauth2Cfg := &oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  redirectURL,
		Scopes:       cfg.Scopes,
	}

	authURL := oauth2Cfg.AuthCodeURL(
		state,
		oidc.Nonce(nonce),
		oauth2.S256ChallengeOption(verifier),
	)
	c.Header("Cache-Control", "no-store")
	c.Redirect(http.StatusFound, authURL)
}

func (a *OIDCController) callback(c *gin.Context) {
	s := sessions.Default(c)
	expectedState, _ := s.Get(oidcSessionStateKey).(string)
	expectedNonce, _ := s.Get(oidcSessionNonceKey).(string)
	verifier, _ := s.Get(oidcSessionVerifierKey).(string)
	expectedRedirect, _ := s.Get(oidcSessionRedirectKey).(string)
	expiresUnix := asInt64(s.Get(oidcSessionExpiresKey))

	// Consume the one-time transaction even when the provider reports an error.
	s.Delete(oidcSessionStateKey)
	s.Delete(oidcSessionNonceKey)
	s.Delete(oidcSessionVerifierKey)
	s.Delete(oidcSessionRedirectKey)
	s.Delete(oidcSessionExpiresKey)
	if err := s.Save(); err != nil {
		logger.Warning("OIDC session cleanup failed:", err)
		a.redirectError(c, "sessionFailed")
		return
	}

	cfg := a.oidcSettingsService.GetEffectiveConfig()
	if !cfg.IsConfigured() {
		a.redirectError(c, "disabled")
		return
	}

	if errCode := strings.TrimSpace(c.Query("error")); errCode != "" {
		desc := strings.TrimSpace(c.Query("error_description"))
		logger.Warningf("OIDC callback error from provider: error=%q description=%q", errCode, desc)
		a.redirectError(c, "providerRejected")
		return
	}

	code := strings.TrimSpace(c.Query("code"))
	gotState := strings.TrimSpace(c.Query("state"))
	if code == "" || gotState == "" {
		a.redirectError(c, "missingParams")
		return
	}

	if expectedState == "" || expectedNonce == "" || verifier == "" || expectedRedirect == "" ||
		expiresUnix == 0 || time.Now().Unix() > expiresUnix {
		a.redirectError(c, "sessionExpired")
		return
	}
	if subtle.ConstantTimeCompare([]byte(gotState), []byte(expectedState)) != 1 {
		logger.Warning("OIDC state mismatch on callback")
		a.redirectError(c, "invalidState")
		return
	}
	if redirectURL := selectOIDCRedirectURL(c.Request.Host, cfg.RedirectURL, cfg.AdditionalRedirectURLs); redirectURL != expectedRedirect {
		a.redirectError(c, "hostMismatch")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), oidcHTTPTimeout)
	defer cancel()

	provider, err := a.getProvider(ctx, cfg.IssuerURL)
	if err != nil {
		logger.Warning("OIDC discovery failed on callback:", err)
		a.redirectError(c, "providerUnreachable")
		return
	}

	oauth2Cfg := &oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  expectedRedirect,
		Scopes:       cfg.Scopes,
	}

	oidcCtx := oidc.ClientContext(ctx, a.client())
	tok, err := oauth2Cfg.Exchange(oidcCtx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		logger.Warning("OIDC token exchange failed:", err)
		a.redirectError(c, "verificationFailed")
		return
	}

	rawIDToken, ok := tok.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		logger.Warning("OIDC token response missing id_token")
		a.redirectError(c, "noIdToken")
		return
	}

	idToken, err := provider.Verifier(&oidc.Config{ClientID: cfg.ClientID}).Verify(oidcCtx, rawIDToken)
	if err != nil {
		logger.Warning("OIDC ID token verification failed:", err)
		a.redirectError(c, "invalidIdToken")
		return
	}

	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(expectedNonce)) != 1 {
		logger.Warning("OIDC nonce mismatch on callback")
		a.redirectError(c, "invalidNonce")
		return
	}

	var claims struct {
		Subject            string `json:"sub"`
		Email              string `json:"email"`
		EmailVerified      *bool  `json:"email_verified"`
		EmailVerifiedCamel *bool  `json:"emailVerified"`
		Name               string `json:"name"`
		DisplayName        string `json:"displayName"`
		PreferredUsername  string `json:"preferred_username"`
	}
	if err := idToken.Claims(&claims); err != nil {
		logger.Warning("OIDC claims decode failed:", err)
		a.redirectError(c, "invalidIdToken")
		return
	}
	if claims.Subject == "" {
		claims.Subject = idToken.Subject
	}
	email := strings.TrimSpace(claims.Email)
	emailVerified := false
	if claims.EmailVerified != nil {
		emailVerified = *claims.EmailVerified
	} else if claims.EmailVerifiedCamel != nil {
		emailVerified = *claims.EmailVerifiedCamel
	}

	if email == "" {
		if ui, uiErr := provider.UserInfo(oidcCtx, oauth2.StaticTokenSource(tok)); uiErr == nil && ui.Subject == claims.Subject {
			email = strings.TrimSpace(ui.Email)
			emailVerified = ui.EmailVerified
		}
	}

	if allowed, reason := cfg.AuthorizeLogin(claims.Subject, email, emailVerified); !allowed {
		logger.Warningf("OIDC login denied: subject=%q email=%q verified=%v reason=%q IP=%q",
			claims.Subject, email, emailVerified, reason, getRemoteIp(c))
		a.redirectError(c, reason)
		return
	}

	displayName := strings.TrimSpace(claims.DisplayName)
	if displayName == "" {
		displayName = strings.TrimSpace(claims.Name)
	}
	if displayName == "" {
		displayName = strings.TrimSpace(claims.PreferredUsername)
	}
	oidcUser, err := a.oidcUserService.UpsertLogin(claims.Subject, email, displayName, cfg.AdminEmails)
	if err != nil {
		logger.Warning("OIDC user upsert failed:", err)
		a.redirectError(c, "sessionFailed")
		return
	}

	if a.me != nil {
		if err := a.me.EnsureUserClient(oidcUser.Email); err != nil {
			logger.Warning("OIDC VPN client auto-provision failed:", err)
		}
	}

	if err := session.SetOIDCIdentity(c, oidcUser.Email, oidcUser.DisplayName, claims.Subject, emailVerified); err != nil {
		logger.Warning("OIDC failed to save identity session:", err)
		a.redirectError(c, "sessionFailed")
		return
	}
	if _, err := session.EnsureCSRFToken(c); err != nil {
		logger.Warning("OIDC failed to initialize CSRF token:", err)
	}

	basePath := c.GetString("base_path")
	if basePath == "" {
		basePath = "/"
	}
	remoteIP := getRemoteIp(c)

	if oidcUser.IsAdmin {
		user, err := a.resolveAdminUser(cfg.AdminUsername)
		if err != nil || user == nil {
			logger.Warning("OIDC panel admin lookup failed:", err)
			a.redirectError(c, "adminNotFound")
			return
		}
		if err := session.SetLoginUser(c, user); err != nil {
			logger.Warning("OIDC failed to save panel session:", err)
			a.redirectError(c, "sessionFailed")
			return
		}
		logger.Infof("logged in successfully via OIDC (admin): provider=%q identity=%q panel_user=%q IP=%q",
			cfg.ProviderName, oidcUser.Email, user.Username, remoteIP)
		c.Header("Cache-Control", "no-store")
		c.Redirect(http.StatusFound, basePath+"panel/")
		return
	}

	_ = session.ClearLoginUser(c)
	logger.Infof("logged in successfully via OIDC (user): provider=%q identity=%q IP=%q",
		cfg.ProviderName, oidcUser.Email, remoteIP)
	c.Header("Cache-Control", "no-store")
	c.Redirect(http.StatusFound, basePath+"me")
}

// selectOIDCRedirectURL matches the public authority, including any explicit port.
// The upstream must preserve Request.Host; forwarded host headers are not consulted.
func selectOIDCRedirectURL(host, defaultURL string, additionalURLs []string) string {
	if len(additionalURLs) == 0 {
		return defaultURL
	}
	// Only ASCII case is insignificant for the configured DNS names and IP literals.
	for i := range len(host) {
		if host[i] >= 0x80 {
			return ""
		}
	}
	selected := ""
	if authority := oidcRedirectAuthority(defaultURL, true); authority != "" && strings.EqualFold(host, authority) {
		selected = defaultURL
	}
	for _, raw := range additionalURLs {
		authority := oidcRedirectAuthority(raw, false)
		if authority == "" || !strings.EqualFold(host, authority) {
			continue
		}
		if selected != "" && selected != raw {
			return "" // The public authority must select exactly one callback URI.
		}
		selected = raw
	}
	return selected
}

func oidcRedirectAuthority(raw string, allowHTTP bool) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || strings.Contains(raw, "#") ||
		(u.Scheme != "https" && (!allowHTTP || u.Scheme != "http")) {
		return ""
	}
	host, hostname := u.Host, u.Hostname()
	if port := u.Port(); port != "" {
		if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
			return ""
		}
		host = host[:len(host)-len(port)-1]
	}
	if strings.HasPrefix(host, "[") {
		ip, err := netip.ParseAddr(hostname)
		if host[len(host)-1] != ']' || err != nil || !ip.Is6() || ip.Zone() != "" {
			return ""
		}
	} else if host != hostname || !validOIDCDNSName(hostname) {
		return ""
	}
	return u.Host
}

func validOIDCDNSName(hostname string) bool {
	name := strings.TrimSuffix(hostname, ".")
	if len(name) > 253 {
		return false
	}
	for {
		label, rest, more := strings.Cut(name, ".")
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := range len(label) {
			b := label[i]
			if (b < 'A' || b > 'Z') && (b < 'a' || b > 'z') && (b < '0' || b > '9') && b != '-' {
				return false
			}
		}
		if !more {
			return true
		}
		name = rest
	}
}

func (a *OIDCController) resolveAdminUser(adminUsername string) (*model.User, error) {
	if adminUsername != "" {
		return a.userService.GetUserByUsername(adminUsername)
	}
	return a.userService.GetFirstUser()
}

// The login page translates the code (pages.login.ssoErrors) and never shows URL text.
func (a *OIDCController) redirectError(c *gin.Context, code string) {
	basePath := c.GetString("base_path")
	if basePath == "" {
		basePath = "/"
	}
	c.Header("Cache-Control", "no-store")
	c.Redirect(http.StatusFound, basePath+"?local=1&oidc_error="+url.QueryEscape(code))
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func asInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case int32:
		return int64(x)
	case float64:
		return int64(x)
	default:
		return 0
	}
}
