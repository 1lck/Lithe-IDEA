package settingswindow

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// terminalResetWindow isolates the settings owner and shell facts; no real preferences or
// shell process are read or changed by these window interactions.
func terminalResetWindow(values Values, language i18n.Language, dark bool, scrollbacks *[]int, cursors *[][2]string) *window {
	w := terminalTestWindow(Options{
		Text:     func() *i18n.Messages { return i18n.For(language) },
		Language: func() i18n.Language { return language }, SystemLanguage: language,
		SystemDark:            func() bool { return dark },
		TerminalShells:        func() ([]localshell.Choice, string) { return nil, "" },
		SetTerminalScrollback: func(lines int) { *scrollbacks = append(*scrollbacks, lines) },
		SetTerminalCursor:     func(shape, thickness string) { *cursors = append(*cursors, [2]string{shape, thickness}) },
	}, values)
	w.sess.page = pageTerminal
	return w
}

func assertTerminalDefaults(t *testing.T, w *window, d *windowDriver, scrollbacks []int, cursors [][2]string) {
	t.Helper()
	defaults := defaultWorkbenchPreferences(t)
	if !slices.Equal(scrollbacks, []int{defaults.TerminalScrollback.Default}) || !slices.Equal(cursors, [][2]string{{defaults.TerminalCursorShape.Default, defaults.TerminalCursorThickness.Default}}) {
		t.Fatalf("reset owner callbacks: scrollback=%v cursor=%v", scrollbacks, cursors)
	}
	if w.sess.values.TerminalScrollback != defaults.TerminalScrollback.Default || w.sess.values.TerminalCursorShape != defaults.TerminalCursorShape.Default || w.sess.values.TerminalCursorThickness != defaults.TerminalCursorThickness.Default {
		t.Fatalf("reset left stored values: scrollback=%d cursor=%q/%q", w.sess.values.TerminalScrollback, w.sess.values.TerminalCursorShape, w.sess.values.TerminalCursorThickness)
	}
	fake := d.terminalSession()
	cfg, ok := fake.lastConfig()
	if !ok || cfg.Shell != "" || cfg.Behavior != (TerminalBehavior{}) || cfg.Scrollback.Value != defaults.TerminalScrollback.Default || cfg.Cursor.Shape != defaults.TerminalCursorShape.Default || cfg.Cursor.Thickness != defaults.TerminalCursorThickness.Default {
		t.Fatalf("configured defaults = %+v", cfg)
	}
	labels := cfg.Labels
	for label, want := range map[string]string{
		labels.ScrollbackTitle:   strconv.Itoa(defaults.TerminalScrollback.Default),
		labels.CursorShape:       labels.CursorShapeBlock,
		labels.CursorThickness:   labels.CursorNormal,
		labels.DefaultShellLabel: cfg.ShellAutoLabel,
	} {
		if got := d.hit(label).Value; got != want {
			t.Fatalf("%s: got %q, want %q", label, got, want)
		}
	}
	if !d.hit(labels.ShellIntegration).Checked || !d.hit(labels.ClickMove).Checked || !d.hit(labels.WordWrap).Checked {
		t.Fatal("reset did not restore the visible behavior switches")
	}
}

// The actual footer action must notify the settings owner even when an unknown stored
// cursor or implicit history default already renders as the default on screen.
func TestTerminalRestoreDefaultsReachesOwnerAndPage(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		values Values
	}{
		{"non-default", Values{TerminalShell: "/bin/bash", TerminalBehavior: TerminalBehavior{OptionAsMeta: true}, TerminalScrollback: 50000, TerminalCursorShape: CursorShapeBar, TerminalCursorThickness: CursorThicknessThick}},
		{"unknown-stored", Values{TerminalScrollback: 0, TerminalCursorShape: "future-shape", TerminalCursorThickness: "future-thickness"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			var scrollbacks []int
			var cursors [][2]string
			w := terminalResetWindow(scenario.values, i18n.English, false, &scrollbacks, &cursors)
			var shells []string
			var behaviors []TerminalBehavior
			w.ctrl.opts.SetTerminalShell = func(v string) { shells = append(shells, v) }
			w.ctrl.opts.SetTerminalBehavior = func(v TerminalBehavior) { behaviors = append(behaviors, v) }
			d := openWindow(t, w, func(c *app.Config) { c.Height = 1000 })
			d.terminalSession()
			if len(shells) != 0 || len(behaviors) != 0 || len(scrollbacks) != 0 || len(cursors) != 0 {
				t.Fatal("opening the page changed settings")
			}
			d.click(w.text.Settings.RestoreDefaults)
			d.pump()
			assertTerminalDefaults(t, w, d, scrollbacks, cursors)
			if w.sess.values.TerminalShell != "" || w.sess.values.TerminalBehavior != (TerminalBehavior{}) {
				t.Fatalf("reset left shell=%q behavior=%+v", w.sess.values.TerminalShell, w.sess.values.TerminalBehavior)
			}
			// Repainting and closing must not replay the reset or restore the old values.
			d.pump()
			d.click(w.text.Settings.Cancel)
			if !slices.Equal(shells, []string{""}) || !slices.Equal(behaviors, []TerminalBehavior{{}}) {
				t.Fatalf("shell/behavior reset callbacks: %v %+v", shells, behaviors)
			}
			if len(scrollbacks) != 1 || len(cursors) != 1 {
				t.Fatalf("close/repaint wrote again: %v %v", scrollbacks, cursors)
			}
			w.setTerminalScrollback(45000, false)
			if len(scrollbacks) != 1 {
				t.Fatal("closed window applied a late history edit")
			}
		})
	}
}

func TestTerminalUnchangedChoicesDoNotWrite(t *testing.T) {
	defaults := defaultWorkbenchPreferences(t)
	var scrollbacks []int
	var cursors [][2]string
	w := terminalResetWindow(Values{TerminalScrollback: defaults.TerminalScrollback.Default}, i18n.English, false, &scrollbacks, &cursors)
	d := openWindow(t, w, func(c *app.Config) { c.Height = 1000 })
	fake := d.terminalSession()
	cfg, _ := fake.lastConfig()
	d.click(cfg.Labels.CursorShape)
	d.click(cfg.Labels.CursorShapeBlock)
	d.click(cfg.Labels.CursorThickness)
	d.click(cfg.Labels.CursorNormal)
	d.click(cfg.Labels.ScrollbackTitle)
	d.key(gfx.KeyEnter)
	// A provider can also explicitly submit the current value.
	if err := fake.emit(`{"cursor":{"shape":"","thickness":""}}`); err != nil {
		t.Fatal(err)
	}
	if err := fake.emit(fmt.Sprintf(`{"scrollback":%d}`, defaults.TerminalScrollback.Default)); err != nil {
		t.Fatal(err)
	}
	d.pump()
	if len(scrollbacks) != 0 || len(cursors) != 0 {
		t.Fatalf("unchanged choices wrote: %v %v", scrollbacks, cursors)
	}
}

func TestTerminalScrollbackPatchUsesCoreBoundsAndDefault(t *testing.T) {
	limit := defaultWorkbenchPreferences(t).TerminalScrollback
	var scrollbacks []int
	var cursors [][2]string
	w := terminalResetWindow(Values{}, i18n.English, false, &scrollbacks, &cursors)
	d := openWindow(t, w, func(c *app.Config) { c.Height = 1000 })
	fake := d.terminalSession()
	for i, tc := range []struct {
		patch string
		want  int
	}{
		{`{"scrollback":-1}`, limit.Min},
		{`{"scrollback":999999}`, limit.Max},
		{`{"scrollback":0}`, limit.Default},
	} {
		if err := fake.emit(tc.patch); err != nil {
			t.Fatal(err)
		}
		d.pump()
		if len(scrollbacks) != i+1 || scrollbacks[i] != tc.want {
			t.Fatalf("patch %s: writes=%v, want %d", tc.patch, scrollbacks, tc.want)
		}
		cfg, _ := fake.lastConfig()
		if cfg.Scrollback.Value != tc.want {
			t.Fatalf("patch %s: synced scrollback=%d, want %d", tc.patch, cfg.Scrollback.Value, tc.want)
		}
	}
}

func TestTerminalHistoryCommitsOnFocusLoss(t *testing.T) {
	var scrollbacks []int
	var cursors [][2]string
	w := terminalResetWindow(Values{TerminalScrollback: 50000}, i18n.English, false, &scrollbacks, &cursors)
	d := openWindow(t, w)
	fake := d.terminalSession()
	cfg, _ := fake.lastConfig()
	d.click(cfg.Labels.ScrollbackTitle)
	fake.field.SetText("")
	d.typeText("45000")
	if len(scrollbacks) != 0 {
		t.Fatalf("draft applied before focus loss: %v", scrollbacks)
	}
	d.click(w.text.Settings.Search)
	d.until("history commit on focus loss", func() bool { return slices.Equal(scrollbacks, []int{45000}) })
	if value := d.hit(cfg.Labels.ScrollbackTitle).Value; value != "45000" {
		t.Fatalf("readback = %q", value)
	}
}

// Losing focus can commit a draft before the reset click is handled. Once reset wins,
// subsequent paints or focus changes must not resurrect that old draft.
func TestTerminalRestoreDoesNotReviveScrollbackDraft(t *testing.T) {
	defaults := defaultWorkbenchPreferences(t)
	var scrollbacks []int
	var cursors [][2]string
	w := terminalResetWindow(Values{TerminalScrollback: 50000}, i18n.English, false, &scrollbacks, &cursors)
	d := openWindow(t, w, func(c *app.Config) { c.Height = 1000 })
	fake := d.terminalSession()
	label := i18n.Shared(w.marketLanguage(), "desktop.settings.terminal.scrollback")
	d.click(label)
	// Inject an in-progress field draft; input-method delivery is outside this reset test.
	fake.editing = true
	fake.field.SetText("45000")
	d.pump()
	if !fake.editing {
		t.Fatal("history field did not enter its draft state")
	}
	d.click(w.text.Settings.RestoreDefaults)
	if err := fake.emit(`{"scrollback":45000}`); err == nil {
		t.Fatal("reset accepted the previous draft")
	}
	fake = d.terminalSession()
	if len(scrollbacks) == 0 || scrollbacks[len(scrollbacks)-1] != defaults.TerminalScrollback.Default || w.sess.values.TerminalScrollback != defaults.TerminalScrollback.Default || fake.editing {
		t.Fatalf("reset did not replace the draft: calls=%v stored=%d editing=%v", scrollbacks, w.sess.values.TerminalScrollback, fake.editing)
	}
	count := len(scrollbacks)
	d.click(label)
	d.click(w.text.Settings.RestoreDefaults)
	// A second explicit reset is allowed to notify once again, but not to publish old input.
	for _, lines := range scrollbacks[count:] {
		if lines != defaults.TerminalScrollback.Default {
			t.Fatalf("old draft returned after reset: %v", scrollbacks)
		}
	}
	d.terminalSession()
	if got := d.hit(label).Value; got != strconv.Itoa(defaults.TerminalScrollback.Default) {
		t.Fatalf("field after reset = %q", got)
	}
}

// The field accepts arbitrary numbers, not just the step button choices. Each
// edit must show exactly what the runtime owner receives.
func TestTerminalScrollbackFieldUsesCoreBoundsAndDefault(t *testing.T) {
	limit := defaultWorkbenchPreferences(t).TerminalScrollback
	var scrollbacks []int
	var cursors [][2]string
	w := terminalResetWindow(Values{}, i18n.English, false, &scrollbacks, &cursors)
	d := openWindow(t, w, func(c *app.Config) { c.Height = 1000 })
	fake := d.terminalSession()
	label := i18n.Shared(w.marketLanguage(), "desktop.settings.terminal.scrollback")
	for i, tc := range []struct{ input, want int }{{-1, limit.Min}, {limit.Max + 1, limit.Max}, {0, limit.Default}} {
		d.click(label)
		// Inject only the draft; Enter must commit it through the actual field handler.
		fake.editing = true
		fake.field.SetText(strconv.Itoa(tc.input))
		d.key(gfx.KeyEnter)
		d.until("resolved scrollback "+strconv.Itoa(tc.want), func() bool {
			return d.hit(label).Value == strconv.Itoa(tc.want)
		})
		if len(scrollbacks) != i+1 || scrollbacks[i] != tc.want {
			t.Fatalf("input %d: writes=%v, want %d", tc.input, scrollbacks, tc.want)
		}
	}
	// Stepping down from one step size (500) must clamp to limit.Min instead of sending
	// 0 and jumping back to limit.Default.
	if err := fake.emit(fmt.Sprintf(`{"scrollback":%d}`, scrollbackStep)); err != nil {
		t.Fatal(err)
	}
	d.until("step value", func() bool { return d.hit(label).Value == strconv.Itoa(scrollbackStep) })
	before := len(scrollbacks)
	d.click(i18n.Shared(w.marketLanguage(), "desktop.settings.terminal.scrollbackLess"))
	d.until("stepped to min scrollback", func() bool {
		return d.hit(label).Value == strconv.Itoa(limit.Min)
	})
	if len(scrollbacks) != before+1 || scrollbacks[before] != limit.Min {
		t.Fatalf("scrollbackLess from %d wrote %v, want %d", scrollbackStep, scrollbacks[before:], limit.Min)
	}
}
