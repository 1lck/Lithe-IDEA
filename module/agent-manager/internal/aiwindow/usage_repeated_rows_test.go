package aiwindow

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
)

// repeatingSource is a Core that lists everything of the Usage page twice: every folder, session and
// group of an answer, and every allowance, and every window of it. Core groups what it sums, but the
// window does not rely on it: a name that is the same for two rows must not stop the page painting.
type repeatingSource struct{ *fakeSource }

func twice(rows []agents.Summary) []agents.Summary {
	return append(append([]agents.Summary(nil), rows...), rows...)
}

func (s repeatingSource) Stats(ctx context.Context, query agents.StatsQuery) (agents.Stats, error) {
	stats, err := s.fakeSource.Stats(ctx, query)
	if err != nil {
		return stats, err
	}
	if query.Overview == nil {
		// The sums by folder and by session, and by group of the options.
		stats.Summaries = twice(stats.Summaries)
	}
	stats.Groups = twice(stats.Groups)
	var limits []agents.RateSnapshot
	for _, snapshot := range stats.RateLimits {
		// Beside each other, so that two of them are in one row of cards.
		var windows []agents.RateWindow
		for _, window := range snapshot.Windows {
			windows = append(windows, window, window)
		}
		snapshot.Windows = windows
		limits = append(limits, snapshot, snapshot)
	}
	stats.RateLimits = limits
	return stats, nil
}

// usageWindowOver opens the production window on the Usage page over source, tall enough for the
// whole Overview, and paints it.
func usageWindowOver(t *testing.T, source Source) (*window, *app.Driver, *hostLog) {
	t.Helper()
	w, log := openScenarioOver(t, source, i18n.English, false, PageUsage)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	settle(t, w.model)
	if err := driver.Resize(windowWidth, 4800); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
	return w, driver, log
}

// paintedTexts counts the texts of the driver's last frame by what they say.
func paintedTexts(driver *app.Driver) map[string]int {
	counts := map[string]int{}
	for _, text := range driver.Snapshot().Texts {
		counts[text.Value]++
	}
	return counts
}

// shownNames are the names the rows of each list of the page carry: the folders and the sessions of
// the rankings, the groups of the list or the table, and the windows of the allowance.
func shownNames(w *window) map[string][]string {
	o := &w.model.usage.overview
	names := map[string][]string{}
	for _, row := range o.projects[:min(len(o.projects), maxRankRows)] {
		name := w.folderName(row.Key.Cwd)
		if row.Key.Cwd == "" {
			name = i18n.Shared(w.lang, "desktop.aiWindow.sessions.noFolder")
		}
		names["projects"] = append(names["projects"], name)
	}
	for _, row := range o.sessionRanks[:min(len(o.sessionRanks), maxRankRows)] {
		title := o.titles[sessionRef{row.Key.Agent, row.Key.SessionID}].Title
		if title == "" {
			title = i18n.Shared(w.lang, "desktop.aiWindow.usage.noPrompt")
		}
		names["sessions"] = append(names["sessions"], title)
	}
	for _, row := range w.breakdownRows(o) {
		names["groups"] = append(names["groups"], row.name)
	}
	q := w.model.usage.quota
	cards := quotaCards(o.limits, q.sort, w.model.now())
	if q.group == quotaByWindow {
		for _, item := range quotaWindows(cards, q.sort, w.model.now()) {
			names["windows"] = append(names["windows"], w.windowName(item.window))
		}
	} else {
		for _, snapshot := range cards {
			for _, window := range snapshot.Windows {
				names["windows"] = append(names["windows"], w.windowName(window))
			}
		}
	}
	return names
}

// count is how many of names are name.
func countOf(names []string, name string) int {
	n := 0
	for _, one := range names {
		if one == name {
			n++
		}
	}
	return n
}

// A page of data that lists a folder, a session, a group or a window of the allowance twice paints
// every one of them, on the Overview, in the table of groups and in the cards of the allowance by
// window: Viva stops the paint of a window that names two siblings alike. Run with -tags dev.
func TestUsageRowsOfRepeatedDataAreAllShown(t *testing.T) {
	plainSource, repeatedSource := newFakeSource(), newFakeSource()
	for _, source := range []*fakeSource{plainSource, repeatedSource} {
		source.limits = manyAgentsLimits()
	}
	plain, plainDriver, _ := usageWindowOver(t, plainSource)
	repeated, repeatedDriver, log := usageWindowOver(t, repeatingSource{repeatedSource})

	// Each state of the page: the cards by agent and the list of groups as cards, then the cards by
	// window, then the table of groups.
	for _, state := range []struct {
		name string
		set  func(*Model)
	}{
		{"by agent, groups as cards", func(m *Model) {}},
		{"by window", func(m *Model) { m.setQuotaGroup(quotaByWindow) }},
		{"groups as a table", func(m *Model) { m.setBreakdownMode(breakdownTable) }},
	} {
		for _, side := range []struct {
			w      *window
			driver *app.Driver
		}{{plain, plainDriver}, {repeated, repeatedDriver}} {
			state.set(side.w.model)
			settle(t, side.w.model)
			paint(t, side.driver)
			paint(t, side.driver)
		}
		was, now := shownNames(plain), shownNames(repeated)
		paintedWas, paintedNow := paintedTexts(plainDriver), paintedTexts(repeatedDriver)
		for list, names := range now {
			// A ranking shows no more than its first rows, so the repetition is told by a name that
			// is twice in the list.
			repeats := false
			for _, name := range names {
				repeats = repeats || countOf(names, name) > 1
			}
			if !repeats {
				t.Fatalf("%s: no row of the %s is listed twice: the repetition did not reach the page", state.name, list)
			}
			for _, name := range names {
				// Every row of the list is painted, and the repetition added exactly the rows it listed.
				if got, want := paintedNow[name]-paintedWas[name], countOf(names, name)-countOf(was[list], name); got != want {
					t.Errorf("%s: %q is painted %d more times with the repeated rows, want %d (the %s list it is in)",
						state.name, name, got, want, list)
				}
			}
		}
	}
	if len(log.failures) != 0 {
		t.Fatalf("calls failed: %v", log.failures)
	}
}
