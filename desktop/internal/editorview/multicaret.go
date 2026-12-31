package editorview

import (
	"slices"
	"sort"
	"strings"

	"github.com/vivaui/viva/gfx"
)

// Several carets, as IntelliJ IDEA has them. The primary selection is the view's anchor and
// caret, which everything that reads one selection (the status bar, find, the language
// server's requests, Vim) keeps using; the others are extra. Typing, deleting, Enter, Tab,
// pasting and the moving keys act at every caret: the single-caret code runs once per
// selection, from the last to the first so the offsets before each stay true, and the
// edits make one undo step. Selections that come to touch merge.
//
// The carets are added with Alt+Shift+click (a click on a caret takes it away), with Alt
// and a drag (one selection per line, a column selection), and with the occurrence and clone
// commands of the shortcut catalog (shortcuts.go): Add Selection for Next Occurrence, which first
// selects the word at the caret, Select All Occurrences, Unselect Occurrence and Clone Caret
// Above and Below. Escape goes back to one caret, as
// does a plain click, Select All, a move to a line and any edit the view did not make at every
// caret.

// span is one selection: its anchor and its caret.
type span struct{ anchor, caret int }

func (s span) lo() int { return min(s.anchor, s.caret) }
func (s span) hi() int { return max(s.anchor, s.caret) }

// precedes reports whether s can appear before next without a merge.
// Adjacent nonempty selections stay distinct. An empty caret merges.
func (s span) precedes(next span) bool {
	return s.hi() < next.lo() || s.hi() == next.lo() && s.anchor != s.caret && next.anchor != next.caret
}

// HasExtraCarets reports whether more than one caret is in the view.
func (v *View) HasExtraCarets() bool { return len(v.extra) > 0 }

// CaretLines are the zero-based lines of every caret and selection anchor, ascending and without
// repeats: the lines a fold the view did not ask for must leave shown.
func (v *View) CaretLines() []int {
	lines := make([]int, 0, 2+2*len(v.extra))
	lines = append(lines, v.text.LineOf(v.anchor), v.text.LineOf(v.caret))
	for _, s := range v.extra {
		lines = append(lines, v.text.LineOf(s.anchor), v.text.LineOf(s.caret))
	}
	slices.Sort(lines)
	return slices.Compact(lines)
}

// ClearExtraCarets goes back to the primary caret alone.
func (v *View) ClearExtraCarets() {
	if len(v.extra) > 0 {
		v.extra = nil
		v.blinkFrom = v.clock
	}
}

// spans lists every selection in text order and says which one is the primary.
func (v *View) spans() ([]span, int) {
	p := span{v.anchor, v.caret}
	primary := sort.Search(len(v.extra), func(i int) bool { return v.extra[i].lo() >= p.lo() })
	// Keep the previous stable ordering for a host-set selection that
	// starts at the same byte as an existing selection.
	if primary < len(v.extra) && v.extra[primary].lo() == p.lo() && v.extra[primary] != p {
		primary++
	}
	all := make([]span, len(v.extra)+1)
	copy(all, v.extra[:primary])
	all[primary] = p
	copy(all[primary+1:], v.extra[primary:])
	return all, primary
}

// setSpans takes ownership of the ordered selections in all. Selections
// that overlap or touch merge; the merged one is primary when either was.
func (v *View) setSpans(all []span, primary int) {
	size := v.text.Len()
	merged := all[:0]
	mergedPrimary := 0
	for i, s := range all {
		s.anchor, s.caret = min(max(s.anchor, 0), size), min(max(s.caret, 0), size)
		if n := len(merged); n > 0 {
			last := merged[n-1]
			if !last.precedes(s) {
				lo, hi := last.lo(), max(last.hi(), s.hi())
				if last.caret < last.anchor {
					merged[n-1] = span{hi, lo}
				} else {
					merged[n-1] = span{lo, hi}
				}
				if i == primary {
					mergedPrimary = n - 1
				}
				continue
			}
		}
		if i == primary {
			mergedPrimary = len(merged)
		}
		merged = append(merged, s)
	}
	p := merged[mergedPrimary]
	v.anchor, v.caret = p.anchor, p.caret
	v.extra = slices.Delete(merged, mergedPrimary, mergedPrimary+1)
	if len(v.extra) == 0 {
		v.extra = nil
	}
}

// eachCaret runs op once for every selection, with that selection as the view's own, from the
// last to the first; the edits it makes are one undo step. It reports whether op said it acted.
func (v *View) eachCaret(op func() bool) bool {
	all, primary := v.spans()
	if !v.multiEdit {
		// The undo step the edits make restores every selection as it was before them.
		v.multiEdit, v.multiUndo, v.multiBefore = true, false, v.snapshot()
		defer func() {
			v.multiEdit = false
			v.multiBefore = snapshot{}
		}()
	}
	goal := v.goal
	acted := false
	shift := 0
	for i := len(all) - 1; i >= 0; i-- {
		v.anchor, v.caret = all[i].anchor, all[i].caret
		v.extra = nil
		if i == primary {
			v.goal = goal
		} else {
			v.goal = -1
		}
		before := v.text.Len()
		if op() {
			acted = true
		}
		shift += v.text.Len() - before
		if i == primary {
			goal = v.goal
		}
		// Record each caret relative to the original document length.
		// Adding the final shift leaves just the edits to its left.
		all[i] = span{v.anchor - shift, v.caret - shift}
	}
	for i := range all {
		all[i].anchor += shift
		all[i].caret += shift
	}
	v.setSpans(all, primary)
	v.goal = goal
	v.moved()
	v.goal = goal
	return acted
}

// multiKey runs a key at every caret, when there is more than one. Escape goes back to one.
func (v *View) multiKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if len(v.extra) == 0 {
		return gfx.EventResult{}, false
	}
	if event.Key == gfx.KeyEscape {
		v.ClearExtraCarets()
		v.moved()
		return handled, true
	}
	var result gfx.EventResult
	ok := v.eachCaret(func() bool {
		r, took := v.key(event)
		if took {
			result = r
		}
		return took
	})
	return result, ok
}

// insertAll puts text in place of every selection. A paste of as many lines as there are
// carets gives each caret its own line.
func (v *View) insertAll(text string, kind editKind, paste bool) {
	parts := []string(nil)
	if paste {
		lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
		if len(lines) == len(v.extra)+1 {
			parts = lines
		}
	}
	index := len(v.extra) + 1
	v.eachCaret(func() bool {
		index--
		piece := text
		if parts != nil {
			piece = parts[index]
		}
		v.insert(piece, kind)
		return true
	})
}

// selectedTexts is the text of every selection, in text order, one per line.
func (v *View) selectedTexts() string {
	all, _ := v.spans()
	size := len(all) - 1
	for _, s := range all {
		size += s.hi() - s.lo()
	}
	var text strings.Builder
	text.Grow(size)
	for i, s := range all {
		if i > 0 {
			text.WriteByte('\n')
		}
		v.text.Chunks(s.lo(), s.hi(), func(chunk string) bool {
			text.WriteString(chunk)
			return true
		})
	}
	return text.String()
}

// toggleCaret adds a caret at offset, or takes away the one there.
func (v *View) toggleCaret(offset int) {
	all, primary := v.spans()
	for i, s := range all {
		if s.lo() <= offset && offset <= s.hi() && len(all) > 1 {
			all = slices.Delete(all, i, i+1)
			if i == primary {
				primary = len(all) - 1
			} else if i < primary {
				primary--
			}
			v.setSpans(all, primary)
			v.moved()
			return
		}
	}
	all = append(all, span{offset, offset})
	slices.SortStableFunc(all, func(a, b span) int { return a.lo() - b.lo() })
	v.setSpans(all, slices.Index(all, span{offset, offset}))
	v.moved()
}

// columnSelect selects, on every line from the one of from to the one of to, the columns
// between theirs: a column selection made by a drag with Alt.
func (v *View) columnSelect(fromX, fromY, toX, toY float32) {
	fromRow := v.rowAt(fromY)
	toRow := v.rowAt(toY)
	fromCells := max((fromX-v.textLeft+v.scrollX)/max(v.cellW, 1), 0)
	toCells := max((toX-v.textLeft+v.scrollX)/max(v.cellW, 1), 0)
	step := 1
	if toRow < fromRow {
		step = -1
	}
	var all []span
	for row := fromRow; ; row += step {
		dr := v.displayRowAt(row)
		if dr.kind != displayDocBlock {
			start := v.text.LineStart(dr.line)
			a := start + v.columnOnRow(dr.line, dr.sub, fromCells)
			c := start + v.columnOnRow(dr.line, dr.sub, toCells)
			all = append(all, span{a, c})
		}
		if row == toRow {
			break
		}
	}
	if len(all) == 0 {
		return
	}
	primary := len(all) - 1
	slices.SortStableFunc(all, func(a, b span) int { return a.lo() - b.lo() })
	if step < 0 {
		primary = 0
	}
	v.setSpans(all, primary)
	v.lastKind = editOther
	v.moved()
}

// rowAt is the row under y.
func (v *View) rowAt(y float32) int {
	row := int((y - v.area.Y + v.scroll) / max(v.lineH, 1))
	return min(max(row, 0), v.rowCount()-1)
}

// AddNextOccurrence selects the next occurrence of the primary selection's text as another
// selection, which becomes primary; with nothing selected it selects the word at the caret.
// The search goes on from the start of the text after its end.
func (v *View) AddNextOccurrence() bool {
	start, end := v.Selection()
	if start == end {
		from, to := v.wordAt(v.caret)
		if from == to {
			return false
		}
		v.anchor, v.caret = from, to
		v.moved()
		return true
	}
	needle, _ := v.text.Substring(start, end)
	// When the primary follows all other selections, appending it is
	// enough. A touching empty caret still needs the general merge.
	var all []span
	primary := span{v.anchor, v.caret}
	from := primary.hi()
	if n := len(v.extra); n > 0 {
		last := v.extra[n-1]
		if !last.precedes(primary) {
			all, _ = v.spans()
			from = all[len(all)-1].hi()
		}
	}
	at := v.firstMatch(from, v.text.Len(), needle)
	if all == nil && at >= 0 {
		// The saved search can share extra's backing array, especially
		// after an UnselectOccurrence shortened the active slice.
		v.occurrences = occurrenceSet{}
		v.extra = append(v.extra, primary)
		v.anchor, v.caret = at, at+len(needle)
		v.moved()
		return true
	}
	if all == nil {
		all, _ = v.spans()
	}
	if at < 0 {
		at = v.wrappedMatch(needle, all)
		if at < 0 {
			return false
		}
	}
	i := sort.Search(len(all), func(i int) bool { return all[i].lo() >= at })
	v.setSpans(slices.Insert(all, i, span{at, at + len(needle)}), i)
	v.moved()
	return true
}

// On wrap, only search the gaps between the ordered selections.
func (v *View) wrappedMatch(needle string, taken []span) int {
	from := 0
	for _, s := range taken {
		if at := v.firstMatch(from, s.lo(), needle); at >= 0 {
			return at
		}
		from = max(from, s.hi())
	}
	return -1
}

func (v *View) firstMatch(start, end int, needle string) int {
	at := -1
	v.text.Matches(start, end, needle, func(offset int) bool {
		at = offset
		return false
	})
	return at
}

const (
	minOccurrenceDocument = 64 << 10
	maxOccurrenceNeedle   = 256
	maxOccurrenceSpans    = 16 << 10 // 256 KiB of ranges on 64-bit hosts
)

// Keep the last search on a large document until its text changes. The
// selections already hold every match except the primary. Save its slot
// so a later search can restore the ordered list in the same storage.
type occurrenceSet struct {
	needle  string
	extra   []span
	primary span
	index   int
}

// SelectAllOccurrences selects every occurrence of the primary selection's text (of the word at
// the caret, when nothing is selected).
func (v *View) SelectAllOccurrences() bool {
	start, end := v.Selection()
	if start == end {
		start, end = v.wordAt(v.caret)
		if start == end {
			return false
		}
	}
	needle, _ := v.text.Substring(start, end)
	if needle == "" {
		return false
	}
	last := v.occurrences
	if last.needle != needle {
		all := v.matchSpans(needle)
		if len(all) == 0 {
			return false
		}
		last = occurrenceSet{}
		if v.text.Len() >= minOccurrenceDocument && cap(all) <= maxOccurrenceSpans && len(needle) <= maxOccurrenceNeedle {
			// A substring may refer to the entire source buffer.
			last.needle = strings.Clone(needle)
		}
		last.selectPrimary(all, start)
	} else if start != last.primary.anchor {
		all := slices.Insert(last.extra, last.index, last.primary)
		last.selectPrimary(all, start)
	}
	if last.needle != "" {
		v.occurrences = last
	} else {
		v.occurrences = occurrenceSet{}
	}
	v.anchor, v.caret = last.primary.anchor, last.primary.caret
	v.extra = last.extra
	v.moved()
	return true
}

func (set *occurrenceSet) selectPrimary(all []span, start int) {
	i := sort.Search(len(all), func(i int) bool { return all[i].anchor >= start })
	if i == len(all) || all[i].anchor != start {
		// An overlapping selection can fall between disjoint matches.
		i = 0
	}
	set.index, set.primary = i, all[i]
	set.extra = slices.Delete(all, i, i+1)
	if len(set.extra) == 0 {
		set.extra = nil
	}
}

func (v *View) matchSpans(needle string) []span {
	all := v.extra[:0]
	if cap(v.occurrences.extra) > cap(all) {
		all = v.occurrences.extra[:0]
	}
	v.text.Matches(0, v.text.Len(), needle, func(at int) bool {
		// Estimate density once, after enough matches to justify reserving
		// space. Bound the estimate for files with a dense header.
		const sample = 64
		if len(all) == sample && cap(all) == sample {
			spacing := at / sample
			estimate := min(v.text.Len()/spacing, maxOccurrenceSpans)
			all = slices.Grow(all, estimate-sample)
		}
		all = append(all, span{at, at + len(needle)})
		return true
	})
	return all
}

// UnselectOccurrence takes back the selection Add Selection for Next Occurrence added last
// (the primary one); the one before it becomes primary.
func (v *View) UnselectOccurrence() bool {
	if len(v.extra) == 0 {
		return false
	}
	n := len(v.extra) - 1
	if last := v.extra[n]; last.lo() < min(v.anchor, v.caret) {
		v.anchor, v.caret = last.anchor, last.caret
		v.extra = v.extra[:n]
		if n == 0 {
			v.extra = nil
		}
	} else {
		all, primary := v.spans()
		all = slices.Delete(all, primary, primary+1)
		v.setSpans(all, max(primary-1, 0))
	}
	v.moved()
	return true
}

// CloneCaretAbove adds a caret on the line above the primary one, in its column, and makes it the primary.
func (v *View) CloneCaretAbove() bool { return v.cloneCaret(-1) }

// CloneCaretBelow adds a caret on the line below the primary one, in its column, and makes it the primary.
func (v *View) CloneCaretBelow() bool { return v.cloneCaret(1) }

// cloneCaret adds a caret at the primary's column on the line dir lines away, when there is one.
func (v *View) cloneCaret(dir int) bool {
	target := v.text.LineOf(v.caret) + dir
	if target < 0 || target >= v.text.LineCount() {
		return false
	}
	at := v.offsetAtCell(target, v.cellOf(v.caret))
	all, _ := v.spans()
	all = append(all, span{at, at})
	slices.SortStableFunc(all, func(a, b span) int { return a.lo() - b.lo() })
	v.setSpans(all, slices.Index(all, span{at, at}))
	v.moved()
	return true
}

// Extra selections are ordered and disjoint, including after undo. Skip
// selections above the viewport, retaining any that extend into it.
func (v *View) extraFrom(start int) []span {
	i := sort.Search(len(v.extra), func(i int) bool { return v.extra[i].hi() >= start })
	return v.extra[i:]
}

// paintExtraCarets draws the extra selections' carets; their selections are drawn with the
// primary's (see Paint).
func (v *View) paintExtraCarets(canvas *gfx.Canvas, look Look, firstLine, lastLine int) {
	primary := v.caret
	start, end := v.text.LineStart(firstLine), v.text.LineEnd(lastLine)
	for _, s := range v.extraFrom(start) {
		if s.caret > end {
			break
		}
		if s.caret < start {
			continue
		}
		v.caret = s.caret
		if x, y, ok := v.caretPoint(); ok {
			v.paintConfiguredCaret(canvas, x, y, look.Caret)
		}
	}
	v.caret = primary
}

// extraSelectionCells is the cells of line l the extra selections cover, as ranges.
func (v *View) extraSelectionCells(l lineRef, out [][2]int) [][2]int {
	out = out[:0]
	for _, s := range v.extraFrom(l.start) {
		if s.lo() > l.start+l.size {
			break
		}
		if from, to := v.selectionCells(l, s.lo(), s.hi()); to > from {
			out = append(out, [2]int{from, to})
		}
	}
	return out
}
