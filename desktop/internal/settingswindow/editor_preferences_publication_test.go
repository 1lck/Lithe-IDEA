package settingswindow

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/vivaui/viva/app"
)

func TestEditorPreferencesPublicationRefreshesOpenSettings(t *testing.T) {
	var saved core.EditorStoredPreferences
	ctrl := NewController(Options{SetEditorPreferences: func(stored core.EditorStoredPreferences, _ core.EditorPreferences) { saved = stored }})
	w := newWindow(ctrl, Values{Language: "en"})
	ctrl.current = w
	w.sess.page = pageEditor
	d := openWindow(t, w)
	d.pump()
	on := true
	stored := core.EditorStoredPreferences{
		RainbowBrackets: &on, RainbowVariables: &on,
		RainbowLightColors: []string{"#112233", "#445566"},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resolved, err := core.NewClient().ResolveEditorPreferences(ctx, stored)
	if err != nil {
		t.Fatal(err)
	}
	ctrl.EditorPreferencesChanged(core.EditorStoredPreferences{}, core.EditorPreferences{})
	ctrl.EditorPreferencesChanged(stored, resolved)
	d.pump()
	if !reflect.DeepEqual(w.sess.values.EditorStoredPreferences, stored) || !reflect.DeepEqual(w.sess.values.EditorPreferences, resolved) {
		t.Fatal("open settings did not display the newest published preferences")
	}
	d.click(i18n.Shared(i18n.English, "desktop.editorPrefs.lineNumbers"))
	d.pump()
	if saved.RainbowVariables == nil || !*saved.RainbowVariables || !reflect.DeepEqual(saved.RainbowLightColors, stored.RainbowLightColors) {
		t.Fatalf("editing another setting reverted the published rainbow preferences: %+v", saved)
	}
}

func TestSettingsWindowValuesChangedUpdatesOpenWindow(t *testing.T) {
	ctrl := NewController(Options{
		TerminalProviders: func(context.Context) ([]TerminalProviderInfo, error) {
			return []TerminalProviderInfo{testTerminalProvider()}, nil
		},
		OpenTerminalSettings: openTestTerminalSettings,
		MarketplaceSources:   []string{"https://initial.example/plugins.json"},
		TerminalShells:       func() ([]localshell.Choice, string) { return nil, "" },
		StopTime:             func() (StopTime, bool) { return StopTime{Default: 5, Min: 1, Max: 30}, true },
	})
	lineNumbers := false
	initialStored := core.EditorStoredPreferences{LineNumbers: &lineNumbers}
	initialWindow := WindowState{Width: 920, Height: 640}
	w := newWindow(ctrl, Values{
		Language:                "en",
		Theme:                   "light",
		Window:                  initialWindow,
		EditorStoredPreferences: initialStored,
		TerminalScrollback:      5000,
	})
	ctrl.current = w
	w.sess.page = pageTerminal
	d := openWindow(t, w, func(c *app.Config) { c.Height = 1000 })
	fake := d.terminalSession()
	cfg, _ := fake.lastConfig()

	// Unfocused terminal scrollback follows published changes, while active drafts are preserved.
	nextFonts := []fontprefs.Font{{Family: "Menlo", Size: 16, LineSpacing: 1.4, Ligatures: true, Scopes: []fontprefs.Scope{fontprefs.Editor}}}
	nextSources := []string{"https://updated.example/plugins.json"}
	ctrl.ValuesChanged(Values{
		Language:           "zh-Hans",
		Theme:              "dark",
		Fonts:              nextFonts,
		VimMode:            true,
		AutoUpdatePlugins:  true,
		TerminalScrollback: 8000,
		MarketplaceSources: nextSources,
	})
	d.pump()

	if w.sess.values.Language != "zh-Hans" || w.sess.values.Theme != "dark" || !w.sess.values.VimMode || !w.sess.values.AutoUpdatePlugins {
		t.Fatalf("published language=%q theme=%q vim=%v plugin updates=%v", w.sess.values.Language, w.sess.values.Theme, w.sess.values.VimMode, w.sess.values.AutoUpdatePlugins)
	}
	if normalized := fontprefs.Normalize(nextFonts); !reflect.DeepEqual(w.sess.values.Fonts, normalized) {
		t.Fatalf("fonts = %+v, want %+v", w.sess.values.Fonts, normalized)
	}
	if fake.field.Text() != "8000" {
		t.Fatalf("idle scrollback field = %q, want 8000", fake.field.Text())
	}
	if !slices.Equal(w.market.custom, nextSources) {
		t.Fatalf("marketplace custom sources = %v, want %v", w.market.custom, nextSources)
	}
	if !reflect.DeepEqual(w.sess.values.EditorStoredPreferences, initialStored) || w.sess.values.Window != initialWindow {
		t.Fatalf("ValuesChanged overwrote preserved fields: stored=%+v window=%+v", w.sess.values.EditorStoredPreferences, w.sess.values.Window)
	}

	// Simulate an active focused editing draft on TerminalScrollback.
	d.click(cfg.Labels.ScrollbackTitle)
	fake.field.SetText("")
	d.typeText("45000")
	ctrl.ValuesChanged(Values{
		Language:           "en",
		Theme:              "dark",
		TerminalScrollback: 12000,
		MarketplaceSources: []string{},
	})
	d.pump()
	if w.sess.values.Language != "en" || w.sess.values.AutoUpdatePlugins {
		t.Fatalf("second publication language=%q plugin updates=%v", w.sess.values.Language, w.sess.values.AutoUpdatePlugins)
	}
	if fake.field.Text() != "45000" {
		t.Fatalf("published update clobbered active scrollback draft: %q", fake.field.Text())
	}
	if w.sess.values.TerminalScrollback != 12000 {
		t.Fatalf("underlying scrollback not updated during active draft: %d", w.sess.values.TerminalScrollback)
	}
	if len(w.market.custom) != 0 {
		t.Fatalf("clearing marketplace sources left %v", w.market.custom)
	}

	// Simulate an active focused editing draft on ProcessTermination GracefulStopSeconds.
	w.requestPage(pageProcessTermination)
	d.pump()
	d.click(i18n.Shared(i18n.English, "native.timeToExit"))
	w.stopTimeEditing = true
	w.stopTimeField.SetText("12")
	stopSeconds := uint32(9)
	ctrl.ValuesChanged(Values{
		Language:           "en",
		Theme:              "dark",
		TerminalScrollback: 12000,
		ProcessTermination: ProcessTermination{GracefulStopSeconds: &stopSeconds},
	})
	d.pump()
	if w.stopTimeField.Text() != "12" {
		t.Fatalf("published update clobbered active stop time draft: %q", w.stopTimeField.Text())
	}
	if w.sess.values.ProcessTermination.GracefulStopSeconds == nil || *w.sess.values.ProcessTermination.GracefulStopSeconds != 9 {
		t.Fatalf("underlying stop time not updated during active draft: %v", w.sess.values.ProcessTermination.GracefulStopSeconds)
	}
}

func TestSettingsWindowValuesChangedRefreshesInlineEditSelection(t *testing.T) {
	const local, other = "dev.lithe.test.local", "dev.lithe.test.other"
	selection := AIGenerationSettings{InlineEditPluginID: local}
	ctrl := NewController(Options{
		AIGeneration:     func() AIGenerationSettings { return selection },
		InlineGenerators: func() []string { return []string{local} },
		SetAIGeneration:  func(AIGenerationSettings) { t.Error("publication wrote back a selection") },
	})
	values := Values{Language: "en"}
	w := newWindow(ctrl, values)
	ctrl.current = w
	w.sess.page = pageAIGeneration
	d := openWindow(t, w)
	if !d.text(local) {
		t.Fatal("initial inline edit plugin missing")
	}
	selection.InlineEditPluginID = other
	ctrl.ValuesChanged(values)
	d.pump()
	missing := i18n.SharedFormat(w.marketLanguage(), "desktop.settings.aiGeneration.providerUnavailable", map[string]string{"name": other})
	if !d.text(missing) {
		t.Fatal("an open settings page lost the selection from another workspace")
	}
}

func TestSettingsWindowValuesChangedSyncsCachedPagesAndPreservesEdits(t *testing.T) {
	var steppingSaves []steppingChange
	var networkSaves []NetworkSettings
	var localHistorySaves []LocalHistorySettings
	localHistSource := &fakeLocalHistory{usage: core.HistoryUsage{UsedBytes: 4 << 20, LimitBytes: 50 << 20}, open: true}
	strPtr := func(s string) *string { return &s }

	ctrl := NewController(Options{
		SteppingAdapters: func(context.Context) ([]SteppingAdapter, error) {
			return []SteppingAdapter{
				{ID: "dlv", Name: "Delve", Defaults: core.DebugSteppingFilters{SkipSynthetics: false}},
				{ID: "lldb", Name: "LLDB", Defaults: core.DebugSteppingFilters{SkipConstructors: false}},
			}, nil
		},
		NormalizeSteppingFilters: func(_ context.Context, _ string, f core.DebugSteppingFilters) (core.DebugSteppingFilters, error) {
			return f, nil
		},
		SetSteppingFilters: func(id string, filters *core.DebugSteppingFilters) {
			steppingSaves = append(steppingSaves, steppingChange{id, filters})
		},
		ProbeGitExecutable: func(_ context.Context, candidate string) (core.GitExecutableInfo, error) {
			if candidate == "/opt/homebrew/bin/git" {
				return core.GitExecutableInfo{Executable: strPtr("/opt/homebrew/bin/git"), Version: strPtr("2.47.0")}, nil
			}
			return core.GitExecutableInfo{Executable: strPtr("/usr/bin/git"), Version: strPtr("2.45.0")}, nil
		},
		SetGitExecutable: func(string) {},
		SetNetwork: func(n NetworkSettings, _ *string) {
			networkSaves = append(networkSaves, n)
		},
		SetLocalHistory: func(lh LocalHistorySettings) {
			localHistorySaves = append(localHistorySaves, lh)
		},
		LocalHistory: localHistSource,
	})
	baseValues := Values{
		Language: "en",
		Theme:    "dark",
		Network:  NetworkSettings{Mode: "direct"},
		LocalHistory: LocalHistorySettings{
			IgnorePatterns: []string{"*.bak"},
			LimitMegabytes: 50,
		},
	}
	w := newWindow(ctrl, baseValues)
	ctrl.current = w
	w.sess.page = pageDebuggers
	d := openWindow(t, w, func(c *app.Config) { c.Height = 2400 })
	d.until("debuggers loaded", func() bool { return w.stepping.loaded })
	d.pump()
	if _, ok := w.stepping.drafts["dlv"]; !ok {
		t.Fatal("expected viewing Debuggers to populate draft entry for dlv")
	}

	// Switch away without editing, then receive sibling update for dlv; clicking OK must NOT revert dlv.
	w.requestPage(pageGeneral)
	d.pump()
	updatedValues := baseValues
	updatedValues.SteppingFilters = map[string]core.DebugSteppingFilters{
		"dlv": {SkipSynthetics: true},
	}
	ctrl.ValuesChanged(updatedValues)
	d.pump()
	if pending := w.steppingPending(); len(pending) != 0 {
		t.Fatalf("remote SteppingFilters change left stale pending drafts: %v", pending)
	}
	w.requestPage(pageDebuggers)
	d.pump()
	if !w.steppingDraftOf(w.stepping.adapters[0]).filters().SkipSynthetics {
		t.Fatal("revisiting Debuggers did not reflect published SteppingFilters")
	}

	// Unsaved active Stepping edit on an untouched adapter survives remote updates to other adapters.
	d.click(i18n.Shared(i18n.English, "desktop.settings.stepping.skipStaticInitializers"))
	d.pump()
	updatedValues2 := updatedValues
	updatedValues2.SteppingFilters = map[string]core.DebugSteppingFilters{
		"dlv":  {SkipSynthetics: true, SkipStaticInitializers: true},
		"lldb": {SkipConstructors: true},
	}
	ctrl.ValuesChanged(updatedValues2)
	d.pump()
	if !w.steppingDraftOf(w.stepping.adapters[0]).filters().SkipStaticInitializers {
		t.Fatal("active stepping draft switch was discarded on ValuesChanged")
	}

	// GitExecutable: untouched page re-probes and updates input/status; edited draft stays intact.
	w.requestPage(pageGit)
	d.pump()
	d.until("initial git probe finished", func() bool { return w.gitExecutable.ready && !w.gitExecutable.busy })
	if w.gitExecutable.input.Text() != "/usr/bin/git" {
		t.Fatalf("initial git input = %q, want /usr/bin/git", w.gitExecutable.input.Text())
	}
	updatedGit := updatedValues2
	updatedGit.GitExecutable = "/opt/homebrew/bin/git"
	ctrl.ValuesChanged(updatedGit)
	d.pump()
	d.until("updated git probe finished", func() bool {
		return w.gitExecutable.ready && !w.gitExecutable.busy && w.gitExecutable.baseline == "/opt/homebrew/bin/git"
	})
	d.pump()
	if w.gitExecutable.input.Text() != "/opt/homebrew/bin/git" || w.gitExecutable.probed.Version == nil || *w.gitExecutable.probed.Version != "2.47.0" {
		t.Fatalf("published GitExecutable not synced: input=%q probed=%+v", w.gitExecutable.input.Text(), w.gitExecutable.probed)
	}
	w.gitExecutable.input.SetText("/tmp/custom-git-draft")
	updatedGit2 := updatedGit
	updatedGit2.GitExecutable = ""
	ctrl.ValuesChanged(updatedGit2)
	d.pump()
	if w.gitExecutable.input.Text() != "/tmp/custom-git-draft" {
		t.Fatalf("ValuesChanged overwrote user-edited GitExecutable draft: %q", w.gitExecutable.input.Text())
	}

	// Network: untouched page reloads on ValuesChanged; edited draft is preserved.
	w.requestPage(pageNetwork)
	d.pump()
	if !w.network.loaded {
		t.Fatal("expected Network page to load")
	}
	updatedNet := updatedGit2
	updatedNet.Network = NetworkSettings{
		Mode:       "custom",
		ProxyType:  "socks5",
		Host:       "proxy.example",
		Port:       1080,
		Username:   "alice",
		Exclusions: []string{"localhost", "127.0.0.1"},
	}
	ctrl.ValuesChanged(updatedNet)
	d.pump()
	if w.network.host.Text() != "proxy.example" || w.network.port.Text() != "1080" || w.network.exclusions.Text() != "localhost, 127.0.0.1" {
		t.Fatalf("published Network values did not reload form: host=%q port=%q exclusions=%q", w.network.host.Text(), w.network.port.Text(), w.network.exclusions.Text())
	}
	w.applyNetwork(i18n.English)
	if len(networkSaves) != 1 || networkSaves[0].Host != "proxy.example" || networkSaves[0].Port != 1080 {
		t.Fatalf("applying synced Network page wrote stale draft: %+v", networkSaves)
	}
	w.network.host.SetText("unsaved.proxy.example")
	updatedNet2 := updatedNet
	updatedNet2.Network.Host = "other.example"
	ctrl.ValuesChanged(updatedNet2)
	d.pump()
	if w.network.host.Text() != "unsaved.proxy.example" {
		t.Fatalf("ValuesChanged overwrote edited Network host draft: %q", w.network.host.Text())
	}

	// LocalHistory: untouched page reloads and re-measures usage; edited draft is preserved.
	w.requestPage(pageGeneral)
	d.pump()
	d.selectTab(i18n.Shared(i18n.English, "desktop.settings.tabs.localHistory"))
	d.until("initial local history usage", func() bool {
		localHistSource.mu.Lock()
		defer localHistSource.mu.Unlock()
		return len(localHistSource.limits) >= 1
	})
	updatedHist := updatedNet2
	updatedHist.LocalHistory = LocalHistorySettings{
		IgnorePatterns: []string{"*.log"},
		IgnoreRegexes:  []string{"^tmp/"},
		LimitMegabytes: 128,
	}
	ctrl.ValuesChanged(updatedHist)
	d.pump()
	d.until("re-measured local history usage after publication", func() bool {
		localHistSource.mu.Lock()
		defer localHistSource.mu.Unlock()
		return slices.Contains(localHistSource.limits, 128)
	})
	if w.localHistory.limit.Text() != "128" || w.localHistory.regexes.Text() != "^tmp/" || !strings.Contains(w.localHistory.patterns.Text(), "*.log") {
		t.Fatalf("published LocalHistory did not reload: limit=%q regexes=%q patterns=%q", w.localHistory.limit.Text(), w.localHistory.regexes.Text(), w.localHistory.patterns.Text())
	}
	w.localHistory.limit.SetText("256")
	updatedHist2 := updatedHist
	updatedHist2.LocalHistory.LimitMegabytes = 64
	ctrl.ValuesChanged(updatedHist2)
	d.pump()
	if w.localHistory.limit.Text() != "256" {
		t.Fatalf("ValuesChanged overwrote edited LocalHistory limit draft: %q", w.localHistory.limit.Text())
	}

	// Dedicated OK-click regression check: browsing Debuggers without editing, receiving a remote
	// SteppingFilters update, and clicking OK must not write stale drafts back to SetSteppingFilters.
	okCtrl := NewController(Options{
		SteppingAdapters: func(context.Context) ([]SteppingAdapter, error) {
			return []SteppingAdapter{{ID: "dlv", Name: "Delve", Defaults: core.DebugSteppingFilters{SkipSynthetics: false}}}, nil
		},
		NormalizeSteppingFilters: func(_ context.Context, _ string, f core.DebugSteppingFilters) (core.DebugSteppingFilters, error) {
			return f, nil
		},
		SetSteppingFilters: func(id string, filters *core.DebugSteppingFilters) {
			steppingSaves = append(steppingSaves, steppingChange{id, filters})
		},
	})
	okWin := newWindow(okCtrl, baseValues)
	okCtrl.current = okWin
	okWin.sess.page = pageDebuggers
	okDrv := openWindow(t, okWin, func(c *app.Config) { c.Height = 2400 })
	okDrv.until("ok window debuggers loaded", func() bool { return okWin.stepping.loaded })
	okDrv.pump()
	okWin.requestPage(pageGeneral)
	okDrv.pump()
	okCtrl.ValuesChanged(updatedValues)
	okDrv.pump()
	okDrv.click(okWin.text.Settings.OK)
	okDrv.pump()
	if len(steppingSaves) != 0 {
		t.Fatalf("clicking OK after remote stepping update wrote stale drafts: %+v", steppingSaves)
	}
}

func TestGitExecutableProbePreservesDraftDuringBackgroundInspect(t *testing.T) {
	probeStarted := make(chan struct{})
	releaseProbe := make(chan struct{})
	var startOnce, releaseOnce sync.Once
	release := func() {
		releaseOnce.Do(func() { close(releaseProbe) })
	}
	t.Cleanup(release)

	execPath := "/usr/bin/git"
	version := "2.46.0"
	ctrl := NewController(Options{
		ProbeGitExecutable: func(ctx context.Context, _ string) (core.GitExecutableInfo, error) {
			startOnce.Do(func() { close(probeStarted) })
			select {
			case <-releaseProbe:
			case <-ctx.Done():
				return core.GitExecutableInfo{}, ctx.Err()
			}
			return core.GitExecutableInfo{
				Executable: &execPath,
				Version:    &version,
			}, nil
		},
	})
	w := newWindow(ctrl, Values{Language: "en"})
	ctrl.current = w
	w.sess.page = pageGit
	d := openWindow(t, w, func(c *app.Config) { c.Height = 1400 })
	d.until("background git inspect probe started", func() bool {
		select {
		case <-probeStarted:
			return true
		default:
			return false
		}
	})

	w.gitExecutable.input.SetText("/tmp/custom-git-draft")
	release()
	d.until("background git inspect probe finished", func() bool {
		return w.gitExecutable.ready && !w.gitExecutable.busy
	})
	d.pump()

	if w.gitExecutable.input.Text() != "/tmp/custom-git-draft" {
		t.Fatalf("background inspect probe overwrote user draft: %q", w.gitExecutable.input.Text())
	}
	if w.gitExecutable.baseline != execPath {
		t.Fatalf("git baseline = %q, want %q", w.gitExecutable.baseline, execPath)
	}
	if w.gitExecutable.probed.Executable == nil || *w.gitExecutable.probed.Executable != execPath {
		t.Fatalf("git probed executable = %+v, want %q", w.gitExecutable.probed, execPath)
	}
}

func TestSettingsWindowValuesChangedNormalizesAndDetaches(t *testing.T) {
	ctrl := NewController(Options{})
	w := newWindow(ctrl, Values{})
	ctrl.current = w
	values := Values{
		Language: "invalid", Theme: "unknown", EditorTabRows: "unknown", EditorTabOverflow: "unknown",
		TreeNameDurationMS: new(42), GitAutoFetchChoices: []int{60}, GitAutoFetchDisabledRepos: []string{"alpha"},
	}
	ctrl.ValuesChanged(values)
	*values.TreeNameDurationMS, values.GitAutoFetchChoices[0], values.GitAutoFetchDisabledRepos[0] = 0, 20, "beta"
	w.takePublishedValues()
	got := w.sess.values
	if got.Language != "" || got.Theme != "" || got.EditorTabRows != "" || got.EditorTabOverflow != "" {
		t.Error("published display settings were not normalized like a newly opened window")
	}
	if *got.TreeNameDurationMS != 42 || got.GitAutoFetchChoices[0] != 60 || got.GitAutoFetchDisabledRepos[0] != "alpha" {
		t.Error("a queued publication aliased mutable workbench values")
	}
}
