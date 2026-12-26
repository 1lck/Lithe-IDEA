package pluginservice

import (
	"context"
	"encoding/json"
	"time"
)

// WorkspaceExporters projects enabled declarations without launching any backend.
func (s InstalledSnapshot) WorkspaceExporters(function string, version int) map[string]bool {
	out := make(map[string]bool)
	for i, m := range s.manifests {
		d := s.contributions(i)
		if !m.entry.Enabled || !d.HasBackend || d.Functions == nil || d.PluginID != m.entry.Installed.ID || d.Identity.Version != m.entry.Installed.Version {
			continue
		}
		for _, raw := range d.Functions.Exports {
			if matchesWorkspaceExport(raw, function, version) {
				out[d.PluginID] = true
				break
			}
		}
	}
	return out
}
func matchesWorkspaceExport(raw json.RawMessage, function string, version int) bool {
	var e struct {
		ID, Context string
		Version     int
	}
	return json.Unmarshal(raw, &e) == nil && e.ID == function && e.Version == version && e.Context == "workspace"
}

// CallWorkspaceExport invokes only the selected enabled package's exact export.
// This is a host call, not a relay call: there is no plugin caller identity.
func (s *Service) CallWorkspaceExport(ctx context.Context, root, id, function string, version int, params json.RawMessage, timeout time.Duration) (json.RawMessage, error) {
	if s == nil || s.Host == nil || s.Manager == nil || s.Contexts == nil || id == "" {
		return nil, ErrBackendUnavailable
	}
	workspace, ok := s.Contexts.ByPath(root)
	if !ok {
		return nil, ErrContextExpired
	}
	installed, declared, err := s.selectedManifest(ctx, id, "")
	if err != nil {
		return nil, err
	}
	owner := installed.entry.Installed
	if !installed.entry.Enabled || declared.PluginID != id || declared.Identity.ID != id || declared.Identity.Version != owner.Version || !declared.HasBackend || declared.Functions == nil {
		return nil, ErrBackendUnavailable
	}
	for _, raw := range declared.Functions.Exports {
		if !matchesWorkspaceExport(raw, function, version) {
			continue
		}
		session, err := s.Host.EnsureBackendVersion(ctx, id, owner.Version)
		if err != nil {
			return nil, err
		}
		if _, err := s.checkedWorkspaceContext(ctx, workspace.ContextRef); err != nil {
			return nil, err
		}
		ref, err := json.Marshal(workspace.ContextRef)
		if err != nil {
			return nil, err
		}
		return session.Call(ctx, function, params, ref, timeout)
	}
	return nil, ErrBackendUnavailable
}
