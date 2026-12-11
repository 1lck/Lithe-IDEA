package settingswindow

import (
	"maps"
	"reflect"
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
)

type editorPreferencesUpdate struct {
	stored   core.EditorStoredPreferences
	resolved core.EditorPreferences
}

// EditorPreferencesChanged coalesces external changes for the settings window's
// own UI thread, so its next edit starts from the current stored preferences.
func (c *Controller) EditorPreferencesChanged(stored core.EditorStoredPreferences, resolved core.EditorPreferences) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current != nil {
		c.current.editorPreferencesChanged.Store(&editorPreferencesUpdate{stored, resolved})
		c.current.inv.Invalidate()
	}
}

// ValuesChanged coalesces published application settings for the settings window's
// own UI thread so open settings reflect changes made in sibling tabs, windows,
// or settings files without clobbering editor preferences or active text drafts.
func (c *Controller) ValuesChanged(values Values) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current != nil {
		cloned := clonePublishedValues(values)
		c.current.valuesChanged.Store(&cloned)
		c.current.inv.Invalidate()
	}
}

func (w *window) takeEditorPreferences() {
	next := w.editorPreferencesChanged.Swap(nil)
	if next == nil || (reflect.DeepEqual(w.sess.values.EditorStoredPreferences, next.stored) &&
		reflect.DeepEqual(w.sess.values.EditorPreferences, next.resolved)) {
		return
	}
	w.sess.values.EditorStoredPreferences = next.stored
	w.sess.values.EditorPreferences = next.resolved
	w.editorDelay.SetText(strconv.FormatUint(next.resolved.AutoSaveDelayMilliseconds, 10))
	w.loadRainbowPalettes(next.resolved)
	w.editorPrefsError = ""
	w.editorDelayReady = true
}

func (w *window) takePublishedValues() {
	next := w.valuesChanged.Swap(nil)
	if next == nil {
		return
	}
	// Preserve preferences owned by takeEditorPreferences, open-window layout, and transient target selections.
	next.EditorPreferences = w.sess.values.EditorPreferences
	next.EditorStoredPreferences = w.sess.values.EditorStoredPreferences
	next.MarketplaceQuery = w.sess.values.MarketplaceQuery
	next.InstalledPlugin = w.sess.values.InstalledPlugin
	next.MarketplacePlugin = w.sess.values.MarketplacePlugin
	next.Window = w.sess.values.Window
	if next.MarketplaceSources == nil {
		next.MarketplaceSources = w.sess.values.MarketplaceSources
	} else if !slices.Equal(w.market.custom, next.MarketplaceSources) {
		w.market.setCustom(next.MarketplaceSources)
	}
	w.sess.values = *next
}

func clonePublishedValues(values Values) Values {
	values.EditorPreferences = core.EditorPreferences{}
	values.EditorStoredPreferences = core.EditorStoredPreferences{}
	values.MarketplaceQuery = nil
	values.InstalledPlugin = nil
	values.MarketplacePlugin = nil
	values.MarketplaceSources = slices.Clone(values.MarketplaceSources)
	values.Fonts = slices.Clone(values.Fonts)
	for i := range values.Fonts {
		values.Fonts[i].Scopes = slices.Clone(values.Fonts[i].Scopes)
	}
	values.ProcessTermination.ConfirmTerminalTabClose = cloneValuePtr(values.ProcessTermination.ConfirmTerminalTabClose)
	values.ProcessTermination.GracefulStopSeconds = cloneValuePtr(values.ProcessTermination.GracefulStopSeconds)
	values.SteppingFilters = maps.Clone(values.SteppingFilters)
	for id, filters := range values.SteppingFilters {
		filters.ClassNameFilters = slices.Clone(filters.ClassNameFilters)
		values.SteppingFilters[id] = filters
	}
	values.Keymap = shortcuts.Overrides(cloneStringSlicesMap(values.Keymap))
	values.KeymapSchemes.Schemes = slices.Clone(values.KeymapSchemes.Schemes)
	for i := range values.KeymapSchemes.Schemes {
		values.KeymapSchemes.Schemes[i].Bindings = cloneStringSlicesMap(values.KeymapSchemes.Schemes[i].Bindings)
	}
	values.Network.Exclusions = slices.Clone(values.Network.Exclusions)
	values.Network.PasswordIdentity = cloneValuePtr(values.Network.PasswordIdentity)
	values.LocalHistory.IgnorePatterns = slices.Clone(values.LocalHistory.IgnorePatterns)
	values.LocalHistory.IgnoreRegexes = slices.Clone(values.LocalHistory.IgnoreRegexes)
	return values
}

func cloneValuePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	copied := *p
	return &copied
}

func cloneStringSlicesMap(in map[string][]string) map[string][]string {
	if in == nil {
		return nil
	}
	out := make(map[string][]string, len(in))
	for k, v := range in {
		out[k] = slices.Clone(v)
	}
	return out
}
