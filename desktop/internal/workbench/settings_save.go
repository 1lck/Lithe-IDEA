package workbench

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

const settingsFlushTimeout = 5 * time.Second

type settingsSaveRequest struct {
	target          *App
	ctx             context.Context
	geometry        settingsGeometry
	providerKeyMode string // Only a staged switch may replace the persisted mode.
	geometryOnly    bool
	serial          uint64
	writer          func(*store.Store, settings) (string, error)
}

// Geometry can change when a stale tab closes. Keep its changes separate from
// the full preference snapshot so they can be applied to newer values.
type settingsGeometry struct {
	owner          *windowSessions
	workbench      windowGeometry
	settingsWindow *settingswindow.WindowState
}

func (g settingsGeometry) with(later settingsGeometry) settingsGeometry {
	if later.owner != nil {
		g.owner, g.workbench = later.owner, later.workbench
	}
	if later.settingsWindow != nil {
		g.settingsWindow = later.settingsWindow
	}
	return g
}

func (g settingsGeometry) apply(next *settings) {
	if g.owner != nil {
		next.WindowWidth, next.WindowHeight = g.workbench.width, g.workbench.height
		next.WindowMaximized = g.workbench.maximized
		next.WindowOrigin = g.workbench.savedOrigin()
	}
	if state := g.settingsWindow; state != nil {
		next.setSettingsWindowState(*state)
	}
}

// A pending batch can be replaced by the latest snapshot until the worker holds the
// file lock. A caller awaiting that batch observes the result of the surviving write.
type settingsSaveBatch struct {
	request settingsSaveRequest
	done    chan struct{}
	err     error
}

func (b *settingsSaveBatch) wait(ctx context.Context) error {
	select {
	case <-b.done:
		return b.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *App) settingsSaveState() *editorPreferencesPublication {
	if a.settingsPublication == nil {
		seed := a.settingsBase
		if a.settingsAppGeneration == 0 {
			seed = a.settings.clone()
		}
		a.settingsPublication = &editorPreferencesPublication{
			latest: editorPreferencesSnapshot{
				stored:     cloneStoredEditorPreferences(a.settings.EditorPreferences),
				resolved:   cloneResolvedEditorPreferences(a.editorPreferences),
				generation: 1,
			},
			appLatest: appSettingsSnapshot{
				values:     seed,
				generation: 1,
			},
			watch: &documentWatch{},
		}
	}
	return a.settingsPublication
}

// snapshotLocked joins two independently published revisions. New windows and
// the writer both need the latest editor preferences, including during recovery.
func (state *editorPreferencesPublication) snapshotLocked() settings {
	snapshot := state.appLatest.values
	snapshot.EditorPreferences = state.latest.stored
	return snapshot.clone()
}

// A new window can open while geometry is still in the active or pending batch.
func (state *editorPreferencesPublication) publishedSnapshot() (appSettingsSnapshot, editorPreferencesSnapshot) {
	if state == nil {
		return appSettingsSnapshot{}, editorPreferencesSnapshot{}
	}
	state.Lock()
	defer state.Unlock()
	snapshot := state.snapshotLocked()
	for _, batch := range [2]*settingsSaveBatch{state.activeSave, state.pendingSave} {
		if batch != nil {
			batch.request.geometry.apply(&snapshot)
		}
	}
	return appSettingsSnapshot{values: snapshot, generation: state.appLatest.generation}, editorPreferencesSnapshot{
		stored: snapshot.EditorPreferences, resolved: cloneResolvedEditorPreferences(state.latest.resolved), generation: state.latest.generation,
	}
}

func (a *App) saveSettings() {
	a.queueSettingsSave()
}

func (a *App) queueSettingsSave() *settingsSaveBatch {
	a.settings.WorkbenchBackground = a.savedBackgroundState()
	if a.updates != nil {
		a.updates.store(&a.settings)
	}
	a.publishAppSettings()
	return a.enqueueSettingsSave(false, nil)
}

func (a *App) enqueueSettingsSave(geometryOnly bool, settingsWindow *settingswindow.WindowState) *settingsSaveBatch {
	return a.enqueueSettingsWithKeyMode(geometryOnly, settingsWindow, "")
}

func (a *App) enqueueSettingsWithKeyMode(geometryOnly bool, settingsWindow *settingswindow.WindowState, mode string) *settingsSaveBatch {
	geometry := settingsGeometry{settingsWindow: settingsWindow}
	if geo, applied := a.sessions.applyWindowGeometry(&a.settings); applied {
		geometry.owner, geometry.workbench = a.sessions, geo
	}
	request := a.settingsRequest(mode)
	request.geometry, request.geometryOnly = geometry, geometryOnly
	state := a.settingsSaveState()
	batch, start := state.enqueueSave(request)
	if start {
		dir := a.store.Dir()
		a.background(nil, 0, func(context.Context) func(*App) {
			state.writeSettings(dir)
			return nil
		})
	}
	return batch
}

func (a *App) settingsRequest(mode string) settingsSaveRequest {
	return settingsSaveRequest{
		target: a, ctx: a.operationContext(context.Background()),
		providerKeyMode: mode, writer: a.settingsDiskWriter,
	}
}

// enqueueSave can run on the owning window or on a migration worker after
// staging. The caller that starts a queue must run its writer.
func (state *editorPreferencesPublication) enqueueSave(request settingsSaveRequest) (*settingsSaveBatch, bool) {
	state.Lock()
	if state.pendingSave == nil {
		state.pendingSave = &settingsSaveBatch{done: make(chan struct{})}
	} else {
		previous := state.pendingSave.request
		geometry := previous.geometry.with(request.geometry)
		if request.geometryOnly {
			// Keep a full save and its operation context when a close only adds sizes.
			request = previous
		}
		request.geometry = geometry
		if request.providerKeyMode == "" {
			request.providerKeyMode = previous.providerKeyMode
		}
	}
	batch := state.pendingSave
	state.saveSerial++
	request.serial = state.saveSerial
	batch.request = request
	start := state.saveIdle == nil
	if start {
		state.saveIdle = make(chan struct{})
	}
	state.Unlock()
	return batch, start
}

// writeSettings owns the only active write for this preferences directory. Its
// mutex only protects in-memory state, including while another process holds the lock.
func (state *editorPreferencesPublication) writeSettings(dir string) {
	for {
		state.Lock()
		if state.pendingSave == nil {
			close(state.saveIdle)
			state.saveIdle = nil
			state.Unlock()
			return
		}
		state.Unlock()

		unlock, err := lockSettingsFile(dir)
		state.Lock()
		batch := state.pendingSave
		state.activeSave, state.pendingSave = batch, nil
		editorGeneration, pendingEditor := state.latest.generation, state.pendingEditor
		appSnap := state.snapshotLocked()
		appDirty := maps.Clone(state.appDirty)
		state.Unlock()

		req := batch.request
		writesMode := appDirty["Theme"] != 0
		var backup string
		if err == nil {
			backup, err = req.write(dir, appSnap, appDirty, pendingEditor, unlock)
		}
		if err != nil {
			req.target.operationFailedIn(req.ctx, "settings_save", documentLogError(err))
		}
		state.Lock()
		if err == nil {
			state.savedSerial = req.serial
			req.geometry.apply(&state.appLatest.values)
			if state.latest.generation == editorGeneration {
				state.pendingEditor = false
			}
			if writesMode {
				// Include in-flight reads that have not published a catalog yet.
				state.themeModeRevision = max(state.themeModeRevision, state.themes.Reload(false))
			}
			for field, gen := range appDirty {
				if state.appDirty[field] <= gen {
					delete(state.appDirty, field)
				}
			}
		}
		state.Unlock()
		req.target.post(func(a *App) {
			a.reportSettingsSave(backup, err)
			state.Lock()
			latest := state.savedSerial == req.serial
			state.Unlock()
			if err == nil && req.geometry.owner != nil && latest {
				req.geometry.owner.noteSavedWindowGeometry(req.geometry.workbench)
			}
		})
		state.Lock()
		batch.err = err
		close(batch.done)
		state.activeSave = nil
		state.Unlock()
	}
}

func lockSettingsFile(dir string) (func() error, error) {
	ctx, cancel := context.WithTimeout(context.Background(), kernelCallTimeout)
	defer cancel()
	return store.At(dir).LockSettings(ctx)
}

func (r settingsSaveRequest) write(dir string, appSnap settings, appDirty map[string]uint64, pendingEditor bool, unlock func() error) (backup string, err error) {
	defer func() { err = errors.Join(err, unlock()) }()
	// Reload under the OS lock to preserve keys written since startup and to
	// move unreadable content aside before replacing it.
	disk := store.At(dir)
	var current settings
	found, loadErr := disk.Load(settingsFile, &current)
	next := appSnap
	if found && loadErr == nil {
		next = current
		// A closing window contributes only geometry. A previous failed
		// save can still leave dirty fields owned by the directory to retry.
		overlayAppSettings(&next, appSnap, appDirty)
		if pendingEditor {
			next.EditorPreferences = appSnap.EditorPreferences
			// Explicit role colors have a separate checked writer.
			next.EditorPreferences.SyntaxColors = current.EditorPreferences.SyntaxColors
		}
	}
	r.geometry.apply(&next)
	// Mode is a dirty field like any other local choice. Theme slot edits
	// have their own checked writer and cannot be replaced by a full save.
	if found && loadErr == nil {
		next.ThemeConfig = current.ThemeConfig
	}
	if r.providerKeyMode != "" {
		next.ProviderKeyStorage = r.providerKeyMode
	} else if found && loadErr == nil {
		// Unrelated snapshots may have queued on either side of a switch.
		next.ProviderKeyStorage = current.ProviderKeyStorage
	}
	if r.writer != nil {
		return r.writer(disk, next)
	}
	return disk.SaveWithBackup(settingsFile, next)
}

func (state *editorPreferencesPublication) settingsSaveIdle() <-chan struct{} {
	if state == nil {
		return nil
	}
	state.Lock()
	defer state.Unlock()
	return state.saveIdle
}

// flushSettings delays closing the window while the writer drains. The window
// continues dispatching events, including save results, until it can close.
func (a *App) flushSettings(timeout time.Duration, allow func()) {
	idle := a.settingsPublication.settingsSaveIdle()
	if idle == nil {
		allow()
		return
	}
	if timeout <= 0 {
		a.backgroundFailed(shutdownWaitOperation, context.DeadlineExceeded)
		allow()
		return
	}
	deadline := time.Now().Add(timeout)
	a.background(nil, timeout, func(ctx context.Context) func(*App) {
		select {
		case <-idle:
			return func(a *App) {
				// The window can queue another write between the worker
				// becoming idle and this callback being dispatched.
				a.flushSettings(time.Until(deadline), allow)
			}
		case <-ctx.Done():
			return func(a *App) {
				a.backgroundFailed(shutdownWaitOperation, ctx.Err())
				allow()
			}
		}
	})
}

// clone detaches the snapshot's mutable values from the window thread. File
// encoding and merging are deferred to the writer.
func (s settings) clone() settings {
	s.EditorPreferences = cloneStoredEditorPreferences(s.EditorPreferences)
	s.WindowOrigin = cloneSetting(s.WindowOrigin)
	s.SettingsWindowOrigin = cloneSetting(s.SettingsWindowOrigin)
	s.KeymapSchemes.Schemes = slices.Clone(s.KeymapSchemes.Schemes)
	for i := range s.KeymapSchemes.Schemes {
		scheme := &s.KeymapSchemes.Schemes[i]
		scheme.Bindings = cloneSettingsBindings(scheme.Bindings)
	}
	s.Keymap = cloneSettingsBindings(s.Keymap)
	s.MarketplaceSources = slices.Clone(s.MarketplaceSources)
	s.GitAutoFetchDisabledRepos = slices.Clone(s.GitAutoFetchDisabledRepos)
	s.DismissedPluginRecommendations = slices.Clone(s.DismissedPluginRecommendations)
	s.EditorTabLimit = cloneSetting(s.EditorTabLimit)
	s.TreeNameDurationMS = cloneSetting(s.TreeNameDurationMS)
	s.TerminalProvider = cloneSetting(s.TerminalProvider)
	s.RecentProjectCapacity = cloneSetting(s.RecentProjectCapacity)
	s.ProcessTermination.ConfirmTerminalTabClose = cloneSetting(s.ProcessTermination.ConfirmTerminalTabClose)
	s.ProcessTermination.GracefulStopSeconds = cloneSetting(s.ProcessTermination.GracefulStopSeconds)
	s.DebugSteppingFilters = maps.Clone(s.DebugSteppingFilters)
	for id, filters := range s.DebugSteppingFilters {
		filters.ClassNameFilters = slices.Clone(filters.ClassNameFilters)
		s.DebugSteppingFilters[id] = filters
	}
	s.Fonts = slices.Clone(s.Fonts)
	for i := range s.Fonts {
		s.Fonts[i].Scopes = slices.Clone(s.Fonts[i].Scopes)
	}
	s.UpdateSources = maps.Clone(s.UpdateSources)
	s.UpdateSkipped = maps.Clone(s.UpdateSkipped)
	s.Network.Exclusions = slices.Clone(s.Network.Exclusions)
	s.Network.PasswordIdentity = cloneSetting(s.Network.PasswordIdentity)
	s.LocalHistory.IgnorePatterns = slices.Clone(s.LocalHistory.IgnorePatterns)
	s.LocalHistory.IgnoreRegexes = slices.Clone(s.LocalHistory.IgnoreRegexes)
	s.AgentSessionConsent = maps.Clone(s.AgentSessionConsent)
	return s
}

func cloneStoredEditorPreferences(p core.EditorStoredPreferences) core.EditorStoredPreferences {
	p.SyntaxColors = maps.Clone(p.SyntaxColors)
	p.LineNumbers = cloneSetting(p.LineNumbers)
	p.FoldImportsByDefault = cloneSetting(p.FoldImportsByDefault)
	p.FoldMethodsByDefault = cloneSetting(p.FoldMethodsByDefault)
	p.FoldNestedTypesByDefault = cloneSetting(p.FoldNestedTypesByDefault)
	p.FoldTypesInFunctionsByDefault = cloneSetting(p.FoldTypesInFunctionsByDefault)
	p.Whitespace = cloneSetting(p.Whitespace)
	p.IndentGuides = cloneSetting(p.IndentGuides)
	p.RainbowIndentGuides = cloneSetting(p.RainbowIndentGuides)
	p.InlayHints = cloneSetting(p.InlayHints)
	p.RenderDocComments = cloneSetting(p.RenderDocComments)
	p.RenderDocCommentsInReadOnly = cloneSetting(p.RenderDocCommentsInReadOnly)
	p.RainbowBrackets = cloneSetting(p.RainbowBrackets)
	p.RainbowVariables = cloneSetting(p.RainbowVariables)
	p.RainbowLightColors = slices.Clone(p.RainbowLightColors)
	p.RainbowDarkColors = slices.Clone(p.RainbowDarkColors)
	p.CursorBlink = cloneSetting(p.CursorBlink)
	p.AutoSaveDelayMilliseconds = cloneSetting(p.AutoSaveDelayMilliseconds)
	return p
}

func cloneSettingsBindings(bindings map[string][]string) map[string][]string {
	cloned := maps.Clone(bindings)
	for name, keys := range cloned {
		cloned[name] = slices.Clone(keys)
	}
	return cloned
}

func cloneSetting[T any](value *T) *T {
	if value == nil {
		return nil
	}
	return new(*value)
}
