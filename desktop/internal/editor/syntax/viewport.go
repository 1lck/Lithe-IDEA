package syntax

import (
	"context"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/textmate"
)

// viewportState keeps only states and candidates reached by explicit display requests.
// It has no dirty frontier that can silently advance to the end of a document.
type viewportState struct {
	states   []viewportCheckpoint
	parts    []viewportCandidates
	revision uint64
}

type viewportCheckpoint struct {
	line  int
	state *textmate.StateStack
}

type viewportCandidates struct {
	first, last int
	part        candidatePart
	states      []candidateLexState
	stopped     int
	stale       bool
}

func (v *viewportState) edit(text rope.Rope, first int) {
	at, _ := slices.BinarySearchFunc(v.states, first+1, func(p viewportCheckpoint, line int) int { return p.line - line })
	clear(v.states[at:])
	v.states = v.states[:at]
	// A changed start state invalidates every later candidate, even if its text survived.
	at, _ = slices.BinarySearchFunc(v.parts, first, func(p viewportCandidates, line int) int { return p.last - line })
	if at < len(v.parts) && v.parts[at].first < first {
		v.parts[at] = v.parts[at].clip(text, v.parts[at].first, first-1)
		at++
	}
	clear(v.parts[at:])
	v.parts = v.parts[:at]
}

func (v *viewportState) remember(line int, state *textmate.StateStack, capacity int) {
	at, found := slices.BinarySearchFunc(v.states, line, func(p viewportCheckpoint, line int) int { return p.line - line })
	if found {
		v.states[at].state = state
		return
	}
	// A view can visit arbitrarily many places. Retain only a bounded set of nearby states.
	if len(v.states) >= capacity {
		clear(v.states)
		v.states = v.states[:0]
		at = 0
	}
	v.states = slices.Insert(v.states, at, viewportCheckpoint{line, state})
}

func (h *Highlighter) viewportStartState(text rope.Rope, line int) *textmate.StateStack {
	if line == 0 {
		return nil
	}
	from := 0
	var state *textmate.StateStack
	at, found := slices.BinarySearchFunc(h.viewport.states, line, func(p viewportCheckpoint, line int) int { return p.line - line })
	if found {
		return h.viewport.states[at].state
	}
	if at > 0 {
		point := h.viewport.states[at-1]
		from, state = point.line, point.state
	}
	if line-from > replayLimit {
		// A distant jump never walks an unbounded prefix to recover lexical state.
		// As with the previous first-paint guess, enclosing indentation gives a bounded
		// approximation; no later document-wide correction is scheduled.
		return h.guessState(text, line)
	}
	for before := from; before < line; before++ {
		if h.ui.ctx.Err() != nil {
			return state
		}
		h.ui.out = h.ui.out[:0]
		state = h.ui.tokenize(text, before, state)
	}
	return state
}

// clip keeps the immutable slices and lexical boundaries of a surviving batch fragment.
func (item viewportCandidates) clip(text rope.Rope, first, last int) viewportCandidates {
	part := item.part
	start, end := uint32(text.LineStart(first)), uint32(text.LineStart(last+1))
	if last == text.LineCount()-1 {
		end = uint32(text.Len() + 1)
	}
	lo, _ := slices.BinarySearchFunc(part.brackets, start, func(b Bracket, offset uint32) int { return int(b.Offset) - int(offset) })
	hi, _ := slices.BinarySearchFunc(part.brackets, end, func(b Bracket, offset uint32) int { return int(b.Offset) - int(offset) })
	part.brackets = part.brackets[lo:hi]
	lo, _ = slices.BinarySearchFunc(part.variables, start, func(v Variable, offset uint32) int { return int(v.Start) - int(offset) })
	hi, _ = slices.BinarySearchFunc(part.variables, end, func(v Variable, offset uint32) int { return int(v.Start) - int(offset) })
	part.variables, part.roles = part.variables[lo:hi], part.roles[lo:hi]
	states := item.states[first-item.first : last-item.first+2]
	part.base, part.start, part.end = int(start), states[0], states[len(states)-1]
	if item.stopped > last {
		part.reason = ""
	}
	return viewportCandidates{first: first, last: last, part: part, states: states, stopped: item.stopped, stale: item.stale}
}

func (v *viewportState) storeCandidates(text rope.Rope, first, last int, part candidatePart, states []candidateLexState, stopped, capacity int, pins []LineRange) {
	lo, _ := slices.BinarySearchFunc(v.parts, first, func(p viewportCandidates, line int) int { return p.last - line })
	hi := lo
	for hi < len(v.parts) && v.parts[hi].first < last {
		hi++
	}
	var replacement [3]viewportCandidates
	count := 0
	if lo < hi && v.parts[lo].first < first {
		replacement[count] = v.parts[lo].clip(text, v.parts[lo].first, first-1)
		count++
	}
	replacement[count] = viewportCandidates{first: first, last: last - 1, part: part, states: slices.Clone(states), stopped: stopped}
	count++
	if hi > lo && v.parts[hi-1].last >= last {
		replacement[count] = v.parts[hi-1].clip(text, last, v.parts[hi-1].last)
		count++
	}
	v.parts = slices.Replace(v.parts, lo, hi, replacement[:count]...)
	// Preserve requested candidates before dropping offscreen batches to make room.
	brackets, variables := 0, 0
	for _, old := range v.parts {
		brackets += len(old.part.brackets)
		variables += len(old.part.variables)
	}
	if len(v.parts) > capacity || brackets > rainbowBracketMaxCount || variables > rainbowVariableMaxCount {
		v.parts = slices.DeleteFunc(v.parts, func(item viewportCandidates) bool {
			at, _ := slices.BinarySearchFunc(pins, item.first, func(span LineRange, line int) int { return span.Last - line })
			return at == len(pins) || pins[at].First > item.last
		})
	}
	brackets, variables = rainbowBracketMaxCount, rainbowVariableMaxCount
	for i := range v.parts {
		part := &v.parts[i].part
		if len(part.brackets) > brackets {
			part.brackets = slices.Clone(part.brackets[:brackets])
			part.bracketsOmitted = true
		}
		if len(part.variables) > variables {
			part.variables = slices.Clone(part.variables[:variables])
			part.roles = slices.Clone(part.roles[:variables])
			part.variablesOmitted = true
		}
		brackets -= len(part.brackets)
		variables -= len(part.variables)
	}
}

// Recomputed input can change a cached successor even when its text is unchanged.
// Keep offscreen fragments stale for a later request; propagate only through pinned lines.
func (v *viewportState) refreshSuccessor(last int, state candidateLexState, cache *tokenCache) {
	at, found := slices.BinarySearchFunc(v.parts, last, func(p viewportCandidates, line int) int { return p.first - line })
	if !found {
		return
	}
	next := &v.parts[at]
	next.stale = next.part.start != state
	if !next.stale {
		return
	}
	for _, span := range cache.pins {
		if span.First > next.last {
			break
		}
		for line := max(next.first, span.First); line <= min(next.last, span.Last); line++ {
			cache.markPending(line)
		}
	}
}

func (v *viewportState) candidateStartState(first int) candidateLexState {
	at, _ := slices.BinarySearchFunc(v.parts, first, func(p viewportCandidates, line int) int { return p.last - line })
	if at < len(v.parts) {
		part := v.parts[at]
		if part.first <= first && !part.stale {
			return part.states[first-part.first]
		}
	}
	if at > 0 {
		previous := v.parts[at-1]
		if previous.last+1 == first && !previous.stale {
			return previous.part.end
		}
	}
	return candidateLexState{}
}

func (h *Highlighter) stepViewport() bool {
	h.mu.Lock()
	if h.closed || h.syntax == nil || !h.hasWorkLocked() {
		h.running = false
		h.mu.Unlock()
		return false
	}
	text, gen, revision := h.text, h.gen, h.analysisRevision
	reset := h.reset
	h.reset = false
	var journal [64]highlightEdit
	edits := journal[:copy(journal[:], h.edits)]
	h.edits = h.edits[:0]
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel, h.processing = cancel, true
	h.mu.Unlock()
	defer cancel()

	if reset {
		clear(h.viewport.states)
		clear(h.viewport.parts)
		h.viewport.states = h.viewport.states[:0]
		h.viewport.parts = h.viewport.parts[:0]
	}
	for _, edit := range edits {
		h.viewport.edit(text, edit.start)
	}
	h.ui.ctx = ctx
	var offsets [segmentLines + 1]int
	var part candidatePart
	var states [segmentLines + 1]candidateLexState
	stopped := -1
	collect := h.collectCandidates && text.Len() <= RainbowBracketMaxBytes
	h.mu.Lock()
	if h.gen == gen && h.analysisRevision == revision && ctx.Err() == nil && h.viewport.revision != revision {
		h.viewport.revision = revision
		if collect {
			// Cached colors can outlive evicted or capped candidate batches. Revisit only
			// requested lines that need candidates, once per changed display request.
			for _, span := range h.cache.pins {
				for line := span.First; line <= span.Last; line++ {
					at, found := slices.BinarySearchFunc(h.viewport.parts, line, func(item viewportCandidates, line int) int {
						if item.last < line {
							return -1
						}
						if item.first > line {
							return 1
						}
						return 0
					})
					if !found || h.viewport.parts[at].stale || h.viewport.parts[at].part.bracketsOmitted || h.viewport.parts[at].part.variablesOmitted {
						h.cache.markPending(line)
					}
				}
			}
		}
	}
	first := -1
	if h.gen == gen && h.analysisRevision == revision && ctx.Err() == nil {
		first = h.cache.pendingLine()
	}
	last := first
	if first >= 0 {
		last = h.cache.pendingEnd(first)
	}
	h.mu.Unlock()
	if first >= 0 {
		state := h.viewportStartState(text, first)
		if ctx.Err() == nil {
			h.viewport.remember(first, state, h.cache.capacity)
		}
		variables := variableCandidates{rules: h.syntax.language.Candidates, limit: rainbowVariableMaxCount}
		variables.state = h.viewport.candidateStartState(first)
		part.start = variables.state
		part.base = text.LineStart(first)
		w := &h.ui
		w.out = w.out[:0]
		for line := first; line < last; line++ {
			if ctx.Err() != nil {
				last = line
				break
			}
			offsets[line-first] = len(w.out)
			states[line-first] = variables.state
			state = w.tokenize(text, line, state)
			if collect && part.reason == "" {
				if w.reason != "" {
					part.reason, stopped = w.reason, line
				} else {
					var complete bool
					part.brackets, complete = appendRainbowBrackets(part.brackets, w.line, w.tokens, text.LineStart(line), rainbowBracketMaxCount)
					part.bracketsOmitted = part.bracketsOmitted || !complete
					if !variables.appendLine(w.line, w.tokens, text.LineStart(line)) {
						part.variablesOmitted = true
					}
				}
			}
		}
		offsets[last-first] = len(w.out)
		part.end = variables.state
		states[last-first] = variables.state
		part.variables, part.roles = variables.ranges, variables.roles
		if ctx.Err() == nil {
			h.viewport.remember(last, state, h.cache.capacity)
		}
	}

	h.mu.Lock()
	h.processing = false
	h.cancel = nil
	changedFirst, changedLast := -1, -1
	if h.gen == gen && h.analysisRevision == revision && !h.closed && ctx.Err() == nil && first >= 0 {
		if collect {
			h.viewport.storeCandidates(text, first, last, part, states[:last-first+1], stopped, h.cache.capacity, h.cache.pins)
			h.viewport.refreshSuccessor(last, part.end, &h.cache)
		}
		for line := first; line < last; line++ {
			if !h.cache.has(line) {
				continue
			}
			if h.cache.put(line, h.ui.out[offsets[line-first]:offsets[line-first+1]]) {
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

// AnalysisRevision changes on a display request or edit, not on ordinary repaints.
// It lets background overlay consumers follow the same viewport without idle polling.
func (h *Highlighter) AnalysisRevision() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.analysisRevision
}

func (h *Highlighter) viewportCandidates(ctx context.Context, text rope.Rope) (CandidateSnapshot, error) {
	for {
		h.mu.Lock()
		if !h.text.Same(text) || h.closed {
			h.mu.Unlock()
			return CandidateSnapshot{}, context.Canceled
		}
		if !h.collectCandidates || h.syntax == nil || text.Len() > RainbowBracketMaxBytes {
			h.mu.Unlock()
			return CandidateSnapshot{}, nil
		}
		if !h.processing && !h.hasWorkLocked() {
			parts := make([]candidatePart, 0, len(h.viewport.parts))
			lines := make([]int32, 0, len(h.viewport.parts))
			var starts []int
			lastLine, pin := -2, 0
			for _, item := range h.viewport.parts {
				for pin < len(h.cache.pins) && h.cache.pins[pin].Last < item.first {
					pin++
				}
				for at := pin; at < len(h.cache.pins) && h.cache.pins[at].First <= item.last; at++ {
					span := h.cache.pins[at]
					first, last := max(item.first, span.First), min(item.last, span.Last)
					if first > last {
						continue
					}
					if first != lastLine+1 {
						starts = append(starts, len(parts))
					}
					lastLine = last
					parts = append(parts, item.clip(text, first, last).part)
					lines = append(lines, int32(first))
				}
			}
			h.mu.Unlock()
			var result CandidateSnapshot
			for i, first := range starts {
				last := len(parts)
				if i+1 < len(starts) {
					last = starts[i+1]
				}
				group, err := gatherCandidates(ctx, text, parts[first:last], lines[first:last])
				if err != nil {
					return CandidateSnapshot{}, err
				}
				if len(group.Brackets) > 0 {
					result.BracketGroups = append(result.BracketGroups, len(result.Brackets))
				}
				result.Brackets = append(result.Brackets, group.Brackets...)
				result.Variables = append(result.Variables, group.Variables...)
				for _, reason := range group.Reasons {
					if !slices.Contains(result.Reasons, reason) {
						result.Reasons = append(result.Reasons, reason)
					}
				}
			}
			if len(result.BracketGroups) <= 1 {
				result.BracketGroups = nil
			}
			return result, nil
		}
		if h.changed == nil {
			h.changed = make(chan struct{})
		}
		wake := h.changed
		h.mu.Unlock()
		select {
		case <-ctx.Done():
			return CandidateSnapshot{}, ctx.Err()
		case <-wake:
		}
	}
}
