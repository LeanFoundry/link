package service

import (
	"errors"
	"fmt"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"

	"gorm.io/gorm"
)

// onlineGracePeriodMs must comfortably exceed the 5s traffic-poll interval:
// Xray often reports a zero delta for an active session across a single poll.
const onlineGracePeriodMs int64 = 20000

func (s *InboundService) localRuntime() (runtime.Runtime, error) {
	mgr := runtime.GetManager()
	if mgr == nil {
		return nil, fmt.Errorf("runtime manager not initialised")
	}
	return mgr.Current(), nil
}

// pushRuntime reports whether a live runtime is available to take the change now;
// without one the caller flags a restart instead.
func (s *InboundService) pushRuntime() (runtime.Runtime, bool) {
	rt, err := s.localRuntime()
	return rt, err == nil
}

func (s *InboundService) GetOnlineClients() []string {
	process := currentXrayProcess()
	if process == nil {
		return nil
	}
	return process.GetOnlineClients()
}

func (s *InboundService) GetClientsLastOnline() (map[string]int64, error) {
	db := database.GetDB()
	var rows []xray.ClientTraffic
	err := db.Model(&xray.ClientTraffic{}).Select("email, last_online").Find(&rows).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	result := make(map[string]int64, len(rows))
	for _, r := range rows {
		result[r.Email] = r.LastOnline
	}
	return result, nil
}

// GetActiveInbounds returns the inbound tags that carried traffic within the
// grace window, so a multi-inbound client is only shown online where it moved bytes.
func (s *InboundService) GetActiveInbounds() []string {
	process := currentXrayProcess()
	if process == nil {
		return []string{}
	}
	if tags := process.GetLocalActiveInbounds(); tags != nil {
		return tags
	}
	return []string{}
}

// RefreshLocalOnlineClients folds the emails and inbound tags active on this
// panel's own xray this poll into the local online/active sets, applying the
// grace window and pruning stale entries. Pass nil to only prune. See
// xray.Process for why the local sets are kept separate from the shared
// last_online column.
func (s *InboundService) RefreshLocalOnlineClients(activeEmails, activeInboundTags []string, onlineUsers []xray.OnlineUser) {
	s.refreshLocalOnline(activeEmails, activeInboundTags, onlineUsers, time.Now().UnixMilli())
}

func (s *InboundService) refreshLocalOnline(activeEmails, activeInboundTags []string, onlineUsers []xray.OnlineUser, now int64) {
	if process := currentXrayProcess(); process != nil {
		process.RefreshLocalOnline(activeEmails, activeInboundTags, now, onlineGracePeriodMs)
		observePresence(activeEmails, onlineUsers, now)
	}
}
