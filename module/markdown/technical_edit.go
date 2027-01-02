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
	state              int8 // 0 inactive, 1 editing body, 2 editing fences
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
		state:     -1,
	}
	p.SetCaret(doc, -1)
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

// codeDisplayWithEmptyPlaceholders replaces empty lines with a zero-width
// space so Viva emits a text piece on every blank code line and CaretAt stays
// visible inside empty blocks and on blank lines after pressing Enter.
func codeDisplayWithEmptyPlaceholders(s string) string {
	if s == "" {
		return "\u200b"
	}
	var out strings.Builder
	out.Grow(len(s) + 8)
	first := true
	for line := range strings.SplitSeq(s, "\n") {
		if !first {
			out.WriteByte('\n')
		}
		first = false
		trimmed := strings.TrimSuffix(line, "\r")
		if trimmed == "" {
			out.WriteString("\u200b")
		} else {
			out.WriteString(trimmed)
		}
	}
	return out.String()
}

func (p *fenceProjection) mapBodyLines() {
	if p.emptyBody {
		p.parts = append(p.parts[:0], locatorPart{
			source:      locatorSpan{p.first, p.first},
			visible:     locatorSpan{0, len("\u200b")},
			placeholder: true,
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
		if size == 0 {
			l.addPlaceholder(at+skip, len("\u200b"))
		} else {
			l.add(at+skip, at+skip+size, size)
		}
		at += len(line) + 1
		l.visible++
	}
	if len(l.parts) == 0 {
		l.addPlaceholder(p.first, len("\u200b"))
	}
	p.parts = l.parts
}

func (p *fenceProjection) mapLines(first, last int) {
	l := liveLocator{parts: p.parts[:0]}
	at := first
	for line := range strings.SplitSeq(p.source[first:last], "\n") {
		size := len(strings.TrimSuffix(line, "\r"))
		if size == 0 {
			l.addPlaceholder(at, len("\u200b"))
		} else {
			l.add(at, at+size, size)
		}
		at += len(line) + 1
		l.visible++
	}
	if len(l.parts) == 0 {
		l.addPlaceholder(first, len("\u200b"))
	}
	p.parts = l.parts
}

func (p *fenceProjection) applyDoc(doc *markdown.Document, state int8) {
	doc.Reset()
	switch state {
	case 2:
		doc.AppendCode(0, p.info, codeDisplayWithEmptyPlaceholders(p.source))
		p.mapLines(0, len(p.source))
	case 1:
		doc.AppendCode(0, p.info, codeDisplayWithEmptyPlaceholders(p.body))
		p.mapBodyLines()
	default:
		if p.emptyBody {
			doc.AppendCode(0, p.info, "")
			p.parts = append(p.parts[:0], locatorPart{
				source:  locatorSpan{p.first, p.first},
				visible: locatorSpan{0, 0},
			})
		} else {
			doc.AppendCode(0, p.info, codeDisplayWithEmptyPlaceholders(p.body))
			p.mapBodyLines()
		}
	}
}

func (p *fenceProjection) bytes() int {
	return int(unsafe.Sizeof(*p)) + len(p.source) + cap(p.parts)*int(unsafe.Sizeof(locatorPart{}))
}

func (p *fenceProjection) SetCaret(doc *markdown.Document, at int) bool {
	next := int8(0)
	if at >= 0 {
		if at < p.first || at > p.last {
			next = 2
		} else {
			next = 1
		}
	}
	if next == p.state {
		return false
	}
	prev := p.state
	p.state = next
	// Switching between inactive (0) and body editing (1) on a non-empty fence
	// keeps the exact same document and layout unless emptyBody needs a caret anchor.
	if prev >= 0 && !p.emptyBody && prev != 2 && next != 2 {
		return false
	}
	p.applyDoc(doc, next)
	return true
}

func (p *fenceProjection) VisibleOffset(at int) int {
	if len(p.parts) == 0 {
		return 0
	}
	for _, r := range p.parts {
		if r.placeholder && at <= r.source.end {
			return r.visible.start
		}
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
			if r.placeholder {
				return r.source.start
			}
			return r.source.start + max(0, at-r.visible.start)
		}
	}
	return p.parts[len(p.parts)-1].source.end
}

// mathBlockProjection keeps display math blocks (`$$...$$` and ```math / ```tex
// / ```latex fences) and Mermaid diagrams (```mermaid fences) rendered offline
// while inactive, keeps the live rendered preview anchored underneath while the
// source is edited in place, and restores the clean diagram/formula on leave.
type mathBlockProjection struct {
	kind   string // "math" or "mermaid"
	source string
	body   string
	state  int8 // -1 uninitialized, 0 rendered, 1 editing source
	parts  []locatorPart
}

func newMathBlockProjection(doc *markdown.Document, src string) *mathBlockProjection {
	if len(doc.Blocks) != 1 || doc.Source() != src || len(src) > maxLiveBlockBytes {
		return nil
	}
	b := doc.Blocks[0]
	if b.Quote != 0 {
		return nil
	}
	var kind, body string
	switch b.Kind {
	case markdown.Paragraph:
		if !isDisplayMathText(src) {
			return nil
		}
		trimmed := strings.TrimSpace(src)
		kind = "math"
		body = strings.TrimSpace(trimmed[2 : len(trimmed)-2])
	case markdown.Code:
		lang := strings.ToLower(firstInfoWord(b.Info))
		switch lang {
		case "math", "tex", "latex":
			kind = "math"
		case "mermaid":
			kind = "mermaid"
		default:
			return nil
		}
		body = strings.TrimSpace(b.Text)
		if body == "" || len(body) > maxTechnicalSource {
			return nil
		}
	default:
		return nil
	}
	p := &mathBlockProjection{kind: kind, source: src, body: body, state: -1}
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
		if size == 0 {
			l.addPlaceholder(at, len("\u200b"))
		} else {
			l.add(at, at+size, size)
		}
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
	kind := p.kind
	if kind == "" {
		kind = "math"
	}
	codeLang := "latex"
	if kind == "mermaid" {
		codeLang = "mermaid"
	}
	if next == 1 {
		doc.AppendCode(0, codeLang, codeDisplayWithEmptyPlaceholders(p.source))
		p.mapSourceLines()
		if p.body != "" {
			doc.AppendParagraph(0, 0, []markdown.Span{technicalSpan(kind, p.body, " ")})
		}
		return true
	}
	doc.AppendParagraph(0, 0, []markdown.Span{technicalSpan(kind, p.body, p.source)})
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

// The fences are never shown, so the caret stays in the code between them. The
// language has its own field.
func (p *fenceProjection) SnapCaret(at int) int { return min(max(at, p.first), max(p.last, p.first)) }

func (p *fenceProjection) StepSource(at, dir int, _ bool) (int, bool) {
	return stepInside(at, dir, p.first, max(p.last, p.first), len(p.source))
}

func stepInside(at, dir, first, last, size int) (int, bool) {
	if dir < 0 && at <= first {
		return -1, true
	}
	if dir > 0 && at >= last {
		return size + 1, true
	}
	return 0, false
}

// formulaSpan is the part of a formula between delimiters on their own lines.
func (p *mathBlockProjection) formulaSpan() (int, int, bool) {
	first := strings.IndexByte(p.source, '\n') + 1
	last := strings.LastIndexByte(p.source, '\n')
	if first <= 0 || last < first {
		return 0, 0, false
	}
	if last > first && p.source[last-1] == '\r' {
		last--
	}
	return first, last, true
}

func (p *mathBlockProjection) SnapCaret(at int) int {
	if first, last, ok := p.formulaSpan(); ok {
		return min(max(at, first), last)
	}
	return at
}

func (p *mathBlockProjection) StepSource(at, dir int, _ bool) (int, bool) {
	if first, last, ok := p.formulaSpan(); ok {
		return stepInside(at, dir, first, last, len(p.source))
	}
	return 0, false
}

// fencedKey keeps Backspace and Delete from eating the hidden line break next
// to a fence. In an empty block they remove the block.
func (w *previewWindow) fencedKey(back bool) bool {
	v := w.sourceView
	if w.mode != modePreview || v.ReadOnly() {
		return false
	}
	start, end := v.Selection()
	src := v.TextSnapshot()
	block := w.flowBlock(src.LineOf(start))
	if start != end || block == nil {
		return false
	}
	base := src.LineStart(block.first)
	var first, last int
	switch p := v.DocProjectionAt(block.first).(type) {
	case *fenceProjection:
		first, last = p.first, max(p.last, p.first)
	case *mathBlockProjection:
		var ok bool
		if first, last, ok = p.formulaSpan(); !ok {
			return false
		}
	default:
		return false
	}
	if first == last {
		return w.replaceSource(base, trimCR(src, src.LineEnd(block.last)), "", base, base)
	}
	if back && start > base+last {
		// The closing marker is not text. Go on with what it closes.
		return v.SetSelection(base+last, base+last)
	}
	return back && start <= base+first || !back && start >= base+last
}
