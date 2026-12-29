package settingswindow

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/vivaui/viva/ui"
)

type fakeTerminalSettingsSession struct {
	mu       sync.Mutex
	pluginID string
	provider string
	onUpdate func(json.RawMessage) error
	wake     func()
	mounted  int
	views    int
	closed   int
	configs  []terminalSettingsConfig
	field    ui.Field
	editing  bool
}

func (f *fakeTerminalSettingsSession) Mount() error {
	f.mu.Lock()
	f.mounted++
	f.mu.Unlock()
	return nil
}

func (f *fakeTerminalSettingsSession) Configure(raw json.RawMessage) error {
	var cfg terminalSettingsConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
	}
	f.mu.Lock()
	f.configs = append(f.configs, cfg)
	if !f.editing {
		f.field.SetText(strconv.Itoa(cfg.Scrollback.Value))
	}
	f.mu.Unlock()
	return nil
}

func (f *fakeTerminalSettingsSession) View() error {
	f.mu.Lock()
	f.views++
	f.mu.Unlock()
	cfg, ok := f.lastConfig()
	if !ok {
		return errors.New("View before Configure")
	}
	return f.controls(cfg)
}

func openTestTerminalSettings(_ context.Context, pluginID, providerID string, update func(json.RawMessage) error, wake func()) (TerminalSettingsSession, error) {
	return &fakeTerminalSettingsSession{pluginID: pluginID, provider: providerID, onUpdate: update, wake: wake}, nil
}

func terminalTestWindow(opts Options, values Values) *window {
	opts.TerminalProviders = func(context.Context) ([]TerminalProviderInfo, error) {
		return []TerminalProviderInfo{testTerminalProvider()}, nil
	}
	opts.OpenTerminalSettings = openTestTerminalSettings
	w := newWindow(NewController(opts), values)
	w.sess.show(pageTerminal)
	return w
}

func (d *windowDriver) terminalSession() *fakeTerminalSettingsSession {
	d.t.Helper()
	d.until("terminal settings mounted and configured", func() bool {
		h := d.w.terminalSettings
		return h != nil && h.mounted && h.lastConfig != nil && (d.w.terminal.load == nil || d.w.terminal.loaded)
	})
	return d.w.terminalSettings.session.(*fakeTerminalSettingsSession)
}

func (f *fakeTerminalSettingsSession) Close() error {
	f.mu.Lock()
	f.closed++
	f.mu.Unlock()
	return nil
}

func (f *fakeTerminalSettingsSession) lastConfig() (terminalSettingsConfig, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.configs) == 0 {
		return terminalSettingsConfig{}, false
	}
	return f.configs[len(f.configs)-1], true
}

func (f *fakeTerminalSettingsSession) stats() (mounted, views, closed, configs int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mounted, f.views, f.closed, len(f.configs)
}

func (f *fakeTerminalSettingsSession) emit(patch string) error {
	return f.onUpdate(json.RawMessage(patch))
}

func testTerminalProvider() TerminalProviderInfo {
	return TerminalProviderInfo{
		PluginID:   "dev.lithe.test.console",
		ProviderID: "console",
		Title:      "Test Console",
		Version:    "1.0.0",
	}
}

func TestTerminalPageHiddenWhenNoProvidersEnabled(t *testing.T) {
	for _, withCoreNav := range []bool{false, true} {
		name := "local-nav"
		if withCoreNav {
			name = "core-nav"
		}
		t.Run(name, func(t *testing.T) {
			var enabled atomic.Bool
			opts := Options{
				Text:     func() *i18n.Messages { return i18n.For(i18n.English) },
				Language: func() i18n.Language { return i18n.English },
				TerminalProviders: func(context.Context) ([]TerminalProviderInfo, error) {
					if enabled.Load() {
						return []TerminalProviderInfo{testTerminalProvider()}, nil
					}
					return nil, nil
				},
			}
			opts.OpenTerminalSettings = openTestTerminalSettings
			if withCoreNav {
				opts.SettingsNavigation = core.NewClient().SettingsNavigation
			}
			w := newWindow(NewController(opts), Values{})
			w.sess.open[pageTools] = true
			d := openWindow(t, w)
			d.until("terminal providers loaded empty", func() bool {
				return w.dynamic.loaded && len(w.rows) > 0
			})
			hasTerminalRow := func() bool {
				for _, r := range w.rows {
					if r.page == pageTerminal {
						return true
					}
				}
				return false
			}
			if hasTerminalRow() {
				t.Fatalf("sidebar listed pageTerminal with no enabled providers: %+v", w.rows)
			}

			// Search must also hide Terminal when no provider is enabled.
			before := w.dynamic.revision
			d.click(w.text.Settings.Search)
			d.typeText("terminal")
			d.until("terminal search settled", func() bool {
				return w.rowsValid && w.rowsFor.rows.query == "terminal" && (!withCoreNav || w.dynamic.revision > before)
			})
			if hasTerminalRow() {
				t.Fatalf("search listed pageTerminal with no enabled providers: %+v", w.rows)
			}

			// Enabling a provider and notifying registry change brings Terminal back.
			enabled.Store(true)
			w.searchField.SetText("")
			w.pluginRegistryChanged.Store(true)
			d.until("terminal row appeared", func() bool {
				return w.dynamic.loaded && hasTerminalRow()
			})

			// Search finds Terminal once enabled.
			before = w.dynamic.revision
			w.searchField.SetText("terminal")
			d.until("terminal search found pageTerminal", func() bool {
				return w.rowsValid && w.rowsFor.rows.query == "terminal" && (!withCoreNav || w.dynamic.revision > before) && hasTerminalRow()
			})
			for _, r := range w.rows {
				if r.page == pageTerminal {
					d.click(w.rowLabel(r))
					break
				}
			}
			d.until("native page selected from search", func() bool { return d.text(testTerminalProvider().Title) })
			for _, change := range []string{"disable", "uninstall"} {
				enabled.Store(false)
				w.pluginRegistryChanged.Store(true)
				d.until(change+" removes search hit and active page", func() bool {
					return w.dynamic.loaded && !hasTerminalRow() && w.sess.page == initialPage && !d.text(testTerminalProvider().Title)
				})
				w.requestPage(pageTerminal)
				d.pump()
				if w.sess.page == pageTerminal || w.left.Page == "terminal" || w.terminalSettings != nil || hasTerminalRow() {
					t.Fatalf("%s left Terminal reachable: page=%v state=%+v rows=%v", change, w.sess.page, w.left, w.rows)
				}
				enabled.Store(true)
				w.pluginRegistryChanged.Store(true)
				d.until("re-enabled sidebar", func() bool { return w.dynamic.loaded && hasTerminalRow() })
				w.requestPage(pageTerminal)
				d.until("re-enabled session", func() bool { return d.text(testTerminalProvider().Title) })
			}
		})
	}
}

func TestTerminalPageSwitchesAwayAndClosesSessionWhenDisabled(t *testing.T) {
	var enabled atomic.Bool
	enabled.Store(true)
	var mu sync.Mutex
	var sessions []*fakeTerminalSettingsSession

	w := newWindow(NewController(Options{
		Text:     func() *i18n.Messages { return i18n.For(i18n.English) },
		Language: func() i18n.Language { return i18n.English },
		TerminalProviders: func(context.Context) ([]TerminalProviderInfo, error) {
			if enabled.Load() {
				return []TerminalProviderInfo{testTerminalProvider()}, nil
			}
			return nil, nil
		},
		OpenTerminalSettings: func(_ context.Context, pluginID, providerID string, onUpdate func(json.RawMessage) error, wake func()) (TerminalSettingsSession, error) {
			s := &fakeTerminalSettingsSession{pluginID: pluginID, provider: providerID, onUpdate: onUpdate, wake: wake}
			mu.Lock()
			sessions = append(sessions, s)
			mu.Unlock()
			return s, nil
		},
	}), Values{Window: WindowState{Page: "terminal"}})
	d := openWindow(t, w)
	d.until("terminal settings mounted", func() bool {
		return w.terminalSettings != nil && w.terminalSettings.mounted
	})
	if w.sess.page != pageTerminal {
		t.Fatalf("page = %d, want pageTerminal", w.sess.page)
	}
	mu.Lock()
	sess := sessions[0]
	mu.Unlock()
	if mounted, views, closed, configs := sess.stats(); mounted != 1 || views == 0 || closed != 0 || configs == 0 {
		t.Fatalf("session stats = mounted:%d views:%d closed:%d configs:%d", mounted, views, closed, configs)
	}

	// Disabling the terminal provider closes the session and moves off pageTerminal.
	enabled.Store(false)
	w.pluginRegistryChanged.Store(true)
	d.until("moved off terminal page", func() bool {
		return w.sess.page == initialPage && w.terminalSettings == nil
	})
	if err := sess.emit(`{"scrollback":2000}`); err == nil {
		t.Fatal("disabled session accepted a stale callback")
	}
	if _, _, closed, _ := sess.stats(); closed != 1 {
		t.Fatalf("closed = %d, want 1", closed)
	}
}

func TestRestoredTerminalPageSwitchesAwayWhenProvidersEmpty(t *testing.T) {
	w := newWindow(NewController(Options{
		Text:     func() *i18n.Messages { return i18n.For(i18n.English) },
		Language: func() i18n.Language { return i18n.English },
		TerminalProviders: func(context.Context) ([]TerminalProviderInfo, error) {
			return nil, nil
		},
		OpenTerminalSettings: func(context.Context, string, string, func(json.RawMessage) error, func()) (TerminalSettingsSession, error) {
			t.Error("OpenTerminalSettings must not be called when no providers are enabled")
			return nil, nil
		},
	}), Values{Window: WindowState{Page: "terminal"}})
	d := openWindow(t, w)
	d.until("restored terminal page redirected", func() bool {
		return w.dynamic.loaded && w.sess.page == initialPage
	})
}

func TestTerminalSettingsConfigureAndIncomingPatches(t *testing.T) {
	origMeta, origCtrlV := optionAsMetaOffered, ctrlVOffered
	optionAsMetaOffered, ctrlVOffered = true, false
	t.Cleanup(func() {
		optionAsMetaOffered, ctrlVOffered = origMeta, origCtrlV
	})

	var (
		shells      []string
		behaviors   []TerminalBehavior
		scrollbacks []int
		cursors     [][2]string
		mu          sync.Mutex
		opened      *fakeTerminalSettingsSession
	)
	w := newWindow(NewController(Options{
		Text:     func() *i18n.Messages { return i18n.For(i18n.English) },
		Language: func() i18n.Language { return i18n.English },
		TerminalProviders: func(context.Context) ([]TerminalProviderInfo, error) {
			return []TerminalProviderInfo{testTerminalProvider()}, nil
		},
		OpenTerminalSettings: func(_ context.Context, pluginID, providerID string, onUpdate func(json.RawMessage) error, wake func()) (TerminalSettingsSession, error) {
			s := &fakeTerminalSettingsSession{pluginID: pluginID, provider: providerID, onUpdate: onUpdate, wake: wake}
			mu.Lock()
			opened = s
			mu.Unlock()
			return s, nil
		},
		TerminalShells: func() ([]localshell.Choice, string) {
			return []localshell.Choice{
				{Name: "zsh", Path: "/bin/zsh", Default: true},
				{Name: "bash", Path: "/bin/bash"},
			}, "/bin/zsh"
		},
		SetTerminalShell:      func(v string) { shells = append(shells, v) },
		SetTerminalBehavior:   func(v TerminalBehavior) { behaviors = append(behaviors, v) },
		SetTerminalScrollback: func(v int) { scrollbacks = append(scrollbacks, v) },
		SetTerminalCursor:     func(shape, thickness string) { cursors = append(cursors, [2]string{shape, thickness}) },
	}), Values{
		TerminalShell:           "/opt/gone/fish",
		TerminalBehavior:        TerminalBehavior{DisableClickMove: true},
		TerminalCursorShape:     "beam",
		TerminalCursorThickness: CursorThicknessThin,
	})
	w.sess.page = pageTerminal
	d := openWindow(t, w)
	d.until("shells loaded and session configured", func() bool {
		if !w.terminal.loaded || w.terminalSettings == nil || !w.terminalSettings.mounted {
			return false
		}
		mu.Lock()
		s := opened
		mu.Unlock()
		if s == nil {
			return false
		}
		cfg, ok := s.lastConfig()
		return ok && cfg.ShellsLoaded
	})

	// Opening the page and loading shells must not mutate stored settings.
	if len(shells) != 0 || len(behaviors) != 0 || len(scrollbacks) != 0 || len(cursors) != 0 {
		t.Fatalf("opening page wrote settings: shells=%v behaviors=%v scrollbacks=%v cursors=%v", shells, behaviors, scrollbacks, cursors)
	}

	mu.Lock()
	sess := opened
	mu.Unlock()
	cfg, ok := sess.lastConfig()
	if !ok {
		t.Fatal("missing initial Configure call")
	}
	if cfg.Title != w.text.Settings.Terminal || cfg.Badge != testTerminalProvider().Title {
		t.Fatalf("header = (%q, %q), want (%q, %q)", cfg.Title, cfg.Badge, w.text.Settings.Terminal, testTerminalProvider().Title)
	}
	if !cfg.OptionAsMetaOffered || cfg.CtrlVOffered {
		t.Fatalf("platform flags = (meta:%v ctrlV:%v), want (true, false)", cfg.OptionAsMetaOffered, cfg.CtrlVOffered)
	}
	if cfg.Shell != "/opt/gone/fish" || cfg.ShellMissingLabel != w.text.Settings.TerminalShellMissing("/opt/gone/fish") {
		t.Fatalf("shell config = %q missing=%q", cfg.Shell, cfg.ShellMissingLabel)
	}
	if len(cfg.Shells) != 2 || cfg.Shells[0].Path != "/bin/zsh" || cfg.Shells[1].Path != "/bin/bash" {
		t.Fatalf("shells = %+v", cfg.Shells)
	}
	if cfg.Cursor.Shape != CursorShapeBlock || cfg.Cursor.Thickness != CursorThicknessThin {
		t.Fatalf("normalized cursor = %+v, want block/thin", cfg.Cursor)
	}
	if cfg.Colors.Text[3] == 0 || cfg.Colors.Accent[3] == 0 {
		t.Fatalf("palette colors not populated: %+v", cfg.Colors)
	}
	if cfg.Labels.DefaultShellTitle == "" || cfg.Labels.BehaviorTitle == "" || cfg.Labels.ScrollbackTitle == "" || cfg.Labels.CursorTitle == "" {
		t.Fatalf("localized labels missing: %+v", cfg.Labels)
	}

	// Malformed update JSON must be rejected.
	if err := sess.emit("not-json"); err == nil {
		t.Fatal("expected malformed patch to fail")
	}

	// Apply valid patches for shell, behavior, scrollback (clamped), and cursor.
	defaults := defaultWorkbenchPreferences(t)
	if err := sess.emit(`{"shell":"/bin/bash"}`); err != nil {
		t.Fatal(err)
	}
	if err := sess.emit(`{"behavior":{"disableShellIntegration":true,"optionAsMeta":true,"disableWordWrap":true}}`); err != nil {
		t.Fatal(err)
	}
	if err := sess.emit(`{"scrollback":-1}`); err != nil {
		t.Fatal(err)
	}
	if err := sess.emit(`{"cursor":{"shape":"bar","thickness":"thick"}}`); err != nil {
		t.Fatal(err)
	}
	d.pump()

	if !slices.Equal(shells, []string{"/bin/bash"}) {
		t.Fatalf("shells = %v, want [/bin/bash]", shells)
	}
	wantBehavior := TerminalBehavior{DisableShellIntegration: true, OptionAsMeta: true, DisableWordWrap: true}
	if !slices.Equal(behaviors, []TerminalBehavior{wantBehavior}) {
		t.Fatalf("behaviors = %+v, want [%+v]", behaviors, wantBehavior)
	}
	if !slices.Equal(scrollbacks, []int{defaults.TerminalScrollback.Min}) {
		t.Fatalf("scrollbacks = %v, want [%d]", scrollbacks, defaults.TerminalScrollback.Min)
	}
	if !slices.Equal(cursors, [][2]string{{CursorShapeBar, CursorThicknessThick}}) {
		t.Fatalf("cursors = %v, want [[bar thick]]", cursors)
	}

	// Updated config must have been re-pushed to the plugin with clamped scrollback.
	updatedCfg, _ := sess.lastConfig()
	if updatedCfg.Shell != "/bin/bash" || updatedCfg.Behavior != wantBehavior || updatedCfg.Scrollback.Value != defaults.TerminalScrollback.Min || updatedCfg.Cursor.Shape != CursorShapeBar || updatedCfg.Cursor.Thickness != CursorThicknessThick {
		t.Fatalf("updated config did not sync back: %+v", updatedCfg)
	}

	// Leaving pageTerminal tears down the session.
	w.selectSettingsPage(pageGeneral, "")
	d.pump()
	if err := sess.emit(`{"shell":""}`); err == nil {
		t.Fatal("left page accepted an update")
	}
	if _, _, closed, _ := sess.stats(); closed != 1 {
		t.Fatalf("leaving page did not close session: closed=%d", closed)
	}
}

func TestTerminalMultiProviderSelectorSwitchesSessions(t *testing.T) {
	providers := []TerminalProviderInfo{
		testTerminalProvider(),
		{PluginID: "dev.lithe.test.alt", ProviderID: "alt", Title: "AltTerm", Version: "2.0.0"},
	}
	var mu sync.Mutex
	var sessions []*fakeTerminalSettingsSession

	w := newWindow(NewController(Options{
		Text:     func() *i18n.Messages { return i18n.For(i18n.English) },
		Language: func() i18n.Language { return i18n.English },
		TerminalProviders: func(context.Context) ([]TerminalProviderInfo, error) {
			return providers, nil
		},
		OpenTerminalSettings: func(_ context.Context, pluginID, providerID string, onUpdate func(json.RawMessage) error, wake func()) (TerminalSettingsSession, error) {
			s := &fakeTerminalSettingsSession{pluginID: pluginID, provider: providerID, onUpdate: onUpdate, wake: wake}
			mu.Lock()
			sessions = append(sessions, s)
			mu.Unlock()
			return s, nil
		},
	}), Values{})
	w.sess.page = pageTerminal
	d := openWindow(t, w)
	d.until("first provider mounted", func() bool {
		return w.terminalSettings != nil && w.terminalSettings.mounted && w.terminalSettings.key.pluginID == "dev.lithe.test.console"
	})

	contributorLabel := i18n.Shared(w.marketLanguage(), "desktop.pluginSettings.contributor")
	d.click(contributorLabel)
	d.click("AltTerm")
	d.until("second provider mounted", func() bool {
		return w.terminalSettings != nil && w.terminalSettings.mounted && w.terminalSettings.key.pluginID == "dev.lithe.test.alt"
	})

	mu.Lock()
	first, second := sessions[0], sessions[1]
	mu.Unlock()
	if err := first.emit(`{"scrollback":2000}`); err == nil {
		t.Fatal("replaced provider accepted a stale callback")
	}
	if _, _, closed, _ := first.stats(); closed != 1 {
		t.Fatalf("first provider session closed=%d, want 1", closed)
	}
	if mounted, _, closed, _ := second.stats(); mounted != 1 || closed != 0 {
		t.Fatalf("second provider session mounted=%d closed=%d, want 1/0", mounted, closed)
	}
}

func terminalWindow(t *testing.T, stored string, changed *[]string) (*window, *windowDriver) {
	t.Helper()
	w := terminalTestWindow(Options{
		TerminalShells: func() ([]localshell.Choice, string) {
			return []localshell.Choice{{Name: "zsh", Path: "/bin/zsh", Default: true}, {Name: "bash", Path: "/bin/bash"}}, "/bin/zsh"
		},
		SetTerminalShell: func(value string) { *changed = append(*changed, value) },
	}, Values{TerminalShell: stored})
	w.sess.page = pageTerminal
	d := openWindow(t, w)
	d.terminalSession()
	return w, d
}

// TestTerminalShellChoiceWritesOnlyWhenChosen covers the Terminal page: opening it and the
// load of the installed shells write nothing, a click on a shell applies at once, and the
// automatic option clears the stored shell.
func TestTerminalShellChoiceWritesOnlyWhenChosen(t *testing.T) {
	var changed []string
	w, d := terminalWindow(t, "", &changed)
	settings := w.text.Settings
	if len(changed) != 0 {
		t.Fatalf("opening the page wrote %v", changed)
	}
	auto := settings.TerminalShellAuto("zsh")
	if hit := d.hit(settings.TerminalShell); hit.Value != auto {
		t.Fatalf("automatic is not chosen: %+v", hit)
	}
	d.click(settings.TerminalShell)
	d.click("bash")
	if !slices.Equal(changed, []string{"/bin/bash"}) {
		t.Fatalf("bash: %v", changed)
	}
	d.click(settings.TerminalShell)
	d.click(auto)
	if !slices.Equal(changed, []string{"/bin/bash", ""}) {
		t.Fatalf("automatic: %v", changed)
	}
}

// TestTerminalStoredShellThatIsGoneStaysChosen covers a stored shell that is no longer
// installed: it is named as not found and stays chosen instead of being swapped for one that
// exists, so only the user changes the stored value.
func TestTerminalStoredShellThatIsGoneStaysChosen(t *testing.T) {
	var changed []string
	w, d := terminalWindow(t, "/opt/gone/fish", &changed)
	missing := w.text.Settings.TerminalShellMissing("/opt/gone/fish")
	if hit := d.hit(w.text.Settings.TerminalShell); hit.Value != missing {
		t.Fatalf("the stored shell is not chosen: %+v", hit)
	}
	if len(changed) != 0 {
		t.Fatalf("showing the page replaced the stored shell: %v", changed)
	}
}
