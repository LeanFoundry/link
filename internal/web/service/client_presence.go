package service

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// ConnectedDevice is one client in the online set; OwnerEmail and DeviceName are
// empty when it has no device row.
type ConnectedDevice struct {
	Email          string   `json:"email" example:"alice@example.com~k3f9"`
	OwnerEmail     string   `json:"ownerEmail" example:"alice@example.com"`
	DeviceName     string   `json:"deviceName" example:"Laptop"`
	IPs            []string `json:"ips" gorm:"-" example:"[\"203.0.113.7\"]"`
	ConnectedSince int64    `json:"connectedSince" example:"1735689600000"`
	Up             int64    `json:"up" example:"1048576"`
	Down           int64    `json:"down" example:"10485760"`
}

type presence struct {
	since, lastActive int64
	ips               []string
}

// onlinePresence lives outside the xray process so a core restart keeps "connected since".
var onlinePresence = struct {
	sync.Mutex
	byEmail map[string]presence
}{byEmail: map[string]presence{}}

// observePresence applies the online set's grace rule: a shorter gap keeps since.
func observePresence(activeEmails []string, onlineUsers []xray.OnlineUser, now int64) {
	onlinePresence.Lock()
	defer onlinePresence.Unlock()
	for email, p := range onlinePresence.byEmail {
		if now-p.lastActive >= onlineGracePeriodMs {
			delete(onlinePresence.byEmail, email)
		}
	}
	for _, email := range activeEmails {
		p, ok := onlinePresence.byEmail[email]
		if !ok {
			p.since = now
		}
		p.lastActive = now
		onlinePresence.byEmail[email] = p
	}
	for _, user := range onlineUsers {
		p, ok := onlinePresence.byEmail[user.Email]
		if !ok || len(user.IPs) == 0 {
			continue
		}
		ips := make([]string, 0, len(user.IPs))
		for _, ip := range user.IPs {
			ips = append(ips, ip.IP)
		}
		slices.Sort(ips)
		p.ips = ips
		onlinePresence.byEmail[user.Email] = p
	}
}

// GetConnectedDevices lists the enabled clients in the online set, by owner then device name.
func (s *InboundService) GetConnectedDevices() ([]ConnectedDevice, error) {
	return s.connectedDevices(time.Now().UnixMilli())
}

func (s *InboundService) connectedDevices(now int64) ([]ConnectedDevice, error) {
	online := s.GetOnlineClients()
	seen := make(map[string]presence, len(online))
	emails := make([]string, 0, len(online))
	onlinePresence.Lock()
	for _, email := range online {
		// The age check empties the list when a stopped core is no longer polled.
		if p, ok := onlinePresence.byEmail[email]; ok && now-p.lastActive < onlineGracePeriodMs {
			seen[email] = p
			emails = append(emails, email)
		}
	}
	onlinePresence.Unlock()

	devices := make([]ConnectedDevice, 0, len(emails))
	for _, batch := range chunkStrings(emails, sqlInChunk) {
		var rows []ConnectedDevice
		if err := database.GetDB().Table("clients AS c").
			Select("c.email, COALESCE(d.owner_email, '') AS owner_email, COALESCE(d.name, '') AS device_name,"+
				" COALESCE(ct.up, 0) AS up, COALESCE(ct.down, 0) AS down").
			Joins("LEFT JOIN devices d ON d.client_id = c.id").
			Joins("LEFT JOIN client_traffics ct ON ct.email = c.email").
			// A turned-off client stays in the online set until its grace period ends.
			Where("c.email IN ? AND c.enable = ?", batch, true).
			Scan(&rows).Error; err != nil {
			return nil, err
		}
		devices = append(devices, rows...)
	}
	for i := range devices {
		p := seen[devices[i].Email]
		devices[i].ConnectedSince = p.since
		devices[i].IPs = append([]string{}, p.ips...)
	}
	owner := func(d ConnectedDevice) string { return cmp.Or(d.OwnerEmail, strings.ToLower(d.Email)) }
	slices.SortFunc(devices, func(a, b ConnectedDevice) int {
		return cmp.Or(cmp.Compare(owner(a), owner(b)), cmp.Compare(a.DeviceName, b.DeviceName), cmp.Compare(a.Email, b.Email))
	})
	return devices, nil
}
