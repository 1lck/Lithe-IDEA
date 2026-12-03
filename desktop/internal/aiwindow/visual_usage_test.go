//go:build vivahead && lithevisual

package aiwindow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// openUsageSession opens the production window on the Usage page over the synthetic data and
// settles it, closed when the test ends.
func openUsageSession(t *testing.T, language i18n.Language, dark bool) (*window, *headless.Session, *hostLog) {
	t.Helper()
	w, log := openScenario(t, language, dark, PageUsage)
	session, err := headless.Open(w.config(), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	settle(t, w.model)
	return w, session, log
}

// The heights, in logical pixels, a capture of the whole page is taken at: the window is made taller
// than a screen so the page does not scroll and nothing of it is cut off. The Requests tab's table is
// the longer page.
const (
	tallWindow         = 1000
	tallRequestsWindow = 1250
)

// shoot paints the window until it rests and saves it as name in dir.
func shoot(t *testing.T, session *headless.Session, dir, name string) {
	t.Helper()
	height := tallWindow
	if strings.Contains(name, "requests") {
		height = tallRequestsWindow
	}
	if err := session.Resize(windowWidth, height); err != nil {
		t.Fatal(err)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.Rest(); err != nil {
		t.Fatal(err)
	}
	if err := session.Screenshot(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

// TestUsageClicksFilterThroughTheWindow clicks a row of the list, a bar of the chart and a bar of the
// strip over the table, in the production window: each narrows the page, and the same click again
// takes the narrowing off.
func TestUsageClicksFilterThroughTheWindow(t *testing.T) {
	w, session, _ := openUsageSession(t, i18n.English, false)
	richUsage(w.model)
	settle(t, w.model)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	u := &w.model.usage

	// A row of the list of models.
	if err := session.ClickLabel("button:test-model-small"); err != nil {
		t.Fatal(err)
	}
	settle(t, w.model)
	if len(u.filter.models) != 1 || u.filter.models[0] != "test-model-small" {
		t.Fatalf("a click on a model row left the filter %+v", u.filter)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("button:test-model-small"); err != nil {
		t.Fatal(err)
	}
	settle(t, w.model)
	if len(u.filter.models) != 0 {
		t.Fatalf("a second click left the filter %+v", u.filter)
	}

	// A bar of the chart of tokens by day.
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	title := i18n.Shared(i18n.English, "desktop.aiWindow.usage.tokens") + " · " + i18n.Shared(i18n.English, "desktop.aiWindow.usage.granularityDay")
	hit, ok := session.Hit(title)
	if !ok {
		t.Fatalf("no chart named %q", title)
	}
	x, y := hit.Bounds.X+hit.Bounds.Width*0.92, hit.Bounds.Y+hit.Bounds.Height*0.5
	if err := session.Move(x, y); err != nil {
		t.Fatal(err)
	}
	if err := session.Click(x, y); err != nil {
		t.Fatal(err)
	}
	settle(t, w.model)
	if u.focus == nil {
		t.Fatal("a click on a bar of the chart did not narrow the page")
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	// The same chart, now of the hours of that day: a click on it cancels the narrowing.
	title = i18n.Shared(i18n.English, "desktop.aiWindow.usage.tokens") + " · " + i18n.Shared(i18n.English, "desktop.aiWindow.usage.granularityHour")
	hit, ok = session.Hit(title)
	if !ok {
		t.Fatalf("no chart named %q after the narrowing", title)
	}
	x, y = hit.Bounds.X+hit.Bounds.Width*0.5, hit.Bounds.Y+hit.Bounds.Height*0.5
	if err := session.Move(x, y); err != nil {
		t.Fatal(err)
	}
	if err := session.Click(x, y); err != nil {
		t.Fatal(err)
	}
	settle(t, w.model)
	if u.focus != nil {
		t.Fatalf("a second click kept the focus %+v", u.focus)
	}

	// A bar of the strip over the requests table.
	w.model.showUsageTab(usageRequests)
	settle(t, w.model)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	title = i18n.Shared(i18n.English, "desktop.aiWindow.usage.stripTitle")
	hit, ok = session.Hit(title)
	if !ok {
		t.Fatalf("no strip named %q", title)
	}
	x, y = hit.Bounds.X+hit.Bounds.Width*0.92, hit.Bounds.Y+hit.Bounds.Height*0.5
	if err := session.Move(x, y); err != nil {
		t.Fatal(err)
	}
	if err := session.Click(x, y); err != nil {
		t.Fatal(err)
	}
	settle(t, w.model)
	if u.focus == nil {
		t.Fatal("a click on a bar of the strip did not narrow the page")
	}
}

// TestVisualUsage renders the states the Usage page's second half added, in both appearances and
// both languages, with the controls that need a click. Opt in with LITHE_VISUAL_OUTPUT_DIR.
func TestVisualUsage(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the Usage page")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, language := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, theme := range []string{"dark", "light"} {
			suffix := "-" + theme + "-" + language.Code() + ".png"
			for _, scenario := range usageScenarios() {
				t.Run(scenario.id+suffix, func(t *testing.T) {
					w, session, log := openUsageSession(t, language, theme == "dark")
					scenario.setUp(w.model)
					settle(t, w.model)
					shoot(t, session, out, "after-"+scenario.id+suffix)
					if len(log.failures) != 0 {
						t.Fatalf("calls failed: %v", log.failures)
					}
				})
			}
			t.Run("usage-time-picker"+suffix, func(t *testing.T) {
				w, session, _ := openUsageSession(t, language, theme == "dark")
				richUsage(w.model)
				w.model.setCustomWindow(novDay(28), novDay(29), 9*60+30, 18*60+45)
				settle(t, w.model)
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				if err := session.ClickLabel("button:09:30"); err != nil {
					t.Fatal(err)
				}
				settle(t, w.model)
				shoot(t, session, out, "after-usage-time-picker"+suffix)
			})
			t.Run("usage-clicked"+suffix, func(t *testing.T) {
				w, session, _ := openUsageSession(t, language, theme == "dark")
				richUsage(w.model)
				settle(t, w.model)
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				if err := session.ClickLabel("button:test-model-small"); err != nil {
					t.Fatal(err)
				}
				settle(t, w.model)
				shoot(t, session, out, "after-usage-clicked"+suffix)
			})
		}
	}
}
