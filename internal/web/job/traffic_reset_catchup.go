package job

import (
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// TrafficResetCatchUpJob runs the inbound resets that no cron tick delivered:
// the panel was down, or DST skipped the local hour.
type TrafficResetCatchUpJob struct {
	location *time.Location
}

func NewTrafficResetCatchUpJob(location *time.Location) *TrafficResetCatchUpJob {
	return &TrafficResetCatchUpJob{location: location}
}

func (j *TrafficResetCatchUpJob) Run() {
	var inboundService service.InboundService
	if err := inboundService.InitScheduledResetMarkers(time.Now().UnixMilli()); err != nil {
		logger.Warning("Failed to initialise traffic reset markers:", err)
		return
	}
	for _, period := range []Period{"hourly", "daily", "weekly", "monthly"} {
		NewPeriodicTrafficResetJob(period, j.location).resetInboundsOnSchedule(true)
	}
}

// latestResetBoundary is the most recent instant, not after now, at which the
// cron schedule of this period comes due.
func latestResetBoundary(period Period, resetDay int, now time.Time) time.Time {
	year, month, day := now.Date()
	at := func(m time.Month, d, hour int) time.Time {
		return time.Date(year, m, d, hour, 0, 0, 0, now.Location())
	}
	switch period {
	case "hourly":
		return now.Add(-time.Duration(now.Minute())*time.Minute - time.Duration(now.Second())*time.Second - time.Duration(now.Nanosecond()))
	case "weekly":
		day -= int(now.Weekday())
	case "monthly":
		onMonth := func(m time.Month) time.Time {
			last := at(m+1, 0, 0).Day()
			return at(m, min(max(resetDay, 1), last), 0)
		}
		if due := onMonth(month); !due.After(now) {
			return due
		}
		return onMonth(month - 1)
	}
	return at(month, day, 0)
}
