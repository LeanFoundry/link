package service

import (
	"strings"

	"gorm.io/gorm"
)

// whereEmailIn matches emails in any letter case. SQLite's LOWER folds ASCII only,
// so the spelling as given is matched too: "Иван" must find its own row.
func whereEmailIn(tx *gorm.DB, emails []string) *gorm.DB {
	lowered := make([]string, len(emails))
	for i, email := range emails {
		lowered[i] = strings.ToLower(email)
	}
	return tx.Where("(LOWER(email) IN ? OR email IN ?)", lowered, emails)
}
