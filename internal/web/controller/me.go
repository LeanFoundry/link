package controller

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/util/random"
	"github.com/mhsanaei/3x-ui/v3/internal/web/middleware"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

// MeController serves the self-service My VPN page and its /me API, where a signed-in person manages
// their devices, and the secret profile URLs under /p/.
type MeController struct {
	profileURLs

	inboundService    service.InboundService
	clientService     service.ClientService
	xrayService       service.XrayService
	oidcUserService   panel.OIDCUserService
	settingService    service.SettingService
	connectionService service.ConnectionService
	deviceService     service.DeviceService
}

// minProfileTokenLen keeps guessable subIds from working as secret profile URLs.
const minProfileTokenLen = 16

const (
	msgNoConnection = "No connection is set up yet. Ask an administrator."
	msgNeedsEmail   = "Sign in with your email address to add devices."
	msgNoLimit      = "The device limit could not be read, so no device can be added."
)

type portalProfile struct {
	Email       string             `json:"email"`
	DisplayName string             `json:"displayName"`
	IsAdmin     bool               `json:"isAdmin"`
	DeviceLimit int                `json:"deviceLimit"`
	AddBlocked  string             `json:"addBlocked"`
	Ranges      []string           `json:"ranges"`
	DNSServer   string             `json:"dnsServer"`
	Connections []portalConnection `json:"connections"`
	Devices     []portalDevice     `json:"devices"`
}

type portalConnection struct {
	Name string               `json:"name"`
	Slug string               `json:"slug"`
	Type model.ConnectionType `json:"type"`
}

type portalDevice struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	Status        string `json:"status"`
	Online        bool   `json:"online"`
	LastSeen      int64  `json:"lastSeen"`
	Up            int64  `json:"up"`
	Down          int64  `json:"down"`
	Total         int64  `json:"total"`
	ExpiryTime    int64  `json:"expiryTime"`
	CanRemove     bool   `json:"canRemove"`
	RemoveBlocked string `json:"removeBlocked"`
	// Setup is keyed by connection slug and lacks the connections the device cannot use.
	Setup map[string]service.ProfileSetup `json:"setup"`
}

func NewMeController(g *gin.RouterGroup) *MeController {
	m := &MeController{}
	m.initRouter(g)
	return m
}

func (m *MeController) initRouter(g *gin.RouterGroup) {
	g.GET("/me", m.oldPage)
	g.GET("/panel/my-vpn", m.page)
	g.GET("/me/api/profile", m.profile)
	g.GET("/me/api/qr", m.qr)
	writes := g.Group("/me/api/devices", m.requireIdentity, middleware.CSRFMiddleware(getRemoteIp))
	writes.POST("", m.addDevice)
	writes.POST("/:id/rename", m.renameDevice)
	writes.POST("/:id/remove", m.removeDevice)
	g.GET("/p/:token/singbox.json", m.profileByToken(service.VPNModeSplit))
	g.GET("/p/:token/:slug/split.json", m.profileByToken(service.VPNModeSplit))
	g.GET("/p/:token/:slug/full.json", m.profileByToken(service.VPNModeFull))
}

// requireIdentity answers before the CSRF check, so an ended session reads as 401.
func (m *MeController) requireIdentity(c *gin.Context) {
	if _, _, _, ok := m.currentIdentity(c); !ok {
		pureJsonMsg(c, http.StatusUnauthorized, false, "Authentication required")
		c.Abort()
	}
}

func (m *MeController) currentIdentity(c *gin.Context) (email, displayName string, isAdmin bool, ok bool) {
	oidcEmail, oidcName := session.GetOIDCIdentity(c)
	panelUser := session.GetLoginUser(c)
	if oidcEmail != "" {
		granted, err := session.OIDCAccessGranted(c)
		if err != nil {
			logger.Warning("me: SSO settings could not be read, request refused:", err)
			return "", "", false, false
		}
		if !granted {
			if err := session.ClearOIDCLogin(c); err != nil {
				logger.Warning("me: failed to drop revoked OIDC session:", err)
			}
			return "", "", false, false
		}
		isAdmin = panelUser != nil
		if u, err := m.oidcUserService.GetByEmail(oidcEmail); err == nil && u != nil {
			isAdmin = u.IsAdmin
			if oidcName == "" {
				oidcName = u.DisplayName
			}
		}
		return strings.ToLower(strings.TrimSpace(oidcEmail)), oidcName, isAdmin, true
	}
	if panelUser != nil {
		return strings.ToLower(strings.TrimSpace(panelUser.Username)), panelUser.Username, true, true
	}
	return "", "", false, false
}

// page serves the panel shell to anyone signed in; the panel's own pages need an administrator.
func (m *MeController) page(c *gin.Context) {
	if m.redirectVisitor(c) {
		return
	}
	serveDistPage(c, "index.html")
}

// oldPage keeps the portal's first address working.
func (m *MeController) oldPage(c *gin.Context) {
	if m.redirectVisitor(c) {
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Redirect(http.StatusFound, normalizeWebBasePath(c.GetString("base_path"))+"panel/my-vpn")
}

func (m *MeController) redirectVisitor(c *gin.Context) bool {
	if _, _, _, ok := m.currentIdentity(c); ok {
		return false
	}
	target := normalizeWebBasePath(c.GetString("base_path"))
	if cfg := m.oidcSettingsService.GetEffectiveConfig(); cfg.IsConfigured() {
		target += "auth/oidc/login"
	}
	c.Header("Cache-Control", "no-store")
	c.Redirect(http.StatusFound, target)
	return true
}

func (m *MeController) profile(c *gin.Context) {
	email, displayName, isAdmin, ok := m.currentIdentity(c)
	if !ok {
		pureJsonMsg(c, http.StatusUnauthorized, false, "Authentication required")
		return
	}
	view, err := m.portalView(c, email)
	if err != nil {
		logger.Warning("me profile failed:", err)
		pureJsonMsg(c, http.StatusInternalServerError, false, "Could not load your devices.")
		return
	}
	view.Email, view.DisplayName, view.IsAdmin = email, displayName, isAdmin
	c.Header("Cache-Control", "no-store")
	jsonObj(c, view, nil)
}

func (m *MeController) portalView(c *gin.Context, email string) (portalProfile, error) {
	view := portalProfile{Connections: []portalConnection{}, Devices: []portalDevice{}}
	if err := m.EnsureUserClient(email); err != nil {
		return view, err
	}
	var err error
	if view.Ranges, err = m.settingService.GetVPNRanges(); err != nil {
		return view, err
	}
	if view.DNSServer, err = m.settingService.GetVPNDNSServer(); err != nil {
		return view, err
	}
	connections, err := m.connectionService.List()
	if err != nil {
		return view, err
	}
	for _, conn := range connections {
		if conn.Enabled {
			view.Connections = append(view.Connections, portalConnection{Name: conn.Name, Slug: conn.Slug, Type: conn.Type})
		}
	}
	owned, err := m.deviceService.List(email)
	if err != nil {
		return view, err
	}
	if view.DeviceLimit, view.AddBlocked, err = m.addBlocked(email, owned); err != nil {
		return view, err
	}
	online := m.inboundService.GetOnlineClients()
	for _, d := range owned {
		device, err := m.portalDeviceOf(c, owned, d, view.Connections)
		if err != nil {
			return view, err
		}
		device.Online = slices.Contains(online, d.Client.Email)
		view.Devices = append(view.Devices, device)
	}
	return view, nil
}

func (m *MeController) addBlocked(email string, owned []service.OwnedDevice) (limit int, reason string, err error) {
	if !strings.Contains(email, "@") {
		return 0, msgNeedsEmail, nil
	}
	limit, err = m.settingService.GetDeviceLimit()
	if err != nil {
		logger.Warning("me: device limit unreadable:", err)
		return 0, msgNoLimit, nil
	}
	if refusal := service.AddRefusal(owned, limit); refusal != nil {
		_, reason = deviceError(refusal)
		return limit, reason, nil
	}
	inboundIDs, err := m.deviceInboundIDs()
	if err == nil && len(inboundIDs) == 0 {
		reason = msgNoConnection
	}
	return limit, reason, err
}

func (m *MeController) portalDeviceOf(c *gin.Context, owned []service.OwnedDevice, d service.OwnedDevice, connections []portalConnection) (portalDevice, error) {
	device := portalDevice{
		ID: d.Device.Id, Name: d.Device.Name, Total: d.Client.TotalGB, ExpiryTime: d.Client.ExpiryTime,
		CanRemove: true, Setup: map[string]service.ProfileSetup{},
	}
	if refusal := service.RemoveRefusal(owned, d.Client.Id); refusal != nil {
		device.CanRemove = false
		_, device.RemoveBlocked = deviceError(refusal)
	}
	traffic, err := m.inboundService.GetClientTrafficByEmail(d.Client.Email)
	if err != nil {
		return device, err
	}
	if traffic != nil {
		device.Up, device.Down, device.LastSeen = traffic.Up, traffic.Down, traffic.LastOnline
		if traffic.Total > 0 {
			device.Total = traffic.Total
		}
		if traffic.ExpiryTime != 0 {
			device.ExpiryTime = traffic.ExpiryTime
		}
	}
	if device.Status, err = service.DeviceStatus(d); err != nil || device.Status != "active" {
		return device, err
	}
	subID, err := m.ensureSubID(d.Client.Email)
	if err != nil {
		return device, err
	}
	for _, conn := range connections {
		setup, ok, err := m.setupOf(c, d.Client.Email, subID, conn.Slug)
		if err != nil {
			return device, err
		}
		if ok {
			device.Setup[conn.Slug] = setup
		}
	}
	return device, nil
}

// qr encodes the sing-box import link of one of the person's devices.
func (m *MeController) qr(c *gin.Context) {
	email, _, _, ok := m.currentIdentity(c)
	if !ok {
		c.Status(http.StatusUnauthorized)
		return
	}
	owned, err := m.deviceService.List(email)
	if err != nil {
		logger.Warning("me: device lookup failed:", err)
		c.Status(http.StatusInternalServerError)
		return
	}
	i := slices.IndexFunc(owned, func(d service.OwnedDevice) bool { return strconv.Itoa(d.Device.Id) == c.Query("device") })
	mode := service.VPNMode(c.Query("mode"))
	if i < 0 || c.Query("connection") == "" || mode != service.VPNModeSplit && mode != service.VPNModeFull {
		c.Status(http.StatusNotFound)
		return
	}
	setup, ok, err := m.setupOf(c, owned[i].Client.Email, owned[i].Client.SubID, c.Query("connection"))
	if err != nil {
		logger.Warning("me: profile lookup failed:", err)
		c.Status(http.StatusInternalServerError)
		return
	}
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	link := setup.Split.ImportURL
	if mode == service.VPNModeFull {
		link = setup.Full.ImportURL
	}
	png, err := qrcode.Encode(link, qrcode.Medium, 256)
	if err != nil {
		c.Status(http.StatusInternalServerError)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "image/png", png)
}

type deviceNameRequest struct {
	Name string `json:"name"`
}

func (m *MeController) addDevice(c *gin.Context) {
	email, _, _, _ := m.currentIdentity(c)
	if !strings.Contains(email, "@") {
		pureJsonMsg(c, http.StatusForbidden, false, msgNeedsEmail)
		return
	}
	var req deviceNameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeDeviceError(c, service.ErrDeviceName)
		return
	}
	limit, err := m.settingService.GetDeviceLimit()
	if err != nil {
		logger.Warning("me: device limit unreadable:", err)
		pureJsonMsg(c, http.StatusInternalServerError, false, msgNoLimit)
		return
	}
	inboundIDs, err := m.deviceInboundIDs()
	if err != nil {
		writeDeviceError(c, err)
		return
	}
	if len(inboundIDs) == 0 {
		pureJsonMsg(c, http.StatusConflict, false, msgNoConnection)
		return
	}
	device, needRestart, err := m.deviceService.Add(&m.inboundService, email, req.Name, limit, inboundIDs)
	if needRestart {
		m.xrayService.SetToNeedRestart()
	}
	if err != nil {
		writeDeviceError(c, err)
		return
	}
	jsonObj(c, gin.H{"id": device.Id}, nil)
}

func (m *MeController) renameDevice(c *gin.Context) {
	email, _, _, _ := m.currentIdentity(c)
	var req deviceNameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeDeviceError(c, service.ErrDeviceName)
		return
	}
	// An unparsable id is 0, which no device has.
	id, _ := strconv.Atoi(c.Param("id"))
	if err := m.deviceService.Rename(email, id, req.Name); err != nil {
		writeDeviceError(c, err)
		return
	}
	jsonObj(c, nil, nil)
}

func (m *MeController) removeDevice(c *gin.Context) {
	email, _, _, _ := m.currentIdentity(c)
	id, _ := strconv.Atoi(c.Param("id"))
	needRestart, err := m.deviceService.Remove(&m.inboundService, email, id)
	if needRestart {
		m.xrayService.SetToNeedRestart()
	}
	if err != nil {
		writeDeviceError(c, err)
		return
	}
	owned, err := m.deviceService.List(email)
	if err != nil {
		writeDeviceError(c, err)
		return
	}
	newOnNextVisit := len(owned) == 0 && strings.Contains(email, "@") && m.oidcSettingsService.GetEffectiveConfig().AutoCreateClient
	jsonObj(c, gin.H{"remaining": len(owned), "newOnNextVisit": newOnNextVisit}, nil)
}

// deviceError is the status and the words a person sees for a refused device change.
func deviceError(err error) (int, string) {
	switch {
	case errors.Is(err, service.ErrDeviceNotFound):
		return http.StatusNotFound, "That device no longer exists."
	case errors.Is(err, service.ErrDeviceName):
		return http.StatusBadRequest, "Use 1 to 40 characters for the name."
	case errors.Is(err, service.ErrDeviceLimit):
		return http.StatusConflict, "You have reached the device limit. Remove a device to add another."
	case errors.Is(err, service.ErrDeviceDisabled):
		return http.StatusForbidden, "An administrator has turned off one of your devices, so you can't add or remove devices."
	case errors.Is(err, service.ErrDeviceExpired):
		return http.StatusForbidden, "One of your devices has expired, so you can't add or remove devices. Ask an administrator."
	case errors.Is(err, service.ErrDeviceOverQuota):
		return http.StatusForbidden, "One of your devices is out of traffic, so you can't add or remove devices. Ask an administrator."
	case errors.Is(err, service.ErrDeviceHasLimits):
		return http.StatusForbidden, "Only an administrator can remove this device, because its limits would be lost."
	}
	return http.StatusInternalServerError, "Something went wrong. Try again."
}

func writeDeviceError(c *gin.Context, err error) {
	status, msg := deviceError(err)
	if status == http.StatusInternalServerError {
		logger.Warning("me: device change failed:", err)
	}
	pureJsonMsg(c, status, false, msg)
}

// profileByToken serves the profiles behind the secret URLs; the client's subId is the credential.
func (m *MeController) profileByToken(mode service.VPNMode) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Referrer-Policy", "no-referrer")
		token := c.Param("token")
		if len(token) < minProfileTokenLen {
			c.Status(http.StatusNotFound)
			return
		}
		var target service.ProfileTarget
		var err error
		if slug := c.Param("slug"); slug != "" {
			target, err = m.profileService.Resolve(token, slug)
		} else {
			target, err = m.profileService.ResolveDefault(token, requestPublicHost(c))
		}
		if err != nil {
			if !errors.Is(err, service.ErrNoProfile) {
				logger.Warning("me: profile lookup failed:", err)
			}
			c.Status(http.StatusNotFound)
			return
		}
		raw, err := m.profileService.Build(target, mode)
		if err != nil {
			logger.Warning("me: profile build failed:", err)
			c.Status(http.StatusInternalServerError)
			return
		}
		writeProfile(c, raw, target.Client.Email)
	}
}

func requestPublicHost(c *gin.Context) string {
	h, _, err := net.SplitHostPort(c.Request.Host)
	if err != nil {
		h = strings.Trim(c.Request.Host, "[]")
	}
	if h == "" {
		return "localhost"
	}
	return h
}

func writeProfile(c *gin.Context, raw []byte, email string) {
	safeName := strings.NewReplacer("@", "-", ".", "-", "/", "-", " ", "-").Replace(email)
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="vpn-%s.json"`, safeName))
	c.Data(http.StatusOK, "application/json; charset=utf-8", raw)
}

// ensureSubID gives the user's client record a subId when it has none and returns it.
func (m *MeController) ensureSubID(email string) (string, error) {
	rec, err := m.clientService.GetRecordByEmail(nil, email)
	if err != nil {
		return "", err
	}
	if rec.SubID != "" {
		return rec.SubID, nil
	}
	updated := *rec.ToClient()
	updated.SubID = random.NumLower(minProfileTokenLen)
	needRestart, err := m.clientService.UpdateByEmail(&m.inboundService, rec.Email, updated)
	if needRestart {
		m.xrayService.SetToNeedRestart()
	}
	if err != nil {
		return "", err
	}
	return updated.SubID, nil
}

// EnsureUserClient gives a person without devices one: their existing client, or a new
// one when XUI_OIDC_AUTO_CREATE_CLIENT is enabled and email is an address.
func (m *MeController) EnsureUserClient(email string) error {
	owner := strings.ToLower(strings.TrimSpace(email))
	if owner == "" {
		return nil
	}
	inboundIDs, err := m.deviceInboundIDs()
	if err != nil {
		return err
	}
	create := strings.Contains(owner, "@") && m.oidcSettingsService.GetEffectiveConfig().AutoCreateClient
	needRestart, err := m.deviceService.EnsureFirst(&m.inboundService, owner, create, inboundIDs)
	if needRestart {
		m.xrayService.SetToNeedRestart()
	}
	return err
}

// deviceInboundIDs are the inbounds a new device joins: every connection's, else the default one.
func (m *MeController) deviceInboundIDs() ([]int, error) {
	connections, err := m.connectionService.List()
	if err != nil {
		return nil, err
	}
	var ids []int
	for _, conn := range connections {
		ids = append(ids, conn.InboundId)
	}
	if len(ids) > 0 {
		slices.Sort(ids)
		return slices.Compact(ids), nil
	}
	inbounds, err := m.inboundService.GetAllInbounds()
	if err != nil {
		return nil, err
	}
	if target := pickDefaultInbound(inbounds, m.oidcSettingsService.GetEffectiveConfig().DefaultInboundRemark); target != nil {
		return []int{target.Id}, nil
	}
	return nil, nil
}

func pickDefaultInbound(inbounds []*model.Inbound, remark string) *model.Inbound {
	if remark != "" {
		for _, ib := range inbounds {
			if ib.Enable && strings.EqualFold(strings.TrimSpace(ib.Remark), remark) && supportsAutoClient(ib.Protocol) {
				return ib
			}
		}
	}
	for _, ib := range inbounds {
		if ib.Enable && ib.Protocol == model.VLESS {
			return ib
		}
	}
	for _, ib := range inbounds {
		if ib.Enable && supportsAutoClient(ib.Protocol) {
			return ib
		}
	}
	return nil
}

func supportsAutoClient(p model.Protocol) bool {
	return p == model.VLESS
}
