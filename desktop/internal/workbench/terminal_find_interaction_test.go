package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// Closing the bar changes the terminal layout. Input must reach the grid in its new layout.
func TestTerminalFindCloseRestoresGridFocus(t *testing.T) {
	a := App{text: i18n.For(i18n.English)}
	term := terminal{id: 1, view: termview.New(termview.Config{}), input: ui.Handlers{Role: gfx.RoleTerminal}}
	t.Cleanup(func() { term.view.Close() })
	a.focusTerminal(term.id)
	find := primaryModifier()
	projectFind := find | gfx.ModifierShift
	projectSearches := 0
	page := ui.NewPage(ui.PageConfig{View: func() {
		if ui.Shortcut(find, "f") {
			t.Fatal("window shortcut stole Find from the focused terminal")
		}
		if ui.Shortcut(projectFind, "f") {
			projectSearches++
		}
		a.terminalView(&term)
	}})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 600, Height: 200}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if handled, err := driver.ShortcutChord(projectFind, 'f'); err != nil || !handled {
		t.Fatalf("project search shortcut: handled=%v, err=%v", handled, err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if projectSearches != 1 || term.find.open {
		t.Fatalf("project search ran %d times, terminal Find open=%v", projectSearches, term.find.open)
	}
	if handled, err := driver.ShortcutChord(find, 'f'); err != nil || !handled {
		t.Fatalf("terminal Find shortcut: handled=%v, err=%v", handled, err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label != a.text.Terminal.FindClose || hit.IsLabel {
			continue
		}
		if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if term.find.open || driver.Snapshot().Focused != term.hit {
			t.Fatal("closing Find left keyboard focus outside the terminal grid")
		}
		return
	}
	t.Fatal("missing close button")
}
