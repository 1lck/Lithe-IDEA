package main

import (
	"context"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdowncode"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/markdown"
)

const (
	maxCodeHighlightLines = 2048
	maxCodeHighlightJobs  = 2
)

var moduleSyntaxRegistry = sync.OnceValue(syntax.NewRegistry)

type codeHighlightState struct {
	mu          sync.RWMutex
	tokens      markdowncode.Tokens
	access      map[markdowncode.Key]uint64
	clock       uint64
	pending     map[markdowncode.Block]struct{}
	queued      []markdowncode.Block
	running     int
	idleCh      chan struct{}
	version     atomic.Uint64
	seenVersion uint64
	palette     markdowncode.Palette
	ctx         context.Context
	cancel      context.CancelFunc
}

func (c *codeHighlightState) clear() {
	c.mu.Lock()
	cancel := c.cancel
	c.cancel = nil
	c.ctx = nil
	c.tokens = nil
	c.access = nil
	c.clock = 0
	c.pending = nil
	c.queued = nil
	c.running = 0
	if c.idleCh != nil {
		close(c.idleCh)
		c.idleCh = nil
	}
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// evictOldestLocked trims the least-recently-used lines down to target so
// large documents keep visible code highlighted instead of wiping the whole cache.
func (c *codeHighlightState) evictOldestLocked(target int) {
	if len(c.tokens) <= target {
		return
	}
	type entry struct {
		key  markdowncode.Key
		used uint64
	}
	entries := make([]entry, 0, len(c.tokens))
	for k := range c.tokens {
		entries = append(entries, entry{key: k, used: c.access[k]})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].used < entries[j].used })
	drop := len(entries) - target
	for i := range drop {
		delete(c.tokens, entries[i].key)
		delete(c.access, entries[i].key)
	}
}

// Reclaim the oldest quarter when the cache is near capacity so active code
// blocks remain highlighted across edits.
func (c *codeHighlightState) trimOnEdit() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.tokens) >= maxCodeHighlightLines {
		c.evictOldestLocked(maxCodeHighlightLines * 3 / 4)
	}
}

func (c *codeHighlightState) waitIdle(ctx context.Context) bool {
	for {
		c.mu.Lock()
		if c.running == 0 {
			c.mu.Unlock()
			return true
		}
		if c.idleCh == nil {
			c.idleCh = make(chan struct{})
		}
		ch := c.idleCh
		c.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return false
		}
	}
}

// syncCodeHighlights refreshes laid-out blocks when background highlighting has
// published new tokens since the previous frame.
func (w *previewWindow) syncCodeHighlights() {
	cur := w.codeHL.version.Load()
	if cur == w.codeHL.seenVersion {
		return
	}
	w.codeHL.seenVersion = cur
	w.invalidateCodeBlockLayouts()
}

// scheduleCodeHighlight runs TextMate lexical highlighting off the window
// thread for a fenced code block and publishes tokens atomically without
// interfering with host IPC callbacks.
func (w *previewWindow) scheduleCodeHighlight(info, text string) {
	if w.closed || text == "" || len(text) > maxLiveBlockBytes {
		return
	}
	lang := markdowncode.Language(info, "")
	if lang == "" {
		return
	}

	c := &w.codeHL
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.tokens) >= maxCodeHighlightLines || len(c.pending) >= maxCodeHighlightLines {
		return
	}
	block := markdowncode.Block{Language: lang, Text: text}
	if _, ok := c.pending[block]; ok {
		return
	}
	missing := false
	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if line == "" {
			continue
		}
		key := markdowncode.Key{Language: lang, Line: line}
		if _, ok := c.tokens[key]; !ok {
			missing = true
			break
		}
		c.clock++
		if c.access == nil {
			c.access = make(map[markdowncode.Key]uint64)
		}
		c.access[key] = c.clock
	}
	if !missing {
		return
	}
	if c.ctx == nil {
		c.ctx, c.cancel = context.WithCancel(context.Background())
		c.pending = make(map[markdowncode.Block]struct{})
	}
	c.pending[block] = struct{}{}
	// Preview schedules all fences in one pass. Bound the worker count
	// without dropping later fences while the first two are running.
	if c.running >= maxCodeHighlightJobs {
		c.queued = append(c.queued, block)
		return
	}
	c.running++
	ctx, wakes := c.ctx, w.wakes
	go func() {
		reg := moduleSyntaxRegistry()
		for ctx.Err() == nil {
			found := markdowncode.Highlight(ctx, reg, []markdowncode.Block{block})
			next, added := c.finish(ctx, block, found)
			if added && wakes != nil {
				wakes.Invalidate()
			}
			if next.Text == "" {
				return
			}
			block = next
		}
	}()
}

func (c *codeHighlightState) finish(ctx context.Context, block markdowncode.Block, found markdowncode.Tokens) (markdowncode.Block, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// clear may have already installed another document's work, even for
	// identical text. Its counter, tokens and waiters belong to that context.
	if c.ctx != ctx {
		return markdowncode.Block{}, false
	}
	delete(c.pending, block)
	before := len(c.tokens)
	if len(found) > 0 {
		if c.tokens == nil {
			c.tokens = make(markdowncode.Tokens, min(len(found), maxCodeHighlightLines))
		}
		if c.access == nil {
			c.access = make(map[markdowncode.Key]uint64, min(len(found), maxCodeHighlightLines))
		}
		for raw := range strings.SplitSeq(block.Text, "\n") {
			if len(c.tokens) >= maxCodeHighlightLines {
				break
			}
			key := markdowncode.Key{Language: block.Language, Line: strings.TrimSuffix(raw, "\r")}
			if tokens, ok := found[key]; ok && key.Line != "" {
				c.clock++
				c.access[key] = c.clock
				if _, exists := c.tokens[key]; !exists {
					c.tokens[key] = tokens
				}
			}
		}
	}
	added := len(c.tokens) != before
	if added {
		c.version.Add(1)
	}
	if len(c.tokens) >= maxCodeHighlightLines {
		c.queued = nil
		clear(c.pending)
	}
	if len(c.queued) > 0 {
		next := c.queued[0]
		c.queued[0] = markdowncode.Block{}
		c.queued = c.queued[1:]
		return next, added
	}
	c.running--
	if c.running == 0 && c.idleCh != nil {
		close(c.idleCh)
		c.idleCh = nil
	}
	return markdowncode.Block{}, added
}

// scheduleDocCodeHighlights queues background highlighting for all fenced code
// blocks present in the parsed split/preview document.
func (w *previewWindow) scheduleDocCodeHighlights(doc *markdown.Document) {
	if w.closed || doc == nil {
		return
	}
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		if b.Kind != markdown.Code || b.Text == "" {
			continue
		}
		lang := strings.ToLower(firstInfoWord(b.Info))
		if lang == "" || lang == "mermaid" || lang == "math" || lang == "tex" || lang == "latex" {
			continue
		}
		w.scheduleCodeHighlight(b.Info, b.Text)
	}
}

// highlightPreviewCodeLine supplies syntax runs for the split/preview
// MarkdownView using the dynamic Lithe theme palette.
func (w *previewWindow) highlightPreviewCodeLine(info, line string, dst []components.MarkdownCodeRun) []components.MarkdownCodeRun {
	if w.codeHL.palette.Theme == nil {
		return dst
	}
	w.codeHL.mu.RLock()
	defer w.codeHL.mu.RUnlock()
	if len(w.codeHL.tokens) == 0 {
		return dst
	}
	return w.codeHL.palette.Runs(w.codeHL.tokens, "", info, line, dst)
}
