package main

import (
	"bytes"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

const maxHTMLCopy = 256 << 10

// typoraShortcut runs Typora's default key bindings that the shared source
// shortcuts do not already cover. Each platform has its own set.
func (w *previewWindow) typoraShortcut(mods gfx.Modifiers, key string) bool {
	if w.mode != modePreview {
		return false
	}
	const (
		shift = gfx.ModifierShift
		ctrl  = gfx.ModifierControl
		alt   = gfx.ModifierAlt
		meta  = gfx.ModifierMeta
	)
	primary := ctrl
	if runtime.GOOS == "darwin" {
		primary = meta
		switch {
		case mods == meta|alt:
			switch key {
			case "t":
				return w.insertTableShortcut()
			case "c":
				return w.insertCodeBlockShortcut()
			case "b":
				return w.insertMathBlockShortcut()
			case "q":
				return w.toggleCurrentBlockKind("quote")
			case "o":
				return w.toggleCurrentBlockKind("ordered")
			case "u":
				return w.toggleCurrentBlockKind("bullet")
			case "x":
				return w.toggleCurrentBlockKind("task")
			case "-":
				return w.insertBlockText("---", true)
			case "r":
				return w.insertFootnote()
			case "l":
				return w.insertBlockText("[id]: url", false)
			case "p":
				return w.selectBlock()
			}
			return false
		case mods == meta|alt|shift:
			switch key {
			case "l":
				return w.deleteCaretLine()
			case "p":
				return w.deleteCaretBlock()
			case "e":
				return w.deleteSelected(w.selectScope())
			case "v":
				return w.typoraShortcut(meta|shift, key)
			}
			return false
		case mods == ctrl:
			switch key {
			case "`":
				return w.formatSelection("`", "")
			case "m":
				return w.formatSelection("$", "")
			case "x":
				return w.toggleCaretTask()
			case "-":
				return w.wrapTag("<!--", "-->")
			}
			return false
		case mods == ctrl|shift && (key == "`" || key == "~"):
			return w.formatSelection("~~", "")
		case mods == meta|ctrl && key == "i":
			return w.wrapPair("![", "]()")
		}
	} else {
		switch {
		case mods == ctrl && key == "t":
			return w.insertTableShortcut()
		case mods == ctrl|shift:
			switch key {
			case "[", "{":
				return w.toggleCurrentBlockKind("ordered")
			case "]", "}":
				return w.toggleCurrentBlockKind("bullet")
			case "`", "~":
				return w.formatSelection("`", "")
			case "i":
				return w.wrapPair("![", "]()")
			}
		case mods == alt|shift && (key == "5" || key == "%"):
			return w.formatSelection("~~", "")
		}
	}
	switch mods {
	case primary:
		switch key {
		case "=", "+":
			return w.shiftHeading(-1)
		case "-":
			return w.shiftHeading(1)
		case "u":
			return w.wrapTag("<u>", "</u>")
		case "[":
			return w.indentListItem(true)
		case "]":
			return w.indentListItem(false)
		case "\\":
			return w.clearFormat()
		case "d":
			return w.selectWord()
		case "j":
			v := w.sourceView
			_, caret := v.SelectionOffsets()
			v.CenterLine(v.TextSnapshot().LineOf(caret))
			return true
		case "l":
			return w.selectLine()
		case "e":
			return w.selectScope()
		case "c":
			return w.copyFormatted(false)
		case "x":
			return w.copyFormatted(true)
		}
	case primary | shift:
		switch key {
		case "c":
			return w.copyMarkdown()
		case "d":
			return w.deleteSelected(w.selectWord())
		case "v":
			value, err := app.ClipboardText()
			if err != nil || value == "" {
				return false
			}
			start, end := w.sourceView.Selection()
			if w.escapeTableTextInput(start, end, value) {
				return true
			}
			return w.replaceSource(start, end, value, start+len(value), start+len(value))
		}
	}
	return false
}

// shiftHeading moves a block along paragraph, H6 … H1.
func (w *previewWindow) shiftHeading(step int) bool {
	p, ok := w.editPoint()
	if !ok || p.block != nil && p.block.kind != markdown.Heading && p.block.kind != markdown.Paragraph {
		return false
	}
	level := 7
	if p.block != nil && p.block.kind == markdown.Heading {
		level = p.block.level
	}
	next := min(max(level+step, 1), 7)
	if next == level {
		return true
	}
	if next == 7 {
		next = 0
	}
	return w.toggleHeadingLevel(next)
}

// wrapTag puts a pair of markers with different ends around the selection or
// the word at the caret, or takes them off again.
func (w *previewWindow) wrapTag(open, close string) bool {
	r := w.formatRange()
	if !r.allowed || r.codeWidth > 0 {
		return false
	}
	src := w.sourceView.TextSnapshot()
	start, end := r.start, r.end
	if start == end {
		line := src.LineOf(start)
		base := src.LineStart(line)
		if lo, hi, ok := wordBoundsInLine(strings.TrimSuffix(src.Line(line), "\r"), start-base); ok {
			start, end = base+lo, base+hi
		}
	}
	selected, _ := src.Substring(start, end)
	w.slash = nil
	if start >= len(open) && end+len(close) <= src.Len() {
		left, _ := src.Substring(start-len(open), start)
		right, _ := src.Substring(end, end+len(close))
		if left == open && right == close {
			return w.replaceSource(start-len(open), end+len(close), selected, start-len(open), end-len(open))
		}
	}
	return w.replaceSource(start, end, open+selected+close, start+len(open), end+len(open))
}

// insertBlockText puts a block after the caret's paragraph. Otherwise it takes
// the place of an empty one.
func (w *previewWindow) insertBlockText(text string, paragraphAfter bool) bool {
	p, ok := w.editPoint()
	if !ok {
		return false
	}
	from, to, lead := p.from, p.contentEnd(p.line), ""
	if p.block != nil {
		to = p.contentEnd(p.block.last)
		from, lead = to, p.nl+p.nl
	}
	tail := ""
	if paragraphAfter {
		tail = p.nl + p.nl
	}
	next := p.src.LineOf(to) + 1
	if !p.blankLine(next) {
		tail += p.nl
	}
	caret := from + len(lead) + len(text)
	if paragraphAfter {
		caret += 2 * len(p.nl)
	}
	return w.replaceSource(from, to, lead+text+tail, caret, caret)
}

func (w *previewWindow) insertFootnote() bool {
	p, ok := w.editPoint()
	if !ok || p.start != p.end || p.block == nil || p.block.kind == markdown.Table {
		return false
	}
	text := p.src.String()
	n := 1
	for strings.Contains(text, "[^"+strconv.Itoa(n)+"]") {
		n++
	}
	ref := "[^" + strconv.Itoa(n) + "]"
	tail := strings.TrimRight(text[p.start:], " \t\r\n")
	def := ref + tail + p.nl + p.nl + ref + ": "
	caret := p.start + len(def)
	return w.replaceSource(p.start, p.src.Len(), def, caret, caret)
}

func (w *previewWindow) selectWord() bool {
	p, ok := w.editPoint()
	if !ok {
		return false
	}
	col := p.start - p.from
	lo, hi := col, col
	for lo > 0 {
		r, size := utf8.DecodeLastRuneInString(p.text[:lo])
		if !isWordRune(r) {
			break
		}
		lo -= size
	}
	for hi < len(p.text) {
		r, size := utf8.DecodeRuneInString(p.text[hi:])
		if !isWordRune(r) {
			break
		}
		hi += size
	}
	return lo < hi && w.sourceView.SetSelection(p.from+lo, p.from+hi)
}

// selectLine selects the caret's line of text, or its table row.
func (w *previewWindow) selectLine() bool {
	if _, grid, base, _, row, _, ok := w.activeTableCell(); ok {
		first, last := grid.cells[row*grid.columns], grid.cells[(row+1)*grid.columns-1]
		return w.sourceView.SetSelection(base+first.start, base+last.end)
	}
	p, ok := w.editPoint()
	if !ok || p.block == nil {
		return false
	}
	return w.sourceView.SetSelection(w.bodyStart(&p, p.block, p.line), p.contentEnd(p.line))
}

// selectScope selects the formatted text around the caret, a table cell or the
// whole block.
func (w *previewWindow) selectScope() bool {
	if _, grid, base, index, _, _, ok := w.activeTableCell(); ok {
		return w.sourceView.SetSelection(base+grid.cells[index].start, base+grid.cells[index].end)
	}
	p, ok := w.editPoint()
	if !ok || p.block == nil {
		return false
	}
	start := p.src.LineStart(p.block.first)
	if proj, ok := w.sourceView.DocProjectionAt(p.line).(*inlineProjection); ok {
		if g := proj.innermostGroup(p.start - start); g != nil {
			return w.sourceView.SetSelection(start+g.bodyStart, start+g.bodyEnd)
		}
	}
	return w.sourceView.SetSelection(w.bodyStart(&p, p.block, p.block.first), p.contentEnd(p.block.last))
}

func (p *inlineProjection) innermostGroup(at int) *revealGroup {
	var best *revealGroup
	for i := range p.groups {
		g := &p.groups[i]
		if g.kind == groupInline && at >= g.start && at <= g.end && g.bodyEnd > g.bodyStart && (best == nil || g.end-g.start < best.end-best.start) {
			best = g
		}
	}
	return best
}

// clearFormat removes the inline markers the selection touches.
func (w *previewWindow) clearFormat() bool {
	p, ok := w.editPoint()
	if !ok || p.block == nil {
		return false
	}
	base := p.src.LineStart(p.block.first)
	proj, ok := w.sourceView.DocProjectionAt(p.line).(*inlineProjection)
	if !ok {
		return false
	}
	lo, hi := p.start-base, min(p.end-base, len(proj.source))
	touched := func(g *revealGroup) bool {
		return g.kind == groupInline && g.end > g.start && lo <= g.end && hi >= g.start && (lo < g.end && hi > g.start || lo == hi)
	}
	from, to := len(proj.source), 0
	for i := range proj.groups {
		if g := &proj.groups[i]; touched(g) {
			from, to = min(from, g.start), max(to, g.end)
		}
	}
	if from >= to {
		return true
	}
	var out strings.Builder
	caret := 0
	for at := from; at < to; {
		if at == lo {
			caret = out.Len()
		}
		skip := 0
		for i := range proj.runs {
			r := &proj.runs[i]
			if r.kind == runDelim && r.start == at && r.body > at && r.group >= 0 && touched(&proj.groups[r.group]) {
				skip = r.body - at
				break
			}
		}
		if skip > 0 {
			if lo > at && lo < at+skip {
				caret = out.Len()
			}
			at += skip
			continue
		}
		out.WriteByte(proj.source[at])
		at++
	}
	if lo >= to {
		caret = out.Len()
	}
	text := out.String()
	if p.start != p.end {
		return w.replaceSource(base+from, base+to, text, base+from, base+from+len(text))
	}
	return w.replaceSource(base+from, base+to, text, base+from+caret, base+from+caret)
}

var copyHTML = goldmark.New(goldmark.WithExtensions(extension.GFM, extension.Footnote))

// copyFormatted puts the selection on the clipboard as rich text, with its
// Markdown as the plain alternative.
func (w *previewWindow) copyFormatted(cut bool) bool {
	v := w.sourceView
	start, end := v.Selection()
	if start == end || v.HasExtraCarets() || end-start > maxHTMLCopy || cut && v.ReadOnly() {
		return false
	}
	src := v.TextSnapshot()
	selected, _ := src.Substring(start, end)
	var html bytes.Buffer
	if err := copyHTML.Convert([]byte(selected), &html); err != nil {
		return false
	}
	rich := strings.TrimSpace(html.String())
	if !strings.ContainsAny(selected, "\r\n") && strings.Count(rich, "<p>") == 1 {
		rich = strings.TrimSuffix(strings.TrimPrefix(rich, "<p>"), "</p>")
	}
	if app.SetClipboardHTML(copyMarker+rich, selected) != nil {
		return false
	}
	if cut {
		return w.replaceSource(start, end, "", start, start)
	}
	return true
}

// leaveLastBlock gives the caret somewhere to go under a table, code or
// formula that ends the document.
func (w *previewWindow) leaveLastBlock() bool {
	v := w.sourceView
	if w.mode != modePreview || w.live == nil || v.ReadOnly() || len(w.live.blocks) == 0 {
		return false
	}
	start, end := v.Selection()
	src := v.TextSnapshot()
	line := src.LineOf(end)
	b := &w.live.blocks[len(w.live.blocks)-1]
	if start != end || line < b.first || line > b.last || src.LineCount()-1-b.last >= 2 {
		return false
	}
	_, math := v.DocProjectionAt(b.first).(*mathBlockProjection)
	switch {
	case b.kind == markdown.Code || math:
		if line < b.last-1 {
			return false
		}
	case b.kind != markdown.Table || line < b.last:
		return false
	}
	nl := w.newline()
	at := trimCR(src, src.LineEnd(b.last))
	caret := at + 2*len(nl)
	return w.replaceSource(at, src.Len(), nl+nl, caret, caret)
}
