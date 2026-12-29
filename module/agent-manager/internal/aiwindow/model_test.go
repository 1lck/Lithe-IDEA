package aiwindow

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// sessionOf is the synthetic session of id.
func sessionOf(t *testing.T, id string) agents.RecordedSession {
	t.Helper()
	for _, session := range testSessions() {
		if session.SessionID == id {
			return session
		}
	}
	t.Fatalf("no synthetic session %q", id)
	return agents.RecordedSession{}
}

// callsSince counts the synthetic requests from sinceMs on, and the failed ones.
func callsSince(sinceMs int64) (calls, failed uint64) {
	for _, row := range testCalls() {
		if row.Call.StartedAtMs >= sinceMs {
			calls++
			if row.Failed() {
				failed++
			}
		}
	}
	return calls, failed
}

func wantActions(t *testing.T, log *hostLog, want ...string) {
	t.Helper()
	log.mu.Lock()
	defer log.mu.Unlock()
	if !slices.Equal(log.actions, want) {
		t.Fatalf("recorded actions = %v, want %v", log.actions, want)
	}
}

func wantChanges(t *testing.T, source *fakeSource, want ...appliedChange) {
	t.Helper()
	if !reflect.DeepEqual(source.changes, want) && !(len(source.changes) == 0 && len(want) == 0) {
		t.Fatalf("changes to the agents' files = %+v, want %+v", source.changes, want)
	}
}

// Sessions.

func TestSessionsListTheLatestSessionsByFolderWithEachAgentsCount(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageSessions)

	var listed *agents.ListQuery
	counted := map[string]bool{}
	for i, query := range source.listQueries {
		switch query.Limit {
		case sessionsListed:
			listed = &source.listQueries[i]
		case 1:
			counted[fmt.Sprint(query.Agents)] = true
		}
	}
	if listed == nil || listed.Agents != nil || listed.Order != "updated" || !listed.Titles {
		t.Fatalf("list queries = %+v", source.listQueries)
	}
	if !counted["[]"] || !counted["["+alphaKey+"]"] || !counted["["+betaKey+"]"] {
		t.Fatalf("count queries = %+v", source.listQueries)
	}
	want := []folderRow{
		{cwd: testHome + "/work/atlas", count: 2, updatedAtMs: ago(20 * time.Minute), latest: "Speed up the search index"},
		{cwd: testHome + "/work/beacon", count: 2, updatedAtMs: ago(3 * time.Hour), latest: "Draft the release notes"},
		{cwd: "/srv/shared/tools", count: 1, updatedAtMs: ago(96 * time.Hour), latest: "Review the build scripts"},
		{cwd: "", count: 1, updatedAtMs: ago(216 * time.Hour), latest: "Quick question"},
	}
	if !reflect.DeepEqual(m.sessions.folders, want) {
		t.Fatalf("folders = %+v, want %+v", m.sessions.folders, want)
	}
	if want := map[string]uint64{"": 6, alphaKey: 4, betaKey: 2}; !reflect.DeepEqual(m.sessions.counts, want) {
		t.Fatalf("counts = %v, want %v", m.sessions.counts, want)
	}
	// The only sums it reads are the sessions' own, over all time and of every agent.
	if len(source.statsQueries) != 1 || source.reads != 0 {
		t.Fatalf("the Sessions page read other pages: %d stats, %d library reads", len(source.statsQueries), source.reads)
	}
	if q := source.statsQueries[0]; q.GroupBy != "session" || q.SplitBy != "model" || q.Agents != nil || q.SinceMs != 0 || q.SessionID != "" {
		t.Fatalf("stats query = %+v", q)
	}
}

// sessionUsageWant is what the sums of the synthetic requests say a session used: its tokens and
// priced calls, counted here from the requests rather than from the fake's own sums.
func sessionUsageWant(agent, id string) (tokens tokenSums, calls uint64, cost float64) {
	for _, row := range newFakeSource().calls {
		if row.Agent != agent || row.Call.SessionID != id {
			continue
		}
		calls++
		tokens.input += value(row.Call.Tokens.Input)
		tokens.output += value(row.Call.Tokens.Output)
		tokens.cacheRead += value(row.Call.Tokens.CacheRead)
		tokens.cacheWrite += value(row.Call.Tokens.CacheWrite5m)
		if row.Cost != nil {
			cost += row.Cost.USD
		}
	}
	return tokens, calls, cost
}

func TestSessionsKeepEachSessionsTokensAndCostForItsRow(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageSessions)

	if len(m.sessions.usage) != len(testSessions()) {
		t.Fatalf("%d sessions have sums, want %d", len(m.sessions.usage), len(testSessions()))
	}
	for _, session := range testSessions() {
		got, ok := m.sessions.usage[sessionRef{session.Agent, session.SessionID}]
		if !ok {
			t.Fatalf("session %s has no sums", session.SessionID)
		}
		tokens, calls, cost := sessionUsageWant(session.Agent, session.SessionID)
		if sums(got.total.Tokens) != tokens || got.total.Calls != calls {
			t.Fatalf("session %s: tokens %+v and %d calls, want %+v and %d", session.SessionID, sums(got.total.Tokens), got.total.Calls, tokens, calls)
		}
		text, ok := sessionCost(got.total, true, money{})
		if !ok || text != moneyText(cost, "") {
			t.Fatalf("session %s: cost %q (%v), want %q", session.SessionID, text, ok, moneyText(cost, ""))
		}
	}
}

func TestSessionCostIsLeftOutWhenNothingWasPriced(t *testing.T) {
	if text, ok := sessionCost(agents.Summary{}, false, money{}); ok {
		t.Fatalf("a session without sums has the cost %q", text)
	}
	if text, ok := sessionCost(agents.Summary{Cost: &agents.CostTotal{UnpricedCalls: 3}}, true, money{}); ok {
		t.Fatalf("a session of unpriced calls has the cost %q", text)
	}
	if text, ok := sessionCost(agents.Summary{Cost: &agents.CostTotal{USD: 40.629, PricedCalls: 2}}, true, money{}); !ok || text != "$40.63" {
		t.Fatalf("cost = %q (%v)", text, ok)
	}
}

func TestSessionsUsageFailureKeepsTheLastSumsAndTheListAndLogsItsCode(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageSessions)
	before := len(m.sessions.usage)

	source.fail["Stats"] = &core.Error{Command: "agentSessions.stats", Code: core.CodeProcessFailed, Message: "private detail"}
	m.refresh()
	settle(t, m)
	if len(m.sessions.usage) != before || before == 0 {
		t.Fatalf("a failed read left %d sums, had %d", len(m.sessions.usage), before)
	}
	// The sums are an addition to the list: the page does not show their failure as its own.
	if m.sessions.err != "" || len(m.sessions.folders) != 4 {
		t.Fatalf("the page shows error %q with %d folders", m.sessions.err, len(m.sessions.folders))
	}
	if len(log.failures) != 1 || log.failures[0] != [2]string{"agentSessions.stats", string(core.CodeProcessFailed)} {
		t.Fatalf("logged failures = %v", log.failures)
	}
}

func TestSessionsUsageAgentChangedDuringAReadShowsTheNewAgent(t *testing.T) {
	source := newFakeSource()
	gate := make(chan struct{})
	source.hold["Stats"] = gate
	m := newModel(testOptions(source, &hostLog{}), PageSessions, nil)
	released := false
	release := func() {
		if !released {
			released = true
			close(gate)
		}
	}
	t.Cleanup(func() {
		release()
		m.close()
		m.running.Wait()
	})

	// The read of every agent is held while the user picks one, so its answer may come last.
	m.start()
	m.showAgent(betaKey)
	release()
	settle(t, m)
	if len(m.sessions.usage) == 0 {
		t.Fatal("no sums came")
	}
	for ref := range m.sessions.usage {
		if ref.agent != betaKey {
			t.Fatalf("the sums of %v are shown for %s", ref, betaKey)
		}
	}
}

func TestSessionsFolderReadsItsOwnPagesAndFolds(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageSessions)
	atlas := testHome + "/work/atlas"

	// The folder of the latest session opens when the list first shows, and reads its own first page.
	var query *agents.ListQuery
	for i := range source.listQueries {
		if source.listQueries[i].Cwd == atlas {
			query = &source.listQueries[i]
		}
	}
	if query == nil || query.Offset != 0 || query.Limit != folderPage || query.Order != "updated" || !query.Titles {
		t.Fatalf("folder query = %+v", query)
	}
	if got := m.sessions.folderSessions(atlas); len(got) != 2 || got[0].SessionID != "a-1" || m.sessions.open[atlas].total != 2 {
		t.Fatalf("folder sessions = %+v", got)
	}

	m.loadFolder(atlas, true)
	settle(t, m)
	if query := source.listQueries[len(source.listQueries)-1]; query.Offset != 2 {
		t.Fatalf("next page query = %+v", query)
	}
	if got := m.sessions.folderSessions(atlas); len(got) != 2 {
		t.Fatalf("an empty next page changed the folder: %+v", got)
	}

	// A refresh reads an open folder again.
	before := len(source.listQueries)
	m.refresh()
	settle(t, m)
	read := false
	for _, query := range source.listQueries[before:] {
		read = read || query.Cwd == atlas
	}
	if !read {
		t.Fatalf("a refresh did not read the open folder: %+v", source.listQueries[before:])
	}

	m.toggleFolder(atlas)
	if _, open := m.sessions.open[atlas]; open {
		t.Fatal("a click did not fold the folder")
	}
	// A folder the user folded stays folded when the list is read again.
	m.refresh()
	settle(t, m)
	if _, open := m.sessions.open[atlas]; open {
		t.Fatal("a refresh opened the folder the user folded")
	}
	before = len(source.listQueries)
	m.toggleFolder(atlas)
	settle(t, m)
	if query := source.listQueries[before]; query.Cwd != atlas || query.Offset != 0 {
		t.Fatalf("reopening read %+v", query)
	}

	// Sessions that record no directory show what the list read; the list cannot filter them.
	before = len(source.listQueries)
	m.toggleFolder("")
	settle(t, m)
	if len(source.listQueries) != before {
		t.Fatalf("the folder without a directory read: %+v", source.listQueries[before:])
	}
	if got := m.sessions.folderSessions(""); len(got) != 1 || got[0].SessionID != "a-4" {
		t.Fatalf("sessions without a directory = %+v", got)
	}
}

func TestSessionsOfOneAgent(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageSessions)
	m.toggleFolder(testHome + "/work/beacon")
	settle(t, m)

	m.showAgent(betaKey)
	settle(t, m)
	// The folder the user opened is not kept; the folder of the agent's latest session is open.
	if _, open := m.sessions.open[testHome+"/work/atlas"]; open || len(m.sessions.open) != 1 || m.sessions.open[testHome+"/work/beacon"] == nil {
		t.Fatalf("another agent kept the open folders: %v", m.sessions.open)
	}
	var listed *agents.ListQuery
	for i := range source.listQueries {
		if source.listQueries[i].Limit == sessionsListed {
			listed = &source.listQueries[i]
		}
	}
	if listed == nil || !reflect.DeepEqual(listed.Agents, []string{betaKey}) {
		t.Fatalf("list query = %+v", listed)
	}
	if len(m.sessions.folders) != 1 || m.sessions.folders[0].cwd != testHome+"/work/beacon" || m.sessions.folders[0].count != 2 {
		t.Fatalf("folders = %+v", m.sessions.folders)
	}
	// Its sums are the agent's alone.
	if last := source.statsQueries[len(source.statsQueries)-1]; last.GroupBy != "session" || !reflect.DeepEqual(last.Agents, []string{betaKey}) {
		t.Fatalf("stats query = %+v", last)
	}

	// Showing the same agent again reads nothing.
	before := len(source.listQueries)
	m.showAgent(betaKey)
	settle(t, m)
	if len(source.listQueries) != before {
		t.Fatal("showing the agent shown read again")
	}
}

func TestSessionsSearchShowsTheSessionsFoundByFolder(t *testing.T) {
	source := newFakeSource()
	source.found = []agents.FoundSession{{Session: sessionOf(t, "b-1")}, {Session: sessionOf(t, "a-1")}, {Session: sessionOf(t, "b-2")}}
	m, _ := startedModel(t, source, PageSessions)

	m.searchSessions("release notes")
	settle(t, m)
	if want := []agents.SearchQuery{{Text: "release notes", Limit: sessionsSearched, Snippets: true}}; !reflect.DeepEqual(source.searchQueries, want) {
		t.Fatalf("search queries = %+v, want %+v", source.searchQueries, want)
	}
	if len(m.sessions.found) != 3 || m.sessions.found[0].SessionID != "b-1" {
		t.Fatalf("found = %+v", m.sessions.found)
	}
	rows := foundFolders(m.sessions.found, m.sessions.folderCategory)
	if len(rows) != 2 || rows[0].cwd != testHome+"/work/beacon" || rows[0].count != 2 || rows[0].latest != "Draft the release notes" || rows[1].count != 1 {
		t.Fatalf("found folders = %+v", rows)
	}

	// A refresh searches again; clearing the search shows the folders.
	m.refresh()
	settle(t, m)
	if len(source.searchQueries) != 2 {
		t.Fatalf("a refresh did not search again: %+v", source.searchQueries)
	}
	m.sessions.query = "release notes"
	m.clearSearch()
	if m.sessions.searched != "" || m.sessions.found != nil || m.sessions.query != "" {
		t.Fatalf("cleared search = %q, %v, %q", m.sessions.searched, m.sessions.found, m.sessions.query)
	}
}

func TestSessionsSearchRunsOnceForTheLastTextTyped(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageSessions)

	m.sessions.query = "rel"
	m.typedQuery()
	m.sessions.query = "release "
	m.typedQuery()
	m.typedQuery()
	settle(t, m)
	if want := []agents.SearchQuery{{Text: "release", Limit: sessionsSearched, Snippets: true}}; !reflect.DeepEqual(source.searchQueries, want) {
		t.Fatalf("search queries = %+v, want %+v", source.searchQueries, want)
	}

	// Spaces alone end the search at once.
	m.sessions.query = "  "
	m.typedQuery()
	if m.sessions.searched != "" || len(source.searchQueries) != 1 {
		t.Fatalf("blank query searched %q (%d searches)", m.sessions.searched, len(source.searchQueries))
	}
}

func TestSessionsResumeAsksTheMainWindowAndRecordsOnlyTheAgent(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageSessions)

	m.resume(sessionOf(t, "a-1"))
	want := Resume{PluginID: testPlugin, AgentID: "alpha", SessionID: "a-1", Cwd: testHome + "/work/atlas"}
	if len(log.resumes) != 1 || !reflect.DeepEqual(log.resumes[0], want) {
		t.Fatalf("resumes = %+v, want %+v", log.resumes, want)
	}
	wantActions(t, log, "aiWindow.sessions.resume")

	m.opts.Resume = nil
	m.resume(sessionOf(t, "a-2"))
	if len(log.resumes) != 1 {
		t.Fatal("a window without Resume resumed a session")
	}
}

func TestSessionsRequestsShowTheSessionOverAllTime(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageSessions)

	m.sessionRequests(sessionOf(t, "a-2"))
	settle(t, m)
	if m.page != PageUsage || m.usage.tab != usageRequests || m.usage.period != periodAll {
		t.Fatalf("page %d, tab %d, period %d", m.page, m.usage.tab, m.usage.period)
	}
	// The page of the session's requests, and its latest requests for the context curve.
	if want := []agents.CallsQuery{
		{Agents: []string{alphaKey}, SessionID: "a-2", Limit: requestsPage, Previews: true},
		{Agents: []string{alphaKey}, SessionID: "a-2", Limit: agents.MaxCallsPage},
	}; !reflect.DeepEqual(source.callsQueries, want) {
		t.Fatalf("calls queries = %+v, want %+v", source.callsQueries, want)
	}
	stats := source.statsQueries[len(source.statsQueries)-1]
	// The totals are one overview snapshot of the session, like the Overview's: Core's own sums.
	if stats.Overview == nil || stats.GroupBy != "day" || stats.SessionID != "a-2" || stats.SinceMs != 0 || !reflect.DeepEqual(stats.Agents, []string{alphaKey}) {
		t.Fatalf("stats query = %+v", stats)
	}
	if r := m.usage.requests; r.list.Total != 4 || r.calls != 4 || r.session == nil || r.session.title != "Fix the flaky watcher test" {
		t.Fatalf("requests = %d listed, %d summed, filter %+v", r.list.Total, r.calls, r.session)
	}
}

func TestSessionsFailureKeepsTheLastAnswerAndLogsItsCode(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageSessions)

	source.fail["ListPage"] = &core.Error{Command: "agentSessions.list", Code: core.CodeProcessFailed, Message: "private detail"}
	m.refresh()
	settle(t, m)
	if m.sessions.err != string(core.CodeProcessFailed) || !m.sessions.answered || len(m.sessions.folders) != 4 {
		t.Fatalf("after a failure: err %q, answered %v, %d folders", m.sessions.err, m.sessions.answered, len(m.sessions.folders))
	}
	if len(log.failures) == 0 {
		t.Fatal("the failure was not logged")
	}
	for _, failure := range log.failures {
		if failure != [2]string{"agentSessions.list", string(core.CodeProcessFailed)} {
			t.Fatalf("logged failure = %v", failure)
		}
	}
}

// Usage.

func TestUsagePeriodsStartOnTheLocalCalendar(t *testing.T) {
	zone := testNow.Location()
	for _, test := range []struct {
		period usagePeriod
		want   time.Time
	}{
		{periodToday, time.Date(2026, 11, 29, 0, 0, 0, 0, zone)},
		{period24h, time.Date(2026, 11, 28, 15, 0, 0, 0, zone)},
		{period7d, time.Date(2026, 11, 23, 0, 0, 0, 0, zone)},
		{period30d, time.Date(2026, 10, 31, 0, 0, 0, 0, zone)},
	} {
		if got := since(test.period, testNow); got != test.want.UnixMilli() {
			t.Errorf("since(%d) = %v, want %v", test.period, time.UnixMilli(got).In(zone), test.want)
		}
	}
	if got := since(periodAll, testNow); got != 0 {
		t.Errorf("since(all) = %d", got)
	}
	if got := utcOffset(testNow); got != 8*3600 {
		t.Errorf("utcOffset = %d", got)
	}
}

// dayNumber is the day number a bar of the chart has for a calendar date: the days since 1970.
func dayNumber(year int, month time.Month, day int) float32 {
	return float32(time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

// slotDate is the date of a bar of days, as month-day.
func slotDate(s slot) string {
	return time.Unix(int64(s.x)*86400, 0).UTC().Format("01-02")
}

func TestUsageOverviewSumsTheLastSevenDaysByModelAndDay(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)

	from := since(period7d, testNow)
	var groups []string
	for _, query := range source.overviewReads() {
		if query.SinceMs != from || query.UTCOffsetSeconds != 8*3600 || !query.Detail {
			t.Fatalf("stats query = %+v", query)
		}
		groups = append(groups, query.GroupBy)
	}
	if !reflect.DeepEqual(groups, []string{"day"}) {
		t.Fatalf("stats groups = %v", groups)
	}
	if split := source.overviewReads()[0].SplitBy; split != "model" {
		t.Fatalf("the days were split by %q", split)
	}
	o := m.usage.overview
	calls, failed := callsSince(from)
	if o.calls != calls || o.failed != failed || failed != 1 || !o.priced || o.cost <= 0 || o.hourly || o.since != from {
		t.Fatalf("overview = %d calls, %d failed, priced %v, cost %v, hourly %v", o.calls, o.failed, o.priced, o.cost, o.hourly)
	}
	// The model with the most tokens comes first.
	if len(o.groups) != 2 || sums(o.groups[0].summary.Tokens).total() < sums(o.groups[1].summary.Tokens).total() {
		t.Fatalf("groups = %+v", o.groups)
	}
	if len(o.limits) != 1 {
		t.Fatalf("limits %+v", o.limits)
	}
	if s, f := o.total.Speed, o.total.FirstToken; s == nil || s.Calls == 0 || f == nil || f.Calls == 0 || f.AverageMs < 600 {
		t.Fatalf("speed %+v, first token %+v", s, f)
	}

	var days, empty []string
	for _, bar := range o.slots {
		days = append(days, slotDate(bar))
		if len(bar.groups) == 0 {
			empty = append(empty, slotDate(bar))
		}
	}
	if len(o.slots) != 7 || days[0] != "11-23" || days[6] != "11-29" || !reflect.DeepEqual(empty, []string{"11-24", "11-26", "11-27"}) {
		t.Fatalf("bars = %v, empty %v", days, empty)
	}

	// Showing the page again reads nothing; a refresh reads again.
	before := len(source.overviewReads())
	m.show(PageUsage)
	settle(t, m)
	if len(source.overviewReads()) != before {
		t.Fatal("showing the page again read again")
	}
	m.refresh()
	settle(t, m)
	if len(source.overviewReads()) != before+1 {
		t.Fatalf("a refresh made %d stats queries", len(source.overviewReads())-before)
	}
}

func TestUsageTodayReadsTheHours(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)

	before := len(source.overviewReads())
	m.setPeriod(periodToday)
	settle(t, m)
	from := since(periodToday, testNow)
	var groups []string
	for _, query := range source.overviewReads()[before:] {
		if query.SinceMs != from {
			t.Fatalf("stats query = %+v", query)
		}
		groups = append(groups, query.GroupBy)
	}
	if !reflect.DeepEqual(groups, []string{"hour"}) {
		t.Fatalf("stats groups = %v", groups)
	}
	calls, _ := callsSince(from)
	// Midnight to the hour of 15:00 is sixteen bars, each an hour of the wall clock.
	if o := m.usage.overview; !o.hourly || len(o.slots) != 16 || o.calls != calls {
		t.Fatalf("today = hourly %v, %d bars, %d calls (want %d)", o.hourly, len(o.slots), o.calls, calls)
	}
}

func TestUsagePeriodChangedDuringAReadShowsTheNewPeriod(t *testing.T) {
	source := newFakeSource()
	gate := make(chan struct{})
	source.hold["Stats"] = gate
	log := &hostLog{}
	m := newModel(testOptions(source, log), PageUsage, nil)
	released := false
	release := func() {
		if !released {
			released = true
			close(gate)
		}
	}
	t.Cleanup(func() {
		release()
		m.close()
		m.running.Wait()
	})

	// The seven days' read is held while the user picks today, so its answer comes last.
	m.start()
	m.setPeriod(periodToday)
	release()
	settle(t, m)
	o := m.usage.overview
	if o.since != since(periodToday, testNow) || !o.hourly || o.loading || !o.loaded {
		t.Fatalf("overview is for since %v, hourly %v, loading %v, loaded %v", time.UnixMilli(o.since).In(testNow.Location()), o.hourly, o.loading, o.loaded)
	}
	calls, _ := callsSince(since(periodToday, testNow))
	if o.calls != calls {
		t.Fatalf("overview counts %d calls, want today's %d", o.calls, calls)
	}
}

func TestUsageRequestsPageAndFilter(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	from := since(period7d, testNow)
	calls, _ := callsSince(from)

	m.showUsageTab(usageRequests)
	settle(t, m)
	if want := []agents.CallsQuery{{SinceMs: from, Limit: requestsPage, Previews: true}}; !reflect.DeepEqual(source.callsQueries, want) {
		t.Fatalf("calls queries = %+v, want %+v", source.callsQueries, want)
	}
	r := m.usage.requests
	if r.list.Total != calls || len(r.list.Calls) != int(calls) || r.calls != calls {
		t.Fatalf("requests = %d total, %d rows, %d summed (want %d)", r.list.Total, len(r.list.Calls), r.calls, calls)
	}

	m.showRequests(true, nil)
	settle(t, m)
	last := source.callsQueries[len(source.callsQueries)-1]
	if last.Failed == nil || !*last.Failed || last.Offset != 0 {
		t.Fatalf("failed-only query = %+v", last)
	}
	if rows := m.usage.requests.list.Calls; len(rows) != 1 || rows[0].Call.ErrorCategory != "rateLimited" {
		t.Fatalf("failed requests = %+v", rows)
	}

	for _, test := range []struct{ asked, want int }{{-5, 0}, {200, 200}, {maxRequestsOffset + 100, maxRequestsOffset}} {
		m.pageRequests(test.asked)
		settle(t, m)
		if got := source.callsQueries[len(source.callsQueries)-1].Offset; got != test.want {
			t.Fatalf("page at %d read offset %d, want %d", test.asked, got, test.want)
		}
	}
}

func TestUsageSessionsSumEachSessionWithItsTitle(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	from := since(period7d, testNow)

	m.showUsageTab(usageSessions)
	settle(t, m)
	stats := source.statsQueries[len(source.statsQueries)-1]
	if stats.GroupBy != "session" || stats.SinceMs != from {
		t.Fatalf("stats query = %+v", stats)
	}
	list := source.listQueries[len(source.listQueries)-1]
	if !list.Titles || len(list.SessionIDs) != 5 || list.Limit != 5 {
		t.Fatalf("list query = %+v", list)
	}
	s := m.usage.sessions
	if len(s.rows) != 5 || s.rows[0].Key.SessionID != "a-1" || s.rows[1].Key.SessionID != "b-1" || !s.priced {
		t.Fatalf("session rows = %+v", s.rows)
	}
	if got := s.sessions[sessionRef{betaKey, "b-1"}]; got.Title != "Draft the release notes" {
		t.Fatalf("session b-1 = %+v", got)
	}
}

func TestUsageWeeksPastSixtyDays(t *testing.T) {
	split := agents.GroupKey{Kind: "model", Model: "m"}
	id := groupID(split)
	day := func(date string, calls uint64, input, output uint64) agents.Summary {
		return agents.Summary{Key: agents.GroupKey{Kind: "day", Date: date}, Split: &split, Calls: calls, Tokens: agents.Tokens{Input: input, Output: output}}
	}
	rows := []agents.Summary{day("2026-08-31", 2, 100, 10), day("2026-09-02", 1, 50, 5), day("2026-11-29", 3, 30, 3)}
	from := time.Date(2026, 8, 31, 0, 0, 0, 0, testNow.Location()).UnixMilli()
	bars := layoutSlots(rows, false, from, 0, testNow, 8*3600)
	var tokens uint64
	for i, bar := range bars {
		if !bar.week {
			t.Fatalf("bar %d = %+v", i, bar)
		}
		tokens += sums(bar.groups[id].Tokens).total()
	}
	first, last := bars[0], bars[len(bars)-1]
	if first.x != dayNumber(2026, time.August, 31) || first.groups[id].Tokens.Input != 150 || first.groups[id].Tokens.Output != 15 {
		t.Fatalf("first week = %+v", first)
	}
	if last.x != dayNumber(2026, time.November, 23) || last.groups[id].Tokens.Input != 30 || tokens != 198 || len(bars[1].groups) != 0 {
		t.Fatalf("last week = %+v, %d tokens, second week %+v", last, tokens, bars[1])
	}
}

// Library.

func TestLibraryKeepsTheDraftTheUserEditsWhenItReadsAgain(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library
	if source.reads != 1 || l.dirty() || len(l.draft.sets) != 2 || !l.draft.sets[0].On || l.draft.sets[1].On {
		t.Fatalf("after the first read: %d reads, dirty %v, %d sets", source.reads, l.dirty(), len(l.draft.sets))
	}
	if len(source.statsQueries) != 0 || len(source.listQueries) != 0 {
		t.Fatal("the Library page read other pages")
	}

	l.draft.sets[0].Text = "Edited."
	m.refresh()
	settle(t, m)
	if source.reads != 2 || l.draft.sets[0].Text != "Edited." || !l.dirty() {
		t.Fatalf("a read dropped the edit: %q, dirty %v", l.draft.sets[0].Text, l.dirty())
	}

	m.discardInstructions()
	if l.dirty() || l.draft.sets[0].Text == "Edited." {
		t.Fatal("discard kept the edit")
	}
}

// A save sends the draft and writes no file of its own: Core writes the block of each agent that
// follows the library and answers what it did, which the Instructions tab lists. Beta's block was
// edited outside Lithe, so Core skips it with the reason.
func TestLibrarySaveInstructionsShowsWhatCoreDidToEachFile(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)
	l := &m.library

	l.draft.sets[0].Text = "Write the test first."
	l.draft.agent(betaKey).Enabled = true // Beta's block holds text Lithe did not write.
	m.saveInstructions()
	if !l.saving {
		t.Fatal("save did not start")
	}
	settle(t, m)
	if len(source.saves) != 1 || source.saves[0].revision != "rev-1" {
		t.Fatalf("saves = %+v", source.saves)
	}
	saved := source.saves[0].library.Instructions
	if saved.Sets[0].Text != "Write the test first." || !saved.Agents[betaKey].Enabled || !saved.Agents[alphaKey].Enabled {
		t.Fatalf("saved instructions = %+v", saved)
	}
	if !reflect.DeepEqual(source.saves[0].library.MCPServers, testLibrary().Library.MCPServers) {
		t.Fatal("saving the instructions changed the servers")
	}
	// The window does not write the files: it asked for no change of an agent's file.
	wantChanges(t, source)
	wantActions(t, log, "aiWindow.library.instructions.save")
	want := []agents.InstructionSync{
		{Agent: alphaKey, Result: agents.SyncUnchanged},
		{Agent: betaKey, Result: agents.SyncSkipped, Reason: "agentLibrary.otherInstructions"},
	}
	if !slices.Equal(l.synced, want) {
		t.Fatalf("synced = %+v, want %+v", l.synced, want)
	}
	// A skipped file is an answer, not a failure: nothing is logged or shown over the page.
	if l.saving || l.dirty() || l.view.Revision != "rev-2" || l.notice != "" || len(log.failures) != 0 {
		t.Fatalf("after the save: saving %v, dirty %v, revision %q, notice %q, failures %v", l.saving, l.dirty(), l.view.Revision, l.notice, log.failures)
	}

	// Nothing changed: Save does nothing.
	m.saveInstructions()
	settle(t, m)
	if len(source.saves) != 1 {
		t.Fatal("a save without changes wrote the library")
	}

	// The list is put away, and the next save replaces it.
	m.dismissSynced()
	if len(l.synced) != 0 {
		t.Fatalf("synced after dismissing = %+v", l.synced)
	}
}

// A file Core could not write is a failure the user is told of: the answer holds its refusal code,
// which goes to the host's log by code alone, and the library stays saved.
func TestLibrarySaveInstructionsLogsTheFilesCoreCouldNotWrite(t *testing.T) {
	source := newFakeSource()
	source.syncs = []agents.InstructionSync{
		{Agent: alphaKey, Result: agents.SyncFailed, Reason: "agentLibrary.unreadable"},
		{Agent: betaKey, Result: agents.SyncWritten},
		{Agent: gammaKey, Result: agents.SyncSkipped, Reason: "agentLibrary.notGranted"},
	}
	m, log := startedModel(t, source, PageLibrary)
	l := &m.library

	l.draft.sets[1].On = true
	m.saveInstructions()
	settle(t, m)
	if l.dirty() || l.view.Revision != "rev-2" || len(l.synced) != 3 {
		t.Fatalf("after the save: dirty %v, revision %q, synced %+v", l.dirty(), l.view.Revision, l.synced)
	}
	if want := [][2]string{{"agentLibrary.instructions.write", "agentLibrary.unreadable"}}; !reflect.DeepEqual(log.failures, want) {
		t.Fatalf("failures = %v, want %v", log.failures, want)
	}
}

// Every set has its own switch and the agents it applies to; a draft saves both, and the order the
// agents were ticked in is not a change.
func TestLibraryInstructionSetsKeepTheirSwitchAndAgents(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library
	if reads := l.view.Library.Instructions.Sets; !reads[0].On || len(reads[0].Agents) != 0 || reads[1].On || !slices.Equal(reads[1].Agents, []string{alphaKey}) {
		t.Fatalf("sets as read = %+v", reads)
	}

	// Taking the one agent out leaves none, which is every agent; ticking two keeps them in order.
	m.toggleSetAgent("set-2", alphaKey)
	if len(l.draft.sets[1].Agents) != 0 || !l.dirty() {
		t.Fatalf("set-2's agents = %v, dirty %v", l.draft.sets[1].Agents, l.dirty())
	}
	m.toggleSetAgent("set-2", betaKey)
	m.toggleSetAgent("set-2", alphaKey)
	if got := l.draft.instructions().Sets[1].Agents; !slices.Equal(got, []string{alphaKey, betaKey}) {
		t.Fatalf("saved agents = %v", got)
	}
	m.applyToAllAgents("set-2")
	m.toggleSetAgent("set-2", alphaKey)
	if l.dirty() {
		t.Fatal("going back to the saved agents is still a change")
	}
	l.draft.sets[1].Agents = []string{alphaKey}
	l.draft.sets[0].On = false
	l.draft.sets[1].On = true
	m.saveInstructions()
	settle(t, m)
	saved := source.saves[0].library.Instructions.Sets
	if saved[0].On || !saved[1].On || !slices.Equal(saved[1].Agents, []string{alphaKey}) || len(saved[0].Agents) != 0 {
		t.Fatalf("saved sets = %+v", saved)
	}
}

func TestLibraryInstructionSets(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library

	// A new set is on for every agent.
	m.newSet()
	if set := l.draft.sets[2]; len(l.draft.sets) != 3 || set.ID != "set-3" || set.Name != "Instructions 3" || !set.On || len(set.Agents) != 0 || l.openSet != "set-3" {
		t.Fatalf("new set = %+v, open %q", l.draft.sets[2], l.openSet)
	}
	m.removeSet("set-1")
	if len(l.draft.sets) != 2 || l.draft.sets[0].ID != "set-2" || l.openSet != "" {
		t.Fatalf("after removing a set: %d sets", len(l.draft.sets))
	}

	// A name of spaces keeps the draft from being saved.
	l.draft.sets[0].Name = "   "
	m.saveInstructions()
	settle(t, m)
	if l.problem != "desktop.aiWindow.library.problem.name" || len(source.saves) != 0 {
		t.Fatalf("problem %q, %d saves", l.problem, len(source.saves))
	}
}

func TestLibraryRenamedServerMovesInTheAgentsThatHaveIt(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)
	l := &m.library

	m.openServer("docs-search")
	if d := l.server; !d.open || d.command != "npx" || d.args != "-y\ndocs-search-server" || d.transport != 0 {
		t.Fatalf("server dialog = %+v", d)
	}
	l.server.name = "docs"
	m.saveServer()
	if l.server.open || !l.busy("server:docs-search") || !l.busy("server:docs") {
		t.Fatalf("while saving: dialog open %v, busy %v", l.server.open, l.pending)
	}
	settle(t, m)
	if len(source.saves) != 1 {
		t.Fatalf("saves = %+v", source.saves)
	}
	servers := source.saves[0].library.MCPServers
	if len(servers) != 2 || servers[0].Name != "docs" || !reflect.DeepEqual(servers[0].Args, []string{"-y", "docs-search-server"}) {
		t.Fatalf("saved servers = %+v", servers)
	}
	wantChanges(t, source,
		appliedChange{alphaKey, agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: "docs-search"}},
		appliedChange{alphaKey, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs"}},
	)
	wantActions(t, log, "aiWindow.library.mcpServers.save")
	if len(l.pending) != 0 {
		t.Fatalf("still busy: %v", l.pending)
	}
}

func TestLibraryServerDialogSaysWhatIsWrong(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library

	for _, test := range []struct {
		name               string
		transport          int
		command, args, url string
		want               string
	}{
		{name: "", transport: 0, command: "run", want: "desktop.aiWindow.library.problem.name"},
		{name: " padded", transport: 0, command: "run", want: "desktop.aiWindow.library.problem.name"},
		{name: "local", transport: 0, command: "  ", want: "desktop.aiWindow.library.problem.command"},
		{name: "issue-tracker", transport: 1, url: "https://mcp.example.test/new", want: "desktop.aiWindow.library.problem.nameTaken"},
		{name: "remote", transport: 2, url: "ftp://mcp.example.test", want: "desktop.aiWindow.library.problem.url"},
		{name: "nul", transport: 0, command: "run", args: "a\x00b", want: "desktop.aiWindow.library.problem.tooLong"},
	} {
		m.openServer("")
		l.server.name, l.server.transport, l.server.command, l.server.args, l.server.url = test.name, test.transport, test.command, test.args, test.url
		m.saveServer()
		if l.server.problem != test.want || !l.server.open {
			t.Fatalf("server %q: problem %q, want %q (open %v)", test.name, l.server.problem, test.want, l.server.open)
		}
	}
	settle(t, m)
	if len(source.saves) != 0 {
		t.Fatalf("an invalid server was saved: %+v", source.saves)
	}

	// A new server's arguments drop blank lines and keep their spaces.
	m.openServer("")
	l.server.name, l.server.command, l.server.args = "local", " run-server ", "--port 1\n\n  \r\n --flag\r"
	m.saveServer()
	settle(t, m)
	server := source.saves[0].library.MCPServers[2]
	if server.Command != "run-server" || !reflect.DeepEqual(server.Args, []string{"--port 1", " --flag"}) {
		t.Fatalf("saved server = %+v", server)
	}
	wantChanges(t, source)
}

func TestLibraryRemoveAndBringInServers(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)

	m.removeServer("docs-search")
	settle(t, m)
	wantChanges(t, source, appliedChange{alphaKey, agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: "docs-search"}})
	if servers := source.saves[0].library.MCPServers; len(servers) != 1 || servers[0].Name != "issue-tracker" {
		t.Fatalf("saved servers = %+v", servers)
	}

	// Core copies the agent's server into the library, values included, at the revision the save
	// before it left.
	m.bringServer(betaKey, "notes")
	settle(t, m)
	wantChanges(t, source,
		appliedChange{alphaKey, agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: "docs-search"}},
		appliedChange{betaKey, agents.LibraryChange{Category: "mcpServers", Op: "import", Name: "notes", Revision: "rev-2"}},
	)
	servers := source.library.Library.MCPServers
	if len(servers) != 2 || servers[1].Name != "notes" || servers[1].Command != "notes-mcp" || !reflect.DeepEqual(servers[1].Args, []string{"--read-only"}) {
		t.Fatalf("brought in = %+v", servers)
	}
	wantActions(t, log,
		"aiWindow.library.mcpServers.remove",
		"aiWindow.library.mcpServers.bringIn",
	)
}

func TestLibraryEditedHookReplacesTheOldOneInTheAgentsThatRunIt(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)
	l := &m.library

	m.openHook("hook-1")
	if d := l.hook; d.event != "PostToolUse" || d.matcher != "Edit|Write" || d.command != "make fmt" || d.timeout != "30" {
		t.Fatalf("hook dialog = %+v", d)
	}
	l.hook.command = "make lint"
	m.saveHook()
	settle(t, m)
	wantChanges(t, source,
		appliedChange{alphaKey, removeHookChange("hook-1")},
		appliedChange{alphaKey, agents.LibraryChange{Category: "hooks", Op: "put", ID: "hook-1"}},
	)
	if hooks := source.saves[0].library.Hooks; len(hooks) != 1 || hooks[0].Command != "make lint" || hooks[0].ID != "hook-1" {
		t.Fatalf("saved hooks = %+v", hooks)
	}
	wantActions(t, log, "aiWindow.library.hooks.save")
}

func TestLibraryNewHook(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library

	for _, test := range []struct{ event, command, timeout, want string }{
		{"Bad Event", "notify", "", "desktop.aiWindow.library.problem.event"},
		{"Stop", "  ", "", "desktop.aiWindow.library.problem.hookCommand"},
		{"Stop", "notify", "0", "desktop.aiWindow.library.problem.timeout"},
		{"Stop", "notify", "86401", "desktop.aiWindow.library.problem.timeout"},
		{"Stop", "notify", "soon", "desktop.aiWindow.library.problem.timeout"},
	} {
		m.openHook("")
		l.hook.event, l.hook.command, l.hook.timeout = test.event, test.command, test.timeout
		m.saveHook()
		if l.hook.problem != test.want {
			t.Fatalf("hook %+v: problem %q, want %q", test, l.hook.problem, test.want)
		}
	}

	m.openHook("")
	l.hook.event, l.hook.command, l.hook.timeout = " Stop ", "notify done", "45"
	m.saveHook()
	settle(t, m)
	hooks := source.saves[0].library.Hooks
	if len(hooks) != 2 || !reflect.DeepEqual(hooks[1], agents.LibraryHook{ID: "hook-2", Event: "Stop", Command: "notify done", TimeoutSeconds: 45}) {
		t.Fatalf("saved hooks = %+v", hooks)
	}
	wantChanges(t, source)
}

func TestLibraryRemoveHookTakesItOutOfTheAgentsFirst(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)

	m.removeHook("hook-1")
	settle(t, m)
	wantChanges(t, source, appliedChange{alphaKey, removeHookChange("hook-1")})
	if hooks := source.saves[0].library.Hooks; hooks == nil || len(hooks) != 0 {
		t.Fatalf("saved hooks = %#v", hooks)
	}

	// A hook the library no longer has is not removed again.
	m.removeHook("hook-9")
	settle(t, m)
	if len(source.saves) != 1 {
		t.Fatal("removing an unknown hook saved the library")
	}
}

func TestLibrarySwitchesTurnItemsOnAndOffForOneAgent(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)

	m.toggleHook("hook-1", alphaKey, agents.ItemOn)
	m.toggleSkill("release-notes", betaKey, agents.ItemOff)
	m.toggleSkill("release-notes", alphaKey, agents.ItemOn)
	m.toggleHook("hook-1", betaKey, agents.ItemUnsupported)
	m.writeInstructions(betaKey, true)
	settle(t, m)

	got := map[string]agents.LibraryChange{}
	for _, change := range source.changes {
		got[change.agent+" "+change.change.Category+" "+change.change.Op] = change.change
	}
	want := map[string]agents.LibraryChange{
		alphaKey + " hooks remove":      removeHookChange("hook-1"),
		betaKey + " skills link":        {Category: "skills", Op: "link", Name: "release-notes"},
		alphaKey + " skills unlink":     {Category: "skills", Op: "unlink", Name: "release-notes"},
		betaKey + " instructions write": {Category: "instructions", Op: "write", Replace: true},
	}
	if len(source.changes) != 4 || !reflect.DeepEqual(got, want) {
		t.Fatalf("changes = %+v", source.changes)
	}
	wantActions(t, log, "aiWindow.library.apply", "aiWindow.library.apply", "aiWindow.library.apply", "aiWindow.library.apply")
}

func TestLibrarySkillsImportAndRemove(t *testing.T) {
	source := newFakeSource()
	source.imported = agents.SkillImported{Name: "local-notes", Files: 3, Skipped: 1}
	source.unlinked = 2
	m, log := startedModel(t, source, PageLibrary)

	m.importSkill(agents.SkillImport{Agent: alphaKey, Name: "local-notes"})
	if !m.library.busy("skill:local-notes") {
		t.Fatalf("busy = %v", m.library.pending)
	}
	settle(t, m)

	chosen := testHome + "/skills/triage"
	m.opts.ChooseDirectory = func(title string) (string, error) {
		if title == "" {
			t.Error("the directory panel has no title")
		}
		return chosen, nil
	}
	m.chooseSkill()
	settle(t, m)
	m.opts.ChooseDirectory = func(string) (string, error) { return "", nil }
	m.chooseSkill()
	settle(t, m)

	if want := []agents.SkillImport{{Agent: alphaKey, Name: "local-notes"}, {Directory: chosen}}; !reflect.DeepEqual(source.imports, want) {
		t.Fatalf("imports = %+v, want %+v", source.imports, want)
	}

	m.removeSkill("triage")
	settle(t, m)
	if !reflect.DeepEqual(source.removedSkills, []string{"triage"}) {
		t.Fatalf("removed skills = %v", source.removedSkills)
	}
	wantActions(t, log,
		"aiWindow.library.skills.import",
		"aiWindow.library.skills.import",
		"aiWindow.library.skills.remove",
	)
}

func TestLibraryFailedChangeShowsItsCodeAndKeepsTheDraft(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)
	l := &m.library

	source.fail["SaveLibrary"] = &core.Error{Command: "agentLibrary.save", Code: core.CodeInvalidRequest, Message: "revision changed"}
	l.draft.sets[0].Text = "Kept."
	m.saveInstructions()
	settle(t, m)
	if l.notice != string(core.CodeInvalidRequest) || l.saving || !l.dirty() || l.draft.sets[0].Text != "Kept." {
		t.Fatalf("after the failure: notice %q, saving %v, dirty %v", l.notice, l.saving, l.dirty())
	}
	if want := [][2]string{{"agentLibrary.save", string(core.CodeInvalidRequest)}}; !reflect.DeepEqual(log.failures, want) {
		t.Fatalf("failures = %v, want %v", log.failures, want)
	}
	wantChanges(t, source)
	wantActions(t, log)

	// The panel's failure shows too; a cancel shows nothing.
	m.opts.ChooseDirectory = func(string) (string, error) { return "", errors.New("panel failed") }
	m.chooseSkill()
	if l.notice != "unknown" {
		t.Fatalf("notice = %q", l.notice)
	}

	// A read that fails keeps the library last read.
	source.fail["ReadLibrary"] = &core.Error{Command: "agentLibrary.read", Code: core.CodePermissionDenied}
	m.refresh()
	settle(t, m)
	if l.err != string(core.CodePermissionDenied) || l.view.Revision != "rev-1" || !l.answered {
		t.Fatalf("after a failed read: err %q, revision %q", l.err, l.view.Revision)
	}
}

// The All button of a row puts the item in every agent that may take it and lacks it; once every
// one has it, it takes it out of all of them. A different item of the name and an agent that cannot
// take the item are left alone.
func TestLibraryAllPutsTheItemInEveryAgentOrTakesItOut(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)
	states := m.library.view.States

	// docs-search is on in Alpha and off in Beta: All puts it in Beta.
	servers := m.allChanges(categoryServers, "docs-search", states.MCPServers["docs-search"])
	if m.allOn(categoryServers, states.MCPServers["docs-search"]) || !reflect.DeepEqual(servers, []agentChange{
		{agent: betaKey, change: agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs-search"}},
	}) {
		t.Fatalf("All of docs-search = %+v", servers)
	}
	// issue-tracker differs in Beta: only Alpha takes it.
	if got := m.allChanges(categoryServers, "issue-tracker", states.MCPServers["issue-tracker"]); len(got) != 1 || got[0].agent != alphaKey {
		t.Fatalf("All of issue-tracker = %+v", got)
	}
	// hook-1 is on in Alpha and Beta cannot run its event: All takes it out of Alpha.
	hooks := m.allChanges(categoryHooks, "hook-1", states.Hooks["hook-1"])
	if !m.allOn(categoryHooks, states.Hooks["hook-1"]) || !reflect.DeepEqual(hooks, []agentChange{{alphaKey, removeHookChange("hook-1")}}) {
		t.Fatalf("All of hook-1 = %+v", hooks)
	}
	// triage is off in both: All links it into both.
	triage := m.library.view.Skills[1]
	skills := m.allChanges(categorySkills, triage.Name, triage.Agents)
	if len(skills) != 2 || skills[0].change.Op != "link" || skills[1].change.Op != "link" {
		t.Fatalf("All of triage = %+v", skills)
	}

	m.applyAll("triage", skills)
	settle(t, m)
	wantChanges(t, source, appliedChange{alphaKey, skills[0].change}, appliedChange{betaKey, skills[1].change})
	wantActions(t, log, "aiWindow.library.applyAll")
	if m.toaster.Len() != 1 {
		t.Fatalf("%d toasts after the change was written, want 1", m.toaster.Len())
	}
}

// The Agents page reads the requests of the last 30 days by agent, the library and the agents'
// providers; the Providers page reads the requests by provider and by model and provider, both
// split by agent, and not the providers again. Each reads once until it is refreshed.
func TestAgentsAndProvidersPagesReadThirtyDays(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageAgents)
	m.show(PageProviders)
	settle(t, m)
	m.show(PageAgents)
	m.show(PageProviders)
	settle(t, m)

	sinceMs := since(period30d, testNow)
	var groups []string
	for _, query := range source.statsQueries {
		if query.SinceMs != sinceMs {
			t.Fatalf("a page read from %d, want the last 30 days from %d", query.SinceMs, sinceMs)
		}
		groups = append(groups, query.GroupBy+"/"+query.SplitBy)
	}
	// The Providers page's two reads run side by side, in either order.
	slices.Sort(groups)
	if !slices.Equal(groups, []string{"agent/", "modelProvider/agent", "provider/agent"}) || source.reads != 1 || source.providerReads != 1 {
		t.Fatalf("stats queries by %v, %d library reads and %d provider reads", groups, source.reads, source.providerReads)
	}

	m.refresh()
	settle(t, m)
	if len(source.statsQueries) != 5 || source.providerReads != 2 {
		t.Fatalf("refresh made %d stats queries and %d provider reads in all, want 5 and 2", len(source.statsQueries), source.providerReads)
	}
}

// The model.

func TestModelReadsEachPageTheFirstTimeItShows(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	m.show(PageSessions)
	m.show(PageUsage)
	settle(t, m)
	m.show(PageLibrary)
	m.show(PageSessions)
	m.show(PageUsage)
	settle(t, m)
	// The Sessions page reads its sums by session once, and the Usage page its overview once and, to rank
	// its sessions, the sums by session over the same requests once. The calendar and the sums by folder
	// are counted apart.
	if source.reads != 1 || len(source.statsQueries) != 3 {
		t.Fatalf("%d library reads and %d stats queries", source.reads, len(source.statsQueries))
	}
	sessionLists := 0
	for _, query := range source.listQueries {
		if query.Cwd == "" && query.Limit == sessionsListed {
			sessionLists++
		}
	}
	if sessionLists != 1 {
		t.Fatalf("%d session lists", sessionLists)
	}
}

func TestModelErrorCodes(t *testing.T) {
	for _, test := range []struct {
		err  error
		want string
	}{
		{&core.Error{Code: core.CodeRuntimeMissing, Message: "private"}, "runtime_missing"},
		// Core names a refusal in the details of its error; the category alone would hide it.
		{&core.Error{Code: core.CodeInvalidRequest, Details: "agentProviders.overridden", Message: "private"}, "agentProviders.overridden"},
		{&core.Error{Code: core.CodeInvalidRequest, Details: "agentLibrary.fileChanged"}, "agentLibrary.fileChanged"},
		// Details of any other shape are diagnostics and stay out.
		{&core.Error{Code: core.CodeProcessFailed, Details: "exit status 2: /home/tester/.alpha"}, "process_failed"},
		{fmt.Errorf("read: %w", context.DeadlineExceeded), "timeout"},
		{errors.New("private detail"), "unknown"},
	} {
		if got := errorCode(test.err); got != test.want {
			t.Errorf("errorCode(%v) = %q, want %q", test.err, got, test.want)
		}
	}

	log := &hostLog{}
	m := newModel(testOptions(newFakeSource(), log), PageUsage, nil)
	defer m.close()
	m.failed("agentSessions.stats", context.Canceled)
	if len(log.failures) != 0 {
		t.Fatalf("a canceled call was logged: %v", log.failures)
	}
}

func TestModelClosedDropsWhatWorkStillDelivers(t *testing.T) {
	source := newFakeSource()
	gate := make(chan struct{})
	source.hold["Stats"] = gate
	m := newModel(testOptions(source, &hostLog{}), PageUsage, nil)
	m.start()
	m.close()
	close(gate)
	settle(t, m)
	if m.usage.overview.answered {
		t.Fatal("a closed window applied an answer")
	}
}
