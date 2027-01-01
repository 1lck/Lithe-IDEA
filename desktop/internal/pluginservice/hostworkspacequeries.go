package pluginservice

import (
	"context"
	"encoding/json"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

// Note: 工作区授权与连接生命周期见 .agents/notes/implemented/architecture/2026-12-31-ide-mcp-module.md
// WorkspaceActionHost owns the live project, including its documents and
// execution history. The dispatcher never accepts a method from request data.
type WorkspaceActionHost interface {
	WorkspaceAction(context.Context, WorkspaceContext, string, json.RawMessage) any
}

func (s *Service) registerWorkspaceActions(host WorkspaceActionHost) error {
	for _, action := range []string{
		"diagnostics/read", "diagnostics/checkDocument", "symbols/query",
		"build/inspect", "build/reload", "build/setOption", "build/execute",
		"run/listConfigurations", "run/startConfiguration", "run/restartOperation",
		"operations/list", "operations/readOutput", "operations/stop",
	} {
		if err := s.HostServices.Register(pluginhost.MethodPrefix+action, func(ctx context.Context, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
			return s.handleWorkspaceAction(ctx, host, action, params)
		}); err != nil {
			return err
		}
	}
	return nil
}

// Core validates each closed parameter set and the method grant. Resolve the
// context independently and check both lifetimes again after a possible wait.
func (s *Service) handleWorkspaceAction(ctx context.Context, host WorkspaceActionHost, action string, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	var input struct {
		Context ContextRef `json:"context"`
	}
	if err := json.Unmarshal(params, &input); err != nil {
		return nil, invalidParams(err)
	}
	_, session, refusal := s.buildCaller(ctx)
	if refusal != nil {
		return nil, refusal
	}
	workspace, err := s.Contexts.Lookup(input.Context)
	if err != nil {
		return nil, contextFailure(err)
	}
	if !workspace.Trusted || workspace.Path == "" {
		return nil, failure(pluginhost.CodePermissionDenied, "A trusted local workspace is required.")
	}
	result := host.WorkspaceAction(ctx, workspace, action, params)
	if ctx.Err() != nil || session.isEnded() {
		return nil, failure(pluginhost.CodeCancelled, "The requesting session ended.")
	}
	current, err := s.Contexts.Lookup(input.Context)
	if err != nil {
		return nil, contextFailure(err)
	}
	if current != workspace {
		return nil, contextFailure(ErrContextExpired)
	}
	return marshalResult(result)
}
