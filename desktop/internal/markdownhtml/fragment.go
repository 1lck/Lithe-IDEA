package markdownhtml

import (
	"html"
	"strconv"
	"strings"

	"github.com/vivaui/viva/markdown"
)

// transparentBlocks wrap content in their own block; the content is drawn as paragraphs.
var transparentBlocks = map[string]bool{
	"p": true, "div": true, "center": true, "section": true, "article": true, "header": true,
	"footer": true, "main": true, "aside": true, "nav": true, "figure": true, "figcaption": true,
	"details": true, "summary": true,
}

// list is an open ul or ol: whether it is numbered and the number its next item gets.
type list struct {
	ordered bool
	next    int
}

// fragment converts an HTML fragment that starts a block into blocks of the converter's
// Document. Its text collects into cur until a block boundary flushes it.
type fragment struct {
	c     *converter
	quote int
	inl   inline
	cur   []markdown.Span
	kind  markdown.Kind
	level int
	// number is the marker of the item being collected; 0 for a bullet.
	number int
	marker []markdown.Span
	lists  []list
	// inline is set for the content of a table cell: block boundaries separate its text with
	// line breaks, and the text is returned rather than written as blocks.
	inline bool
	done   []markdown.Span
}

// fragment writes the blocks of toks, the tokens of an HTML fragment that starts a block.
func (c *converter) fragment(toks []token) {
	f := &fragment{c: c, kind: markdown.Paragraph}
	f.run(toks)
	f.flush()
}

// run converts the tokens in order.
func (f *fragment) run(toks []token) {
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		switch t.kind {
		case tokenText:
			f.text(t.value)
		case tokenComment:
		case tokenVoid:
			f.void(t)
		case tokenOpen, tokenClose:
			if !f.inline && t.kind == tokenOpen && t.name == "pre" {
				i = f.pre(toks, i)
				continue
			}
			if !f.inline && t.kind == tokenOpen && t.name == "table" {
				i = f.table(toks, i)
				continue
			}
			f.element(t)
		}
	}
}

func (f *fragment) void(t token) {
	switch t.name {
	case "br":
		f.add(markdown.Span{Text: markdown.Newline, Style: f.inl.style(), Link: f.inl.link()})
	case "img":
		f.add(imageSpan(t, f.inl.style(), f.inl.link()))
	case "hr":
		if !f.inline {
			f.flush()
			f.c.out.AppendRule(f.quote)
		}
	case "input":
		if f.c.html && t.attrs["type"] == "checkbox" {
			mark := "☐"
			if _, checked := t.attrs["checked"]; checked {
				mark = "☑"
			}
			f.kind = markdown.Labeled
			f.marker = []markdown.Span{{Text: mark}}
		} else {
			f.add(markdown.Span{Text: t.raw, Style: f.inl.style(), Link: f.inl.link()})
		}
	default:
		f.add(markdown.Span{Text: t.raw, Style: f.inl.style(), Link: f.inl.link()})
	}
}

// element handles the start or end of a tag that is not void.
func (f *fragment) element(t token) {
	open := t.kind == tokenOpen
	if f.inl.handle(t) {
		return
	}
	switch t.name {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		f.flush()
		if !open && f.c.html && (t.name == "h1" || t.name == "h2") {
			f.c.out.AppendRule(f.quote)
		}
		if open {
			f.kind, f.level = markdown.Heading, int(t.name[1]-'0')
		} else {
			f.kind, f.level = markdown.Paragraph, 0
		}
	case "ul", "ol":
		f.flush()
		if open {
			start := 1
			if t.name == "ol" {
				if n, err := strconv.Atoi(strings.TrimSpace(t.attrs["start"])); err == nil {
					start = n
				}
			}
			f.lists = append(f.lists, list{ordered: t.name == "ol", next: start})
		} else if len(f.lists) > 0 {
			f.lists = f.lists[:len(f.lists)-1]
		}
	case "li":
		f.flush()
		if open {
			f.kind, f.level, f.number = markdown.Item, 0, 0
			if n := len(f.lists); n > 0 {
				f.level = n - 1
				if l := &f.lists[n-1]; l.ordered {
					f.number = l.next
				}
				f.lists[len(f.lists)-1].next++
			}
		} else {
			f.kind, f.level, f.number = markdown.Paragraph, 0, 0
		}
	case "blockquote":
		f.flush()
		if open {
			f.quote++
		} else if f.quote > 0 {
			f.quote--
		}
	default:
		if transparentBlocks[t.name] {
			f.flush()
			return
		}
		// An element the converter does not know keeps its source text.
		f.add(markdown.Span{Text: t.raw, Style: f.inl.style(), Link: f.inl.link()})
	}
}

// text adds the text of a text token, with the Markdown syntax inside it parsed.
func (f *fragment) text(value string) {
	v := collapse(value)
	if v == "" {
		return
	}
	if !f.c.html && strings.ContainsAny(v, "*_`[") {
		for _, s := range f.c.markdown(v) {
			f.add(f.inl.span(s.Text, s))
			f.cur[len(f.cur)-1].Image = s.Image
		}
		return
	}
	f.add(f.inl.span(v, markdown.Span{}))
}

func (f *fragment) add(s markdown.Span) {
	f.cur = append(f.cur, s)
}

// flush ends the block being collected and writes it.
func (f *fragment) flush() {
	spans := trimSpaces(f.cur)
	f.cur = nil
	if f.inline {
		if len(spans) > 0 {
			if len(f.done) > 0 {
				f.done = append(f.done, markdown.Span{Text: markdown.Newline})
			}
			f.done = append(f.done, spans...)
		}
		return
	}
	if len(spans) == 0 {
		return
	}
	switch f.kind {
	case markdown.Heading:
		f.c.out.AppendHeading(f.quote, f.level, spans)
	case markdown.Item:
		f.c.out.AppendItem(f.quote, f.level, f.number, spans)
	case markdown.Labeled:
		f.c.out.AppendLabeled(f.quote, f.marker, spans)
		f.marker = nil
	default:
		f.c.out.AppendParagraph(f.quote, 0, spans)
	}
}

// pre writes the preformatted element that opens at toks[i] as a code block and returns the
// index of its end. Its tags are dropped and its text kept as written.
func (f *fragment) pre(toks []token, i int) int {
	f.flush()
	var raw strings.Builder
	language := ""
	j := i + 1
	for ; j < len(toks); j++ {
		if toks[j].kind == tokenClose && toks[j].name == "pre" {
			break
		}
		if toks[j].kind == tokenText {
			raw.WriteString(toks[j].raw)
		}
		if toks[j].kind == tokenOpen && toks[j].name == "code" {
			for _, class := range strings.Fields(toks[j].attrs["class"]) {
				if strings.HasPrefix(class, "language-") {
					language = strings.TrimPrefix(class, "language-")
				}
			}
		}
	}
	text := strings.TrimRight(strings.TrimPrefix(html.UnescapeString(raw.String()), "\n"), "\n")
	f.c.out.AppendCode(f.quote, language, text)
	return j
}

// table writes the table that opens at toks[i] and returns the index of its end.
func (f *fragment) table(toks []token, i int) int {
	f.flush()
	end := i + 1
	depth := 1
	for ; end < len(toks); end++ {
		if toks[end].name == "table" && toks[end].kind == tokenOpen {
			depth++
		} else if toks[end].name == "table" && toks[end].kind == tokenClose {
			depth--
			if depth == 0 {
				break
			}
		}
	}
	body := toks[i+1 : min(end, len(toks))]
	var rows [][]markdown.TableCell
	var row []markdown.TableCell
	endRow := func() {
		if len(row) > 0 {
			rows = append(rows, row)
		}
		row = nil
	}
	for j := 0; j < len(body); j++ {
		t := body[j]
		switch {
		case t.kind == tokenOpen && t.name == "tr", t.kind == tokenClose && t.name == "tr":
			endRow()
		case t.kind == tokenOpen && (t.name == "td" || t.name == "th"):
			k := j + 1
			for k < len(body) && !isCellBoundary(body[k]) {
				k++
			}
			sub := &fragment{c: f.c, inline: true, kind: markdown.Paragraph}
			sub.run(body[j+1 : k])
			sub.flush()
			row = append(row, markdown.TableCell{Align: alignOf(t.attrs["align"]), Spans: trimSpaces(sub.done)})
			j = k - 1
		}
	}
	endRow()
	columns := 0
	for _, r := range rows {
		if len(r) > columns {
			columns = len(r)
		}
	}
	f.c.out.AppendTable(f.quote, columns, rows)
	return min(end, len(toks))
}

func isCellBoundary(t token) bool {
	return (t.kind == tokenOpen || t.kind == tokenClose) && (t.name == "td" || t.name == "th" || t.name == "tr")
}

func alignOf(value string) markdown.Align {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "center":
		return markdown.AlignCenter
	case "right":
		return markdown.AlignRight
	}
	return markdown.AlignLeft
}

// collapse turns each run of white space into one space, keeping a single space at either end.
func collapse(s string) string {
	var b strings.Builder
	space := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isSpace(c) {
			if !space {
				b.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		b.WriteByte(c)
	}
	return b.String()
}

// trimSpaces drops the white space at the start and end of a block's spans.
func trimSpaces(spans []markdown.Span) []markdown.Span {
	for len(spans) > 0 && blank(spans[0]) {
		spans = spans[1:]
	}
	for len(spans) > 0 && blank(spans[len(spans)-1]) {
		spans = spans[:len(spans)-1]
	}
	if len(spans) == 0 {
		return nil
	}
	first, last := &spans[0], &spans[len(spans)-1]
	if first.Image == "" {
		first.Text = strings.TrimLeft(first.Text, " ")
	}
	if last.Image == "" {
		last.Text = strings.TrimRight(last.Text, " ")
	}
	return spans
}

func blank(s markdown.Span) bool {
	return s.Image == "" && strings.TrimSpace(s.Text) == ""
}
