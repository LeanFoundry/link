package service

import (
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
)

func (s *InboundService) GetSubLinks(host, subId string) ([]string, error) {
	return newVlessLinkBuilder(host).subLinks(subId)
}

func (s *InboundService) GetAllInboundLinks(host string, userId int) ([]string, error) {
	inbounds, err := s.GetInbounds(userId)
	if err != nil {
		return nil, err
	}
	builder := newVlessLinkBuilder(host)
	var links []string
	for _, inbound := range inbounds {
		links = append(links, builder.inboundLinks(inbound)...)
	}
	return links, nil
}

// GetInboundClientLinks returns the client's links on this inbound only; it may rewrite the
// passed inbound to its fallback master's endpoint.
func (s *InboundService) GetInboundClientLinks(host string, inbound *model.Inbound, email string) []string {
	return newVlessLinkBuilder(host).clientLinks(inbound, email)
}

func (s *InboundService) GetAllClientLinks(host string, email string) ([]string, error) {
	if email == "" {
		return nil, common.NewError("client email is required")
	}
	rec, err := s.clientService.GetRecordByEmail(nil, email)
	if err != nil {
		return nil, err
	}
	inboundIds, err := s.clientService.GetInboundIdsForRecord(rec.Id)
	if err != nil {
		return nil, err
	}
	builder := newVlessLinkBuilder(host)
	var links []string
	for _, ibId := range inboundIds {
		inbound, getErr := s.GetInbound(ibId)
		if getErr != nil {
			return nil, getErr
		}
		links = append(links, builder.clientLinks(inbound, email)...)
	}
	return links, nil
}
