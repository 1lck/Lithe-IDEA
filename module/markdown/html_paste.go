// Turns what a browser or a word processor puts on the clipboard into Markdown.

package main

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/markdown"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	maxHTMLPaste = 2 << 20
	maxHTMLDepth = 200
	// copyMarker starts the HTML this editor copies, whose plain text is the
	// Markdown itself.
	copyMarker = "<!--lithe-markdown-->"
)

// htmlReader walks a parsed page. Inline methods return Markdown text, in which
// "\n" is a line break; block methods return blocks of lines.
type htmlReader struct {
	depth int
	rich  bool // it has something plain text would lose
	code  bool // it is a copy of preformatted text, such as from a code editor
}

// htmlToMarkdown converts an HTML fragment. ok is false when the clipboard's
// plain text says as much.
func htmlToMarkdown(source string) (text string, ok bool) {
	if len(source) > maxHTMLPaste || strings.Contains(source[:min(len(source), 1024)], copyMarker) {
		return "", false
	}
	root, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return "", false
	}
	var r htmlReader
	text = strings.Join(r.blocks(root), "\n\n")
	return text, r.rich && !r.code && text != ""
}

// pasteHTML pastes formatted content as Markdown. Code, tables and the other
// views take the clipboard's plain text.
func (w *previewWindow) pasteHTML() bool {
	p, ok := w.editPoint()
	if !ok || p.block != nil && p.block.kind == markdown.Table {
		return false
	}
	source, err := app.ClipboardHTML()
	if err != nil || source == "" {
		return false // the plain text is still there
	}
	text, ok := htmlToMarkdown(source)
	return ok && w.insertMarkdown(&p, text)
}

// insertMarkdown puts Markdown in place of the selection. Blocks get paragraphs
// of their own and stay inside the caret's list item or quote.
func (w *previewWindow) insertMarkdown(p *editPoint, text string) bool {
	var doc markdown.Document
	doc.Parse(text)
	block := len(doc.Blocks) > 1 || len(doc.Blocks) == 1 && doc.Blocks[0].Kind != markdown.Paragraph
	prefix := ""
	before, after := p.text[:p.start-p.from], ""
	if p.end <= p.contentEnd(p.line) {
		after = p.text[p.end-p.from:]
	}
	if it, ok := parseItemLine(p.text); ok {
		prefix = it.quote + it.contentIndent()
		before = p.text[min(it.body, len(before)):len(before)]
	} else if quote := quotePrefixOf(p.text); quote != "" {
		body := len(p.text) - len(strings.TrimLeft(p.text, " \t>"))
		prefix = quote
		before = p.text[min(body, len(before)):len(before)]
	} else if p.block != nil && p.block.inList() {
		prefix = p.text[:len(p.text)-len(strings.TrimLeft(p.text, " \t"))]
		before = strings.TrimLeft(before, " \t")
	}
	gap := p.nl + strings.TrimRight(prefix, " \t") + p.nl + prefix
	lines := strings.Split(text, "\n")
	text = lines[0]
	for _, line := range lines[1:] {
		if line == "" {
			text += p.nl + strings.TrimRight(prefix, " \t")
		} else {
			text += p.nl + prefix + line
		}
	}
	lead, tail := "", ""
	if block {
		if strings.TrimSpace(before) != "" && doc.Blocks[0].Kind != markdown.Paragraph {
			lead = gap
		}
		if strings.TrimSpace(after) != "" {
			tail = gap
		}
	}
	caret := p.start + len(lead) + len(text)
	return w.replaceSource(p.start, p.end, lead+text+tail, caret, caret)
}

func htmlAttr(n *html.Node, name string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val, true
		}
	}
	return "", false
}

var (
	cssPre    = regexp.MustCompile(`white-space:\s*pre\b`)
	cssNormal = regexp.MustCompile(`font-weight:\s*(?:normal|[1-4]00)`)
	cssBold   = regexp.MustCompile(`font-weight:\s*(?:bold|[6-9]00)`)
	cssItalic = regexp.MustCompile(`font-style:\s*italic`)
	cssStrike = regexp.MustCompile(`text-decoration[a-z-]*:[^;]*line-through`)
)

func hiddenHTML(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Head, atom.Template, atom.Noscript, atom.Title, atom.Svg, atom.Button, atom.Select, atom.Textarea, atom.Iframe:
		return true
	}
	_, hidden := htmlAttr(n, "hidden")
	return hidden
}

func isHTMLBlock(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Html, atom.Body, atom.P, atom.Div, atom.Section, atom.Article, atom.Main, atom.Header, atom.Footer, atom.Nav, atom.Aside,
		atom.Figure, atom.Figcaption, atom.Address, atom.Dl, atom.Dt, atom.Dd, atom.Details, atom.Summary, atom.Form, atom.Fieldset,
		atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Hr, atom.Blockquote, atom.Ul, atom.Ol, atom.Menu, atom.Li, atom.Pre,
		atom.Table, atom.Center:
		return true
	}
	return false
}

// holdsBlock reports whether an inline element, such as the <b> around a whole
// Google Docs copy, has blocks inside.
func holdsBlock(n *html.Node, depth int) bool {
	for child := n.FirstChild; child != nil && depth < maxHTMLDepth; child = child.NextSibling {
		if child.Type == html.ElementNode && (isHTMLBlock(child) || holdsBlock(child, depth+1)) {
			return true
		}
	}
	return false
}

// blocks converts the children of n. Runs of inline content between blocks
// become paragraphs.
func (r *htmlReader) blocks(n *html.Node) []string {
	if r.depth >= maxHTMLDepth {
		return nil
	}
	r.depth++
	defer func() { r.depth-- }()
	var out []string
	var line strings.Builder
	flush := func() {
		if text := tidyInline(line.String()); text != "" {
			out = append(out, escapeBlockStart(text))
		}
		line.Reset()
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.DocumentNode || child.Type == html.ElementNode && !hiddenHTML(child) && (isHTMLBlock(child) || holdsBlock(child, r.depth)) {
			flush()
			out = append(out, r.block(child)...)
			continue
		}
		line.WriteString(r.inline(child))
	}
	flush()
	return out
}

func (r *htmlReader) block(n *html.Node) []string {
	if css, _ := htmlAttr(n, "style"); cssPre.MatchString(css) {
		r.code = true
	}
	switch n.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		r.rich = true
		text := strings.ReplaceAll(strings.Join(r.blocks(n), " "), "\n", " ")
		if text == "" {
			return nil
		}
		return []string{strings.Repeat("#", int(n.Data[1]-'0')) + " " + text}
	case atom.Hr:
		r.rich = true
		return []string{"---"}
	case atom.Blockquote:
		r.rich = true
		inner := r.blocks(n)
		if len(inner) == 0 {
			return nil
		}
		return []string{prefixLines(strings.Join(inner, "\n\n"), "> ", "> ")}
	case atom.Ul, atom.Ol, atom.Menu:
		return r.list(n)
	case atom.Pre:
		return r.fence(n)
	case atom.Table:
		return r.table(n)
	}
	return r.blocks(n)
}

func prefixLines(text, first, rest string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		prefix := rest
		if i == 0 {
			prefix = first
		}
		lines[i] = strings.TrimRight(prefix+line, " ")
		if i == 0 && line == "" {
			lines[i] = prefix
		}
	}
	return strings.Join(lines, "\n")
}

func (r *htmlReader) list(n *html.Node) []string {
	r.rich = true
	number := 0
	if n.DataAtom == atom.Ol {
		number = 1
		if start, ok := htmlAttr(n, "start"); ok {
			if at, err := strconv.Atoi(start); err == nil && at >= 0 && at < 1e8 {
				number = at
			}
		}
	}
	var items []string
	loose := false
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || hiddenHTML(child) {
			continue
		}
		if child.DataAtom == atom.Ul || child.DataAtom == atom.Ol {
			// Word and old pages nest a list directly in another one.
			for _, inner := range r.list(child) {
				items = append(items, prefixLines(inner, "  ", "  "))
			}
			continue
		}
		marker := "- "
		if n.DataAtom == atom.Ol {
			marker = strconv.Itoa(number) + ". "
			number++
		}
		box := ""
		if checked, ok := taskBox(child, 0); ok {
			box = "[ ] "
			if checked {
				box = "[x] "
			}
		}
		inner := r.blocks(child)
		body := ""
		for i, b := range inner {
			if i > 0 {
				// Only a nested list may follow the item's text directly.
				if isListBlock(b) {
					body += "\n"
				} else {
					body, loose = body+"\n\n", true
				}
			}
			body += b
		}
		items = append(items, prefixLines(box+body, marker, strings.Repeat(" ", len(marker))))
	}
	if len(items) == 0 {
		return nil
	}
	if loose {
		return []string{strings.Join(items, "\n\n")}
	}
	return []string{strings.Join(items, "\n")}
}

func isListBlock(text string) bool {
	_, ok := parseItemLine(strings.SplitN(text, "\n", 2)[0])
	return ok
}

// taskBox finds the checkbox that starts a list item.
func taskBox(n *html.Node, depth int) (checked, ok bool) {
	for child := n.FirstChild; child != nil && depth < 4; child = child.NextSibling {
		switch {
		case child.Type == html.TextNode && strings.TrimSpace(child.Data) == "":
			continue
		case child.Type == html.ElementNode && child.DataAtom == atom.Input:
			if kind, _ := htmlAttr(child, "type"); kind != "checkbox" {
				return false, false
			}
			_, checked = htmlAttr(child, "checked")
			return checked, true
		case child.Type == html.ElementNode:
			return taskBox(child, depth+1)
		}
		return false, false
	}
	return false, false
}

var codeLanguageRe = regexp.MustCompile(`(?:^|\s)(?:language-|lang-|highlight-source-|brush:\s*)([A-Za-z0-9+#_.-]+)`)

func codeLanguage(n *html.Node) string {
	if class, _ := htmlAttr(n, "class"); class != "" {
		if m := codeLanguageRe.FindStringSubmatch(class); m != nil {
			return m[1]
		}
	}
	return ""
}

func (r *htmlReader) fence(n *html.Node) []string {
	r.rich = true
	var b strings.Builder
	plainHTML(n, &b, 0)
	text := strings.ReplaceAll(strings.ReplaceAll(b.String(), "\r\n", "\n"), "\u00a0", " ")
	text = strings.TrimRight(strings.TrimPrefix(text, "\n"), "\n")
	if strings.TrimSpace(text) == "" {
		return nil
	}
	language := codeLanguage(n)
	for child := n.FirstChild; child != nil && language == ""; child = child.NextSibling {
		language = codeLanguage(child)
	}
	if language == "" && n.Parent != nil {
		language = codeLanguage(n.Parent)
	}
	fence := strings.Repeat("`", max(3, longestRun(text, '`')+1))
	return []string{fence + language + "\n" + text + "\n" + fence}
}

func longestRun(s string, c byte) int {
	run, longest := 0, 0
	for i := range len(s) {
		if s[i] == c {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return longest
}

// plainHTML is an element's text as it is.
func plainHTML(n *html.Node, out *strings.Builder, depth int) {
	if n.Type == html.TextNode {
		out.WriteString(n.Data)
		return
	}
	if n.DataAtom == atom.Br {
		out.WriteByte('\n')
		return
	}
	for child := n.FirstChild; child != nil && depth < maxHTMLDepth; child = child.NextSibling {
		plainHTML(child, out, depth+1)
	}
}

func (r *htmlReader) table(n *html.Node) []string {
	var rows [][]string
	var aligns []string
	var cells []*html.Node
	columns := 0
	var walk func(*html.Node, int)
	walk = func(n *html.Node, depth int) {
		for child := n.FirstChild; child != nil && depth < maxHTMLDepth; child = child.NextSibling {
			if child.Type != html.ElementNode {
				continue
			}
			if child.DataAtom != atom.Tr {
				if child.DataAtom != atom.Table {
					walk(child, depth+1)
				}
				continue
			}
			var row []string
			for cell := child.FirstChild; cell != nil; cell = cell.NextSibling {
				if cell.DataAtom != atom.Td && cell.DataAtom != atom.Th {
					continue
				}
				cells = append(cells, cell)
				text := strings.Join(r.blocks(cell), "\n")
				text = strings.ReplaceAll(strings.ReplaceAll(text, "|", `\|`), "\n", "<br>")
				row = append(row, text)
				if len(rows) == 0 {
					aligns = append(aligns, cellAlign(cell))
				}
				span, _ := htmlAttr(cell, "colspan")
				for extra, _ := strconv.Atoi(span); extra > 1 && len(row) < 64; extra-- {
					row = append(row, "")
				}
			}
			if len(row) > 0 {
				rows = append(rows, row)
				columns = max(columns, len(row))
			}
		}
	}
	walk(n, 0)
	if len(cells) == 1 {
		return r.blocks(cells[0]) // a page's layout, not data
	}
	if columns == 0 {
		return nil
	}
	r.rich = true
	lines := make([]string, 0, len(rows)+1)
	for i, row := range rows {
		for len(row) < columns {
			row = append(row, "")
		}
		lines = append(lines, formatTableRow(row))
		if i == 0 {
			for len(aligns) < columns {
				aligns = append(aligns, "---")
			}
			lines = append(lines, formatTableRow(aligns[:columns]))
		}
	}
	return []string{strings.Join(lines, "\n")}
}

func cellAlign(n *html.Node) string {
	align, _ := htmlAttr(n, "align")
	css, _ := htmlAttr(n, "style")
	switch {
	case align == "center" || strings.Contains(strings.ReplaceAll(css, " ", ""), "text-align:center"):
		return ":---:"
	case align == "right" || strings.Contains(strings.ReplaceAll(css, " ", ""), "text-align:right"):
		return "---:"
	}
	return "---"
}

func (r *htmlReader) inlines(n *html.Node) string {
	if r.depth >= maxHTMLDepth {
		return ""
	}
	r.depth++
	defer func() { r.depth-- }()
	var b strings.Builder
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		b.WriteString(r.inline(child))
	}
	return b.String()
}

func (r *htmlReader) inline(n *html.Node) string {
	if n.Type == html.TextNode {
		return escapeInline(collapseBlanks(n.Data))
	}
	if n.Type != html.ElementNode || hiddenHTML(n) {
		return ""
	}
	css, _ := htmlAttr(n, "style")
	if cssPre.MatchString(css) {
		r.code = true
	}
	switch n.DataAtom {
	case atom.Br:
		return "\n"
	case atom.Strong, atom.B:
		if cssNormal.MatchString(css) {
			return r.inlines(n)
		}
		return r.emphasis("**", "**", r.inlines(n))
	case atom.Em, atom.I, atom.Cite, atom.Dfn, atom.Var:
		return r.emphasis("*", "*", r.inlines(n))
	case atom.Del, atom.S, atom.Strike:
		return r.emphasis("~~", "~~", r.inlines(n))
	case atom.U, atom.Kbd, atom.Mark, atom.Sub, atom.Sup:
		return r.emphasis("<"+n.Data+">", "</"+n.Data+">", r.inlines(n))
	case atom.Code, atom.Tt, atom.Samp:
		var b strings.Builder
		plainHTML(n, &b, 0)
		text := strings.TrimSpace(collapseBlanks(b.String()))
		if text == "" {
			return ""
		}
		r.rich = true
		marker := strings.Repeat("`", longestRun(text, '`')+1)
		if text[0] == '`' || text[len(text)-1] == '`' {
			text = " " + text + " "
		}
		return marker + text + marker
	case atom.A:
		return r.link(n)
	case atom.Img:
		src, _ := htmlAttr(n, "src")
		alt, _ := htmlAttr(n, "alt")
		alt = escapeInline(collapseBlanks(alt))
		if dest, ok := webAddress(src); ok {
			r.rich = true
			return "![" + alt + "](" + dest + ")"
		}
		return alt
	case atom.Input:
		return ""
	}
	text := r.inlines(n)
	// Word processors write emphasis as CSS.
	if cssStrike.MatchString(css) {
		text = r.emphasis("~~", "~~", text)
	}
	if cssItalic.MatchString(css) {
		text = r.emphasis("*", "*", text)
	}
	if cssBold.MatchString(css) {
		text = r.emphasis("**", "**", text)
	}
	return text
}

// emphasis puts markers around text, inside its outer blanks: "** a**" is not
// bold. Nested or adjacent runs of one style are left alone.
func (r *htmlReader) emphasis(open, close, text string) string {
	body := strings.TrimSpace(text)
	if body == "" || strings.HasPrefix(body, open) && strings.HasSuffix(body, close) && len(body) > 2*len(open) {
		return text
	}
	r.rich = true
	lead := text[:strings.Index(text, body)]
	return lead + open + body + close + text[len(lead)+len(body):]
}

func (r *htmlReader) link(n *html.Node) string {
	text := r.inlines(n)
	href, _ := htmlAttr(n, "href")
	dest, ok := webAddress(href)
	body := strings.TrimSpace(text)
	if !ok || body == "" {
		return text
	}
	r.rich = true
	lead := text[:strings.Index(text, body)]
	tail := text[len(lead)+len(body):]
	if body == escapeInline(href) && !strings.HasPrefix(href, "mailto:") {
		return lead + "<" + href + ">" + tail
	}
	return lead + "[" + strings.ReplaceAll(body, "\n", " ") + "](" + dest + ")" + tail
}

// webAddress is a link's destination in Markdown. Addresses that only mean
// something on the page or the computer they were copied from are left out.
func webAddress(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 {
		return "", false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host == "" {
			return "", false
		}
	case "mailto", "tel":
	default:
		return "", false
	}
	return strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29", "<", "%3C", ">", "%3E", "\n", "", "\r", "").Replace(raw), true
}

func collapseBlanks(s string) string {
	var b strings.Builder
	blank := false
	for _, ch := range s {
		switch ch {
		case ' ', '\t', '\n', '\r', '\f', '\u00a0':
			if !blank {
				b.WriteByte(' ')
			}
			blank = true
		case '\u200b', '\ufeff':
		default:
			b.WriteRune(ch)
			blank = false
		}
	}
	return b.String()
}

// tidyInline drops the blanks at the ends of lines, and empty lines, from the
// text of one paragraph.
func tidyInline(s string) string {
	var lines []string
	for line := range strings.SplitSeq(s, "\n") {
		for strings.Contains(line, "  ") {
			line = strings.ReplaceAll(line, "  ", " ")
		}
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// escapeInline keeps characters that were text from becoming markers.
func escapeInline(s string) string {
	if !strings.ContainsAny(s, "\\`*_[]<~=$") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		next := byte(0)
		if i+1 < len(s) {
			next = s[i+1]
		}
		escape := false
		switch s[i] {
		case '\\', '`', '*', '[', ']':
			escape = true
		case '_':
			// Inside a word it is never a marker.
			before, _ := utf8.DecodeLastRuneInString(s[:i])
			after, _ := utf8.DecodeRuneInString(s[i+1:])
			escape = i == 0 || next == 0 || !isWordRune(before) || !isWordRune(after)
		case '<':
			escape = next == '/' || next == '!' || next == '?' || next|0x20 >= 'a' && next|0x20 <= 'z'
		case '~', '=':
			escape = next == s[i]
		case '$':
			escape = inlineMathEnd(s[i:]) > 0
		}
		if escape {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

var blockStartRe = regexp.MustCompile(`(?m)^(#{1,6}[ \t]|#{1,6}$|>|[-+][ \t]|[-+]$|-{3,}[ \t]*$|={3,}[ \t]*$)`)
var numberStartRe = regexp.MustCompile(`(?m)^([0-9]{1,9})([.)][ \t]|[.)]$)`)

// escapeBlockStart keeps a paragraph from reading as another kind of block.
func escapeBlockStart(text string) string {
	text = blockStartRe.ReplaceAllString(text, `\$1`)
	return numberStartRe.ReplaceAllString(text, `$1\$2`)
}
