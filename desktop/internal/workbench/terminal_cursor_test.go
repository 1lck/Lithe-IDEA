package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
)

// The stored cursor names the cursor the terminals draw; a value the Terminal page does not
// offer is the default block of normal thickness.
func TestTerminalCursorFollowsTheStoredChoice(t *testing.T) {
	tests := []struct {
		shape, thickness string
		want             termview.Cursor
	}{
		{"", "", termview.Cursor{}},
		{"bar", "thick", termview.Cursor{Shape: termview.CursorBar, Thickness: termview.CursorThick}},
		{"underline", "thin", termview.Cursor{Shape: termview.CursorUnderline, Thickness: termview.CursorThin}},
		{"beam", "heavy", termview.Cursor{}},
	}
	for _, test := range tests {
		a := &App{settings: settings{TerminalCursorShape: test.shape, TerminalCursorThickness: test.thickness}}
		if got := a.terminalCursor(); got != test.want {
			t.Errorf("%q %q: cursor %+v, want %+v", test.shape, test.thickness, got, test.want)
		}
	}
}

// A cursor chosen on the Terminal page is stored, shown back to the page, and delivered at once to
// a terminal already open.
func TestChosenTerminalCursorReachesOpenTerminals(t *testing.T) {
	h, terminal, _ := pasteTerminal(t, nil)
	h.settle()
	if !h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
		h.click(center(h.button(itemTerminal)))
	}
	h.settle()
	if terminal.hit.IsZero() {
		t.Fatal("the terminal is not shown")
	}
	// choose hands the choice over as the settings window's SetTerminalCursor does.
	choose := func(shape, thickness string) {
		h.app.post(func(a *App) { a.setTerminalCursor(shape, thickness) })
		h.settle()
	}
	if got := terminal.view.Cursor(); got != (termview.Cursor{}) {
		t.Fatalf("unexpected cursor preference: %+v", got)
	}

	choose(settingswindow.CursorShapeBar, settingswindow.CursorThicknessThick)
	if got := terminal.view.Cursor(); got != (termview.Cursor{Shape: termview.CursorBar, Thickness: termview.CursorThick}) {
		t.Fatalf("unexpected cursor preference: %+v", got)
	}
	choose(settingswindow.CursorShapeBar, settingswindow.CursorThicknessThin)
	if got := terminal.view.Cursor(); got != (termview.Cursor{Shape: termview.CursorBar, Thickness: termview.CursorThin}) {
		t.Fatalf("unexpected cursor preference: %+v", got)
	}

	h.settle()
	var stored settings
	if _, err := h.app.store.Load(settingsFile, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.TerminalCursorShape != "bar" || stored.TerminalCursorThickness != "thin" {
		t.Fatalf("stored %q %q, want bar thin", stored.TerminalCursorShape, stored.TerminalCursorThickness)
	}
	h.app.setTerminalCursor("beam", "")
	if h.app.settings.TerminalCursorShape != settingswindow.CursorShapeBlock || h.app.settings.TerminalCursorThickness != settingswindow.CursorThicknessNormal {
		t.Fatalf("an unknown shape was stored as %q %q", h.app.settings.TerminalCursorShape, h.app.settings.TerminalCursorThickness)
	}
}
