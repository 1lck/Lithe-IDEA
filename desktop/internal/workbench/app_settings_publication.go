package workbench

import (
	"maps"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
)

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

func diffAppSettings(base, next settings) []int {
	va, vb := reflect.ValueOf(base), reflect.ValueOf(next)
	var changed []int
	for _, spec := range appSettingsFields() {
		if !settingsValueEqual(va.Field(spec.index), vb.Field(spec.index)) {
			changed = append(changed, spec.index)
		}
	}
	return changed
}

func sameAppSettingsFields(a, b settings, indices []int) bool {
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	for _, idx := range indices {
		if !settingsValueEqual(va.Field(idx), vb.Field(idx)) {
			return false
		}
	}
	return true
}

func overlayAppSettings(dst *settings, src settings, fields map[int]uint64) {
	if len(fields) == 0 {
		return
	}
	cloned := src.clone()
	vdst := reflect.ValueOf(dst).Elem()
	vsrc := reflect.ValueOf(cloned)
	for _, spec := range appSettingsFields() {
		if _, ok := fields[spec.index]; ok {
			vdst.Field(spec.index).Set(vsrc.Field(spec.index))
		}
	}
}

func overlayAppSettingsIndices(dst *settings, src settings, indices []int) {
	if len(indices) == 0 {
		return
	}
	cloned := src.clone()
	vdst := reflect.ValueOf(dst).Elem()
	vsrc := reflect.ValueOf(cloned)
	for _, idx := range indices {
		vdst.Field(idx).Set(vsrc.Field(idx))
	}
}

func overlayExternalAppSettings(dst *settings, disk settings, dirty map[int]uint64, schemesValid bool) bool {
	cloned := disk.clone()
	vdst := reflect.ValueOf(dst).Elem()
	vsrc := reflect.ValueOf(cloned)
	changed := false
	for _, spec := range appSettingsFields() {
		if _, ok := dirty[spec.index]; ok {
			continue
		}
		if !schemesValid && (spec.name == "Keymap" || spec.name == "KeymapSchemes") {
			continue
		}
		cur, next := vdst.Field(spec.index), vsrc.Field(spec.index)
		if !settingsValueEqual(cur, next) {
			cur.Set(next)
			changed = true
		}
	}
	return changed
}

var sharedWindowSettingsFields = sync.OnceValue(func() []int {
	t := reflect.TypeFor[settings]()
	names := []string{
		"AutoUpdatePlugins",
		"UpdatesManual", "UpdatesCheckedAt", "UpdateChannel", "UpdateReturnNow",
		"UpdateRestore", "UpdateSources", "UpdateSkipped", "DownloadSource",
		"WorkbenchBackground",
		"AgentVersionCheckOff",
	}
	indices := make([]int, 0, len(names))
	for _, name := range names {
		if field, ok := t.FieldByName(name); ok {
			indices = append(indices, field.Index[0])
		}
	}
	return indices
})

func (a *App) syncWindowSharedSettings(source settings) {
	if a.sessions == nil {
		return
	}
	shared := sharedWindowSettingsFields()
	for _, tab := range a.sessions.everyOne() {
		if tab == nil || tab == a {
			continue
		}
		changed := !sameAppSettingsFields(tab.settings, source, shared)
		overlayAppSettingsIndices(&tab.settings, source, shared)
		overlayAppSettingsIndices(&tab.settingsBase, source, shared)
		if changed && tab.settingsWindow != nil {
			tab.settingsWindow.ValuesChanged(tab.settingsWindowValues())
		}
	}
}

func samePreferencesDirectoryPath(a, b string) bool {
	x, y := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(x, y)
	}
	return x == y
}

func lookupSettingsPublication(dir string) *editorPreferencesPublication {
	if dir == "" {
		return nil
	}
	settingsWindows.Lock()
	defer settingsWindows.Unlock()
	for target, existing := range settingsWindows.live {
		if target.store != nil && samePreferencesDirectoryPath(dir, target.store.Dir()) {
			return existing.editorPreferences
		}
	}
	return nil
}

// publishAppSettings merges fields this App changed relative to its last synced
// baseline into the directory's authoritative snapshot, marks those fields dirty
// for the background disk writer, catches this App up to any earlier changes from
// sibling tabs or windows, and wakes subscribers when anything changed.
func (a *App) publishAppSettings() (settings, bool) {
	changed := diffAppSettings(a.settingsBase, a.settings)
	state := a.settingsSaveState()
	state.Lock()
	if state.appLatest.generation == 0 {
		seed := a.settingsBase
		if a.settingsAppGeneration == 0 {
			seed = a.settings
		}
		state.appLatest = appSettingsSnapshot{values: seed.clone(), generation: 1}
	}
	if len(changed) > 0 {
		merged := state.appLatest.values.clone()
		overlayAppSettingsIndices(&merged, a.settings, changed)
		gen := state.appLatest.generation + 1
		state.appLatest = appSettingsSnapshot{values: merged, generation: gen}
		if state.appDirty == nil {
			state.appDirty = make(map[int]uint64, len(changed))
		}
		for _, idx := range changed {
			state.appDirty[idx] = gen
		}
	}
	authoritative := state.appLatest.values.clone()
	gen := state.appLatest.generation
	state.Unlock()

	a.settingsAppGeneration = gen
	if sub := a.settingsSubscription; sub != nil {
		sub.appGeneration = gen
	}
	a.syncWindowSharedSettings(authoritative)
	a.applyAppSettings(authoritative)
	if len(changed) > 0 {
		if a.settingsWindow != nil {
			a.settingsWindow.ValuesChanged(a.settingsWindowValues())
		}
		state.invalidate()
	}
	return authoritative, len(changed) > 0
}

func (a *App) drainAppSettings() {
	sub := a.settingsSubscription
	if sub == nil {
		return
	}
	state := sub.editorPreferences
	state.Lock()
	next := state.appLatest
	state.Unlock()
	if next.generation == 0 || next.generation == sub.appGeneration {
		return
	}
	sub.appGeneration = next.generation
	a.settingsAppGeneration = next.generation
	a.applyAppSettings(next.values.clone())
}

// applyAppSettings brings this App's in-memory settings and derived runtime state up to
// date with authoritative snapshot next. Only fields that changed since a.settingsBase
// are overlaid onto a.settings, so unsaved test overrides on unrelated fields stay intact,
// and side effects run only when a.settings actually changed relative to its previous value.
func (a *App) applyAppSettings(next settings) {
	incoming := diffAppSettings(a.settingsBase, next)
	prev := a.settings.clone()
	if len(incoming) > 0 {
		overlayAppSettingsIndices(&a.settings, next, incoming)
	}
	a.settingsBase = next.clone()
	changed := diffAppSettings(prev, a.settings)
	if len(changed) == 0 {
		return
	}

	if a.settings.Language != prev.Language {
		a.applyLanguage()
	}
	if a.settings.Theme != prev.Theme {
		a.applyTheme(a.settings.Theme)
	}
	if !fontprefs.Equal(prev.Fonts, a.settings.Fonts) {
		a.applyFonts()
	}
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
	a.applyPublishedAgentSettings(prev)
	a.syncWindowSharedSettings(a.settings)
	if a.settingsWindow != nil {
		a.settingsWindow.ValuesChanged(a.settingsWindowValues())
	}
	a.invalidator.Invalidate()
}

func (a *App) applyProjectAppSettings(prev settings) {
	p := a.project
	if p == nil {
		return
	}
	if a.settings.VimMode != prev.VimMode {
		for _, d := range p.docs.list {
			d.view.SetVimMode(a.settings.VimMode)
		}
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
		p.tree.rowsDirty = true
		p.commit.files.invalidate()
	}
	singleChanged := a.settings.GitLogLimit != prev.GitLogLimit
	mergedChanged := a.settings.GitLogMergedLimit != prev.GitLogMergedLimit
	if (singleChanged || mergedChanged) && p.log.started {
		if p.walksSeveral() && mergedChanged || !p.walksSeveral() && singleChanged {
			a.loadLog(p)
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

func (a *App) applyPublishedAgentSettings(prev settings) {
	if a.settings.AgentVersionCheckOff != prev.AgentVersionCheckOff && a.agentVersionCheckOff != nil {
		a.agentVersionCheckOff.Store(a.settings.AgentVersionCheckOff)
	}
	consentChanged := !maps.Equal(a.settings.AgentSessionConsent, prev.AgentSessionConsent)
	mcpChanged := a.settings.AgentSessionsMCPSearch != prev.AgentSessionsMCPSearch
	if consentChanged || mcpChanged {
		a.refreshIDEAPISessionTools()
	}
	if consentChanged {
		a.reconfigureAgentsForgetting("", nil)
	}
	if consentChanged || mcpChanged ||
		a.settings.AgentAlertsMode != prev.AgentAlertsMode ||
		a.settings.AgentVersionCheckOff != prev.AgentVersionCheckOff {
		a.publishAgentSettings()
	}
}
