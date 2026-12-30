package main

import (
	"strings"
	"unsafe"

	"github.com/vivaui/viva/markdown"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

type markerPair struct{ open, close int }

var nestedParser = goldmark.New(goldmark.WithExtensions(extension.Strikethrough)).Parser()

// Goldmark supplies text ranges. Verify the gaps too: reference links, HTML
// and transformed text must never be mistaken for editable punctuation.
func nestedProjection(doc *markdown.Document, src string) *inlineProjection {
	if len(doc.Blocks) != 1 || doc.Source() != src || !strings.ContainsAny(src, "*_~[") {
		return nil
	}
	b := doc.Blocks[0]
	if b.Kind != markdown.Paragraph && b.Kind != markdown.Heading && b.Kind != markdown.Item {
		return nil
	}
	raw := strings.TrimSuffix(src, "\r")
	prefix := stripBlockRe.FindString(raw)
	if taskLineRe.MatchString(raw) {
		return nil
	}
	body := raw[len(prefix):]
	root := nestedParser.Parse(text.NewReader([]byte(body))).FirstChild()
	if root == nil || root.NextSibling() != nil || root.Kind() != ast.KindParagraph {
		return nil
	}
	p := &inlineProjection{source: src, block: b, active: -2}
	at := 0
	marker := func(n int) int {
		idx := len(p.runs)
		p.runs = append(p.runs, inlineRun{start: at, body: at + n, end: at + n})
		at += n
		return idx
	}
	if prefix != "" {
		marker(len(prefix))
	}
	var walk func(ast.Node, markdown.Style, string, int) bool
	walk = func(parent ast.Node, style markdown.Style, link string, depth int) bool {
		if depth > 24 {
			return false
		}
		for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
			if len(p.runs) >= maxInlineRuns || at >= len(raw) {
				return false
			}
			next, dest, n := style, link, 0
			switch v := node.(type) {
			case *ast.Text:
				end := len(prefix) + v.Segment.Stop
				if at != len(prefix)+v.Segment.Start || end <= at || end > len(raw) || v.Segment.Padding != 0 {
					return false
				}
				p.runs = append(p.runs, inlineRun{at, at, end, markdown.Span{Text: src[at:end], Style: style, Link: link}})
				at = end
				if v.SoftLineBreak() || v.HardLineBreak() {
					at = p.trailingSpace(at)
					if at >= len(raw) || src[at] != '\n' {
						return false
					}
					p.runs = append(p.runs, inlineRun{at, at, at + 1, markdown.Span{Text: markdown.Newline}})
					at++
				}
				continue
			case *ast.Emphasis:
				n = v.Level
				if n == 2 {
					next |= markdown.Bold
				} else {
					next |= markdown.Italic
				}
			case *extast.Strikethrough:
				n = 2
				next |= markdown.Strike
			case *ast.CodeSpan:
				n = len(raw[at:]) - len(strings.TrimLeft(raw[at:], "`"))
				next |= markdown.Mono
			case *ast.Link:
				if src[at] != '[' || len(v.Destination) == 0 {
					return false
				}
				n = 1
				dest = string(v.Destination)
				if !isSafeRelativeHref(dest) && !isRemoteHTTPURL(dest) && !strings.HasPrefix(dest, "mailto:") {
					return false
				}
			default:
				return false
			}
			if n <= 0 || at+n > len(raw) {
				return false
			}
			delim := raw[at : at+n]
			open := marker(n)
			if !walk(node, next, dest, depth+1) || len(p.runs) == open+1 {
				return false
			}
			if delim == "[" {
				if !strings.HasPrefix(raw[at:], "](") {
					return false
				}
				end := linkEnd(raw[at+2:])
				if end < 0 {
					return false
				}
				n = end + 3
			} else if !strings.HasPrefix(raw[at:], delim) {
				return false
			}
			p.groups = append(p.groups, markerPair{open, marker(n)})
		}
		return true
	}
	if !walk(root, 0, "", 0) || at != len(raw) || len(p.groups) == 0 || len(p.runs) > maxInlineRuns {
		return nil
	}
	return p
}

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
