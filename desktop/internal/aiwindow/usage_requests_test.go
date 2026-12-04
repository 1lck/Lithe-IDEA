package aiwindow

import (
	"context"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// coreRateSource is a Core that answers an overview snapshot with a cache hit rate of its own, as
// Core computes it over the requests that report their cache counts: a rate no division of the
// snapshot's token sums gives.
type coreRateSource struct {
	*fakeSource
	rate *float64
}

func (s *coreRateSource) Stats(ctx context.Context, query agents.StatsQuery) (agents.Stats, error) {
	stats, err := s.fakeSource.Stats(ctx, query)
	if err == nil && len(stats.Summaries) > 0 && query.Overview != nil {
		stats.Summaries[0].CacheHitRate = s.rate
	}
	return stats, err
}

// The Requests tab's cache hit rate is Core's: the window does not divide the token sums itself,
// which would count the prompts of requests that report no cache as misses.
func TestUsageRequestsHitRateIsCores(t *testing.T) {
	rate := 0.25
	source := &coreRateSource{fakeSource: newFakeSource(), rate: &rate}
	m, _ := startedModel(t, source, PageUsage)
	m.showUsageTab(usageRequests)
	settle(t, m)
	r := m.usage.requests
	if r.hit == nil || *r.hit != 0.25 {
		t.Fatalf("hit rate = %v, want Core's 0.25", r.hit)
	}
	// Dividing the fixture's own sums must give another rate, or the test could not tell them apart.
	sent := r.totals.input + r.totals.cacheRead + r.totals.cacheWrite
	if byTokens := float64(r.totals.cacheRead) / float64(sent); sent == 0 || byTokens == 0.25 {
		t.Fatalf("the fixture's own sums give %v: the test cannot tell Core's rate from a division", byTokens)
	}

	// No rate from Core is no rate: nothing is computed in its place.
	source.rate = nil
	m.loadRequests()
	settle(t, m)
	if m.usage.requests.hit != nil {
		t.Fatalf("hit rate = %v, want none", *m.usage.requests.hit)
	}
}

// The totals over the table are the ones Core sums for the requests the table lists, whatever the
// filters: as many requests, tokens and failures as the table has rows.
func TestUsageRequestsTotalsAreTheTablesOwnRequests(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	m.showUsageTab(usageRequests)
	settle(t, m)
	for name, filter := range map[string]usageFilter{
		"nothing":        {},
		"failed":         {outcome: outcomeFailed},
		"succeeded":      {outcome: outcomeSucceeded},
		"one model":      {models: []string{"test-model-small"}},
		"one provider":   {providers: []string{"second-provider"}},
		"one agent":      {agents: []string{betaKey}},
		"a search":       {search: "atlas"},
		"every part set": {agents: []string{alphaKey}, models: []string{"test-model-large"}, providers: []string{"test-provider"}, outcome: outcomeSucceeded, search: "watcher"},
	} {
		m.setFilter(filter)
		settle(t, m)
		r := m.usage.requests
		want, failed := countCalls(0, 0, func(row agents.CallRow) bool {
			return matches(row, filter.models, filter.providers, filter.failed(), filter.search) &&
				(len(filter.agents) == 0 || contains(filter.agents, row.Agent))
		})
		if since := since(m.usage.period, testNow); since > 0 {
			want, failed = countCalls(since, 0, func(row agents.CallRow) bool {
				return matches(row, filter.models, filter.providers, filter.failed(), filter.search) &&
					(len(filter.agents) == 0 || contains(filter.agents, row.Agent))
			})
		}
		if r.list.Total != want || r.calls != want || r.failed != failed {
			t.Errorf("%s: %d listed, %d summed, %d failed; want %d and %d", name, r.list.Total, r.calls, r.failed, want, failed)
		}
	}
}

// The filters of the Usage page narrow the Requests tab, the table and the totals alike: the same
// models, providers, agents, outcome and search as the Overview.
func TestUsageFilterNarrowsTheRequestsTab(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	m.showUsageTab(usageRequests)
	settle(t, m)
	filter := usageFilter{
		agents: []string{alphaKey}, models: []string{"test-model-large"}, providers: []string{"test-provider"},
		outcome: outcomeSucceeded, search: " atlas ",
	}
	m.setFilter(filter)
	settle(t, m)

	calls := source.callsQueries[len(source.callsQueries)-1]
	succeeded := false
	wantCalls := agents.CallsQuery{
		SinceMs: since(period7d, testNow), Limit: requestsPage, Agents: []string{alphaKey}, Models: []string{"test-model-large"},
		Providers: []string{"test-provider"}, Failed: &succeeded, Search: "atlas", Previews: true,
	}
	if !reflect.DeepEqual(calls, wantCalls) {
		t.Fatalf("calls query = %+v, want %+v", calls, wantCalls)
	}
	stats := source.statsQueries[len(source.statsQueries)-1]
	if stats.Overview == nil || stats.SinceMs != calls.SinceMs || !reflect.DeepEqual(stats.Agents, calls.Agents) ||
		!reflect.DeepEqual(stats.Models, calls.Models) || !reflect.DeepEqual(stats.Providers, calls.Providers) ||
		!reflect.DeepEqual(stats.Failed, calls.Failed) || stats.Search != calls.Search {
		t.Fatalf("stats query = %+v, want the same filters as %+v", stats, calls)
	}

	// The outcome is the filter bar's: the failures are one choice of it, and the sessions page's
	// "show requests" takes them off again.
	m.showRequests(true, nil)
	settle(t, m)
	if m.usage.filter.outcome != outcomeFailed || len(m.usage.filter.agents) != 1 {
		t.Fatalf("filter after asking for the failures = %+v", m.usage.filter)
	}
	m.showRequests(false, &sessionFilter{agent: alphaKey, id: "a-1"})
	settle(t, m)
	if m.usage.filter.outcome != outcomeAny {
		t.Fatalf("outcome = %v, want any", m.usage.filter.outcome)
	}
	calls = source.callsQueries[len(source.callsQueries)-1]
	if calls.SessionID != "a-1" || !reflect.DeepEqual(calls.Agents, []string{alphaKey}) || calls.Failed != nil {
		t.Fatalf("session query = %+v", calls)
	}

	// Every filter taken off shows every request again, from the cache.
	m.showRequests(false, nil)
	m.clearFilters()
	settle(t, m)
	if r := m.usage.requests; r.list.Total != uint64(len(source.calls)) && !m.plainRequests() {
		t.Fatalf("after clearing: %d requests, plain %v", r.list.Total, m.plainRequests())
	}
}

// A change of the filter on the Overview is a change of the Requests tab's too, so the other tab is
// read for it when it is opened; the page the user was on is dropped.
func TestUsageFilterOfTheOverviewReachesTheRequestsTabOnItsNextOpening(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	m.showUsageTab(usageRequests)
	settle(t, m)
	m.pageRequests(requestsPage)
	settle(t, m)
	m.showUsageTab(usageOverview)
	m.setFilter(usageFilter{models: []string{"test-model-small"}})
	settle(t, m)
	m.showUsageTab(usageRequests)
	settle(t, m)
	calls := source.callsQueries[len(source.callsQueries)-1]
	if calls.Offset != 0 || !reflect.DeepEqual(calls.Models, []string{"test-model-small"}) {
		t.Fatalf("calls query = %+v, want the first page of the filter", calls)
	}
}

// withoutPrice is the requests of the synthetic data with the price taken from every other one, and
// reasoning tokens added to the first few.
func withoutPrice(source *fakeSource) (unpriced uint64, reasoning uint64) {
	for i := range source.calls {
		if i%2 == 0 {
			source.calls[i].Cost = nil
			unpriced++
		}
		if i < 4 {
			source.calls[i].Call.Tokens.Reasoning = tokens(100)
			reasoning += 100
		}
	}
	return unpriced, reasoning
}

// The requests that have no price are counted and said: on the Overview's cost card and on the
// Requests tab's totals, as Core counts them; the cost leaves them out.
func TestUsageUnpricedRequestsAreCountedAndShown(t *testing.T) {
	source := newFakeSource()
	unpriced, reasoning := withoutPrice(source)
	m, _ := startedModel(t, source, PageUsage)
	w := &window{model: m, lang: i18n.English}

	o := &m.usage.overview
	wantUnpriced := uint64(0)
	for i, row := range testCalls() {
		if i%2 == 0 && row.Call.StartedAtMs >= since(period7d, testNow) {
			wantUnpriced++
		}
	}
	if o.unpriced != wantUnpriced || wantUnpriced == 0 || wantUnpriced > unpriced {
		t.Fatalf("overview counts %d unpriced requests, want %d of the %d", o.unpriced, wantUnpriced, unpriced)
	}
	card := w.costCard(&m.usage.overview)
	if !card.subWarn || card.sub != i18n.SharedFormat(i18n.English, "desktop.aiWindow.usage.cardUnpriced", map[string]string{"count": count(wantUnpriced)}) {
		t.Fatalf("cost card = %+v", card)
	}
	if card.value == "—" {
		t.Fatalf("the requests that have a price were left out of the cost: %+v", card)
	}

	m.showUsageTab(usageRequests)
	settle(t, m)
	if r := m.usage.requests; r.unpriced != wantUnpriced || !r.priced {
		t.Fatalf("requests tab counts %d unpriced (priced %v), want %d", r.unpriced, r.priced, wantUnpriced)
	}
	if reasoning == 0 {
		t.Fatal("no reasoning tokens in the fixture")
	}
}

// With every request priced the card says what the price is at, and the singular reads as one.
func TestUsageCostCardSaysWhenNothingIsUnpriced(t *testing.T) {
	m, _ := startedModel(t, newFakeSource(), PageUsage)
	w := &window{model: m, lang: i18n.English}
	card := w.costCard(&m.usage.overview)
	if card.subWarn || card.sub != i18n.Shared(i18n.English, "desktop.aiWindow.usage.cardCostBasis") {
		t.Fatalf("cost card = %+v", card)
	}
	if got, want := w.unpricedLine(1), i18n.Shared(i18n.English, "desktop.aiWindow.usage.cardUnpricedOne"); got != want {
		t.Fatalf("one unpriced request reads %q, want %q", got, want)
	}
}

// The reasoning card is only there when Core reports reasoning tokens, and says their share of the
// output.
func TestUsageReasoningCardIsThereOnlyWithData(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	w := &window{model: m, lang: i18n.English}
	if _, ok := w.reasoningCard(&m.usage.overview); ok {
		t.Fatal("a reasoning card without reasoning tokens")
	}
	withoutPrice(source)
	m.refresh()
	settle(t, m)
	card, ok := w.reasoningCard(&m.usage.overview)
	if !ok || card.value == "" {
		t.Fatalf("reasoning card = %+v, %v", card, ok)
	}
	if o := m.usage.overview; o.totals.reasoning == 0 || card.value != compact(o.totals.reasoning) {
		t.Fatalf("reasoning %d shown as %q", o.totals.reasoning, card.value)
	}
}

// The models' speeds are Core's ranking over the same requests the page shows: a read of their own
// that follows the overview, with the filter and the stretch of the page, and shown only for the answer
// it was read with.
func TestUsageModelSpeedsAreCoresRankingOfTheSameRequests(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	o := &m.usage.overview
	if !o.speedsOK || len(o.speeds) == 0 {
		t.Fatalf("no speeds on the overview: %+v", o.speeds)
	}
	if len(source.speedQueries) != 1 {
		t.Fatalf("%d speed reads after one overview read", len(source.speedQueries))
	}
	query := source.speedQueries[0]
	if query.GroupBy != "all" || query.Overview != nil || query.SinceMs != since(period7d, testNow) {
		t.Fatalf("speed query = %+v", query)
	}
	for i := 1; i < len(o.speeds); i++ {
		if o.speeds[i].MedianTokensPerSecond > o.speeds[i-1].MedianTokensPerSecond {
			t.Fatalf("speeds are not fastest first: %+v", o.speeds)
		}
	}

	m.setFilter(usageFilter{models: []string{"test-model-small"}, outcome: outcomeSucceeded})
	settle(t, m)
	query = source.speedQueries[len(source.speedQueries)-1]
	if !reflect.DeepEqual(query.Models, []string{"test-model-small"}) || query.Failed == nil || *query.Failed {
		t.Fatalf("speed query under the filter = %+v", query)
	}
	if o := m.usage.overview; len(o.speeds) != 1 || o.speeds[0].Model != "test-model-small" {
		t.Fatalf("speeds under the filter = %+v", o.speeds)
	}

	// A change of period while a read is on its way drops the answer of the old one: the speeds shown are
	// those of the stretch the overview shows.
	hold := make(chan struct{})
	source.mu.Lock()
	source.hold["Stats"] = hold
	source.mu.Unlock()
	m.setPeriod(periodToday)
	m.setFilter(usageFilter{})
	close(hold)
	settle(t, m)
	if o := m.usage.overview; !o.speedsOK || len(o.speeds) == 0 {
		t.Fatalf("speeds after the period changed = %+v", o.speeds)
	}
	if o := m.usage.overview; o.since != since(periodToday, testNow) {
		t.Fatalf("overview since %d", o.since)
	}
}

// A read of the speeds that fails leaves the overview as it is: no ranking, no failure banner.
func TestUsageSpeedsThatFailLeaveTheOverviewAlone(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageUsage)
	source.mu.Lock()
	source.fail["Stats"] = refusal("agentSessions.failed")
	source.mu.Unlock()
	m.loadSpeeds(m.usage.overview.version, 0, 0, testNow, usageFilter{}, false, period7d)
	settle(t, m)
	if o := m.usage.overview; o.err != "" || !o.answered {
		t.Fatalf("overview after a failed speed read: %+v", o.loadState)
	}
	if len(log.failures) == 0 {
		t.Fatal("the failed read was not logged")
	}
}

// Counting the tokens without the cache's changes every figure that sums them and reads nothing: the
// groups are ranked again by the new count, and the cache keeps the answer for either.
func TestUsageTokensWithoutTheCache(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	reads := len(source.statsQueries) + len(source.speedQueries)
	o := m.usage.overview
	m.setExcludeCache(true)
	if len(source.statsQueries)+len(source.speedQueries) != reads {
		t.Fatal("changing the basis read again")
	}
	u := &m.usage
	if got := u.tokens(o.totals); got != o.totals.input+o.totals.output || got >= o.totals.total() {
		t.Fatalf("tokens without the cache = %d, with = %d", got, o.totals.total())
	}
	w := &window{model: m, lang: i18n.English}
	card := w.tokensCard(&u.overview)
	if card.value != compact(o.totals.input+o.totals.output) {
		t.Fatalf("tokens card = %q", card.value)
	}
	value, _ := metricTokens.valueOn(o.total, true)
	if want := float64(o.totals.input + o.totals.output); value != want {
		t.Fatalf("metric without the cache = %v, want %v", value, want)
	}
	if with, _ := metricTokens.value(o.total); with != float64(o.totals.total()) {
		t.Fatalf("metric with the cache = %v", with)
	}
	// The groups follow the count they are shown with.
	for i := 1; i < len(u.overview.groups); i++ {
		a, b := sums(u.overview.groups[i-1].summary.Tokens).uncached(), sums(u.overview.groups[i].summary.Tokens).uncached()
		if a < b {
			t.Fatalf("groups are not ranked by the tokens without the cache: %d before %d", a, b)
		}
	}
	// What the cache hands back is ranked the same way.
	m.setPeriod(period30d)
	settle(t, m)
	m.setPeriod(period7d)
	for i := 1; i < len(u.overview.groups); i++ {
		a, b := sums(u.overview.groups[i-1].summary.Tokens).uncached(), sums(u.overview.groups[i].summary.Tokens).uncached()
		if a < b {
			t.Fatalf("cached groups are not ranked by the tokens without the cache: %d before %d", a, b)
		}
	}
	m.setExcludeCache(false)
	if u.excludeCache || u.tokens(o.totals) != o.totals.total() {
		t.Fatal("the basis did not come back")
	}
}
