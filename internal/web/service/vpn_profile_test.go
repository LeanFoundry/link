package service_test

import (
	"cmp"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func TestSingboxOutbound(t *testing.T) {
	const base = "vless://id-1@vpn.example.com:443?"
	const head = `"server":"vpn.example.com","server_port":443`
	cases := []struct{ name, query, want string }{
		{
			"vision", "type=tcp&security=tls&sni=a.example.com&alpn=h2,http/1.1&flow=xtls-rprx-vision-udp443",
			`{"flow":"xtls-rprx-vision",` + head + `,"tag":"vpn","tls":{"alpn":["h2","http/1.1"],"enabled":true,"server_name":"a.example.com"},"type":"vless","uuid":"id-1"}`,
		},
		{
			"grpc", "type=grpc&security=none&serviceName=svc",
			`{` + head + `,"tag":"vpn","transport":{"service_name":"svc","type":"grpc"},"type":"vless","uuid":"id-1"}`,
		},
		{
			"ws early data", "type=ws&security=none&host=h.example.com&path=%2Fws%3Fed%3D2048",
			`{` + head + `,"tag":"vpn","transport":{"early_data_header_name":"Sec-WebSocket-Protocol","headers":{"Host":"h.example.com"},"max_early_data":2048,"path":"/ws","type":"ws"},"type":"vless","uuid":"id-1"}`,
		},
		{
			"httpupgrade over tls", "type=httpupgrade&security=tls&path=%2Fup",
			`{` + head + `,"tag":"vpn","tls":{"alpn":["http/1.1"],"enabled":true,"server_name":"vpn.example.com"},"transport":{"host":"vpn.example.com","path":"/up","type":"httpupgrade"},"type":"vless","uuid":"id-1"}`,
		},
		{
			"reality", "type=tcp&security=reality&sni=decoy.example.com&pbk=PBKvalue&sid=ab12&fp=firefox",
			`{` + head + `,"tag":"vpn","tls":{"enabled":true,"reality":{"enabled":true,"public_key":"PBKvalue","short_id":"ab12"},"server_name":"decoy.example.com","utls":{"enabled":true,"fingerprint":"firefox"}},"type":"vless","uuid":"id-1"}`,
		},
		{"xhttp", "type=xhttp&security=none&path=%2Fx", ""},
		{"mkcp", "type=kcp&security=none", ""},
		{"tcp http obfuscation", "type=tcp&headerType=http&security=none", ""},
		{"vless encryption", "type=tcp&encryption=mlkem768x25519plus.native.0rtt.key", ""},
		{"pinned certificate", "type=tcp&security=tls&pcs=ab12", ""},
		{"grpc custom path", "type=grpc&serviceName=%2Fa%2FTun%7CMulti", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			outbound, ok := service.SingboxOutbound(base + tc.query)
			got := ""
			if ok {
				raw, err := json.Marshal(outbound)
				if err != nil {
					t.Fatal(err)
				}
				got = string(raw)
			}
			if got != tc.want {
				t.Fatalf("outbound = %s\nwant       %s", got, tc.want)
			}
		})
	}
}

const (
	profileUUID = "11111111-2222-4333-8444-555555555555"
	profilePin  = "2rntoXAxwjmmb9O7/kGcwl9VpL8cjFgcbO19s5maT7Y="
)

// profileInbound carries its own TLS-less endpoints, which the connection must replace.
const profileStream = `{"network":"ws","security":"none","wsSettings":{"path":"/vless","host":"ws.example.com"},` +
	`"externalProxy":[{"forceTls":"tls","dest":"old-a.example.com","port":2053},{"forceTls":"tls","dest":"old-b.example.com","port":2083}]}`

func wsOutbound(server, port, sni string) string {
	return `{"type":"vless","tag":"vpn","server":"` + server + `","server_port":` + port + `,"uuid":"` + profileUUID + `",` +
		`"tls":{"enabled":true,"server_name":"` + sni + `","alpn":["http/1.1"]},` +
		`"transport":{"type":"ws","path":"/vless","headers":{"Host":"` + server + `"}}}`
}

func hysteriaOutbound(sni, pin string) string {
	return `{"type":"hysteria2","tag":"vpn","server":"udp.example.com","server_port":8443,"password":"` + profileUUID + `",` +
		`"tls":{"enabled":true,"server_name":"` + sni + `","alpn":["h3"]` + pin + `}}`
}

func wantProfile(outbound, routeAddress, lastRules, final, dns, dnsType string) string {
	return `{"log":{"level":"info","timestamp":true},` +
		`"dns":{"servers":[{"tag":"local-dns","type":"udp","server":"1.1.1.1"},` +
		`{"tag":"remote-dns","type":"` + dnsType + `","server":"` + dns + `","detour":"vpn"}],"final":"remote-dns"},` +
		`"inbounds":[{"type":"tun","tag":"tun-in","address":["172.19.0.1/30"],"mtu":1400,"auto_route":true,` +
		`"strict_route":true,"stack":"system"` + routeAddress + `}],` +
		`"outbounds":[` + outbound + `,{"type":"direct","tag":"direct"}],` +
		`"route":{"default_domain_resolver":"local-dns","auto_detect_interface":true,` +
		`"rules":[{"action":"sniff"},{"protocol":"dns","action":"hijack-dns"}` + lastRules + `],"final":"` + final + `"}}`
}

func TestVPNProfilePerConnectionAndMode(t *testing.T) {
	connections := []struct {
		name     string
		input    service.VPNProfile
		outbound string
	}{
		{
			"ws-cdn",
			service.VPNProfile{Type: "ws-cdn", Address: "cdn.example.com", Port: 443, SNI: "cdn.example.com"},
			wsOutbound("cdn.example.com", "443", "cdn.example.com"),
		},
		{
			"ws-direct",
			service.VPNProfile{Type: "ws-direct", Address: "direct.example.com", Port: 8443, SNI: "sni.example.com"},
			wsOutbound("direct.example.com", "8443", "sni.example.com"),
		},
		{
			"hysteria2 pinned",
			service.VPNProfile{Type: "hysteria2", Address: "udp.example.com", Port: 8443, SNI: "sni.example.com", PublicKeySHA256: profilePin},
			hysteriaOutbound("sni.example.com", `,"certificate_public_key_sha256":["`+profilePin+`"]`),
		},
		{
			"hysteria2 unpinned without SNI",
			service.VPNProfile{Type: "hysteria2", Address: "udp.example.com", Port: 8443},
			hysteriaOutbound("udp.example.com", ""),
		},
	}

	const all = `"10.0.0.0/8","172.16.0.0/12","192.168.0.0/16"`
	const custom = `"192.168.10.0/24","10.9.0.0/16"`
	const private = `,{"ip_is_private":true,"outbound":"direct"}`
	allRanges := []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}
	customRanges := []string{"192.168.10.0/24", "10.9.0.0/16"}
	modes := []struct {
		name                           string
		mode                           service.VPNMode
		ranges                         []string
		dns                            string
		routeAddress, lastRules, final string
		dnsType                        string
	}{
		{
			"split all", service.VPNModeSplit, allRanges, "1.1.1.1",
			`,"route_address":[` + all + `,"1.1.1.1/32","76.76.2.11/32"]`, `,{"ip_cidr":[` + all + `,"1.1.1.1/32","76.76.2.11/32"],"outbound":"vpn"}`, "direct", "",
		},
		{
			"split custom", service.VPNModeSplit, customRanges, "9.9.9.9",
			`,"route_address":[` + custom + `,"9.9.9.9/32","76.76.2.11/32"]`, `,{"ip_cidr":[` + custom + `,"9.9.9.9/32","76.76.2.11/32"],"outbound":"vpn"}`, "direct", "",
		},
		{
			"split none", service.VPNModeSplit, nil, "1.1.1.1",
			`,"route_address":["1.1.1.1/32","76.76.2.11/32"]`, `,{"ip_cidr":["1.1.1.1/32","76.76.2.11/32"],"outbound":"vpn"}`, "direct", "",
		},
		{
			// The server opens only port 53 on a private DNS server outside the ranges.
			"split private dns", service.VPNModeSplit, customRanges, "192.168.1.53",
			`,"route_address":[` + custom + `,"192.168.1.53/32","76.76.2.11/32"]`, `,{"ip_cidr":[` + custom + `,"192.168.1.53/32","76.76.2.11/32"],"outbound":"vpn"}`, "direct", "udp",
		},
		{"full all", service.VPNModeFull, allRanges, "1.1.1.1", "", `,{"ip_cidr":[` + all + `],"outbound":"vpn"}` + private, "vpn", ""},
		{"full custom", service.VPNModeFull, customRanges, "9.9.9.9", "", `,{"ip_cidr":[` + custom + `],"outbound":"vpn"}` + private, "vpn", ""},
		{"full none", service.VPNModeFull, nil, "1.1.1.1", "", private, "vpn", ""},
	}

	for _, conn := range connections {
		for _, mode := range modes {
			t.Run(conn.name+"/"+mode.name, func(t *testing.T) {
				input := conn.input
				input.UUID, input.Email = profileUUID, "user@example.com"
				var inbound *model.Inbound
				if input.Type != "hysteria2" {
					inbound = &model.Inbound{Id: 1, Protocol: model.VLESS, Port: 10000, Settings: `{"decryption":"none"}`, StreamSettings: profileStream}
				}

				outbound, err := service.VPNOutbound(input, inbound)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := service.RenderVPNProfile(outbound, mode.ranges, mode.dns, mode.mode)
				if err != nil {
					t.Fatal(err)
				}

				want := wantProfile(conn.outbound, mode.routeAddress, mode.lastRules, mode.final, mode.dns, cmp.Or(mode.dnsType, "https"))
				var gotDoc, wantDoc any
				if err := json.Unmarshal([]byte(want), &wantDoc); err != nil {
					t.Fatalf("bad expectation: %v", err)
				}
				if err := json.Unmarshal(raw, &gotDoc); err != nil || !reflect.DeepEqual(gotDoc, wantDoc) {
					t.Fatalf("profile = %s\nwant %s", raw, want)
				}
				if inbound != nil && inbound.StreamSettings != profileStream {
					t.Fatalf("caller's inbound was rewritten: %s", inbound.StreamSettings)
				}
			})
		}
	}
}
