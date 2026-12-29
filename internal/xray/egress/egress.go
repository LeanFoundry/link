// Package egress decides which private IPv4 ranges the server may reach through an Xray template.
package egress

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

const (
	ModeAll    = "all"
	ModeCustom = "custom"
)

var rfc1918 = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
}

// Loopback, link-local and "this host": blocked ahead of every other finalRule, in every mode.
var hostOnly = []string{"0.0.0.0/8", "127.0.0.0/8", "169.254.0.0/16", "::/128", "::1/128", "fe80::/10"}

// ValidateRanges accepts non-overlapping IPv4 CIDRs inside RFC1918, with no host bits set.
func ValidateRanges(ranges []string) error {
	seen := make([]netip.Prefix, 0, len(ranges))
	for _, entry := range ranges {
		p, err := netip.ParsePrefix(entry)
		switch {
		case err != nil:
			return fmt.Errorf("private range %q is not a CIDR", entry)
		case !inRFC1918(p):
			return fmt.Errorf("private range %q is not inside 10.0.0.0/8, 172.16.0.0/12 or 192.168.0.0/16", entry)
		case p != p.Masked():
			return fmt.Errorf("private range %q has host bits set, use %s", entry, p.Masked())
		case slices.ContainsFunc(seen, p.Overlaps):
			return fmt.Errorf("private range %q overlaps another range", entry)
		}
		seen = append(seen, p)
	}
	return nil
}

// CurrentRanges returns the RFC1918 ranges a stored template lets through both finalRules and
// routing. It reads only unconditional allows ahead of the private block, so it never widens.
func CurrentRanges(template string) ([]string, error) {
	if strings.TrimSpace(template) == "" {
		return nil, nil
	}
	t, err := parse(template)
	if err != nil || len(t.freedom) == 0 {
		return nil, err
	}
	final := finalList.allowed(t.freedom[0].rules())
	if routes := t.routingList(); slices.ContainsFunc(t.routes(), routes.isBlock) {
		final = intersect(final, routes.to(t.freedomTag()).allowed(t.routes()))
	}
	return format(collapse(final)), nil
}

// Ranges returns the private CIDRs a mode stands for; custom must pass ValidateRanges.
func Ranges(mode string, custom []string) ([]string, error) {
	switch mode {
	case ModeAll:
		return format(rfc1918), nil
	case ModeCustom:
		return custom, ValidateRanges(custom)
	}
	return nil, fmt.Errorf("unknown private range mode %q", mode)
}

// Apply returns the template with its private allows replaced by the chosen ranges. A private
// RFC1918 dnsServer outside them stays reachable on port 53 only.
func Apply(template, mode string, custom []string, dnsServer string) (string, error) {
	chosen, err := Ranges(mode, custom)
	if err != nil {
		return "", err
	}
	var ranges []netip.Prefix
	for _, entry := range chosen {
		ranges = append(ranges, netip.MustParsePrefix(entry))
	}
	t, err := parse(template)
	if err != nil {
		return "", err
	}

	var allows []map[string]any
	if len(ranges) > 0 {
		allows = append(allows, map[string]any{"ip": format(ranges)})
	}
	dns, err := netip.ParseAddr(dnsServer)
	if err == nil {
		host := netip.PrefixFrom(dns, dns.BitLen())
		if inRFC1918(host) && !slices.ContainsFunc(ranges, host.Overlaps) {
			allows = append(allows, map[string]any{"ip": []string{host.String()}, "port": "53"})
		}
	}

	for i, out := range t.freedom {
		var managed []map[string]any
		if i == 0 {
			for _, allow := range allows {
				managed = append(managed, with(allow, "action", "allow"))
			}
		}
		rules := finalList.enforce(out.rules(), map[string]any{"action": "block", "ip": []string{"geoip:private"}}, managed)
		guard := map[string]any{"action": "block", "ip": hostOnly}
		out.setRules(append([]map[string]any{guard}, rules...))
	}

	if t.routing != nil {
		var block map[string]any
		if len(t.blackholes) > 0 {
			block = map[string]any{"type": "field", "ip": []string{"geoip:private"}, "outboundTag": t.blackholes[0]}
		}
		var managed []map[string]any
		if tag := t.freedomTag(); tag != "" {
			for _, allow := range allows {
				managed = append(managed, with(with(allow, "type", "field"), "outboundTag", tag))
			}
		}
		t.routing["rules"] = t.routingList().enforce(t.routes(), block, managed)
	}

	out, err := json.Marshal(t.root)
	return string(out), err
}

// ruleList tells finalRules and routing rules apart: which keys are not conditions, and which
// rules block, allow or are aimed at the freedom outbounds.
type ruleList struct {
	neutral []string
	blocks  func(map[string]any) bool
	allows  func(map[string]any) bool
	strips  func(map[string]any) bool
}

var finalList = ruleList{
	neutral: []string{"action", "ip"},
	blocks:  func(r map[string]any) bool { return hasAction(r, "block") },
	allows:  func(r map[string]any) bool { return hasAction(r, "allow") },
	strips:  func(r map[string]any) bool { return hasAction(r, "allow") },
}

// to narrows a routing list's allows to the one outbound tag.
func (l ruleList) to(tag string) ruleList {
	l.strips = func(r map[string]any) bool { return tag != "" && r["outboundTag"] == tag }
	return l
}

// only reports whether the rule has no condition besides ip and the extra keys.
func (l ruleList) only(rule map[string]any, extra ...string) bool {
	if rule["enabled"] == false {
		return false
	}
	for key, v := range rule {
		if key == "network" && coversTCPAndUDP(v) {
			continue
		}
		if v != nil && !slices.Contains(l.neutral, key) && !slices.Contains(extra, key) {
			return false
		}
	}
	return true
}

func (l ruleList) isBlock(rule map[string]any) bool {
	return l.blocks(rule) && l.only(rule) && slices.ContainsFunc(entries(rule), func(e string) bool {
		return strings.EqualFold(e, "geoip:private")
	})
}

// isBroadAllow reports an allow-everything rule, or a supernet that reaches private space.
func (l ruleList) isBroadAllow(rule map[string]any) bool {
	if !l.allows(rule) || !l.only(rule, "network") {
		return false
	}
	ips := entries(rule)
	return len(ips) == 0 || slices.ContainsFunc(ips, func(e string) bool {
		if strings.HasPrefix(e, "!") || strings.HasPrefix(e, "geoip:!") {
			return true
		}
		p, ok := parsePrefix(e)
		return ok && !inRFC1918(p) && slices.ContainsFunc(rfc1918, p.Overlaps)
	})
}

// barrier is the first rule after which private targets are no longer decided by their range.
func (l ruleList) barrier(rules []map[string]any) int {
	i := slices.IndexFunc(rules, func(r map[string]any) bool { return l.isBlock(r) || l.isBroadAllow(r) })
	if i < 0 {
		return len(rules)
	}
	return i
}

// allowed lists the RFC1918 ranges of the unconditional allows ahead of the barrier.
func (l ruleList) allowed(rules []map[string]any) []netip.Prefix {
	var found []netip.Prefix
	for _, rule := range rules[:l.barrier(rules)] {
		if l.strips(rule) && l.only(rule) {
			private, _ := split(entries(rule))
			found = append(found, private...)
		}
	}
	return found
}

// enforce drops the unconditional RFC1918 allows, then puts managed ahead of the private block,
// adding the block before the first broad allow (or last) where the list has none.
func (l ruleList) enforce(rules []map[string]any, block map[string]any, managed []map[string]any) []map[string]any {
	kept := []map[string]any{}
	for _, rule := range rules {
		if l.strips(rule) && l.only(rule) {
			private, rest := split(entries(rule))
			if len(private) > 0 {
				if len(rest) == 0 {
					continue
				}
				rule = with(rule, "ip", rest)
			}
		}
		kept = append(kept, rule)
	}
	i := l.barrier(kept)
	if block != nil && (i == len(kept) || !l.isBlock(kept[i])) {
		kept = slices.Insert(kept, i, block)
	}
	return slices.Insert(kept, i, managed...)
}

// split separates the RFC1918 entries of an ip list from the rest.
func split(ips []string) (private []netip.Prefix, rest []string) {
	for _, e := range ips {
		if strings.EqualFold(e, "geoip:private") {
			private = append(private, rfc1918...)
		} else if p, ok := parsePrefix(e); ok && inRFC1918(p) {
			private = append(private, p.Masked())
		} else {
			rest = append(rest, e)
		}
	}
	return private, rest
}

func parsePrefix(entry string) (netip.Prefix, bool) {
	if p, err := netip.ParsePrefix(entry); err == nil {
		return p, true
	}
	a, err := netip.ParseAddr(entry)
	if err != nil {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(a, a.BitLen()), true
}

func inRFC1918(p netip.Prefix) bool {
	return slices.ContainsFunc(rfc1918, func(r netip.Prefix) bool {
		return p.Bits() >= r.Bits() && r.Contains(p.Addr())
	})
}

func intersect(a, b []netip.Prefix) []netip.Prefix {
	var both []netip.Prefix
	for _, x := range a {
		for _, y := range b {
			if x.Overlaps(y) {
				if y.Bits() > x.Bits() {
					both = append(both, y)
				} else {
					both = append(both, x)
				}
			}
		}
	}
	return both
}

// collapse sorts the ranges and drops any that another one contains.
func collapse(ranges []netip.Prefix) []netip.Prefix {
	slices.SortFunc(ranges, func(a, b netip.Prefix) int {
		if c := a.Addr().Compare(b.Addr()); c != 0 {
			return c
		}
		return a.Bits() - b.Bits()
	})
	var kept []netip.Prefix
	for _, p := range ranges {
		if len(kept) == 0 || !kept[len(kept)-1].Overlaps(p) {
			kept = append(kept, p)
		}
	}
	return kept
}

func format(ranges []netip.Prefix) []string {
	var out []string
	for _, p := range ranges {
		out = append(out, p.String())
	}
	return out
}

// entries reads a rule's ip list.
func entries(rule map[string]any) []string { return stringList(rule["ip"]) }

func coversTCPAndUDP(network any) bool {
	named := strings.ToLower(strings.Join(stringList(network), ","))
	parts := strings.Split(named, ",")
	return slices.Contains(parts, "tcp") && slices.Contains(parts, "udp")
}

// stringList reads what Xray accepts as a list or a comma-separated string.
func stringList(raw any) []string {
	switch v := raw.(type) {
	case string:
		return strings.Split(v, ",")
	case []string:
		return v
	case []any:
		var out []string
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func hasAction(rule map[string]any, action string) bool {
	s, _ := rule["action"].(string)
	return strings.EqualFold(s, action)
}

func with(rule map[string]any, key string, value any) map[string]any {
	out := map[string]any{key: value}
	for k, v := range rule {
		if k != key {
			out[k] = v
		}
	}
	return out
}

type freedom map[string]any

// rules reads what the core enforces: "firewall" when set, else "finalRules", keys in any case.
func (f freedom) rules() []map[string]any {
	settings, _ := f["settings"].(map[string]any)
	var final, firewall any
	for key, v := range settings {
		if strings.EqualFold(key, "finalRules") {
			final = v
		} else if strings.EqualFold(key, "firewall") {
			firewall = v
		}
	}
	if firewall != nil {
		return objects(firewall)
	}
	return objects(final)
}

func (f freedom) setRules(rules []map[string]any) {
	settings, _ := f["settings"].(map[string]any)
	if settings == nil {
		settings = map[string]any{}
		f["settings"] = settings
	}
	for key := range settings {
		if strings.EqualFold(key, "finalRules") || strings.EqualFold(key, "firewall") {
			delete(settings, key)
		}
	}
	settings["finalRules"] = rules
}

func objects(raw any) []map[string]any {
	list, _ := raw.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if obj, ok := item.(map[string]any); ok {
			out = append(out, obj)
		}
	}
	return out
}

type parsedTemplate struct {
	root       map[string]any
	routing    map[string]any
	freedom    []freedom
	blackholes []string
}

func parse(template string) (*parsedTemplate, error) {
	t := &parsedTemplate{}
	dec := json.NewDecoder(bytes.NewReader([]byte(template)))
	dec.UseNumber()
	if err := dec.Decode(&t.root); err != nil {
		return nil, fmt.Errorf("xray template: %w", err)
	}
	t.routing, _ = t.root["routing"].(map[string]any)
	for _, out := range objects(t.root["outbounds"]) {
		protocol, _ := out["protocol"].(string)
		switch strings.ToLower(protocol) {
		case "freedom", "direct":
			t.freedom = append(t.freedom, out)
		case "blackhole", "block":
			if tag, _ := out["tag"].(string); tag != "" {
				t.blackholes = append(t.blackholes, tag)
			}
		}
	}
	return t, nil
}

// freedomTag is the tag of the first freedom outbound, the one that carries the managed ranges.
func (t *parsedTemplate) freedomTag() string {
	if len(t.freedom) == 0 {
		return ""
	}
	tag, _ := t.freedom[0]["tag"].(string)
	return tag
}

func (t *parsedTemplate) routes() []map[string]any { return objects(t.routing["rules"]) }

func (t *parsedTemplate) routingList() ruleList {
	blackholed := func(r map[string]any) bool {
		tag, _ := r["outboundTag"].(string)
		return slices.Contains(t.blackholes, tag)
	}
	freedomTags := func(r map[string]any) bool {
		return slices.ContainsFunc(t.freedom, func(f freedom) bool {
			return f["tag"] != nil && f["tag"] == r["outboundTag"]
		})
	}
	return ruleList{
		neutral: []string{"type", "ruleTag", "enabled", "comment", "outboundTag", "ip"},
		blocks:  blackholed,
		allows:  func(r map[string]any) bool { return !blackholed(r) },
		strips:  freedomTags,
	}
}
