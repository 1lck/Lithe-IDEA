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
	line = strings.Trim(line, " \t\r")
	if line == "" {
		return 0
	}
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
		for _, start := range starts[1:] {
			line, _, _ := strings.Cut(doc.Source()[start:], "\n")
			if isYAMLClose(strings.TrimSuffix(line, "\r")) {
				closingRule = start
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

// Viva splits list items, their continued paragraphs, and quoted paragraphs
// into separate paint blocks. Keep those fragments together when editing.
func groupedUnits(dst []sourceUnit, blocks []liveBlock) []sourceUnit {
	list, quoted := false, false
	for i, b := range blocks {
		join := i > 0 && (quoted && b.quoted ||
			list && (b.kind == markdown.Item || b.nested() || b.indented) ||
			b.underline && blocks[i-1].kind == markdown.Paragraph && b.first == blocks[i-1].last+1)
		if join {
			dst[len(dst)-1].last = b.last
			continue
		}
		list, quoted = b.kind == markdown.Item && !b.quoted, b.quoted
		dst = append(dst, sourceUnit{b.first, b.last})
	}
	return dst
}

func (w *previewWindow) movableBlocks() []sourceUnit {
	if w.live == nil {
		return nil
	}
	if w.live.units == nil {
		w.live.units = groupedUnits(nil, w.live.blocks)
	}
	return w.live.units
}

func (u sourceUnit) bounds(src rope.Rope) (int, int) {
	last := u.last
	for last > u.first && strings.TrimSpace(src.Line(last)) == "" {
		last--
	}
	return src.LineStart(u.first), trimCR(src, src.LineEnd(last))
}
