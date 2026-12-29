package service

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// ErrNoProfile covers every refusal, so a caller cannot reveal which check failed.
var ErrNoProfile = errors.New("no profile for this client on this connection")

// ProfileTarget is a client that may use a connection now, as the connection's inbound lists it.
type ProfileTarget struct {
	Client     model.Client
	Connection model.Connection // zero when no connection covers the client's inbound
	Inbound    *model.Inbound
	link       string // "" for Hysteria2
	outbound   map[string]any
}

type ConnectionProfileService struct {
	clientService  ClientService
	inboundService InboundService
	settingService SettingService
}

// Resolve finds the enabled connection named slug for the client behind subID.
func (s *ConnectionProfileService) Resolve(subID, slug string) (ProfileTarget, error) {
	email, err := s.usableClientEmail(subID)
	if err != nil {
		return ProfileTarget{}, err
	}
	var connection model.Connection
	if err := database.GetDB().Where("enabled = ? AND slug = ?", true, slug).Take(&connection).Error; err != nil {
		return ProfileTarget{}, noProfileIfMissing(err)
	}
	return s.onConnection(connection, email)
}

// ResolveDefault finds the first enabled connection that serves the client behind subID, else
// an inbound without a connection, as profile URLs did before connections existed.
func (s *ConnectionProfileService) ResolveDefault(subID, host string) (ProfileTarget, error) {
	email, err := s.usableClientEmail(subID)
	if err != nil {
		return ProfileTarget{}, err
	}
	connections, err := orderedConnections(database.GetDB())
	if err != nil {
		return ProfileTarget{}, err
	}
	covered := make(map[int]bool, len(connections))
	for _, connection := range connections {
		covered[connection.InboundId] = true
		if !connection.Enabled {
			continue
		}
		target, err := s.onConnection(connection, email)
		if !errors.Is(err, ErrNoProfile) {
			return target, err
		}
	}

	inbounds, err := s.inboundService.GetAllInbounds()
	if err != nil {
		return ProfileTarget{}, err
	}
	// PostgreSQL returns unordered rows in a different order after updates.
	slices.SortFunc(inbounds, func(a, b *model.Inbound) int { return cmp.Compare(a.Id, b.Id) })
	for _, inbound := range inbounds {
		if covered[inbound.Id] {
			continue
		}
		client, err := s.enabledClient(inbound, email)
		if errors.Is(err, ErrNoProfile) {
			continue
		}
		if err != nil {
			return ProfileTarget{}, err
		}
		links := s.inboundService.GetInboundClientLinks(host, inbound, client.Email)
		if len(links) == 0 {
			continue
		}
		if outbound, ok := SingboxOutbound(links[0]); ok {
			return ProfileTarget{Client: client, Inbound: inbound, link: links[0], outbound: outbound}, nil
		}
	}
	return ProfileTarget{}, ErrNoProfile
}

func (s *ConnectionProfileService) usableClientEmail(subID string) (string, error) {
	records, err := s.clientService.GetRecordsBySubID(subID)
	if err != nil {
		return "", err
	}
	if len(records) == 0 || !clientUsable(records[0]) {
		return "", ErrNoProfile
	}
	return records[0].Email, nil
}

func (s *ConnectionProfileService) enabledClient(inbound *model.Inbound, email string) (model.Client, error) {
	clients, err := s.inboundService.GetClients(inbound)
	if err != nil {
		return model.Client{}, err
	}
	i := slices.IndexFunc(clients, func(c model.Client) bool { return strings.EqualFold(c.Email, email) })
	if !inbound.Enable || i < 0 || !clients[i].Enable {
		return model.Client{}, ErrNoProfile
	}
	return clients[i], nil
}

func (s *ConnectionProfileService) onConnection(connection model.Connection, email string) (ProfileTarget, error) {
	inbound, err := s.inboundService.GetInbound(connection.InboundId)
	if err != nil {
		return ProfileTarget{}, noProfileIfMissing(err)
	}
	client, err := s.enabledClient(inbound, email)
	if err != nil {
		return ProfileTarget{}, err
	}
	target := ProfileTarget{Client: client, Connection: connection, Inbound: inbound}
	profile := VPNProfile{
		Type: string(connection.Type), Address: connection.Address, Port: connection.Port,
		UUID: client.ID, Email: client.Email,
	}
	if connection.Type == model.ConnectionHysteria2 {
		profile.PublicKeySHA256 = connection.PublicKeySha256
	} else {
		profile.SNI = connection.Address
		target.link = connectionLink(profile, inbound)
	}
	if target.outbound, err = VPNOutbound(profile, inbound); err != nil {
		return ProfileTarget{}, ErrNoProfile
	}
	return target, nil
}

// Build renders the sing-box profile of a resolved target.
func (s *ConnectionProfileService) Build(target ProfileTarget, mode VPNMode) ([]byte, error) {
	ranges, err := s.settingService.GetVPNRanges()
	if err != nil {
		return nil, err
	}
	dnsServer, err := s.settingService.GetVPNDNSServer()
	if err != nil {
		return nil, err
	}
	return RenderVPNProfile(target.outbound, ranges, dnsServer, mode)
}

// Link is the vless:// link of a WebSocket target, "" for Hysteria2.
func (s *ConnectionProfileService) Link(target ProfileTarget) string {
	return target.link
}

// clientUsable reports whether the client is enabled, unexpired and within its quota.
func clientUsable(record *model.ClientRecord) bool {
	if !record.Enable || record.ExpiryTime > 0 && record.ExpiryTime <= time.Now().UnixMilli() {
		return false
	}
	return checkDevicesNotBlocked([]OwnedDevice{{Client: *record}}) == nil
}

func noProfileIfMissing(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNoProfile
	}
	return err
}

// ProfileMode is one sing-box profile: its secret URL and the link that imports it into the app.
type ProfileMode struct {
	URL       string `json:"url" example:"https://vpn.example.com/p/abcdefgh12345678/direct/split.json"`
	ImportURL string `json:"importUrl" example:"sing-box://import-remote-profile?url=https%3A%2F%2Fvpn.example.com%2Fp%2Fabcdefgh12345678%2Fdirect%2Fsplit.json#Direct%20%28private%20only%29"`
}

// ProfileSetup is what a device needs for one connection.
type ProfileSetup struct {
	Split     ProfileMode `json:"split"`
	Full      ProfileMode `json:"full"`
	VlessLink string      `json:"vlessLink"`
}

// ClientProfile holds a client's sing-box profiles on one connection.
type ClientProfile struct {
	Name  string      `json:"name" example:"Direct"`
	Slug  string      `json:"slug" example:"direct"`
	Split ProfileMode `json:"split"`
	Full  ProfileMode `json:"full"`
}
