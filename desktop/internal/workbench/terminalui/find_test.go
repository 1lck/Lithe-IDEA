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

// drawFindBar opens a headless page holding only the bar over view, so a Draw of the bar
// paints without the terminal's grid. closeFind runs when the bar asks the host to close it.
func drawFindBar(t *testing.T, bar *FindBar, view *termview.View, closeFind func()) *app.Driver {
	t.Helper()
	words := &i18n.For(i18n.English).Terminal
	page := ui.NewPage(ui.PageConfig{View: func() {
		bar.Draw(1, view, words, FindStyle{FontSize: 12}, closeFind)
	}})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 640, Height: 160}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	return driver
}

// repaint paints the bar again, as the frame after Show or Hide does, so its Draw
// searches the query the field now holds.
func repaint(t *testing.T, driver *app.Driver) {
	t.Helper()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
}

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

// Closing the bar and opening it again with the same text searches again: closing cleared
// the view's matches, so a bar that kept the query would draw the old count over a grid
// with no highlight, and stepping would find nothing.
func TestReopeningTerminalFindSearchesTheQueryAgain(t *testing.T) {
	view := termview.New(termview.Config{Prefill: "needle one\nneedle two"})
	t.Cleanup(func() { view.Close() })
	var bar FindBar
	driver := drawFindBar(t, &bar, view, func() {})
	bar.Show("needle")
	repaint(t, driver)
	if bar.count != 2 || bar.current != 1 || !view.HasSelection() {
		t.Fatalf("first open searched %d/%d with selection=%v, want 2/1, true", bar.count, bar.current, view.HasSelection())
	}

	view.FindClear()
	bar.Hide()
	bar.Show("needle")
	repaint(t, driver)
	if bar.count != 2 || bar.current != 1 || !view.HasSelection() {
		t.Fatalf("reopen searched %d/%d with selection=%v, want 2/1, true", bar.count, bar.current, view.HasSelection())
	}
	if count, _ := view.FindStep(1); count != 2 {
		t.Fatalf("stepping after reopen found %d matches, want 2", count)
	}

	// The text the bar remembered is gone while it is closed: reopening on a screen that
	// no longer holds it shows no count rather than the one from before.
	view.FindClear()
	bar.Hide()
	view.Clear()
	bar.Show("needle")
	repaint(t, driver)
	if bar.count != 0 || bar.valid != true || view.HasSelection() {
		t.Fatalf("reopen on a cleared screen searched %d (valid=%v) with selection=%v, want 0, true, false",
			bar.count, bar.valid, view.HasSelection())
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

// The option boxes live beside the field, not in place of it: toggling one searches
// again with that option while the keyboard stays in the field, so the next typed
// letter edits the query and Escape still closes the bar.
func TestTerminalFindOptionsKeepTheKeyboardInTheField(t *testing.T) {
	view := termview.New(termview.Config{Prefill: "Needle one\nneedle two\nneedle"})
	t.Cleanup(func() { view.Close() })
	var bar FindBar
	bar.Show("needle")
	closed := false
	driver := drawFindBar(t, &bar, view, func() { closed = true })
	repaint(t, driver)
	if bar.count != 3 {
		t.Fatalf("opened on %d matches, want 3", bar.count)
	}
	var boxes []gfx.Hit
	for _, hit := range driver.Snapshot().Hits {
		if hit.Role == gfx.RoleCheckbox {
			boxes = append(boxes, hit)
		}
	}
	if len(boxes) != 3 {
		t.Fatalf("option row shows %d check boxes, want 3", len(boxes))
	}
	slices.SortFunc(boxes, func(a, b gfx.Hit) int {
		switch {
		case a.Bounds.X < b.Bounds.X:
			return -1
		case a.Bounds.X > b.Bounds.X:
			return 1
		}
		return 0
	})
	caseBox := boxes[0]
	if err := driver.Click(caseBox.Bounds.X+caseBox.Bounds.Width/2, caseBox.Bounds.Y+caseBox.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	repaint(t, driver)
	if !bar.matchCase || bar.count != 2 {
		t.Fatalf("Match case toggle left matchCase=%v count=%d, want true, 2", bar.matchCase, bar.count)
	}
	if err := driver.Type("n"); err != nil {
		t.Fatalf("typing after toggling an option: %v", err)
	}
	repaint(t, driver)
	if got := bar.field.Text(); got != "n" {
		t.Fatalf("field text after typing = %q, want %q", got, "n")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatalf("Escape: %v", err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !closed {
		t.Fatal("Escape after toggling an option did not close Find")
	}
}
