package term

import (
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/text/find"
)

// BufferPosition is one cell position in the retained terminal buffer. Line 0
// is the oldest scrollback line; screen lines follow the history.
type BufferPosition struct {
	Line   int
	Column int
}

// SearchMatch is one match. End is exclusive. A match
// may cross rows only where the terminal soft-wrapped them.
type SearchMatch struct {
	Start BufferPosition
	End   BufferPosition
}

// SearchOptions says how a search reads its query: whether case matters, whether
// a match must stand as a whole word, and whether the query is a regular
// expression. The zero value is the default a plain find bar uses: a
// case-insensitive literal search.
type SearchOptions struct {
	MatchCase bool
	WholeWord bool
	Regexp    bool
}

// Search finds case-insensitive matches in retained terminal text, reusing dst.
// At most limit matches are retained; truncated reports that more existed. Empty queries,
// nonpositive limits and queries containing a line break return no matches.
func (t *Terminal) Search(dst []SearchMatch, query string, limit int) ([]SearchMatch, bool) {
	return t.SearchWith(dst, query, SearchOptions{}, limit)
}

// SearchWith is Search reading the query through options.
func (t *Terminal) SearchWith(dst []SearchMatch, query string, options SearchOptions, limit int) ([]SearchMatch, bool) {
	dst = dst[:0]
	if limit <= 0 {
		return dst, false
	}
	truncated := false
	t.search(query, options, 0, t.bufferLineCount(), func(match SearchMatch) {
		if len(dst) < limit {
			dst = append(dst, match)
		} else {
			truncated = true
		}
	})
	return dst, truncated
}

// SearchFrom retains up to limit case-insensitive matches in search order from
// line, wrapping once. Results are returned in buffer order with the first index.
// A match that spans the starting line is eligible in either direction.
func (t *Terminal) SearchFrom(dst []SearchMatch, query string, limit, line int, backward bool) ([]SearchMatch, int, bool) {
	return t.SearchFromWith(dst, query, SearchOptions{}, limit, line, backward)
}

// SearchFromWith is SearchFrom reading the query through options.
func (t *Terminal) SearchFromWith(dst []SearchMatch, query string, options SearchOptions, limit, line int, backward bool) ([]SearchMatch, int, bool) {
	dst = dst[:0]
	if limit <= 0 {
		return dst, -1, false
	}

	var before, after searchWindow
	before.matches = dst
	total := 0
	t.search(query, options, 0, t.bufferLineCount(), func(match SearchMatch) {
		total++
		earlier := match.End.Line < line
		if backward {
			earlier = match.Start.Line <= line
		}
		if earlier {
			before.add(match, limit, backward)
		} else {
			after.add(match, limit, backward)
		}
	})
	lo, hi := before.ordered(), after.ordered()
	if total == 0 {
		return lo, -1, false
	}
	if backward {
		hi = hi[max(0, len(hi)-(limit-len(lo))):]
		first := len(lo) - 1
		if first < 0 {
			first = len(hi) - 1
		}
		return append(lo, hi...), first, total > limit
	}
	lo = lo[:min(len(lo), limit-len(hi))]
	first := 0
	if len(hi) != 0 {
		first = len(lo)
	}
	return append(lo, hi...), first, total > limit
}

// SearchView finds case-sensitive matches in the visible rows, reusing dst.
func (t *Terminal) SearchView(dst []SearchMatch, query string) []SearchMatch {
	dst = dst[:0]
	t.search(query, SearchOptions{MatchCase: true}, t.ViewLine(0), t.ViewLine(t.rows-1)+1, func(match SearchMatch) {
		dst = append(dst, match)
	})
	return dst
}

// ValidateSearch reports whether query can be searched with options. Only a
// regular expression can be invalid; a literal query always parses, and an empty
// one is not an error.
func ValidateSearch(query string, options SearchOptions) error {
	if query == "" || !options.Regexp {
		return nil
	}
	_, err := find.Compile(query, find.Options{CaseSensitive: options.MatchCase, WholeWord: options.WholeWord, Regexp: true})
	return err
}

type searchWindow struct {
	matches []SearchMatch
	next    int
}

func (w *searchWindow) add(match SearchMatch, limit int, keepLast bool) {
	if len(w.matches) < limit {
		w.matches = append(w.matches, match)
	} else if keepLast {
		w.matches[w.next] = match
		w.next = (w.next + 1) % limit
	}
}

func (w searchWindow) ordered() []SearchMatch {
	if w.next == 0 {
		return w.matches
	}
	slices.Reverse(w.matches[:w.next])
	slices.Reverse(w.matches[w.next:])
	slices.Reverse(w.matches)
	return w.matches
}

// search scans a half-open buffer line range. The default literal path runs the
// terminal's own KMP over the cell stream; a regexp or whole-word query is read
// by text/find over each logical line's text, so expression syntax and word
// boundaries mean the same here as in the editor's find.
func (t *Terminal) search(query string, options SearchOptions, first, last int, add func(SearchMatch)) {
	if query == "" || strings.ContainsAny(query, "\r\n") {
		return
	}
	if options.Regexp || options.WholeWord {
		t.searchCompiled(query, options, first, last, add)
		return
	}
	matchCase := options.MatchCase
	needle := []rune(query)
	for index, value := range needle {
		if !matchCase {
			needle[index] = unicode.ToLower(value)
		}
	}
	prefix := searchPrefix(needle)
	starts := make([]BufferPosition, len(needle))
	matched, next := 0, 0

	emit := func(value rune, start, end BufferPosition) {
		if !matchCase {
			value = unicode.ToLower(value)
		}
		for matched > 0 && needle[matched] != value {
			matched = prefix[matched-1]
		}
		if needle[matched] != value {
			return
		}
		// A complete match fills the ring with consecutive positions. A miss
		// that leaves no prefix cannot supply a start, even across soft wraps.
		matched++
		starts[next] = start
		next++
		if next == len(starts) {
			next = 0
		}
		if matched != len(needle) {
			return
		}
		add(SearchMatch{Start: starts[next], End: end})
		matched = prefix[matched-1]
	}

	var scanRow line
	for lineIndex := first; lineIndex < last; lineIndex++ {
		line := t.scanLine(lineIndex, &scanRow)
		used := retainedLineUsedCells(line)
		mark := 0
		for column := 0; column < used; column++ {
			cell := line.cells[column]
			if cell.Attr&WideTail != 0 {
				continue
			}
			width := 1
			if cell.Attr&WideHead != 0 {
				width = 2
			}
			value := cell.R
			if value == 0 || value < 0x20 || value >= 0x7f && value < 0xa0 || cell.Attr&Hidden != 0 {
				value = ' '
			}
			position := BufferPosition{Line: lineIndex, Column: column}
			end := BufferPosition{Line: lineIndex, Column: min(column+width, t.cols)}
			emit(value, position, end)
			for mark < len(line.marks) && int(line.marks[mark].Col) < column {
				mark++
			}
			for mark < len(line.marks) && int(line.marks[mark].Col) == column {
				emit(line.marks[mark].R, position, end)
				mark++
			}
		}
		if !line.wrapped {
			matched, next = 0, 0
		}
	}
}

// searchCompiled reads each logical line (a run of soft-wrapped rows) as text and
// asks text/find for its matches, then maps the byte ranges back onto the buffer
// cells. It keeps the cell grid's meaning: wide heads take two columns, combining
// marks ride on their base cell, control and hidden cells read as a space, and a
// match may cross a soft wrap but not a hard line break.
func (t *Terminal) searchCompiled(query string, options SearchOptions, first, last int, add func(SearchMatch)) {
	compiled, err := find.Compile(query, find.Options{
		CaseSensitive: options.MatchCase, WholeWord: options.WholeWord, Regexp: options.Regexp,
	})
	if err != nil || compiled.Empty() {
		return
	}
	var builder []byte
	var byteStarts []int
	var starts, ends []BufferPosition
	var scratch []find.Match

	// flush searches the logical line built so far and maps each match's byte
	// range back to the cells it covers: the first matched rune's start to the
	// last matched rune's end. Empty matches paint nothing and are left out.
	flush := func() {
		if len(byteStarts) > 0 {
			found, _ := compiled.Matches(scratch[:0], string(builder), 0)
			for _, match := range found {
				if match.Start >= match.End {
					continue
				}
				start := sort.Search(len(byteStarts), func(i int) bool { return byteStarts[i] > match.Start }) - 1
				if start < 0 {
					start = 0
				}
				end := sort.Search(len(byteStarts), func(i int) bool { return byteStarts[i] >= match.End }) - 1
				if end < start {
					continue
				}
				add(SearchMatch{Start: starts[start], End: ends[end]})
			}
			scratch = found
		}
		builder, byteStarts, starts, ends = builder[:0], byteStarts[:0], starts[:0], ends[:0]
	}
	appendRune := func(value rune, start, end BufferPosition) {
		byteStarts = append(byteStarts, len(builder))
		builder = utf8.AppendRune(builder, value)
		starts = append(starts, start)
		ends = append(ends, end)
	}

	var scanRow line
	for lineIndex := first; lineIndex < last; lineIndex++ {
		line := t.scanLine(lineIndex, &scanRow)
		used := retainedLineUsedCells(line)
		mark := 0
		for column := 0; column < used; column++ {
			cell := line.cells[column]
			if cell.Attr&WideTail != 0 {
				continue
			}
			width := 1
			if cell.Attr&WideHead != 0 {
				width = 2
			}
			value := cell.R
			if value == 0 || value < 0x20 || value >= 0x7f && value < 0xa0 || cell.Attr&Hidden != 0 {
				value = ' '
			}
			position := BufferPosition{Line: lineIndex, Column: column}
			end := BufferPosition{Line: lineIndex, Column: min(column+width, t.cols)}
			appendRune(value, position, end)
			for mark < len(line.marks) && int(line.marks[mark].Col) < column {
				mark++
			}
			for mark < len(line.marks) && int(line.marks[mark].Col) == column {
				appendRune(line.marks[mark].R, position, end)
				mark++
			}
		}
		if !line.wrapped {
			flush()
		}
	}
	flush()
}

func searchPrefix(needle []rune) []int {
	prefix := make([]int, len(needle))
	for index, matched := 1, 0; index < len(needle); index++ {
		for matched > 0 && needle[index] != needle[matched] {
			matched = prefix[matched-1]
		}
		if needle[index] == needle[matched] {
			matched++
		}
		prefix[index] = matched
	}
	return prefix
}

func retainedLineUsedCells(line *line) int {
	used := len(line.cells)
	lastMark := -1
	if len(line.marks) > 0 {
		lastMark = int(line.marks[len(line.marks)-1].Col)
	}
	for used > lastMark+1 {
		cell := line.cells[used-1]
		if cell.R != 0 && cell.R != ' ' || cell.Attr&WideTail != 0 {
			break
		}
		used--
	}
	return used
}

func (t *Terminal) bufferLineCount() int {
	if t.onAlt {
		return len(t.alt.lines)
	}
	return t.histCount + len(t.main.lines)
}

func (t *Terminal) bufferLine(index int) *line { return t.thaw(t.bufferMeta(index)) }

// bufferMeta is bufferLine for a caller that does not look at the cells.
func (t *Terminal) bufferMeta(index int) *line {
	if t.onAlt {
		return t.alt.lines[index]
	}
	if index < t.histCount {
		return t.histLine(index)
	}
	return t.main.lines[index-t.histCount]
}

// BufferPoint is the selection point of a retained-buffer position on the main
// screen, so a search match or link can be selected and revealed.
func (t *Terminal) BufferPoint(position BufferPosition) Point {
	return Point{Line: t.scrolled - uint64(t.histCount) + uint64(position.Line) + 1, Column: position.Column}
}

// ViewLine returns the retained-buffer line displayed at view row, or -1 when
// row lies outside the screen.
func (t *Terminal) ViewLine(row int) int {
	if row < 0 || row >= t.rows {
		return -1
	}
	if t.onAlt {
		return row
	}
	return t.histCount - t.view + row
}

// RevealLine scrolls the main-screen view to include line, centered when the
// retained history permits it. The alternate screen cannot scroll.
func (t *Terminal) RevealLine(line int) bool {
	if line < 0 || line >= t.bufferLineCount() || t.onAlt {
		return false
	}
	top := clampInt(line-t.rows/2, 0, t.histCount)
	view := t.histCount - top
	return t.Scroll(view - t.view)
}
