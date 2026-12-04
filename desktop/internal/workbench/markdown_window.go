package workbench

import (
	"context"
	"sort"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

// A Markdown file over markdownPreviewMaxBytes is not rendered whole: rendering and laying a page
// out grow with the source, and both are done again on each change. Its page shows a window of
// the source instead, some hundreds of kilobytes around the line at the page's top, and takes
// another window as the user scrolls towards the end of the one shown. The page and the editor
// keep speaking in the file's own lines, so they scroll together as they do in a small file.
//
// A window cannot start at any line: a line in a fenced code block is code only to a renderer
// that saw the fence open. So the whole text is read once for each revision, off the window
// thread, for its cuts: line starts some tens of kilobytes apart, each with the line that opened
// the fenced block it is in. A window runs from one cut to another, and one that starts in a
// fenced block is given the opening line again. Other blocks a cut may split (a list, a table, a
// quote) end within a few lines; the first lines of a window are never at the page's top, because
// the page takes another window before the user gets there.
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
// line that opened the fenced code block it is in, "" outside one.
type markdownCut struct {
	offset, line int
	fence        string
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
}

// markdownFence is the fenced code block a scan is in: the fence's character and length, 0 outside
// one, and the line that opened it.
type markdownFence struct {
	char   byte
	length int
	opener string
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

// scanMarkdownCuts reads text for its cuts. It reads every line once and keeps a cut for each
// markdownCutSpan of text; ctx stops it between the text's chunks.
func scanMarkdownCuts(ctx context.Context, text rope.Rope) (markdownCuts, error) {
	result := markdownCuts{cuts: []markdownCut{{}}, length: text.Len()}
	var (
		fence   markdownFence
		head    = make([]byte, 0, markdownLineHead)
		line    = 0
		offset  = 0
		lastCut = 0
		// blank says the line being read holds nothing but spaces so far, and prevBlank that the
		// line before it held nothing else.
		blank, prevBlank = true, true
		chunks           = 0
	)
	// endLine takes in the line that ended before byte next, the start of the line after it.
	endLine := func(next int) {
		// A line longer than its head is no fence's closing line, and it opens one only if the
		// head does; neither is worth reading megabytes for.
		// Only a line that may start with a fence is copied to be read as one: the others, nearly
		// all the lines of a file, cost no allocation.
		if mayStartFence(head) {
			fence.follow(string(head))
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
		result.cuts = append(result.cuts, markdownCut{offset: next, line: line, fence: fence.opener})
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
	return result, err
}

// window is the window for the line that starts at byte anchor.
func (c *markdownCuts) window(anchor int) markdownWindow {
	cuts := c.cuts
	// The last cut at or before the place the window should reach back to.
	first := max(sort.Search(len(cuts), func(i int) bool { return cuts[i].offset > anchor-markdownWindowBefore })-1, 0)
	w := markdownWindow{from: cuts[first].offset, to: c.length, line: cuts[first].line, fence: cuts[first].fence}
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
	if d.pageMode != pageOnly {
		if line, ok := editorSourceLine(d); ok {
			return int(line) - 1
		}
	}
	if s.web != nil {
		return int(s.web.line) - 1
	}
	if offset, ok := s.view.SourceAtY(s.source, s.scroll); ok {
		return s.lineBase + max(sort.SearchInts(s.lineStarts, offset+1)-1, 0)
	}
	return 0
}
