package aiwindow

import (
	"sort"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

const (
	// usageFreshFor is how long an answer of the Usage page is shown without reading again: opening
	// a tab or a period inside it reads nothing. Past it the answer stays on screen while the read
	// runs, so nothing flashes.
	usageFreshFor = 30 * time.Second
	// dayCacheTTL is how long a finished day is trusted. Core can still add calls to an old day, for
	// instance when it indexes a session file late, so after this the next read takes the whole
	// period again; so does the refresh button.
	dayCacheTTL = time.Hour
	// maxCachedDays bounds the day cache: about sixteen years of days. Past it the cache is dropped
	// and the next read takes the period again.
	maxCachedDays = 6000
)

// usageCache keeps what the Usage page read, so opening the window or a period again shows the
// last answer at once and reads only what changed. It belongs to the Controller and outlives the
// window, holds at most one answer of each kind for each period, and never holds an answer to a
// filter: the Requests tab's cached page is the plain first page.
type usageCache struct {
	overview periodCache[overviewContent]
	requests periodCache[requestsContent]
	sessions periodCache[usageSessionsContent]
	days     dayCache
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
// period keeps nothing: its days are the user's to change.
func (c *periodCache[T]) get(period usagePeriod, now time.Time) (periodEntry[T], bool) {
	if period == periodCustom {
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
	if period == periodCustom {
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
	c.days.invalidate()
}

// dayCache keeps the daily sums of the days that are over, which no later read changes, so the
// chart of a period reads only the days since the last read, and the front of the period when it
// grew. Today is never kept: it is read each time. A day holds a summary for each group of the
// split, and is only good for the filter and the split it was read with: another shape takes the
// period again. The sums of the agents and models are not kept this way, since their medians and
// costs do not add up across reads.
//
// A kept day is a whole local day by the date on the calendar. Every read starts and ends at a
// local midnight and counts each run of days with the offset the clock had on them (see
// daySegments), so a day is the same whichever period read it, and the kept days of one read and
// the days read later join without a bar that holds half of a day.
type dayCache struct {
	mu sync.Mutex
	// valid says the cache holds a read.
	valid bool
	// shape is the filter and the split the days were read with.
	shape string
	// from is where the kept days begin, in Unix milliseconds; 0 is the beginning of the records.
	from int64
	// through is the start of the day the kept days end before, which is the local midnight of the
	// read that kept them.
	through int64
	// readAt is when the kept days were last read in full.
	readAt time.Time
	days   map[string][]agents.Summary
}

// dayRead is what a read of the days has to ask Core for.
type dayRead struct {
	// full says the cache cannot be used: this read takes the whole period.
	full bool
	// shape is the filter and the split the read is for.
	shape string
	// since is where the main read starts and, through the end of the records, covers every day
	// from there to today.
	since int64
	// headSince and headUntil are, when headUntil is not zero, a second read that adds the days
	// before what the cache holds.
	headSince, headUntil int64
	// midnight is the start of today, which the kept days end before.
	midnight int64
	from     int64
}

// plan says what a read of the days of the period starting at from has to ask Core for at now,
// for the filter and the split that shape names. from is a local midnight, or 0 for the beginning.
func (d *dayCache) plan(shape string, from int64, now time.Time) dayRead {
	midnight := midnightOf(now, now.Location()).UnixMilli()
	read := dayRead{shape: shape, since: from, midnight: midnight, from: from}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.valid || d.shape != shape || d.through > midnight || now.Before(d.readAt) || now.Sub(d.readAt) > dayCacheTTL {
		read.full = true
		return read
	}
	read.since = max(from, d.through)
	if from < d.from {
		read.headSince, read.headUntil = from, d.from
	}
	return read
}

// merge keeps what a read found and returns the days of the period: the kept days from the
// period's start and the unfinished ones read now, by date. The rows are by the local date of
// the day, as readDays returns them.
func (d *dayCache) merge(read dayRead, now time.Time, tail, head []agents.Summary) []agents.Summary {
	today := localDate(read.midnight, now.Location())
	d.mu.Lock()
	defer d.mu.Unlock()
	if read.full || d.days == nil {
		d.days = make(map[string][]agents.Summary)
		d.from = read.from
		d.readAt = now
	}
	d.valid, d.shape = true, read.shape
	d.through = max(d.through, read.midnight)
	if read.from < d.from {
		d.from = read.from
	}
	found := make(map[string][]agents.Summary)
	for _, list := range [][]agents.Summary{head, tail} {
		for _, summary := range list {
			if summary.Key.Date < today {
				found[summary.Key.Date] = append(found[summary.Key.Date], summary)
			}
		}
	}
	for date, rows := range found {
		d.days[date] = rows
	}
	first := ""
	if read.from > 0 {
		first = localDate(read.from, now.Location())
	}
	out := make([]agents.Summary, 0, len(d.days)+1)
	for date, rows := range d.days {
		if date >= first {
			out = append(out, rows...)
		}
	}
	for _, summary := range tail {
		if summary.Key.Date >= today {
			out = append(out, summary)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key.Date < out[j].Key.Date })
	if len(d.days) > maxCachedDays {
		d.reset()
	}
	return out
}

// reset forgets the kept days, so the next read takes the whole period.
func (d *dayCache) reset() {
	d.valid, d.days, d.from, d.through = false, nil, 0, 0
}

// invalidate forgets the kept days: the refresh button asks for the whole period again.
func (d *dayCache) invalidate() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.reset()
}

// localDate is the date on the calendar of location at the Unix millisecond at, named the way Core
// names a day.
func localDate(at int64, location *time.Location) string {
	return time.UnixMilli(at).In(location).Format("2006-01-02")
}
