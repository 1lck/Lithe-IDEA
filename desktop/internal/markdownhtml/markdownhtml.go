// Package markdownhtml gives the native Markdown page the HTML that common tags in a file hold.
//
// Parse asks Viva to leave HTML tags in the Markdown text. Apply converts the blocks into
// a new Document, keeping their source ranges for scroll sync and the outline.
// Inline tags become the styles, links and images Viva already draws, and block tags
// (headings, paragraphs, lists, quotes, preformatted text, tables, rules) become the blocks of
// the same kinds. Tags outside that set keep their source text, so nothing is silently dropped.
//
// The supported tags are the ones of the shared dialect's native list: p, br, h1 to h6,
// strong and b, em and i, s, del and strike, u (drawn without underline, which Viva's styles
// do not have), code and kbd, a with an http, https or mailto href, img, ul, ol with start,
// li, blockquote, table with thead, tbody, tr, td and th, pre and hr. Other elements that only
// wrap content (div, center, span, sub, sup, mark and so on) are transparent. Rendering is
// lossy where Viva cannot draw the result (underline, sub and superscript, alignment): the text
// shows without the styling, and that is reported as a gap rather than drawn wrongly.
package markdownhtml

import (
	"strings"

	"github.com/vivaui/viva/markdown"
)

// Parse keeps tags for Apply, including the opening line of a multi-line pre block.
func Parse(parsed *markdown.Document, source string) {
	parsed.ParseWithOptions(source, markdown.ParseOptions{PreserveHTML: true})
}

// Apply rewrites the blocks returned by Parse into dst. dst is reset
// first; each block of dst takes the byte range of the block of parsed it came from.
func Apply(dst, parsed *markdown.Document, source string) {
	dst.Reset()
	c := &converter{out: dst}
	for i := range parsed.Blocks {
		b := &parsed.Blocks[i]
		first := len(dst.Blocks)
		c.block(b, parsed, source)
		for j := first; j < len(dst.Blocks); j++ {
			dst.Blocks[j].Start, dst.Blocks[j].End = b.Start, b.End
		}
	}
}

// ApplyHTML presents Core's sanitized Markdown HTML through the native renderer.
// Text nodes are already parsed content: interpreting Markdown again would turn
// escaped source such as `**literal**` into formatting and lose its meaning.
func ApplyHTML(dst *markdown.Document, source string) {
	dst.Reset()
	c := &converter{out: dst, html: true}
	c.fragment(tokenize(source))
}

// converter writes the converted blocks of one Apply call.
type converter struct {
	out  *markdown.Document
	html bool
	// scratch parses Markdown that sits in the text of an HTML fragment; its spans are copied
	// out before the next parse.
	scratch markdown.Document
}

func (c *converter) block(b *markdown.Block, parsed *markdown.Document, source string) {
	switch b.Kind {
	case markdown.Code:
		c.out.AppendCode(b.Quote, b.Info, b.Text)
	case markdown.Rule:
		c.out.AppendRule(b.Quote)
	case markdown.Labeled:
		c.out.AppendLabeled(b.Quote, convertSpans(parsed.LabelSpans(b)), convertSpans(parsed.Spans(b)))
	case markdown.Table:
		c.table(b, parsed)
	case markdown.Heading:
		c.out.AppendHeading(b.Quote, b.Level, convertSpans(parsed.Spans(b)))
	case markdown.Item:
		c.out.AppendItem(b.Quote, b.Level, b.Number, convertSpans(parsed.Spans(b)))
	case markdown.Paragraph:
		if raw := blockSource(source, b); b.Quote == 0 && b.Level == 0 {
			if toks := tokenize(raw); len(toks) > 0 && toks[0].kind != tokenText {
				c.fragment(toks)
				return
			}
		}
		c.out.AppendParagraph(b.Quote, b.Level, convertSpans(parsed.Spans(b)))
	}
}

// blockSource is the source text of b, or "" when its range does not lie in source.
func blockSource(source string, b *markdown.Block) string {
	if b.Start < 0 || b.End < b.Start || b.End > len(source) {
		return ""
	}
	return strings.TrimLeft(source[b.Start:b.End], " \t")
}

func (c *converter) table(b *markdown.Block, parsed *markdown.Document) {
	if b.Columns <= 0 {
		return
	}
	cells := parsed.Cells(b)
	var rows [][]markdown.TableCell
	for i := 0; i < len(cells); i += b.Columns {
		end := i + b.Columns
		if end > len(cells) {
			end = len(cells)
		}
		row := make([]markdown.TableCell, 0, end-i)
		for _, cell := range cells[i:end] {
			row = append(row, markdown.TableCell{Align: cell.Align, Spans: convertSpans(parsed.CellSpans(cell))})
		}
		rows = append(rows, row)
	}
	c.out.AppendTable(b.Quote, b.Columns, rows)
}

// markdown parses Markdown inside an HTML text and returns its spans, copied.
func (c *converter) markdown(text string) []markdown.Span {
	Parse(&c.scratch, text)
	var out []markdown.Span
	for i := range c.scratch.Blocks {
		b := &c.scratch.Blocks[i]
		if len(out) > 0 {
			out = append(out, markdown.Span{Text: markdown.Newline})
		}
		out = append(out, c.scratch.Spans(b)...)
	}
	return out
}

// frame is an inline element that is open: the style and link it gives the text it wraps.
type frame struct {
	name  string
	style markdown.Style
	link  string
}

// inlineStyles are the elements that set a style on the text they wrap.
var inlineStyles = map[string]markdown.Style{
	"strong": markdown.Bold, "b": markdown.Bold,
	"em": markdown.Italic, "i": markdown.Italic,
	"s": markdown.Strike, "del": markdown.Strike, "strike": markdown.Strike,
	"code": markdown.Mono, "kbd": markdown.Mono,
}

// transparentInline are inline elements whose text is drawn as it is, without their formatting.
var transparentInline = map[string]bool{
	"u": true, "ins": true, "sub": true, "sup": true, "mark": true, "span": true,
	"font": true, "small": true, "big": true, "abbr": true,
}

// inline tracks the inline elements open around the text being converted.
type inline struct {
	frames []frame
}

// handle opens or closes the inline element t names. It reports whether t is one it knows.
func (in *inline) handle(t token) bool {
	if t.kind == tokenVoid {
		return false
	}
	if t.kind == tokenClose {
		for i := len(in.frames) - 1; i >= 0; i-- {
			if in.frames[i].name == t.name {
				in.frames = append(in.frames[:i], in.frames[i+1:]...)
				return true
			}
		}
		return transparentInline[t.name]
	}
	if style, ok := inlineStyles[t.name]; ok {
		in.frames = append(in.frames, frame{name: t.name, style: style})
		return true
	}
	if t.name == "a" {
		in.frames = append(in.frames, frame{name: "a", link: safeLink(t.attrs["href"])})
		return true
	}
	return transparentInline[t.name]
}

func (in *inline) style() markdown.Style {
	var s markdown.Style
	for _, f := range in.frames {
		s |= f.style
	}
	return s
}

func (in *inline) link() string {
	for i := len(in.frames) - 1; i >= 0; i-- {
		if in.frames[i].link != "" {
			return in.frames[i].link
		}
	}
	return ""
}

// span is text drawn with the styles and link of the open elements, on top of base's own.
func (in *inline) span(text string, base markdown.Span) markdown.Span {
	s := markdown.Span{Text: text, Style: base.Style | in.style(), Link: base.Link}
	if link := in.link(); link != "" {
		s.Link = link
	}
	return s
}

// safeLink keeps a destination only when Viva would link it: http, https or mailto.
func safeLink(dest string) string {
	dest = strings.TrimSpace(dest)
	lower := strings.ToLower(dest)
	for _, scheme := range []string{"http://", "https://", "mailto:"} {
		if strings.HasPrefix(lower, scheme) {
			return dest
		}
	}
	return ""
}

// convertSpans applies the inline tags in the text of spans, which Viva has parsed already, to
// the spans they wrap. Tags may open in one span and close in another.
func convertSpans(spans []markdown.Span) []markdown.Span {
	out := make([]markdown.Span, 0, len(spans))
	var in inline
	for _, base := range spans {
		if base.Image != "" || !strings.ContainsRune(base.Text, '<') {
			out = append(out, in.span(base.Text, base))
			if base.Image != "" {
				out[len(out)-1].Image = base.Image
			}
			continue
		}
		for _, t := range tokenize(base.Text) {
			switch t.kind {
			case tokenText:
				// Viva decoded the text already; the raw text is what it wrote.
				out = append(out, in.span(t.raw, base))
			case tokenOpen, tokenClose, tokenVoid:
				if in.handle(t) {
					continue
				}
				switch {
				case t.kind == tokenVoid && t.name == "br":
					out = append(out, markdown.Span{Text: markdown.Newline, Style: base.Style | in.style()})
				case t.kind == tokenVoid && t.name == "img":
					out = append(out, imageSpan(t, in.style(), in.link()))
				case t.kind == tokenVoid && t.name == "hr":
				default:
					out = append(out, in.span(t.raw, base))
				}
			}
		}
	}
	return out
}

// imageSpan is the span of an <img>: its alt text, drawn as an image of its src.
func imageSpan(t token, style markdown.Style, link string) markdown.Span {
	src := strings.TrimSpace(t.attrs["src"])
	if src == "" {
		return markdown.Span{Text: t.attrs["alt"], Style: style, Link: link}
	}
	return markdown.Span{Text: t.attrs["alt"], Style: style, Link: link, Image: src}
}
