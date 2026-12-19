package syntax

import (
	"context"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/textmate"
)

const (
	// maxLineBytes is how much of a line is tokenized, VS Code's
	// editor.maxTokenizationLineLength. Of a longer line, such as the one line of a minified
	// file, only that much of its start is colored: the rest is in the default style, and the
	// line leaves the state as it found it, since where it stopped is no line's end.
	maxLineBytes = 20000
	// DefaultLineLimit is how long tokenizing one line may take before it stops, the previous
	// editor's limit. The line keeps the tokens found so far and the next line starts in the
	// state the line started in, as VS Code's TextMate support does.
	DefaultLineLimit = 20 * time.Millisecond
	// replayLimit is how many lines before a line the highlighter tokenizes to learn its start
	// state; further from any known state it guesses one instead.
	replayLimit = 4 * segmentLines
	// guessWalkLimit bounds how far up guessing a start state looks for enclosing lines.
	guessWalkLimit = 2000
)

// Token is a run of a line in one style: it starts at byte Start and runs to the next token's
// start or the end of the line. Name is the token's name for a Theme.
type Token struct {
	Start int32
	Name  Name
}

// HighlighterOptions configure a Highlighter.
type HighlighterOptions struct {
	// CollectCandidates reuses worker tokens for bounded editor bracket/identifier indexing.
	CollectCandidates bool
	// OnChange is called when the tokens of lines from first to last may have changed after
	// they were last read, from the background goroutine or from SetSemantic's caller, never
	// with the highlighter's lock held. A view repaints those of them it shows.
	OnChange func(first, last int)
	// LineLimit bounds the time tokenizing one line may take; 0 means DefaultLineLimit and a
	// negative value means no limit.
	LineLimit time.Duration
	// CacheLines is how many lines' tokens are kept; 0 means a default of dozens of screens.
	CacheLines int
}

// Highlighter colors requested ranges of one document. Display tokens and nearby start
// states have bounded caches; an idle live view never advances a document-wide scan.
//
// Prepare, Line and Edit only read or invalidate the bounded display cache. One worker
// computes only requested display tokens, reusing bounded nearby start states.
// Pending lines remain readable in the default style and OnChange publishes their colors.
// Note: Core migration exception and performance boundary are tracked in issue #2555.
//
// Its methods are safe for concurrent use. A view calls Prepare and then Line for each line it
// paints, and Edit for each change of the text.
type Highlighter struct {
	syntax   *Syntax
	onChange func(first, last int)
	// background says changes start a goroutine; tests drive step themselves instead.
	background bool
	// fullDocument is reserved for explicit snapshot analysis, never live views.
	fullDocument     bool
	viewport         viewportState
	analysisRevision uint64

	mu            sync.Mutex
	text          rope.Rope
	gen           uint64
	cp            checkpoints
	cache         tokenCache
	ui            lineTokenizer
	running       bool
	closed        bool
	processing    bool
	cancel        context.CancelFunc
	changed       chan struct{}
	reset         bool
	edits         []highlightEdit
	prepared      bool
	preparedGen   uint64
	prepareRanges []LineRange
	// memo is the states of the line the UI side tokenized last, so that the next line, as
	// when scrolling down, starts from its end, and typing on it starts from its start.
	memo     memoState
	semantic semanticTokens
	// guess is scratch for guessing start states.
	guess []int

	worker            lineTokenizer
	candidates        candidateIndex
	collectCandidates bool
}

type highlightEdit struct {
	start, end, delta int
	candidates        bool
}

// memoState is the state a line starts in and the one it ends in, each nil when not known.
type memoState struct {
	gen        uint64
	line       int
	start, end *textmate.StateStack
	ok         bool
}

// lineTokenSource provides lexical tokens and reports whether a line reached its time limit.
type lineTokenSource interface {
	TokenizeLine([]textmate.Token, []byte, *textmate.StateStack, time.Duration) ([]textmate.Token, *textmate.StateStack, bool)
}

// lineTokenizer tokenizes lines into token pairs. Each goroutine needs its own.
type lineTokenizer struct {
	tz     lineTokenSource
	names  *classifier
	limit  time.Duration
	line   []byte
	tokens []textmate.Token
	out    []uint32
	reason string
	ctx    context.Context
}

// tokenize appends the tokens of line, starting in state, to t.out as start and Name pairs,
// merging neighbors of the same name, and returns the state the line ends in.
//
// Of a line longer than maxLineBytes only that much is read, so neither its copy nor a buffer
// the size of it outlives the call.
func (t *lineTokenizer) tokenize(text rope.Rope, line int, state *textmate.StateStack) *textmate.StateStack {
	t.reason = ""
	long := false
	if start := text.LineStart(line); text.LineEnd(line)-start > maxLineBytes {
		long = true
		end := start + maxLineBytes
		// Not through a character.
		for end > start && text.ByteAt(end)&0xC0 == 0x80 {
			end--
		}
		t.line = text.AppendRange(t.line[:0], start, end)
	} else {
		t.line = text.AppendLine(t.line[:0], line)
	}
	var tokens []textmate.Token
	var end *textmate.StateStack
	var stopped bool
	if tz, ok := t.tz.(interface {
		TokenizeLineContext(context.Context, []textmate.Token, []byte, *textmate.StateStack, time.Duration) ([]textmate.Token, *textmate.StateStack, bool)
	}); ok && t.ctx != nil {
		tokens, end, stopped = tz.TokenizeLineContext(t.ctx, t.tokens[:0], t.line, state, t.limit)
	} else {
		tokens, end, stopped = t.tz.TokenizeLine(t.tokens[:0], t.line, state, t.limit)
	}
	t.tokens = tokens
	if stopped {
		t.reason = "tokenization_timeout"
		end = state
	}
	first := len(t.out)
	for _, token := range tokens {
		name := uint32(t.names.name(token.Scopes))
		if len(t.out) > first && t.out[len(t.out)-1] == name {
			continue
		}
		t.out = append(t.out, uint32(token.Start), name)
	}
	if len(t.out) == first {
		t.out = append(t.out, 0, 0)
	}
	if long {
		// The rest of the line is plain, and the lines after it start as this one did.
		if t.out[len(t.out)-1] != 0 {
			t.out = append(t.out, uint32(len(t.line)), 0)
		}
		if t.reason == "" {
			t.reason = "line_too_long"
		}
		end = state
	}
	return end
}

// replay is the state line ends in when it starts in state, for a caller that wants no tokens.
// A line longer than maxLineBytes leaves the state as it found it and is not read.
func (t *lineTokenizer) replay(text rope.Rope, line int, state *textmate.StateStack) *textmate.StateStack {
	if text.LineEnd(line)-text.LineStart(line) > maxLineBytes {
		return state
	}
	t.out = t.out[:0]
	return t.tokenize(text, line, state)
}

// NewHighlighter returns a highlighter of text with syntax, or one that shows text plain when
// syntax is nil. It tokenizes requested ranges in the background; an unrequested document stays idle.
func NewHighlighter(syntax *Syntax, text rope.Rope, options HighlighterOptions) *Highlighter {
	return newHighlighter(syntax, text, options, true)
}

func newHighlighter(syntax *Syntax, text rope.Rope, options HighlighterOptions, background bool) *Highlighter {
	return makeHighlighter(syntax, text, options, background, false)
}

// newSnapshotHighlighter is for consumers that explicitly need a sequential snapshot.
// Live views must use NewHighlighter and only request their display ranges.
func newSnapshotHighlighter(syntax *Syntax, text rope.Rope, options HighlighterOptions) *Highlighter {
	return makeHighlighter(syntax, text, options, false, true)
}

func makeHighlighter(syntax *Syntax, text rope.Rope, options HighlighterOptions, background, fullDocument bool) *Highlighter {
	limit := options.LineLimit
	switch {
	case limit == 0:
		limit = DefaultLineLimit
	case limit < 0:
		limit = 0
	}
	capacity := options.CacheLines
	if capacity <= 0 {
		capacity = defaultCacheLines
	}
	h := &Highlighter{
		syntax:       syntax,
		onChange:     options.OnChange,
		background:   background,
		fullDocument: fullDocument,
		text:         text,
		cache:        newTokenCache(capacity),
	}
	if syntax != nil {
		h.ui = lineTokenizer{tz: syntax.grammar.NewTokenizer(), names: syntax.names, limit: limit}
		h.worker = lineTokenizer{tz: syntax.grammar.NewTokenizer(), names: syntax.names, limit: limit}
	}
	h.cp.reset()
	h.collectCandidates = options.CollectCandidates
	h.candidates.reset(options.CollectCandidates && syntax != nil && text.Len() <= RainbowBracketMaxBytes)
	h.mu.Lock()
	h.kickLocked()
	h.mu.Unlock()
	return h
}

// Syntax is the highlighter's syntax, nil for plain text.
func (h *Highlighter) Syntax() *Syntax { return h.syntax }

// Close stops the background work. The highlighter still answers, from what it has.
func (h *Highlighter) Close() {
	h.mu.Lock()
	h.closed = true
	h.cancelLocked()
	h.notifyLocked()
	h.mu.Unlock()
}

// SetText replaces the whole text, as when a file is reloaded: everything known is dropped.
func (h *Highlighter) SetText(text rope.Rope) {
	h.mu.Lock()
	h.text = text
	h.gen++
	h.cancelLocked()
	h.reset = true
	h.edits = h.edits[:0]
	h.notifyLocked()
	h.cache.clear()
	h.prepared = false
	h.analysisRevision++
	h.semantic = nil
	h.kickLocked()
	h.mu.Unlock()
}

// Edit tells the highlighter that text is its text with the bytes from start to oldEnd of
// its previous text replaced by those from start to newEnd.
func (h *Highlighter) Edit(text rope.Rope, start, oldEnd, newEnd int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	old := h.text
	startLine := old.LineOf(start)
	startCol := start - old.LineStart(startLine)
	endLine := old.LineOf(oldEnd)
	endCol := oldEnd - old.LineStart(endLine)
	newEndLine := text.LineOf(newEnd)
	newlines := newEndLine - startLine
	lastLen := newEnd - start
	if newlines > 0 {
		lastLen = newEnd - text.LineStart(newEndLine)
	}
	var firstByte byte
	if newEnd > start {
		firstByte = text.ByteAt(start)
	}
	delta := newlines - (endLine - startLine)

	h.text = text
	h.gen++
	h.cancelLocked()
	h.notifyLocked()
	// The checkpoint arrays belong to the worker. Moving a suffix after a newline must
	// never run on the input thread; a bounded edit journal preserves reuse there.
	if len(h.edits) == 64 {
		h.reset = true
		h.edits = h.edits[:0]
	}
	if !h.reset {
		h.edits = append(h.edits, highlightEdit{startLine, endLine, delta,
			h.collectCandidates && h.syntax != nil && text.Len() <= RainbowBracketMaxBytes})
	}
	if h.fullDocument {
		h.cache.remove(startLine, endLine)
		h.cache.shift(endLine, delta)
	} else {
		// Offscreen colors may depend on the changed start state. Drop the bounded
		// suffix instead of letting a later viewport reuse unconfirmed tokens.
		h.cache.remove(startLine, max(old.LineCount(), text.LineCount()))
	}
	h.analysisRevision++
	// Keep already displayed lines readable, but mark the visible suffix for recomputation.
	// An edit can change the state of every following line until the grammar converges; only
	// the bounded pinned range is needed for the next frame. Live views do no further scan.
	if h.syntax != nil && h.prepared && h.preparedGen != h.gen {
		for _, span := range h.cache.pins {
			first, last := max(startLine, span.First), min(span.Last, text.LineCount()-1)
			for line := first; line <= last; line++ {
				if !h.cache.has(line) {
					h.cache.request(line)
				} else {
					h.cache.markPending(line)
				}
			}
		}
	}
	if len(h.semantic) > 0 {
		h.semantic = h.semantic.edit(startLine, startCol, endLine, endCol, newlines, lastLen, firstByte)
	}
	h.kickLocked()
}

// LineRange is an inclusive range of zero-based document lines.
type LineRange struct{ First, Last int }

// Prepare requests a bounded window. It never executes a grammar on the caller's thread.
func (h *Highlighter) Prepare(first, last int) {
	visible := [1]LineRange{{first, last}}
	h.PrepareRanges(visible[:], nil)
}

// PrepareRanges protects visible source lines before using the remaining cache space for
// prefetch. Both inputs must be sorted, disjoint ranges; gaps, such as folded lines, consume
// no display cache entries. The inputs are copied into bounded, reusable scratch space.
func (h *Highlighter) PrepareRanges(visible, prefetch []LineRange) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ranges := h.prepareRanges[:0]
	room := h.cache.capacity
	lastLine := h.text.LineCount() - 1
	add := func(first, last int) {
		first, last = max(first, 0), min(last, lastLine)
		last = min(last, first+room-1)
		if first <= last {
			ranges = append(ranges, LineRange{first, last})
			room -= last - first + 1
		}
	}
	for _, span := range visible {
		if room == 0 {
			break
		}
		add(span.First, span.Last)
	}
	// Subtract the visible ranges before budgeting prefetch, so overlap never spends
	// space twice and cannot evict the far side of a fold.
	count, index := len(ranges), 0
	for _, span := range prefetch {
		if room == 0 {
			break
		}
		first := max(span.First, 0)
		for index < count && ranges[index].Last < first {
			index++
		}
		for i := index; i < count && ranges[i].First <= span.Last; i++ {
			add(first, min(span.Last, ranges[i].First-1))
			first = max(first, ranges[i].Last+1)
		}
		add(first, span.Last)
	}
	slices.SortFunc(ranges, func(a, b LineRange) int { return a.First - b.First })
	merged := ranges[:0]
	for _, span := range ranges {
		if n := len(merged); n > 0 && span.First <= merged[n-1].Last+1 {
			merged[n-1].Last = max(merged[n-1].Last, span.Last)
		} else {
			merged = append(merged, span)
		}
	}
	h.prepareRanges = merged
	if h.prepared && h.preparedGen == h.gen && slices.Equal(merged, h.cache.pins) {
		return
	}
	h.prepared, h.preparedGen = true, h.gen
	h.cache.pins = append(h.cache.pins[:0], merged...)
	if !h.fullDocument {
		h.cancelLocked()
		h.cache.dropOffscreenRequests()
		h.analysisRevision++
	}
	if h.syntax != nil && !h.closed {
		for _, span := range h.cache.pins {
			h.cache.requestRange(span.First, span.Last)
		}
		h.kickLocked()
	}
}

// Line appends cached lexical tokens with semantic tokens laid over them. A miss queues
// background work and returns a plain token; drawing never waits for a matcher.
func (h *Highlighter) Line(dst []Token, line int) []Token {
	return h.LineForTheme(dst, line, nil)
}

// LineForTheme preserves the origin of same-named tokens when separate
// semantic colors are present. Theme changes do not invalidate tokenization.
func (h *Highlighter) LineForTheme(dst []Token, line int, theme *Theme) []Token {
	h.mu.Lock()
	defer h.mu.Unlock()
	if line < 0 || line >= h.text.LineCount() {
		return dst
	}
	lexical := plainLine[:]
	if h.syntax != nil {
		if tokens, ok := h.cache.get(line); ok {
			lexical = tokens
		} else if !h.closed {
			h.cache.request(line)
			h.kickLocked()
		}
	}
	var marker Name
	if theme != nil && theme.semantic != nil {
		marker = semanticName
	}
	return h.overlayLocked(dst, line, lexical, marker)
}

// plainLine is the tokens of a line without syntax: one token with no name.
var plainLine = [2]uint32{0, 0}

// overlayLocked appends lexical, start and Name pairs, to dst with the semantic tokens of line
// laid over them, merging neighbors of the same name.
func (h *Highlighter) overlayLocked(dst []Token, line int, lexical []uint32, marker Name) []Token {
	si, se := h.semantic.lineRange(line)
	if si == se {
		for k := 0; k < len(lexical); k += 2 {
			dst = append(dst, Token{Start: int32(lexical[k]), Name: Name(lexical[k+1])})
		}
		return dst
	}
	length := h.text.LineEnd(line) - h.text.LineStart(line)
	first := len(dst)
	emit := func(start int, name Name) {
		if n := len(dst); n > first {
			if dst[n-1].Name == name {
				return
			}
			if int(dst[n-1].Start) == start {
				dst[n-1].Name = name
				if n-1 > first && dst[n-2].Name == name {
					dst = dst[:n-1]
				}
				return
			}
		}
		dst = append(dst, Token{Start: int32(start), Name: name})
	}
	for k := 0; k < len(lexical); k += 2 {
		start, name := int(lexical[k]), Name(lexical[k+1])
		end := length
		if k+2 < len(lexical) {
			end = int(lexical[k+2])
		}
		for at := start; at < end; {
			for si < se {
				if _, _, semEnd, _ := h.semantic.token(si); semEnd > at {
					break
				}
				si++
			}
			if si < se {
				_, semStart, semEnd, semName := h.semantic.token(si)
				if semStart <= at {
					emit(at, semName|marker)
					at = min(end, semEnd)
					continue
				}
				emit(at, name)
				at = min(end, semStart)
				continue
			}
			emit(at, name)
			at = end
		}
	}
	if len(dst) == first {
		// An empty line still has its one token.
		dst = append(dst, Token{Start: 0, Name: Name(lexical[1])})
	}
	return dst
}

// startState returns the state line starts in: from the line tokenized last when it is
// that line or the one before, else by tokenizing from the checkpoint or the last tokenized
// line before it when one is near, else a guess.
func (h *Highlighter) startState(text rope.Rope, gen uint64, line int) *textmate.StateStack {
	if line == 0 {
		return nil
	}
	m := h.memo
	known := m.ok && m.gen == gen
	switch {
	case known && m.line == line-1 && m.end != nil:
		return m.end
	case known && m.line == line && m.start != nil:
		return m.start
	}
	c := h.cp.find(line)
	from, state := int(h.cp.lines[c]), h.cp.states[c]
	switch {
	case !known || m.line >= line:
	case m.end != nil && m.line+1 >= from:
		from, state = m.line+1, m.end
	case m.start != nil && m.line >= from:
		from, state = m.line, m.start
	}
	if line-from > replayLimit {
		return h.guessState(text, line)
	}
	for l := from; l < line; l++ {
		if h.ui.ctx != nil && h.ui.ctx.Err() != nil {
			return state
		}
		state = h.ui.replay(text, l, state)
	}
	return state
}

// guessState guesses the state line starts in as VS Code does far from any known state: it
// tokenizes, from the initial state, just the lines above it that each are indented less than
// the one below, the lines that most likely open what line is in.
func (h *Highlighter) guessState(text rope.Rope, line int) *textmate.StateStack {
	indent := indentOf(text, line)
	if indent < 0 {
		indent = math.MaxInt
	}
	h.guess = h.guess[:0]
	for l := line - 1; indent > 0 && l >= 0 && line-l <= guessWalkLimit; l-- {
		if h.ui.ctx != nil && h.ui.ctx.Err() != nil {
			return nil
		}
		if ind := indentOf(text, l); ind >= 0 && ind < indent {
			h.guess = append(h.guess, l)
			indent = ind
		}
	}
	var state *textmate.StateStack
	for i := len(h.guess) - 1; i >= 0; i-- {
		if h.ui.ctx != nil && h.ui.ctx.Err() != nil {
			return state
		}
		state = h.ui.replay(text, h.guess[i], state)
	}
	return state
}

// indentOf returns the bytes of white space line starts with, or -1 for a blank line. It
// reads the line a leaf at a time and only up to its first other byte, so the one line of a
// minified file costs nothing.
func indentOf(text rope.Rope, line int) int {
	indent, offset := -1, 0
	text.Chunks(text.LineStart(line), text.LineEnd(line), func(chunk string) bool {
		for i := 0; i < len(chunk); i++ {
			if b := chunk[i]; b != ' ' && b != '\t' {
				indent = offset + i
				return false
			}
		}
		offset += len(chunk)
		return true
	})
	return indent
}

func (h *Highlighter) cancelLocked() {
	if h.cancel != nil {
		h.cancel()
	}
}

func (h *Highlighter) notifyLocked() {
	if h.changed != nil {
		close(h.changed)
		h.changed = nil
	}
}

func (h *Highlighter) hasWorkLocked() bool {
	// Checkpoint state belongs to the worker while processing is true. Returning before
	// touching it keeps the input path race-free when a worker is advancing a dirty segment.
	if h.processing {
		return true
	}
	return h.reset || len(h.edits) != 0 || h.fullDocument && h.cp.firstDirty < len(h.cp.lines) ||
		h.collectCandidates && !h.fullDocument && h.viewport.revision != h.analysisRevision || h.cache.pending != 0
}

func (h *Highlighter) kickLocked() {
	if h.background && !h.running && !h.closed && h.syntax != nil && h.hasWorkLocked() {
		h.running = true
		go h.run()
	}
}

func (h *Highlighter) run() {
	for h.step() {
	}
}

// applyEdits runs only on the worker, with no lock used by the display/input paths.
func (h *Highlighter) applyEdits(edits []highlightEdit) {
	for _, edit := range edits {
		enabled := edit.candidates
		if enabled && !h.candidates.enabled {
			h.cp.reset()
			h.candidates.reset(true)
		} else {
			lo := h.cp.find(edit.start) + 1
			hi := h.cp.find(edit.end) + 1
			h.candidates.remove(lo, hi)
			h.cp.edit(edit.start, edit.end, edit.delta)
			if enabled != h.candidates.enabled {
				h.candidates.reset(enabled)
			}
		}
	}
	if len(edits) != 0 {
		h.memo = memoState{}
	}
}

// step owns checkpoint/candidate mutation while processing is true. The foreground only
// appends edits and cancels the snapshot, so neither moving checkpoints nor matching can
// hold up drawing. At most one worker calls step at a time.
func (h *Highlighter) step() bool {
	if !h.fullDocument {
		return h.stepViewport()
	}
	h.mu.Lock()
	if h.closed || h.syntax == nil || !h.hasWorkLocked() {
		h.running = false
		h.mu.Unlock()
		return false
	}
	text, gen := h.text, h.gen
	reset := h.reset
	h.reset = false
	var journal [64]highlightEdit
	edits := journal[:copy(journal[:], h.edits)]
	h.edits = h.edits[:0]
	requested := h.cache.pendingLine()
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	h.processing = true
	h.mu.Unlock()
	defer cancel()

	if reset {
		h.cp.reset()
		h.candidates.reset(h.collectCandidates && text.Len() <= RainbowBracketMaxBytes)
		h.memo = memoState{}
	}
	h.applyEdits(edits)
	h.ui.ctx, h.worker.ctx = ctx, ctx
	from, limit := 0, 0
	var output []uint32
	var offsets [segmentLines + 1]int
	if requested >= 0 {
		from, limit = requested, min(requested+segmentLines, text.LineCount())
		state := h.startState(text, gen, from)
		w := &h.ui
		w.out = w.out[:0]
		for line := from; line < limit; line++ {
			if ctx.Err() != nil {
				limit = line
				break
			}
			offsets[line-from] = len(w.out)
			start := state
			state = w.tokenize(text, line, state)
			h.memo = memoState{gen: gen, line: line, start: start, end: state, ok: true}
		}
		offsets[limit-from] = len(w.out)
		output = w.out
	} else {
		i := h.cp.firstDirty
		count := text.LineCount()
		var state *textmate.StateStack
		from, state = int(h.cp.lines[i]), h.cp.states[i]
		to := h.cp.end(i, count)
		limit = min(to, from+segmentLines)
		collect := h.candidates.enabled
		var part candidatePart
		variables := variableCandidates{}
		bracketRoom := 0
		if collect {
			bracketRoom, variables.limit = h.candidates.room(i)
			part.bracketStart, part.variableStart = h.candidates.parts[i].bracketStart, h.candidates.parts[i].variableStart
			part.base = text.LineStart(from)
			variables.rules = h.syntax.language.Candidates
			if i > 0 {
				variables.state = h.candidates.parts[i-1].end
			}
			part.start = variables.state
		}
		w := &h.worker
		w.out = w.out[:0]
		for line := from; line < limit; line++ {
			if ctx.Err() != nil {
				limit = line
				break
			}
			offsets[line-from] = len(w.out)
			state = w.tokenize(text, line, state)
			if collect && part.reason == "" {
				if w.reason != "" {
					part.reason = w.reason
				} else {
					var complete bool
					part.brackets, complete = appendRainbowBrackets(part.brackets, w.line, w.tokens, text.LineStart(line), bracketRoom)
					part.bracketsOmitted = part.bracketsOmitted || !complete
					if !variables.appendLine(w.line, w.tokens, text.LineStart(line)) {
						part.variablesOmitted = true
					}
				}
			}
		}
		offsets[limit-from] = len(w.out)
		output = w.out
		// A cancelled pass leaves its checkpoint dirty and retries against the next snapshot.
		if ctx.Err() == nil {
			candidateChanged := false
			if collect {
				part.end = variables.state
				part.variables, part.roles = variables.ranges, variables.roles
				candidateChanged = i+1 < len(h.candidates.parts) && h.candidates.parts[i+1].start != part.end
				h.candidates.parts[i] = part
			}
			switch {
			case limit < to:
				h.cp.insert(i, limit, state, true)
				h.candidates.insert(i)
				h.cp.clean(i)
			case i+1 < len(h.cp.lines):
				if !state.Equal(h.cp.states[i+1]) || candidateChanged {
					h.cp.states[i+1] = state
					h.cp.dirty[i+1] = true
				}
				h.cp.clean(i)
			default:
				h.cp.clean(i)
			}
			if collect {
				h.candidates.bound(&h.cp, i)
			}
			if h.memo.line >= from {
				h.memo = memoState{}
			}
		}
	}

	h.mu.Lock()
	h.processing = false
	h.cancel = nil
	changedFirst, changedLast := -1, -1
	if h.gen == gen && !h.closed && ctx.Err() == nil {
		for line := from; line < limit; line++ {
			if !h.cache.has(line) {
				continue
			}
			if h.cache.put(line, output[offsets[line-from]:offsets[line-from+1]]) {
				if changedFirst < 0 {
					changedFirst = line
				}
				changedLast = line
			}
		}
	}
	more := !h.closed && h.hasWorkLocked()
	if !more {
		h.running = false
	}
	h.notifyLocked()
	onChange := h.onChange
	h.mu.Unlock()
	if changedFirst >= 0 && onChange != nil {
		onChange(changedFirst, changedLast)
	}
	return more
}

// Wait blocks a background consumer until requested colors are ready. Explicit snapshot
// analysis additionally waits for its checkpoints. UI callers use Prepare/Line instead; cancellation and closure are bounded.
func (h *Highlighter) Wait(ctx context.Context) error {
	for {
		h.mu.Lock()
		if h.closed {
			h.mu.Unlock()
			return context.Canceled
		}
		if h.syntax == nil || !h.processing && !h.hasWorkLocked() {
			h.mu.Unlock()
			return nil
		}
		if h.changed == nil {
			h.changed = make(chan struct{})
		}
		wake := h.changed
		h.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wake:
		}
	}
}

// SetSemantic lays a language server's semantic tokens of text over the lexical ones,
// replacing those laid before. It reports false, and drops the tokens, when the highlighter's
// text is no longer text: the server answered for a version since edited. The tokens are
// sorted and converted before the lock is taken, so a large answer never stalls painting.
func (h *Highlighter) SetSemantic(text rope.Rope, legend *SemanticLegend, tokens []SemanticToken) bool {
	return h.SetPreparedSemantic(PrepareSemantic(text, legend, tokens))
}

// SetPreparedSemantic lays tokens prepared by PrepareSemantic over the text they were prepared for,
// and reports whether that text is still the highlighter's. It takes no time in proportion to the
// tokens, so the window thread may apply them.
func (h *Highlighter) SetPreparedSemantic(prepared PreparedSemantic) bool {
	text := prepared.text
	h.mu.Lock()
	if !h.text.Same(text) {
		h.mu.Unlock()
		return false
	}
	h.semantic = prepared.tokens
	count := h.text.LineCount()
	onChange := h.onChange
	h.mu.Unlock()
	if onChange != nil {
		onChange(0, count-1)
	}
	return true
}

// ClearSemantic drops the semantic tokens, as when the language server stops.
func (h *Highlighter) ClearSemantic() {
	h.mu.Lock()
	had := len(h.semantic) > 0
	h.semantic = nil
	count := h.text.LineCount()
	onChange := h.onChange
	h.mu.Unlock()
	if had && onChange != nil {
		onChange(0, count-1)
	}
}
