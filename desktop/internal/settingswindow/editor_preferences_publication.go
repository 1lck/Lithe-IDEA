package settingswindow

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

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

// IsOpen lets the owner skip resolving a full settings page when no window needs it.
func (c *Controller) IsOpen() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.current != nil && !c.current.sess.finished.Load()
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
	prev := w.sess.values
	// Preserve preferences owned by takeEditorPreferences, open-window layout, and transient target selections.
	next.EditorPreferences = prev.EditorPreferences
	next.EditorStoredPreferences = prev.EditorStoredPreferences
	next.MarketplaceQuery = prev.MarketplaceQuery
	next.InstalledPlugin = prev.InstalledPlugin
	next.MarketplacePlugin = prev.MarketplacePlugin
	next.Window = prev.Window
	if len(next.BranchProtectionDefaults) == 0 {
		next.BranchProtectionDefaults = prev.BranchProtectionDefaults
	}
	if next.MarketplaceSources == nil {
		next.MarketplaceSources = prev.MarketplaceSources
	} else if !slices.Equal(w.market.custom, next.MarketplaceSources) {
		w.market.setCustom(next.MarketplaceSources)
	}
	w.sess.values = sanitize(*next)

	// Focus alone is not a draft. Otherwise the next frame treats the old
	// number as typed input and writes it back when the field loses focus.
	if stopTime := w.ctrl.opts.StopTime; stopTime != nil && !w.stopTimeEditing && w.sess.page == pageProcessTermination {
		if rule, known := stopTime(); known {
			before, after := rule.Seconds(prev.ProcessTermination), rule.Seconds(w.sess.values.ProcessTermination)
			if before != after && w.stopTimeField.Text() == strconv.Itoa(before) {
				w.stopTimeField.SetText(strconv.Itoa(after))
			}
		}
	}

	if w.stepping != nil && !reflect.DeepEqual(prev.SteppingFilters, next.SteppingFilters) {
		for id, draft := range w.stepping.drafts {
			if adapter := w.stepping.adapter(id); adapter != nil {
				prevEffective, _ := effectiveSteppingFilters(prev.SteppingFilters, *adapter)
				if sameFilters(draft.filters(), prevEffective) {
					delete(w.stepping.drafts, id)
				}
			}
		}
	}
	if prev.GitExecutable != next.GitExecutable {
		d := &w.gitExecutable
		if !d.busy && strings.TrimSpace(d.input.Text()) == strings.TrimSpace(d.baseline) {
			d.work = nil
			d.ready = false
			d.probed = core.GitExecutableInfo{}
			d.failure = ""
			d.testNote = ""
			d.testIsError = false
			d.baseline = strings.TrimSpace(next.GitExecutable)
			d.input.SetText(d.baseline)
		}
	}
	if w.network.loaded && !reflect.DeepEqual(prev.Network, next.Network) && w.network.matches(prev.Network) {
		w.network.loaded = false
		w.network.check.reset()
	}
	if w.localHistory.loaded && !reflect.DeepEqual(prev.LocalHistory, next.LocalHistory) && w.localHistory.matches(prev.LocalHistory) {
		w.localHistory.loaded = false
		w.localHistory.wantedUsage = true
	}
}

func clonePublishedValues(values Values) Values {
	values.EditorPreferences = core.EditorPreferences{}
	values.EditorStoredPreferences = core.EditorStoredPreferences{}
	values.MarketplaceQuery = nil
	values.InstalledPlugin = nil
	values.MarketplacePlugin = nil
	values.MarketplaceSources = slices.Clone(values.MarketplaceSources)
	values.GitAutoFetchChoices = slices.Clone(values.GitAutoFetchChoices)
	values.GitAutoFetchDisabledRepos = slices.Clone(values.GitAutoFetchDisabledRepos)
	values.BranchProtectionDefaults = cloneBranchProtectionRules(values.BranchProtectionDefaults)
	values.BranchProtectionRules = cloneBranchProtectionRuleSlicePtr(values.BranchProtectionRules)
	values.BranchProtectionRepoOverrides = cloneBranchProtectionRepoOverrides(values.BranchProtectionRepoOverrides)
	values.TreeNameDurationMS = cloneValuePtr(values.TreeNameDurationMS)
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
