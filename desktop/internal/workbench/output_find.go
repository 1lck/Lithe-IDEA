package workbench

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pacing"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/textview"
)

const outputFindDefaultDebounce = 80 * time.Millisecond

type outputFindKey struct {
	query     string
	revision  uint64
	matchCase bool
	word      bool
	regex     bool
}

// outputFindMatch is one occurrence of the query in an outputBuffer, identified by its
// monotonic buffer line sequence number and UTF-8 byte range within that line.
type outputFindMatch struct {
	line int
	from int
	to   int
}

// outputFindLineRange is the byte slice of one match (or multi-line match segment) on a line.
type outputFindLineRange struct {
	from       int
	to         int
	matchIndex int
}

type outputFindSnapshot struct {
	start    int
	revision uint64
	lines    []string
}

// outputFind owns the state of one console's find bar and its Core-computed matches.
type outputFind struct {
	open        bool
	focus       bool
	refocus     bool
	pending     bool
	optionsOpen bool

	query       ui.Field
	queryID     gfx.ID
	returnFocus gfx.ID
	controls    []gfx.ID

	matchCase bool
	word      bool
	regex     bool

	key      outputFindKey
	computed bool

	matches   []outputFindMatch
	byLine    map[int][]outputFindLineRange
	current   int
	truncated bool
	failure   string

	generation uint64
	cancel     context.CancelFunc
	timer      *time.Timer
	// A negative debounce runs searches synchronously without a timer for deterministic tests.
	debounce time.Duration
	// pace is how long a search of the output takes, which is how long typing waits for it.
	pace pacing.Pace
}

func (f *outputFind) hasMatches() bool {
	return f != nil && f.open && len(f.byLine) > 0
}

func (f *outputFind) lineMatches(lineSeq int) []outputFindLineRange {
	if f == nil || !f.open || len(f.byLine) == 0 {
		return nil
	}
	return f.byLine[lineSeq]
}

// invalidate clears cached matches when the underlying output buffer is cleared while keeping
// the find bar open so the user can still close it or adjust the query.
func (f *outputFind) invalidate() {
	f.generation++
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	f.pending = false
	f.computed = false
	f.matches = nil
	f.byLine = nil
	f.current = 0
	f.truncated = false
	f.failure = ""
}

// dispose releases timers and in-flight searches when a console session or project closes.
func (f *outputFind) dispose() {
	f.invalidate()
	f.open = false
	f.focus = false
	f.refocus = false
	f.optionsOpen = false
	f.controls = nil
	f.returnFocus = gfx.ID{}
}

// snapshotOutputBuffer copies the immutable line strings from output on the window thread.
func snapshotOutputBuffer(output *outputBuffer) outputFindSnapshot {
	if output == nil {
		return outputFindSnapshot{}
	}
	lines := make([]string, output.count())
	for i := range lines {
		lines[i] = output.row(i).text
	}
	return outputFindSnapshot{
		start:    output.start,
		revision: output.revision,
		lines:    lines,
	}
}

// joinOutputSnapshot flattens snap into newline-separated UTF-8 bytes and records the starting
// byte offset of each line in the joined buffer.
func joinOutputSnapshot(snap outputFindSnapshot) ([]byte, []int) {
	if len(snap.lines) == 0 {
		return nil, nil
	}
	total := len(snap.lines) - 1
	for _, line := range snap.lines {
		total += len(line)
	}
	joined := make([]byte, 0, total)
	lineStarts := make([]int, len(snap.lines))
	for i, line := range snap.lines {
		lineStarts[i] = len(joined)
		joined = append(joined, line...)
		if i+1 < len(snap.lines) {
			joined = append(joined, '\n')
		}
	}
	return joined, lineStarts
}

// mapOutputFindMatches converts Core's byte ranges in the joined snapshot into per-match
// anchors and per-line highlight segments keyed by the outputBuffer sequence number.
func mapOutputFindMatches(snap outputFindSnapshot, lineStarts []int, ranges []core.EditorByteRange) ([]outputFindMatch, map[int][]outputFindLineRange) {
	if len(snap.lines) == 0 || len(ranges) == 0 {
		return nil, nil
	}
	matches := make([]outputFindMatch, 0, len(ranges))
	byLine := make(map[int][]outputFindLineRange)
	lineForOffset := func(offset int) int {
		idx := sort.Search(len(lineStarts), func(i int) bool { return lineStarts[i] > offset }) - 1
		return max(idx, 0)
	}
	for _, r := range ranges {
		firstLine := lineForOffset(r.Start)
		firstStart := lineStarts[firstLine]
		firstLineLen := len(snap.lines[firstLine])
		from := min(max(r.Start-firstStart, 0), firstLineLen)
		if r.End <= r.Start {
			matches = append(matches, outputFindMatch{
				line: snap.start + firstLine,
				from: from,
				to:   from,
			})
			continue
		}
		lastLine := lineForOffset(r.End - 1)
		matchIdx := len(matches)
		firstTo := min(max(r.End-firstStart, from), firstLineLen)
		matches = append(matches, outputFindMatch{
			line: snap.start + firstLine,
			from: from,
			to:   firstTo,
		})
		for li := firstLine; li <= lastLine; li++ {
			lineStart := lineStarts[li]
			lineLen := len(snap.lines[li])
			segFrom := min(max(r.Start-lineStart, 0), lineLen)
			segTo := min(max(r.End-lineStart, 0), lineLen)
			if segFrom >= segTo {
				continue
			}
			lineSeq := snap.start + li
			byLine[lineSeq] = append(byLine[lineSeq], outputFindLineRange{
				from:       segFrom,
				to:         segTo,
				matchIndex: matchIdx,
			})
		}
	}
	return matches, byLine
}

// overlayOutputFindSpans applies match highlight backgrounds onto base spans of one line,
// preserving existing text colors, styles, and clickable link spans.
func overlayOutputFindSpans(lineLen int, base []textview.Span, defaultColor gfx.Color, hits []outputFindLineRange, currentMatch int, matchBg, currentBg gfx.Color, dst []textview.Span) []textview.Span {
	if len(hits) == 0 || lineLen <= 0 {
		return append(dst, base...)
	}
	hitColor := func(matchIndex int) gfx.Color {
		if matchIndex == currentMatch {
			return currentBg
		}
		return matchBg
	}
	if len(base) == 0 {
		for _, h := range hits {
			from := min(max(h.from, 0), lineLen)
			to := min(max(h.to, 0), lineLen)
			if from >= to {
				continue
			}
			dst = append(dst, textview.Span{
				From:       from,
				To:         to,
				Color:      defaultColor,
				Background: hitColor(h.matchIndex),
			})
		}
		return dst
	}

	cuts := make([]int, 0, 2*(len(base)+len(hits)))
	for _, s := range base {
		from, to := min(max(s.From, 0), lineLen), min(max(s.To, 0), lineLen)
		if from < to {
			cuts = append(cuts, from, to)
		}
	}
	for _, h := range hits {
		from, to := min(max(h.from, 0), lineLen), min(max(h.to, 0), lineLen)
		if from < to {
			cuts = append(cuts, from, to)
		}
	}
	if len(cuts) == 0 {
		return dst
	}
	slices.Sort(cuts)
	cuts = slices.Compact(cuts)

	bi, hi := 0, 0
	for i := 0; i+1 < len(cuts); i++ {
		a, b := cuts[i], cuts[i+1]
		if a >= b {
			continue
		}
		for bi < len(base) && base[bi].To <= a {
			bi++
		}
		for hi < len(hits) && hits[hi].to <= a {
			hi++
		}
		hasBase := bi < len(base) && base[bi].From <= a && a < base[bi].To
		hasHit := hi < len(hits) && hits[hi].from <= a && a < hits[hi].to
		if !hasBase && !hasHit {
			continue
		}
		var span textview.Span
		if hasBase {
			span = base[bi]
		} else {
			span = textview.Span{Color: defaultColor}
		}
		span.From = a
		span.To = b
		if hasHit {
			span.Background = hitColor(hits[hi].matchIndex)
		}
		dst = append(dst, span)
	}
	return dst
}

// openOutputFind opens the console find bar, seeding it from a single-line console selection
// when available, and focuses and selects the query input.
func (a *App) openOutputFind(f *outputFind, view *textview.View, returnFocus gfx.ID, surface actionSurface) {
	if f == nil {
		return
	}
	if view != nil && view.Has() {
		selected := view.Text()
		if len(selected) > 0 && len(selected) <= searchSelectionMaxBytes && !strings.ContainsAny(selected, "\r\n") {
			f.query.SetText(selected)
		}
	}
	f.query.Select(0, utf8.RuneCountInString(f.query.Text()))
	if !returnFocus.IsZero() && returnFocus != f.queryID && !slices.Contains(f.controls, returnFocus) {
		f.returnFocus = returnFocus
	}
	f.open = true
	f.focus = true
	f.refocus = false
	f.computed = false
	a.performed("output.find.open", surface)
	a.invalidator.Invalidate()
}

// closeOutputFind hides the console find bar, cancels any pending search, and schedules
// focus restoration back to the console view.
func (a *App) closeOutputFind(f *outputFind, surface actionSurface) {
	if f == nil {
		return
	}
	wasOpen := f.open
	f.generation++
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	f.open = false
	f.focus = false
	f.pending = false
	f.computed = false
	f.optionsOpen = false
	f.matches = nil
	f.byLine = nil
	f.controls = nil
	f.current = 0
	f.truncated = false
	f.failure = ""
	if wasOpen {
		f.refocus = true
		a.performed("output.find.close", surface)
	}
	a.invalidator.Invalidate()
}

func (a *App) refreshOutputFind(p *project, f *outputFind, output *outputBuffer, view *textview.View) {
	if p == nil || f == nil || !f.open || output == nil {
		return
	}
	key := outputFindKey{
		query:     f.query.Text(),
		revision:  output.revision,
		matchCase: f.matchCase,
		word:      f.word,
		regex:     f.regex,
	}
	if f.computed && key == f.key {
		return
	}
	queryChanged := !f.computed ||
		key.query != f.key.query ||
		key.matchCase != f.key.matchCase ||
		key.word != f.key.word ||
		key.regex != f.key.regex
	f.key = key
	f.computed = true
	f.generation++
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}

	var anchor outputFindMatch
	hasAnchor := !queryChanged && f.current >= 0 && f.current < len(f.matches)
	if hasAnchor {
		anchor = f.matches[f.current]
	}

	if queryChanged {
		f.matches = nil
		f.byLine = nil
		f.current = 0
		f.truncated = false
		f.failure = ""
	}
	if key.query == "" || output.empty() {
		f.matches = nil
		f.byLine = nil
		f.current = 0
		f.truncated = false
		f.failure = ""
		f.pending = false
		return
	}

	gen := f.generation
	f.pending = true
	start := func() {
		a.runOutputFind(p, f, output, view, gen, queryChanged, hasAnchor, anchor)
	}
	if f.debounce < 0 {
		start()
		return
	}
	delay := f.debounce
	if delay == 0 {
		delay = f.pace.Wait(outputFindDefaultDebounce)
	}
	f.timer = time.AfterFunc(delay, func() {
		a.post(func(a *App) {
			if a.project == p && f.open && f.generation == gen {
				f.timer = nil
				start()
			}
		})
	})
}

func (a *App) runOutputFind(p *project, f *outputFind, output *outputBuffer, view *textview.View, gen uint64, queryChanged, hasAnchor bool, anchor outputFindMatch) {
	kernel, ok := a.kernel.(editorFindKernel)
	if !ok {
		f.pending = false
		return
	}
	if f.cancel != nil {
		f.cancel()
	}
	ctx, cancel := context.WithTimeout(p.ctx, kernelCallTimeout)
	f.cancel = cancel
	f.pending = true
	snap := snapshotOutputBuffer(output)
	request := core.EditorFindRequest{
		Query:         f.key.query,
		CaseSensitive: f.key.matchCase,
		WholeWord:     f.key.word,
		Regex:         f.key.regex,
	}
	a.background(p, kernelCallTimeout, func(context.Context) func(*App) {
		defer cancel()
		began := time.Now()
		joined, lineStarts := joinOutputSnapshot(snap)
		if len(joined) == 0 {
			return func(a *App) {
				a.applyOutputFind(p, f, output, view, gen, snap.revision, queryChanged, hasAnchor, anchor, nil, nil, false, nil)
			}
		}
		result, err := kernel.FindEditorText(ctx, joined, request)
		f.pace.Took(time.Since(began), err == nil)
		if err != nil {
			return func(a *App) {
				a.applyOutputFind(p, f, output, view, gen, snap.revision, queryChanged, hasAnchor, anchor, nil, nil, false, err)
			}
		}
		matches, byLine := mapOutputFindMatches(snap, lineStarts, result.Matches)
		return func(a *App) {
			a.applyOutputFind(p, f, output, view, gen, snap.revision, queryChanged, hasAnchor, anchor, matches, byLine, result.Truncated, nil)
		}
	})
}

func (a *App) applyOutputFind(
	p *project,
	f *outputFind,
	output *outputBuffer,
	view *textview.View,
	gen uint64,
	revision uint64,
	queryChanged bool,
	hasAnchor bool,
	anchor outputFindMatch,
	matches []outputFindMatch,
	byLine map[int][]outputFindLineRange,
	truncated bool,
	err error,
) {
	if a.project != p || !f.open || f.generation != gen {
		return
	}
	f.pending = false
	f.cancel = nil
	if output.revision != revision {
		// Output arrived while Core searched; the next draw will schedule a search on the new text.
		f.computed = false
		return
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		} // log-exempt: 用户取消：关闭或更新查询取消旧匹配。
		code := "failed"
		var failure *core.Error
		if errors.As(err, &failure) {
			code = failure.Details
		}
		if code != f.failure {
			a.operationFailed("output_find", err)
		}
		f.failure = code
		f.matches = nil
		f.byLine = nil
		f.current = 0
		f.truncated = false
		return
	}
	f.failure = ""
	f.matches = matches
	f.byLine = byLine
	f.truncated = truncated
	if len(matches) == 0 {
		f.current = 0
		return
	}
	if queryChanged {
		f.current = 0
		if view != nil {
			view.ScrollTo(matches[0].line)
		}
		return
	}
	if hasAnchor {
		f.current = restoreOutputFindMatch(matches, anchor)
		return
	}
	f.current = min(max(f.current, 0), len(matches)-1)
}

func restoreOutputFindMatch(matches []outputFindMatch, anchor outputFindMatch) int {
	for i, m := range matches {
		if m == anchor {
			return i
		}
	}
	for i, m := range matches {
		if m.line >= anchor.line {
			return i
		}
	}
	return len(matches) - 1
}

func (a *App) stepOutputFind(f *outputFind, view *textview.View, by int) {
	if f == nil || len(f.matches) == 0 || f.pending {
		return
	}
	n := len(f.matches)
	f.current = ((f.current+by)%n + n) % n
	if view != nil {
		view.ScrollTo(f.matches[f.current].line)
	}
	a.invalidator.Invalidate()
}

// closeOutputFindOnEscape closes the active Run, workflow output, Debug, or plugin VCS console
// find bar when Escape is pressed on one of its non-text controls (or its console when no text is
// selected).
func (a *App) closeOutputFindOnEscape(target gfx.ID) bool {
	p := a.project
	if p == nil || target.IsZero() {
		return false
	}
	tryClose := func(f *outputFind, view *textview.View) bool {
		if !f.open {
			return false
		}
		if slices.Contains(f.controls, target) || (target == f.returnFocus && (view == nil || !view.Has())) {
			a.closeOutputFind(f, surfaceShortcut)
			return true
		}
		return false
	}
	if at, ok := a.chrome.index[itemServices]; ok && a.chrome.isOpen(at) {
		if v := &p.panels.services.log; tryClose(&v.find, &v.console) {
			return true
		}
	}
	if a.chrome.isOpen(catalogIndex[itemRun]) {
		if p.runShowsOutput() {
			for _, output := range p.workflow.outputs {
				if output.id == p.workflow.selected && tryClose(&output.find, &output.view) {
					return true
				}
			}
		} else if _, run, ok := p.activeRunTab(); ok && run != nil {
			if tryClose(&run.find, &run.console) {
				return true
			}
		}
	}
	if a.chrome.isOpen(catalogIndex[itemDebug]) && (len(p.debug.adapters) > 0 || p.debug.loading) && p.debug.section == debugSectionConsole && p.debug.console != nil {
		if tryClose(&p.debug.console.find, &p.debug.console.view) {
			return true
		}
	}
	for id, view := range p.vcs.views {
		if view == nil || view.tab != vcsTabConsole || !view.console.find.open {
			continue
		}
		if index, ok := a.chrome.index[id]; ok && !a.chrome.isOpen(index) {
			continue
		}
		if tryClose(&view.console.find, &view.console.text) {
			return true
		}
	}
	return false
}
