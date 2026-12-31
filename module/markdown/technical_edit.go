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
	expanded           bool
	parts              []locatorPart
}

func newFenceProjection(doc *markdown.Document, src string) *fenceProjection {
	if len(doc.Blocks) != 1 || doc.Blocks[0].Kind != markdown.Code || doc.Blocks[0].Quote != 0 || doc.Source() != src {
		return nil
	}
	b := doc.Blocks[0]
	first := strings.IndexByte(src, '\n') + 1
	last := strings.LastIndexByte(src, '\n')
	if first == 0 || last < first {
		return nil
	}
	ch, n, _, _, ok := parseFenceLine(src[:first])
	end, m, rest, quoted, closed := parseFenceLine(src[last+1:])
	if !ok || !closed || quoted || ch != end || m < n || strings.TrimSpace(rest) != "" {
		return nil
	}
	if src[last-1] == '\r' {
		last--
	}
	body := src[first:last]
	if strings.ReplaceAll(body, "\r\n", "\n") != strings.ReplaceAll(b.Text, "\r\n", "\n") || strings.Count(body, "\n") >= maxInlineRuns {
		return nil
	}
	p := &fenceProjection{source: src, info: b.Info, body: b.Text, first: first, last: last}
	p.mapLines(first, last)
	return p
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
		p.mapLines(p.first, p.last)
	}
	return true
}
func (p *fenceProjection) VisibleOffset(at int) int {
	for _, r := range p.parts {
		if at <= r.source.end {
			return r.visible.start + max(0, at-r.source.start)
		}
	}
	return p.parts[len(p.parts)-1].visible.end
}
func (p *fenceProjection) SourceOffset(at int, _ bool) int {
	for _, r := range p.parts {
		if at <= r.visible.end {
			return r.source.start + max(0, at-r.visible.start)
		}
	}
	return p.parts[len(p.parts)-1].source.end
}
