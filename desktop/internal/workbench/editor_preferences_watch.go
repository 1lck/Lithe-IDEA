package workbench

import (
	"context"
	"os"
	"reflect"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
)

// One native directory registration per preferences directory observes atomic
// settings and recent history replacements made by independently launched clients.
func (a *App) startEditorPreferencesWatch(state *editorPreferencesPublication) {
	dir := a.store.Dir()
	state.Lock()
	slot := state.watch
	state.Unlock()
	a.tasks.running.Add(1)
	go func() {
		defer a.tasks.running.Done()
		err := os.MkdirAll(dir, 0o700)
		var native *app.DirectoryWatch
		wake := func() {
			state.watchDirty.Store(true)
			state.invalidate()
		}
		if err == nil {
			native, err = app.WatchDirectory(dir, wake)
		}
		var observed documentDirectoryWatch
		if native != nil {
			observed = native
		}
		slot.finish(observed, err)
		wake()
	}()
}

func (a *App) drainEditorPreferencesWatch() {
	state := a.settingsSubscription.editorPreferences
	if !state.watchDirty.Swap(false) {
		return
	}
	state.Lock()
	if state.reading {
		state.watchDirty.Store(true)
		state.Unlock()
		return
	}
	watch, ready, err := state.watch.state()
	if ready && err != nil {
		state.Unlock()
		a.backgroundFailed("editor_preferences_watch", err)
		return
	}
	if watch == nil {
		state.Unlock()
		return
	}
	changes := watch.Changes(nil)
	initial := !state.watchReady
	state.watchReady = !changes.Resync
	if initial || changes.Resync || slices.Contains(changes.Names, pluginstate.ExecutionFileName) || slices.Contains(changes.Names, pluginstate.CrashesFileName) {
		defer state.publishPluginExecutionChange()
	}
	if initial || changes.Resync || slices.Contains(changes.Names, pluginstate.FileName) {
		// Look up live subscribers after releasing the publication lock.
		defer state.reloadSingleFileThemes()
	}
	if changes.Resync {
		state.themes.Reload(true)
		// Resync can mean the watched directory was replaced or the stream
		// ended. Register a fresh stream before its initial full reload.
		old := state.watch
		state.watch = &documentWatch{}
		state.Unlock()
		old.close()
		a.startEditorPreferencesWatch(state)
		return
	}
	newDirectory := slices.Contains(changes.Names, "themes")
	if initial || newDirectory || slices.Contains(changes.Names, settingsFile) || slices.Contains(changes.Names, "theme.overrides.json") {
		state.themes.Reload(initial || newDirectory)
	}
	recentChanged := initial || slices.Contains(changes.Names, recentFile) || slices.Contains(changes.Names, legacyRecentFile)
	readSettings := initial || len(changes.Names) == 0 || state.readAgain || slices.Contains(changes.Names, settingsFile)
	if !recentChanged && !readSettings {
		state.Unlock()
		return
	}
	if readSettings {
		state.reading = true
		state.readAgain = false
	}
	editorGen := state.latest.generation
	savedSerial := state.savedSerial
	dir := a.store.Dir()
	state.Unlock()
	if recentChanged {
		state.publishRecentChange()
	}
	if !readSettings {
		return
	}
	a.background(nil, kernelCallTimeout, func(ctx context.Context) func(*App) {
		var next settings
		found, err := store.At(dir).Load(settingsFile, &next)
		var resolved core.EditorPreferences
		var schemeErr error
		schemesValid := false
		if found && err == nil {
			next.GitAutoFetchDisabledRepos = normalizeAutoFetchDisabledRepos(next.GitAutoFetchDisabledRepos)
			client := core.NewClient()
			resolved, err = client.ResolveEditorPreferences(ctx, next.EditorPreferences)
			if err == nil {
				normalized := shortcuts.Normalize(next.Keymap)
				var schemes core.KeymapSchemeResult
				schemes, schemeErr = client.ReduceKeymapSchemes(ctx, core.KeymapSchemeRequest{
					State:   next.KeymapSchemes,
					Current: normalized,
				})
				if schemeErr == nil {
					next.KeymapSchemes = schemes.State
					next.Keymap = shortcuts.Overrides(schemes.Bindings)
					schemesValid = true
				}
			}
		}
		// Publication ownership outlives the initiating App when another
		// project/window still uses this directory. Complete the shared read
		// before posting UI work, even if that initiating window has closed.
		state.completeSettingsRead(found, next, resolved, editorGen, savedSerial, schemesValid, err)
		return func(a *App) {
			if err != nil {
				a.backgroundFailed("editor_preferences_reload", err)
			}
			if schemeErr != nil {
				a.backgroundFailed("keymap_schemes", schemeErr)
			}
		}
	})
}

func (state *editorPreferencesPublication) completeSettingsRead(found bool, disk settings, resolved core.EditorPreferences, editorGen, savedSerial uint64, schemesValid bool, err error) {
	state.Lock()
	state.reading = false
	if savedSerial != state.savedSerial {
		// The read may have opened the file before our writer replaced it.
		// Read the source again before publishing any external preferences.
		state.readAgain = true
		state.watchDirty.Store(true)
	} else if found && err == nil {
		if editorGen == state.latest.generation && !state.pendingEditor && !reflect.DeepEqual(disk.EditorPreferences, state.latest.stored) {
			state.latest = editorPreferencesSnapshot{
				stored:     cloneStoredEditorPreferences(disk.EditorPreferences),
				resolved:   cloneResolvedEditorPreferences(resolved),
				generation: state.latest.generation + 1,
			}
		}
		if state.appLatest.generation > 0 {
			candidate := state.appLatest.values
			if overlayExternalAppSettings(&candidate, disk, state.appDirty, schemesValid) {
				state.appLatest = appSettingsSnapshot{
					values:     candidate,
					generation: state.appLatest.generation + 1,
				}
			}
		}
	}
	state.Unlock()
	state.invalidate()
}
