package aiwindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
	"github.com/vivaui/viva/gfx"
)

// openRemembering builds a window as Controller.Open does, over a store in dir.
func openRemembering(t *testing.T, dir string, page Page) *window {
	t.Helper()
	opts := testOptions(newFakeSource(), &hostLog{})
	opts.Store = store.At(dir)
	w := &window{ctrl: NewController(opts)}
	w.model = newModel(opts, page, func() { w.inv.Invalidate() })
	layout := w.model.loadLayout()
	w.model.restoreLayout(layout)
	w.placement = layout.Window
	return w
}

// An AI management window opened from an entry point that names no page reopens where the last
// one closed: the same place, the same size, the same page and the same tabs.
func TestAIWindowReopensTheWayTheLastOneClosed(t *testing.T) {
	dir := t.TempDir()
	first := openRemembering(t, dir, PageLast)
	config := first.config()
	if first.model.page != PageSessions {
		t.Fatalf("a first window opens on page %v, want the sessions page", first.model.page)
	}
	if config.Width != windowWidth || config.Height != windowHeight || config.Origin != nil {
		t.Fatalf("a first window opens %dx%d at %v, want the default placed by the system", config.Width, config.Height, config.Origin)
	}
	config.OnFrameChange(gfx.Rect{X: 64, Y: 80, Width: 1300, Height: 820})
	first.model.page = PageUsage
	first.model.usage.tab = usageRequests
	first.model.usage.period = period30d
	first.model.library.tab = librarySkills
	first.closed()
	first.model.running.Wait()

	second := openRemembering(t, dir, PageLast)
	t.Cleanup(func() {
		second.model.close()
		second.model.running.Wait()
	})
	config = second.config()
	if config.Width != 1300 || config.Height != 820 || config.Origin == nil || *config.Origin != (gfx.Point{X: 64, Y: 80}) {
		t.Fatalf("the next window opens %dx%d at %v, want 1300x820 at (64, 80)", config.Width, config.Height, config.Origin)
	}
	m := second.model
	if m.page != PageUsage || m.usage.tab != usageRequests || m.usage.period != period30d || m.library.tab != librarySkills {
		t.Fatalf("the next window opens on page %v, usage tab %v over %v, library tab %v; want what the last one was left on", m.page, m.usage.tab, m.usage.period, m.library.tab)
	}

	// An entry point that names a page still opens on it, with the tabs the user left.
	named := openRemembering(t, dir, PageLibrary)
	t.Cleanup(func() {
		named.model.close()
		named.model.running.Wait()
	})
	if named.model.page != PageLibrary || named.model.library.tab != librarySkills {
		t.Fatalf("a window asked for the library opens on page %v tab %v", named.model.page, named.model.library.tab)
	}
}

// The Agents and Providers pages reopen like the others.
func TestAIWindowReopensOnTheAgentsAndProvidersPages(t *testing.T) {
	for _, page := range []Page{PageAgents, PageProviders} {
		dir := t.TempDir()
		first := openRemembering(t, dir, page)
		first.closed()
		first.model.running.Wait()

		second := openRemembering(t, dir, PageLast)
		got := second.model.page
		second.model.close()
		second.model.running.Wait()
		if got != page {
			t.Fatalf("a window left on page %v reopens on page %v", page, got)
		}
	}
}

// A custom period is not reopened: its days are picked again, from the default period.
func TestAIWindowDoesNotReopenACustomPeriod(t *testing.T) {
	m := newModel(testOptions(newFakeSource(), &hostLog{}), PageUsage, nil)
	defer m.close()
	m.usage.period = periodCustom
	if got := m.keptLayout(windowplace.Placement{}).Period; got != "7d" {
		t.Fatalf("period kept = %q, want 7d", got)
	}
}
