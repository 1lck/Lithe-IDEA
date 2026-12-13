package terminalui

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// Opening Find with a selection of one line searches for it, and the query is selected so
// that a paste replaces it.
func TestTerminalFindOpensWithTheSelectionSelected(t *testing.T) {
	var find FindBar
	find.Show("needle")
	if find.editor == nil || !find.focus {
		t.Fatalf("show left open=%v focus=%v", find.editor != nil, find.focus)
	}
	if got := find.field.Text(); got != "needle" {
		t.Fatalf("query = %q, want the selected text", got)
	}
	if got, want := find.editor.Selection(), (text.Range{Start: 0, End: 6}); got != want {
		t.Fatalf("query selection = %+v, want %+v", got, want)
	}
}

// Opening again while the bar is open keeps what was typed, whatever is selected in the
// terminal now, and selects it.
func TestReopeningTerminalFindSelectsItsQuery(t *testing.T) {
	var find FindBar
	find.Show("")
	find.editor.Insert("typed")
	if got := find.editor.Selection(); got.Start != got.End {
		t.Fatalf("typing left %+v selected", got)
	}
	find.Show("other")
	if got := find.field.Text(); got != "typed" {
		t.Fatalf("reopening replaced the query with %q", got)
	}
	if got, want := find.editor.Selection(), (text.Range{Start: 0, End: 5}); got != want {
		t.Fatalf("reopened selection = %+v, want %+v", got, want)
	}
}

func TestTerminalFindStepsAndNotifiesHostOnClose(t *testing.T) {
	view := termview.New(termview.Config{Prefill: "needle one\nneedle two"})
	t.Cleanup(func() { view.Close() })
	var bar FindBar
	bar.Show("needle")
	words := &i18n.For(i18n.English).Terminal
	closed := false
	page := ui.NewPage(ui.PageConfig{View: func() {
		if !closed {
			bar.Draw(1, view, words, FindStyle{FontSize: 12}, func() { closed = true })
		}
	}})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 640, Height: 160}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if bar.count != 2 || bar.current != 1 {
		t.Fatalf("opened on match %d of %d, want index 1 of 2", bar.current, bar.count)
	}
	for _, step := range []struct {
		label string
		index int
	}{
		{words.FindPrevious, 0}, {words.FindNext, 1}, {words.FindClose, 0},
	} {
		hits := driver.Snapshot().Hits
		idx := slices.IndexFunc(hits, func(hit gfx.Hit) bool { return hit.Label == step.label && !hit.IsLabel && !hit.ID.IsZero() })
		if idx < 0 {
			t.Fatalf("missing button %q", step.label)
		}
		hit := hits[idx]
		if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if step.label != words.FindClose && bar.current != step.index {
			t.Fatalf("%s selected index %d, want %d", step.label, bar.current, step.index)
		}
	}
	if !closed {
		t.Fatal("closing Find did not notify the host")
	}
}
