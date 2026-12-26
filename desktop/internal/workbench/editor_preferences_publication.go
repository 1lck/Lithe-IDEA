package workbench

import (
	"slices"
	"sync"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// A live subscription owns the latest immutable preferences for its native
// storage directory and serializes whole-settings writes for that directory.
type editorPreferencesPublication struct {
	sync.Mutex
	themes                  *appearance.Runtime
	themeModeRevision       uint64
	latest                  editorPreferencesSnapshot
	pendingEditor           bool
	appLatest               appSettingsSnapshot
	appDirty                map[string]uint64
	watch                   *documentWatch
	watchDirty              atomic.Bool
	watchReady              bool
	recentRevision          atomic.Uint64
	pluginExecutionRevision atomic.Uint64
	pluginExecutionTail     <-chan struct{}
	reading                 bool
	readAgain               bool
	background              backgroundCopies
	network                 networkQueue
	pendingSave             *settingsSaveBatch
	activeSave              *settingsSaveBatch
	saveSerial, savedSerial uint64
	saveIdle                chan struct{}
}

type editorPreferencesSnapshot struct {
	stored     core.EditorStoredPreferences
	resolved   core.EditorPreferences
	generation uint64
}

func samePreferencesDirectory(a, b *App) bool {
	if a.store == nil || b.store == nil {
		return false
	}
	return samePreferencesDirectoryPath(a.store.Dir(), b.store.Dir())
}

func cloneResolvedEditorPreferences(p core.EditorPreferences) core.EditorPreferences {
	p.RainbowLightColors = slices.Clone(p.RainbowLightColors)
	p.RainbowDarkColors = slices.Clone(p.RainbowDarkColors)
	return p
}

func (a *App) setEditorPreferences(stored core.EditorStoredPreferences, resolved core.EditorPreferences) {
	sub := a.settingsSubscription
	if sub != nil {
		select {
		case <-sub.done:
			return
		default:
		}
	}
	// Published preferences must remain immutable for the writer and other windows.
	stored = cloneStoredEditorPreferences(stored)
	resolved = cloneResolvedEditorPreferences(resolved)
	state := a.settingsSaveState()
	state.Lock()
	state.latest = editorPreferencesSnapshot{stored, resolved, state.latest.generation + 1}
	state.pendingEditor = true
	gen := state.latest.generation
	state.Unlock()
	a.settingsEditorGeneration = gen
	if sub != nil {
		sub.editorGeneration = gen
	}
	a.applyEditorPreferences(stored, resolved)
	a.saveSettings()
	state.invalidate()
}

func (state *editorPreferencesPublication) invalidate() {
	settingsWindows.Lock()
	var targets []*App
	for target, subscribed := range settingsWindows.live {
		if subscribed.editorPreferences == state {
			targets = append(targets, target)
		}
	}
	settingsWindows.Unlock()
	for _, target := range targets {
		target.invalidator.Invalidate()
	}
}

func (a *App) drainEditorPreferences() {
	sub := a.settingsSubscription
	if sub == nil {
		return
	}
	state := sub.editorPreferences
	state.Lock()
	next := state.latest
	state.Unlock()
	if next.generation == sub.editorGeneration {
		return
	}
	sub.editorGeneration = next.generation
	a.settingsEditorGeneration = next.generation
	a.applyEditorPreferences(next.stored, next.resolved)
}

func (a *App) applyEditorPreferences(stored core.EditorStoredPreferences, resolved core.EditorPreferences) {
	a.settings.EditorPreferences = cloneStoredEditorPreferences(stored)
	inlayChanged := a.editorPreferences.InlayHints != resolved.InlayHints
	docCommentsChanged := a.editorPreferences.RenderDocComments != resolved.RenderDocComments ||
		a.editorPreferences.RenderDocCommentsInReadOnly != resolved.RenderDocCommentsInReadOnly
	rainbowChanged := a.editorPreferences.RainbowBrackets != resolved.RainbowBrackets ||
		a.editorPreferences.RainbowVariables != resolved.RainbowVariables ||
		((resolved.RainbowBrackets || resolved.RainbowVariables) &&
			(!slices.Equal(a.editorPreferences.RainbowLightColors, resolved.RainbowLightColors) ||
				!slices.Equal(a.editorPreferences.RainbowDarkColors, resolved.RainbowDarkColors)))
	a.editorPreferences = resolved
	if inlayChanged {
		a.applyInlayHintsPreference(resolved.InlayHints)
	}
	if docCommentsChanged {
		a.applyDocCommentPreferences()
	}
	if rainbowChanged {
		a.refreshBuiltinRainbowColors()
	}
	if a.settingsWindow != nil {
		a.settingsWindow.EditorPreferencesChanged(stored, resolved)
	}
	a.invalidator.Invalidate()
}
