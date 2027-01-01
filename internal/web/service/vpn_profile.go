package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

type VPNMode string

const (
	VPNModeSplit VPNMode = "split"
	VPNModeFull  VPNMode = "full"
)

// controlDAddress is p2.freedns.controld.com. Android could not reach it as Private DNS in split
// mode, so the tunnel carries it.
const controlDAddress = "76.76.2.11/32"

// VPNProfile describes one device on one connection.
type VPNProfile struct {
	Type            string // "ws-cdn", "ws-direct" or "hysteria2"
	Address         string
	Port            int
	SNI             string
	PublicKeySHA256 string
	UUID            string
	Email           string
}

// VPNOutbound is the sing-box outbound; inbound is only read for WebSocket connections.
func VPNOutbound(p VPNProfile, inbound *model.Inbound) (map[string]any, error) {
	switch p.Type {
	case "ws-cdn", "ws-direct":
		outbound, ok := SingboxOutbound(connectionLink(p, inbound))
		if !ok {
			return nil, errors.New("sing-box does not support this endpoint")
		}
		return outbound, nil
	case "hysteria2":
		return hysteriaOutbound(p), nil
	default:
		return nil, fmt.Errorf("unknown connection type %q", p.Type)
	}
}

// RenderVPNProfile wraps an outbound tagged "vpn" in the tunnel, DNS and routes of mode.
func RenderVPNProfile(outbound map[string]any, ranges []string, dnsServer string, mode VPNMode) ([]byte, error) {
	tun := map[string]any{
		"type":         "tun",
		"tag":          "tun-in",
		"address":      []string{"172.19.0.1/30"},
		"mtu":          1400,
		"auto_route":   true,
		"strict_route": true,
		"stack":        "system",
	}
	rules := []map[string]any{
		{"action": "sniff"},
		{"protocol": "dns", "action": "hijack-dns"},
	}
	var final string
	switch mode {
	case VPNModeSplit:
		routed := slices.Concat(ranges, []string{dnsServer + "/32", controlDAddress})
		tun["route_address"] = routed
		rules = append(rules, map[string]any{"ip_cidr": routed, "outbound": "vpn"})
		final = "direct"
	case VPNModeFull:
		if len(ranges) > 0 {
			rules = append(rules, map[string]any{"ip_cidr": ranges, "outbound": "vpn"})
		}
		rules = append(rules, map[string]any{"ip_is_private": true, "outbound": "direct"})
		final = "vpn"
	default:
		return nil, fmt.Errorf("unknown VPN mode %q", mode)
	}

	raw, err := json.MarshalIndent(map[string]any{
		"log": map[string]any{"level": "info", "timestamp": true},
		"dns": map[string]any{
			"servers": []map[string]any{
				// Resolves the VPN server itself before the tunnel is up, so it stays public.
				{"tag": "local-dns", "type": "udp", "server": "1.1.1.1"},
				{"tag": "remote-dns", "type": DNSType(dnsServer), "server": dnsServer, "detour": "vpn"},
			},
			"final": "remote-dns",
		},
		"inbounds":  []map[string]any{tun},
		"outbounds": []map[string]any{outbound, {"type": "direct", "tag": "direct"}},
		"route": map[string]any{
			"default_domain_resolver": "local-dns",
			"auto_detect_interface":   true,
			"rules":                   rules,
			"final":                   final,
		},
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

// DNSType is how a profile queries the DNS server. A private one is reachable on
// port 53 only, so DoH would be refused there.
func DNSType(server string) string {
	if ip, err := netip.ParseAddr(server); err == nil && ip.IsPrivate() {
		return "udp"
	}
	return "https"
}

// ownEndpoint is the inbound's own externalProxy entry for this address, nil when it has none.
func ownEndpoint(stream map[string]any, address string, port int) map[string]any {
	proxies, _ := stream["externalProxy"].([]any)
	for _, proxy := range proxies {
		if entry, ok := proxy.(map[string]any); ok && entry["dest"] == address && entry["port"] == float64(port) {
			return entry
		}
	}
	return nil
}

// connectionLink is the panel's share link for the inbound as reached through this connection.
// It skips fallback projection, which would replace the connection's endpoint with the master's.
func connectionLink(p VPNProfile, inbound *model.Inbound) string {
	stream := unmarshalStreamSettings(inbound.StreamSettings)
	// The inbound's own entry for this address can name another SNI, fingerprint or ALPN.
	endpoint := ownEndpoint(stream, p.Address, p.Port)
	if endpoint == nil {
		endpoint = map[string]any{"forceTls": "tls", "dest": p.Address, "port": p.Port, "sni": p.SNI}
		if ws, ok := stream["wsSettings"].(map[string]any); ok && net.ParseIP(p.Address) == nil {
			ws["host"] = p.Address
		}
	}
	stream["externalProxy"] = []any{endpoint}
	raw, err := json.Marshal(stream)
	if err != nil {
		return ""
	}
	clone := *inbound
	clone.StreamSettings = string(raw)
	builder := &vlessLinkBuilder{}
	builder.primeLinkClients(clone.Id, []model.Client{{ID: p.UUID, Email: p.Email}}, true)
	return builder.genVlessLink(&clone, p.Email)
}

func hysteriaOutbound(p VPNProfile) map[string]any {
	sni := p.SNI
	if sni == "" {
		sni = p.Address
	}
	tls := map[string]any{"enabled": true, "server_name": sni, "alpn": []string{"h3"}}
	if p.PublicKeySHA256 != "" {
		tls["certificate_public_key_sha256"] = []string{p.PublicKeySHA256}
	}
	return map[string]any{
		"type":        "hysteria2",
		"tag":         "vpn",
		"server":      p.Address,
		"server_port": p.Port,
		"password":    p.UUID,
		"tls":         tls,
	}
}

var singboxFingerprints = []string{"chrome", "firefox", "edge", "safari", "360", "qq", "ios", "android", "random", "randomized"}

// SingboxOutbound translates a VLESS share link, the panel's full description of an
// endpoint, into a sing-box outbound; ok is false when sing-box cannot speak it.
func SingboxOutbound(link string) (outbound map[string]any, ok bool) {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "vless" || u.User == nil {
		return nil, false
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		return nil, false
	}
	q := u.Query()
	// VLESS encryption, finalmask and certificate pinning have no equivalent here.
	if enc := q.Get("encryption"); (enc != "" && enc != "none") || q.Get("fm") != "" || q.Get("pcs") != "" || q.Get("vcn") != "" {
		return nil, false
	}
	server := u.Hostname()
	outbound = map[string]any{
		"type":        "vless",
		"tag":         "vpn",
		"server":      server,
		"server_port": port,
		"uuid":        u.User.Username(),
	}
	switch q.Get("flow") {
	case "":
	case "xtls-rprx-vision", "xtls-rprx-vision-udp443":
		outbound["flow"] = "xtls-rprx-vision"
	default:
		return nil, false
	}

	sni := q.Get("sni")
	if sni == "" {
		sni = server
	}
	var tls map[string]any
	switch security := q.Get("security"); security {
	case "", "none":
	case "tls", "reality":
		tls = map[string]any{"enabled": true, "server_name": sni}
		if alpn := q.Get("alpn"); alpn != "" {
			tls["alpn"] = strings.Split(alpn, ",")
		}
		fingerprint := q.Get("fp")
		if security == "reality" {
			if q.Get("pbk") == "" {
				return nil, false
			}
			// sing-box requires uTLS for REALITY.
			if !slices.Contains(singboxFingerprints, fingerprint) {
				fingerprint = "chrome"
			}
			tls["reality"] = map[string]any{"enabled": true, "public_key": q.Get("pbk"), "short_id": q.Get("sid")}
		}
		if slices.Contains(singboxFingerprints, fingerprint) {
			tls["utls"] = map[string]any{"enabled": true, "fingerprint": fingerprint}
		}
		outbound["tls"] = tls
	default:
		return nil, false
	}

	host := q.Get("host")
	switch network := q.Get("type"); network {
	case "", "tcp", "raw":
		if q.Get("headerType") == "http" {
			return nil, false
		}
	case "grpc":
		// A leading slash is Xray's custom method path, which sing-box cannot express.
		serviceName := q.Get("serviceName")
		if strings.HasPrefix(serviceName, "/") {
			return nil, false
		}
		outbound["transport"] = map[string]any{"type": "grpc", "service_name": serviceName}
	case "ws", "httpupgrade":
		path, earlyData := splitEarlyData(q.Get("path"))
		if host == "" {
			host = sni
		}
		transport := map[string]any{"type": network, "path": path}
		if network == "ws" {
			transport["headers"] = map[string]string{"Host": host}
			if earlyData > 0 {
				transport["max_early_data"] = earlyData
				transport["early_data_header_name"] = "Sec-WebSocket-Protocol"
			}
		} else {
			transport["host"] = host
		}
		outbound["transport"] = transport
		if tls != nil {
			tls["alpn"] = []string{"http/1.1"}
		}
	default:
		return nil, false
	}
	return outbound, true
}

// splitEarlyData removes Xray's "?ed=N" early-data marker from a transport path.
func splitEarlyData(path string) (string, int) {
	if path == "" {
		return "/", 0
	}
	u, err := url.Parse(path)
	if err != nil {
		return path, 0
	}
	q := u.Query()
	earlyData, err := strconv.Atoi(q.Get("ed"))
	if err != nil {
		return path, 0
	}
	q.Del("ed")
	u.RawQuery = q.Encode()
	return u.String(), earlyData
}
