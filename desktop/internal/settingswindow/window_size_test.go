package settingswindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
	"github.com/vivaui/viva/gfx"
)

// TestWindowOpensAtTheSizeTheUserLastGaveIt covers where a new window takes its size: the one
// kept from the last window, the default 1270×700 when none is kept or the kept one is
// unusable, and never under the smallest.
func TestWindowOpensAtTheSizeTheUserLastGaveIt(t *testing.T) {
	for _, test := range []struct {
		name          string
		width, height int
		want          windowSize
	}{
		{"none kept", 0, 0, windowSize{1270, 700}},
		{"kept", 1100, 760, windowSize{1100, 760}},
		{"one side missing", 1100, 0, windowSize{windowWidth, windowHeight}},
		{"negative", -1, 760, windowSize{windowWidth, windowHeight}},
		{"under the smallest", 640, 480, windowSize{windowMinWidth, windowMinHeight}},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := newWindow(NewController(Options{}), Values{Window: WindowState{Width: test.width, Height: test.height}})
			d := openWindow(t, w)
			shot := d.driver.Snapshot()
			if shot.Width != test.want.width || shot.Height != test.want.height {
				t.Fatalf("window opened at %dx%d, want %dx%d", shot.Width, shot.Height, test.want.width, test.want.height)
			}
		})
	}
}

// TestWindowOpensWhereAndOnThePageTheLastOneWasLeft covers the rest of what a new window takes
// from the last one: its place on screen, its maximized state and its page, including a plugin
// page under a group; a page this build does not know opens the first page.
func TestWindowOpensWhereAndOnThePageTheLastOneWasLeft(t *testing.T) {
	kept := WindowState{Width: 1100, Height: 760, Origin: &windowplace.Origin{X: 300, Y: 140}, Maximized: true, Page: "git"}
	w := newWindow(NewController(Options{}), Values{Window: kept})
	config := w.config()
	if config.Origin == nil || *config.Origin != (gfx.Point{X: 300, Y: 140}) || !config.Maximized {
		t.Fatalf("window opens at %v maximized %v, want (300, 140) maximized", config.Origin, config.Maximized)
	}
	if w.sess.page != pageGit || !w.sess.open[pageVersionControl] {
		t.Fatalf("window opens on page %v, want Git with Version Control expanded", w.sess.page)
	}

	plugin := newWindow(NewController(Options{}), Values{Window: WindowState{Page: "languages", PluginPage: "language:go"}})
	if plugin.sess.page != pageLanguages || plugin.dynamicPage != "language:go" {
		t.Fatalf("window opens on page %v plugin page %q, want the Go page under Languages", plugin.sess.page, plugin.dynamicPage)
	}
	// The catalog loads without the page, as when its plugin is gone: the group's own page
	// stands in.
	plugin.dynamic.loaded = true
	plugin.checkRestoredPluginPage()
	if plugin.dynamicPage != "" || plugin.sess.page != pageLanguages {
		t.Fatalf("a missing plugin page left page %v plugin page %q, want Languages", plugin.sess.page, plugin.dynamicPage)
	}

	unknown := newWindow(NewController(Options{}), Values{Window: WindowState{Page: "noSuchPage"}})
	if unknown.sess.page != initialPage {
		t.Fatalf("an unknown page opens %v, want the first page", unknown.sess.page)
	}
}

// TestClosingKeepsTheStateTheUserLeftTheWindowIn covers the report a closing window makes: the
// last size and place of a live resize or move and the page it shows, once, and nothing when
// the window ends as it opened.
func TestClosingKeepsTheStateTheUserLeftTheWindowIn(t *testing.T) {
	type report struct {
		state WindowState
		count int
	}
	kept := WindowState{Width: 1100, Height: 760, Origin: &windowplace.Origin{}, Page: "general"}
	open := func(t *testing.T, current Values) (*windowDriver, *report) {
		t.Helper()
		got := &report{}
		c := NewController(Options{WindowLeft: func(state WindowState) {
			got.state = state
			got.count++
		}})
		return openWindow(t, newWindow(c, current)), got
	}

	t.Run("resized and moved", func(t *testing.T) {
		d, got := open(t, Values{Window: kept})
		for _, size := range [][2]int{{1000, 690}, {1100, 760}, {1180, 820}} {
			if err := d.driver.Resize(size[0], size[1]); err != nil {
				t.Fatal(err)
			}
		}
		if err := d.driver.MoveWindow(40, 60); err != nil {
			t.Fatal(err)
		}
		if got.count != 0 {
			t.Fatalf("the window reported its state %d times while it was being changed", got.count)
		}
		d.driver.Close()
		want := WindowState{Width: 1180, Height: 820, Origin: &windowplace.Origin{X: 40, Y: 60}, Page: "general"}
		if got.count != 1 || !got.state.Same(want) {
			t.Fatalf("closing reported %+v %d times, want %+v once", got.state, got.count, want)
		}
	})
	t.Run("another page", func(t *testing.T) {
		d, got := open(t, Values{Window: kept})
		d.w.requestPage(pageKeymap)
		d.pump()
		d.driver.Close()
		if got.count != 1 || got.state.Page != "keymap" || got.state.Width != 1100 {
			t.Fatalf("closing reported %+v %d times, want the keymap page once", got.state, got.count)
		}
	})
	t.Run("back to where it opened", func(t *testing.T) {
		d, got := open(t, Values{Window: kept})
		if err := d.driver.Resize(1000, 700); err != nil {
			t.Fatal(err)
		}
		if err := d.driver.Resize(1100, 760); err != nil {
			t.Fatal(err)
		}
		d.driver.Close()
		if got.count != 0 {
			t.Fatalf("a window back at the state it opened with reported it: %+v", got.state)
		}
	})
}

// TestLeftWindowGivesTheStateBeforeTheWindowCloses covers the owner that closes the window as
// it closes itself: it reads the state the user left the open window in before the close,
// because the window's own report comes after it.
func TestLeftWindowGivesTheStateBeforeTheWindowCloses(t *testing.T) {
	c := NewController(Options{})
	if _, ok := c.LeftWindow(); ok {
		t.Fatal("a controller with no window reported a state")
	}
	w := newWindow(c, Values{Window: WindowState{Width: windowWidth, Height: windowHeight, Origin: &windowplace.Origin{}, Page: "general"}})
	d := openWindow(t, w)
	c.mu.Lock()
	c.current = w
	c.mu.Unlock()
	if _, ok := c.LeftWindow(); ok {
		t.Fatal("a window in the state it opened with reported a state")
	}
	if err := d.driver.Resize(1150, 780); err != nil {
		t.Fatal(err)
	}
	if state, ok := c.LeftWindow(); !ok || state.Width != 1150 || state.Height != 780 {
		t.Fatalf("LeftWindow() = %+v, %v, want 1150x780, true", state, ok)
	}
	d.driver.Close()
	if _, ok := c.LeftWindow(); ok {
		t.Fatal("a closed window still reported a state")
	}
}
