package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

// This file answers where a tool a plugin requires is installed, for a backend
// that starts it itself (API-23, tools/resolve).

const methodToolsResolve = pluginhost.MethodPrefix + "tools/resolve"

var errNoToolResolver = errors.New("this host resolves no tools")

// ToolInstallation is a tool the host would run.
type ToolInstallation struct {
	Executable string `json:"executable"`
	// Home and Version are empty when the installation has none or the host does
	// not know them.
	Home    string `json:"home,omitempty"`
	Version string `json:"version,omitempty"`
	// Environment is what the tool needs on top of the starting process's own.
	Environment map[string]string `json:"environment"`
}

// PluginToolResolver resolves a tool plugin pluginID requires, through the same
// layers as a run's tool and the commands the plugin's installers installed.
// workspaceRoot is empty for the choices of this machine.
type PluginToolResolver func(ctx context.Context, pluginID, workspaceRoot, tool string) (ToolInstallation, error)

func (s *Service) handleToolsResolve(ctx context.Context, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	caller, ok := pluginhost.CallerFrom(ctx)
	if !ok {
		return nil, failure(pluginhost.CodeHostFailure, "the request has no calling plugin")
	}
	var request struct {
		Tool    string      `json:"tool"`
		Context *ContextRef `json:"context"`
	}
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, invalidParams(err)
	}
	workspaceRoot := ""
	if request.Context != nil {
		workspace, err := s.Contexts.Lookup(*request.Context)
		if err != nil {
			return nil, contextFailure(err)
		}
		workspaceRoot = workspace.Path
	}
	_, manifest, err := s.installedPlugin(ctx, caller.PluginID)
	if err != nil {
		return nil, failure(pluginhost.CodeHostFailure, err.Error())
	}
	// The declaration is the grant: Core validated the list when it admitted the plugin.
	var declared struct {
		RequiresTools []string `json:"requiresTools"`
	}
	if err := json.Unmarshal(manifest, &declared); err != nil {
		return nil, failure(pluginhost.CodeHostFailure, err.Error())
	}
	if !slices.Contains(declared.RequiresTools, request.Tool) {
		return nil, failure("plugin.host.permissionDenied", "The manifest does not list the tool in requiresTools.")
	}
	if s.Tools == nil {
		return nil, toolUnresolved(request.Tool, errNoToolResolver)
	}
	resolved, err := s.Tools(ctx, caller.PluginID, workspaceRoot, request.Tool)
	if err != nil || resolved.Executable == "" {
		return nil, toolUnresolved(request.Tool, err)
	}
	if resolved.Environment == nil {
		resolved.Environment = map[string]string{}
	}
	return marshalResult(resolved)
}

// toolUnresolved is the contract's failure for a tool without an executable. A
// refused choice of the user, such as a pinned installation that is gone, is
// unusable; anything else was not found.
func toolUnresolved(tool string, err error) *pluginhost.Failure {
	refusal := failure("plugin.host.toolUnresolved", "The tool resolves to no executable.")
	reason := "notFound"
	if err != nil {
		refusal.Message = err.Error()
		var unavailable *toolchain.UnavailableError
		if errors.As(err, &unavailable) && unavailable.Terminal {
			reason = "unusable"
		}
	}
	refusal.Details, _ = json.Marshal(map[string]string{"tool": tool, "reason": reason})
	return refusal
}
