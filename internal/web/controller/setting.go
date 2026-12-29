package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/util/crypto"
	"github.com/mhsanaei/3x-ui/v3/internal/web/entity"
	"github.com/mhsanaei/3x-ui/v3/internal/web/middleware"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"

	"github.com/gin-gonic/gin"
)

// updateUserForm represents the form for updating user credentials.
type updateUserForm struct {
	OldUsername   string `json:"oldUsername" form:"oldUsername"`
	OldPassword   string `json:"oldPassword" form:"oldPassword"`
	NewUsername   string `json:"newUsername" form:"newUsername"`
	NewPassword   string `json:"newPassword" form:"newPassword"`
	TwoFactorCode string `json:"twoFactorCode" form:"twoFactorCode"`
}

// updateSettingForm carries the persisted settings plus request-scoped fields
// that must never land in the settings table: the 2FA confirmation code and
// the explicit clear flags for redacted secrets (a blank secret alone means
// "unchanged", so clearing needs its own signal — see #5724).
type updateSettingForm struct {
	entity.AllSetting
	TwoFactorCode string `json:"twoFactorCode" form:"twoFactorCode"`
}

type validateRegexForm struct {
	Regex string `json:"regex" form:"regex"`
}

// SettingController handles settings and user management operations.
type SettingController struct {
	settingService      service.SettingService
	userService         panel.UserService
	panelService        panel.PanelService
	oidcUserService     panel.OIDCUserService
	oidcSettingsService panel.OIDCSettingsService
	xrayService         service.XrayService
}

// NewSettingController creates a new SettingController and initializes its routes.
func NewSettingController(g *gin.RouterGroup) *SettingController {
	a := &SettingController{}
	a.initRouter(g)
	return a
}

// initRouter sets up the routes for settings management.
func (a *SettingController) initRouter(g *gin.RouterGroup) {
	g = g.Group("/setting")

	g.POST("/all", a.getAllSetting)
	g.POST("/defaultSettings", a.getDefaultSettings)
	g.POST("/factoryDefaults", a.getFactoryDefaults)
	g.POST("/update", a.updateSetting)
	g.POST("/validateRegex", a.validateRegex)
	g.POST("/updateUser", a.updateUser)
	g.POST("/restartPanel", a.restartPanel)
	g.GET("/getDefaultJsonConfig", a.getDefaultXrayConfig)
	g.GET("/oidcConfig", a.getOIDCConfig)
	g.POST("/oidcConfig", a.saveOIDCConfig)
	g.GET("/oidcUsers", a.listOIDCUsers)
	g.POST("/oidcUsers/add", a.addOIDCUser)
	g.POST("/oidcUsers/setAdmin/:id", a.setOIDCUserAdmin)
	g.POST("/oidcUsers/delete/:id", a.deleteOIDCUser)
}

func (a *SettingController) validateRegex(c *gin.Context) {
	form := &validateRegexForm{}
	if err := c.ShouldBind(form); err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	if err := service.ValidateRegex(form.Regex); err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	pureJsonMsg(c, http.StatusOK, true, "")
}

// getAllSetting retrieves all current settings as the browser-safe view:
// secret values are redacted and surfaced as has* presence flags instead.
func (a *SettingController) getAllSetting(c *gin.Context) {
	allSetting, err := a.settingService.GetAllSettingView()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.settings.toasts.getSettings"), err)
		return
	}
	jsonObj(c, allSetting, nil)
}

// getDefaultSettings retrieves the default settings based on the host.
func (a *SettingController) getDefaultSettings(c *gin.Context) {
	result, err := a.settingService.GetDefaultSettings()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.settings.toasts.getSettings"), err)
		return
	}
	jsonObj(c, result, nil)
}

func (a *SettingController) getFactoryDefaults(c *gin.Context) {
	jsonObj(c, a.settingService.GetFactoryDefaults(), nil)
}

// updateSetting updates all settings with the provided data.
func (a *SettingController) updateSetting(c *gin.Context) {
	form, ok := middleware.BindAndValidate[updateSettingForm](c)
	if !ok {
		return
	}
	allSetting := &form.AllSetting
	oldTwoFactor, twoFactorErr := a.settingService.GetTwoFactorEnable()
	if twoFactorErr == nil && oldTwoFactor {
		// Rebinding the authenticator is the same class of change as turning 2FA
		// off, so both need a current code. Blank still means "unchanged".
		submittedToken := strings.TrimSpace(allSetting.TwoFactorToken)
		storedToken, _ := a.settingService.GetTwoFactorToken()
		if !allSetting.TwoFactorEnable || (submittedToken != "" && submittedToken != storedToken) {
			if err := a.settingService.VerifyTwoFactorCode(form.TwoFactorCode); err != nil {
				jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
				return
			}
		}
	}
	oldEgress := a.egressSettings()
	err := a.settingService.UpdateAllSetting(allSetting)
	// These are built into the Xray config, which only a restart reloads.
	if err == nil && oldEgress != a.egressSettings() {
		a.xrayService.SetToNeedRestart()
	}
	if err == nil && twoFactorErr == nil && !oldTwoFactor && allSetting.TwoFactorEnable {
		if bumpErr := a.userService.BumpLoginEpoch(); bumpErr != nil {
			err = bumpErr
		}
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsg(c, I18nWeb(c, "pages.settings.toasts.modifySettings"), nil)
}

// egressSettings is the stored state the Xray config's private range rules come from.
func (a *SettingController) egressSettings() [3]string {
	mode, _ := a.settingService.GetVPNRangeMode()
	ranges, _ := a.settingService.GetVPNRanges()
	dns, _ := a.settingService.GetVPNDNSServer()
	return [3]string{mode, strings.Join(ranges, ","), dns}
}

// updateUser updates the current user's username and password.
func (a *SettingController) updateUser(c *gin.Context) {
	form := &updateUserForm{}
	err := c.ShouldBind(form)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.settings.toasts.modifySettings"), err)
		return
	}
	user := session.GetLoginUser(c)
	if user.Username != form.OldUsername || !crypto.CheckPasswordHash(user.Password, form.OldPassword) {
		jsonMsg(c, I18nWeb(c, "pages.settings.toasts.modifyUserError"), errors.New(I18nWeb(c, "pages.settings.toasts.originalUserPassIncorrect")))
		return
	}
	if form.NewUsername == "" || form.NewPassword == "" {
		jsonMsg(c, I18nWeb(c, "pages.settings.toasts.modifyUserError"), errors.New(I18nWeb(c, "pages.settings.toasts.userPassMustBeNotEmpty")))
		return
	}
	if err := a.settingService.VerifyTwoFactorCode(form.TwoFactorCode); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.settings.toasts.modifyUserError"), err)
		return
	}
	err = a.userService.UpdateUser(user.Id, form.NewUsername, form.NewPassword)
	var warning any
	if err == nil {
		user.Username = form.NewUsername
		user.Password, _ = crypto.HashPasswordAsBcrypt(form.NewPassword)
		if saveErr := session.SetLoginUser(c, user); saveErr != nil {
			err = saveErr
		}
		fromEnv, renameErr := a.oidcSettingsService.RenameAdminUsername(form.OldUsername, form.NewUsername)
		if renameErr != nil {
			err = renameErr
		}
		if fromEnv {
			logger.Warningf("XUI_OIDC_ADMIN_USERNAME still names %q; set it to %q or SSO administrator login fails", form.OldUsername, form.NewUsername)
			warning = I18nWeb(c, "pages.settings.toasts.oidcAdminUsernameFromEnv")
		}
	}
	jsonMsgObj(c, I18nWeb(c, "pages.settings.toasts.modifyUser"), warning, err)
}

// restartPanel restarts the panel service after a delay.
func (a *SettingController) restartPanel(c *gin.Context) {
	err := a.panelService.RestartPanel(time.Second * 3)
	jsonMsg(c, I18nWeb(c, "pages.settings.restartPanelSuccess"), err)
}

// getDefaultXrayConfig retrieves the default Xray configuration.
func (a *SettingController) getDefaultXrayConfig(c *gin.Context) {
	defaultJsonConfig, err := a.settingService.GetDefaultXrayConfig()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.settings.toasts.getSettings"), err)
		return
	}
	jsonObj(c, defaultJsonConfig, nil)
}

func (a *SettingController) getOIDCConfig(c *gin.Context) {
	jsonObj(c, a.oidcSettingsService.GetRedacted(), nil)
}

func (a *SettingController) saveOIDCConfig(c *gin.Context) {
	var dto panel.OIDCSettingsDTO
	if err := c.ShouldBind(&dto); err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	saved, err := a.oidcSettingsService.Save(dto)
	if err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	jsonObj(c, saved, nil)
}

func (a *SettingController) listOIDCUsers(c *gin.Context) {
	cfg := a.oidcSettingsService.GetEffectiveConfig()
	users, err := a.oidcUserService.List(cfg.AdminEmails)
	jsonObj(c, users, err)
}

func (a *SettingController) addOIDCUser(c *gin.Context) {
	var form struct {
		Email       string `json:"email" form:"email"`
		DisplayName string `json:"displayName" form:"displayName"`
		IsAdmin     bool   `json:"isAdmin" form:"isAdmin"`
	}
	if err := c.ShouldBind(&form); err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	u, err := a.oidcUserService.Add(form.Email, form.DisplayName, form.IsAdmin)
	jsonObj(c, u, err)
}

func (a *SettingController) setOIDCUserAdmin(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		pureJsonMsg(c, http.StatusOK, false, "invalid user id")
		return
	}
	var form struct {
		IsAdmin bool `json:"isAdmin" form:"isAdmin"`
	}
	if err := c.ShouldBind(&form); err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	u, err := a.oidcUserService.SetAdmin(id, form.IsAdmin)
	jsonObj(c, u, err)
}

func (a *SettingController) deleteOIDCUser(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		pureJsonMsg(c, http.StatusOK, false, "invalid user id")
		return
	}
	cfg := a.oidcSettingsService.GetEffectiveConfig()
	if err := a.oidcUserService.Delete(id, cfg.AdminEmails); err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	pureJsonMsg(c, http.StatusOK, true, "OIDC user deleted")
}
