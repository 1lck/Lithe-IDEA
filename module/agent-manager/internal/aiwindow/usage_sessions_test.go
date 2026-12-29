package aiwindow

import (
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// sessionsKeptBy are the sessions that have a request in [from, until) which the filter keeps: what
// the fake Core sums for a query by session under that filter.
func sessionsKeptBy(source *fakeSource, from, until int64, filter usageFilter) map[sessionRef]bool {
	var query agents.StatsQuery
	filter.applyStats(&query)
	kept := map[sessionRef]bool{}
	for _, row := range source.kept(from, until, query.Agents, "") {
		if matches(row, query.Models, query.Providers, query.Failed, query.Search) {
			kept[sessionRef{row.Agent, row.Call.SessionID}] = true
		}
	}
	return kept
}

// sessionsShown are the sessions the Sessions tab has rows for.
func sessionsShown(m *Model) map[sessionRef]bool {
	shown := map[sessionRef]bool{}
	for _, row := range m.usage.sessions.rows {
		shown[sessionRef{row.Key.Agent, row.Key.SessionID}] = true
	}
	return shown
}

// The Sessions tab sums the requests the filters of the Usage page keep, as the Overview and the
// Requests tab do: the same agents, models, providers, outcome and search reach the query by session,
// and the rows are the sessions of those requests.
func TestUsageSessionsTabFollowsTheFiltersOfThePage(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	from := since(period7d, testNow)
	m.showUsageTab(usageSessions)
	settle(t, m)
	everything := sessionsShown(m)
	if len(everything) == 0 {
		t.Fatal("the unfiltered Sessions tab has no rows")
	}
	// With no filter the query carries none: the period's sums by session and nothing else.
	plain := agents.StatsQuery{SinceMs: from, GroupBy: "session", OrderBy: "lastStartedAt", Limit: usageSessionsShown, UTCOffsetSeconds: utcOffset(testNow)}
	if stats := source.statsQueries[len(source.statsQueries)-1]; !reflect.DeepEqual(stats, plain) {
		t.Fatalf("unfiltered stats query = %+v, want %+v", stats, plain)
	}

	narrower := 0
	for name, filter := range map[string]usageFilter{
		"agent":    {agents: []string{alphaKey}},
		"model":    {models: []string{"test-model-small"}},
		"provider": {providers: []string{"test-provider"}},
		"failed":   {outcome: outcomeFailed},
		"search":   {search: " atlas "},
		"all of them": {
			agents: []string{alphaKey}, models: []string{"test-model-large"}, providers: []string{"test-provider"},
			outcome: outcomeSucceeded, search: "atlas",
		},
	} {
		m.setFilter(filter)
		settle(t, m)
		stats := source.statsQueries[len(source.statsQueries)-1]
		want := agents.StatsQuery{SinceMs: from, GroupBy: "session", OrderBy: "lastStartedAt", Limit: usageSessionsShown, UTCOffsetSeconds: utcOffset(testNow)}
		filter.applyStats(&want)
		if !reflect.DeepEqual(stats, want) {
			t.Fatalf("%s: stats query = %+v, want %+v", name, stats, want)
		}
		if got, want := sessionsShown(m), sessionsKeptBy(source, from, 0, filter); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: the tab shows %v, want the sessions %v", name, got, want)
		}
		if s := m.usage.sessions; s.err != "" || !s.answered {
			t.Fatalf("%s: the read ended with %q (answered %v)", name, s.err, s.answered)
		}
		if len(sessionsShown(m)) < len(everything) {
			narrower++
		}
	}
	if narrower == 0 {
		t.Fatal("no filter left fewer sessions than the unfiltered tab: the test cannot tell a filtered read from a plain one")
	}

	// Without a filter the plain answer is shown again, from the cache.
	reads := len(source.statsQueries)
	m.setFilter(usageFilter{})
	settle(t, m)
	if len(source.statsQueries) != reads || !reflect.DeepEqual(sessionsShown(m), everything) {
		t.Fatalf("after clearing: %d reads, %d sessions, want none and %d", len(source.statsQueries)-reads, len(sessionsShown(m)), len(everything))
	}
}

// A stretch a bar of the chart narrowed the page to is the Sessions tab's too, whichever tab the
// click was made on.
func TestUsageSessionsTabFollowsTheFocus(t *testing.T) {
	source := newFakeSource()
	m := clockModel(t, source, testNow)
	m.setPeriod(period30d)
	settle(t, m)
	days := m.usage.overview.slots
	day := days[len(days)-3]
	m.toggleFocus(day)
	settle(t, m)
	m.showUsageTab(usageSessions)
	settle(t, m)
	stats := source.statsQueries[len(source.statsQueries)-1]
	if stats.GroupBy != "session" || stats.SinceMs != day.from || stats.UntilMs != day.until {
		t.Fatalf("stats query = %+v, want the sessions of the day [%d, %d)", stats, day.from, day.until)
	}
	if got, want := sessionsShown(m), sessionsKeptBy(source, day.from, day.until, usageFilter{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("the tab shows %v, want the sessions of the day %v", got, want)
	}
}

// A change of the filter or of the stretch drops what the Sessions tab shows at once: the rows are of
// the old query, and the tab may be opened before the new read ends, or shown while it runs.
func TestUsageSessionsTabDropsItsRowsWhenTheQueryChanges(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	m.showUsageTab(usageSessions)
	settle(t, m)
	s := &m.usage.sessions
	if len(s.rows) == 0 {
		t.Fatal("the unfiltered Sessions tab has no rows")
	}
	s.shown = 3 * usageSessionsShown

	// Another tab is shown: the Sessions tab is not read, and must not keep the old rows.
	m.showUsageTab(usageOverview)
	settle(t, m)
	m.setFilter(usageFilter{models: []string{"test-model-small"}})
	if s.answered || len(s.rows) != 0 || len(s.sessions) != 0 || s.shown != usageSessionsShown {
		t.Fatalf("after a change of the filter the tab keeps %d rows (answered %v, %d shown)", len(s.rows), s.answered, s.shown)
	}
	settle(t, m)
	reads := len(source.listQueries)
	m.showUsageTab(usageSessions)
	settle(t, m)
	if len(source.listQueries) != reads+1 || !s.answered {
		t.Fatalf("opening the tab made %d reads of the sessions, want 1", len(source.listQueries)-reads)
	}
	from := since(period7d, testNow)
	if got, want := sessionsShown(m), sessionsKeptBy(source, from, 0, usageFilter{models: []string{"test-model-small"}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("the tab shows %v, want %v", got, want)
	}

	// Shown while the read of the new filter runs: nothing is in the rows before it ends.
	m.setFilter(usageFilter{models: []string{"test-model-large"}})
	if !s.loading || s.answered || len(s.rows) != 0 {
		t.Fatalf("while reading: loading %v, answered %v, %d rows", s.loading, s.answered, len(s.rows))
	}
	settle(t, m)
	if got, want := sessionsShown(m), sessionsKeptBy(source, from, 0, usageFilter{models: []string{"test-model-large"}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("the tab shows %v, want %v", got, want)
	}
}

// What the cache keeps of the Sessions tab is the answer of a period with no filter and no stretch:
// a filtered answer is never kept, and the plain one is shown again, with nothing read, when the
// narrowing is taken off.
func TestUsageSessionsCacheKeepsOnlyThePlainAnswer(t *testing.T) {
	source := newFakeSource()
	clock := &testClock{at: testNow}
	cache := &usageCache{}
	m := clockedModel(t, source, clock, cache)
	m.showUsageTab(usageSessions)
	settle(t, m)
	plain, ok := cache.sessions.get(period7d, testNow)
	if !ok || len(plain.content.rows) == 0 {
		t.Fatalf("the plain answer was not kept: %v, %d rows", ok, len(plain.content.rows))
	}
	everything := sessionsShown(m)

	filter := usageFilter{models: []string{"test-model-small"}}
	m.setFilter(filter)
	settle(t, m)
	filtered := sessionsShown(m)
	if len(filtered) == 0 || len(filtered) >= len(everything) {
		t.Fatalf("the filter left %d of %d sessions: the test cannot tell the answers apart", len(filtered), len(everything))
	}
	if kept, _ := cache.sessions.get(period7d, testNow); !reflect.DeepEqual(kept.content.rows, plain.content.rows) {
		t.Fatalf("the cache holds %d rows after a filtered read, want the %d of the plain answer", len(kept.content.rows), len(plain.content.rows))
	}

	// Taking the filter off shows the kept answer at once, and reads nothing.
	reads := len(source.listQueries)
	m.clearFilters()
	if s := m.usage.sessions; !s.answered || !reflect.DeepEqual(sessionsShown(m), everything) {
		t.Fatalf("after clearing: answered %v, %d sessions, want %d at once", s.answered, len(sessionsShown(m)), len(everything))
	}
	settle(t, m)
	if len(source.listQueries) != reads {
		t.Fatalf("clearing the filter read the sessions %d times, want none: the plain answer is kept", len(source.listQueries)-reads)
	}
}

// A filter that keeps nothing shows no session and the cache is not given the empty answer.
func TestUsageSessionsTabWithAFilterThatKeepsNothingLeavesTheCacheAlone(t *testing.T) {
	source := newFakeSource()
	cache := &usageCache{}
	m := clockedModel(t, source, &testClock{at: testNow}, cache)
	m.showUsageTab(usageSessions)
	settle(t, m)
	plain, _ := cache.sessions.get(period7d, testNow)

	m.setFilter(usageFilter{search: "no such text anywhere"})
	settle(t, m)
	if s := m.usage.sessions; !s.answered || len(s.rows) != 0 {
		t.Fatalf("answered %v with %d rows, want an empty answer", s.answered, len(s.rows))
	}
	if kept, ok := cache.sessions.get(period7d, testNow); !ok || len(kept.content.rows) != len(plain.content.rows) {
		t.Fatalf("the cache holds %d rows after the empty answer, want %d", len(kept.content.rows), len(plain.content.rows))
	}
}

// A stretch a bar of the chart narrowed the page to is not kept for the period either, and taking it
// off shows the period's kept answer again with nothing read.
func TestUsageSessionsCacheNeverKeepsAStretch(t *testing.T) {
	source := newFakeSource()
	cache := &usageCache{}
	m := clockedModel(t, source, &testClock{at: testNow}, cache)
	m.setPeriod(period30d)
	settle(t, m)
	days := m.usage.overview.slots
	day := days[len(days)-3]
	m.showUsageTab(usageSessions)
	settle(t, m)
	plain, ok := cache.sessions.get(period30d, testNow)
	if !ok || len(plain.content.rows) == 0 {
		t.Fatalf("the month's answer was not kept: %v, %d rows", ok, len(plain.content.rows))
	}
	everything := sessionsShown(m)

	m.toggleFocus(day)
	settle(t, m)
	stats := source.statsQueries[len(source.statsQueries)-1]
	if stats.GroupBy != "session" || stats.SinceMs != day.from || stats.UntilMs != day.until {
		t.Fatalf("stats query = %+v, want the day [%d, %d)", stats, day.from, day.until)
	}
	if len(sessionsShown(m)) >= len(everything) {
		t.Fatalf("the day shows %d of the month's %d sessions: the test cannot tell the answers apart", len(sessionsShown(m)), len(everything))
	}
	if kept, _ := cache.sessions.get(period30d, testNow); !reflect.DeepEqual(kept.content.rows, plain.content.rows) {
		t.Fatalf("the cache holds %d rows after a read of a day, want the month's %d", len(kept.content.rows), len(plain.content.rows))
	}

	reads := len(source.listQueries)
	m.toggleFocus(day)
	if !m.usage.sessions.answered || !reflect.DeepEqual(sessionsShown(m), everything) {
		t.Fatalf("after cancelling the focus: answered %v, %d sessions, want the month's %d at once", m.usage.sessions.answered, len(sessionsShown(m)), len(everything))
	}
	settle(t, m)
	if len(source.listQueries) != reads {
		t.Fatalf("cancelling the focus read the sessions %d times, want none", len(source.listQueries)-reads)
	}
}

// hitsLabelled are the controls of the driver's last frame named label.
func hitsLabelled(driver *app.Driver, label string) []gfx.Hit {
	var hits []gfx.Hit
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label {
			hits = append(hits, hit)
		}
	}
	return hits
}

// The Sessions tab has the filter bar the other tabs have, so the narrowing it follows can be seen and
// taken off there: a choice of the bar narrows the sessions, and a filter that keeps none says so and
// offers to clear itself.
func TestUsageSessionsTabHasTheFilterBarAndClearsFromItsEmptyState(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageUsage)
	m := w.model
	m.showUsageTab(usageSessions)
	settle(t, m)
	paint(t, driver)
	paint(t, driver)
	everything := len(m.usage.sessions.rows)

	// A choice of the bar: the failures only.
	failed := mustHit(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.usage.filterFailed"))
	if err := driver.Click(failed.Bounds.X+failed.Bounds.Width/2, failed.Bounds.Y+failed.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	settle(t, m)
	paint(t, driver)
	paint(t, driver)
	if m.usage.filter.outcome != outcomeFailed || len(m.usage.sessions.rows) == 0 || len(m.usage.sessions.rows) >= everything {
		t.Fatalf("after choosing the failures: filter %+v, %d of %d sessions", m.usage.filter, len(m.usage.sessions.rows), everything)
	}

	// A filter that keeps nothing: the bar's own button and the empty state's both clear it.
	m.setFilter(usageFilter{search: "no such text anywhere"})
	settle(t, m)
	paint(t, driver)
	paint(t, driver)
	label := i18n.Shared(i18n.English, "desktop.aiWindow.usage.clearFilters")
	hits := hitsLabelled(driver, label)
	if len(hits) != 2 || !paints(driver, i18n.Shared(i18n.English, "desktop.aiWindow.usage.emptyFilteredTitle")) {
		t.Fatalf("with no session left: %d buttons named %q, the filtered empty state painted %v", len(hits), label,
			paints(driver, i18n.Shared(i18n.English, "desktop.aiWindow.usage.emptyFilteredTitle")))
	}
	last := hits[len(hits)-1]
	if err := driver.Click(last.Bounds.X+last.Bounds.Width/2, last.Bounds.Y+last.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	settle(t, m)
	paint(t, driver)
	paint(t, driver)
	if !m.usage.filter.none() || len(m.usage.sessions.rows) != everything {
		t.Fatalf("after the empty state's button: filter %+v, %d of %d sessions", m.usage.filter, len(m.usage.sessions.rows), everything)
	}
	if hits := hitsLabelled(driver, label); len(hits) != 0 {
		t.Fatalf("%d buttons named %q are left with nothing to clear", len(hits), label)
	}
}

// With nothing narrowing the page the empty Sessions tab is the plain one: no filtered text and no
// button to clear a filter.
func TestUsageSessionsTabWithNothingInThePeriodHasNoClearButton(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageUsage)
	m := w.model
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	source.calls, source.sessions = nil, nil
	source.mu.Unlock()
	m.showUsageTab(usageSessions)
	settle(t, m)
	paint(t, driver)
	paint(t, driver)
	if !paints(driver, i18n.Shared(i18n.English, "desktop.aiWindow.usage.emptyTitle")) {
		t.Fatal("the empty period does not say so")
	}
	if hits := hitsLabelled(driver, i18n.Shared(i18n.English, "desktop.aiWindow.usage.clearFilters")); len(hits) != 0 {
		t.Fatalf("%d buttons clear a filter that is not there", len(hits))
	}
}
