package job

import (
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
)

// A reverse client has to be left alone: the cycle drops its reverse outbound
// handler and re-adds an account without a reverse, which no retry restores.
func TestDisconnectClientTemporarilySkipsReverseClient(t *testing.T) {
	setupIntegrationDB(t)

	const email = "rev-limit-probe"
	inbound := &model.Inbound{
		Id:       1,
		Protocol: model.VLESS,
		Tag:      "rev-limit-probe-tag",
		Settings: `{"clients":[]}`,
	}
	clients := []model.Client{{Email: email, ID: "11111111-1111-1111-1111-111111111111", Reverse: &model.ClientReverse{Tag: "rev-out"}}}

	(&CheckClientIpJob{}).disconnectClientTemporarily(inbound, email, clients)

	var skipped, attempted bool
	for _, line := range logger.GetLogs(500, "warning") {
		if strings.Contains(line, "Not disconnecting "+email) {
			skipped = true
		}
		if strings.Contains(line, "Failed to remove user "+email) {
			attempted = true
		}
	}
	if attempted {
		t.Fatal("a reverse client must not be removed and re-added")
	}
	if !skipped {
		t.Fatal("the skip must be reported, not silent")
	}
}

// The IP limit must drop and re-add hysteria users too, not just report them unsupported.
func TestDisconnectClientTemporarilyHandlesHysteria(t *testing.T) {
	setupIntegrationDB(t)

	const email = "hy-limit-probe"
	inbound := &model.Inbound{Id: 1, Protocol: "hysteria", Tag: "hy-limit-probe-tag", Settings: `{"clients":[]}`}
	clients := []model.Client{{Email: email, ID: "22222222-2222-2222-2222-222222222222"}}

	(&CheckClientIpJob{}).disconnectClientTemporarily(inbound, email, clients)

	for _, line := range logger.GetLogs(500, "warning") {
		if strings.Contains(line, "Failed to remove user "+email) {
			return
		}
	}
	t.Fatal("no removal was attempted on the hysteria inbound")
}
