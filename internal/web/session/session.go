package session

import (
	"encoding/gob"
	"net/http"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

const (
	loginUserKey      = "LOGIN_USER"
	loginEpochKey     = "LOGIN_EPOCH"
	oidcEmailKey      = "OIDC_EMAIL"
	oidcNameKey       = "OIDC_NAME"
	oidcSubjectKey    = "OIDC_SUBJECT"
	oidcVerifiedKey   = "OIDC_EMAIL_VERIFIED"
	sessionCookieName = "3x-ui"
)

func init() {
	gob.Register(model.User{})
}

func SetLoginUser(c *gin.Context, user *model.User) error {
	if user == nil {
		return nil
	}
	s := sessions.Default(c)
	s.Set(loginUserKey, user.Id)
	s.Set(loginEpochKey, user.LoginEpoch)
	return s.Save()
}

// ClearLoginUser drops admin panel login keys while preserving any OIDC identity.
func ClearLoginUser(c *gin.Context) error {
	s := sessions.Default(c)
	s.Delete(loginUserKey)
	s.Delete(loginEpochKey)
	return s.Save()
}

// SetOIDCIdentity records the authenticated OIDC identity and display name in the session.
func SetOIDCIdentity(c *gin.Context, email, displayName, subject string, emailVerified bool) error {
	s := sessions.Default(c)
	s.Set(oidcEmailKey, email)
	s.Set(oidcNameKey, displayName)
	s.Set(oidcSubjectKey, subject)
	s.Set(oidcVerifiedKey, emailVerified)
	return s.Save()
}

// GetOIDCClaims returns what the access policy needs; ok is false for sessions that predate it.
func GetOIDCClaims(c *gin.Context) (subject string, emailVerified, ok bool) {
	s := sessions.Default(c)
	subject, hasSubject := s.Get(oidcSubjectKey).(string)
	emailVerified, hasVerified := s.Get(oidcVerifiedKey).(bool)
	return subject, emailVerified, hasSubject && hasVerified
}

// OIDCAccessGranted reports whether the current SSO settings still admit this session's
// identity. Sessions that predate the stored claims have to sign in again.
func OIDCAccessGranted(c *gin.Context) (bool, error) {
	email, _ := GetOIDCIdentity(c)
	subject, verified, ok := GetOIDCClaims(c)
	if !ok {
		return false, nil
	}
	return (&panel.OIDCSettingsService{}).AccessGranted(subject, email, verified)
}

// ClearOIDCLogin drops the OIDC identity and the panel login it granted.
func ClearOIDCLogin(c *gin.Context) error {
	s := sessions.Default(c)
	for _, key := range []string{oidcEmailKey, oidcNameKey, oidcSubjectKey, oidcVerifiedKey, loginUserKey, loginEpochKey} {
		s.Delete(key)
	}
	return s.Save()
}

// GetOIDCIdentity returns the authenticated OIDC email and display name from the session.
func GetOIDCIdentity(c *gin.Context) (email string, displayName string) {
	s := sessions.Default(c)
	email, _ = s.Get(oidcEmailKey).(string)
	displayName, _ = s.Get(oidcNameKey).(string)
	return email, displayName
}

func GetLoginUser(c *gin.Context) *model.User {
	s := sessions.Default(c)
	obj := s.Get(loginUserKey)
	if obj == nil {
		return nil
	}
	userID, ok := sessionUserID(obj)
	if !ok {
		s.Delete(loginUserKey)
		s.Delete(loginEpochKey)
		if err := s.Save(); err != nil {
			logger.Warning("session: failed to drop stale user payload:", err)
		}
		return nil
	}
	if legacyUserID, ok := legacySessionUserID(obj); ok {
		s.Set(loginUserKey, legacyUserID)
		if err := s.Save(); err != nil {
			logger.Warning("session: failed to migrate legacy user payload:", err)
		}
	}
	user, err := getUserByID(userID)
	if err != nil {
		logger.Warning("session: failed to load user:", err)
		if !database.IsNotFound(err) {
			return nil
		}
		s.Delete(loginUserKey)
		s.Delete(loginEpochKey)
		if saveErr := s.Save(); saveErr != nil {
			logger.Warning("session: failed to drop missing user:", saveErr)
		}
		return nil
	}
	if !sessionEpochMatches(s.Get(loginEpochKey), user.LoginEpoch) {
		s.Delete(loginUserKey)
		s.Delete(loginEpochKey)
		if saveErr := s.Save(); saveErr != nil {
			logger.Warning("session: failed to drop stale epoch:", saveErr)
		}
		return nil
	}
	// If this admin session originated from OIDC, verify the user still has access and the admin role.
	if oidcEmail, _ := s.Get(oidcEmailKey).(string); oidcEmail != "" {
		allowed, err := OIDCAccessGranted(c)
		if err == nil && allowed {
			allowed, err = oidcEmailIsAdmin(oidcEmail)
		}
		if err != nil {
			logger.Warning("session: failed to check the OIDC admin access:", err)
			return nil
		}
		if !allowed {
			s.Delete(loginUserKey)
			s.Delete(loginEpochKey)
			if saveErr := s.Save(); saveErr != nil {
				logger.Warning("session: failed to drop revoked OIDC admin:", saveErr)
			}
			return nil
		}
	}
	return user
}

// LoginRevalidator returns a re-check of this request's login for long-lived connections,
// or nil when the request is not logged in.
func LoginRevalidator(c *gin.Context) func() bool {
	user := GetLoginUser(c)
	if user == nil {
		return nil
	}
	oidcEmail, _ := GetOIDCIdentity(c)
	subject, verified, _ := GetOIDCClaims(c)
	return func() bool {
		current, err := getUserByID(user.Id)
		if err != nil || current.LoginEpoch != user.LoginEpoch {
			return false
		}
		if oidcEmail == "" {
			return true
		}
		granted, err := (&panel.OIDCSettingsService{}).AccessGranted(subject, oidcEmail, verified)
		if err != nil || !granted {
			return false
		}
		isAdmin, err := oidcEmailIsAdmin(oidcEmail)
		return err == nil && isAdmin
	}
}

func sessionEpochMatches(cookieVal any, userEpoch int64) bool {
	var got int64
	switch v := cookieVal.(type) {
	case nil:
	case int64:
		got = v
	case int:
		got = int64(v)
	case int32:
		got = int64(v)
	case float64:
		got = int64(v)
	default:
		return false
	}
	return got == userEpoch
}

func IsLogin(c *gin.Context) bool {
	return GetLoginUser(c) != nil
}

func sessionUserID(obj any) (int, bool) {
	switch v := obj.(type) {
	case int:
		return v, v > 0
	case int64:
		return int(v), v > 0
	case int32:
		return int(v), v > 0
	case float64:
		id := int(v)
		return id, v == float64(id) && id > 0
	case model.User:
		return v.Id, v.Id > 0
	case *model.User:
		if v == nil {
			return 0, false
		}
		return v.Id, v.Id > 0
	default:
		return 0, false
	}
}

func legacySessionUserID(obj any) (int, bool) {
	switch v := obj.(type) {
	case model.User:
		return v.Id, v.Id > 0
	case *model.User:
		if v == nil {
			return 0, false
		}
		return v.Id, v.Id > 0
	default:
		return 0, false
	}
}

func getUserByID(id int) (*model.User, error) {
	db := database.GetDB()
	if db == nil {
		return nil, http.ErrServerClosed
	}
	user := &model.User{}
	if err := db.Model(model.User{}).Where("id = ?", id).First(user).Error; err != nil {
		return nil, err
	}
	return user, nil
}

func oidcEmailIsAdmin(email string) (bool, error) {
	db := database.GetDB()
	if db == nil {
		return false, http.ErrServerClosed
	}
	var u model.OIDCUser
	err := db.Where("email = ?", email).First(&u).Error
	if database.IsNotFound(err) {
		return false, nil
	}
	return u.IsAdmin, err
}

func ClearSession(c *gin.Context) error {
	s := sessions.Default(c)
	s.Clear()
	cookiePath := c.GetString("base_path")
	if cookiePath == "" {
		cookiePath = "/"
	}
	secure := c.Request.TLS != nil
	s.Options(sessions.Options{
		Path:     cookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
	if err := s.Save(); err != nil {
		return err
	}
	if cookiePath != "/" {
		http.SetCookie(c.Writer, &http.Cookie{
			Name:     sessionCookieName,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			Expires:  time.Unix(0, 0),
			HttpOnly: true,
			Secure:   secure,
			SameSite: http.SameSiteLaxMode,
		})
	}
	return nil
}
