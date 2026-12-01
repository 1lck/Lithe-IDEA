package aiwindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

// coreForgets is what Core does when the user takes an agent's consent back: its recorded
// sessions and requests are gone, so every later read finds none.
func coreForgets(source *fakeSource) {
	source.mu.Lock()
	defer source.mu.Unlock()
	source.calls, source.sessions = nil, nil
}

// usedBars is how many bars of the chart hold something: the chart draws every day of the period,
// and one without a request is an empty bar.
func usedBars(slots []slot) int {
	used := 0
	for _, s := range slots {
		if len(s.groups) > 0 {
			used++
		}
	}
	return used
}

func TestForgottenRecordsLeaveNeitherTheCacheNorTheTabsOfTheUsagePage(t *testing.T) {
	source := newFakeSource()
	clock := &testClock{at: testNow}
	cache := &usageCache{}
	m := clockedModel(t, source, clock, cache)
	if m.usage.overview.calls == 0 {
		t.Fatal("the overview summed nothing")
	}
	m.showUsageTab(usageRequests)
	settle(t, m)
	m.showUsageTab(usageSessions)
	settle(t, m)
	m.loadOptions()
	settle(t, m)
	if m.usage.requests.list.Total == 0 || len(m.usage.sessions.rows) == 0 || len(m.usage.options.models) == 0 {
		t.Fatalf("nothing to forget: %d requests, %d sessions, %d models", m.usage.requests.list.Total, len(m.usage.sessions.rows), len(m.usage.options.models))
	}
	m.showUsageTab(usageOverview)
	settle(t, m)

	coreForgets(source)
	m.recordsForgotten()

	// At once: what was kept and what is shown of the forgotten records is gone.
	if _, ok := cache.overview.get(period7d, clock.now()); ok {
		t.Fatal("the cache still holds the overview of the forgotten requests")
	}
	if _, ok := cache.requests.get(period7d, clock.now()); ok {
		t.Fatal("the cache still holds the forgotten requests")
	}
	if _, ok := cache.sessions.get(period7d, clock.now()); ok {
		t.Fatal("the cache still holds the forgotten sessions")
	}
	if plan := cache.days.plan("", 0, clock.now()); !plan.full {
		t.Fatal("the cache still holds the forgotten days")
	}
	u := &m.usage
	if u.overview.calls != 0 || len(u.overview.groups) != 0 || len(u.overview.slots) != 0 || u.overview.loaded {
		t.Fatalf("the overview shows the forgotten requests: %d calls, %d groups, loaded %v", u.overview.calls, len(u.overview.groups), u.overview.loaded)
	}
	if u.requests.list.Total != 0 || len(u.requests.list.Calls) != 0 || u.requests.loaded {
		t.Fatalf("the requests tab shows the forgotten requests: %d", u.requests.list.Total)
	}
	if len(u.sessions.rows) != 0 || len(u.sessions.sessions) != 0 || u.sessions.loaded {
		t.Fatalf("the sessions tab shows the forgotten sessions: %d rows", len(u.sessions.rows))
	}
	if len(u.options.models) != 0 || len(u.options.providers) != 0 {
		t.Fatalf("the filter offers the forgotten names: %v, %v", u.options.models, u.options.providers)
	}

	// The shown tab reads what is left; the others read when they are shown.
	settle(t, m)
	if !u.overview.loaded || u.overview.calls != 0 || usedBars(u.overview.slots) != 0 {
		t.Fatalf("after the read: loaded %v, %d calls, %d bars in use", u.overview.loaded, u.overview.calls, usedBars(u.overview.slots))
	}
	m.showUsageTab(usageRequests)
	settle(t, m)
	if !u.requests.loaded || u.requests.list.Total != 0 {
		t.Fatalf("the requests tab after the read: loaded %v, %d requests", u.requests.loaded, u.requests.list.Total)
	}
	m.showUsageTab(usageSessions)
	settle(t, m)
	if !u.sessions.loaded || len(u.sessions.rows) != 0 {
		t.Fatalf("the sessions tab after the read: loaded %v, %d rows", u.sessions.loaded, len(u.sessions.rows))
	}
}

// An answer read before the records went may only be applied after they went: it is of the
// forgotten records and must not come back on screen or into the cache.
func TestForgottenRecordsDropTheAnswerOfAReadThatWasRunning(t *testing.T) {
	source := newFakeSource()
	clock := &testClock{at: testNow}
	cache := &usageCache{}
	opts := testOptions(source, &hostLog{})
	opts.Now = clock.now
	m := newModel(opts, PageUsage, nil)
	m.cache = cache
	t.Cleanup(func() {
		m.close()
		m.running.Wait()
	})
	m.start()
	// The reads have answered; their answers wait in the mailbox for the window thread.
	m.running.Wait()
	if !m.usage.overview.loading {
		t.Fatal("the read had already been applied")
	}

	coreForgets(source)
	m.recordsForgotten()
	settle(t, m)

	o := m.usage.overview
	if o.calls != 0 || len(o.groups) != 0 || usedBars(o.slots) != 0 || !o.loaded {
		t.Fatalf("the answer of the old read came back: %d calls, %d groups, %d bars in use, loaded %v", o.calls, len(o.groups), usedBars(o.slots), o.loaded)
	}
	if entry, ok := cache.overview.get(period7d, clock.now()); !ok || entry.content.calls != 0 {
		t.Fatalf("the cache holds %+v (%v), want the answer of the records that are left", entry.content.calls, ok)
	}
}

func TestForgottenRecordsEmptyTheSessionsPageAndReadItAgain(t *testing.T) {
	source := newFakeSource()
	source.found = []agents.FoundSession{{Session: sessionOf(t, "b-1")}}
	m, _ := startedModel(t, source, PageSessions)
	m.searchSessions("release notes")
	settle(t, m)
	m.toggleFolder(testHome + "/work/beacon")
	settle(t, m)
	ref := sessionRef{alphaKey, "a-1"}
	m.sessions.detail = &ref
	s := &m.sessions
	if len(s.folders) == 0 || len(s.found) == 0 || len(s.usage) == 0 || len(s.counts) == 0 || len(s.open) == 0 {
		t.Fatalf("nothing to forget: %d folders, %d found, %d sums, %d counts, %d open", len(s.folders), len(s.found), len(s.usage), len(s.counts), len(s.open))
	}

	coreForgets(source)
	source.mu.Lock()
	source.found = nil
	source.mu.Unlock()
	m.recordsForgotten()

	if len(s.folders) != 0 || s.list.Total != 0 || len(s.found) != 0 || len(s.usage) != 0 || len(s.counts) != 0 || len(s.open) != 0 || s.detail != nil {
		t.Fatalf("the page shows the forgotten sessions: %d folders, %d found, %d sums, %d counts, %d open, detail %v",
			len(s.folders), len(s.found), len(s.usage), len(s.counts), len(s.open), s.detail)
	}
	if s.query != "" || s.searched != "" {
		t.Fatalf("the search of the forgotten sessions is still shown: %q, %q", s.query, s.searched)
	}
	settle(t, m)
	if !s.loaded || len(s.folders) != 0 || s.counts[""] != 0 || len(s.usage) != 0 {
		t.Fatalf("after the read: loaded %v, %d folders, %d sessions counted, %d sums", s.loaded, len(s.folders), s.counts[""], len(s.usage))
	}
}

func TestForgottenRecordsDropTheSessionsAnswerOfAReadThatWasRunning(t *testing.T) {
	source := newFakeSource()
	opts := testOptions(source, &hostLog{})
	m := newModel(opts, PageSessions, nil)
	t.Cleanup(func() {
		m.close()
		m.running.Wait()
	})
	m.start()
	m.running.Wait()

	coreForgets(source)
	m.recordsForgotten()
	settle(t, m)

	s := &m.sessions
	if len(s.folders) != 0 || len(s.usage) != 0 || s.counts[""] != 0 || !s.loaded {
		t.Fatalf("the answers of the old reads came back: %d folders, %d sums, %d sessions counted, loaded %v", len(s.folders), len(s.usage), s.counts[""], s.loaded)
	}
}

func TestControllerForgetRecordsEmptiesTheCacheWithNoWindowOpen(t *testing.T) {
	source := newFakeSource()
	clock := &testClock{at: testNow}
	opts := testOptions(source, &hostLog{})
	opts.Now = clock.now
	c := NewController(opts)
	c.usage.overview.put(period7d, clock.now(), overviewContent{calls: 9})
	c.usage.requests.put(period7d, clock.now(), requestsContent{calls: 9})
	c.usage.sessions.put(period7d, clock.now(), usageSessionsContent{priced: true})
	c.usage.days.merge(c.usage.days.plan("", 0, clock.now()), clock.now(), nil, nil)

	c.ForgetRecords()

	if _, ok := c.usage.overview.get(period7d, clock.now()); ok {
		t.Fatal("the overview was kept")
	}
	if _, ok := c.usage.requests.get(period7d, clock.now()); ok {
		t.Fatal("the requests were kept")
	}
	if _, ok := c.usage.sessions.get(period7d, clock.now()); ok {
		t.Fatal("the sessions were kept")
	}
	if plan := c.usage.days.plan("", 0, clock.now()); !plan.full {
		t.Fatal("the days were kept")
	}
}
