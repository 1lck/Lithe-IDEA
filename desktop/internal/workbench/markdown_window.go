package workbench

import (
	"context"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdownhtml"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

// A Markdown file over markdownPreviewMaxBytes is not rendered whole: rendering and laying a page
// out grow with the source, and both are done again on each change. Its page shows a window of
// the source instead, some hundreds of kilobytes around the line at the page's top, and takes
// another window as the user scrolls towards the end of the one shown. The page and the editor
// keep speaking in the file's own lines, so they scroll together as they do in a small file.
//
// A window cannot start at any line: a line in a fenced code block is code only to a renderer
// that saw the fence open. So the whole text is read once for each revision, off the window
// thread, for its cuts: line starts some tens of kilobytes apart, each with the original line
// of a continuing block. A window runs from one cut to another, and one that starts in a
// fenced block is given the opening line again.
//
// The contents list the headings of the window shown, not of the file.

const (
	// markdownCutSpan is how far apart the cuts are at least. A cut outside a fenced block
	// waits for a line after a blank one, at most for as much again.
	markdownCutSpan = 64 << 10
	// markdownWindowBefore and markdownWindowAfter are how much source a window takes at least
	// on each side of the line it is taken for, short of an end of the text.
	markdownWindowBefore = 128 << 10
	markdownWindowAfter  = 384 << 10
	// markdownWindowMargin is how near an end of the window the line at the page's top may
	// come before the page takes another window.
	markdownWindowMargin = 64 << 10
	// markdownWindowMaxBytes is the largest window rendered. A window is larger than its parts
	// add up to only around lines of megabytes, which the page says it cannot show.
	markdownWindowMaxBytes = 4 << 20
	// markdownLineHead is how much of a line is read to tell what it is.
	markdownLineHead = 512
)

// markdownCut is a line a window may start at: its byte offset and line number, from 0, and the
// opening fence (if any) and original line of a block spanning the cut.
type markdownCut struct {
	offset, line   int
	fence          string
	firstBlockLine int
}

// markdownCuts are the cuts of a text in order, the first at its start.
type markdownCuts struct {
	cuts   []markdownCut
	length int
}

// markdownWindow is the part of a text a page renders: bytes from to to, the first of them the
// start of line (from 0), after fence when the window starts in a fenced code block.
type markdownWindow struct {
	from, to, line int
	fence          string
	// Original line (from 1) of a block continued at the start of the window.
	firstBlockLine int
}

// markdownFence is the fenced code block a scan is in: the fence's character and length, 0 outside
// one, and the line that opened it.
type markdownFence struct {
	char   byte
	length int
	opener string
	line   int
}

// fenceRun is the fence a line starts with, after at most three spaces: its character, how many
// of them, and the rest of the line. The character is 0 for a line that starts with no fence.
func fenceRun(line string) (char byte, length int, rest string) {
	indent := 0
	for indent < len(line) && indent < 4 && line[indent] == ' ' {
		indent++
	}
	if indent == 4 || indent == len(line) || (line[indent] != '`' && line[indent] != '~') {
		return 0, 0, ""
	}
	char = line[indent]
	end := indent
	for end < len(line) && line[end] == char {
		end++
	}
	if end-indent < 3 {
		return 0, 0, ""
	}
	return char, end - indent, line[end:]
}

// mayStartFence reports whether fenceRun may find a fence at the start of line: whether its
// first byte after at most three spaces is a fence's character.
func mayStartFence(line []byte) bool {
	for i := 0; i < len(line) && i < 4; i++ {
		switch line[i] {
		case ' ':
		case '`', '~':
			return true
		default:
			return false
		}
	}
	return false
}

// follow takes in the next line of the text, without its line ending.
func (f *markdownFence) follow(line string) {
	char, length, rest := fenceRun(line)
	if char == 0 {
		return
	}
	if f.char == 0 {
		// The info string of a fence of backticks holds no backtick: such a line is a code span.
		if char == '`' && strings.IndexByte(rest, '`') >= 0 {
			return
		}
		*f = markdownFence{char: char, length: length, opener: strings.TrimRight(line, "\r")}
		return
	}
	if char == f.char && length >= f.length && strings.Trim(rest, " \t\r") == "" {
		*f = markdownFence{}
	}
}

// scanMarkdownCuts keeps a cut for each one or two spans of text; ctx stops it between chunks.
func scanMarkdownCuts(ctx context.Context, text rope.Rope) (markdownCuts, error) {
	result := markdownCuts{cuts: []markdownCut{{}}, length: text.Len()}
	var (
		fence   markdownFence
		parsed  markdown.Document
		head    = make([]byte, 0, markdownLineHead)
		line    = 0
		offset  = 0
		lastCut = 0
		forced  = false
		// blank says the line being read holds nothing but spaces so far, and prevBlank that the
		// line before it held nothing else.
		blank, prevBlank = true, true
		chunks           = 0
	)
	// Wait for the scan to distinguish a blank line from a truncated indent.
	finishCut := func() {
		if !blank {
			i := len(result.cuts) - 1
			result.cuts[i].firstBlockLine = continuedMarkdownLine(text, result.cuts[i-1], result.cuts[i], &parsed)
		}
		forced = false
	}
	// endLine takes in the line that ended before byte next, the start of the line after it.
	endLine := func(next int) {
		if forced {
			finishCut()
		}
		// A line longer than its head is no fence's closing line, and it opens one only if the
		// head does; neither is worth reading megabytes for.
		// Only a line that may start with a fence is copied to be read as one: the others, nearly
		// all the lines of a file, cost no allocation.
		if mayStartFence(head) {
			fence.follow(string(head))
			if fence.char != 0 && fence.line == 0 {
				fence.line = line + 1
			}
		}
		prevBlank, blank = blank, true
		head = head[:0]
		line++
		if next >= result.length {
			return
		}
		since := next - lastCut
		if since < markdownCutSpan || (fence.char == 0 && !prevBlank && since < 2*markdownCutSpan) {
			return
		}
		cut := markdownCut{offset: next, line: line, fence: fence.opener, firstBlockLine: fence.line}
		forced = fence.char == 0 && !prevBlank
		result.cuts = append(result.cuts, cut)
		lastCut = next
	}
	var err error
	text.Chunks(0, text.Len(), func(chunk string) bool {
		if chunks++; chunks%256 == 0 {
			if err = ctx.Err(); err != nil {
				return false
			}
		}
		for len(chunk) > 0 {
			i := strings.IndexByte(chunk, '\n')
			part := chunk
			if i >= 0 {
				part = chunk[:i]
			}
			if room := markdownLineHead - len(head); room > 0 {
				head = append(head, part[:min(room, len(part))]...)
			}
			if blank && strings.Trim(part, " \t\r") != "" {
				blank = false
			}
			if i < 0 {
				offset += len(chunk)
				return true
			}
			offset += i + 1
			chunk = chunk[i+1:]
			endLine(offset)
		}
		return true
	})
	if err == nil && forced {
		finishCut()
	}
	return result, err
}

// Only forced cuts outside fences need a parse. Include the next line and
// possible table separator so a new block at the cut keeps its own number.
func continuedMarkdownLine(text rope.Rope, prev, cut markdownCut, parsed *markdown.Document) int {
	end := min(text.LineStart(cut.line+2), cut.offset+markdownLineHead)
	w := markdownWindow{from: prev.offset, to: end, fence: prev.fence}
	at := cut.offset - w.byteBase()
	var source string
	// Only the last line can push the interval past two spans.
	if cut.offset-prev.offset > 2*markdownCutSpan+markdownLineHead {
		w.to = text.LineStart(cut.line-1) + markdownLineHead
		before := w.source(text) + "\n"
		at = len(before)
		after := markdownWindow{from: cut.offset, to: end}
		source = before + after.source(text)
	} else {
		source = w.source(text)
	}
	// The scan saw content beyond the indentation. Keep the probe bounded.
	if strings.Trim(source[at:], " \t\r") == "" {
		source += "x"
	}
	markdownhtml.Parse(parsed, source)
	for i := len(parsed.Blocks) - 1; i >= 0; i-- {
		b := parsed.Blocks[i]
		if b.Start >= at {
			continue
		}
		if b.End <= at {
			break
		}
		if b.Start == 0 && prev.firstBlockLine != 0 {
			return prev.firstBlockLine
		}
		return text.LineOf(w.byteBase()+b.Start) + 1
	}
	return 0
}

// window is the window for the line that starts at byte anchor.
func (c *markdownCuts) window(anchor int) markdownWindow {
	cuts := c.cuts
	// The last cut at or before the place the window should reach back to.
	first := max(sort.Search(len(cuts), func(i int) bool { return cuts[i].offset > anchor-markdownWindowBefore })-1, 0)
	cut := cuts[first]
	w := markdownWindow{from: cut.offset, to: c.length, line: cut.line, fence: cut.fence, firstBlockLine: cut.firstBlockLine}
	if last := sort.Search(len(cuts), func(i int) bool { return cuts[i].offset >= anchor+markdownWindowAfter }); last < len(cuts) {
		w.to = cuts[last].offset
	}
	return w
}

// holds reports whether the line that starts at byte anchor of a text of length bytes is far
// enough from the ends of the window for the page to keep showing it.
func (w markdownWindow) holds(anchor, length int) bool {
	return (w.from == 0 || anchor >= w.from+markdownWindowMargin) && (w.to >= length || anchor <= w.to-markdownWindowMargin)
}

// source is the Markdown of the window of text: the text of the window, after the line that
// opened the fenced block it starts in.
func (w markdownWindow) source(text rope.Rope) string {
	var b strings.Builder
	b.Grow(w.to - w.from + len(w.fence) + 1)
	if w.fence != "" {
		b.WriteString(w.fence)
		b.WriteByte('\n')
	}
	text.Chunks(w.from, w.to, func(chunk string) bool {
		b.WriteString(chunk)
		return true
	})
	return b.String()
}

// lineBase is how many lines of the file come before the first line of the window's source.
func (w markdownWindow) lineBase() int {
	if w.fence != "" {
		return w.line - 1
	}
	return w.line
}

// byteBase is the byte of the file the first byte of the window's source stands for: byte i of
// the source is byte byteBase+i of the file.
func (w markdownWindow) byteBase() int {
	if w.fence != "" {
		return w.from - len(w.fence) - 1
	}
	return w.from
}

// markdownWindowing is the window of a page whose file is rendered a window at a time.
type markdownWindowing struct {
	// cuts are the cuts of revision of path, -1 before any were read; scanning says a revision
	// is being read.
	cuts     markdownCuts
	revision int
	path     string
	scanning bool
	// window is the window the page should show, once picked says one was taken from cuts.
	window markdownWindow
	picked bool
	// SourceAtY can scan a long fenced block. Reuse the native page's offset until its
	// scroll changes or paintMarkdown lays it out again.
	anchorScroll float32
	anchorOffset int
}

// windowMarkdown keeps the window of d's page current: it has the text read for its cuts when
// the text changed, and takes another window when the line at the page's top nears an end of the
// one it has. It reports whether d's page is rendered a window at a time; s.win.picked says the
// window is one of the document's text as it is now.
func (a *App) windowMarkdown(p *project, d *document, s *markdownPreviewState) bool {
	text := d.view.TextSnapshot()
	if text.Len() <= markdownPreviewMaxBytes {
		return false
	}
	m := &s.win
	revision, path := d.view.Revision(), d.path
	if m.revision != revision || m.path != path {
		m.picked = false
		if !m.scanning {
			m.scanning = true
			a.background(p, 0, func(ctx context.Context) func(*App) {
				cuts, err := scanMarkdownCuts(ctx, text)
				return func(a *App) {
					m.scanning = false
					if err != nil {
						return
					}
					m.cuts, m.revision, m.path, m.picked = cuts, revision, path, false
					a.invalidator.Invalidate()
				}
			})
		}
		return true
	}
	anchor := text.LineStart(min(max(s.anchorLine(d), 0), text.LineCount()-1))
	if !m.picked || !m.window.holds(anchor, text.Len()) {
		m.window, m.picked = m.cuts.window(anchor), true
	}
	return true
}

// anchorLine is the line of the file, from 0, the page's window is taken for: the line the page
// was told to show, the line at the top of the editor beside it, or the line at its own top.
func (s *markdownPreviewState) anchorLine(d *document) int {
	if s.pendingLine >= 0 {
		return s.pendingLine
	}
	if s.syncScroll && (d.pageMode != pageOnly || s.followOnce) {
		if line, ok := editorSourceLine(d); ok {
			return int(line) - 1
		}
	}
	if s.web != nil {
		return int(s.web.line) - 1
	}
	// The strip can pick a new window before the body's first layout of it.
	if s.keepOffset >= 0 {
		return d.view.TextSnapshot().LineOf(s.keepOffset)
	}
	offset, ok := s.sourceAtTop()
	if !ok {
		return 0
	}
	return s.lineBase + max(sort.SearchInts(s.lineStarts, offset+1)-1, 0)
}

// A single source window, even an entire small file, can exceed Viva's line
// budget after wrapping. Keep the parsed source and its outline, and move a
// smaller layout through it only after this happens. Two spans plus the line
// ends fit even at one visual row per source byte in the pinned Viva version.
const markdownLayoutSpan = 8 << 10

// layoutAt is the target byte in the current source, or -1 while stationary.
func (s *markdownPreviewState) layoutAt(d *document) int {
	_, scroll := d.view.ScrollOffset()
	follow := d.pageMode == pageSplit && !s.led && (scroll != s.editorScroll || s.laidRevision != s.revision)
	if s.pendingLine >= 0 || s.syncScroll && (follow || s.followOnce) {
		line := s.anchorLine(d)
		if s.pendingLine >= 0 {
			return s.lineStart(line-s.lineBase) + s.pendingColumn
		}
		if at, ok := s.wrappedRowStart(d.view, line); ok {
			return at
		}
		return s.lineStart(line - s.lineBase)
	}
	// A single source line can fill several layouts. Keep the byte within it
	// while the preview is leading.
	if s.keepOffset >= 0 {
		return min(max(s.keepOffset-s.byteBase, 0), len(s.source))
	}
	if s.laidRevision == s.revision && s.scroll == s.layoutScroll {
		return -1 // A layout that just restored its own scroll must not move again.
	}
	offset, _ := s.sourceAtTop()
	return offset
}

// A block cut inside a line can contain hundreds of wrapped rows followed
// by thousands of short lines. Block interpolation gives each line equal height.
// Use Viva's caret geometry where source and rendered bytes agree.
type markdownWrappedBlock struct {
	components.MarkdownAnchor
	plain int
}

func (s *markdownPreviewState) indexWrappedBlocks(canvas *gfx.Canvas) {
	s.wrapped = s.wrapped[:0]
	w := s.layoutWindow
	blocks := s.view.Anchors()
	if w.to == 0 || len(blocks) == 0 {
		return
	}
	plain := s.view.PlainText()
	// Only the first and last blocks can straddle a layout cut.
	index := func(i int, prefix bool) {
		anchor, block := blocks[i], s.doc.Blocks[i]
		switch block.Kind {
		case markdown.Code:
			// A replayed fence precedes the source slice. A real opener
			// occupies its first line. Neither appears in the plain text.
			if i != 0 || w.fence == "" {
				anchor.Start = s.lineStart(sort.SearchInts(s.lineStarts, anchor.Start) + 1)
			}
			if block.Text == "" || anchor.Start+len(block.Text) > anchor.End ||
				!strings.HasPrefix(s.source[anchor.Start:anchor.End], block.Text) {
				return
			}
			anchor.End = anchor.Start + len(block.Text)
		case markdown.Paragraph:
		default:
			return
		}
		body := s.source[anchor.Start:anchor.End]
		offset := 0
		if !prefix {
			offset = len(plain) - len(body)
		}
		if offset >= 0 && strings.HasPrefix(plain[offset:], body) {
			s.wrapped = append(s.wrapped, markdownWrappedBlock{anchor, offset})
		}
	}
	first := blocks[0]
	if w.from > 0 && s.source[w.from-1] != '\n' && first.Start == w.from {
		index(0, true)
	}
	last := blocks[len(blocks)-1]
	if w.to < len(s.source) && s.source[w.to-1] != '\n' && last.End == w.to &&
		len(blocks) == len(s.doc.Blocks) && (len(blocks) > 1 || len(s.wrapped) == 0) {
		index(len(blocks)-1, false)
	}
	if len(s.wrapped) > 0 {
		// CaretAt and OffsetAt require a paint origin after Layout.
		// Clip above the document while resolving the new scroll.
		s.paintY = 0
		s.view.Paint(canvas, components.MarkdownPaint{Clip: gfx.Rect{Y: -2, Height: 1, Width: 1}})
	}
}

func (s *markdownPreviewState) yAtSource(at int) (float32, bool) {
	for _, b := range s.wrapped {
		if at >= b.Start && at < b.End {
			if caret, ok := s.view.CaretAt(b.plain + at - b.Start); ok {
				return caret.Y - s.paintY, true
			}
		}
	}
	return s.view.YAtSource(s.source, at)
}

func (s *markdownPreviewState) sourceAtY(y float32) (int, bool) {
	for _, b := range s.wrapped {
		if y >= b.Top && y < b.Bottom {
			// Hit just inside the row, avoiding a tie with the previous row.
			at, ok := s.view.OffsetAt(gfx.Point{Y: s.paintY + y + 0.5})
			if ok && at >= b.plain && at-b.plain < b.End-b.Start {
				return b.Start + at - b.plain, true
			}
		}
	}
	return s.view.SourceAtY(s.source, y)
}

func (s *markdownPreviewState) moveLayout(d *document) bool {
	w := s.layoutWindow
	if w.to == 0 {
		return false
	}
	if s.laidRevision != s.revision {
		return true // An edit in the same window need not retry the whole layout.
	}
	at := s.layoutAt(d)
	const margin = markdownLayoutSpan / 2
	return at >= 0 && (w.from > 0 && at < w.from+margin || w.to < len(s.source) && at > w.to-margin)
}

func (s *markdownPreviewState) layout(canvas *gfx.Canvas, style components.MarkdownStyle, width float32, d *document, move bool) float32 {
	if !move {
		// A partially laid out last block still gets its entire source range.
		// Ask whether layout reached a hidden block just past the last one.
		end := len(s.doc.Blocks)
		s.doc.Blocks = append(s.doc.Blocks, markdown.Block{})
		probe := style
		prevHidden := style.BlockHidden
		complete := false
		probe.BlockHidden = func(i int) bool {
			if i == end {
				complete = true
				return true
			}
			return prevHidden != nil && prevHidden(i)
		}
		height := s.view.Layout(canvas, probe, &s.doc, width)
		s.doc.Blocks = s.doc.Blocks[:end]
		if complete {
			return height
		}
		// Keep the already laid out prefix when it covers the viewport. The
		// last block may be incomplete, so stop before it and prefetch there.
		anchors := s.view.Anchors()
		last := len(anchors) - 1
		if last > 0 && anchors[last].Start > s.layoutAt(d)+markdownLayoutSpan {
			s.layoutWindow.to = anchors[last].Start
			s.doc.Blocks = s.doc.Blocks[:last]
			return anchors[last-1].Bottom
		}
	}

	s.parseLayoutWindow(s.layoutAt(d))
	return s.view.Layout(canvas, style, &s.doc, width)
}

// A plain prefix prevents a line suffix from opening or closing a fence,
// starting a heading, etc. Remove it from the parsed content before layout.
const markdownInlinePrefix = "x"

func stripMarkdownInlinePrefix(parsed *markdown.Document) {
	if len(parsed.Blocks) == 0 {
		return
	}
	first := &parsed.Blocks[0]
	if first.Kind == markdown.Code {
		first.Text = strings.TrimPrefix(first.Text, markdownInlinePrefix)
		return
	}
	spans := parsed.Spans(first)
	if cells := parsed.Cells(first); len(cells) > 0 {
		spans = parsed.CellSpans(cells[0])
	}
	if len(spans) > 0 {
		spans[0].Text = strings.TrimPrefix(spans[0].Text, markdownInlinePrefix)
	}
}

func (s *markdownPreviewState) parseLayoutWindow(at int) {
	at = min(max(at, 0), len(s.source))
	w := markdownWindow{
		from: s.lineStart(sort.SearchInts(s.lineStarts, at-markdownLayoutSpan+1) - 1),
		to:   s.lineStart(sort.SearchInts(s.lineStarts, at+markdownLayoutSpan)),
	}
	// Prefer whole lines, but never give an overflowing single line back to
	// Layout unchanged. Leave room for ordinary lines straddling either cut.
	cut := func(offset int) int {
		for offset > 0 && offset < len(s.source) && !utf8.RuneStart(s.source[offset]) {
			offset--
		}
		return offset
	}
	w.from = max(w.from, cut(at-markdownLayoutSpan-markdownLineHead))
	w.to = min(w.to, cut(at+markdownLayoutSpan+markdownLineHead))
	// The original parse tells us which block, if any, spans the new cut.
	blocks := s.parsed.Blocks
	i := sort.Search(len(blocks), func(i int) bool { return blocks[i].End >= w.from })
	source := s.source[w.from:w.to]
	inline := w.from > 0 && s.source[w.from-1] != '\n'
	if inline {
		source = markdownInlinePrefix + source
	}
	if i < len(blocks) && blocks[i].Kind == markdown.Code && blocks[i].Start < w.from {
		start := blocks[i].Start
		line := sort.SearchInts(s.lineStarts, start)
		w.fence = s.source[start:min(s.lineStart(line+1)-1, start+markdownLineHead)]
		w.firstBlockLine = s.blockLine(start)
		source = w.fence + "\n" + source
	}
	var parsed markdown.Document
	markdownhtml.Parse(&parsed, source)
	base := w.byteBase()
	if inline {
		base -= len(markdownInlinePrefix)
		stripMarkdownInlinePrefix(&parsed)
	}
	markdownhtml.Apply(&s.doc, &parsed, source)
	// A continued list item can reparse as a paragraph. Use the original block's
	// range, since a cut in trailing whitespace can leave only the next block visible.
	if i < len(blocks) && blocks[i].Kind != markdown.Code && blocks[i].Start < w.from &&
		len(s.doc.Blocks) > 0 && max(w.from, base+s.doc.Blocks[0].Start) < blocks[i].End {
		w.firstBlockLine = s.blockLine(blocks[i].Start)
	}
	// Keep every anchor in the coordinates of the outline and the line index.
	for i := range s.doc.Blocks {
		s.doc.Blocks[i].Start = max(w.from, s.doc.Blocks[i].Start+base)
		s.doc.Blocks[i].End += base
	}
	if w.from == 0 && w.to == len(s.source) {
		w = markdownWindow{}
	}
	s.layoutWindow = w
}
