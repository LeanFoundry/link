package service

import (
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"

	"gorm.io/gorm"
)

// markOperatorDisabled records, before an admin switches clients off, which ones were
// still on: auto-renew and quota restores leave those off. A system disable is not one.
func markOperatorDisabled(clientIds []int) error {
	return setOperatorDisabled(clientIds, true)
}

// clearOperatorDisabled drops the marker from clients that ended up enabled, whether
// an admin enabled them or the disable that set it failed.
func clearOperatorDisabled(clientIds []int) {
	if err := setOperatorDisabled(clientIds, false); err != nil {
		logger.Warning("clear operator-disabled marker failed:", err)
	}
}

// Only an enabled record changes: it is about to be switched off, or no longer is off.
func setOperatorDisabled(clientIds []int, value bool) error {
	return runSerializedTx(func(tx *gorm.DB) error {
		for _, batch := range chunkInts(clientIds, sqlInChunk) {
			if err := tx.Model(&model.ClientRecord{}).Where("id IN ? AND enable = ?", batch, true).
				UpdateColumn("disabled_by_operator", value).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// newDisabledEmails returns the clients about to be created switched
// off: a disabled payload that re-adds a known email keeps that record's marker.
func newDisabledEmails(clients []model.Client) ([]string, error) {
	var emails []string
	for _, c := range clients {
		if c.Enable {
			continue
		}
		email := strings.TrimSpace(c.Email)
		var known int64
		if err := whereEmailIn(database.GetDB().Model(&model.ClientRecord{}), []string{email}).Count(&known).Error; err != nil {
			return nil, err
		}
		if known == 0 {
			emails = append(emails, email)
		}
	}
	return emails, nil
}

// markCreatedDisabled marks the newly created records among emails as operator-disabled.
func markCreatedDisabled(emails []string) error {
	return runSerializedTx(func(tx *gorm.DB) error {
		for _, batch := range chunkStrings(emails, sqlInChunk) {
			if err := whereEmailIn(tx.Model(&model.ClientRecord{}), batch).Where("enable = ?", false).
				UpdateColumn("disabled_by_operator", true).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func operatorDisabledEmails(tx *gorm.DB, emails []string) (map[string]bool, error) {
	disabled := make(map[string]bool)
	for _, batch := range chunkStrings(emails, sqlInChunk) {
		var page []string
		if err := tx.Model(&model.ClientRecord{}).
			Where("email IN ? AND disabled_by_operator = ?", batch, true).
			Pluck("email", &page).Error; err != nil {
			return nil, err
		}
		for _, e := range page {
			disabled[e] = true
		}
	}
	return disabled, nil
}
