package workbench

import (
	"maps"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
)

// Note: .agents/notes/implemented/bug-fix/2026-11-27-background-settings-persistence.md
// Nested values are immutable. Other snapshots and comparison baselines can
// share them. Only a window's working copy or the disk writer may mutate them
// after detaching them with settings.clone.
type appSettingsSnapshot struct {
	values     settings
	generation uint64
}

type appSettingsFieldSpec struct {
	index int
	name  string
}

var appSettingsFields = sync.OnceValue(func() []appSettingsFieldSpec {
	t := reflect.TypeFor[settings]()
	fields := make([]appSettingsFieldSpec, 0, t.NumField())
	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() || !isAppSettingsFieldName(field.Name) {
			continue
		}
		fields = append(fields, appSettingsFieldSpec{index: i, name: field.Name})
	}
	return fields
})

func isAppSettingsFieldName(name string) bool {
	switch name {
	case "EditorPreferences",
		"WindowWidth", "WindowHeight", "WindowMaximized", "WindowOrigin",
		"SettingsWindowWidth", "SettingsWindowHeight", "SettingsWindowOrigin",
		"SettingsWindowMaximized", "SettingsWindowPage", "SettingsWindowPluginPage":
		return false
	default:
		return true
	}
}

var timeReflectType = reflect.TypeFor[time.Time]()

func settingsValueEqual(a, b reflect.Value) bool {
	if !a.IsValid() || !b.IsValid() {
		return a.IsValid() == b.IsValid()
	}
	if a.Type() != b.Type() {
		return false
	}
	if a.Type() == timeReflectType {
		return a.Interface().(time.Time).Equal(b.Interface().(time.Time))
	}
	switch a.Kind() {
	case reflect.Pointer:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() && b.IsNil()
		}
		return settingsValueEqual(a.Elem(), b.Elem())
	case reflect.Slice:
		if a.Len() == 0 && b.Len() == 0 {
			return true
		}
		if a.Len() != b.Len() {
			return false
		}
		for i := range a.Len() {
			if !settingsValueEqual(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Map:
		if a.Len() == 0 && b.Len() == 0 {
			return true
		}
		if a.Len() != b.Len() {
			return false
		}
		iter := a.MapRange()
		for iter.Next() {
			other := b.MapIndex(iter.Key())
			if !other.IsValid() || !settingsValueEqual(iter.Value(), other) {
				return false
			}
		}
		return true
	case reflect.Struct:
		for i := range a.NumField() {
			field := a.Type().Field(i)
			if !field.IsExported() {
				continue
			}
			if !settingsValueEqual(a.Field(i), b.Field(i)) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(a.Interface(), b.Interface())
	}
}

func isGlobalBranchProtectionField(name string) bool {
	return name == "BranchProtectionConfigured" || name == "BranchProtectionRules"
}

func hasGlobalBranchProtectionKey(fields map[string]uint64) bool {
	_, hasConf := fields["BranchProtectionConfigured"]
	_, hasRules := fields["BranchProtectionRules"]
	return hasConf || hasRules
}

func normalizeGlobalBranchProtectionPair(s *settings) {
	if !s.BranchProtectionConfigured {
		s.BranchProtectionRules = nil
	}
}

func diffAppSettings(base, next settings) []appSettingsFieldSpec {
	va, vb := reflect.ValueOf(base), reflect.ValueOf(next)
	var changed []appSettingsFieldSpec
	var bpSpecs []appSettingsFieldSpec
	bpChanged := false
	for _, spec := range appSettingsFields() {
		differs := !settingsValueEqual(va.Field(spec.index), vb.Field(spec.index))
		if isGlobalBranchProtectionField(spec.name) {
			bpSpecs = append(bpSpecs, spec)
			if differs {
				bpChanged = true
			}
			continue
		}
		if differs {
			changed = append(changed, spec)
		}
	}
	if bpChanged {
		changed = append(changed, bpSpecs...)
	}
	return changed
}

func overlayAppSettings(dst *settings, src settings, fields map[string]uint64) {
	if len(fields) == 0 {
		return
	}
	// The writer already owns a detached snapshot.
	vdst := reflect.ValueOf(dst).Elem()
	vsrc := reflect.ValueOf(src)
	overlayBP := hasGlobalBranchProtectionKey(fields)
	for _, spec := range appSettingsFields() {
		if isGlobalBranchProtectionField(spec.name) {
			if overlayBP {
				vdst.Field(spec.index).Set(vsrc.Field(spec.index))
			}
			continue
		}
		if _, ok := fields[spec.name]; ok {
			vdst.Field(spec.index).Set(vsrc.Field(spec.index))
		}
	}
	if overlayBP {
		normalizeGlobalBranchProtectionPair(dst)
	}
}

// A local edit usually already matches the publication. Detach the source
// only if a different value actually needs to cross the ownership boundary.
func overlayAppSettingsFields(dst *settings, src settings, fields []appSettingsFieldSpec) bool {
	vdst, vsrc := reflect.ValueOf(dst).Elem(), reflect.ValueOf(src)
	var detached reflect.Value
	detach := func() reflect.Value {
		if !detached.IsValid() {
			cloned := src.clone()
			normalizeGlobalBranchProtectionPair(&cloned)
			detached = reflect.ValueOf(cloned)
		}
		return detached
	}
	overlayBP := false
	for _, spec := range fields {
		if isGlobalBranchProtectionField(spec.name) {
			overlayBP = true
			continue
		}
		field := vdst.Field(spec.index)
		if settingsValueEqual(field, vsrc.Field(spec.index)) {
			continue
		}
		field.Set(detach().Field(spec.index))
	}
	if overlayBP {
		want := src
		normalizeGlobalBranchProtectionPair(&want)
		if dst.BranchProtectionConfigured != want.BranchProtectionConfigured ||
			!settingsValueEqual(reflect.ValueOf(dst.BranchProtectionRules), reflect.ValueOf(want.BranchProtectionRules)) {
			d := detach()
			for _, spec := range appSettingsFields() {
				if isGlobalBranchProtectionField(spec.name) {
					vdst.Field(spec.index).Set(d.Field(spec.index))
				}
			}
		}
	}
	return detached.IsValid()
}

// Some controls edit a single entry or part of a setting. When
// another window changed a different entry first, applying a stale collection
// wholesale could restore an entry the user just removed.
func mergeSettingEntries[V any](latest, base, local map[string]V) map[string]V {
	out := maps.Clone(latest)
	for key := range base {
		if _, keep := local[key]; !keep {
			delete(out, key)
		}
	}
	for key, value := range local {
		if previous, ok := base[key]; ok && reflect.DeepEqual(previous, value) {
			continue
		}
		if out == nil {
			out = make(map[string]V)
		}
		out[key] = value
	}
	return out
}

func mergeSettingSelection(latest, base, local []string) []string {
	was, keep := make(map[string]bool, len(base)), make(map[string]bool, len(local))
	for _, key := range base {
		was[key] = true
	}
	for _, key := range local {
		keep[key] = true
	}
	out := make([]string, 0, len(latest)+len(local))
	for _, key := range latest {
		if !was[key] || keep[key] {
			out = append(out, key)
		}
	}
	for _, key := range local {
		if !was[key] {
			out = append(out, key)
		}
	}
	return out
}

func mergeConcurrentAppEdits(merged *settings, latest, base settings, fields []appSettingsFieldSpec) {
	for _, field := range fields {
		switch field.name {
		case "WorkbenchBackground":
			local, before, current := merged.WorkbenchBackground, base.WorkbenchBackground, latest.WorkbenchBackground
			switch {
			case local.CopyID == before.CopyID && local.Name == before.Name:
				// A strength edit applies to the current copy, even if this
				// window hasn't received the replacement or removal yet.
				if current.Name != "" {
					current.Strength = local.Strength
				}
				merged.WorkbenchBackground = current
			case local.CopyID < current.CopyID:
				// A newer change was published while this callback ran.
				merged.WorkbenchBackground = current
			case local.Name != "" && current.Name != "" && local.Strength == before.Strength:
				merged.WorkbenchBackground.Strength = current.Strength
			}
		case "DebugSteppingFilters":
			merged.DebugSteppingFilters = mergeSettingEntries(latest.DebugSteppingFilters, base.DebugSteppingFilters, merged.DebugSteppingFilters)
		case "UpdateSources":
			merged.UpdateSources = mergeSettingEntries(latest.UpdateSources, base.UpdateSources, merged.UpdateSources)
		case "UpdateSkipped":
			merged.UpdateSkipped = mergeSettingEntries(latest.UpdateSkipped, base.UpdateSkipped, merged.UpdateSkipped)
		case "GitAutoFetchDisabledRepos":
			repos := mergeSettingSelection(latest.GitAutoFetchDisabledRepos, base.GitAutoFetchDisabledRepos, merged.GitAutoFetchDisabledRepos)
			merged.GitAutoFetchDisabledRepos = normalizeAutoFetchDisabledRepos(repos)
		case "BranchProtectionConfigured", "BranchProtectionRules":
			normalizeGlobalBranchProtectionPair(merged)
		case "BranchProtectionRepoOverrides":
			merged.BranchProtectionRepoOverrides = mergeBranchProtectionRepoOverrides(latest.BranchProtectionRepoOverrides, base.BranchProtectionRepoOverrides, merged.BranchProtectionRepoOverrides)
		case "DismissedPluginRecommendations":
			ids := mergeSettingSelection(latest.DismissedPluginRecommendations, base.DismissedPluginRecommendations, merged.DismissedPluginRecommendations)
			slices.Sort(ids)
			merged.DismissedPluginRecommendations = slices.Compact(ids)
		}
	}
}

func overlayExternalAppSettings(dst *settings, disk settings, dirty map[string]uint64, schemesValid bool) bool {
	cloned := disk.clone()
	normalizeGlobalBranchProtectionPair(&cloned)
	// A settings file read cannot advance or reset the directory's local
	// copy sequence. A different name still forces an image reload.
	cloned.WorkbenchBackground.CopyID = dst.WorkbenchBackground.CopyID
	vdst := reflect.ValueOf(dst).Elem()
	vsrc := reflect.ValueOf(cloned)
	branchProtectionDirty := hasGlobalBranchProtectionKey(dirty)
	changed := false
	for _, spec := range appSettingsFields() {
		if isGlobalBranchProtectionField(spec.name) {
			if branchProtectionDirty {
				continue
			}
		} else if _, ok := dirty[spec.name]; ok {
			continue
		}
		switch spec.name {
		case "Theme", "ThemeConfig":
			// Only publish validated appearance selections.
			continue
		case "Keymap", "KeymapSchemes":
			if !schemesValid {
				continue
			}
		}
		cur, next := vdst.Field(spec.index), vsrc.Field(spec.index)
		if !settingsValueEqual(cur, next) {
			cur.Set(next)
			changed = true
		}
	}
	return changed
}

func samePreferencesDirectoryPath(a, b string) bool {
	x, y := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(x, y)
	}
	return x == y
}

// publishAppSettings merges fields this App changed relative to its last synced
// baseline into the directory's authoritative snapshot, marks those fields dirty
// for the background disk writer, catches this App up to any earlier changes from
// sibling tabs or windows, and wakes subscribers when anything changed.
func (a *App) publishAppSettings() {
	changed := diffAppSettings(a.settingsBase, a.settings)
	state := a.settingsSaveState()
	state.Lock()
	if len(changed) > 0 {
		merged := state.appLatest.values
		overlayAppSettingsFields(&merged, a.settings, changed)
		if a.settingsAppGeneration != state.appLatest.generation {
			mergeConcurrentAppEdits(&merged, state.appLatest.values, a.settingsBase, changed)
		}
		gen := state.appLatest.generation + 1
		state.appLatest = appSettingsSnapshot{values: merged, generation: gen}
		if state.appDirty == nil {
			state.appDirty = make(map[string]uint64, len(changed))
		}
		for _, spec := range changed {
			state.appDirty[spec.name] = gen
		}
	}
	next := state.appLatest
	state.Unlock()

	a.syncWindowAppSettings(next, len(changed) > 0)
	if len(changed) > 0 {
		state.invalidate()
	}
}

// Tabs share one event loop and some runtime controls (updates, plugin updates,
// background). Apply a change to all of them before the next callback can edit
// those controls. Other windows must drain the publication on their own thread.
func (a *App) syncWindowAppSettings(next appSettingsSnapshot, localEdit bool) {
	a.acceptAppSettings(next, localEdit)
	for _, tab := range a.openTabs() {
		if tab != nil && tab != a && tab.settingsPublication == a.settingsPublication {
			tab.acceptAppSettings(next, false)
		}
	}
}

func (a *App) acceptAppSettings(next appSettingsSnapshot, localEdit bool) {
	if next.generation <= a.settingsAppGeneration && !localEdit {
		return
	}
	if sub := a.settingsSubscription; sub != nil {
		select {
		case <-sub.done:
			return
		default:
		}
	}
	a.settingsAppGeneration = next.generation
	if a.applyAppSettings(next.values) || localEdit {
		a.notifySettingsWindow()
	}
}

func (a *App) notifySettingsWindow() {
	if a.settingsWindow != nil && a.settingsWindow.IsOpen() {
		a.settingsWindow.ValuesChanged(a.settingsWindowValues())
	}
}

func (a *App) drainAppSettings() {
	sub := a.settingsSubscription
	if sub == nil {
		return
	}
	state := sub.editorPreferences
	state.Lock()
	if state.appLatest.generation <= a.settingsAppGeneration {
		state.Unlock()
		return
	}
	next := state.appLatest
	state.Unlock()
	a.syncWindowAppSettings(next, false)
}

// applyAppSettings brings this App's in-memory settings and derived runtime state up to
// date with the authoritative snapshot. Preserve any unrelated local edits.
// Local setters already applied their own effects, so run only the remaining ones.
func (a *App) applyAppSettings(next settings) bool {
	incoming := diffAppSettings(a.settingsBase, next)
	if len(incoming) == 0 {
		return false
	}
	prev := a.settings
	changed := overlayAppSettingsFields(&a.settings, next, incoming)
	a.settingsBase = next
	if !changed {
		return false
	}

	if a.settings.Language != prev.Language {
		a.applyLanguage()
	}
	if a.settings.Theme != prev.Theme {
		a.applyTheme(a.settings.Theme)
	}
	if !fontprefs.Equal(prev.Fonts, a.settings.Fonts) {
		a.applyFonts()
		a.pluginWindows.Invalidate()
	}
	if a.settings.InterfaceWeight != prev.InterfaceWeight {
		applyInterfaceFont(a.settings.InterfaceWeight)
	}
	if a.settings.DisableMarkdownRemoteImages != prev.DisableMarkdownRemoteImages {
		a.applyMarkdownRemoteImages()
	}
	a.applyGitAutoFetch(prev)
	a.applyProjectAppSettings(prev)
	if a.settings.GitConsole != prev.GitConsole && a.gitConsole != nil {
		a.gitConsole.RecordQueries(a.settings.GitConsole.QueryCategories())
	}
	if a.settings.GitExecutable != prev.GitExecutable {
		a.storeGitExecutable(a.settings.GitExecutable)
	}
	if a.settings.ConsoleEncoding != prev.ConsoleEncoding {
		v := a.settings.ConsoleEncoding
		a.consoleEncoding.Store(&v)
	}
	if a.settings.DisableSemanticHighlight != prev.DisableSemanticHighlight {
		a.applyDisableSemanticHighlight(a.settings.DisableSemanticHighlight)
	}
	if a.settings.DisableAutoCompletion != prev.DisableAutoCompletion {
		a.applyDisableAutoCompletion(a.settings.DisableAutoCompletion)
	}
	if !settingsValueEqual(reflect.ValueOf(prev.ProcessTermination), reflect.ValueOf(a.settings.ProcessTermination)) {
		a.refreshStopGrace()
	}
	if a.settings.AutoUpdatePlugins != prev.AutoUpdatePlugins && a.pluginAuto != nil && a.pluginAuto.enabled != a.settings.AutoUpdatePlugins {
		a.applyPluginAutoUpdates(a.settings.AutoUpdatePlugins)
	}
	a.applyPublishedUpdatesAndBackground(prev)
	if !settingsValueEqual(reflect.ValueOf(prev.Network), reflect.ValueOf(a.settings.Network)) {
		a.applyNetwork()
	}
	if a.settings.AIGeneration != prev.AIGeneration {
		// The selection is shared. Rebuild the choices from this workspace's exports.
		a.closeInlineEdit()
		a.publishInlineChoices()
	}
	a.invalidator.Invalidate()
	return true
}

func (a *App) applyProjectAppSettings(prev settings) {
	p := a.project
	if p == nil {
		return
	}
	if a.settings.VimMode != prev.VimMode {
		p.applyVimMode(a.settings.VimMode)
	}
	if a.settings.HideGitGutter != prev.HideGitGutter {
		a.refreshGitGutters(p)
	}
	if a.settings.InlineGitBlame != prev.InlineGitBlame {
		a.refreshInlineBlames(p)
	}
	if a.settings.HideChangeLists != prev.HideChangeLists {
		a.syncChangeListSettings(p)
	}
	if a.settings.GitChangesFolderView != prev.GitChangesFolderView {
		p.commit.files.invalidate()
	}
	if a.settings.DisableCompactFolders != prev.DisableCompactFolders {
		p.tree.invalidateRows(nil)
		p.commit.files.invalidate()
	}
	singleChanged := a.settings.GitLogLimit != prev.GitLogLimit
	mergedChanged := a.settings.GitLogMergedLimit != prev.GitLogMergedLimit
	if (singleChanged || mergedChanged) && p.log.started {
		if p.walksSeveral() && mergedChanged || !p.walksSeveral() && singleChanged {
			a.loadLogFresh(p)
		}
	}
	if !settingsValueEqual(reflect.ValueOf(prev.EditorTabLimit), reflect.ValueOf(a.settings.EditorTabLimit)) ||
		a.settings.EditorTabPolicy != prev.EditorTabPolicy {
		a.enforceTabLimit(p, p.selectedDocument(p.docs.group))
	}
}

func (a *App) applyPublishedUpdatesAndBackground(prev settings) {
	if a.updates != nil {
		updatesChanged := a.settings.UpdatesManual != prev.UpdatesManual ||
			!a.settings.UpdatesCheckedAt.Equal(prev.UpdatesCheckedAt) ||
			a.settings.UpdateChannel != prev.UpdateChannel ||
			a.settings.UpdateReturnNow != prev.UpdateReturnNow ||
			a.settings.UpdateRestore != prev.UpdateRestore ||
			!maps.Equal(a.settings.UpdateSources, prev.UpdateSources) ||
			!maps.Equal(a.settings.UpdateSkipped, prev.UpdateSkipped) ||
			a.settings.DownloadSource != prev.DownloadSource
		if updatesChanged {
			a.syncPublishedUpdates(a.settings)
		}
	}
	if a.settings.WorkbenchBackground != prev.WorkbenchBackground && a.backdrop != nil {
		a.syncPublishedBackground(a.settings.WorkbenchBackground)
	}
}
