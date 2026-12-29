package syntax

import (
	"math"
	"slices"
)

// tokenCache keeps the tokens of the lines a view showed recently, so that painting a line
// again does not tokenize it again. Tokens of every line live in one arena of uint32 pairs,
// start byte and Name, and the entries that index it hold no pointers either, so the garbage
// collector never scans the cache however many lines it holds.
//
// The cache holds at most capacity lines. Lines in the pinned ranges, the ones on screen, stay;
// past capacity the least recently used other lines go, a quarter of the capacity at a time.
// The arena is compacted into a spare one once more than half of it is garbage, so after the
// first screens neither growing nor compacting allocates.
type tokenCache struct {
	entries  []cacheEntry
	arena    []uint32
	spare    []uint32
	live     int
	pending  int
	tick     uint32
	capacity int
	pins     []LineRange
	// ticks is scratch for eviction.
	ticks []uint32
}

// cacheEntry is one cached line: its tokens are arena[off:off+n], two values per token.
type cacheEntry struct {
	line    int32
	off     uint32
	n       uint32
	used    uint32
	pending bool
	// An unchanged line after a single-line edit can be restored if the worker
	// confirms its input state. Never expose its old colors before then.
	unconfirmed bool
	readPlain   bool
}

// defaultCacheLines is how many lines a highlighter keeps tokens for: dozens of screens.
const defaultCacheLines = 2048

func newTokenCache(capacity int) tokenCache {
	return tokenCache{capacity: max(capacity, 16)}
}

func (c *tokenCache) search(line int) (int, bool) {
	lo, hi := 0, len(c.entries)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if int(c.entries[mid].line) < line {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo, lo < len(c.entries) && int(c.entries[lo].line) == line
}

func (c *tokenCache) touch(i int) {
	if c.tick == math.MaxUint32 {
		for j := range c.entries {
			c.entries[j].used = 0
		}
		c.tick = 0
	}
	c.tick++
	c.entries[i].used = c.tick
}

// get returns the tokens of line, valid until the cache next changes.
func (c *tokenCache) get(line int) ([]uint32, bool) {
	i, ok := c.search(line)
	if !ok {
		return nil, false
	}
	c.touch(i)
	if c.entries[i].unconfirmed {
		c.entries[i].readPlain = true
		return plainLine[:], true
	}
	e := c.entries[i]
	return c.arena[e.off : e.off+e.n], true
}

// has says whether line is cached, without marking it used.
func (c *tokenCache) has(line int) bool {
	_, ok := c.search(line)
	return ok
}

// put caches the tokens of line and reports whether they differ from those cached before.
func (c *tokenCache) put(line int, tokens []uint32) bool {
	i, ok := c.search(line)
	if ok {
		e := &c.entries[i]
		if e.pending {
			c.pending--
			e.pending = false
		}
		readPlain := e.readPlain
		e.unconfirmed, e.readPlain = false, false
		old := c.arena[e.off : e.off+e.n]
		if slices.Equal(old, tokens) {
			c.touch(i)
			return readPlain && !slices.Equal(tokens, plainLine[:])
		}
		if len(tokens) <= len(old) {
			copy(old, tokens)
			c.live -= len(old) - len(tokens)
			e.n = uint32(len(tokens))
		} else {
			c.live += len(tokens) - len(old)
			e.off, e.n = uint32(len(c.arena)), uint32(len(tokens))
			c.arena = append(c.arena, tokens...)
		}
		c.touch(i)
		c.maybeCompact()
		return true
	}
	c.entries = slices.Insert(c.entries, i, cacheEntry{line: int32(line), off: uint32(len(c.arena)), n: uint32(len(tokens))})
	c.arena = append(c.arena, tokens...)
	c.live += len(tokens)
	c.touch(i)
	if len(c.entries) > c.capacity {
		c.evict()
	}
	c.maybeCompact()
	return true
}

// deferSuffix keeps only completed pinned lines for a possible early stop. Until
// confirmed they behave like ordinary pending placeholders, including on scroll.
func (c *tokenCache) deferSuffix(first int) {
	at, _ := c.search(first)
	kept := c.entries[:at]
	for _, e := range c.entries[at:] {
		if !c.pinned(e.line) {
			c.live -= int(e.n)
			continue
		}
		e.pending, e.unconfirmed = true, true
		c.pending++
		kept = append(kept, e)
	}
	c.entries = kept
}

// confirmSuffix restores only the edit's untouched lines, not new display requests.
func (c *tokenCache) confirmSuffix(from int) (first, last int) {
	first, last = -1, -1
	at, _ := c.search(from)
	for i := at; i < len(c.entries); i++ {
		e := &c.entries[i]
		if !e.unconfirmed {
			continue
		}
		if e.readPlain && !slices.Equal(c.arena[e.off:e.off+e.n], plainLine[:]) {
			if first < 0 {
				first = int(e.line)
			}
			last = int(e.line)
		}
		e.pending, e.unconfirmed, e.readPlain = false, false, false
		c.pending--
	}
	return first, last
}

// remove drops the lines from first to last.
func (c *tokenCache) remove(first, last int) {
	lo, _ := c.search(first)
	hi, _ := c.search(last + 1)
	for _, e := range c.entries[lo:hi] {
		c.live -= int(e.n)
		if e.pending {
			c.pending--
		}
	}
	c.entries = slices.Delete(c.entries, lo, hi)
}

// shift moves the lines after line by delta.
func (c *tokenCache) shift(after, delta int) {
	if delta == 0 {
		return
	}
	i, _ := c.search(after + 1)
	for ; i < len(c.entries); i++ {
		c.entries[i].line += int32(delta)
	}
}

func (c *tokenCache) clear() {
	c.entries = c.entries[:0]
	c.arena = c.arena[:0]
	c.live = 0
	c.pending = 0
}

func (c *tokenCache) pinned(line int32) bool {
	_, ok := slices.BinarySearchFunc(c.pins, int(line), func(span LineRange, line int) int {
		if span.Last < line {
			return -1
		}
		if span.First > line {
			return 1
		}
		return 0
	})
	return ok
}

// evict drops the least recently used unpinned lines until the cache is at three quarters of
// its capacity.
func (c *tokenCache) evict() {
	excess := len(c.entries) - c.capacity*3/4
	c.ticks = c.ticks[:0]
	for _, e := range c.entries {
		if !c.pinned(e.line) {
			c.ticks = append(c.ticks, e.used)
		}
	}
	if excess <= 0 || len(c.ticks) == 0 {
		return
	}
	excess = min(excess, len(c.ticks))
	slices.Sort(c.ticks)
	threshold := c.ticks[excess-1]
	kept := c.entries[:0]
	for _, e := range c.entries {
		if excess > 0 && e.used <= threshold && !c.pinned(e.line) {
			excess--
			c.live -= int(e.n)
			if e.pending {
				c.pending--
			}
			continue
		}
		kept = append(kept, e)
	}
	c.entries = kept
}

// maybeCompact copies the live tokens into the spare arena once more than half of the arena
// is garbage, then swaps the two.
func (c *tokenCache) maybeCompact() {
	if len(c.arena) < 4096 || c.live*2 > len(c.arena) {
		return
	}
	next := c.spare[:0]
	for i := range c.entries {
		e := &c.entries[i]
		off := uint32(len(next))
		next = append(next, c.arena[e.off:e.off+e.n]...)
		e.off = off
	}
	c.spare = c.arena[:0]
	c.arena = next
}

// request inserts a readable placeholder without running a grammar.
func (c *tokenCache) request(line int) {
	if c.has(line) {
		return
	}
	c.put(line, plainLine[:])
	c.markPending(line)
}

// requestRange is request for every line from first to last. The entries are kept in the order
// of their lines, so a line put in moves every entry after it: a view that comes to lines it
// has not shown, as it does with every frame of a fling, asks for a screen of them at once, and
// one by one they would move the entries a screen of times. Here they are moved once.
func (c *tokenCache) requestRange(first, last int) {
	if first > last {
		return
	}
	i, _ := c.search(first)
	j := i
	for j < len(c.entries) && int(c.entries[j].line) <= last {
		j++
	}
	missing := last - first + 1 - (j - i)
	if missing <= 0 {
		return
	}
	size := len(c.entries)
	c.entries = slices.Grow(c.entries, missing)[:size+missing]
	copy(c.entries[j+missing:], c.entries[j:size])
	// From the last line back, so that an entry kept is written after it was read.
	kept := j - 1
	for at, line := j+missing-1, last; line >= first; at, line = at-1, line-1 {
		if kept >= i && int(c.entries[kept].line) == line {
			c.entries[at] = c.entries[kept]
			kept--
			continue
		}
		c.entries[at] = cacheEntry{line: int32(line), off: uint32(len(c.arena)), n: uint32(len(plainLine)), pending: true}
		c.arena = append(c.arena, plainLine[:]...)
		c.live += len(plainLine)
		c.pending++
		c.touch(at)
	}
	if len(c.entries) > c.capacity {
		c.evict()
	}
	c.maybeCompact()
}

// markPending keeps a cached line readable while asking the worker to recompute it. It is
// used after an edit: the old tokens are useful until the replacement arrives, but they must
// not prevent the changed lexical state from reaching the display cache.
func (c *tokenCache) markPending(line int) {
	i, ok := c.search(line)
	if !ok || c.entries[i].pending {
		return
	}
	c.entries[i].pending = true
	c.pending++
}

func (c *tokenCache) pendingLine() int {
	first := -1
	for _, entry := range c.entries {
		if !entry.pending {
			continue
		}
		if c.pinned(entry.line) {
			return int(entry.line)
		}
		if first < 0 {
			first = int(entry.line)
		}
	}
	return first
}

// dropOffscreenRequests cancels obsolete work without discarding completed LRU colors.
func (c *tokenCache) dropOffscreenRequests() {
	kept := c.entries[:0]
	for _, entry := range c.entries {
		if entry.pending && !c.pinned(entry.line) {
			c.pending--
			c.live -= int(entry.n)
			continue
		}
		kept = append(kept, entry)
	}
	c.entries = kept
}

// pendingEnd bounds one worker batch to consecutive, actually requested lines.
func (c *tokenCache) pendingEnd(first int) int {
	at, ok := c.search(first)
	if !ok {
		return first
	}
	end := first
	for _, entry := range c.entries[at:] {
		if !entry.pending || int(entry.line) != end || end-first == segmentLines {
			break
		}
		end++
	}
	return end
}
