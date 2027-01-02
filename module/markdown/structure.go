package main

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/vivaui/viva/markdown"
)

// Inclusive source lines. Blank lines separating units are handled only by
// the move planner, so neither the first nor the last unit owns the final LF.
type sourceUnit struct{ first, last int }

func setextLevel(line string) int {
	line = strings.TrimRight(line, " \t\r")
	if line == "" || strings.HasPrefix(line, "    ") {
		return 0
	}
	line = strings.TrimLeft(line, " ")
	if strings.Trim(line, "=") == "" {
		return 1
	}
	if strings.Trim(line, "-") == "" {
		return 2
	}
	return 0
}

// Headings and ranges must use the unprocessed document. Media substitutions
// in the rendered preview can change the byte offset of every later heading.
func sourceHeadings(out []headingItem, doc *markdown.Document, starts []int, base int) []headingItem {
	// When leading metadata fails YAML validation, the preview keeps its
	// opening and closing rules. The closing rule must not turn the last
	// metadata line into a new heading.
	closingRule := -1
	if base == 0 && len(starts) > 1 && isYAMLOpen(strings.TrimSuffix(strings.TrimPrefix(doc.Source()[:starts[1]-1], utf8BOM), "\r")) {
		first, _, _ := strings.Cut(doc.Source()[starts[1]:], "\n")
		for _, start := range starts[1:] {
			line, _, _ := strings.Cut(doc.Source()[start:], "\n")
			if isYAMLClose(strings.TrimSuffix(line, "\r")) {
				// Keep the invalid metadata fallback for a leading YAML key
				// or comment. A thematic break can also precede ordinary prose.
				if strings.Contains(first, ":") || strings.HasPrefix(strings.TrimSpace(first), "#") {
					closingRule = start
				}
				break
			}
		}
	}
	var open [6]int
	depth := 0
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		if b.Quote != 0 {
			continue
		}
		level := b.Level
		var title string
		switch b.Kind {
		case markdown.Heading:
			var text strings.Builder
			for _, sp := range doc.Spans(b) {
				if sp.Text != markdown.Newline {
					text.WriteString(sp.Text)
				}
			}
			title = text.String()
		case markdown.Paragraph:
			if b.Level != 0 {
				continue
			}
			raw := doc.Source()[b.Start:b.End]
			level = 0
			if at := strings.LastIndexByte(raw, '\n'); at >= 0 {
				level = setextLevel(raw[at+1:])
				if level != 0 {
					title = strings.TrimSpace(raw[:at])
				}
			}
			if level == 0 && i+1 < len(doc.Blocks) {
				next := doc.Blocks[i+1]
				if next.Kind == markdown.Rule && next.Quote == 0 && next.Start != closingRule &&
					strings.Count(doc.Source()[b.End:next.Start], "\n") == 1 &&
					setextLevel(doc.Source()[next.Start:next.End]) == 2 {
					level, title = 2, strings.TrimSpace(raw)
				}
			}
			if level == 0 {
				continue
			}
			if strings.Contains(title, "\n") {
				title = strings.Join(strings.Fields(title), " ")
			}
		default:
			continue
		}
		for depth > 0 && out[open[depth-1]].level >= level {
			depth--
			out[open[depth]].next = len(out)
		}
		open[depth] = len(out)
		depth++
		out = append(out, headingItem{level: level, text: title, start: b.Start, line: base + lineOfOffset(starts, b.Start) + 1})
	}
	for _, index := range open[:depth] {
		out[index].next = len(out)
	}
	return out
}

func sectionRange(headings []headingItem, index, lines int) sourceUnit {
	h := headings[index]
	if h.next < len(headings) {
		lines = headings[h.next].line - 1
	}
	return sourceUnit{h.line - 1, lines - 1}
}

// A drop after a heading belongs after its whole subtree. Reject a drop on
// any descendant before resolving the gap, including the last descendant.
func sectionDrop(h []headingItem, from, to int, after bool) (int, bool) {
	if from < 0 || to < 0 || from >= len(h) || to >= len(h) ||
		to >= from && to < h[from].next || h[from].level != h[to].level {
		return 0, false
	}
	at := to
	if after {
		at = h[to].next
	}
	return at, at != from && at != h[from].next
}

func leadingIndent(line string) (int, string) {
	indent := 0
	for len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
		if line[0] == '\t' {
			indent += 4 - indent%4
		} else {
			indent++
		}
		line = line[1:]
	}
	return indent, line
}

// A list continuation starts at the item's content column. A marker at
// the outer level must match the bullet or ordered-list delimiter.
func listIndent(line string) (indent int, marker byte, content int) {
	indent, line = leadingIndent(line)
	rest := strings.TrimLeft(line, "0123456789")
	if len(rest) == 0 {
		return indent, 0, 0
	}
	end := indent + len(line) - len(rest) + 1
	content = end
	for _, ch := range rest[1:] {
		if ch == ' ' {
			content++
		} else if ch == '\t' {
			content += 4 - content%4
		} else {
			break
		}
	}
	if content == end || content > end+4 {
		content = end + 1
	}
	return indent, rest[0], content
}

// Adjacent nested and top-level quotes can share a rendered paragraph.
// Only an explicit quote marker outside the item's content column ends it.
func listContinuationEnd(b liveBlock, content int, line func(int) string) int {
	if b.quoted && b.kind == markdown.Paragraph {
		for row := b.first + 1; row <= b.last; row++ {
			indent, rest := leadingIndent(line(row))
			if indent < content && strings.HasPrefix(rest, ">") {
				return row - 1
			}
		}
	}
	return b.last
}

// Viva splits list items, their continued paragraphs, and quoted paragraphs
// into separate paint blocks. A bare blank line ends a quote, a ">" line does not.
func groupedUnits(dst []sourceUnit, blocks []liveBlock, line func(int) string) []sourceUnit {
	var marker byte
	var content int
	for i, b := range blocks {
		join := false
		// Test the list's content column before joining adjacent quotes. An
		// indented quote belongs to the item, but an outdented one ends it.
		if marker != 0 || (!b.quoted && b.kind == markdown.Item) {
			indent, next, column := listIndent(strings.TrimPrefix(line(b.first), utf8BOM))
			if marker != 0 && indent >= content {
				end := listContinuationEnd(b, content, line)
				dst[len(dst)-1].last = end
				if end < b.last {
					dst = append(dst, sourceUnit{end + 1, b.last})
					marker = 0
				}
				continue
			}
			if !b.quoted && b.kind == markdown.Item {
				join = marker != 0 && marker == next
				marker, content = next, column
			}
		} else if b.quoted && i > 0 && blocks[i-1].quoted {
			join = true
			for row := blocks[i-1].last + 1; row < b.first; row++ {
				if !strings.HasPrefix(strings.TrimLeft(line(row), " \t"), ">") {
					join = false
					break
				}
			}
		}
		if b.underline && i > 0 && !b.quoted && !blocks[i-1].quoted && blocks[i-1].kind == markdown.Paragraph && b.first == blocks[i-1].last+1 {
			join = true
		}
		if join {
			dst[len(dst)-1].last = b.last
			continue
		}
		if b.quoted || b.kind != markdown.Item {
			marker = 0
		}
		dst = append(dst, sourceUnit{b.first, b.last})
	}
	return dst
}

func (w *previewWindow) movableBlocks() []sourceUnit {
	if w.live == nil {
		return nil
	}
	if w.live.units == nil {
		w.live.units = groupedUnits(nil, w.live.blocks, w.sourceView.TextSnapshot().Line)
	}
	return w.live.units
}

func (u sourceUnit) bounds(src rope.Rope) (int, int) {
	last := u.last
	for last > u.first && blankLine(src.Line(last)) {
		last--
	}
	return src.LineStart(u.first), trimCR(src, src.LineEnd(last))
}

func blankLine(line string) bool { return strings.Trim(line, " \t\r") == "" }
