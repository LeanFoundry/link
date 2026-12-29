package service

import (
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// InitScheduledResetMarkers starts tracking inbounds that have no marker yet.
func (s *InboundService) InitScheduledResetMarkers(now int64) error {
	return submitTrafficWrite(func() error {
		return database.GetDB().Model(model.Inbound{}).
			Where("last_scheduled_reset_time = ?", 0).
			Update("last_scheduled_reset_time", now).Error
	})
}

// MoveScheduledResetMarker sets the marker to now if it predates boundary.
func (s *InboundService) MoveScheduledResetMarker(id int, boundary, now int64) (moved bool, err error) {
	err = submitTrafficWrite(func() error {
		res := database.GetDB().Model(model.Inbound{}).
			Where("id = ? AND last_scheduled_reset_time < ?", id, boundary).
			Update("last_scheduled_reset_time", now)
		moved = res.RowsAffected == 1
		return res.Error
	})
	return
}

func (s *InboundService) SetScheduledResetMarker(id int, marker int64) error {
	return submitTrafficWrite(func() error {
		return database.GetDB().Model(model.Inbound{}).
			Where("id = ?", id).
			Update("last_scheduled_reset_time", marker).Error
	})
}
