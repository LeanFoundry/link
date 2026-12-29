package controller

import (
	"errors"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
)

// profileURLs builds the secret /p/ URLs, for the portal and for administrators alike.
type profileURLs struct {
	profileService      service.ConnectionProfileService
	oidcSettingsService panel.OIDCSettingsService
}

// setupOf is what a device needs for one connection; ok is false when its URL would not serve it.
func (p *profileURLs) setupOf(c *gin.Context, email, subID, slug string) (setup service.ProfileSetup, ok bool, err error) {
	if len(subID) < minProfileTokenLen {
		return setup, false, nil
	}
	target, err := p.profileService.Resolve(subID, slug)
	if errors.Is(err, service.ErrNoProfile) {
		return setup, false, nil
	}
	// A subId shared with another client resolves to that one, whose profile is not this person's.
	if err != nil || !strings.EqualFold(target.Client.Email, email) {
		return setup, false, err
	}
	basePath := c.GetString("base_path")
	if basePath == "" {
		basePath = "/"
	}
	prefix := p.publicOrigin(c) + basePath + "p/" + subID + "/" + slug + "/"
	mode := func(file, label string) service.ProfileMode {
		profileURL := prefix + file
		name := target.Connection.Name + " (" + label + ")"
		return service.ProfileMode{URL: profileURL, ImportURL: "sing-box://import-remote-profile?url=" + url.QueryEscape(profileURL) + "#" + url.PathEscape(name)}
	}
	return service.ProfileSetup{
		Split:     mode("split.json", "private only"),
		Full:      mode("full.json", "all traffic"),
		VlessLink: p.profileService.Link(target),
	}, true, nil
}

// publicOrigin prefers the configured OIDC redirect URL's origin: the request host is the internal one behind a proxy.
func (p *profileURLs) publicOrigin(c *gin.Context) string {
	if u, err := url.Parse(p.oidcSettingsService.GetEffectiveConfig().RedirectURL); err == nil && u.Scheme != "" && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	scheme := "http"
	if c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + c.Request.Host
}
