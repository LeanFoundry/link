package service

import (
	"sync"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// trafficCollector holds the only counter baseline, so no byte can be read twice.
type trafficCollector struct {
	mu      sync.Mutex
	api     xray.XrayAPI
	process *xray.Process
	// Read from the core but not yet committed; the baseline has moved past them.
	unsaved        []*xray.Traffic
	unsavedClients []*xray.ClientTraffic
}

var xrayTraffic trafficCollector

// TrafficPoll is one reading of the core's counters and the outcome of storing it.
type TrafficPoll struct {
	Traffics        []*xray.Traffic
	ClientTraffics  []*xray.ClientTraffic
	NeedRestart     bool
	ClientsDisabled bool
	SaveErr         error
}

// read returns what the running core counted since the last read. Hold c.mu.
func (c *trafficCollector) read() ([]*xray.Traffic, []*xray.ClientTraffic, error) {
	process := currentXrayProcess()
	if process == nil || !process.IsRunning() {
		logger.Debug("Attempted to fetch Xray traffic, but Xray is not running")
		return nil, nil, ErrXrayNotRunning
	}
	if process != c.process {
		// The panel starts every core it reads, so all of a new core's counts are new.
		c.api.StatsLastValues = nil
		c.process = process
	}
	if err := c.api.Init(process.GetAPIPort()); err != nil {
		logger.Debug("Failed to initialize Xray API:", err)
		return nil, nil, err
	}
	defer c.api.Close()

	traffic, clientTraffic, err := c.api.GetTraffic()
	if err != nil {
		logger.Debug("Failed to fetch Xray traffic:", err)
		return nil, nil, err
	}
	return traffic, clientTraffic, nil
}

// CollectTraffic stores what the running core counted since the last call.
func (s *XrayService) CollectTraffic() (TrafficPoll, error) {
	xrayTraffic.mu.Lock()
	defer xrayTraffic.mu.Unlock()

	var poll TrafficPoll
	var err error
	poll.Traffics, poll.ClientTraffics, err = xrayTraffic.read()
	if err != nil {
		return poll, err
	}
	traffics := mergeTraffics(xrayTraffic.unsaved, poll.Traffics)
	clientTraffics := mergeClientTraffics(xrayTraffic.unsavedClients, poll.ClientTraffics)
	poll.NeedRestart, poll.ClientsDisabled, poll.SaveErr = s.inboundService.AddTraffic(traffics, clientTraffics)
	// AddTraffic fails only when the transaction holding the bytes rolled back.
	if poll.SaveErr != nil {
		xrayTraffic.unsaved, xrayTraffic.unsavedClients = traffics, clientTraffics
	} else {
		xrayTraffic.unsaved, xrayTraffic.unsavedClients = nil, nil
	}
	return poll, nil
}

// dropUnsaved forgets bytes that belong to a database an import has replaced.
func (c *trafficCollector) dropUnsaved() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.unsaved, c.unsavedClients = nil, nil
}

// mergeTraffics adds the polled bytes to the unsaved ones, copying what it keeps from polled.
func mergeTraffics(unsaved, polled []*xray.Traffic) []*xray.Traffic {
	type key struct {
		inbound bool
		tag     string
	}
	byKey := make(map[key]*xray.Traffic, len(unsaved))
	for _, t := range unsaved {
		byKey[key{t.IsInbound, t.Tag}] = t
	}
	for _, t := range polled {
		if sum, ok := byKey[key{t.IsInbound, t.Tag}]; ok {
			sum.Up += t.Up
			sum.Down += t.Down
		} else {
			added := *t
			unsaved = append(unsaved, &added)
		}
	}
	return unsaved
}

// mergeClientTraffics is mergeTraffics for clients, whose write takes one row per email.
func mergeClientTraffics(unsaved, polled []*xray.ClientTraffic) []*xray.ClientTraffic {
	byEmail := make(map[string]*xray.ClientTraffic, len(unsaved))
	for _, t := range unsaved {
		byEmail[t.Email] = t
	}
	for _, t := range polled {
		if sum, ok := byEmail[t.Email]; ok {
			sum.Up += t.Up
			sum.Down += t.Down
		} else {
			added := *t
			unsaved = append(unsaved, &added)
		}
	}
	return unsaved
}

// saveFinalTraffic stores the counters of a core about to stop, which die with it.
// It reports whether storing them changed what the next config must contain.
func (s *XrayService) saveFinalTraffic() bool {
	poll, err := s.CollectTraffic()
	if err != nil {
		logger.Warning("read traffic before stopping xray failed:", err)
		return false
	}
	if poll.SaveErr != nil {
		logger.Warning("save traffic before stopping xray failed:", poll.SaveErr)
	}
	return poll.NeedRestart || poll.ClientsDisabled
}
