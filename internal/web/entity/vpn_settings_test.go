package entity

import (
	"strings"
	"testing"
)

// Catches the panel storing VPN settings that would lock everyone out or open the server to itself.
func TestCheckValidVPNSettings(t *testing.T) {
	valid := func() AllSetting {
		return AllSetting{WebPort: 2053, WebBasePath: "/", DeviceLimit: 5, VPNRangeMode: "custom", VPNPrivateRanges: "[]", VPNDNSServer: "1.1.1.1"}
	}
	cases := []struct {
		name string
		set  func(*AllSetting)
		want string
	}{
		{"defaults", func(*AllSetting) {}, ""},
		{"all with a list and a private DNS", func(s *AllSetting) {
			s.VPNRangeMode, s.VPNPrivateRanges, s.VPNDNSServer = "all", `["192.168.10.0/24"]`, "192.168.10.53"
		}, ""},
		{"highest limit", func(s *AllSetting) { s.DeviceLimit = 100 }, ""},
		{"no device", func(s *AllSetting) { s.DeviceLimit = 0 }, "device limit"},
		{"too many devices", func(s *AllSetting) { s.DeviceLimit = 101 }, "device limit"},
		{"unknown mode", func(s *AllSetting) { s.VPNRangeMode = "open" }, "range mode"},
		{"missing list", func(s *AllSetting) { s.VPNPrivateRanges = "" }, "private ranges"},
		{"null list", func(s *AllSetting) { s.VPNPrivateRanges = "null" }, "private ranges"},
		{"loopback range", func(s *AllSetting) { s.VPNPrivateRanges = `["127.0.0.0/8"]` }, "private range"},
		{"IPv6 DNS", func(s *AllSetting) { s.VPNDNSServer = "2606:4700:4700::1111" }, "DNS server"},
		{"named DNS", func(s *AllSetting) { s.VPNDNSServer = "one.one.one.one" }, "DNS server"},
		{"loopback DNS", func(s *AllSetting) { s.VPNDNSServer = "127.0.0.53" }, "DNS server"},
		{"link-local DNS", func(s *AllSetting) { s.VPNDNSServer = "169.254.169.254" }, "DNS server"},
		{"unspecified DNS", func(s *AllSetting) { s.VPNDNSServer = "0.0.0.0" }, "DNS server"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := valid()
			tc.set(&s)

			err := s.CheckValid()

			switch {
			case tc.want == "" && err != nil:
				t.Errorf("CheckValid() = %v, want nil", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Errorf("CheckValid() = %v, want an error naming the %s", err, tc.want)
			}
		})
	}
}
