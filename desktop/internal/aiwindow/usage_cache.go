package aiwindow

import (
	"sync"
	"time"
)

// usageFreshFor is how long an answer of the Usage page is shown without reading again: opening
// a tab or a period inside it reads nothing. Past it the answer stays on screen while the read
// runs, so nothing flashes.
const usageFreshFor = 30 * time.Second

// usageCache keeps what the Usage page read, so opening the window or a period again shows the
// last answer at once while it refreshes. It belongs to the Controller and outlives the
// window, holds at most one answer of each kind for each period, and never holds an answer to a
// filter: the Requests tab's cached page is the plain first page.
type usageCache struct {
	overview periodCache[overviewContent]
	requests periodCache[requestsContent]
	sessions periodCache[usageSessionsContent]
}

// periodEntry is an answer and when its read started.
type periodEntry[T any] struct {
	ok      bool
	at      time.Time
	content T
}

// periodCache keeps the last answer of each period.
type periodCache[T any] struct {
	mu      sync.Mutex
	entries [periodCount]periodEntry[T]
}

// get is the answer kept for period, if it was read on the same local day as now: the periods
// count from the calendar, so an answer from yesterday would show yesterday's "today". The custom
// period and the last hours keep nothing: their span is the user's to change.
func (c *periodCache[T]) get(period usagePeriod, now time.Time) (periodEntry[T], bool) {
	if !period.cached() {
		return periodEntry[T]{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry := c.entries[period]
	if !entry.ok || !sameDay(entry.at, now) {
		return periodEntry[T]{}, false
	}
	return entry, true
}

// put keeps content as period's answer, read at at.
func (c *periodCache[T]) put(period usagePeriod, at time.Time, content T) {
	if !period.cached() {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[period] = periodEntry[T]{ok: true, at: at, content: content}
}

// clear forgets every answer.
func (c *periodCache[T]) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = [periodCount]periodEntry[T]{}
}

// clear forgets everything the cache kept: the records it was read from are gone, so the next read
// takes them again. The freshness of an answer cannot tell, since a forgotten record is not a
// changed one.
func (c *usageCache) clear() {
	c.overview.clear()
	c.requests.clear()
	c.sessions.clear()
}
