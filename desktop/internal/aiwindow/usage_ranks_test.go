package aiwindow

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

// summaryOf is a summary for the ranking tests: tokens in all, and a cost when priced.
func summaryOf(key agents.GroupKey, input, cacheRead uint64, cost *float64) agents.Summary {
	s := agents.Summary{Key: key, Calls: 1, Tokens: agents.Tokens{Input: input, CacheRead: cacheRead}, Cost: &agents.CostTotal{}}
	if cost != nil {
		s.Cost.USD, s.Cost.PricedCalls = *cost, 1
	} else {
		s.Cost.UnpricedCalls = 1
	}
	return s
}

func costOf(usd float64) *float64 { return &usd }

func TestRankProjectsPutsTheFolderWithMostTokensFirst(t *testing.T) {
	rows := []agents.Summary{
		summaryOf(agents.GroupKey{Cwd: "/b"}, 100, 0, nil),
		summaryOf(agents.GroupKey{Cwd: "/a"}, 100, 0, nil),
		summaryOf(agents.GroupKey{Cwd: "/c"}, 50, 900, nil),
	}
	cwds := func(excludeCache bool) []string {
		var out []string
		for _, s := range rankProjects(rows, excludeCache) {
			out = append(out, s.Key.Cwd)
		}
		return out
	}
	// With the cache's tokens the folder of cache reads leads, and folders that tie go by path.
	if got := cwds(false); !reflect.DeepEqual(got, []string{"/c", "/a", "/b"}) {
		t.Fatalf("with the cache: %v", got)
	}
	// Without them it has the fewest.
	if got := cwds(true); !reflect.DeepEqual(got, []string{"/a", "/b", "/c"}) {
		t.Fatalf("without the cache: %v", got)
	}
	// The answer the cache shares is not reordered.
	if rows[0].Key.Cwd != "/b" {
		t.Fatalf("the input was sorted in place: %v", rows)
	}
}

func TestRankSessionsGoByCostThenTokensForThoseWithNoPrice(t *testing.T) {
	session := func(id string, input uint64, cost *float64) agents.Summary {
		return summaryOf(agents.GroupKey{Agent: alphaKey, SessionID: id}, input, 0, cost)
	}
	rows := []agents.Summary{
		session("cheap", 9000, costOf(0.5)),
		session("none-big", 8000, nil),
		session("dear", 10, costOf(4)),
		session("none-small", 5, nil),
		session("tie-b", 100, costOf(2)),
		session("tie-a", 100, costOf(2)),
		session("tie-more", 300, costOf(2)),
	}
	ids := func(rows []agents.Summary) []string {
		var out []string
		for _, s := range rows {
			out = append(out, s.Key.SessionID)
		}
		return out
	}
	want := []string{"dear", "tie-more", "tie-a", "tie-b", "cheap", "none-big", "none-small"}
	if got := ids(rankSessions(rows, false)); !reflect.DeepEqual(got, want) {
		t.Fatalf("ranked %v, want %v", got, want)
	}
	// With no price at all every session is ranked by its tokens.
	for i := range rows {
		rows[i].Cost = &agents.CostTotal{UnpricedCalls: 1}
	}
	want = []string{"cheap", "none-big", "tie-more", "tie-a", "tie-b", "dear", "none-small"}
	if got := ids(rankSessions(rows, false)); !reflect.DeepEqual(got, want) {
		t.Fatalf("with no price ranked %v, want %v", got, want)
	}
}

// The Overview ranks the folders and the sessions over the requests it shows, from what Core sums by
// folder and by session, and the titles from the sessions the list records.
func TestOverviewRanksTheFoldersAndTheSessionsOfThePeriod(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	o := &m.usage.overview
	from := since(period7d, testNow)

	if !o.ranksOK {
		t.Fatal("the rankings were not read")
	}
	if len(source.rankQueries) != 1 || source.rankQueries[0].GroupBy != "cwd" || source.rankQueries[0].SinceMs != from || source.rankQueries[0].UntilMs != 0 {
		t.Fatalf("folder reads = %+v", source.rankQueries)
	}

	// Independent sums over the requests of the period.
	tokensOfFolder, costOfSession, tokensOfSession := map[string]uint64{}, map[string]float64{}, map[string]uint64{}
	for _, row := range source.calls {
		if row.Call.StartedAtMs < from {
			continue
		}
		used := value(row.Call.Tokens.Input) + value(row.Call.Tokens.Output) + value(row.Call.Tokens.CacheRead) + value(row.Call.Tokens.CacheWrite5m)
		tokensOfFolder[row.Cwd] += used
		tokensOfSession[row.Call.SessionID] += used
		if row.Cost != nil {
			costOfSession[row.Call.SessionID] += row.Cost.USD
		}
	}
	var folders []string
	for cwd := range tokensOfFolder {
		folders = append(folders, cwd)
	}
	sort.Slice(folders, func(i, j int) bool { return tokensOfFolder[folders[i]] > tokensOfFolder[folders[j]] })
	var got []string
	for _, s := range o.projects {
		got = append(got, s.Key.Cwd)
		if tokensOf(s, false) != tokensOfFolder[s.Key.Cwd] {
			t.Fatalf("folder %q has %d tokens, want %d", s.Key.Cwd, tokensOf(s, false), tokensOfFolder[s.Key.Cwd])
		}
	}
	if !reflect.DeepEqual(got, folders) {
		t.Fatalf("folders ranked %v, want %v", got, folders)
	}

	var sessions []string
	for id := range costOfSession {
		sessions = append(sessions, id)
	}
	sort.Slice(sessions, func(i, j int) bool { return costOfSession[sessions[i]] > costOfSession[sessions[j]] })
	got = got[:0]
	for _, s := range o.sessionRanks {
		got = append(got, s.Key.SessionID)
	}
	if !reflect.DeepEqual(got, sessions) {
		t.Fatalf("sessions ranked %v, want %v", got, sessions)
	}
	if title := o.titles[sessionRef{alphaKey, "a-1"}].Title; title != "Speed up the search index" {
		t.Fatalf("title of a-1 = %q", title)
	}
}

// The rankings follow the filter of the page, and the tokens as the page counts them without a read.
func TestOverviewRanksFollowTheFilterAndTheBasis(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	o := &m.usage.overview

	m.setFilter(usageFilter{providers: []string{"second-provider"}})
	settle(t, m)
	last := source.rankQueries[len(source.rankQueries)-1]
	if !reflect.DeepEqual(last.Providers, []string{"second-provider"}) {
		t.Fatalf("the filter did not reach the folders' read: %+v", last)
	}
	if len(o.projects) != 1 || o.projects[0].Key.Cwd != "/srv/shared/tools" || len(o.sessionRanks) != 1 || o.sessionRanks[0].Key.SessionID != "a-3" {
		t.Fatalf("under the filter: folders %+v, sessions %+v", o.projects, o.sessionRanks)
	}

	m.clearFilters()
	settle(t, m)
	reads := len(source.rankQueries)
	m.setExcludeCache(true)
	settle(t, m)
	if len(source.rankQueries) != reads {
		t.Fatalf("counting without the cache read the folders again: %d reads", len(source.rankQueries)-reads)
	}
	if !reflect.DeepEqual(o.projects, rankProjects(o.projects, true)) || !reflect.DeepEqual(o.sessionRanks, rankSessions(o.sessionRanks, true)) {
		t.Fatal("the rankings were not ordered again for the basis")
	}
}

// An answer of the rankings that follows an overview that is not the one shown any more is dropped.
func TestOverviewRanksOfAnOldOverviewAreDropped(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	o := &m.usage.overview
	o.projects, o.sessionRanks, o.ranksOK = nil, nil, false

	m.loadRanks(o.version-1, since(period7d, testNow), 0, testNow, usageFilter{}, false, period7d)
	settle(t, m)
	if o.ranksOK || o.projects != nil || o.sessionRanks != nil {
		t.Fatal("an answer for an older overview was shown")
	}
}

// A click on a folder narrows the page to the requests that ran in it by searching for its path, and
// the same click again shows them all.
func TestToggleProjectNarrowsBySearchingForTheFolder(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	u := &m.usage
	from := since(period7d, testNow)
	every, _ := callsSince(from)
	cwd := testHome + "/work/atlas"

	m.toggleProject(cwd)
	settle(t, m)
	want, _ := countCalls(from, 0, func(row agents.CallRow) bool { return strings.Contains(row.Cwd, cwd) })
	if u.filter.search != cwd || u.searchText != cwd || !u.projectOpen(cwd) || u.overview.calls != want || want == 0 || want >= every {
		t.Fatalf("search %q, text %q, open %v, %d requests (want %d of %d)", u.filter.search, u.searchText, u.projectOpen(cwd), u.overview.calls, want, every)
	}
	if u.projectOpen(testHome + "/work/beacon") {
		t.Fatal("another folder is shown as the one the page is narrowed to")
	}

	m.toggleProject(cwd)
	settle(t, m)
	if u.filter.search != "" || u.searchText != "" || u.projectOpen(cwd) || u.overview.calls != every {
		t.Fatalf("a second click left search %q and %d requests (want %d)", u.filter.search, u.overview.calls, every)
	}

	// Requests that ran in no folder have none to narrow to.
	reads := len(source.overviewReads())
	m.toggleProject("")
	settle(t, m)
	if u.filter.search != "" || len(source.overviewReads()) != reads {
		t.Fatalf("a click on no folder changed the page: search %q, %d reads", u.filter.search, len(source.overviewReads())-reads)
	}
}

// A click on a session shows it on the Sessions page through the page's own entries: its agent, its
// folder opened and its details.
func TestShowSessionLocatesItOnTheSessionsPage(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	ref := sessionRef{alphaKey, "a-1"}
	cwd := testHome + "/work/atlas"

	m.showSession(ref, cwd)
	settle(t, m)
	s := &m.sessions
	if m.page != PageSessions || s.agent != alphaKey || s.open[cwd] == nil || s.detail == nil || *s.detail != ref {
		t.Fatalf("page %v, agent %q, folder open %v, detail %+v", m.page, s.agent, s.open[cwd] != nil, s.detail)
	}

	// A second click on the same session leaves it shown: the details are not toggled off.
	m.show(PageUsage)
	m.showSession(ref, cwd)
	settle(t, m)
	if m.page != PageSessions || s.detail == nil || *s.detail != ref || s.open[cwd] == nil {
		t.Fatalf("the second click left page %v, detail %+v, folder open %v", m.page, s.detail, s.open[cwd] != nil)
	}

	// A session of no folder opens no folder.
	m.showSession(sessionRef{alphaKey, "a-4"}, "")
	settle(t, m)
	if s.detail == nil || s.detail.id != "a-4" || s.open[""] != nil {
		t.Fatalf("detail %+v, folder of none open %v", s.detail, s.open[""] != nil)
	}
}
