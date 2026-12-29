package egress

import (
	"encoding/json"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/xtls/xray-core/common/geodata"
)

const (
	blockPrivateFinal = `{"action":"block","ip":["geoip:private"]}`
	blockPrivateRoute = `{"type":"field","ip":["geoip:private"],"outboundTag":"blocked"}`
	allowAllFinal     = `{"action":"allow"}`
	lanFinal          = `{"action":"allow","ip":["192.168.10.0/24"]}`
	lanRoute          = `{"type":"field","ip":["192.168.10.0/24"],"outboundTag":"direct"}`
	apiRoute          = `{"type":"field","inboundTag":["api"],"outboundTag":"api"}`
)

var guarded = []string{"127.0.0.1", "127.255.255.254", "169.254.169.254", "0.0.0.0", "::1", "fe80::1"}

func template(finalRules, routingRules []string) string {
	return `{"routing":{"domainStrategy":"AsIs","rules":[` + strings.Join(routingRules, ",") + `]},
	"inbounds":[{"port":10000,"protocol":"vless","streamSettings":{"network":"ws","wsSettings":{"host":"vpn.example.com","path":"/vless"}},"tag":"in-10000-tcp"}],
	"outbounds":[{"tag":"direct","protocol":"freedom","settings":{"finalRules":[` + strings.Join(finalRules, ",") + `]}},
	{"tag":"blocked","protocol":"blackhole","settings":{}}]}`
}

// liveShaped mirrors the rule layout of the deployed template.
func liveShaped() string {
	return template(
		[]string{lanFinal, blockPrivateFinal, allowAllFinal},
		[]string{apiRoute, lanRoute, blockPrivateRoute, `{"type":"field","protocol":["bittorrent"],"outboundTag":"blocked"}`},
	)
}

type parsed struct {
	Routing struct {
		Rules []map[string]any `json:"rules"`
	} `json:"routing"`
	Outbounds []struct {
		Tag      string `json:"tag"`
		Protocol string `json:"protocol"`
		Settings struct {
			FinalRules []map[string]any `json:"finalRules"`
		} `json:"settings"`
	} `json:"outbounds"`
}

func list(v any) []string {
	switch t := v.(type) {
	case string:
		return strings.Split(t, ",")
	case []any:
		out := []string{}
		for _, s := range t {
			out = append(out, s.(string))
		}
		return out
	}
	return nil
}

// matches is Xray's first-match condition test for a VLESS user's TCP or UDP connection to an IP.
func matches(t *testing.T, rule map[string]any, ip netip.Addr, port int) bool {
	t.Helper()
	for key, v := range rule {
		switch key {
		case "action", "outboundTag", "type", "ruleTag", "network", "enabled":
		case "port":
			if v != strconv.Itoa(port) {
				return false
			}
		case "ip":
			hit := false
			for _, entry := range list(v) {
				if entry == "geoip:private" {
					hit = hit || geodata.GetPrivateIPMatcher().Match(net.IP(ip.AsSlice()))
					continue
				}
				prefix, err := netip.ParsePrefix(entry)
				if err != nil {
					t.Fatalf("unsupported ip entry %q", entry)
				}
				hit = hit || prefix.Contains(ip)
			}
			if !hit {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// freedomAllows applies an outbound's finalRules, then the core's private block for VLESS inbounds.
func freedomAllows(t *testing.T, rules []map[string]any, ip netip.Addr, port int) bool {
	t.Helper()
	for _, rule := range rules {
		if matches(t, rule, ip, port) {
			return rule["action"] == "allow"
		}
	}
	return !geodata.GetPrivateIPMatcher().Match(net.IP(ip.AsSlice()))
}

// reaches reports whether an IP target passes routing and then the chosen outbound's finalRules.
func reaches(t *testing.T, raw, addr string, port int) bool {
	t.Helper()
	var cfg parsed
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatal(err)
	}
	ip := netip.MustParseAddr(addr)
	tag := cfg.Outbounds[0].Tag
	for _, rule := range cfg.Routing.Rules {
		if rule["enabled"] != false && matches(t, rule, ip, port) {
			tag = rule["outboundTag"].(string)
			break
		}
	}
	for _, out := range cfg.Outbounds {
		if out.Tag == tag {
			return out.Protocol != "blackhole" && freedomAllows(t, out.Settings.FinalRules, ip, port)
		}
	}
	t.Fatalf("no outbound %q", tag)
	return false
}

func apply(t *testing.T, raw, mode string, custom []string, dns string) string {
	t.Helper()
	out, err := Apply(raw, mode, custom, dns)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func wantReach(t *testing.T, raw string, port int, open, closed []string) {
	t.Helper()
	for _, ip := range open {
		if !reaches(t, raw, ip, port) {
			t.Errorf("%s:%d is blocked, want reachable\n%s", ip, port, raw)
		}
	}
	for _, ip := range append(slices.Clone(closed), guarded...) {
		if reaches(t, raw, ip, port) {
			t.Errorf("%s:%d is reachable, want blocked\n%s", ip, port, raw)
		}
	}
}

func TestCurrentRanges(t *testing.T) {
	allow := func(ip string) string { return `{"action":"allow","ip":` + ip + `}` }
	route := func(ip string) string { return `{"type":"field","ip":` + ip + `,"outboundTag":"direct"}` }
	all := `["10.0.0.0/8","172.16.0.0/12","192.168.0.0/16"]`
	tests := []struct {
		name     string
		template string
		want     []string
	}{
		{"allowed in both places", liveShaped(), []string{"192.168.10.0/24"}},
		{"only finalRules", template([]string{lanFinal, blockPrivateFinal}, []string{blockPrivateRoute}), nil},
		{"only routing", template([]string{blockPrivateFinal}, []string{lanRoute, blockPrivateRoute}), nil},
		{"allow after the finalRules block", template([]string{blockPrivateFinal, lanFinal}, []string{lanRoute, blockPrivateRoute}), nil},
		{"allow after the routing block", template([]string{lanFinal, blockPrivateFinal}, []string{blockPrivateRoute, lanRoute}), nil},
		{"port-limited allow", template([]string{`{"action":"allow","ip":["10.0.0.0/8"],"port":"22"}`, blockPrivateFinal}, []string{route(`["10.0.0.0/8"]`), blockPrivateRoute}), nil},
		{"routing allow limited to a user", template([]string{lanFinal, blockPrivateFinal}, []string{`{"type":"field","ip":["192.168.10.0/24"],"user":["a@b"],"outboundTag":"direct"}`, blockPrivateRoute}), nil},
		{"disabled routing allow", template([]string{lanFinal, blockPrivateFinal}, []string{`{"type":"field","ip":["192.168.10.0/24"],"outboundTag":"direct","enabled":false}`, blockPrivateRoute}), nil},
		{"no routing block uses finalRules alone", template([]string{lanFinal, blockPrivateFinal}, nil), []string{"192.168.10.0/24"}},
		{"intersection keeps the narrower side", template([]string{allow(`["192.168.0.0/16"]`), blockPrivateFinal}, []string{route(`"192.168.1.0/24,192.168.2.7,8.8.8.0/24"`), blockPrivateRoute}), []string{"192.168.1.0/24", "192.168.2.7/32"}},
		{"geoip:private allow means all three", template([]string{allow(`["geoip:private"]`), allowAllFinal}, []string{route(`["geoip:private"]`), blockPrivateRoute}), []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}},
		{"duplicates and nested ranges collapse", template([]string{allow(all), lanFinal, blockPrivateFinal}, []string{lanRoute, lanRoute, blockPrivateRoute}), []string{"192.168.10.0/24"}},
		{"default template", template([]string{blockPrivateFinal, allowAllFinal}, []string{apiRoute, blockPrivateRoute}), nil},
		{"no stored template", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CurrentRanges(tt.template)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestUpgradeKeepsLiveAllowance(t *testing.T) {
	ranges, err := CurrentRanges(liveShaped())
	if err != nil {
		t.Fatal(err)
	}
	out := apply(t, liveShaped(), ModeCustom, ranges, "1.1.1.1")
	wantReach(t, out, 443,
		[]string{"192.168.10.0", "192.168.10.34", "192.168.10.255", "1.1.1.1"},
		[]string{"192.168.17.255", "192.168.19.0", "10.0.0.1", "172.16.0.1", "100.64.0.1", "fd00::1"})
	if !strings.Contains(out, `"host":"vpn.example.com"`) || !strings.Contains(out, `"port":10000`) {
		t.Errorf("unrelated template content changed: %s", out)
	}
}

func TestApplyModes(t *testing.T) {
	lan := []string{"10.1.2.3", "172.31.255.255", "192.168.10.34"}
	t.Run("all opens the three private ranges", func(t *testing.T) {
		out := apply(t, liveShaped(), ModeAll, nil, "1.1.1.1")
		wantReach(t, out, 443, lan, []string{"100.64.0.1", "fd00::1"})
	})
	t.Run("empty custom list closes the template's own allow", func(t *testing.T) {
		out := apply(t, liveShaped(), ModeCustom, nil, "1.1.1.1")
		wantReach(t, out, 443, []string{"1.1.1.1"}, lan)
	})
	t.Run("custom replaces the template's allow", func(t *testing.T) {
		out := apply(t, liveShaped(), ModeCustom, []string{"10.1.0.0/16"}, "1.1.1.1")
		wantReach(t, out, 443, []string{"10.1.2.3"}, []string{"10.2.0.1", "192.168.10.34"})
	})
}

func TestApplyTemplateShapes(t *testing.T) {
	lan, other := "192.168.10.34", "10.0.0.1"
	custom := []string{"192.168.10.0/24"}
	tests := []struct {
		name     string
		template string
	}{
		{"no private block", template([]string{allowAllFinal}, []string{apiRoute})},
		{"no rules at all", template(nil, nil)},
		{"allow-all ahead of the block", template([]string{allowAllFinal, blockPrivateFinal}, []string{`{"type":"field","network":"tcp,udp","outboundTag":"direct"}`, blockPrivateRoute})},
		{"public-and-private supernet ahead of the block", template([]string{`{"action":"allow","ip":["0.0.0.0/0","::/0"]}`, blockPrivateFinal}, []string{blockPrivateRoute})},
		{"allow after the block", template([]string{blockPrivateFinal, `{"action":"allow","ip":["10.0.0.0/8"]}`}, []string{blockPrivateRoute})},
		{"block limited to one port is no barrier", template([]string{`{"action":"block","ip":["geoip:private"],"port":"25"}`, allowAllFinal}, []string{blockPrivateRoute})},
		{"mixed public and private allow", template([]string{`{"action":"allow","ip":["10.0.0.0/8","8.8.8.0/24"]}`, blockPrivateFinal}, []string{blockPrivateRoute})},
		{"loopback allowed by the template", template([]string{`{"action":"allow","ip":["127.0.0.0/8","169.254.0.0/16"]}`, blockPrivateFinal}, []string{`{"type":"field","ip":["127.0.0.0/8","169.254.0.0/16"],"outboundTag":"direct"}`, blockPrivateRoute})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := apply(t, tt.template, ModeCustom, custom, "1.1.1.1")
			wantReach(t, out, 443, []string{lan, "1.1.1.1"}, []string{other})
		})
	}
}

func TestApplyKeepsNarrowerRules(t *testing.T) {
	raw := template(
		[]string{`{"action":"block","ip":["192.168.10.5/32"]}`, `{"action":"allow","ip":["10.0.0.9/32"],"port":"22"}`, `{"action":"block","ip":["geoip:private"],"port":"25"}`, lanFinal, blockPrivateFinal, allowAllFinal},
		[]string{`{"type":"field","ip":["192.168.10.6/32"],"outboundTag":"blocked"}`, `{"type":"field","ip":["10.0.0.9/32"],"port":"22","outboundTag":"direct"}`, lanRoute, blockPrivateRoute},
	)
	out := apply(t, raw, ModeCustom, []string{"192.168.10.0/24"}, "1.1.1.1")
	wantReach(t, out, 443, []string{"192.168.10.34"}, []string{"192.168.10.5", "192.168.10.6", "10.0.0.9"})
	wantReach(t, out, 22, []string{"192.168.10.34", "10.0.0.9"}, nil)
	wantReach(t, out, 25, nil, []string{"192.168.10.34"})
}

func TestApplyCoversEveryFreedomOutbound(t *testing.T) {
	raw := `{"routing":{"rules":[{"type":"field","port":"8080","outboundTag":"v4"}]},"outbounds":[
	{"tag":"direct","protocol":"direct"},
	{"tag":"v4","protocol":"Freedom","settings":{"finalRules":[{"action":"allow"}]}},
	{"tag":"blocked","protocol":"block"}]}`
	out := apply(t, raw, ModeAll, nil, "1.1.1.1")
	wantReach(t, out, 8080, []string{"1.1.1.1"}, []string{"10.0.0.1"})
	wantReach(t, out, 443, []string{"10.0.0.1"}, nil)
}

func TestApplyReadsAndReplacesTheFirewallKey(t *testing.T) {
	raw := `{"outbounds":[{"tag":"direct","protocol":"freedom","settings":{
	"finalRules":[{"action":"block"}],"Firewall":[{"action":"allow"}]}}]}`
	out := apply(t, raw, ModeCustom, []string{"192.168.10.0/24"}, "")
	if strings.Contains(strings.ToLower(out), `"firewall"`) {
		t.Fatalf("firewall key would override finalRules: %s", out)
	}
	wantReach(t, out, 443, []string{"192.168.10.34", "1.1.1.1"}, []string{"10.0.0.1"})
}

func TestApplyDNSServer(t *testing.T) {
	tests := []struct {
		name        string
		custom      []string
		dns         string
		open53      []string
		closed53    []string
		closedOn443 []string
	}{
		{"private and outside the ranges", nil, "10.0.0.53", []string{"10.0.0.53"}, []string{"10.0.0.54"}, []string{"10.0.0.53"}},
		{"loopback gets nothing", nil, "127.0.0.1", nil, []string{"10.0.0.53"}, nil},
		{"link-local gets nothing", nil, "169.254.169.254", nil, []string{"10.0.0.53"}, nil},
		{"a domain gets nothing", nil, "dns.example.com", nil, []string{"10.0.0.53"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := apply(t, liveShaped(), ModeCustom, tt.custom, tt.dns)
			wantReach(t, out, 53, tt.open53, tt.closed53)
			wantReach(t, out, 443, nil, tt.closedOn443)
		})
	}
}

func TestValidateRanges(t *testing.T) {
	for _, ok := range [][]string{nil, {"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}, {"192.168.10.34/32", "192.168.19.0/24"}} {
		if err := ValidateRanges(ok); err != nil {
			t.Errorf("%v refused: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"127.0.0.0/8", "127.0.0.1/32", "169.254.0.0/16", "0.0.0.0/0", "8.8.8.0/24", "100.64.0.0/10",
		"172.32.0.0/16", "192.0.0.0/8", "172.0.0.0/11", "fd00::/8", "::ffff:10.0.0.0/104",
		"192.168.10.1/24", "192.168.10.0", "192.168.10.0/33", "geoip:private", "", " 10.0.0.0/8",
	} {
		if err := ValidateRanges([]string{bad}); err == nil || !strings.Contains(err.Error(), strconv.Quote(bad)) {
			t.Errorf("%q: got error %v, want one naming it", bad, err)
		}
	}
	for _, pair := range [][]string{{"10.0.0.0/8", "10.1.0.0/16"}, {"10.1.0.0/16", "10.0.0.0/8"}, {"192.168.1.0/24", "192.168.1.0/24"}} {
		if err := ValidateRanges(pair); err == nil || !strings.Contains(err.Error(), strconv.Quote(pair[1])) {
			t.Errorf("%v: got error %v, want an overlap naming %q", pair, err, pair[1])
		}
	}
}

func TestApplyRefusesBadInput(t *testing.T) {
	for _, tt := range []struct {
		name, template, mode string
		custom               []string
	}{
		{"unknown mode", liveShaped(), "", nil},
		{"loopback range", liveShaped(), ModeCustom, []string{"127.0.0.0/8"}},
		{"broken template", "{", ModeAll, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if out, err := Apply(tt.template, tt.mode, tt.custom, ""); err == nil || out != "" {
				t.Fatalf("got %q, %v; want an error and no config", out, err)
			}
		})
	}
}

func TestTCPAndUDPNetworkIsNoCondition(t *testing.T) {
	raw := template(
		[]string{`{"action":"allow","ip":["192.168.10.0/24"],"network":"tcp,udp"}`, `{"action":"block","ip":["geoip:private"],"network":["udp","tcp"]}`},
		[]string{`{"type":"field","ip":["192.168.10.0/24"],"network":"TCP,UDP","outboundTag":"direct"}`, `{"type":"field","ip":["geoip:private"],"network":"tcp,udp","outboundTag":"blocked"}`},
	)
	ranges, err := CurrentRanges(raw)
	if err != nil || !slices.Equal(ranges, []string{"192.168.10.0/24"}) {
		t.Fatalf("got %v, %v", ranges, err)
	}
	wantReach(t, apply(t, raw, ModeCustom, ranges, ""), 443, []string{"192.168.10.34"}, []string{"10.0.0.1"})
	wantReach(t, apply(t, raw, ModeCustom, nil, ""), 443, nil, []string{"192.168.10.34"})
}
