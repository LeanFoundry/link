package service

import (
	"fmt"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// vlessLinkBuilder renders the VLESS share links the panel shows: admin
// QR/copy, export-all and the /me portal. Per-request state lives on the
// instance, so build one per call.
type vlessLinkBuilder struct {
	address             string
	remarkTemplate      string
	inboundService      InboundService
	settingService      SettingService
	statsByEmail        map[string]xray.ClientTraffic
	clientsByInbound    map[int]map[string]model.Client
	fullyPrimedInbounds map[int]bool
	settingsByInbound   map[int]map[string]any
}

// newVlessLinkBuilder prepares one request: loopback host fallback and the
// remark settings.
func newVlessLinkBuilder(host string) *vlessLinkBuilder {
	s := &vlessLinkBuilder{}
	if !isRoutableHost(host) {
		if isLoopbackHost(host) {
			host = "localhost"
		}
	}
	s.address = host
	s.statsByEmail = map[string]xray.ClientTraffic{}
	s.clientsByInbound = map[int]map[string]model.Client{}
	s.fullyPrimedInbounds = map[int]bool{}
	s.settingsByInbound = map[int]map[string]any{}
	s.remarkTemplate, _ = s.settingService.GetRemarkTemplate()
	return s
}

// clientLinks returns the links of one client on one inbound, one per line entry.
func (s *vlessLinkBuilder) clientLinks(inbound *model.Inbound, email string) []string {
	s.projectThroughFallbackMaster(inbound)
	return splitLinkLines(s.genVlessLink(inbound, email))
}

// inboundLinks builds the links for every distinct client of one inbound,
// deduplicated by email.
func (s *vlessLinkBuilder) inboundLinks(inbound *model.Inbound) []string {
	clients, err := s.clientsForLinkExport(inbound)
	if err != nil {
		return nil
	}
	s.primeLinkClients(inbound.Id, clients, true)
	s.projectThroughFallbackMaster(inbound)
	var out []string
	seen := make(map[string]struct{}, len(clients))
	for _, client := range clients {
		key := strings.ToLower(client.Email)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, splitLinkLines(s.genVlessLink(inbound, client.Email))...)
	}
	return out
}

// subLinks returns the links of every enabled VLESS inbound carrying a client
// with this subId, in the subscription order, skipping excluded inbounds.
func (s *vlessLinkBuilder) subLinks(subId string) ([]string, error) {
	var inbounds []*model.Inbound
	err := database.GetDB().Model(model.Inbound{}).Where(`id in (
		SELECT DISTINCT inbounds.id
		FROM inbounds
		JOIN client_inbounds ON client_inbounds.inbound_id = inbounds.id
		JOIN clients ON clients.id = client_inbounds.client_id
		WHERE inbounds.protocol = ? AND clients.sub_id = ? AND inbounds.enable = ?
	)`, model.VLESS, subId, true).Order("sub_sort_index ASC").Order("id ASC").Find(&inbounds).Error
	if err != nil {
		return nil, err
	}
	var out []string
	for _, inbound := range inbounds {
		if inbound.ExcludeFromSub {
			continue
		}
		clients, err := s.inboundService.GetClientsBySubId(inbound.Id, subId)
		if err != nil {
			logger.Error("vless links - GetClientsBySubId: unable to get clients from inbound")
			continue
		}
		s.primeLinkClients(inbound.Id, clients, false)
		s.projectThroughFallbackMaster(inbound)
		seen := make(map[string]struct{}, len(clients))
		for _, client := range clients {
			key := strings.ToLower(client.Email)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, splitLinkLines(s.genVlessLink(inbound, client.Email))...)
		}
	}
	return out, nil
}

func splitLinkLines(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func vlessRouteOf(ep map[string]any) string {
	v, _ := ep["vlessRoute"].(string)
	return v
}

func (s *vlessLinkBuilder) genVlessLink(inbound *model.Inbound, email string) string {
	if inbound.Protocol != model.VLESS {
		return ""
	}
	address := s.resolveInboundAddress(inbound)
	stream := unmarshalStreamSettings(inbound.StreamSettings)
	client, ok := s.clientForLink(inbound, email)
	if !ok {
		return ""
	}
	uuid := client.ID
	port := inbound.Port
	streamNetwork, _ := stream["network"].(string)
	params := make(map[string]string)
	params["type"] = streamNetwork

	settings := s.linkSettings(inbound)
	params["encryption"] = vlessClientEncryption(settings)

	applyShareNetworkParams(stream, streamNetwork, params)
	if finalmask, ok := stream["finalmask"].(map[string]any); ok {
		applyFinalMaskParams(finalmask, params)
	}
	security, _ := stream["security"].(string)
	switch security {
	case "tls":
		applyShareTLSParams(stream, params)
	case "reality":
		applyShareRealityParams(stream, params, subKey(client))
		params["support-x25519mlkem768"] = "true"
	default:
		params["security"] = "none"
	}
	if len(client.Flow) > 0 && !inbound.DisableFlow && vlessFlowAllowed(streamNetwork, security, settings) {
		params["flow"] = client.Flow
	}

	externalProxies, _ := stream["externalProxy"].([]any)

	if len(externalProxies) > 0 {
		links := make([]string, 0, len(externalProxies))
		for _, raw := range externalProxies {
			ep, _ := raw.(map[string]any)
			dest, _ := ep["dest"].(string)
			epPort, _ := ep["port"].(float64)
			forceTls, _ := ep["forceTls"].(string)
			securityToApply := security
			if forceTls != "same" {
				securityToApply = forceTls
			}
			epParams := cloneStringMap(params)
			dropBaseRealityParams(epParams, security, securityToApply)
			applyExternalProxyTLSParams(ep, epParams, securityToApply)
			extra, _ := ep["remark"].(string)
			link := fmt.Sprintf("vless://%s@%s", applyVlessRoute(uuid, vlessRouteOf(ep)), joinHostPort(dest, int(epPort)))
			links = append(links, buildLinkWithParamsAndSecurity(link, epParams, s.genRemark(inbound, email, extra, streamNetwork), securityToApply, forceTls == "none"))
		}
		return strings.Join(links, "\n")
	}

	link := fmt.Sprintf("vless://%s@%s", uuid, joinHostPort(address, port))
	return buildLinkWithParams(link, params, s.genRemark(inbound, email, "", streamNetwork))
}

func buildLinkWithParamsAndSecurity(link string, params map[string]string, fragment, security string, omitTLSFields bool) string {
	return appendQueryAndFragment(link, params, fragment, security, omitTLSFields)
}

// dropBaseRealityParams removes the parameters that only mean something on a
// reality link once a host forces the endpoint to plain TLS or no TLS.
func dropBaseRealityParams(params map[string]string, baseSecurity, securityToApply string) {
	if baseSecurity != "reality" || securityToApply == "reality" {
		return
	}
	// sni and fp name the master's reality dest, not this endpoint's own
	// certificate; the host's values are re-applied right after this.
	for _, k := range []string{
		"pbk",
		"sid",
		"spx",
		"pqv",
		"support-x25519mlkem768",
		"sni",
		"fp",
	} {
		delete(params, k)
	}
}
