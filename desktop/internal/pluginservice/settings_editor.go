package pluginservice

import (
	"bytes"
	"context"
	"errors"
	"os"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginsettings"
)

// SettingsEditor binds an editable snapshot to one installed package. Native
// identity and manifest bytes stay private; rendering cannot change its owner.
// Reading settings does not admit, enable or start a plugin.
type SettingsEditor struct {
	Snapshot          pluginsettings.Snapshot
	entry             pluginmanager.Entry
	directory         os.FileInfo
	workspaceIdentity os.FileInfo
	remote            *core.RemoteWorkspaceConnection
	manifest          []byte
}

// SettingsCatalog returns validated metadata in Core's selected-version order,
// including disabled packages. Partial failures accompany healthy entries and
// must be recorded by the caller before presenting those entries.
func (s *Service) SettingsCatalog(ctx context.Context) ([]core.MarketplacePlugin, error) {
	entries, err := s.CurrentInstalled(ctx)
	if entries == nil && err != nil {
		return nil, err
	}
	catalog := make([]core.MarketplacePlugin, 0, len(entries))
	failures := []error{err}
	for _, entry := range entries {
		manifest, readErr := configfile.Capture(ctx, entry.Installed.Path, pluginpkg.ManifestFile, MaxManifestBytes)
		if readErr != nil {
			failures = append(failures, readErr)
			continue
		}
		state, stateErr := s.kernel.ReadInstalledPluginSettingsState(ctx, manifest.Bytes(), entry.Installed.ID, entry.Installed.Version)
		if stateErr != nil {
			failures = append(failures, stateErr)
			continue
		}
		catalog = append(catalog, core.MarketplacePlugin{ID: state.PluginID, Name: state.Metadata.DisplayName, Author: state.Metadata.Vendor, LatestVersion: state.Metadata.Version})
	}
	return catalog, errors.Join(failures...)
}

func (s *Service) settingsEntry(ctx context.Context, id string) (pluginmanager.Entry, error) {
	entries, err := s.CurrentInstalled(ctx)
	// An editing operation requires an unambiguous registration. The catalog can
	// show partial results; publication must not ignore discovery diagnostics.
	if err != nil {
		return pluginmanager.Entry{}, err
	}
	for _, entry := range entries {
		if entry.Installed.ID == id {
			return entry, nil
		}
	}
	return pluginmanager.Entry{}, pluginmanager.ErrUnknownPlugin
}

// LoadSettingsEditor captures real sources without creating files or processes.
// language is the interface language tag; translations are read from the
// installed package, so an empty language keeps manifest text.
func (s *Service) LoadSettingsEditor(ctx context.Context, id, workspace, language string) (SettingsEditor, error) {
	return s.loadSettingsEditor(ctx, id, workspace, language, nil)
}

// LoadRemoteSettingsEditor captures a host-backed editor independent of the
// local placeholder directory and rejects disconnected workspaces.
func (s *Service) LoadRemoteSettingsEditor(ctx context.Context, id, language, name string, binding *core.RemoteWorkspace) (SettingsEditor, error) {
	if s == nil || s.Settings == nil {
		return SettingsEditor{}, ErrAssembly
	}
	storage, ok := s.kernel.(pluginsettings.RemoteProjectStorage)
	if !ok {
		return SettingsEditor{}, ErrAssembly
	}
	connection := binding.CaptureConnection()
	if connection == nil {
		return SettingsEditor{}, workspaceSettingsConnectionChanged()
	}
	remote := &pluginsettings.RemoteProject{Storage: storage, Connection: connection, Name: name}
	return s.loadSettingsEditor(ctx, id, binding.LocalRoot(), language, remote)
}

func (s *Service) loadSettingsEditor(ctx context.Context, id, workspace, language string, remote *pluginsettings.RemoteProject) (SettingsEditor, error) {
	if s == nil || s.Settings == nil {
		return SettingsEditor{}, ErrAssembly
	}
	entry, err := s.settingsEntry(ctx, id)
	if err != nil {
		return SettingsEditor{}, err
	}
	info, err := settingsPackageDirectoryInfo(ctx, entry.Installed.Path)
	if err != nil {
		return SettingsEditor{}, err
	}
	manifest, err := configfile.Capture(ctx, entry.Installed.Path, pluginpkg.ManifestFile, MaxManifestBytes)
	if err != nil {
		return SettingsEditor{}, err
	}
	if _, err := s.kernel.ReadInstalledPluginSettingsState(ctx, manifest.Bytes(), entry.Installed.ID, entry.Installed.Version); err != nil {
		return SettingsEditor{}, err
	}
	var workspaceIdentity os.FileInfo
	if workspace != "" && remote == nil {
		workspaceIdentity, err = settingsPackageDirectoryInfo(ctx, workspace)
		if err != nil {
			return SettingsEditor{}, err
		}
	}
	var presentation *pluginsettings.Presentation
	if language != "" {
		presentation = &pluginsettings.Presentation{Language: language, Package: entry.Installed.Path}
	}
	var snapshot pluginsettings.Snapshot
	var connection *core.RemoteWorkspaceConnection
	switch {
	case remote != nil:
		connection = remote.Connection
		snapshot, err = s.Settings.LoadRemoteEditor(ctx, manifest.Bytes(), workspace, presentation, *remote)
	case presentation != nil:
		snapshot, err = s.Settings.LoadPresented(ctx, manifest.Bytes(), workspace, *presentation)
	default:
		snapshot, err = s.Settings.Load(ctx, manifest.Bytes(), workspace)
	}
	if err != nil {
		return SettingsEditor{}, err
	}
	return SettingsEditor{Snapshot: snapshot, entry: entry, directory: info, workspaceIdentity: workspaceIdentity, remote: connection, manifest: manifest.Bytes()}, nil
}

// SaveSettingsEditor rejects replacement, uninstall and upgrade before publishing
// to captured preference sources. check additionally binds a project window.
func (s *Service) SaveSettingsEditor(ctx context.Context, editor SettingsEditor, scope string, edits []core.PluginSettingEdit, check func() error) (pluginsettings.SaveResult, error) {
	if s == nil || s.Settings == nil {
		return pluginsettings.SaveResult{}, ErrAssembly
	}
	owner := func() error { _, err := s.checkSettingsEditor(ctx, editor, check); return err }

	return s.Settings.Save(ctx, editor.Snapshot, scope, edits, owner)
}

// checkSettingsEditor is shared by saves and action planning. It performs only
// native registration, byte and directory identity checks; Core owns policy.
func (s *Service) checkSettingsEditor(ctx context.Context, editor SettingsEditor, check func() error) (pluginmanager.Entry, error) {
	if check != nil {
		if err := check(); err != nil {
			return pluginmanager.Entry{}, err
		}
	}
	entry, err := s.settingsEntry(ctx, editor.entry.Installed.ID)
	if err != nil {
		return pluginmanager.Entry{}, errors.Join(configfile.ErrConflict, err)
	}
	if entry.Installed.Version != editor.entry.Installed.Version || entry.Installed.Path != editor.entry.Installed.Path {
		return pluginmanager.Entry{}, configfile.ErrConflict
	}
	info, err := settingsPackageDirectoryInfo(ctx, entry.Installed.Path)
	if err != nil {
		return pluginmanager.Entry{}, errors.Join(configfile.ErrConflict, err)
	}
	if editor.directory == nil || !os.SameFile(editor.directory, info) {
		return pluginmanager.Entry{}, configfile.ErrConflict
	}
	manifest, err := configfile.Capture(ctx, entry.Installed.Path, pluginpkg.ManifestFile, MaxManifestBytes)
	if err != nil {
		return pluginmanager.Entry{}, err
	}
	if !bytes.Equal(manifest.Bytes(), editor.manifest) {
		return pluginmanager.Entry{}, configfile.ErrConflict
	}
	if editor.remote != nil && !editor.remote.IsCurrent() {
		return pluginmanager.Entry{}, errors.Join(configfile.ErrConflict, workspaceSettingsConnectionChanged())
	}
	if editor.workspaceIdentity != nil {
		current, err := settingsPackageDirectoryInfo(ctx, editor.Snapshot.Workspace())
		if err != nil {
			return pluginmanager.Entry{}, errors.Join(configfile.ErrConflict, err)
		}
		if !os.SameFile(editor.workspaceIdentity, current) {
			return pluginmanager.Entry{}, configfile.ErrConflict
		}
	}
	return entry, nil
}

// PlanSettingsEditorAction revalidates the captured installed package around a
// pure Core plan. It neither saves drafts nor admits or starts a backend.
func (s *Service) PlanSettingsEditorAction(ctx context.Context, editor SettingsEditor, actionID string, confirmed bool, check func() error) (core.PluginSettingsActionPlan, error) {
	// The installed manifest is local; the check separately validates the captured attachment.
	ctx = core.WithoutRemoteWorkspace(ctx)
	if s == nil || s.Settings == nil {
		return core.PluginSettingsActionPlan{}, ErrAssembly
	}
	entry, err := s.checkSettingsEditor(ctx, editor, check)
	if err != nil {
		return core.PluginSettingsActionPlan{}, err
	}
	plan, err := s.kernel.PlanPluginSettingsAction(ctx, core.PluginSettingsActionRequest{
		Manifest: editor.manifest, Owner: core.PluginSettingsOwner{PluginID: entry.Installed.ID, Version: entry.Installed.Version}, ActionID: actionID, Confirmed: confirmed, Enabled: entry.Enabled, WorkspaceAvailable: editor.Snapshot.Workspace() != "",
	})
	if err != nil {
		return core.PluginSettingsActionPlan{}, err
	}
	current, err := s.checkSettingsEditor(ctx, editor, check)
	if err != nil {
		return core.PluginSettingsActionPlan{}, err
	}
	if current.Enabled != entry.Enabled {
		return core.PluginSettingsActionPlan{}, configfile.ErrConflict
	}
	return plan, nil
}

// Capture identity from an open directory handle. On Windows os.Stat may defer
// loading the file ID until SameFile, which would reopen an already replaced
// pathname and mistake the replacement for the original package.
func settingsPackageDirectoryInfo(ctx context.Context, path string) (info os.FileInfo, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	directory, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, directory.Close()) }()
	info, err = directory.Stat()
	if err != nil {
		return nil, err
	}
	return info, ctx.Err()
}

// SettingsActionResult carries only host-understood action state, not arbitrary
// plugin result JSON. A completed function does not implicitly save settings.
type SettingsActionResult struct {
	Plan      core.PluginSettingsActionPlan
	Completed bool
	Sources   *pluginsettings.SourceEditor
}

// SettingsOwner returns the private registration identity captured on load.
// Mutable presentation metadata cannot authorize runtime delivery.
func (e SettingsEditor) SettingsOwner() core.PluginSettingsOwner {
	return core.PluginSettingsOwner{PluginID: e.entry.Installed.ID, Version: e.entry.Installed.Version}
}

// RemoteConnection returns the attachment captured on load, if any.
func (e SettingsEditor) RemoteConnection() *core.RemoteWorkspaceConnection { return e.remote }

// Package is the installed package directory the editor was read from, which a region's
// canvas reads its images from. It is read only.
func (e SettingsEditor) Package() string {
	return e.entry.Installed.Path
}

// SettingsPages captures a bounded catalog off the window thread. Core owns
// enabled filtering, placement, grouping, ordering and display-name resolution.
// language (a code such as zh-Hans; empty for none) translates section headings and
// adds each region's translated keywords: when Core reports a translation to read,
// the package's candidates are read once and the catalog is asked again with them.
func (s *Service) SettingsPages(ctx context.Context, language string) ([]core.SettingsPage, error) {
	kernel, ok := s.kernel.(interface {
		SettingsPages(context.Context, []core.SettingsContribution, string) ([]core.SettingsPage, error)
	})
	if !ok {
		return nil, ErrAssembly
	}
	entries, err := s.CurrentInstalled(ctx)
	if err != nil {
		return nil, err
	}
	if len(entries) > 64 {
		return nil, errors.New("settings catalog exceeds package read budget")
	}
	contributions := make([]core.SettingsContribution, 0, len(entries))
	directories := make(map[string]string, len(entries))
	var failures []error
	for _, entry := range entries {
		manifest, err := configfile.Capture(ctx, entry.Installed.Path, pluginpkg.ManifestFile, MaxManifestBytes)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if _, err := s.kernel.ReadInstalledPluginSettingsState(ctx, manifest.Bytes(), entry.Installed.ID, entry.Installed.Version); err != nil {
			failures = append(failures, err)
			continue
		}
		contributions = append(contributions, core.SettingsContribution{Manifest: manifest.Bytes(), Owner: core.PluginSettingsOwner{PluginID: entry.Installed.ID, Version: entry.Installed.Version}, Enabled: entry.Enabled})
		directories[entry.Installed.ID] = entry.Installed.Path
	}
	pages, err := kernel.SettingsPages(ctx, contributions, language)
	if err != nil || language == "" {
		return pages, errors.Join(append(failures, err)...)
	}
	// A plugin contributes to several pages with one translation, so its report is read once.
	plans := make(map[string]core.PluginSettingsLocalization)
	for _, page := range pages {
		for _, contributor := range page.Contributors {
			if contributor.Localization != nil && contributor.Localization.ReadRequired {
				plans[contributor.PluginID] = *contributor.Localization
			}
		}
	}
	if len(plans) == 0 {
		return pages, errors.Join(failures...)
	}
	for index := range contributions {
		id := contributions[index].Owner.PluginID
		plan, ok := plans[id]
		if !ok {
			continue
		}
		// An unreadable translation leaves the manifest's headings and keywords; the plugin's
		// settings form reads the same files and reports them when it loads.
		files, _, readErr := pluginsettings.ReadTranslations(ctx, directories[id], plan)
		if readErr != nil {
			return pages, errors.Join(append(failures, readErr)...)
		}
		// A read that found no file is an empty map, so Core does not ask for it again.
		contributions[index].Localizations = files
	}
	pages, err = kernel.SettingsPages(ctx, contributions, language)
	return pages, errors.Join(append(failures, err)...)
}

// PlanSettingsDelivery captures native identities off the UI thread and delegates
// scope/effect policy to Core. It reads no saved values from the source window.
func (s *Service) PlanSettingsDelivery(ctx context.Context, editor SettingsEditor, scope string, effects []string, workspace string, remote *core.RemoteWorkspaceConnection) (core.SettingsDelivery, error) {
	kernel, ok := s.kernel.(interface {
		SettingsDelivery(context.Context, core.SettingsDeliveryRequest) (core.SettingsDelivery, error)
	})
	if !ok || s.Settings == nil {
		return core.SettingsDelivery{}, ErrAssembly
	}
	sameDirectory := func(left, right string) (bool, error) {
		if left == "" || right == "" {
			return false, nil
		}
		a, err := settingsPackageDirectoryInfo(ctx, left)
		if err != nil {
			return false, err
		}
		b, err := settingsPackageDirectoryInfo(ctx, right)
		if os.IsNotExist(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return os.SameFile(a, b), nil
	}
	samePreferences, err := sameDirectory(editor.Snapshot.PreferenceDirectory(), s.Settings.PreferenceDirectory())
	if err != nil {
		return core.SettingsDelivery{}, err
	}
	// A different store needs no plugin discovery and must not observe its errors.
	if !samePreferences {
		return core.SettingsDelivery{}, nil
	}
	sameWorkspace := false
	if scope == "project" {
		switch {
		case editor.remote != nil:
			sameWorkspace = editor.remote.SameWorkspace(remote) && remote.IsCurrent()
		case remote == nil && workspace != "" && editor.workspaceIdentity != nil:
			info, err := settingsPackageDirectoryInfo(ctx, workspace)
			if err != nil {
				return core.SettingsDelivery{}, err
			}
			sameWorkspace = os.SameFile(editor.workspaceIdentity, info)
		}
	}
	entries, err := s.CurrentInstalled(ctx)
	if err != nil {
		return core.SettingsDelivery{}, err
	}
	owner := editor.SettingsOwner()
	request := core.SettingsDeliveryRequest{Scope: scope, SamePreferences: samePreferences, SameWorkspace: sameWorkspace, Effects: effects}
	for _, entry := range entries {
		if entry.Installed.ID == owner.PluginID {
			request.SameVersion = entry.Installed.Version == owner.Version
			request.Enabled = entry.Enabled
			break
		}
	}
	request.BackendWatching = s.isBackendWatchingSettings(owner.PluginID, owner.Version, workspace)
	return kernel.SettingsDelivery(ctx, request)
}
