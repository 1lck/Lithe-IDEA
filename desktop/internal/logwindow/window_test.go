package logwindow

import (
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// The log window's tips are the client's shared tip in each look, the same one the
// workbench draws, instead of Viva's inverted default.
func TestWindowTipsAreTheSharedTip(t *testing.T) {
	for _, p := range []palette{lightPalette(), darkPalette()} {
		if tip := windowTheme(p).Tooltip; tip != uistyle.Tooltip(p.dark) {
			t.Errorf("dark=%v: tips %+v, want the shared %+v", p.dark, tip, uistyle.Tooltip(p.dark))
		}
	}
}

func TestOpenWindowRepaintsWhenLanguageAndAppearanceChange(t *testing.T) {
	fixture := newExportFixture(t)
	var current atomic.Pointer[i18n.Messages]
	var dark atomic.Bool
	current.Store(i18n.For(i18n.English))
	controller := NewController(WindowOptions{Text: current.Load, Dark: dark.Load})
	w := newWindow(controller, fixture.model)
	controller.current = w
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	current.Store(i18n.For(i18n.Chinese))
	dark.Store(true)
	controller.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if w.text != i18n.For(i18n.Chinese) {
		t.Fatal("the open log window did not repaint with the new language")
	}
	if !w.pal.dark {
		t.Fatal("the open log window did not repaint with the new appearance")
	}
}

// TestWindowControlsFollowTheTitleBar covers the buttons Viva draws in the custom title bar on
// Windows and Linux: unstyled, they took Viva's ink for its default dark clear color and were
// white on the light title bar. They must take the ink of the title bar and the language of
// the window, and follow both when they change.
func TestWindowControlsFollowTheTitleBar(t *testing.T) {
	fixture := newExportFixture(t)
	var current atomic.Pointer[i18n.Messages]
	var dark atomic.Bool
	current.Store(i18n.For(i18n.English))
	controller := NewController(WindowOptions{Text: current.Load, Dark: dark.Load})
	w := newWindow(controller, fixture.model)
	controller.current = w
	config := w.config()
	if config.WindowControls == nil {
		t.Fatal("the log window leaves its window buttons to Viva's default ink")
	}
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	check := func(look string, ink gfx.Color, minimize string) {
		t.Helper()
		style := config.WindowControls()
		if style.Foreground != ink || style.Minimize != minimize {
			t.Fatalf("%s look: glyph color %v and minimize name %q, want %v and %q", look, style.Foreground, style.Minimize, ink, minimize)
		}
	}
	check("light", lightPalette().tx, "Minimize")
	current.Store(i18n.For(i18n.Chinese))
	dark.Store(true)
	controller.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	check("dark", darkPalette().tx, "最小化")
}

// A one-record selection is found from the previous answer outward, and a selection of
// several still answers with the last of them in table order.
func TestSelectedIndexSearchesFromThePreviousAnswer(t *testing.T) {
	m := &Model{ids: []string{"a", "b", "c", "d", "e"}, selected: 3}
	for _, tc := range []struct {
		selection []string
		want      int
	}{{nil, -1}, {[]string{"d"}, 3}, {[]string{"a"}, 0}, {[]string{"e"}, 4}, {[]string{"zz"}, -1}, {[]string{"b", "c"}, 2}} {
		m.selection = map[string]bool{}
		for _, id := range tc.selection {
			m.selection[id] = true
		}
		if got := m.selectedIndex(); got != tc.want {
			t.Errorf("selection %v = %d, want %d", tc.selection, got, tc.want)
		}
	}
}

// TestWindowSplittersUseLocalizedPanelResizeLabel verifies both the sidebar and details
// splitters expose the window's localized Panel.Resize label instead of Viva's English
// fallback ("Resize panes"), and update when the window language changes.
func TestWindowSplittersUseLocalizedPanelResizeLabel(t *testing.T) {
	fixture := newExportFixture(t)
	var current atomic.Pointer[i18n.Messages]
	current.Store(i18n.For(i18n.English))
	controller := NewController(WindowOptions{Text: current.Load})
	w := newWindow(controller, fixture.model)
	controller.current = w
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	settleWindow(t, driver)

	checkLabels := func(lang string, want string) {
		t.Helper()
		for _, spec := range []struct {
			name string
			id   gfx.ID
		}{
			{name: "sideSplit", id: w.sideSplit.ID},
			{name: "split", id: w.split.ID},
		} {
			if spec.id.IsZero() {
				t.Fatalf("%s (%s): splitter ID is zero", lang, spec.name)
			}
			var found *gfx.Hit
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == spec.id {
					h := hit
					found = &h
					break
				}
			}
			if found == nil {
				t.Fatalf("%s (%s): splitter hit %v not found", lang, spec.name, spec.id)
			}
			if found.Role != gfx.RoleSlider {
				t.Fatalf("%s (%s): hit Role = %v, want RoleSlider", lang, spec.name, found.Role)
			}
			if found.Label != want {
				t.Fatalf("%s (%s): hit Label = %q, want %q", lang, spec.name, found.Label, want)
			}
		}
	}

	checkLabels("en", i18n.For(i18n.English).Panel.Resize)
	current.Store(i18n.For(i18n.Chinese))
	controller.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	checkLabels("zh-Hans", i18n.For(i18n.Chinese).Panel.Resize)
}
