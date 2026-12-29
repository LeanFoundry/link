package service

import "slices"

// DeleteAllFromInbound empties one inbound: clients that other inbounds also
// carry are only detached. Deleted counts both kinds.
func (s *ClientService) DeleteAllFromInbound(inboundSvc *InboundService, inboundId int) (BulkDeleteResult, bool, error) {
	var result BulkDeleteResult
	emails, err := inboundSvc.EmailsByInbound(inboundId)
	if err != nil || len(emails) == 0 {
		return result, false, err
	}

	var shared, orphaned []string
	for _, email := range emails {
		ids, err := s.GetInboundIdsForEmail(nil, email)
		if err != nil {
			return result, false, err
		}
		if slices.ContainsFunc(ids, func(id int) bool { return id != inboundId }) {
			shared = append(shared, email)
		} else {
			orphaned = append(orphaned, email)
		}
	}

	detached, needRestart, err := s.BulkDetach(inboundSvc, shared, []int{inboundId})
	if err != nil {
		return result, needRestart, err
	}
	result, deleteNeedsRestart, err := s.BulkDelete(inboundSvc, orphaned, false)
	result.Deleted += len(detached.Detached)
	for _, msg := range detached.Errors {
		result.Skipped = append(result.Skipped, BulkDeleteReport{Reason: msg})
	}
	return result, needRestart || deleteNeedsRestart, err
}
