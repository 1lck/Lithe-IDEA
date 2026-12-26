package aiwindow

import (
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// testClock is a clock a test moves: the cache's rules are about time passing.
type testClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// clockedModel is a model over source on the Usage page, on a clock that starts at at, with
// cache as its kept answers; it is started and settled, and closed when the test ends.
func clockedModel(t *testing.T, source *fakeSource, clock *testClock, cache *usageCache) *Model {
	t.Helper()
	opts := testOptions(source, &hostLog{})
	opts.Now = clock.now
	m := newModel(opts, PageUsage, nil)
	m.cache = cache
	t.Cleanup(func() {
		m.close()
		m.running.Wait()
	})
	m.start()
	settle(t, m)
	return m
}

// freshDays returns the chart from a new model for the same period and clock.
func freshDays(t *testing.T, source *fakeSource, clock *testClock, period usagePeriod) []slot {
	t.Helper()
	m := clockedModel(t, source, &testClock{at: clock.now()}, &usageCache{})
	m.setPeriod(period)
	settle(t, m)
	return m.usage.overview.slots
}

func TestPeriodCacheServesAnAnswerOnlyOnTheDayItWasRead(t *testing.T) {
	var cache periodCache[overviewContent]
	cache.put(period7d, testNow, overviewContent{calls: 5})
	if entry, ok := cache.get(period7d, testNow.Add(time.Hour)); !ok || entry.content.calls != 5 {
		t.Fatalf("an answer of the same day = %+v, %v", entry, ok)
	}
	if _, ok := cache.get(period7d, testNow.Add(24*time.Hour)); ok {
		t.Fatal("an answer of yesterday was served: its \"today\" is not today")
	}
	if _, ok := cache.get(period30d, testNow); ok {
		t.Fatal("the answer of another period was served")
	}
}

func TestUsageReopenedShowsTheKeptAnswerAtOnceAndReadsNothingWhileFresh(t *testing.T) {
	source := newFakeSource()
	clock := &testClock{at: testNow}
	cache := &usageCache{}
	first := clockedModel(t, source, clock, cache)
	wantCalls := first.usage.overview.calls
	if wantCalls == 0 {
		t.Fatal("the first window summed nothing")
	}
	first.close()
	first.running.Wait()

	// A window opened within the fresh time shows the answer before any read and makes none.
	before := len(source.statsQueries)
	opts := testOptions(source, &hostLog{})
	opts.Now = clock.now
	second := newModel(opts, PageUsage, nil)
	second.cache = cache
	t.Cleanup(func() {
		second.close()
		second.running.Wait()
	})
	second.start()
	o := second.usage.overview
	if !o.loaded || o.loading || o.calls != wantCalls {
		t.Fatalf("on opening: loaded %v, loading %v, %d calls (want %d)", o.loaded, o.loading, o.calls, wantCalls)
	}
	settle(t, second)
	if len(source.statsQueries) != before {
		t.Fatalf("a window opened while the answer was fresh made %d queries", len(source.statsQueries)-before)
	}

	// Later, the old answer stays on screen while the read runs.
	second.close()
	second.running.Wait()
	clock.advance(usageFreshFor + time.Second)
	third := newModel(opts, PageUsage, nil)
	third.cache = cache
	t.Cleanup(func() {
		third.close()
		third.running.Wait()
	})
	third.start()
	o = third.usage.overview
	if !o.loaded || !o.loading || o.calls != wantCalls {
		t.Fatalf("on opening later: loaded %v, loading %v, %d calls (want %d)", o.loaded, o.loading, o.calls, wantCalls)
	}
	settle(t, third)
	if len(source.statsQueries) == before {
		t.Fatal("an old answer was not read again")
	}
}

func TestUsageSwitchingBackToAPeriodShowsItsKeptAnswerAndReadsNothing(t *testing.T) {
	source := newFakeSource()
	clock := &testClock{at: testNow}
	m := clockedModel(t, source, clock, &usageCache{})
	calls7 := m.usage.overview.calls

	m.setPeriod(period30d)
	settle(t, m)
	calls30 := m.usage.overview.calls
	if calls30 <= calls7 {
		t.Fatalf("thirty days sum %d calls, seven days %d", calls30, calls7)
	}

	before := len(source.statsQueries)
	m.setPeriod(period7d)
	if o := m.usage.overview; !o.loaded || o.loading || o.calls != calls7 {
		t.Fatalf("back on seven days: loaded %v, loading %v, %d calls (want %d)", o.loaded, o.loading, o.calls, calls7)
	}
	settle(t, m)
	if len(source.statsQueries) != before {
		t.Fatalf("a period with a fresh answer made %d queries", len(source.statsQueries)-before)
	}
}

func TestUsagePeriodWithNothingKeptShowsNoNumbersOfAnotherPeriod(t *testing.T) {
	source := newFakeSource()
	clock := &testClock{at: testNow}
	m := clockedModel(t, source, clock, &usageCache{})

	gate := make(chan struct{})
	source.mu.Lock()
	source.hold["Stats"] = gate
	source.mu.Unlock()
	released := false
	release := func() {
		if !released {
			released = true
			close(gate)
		}
	}
	t.Cleanup(release)

	m.setPeriod(period30d)
	o := m.usage.overview
	if o.loaded || o.calls != 0 || len(o.groups) != 0 || len(o.slots) != 0 {
		t.Fatalf("thirty days opened with the seven days' numbers: loaded %v, %d calls, %d groups", o.loaded, o.calls, len(o.groups))
	}
	release()
	settle(t, m)
	if o := m.usage.overview; !o.loaded || o.since != since(period30d, testNow) || o.calls == 0 {
		t.Fatalf("thirty days after the read: loaded %v, since %d, %d calls", o.loaded, o.since, o.calls)
	}
}

func TestUsageRequestsKeepOnlyTheFirstPageOfEveryRequest(t *testing.T) {
	source := newFakeSource()
	clock := &testClock{at: testNow}
	cache := &usageCache{}
	m := clockedModel(t, source, clock, cache)
	all, _ := callsSince(since(period7d, testNow))

	m.showUsageTab(usageRequests)
	settle(t, m)
	if entry, ok := cache.requests.get(period7d, testNow); !ok || entry.content.list.Total != all {
		t.Fatalf("the first page was not kept: %+v, %v", entry, ok)
	}

	// A filter's answer is not kept over it, and a window opened later shows the plain page.
	m.showRequests(true, nil)
	settle(t, m)
	if entry, _ := cache.requests.get(period7d, testNow); entry.content.list.Total != all {
		t.Fatalf("the cache holds the filter's answer: %d requests, want %d", entry.content.list.Total, all)
	}
	m.pageRequests(requestsPage)
	settle(t, m)
	if entry, _ := cache.requests.get(period7d, testNow); entry.content.list.Total != all {
		t.Fatalf("the cache holds a later page: %d requests, want %d", entry.content.list.Total, all)
	}
}

func TestUsageFailedReadKeepsTheLastAnswerAndDoesNotCacheTheFailure(t *testing.T) {
	source := newFakeSource()
	clock := &testClock{at: testNow}
	cache := &usageCache{}
	m := clockedModel(t, source, clock, cache)
	calls := m.usage.overview.calls

	source.mu.Lock()
	source.fail["Stats"] = &core.Error{Command: "agentSessions.stats", Code: core.CodeProcessFailed, Message: "private detail"}
	source.mu.Unlock()
	clock.advance(usageFreshFor + time.Second)
	m.refresh()
	settle(t, m)
	if o := m.usage.overview; o.err == "" || o.calls != calls {
		t.Fatalf("after a failed read: error %q, %d calls (want %d)", o.err, o.calls, calls)
	}
	if entry, ok := cache.overview.get(period7d, clock.now()); !ok || entry.content.calls != calls {
		t.Fatalf("the cache lost its answer: %+v, %v", entry, ok)
	}
}

func TestWindowHasResetOnlyWhenItsResetTimePassed(t *testing.T) {
	for _, test := range []struct {
		name   string
		window agents.RateWindow
		want   bool
	}{
		{"reset an hour ago", agents.RateWindow{ResetsAtMs: testNow.Add(-time.Hour).UnixMilli()}, true},
		{"resets this very moment", agents.RateWindow{ResetsAtMs: testNow.UnixMilli()}, true},
		{"resets in an hour", agents.RateWindow{ResetsAtMs: testNow.Add(time.Hour).UnixMilli()}, false},
		{"no reset time", agents.RateWindow{}, false},
	} {
		if got := windowHasReset(test.window, testNow); got != test.want {
			t.Errorf("%s: windowHasReset = %v, want %v", test.name, got, test.want)
		}
	}
}

func TestUsageCacheEvictsStaleEntries(t *testing.T) {
	cache := &usageCache{}
	cache.overview.put(period7d, testNow, overviewContent{calls: 10})
	cache.overview.put(period30d, testNow.Add(-usageCacheRetention-time.Second), overviewContent{calls: 20})
	cache.sessions.put(period7d, testNow.Add(-usageCacheRetention-time.Second), usageSessionsContent{total: 5})

	cache.evictStale(testNow)

	if entry, ok := cache.overview.get(period7d, testNow); !ok || entry.content.calls != 10 {
		t.Fatalf("fresh overview entry was evicted: %+v, %v", entry, ok)
	}
	if _, ok := cache.overview.get(period30d, testNow); ok {
		t.Fatal("stale overview entry was not evicted")
	}
	if _, ok := cache.sessions.get(period7d, testNow); ok {
		t.Fatal("stale sessions entry was not evicted")
	}
}
