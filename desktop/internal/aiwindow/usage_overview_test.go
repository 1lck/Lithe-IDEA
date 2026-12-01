package aiwindow

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

// novDay is the local midnight of a day of November 2026, in the synthetic data's zone.
func novDay(day int) time.Time {
	return time.Date(2026, time.November, day, 0, 0, 0, 0, testNow.Location())
}

// countCalls counts the synthetic requests from sinceMs on, before untilMs when that is not 0,
// that keep says yes to, and the failed ones among them. It does not use the fake Core's own
// filters, so a test that compares the two checks the window and not the fake against itself.
func countCalls(sinceMs, untilMs int64, keep func(agents.CallRow) bool) (calls, failed uint64) {
	for _, row := range testCalls() {
		if row.Call.StartedAtMs < sinceMs || (untilMs != 0 && row.Call.StartedAtMs >= untilMs) || !keep(row) {
			continue
		}
		calls++
		if row.Failed() {
			failed++
		}
	}
	return calls, failed
}

func anyCall(agents.CallRow) bool { return true }

func TestUsageCustomRangeSumsTheDaysChosenBothIncluded(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	u := &m.usage

	// Choosing the custom period first offers the days the 7-day period had, and reads them
	// again: the cache keeps no answer for a range.
	before := len(source.statsQueries)
	m.setPeriod(periodCustom)
	settle(t, m)
	if !u.custom.equal(defaultRange(testNow)) || len(source.statsQueries) != before+3 {
		t.Fatalf("custom = %v..%v, %d reads", u.custom.from, u.custom.to, len(source.statsQueries)-before)
	}
	if _, kept := m.cache.overview.get(periodCustom, testNow); kept || m.plainOverview() {
		t.Fatalf("the cache kept a custom range (%v) or the overview is plain (%v)", kept, m.plainOverview())
	}

	// Three days, both ends included: the end of the range is the start of the day after.
	before = len(source.statsQueries)
	m.setCustomRange(novDay(24), novDay(26))
	settle(t, m)
	from, until := novDay(24).UnixMilli(), novDay(27).UnixMilli()
	for _, query := range source.statsQueries[before:] {
		if query.SinceMs != from || query.UntilMs != until || query.UTCOffsetSeconds != 8*3600 {
			t.Fatalf("stats query = %+v", query)
		}
	}
	calls, failed := countCalls(from, until, anyCall)
	o := u.overview
	if o.calls != calls || o.failed != failed || o.since != from || o.until != until || o.hourly {
		t.Fatalf("overview = %d calls (want %d), %d failed, since %d, until %d, hourly %v", o.calls, calls, o.failed, o.since, o.until, o.hourly)
	}
	var days []string
	for _, bar := range o.slots {
		days = append(days, slotDate(bar))
	}
	if !reflect.DeepEqual(days, []string{"11-24", "11-25", "11-26"}) {
		t.Fatalf("bars = %v", days)
	}

	// A range that runs backwards is the same range, and the same range reads nothing again.
	before = len(source.statsQueries)
	m.setCustomRange(novDay(26), novDay(24))
	settle(t, m)
	if len(source.statsQueries) != before {
		t.Fatalf("the same range, turned around, read %d times", len(source.statsQueries)-before)
	}

	// Nothing is recorded in the future: a range past today ends today, and runs on from now.
	m.setCustomRange(novDay(27), novDay(30).AddDate(0, 0, 5))
	settle(t, m)
	if u.custom.from != novDay(27) || u.custom.to != novDay(29) {
		t.Fatalf("custom = %v..%v", u.custom.from, u.custom.to)
	}
	if from, until := m.bounds(testNow); from != novDay(27).UnixMilli() || until != 0 {
		t.Fatalf("bounds = %d, %d", from, until)
	}
	m.setCustomRange(novDay(30), novDay(31))
	settle(t, m)
	if u.custom.from != novDay(29) || u.custom.to != novDay(29) {
		t.Fatalf("a range after today = %v..%v", u.custom.from, u.custom.to)
	}

	// Going back to a period of the cache shows what it kept, with no read.
	before = len(source.statsQueries)
	m.setPeriod(period7d)
	settle(t, m)
	calls, _ = callsSince(since(period7d, testNow))
	if len(source.statsQueries) != before || u.overview.calls != calls {
		t.Fatalf("back to 7 days: %d reads, %d calls (want %d)", len(source.statsQueries)-before, u.overview.calls, calls)
	}
}

func TestUsageCustomRangeOfTwoDaysHasABarForEachHour(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)

	m.setPeriod(periodCustom)
	settle(t, m)
	m.setCustomRange(novDay(28), novDay(29))
	settle(t, m)
	o := m.usage.overview
	if !o.hourly {
		t.Fatal("two days were not read by the hour")
	}
	// From the midnight of the 28th to the hour of 15:00 on the 29th.
	if len(o.slots) != 24+16 {
		t.Fatalf("%d bars", len(o.slots))
	}
	last := source.statsQueries[len(source.statsQueries)-1]
	if last.GroupBy != "hour" || last.SplitBy != "model" {
		t.Fatalf("series query = %+v", last)
	}
	calls, _ := countCalls(novDay(28).UnixMilli(), 0, anyCall)
	if o.calls != calls {
		t.Fatalf("overview counts %d calls, want %d", o.calls, calls)
	}

	// Three days are too many for hours.
	m.setCustomRange(novDay(27), novDay(29))
	settle(t, m)
	if m.usage.overview.hourly || len(m.usage.overview.slots) != 3 {
		t.Fatalf("three days = hourly %v, %d bars", m.usage.overview.hourly, len(m.usage.overview.slots))
	}
}

func TestUsageFilterNarrowsEveryReadOfTheOverview(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	from := since(period7d, testNow)
	every, _ := callsSince(from)

	before := len(source.statsQueries)
	m.setFilter(usageFilter{providers: []string{"second-provider"}, outcome: outcomeSucceeded, search: "  a-3 "})
	settle(t, m)
	queries := source.statsQueries[before:]
	if len(queries) != 3 {
		t.Fatalf("%d reads", len(queries))
	}
	for _, query := range queries {
		if !reflect.DeepEqual(query.Providers, []string{"second-provider"}) || query.Failed == nil || *query.Failed ||
			query.Search != "a-3" || len(query.Models) != 0 || len(query.Agents) != 0 || !query.Detail {
			t.Fatalf("stats query = %+v", query)
		}
	}
	want, _ := countCalls(from, 0, func(row agents.CallRow) bool { return row.Call.Provider == "second-provider" })
	o := m.usage.overview
	if o.calls != want || want == 0 || len(o.groups) != 1 || o.groups[0].key.Model != "test-model-small" {
		t.Fatalf("overview = %d calls (want %d), groups %+v", o.calls, want, o.groups)
	}
	// What the cache holds for the period is the plain answer, which this one must not replace.
	if entry, kept := m.cache.overview.get(period7d, testNow); !kept || entry.content.calls != every {
		t.Fatalf("the cache holds %v, %d calls (want %d)", kept, entry.content.calls, every)
	}

	// Agents, models and failures narrow the same way.
	for _, test := range []struct {
		name   string
		filter usageFilter
		keep   func(agents.CallRow) bool
	}{
		{"agent", usageFilter{agents: []string{betaKey}}, func(row agents.CallRow) bool { return row.Agent == betaKey }},
		{"model", usageFilter{models: []string{"test-model-large"}}, func(row agents.CallRow) bool { return row.Call.Model == "test-model-large" }},
		{"failed", usageFilter{outcome: outcomeFailed}, func(row agents.CallRow) bool { return row.Failed() }},
		{"succeeded", usageFilter{outcome: outcomeSucceeded}, func(row agents.CallRow) bool { return !row.Failed() }},
		{"nothing", usageFilter{providers: []string{"second-provider"}, outcome: outcomeFailed}, func(agents.CallRow) bool { return false }},
	} {
		m.setFilter(test.filter)
		settle(t, m)
		calls, failed := countCalls(from, 0, test.keep)
		if o := m.usage.overview; o.calls != calls || o.failed != failed {
			t.Fatalf("%s: %d calls, %d failed (want %d, %d)", test.name, o.calls, o.failed, calls, failed)
		}
	}
	if o := m.usage.overview; o.calls != 0 || len(o.groups) != 0 || len(o.slots) != 7 {
		t.Fatalf("a filter that keeps nothing = %d calls, %d groups, %d bars", o.calls, len(o.groups), len(o.slots))
	}

	// Clearing the filters shows the plain answer from the cache, with no read.
	before = len(source.statsQueries)
	m.clearFilters()
	settle(t, m)
	if !m.usage.filter.none() || len(source.statsQueries) != before || m.usage.overview.calls != every {
		t.Fatalf("after clearing: filter %+v, %d reads, %d calls (want %d)", m.usage.filter, len(source.statsQueries)-before, m.usage.overview.calls, every)
	}
}

func TestUsageSplitDividesTheGroupsAndTheBars(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)

	for _, test := range []struct {
		split  usageSplit
		name   string
		groups int
	}{
		{splitProvider, "provider", 2},
		{splitModelProvider, "modelProvider", 3},
		{splitAgent, "agent", 2},
	} {
		before := len(source.statsQueries)
		m.setSplit(test.split)
		settle(t, m)
		queries := source.statsQueries[before:]
		if len(queries) != 3 || queries[1].GroupBy != test.name || queries[2].GroupBy != "day" || queries[2].SplitBy != test.name {
			t.Fatalf("%s: stats queries = %+v", test.name, queries)
		}
		o := m.usage.overview
		if o.split != test.split || len(o.groups) != test.groups {
			t.Fatalf("%s: split %d, %d groups", test.name, o.split, len(o.groups))
		}
		// The bars add up to the list: every group's tokens over the days are the group's own.
		for _, group := range o.groups {
			var total uint64
			for _, bar := range o.slots {
				total += sums(bar.groups[group.id].Tokens).total()
			}
			if want := sums(group.summary.Tokens).total(); total != want || want == 0 {
				t.Fatalf("%s: group %q has %d tokens in the list and %d in the bars", test.name, group.id, want, total)
			}
		}
	}
	if id := groupID(agents.GroupKey{Provider: "second-provider"}); id != "\x00\x00second-provider" {
		t.Fatalf("group id of a provider = %q", id)
	}

	// The cache keeps the plain split only: the usual one comes back at once, from the cache.
	before := len(source.statsQueries)
	m.setSplit(splitModel)
	settle(t, m)
	calls, _ := callsSince(since(period7d, testNow))
	if len(source.statsQueries) != before || m.usage.overview.calls != calls || m.usage.overview.split != splitModel {
		t.Fatalf("back to models: %d reads, %d calls", len(source.statsQueries)-before, m.usage.overview.calls)
	}
}

func TestUsageSearchNarrowsOnceForTheLastTextTyped(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	u := &m.usage

	before := len(source.statsQueries)
	u.searchText = "sec"
	m.typedSearch()
	u.searchText = "second-provider "
	m.typedSearch()
	m.typedSearch()
	settle(t, m)
	queries := source.statsQueries[before:]
	if len(queries) != 3 || queries[0].Search != "second-provider" {
		t.Fatalf("stats queries = %+v", queries)
	}
	want, _ := countCalls(since(period7d, testNow), 0, func(row agents.CallRow) bool { return row.Call.Provider == "second-provider" })
	if u.filter.search != "second-provider" || u.overview.calls != want || want == 0 {
		t.Fatalf("search %q, %d calls (want %d)", u.filter.search, u.overview.calls, want)
	}

	// An emptied field shows every request again at once, from the cache.
	before = len(source.statsQueries)
	u.searchText = "  "
	m.typedSearch()
	settle(t, m)
	every, _ := callsSince(since(period7d, testNow))
	if !u.filter.none() || len(source.statsQueries) != before || u.overview.calls != every {
		t.Fatalf("emptied: filter %+v, %d reads, %d calls (want %d)", u.filter, len(source.statsQueries)-before, u.overview.calls, every)
	}

	// Clearing the filters empties the field with them.
	u.searchText, u.searchTyped = "x", "x"
	u.filter = usageFilter{models: []string{"test-model-large"}, search: "x"}
	m.clearFilters()
	settle(t, m)
	if u.searchText != "" || u.searchTyped != "" || !u.filter.none() {
		t.Fatalf("after clearing: text %q, typed %q, filter %+v", u.searchText, u.searchTyped, u.filter)
	}
}

func TestUsageFilterOptionsListTheModelsAndProvidersOfThePeriod(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)

	before := len(source.statsQueries)
	m.loadOptions()
	settle(t, m)
	last := source.statsQueries[len(source.statsQueries)-1]
	if len(source.statsQueries) != before+1 || last.GroupBy != "modelProvider" || last.SinceMs != since(period7d, testNow) {
		t.Fatalf("stats queries = %+v", source.statsQueries[before:])
	}
	f := m.usage.options
	if !reflect.DeepEqual(sorted(f.models), []string{"test-model-large", "test-model-small"}) ||
		!reflect.DeepEqual(sorted(f.providers), []string{"second-provider", "test-provider"}) {
		t.Fatalf("models %v, providers %v", f.models, f.providers)
	}

	// The menus open again and again; the names are read again only when the period changed.
	m.loadOptions()
	settle(t, m)
	if len(source.statsQueries) != before+1 {
		t.Fatal("a menu opened again read the names again")
	}
	m.setPeriod(period30d)
	settle(t, m)
	before = len(source.statsQueries)
	m.loadOptions()
	settle(t, m)
	if len(source.statsQueries) != before+1 {
		t.Fatalf("a new period read the names %d times", len(source.statsQueries)-before)
	}
}

func sorted(names []string) []string {
	out := slices.Clone(names)
	slices.Sort(out)
	return out
}

func TestUsageRefreshIntervalReadsTheShownTabByItself(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	u := &m.usage

	m.setRefreshInterval(time.Hour)
	if u.refreshEvery != time.Hour || u.stopRefresh == nil {
		t.Fatalf("interval %v, stop %v", u.refreshEvery, u.stopRefresh != nil)
	}
	// What a tick does: the shown tab reads again.
	before := len(source.statsQueries)
	m.autoRefresh()
	settle(t, m)
	if len(source.statsQueries) != before+3 {
		t.Fatalf("a tick made %d reads", len(source.statsQueries)-before)
	}
	// It does nothing on another page.
	m.page = PageSessions
	m.autoRefresh()
	settle(t, m)
	if len(source.statsQueries) != before+3 {
		t.Fatal("a tick read the Usage page while another page was shown")
	}
	m.page = PageUsage

	// Nor while a read of the tab is still running: two ticks make one read.
	gate := make(chan struct{})
	released := false
	release := func() {
		if !released {
			released = true
			close(gate)
		}
	}
	t.Cleanup(release)
	source.hold["Stats"] = gate
	before = len(source.statsQueries)
	m.autoRefresh()
	m.autoRefresh()
	release()
	settle(t, m)
	if len(source.statsQueries) != before+3 {
		t.Fatalf("two ticks during a read made %d reads", len(source.statsQueries)-before)
	}

	// Another interval replaces the timer, and 0 or less ends it.
	m.setRefreshInterval(30 * time.Second)
	if u.refreshEvery != 30*time.Second || u.stopRefresh == nil {
		t.Fatalf("replaced: interval %v", u.refreshEvery)
	}
	m.setRefreshInterval(-time.Second)
	if u.refreshEvery != 0 || u.stopRefresh != nil {
		t.Fatalf("ended: interval %v, stop %v", u.refreshEvery, u.stopRefresh != nil)
	}
	m.setRefreshInterval(0)
	if u.refreshEvery != 0 || u.stopRefresh != nil {
		t.Fatal("ending the timer twice left one")
	}
}

func TestUsageRefreshTimerWakesTheWindowAndReadsAgain(t *testing.T) {
	source := newFakeSource()
	woken := make(chan struct{}, 1)
	m := newModel(testOptions(source, &hostLog{}), PageUsage, func() {
		select {
		case woken <- struct{}{}:
		default:
		}
	})
	t.Cleanup(func() {
		m.setRefreshInterval(0)
		m.close()
		m.running.Wait()
	})
	m.start()
	settle(t, m)
	select {
	case <-woken:
	default:
	}

	before := len(source.statsQueries)
	m.setRefreshInterval(5 * time.Millisecond)
	// The tick posts to the window thread and wakes it, which is this goroutine: it applies what
	// was posted, and the read that starts is settled below.
	select {
	case <-woken:
	case <-time.After(5 * time.Second):
		t.Fatal("the refresh timer did not wake the window within 5s")
	}
	// The tick is applied while the timer still runs: a timer that has been stopped drops the tick
	// it had already posted.
	m.drain()
	m.setRefreshInterval(0)
	settle(t, m)
	if len(source.statsQueries) < before+3 {
		t.Fatalf("a tick made %d reads", len(source.statsQueries)-before)
	}
}

func TestUsageFilterValueHelpers(t *testing.T) {
	var none usageFilter
	if !none.none() || none.count() != 0 || none.failed() != nil {
		t.Fatalf("empty filter = %+v", none)
	}
	blank := usageFilter{search: "   "}
	if !blank.none() || blank.count() != 0 || blank.key() != none.key() {
		t.Fatal("a filter of spaces is not the empty one")
	}
	full := usageFilter{agents: []string{alphaKey}, models: []string{"m"}, providers: []string{"p"}, outcome: outcomeFailed, search: " word "}
	if full.none() || full.count() != 5 || full.failed() == nil || !*full.failed() {
		t.Fatalf("full filter = %+v", full)
	}
	if got := (usageFilter{outcome: outcomeSucceeded}).failed(); got == nil || *got {
		t.Fatalf("succeeded filter asks Core for failed = %v", got)
	}
	// Filters that differ in any part have keys that differ; the search's spaces do not count.
	keys := map[string]string{}
	for name, filter := range map[string]usageFilter{
		"none":     none,
		"agent":    {agents: []string{alphaKey}},
		"model":    {models: []string{"m"}},
		"provider": {providers: []string{"m"}},
		"failed":   {outcome: outcomeFailed},
		"ok":       {outcome: outcomeSucceeded},
		"search":   {search: "m"},
		// The one empty name (no provider, no model) is a filter, not the absence of one, and a
		// name holding the old separator is one name.
		"no provider":   {providers: []string{""}},
		"no model":      {models: []string{""}},
		"two empty":     {models: []string{"", ""}},
		"split names":   {models: []string{"a", "b"}},
		"joined names":  {models: []string{"a\x00b"}},
		"model, no one": {models: []string{"m"}, providers: []string{""}},
	} {
		if other, taken := keys[filter.key()]; taken {
			t.Fatalf("filters %q and %q have the same key", name, other)
		}
		keys[filter.key()] = name
	}
	if (usageFilter{search: " m "}).key() != (usageFilter{search: "m"}).key() {
		t.Fatal("the spaces around a search changed the key")
	}

	// A query takes at most what Core accepts, cut on a character.
	long := strings.Repeat("é", maxFilterBytes) // two bytes each
	names := make([]string, maxFilterNames+5)
	for i := range names {
		names[i] = long
	}
	var query agents.StatsQuery
	usageFilter{models: names, providers: []string{long}, search: long}.applyStats(&query)
	if len(query.Models) != maxFilterNames || len(query.Models[0]) != maxFilterBytes || len(query.Providers[0]) != maxFilterBytes || len(query.Search) != maxFilterBytes {
		t.Fatalf("clipped query: %d models of %d bytes", len(query.Models), len(query.Models[0]))
	}
	// "a" and then two-byte characters: the 256th byte is the second half of one, so the cut goes
	// back to the end of the one before.
	if got := clipText("a" + strings.Repeat("é", maxFilterBytes)); len(got) != maxFilterBytes-1 || !utf8.ValidString(got) {
		t.Fatalf("a cut through a character left %d bytes, valid %v", len(got), utf8.ValidString(got))
	}
	if clipNames(nil) != nil {
		t.Fatal("no names became some")
	}
	var calls agents.CallsQuery
	full.applyCalls(&calls)
	if !reflect.DeepEqual(calls.Agents, []string{alphaKey}) || calls.Failed == nil || calls.Search != "word" {
		t.Fatalf("calls query = %+v", calls)
	}

	// toggled never changes the slice it is given.
	base := []string{"a", "b", "c"}
	if got := toggled(base, "b"); !reflect.DeepEqual(got, []string{"a", "c"}) || !reflect.DeepEqual(base, []string{"a", "b", "c"}) {
		t.Fatalf("removed: %v, base %v", got, base)
	}
	if got := toggled(base, "d"); !reflect.DeepEqual(got, []string{"a", "b", "c", "d"}) || len(base) != 3 {
		t.Fatalf("added: %v, base %v", got, base)
	}

	// The menus list what was used most first, and the same amount by name.
	models, providers := optionNames([]agents.Summary{
		{Key: agents.GroupKey{Model: "small", Provider: "x"}, Tokens: agents.Tokens{Input: 10}},
		{Key: agents.GroupKey{Model: "large", Provider: "x"}, Tokens: agents.Tokens{Input: 90}},
		{Key: agents.GroupKey{Model: "other", Provider: "y"}, Tokens: agents.Tokens{Input: 10}},
	})
	if !reflect.DeepEqual(models, []string{"large", "other", "small"}) || !reflect.DeepEqual(providers, []string{"x", "y"}) {
		t.Fatalf("models %v, providers %v", models, providers)
	}
}

func TestUsageAddSummaryWeighsTheMediansAndAveragesByTheirCalls(t *testing.T) {
	a := agents.Summary{
		Calls: 1, FailedCalls: 1, CompactionCalls: 2,
		Tokens:     agents.Tokens{Input: 10, Output: 1, CacheRead: 5, CacheWrite5m: 2, CacheWrite1h: 3, Reasoning: 4},
		Cost:       &agents.CostTotal{USD: 1.5, PricedCalls: 1},
		Speed:      &agents.SpeedSummary{Calls: 1, MedianTokensPerSecond: 10},
		FirstToken: &agents.FirstTokenSummary{Calls: 1, AverageMs: 200},
	}
	b := agents.Summary{
		Calls:      3,
		Tokens:     agents.Tokens{Input: 30, Output: 3},
		Cost:       &agents.CostTotal{USD: 0.5, PricedCalls: 2, UnpricedCalls: 1},
		Speed:      &agents.SpeedSummary{Calls: 3, MedianTokensPerSecond: 30, LowerBound: true},
		FirstToken: &agents.FirstTokenSummary{Calls: 3, AverageMs: 600},
	}
	var sum agents.Summary
	addSummary(&sum, a)
	// The first one is copied, not shared: adding the second must leave the first as it was.
	addSummary(&sum, b)
	if sum.Calls != 4 || sum.FailedCalls != 1 || sum.CompactionCalls != 2 || sum.Tokens.Input != 40 || sum.Tokens.Output != 4 ||
		sums(sum.Tokens).cacheWrite != 5 || sum.Tokens.Reasoning != 4 {
		t.Fatalf("counts = %+v", sum)
	}
	if sum.Cost.USD != 2 || sum.Cost.PricedCalls != 3 || sum.Cost.UnpricedCalls != 1 {
		t.Fatalf("cost = %+v", sum.Cost)
	}
	if s := sum.Speed; s.Calls != 4 || s.MedianTokensPerSecond != 25 || !s.LowerBound {
		t.Fatalf("speed = %+v", s)
	}
	if f := sum.FirstToken; f.Calls != 4 || f.AverageMs != 500 {
		t.Fatalf("first token = %+v", f)
	}
	if a.Cost.USD != 1.5 || a.Speed.Calls != 1 || a.FirstToken.Calls != 1 {
		t.Fatal("adding changed what it added")
	}

	// A group with no measured speed adds none, and does not erase the other's.
	var onlyCost agents.Summary
	addSummary(&onlyCost, agents.Summary{Calls: 1, Cost: &agents.CostTotal{USD: 1, PricedCalls: 1}})
	addSummary(&onlyCost, a)
	if onlyCost.Speed == nil || onlyCost.Speed.MedianTokensPerSecond != 10 {
		t.Fatalf("speed after a group without one = %+v", onlyCost.Speed)
	}
}

func TestUsageMetricsLeaveAGapWhereNothingWasMeasured(t *testing.T) {
	priced := agents.Summary{
		Calls: 4, Tokens: agents.Tokens{Input: 100, Output: 20},
		Cost:       &agents.CostTotal{USD: 0.25, PricedCalls: 4},
		Speed:      &agents.SpeedSummary{Calls: 2, MedianTokensPerSecond: 42},
		FirstToken: &agents.FirstTokenSummary{Calls: 2, AverageMs: 800},
	}
	for _, test := range []struct {
		metric usageMetric
		want   float64
	}{{metricTokens, 120}, {metricCost, 0.25}, {metricRequests, 4}, {metricSpeed, 42}, {metricFirstToken, 800}} {
		if got, ok := test.metric.value(priced); !ok || got != test.want || float64(plotted(test.metric, priced)) != test.want {
			t.Errorf("metric %d = %v (%v), want %v", test.metric, got, ok, test.want)
		}
	}
	// A group with nothing: what adds up is zero, and what does not is a gap and not a zero speed.
	var empty agents.Summary
	for _, metric := range []usageMetric{metricTokens, metricRequests} {
		if got, ok := metric.value(empty); !ok || got != 0 {
			t.Errorf("metric %d of nothing = %v (%v)", metric, got, ok)
		}
	}
	unpriced := agents.Summary{Calls: 2, Cost: &agents.CostTotal{PricedCalls: 0, UnpricedCalls: 2}}
	for _, test := range []struct {
		metric usageMetric
		s      agents.Summary
		gap    bool
	}{
		{metricCost, unpriced, false},
		{metricCost, empty, false},
		{metricSpeed, empty, true},
		{metricSpeed, agents.Summary{Speed: &agents.SpeedSummary{}}, true},
		{metricFirstToken, empty, true},
		{metricFirstToken, agents.Summary{FirstToken: &agents.FirstTokenSummary{}}, true},
	} {
		if _, ok := test.metric.value(test.s); ok {
			t.Errorf("metric %d of %+v has a value", test.metric, test.s)
		}
		got := plotted(test.metric, test.s)
		if math.IsNaN(float64(got)) != test.gap || (!test.gap && got != 0) {
			t.Errorf("metric %d plots %v of nothing, want gap %v", test.metric, got, test.gap)
		}
		if test.metric.additive() == test.gap {
			t.Errorf("metric %d additive = %v", test.metric, test.metric.additive())
		}
	}
}

func TestUsageHourBarsStartOnTheWallClockHour(t *testing.T) {
	split := agents.GroupKey{Kind: "model", Model: "m"}
	id := groupID(split)
	zone := time.FixedZone("UTC+5:30", 5*3600+1800)
	now := time.Date(2026, 11, 29, 15, 20, 0, 0, zone)
	hour := func(h int) int64 { return time.Date(2026, 11, 29, h, 0, 0, 0, zone).UnixMilli() }
	rows := []agents.Summary{{Key: agents.GroupKey{Kind: "hour", StartMs: hour(10)}, Split: &split, Calls: 2}}
	offset := 5*3600 + 1800

	// From 10:20 to now at 15:20: the hours of 10 to 15, the first with what was recorded in it.
	from := time.Date(2026, 11, 29, 10, 20, 0, 0, zone).UnixMilli()
	bars := hourSlots(rows, from, 0, now, offset)
	if len(bars) != 6 || bars[0].groups[id].Calls != 2 || len(bars[1].groups) != 0 {
		t.Fatalf("%d bars, first %+v", len(bars), bars[0])
	}
	for i := 1; i < len(bars); i++ {
		if bars[i].x-bars[i-1].x != 1 {
			t.Fatalf("bar %d is %v after the one before", i, bars[i].x-bars[i-1].x)
		}
	}
	// The bar's number is its hour on the wall clock: 10:00 of the 29th is 10 hours into the day.
	if days := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC).Unix() / 86400; bars[0].x != float32(days*24+10) {
		t.Fatalf("first bar at %v, want %v", bars[0].x, days*24+10)
	}

	// A range that ended stops at its end, which is not included: 12:00 ends the hour of 11.
	bars = hourSlots(rows, from, hour(12), now, offset)
	if len(bars) != 2 {
		t.Fatalf("%d bars to 12:00", len(bars))
	}
	// A zone behind UTC counts hours the same way.
	west := time.FixedZone("UTC-5", -5*3600)
	bars = hourSlots(nil, time.Date(2026, 11, 29, 22, 30, 0, 0, west).UnixMilli(), 0, time.Date(2026, 11, 30, 1, 5, 0, 0, west), -5*3600)
	if len(bars) != 4 {
		t.Fatalf("%d bars across midnight", len(bars))
	}
}

func TestUsageDayBarsCoverTheRangeAndFillTheDaysBetween(t *testing.T) {
	split := agents.GroupKey{Kind: "model", Model: "m"}
	id := groupID(split)
	day := func(date string, calls uint64) agents.Summary {
		return agents.Summary{Key: agents.GroupKey{Kind: "day", Date: date}, Split: &split, Calls: calls}
	}
	rows := []agents.Summary{day("2026-11-25", 1), day("2026-11-28", 2)}

	// All time starts at the first day anything was recorded and runs to today.
	bars := daySlots(rows, 0, 0, testNow)
	var dates []string
	for _, bar := range bars {
		dates = append(dates, slotDate(bar))
	}
	if !reflect.DeepEqual(dates, []string{"11-25", "11-26", "11-27", "11-28", "11-29"}) || bars[3].groups[id].Calls != 2 || len(bars[1].groups) != 0 {
		t.Fatalf("all time = %v", dates)
	}
	// With nothing recorded the chart is today alone.
	if bars := daySlots(nil, 0, 0, testNow); len(bars) != 1 || slotDate(bars[0]) != "11-29" {
		t.Fatalf("nothing = %+v", bars)
	}
	// A range that ended stops with its last day: the end is the start of the day after it.
	bars = daySlots(rows, novDay(24).UnixMilli(), novDay(27).UnixMilli(), testNow)
	dates = nil
	for _, bar := range bars {
		dates = append(dates, slotDate(bar))
	}
	if !reflect.DeepEqual(dates, []string{"11-24", "11-25", "11-26"}) {
		t.Fatalf("range = %v", dates)
	}
}
