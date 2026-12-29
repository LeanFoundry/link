package model

import "strings"

// UpgradeRawStreamNetwork renames xray-core's "raw" alias to "tcp", the name every
// panel check matches. rawSettings wins over tcpSettings, as it does in the core.
func UpgradeRawStreamNetwork(stream map[string]any) bool {
	changed := false
	if network, _ := stream["network"].(string); strings.EqualFold(network, "raw") {
		stream["network"] = "tcp"
		changed = true
	}
	if raw, ok := stream["rawSettings"]; ok {
		if raw != nil {
			stream["tcpSettings"] = raw
		}
		delete(stream, "rawSettings")
		changed = true
	}
	return changed
}
