package pluginservice

import (
	"context"
	"encoding/json"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

// methodRecentProjectsImport merges a migration plugin's dated entries into
// the application's recent projects list (plan API-05). Core checks the shape
// and bounds and grants the method only to a plugin that declares
// workspace.recentProjects.import; the window owns the merge, the store and
// the publication to the other windows.
const methodRecentProjectsImport = pluginhost.MethodPrefix + "workspace/recentProjects.importEntries"

func (s *Service) handleImportRecentProjects(ctx context.Context, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	var request struct {
		Entries []RecentProjectEntry `json:"entries"`
	}
	if err := decodeStrict(params, &request); err != nil {
		return nil, invalidParams(err)
	}
	result, err := s.workbench.ImportRecentProjects(ctx, request.Entries)
	if err != nil {
		return nil, hostFailureOf(err)
	}
	answer, err := json.Marshal(result)
	if err != nil {
		return nil, failure(pluginhost.CodeHostFailure, err.Error())
	}
	return answer, nil
}
