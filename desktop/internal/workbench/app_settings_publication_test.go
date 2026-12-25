package workbench

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/netproxy"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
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
		t.Fatalf("local save overwrote external settings: vim=%v theme=%q fonts=%v keymap=%v", saved.VimMode, saved.Theme, saved.Fonts, saved.Keymap)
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
			LineNumbers:                   &lineNumbers,
			FoldImportsByDefault:          &lineNumbers,
			FoldMethodsByDefault:          &lineNumbers,
			FoldNestedTypesByDefault:      &lineNumbers,
			FoldTypesInFunctionsByDefault: &lineNumbers,
			RainbowLightColors:            []string{"#111111"},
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
		TreeNameDurationMS:             &tabLimit,
		TerminalProvider:               &core.TerminalProviderPreference{ProviderID: "test"},
		GitAutoFetchDisabledRepos:      []string{"original"},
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
	*cloned.EditorPreferences.FoldImportsByDefault = false
	*cloned.EditorPreferences.FoldMethodsByDefault = false
	*cloned.EditorPreferences.FoldNestedTypesByDefault = false
	*cloned.EditorPreferences.FoldTypesInFunctionsByDefault = false
	*cloned.TreeNameDurationMS = 0
	cloned.TerminalProvider.ProviderID = "mutated"
	cloned.GitAutoFetchDisabledRepos[0] = "mutated"
	if !lineNumbers || tabLimit != 12 || original.TerminalProvider.ProviderID != "test" || original.GitAutoFetchDisabledRepos[0] != "original" {
		t.Fatal("a snapshot still aliases folding defaults, tree timing, the terminal provider or Git exclusions")
	}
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

	// Only fields with their own editor or geometry owner may bypass this publication.
	excluded := []string{"EditorPreferences", "WindowWidth", "WindowHeight", "WindowMaximized", "WindowOrigin",
		"SettingsWindowWidth", "SettingsWindowHeight", "SettingsWindowOrigin", "SettingsWindowMaximized",
		"SettingsWindowPage", "SettingsWindowPluginPage"}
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
		if !included[field.Name] == slices.Contains(excluded, field.Name) {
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
	swState := settingswindow.WindowState{Width: 1180, Height: 820}
	state := &editorPreferencesPublication{
		appLatest: appSettingsSnapshot{values: settings{Theme: themeLight}, generation: 2},
		activeSave: &settingsSaveBatch{request: settingsSaveRequest{
			geometryOnly: true,
			geometry:     settingsGeometry{settingsWindow: &swState},
		}},
		pendingSave: &settingsSaveBatch{},
	}

	queued, _ := state.publishedSnapshot()
	if got := queued.values; got.SettingsWindowWidth != 1180 || got.SettingsWindowHeight != 820 || got.Theme != themeLight {
		t.Fatalf("published snapshot lost geometry or pending preference: %dx%d, mode %q", got.SettingsWindowWidth, got.SettingsWindowHeight, got.Theme)
	}
}

func TestAppSettingsPublicationSharesAIGeneration(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	second := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(h.store.Dir()),
		Languages: []string{"en"},
	})

	h.app.setAIGenerationSettings(settingswindow.AIGenerationSettings{Provider: "codex", CustomInstructions: "first"})
	second.app.setAIGenerationSettings(settingswindow.AIGenerationSettings{Provider: "claude", CustomInstructions: "second"})
	h.settle()
	second.settle()

	if h.app.settings.AIGeneration.Provider != "claude" || h.app.settings.AIGeneration.CustomInstructions != "second" {
		t.Fatalf("AIGeneration did not converge: %+v", h.app.settings.AIGeneration)
	}
	if vals := h.app.settingsWindowValues(); vals.AIGeneration.Provider != "claude" || vals.AIGeneration.CustomInstructions != "second" {
		t.Fatalf("settingsWindowValues AIGeneration = %+v, want claude / second", vals.AIGeneration)
	}
}

// The app snapshot predates an editor-only change. A successful write cleared pendingEditor,
// but an unreadable file still has to be recovered from the most recent editor snapshot.
func TestAppSettingsRecoveryKeepsEditorPreferences(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		corrupt, geometryOnly bool
	}{{"missing/full", false, false}, {"missing/geometry", false, true}, {"corrupt/full", true, false}, {"corrupt/geometry", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			h.settle()
			want := core.EditorStoredPreferences{LineNumbers: new(false), FoldMethodsByDefault: new(true)}
			resolved, err := core.NewClient().ResolveEditorPreferences(t.Context(), want)
			if err != nil {
				t.Fatal(err)
			}
			h.app.setEditorPreferences(want, resolved)
			h.settle()
			path := filepath.Join(h.store.Dir(), settingsFile)
			if tc.corrupt {
				err = os.WriteFile(path, []byte("{"), 0o600)
			} else {
				err = os.Remove(path)
			}
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), settingsFlushTimeout)
			defer cancel()
			if err := h.app.enqueueSettingsSave(tc.geometryOnly, nil).wait(ctx); err != nil {
				t.Fatal(err)
			}
			var saved settings
			if found, err := h.store.Load(settingsFile, &saved); err != nil || !found || !reflect.DeepEqual(saved.EditorPreferences, want) {
				t.Fatalf("editor snapshot lost on recovery: %+v (found=%t, err=%v)", saved.EditorPreferences, found, err)
			}
		})
	}
}

func TestAppSettingsMissingFileReadKeepsLastPublication(t *testing.T) {
	want := core.EditorStoredPreferences{LineNumbers: new(false)}
	state := &editorPreferencesPublication{
		latest:    editorPreferencesSnapshot{stored: want, generation: 3},
		appLatest: appSettingsSnapshot{values: settings{VimMode: true}, generation: 2},
	}
	state.completeSettingsRead(false, settings{}, core.EditorPreferences{}, 3, 0, false, nil)
	snap, editor := state.publishedSnapshot()
	if editor.generation != 3 || !snap.values.VimMode || !reflect.DeepEqual(snap.values.EditorPreferences, want) {
		t.Fatalf("transient removal replaced the last known settings: generation=%d, editor=%+v", editor.generation, snap.values.EditorPreferences)
	}
}

func TestAppSettingsPublicationStopsExcludedFetchInAnotherWindow(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	other := newHarnessWithOptions(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(h.store.Dir()), Languages: []string{"en"}})
	other.settle()
	// Keep the network out of this test and observe the registered operation's cancellation.
	const repo = "local/alpha"
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	fetch := &h.app.project.autoFetch
	fetch.activeKey, fetch.activeCancel = repo, cancel
	other.app.setGitAutoFetchRepoEnabled(repo, false)
	h.app.drainSettings()
	if !h.app.isAutoFetchRepoKeyDisabled(repo) || ctx.Err() == nil {
		t.Fatal("new exclusion did not reach the running fetch or its background snapshot")
	}
	other.app.resetGitAutoFetchRepos()
	h.app.drainSettings()
	if h.app.isAutoFetchRepoKeyDisabled(repo) {
		t.Fatal("reset did not clear the background snapshot")
	}
}

func TestAppSettingsPublicationKeepsInFlightUpdateSource(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	u := h.app.updates
	u.status.Downloading, u.status.Available = true, "2.0.0"
	next := h.app.settings.clone()
	next.DownloadSource = "github"
	h.app.applyAppSettings(next)
	if u.downloadSource != "" || u.status.Available != "2.0.0" {
		t.Fatal("a new source replaced the running download's source")
	}
	var stored settings
	u.store(&stored)
	if stored.DownloadSource != "github" {
		t.Fatal("an unrelated save would overwrite the newly published source")
	}
	h.app.changeUpdate(func(s *settingswindow.UpdateStatus) { s.Downloading = false })
	h.app.drain()
	if u.downloadSource != "github" || u.status.Available != "" {
		t.Fatal("the deferred feed did not replace the stale result once the download finished")
	}
}

func TestAppSettingsPublicationEditsBeforeDeferredUpdateFeedDrains(t *testing.T) {
	const stable, auto = buildinfo.ChannelStable, buildinfo.ChannelAutoBuild
	const github, cnb = buildinfo.DownloadSourceGitHub, buildinfo.DownloadSourceCNB
	const first, latest = "https://mirror.example.com/stable.json", "https://other.example.com/stable.json"
	for _, tc := range []struct {
		name                  string
		choose                func(*App)
		channel, source, feed string
	}{
		{"channel", func(a *App) { a.setUpdateChannel(stable, false, false) }, "", github, first},
		{"source", func(a *App) { a.setDownloadSource(cnb) }, auto, cnb, first},
		{"custom feed", func(a *App) { a.setUpdateSource(stable, latest) }, auto, github, latest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			h.settle()
			other := newHarnessWithOptions(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(h.store.Dir()), Languages: []string{"en"}})
			other.settle()
			a, u := h.app, h.app.updates
			u.installed, u.open, u.status.Downloading = stable, nil, true
			other.app.settings.UpdateChannel = auto
			other.app.settings.DownloadSource = github
			other.app.settings.UpdateSources = map[string]string{stable: first}
			other.app.publishAppSettings()
			a.drainAppSettings()
			a.changeUpdate(func(s *settingswindow.UpdateStatus) { s.Downloading = false })
			// The user action was already queued ahead of the completion callback.
			tc.choose(a)
			a.drain()
			var current settings
			u.store(&current)
			if current.UpdateChannel != tc.channel || current.DownloadSource != tc.source || current.UpdateSources[stable] != tc.feed {
				t.Fatalf("deferred publication overwrote a newer choice: channel=%q source=%q feed=%q", current.UpdateChannel, current.DownloadSource, current.UpdateSources[stable])
			}
		})
	}
}

func TestAppSettingsPublicationSharesCommittedKeyStorage(t *testing.T) {
	const file, vault = settingswindow.ProviderKeyStorageFile, settingswindow.ProviderKeyStorageKeychain
	dir := providerKeyStorageDir(t, file)
	h, keys := providerKeyStorageWindow(t, dir, &memoryCredentialBackend{items: map[string]string{}}, filepath.Join(dir, "keys.json"))
	other := newHarnessWithOptions(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(dir), Languages: []string{"en"}})
	other.settle()
	if other.app.providerKeys != keys {
		t.Fatal("a second window created a separate key migration owner")
	}
	state := h.app.settingsSaveState()
	state.Lock()
	editorGen, serial := state.latest.generation, state.savedSerial
	state.Unlock()
	// The directory watcher can see a newly written mode before the key
	// migration commits. A file read alone must never redirect key access.
	state.completeSettingsRead(true, settings{Theme: themeDark, ProviderKeyStorage: vault}, core.EditorPreferences{}, editorGen, serial, true, nil)
	other.app.drainSettings()
	if mode := other.app.settings.ProviderKeyStorage; mode != file {
		t.Fatalf("an unstaged mode reached the second window: %q", mode)
	}
	h.app.setProviderKeyStorage(vault)
	h.await("key migration completed", func() bool {
		return !state.providerKeySwitch.Load() && h.app.settings.ProviderKeyStorage == vault
	})
	other.app.drainSettings()
	if got := (agentSessionSettings{a: other.app}).State().ProviderKeyStorage; got != vault || other.app.providerKeys.Mode() != vault {
		t.Fatalf("settings and key store disagree after migration: page %q active %q", got, other.app.providerKeys.Mode())
	}
}

func TestAppSettingsPublicationRetriesFailedThemeChange(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	ctx, cancel := context.WithTimeout(t.Context(), settingsFlushTimeout)
	defer cancel()
	if err := h.app.queueSettingsSave().wait(ctx); err != nil {
		t.Fatal(err)
	}
	h.app.settingsDiskWriter = func(*store.Store, settings) (string, error) {
		return "", errors.New("failed to save the chosen mode")
	}
	h.app.setTheme(themeLight)
	h.settle()
	h.app.settingsDiskWriter = nil
	h.app.settings.VimMode = true
	if err := h.app.queueSettingsSave().wait(ctx); err != nil {
		t.Fatal(err)
	}
	var saved settings
	if _, err := h.store.Load(settingsFile, &saved); err != nil || saved.Theme != themeLight || !saved.VimMode {
		t.Fatalf("retry lost the theme or unrelated edit: mode %q Vim %v, err %v", saved.Theme, saved.VimMode, err)
	}
}

func TestAppSettingsPublicationRejectsStaleNetworkPolicy(t *testing.T) {
	resetNetproxyOnCleanup(t)
	dir := t.TempDir()
	kernel := &staleNetworkKernel{
		testKernel:   &testKernel{Client: core.NewClient()},
		firstStarted: make(chan struct{}), releaseFirst: make(chan struct{}), firstDone: make(chan struct{}),
	}
	h := newNetworkHarness(t, dir, kernel, &memoryCredentialBackend{})
	other := newHarnessWithOptions(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(dir), Languages: []string{"en"}})
	awaitNetwork(t, h)
	awaitNetwork(t, other)
	release := sync.OnceFunc(func() { close(kernel.releaseFirst) })
	defer release()
	h.app.setNetwork(settingswindow.NetworkSettings{Mode: "custom", Host: "stale.invalid", Port: 8080}, nil)
	awaitChannel(t, kernel.firstStarted, "first window proxy resolution")
	other.app.setNetwork(settingswindow.NetworkSettings{Mode: "direct"}, nil)
	awaitNetwork(t, other)
	release()
	awaitChannel(t, kernel.firstDone, "first window proxy resolution to finish")
	// No UI pump in the first window. An older asynchronous policy must
	// already be obsolete even if that window has not drained its wake.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := h.app.network.tasks.WaitContext(ctx); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://example.invalid/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if proxy, err := netproxy.Proxy(req); err != nil || proxy != nil {
		t.Fatal("a late proxy resolution from the first window replaced the second window's direct policy")
	}
}

func TestAppSettingsPublicationMergesIndependentPluginAndRepoChoices(t *testing.T) {
	dir := t.TempDir()
	initial := settings{
		Theme:                     themeDark,
		AgentSessionConsent:       map[string]bool{"first": true},
		GitAutoFetchDisabledRepos: []string{"first"},
	}
	if err := store.At(dir).Save(settingsFile, initial); err != nil {
		t.Fatal(err)
	}
	open := func() *harness {
		h := newHarnessWithOptions(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(dir), Languages: []string{"en"}})
		h.settle()
		return h
	}
	first, second := open(), open()
	// Keep the second window's UI thread idle between two independent edits
	// of the same collections. It must not restore the revoked grant.
	first.app.setAgentSessionConsent("first", false)
	second.app.setAgentSessionConsent("second", true)
	first.app.setGitAutoFetchRepoEnabled("first", true)
	second.app.setGitAutoFetchRepoEnabled("second", false)
	first.app.dismissPluginRecommendations("", []string{"second"}, "", "")
	second.app.dismissPluginRecommendations("", []string{"first"}, "", "")
	ctx, cancel := context.WithTimeout(t.Context(), settingsFlushTimeout)
	defer cancel()
	if err := second.app.queueSettingsSave().wait(ctx); err != nil {
		t.Fatal(err)
	}
	first.app.drainSettings()
	var disk settings
	if _, err := first.store.Load(settingsFile, &disk); err != nil {
		t.Fatal(err)
	}
	for owner, got := range map[string]settings{"first": first.app.settings, "second": second.app.settings, "disk": disk} {
		if !reflect.DeepEqual(got.AgentSessionConsent, map[string]bool{"second": true}) {
			t.Errorf("%s window restored an old permission: %v", owner, got.AgentSessionConsent)
		}
		if !slices.Equal(got.DismissedPluginRecommendations, []string{"first", "second"}) {
			t.Errorf("%s window forgot a dismissed plugin: %v", owner, got.DismissedPluginRecommendations)
		}
		if !slices.Equal(got.GitAutoFetchDisabledRepos, []string{"second"}) {
			t.Errorf("%s window restored an old exclusion: %v", owner, got.GitAutoFetchDisabledRepos)
		}
	}
}

func TestAppSettingsPublicationKeyMigrationOutlivesOwner(t *testing.T) {
	const file, vault = settingswindow.ProviderKeyStorageFile, settingswindow.ProviderKeyStorageKeychain
	dir := providerKeyStorageDir(t, file)
	owner, keys := providerKeyStorageWindow(t, dir, &memoryCredentialBackend{items: map[string]string{}}, filepath.Join(dir, "keys.json"))
	other := newHarnessWithOptions(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(dir), Languages: []string{"en"}})
	other.settle()

	owner.app.setProviderKeyStorage(vault)
	owner.app.unsubscribeSettings()
	// Closing the initiating window ends its UI loop. No further callback on
	// that loop can be required to commit the staged switch or release it.
	ctx, cancel := context.WithTimeout(t.Context(), settingsFlushTimeout)
	defer cancel()
	if err := owner.app.tasks.running.WaitContext(ctx); err != nil {
		t.Fatal(err)
	}
	other.app.drainSettings()
	if other.app.settingsSaveState().providerKeySwitch.Load() {
		t.Fatal("the closed window left the directory's key migration locked")
	}
	if got := other.app.settings.ProviderKeyStorage; got != vault || keys.Mode() != vault {
		t.Fatalf("key migration did not finish after closing its owner: settings=%q active=%q", got, keys.Mode())
	}
}

func TestAppSettingsPublicationCloseRetriesDirtyFields(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	other := newHarnessWithOptions(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(h.store.Dir()), Languages: []string{"en"}})
	other.settle()
	h.app.settingsDiskWriter = func(*store.Store, settings) (string, error) {
		return "", errors.New("disk full")
	}
	h.app.setVimMode(true)
	h.settle()
	h.app.settingsDiskWriter = nil
	// Closing is the last chance to persist a failed preference write. Only
	// the directory's dirty fields and the closing window's geometry apply.
	if other.app.settings.VimMode {
		t.Fatal("closing window should still be behind the publication")
	}
	other.app.setSettingsWindowState(settingswindow.WindowState{Width: 1180, Height: 820})
	other.settle()
	var saved settings
	if found, err := h.store.Load(settingsFile, &saved); err != nil || !found || !saved.VimMode || saved.SettingsWindowWidth != 1180 {
		t.Fatalf("close lost the pending edit: found=%v vim=%v width=%d err=%v", found, saved.VimMode, saved.SettingsWindowWidth, err)
	}
}

// New may finish well before its native window first calls Config. Exercise
// that gap without letting a driver subscribe on the test's behalf.
func pendingSettingsWindow(t *testing.T, dir string) *App {
	t.Helper()
	a := New(Options{Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(dir), Languages: []string{"en"}})
	t.Cleanup(func() {
		a.unsubscribeSettings()
		ctx, cancel := context.WithTimeout(context.Background(), settingsFlushTimeout)
		defer cancel()
		if err := a.tasks.running.WaitContext(ctx); err != nil {
			t.Errorf("pending window tasks: %v", err)
		}
		if err := a.network.tasks.WaitContext(ctx); err != nil {
			t.Errorf("pending network requests: %v", err)
		}
		if err := a.sessions.releaseWorkspaceNumber(); err != nil {
			t.Errorf("workspace number: %v", err)
		}
	})
	return a
}

func TestAppSettingsPublicationOwnsWindowsBeforeTheirFirstFrame(t *testing.T) {
	dir := themedTestStore(t, "dark").Dir()
	first := pendingSettingsWindow(t, dir)
	// A disk change between constructors belongs to the initial watch read.
	// It must not create a second, different snapshot with the same revision.
	if err := store.At(dir).Save(settingsFile, settings{Theme: themeDark, HideMinimap: true}); err != nil {
		t.Fatal(err)
	}
	second := pendingSettingsWindow(t, dir)
	if first.settingsAppGeneration == second.settingsAppGeneration && first.settings.HideMinimap != second.settings.HideMinimap {
		t.Error("two windows assigned different settings to one generation")
	}
	// Capture the handles a background migration or proxy resolution would
	// have received at construction. Subscribing later cannot replace them.
	keys, network := first.providerKeys, first.network.networkQueue
	first.settings.VimMode = true
	first.publishAppSettings()
	second.subscribeSettings()
	first.subscribeSettings()
	second.drainAppSettings()
	if !second.settings.VimMode {
		t.Error("subscribing in reverse order lost the first window's preference")
	}
	if first.settingsPublication != second.settingsPublication || first.providerKeys != keys || second.providerKeys != keys ||
		first.network.networkQueue != network || second.network.networkQueue != network {
		t.Error("native windows constructed before subscription acquired separate directory owners")
	}
}

func TestAppSettingsPublicationRestartsAfterLastSubscriberClosed(t *testing.T) {
	dir := themedTestStore(t, "dark").Dir()
	first := pendingSettingsWindow(t, dir)
	first.subscribeSettings()
	second := pendingSettingsWindow(t, dir)
	state := first.settingsPublication
	state.Lock()
	previousWatch, previousThemes := state.watch, state.themes
	state.themeModeRevision, state.watchReady = 100, true
	state.Unlock()
	first.unsubscribeSettings()
	awaitSettingsSave(t, previousThemes.Done(), "previous appearance runtime stopped")
	second.subscribeSettings()
	ctx, cancel := context.WithTimeout(t.Context(), settingsFlushTimeout)
	defer cancel()
	if err := second.tasks.running.WaitContext(ctx); err != nil {
		t.Fatal(err)
	}
	state.Lock()
	defer state.Unlock()
	if state.watch == previousWatch || !state.watch.active() || state.watchReady {
		t.Error("the new window did not start a fresh directory watch with an initial read")
	}
	if state.themes == previousThemes || state.themeModeRevision != 0 {
		t.Error("the former runtime's revision suppresses the new owner's theme selections")
	}
}

func TestAppSettingsPublicationKeepsThemeSlotsAtModeCommit(t *testing.T) {
	disk := themedTestStore(t, "dark")
	a := pendingSettingsWindow(t, disk.Dir())
	// Another client chose the mode and slots. Let the appearance worker
	// validate both without draining that publication on the UI thread yet.
	next := settings{Theme: themeLight, ThemeConfig: core.ThemeConfig{LightTheme: "mist", DarkTheme: "midnight"}}
	if err := disk.Save(settingsFile, next); err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	manager := appearance.Start(disk.Dir(), sync.OnceFunc(func() { close(ready) }), nil)
	defer func() {
		manager.Close()
		awaitSettingsSave(t, manager.Done(), "appearance runtime stopped")
	}()
	state := a.settingsSaveState()
	state.Lock()
	state.themes = manager
	state.Unlock()
	awaitSettingsSave(t, ready, "validated theme slots")
	if pub := manager.Load(); pub.Failure != nil || pub.Saved != next.ThemeConfig {
		t.Fatalf("appearance did not validate the external selection: %+v, %v", pub.Saved, pub.Failure)
	}

	// A local mode save must invalidate stale mode reads. The worker can
	// coalesce identical reloads, so the slots must survive this first drain.
	a.settings.Theme = themeLight
	ctx, cancel := context.WithTimeout(t.Context(), settingsFlushTimeout)
	defer cancel()
	if err := a.queueSettingsSave().wait(ctx); err != nil {
		t.Fatal(err)
	}
	a.drainThemes(state)
	snapshot, _ := state.publishedSnapshot()
	if got := snapshot.values; got.ThemeConfig != next.ThemeConfig || got.Theme != next.Theme {
		t.Fatalf("new windows and recovery lost the external selection: %q %+v", got.Theme, got.ThemeConfig)
	}
}

func TestAppSettingsPublicationMergesGenerationEdits(t *testing.T) {
	dir := t.TempDir()
	first, second := newSessionHarness(t, dir, nil), newSessionHarness(t, dir, nil)
	first.settle()
	second.settle()

	// Neither window has drained the other's change.
	want := settingswindow.AIGenerationSettings{Provider: "global:one", Model: "large", CustomInstructions: "use a verb"}
	first.app.setAIGenerationSettings(want)
	second.app.setAIGenerationSettings(settingswindow.AIGenerationSettings{Language: "english", IncludeBody: true})
	want.Language, want.IncludeBody = "english", true
	first.app.drainSettings()
	if got := first.app.aiGenerationSettings(); got != want {
		t.Errorf("saving the output options discarded another window's choices: %+v", got)
	}

	// Editing a model also selects its provider. The model belongs to the
	// provider the user saw, even if only the other window changed providers.
	local := second.app.aiGenerationSettings()
	remote := first.app.aiGenerationSettings()
	remote.Provider, remote.Model, remote.CustomInstructions = "global:two", "fast", "include tests"
	first.app.setAIGenerationSettings(remote)
	local.Model = "small"
	second.app.setAIGenerationSettings(local)
	want.Model, want.CustomInstructions = "small", "include tests"
	first.app.drainSettings()
	if got := first.app.aiGenerationSettings(); got != want {
		t.Errorf("provider/model pair or independent instructions lost: %+v", got)
	}
	first.settle()
	second.settle()
	var saved settings
	if found, err := first.store.Load(settingsFile, &saved); !found || err != nil || saved.AIGeneration != want {
		t.Fatalf("saved generation choices = %+v, want %+v (found=%t, err=%v)", saved.AIGeneration, want, found, err)
	}
}

func TestAppSettingsPublicationAppliesQueuedGenerationControls(t *testing.T) {
	dir := t.TempDir()
	first, second := newSessionHarness(t, dir, nil), newSessionHarness(t, dir, nil)
	first.settle()
	second.settle()
	// The settings window queued its edit before its App learned of the other
	// window's publication. The App drains the publication before its queue.
	send := second.app.settingsWindowOptions().SetAIGeneration
	send(settingswindow.AIGenerationEdit{Revision: 1, IncludeBody: true, Value: settingswindow.AIGenerationSettings{IncludeBody: true}})
	want := settingswindow.AIGenerationSettings{Provider: "global:one", Model: "small", Language: "english", CustomInstructions: "use a verb"}
	first.app.setAIGenerationSettings(want)
	second.app.drain()
	want.IncludeBody = true
	if got := second.app.aiGenerationSettings(); got != want {
		t.Fatalf("queued switch overwrote newer choices: %+v, want %+v", got, want)
	}

	// A later edit that already matches the owner's state still needs an
	// acknowledgement, but it must not start another disk write.
	state := second.app.settingsPublication
	state.Lock()
	serial := state.saveSerial
	state.Unlock()
	send(settingswindow.AIGenerationEdit{Revision: 2, CustomInstructions: true, Value: want})
	second.app.drain()
	values := second.app.settingsWindowValues()
	state.Lock()
	after := state.saveSerial
	state.Unlock()
	if values.AIGenerationRevision != 2 || values.AIGeneration != want || after != serial {
		t.Fatalf("unchanged edit acknowledged as %d, settings saves %d -> %d", values.AIGenerationRevision, serial, after)
	}
}

// Delay earlier choices before they enter the plugin service's file lock. The
// lock alone cannot preserve the order in which a user made those choices.
func TestAppSettingsPublicationSerializesNativeExecutionWrites(t *testing.T) {
	const id = "org.example.order"
	preferences := store.At(t.TempDir())
	service, err := pluginservice.OpenAnother(core.NewClient(), preferences, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		state := &editorPreferencesPublication{}
		first := &App{plugins: service, settingsPublication: state}
		second := &App{plugins: service, settingsPublication: state}
		release := make(chan struct{})
		first.saveNativeExecution(func() error {
			<-release
			return service.SetDefaultNativeExecution(core.NativeExecutionIsolated)
		})
		first.saveNativeExecution(func() error {
			<-release
			return service.SetNativeExecution(id, core.NativeExecutionIsolated)
		})
		synctest.Wait()
		second.setDefaultNativeExecution(core.NativeExecutionInProcess)
		second.setNativeExecution(id, core.NativeExecutionInProcess)
		synctest.Wait()
		close(release)
		synctest.Wait()
		mode, choices, err := pluginstate.ExecutionChoices(preferences)
		if err != nil || mode != core.NativeExecutionInProcess || choices[id] != core.NativeExecutionInProcess {
			t.Fatalf("older writes won over the newer choices: default=%q plugin=%q err=%v", mode, choices[id], err)
		}
	})
}
