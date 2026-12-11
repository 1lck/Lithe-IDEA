package workbench

import (
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
)

func TestAppSettingsPublicationPropagatesAcrossTabsAndWindows(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	writeTreeFiles(t, alpha, "main.txt")
	h.open(alpha)
	doc := openVimDoc(t, h, h.app.project, alpha, "main.txt")
	h.app.openProject(beta)
	h.settleTabs()
	source := h.app.sessions.active
	if source == h.app {
		t.Fatal("expected second project tab to own its own App")
	}

	// Independent native windows can construct separate Store handles for one directory.
	second := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(h.store.Dir()),
		Languages: []string{"en"},
	})
	other := newHarness(t, &testKernel{Client: core.NewClient()})
	otherFontBefore := other.app.editorFont()
	otherVimBefore := other.app.settings.VimMode

	wantFonts := fontprefs.Normalize([]fontprefs.Font{{
		Family:      "Menlo",
		Size:        16,
		LineSpacing: 1.5,
		Ligatures:   true,
		Scopes:      slices.Clone(fontprefs.Scopes),
	}})
	wantKeymap := shortcuts.Overrides{shortcuts.GoToLine: []string{"ctrl+alt+g"}}

	// Mutate multiple preferences from Tab 2 (source).
	source.setFonts(wantFonts)
	source.setVimMode(true)
	source.settings.Keymap = mapsCloneOverrides(wantKeymap)
	source.saveSettings()

	// Before Tab 1 (h.app) or Window 2 (second.app) drains any wakes, each edits an
	// unrelated preference. Neither stale snapshot may clobber Tab 2's changes on disk.
	h.app.setTerminalScrollback(3000)
	second.app.setTheme(themeLight)

	h.settleTabs()
	second.settle()
	if idle := h.app.settingsPublication.settingsSaveIdle(); idle != nil {
		awaitSettingsSave(t, idle, "shared settings flush")
	}
	if idle := second.app.settingsPublication.settingsSaveIdle(); idle != nil {
		awaitSettingsSave(t, idle, "second window settings flush")
	}

	var saved settings
	if found, err := h.store.Load(settingsFile, &saved); err != nil || !found {
		t.Fatalf("load saved settings: found=%v err=%v", found, err)
	}
	if !fontprefs.Equal(saved.Fonts, wantFonts) {
		t.Fatalf("saved.Fonts = %+v, want %+v", saved.Fonts, wantFonts)
	}
	if !saved.VimMode {
		t.Fatal("saved.VimMode = false, want true")
	}
	if !reflect.DeepEqual(saved.Keymap, wantKeymap) {
		t.Fatalf("saved.Keymap = %+v, want %+v", saved.Keymap, wantKeymap)
	}
	if saved.TerminalScrollback != 3000 {
		t.Fatalf("saved.TerminalScrollback = %d, want 3000", saved.TerminalScrollback)
	}
	if saved.Theme != themeLight {
		t.Fatalf("saved.Theme = %q, want %q", saved.Theme, themeLight)
	}

	// Activate Tab 1 and verify both Tab 1 and Window 2 drain and apply every published preference.
	h.app.sessions.activate(h.app)
	h.settleTabs()
	second.settle()

	for label, target := range map[string]*App{
		"tab 1":    h.app,
		"tab 2":    source,
		"window 2": second.app,
	} {
		if !fontprefs.Equal(target.settings.Fonts, wantFonts) {
			t.Fatalf("%s settings.Fonts = %+v, want %+v", label, target.settings.Fonts, wantFonts)
		}
		if target.editorFont().Size != 16 || target.outputFont().Size != 16 {
			t.Fatalf("%s resolved fonts editor=%.1f output=%.1f, want 16", label, target.editorFont().Size, target.outputFont().Size)
		}
		if !target.settings.VimMode {
			t.Fatalf("%s settings.VimMode = false, want true", label)
		}
		if !reflect.DeepEqual(target.settings.Keymap, wantKeymap) {
			t.Fatalf("%s settings.Keymap = %+v, want %+v", label, target.settings.Keymap, wantKeymap)
		}
		if target.settings.TerminalScrollback != 3000 {
			t.Fatalf("%s settings.TerminalScrollback = %d, want 3000", label, target.settings.TerminalScrollback)
		}
		if target.settings.Theme != themeLight || target.colors.Dark || target.shared.dark.Load() {
			t.Fatalf("%s theme state = (%q, dark=%v, shared=%v), want light", label, target.settings.Theme, target.colors.Dark, target.shared.dark.Load())
		}
	}
	if !doc.view.VimOn() {
		t.Fatal("open document in Tab 1 did not sync VimMode after publication")
	}

	other.app.drain()
	if other.app.editorFont() != otherFontBefore || other.app.settings.VimMode != otherVimBefore {
		t.Fatal("application preferences leaked into an isolated preferences directory")
	}
}

func TestAppSettingsPublicationDropsNotificationsAfterUnsubscribe(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	second := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(h.store.Dir()),
		Languages: []string{"en"},
	})
	second.settle()

	second.app.unsubscribeSettings()
	wantFonts := fontprefs.Normalize([]fontprefs.Font{{
		Family: "Menlo",
		Size:   16,
		Scopes: slices.Clone(fontprefs.Scopes),
	}})
	h.app.setFonts(wantFonts)
	h.app.setVimMode(true)
	h.app.setTheme(themeLight)
	h.settle()

	second.app.drain()
	if second.app.settings.VimMode {
		t.Fatal("unsubscribed window received VimMode update")
	}
	if second.app.editorFont().Size == 16 {
		t.Fatal("unsubscribed window received font update")
	}
	if second.app.settings.Theme == themeLight {
		t.Fatal("unsubscribed window received theme update")
	}
}

func TestAppSettingsWatchReloadsExternalChangesAndPreservesThemOnSave(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()

	wantFonts := fontprefs.Normalize([]fontprefs.Font{{
		Family:      "Menlo",
		Size:        15,
		LineSpacing: 1.5,
		Scopes:      slices.Clone(fontprefs.Scopes),
	}})
	wantKeymap := shortcuts.Overrides{shortcuts.GoToLine: []string{"ctrl+alt+g"}}

	// Simulate an independent client process writing settings.json directly.
	external := store.At(h.store.Dir())
	if err := external.Save(settingsFile, settings{
		Theme:   themeLight,
		VimMode: true,
		Fonts:   wantFonts,
		Keymap:  wantKeymap,
	}); err != nil {
		t.Fatal(err)
	}

	// Before the watcher reloads, perform an unrelated local write.
	h.app.setHideGitGutter(true)
	h.settle()

	var saved settings
	if _, err := external.Load(settingsFile, &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.VimMode || saved.Theme != themeLight || !fontprefs.Equal(saved.Fonts, wantFonts) || !reflect.DeepEqual(saved.Keymap, wantKeymap) {
		t.Fatalf("local save overwrote external settings: %+v", saved)
	}
	if !saved.HideGitGutter {
		t.Fatal("local HideGitGutter change was lost")
	}

	h.await("external application preferences to reach the open window", func() bool {
		return h.app.settings.VimMode &&
			h.app.settings.Theme == themeLight &&
			!h.app.colors.Dark &&
			fontprefs.Equal(h.app.settings.Fonts, wantFonts) &&
			h.app.editorFont().Size == 15 &&
			reflect.DeepEqual(h.app.settings.Keymap, wantKeymap)
	})
}

func TestAppSettingsPublicationHandlesWriteFailureAndRetries(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	second := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(h.store.Dir()),
		Languages: []string{"en"},
	})
	second.settle()

	h.app.settingsDiskWriter = func(*store.Store, settings) (string, error) {
		return "", errors.New("disk full")
	}
	h.app.setVimMode(true)
	h.settle()

	var before settings
	if _, err := h.store.Load(settingsFile, &before); err != nil {
		t.Fatal(err)
	}
	if before.VimMode {
		t.Fatal("failed write unexpectedly persisted VimMode")
	}

	h.app.settingsDiskWriter = nil
	second.app.setTerminalScrollback(4000)
	second.settle()
	if idle := second.app.settingsPublication.settingsSaveIdle(); idle != nil {
		awaitSettingsSave(t, idle, "retry save after failure")
	}

	var saved settings
	if _, err := h.store.Load(settingsFile, &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.VimMode || saved.TerminalScrollback != 4000 {
		t.Fatalf("after recovery save, got VimMode=%v Scrollback=%d; want true, 4000", saved.VimMode, saved.TerminalScrollback)
	}
}

func TestAppSettingsPublicationSeedsNewTabAndWindowDuringInFlightWrite(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)

	started, release := make(chan struct{}), make(chan struct{})
	var startOnce sync.Once
	releaseWrite := sync.OnceFunc(func() { close(release) })
	defer releaseWrite()
	h.app.settingsDiskWriter = func(disk *store.Store, next settings) (string, error) {
		if next.VimMode {
			startOnce.Do(func() {
				close(started)
				<-release
			})
		}
		return disk.SaveWithBackup(settingsFile, next)
	}

	wantFonts := fontprefs.Normalize([]fontprefs.Font{{
		Family: "Menlo",
		Size:   17,
		Scopes: slices.Clone(fontprefs.Scopes),
	}})
	h.app.setFonts(wantFonts)
	h.app.setVimMode(true)
	awaitSettingsSave(t, started, "in-flight settings write")

	// Open a new project tab and a new independent window while the write is blocked.
	h.app.openProject(beta)
	newTab := h.app.sessions.active
	if newTab == h.app {
		t.Fatal("expected new project tab")
	}
	newWindow := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(h.store.Dir()),
		Languages: []string{"en"},
	})

	for label, instance := range map[string]*App{
		"new tab":    newTab,
		"new window": newWindow.app,
	} {
		if !instance.settings.VimMode {
			t.Fatalf("%s did not seed pending VimMode", label)
		}
		if !fontprefs.Equal(instance.settings.Fonts, wantFonts) || instance.editorFont().Size != 17 {
			t.Fatalf("%s did not seed pending Fonts: %+v (editor=%.1f)", label, instance.settings.Fonts, instance.editorFont().Size)
		}
	}

	releaseWrite()
	h.settleTabs()
	newWindow.settle()
}

func mapsCloneOverrides(in shortcuts.Overrides) shortcuts.Overrides {
	out := make(shortcuts.Overrides, len(in))
	for k, v := range in {
		out[k] = slices.Clone(v)
	}
	return out
}

func TestSettingsCloneAndDiff(t *testing.T) {
	lineNumbers := true
	tabLimit := 12
	recentCap := 30
	confirmTab := false
	grace := uint32(9)
	checkedAt := time.Date(2026, time.December, 1, 10, 30, 0, 0, time.FixedZone("UTC+8", 8*3600))
	original := settings{
		EditorPreferences: core.EditorStoredPreferences{
			LineNumbers:        &lineNumbers,
			RainbowLightColors: []string{"#111111"},
		},
		WindowOrigin:         &windowplace.Origin{X: 10, Y: 20},
		SettingsWindowOrigin: &windowplace.Origin{X: 30, Y: 40},
		KeymapSchemes: core.KeymapSchemes{
			Active: "custom",
			Schemes: []core.KeymapScheme{{
				ID:       "custom",
				Name:     "Custom",
				Bindings: map[string][]string{"editor.save": {"Ctrl+S"}},
			}},
		},
		Keymap:                         shortcuts.Overrides{"editor.find": {"Ctrl+F"}},
		MarketplaceSources:             []string{"https://plugins.example/index.json"},
		DismissedPluginRecommendations: []string{"plugin.a"},
		EditorTabLimit:                 &tabLimit,
		RecentProjectCapacity:          &recentCap,
		ProcessTermination: settingswindow.ProcessTermination{
			ConfirmTerminalTabClose: &confirmTab,
			GracefulStopSeconds:     &grace,
		},
		DebugSteppingFilters: map[string]core.DebugSteppingFilters{
			"dlv": {ClassNameFilters: []string{"runtime.*"}, SkipSynthetics: true},
		},
		Fonts: []fontprefs.Font{{
			Family: "Menlo",
			Size:   15,
			Scopes: []fontprefs.Scope{fontprefs.Editor},
		}},
		UpdatesCheckedAt: checkedAt,
		UpdateSources:    map[string]string{"stable": "https://updates.example"},
		UpdateSkipped:    map[string]string{"stable": "1.0.0"},
		Network: settingswindow.NetworkSettings{
			Exclusions:       []string{"localhost"},
			PasswordIdentity: &core.NetworkProxyIdentity{Host: "proxy.example", Port: 8080},
		},
		LocalHistory: settingswindow.LocalHistorySettings{
			IgnorePatterns: []string{"*.tmp"},
			IgnoreRegexes:  []string{"^build/"},
		},
		AgentSessionConsent: map[string]bool{"agent.a": true},
	}

	cloned := original.clone()
	*cloned.EditorPreferences.LineNumbers = false
	cloned.EditorPreferences.RainbowLightColors[0] = "#999999"
	cloned.WindowOrigin.X = 999
	cloned.SettingsWindowOrigin.Y = 888
	cloned.KeymapSchemes.Schemes[0].Bindings["editor.save"][0] = "Ctrl+Shift+S"
	cloned.Keymap["editor.find"][0] = "Ctrl+G"
	cloned.MarketplaceSources[0] = "https://other.example"
	cloned.DismissedPluginRecommendations[0] = "plugin.b"
	*cloned.EditorTabLimit = 99
	*cloned.RecentProjectCapacity = 50
	*cloned.ProcessTermination.ConfirmTerminalTabClose = true
	*cloned.ProcessTermination.GracefulStopSeconds = 30
	cloned.DebugSteppingFilters["dlv"].ClassNameFilters[0] = "other.*"
	cloned.Fonts[0].Scopes[0] = fontprefs.Terminal
	cloned.UpdateSources["stable"] = "https://changed.example"
	cloned.UpdateSkipped["stable"] = "2.0.0"
	cloned.Network.Exclusions[0] = "127.0.0.1"
	cloned.Network.PasswordIdentity.Port = 9090
	cloned.LocalHistory.IgnorePatterns[0] = "*.bak"
	cloned.LocalHistory.IgnoreRegexes[0] = "^dist/"
	cloned.AgentSessionConsent["agent.a"] = false

	if !*original.EditorPreferences.LineNumbers || original.EditorPreferences.RainbowLightColors[0] != "#111111" {
		t.Fatalf("clone mutated original EditorPreferences: %+v", original.EditorPreferences)
	}
	if original.WindowOrigin.X != 10 || original.SettingsWindowOrigin.Y != 40 {
		t.Fatalf("clone mutated original origins: %+v %+v", original.WindowOrigin, original.SettingsWindowOrigin)
	}
	if original.KeymapSchemes.Schemes[0].Bindings["editor.save"][0] != "Ctrl+S" || original.Keymap["editor.find"][0] != "Ctrl+F" {
		t.Fatalf("clone mutated original keymap bindings: %+v %+v", original.KeymapSchemes, original.Keymap)
	}
	if original.MarketplaceSources[0] != "https://plugins.example/index.json" || original.DismissedPluginRecommendations[0] != "plugin.a" {
		t.Fatalf("clone mutated original plugin slices: %v %v", original.MarketplaceSources, original.DismissedPluginRecommendations)
	}
	if *original.EditorTabLimit != 12 || *original.RecentProjectCapacity != 30 {
		t.Fatalf("clone mutated original integer pointers: %d %d", *original.EditorTabLimit, *original.RecentProjectCapacity)
	}
	if *original.ProcessTermination.ConfirmTerminalTabClose || *original.ProcessTermination.GracefulStopSeconds != 9 {
		t.Fatalf("clone mutated original ProcessTermination: %+v", original.ProcessTermination)
	}
	if original.DebugSteppingFilters["dlv"].ClassNameFilters[0] != "runtime.*" || original.Fonts[0].Scopes[0] != fontprefs.Editor {
		t.Fatalf("clone mutated original DebugSteppingFilters/Fonts: %+v %+v", original.DebugSteppingFilters, original.Fonts)
	}
	if original.UpdateSources["stable"] != "https://updates.example" || original.UpdateSkipped["stable"] != "1.0.0" {
		t.Fatalf("clone mutated original update maps: %+v %+v", original.UpdateSources, original.UpdateSkipped)
	}
	if original.Network.Exclusions[0] != "localhost" || original.Network.PasswordIdentity.Port != 8080 {
		t.Fatalf("clone mutated original Network: %+v", original.Network)
	}
	if original.LocalHistory.IgnorePatterns[0] != "*.tmp" || original.LocalHistory.IgnoreRegexes[0] != "^build/" || !original.AgentSessionConsent["agent.a"] {
		t.Fatalf("clone mutated original LocalHistory/AgentSessionConsent: %+v %+v", original.LocalHistory, original.AgentSessionConsent)
	}

	// diffAppSettings ignores excluded geometry/EditorPreferences fields and treats equivalent empty/time values as equal.
	equivalent := original.clone()
	equivalent.EditorPreferences.RainbowLightColors[0] = "#222222"
	equivalent.WindowWidth = 1440
	equivalent.WindowHeight = 900
	equivalent.WindowMaximized = true
	equivalent.WindowOrigin.X = 500
	equivalent.SettingsWindowWidth = 1000
	equivalent.SettingsWindowHeight = 700
	equivalent.SettingsWindowOrigin.Y = 300
	equivalent.SettingsWindowMaximized = true
	equivalent.SettingsWindowPage = "editor"
	equivalent.SettingsWindowPluginPage = "marketplace"
	equivalent.UpdatesCheckedAt = checkedAt.In(time.UTC)
	if changed := diffAppSettings(original, equivalent); len(changed) != 0 {
		t.Fatalf("expected geometry, EditorPreferences, and equal time zones to produce no app diff, got %v", changed)
	}

	var emptyLeft, emptyRight settings
	emptyLeft.MarketplaceSources = []string{}
	emptyLeft.UpdateSources = map[string]string{}
	if changed := diffAppSettings(emptyLeft, emptyRight); len(changed) != 0 {
		t.Fatalf("expected nil and empty slice/map to be equal in diffAppSettings, got %v", changed)
	}

	// Every exported settings field must be explicitly classified as app-published or excluded.
	included := make(map[string]bool, len(appSettingsFields()))
	for _, spec := range appSettingsFields() {
		included[spec.name] = true
	}
	st := reflect.TypeFor[settings]()
	for i := range st.NumField() {
		field := st.Field(i)
		if !field.IsExported() {
			continue
		}
		if included[field.Name] == isAppSettingsFieldName(field.Name) {
			continue
		}
		t.Fatalf("settings field %s classification mismatch", field.Name)
	}
}

func TestAppSettingsWatchConcurrentDirtyAndSchemeError(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	state := h.app.settingsSaveState()

	// Record a local dirty field whose write failed (so appLatest.generation bumped while savedSerial did not).
	h.app.settings.VimMode = true
	h.app.publishAppSettings()
	state.Lock()
	editorGen := state.latest.generation
	savedSerial := state.savedSerial
	state.Unlock()

	wantFonts := fontprefs.Normalize([]fontprefs.Font{{Family: "Menlo", Size: 18, Scopes: slices.Clone(fontprefs.Scopes)}})
	wantSchemes := core.KeymapSchemes{
		Active: "external",
		Schemes: []core.KeymapScheme{{
			ID:       "external",
			Name:     "External",
			Bindings: map[string][]string{"editor.save": {"Ctrl+S"}},
		}},
	}
	wantKeymap := shortcuts.Overrides{"editor.save": {"Ctrl+S"}}

	// External reload while appLatest.generation already bumped locally merges clean fields and protects dirty VimMode.
	state.completeSettingsRead(true, settings{
		VimMode:       false,
		Fonts:         wantFonts,
		KeymapSchemes: wantSchemes,
		Keymap:        wantKeymap,
	}, core.EditorPreferences{}, editorGen, savedSerial, true, nil)

	h.app.drain()
	if !h.app.settings.VimMode {
		t.Fatal("external read overwrote pending dirty local VimMode")
	}
	if !fontprefs.Equal(h.app.settings.Fonts, wantFonts) {
		t.Fatalf("external Fonts not merged alongside concurrent local dirty field: %+v", h.app.settings.Fonts)
	}
	if h.app.settings.KeymapSchemes.Active != "external" || !reflect.DeepEqual(h.app.settings.Keymap, wantKeymap) {
		t.Fatalf("valid keymap scheme reload dropped: schemes=%+v keymap=%+v", h.app.settings.KeymapSchemes, h.app.settings.Keymap)
	}

	// When ReduceKeymapSchemes fails (schemesValid=false), unreduced Keymap/KeymapSchemes must not overwrite appLatest.
	otherFonts := fontprefs.Normalize([]fontprefs.Font{{Family: "Courier", Size: 14, Scopes: slices.Clone(fontprefs.Scopes)}})
	state.completeSettingsRead(true, settings{
		Fonts:         otherFonts,
		KeymapSchemes: core.KeymapSchemes{Active: "unreduced"},
		Keymap:        shortcuts.Overrides{"broken.action": {"Ctrl+Alt+X"}},
	}, core.EditorPreferences{}, editorGen, savedSerial, false, nil)
	h.app.drain()
	if !fontprefs.Equal(h.app.settings.Fonts, otherFonts) {
		t.Fatalf("clean Fonts not updated when schemesValid=false: %+v", h.app.settings.Fonts)
	}
	if h.app.settings.KeymapSchemes.Active != "external" || !reflect.DeepEqual(h.app.settings.Keymap, wantKeymap) {
		t.Fatalf("unreduced schemes/keymap overwrote reduced state on scheme error: %+v %+v", h.app.settings.KeymapSchemes, h.app.settings.Keymap)
	}
}

func TestAppSettingsSharedWindowControlsBeforeDrain(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	h.app.openProject(beta)
	h.settleTabs()
	source := h.app.sessions.active
	if source == h.app {
		t.Fatal("expected sibling tab")
	}
	source.settingsWindow = settingswindow.NewController(source.settingsWindowOptions())

	// Tab 2 turns AutoUpdatePlugins on, then Tab 1 turns it back off BEFORE calling drainSettings().
	source.setPluginAutoUpdates(true)
	h.app.setPluginAutoUpdates(false)
	h.settleTabs()
	if idle := h.app.settingsPublication.settingsSaveIdle(); idle != nil {
		awaitSettingsSave(t, idle, "shared auto update flush")
	}
	if h.app.pluginAuto.enabled || h.app.settings.AutoUpdatePlugins || source.settings.AutoUpdatePlugins {
		t.Fatalf("AutoUpdatePlugins reverted after pre-drain toggle: pluginAuto=%v tab1=%v tab2=%v",
			h.app.pluginAuto.enabled, h.app.settings.AutoUpdatePlugins, source.settings.AutoUpdatePlugins)
	}
	var saved settings
	if _, err := h.store.Load(settingsFile, &saved); err != nil || saved.AutoUpdatePlugins {
		t.Fatalf("disk AutoUpdatePlugins = %v, err = %v; want false", saved.AutoUpdatePlugins, err)
	}

	// Second independent window publishes VimMode; verify pending callbacks in drain() see it immediately.
	second := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(h.store.Dir()),
		Languages: []string{"en"},
	})
	second.app.setVimMode(true)
	var sawVimInPost bool
	h.app.post(func(a *App) { sawVimInPost = a.settings.VimMode })
	h.app.drain()
	if !sawVimInPost {
		t.Fatal("drain() ran pending callback before draining published settings")
	}
	second.settle()
	h.settleTabs()
}

func TestSettingsPublishedSnapshotMergesActiveGeometryWithPendingPrefs(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	state := h.app.settingsSaveState()
	swState := settingswindow.WindowState{Width: 1180, Height: 820}

	state.Lock()
	state.activeSave = &settingsSaveBatch{
		request: settingsSaveRequest{
			geometryOnly: true,
			geometry:     settingsGeometry{settingsWindow: &swState},
		},
		done: make(chan struct{}),
	}
	state.pendingSave = &settingsSaveBatch{
		request: settingsSaveRequest{
			geometryOnly: false,
			next:         settings{Theme: themeLight},
			geometry:     settingsGeometry{},
		},
		done: make(chan struct{}),
	}
	state.Unlock()
	t.Cleanup(func() {
		state.Lock()
		state.activeSave = nil
		state.pendingSave = nil
		state.Unlock()
	})

	queued, geometry, _, _, _, _ := state.publishedSnapshot()
	if queued == nil {
		t.Fatal("expected queued snapshot")
	}
	geometry.apply(queued)
	if queued.SettingsWindowWidth != 1180 || queued.SettingsWindowHeight != 820 {
		t.Fatalf("publishedSnapshot lost activeSave settings window geometry: %dx%d", queued.SettingsWindowWidth, queued.SettingsWindowHeight)
	}
}

func TestAIGenerationPublishedRace(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	opts := h.app.settingsWindowOptions()
	if opts.AIGeneration != nil {
		t.Fatal("settingsWindowOptions still wires cross-thread AIGeneration reader instead of published Values")
	}
	ctrl := settingswindow.NewController(opts)
	h.app.settingsWindow = ctrl

	second := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(h.store.Dir()),
		Languages: []string{"en"},
	})

	var readers sync.WaitGroup
	done := make(chan struct{})
	readers.Go(func() {
		for {
			select {
			case <-done:
				return
			default:
			}
			ctrl.ValuesChanged(settingswindow.Values{
				AIGeneration: settingswindow.AIGenerationSettings{Provider: "codex"},
			})
		}
	})

	h.app.setAIGenerationSettings(settingswindow.AIGenerationSettings{Provider: "codex", CustomInstructions: "first"})
	second.app.setAIGenerationSettings(settingswindow.AIGenerationSettings{Provider: "claude", CustomInstructions: "second"})
	h.settle()
	second.settle()
	close(done)
	readers.Wait()

	if h.app.settings.AIGeneration.Provider != "claude" || h.app.settings.AIGeneration.CustomInstructions != "second" {
		t.Fatalf("AIGeneration did not converge: %+v", h.app.settings.AIGeneration)
	}
	if vals := h.app.settingsWindowValues(); vals.AIGeneration.Provider != "claude" || vals.AIGeneration.CustomInstructions != "second" {
		t.Fatalf("settingsWindowValues AIGeneration = %+v, want claude / second", vals.AIGeneration)
	}
}
