package pluginservice

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

// NativeSource binds the declaration shown by the host to its installed owner.
// The library receives neither this object nor a choice of backend or workspace.
type NativeSource struct {
	PluginID, Version, Package, Surface string
	View                                core.PluginNativeView
	manifest                            json.RawMessage
	workspace                           string
}

func (source NativeSource) isTerminal() bool {
	return strings.HasPrefix(source.Surface, "terminalProvider:")
}

func (w ToolWindow) NativeSource(workspace string) NativeSource {
	kind := "toolWindow:"
	if w.CustomEditor {
		kind = "customEditor:"
	}
	return NativeSource{w.PluginID, w.PluginVersion, w.Package, kind + w.ID, *w.NativeView, w.Manifest, workspace}
}

func (e SettingsEditor) NativeSource(region *core.PluginSettingsRegion) NativeSource {
	return NativeSource{e.entry.Installed.ID, e.entry.Installed.Version, e.Package(), "settingRegion:" + region.ID, *region.NativeView, e.manifest, e.Snapshot.Workspace()}
}

// NativeInvoke reaches a registered same-plugin function only.
type NativeInvoke func(context.Context, string, json.RawMessage) (json.RawMessage, error)

// resolveApproved re-reads the enabled owner and approval for every mode.
func (s *Service) resolveApproved(ctx context.Context, source NativeSource, receipt *plugintrust.Record) (NativeInvoke, error) {
	installed, declared, err := s.selectedManifest(ctx, source.PluginID, source.Version)
	if err != nil {
		return nil, err
	}
	owner := installed.entry.Installed
	if !installed.entry.Enabled || owner.Path != source.Package || declared.Identity.ID != owner.ID || declared.Identity.Version != owner.Version || !bytes.Equal(installed.manifest, source.manifest) {
		return nil, ErrBackendSuperseded
	}
	approval, found, err := s.Manager.Approval(owner.ID, owner.Version)
	if err != nil {
		return nil, err
	}
	if !found || approval.Version != owner.Version || source.Version != owner.Version || !nativeApproved(approval, source) {
		return nil, ErrPackageRead
	}
	*receipt = approval
	// Terminals bind only the dedicated stream and extras tables.
	if !declared.HasBackend || source.isTerminal() {
		return nil, nil
	}
	if s.Host == nil || !slices.Contains(approval.Permissions, "backend.launch") {
		return nil, ErrBackendUnavailable
	}
	var ref ContextRef
	var reference json.RawMessage
	if source.workspace != "" {
		workspace, ok := s.Contexts.ByPath(source.workspace)
		if !ok {
			return nil, ErrContextExpired
		}
		ref = workspace.ContextRef
		reference = mustMarshal(ref)
	}
	return func(ctx context.Context, function string, params json.RawMessage) (json.RawMessage, error) {
		if reference != nil {
			if _, err := s.Contexts.Lookup(ref); err != nil {
				return nil, err
			}
		}
		backend, err := s.Host.EnsureBackendVersion(ctx, owner.ID, owner.Version)
		if err != nil {
			return nil, err
		}
		return backend.callNativeView(ctx, function, params, reference)
	}, nil
}

func nativeApproved(record plugintrust.Record, source NativeSource) bool {
	if record.PluginID != source.PluginID || !slices.Contains(record.Permissions, "ui.contribute") {
		return false
	}
	if source.isTerminal() && !slices.Contains(record.Permissions, "terminal.provide") {
		return false
	}
	for _, program := range record.ApprovedPrograms {
		library, digest, native := plugintrust.NativeProgram(program)
		if native && library == source.View.Library && digest == source.View.SHA256 {
			return true
		}
	}
	return false
}
