package model

// OIDCUser stores OIDC users who have signed in or been pre-authorized,
// controlling whether each identity receives panel administrator access or
// normal self-service (/me) access.
type OIDCUser struct {
	Id          int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Email       string `json:"email" gorm:"uniqueIndex;not null"`
	Subject     string `json:"subject" gorm:"index"`
	DisplayName string `json:"displayName"`
	IsAdmin     bool   `json:"isAdmin" gorm:"default:false"`
	LastLogin   int64  `json:"lastLogin" gorm:"default:0"`
	CreatedAt   int64  `json:"createdAt" gorm:"default:0"`
}
