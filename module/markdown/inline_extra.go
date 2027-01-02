package main

import (
	_ "embed"
	"regexp"
	"strings"
	"sync"

	"github.com/vivaui/viva/markdown"
	"github.com/yuin/goldmark/ast"
	"golang.org/x/net/html/atom"
)

// Inline syntax beyond CommonMark that Typora shows typeset: simple HTML tags,
// emoji names, footnotes and link definitions.

type htmlTagScope struct {
	name          string
	group, parent int
	style         markdown.Style
}

type inlineTag struct {
	name             string
	closing, comment bool
	lineBreak        bool
	style            markdown.Style
}

// inlineTagStyles are the tags with an exact typeset form. Others keep the
// block's source editing.
var inlineTagStyles = map[string]markdown.Style{
	"u": underlineStyle, "ins": underlineStyle,
	"b": markdown.Bold, "strong": markdown.Bold,
	"i": markdown.Italic, "em": markdown.Italic,
	"s": markdown.Strike, "del": markdown.Strike, "strike": markdown.Strike,
	"code": markdown.Mono, "kbd": keyStyle | markdown.Mono, "mark": highlightStyle,
}

func parseInlineTag(raw string) inlineTag {
	if strings.HasPrefix(raw, "<!--") {
		return inlineTag{comment: true}
	}
	body := strings.TrimSuffix(strings.TrimPrefix(raw, "<"), ">")
	t := inlineTag{closing: strings.HasPrefix(body, "/")}
	name := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(body, "/")))
	if strings.TrimSpace(strings.TrimSuffix(name, "/")) == "br" && !t.closing {
		return inlineTag{lineBreak: true}
	}
	style, ok := inlineTagStyles[name]
	if !ok {
		return inlineTag{}
	}
	t.name, t.style = name, style
	return t
}

// tagName is the element an HTML tag names, in lower case.
func tagName(raw string) string {
	body := strings.TrimLeft(raw, "</")
	end := strings.IndexAny(body, " \t\r\n/>")
	if end < 0 {
		end = len(body)
	}
	return strings.ToLower(body[:end])
}

// literalTag reports whether a tag is ordinary text: a name HTML does not
// have, as in List<String>, or one half of a pair.
func literalTag(node ast.Node, tag inlineTag, closesOpen bool, plain string) bool {
	if tag.lineBreak || tag.comment {
		return false
	}
	raw := node.(*ast.RawHTML)
	seg := raw.Segments.At(0)
	text := plain[seg.Start:seg.Stop]
	name := tagName(text)
	if name == "" || strings.HasPrefix(text, "<!") || strings.HasPrefix(text, "<?") {
		return false
	}
	if atom.Lookup([]byte(name)) == 0 {
		return true
	}
	if strings.HasPrefix(text, "</") {
		return tag.name != "" && !closesOpen
	}
	return tag.name != "" && !closesInlineTag(node, name, plain)
}

// loneInlineTag reports whether the text is nothing but one opening inline tag.
func loneInlineTag(text string) bool {
	text = strings.TrimSpace(text)
	if len(text) < 3 || text[0] != '<' || strings.IndexByte(text, '>') != len(text)-1 {
		return false
	}
	tag := parseInlineTag(text)
	return tag.name != "" && !tag.closing
}

// linkTail is the length of what closes a link's label: `](url)`, `][ref]` or
// `]`. It is negative when s starts with none of them.
func linkTail(s string) int {
	switch {
	case strings.HasPrefix(s, "]("):
		if end := linkEnd(s[2:]); end >= 0 {
			return end + 3
		}
		return -1
	case strings.HasPrefix(s, "]["):
		end := strings.IndexByte(s[2:], ']')
		if end < 0 || strings.ContainsAny(s[2:2+end], "[\n\r") {
			return -1
		}
		return end + 3
	case strings.HasPrefix(s, "]"):
		return 1
	}
	return -1
}

// closesInlineTag reports whether a later sibling closes the tag at node.
func closesInlineTag(node ast.Node, name, plain string) bool {
	depth := 0
	for next := node.NextSibling(); next != nil; next = next.NextSibling() {
		raw, ok := next.(*ast.RawHTML)
		if !ok || raw.Segments.Len() != 1 {
			continue
		}
		seg := raw.Segments.At(0)
		if seg.Stop > len(plain) {
			return false
		}
		tag := parseInlineTag(plain[seg.Start:seg.Stop])
		if tag.name != name {
			continue
		}
		if !tag.closing {
			depth++
			continue
		}
		if depth == 0 {
			return true
		}
		depth--
	}
	return false
}

// GitHub's emoji names (https://api.github.com/emojis), one per line.
//
//go:embed assets/emoji.tsv
var emojiTable string

var emojiNames = sync.OnceValue(func() map[string]string {
	names := make(map[string]string, 2000)
	for line := range strings.SplitSeq(emojiTable, "\n") {
		if name, symbol, ok := strings.Cut(line, "\t"); ok {
			names[name] = symbol
		}
	}
	return names
})

// shorthandSpan reads a wiki image, emoji name or footnote reference at the start of s.
func shorthandSpan(s string, style markdown.Style) (markdown.Span, int) {
	if s[0] == '!' {
		if !strings.HasPrefix(s, "![[") {
			return markdown.Span{}, 0
		}
		m := obsidianPrefix.FindStringSubmatch(s)
		if m == nil || isVideoExtension(m[1]) {
			return markdown.Span{}, 0
		}
		dest := encodeMarkdownPath(strings.TrimSpace(m[1]))
		return markdown.Span{Text: m[0], Image: dest, Style: style | markdown.Mono | imageSourceStyle}, len(m[0])
	}
	if s[0] == ':' {
		end := strings.IndexByte(s[1:min(len(s), 48)], ':')
		if end <= 0 {
			return markdown.Span{}, 0
		}
		name := s[1 : end+1]
		if strings.ContainsAny(name, " \t\n/") {
			return markdown.Span{}, 0
		}
		if symbol := emojiNames()[name]; symbol != "" {
			return markdown.Span{Text: symbol, Style: style}, end + 2
		}
		return markdown.Span{}, 0
	}
	label, ok := noteLabel(s)
	if !ok {
		return markdown.Span{}, 0
	}
	return markdown.Span{Text: label, Style: style | footnoteStyle, Link: noteScheme + label}, len(label) + 3
}

// A footnote may still be empty. A link definition needs its destination.
var definitionRe = regexp.MustCompile(`^ {0,3}(?:(\[\^)([^\]\[\n]+)(\]:)([ \t]*)(.*)|(\[)([^\]\[\n^][^\]\[\n]*)(\]:)([ \t]+)(\S.*))$`)

func isDefinition(line string) bool { return definitionRe.MatchString(line) }

// buildDefinition keeps a link or footnote definition visible, with its
// brackets faded. Markdown itself drops these lines.
func (p *inlineProjection) buildDefinition(bl *blockLines, refDefs string) bool {
	if p.block.Kind != markdown.Paragraph || len(bl.lines) != 1 || p.block.Quote != 0 {
		return false
	}
	ln := bl.lines[0]
	m := definitionRe.FindStringSubmatchIndex(bl.plain)
	if m == nil {
		return false
	}
	footnote := m[2] >= 0
	if !footnote {
		m = append([]int{m[0], m[1]}, m[12:]...)
	}
	at := func(i int) int { return ln.prefixEnd + m[i] }
	emit := func(from, to int, sp markdown.Span) {
		if to > from {
			sp.Text = p.source[from:to]
			p.runs = append(p.runs, inlineRun{start: from, body: from, end: to, span: sp, kind: runText, group: -1})
		}
	}
	if ln.prefixEnd > 0 {
		return false
	}
	p.definition = true
	emit(0, at(3), markdown.Span{Style: syntaxStyle})
	emit(at(4), at(5), markdown.Span{Style: markdown.Bold | definitionStyle})
	emit(at(6), at(9), markdown.Span{Style: syntaxStyle})
	if !footnote {
		dest, title, _ := strings.Cut(p.source[at(10):at(11)], " ")
		emit(at(10), at(10)+len(dest), markdown.Span{Style: underlineStyle})
		if title != "" {
			emit(at(10)+len(dest), at(11), markdown.Span{})
		}
		return true
	}
	p.note = p.source[at(4):at(5)]
	if at(10) == at(11) {
		p.noteEmpty = true
		return true
	}
	// A footnote's text has inline formatting of its own.
	n := len(p.runs)
	rest := blockLines{plain: bl.plain[m[10]:], lines: []strippedLine{{
		lineStart: at(10), quoteEnd: at(10), prefixEnd: at(10),
		bodyEnd: ln.bodyEnd, trailEnd: ln.trailEnd, lineEnd: ln.lineEnd,
		plainEnd: len(bl.plain) - m[10],
	}}}
	groups := len(p.groups)
	if !p.buildASTLines(&rest, refDefs) {
		p.runs, p.groups = p.runs[:n], p.groups[:groups]
		emit(at(10), at(11), markdown.Span{})
	}
	return true
}

// prefixBefore finds the hidden block markers that end at source, and where
// they start.
func (p *inlineProjection) prefixBefore(source int) (int, bool) {
	from, found := source, false
	for i := len(p.runs) - 1; i >= 0; i-- {
		r := p.runs[i]
		if r.kind != runPrefix && r.kind != runQuotePrefix || r.group >= 0 && p.groups[r.group].trailing {
			continue
		}
		if r.start < from && r.end >= from {
			from, found = r.start, true
		}
	}
	return from, found
}

// SnapCaret implements editorview.DocCaretSnapper.
func (p *inlineProjection) SnapCaret(source int) int {
	for _, r := range p.runs {
		if r.start > source {
			break
		}
		if (r.kind == runPrefix || r.kind == runQuotePrefix) && source < r.end && (r.group < 0 || !p.groups[r.group].trailing) {
			source = r.end
		}
	}
	return source
}
