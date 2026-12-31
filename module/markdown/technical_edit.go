package main

import (
	"strings"
	"unsafe"

	"github.com/vivaui/viva/markdown"
)

// Keep the native monospace block while editing. Only reveal the fences
// when navigating into their source ranges. Viva normalizes CRLF to LF.
type fenceProjection struct {
	source, info, body string
	first, last        int
	indent             int
	emptyBody          bool
	expanded           bool
	parts              []locatorPart
}

func newFenceProjection(doc *markdown.Document, src string) *fenceProjection {
	if len(doc.Blocks) != 1 || doc.Blocks[0].Kind != markdown.Code || doc.Blocks[0].Quote != 0 || doc.Source() != src {
		return nil
	}
	b := doc.Blocks[0]
	nl0 := strings.IndexByte(src, '\n')
	if nl0 < 0 {
		return nil
	}
	first := nl0 + 1
	lastNL := strings.LastIndexByte(src, '\n')
	if lastNL < nl0 {
		return nil
	}
	openLine := strings.TrimSuffix(src[:nl0], "\r")
	ch, n, _, _, ok := parseFenceLine(openLine)
	end, m, rest, quoted, closed := parseFenceLine(strings.TrimSuffix(src[lastNL+1:], "\r"))
	if !ok || !closed || quoted || ch != end || m < n || strings.TrimSpace(rest) != "" {
		return nil
	}
	indent := len(openLine) - len(strings.TrimLeft(openLine, " "))
	emptyBody := lastNL == nl0
	last := lastNL
	if !emptyBody && last > first && src[last-1] == '\r' {
		last--
	}
	var body string
	if !emptyBody {
		body = src[first:last]
	}
	if strings.Count(body, "\n") >= maxInlineRuns {
		return nil
	}
	stripped := stripFenceIndent(body, indent)
	if strings.ReplaceAll(stripped, "\r\n", "\n") != strings.ReplaceAll(b.Text, "\r\n", "\n") {
		return nil
	}
	p := &fenceProjection{
		source:    src,
		info:      b.Info,
		body:      b.Text,
		first:     first,
		last:      last,
		indent:    indent,
		emptyBody: emptyBody,
	}
	p.mapBodyLines()
	return p
}

func stripFenceIndent(body string, indent int) string {
	if indent <= 0 || body == "" {
		return body
	}
	var out strings.Builder
	out.Grow(len(body))
	for i, line := range strings.Split(body, "\n") {
		if i > 0 {
			out.WriteByte('\n')
		}
		skip := 0
		for skip < indent && skip < len(line) && line[skip] == ' ' {
			skip++
		}
		out.WriteString(line[skip:])
	}
	return out.String()
}

func (p *fenceProjection) mapBodyLines() {
	if p.emptyBody {
		p.parts = append(p.parts[:0], locatorPart{
			source:  locatorSpan{p.first, p.first},
			visible: locatorSpan{0, 0},
		})
		return
	}
	l := liveLocator{parts: p.parts[:0]}
	at := p.first
	for line := range strings.SplitSeq(p.source[p.first:p.last], "\n") {
		raw := strings.TrimSuffix(line, "\r")
		skip := 0
		for skip < p.indent && skip < len(raw) && raw[skip] == ' ' {
			skip++
		}
		size := len(raw) - skip
		l.add(at+skip, at+skip+size, size)
		at += len(line) + 1
		l.visible++
	}
	if len(l.parts) == 0 {
		l.add(p.first, p.first, 0)
	}
	p.parts = l.parts
}

func (p *fenceProjection) mapLines(first, last int) {
	l := liveLocator{parts: p.parts[:0]}
	at := first
	for line := range strings.SplitSeq(p.source[first:last], "\n") {
		size := len(strings.TrimSuffix(line, "\r"))
		l.add(at, at+size, size)
		at += len(line) + 1
		l.visible++
	}
	if len(l.parts) == 0 {
		l.add(first, first, 0)
	}
	p.parts = l.parts
}

func (p *fenceProjection) bytes() int {
	return int(unsafe.Sizeof(*p)) + len(p.source) + cap(p.parts)*int(unsafe.Sizeof(locatorPart{}))
}

func (p *fenceProjection) SetCaret(doc *markdown.Document, at int) bool {
	expand := at >= 0 && (at < p.first || at > p.last)
	if expand == p.expanded {
		return false
	}
	p.expanded = expand
	doc.Reset()
	if expand {
		doc.AppendCode(0, p.info, p.source)
		p.mapLines(0, len(p.source))
	} else {
		doc.AppendCode(0, p.info, p.body)
		p.mapBodyLines()
	}
	return true
}

func (p *fenceProjection) VisibleOffset(at int) int {
	if len(p.parts) == 0 {
		return 0
	}
	for _, r := range p.parts {
		if at <= r.source.end {
			return r.visible.start + max(0, at-r.source.start)
		}
	}
	return p.parts[len(p.parts)-1].visible.end
}

func (p *fenceProjection) SourceOffset(at int, _ bool) int {
	if len(p.parts) == 0 {
		return 0
	}
	for _, r := range p.parts {
		if at <= r.visible.end {
			return r.source.start + max(0, at-r.visible.start)
		}
	}
	return p.parts[len(p.parts)-1].source.end
}

// mathBlockProjection keeps display math blocks (`$$...$$` and ```math / ```tex
// / ```latex fences) rendered offline while inactive, reveals the editable
// LaTeX source in place when the caret enters, and restores rendering on leave.
type mathBlockProjection struct {
	source   string
	body     string
	state    int8 // -1 uninitialized, 0 rendered, 1 editing source
	parts    []locatorPart
}

func newMathBlockProjection(doc *markdown.Document, src string) *mathBlockProjection {
	if len(doc.Blocks) != 1 || doc.Source() != src || len(src) > maxLiveBlockBytes {
		return nil
	}
	b := doc.Blocks[0]
	if b.Quote != 0 {
		return nil
	}
	var body string
	switch b.Kind {
	case markdown.Paragraph:
		if !isDisplayMathText(src) {
			return nil
		}
		trimmed := strings.TrimSpace(src)
		body = strings.TrimSpace(trimmed[2 : len(trimmed)-2])
	case markdown.Code:
		lang := strings.ToLower(firstInfoWord(b.Info))
		if lang != "math" && lang != "tex" && lang != "latex" {
			return nil
		}
		body = strings.TrimSpace(b.Text)
		if body == "" || len(body) > maxTechnicalSource {
			return nil
		}
	default:
		return nil
	}
	p := &mathBlockProjection{source: src, body: body, state: -1}
	p.SetCaret(doc, -1)
	return p
}

func (p *mathBlockProjection) bytes() int {
	return int(unsafe.Sizeof(*p)) + len(p.source) + len(p.body) + cap(p.parts)*int(unsafe.Sizeof(locatorPart{}))
}

func (p *mathBlockProjection) mapSourceLines() {
	l := liveLocator{parts: p.parts[:0]}
	at := 0
	for line := range strings.SplitSeq(p.source, "\n") {
		size := len(strings.TrimSuffix(line, "\r"))
		l.add(at, at+size, size)
		at += len(line) + 1
		l.visible++
	}
	if len(l.parts) == 0 {
		l.add(0, 0, 0)
	}
	p.parts = l.parts
}

func (p *mathBlockProjection) SetCaret(doc *markdown.Document, at int) bool {
	next := int8(0)
	if at >= 0 {
		next = 1
	}
	if next == p.state {
		return false
	}
	p.state = next
	doc.Reset()
	if next == 1 {
		doc.AppendCode(0, "latex", p.source)
		p.mapSourceLines()
		return true
	}
	doc.AppendParagraph(0, 0, []markdown.Span{technicalSpan("math", p.body, p.source)})
	p.parts = append(p.parts[:0], locatorPart{
		source:  locatorSpan{0, len(p.source)},
		visible: locatorSpan{0, len(p.source)},
	})
	return true
}

func (p *mathBlockProjection) VisibleOffset(at int) int {
	if len(p.parts) == 0 {
		return 0
	}
	for _, r := range p.parts {
		if at <= r.source.end {
			return r.visible.start + max(0, at-r.source.start)
		}
	}
	return p.parts[len(p.parts)-1].visible.end
}

func (p *mathBlockProjection) SourceOffset(at int, _ bool) int {
	if len(p.parts) == 0 {
		return 0
	}
	for _, r := range p.parts {
		if at <= r.visible.end {
			return r.source.start + max(0, at-r.visible.start)
		}
	}
	return p.parts[len(p.parts)-1].source.end
}
