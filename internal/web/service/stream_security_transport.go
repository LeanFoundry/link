package service

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
)

var realityTransports = map[string]bool{"": true, "tcp": true, "raw": true, "xhttp": true, "splithttp": true, "grpc": true}

func streamSecurityTransport(streamSettings string) (network, security string) {
	var stream struct {
		Network  string `json:"network"`
		Security string `json:"security"`
	}
	if json.Unmarshal([]byte(canonicalizeStreamNetworkKey(streamSettings)), &stream) != nil {
		return "", ""
	}
	return strings.ToLower(stream.Network), strings.ToLower(stream.Security)
}

// validateStreamSecurityTransport refuses REALITY where the core does: one such
// inbound stops the whole config from starting.
func validateStreamSecurityTransport(streamSettings string) error {
	network, security := streamSecurityTransport(streamSettings)
	if security == "reality" && !realityTransports[network] {
		return common.NewError(fmt.Sprintf("Transport %q does not support %q security.", network, security))
	}
	return nil
}

// validateStreamSecurityTransportUpdate keeps an already stored bad pair editable.
func validateStreamSecurityTransportUpdate(stored, updated string) error {
	oldNetwork, oldSecurity := streamSecurityTransport(stored)
	network, security := streamSecurityTransport(updated)
	if oldNetwork == network && oldSecurity == security {
		return nil
	}
	return validateStreamSecurityTransport(updated)
}
