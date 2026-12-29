package model

// ConnectionType is how a device reaches the server over a connection.
type ConnectionType string

const (
	ConnectionWSCDN     ConnectionType = "ws-cdn"
	ConnectionWSDirect  ConnectionType = "ws-direct"
	ConnectionHysteria2 ConnectionType = "hysteria2"
)

// Connection is an admin-defined public endpoint of an inbound.
// Address and Port are what clients dial; the listen port stays on the inbound.
type Connection struct {
	Id        int            `json:"id" gorm:"primaryKey;autoIncrement" example:"1"`
	SortOrder int            `json:"sortOrder" gorm:"column:sort_order;not null;default:0" example:"1"`
	Name      string         `json:"name" gorm:"not null" example:"Cloudflare"`
	Enabled   bool           `json:"enabled" gorm:"not null" example:"true"`
	Slug      string         `json:"slug" gorm:"not null;uniqueIndex" example:"cloudflare"`
	Type      ConnectionType `json:"type" gorm:"not null" example:"ws-cdn"`
	InboundId int            `json:"inboundId" gorm:"column:inbound_id;not null" example:"1"`
	Address   string         `json:"address" example:"vpn.example.com"`
	Port      int            `json:"port" example:"443"`

	// Hysteria2 only.
	CertMode        string `json:"certMode" gorm:"column:cert_mode"`
	CertFile        string `json:"certFile" gorm:"column:cert_file"`
	KeyFile         string `json:"keyFile" gorm:"column:key_file"`
	PublicKeySha256 string `json:"publicKeySha256" gorm:"column:public_key_sha256"`
}
