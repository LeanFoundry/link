package panel

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// OIDCUserService manages OIDC user records and their admin/normal role assignments.
type OIDCUserService struct{}

func normalizeOIDCEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// EnsureBootstrapAdmins seeds configured bootstrap admin emails into oidc_users if absent.
func (s *OIDCUserService) EnsureBootstrapAdmins(emails []string) error {
	db := database.GetDB()
	if db == nil || len(emails) == 0 {
		return nil
	}
	now := time.Now().Unix()
	for _, raw := range emails {
		email := normalizeOIDCEmail(raw)
		if email == "" {
			continue
		}
		var existing model.OIDCUser
		err := db.Where("email = ?", email).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			u := model.OIDCUser{
				Email:     email,
				IsAdmin:   true,
				CreatedAt: now,
			}
			if createErr := db.Create(&u).Error; createErr != nil {
				return createErr
			}
		} else if err != nil {
			return err
		}
	}
	return nil
}

// UpsertLogin records a successful OIDC sign-in and returns the user's current role record.
// Existing rows keep their persisted IsAdmin flag so UI toggles survive across logins.
func (s *OIDCUserService) UpsertLogin(subject, email, displayName string, bootstrapAdmins []string) (*model.OIDCUser, error) {
	db := database.GetDB()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	normEmail := normalizeOIDCEmail(email)
	if normEmail == "" {
		return nil, errors.New("email is required")
	}

	_ = s.EnsureBootstrapAdmins(bootstrapAdmins)

	now := time.Now().Unix()
	var u model.OIDCUser
	err := db.Where("email = ?", normEmail).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		isAdmin := false
		for _, a := range bootstrapAdmins {
			if normalizeOIDCEmail(a) == normEmail {
				isAdmin = true
				break
			}
		}
		u = model.OIDCUser{
			Email:       normEmail,
			Subject:     strings.TrimSpace(subject),
			DisplayName: strings.TrimSpace(displayName),
			IsAdmin:     isAdmin,
			LastLogin:   now,
			CreatedAt:   now,
		}
		if err := db.Create(&u).Error; err != nil {
			return nil, err
		}
		return &u, nil
	}
	if err != nil {
		return nil, err
	}

	updates := map[string]any{
		"last_login": now,
	}
	if s := strings.TrimSpace(subject); s != "" {
		updates["subject"] = s
		u.Subject = s
	}
	if dn := strings.TrimSpace(displayName); dn != "" {
		updates["display_name"] = dn
		u.DisplayName = dn
	}
	u.LastLogin = now
	if err := db.Model(&u).Updates(updates).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// List returns all OIDC users ordered with admins first, seeding bootstrap admins if missing.
func (s *OIDCUserService) List(bootstrapAdmins []string) ([]model.OIDCUser, error) {
	db := database.GetDB()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	if err := s.EnsureBootstrapAdmins(bootstrapAdmins); err != nil {
		return nil, err
	}
	var users []model.OIDCUser
	err := db.Order("is_admin DESC, email ASC").Find(&users).Error
	return users, err
}

// GetByEmail returns the OIDC user record for email, or gorm.ErrRecordNotFound.
func (s *OIDCUserService) GetByEmail(email string) (*model.OIDCUser, error) {
	db := database.GetDB()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	normEmail := normalizeOIDCEmail(email)
	if normEmail == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var u model.OIDCUser
	if err := db.Where("email = ?", normEmail).First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// Add pre-creates an OIDC user entry (e.g. to grant admin before first sign-in).
func (s *OIDCUserService) Add(email, displayName string, isAdmin bool) (*model.OIDCUser, error) {
	db := database.GetDB()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	normEmail := normalizeOIDCEmail(email)
	if normEmail == "" || !strings.Contains(normEmail, "@") {
		return nil, errors.New("valid email address is required")
	}
	var existing model.OIDCUser
	if err := db.Where("email = ?", normEmail).First(&existing).Error; err == nil {
		return nil, errors.New("OIDC user with this email already exists")
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	u := model.OIDCUser{
		Email:       normEmail,
		DisplayName: strings.TrimSpace(displayName),
		IsAdmin:     isAdmin,
		CreatedAt:   time.Now().Unix(),
	}
	if err := db.Create(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// SetAdmin toggles a user's admin role while preventing removal of the last admin.
func (s *OIDCUserService) SetAdmin(id int, isAdmin bool) (*model.OIDCUser, error) {
	db := database.GetDB()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var u model.OIDCUser
	if err := db.Where("id = ?", id).First(&u).Error; err != nil {
		return nil, err
	}
	if u.IsAdmin && !isAdmin {
		var adminCount int64
		if err := db.Model(&model.OIDCUser{}).Where("is_admin = ?", true).Count(&adminCount).Error; err != nil {
			return nil, err
		}
		if adminCount <= 1 {
			return nil, errors.New("cannot remove admin role from the last admin user")
		}
	}
	if err := db.Model(&u).Update("is_admin", isAdmin).Error; err != nil {
		return nil, err
	}
	u.IsAdmin = isAdmin
	return &u, nil
}

// Delete removes an OIDC user record. It refuses the last admin and configured admin
// emails: seeding would bring the latter straight back as an admin.
func (s *OIDCUserService) Delete(id int, bootstrapAdmins []string) error {
	db := database.GetDB()
	if db == nil {
		return errors.New("database not initialized")
	}
	var u model.OIDCUser
	if err := db.Where("id = ?", id).First(&u).Error; err != nil {
		return err
	}
	for _, admin := range bootstrapAdmins {
		if normalizeOIDCEmail(admin) == u.Email {
			return fmt.Errorf("%s is in the admin email list; remove it from that list first", u.Email)
		}
	}
	if u.IsAdmin {
		var adminCount int64
		if err := db.Model(&model.OIDCUser{}).Where("is_admin = ?", true).Count(&adminCount).Error; err != nil {
			return err
		}
		if adminCount <= 1 {
			return errors.New("cannot delete the last admin user")
		}
	}
	return db.Delete(&u).Error
}
