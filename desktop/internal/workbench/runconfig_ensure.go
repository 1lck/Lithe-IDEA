package workbench

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// ensurePluginRunConfiguration serves `lithe/host/run/ensureConfiguration`
// (API-29): validates and reuses or creates a local configuration of the
// calling plugin's own declared `runConfigurationTypes`, applies Core's
// guarded file changes atomically, refreshes the project's configurations, and
// optionally selects and launches the resulting configuration in the title bar.
func (a *App) ensurePluginRunConfiguration(ctx context.Context, request pluginservice.RunEnsureRequest) (pluginservice.RunEnsureResult, error) {
	type snapshot struct {
		project     *project
		root        string
		preferredID string
		err         error
	}
	checked := make(chan snapshot, 1)
	a.post(func(a *App) {
		p := a.project
		if p == nil || filepath.Clean(p.root) != filepath.Clean(request.WorkspaceRoot) || (p.ctx != nil && p.ctx.Err() != nil) {
			checked <- snapshot{err: &pluginservice.HostError{Code: pluginservice.CodeContextExpired, Message: "The workspace is no longer open."}}
			return
		}
		if p.remote != nil {
			checked <- snapshot{err: &pluginservice.HostError{Code: pluginservice.CodeAuthorityUnsupported, Message: "Run configuration creation is supported only for local workspaces."}}
			return
		}
		if request.Start != "none" && p.safeMode() {
			checked <- snapshot{err: &pluginservice.HostError{Code: pluginservice.CodePreconditionFailed, Message: "The workspace is not trusted."}}
			return
		}
		preferred := ""
		if cfg := p.titleConfiguration(); cfg != nil {
			preferred = cfg.ID
		}
		checked <- snapshot{project: p, root: p.root, preferredID: preferred}
	})
	var state snapshot
	select {
	case state = <-checked:
	case <-ctx.Done():
		return pluginservice.RunEnsureResult{}, ctx.Err()
	}
	if state.err != nil {
		return pluginservice.RunEnsureResult{}, state.err
	}

	coreRequest := core.RunEnsurePluginConfigurationRequest{
		Root:                     state.root,
		PluginID:                 request.PluginID,
		BuildSystemID:            request.BuildSystemID,
		Type:                     request.Type,
		Name:                     request.Name,
		Cwd:                      request.Cwd,
		Values:                   request.Values,
		MatchFields:              request.MatchFields,
		PreferredConfigurationID: state.preferredID,
		Start:                    request.Start,
		Plugins:                  a.runConfigPlugins(ctx),
		RunTypePlugins: &core.RunTypePlugins{
			Plugins: []core.RunTypePlugin{{Manifest: request.Manifest}},
		},
	}
	resolved, err := a.kernel.EnsurePluginRunConfiguration(ctx, coreRequest)
	if err != nil {
		a.backgroundFailedIn(ctx, "run_configuration_ensure", err)
		return pluginservice.RunEnsureResult{}, err
	}
	if resolved.Status == "rejected" {
		details := map[string]any{}
		if resolved.Field != "" {
			details["field"] = resolved.Field
		}
		if resolved.FieldCode != "" {
			details["code"] = resolved.FieldCode
		}
		if len(details) == 0 {
			details = nil
		}
		a.operationRejectedIn(ctx, "run_configuration_ensure", resolved.Code)
		return pluginservice.RunEnsureResult{}, &pluginservice.HostError{
			Code:    resolved.Code,
			Message: resolved.Message,
			Details: details,
		}
	}
	if resolved.Status != "ok" || resolved.ConfigurationID == "" {
		return pluginservice.RunEnsureResult{}, errors.New("invalid ensurePluginConfiguration response")
	}

	if len(resolved.Changes) > 0 {
		if err := applyRunConfigChanges(ctx, state.root, resolved.Changes); err != nil {
			if errors.Is(err, configfile.ErrConflict) {
				a.operationRejectedIn(ctx, "run_configuration_ensure", pluginservice.CodeDiskChanged)
				return pluginservice.RunEnsureResult{}, &pluginservice.HostError{
					Code:    pluginservice.CodeDiskChanged,
					Message: "Run configuration files changed on disk while saving.",
				}
			}
			a.backgroundFailedIn(ctx, "run_configuration_ensure", err)
			return pluginservice.RunEnsureResult{}, err
		}
	}

	applied := make(chan error, 1)
	a.post(func(a *App) {
		p := state.project
		if a.project != p || (p.ctx != nil && p.ctx.Err() != nil) {
			applied <- &pluginservice.HostError{Code: pluginservice.CodeContextExpired, Message: "The workspace closed before the configuration could be applied."}
			return
		}
		s := &p.runConfigs
		if request.Select || request.Start != "none" {
			s.temporary = nil
			s.currentFile = false
			s.reveal = resolved.ConfigurationID
		}
		switch request.Start {
		case "run":
			s.start, s.startAction = resolved.ConfigurationID, titleActionRun
		case "debug":
			s.start, s.startAction = resolved.ConfigurationID, titleActionDebug
		}
		if resolved.Created || request.Select || request.Start != "none" {
			a.refreshRunConfigurations(p)
		}
		applied <- nil
	})
	select {
	case err := <-applied:
		if err != nil {
			return pluginservice.RunEnsureResult{}, err
		}
	case <-ctx.Done():
		return pluginservice.RunEnsureResult{}, ctx.Err()
	}

	return pluginservice.RunEnsureResult{
		ConfigurationID: resolved.ConfigurationID,
		Created:         resolved.Created,
	}, nil
}
