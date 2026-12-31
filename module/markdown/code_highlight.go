package main

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdowncode"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/markdown"
)

const (
	maxCodeHighlightLines = 512
	maxCodeHighlightJobs  = 2
)

var moduleSyntaxRegistry = sync.OnceValue(syntax.NewRegistry)

type codeHighlightState struct {
	mu          sync.RWMutex
	tokens      markdowncode.Tokens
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

// A full cache stays stable across repaints. Reclaim it on a source change
// so new code can be highlighted without alternating between sets of lines.
func (c *codeHighlightState) trimOnEdit() {
	c.mu.RLock()
	full := len(c.tokens) >= maxCodeHighlightLines
	c.mu.RUnlock()
	if full {
		c.clear()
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
	w.invalidateImageLayouts()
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
		if _, ok := c.tokens[markdowncode.Key{Language: lang, Line: line}]; !ok {
			missing = true
			break
		}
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
		for raw := range strings.SplitSeq(block.Text, "\n") {
			if len(c.tokens) >= maxCodeHighlightLines {
				break
			}
			key := markdowncode.Key{Language: block.Language, Line: strings.TrimSuffix(raw, "\r")}
			if tokens, ok := found[key]; ok && key.Line != "" {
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

// highlightLiveCodeLine supplies zero-allocation syntax runs for editorview
// DocBlocks using the fixed MarkdownCodeClass palette slots.
func (w *previewWindow) highlightLiveCodeLine(info, line string, dst []components.MarkdownCodeRun) []components.MarkdownCodeRun {
	lang := markdowncode.Language(info, "")
	if lang == "" {
		return dst
	}
	w.codeHL.mu.RLock()
	tokens := w.codeHL.tokens[markdowncode.Key{Language: lang, Line: line}]
	w.codeHL.mu.RUnlock()
	if len(tokens) == 0 {
		return dst
	}
	for i, token := range tokens {
		start, end := int(token.Start), len(line)
		if i+1 < len(tokens) {
			end = int(tokens[i+1].Start)
		}
		if start < 0 || start >= end || end > len(line) {
			continue
		}
		class := markdownCodeClassForScope(token.Name)
		if class == 0 {
			continue
		}
		if n := len(dst); n > 0 && dst[n-1].Class == class && dst[n-1].End == start {
			dst[n-1].End = end
			continue
		}
		dst = append(dst, components.MarkdownCodeRun{Start: start, End: end, Class: class})
	}
	return dst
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

func markdownCodeClassForScope(name syntax.Name) components.MarkdownCodeClass {
	scope := name.String()
	switch {
	case strings.HasPrefix(scope, "comment"):
		return components.CodeComment
	case strings.HasPrefix(scope, "string"):
		return components.CodeString
	case strings.HasPrefix(scope, "constant.numeric"):
		return components.CodeNumber
	case strings.HasPrefix(scope, "keyword"), strings.HasPrefix(scope, "storage"):
		return components.CodeKeyword
	case strings.HasPrefix(scope, "entity.name.function"), strings.HasPrefix(scope, "support.function"):
		return components.CodeFunction
	case strings.HasPrefix(scope, "entity.other.attribute-name"):
		return components.CodeFlag
	case strings.HasPrefix(scope, "support.type.property-name"), strings.HasPrefix(scope, "entity.name.tag"):
		return components.CodeKey
	case strings.HasPrefix(scope, "variable"), strings.HasPrefix(scope, "entity.name.type"), strings.HasPrefix(scope, "support.type"), strings.HasPrefix(scope, "constant.language"):
		return components.CodeVariable
	default:
		return 0
	}
}
