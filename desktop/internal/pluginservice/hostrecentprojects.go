package pluginservice

import (
	"context"
	"encoding/json"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

// The recent projects methods (plan API-05) let a plugin read and manage the
// welcome screen's list. Core checks the shape, bounds and grants; the window
// owns the merge, the store and the publication to the other windows. Read and
// write are separate method grants, so the install confirmation shows them apart.
const (
	methodRecentProjectsList        = pluginhost.MethodPrefix + "workspace/recentProjects.list"
	methodRecentProjectsEdit        = pluginhost.MethodPrefix + "workspace/recentProjects.edit"
	methodRecentProjectsSetCapacity = pluginhost.MethodPrefix + "workspace/recentProjects.setCapacity"
)

func (s *Service) handleRecentProjectsList(ctx context.Context, _ json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	result, err := s.workbench.RecentProjectsList(ctx)
	if err != nil {
		return nil, hostFailureOf(err)
	}
	return marshalHostResult(result)
}

func (s *Service) handleRecentProjectsEdit(ctx context.Context, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	var request struct {
		Operations json.RawMessage `json:"operations"`
		DryRun     bool            `json:"dryRun"`
	}
	if err := decodeStrict(params, &request); err != nil {
		return nil, invalidParams(err)
	}
	result, err := s.workbench.RecentProjectsEdit(ctx, request.Operations, request.DryRun)
	if err != nil {
		return nil, hostFailureOf(err)
	}
	return marshalHostResult(result)
}

func (s *Service) handleRecentProjectsSetCapacity(ctx context.Context, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	var request struct {
		Capacity int  `json:"capacity"`
		DryRun   bool `json:"dryRun"`
	}
	if err := decodeStrict(params, &request); err != nil {
		return nil, invalidParams(err)
	}
	result, err := s.workbench.RecentProjectsSetCapacity(ctx, request.Capacity, request.DryRun)
	if err != nil {
		return nil, hostFailureOf(err)
	}
	return marshalHostResult(result)
}

func marshalHostResult(result any) (json.RawMessage, *pluginhost.Failure) {
	answer, err := json.Marshal(result)
	if err != nil {
		return nil, failure(pluginhost.CodeHostFailure, err.Error())
	}
	return answer, nil
}
