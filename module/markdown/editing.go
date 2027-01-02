// Typora's editing rules for Preview: what Enter, Backspace, Delete and Tab do
// to blocks. Each rule is one undoable edit that leaves valid Markdown.

package main

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/vivaui/viva/markdown"
)

const maxListLines = 600

// itemRe splits a list line into quote markers, indentation, bullet or number,
// delimiter, the blank after it and the task box.
var itemRe = regexp.MustCompile(`^((?:[ \t]*>)*)([ \t]*)(?:([-+*])|([0-9]{1,9})([.)]))([ \t]+|$)(\[[ xX]\](?:[ \t]+|$))?`)

type itemLine struct {
	quote, indent, bullet, number, delim, blank, task string
	body                                              int
}

func parseItemLine(line string) (itemLine, bool) {
	m := itemRe.FindStringSubmatch(line)
	if m == nil {
		return itemLine{}, false
	}
	it := itemLine{m[1], m[2], m[3], m[4], m[5], m[6], m[7], len(m[0])}
	if it.quote != "" && it.indent != "" {
		// The first blank after `>` belongs to the quote.
		it.quote, it.indent = it.quote+it.indent[:1], it.indent[1:]
	}
	return it, true
}

func (it itemLine) marker() string {
	if it.bullet != "" {
		return it.bullet
	}
	return it.number + it.delim
}

// contentIndent is the indentation that puts a line inside the item.
func (it itemLine) contentIndent() string {
	return it.indent + strings.Repeat(" ", len(it.marker())+1)
}

// next is the prefix of the item after this one.
func (it itemLine) next() string {
	marker := it.bullet
	if marker == "" {
		n, _ := strconv.Atoi(it.number)
		marker = strconv.Itoa(n+1) + it.delim
	}
	s := it.quote + it.indent + marker + " "
	if it.task != "" {
		s += "[ ] "
	}
	return s
}

func columnsOf(indent string) int {
	n := 0
	for i := range len(indent) {
		if indent[i] == '\t' {
			n += 4
		} else {
			n++
		}
	}
	return n
}

// editable is the state every rule starts from: one caret in prose.
type editPoint struct {
	src        rope.Rope
	start, end int
	line, from int
	text       string // the caret's line
	nl         string
	block      *liveBlock
	blockIndex int
}

func (w *previewWindow) editPoint() (editPoint, bool) {
	v := w.sourceView
	if w.mode != modePreview || w.live == nil || v == nil || v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return editPoint{}, false
	}
	start, end := v.Selection()
	p := editPoint{src: v.TextSnapshot(), start: start, end: end, nl: w.newline()}
	p.line = p.src.LineOf(start)
	if !w.proseLine(p.line) || p.src.LineEnd(p.line)-p.src.LineStart(p.line) > maxLiveBlockBytes {
		return editPoint{}, false
	}
	p.from = p.src.LineStart(p.line)
	p.text = strings.TrimSuffix(p.src.Line(p.line), "\r")
	p.blockIndex = w.live.lowerBound(p.line)
	if p.blockIndex < len(w.live.blocks) && w.live.blocks[p.blockIndex].first <= p.line {
		p.block = &w.live.blocks[p.blockIndex]
	}
	return p, true
}

func (p *editPoint) lineText(line int) string {
	if line < 0 || line >= p.src.LineCount() {
		return ""
	}
	return strings.TrimSuffix(p.src.Line(line), "\r")
}

func (p *editPoint) blankLine(line int) bool {
	return line < 0 || line >= p.src.LineCount() || strings.TrimSpace(p.lineText(line)) == ""
}

func (p *editPoint) contentEnd(line int) int { return trimCR(p.src, p.src.LineEnd(line)) }

// quotePrefixOf is the run of `>` markers a line starts with, written plainly.
func quotePrefixOf(line string) string {
	depth := 0
	for _, r := range line {
		if r == '>' {
			depth++
		} else if r != ' ' && r != '\t' {
			break
		}
	}
	return strings.Repeat("> ", depth)
}

// bodyStart is where the text of a line begins, after the block's markers.
func (w *previewWindow) bodyStart(p *editPoint, b *liveBlock, line int) int {
	from := p.src.LineStart(line)
	text := p.lineText(line)
	if line == b.first {
		if b.kind == markdown.Item {
			if it, ok := parseItemLine(text); ok {
				return from + it.body
			}
		}
		if b.kind == markdown.Heading {
			rest := strings.TrimLeft(text, " \t>")
			hashes := strings.TrimLeft(rest, "#")
			return from + len(text) - len(strings.TrimLeft(hashes, " \t"))
		}
	}
	if b.quote > 0 {
		rest := strings.TrimLeft(text, " \t>")
		return from + len(text) - len(rest)
	}
	if b.inList() {
		return from + len(text) - len(strings.TrimLeft(text, " \t"))
	}
	return from
}

// breakParagraph ends the paragraph at the caret and starts another one with
// the same prefix. Blank lines are added on both sides as needed.
func (w *previewWindow) breakParagraph(p *editPoint, prefix string) bool {
	end := p.end
	last := p.src.LineOf(end)
	stop := p.contentEnd(last)
	for end < stop && (p.src.ByteAt(end) == ' ' || p.src.ByteAt(end) == '\t') {
		end++
	}
	tail := ""
	if end == stop && last+1 < p.src.LineCount() && !p.blankLine(last+1) {
		if p.block != nil && p.block.last > last {
			// The rest of a paragraph with soft line breaks moves down.
			end = w.bodyStart(p, p.block, last+1)
		} else {
			tail = p.nl
			if prefix != "" {
				if q := strings.TrimRight(prefix, " "); strings.HasPrefix(strings.TrimSpace(prefix), ">") && quotePrefixOf(p.lineText(last+1)) != "" {
					tail = p.nl + q
				}
			}
		}
	}
	insert := p.nl + strings.TrimRight(prefix, " \t") + p.nl + prefix
	caret := p.start + len(insert)
	return w.replaceSource(p.start, end, insert+tail, caret, caret)
}

// enterKey starts a new block the way the current one continues.
func (w *previewWindow) enterKey() bool {
	p, ok := w.editPoint()
	if !ok {
		return false
	}
	if p.start == p.end && (w.completeTable(&p) || w.completeFrontMatter(&p)) {
		return true
	}
	if it, ok := parseItemLine(p.text); ok && (p.block == nil || p.block.kind == markdown.Item && p.block.first == p.line) && p.start >= p.from+it.body {
		if strings.TrimSpace(p.text[it.body:]) == "" && p.start == p.end {
			return w.leaveItem(&p, it)
		}
		return w.splitItem(&p, it)
	}
	if depth, only := quoteOnly(p.text); only && depth > 0 {
		return w.leaveQuote(&p, depth)
	}
	if p.block == nil {
		if p.text != "" && strings.TrimSpace(p.text) == "" && p.start == p.end && w.itemAfterBlank(&p) {
			return true
		}
		insert := p.nl + p.nl
		if !p.blankLine(p.line + 1) {
			insert += p.nl
		}
		caret := p.from + 2*len(p.nl)
		return w.replaceSource(p.from, p.end, insert, caret, caret)
	}
	b := p.block
	if b.definition && p.start == p.end && p.start == p.contentEnd(p.line) && strings.HasSuffix(strings.TrimRight(p.text, " \t"), "]:") {
		// An empty footnote goes back to being a paragraph.
		return w.replaceSource(p.from, p.start, "", p.from, p.from)
	}
	prefix := ""
	if b.quote > 0 {
		prefix = strings.Repeat("> ", b.quote)
	}
	if b.inList() {
		prefix += w.itemIndent(&p)
	}
	if b.kind == markdown.Heading && p.start == p.end && p.start == w.bodyStart(&p, b, p.line) && p.start < p.contentEnd(p.line) {
		// At the start of a heading, the new paragraph goes above it.
		insert := prefix + p.nl + strings.TrimRight(prefix, " ") + p.nl
		caret := p.start + len(insert)
		return w.replaceSource(p.from, p.from, insert, caret, caret)
	}
	return w.breakParagraph(&p, prefix)
}

// completeFrontMatter starts the document's properties when its first line is
// three dashes.
func (w *previewWindow) completeFrontMatter(p *editPoint) bool {
	if p.line != 0 || w.fmLines > 0 || p.text != "---" || p.start != p.contentEnd(0) {
		return false
	}
	text, caret := w.slashTemplate(&slashItem{id: "frontmatter"}, nil, p.nl)
	if p.src.LineCount() > 1 {
		text = strings.TrimRight(text, "\r\n")
	}
	return w.replaceSource(p.from, p.start, text, caret, caret)
}

// itemIndent is the indentation of text that continues the caret's item.
func (w *previewWindow) itemIndent(p *editPoint) string {
	for i := p.blockIndex; i >= 0 && i > p.blockIndex-64; i-- {
		b := &w.live.blocks[i]
		if b.kind != markdown.Item || i < p.blockIndex && b.level >= p.block.indent {
			continue
		}
		if it, ok := parseItemLine(p.lineText(b.first)); ok {
			return it.contentIndent()
		}
		break
	}
	return strings.Repeat("  ", p.block.indent)
}

// looseList reports whether the items around the caret have blank lines
// between them.
func (w *previewWindow) looseList(p *editPoint) bool {
	blocks := w.live.blocks
	for _, i := range [2]int{p.blockIndex - 1, p.blockIndex} {
		if i < 0 || i+1 >= len(blocks) {
			continue
		}
		a, b := &blocks[i], &blocks[i+1]
		if a.kind == markdown.Item && b.kind == markdown.Item && a.level == b.level && !startsList(a, b) {
			return b.first-a.last == 2
		}
	}
	return false
}

func (w *previewWindow) splitItem(p *editPoint, it itemLine) bool {
	insert := p.nl + it.next()
	if w.looseList(p) {
		insert = p.nl + strings.TrimRight(it.quote, " ") + insert
	}
	return w.replaceLines(p.src, p.start, p.end, insert, p.start+len(insert))
}

// leaveItem turns an empty item into one of the outer list, or into a
// paragraph after the list.
func (w *previewWindow) leaveItem(p *editPoint, it itemLine) bool {
	if it.indent != "" && p.block != nil && p.block.level > 0 {
		return w.indentListItem(true)
	}
	quote := strings.TrimRight(it.quote, " ")
	before, after := "", ""
	if p.line > w.fmLines && !p.blankLine(p.line-1) {
		if depth, only := quoteOnly(p.lineText(p.line - 1)); !only || depth == 0 {
			before = quote + p.nl
		}
	}
	if !p.blankLine(p.line + 1) {
		after = p.nl + quote
	}
	text := before + it.quote
	caret := p.from + len(text)
	return w.replaceLines(p.src, p.from, p.contentEnd(p.line), text+after, caret)
}

// leaveQuote ends the quote, or its innermost level, at an empty line.
func (w *previewWindow) leaveQuote(p *editPoint, depth int) bool {
	prefix := strings.Repeat("> ", depth-1)
	bare := strings.TrimRight(prefix, " ")
	from := p.from
	head := ""
	if p.line > w.fmLines {
		if above, only := quoteOnly(p.lineText(p.line - 1)); only {
			// The blank quoted line above separated the paragraphs. Now it
			// separates the quote from what follows.
			if above > 0 {
				from = p.src.LineStart(p.line - 1)
				head = bare + p.nl
			}
		} else {
			head = bare + p.nl
		}
	}
	tail, end := "", p.contentEnd(p.line)
	if below, only := quoteOnly(p.lineText(p.line + 1)); !only {
		tail = p.nl + bare
	} else if below > 0 {
		// The rest of the quote starts with text, not with its blank line.
		tail, end = p.nl+bare, p.contentEnd(p.line+1)
	}
	text := head + prefix
	caret := from + len(text)
	return w.replaceSource(from, end, text+tail, caret, caret)
}

// itemAfterBlank turns the empty last paragraph of an item into the next item.
func (w *previewWindow) itemAfterBlank(p *editPoint) bool {
	if p.blockIndex == 0 {
		return false
	}
	columns := columnsOf(p.text)
	for i := p.blockIndex - 1; i >= 0 && w.live.blocks[i].inList(); i-- {
		b := &w.live.blocks[i]
		if b.kind != markdown.Item {
			continue
		}
		it, ok := parseItemLine(p.lineText(b.first))
		if !ok || it.quote != "" || columnsOf(it.contentIndent()) > columns {
			continue
		}
		text := it.next()
		return w.replaceLines(p.src, p.from, p.contentEnd(p.line), text, p.from+len(text))
	}
	return false
}

// completeTable turns a typed header row into a table.
func (w *previewWindow) completeTable(p *editPoint) bool {
	text := strings.TrimSpace(p.text)
	if p.block == nil || p.block.kind != markdown.Paragraph || p.block.first != p.block.last || p.block.quote > 0 || p.block.inList() ||
		len(text) < 3 || text[0] != '|' || text[len(text)-1] != '|' || p.start != p.contentEnd(p.line) {
		return false
	}
	cells := splitTableRowCells(text)
	if len(cells) < 2 || len(cells) > 16 {
		return false
	}
	rule := make([]string, len(cells))
	for i := range rule {
		rule[i] = "---"
	}
	head := formatTableRow(cells) + p.nl + formatTableRow(rule) + p.nl
	table := head + formatTableRow(make([]string, len(cells)))
	if !p.blankLine(p.line + 1) {
		table += p.nl
	}
	caret := p.from + len(head) + 2
	return w.replaceSource(p.from, p.contentEnd(p.line), table, caret, caret)
}

// backspaceKey joins blocks and takes their markers away. It only acts at the
// start of a block's text.
func (w *previewWindow) backspaceKey() bool {
	p, ok := w.editPoint()
	if !ok || p.start != p.end {
		return false
	}
	b := p.block
	if b == nil {
		return w.backspaceBlank(&p)
	}
	if b.kind == markdown.Table || p.start != w.bodyStart(&p, b, p.line) {
		return false
	}
	if p.line > b.first {
		// Join a soft line break, with the markers hidden in front of it.
		at := p.contentEnd(p.line - 1)
		return w.replaceSource(at, p.start, "", at, at)
	}
	prev := w.previousBlock(&p)
	switch b.kind {
	case markdown.Heading:
		if w.emptyAbove(&p, p.line) || prev != nil && prev.kind == markdown.Rule {
			return w.joinPrevious(&p, p.start)
		}
		from := p.from + len(p.text) - len(strings.TrimLeft(p.text, " \t>"))
		return w.replaceSource(from, p.start, "", from, from)
	case markdown.Item:
		return w.backspaceItem(&p)
	}
	if b.quote > 0 && (prev == nil || prev.quote < b.quote || !sameQuote(p.src, prev, b)) {
		return w.unquote(&p)
	}
	return w.joinPrevious(&p, p.start)
}

func (w *previewWindow) previousBlock(p *editPoint) *liveBlock {
	if p.blockIndex == 0 {
		return nil
	}
	return &w.live.blocks[p.blockIndex-1]
}

// emptyAbove reports whether an empty paragraph sits right above a line.
func (w *previewWindow) emptyAbove(p *editPoint, line int) bool {
	prevLast := w.fmLines - 1
	head := p.blockIndex == 0
	if !head {
		prevLast = w.live.blocks[p.blockIndex-1].last
	}
	n := line - prevLast - 1
	if head {
		return n >= 2
	}
	return n >= 3
}

// joinPrevious appends the text at from to the block before it.
func (w *previewWindow) joinPrevious(p *editPoint, from int) bool {
	prev := w.previousBlock(p)
	if w.emptyAbove(p, p.line) {
		at := p.src.LineStart(p.line - 2)
		return w.replaceSource(at, p.from, "", at+from-p.from, at+from-p.from)
	}
	if prev == nil {
		return true
	}
	switch prev.kind {
	case markdown.Rule:
		at := p.src.LineStart(prev.first)
		caret := at + from - p.from
		return w.replaceSource(at, p.from, "", caret, caret)
	case markdown.Code, markdown.Table:
		return w.caretIntoEnd(p, prev)
	}
	at := p.contentEnd(prev.last)
	return w.replaceSource(at, from, "", at, at)
}

// caretIntoEnd puts the caret after the last character of a block whose text
// cannot be joined with a paragraph.
func (w *previewWindow) caretIntoEnd(p *editPoint, b *liveBlock) bool {
	at := p.contentEnd(b.last)
	switch b.kind {
	case markdown.Code:
		if b.last > b.first {
			at = p.contentEnd(b.last - 1)
		}
	case markdown.Table:
		raw, _ := p.src.Substring(p.src.LineStart(b.first), at)
		if cells := tableRanges(raw, len(splitTableRowCells(p.lineText(b.first)))); len(cells) > 0 {
			at = p.src.LineStart(b.first) + cells[len(cells)-1].end
		}
	}
	return w.sourceView.SetSelection(at, at)
}

// backspaceBlank removes an empty paragraph.
func (w *previewWindow) backspaceBlank(p *editPoint) bool {
	if p.start > p.from {
		if strings.TrimSpace(p.text) != "" {
			return false
		}
		if depth, _ := quoteOnly(p.text); depth == 0 && p.blockIndex > 0 {
			// The indentation of an empty paragraph in a list goes at once.
			p.start = p.from
		}
	}
	if depth, _ := quoteOnly(p.text); depth > 0 {
		prev := w.previousBlock(p)
		if prev != nil && prev.quote > 0 && p.line-prev.last <= 2 {
			at := p.contentEnd(prev.last)
			return w.replaceSource(at, p.contentEnd(p.line), "", at, at)
		}
		return w.replaceSource(p.from, p.contentEnd(p.line), "", p.from, p.from)
	}
	prev := w.previousBlock(p)
	end := p.contentEnd(p.line)
	if p.line <= w.fmLines {
		return true
	}
	if prev != nil && p.line-prev.last <= 2 {
		switch prev.kind {
		case markdown.Code, markdown.Table:
			at := p.contentEnd(prev.last)
			if p.line-prev.last == 2 && p.blankLine(p.line+1) {
				if !w.replaceSource(at, end, "", at, at) {
					return false
				}
				q, ok := w.editPointAt(at)
				return ok && w.caretIntoEnd(&q, &w.live.blocks[q.blockIndex])
			}
			return w.caretIntoEnd(p, prev)
		case markdown.Rule:
			at := p.src.LineStart(prev.first)
			return w.replaceSource(at, end, "", at, at)
		}
		at := p.contentEnd(prev.last)
		return w.replaceSource(at, end, "", at, at)
	}
	at := p.src.LineStart(max(p.line-2, w.fmLines))
	return w.replaceSource(at, end, "", at, at)
}

func (w *previewWindow) editPointAt(at int) (editPoint, bool) {
	p := editPoint{src: w.sourceView.TextSnapshot(), start: at, end: at, nl: w.newline()}
	p.line = p.src.LineOf(at)
	p.blockIndex = w.live.lowerBound(p.line)
	return p, p.blockIndex < len(w.live.blocks)
}

// backspaceItem takes the marker off an item. The first one leaves the list;
// the text of any other stays as a paragraph of the item above it.
func (w *previewWindow) backspaceItem(p *editPoint) bool {
	it, ok := parseItemLine(p.text)
	if !ok {
		return false
	}
	prev := w.previousBlock(p)
	if prev != nil && prev.kind == markdown.Item && prev.level == p.block.level && prev.quote == p.block.quote && prev.first == prev.last {
		if above, ok := parseItemLine(p.lineText(prev.first)); ok && strings.TrimSpace(p.lineText(prev.first)[above.body:]) == "" {
			at := p.src.LineStart(prev.first)
			return w.replaceLines(p.src, at, p.contentEnd(p.line), p.text, at+p.start-p.from)
		}
	}
	inSame := prev != nil && prev.inList() && p.line-prev.last <= 2 && prev.quote == p.block.quote
	quote := strings.TrimRight(it.quote, " ")
	end := p.contentEnd(p.line)
	head, body := "", it.quote
	if inSame {
		// The text stays in the list, as another paragraph of the item above.
		body += w.siblingIndent(p, it)
		if p.line-prev.last == 1 {
			head = quote + p.nl
		}
	}
	tail := ""
	if next := p.lineText(p.line + 1); !inSame && strings.TrimSpace(next) != "" {
		if _, isItem := parseItemLine(next); isItem {
			tail = p.nl + quote
		}
	}
	caret := p.from + len(head) + len(body)
	return w.replaceLines(p.src, p.from, end, head+body+p.text[it.body:]+tail, caret)
}

// siblingIndent is the indentation of text inside the item above this one.
func (w *previewWindow) siblingIndent(p *editPoint, it itemLine) string {
	for i := p.blockIndex - 1; i >= 0 && w.live.blocks[i].inList(); i-- {
		b := &w.live.blocks[i]
		if b.kind == markdown.Item && b.level <= p.block.level {
			if prev, ok := parseItemLine(p.lineText(b.first)); ok {
				return prev.contentIndent()
			}
		}
	}
	return it.contentIndent()
}

// unquote takes one quote level off the caret's paragraph, and keeps it apart
// from the quoted text around it.
func (w *previewWindow) unquote(p *editPoint) bool {
	b := p.block
	var out strings.Builder
	prefix := strings.Repeat("> ", b.quote-1)
	prev := w.previousBlock(p)
	if prev != nil && prev.last+1 == b.first {
		out.WriteString(strings.TrimRight(prefix, " ") + p.nl)
	}
	caret := 0
	for line := b.first; line <= b.last; line++ {
		if line > b.first {
			out.WriteString(p.nl)
		}
		text := p.lineText(line)
		out.WriteString(prefix)
		body := w.bodyStart(p, b, line)
		if line == p.line {
			caret = out.Len() + max(p.start-body, 0)
		}
		out.WriteString(text[body-p.src.LineStart(line):])
	}
	end := p.contentEnd(b.last)
	if depth, only := quoteOnly(p.lineText(b.last + 1)); only && depth > 0 {
		end = p.contentEnd(b.last + 1)
		out.WriteString(p.nl + strings.TrimRight(prefix, " "))
	}
	from := p.src.LineStart(b.first)
	return w.replaceSource(from, end, out.String(), from+caret, from+caret)
}

// deleteKey joins the next block when the caret is at the end of this one.
func (w *previewWindow) deleteKey() bool {
	p, ok := w.editPoint()
	if !ok || p.start != p.end || p.start != p.contentEnd(p.line) {
		return false
	}
	blocks := w.live.blocks
	next := p.blockIndex
	last := p.line
	if p.block != nil {
		if p.block.kind == markdown.Table || p.line < p.block.last {
			if p.block.kind != markdown.Table {
				return w.replaceSource(p.start, w.bodyStart(&p, p.block, p.line+1), "", p.start, p.start)
			}
			return false
		}
		next++
	}
	if next >= len(blocks) {
		// Only empty paragraphs are left.
		if at := p.line + 2; at < p.src.LineCount() {
			return w.replaceSource(p.start, p.contentEnd(at), "", p.start, p.start)
		}
		return true
	}
	b := &blocks[next]
	gap := b.first - last - 1
	if gap >= 3 {
		return w.replaceSource(p.start, p.contentEnd(last+2), "", p.start, p.start)
	}
	if p.block == nil {
		// The next block takes the place of this empty paragraph.
		at := p.src.LineStart(b.first)
		return w.replaceSource(p.from, at, "", p.from, p.from)
	}
	switch b.kind {
	case markdown.Rule:
		return w.replaceSource(p.start, p.contentEnd(b.last), "", p.start, p.start)
	case markdown.Code, markdown.Table:
		return true
	}
	return w.replaceSource(p.start, w.bodyStart(&p, b, b.first), "", p.start, p.start)
}

// replaceLines makes an edit inside a list and renumbers the list around it,
// all as one step.
func (w *previewWindow) replaceLines(src rope.Rope, start, end int, text string, caret int) bool {
	first, last := src.LineOf(start), src.LineOf(end)
	blocks := w.live.blocks
	lo := w.live.lowerBound(first)
	if lo == len(blocks) || blocks[lo].first > first {
		lo = max(lo-1, 0)
	}
	hi := lo
	for lo > 0 && blocks[lo].inList() && blocks[lo-1].inList() {
		lo--
	}
	for hi+1 < len(blocks) && blocks[hi+1].inList() {
		hi++
	}
	if len(blocks) > 0 {
		first = min(first, max(blocks[lo].first, w.fmLines))
		last = max(last, blocks[hi].last)
	}
	last = min(last, src.LineCount()-1)
	if last-first > maxListLines {
		return w.replaceSource(start, end, text, caret, caret)
	}
	from, to := src.LineStart(first), trimCR(src, src.LineEnd(last))
	head, _ := src.Substring(from, start)
	tail, _ := src.Substring(end, to)
	whole := head + text + tail
	next, at := renumberList(whole, caret-from)
	if next == whole {
		return w.replaceSource(start, end, text, caret, caret)
	}
	return w.replaceSource(from, to, next, from+at, from+at)
}

// renumberList makes the numbers of every ordered list in text consecutive,
// and returns where the caret went. A list keeps its first number.
func renumberList(text string, caret int) (string, int) {
	type level struct {
		columns, number int
		delim           string
	}
	var open []level
	var out strings.Builder
	out.Grow(len(text) + 16)
	moved := caret
	at := 0
	// shift is how far the lines inside an item move with its marker.
	shiftOver, shift := -1, 0
	for i, raw := range strings.Split(text, "\n") {
		if i > 0 {
			out.WriteByte('\n')
		}
		line := raw
		trimmed := strings.TrimLeft(strings.TrimRight(line, "\r"), " \t>")
		it, isItem := parseItemLine(line)
		columns := columnsOf(it.indent)
		if !isItem {
			columns = leadingColumnsOf(line)
		}
		if shiftOver >= 0 && trimmed != "" && columns <= shiftOver {
			shiftOver, shift = -1, 0
		}
		if shift != 0 && trimmed != "" && it.quote == "" {
			if shift > 0 {
				line = strings.Repeat(" ", shift) + line
			} else if strings.HasPrefix(line, strings.Repeat(" ", -shift)) {
				line = line[-shift:]
			}
			if caret >= at+len(raw)-len(trimmed) && caret <= at+len(raw) {
				moved += len(line) - len(raw)
			}
			it, isItem = parseItemLine(line)
		}
		switch {
		case isItem && it.number != "":
			for len(open) > 0 && open[len(open)-1].columns > columns+1 {
				open = open[:len(open)-1]
			}
			n, _ := strconv.Atoi(it.number)
			if k := len(open) - 1; k >= 0 && open[k].columns >= columns-1 && open[k].delim == it.delim {
				open[k].number++
				if want := open[k].number; want != n {
					digits := strconv.Itoa(want)
					pos := len(it.quote) + len(it.indent)
					line = line[:pos] + digits + line[pos+len(it.number):]
					grow := len(digits) - len(it.number)
					if grow != 0 {
						shiftOver, shift = columns, grow
					}
					if caret > at+pos && caret <= at+len(raw) {
						moved += grow
					}
				}
			} else {
				if k := len(open) - 1; k >= 0 && open[k].columns >= columns-1 {
					open = open[:k]
				}
				open = append(open, level{columns, n, it.delim})
			}
		case isItem:
			for len(open) > 0 && open[len(open)-1].columns >= columns {
				open = open[:len(open)-1]
			}
		case trimmed != "" && columns == 0 && i > 0:
			// Text at the margin after a blank line ends the lists.
			open = open[:0]
		}
		if at+len(raw) < caret {
			moved += len(line) - len(raw)
		}
		out.WriteString(line)
		at += len(raw) + 1
	}
	return out.String(), moved
}

func leadingColumnsOf(line string) int {
	return columnsOf(line[:len(line)-len(strings.TrimLeft(line, " \t"))])
}

// insertTab types a tab. In front of a block's text it would turn the block
// into code, so nothing happens there, and focus does not jump away.
func (w *previewWindow) insertTab(p *editPoint) bool {
	if p.start <= w.bodyStart(p, p.block, p.line) {
		return true
	}
	return w.replaceSource(p.start, p.end, "\t", p.start+1, p.start+1)
}

// indentParagraph is Tab in a paragraph. Right after a list it takes the
// paragraph into the last item; backwards it takes the paragraph out of its
// quote.
func (w *previewWindow) indentParagraph(p *editPoint, outdent bool) bool {
	b := p.block
	if b.kind != markdown.Paragraph && b.kind != markdown.Heading || b.definition {
		return false
	}
	if outdent {
		return b.quote == 0 || b.inList() || w.unquote(p)
	}
	prev := w.previousBlock(p)
	if b.inList() || prev == nil || !prev.inList() || prev.quote != b.quote || b.quote > 0 || b.last-b.first > maxListLines {
		return w.insertTab(p)
	}
	for i := p.blockIndex - 1; i >= 0 && w.live.blocks[i].inList(); i-- {
		item := &w.live.blocks[i]
		if item.kind != markdown.Item || item.level > 0 {
			continue
		}
		it, ok := parseItemLine(p.lineText(item.first))
		if !ok {
			break
		}
		indent := it.contentIndent()
		lines := make([]string, 0, b.last-b.first+1)
		for line := b.first; line <= b.last; line++ {
			lines = append(lines, indent+p.lineText(line))
		}
		caret := p.start + len(indent)*(p.line-b.first+1)
		return w.replaceSource(p.src.LineStart(b.first), p.contentEnd(b.last), strings.Join(lines, p.nl), caret, caret)
	}
	return w.insertTab(p)
}

// leaveList turns an item of a top level list into a paragraph.
func (w *previewWindow) leaveList(p *editPoint, it itemLine) bool {
	if p.line != p.block.first {
		return true
	}
	quote := strings.TrimRight(it.quote, " ")
	head, tail := "", ""
	if p.line > w.fmLines && !p.blankLine(p.line-1) {
		head = quote + p.nl
	}
	if _, isItem := parseItemLine(p.lineText(p.line + 1)); isItem {
		tail = p.nl + quote
	}
	caret := p.from + len(head) + len(it.quote) + max(p.start-p.from-it.body, 0)
	return w.replaceLines(p.src, p.from, p.contentEnd(p.line), head+it.quote+p.text[it.body:]+tail, caret)
}

// indentListItem moves an item and everything inside it one list level in or
// out. Going in needs an item above to go into.
func (w *previewWindow) indentListItem(outdent bool) bool {
	p, ok := w.editPoint()
	if !ok {
		return w.mode != modePreview && w.indentSourceItem(outdent)
	}
	endLine := p.src.LineOf(p.end)
	if p.end > p.start && p.end == p.src.LineStart(endLine) {
		endLine-- // nothing of the last line is selected
	}
	if p.block == nil {
		return endLine > p.line
	}
	if endLine > p.line && p.block.kind != markdown.Item {
		// Spaces in front of paragraphs would turn them into code.
		return true
	}
	if p.block.kind != markdown.Item {
		return w.indentParagraph(&p, outdent)
	}
	first := p.block.first
	it, ok := parseItemLine(p.lineText(first))
	if !ok {
		return false
	}
	own := columnsOf(it.indent)
	target := -1
	restart := ""
	for i := p.blockIndex - 1; i >= 0 && w.live.blocks[i].inList() && w.live.blocks[i].quote == p.block.quote; i-- {
		b := &w.live.blocks[i]
		if b.kind != markdown.Item {
			continue
		}
		above, ok := parseItemLine(p.lineText(b.first))
		if !ok {
			break
		}
		if !outdent && b.level == p.block.level {
			target = columnsOf(above.contentIndent())
			if it.number != "" {
				// It continues the nested list there is, or starts one.
				restart = "1"
			}
			break
		}
		if outdent && b.level < p.block.level {
			target = columnsOf(above.indent)
			break
		}
		if !outdent && b.level < p.block.level {
			break
		}
	}
	if target < 0 || target == own {
		if endLine > p.line {
			return true
		}
		if outdent {
			return p.block.level > 0 || w.leaveList(&p, it)
		}
		return w.insertTab(&p)
	}
	// Blocks nested under the item move with it, and so do the other selected
	// items.
	lastBlock := p.blockIndex
	for lastBlock+1 < len(w.live.blocks) && w.live.blocks[lastBlock+1].first <= endLine {
		lastBlock++
		if !w.live.blocks[lastBlock].inList() {
			return true
		}
	}
	depth := w.live.blocks[lastBlock].level
	for lastBlock+1 < len(w.live.blocks) {
		b := &w.live.blocks[lastBlock+1]
		if !b.inList() || b.kind == markdown.Item && b.level <= depth || b.kind != markdown.Item && b.indent <= depth {
			break
		}
		lastBlock++
	}
	last := w.live.blocks[lastBlock].last
	if last-first > maxListLines {
		return false
	}
	var out strings.Builder
	caret := 0
	for line := first; line <= last; line++ {
		if line > first {
			out.WriteString(p.nl)
		}
		text := p.lineText(line)
		moved := text
		if strings.TrimSpace(text) != "" {
			body := text[len(it.quote):]
			if len(it.quote) > len(text) || text[:len(it.quote)] != it.quote {
				body = text
			}
			rest := strings.TrimLeft(body, " \t")
			moved = text[:len(text)-len(body)] + strings.Repeat(" ", max(leadingColumnsOf(body)+target-own, 0)) + rest
			if line == first && restart != "" {
				if mi, ok := parseItemLine(moved); ok {
					pos := len(mi.quote) + len(mi.indent)
					moved = moved[:pos] + restart + moved[pos+len(mi.number):]
				}
			}
		}
		if line == p.line {
			caret = out.Len() + max(p.start-p.from+len(moved)-len(text), 0)
		}
		out.WriteString(moved)
	}
	from := p.src.LineStart(first)
	anchor, active := w.sourceView.SelectionOffsets()
	if !w.replaceLines(p.src, from, p.contentEnd(last), out.String(), from+caret) || anchor == active {
		return true
	}
	// The lines are the same ones, so the selection keeps its distance from
	// their ends.
	now := w.sourceView.TextSnapshot()
	moved := func(at int) int {
		line := p.src.LineOf(at)
		return max(now.LineEnd(line)-(p.src.LineEnd(line)-at), now.LineStart(line))
	}
	return w.sourceView.SetSelection(moved(anchor), moved(active))
}
