package workbench

import (
	"context"
	"encoding/json"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// A request never follows a window to another workspace, even at the same path.
type workspaceAccess struct {
	workspaceKey string
	ref          pluginservice.ContextRef
}

// Only the current operation is retained on the window thread.
type workspaceExecutions struct {
	current       *workspaceOperation
	epoch         string
	nextOperation int
}

func (w pluginWorkbench) WorkspaceAction(ctx context.Context, ws pluginservice.WorkspaceContext, method string, params json.RawMessage) any {
	return w.app.dispatchWorkspaceAction(ctx, &workspaceAccess{workspaceKey: ws.Path, ref: ws.ContextRef}, method, params)
}

// Domain failures have stable codes. Transport and grant failures use the
// plugin host's JSON-RPC failure path.
func workspaceActionFailure(code, message string) map[string]any {
	return map[string]any{"error": map[string]string{"code": code, "message": message}}
}
