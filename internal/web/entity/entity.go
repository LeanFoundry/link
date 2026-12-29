package entity

import (
	"encoding/json"
	"math"
	"net"
	"net/netip"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
	"github.com/mhsanaei/3x-ui/v3/internal/xray/egress"
)

type Msg struct {
	Success bool   `json:"success"`
	Msg     string `json:"msg"`
	Obj     any    `json:"obj"`
}

type AllSetting struct {
	WebPort           int    `json:"webPort" form:"webPort" validate:"gte=1,lte=65535"`
	WebBasePath       string `json:"webBasePath" form:"webBasePath"`
	SessionMaxAge     int    `json:"sessionMaxAge" form:"sessionMaxAge" validate:"gte=1,lte=525600"`
	TrustedProxyCIDRs string `json:"trustedProxyCIDRs" form:"trustedProxyCIDRs"`

	RemarkTemplate string `json:"remarkTemplate" form:"remarkTemplate"`

	TwoFactorEnable bool   `json:"twoFactorEnable" form:"twoFactorEnable"`
	TwoFactorToken  string `json:"twoFactorToken" form:"twoFactorToken"`

	RestartXrayOnClientDisable bool `json:"restartXrayOnClientDisable" form:"restartXrayOnClientDisable"`

	DeviceLimit      int    `json:"deviceLimit" form:"deviceLimit" validate:"gte=1,lte=100"`
	VPNRangeMode     string `json:"vpnRangeMode" form:"vpnRangeMode" validate:"oneof=all custom"`
	VPNPrivateRanges string `json:"vpnPrivateRanges" form:"vpnPrivateRanges"`
	VPNDNSServer     string `json:"vpnDnsServer" form:"vpnDnsServer"`
}

type AllSettingView struct {
	AllSetting

	HasTwoFactorToken bool `json:"hasTwoFactorToken"`
}

func pathHasForbiddenChar(s string) bool {
	for _, r := range s {
		// Gin reads ':' and '*' as route wildcards and panics on them in a static path.
		if r == '\\' || r == ' ' || r == ':' || r == '*' || r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// CheckBasePath rejects a web base path the panel could not serve.
func CheckBasePath(path string) error {
	if pathHasForbiddenChar(path) {
		return common.NewError("URI path contains an invalid character:", "web base path")
	}
	return nil
}

// checkIPOrCIDRList rejects the first comma-separated entry that is neither a
// bare address nor a CIDR, naming it with the caller's message.
func checkIPOrCIDRList(list, message string) error {
	for entry := range strings.SplitSeq(list, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if ip := net.ParseIP(entry); ip != nil {
			continue
		}
		if _, _, err := net.ParseCIDR(entry); err != nil {
			return common.NewError(message, entry)
		}
	}
	return nil
}

func (s *AllSetting) CheckValid() error {
	if s.WebPort <= 0 || s.WebPort > math.MaxUint16 {
		return common.NewError("web port is not a valid port:", s.WebPort)
	}

	if err := CheckBasePath(s.WebBasePath); err != nil {
		return err
	}

	if !strings.HasPrefix(s.WebBasePath, "/") {
		s.WebBasePath = "/" + s.WebBasePath
	}
	if !strings.HasSuffix(s.WebBasePath, "/") {
		s.WebBasePath += "/"
	}
	if err := checkIPOrCIDRList(s.TrustedProxyCIDRs, "trusted proxy CIDR is not valid:"); err != nil {
		return err
	}
	return s.checkVPN()
}

const maxDeviceLimit = 100

func (s *AllSetting) checkVPN() error {
	if s.DeviceLimit < 1 || s.DeviceLimit > maxDeviceLimit {
		return common.NewError("device limit must be from 1 to 100:", s.DeviceLimit)
	}
	if s.VPNRangeMode != egress.ModeAll && s.VPNRangeMode != egress.ModeCustom {
		return common.NewError("VPN range mode must be all or custom:", s.VPNRangeMode)
	}
	var ranges []string
	if err := json.Unmarshal([]byte(s.VPNPrivateRanges), &ranges); err != nil || ranges == nil {
		return common.NewError("VPN private ranges must be a JSON list of CIDRs:", s.VPNPrivateRanges)
	}
	if err := egress.ValidateRanges(ranges); err != nil {
		return err
	}
	// Global unicast leaves out loopback, link-local, unspecified and multicast.
	if ip, err := netip.ParseAddr(s.VPNDNSServer); err != nil || !ip.Is4() || !ip.IsGlobalUnicast() {
		return common.NewError("VPN DNS server must be an IPv4 address, not loopback or link-local:", s.VPNDNSServer)
	}
	return nil
}
