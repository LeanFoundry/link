package model

// Device is one VPN client owned by a person. It lives outside clients because
// sync and re-import rewrite client rows from inbound JSON.
type Device struct {
	Id         int    `json:"id" gorm:"primaryKey;autoIncrement"`
	OwnerEmail string `json:"ownerEmail" gorm:"column:owner_email;not null;index"`
	Name       string `json:"name" gorm:"not null"`
	ClientId   int    `json:"clientId" gorm:"column:client_id;not null;uniqueIndex"`
	CreatedAt  int64  `json:"createdAt" gorm:"column:created_at;autoCreateTime:milli"`
}
