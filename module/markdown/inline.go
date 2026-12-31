package main

import (
	"strings"
	"unsafe"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

// Private to the module: the view passes span styles through to DecorateSpan.
const highlightStyle markdown.Style = 1 << 7

func (w *previewWindow) decorateInline(s markdown.Span) (components.MarkdownSpanDecoration, bool) {
	if s.Style&highlightStyle == 0 {
		return components.MarkdownSpanDecoration{}, false
	}
	fill := gfx.RGB24(0xffdf65)
	if w.around.dark() {
		fill = gfx.RGB24(0x765817)
	}
	return components.MarkdownSpanDecoration{Fill: fill, Radius: 3, PadX: 2}, true
}

// Each run consumes an exact slice of the original buffer. Never search for a
// label in the rendered text: a URL may contain the same label many times.
type inlineRun struct {
	start, body, end int
	span             markdown.Span
}

type inlineProjection struct {
	groups        []markerPair
	task, checked bool
	source        string
	block         markdown.Block
	runs          []inlineRun
	active        int
	parts         []locatorPart
}

const maxInlineRuns = 512

// Only accept a lossless alignment with Viva's parser. Transformed media,
// entities and compound syntax without an exact match retain source editing.
func newInlineProjection(doc *markdown.Document, src string) *inlineProjection {
	if len(doc.Blocks) != 1 || doc.Source() != src {
		return nil
	}
	b := doc.Blocks[0]
	if b.Kind != markdown.Heading && b.Kind != markdown.Item && b.Kind != markdown.Paragraph {
		return nil
	}
	spans := doc.Spans(&b)
	if len(spans) == 0 || len(spans) > maxInlineRuns {
		return nil
	}
	p := &inlineProjection{source: src, block: b, active: -2, runs: make([]inlineRun, 0, len(spans))}
	taskEnd := 0
	if b.Kind == markdown.Item {
		line, _, _ := strings.Cut(src, "\n")
		if m := taskLineRe.FindStringSubmatchIndex(strings.TrimSuffix(line, "\r")); m != nil {
			p.task = true
			p.checked = src[m[4]] != ' '
			taskEnd = m[1]
		}
	}
	pos := 0
	for i, s := range spans {
		if s.Image != "" {
			return nil
		}
		if i == 0 || spans[i-1].Text == markdown.Newline {
			line, _, _ := strings.Cut(src[pos:], "\n")
			body := strings.TrimLeft(line, " \t")
			for range b.Quote {
				body = strings.TrimLeft(strings.TrimPrefix(body, ">"), " \t")
			}
			if i == 0 {
				switch b.Kind {
				case markdown.Heading:
					body = strings.TrimLeft(strings.TrimPrefix(body, strings.Repeat("#", b.Level)), " \t")
				case markdown.Item:
					k := strings.IndexAny(body, " \t")
					if k < 0 {
						return nil
					}
					body = strings.TrimLeft(body[k:], " \t")
				}
			}
			if n := len(line) - len(body); n > 0 {
				p.runs = append(p.runs, inlineRun{start: pos, body: pos + n, end: pos + n})
				pos += n
			}
		}
		if s.Text == markdown.Newline {
			pos = p.trailingSpace(pos)
			if pos >= len(src) || src[pos] != '\n' {
				return nil
			}
		}
		if i == 0 && p.task {
			if len(p.runs) == 0 || taskEnd < pos+3 || len(s.Text) < 3 || !strings.HasPrefix(src[pos:], s.Text) {
				return nil
			}
			// Viva may trim the spaces after an otherwise empty checkbox.
			s.Text = s.Text[min(len(s.Text), taskEnd-pos):]
			pos = taskEnd
			p.runs[0].body = pos
			p.runs[0].end = pos
			if s.Text == "" {
				continue
			}
		}
		run, ok := matchInline(src, pos, s)
		if !ok {
			return nil
		}
		p.appendRun(run)
		pos = run.end
	}
	if p.trailingSpace(pos) != len(src) || len(p.runs) > maxInlineRuns {
		return nil
	}
	return p
}

func (p *inlineProjection) trailingSpace(pos int) int {
	start := pos
	for pos < len(p.source) && (p.source[pos] == ' ' || p.source[pos] == '\t') {
		pos++
	}
	if start != pos {
		p.runs = append(p.runs, inlineRun{start, start, pos, markdown.Span{Text: p.source[start:pos]}})
	}
	if pos < len(p.source) && p.source[pos] == '\r' {
		pos++
	}
	return pos
}

// The split preview has no caret projection. Reuse the same delimiter rules
// while keeping the original block offsets for synchronized scrolling.
func highlightPreview(spans []markdown.Span) []markdown.Span {
	var p inlineProjection
	for _, s := range spans {
		p.appendRun(inlineRun{span: s, end: len(s.Text)})
		if len(p.runs) > maxInlineRuns {
			return spans
		}
	}
	out := make([]markdown.Span, len(p.runs))
	for j, r := range p.runs {
		out[j] = r.span
	}
	return out
}

func (p *inlineProjection) appendRun(r inlineRun) {
	if r.start == r.body && r.span.Style == 0 && r.span.Link == "" && r.span.Image == "" {
		for len(p.runs) < maxInlineRuns {
			before, tail, found := strings.Cut(r.span.Text, "==")
			if !found {
				break
			}
			text, after, closed := strings.Cut(tail, "==")
			if !closed || text == "" || strings.TrimSpace(text) != text {
				break
			}
			at := r.start + len(before)
			if before != "" {
				p.runs = append(p.runs, inlineRun{r.start, r.start, at, markdown.Span{Text: before}})
			}
			end := at + len(text) + 4
			p.runs = append(p.runs, inlineRun{at, at + 2, end, markdown.Span{Text: text, Style: highlightStyle}})
			if after == "" {
				return
			}
			r.start, r.body, r.span.Text = end, end, after
		}
	}
	p.runs = append(p.runs, r)
}

func matchInline(src string, at int, s markdown.Span) (inlineRun, bool) {
	r := inlineRun{start: at, body: at, span: s}
	rest := src[at:]
	var marker string
	switch s.Style {
	case markdown.Bold, markdown.Italic, markdown.Bold | markdown.Italic:
		n := 0
		if s.Style&markdown.Bold != 0 {
			n += 2
		}
		if s.Style&markdown.Italic != 0 {
			n++
		}
		if len(rest) < n || (rest[0] != '*' && rest[0] != '_') {
			return r, false
		}
		marker = rest[:n]
	case markdown.Strike:
		marker = "~~"
	case markdown.Mono:
		marker = rest[:len(rest)-len(strings.TrimLeft(rest, "`"))]
	case 0:
	default:
		return r, false
	}
	if strings.HasPrefix(rest, "[") && strings.HasPrefix(rest[1:], s.Text) && strings.HasPrefix(rest[1+len(s.Text):], "](") {
		dst := at + len(s.Text) + 3
		n := linkEnd(src[dst:])
		if n < 0 {
			return r, false
		}
		r.body = at + 1
		r.end = dst + n + 1
		return r, true
	}
	if !strings.HasPrefix(rest, marker) {
		return r, false
	}
	r.body += len(marker)
	if !strings.HasPrefix(src[r.body:], s.Text) {
		return r, false
	}
	close := r.body + len(s.Text)
	if !strings.HasPrefix(src[close:], marker) {
		return r, false
	}
	r.end = close + len(marker)
	return r, true
}

func (p *inlineProjection) bytes() int {
	return int(unsafe.Sizeof(*p)) + cap(p.groups)*int(unsafe.Sizeof(markerPair{})) + cap(p.runs)*int(unsafe.Sizeof(inlineRun{})) + (len(p.runs)+2)*int(unsafe.Sizeof(locatorPart{})) + len(p.source)
}

func (p *inlineProjection) updateActive(caret int) bool {
	active := -1
	// Inner groups are appended first, so entering a nested style reveals
	// just its own two delimiters, even across multiple text runs.
	for _, g := range p.groups {
		if caret > p.runs[g.open].start && caret < p.runs[g.close].end {
			active = g.open
			break
		}
	}
	if caret >= 0 && active < 0 {
		for i, r := range p.runs {
			if caret < r.start {
				break
			}
			if caret >= r.start && caret <= r.end && r.span.Image != "" {
				active = i
				break
			}
			if caret < r.end && r.start != r.body && (caret > r.start || r.span.Text == "") {
				// Keep table columns stable while editing a label. Moving past
				// the label into its destination still exposes the source.
				if p.block.Kind == markdown.Table && r.span.Link != "" && r.span.Text != "" && caret <= r.body+len(r.span.Text) {
					break
				}
				active = i
				break
			}
		}
	}
	if p.active == active {
		return false
	}
	p.active = active
	return true
}

func (p *inlineProjection) SetCaret(doc *markdown.Document, caret int) bool {
	if !p.updateActive(caret) {
		return false
	}
	active := p.active
	if p.parts == nil {
		p.parts = make([]locatorPart, 0, len(p.runs)+2)
	}
	l := liveLocator{parts: p.parts[:0]}
	out := make([]markdown.Span, 0, len(p.runs)+2)
	closing := -1
	for _, g := range p.groups {
		if g.open == active {
			closing = g.close
			break
		}
	}
	for i, r := range p.runs {
		if r.span.Image != "" {
			if i == active {
				r.span.Image = ""
				r.span.Style = markdown.Mono
			}
			out = l.appendSpan(out, r.start, r.end, r.span)
			continue
		}
		if i == 0 && p.task && active != 0 {
			out = l.appendSpan(out, r.body, r.body, markdown.Span{Text: "\u2003\u2002"})
		}
		if p.checked && active != 0 {
			r.span.Style |= markdown.Strike
		}
		out = l.appendInline(out, p.source, r, i == active || i == closing)
	}
	p.parts = l.parts
	doc.Reset()
	b := p.block
	if active == 0 && closing < 0 && p.runs[0].span.Text == "" {
		b.Quote = 0
		if b.Kind == markdown.Item {
			b.Kind = markdown.Paragraph
		}
	}
	switch b.Kind {
	case markdown.Item:
		doc.AppendItem(b.Quote, b.Level, b.Number, out)
	case markdown.Heading:
		doc.AppendHeading(b.Quote, b.Level, out)
	default:
		doc.AppendParagraph(b.Quote, b.Level, out)
	}
	return true
}

func (l *liveLocator) appendSpan(out []markdown.Span, start, end int, s markdown.Span) []markdown.Span {
	l.add(start, end, len(s.Text))
	return append(out, s)
}

func (l *liveLocator) appendInline(out []markdown.Span, src string, r inlineRun, active bool) []markdown.Span {
	if active {
		out = l.appendSpan(out, r.start, r.body, markdown.Span{Text: src[r.start:r.body]})
	}
	if r.span.Text == "" {
		return out
	}
	end := r.body + len(r.span.Text)
	out = l.appendSpan(out, r.body, end, r.span)
	if active {
		out = l.appendSpan(out, end, r.end, markdown.Span{Text: src[end:r.end]})
	}
	return out
}

func (p *inlineProjection) VisibleOffset(source int) int {
	for _, part := range p.parts {
		if part.source.start == part.source.end && source >= part.source.end {
			continue
		}
		if source <= part.source.end {
			return part.visible.start + max(0, source-part.source.start)
		}
	}
	return p.parts[len(p.parts)-1].visible.end
}

func (p *inlineProjection) SourceOffset(visible int, upstream bool) int {
	l := liveLocator{parts: p.parts, visible: p.parts[len(p.parts)-1].visible.end}
	return l.visibleToSource(visible, upstream)
}
