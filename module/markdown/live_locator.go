// Adapted from MarkStack internal/markdownedit/locator.go (b44d0b8c).
// Copyright 2026 MarkStack Contributors. Apache-2.0, see LICENSE.markstack.
// The Lithe version builds block-local source/visible ranges from Viva spans
// on a hit, including its table separators and normalized code line breaks.

package main

import (
	"html"
	"strings"

	"github.com/vivaui/viva/markdown"
)

type locatorSpan struct{ start, end int }
type locatorPart struct {
	source, visible locatorSpan
	placeholder     bool
}

type liveLocator struct {
	source      string
	parts       []locatorPart
	at, visible int
}

// At a marker boundary, a click enters the next run while the end of a drag
// stays before the closing marker of the previous one.
func (l *liveLocator) visibleToSource(offset int, upstream bool) int {
	offset = min(max(offset, 0), l.visible)
	for _, p := range l.parts {
		if offset >= p.visible.start && (offset < p.visible.end || upstream && offset == p.visible.end) {
			if p.source.end-p.source.start == p.visible.end-p.visible.start {
				return p.source.start + offset - p.visible.start
			}
			if offset == p.visible.end {
				return p.source.end
			}
			return p.source.start
		}
	}
	if len(l.parts) > 0 {
		return l.parts[len(l.parts)-1].source.end
	}
	return l.at
}

func (l *liveLocator) add(start, end, size int) {
	l.parts = append(l.parts, locatorPart{source: locatorSpan{start, end}, visible: locatorSpan{l.visible, l.visible + size}})
	l.at = end
	l.visible += size
}

func (l *liveLocator) addPlaceholder(at, size int) {
	l.parts = append(l.parts, locatorPart{source: locatorSpan{at, at}, visible: locatorSpan{l.visible, l.visible + size}, placeholder: true})
	l.at = at
	l.visible += size
}

func (l *liveLocator) nextLine() {
	if n := strings.IndexByte(l.source[l.at:], '\n'); n >= 0 {
		l.at += n + 1
	} else {
		l.at = len(l.source)
	}
}

func (l *liveLocator) newline() {
	end := l.at
	l.nextLine()
	l.add(end, l.at, 1)
}

func liveSourceOffset(doc *markdown.Document, visible int, upstream bool) int {
	if len(doc.Blocks) == 0 {
		return 0
	}
	b := &doc.Blocks[0]
	l := liveLocator{source: doc.Source(), at: b.Start}
	switch b.Kind {
	case markdown.Code:
		l.nextLine()
		for line := range strings.SplitSeq(b.Text, "\n") {
			if l.visible > 0 || len(l.parts) > 0 {
				l.newline()
			}
			line = strings.TrimSuffix(line, "\r")
			// The parser can strip indentation and blockquote prefixes.
			raw, _, _ := strings.Cut(l.source[l.at:], "\n")
			end := l.at + len(strings.TrimSuffix(raw, "\r"))
			l.add(max(l.at, end-len(line)), end, len(line))
		}
	case markdown.Table:
		for i, cell := range doc.Cells(b) {
			switch {
			case i == 0:
			case i%b.Columns == 0:
				l.newline()
				if i == b.Columns {
					l.nextLine() // alignment row
				}
			default:
				line, _, _ := strings.Cut(l.source[l.at:], "\n")
				// A short table row has padded cells in the rendered text.
				// Their separators have no corresponding source bytes.
				n := strings.IndexByte(line, '|')
				l.add(l.at, l.at+n+1, 1)
			}
			l.spans(doc.CellSpans(cell))
		}
	default:
		line, _, _ := strings.Cut(l.source[l.at:], "\n")
		body := strings.TrimLeft(line, " \t>")
		switch b.Kind {
		case markdown.Heading:
			body = strings.TrimLeft(strings.TrimLeft(body, "#"), " \t")
		case markdown.Item:
			if i := strings.IndexAny(body, " \t"); i >= 0 {
				body = strings.TrimLeft(body[i:], " \t")
			}
		}
		l.at += len(line) - len(body)
		l.spans(doc.Spans(b))
	}
	return l.visibleToSource(visible, upstream)
}

func (l *liveLocator) spans(spans []markdown.Span) {
	for _, sp := range spans {
		if sp.Text == markdown.Newline {
			l.newline()
			continue
		}
		if sp.Text == "" {
			continue
		}
		// Search forward inside this line only. A repeated link label must
		// never be resolved against the previous link's hidden destination.
		line, _, _ := strings.Cut(l.source[l.at:], "\n")
		if n := strings.Index(line, sp.Text); n >= 0 && !strings.Contains(line[:n+len(sp.Text)], "&") {
			start := l.at + n
			l.add(start, start+len(sp.Text), len(sp.Text))
		} else {
			l.decodedSpan(line, sp.Text, sp.Style&markdown.Mono == 0 && sp.Image == "")
		}
		tail := strings.TrimLeft(l.source[l.at:], "*_~`")
		if strings.HasPrefix(tail, "](") {
			if end := linkEnd(tail[2:]); end >= 0 {
				l.at = len(l.source) - len(tail) + 2 + end + 1
			}
		}
	}
}

// Viva coalesces decoded character references with neighboring plain text.
// Keep the original byte range for an entity even when it becomes one rune.
func (l *liveLocator) decodedSpan(line, text string, decode bool) {
	base := l.at
	for i := 0; i < len(line) && len(text) > 0; {
		if decode && line[i] == '&' {
			if n := strings.IndexByte(line[i:min(len(line), i+34)], ';'); n > 0 {
				ref := line[i : i+n+1]
				if value := html.UnescapeString(ref); value != ref && strings.HasPrefix(text, value) {
					l.add(base+i, base+i+len(ref), len(value))
					i += len(ref)
					text = text[len(value):]
					continue
				}
			}
		}
		if line[i] != text[0] {
			i++
			continue
		}
		start := i
		for i < len(line) && len(text) > 0 && line[i] == text[0] {
			i++
			text = text[1:]
			if len(text) > 0 && text[0] == '&' {
				break
			}
		}
		l.add(base+start, base+i, i-start)
	}
}
