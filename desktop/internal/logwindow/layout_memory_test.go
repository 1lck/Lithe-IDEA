package logwindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

// A log window opens where the last one closed: the same place on screen, the same size, the
// channel list as wide and the details as tall as the user left them.
func TestLogWindowReopensWithTheLayoutTheLastOneClosedWith(t *testing.T) {
	dir := t.TempDir()
	open := func() *window {
		t.Helper()
		model := NewModel(Options{Source: &exportSource{dir: dir}, Store: store.At(dir)})
		w := newWindow(NewController(WindowOptions{}), model)
		w.restoreLayout()
		return w
	}

	first := open()
	config := first.config()
	if config.Width != 1100 || config.Height != 720 || config.Origin != nil {
		t.Fatalf("a first window opens %dx%d at %v, want the default 1100x720 placed by the system", config.Width, config.Height, config.Origin)
	}
	// The user moves and resizes the window, then drags both dividers.
	config.OnFrameChange(gfx.Rect{X: 240, Y: 96, Width: 1400, Height: 860})
	config.OnMaximize(true)
	first.sideSplit.Pos = 330
	first.split.Ratio = 0.5
	first.closed()

	second := open()
	defer second.model.close()
	config = second.config()
	if config.Width != 1400 || config.Height != 860 {
		t.Fatalf("the next window opens %dx%d, want the 1400x860 the last one closed with", config.Width, config.Height)
	}
	if config.Origin == nil || *config.Origin != (gfx.Point{X: 240, Y: 96}) {
		t.Fatalf("the next window opens at %v, want (240, 96)", config.Origin)
	}
	if !config.Maximized {
		t.Fatal("the next window does not open maximized like the last one")
	}
	if second.sideSplit.Pos != 330 {
		t.Fatalf("the channel list opens %v wide, want the 330 the user left", second.sideSplit.Pos)
	}
	if second.split.Ratio != 0.5 {
		t.Fatalf("the table takes %v of the body, want the 0.5 the user left", second.split.Ratio)
	}
}

// Dividers read from a damaged file are dropped for the defaults instead of laying the
// window out with them.
func TestLogWindowLayoutFromADamagedFileFallsBackToTheDefaults(t *testing.T) {
	p := defaultPreferences()
	p.SidebarWidth = 12
	p.DetailsRatio = 1.5
	p.sanitize()
	if p.SidebarWidth != 0 || p.DetailsRatio != 0 {
		t.Fatalf("sidebar %v ratio %v, want both back to the default", p.SidebarWidth, p.DetailsRatio)
	}
}
