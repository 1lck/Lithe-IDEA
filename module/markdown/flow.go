// Typora-style page layout for live editing: margins between blocks instead of
// blank source rows, list and quote indentation, and the decorations Viva's
// Markdown view does not draw.

package main

import (
	"hash/maphash"
	"regexp"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

const (
	liveFontSize float32 = 15

	// Includes a paragraph's margin, so an empty document starts where its
	// first paragraph will.
	flowPadTop    float32 = 30 + liveFontSize*0.8
	flowPadBottom float32 = 100
	flowListStep  float32 = 30
	flowQuoteBar  float32 = 4
	flowQuoteStep float32 = flowQuoteBar + 15
	// The bullet's center sits this far left of the item's text.
	flowMarkerGap float32 = 14

	flowParagraphGap         = liveFontSize * 0.8
	flowItemGap              = liveFontSize * 0.5
	flowTableGap     float32 = 22
	flowCodeHeaderH  float32 = 28
	flowTOCGap       float32 = 20
	flowTOCTail      float32 = 39
	// Viva centers a rule in 13 points. Together they make 16 above and below.
	flowRuleGap float32 = 10

	flowCellPadX float32 = 13
	flowCellPadY float32 = 6.5
	flowCodeSize float32 = liveFontSize * 0.9
	// A superscript is three quarters of the text, half of itself higher up.
	flowSupScale float32 = 0.75
	flowSupRaise float32 = 0.4
	flowKeyScale float32 = 0.8

	// Viva scales a level 1 heading's type by this much.
	vivaHeadingScale float32 = 1.4
)

var orderedItemRe = regexp.MustCompile(`^(?:[ \t]*>)*[ \t]*[0-9]{1,9}[.)](?:[ \t]|$)`)

// headingType is the size and line height of a heading, relative to body text
// and to the heading itself.
var headingType = [7]struct{ size, line float32 }{
	{1, 1.6}, {2.25, 1.2}, {1.75, 1.225}, {1.5, 1.43}, {1.25, 1.4}, {1, 1.4}, {1, 1.4},
}

func (b *liveBlock) inList() bool { return b.indent > 0 }

func (b *liveBlock) margin() float32 {
	if b.toc {
		return flowTOCGap
	}
	switch b.kind {
	case markdown.Heading, markdown.Code:
		return liveFontSize
	case markdown.Table:
		return flowTableGap
	case markdown.Rule:
		return flowRuleGap
	}
	if b.inList() {
		return flowItemGap
	}
	return flowParagraphGap
}

// flowGap is the collapsed margin between two neighbors.
func flowGap(prev, next *liveBlock) float32 {
	gap := max(prev.margin(), next.margin())
	if prev.toc {
		// The box around a table of contents has room of its own at the end.
		return flowTOCTail + next.margin()
	}
	if prev.inList() != next.inList() || prev.quote != next.quote || prev.inList() && startsList(prev, next) {
		// The list and the quote themselves have a paragraph's margin.
		gap = max(gap, flowParagraphGap)
	}
	return gap
}

// startsList reports whether next begins another list right after prev's.
func startsList(prev, next *liveBlock) bool {
	return next.kind == markdown.Item && prev.kind == markdown.Item && next.level == prev.level &&
		(next.number > 0) != (prev.number > 0)
}

func (b *liveBlock) insetLeft() float32 {
	return float32(b.quote)*flowQuoteStep + float32(b.indent)*flowListStep
}

func (b *liveBlock) insetRight() float32 {
	if b.quote > 0 {
		return flowQuoteStep - flowQuoteBar
	}
	return 0
}

// quoteOnly reports whether a line holds nothing but quote markers, and how
// many of them.
func quoteOnly(line string) (int, bool) {
	depth := 0
	for i := range len(line) {
		switch line[i] {
		case '>':
			depth++
		case ' ', '\t', '\r':
		default:
			return 0, false
		}
	}
	return depth, true
}

// flowBlankIsParagraph says whether blank line i of the n between two blocks
// is an empty paragraph one can type in, rather than the line that separates
// paragraphs. Paragraphs are joined by one blank line, so k empty ones between
// two blocks are written as 2k+1 blank lines.
func flowBlankIsParagraph(i, n int, head, tail bool) bool {
	switch {
	case head && tail:
		return i%2 == 0
	case head:
		return i%2 == 0 && i+1 < n
	case tail:
		return i%2 == 1
	}
	return i%2 == 1 && i+1 < n
}

// appendFlowGap adds the blank lines [first, last] between two blocks. prev or
// next is nil at the ends of the document.
func (w *previewWindow) appendFlowGap(out []editorview.DocBlockCandidate, src rope.Rope, first, last int, prev, next *liveBlock) []editorview.DocBlockCandidate {
	n := last - first + 1
	if n <= 0 {
		return out
	}
	for line := first; line <= last; line++ {
		if src.LineEnd(line)-src.LineStart(line) > 256 {
			return out
		}
		if _, ok := quoteOnly(src.Line(line)); !ok {
			// Text the block parser skipped stays visible as source.
			return out
		}
	}
	// above is what the next spacer is measured from: the block before the gap
	// or the last empty paragraph in it.
	above, opened := prev, false
	for i := range n {
		line := first + i
		if flowBlankIsParagraph(i, n, prev == nil, next == nil) || softQuoteLine(src, line, prev, next, n) {
			opened = false
			q, _ := quoteOnly(src.Line(line))
			above = &liveBlock{kind: markdown.Paragraph, quote: q}
			if q > 0 {
				// An empty paragraph of a quote looks like one from the start.
				out = append(out, editorview.DocBlockCandidate{
					StartLine: line, EndLine: line, ContentHash: uint64(q) + 1,
					Flow: editorview.DocBlockFlow{InsetLeft: float32(q) * flowQuoteStep, InsetRight: flowQuoteStep - flowQuoteBar},
				})
			}
			continue
		}
		height := float32(0)
		if !opened {
			below := next
			for k := i + 1; k < n; k++ {
				if flowBlankIsParagraph(k, n, prev == nil, next == nil) {
					below = &liveBlock{kind: markdown.Paragraph}
					break
				}
			}
			switch {
			case above != nil && below != nil:
				height = flowGap(above, below)
			case above != nil:
				height = max(above.margin(), flowParagraphGap)
			}
			opened = true
		}
		out = append(out, editorview.DocBlockCandidate{
			StartLine: line, EndLine: line, ContentHash: 1,
			Flow: editorview.DocBlockFlow{Spacer: true, Height: height},
		})
	}
	return out
}

// softQuoteLine reports whether a line is the one Shift+Enter just opened at
// the end of a quoted paragraph.
func softQuoteLine(src rope.Rope, line int, prev, next *liveBlock, n int) bool {
	return n == 1 && next == nil && prev != nil && prev.quote > 0 &&
		strings.HasSuffix(strings.TrimSuffix(src.Line(line), "\r"), "> ")
}

// buildFlowCandidates lists the blocks and the room between them for the lines
// [l.first, l.last].
func (w *previewWindow) buildFlowCandidates(src rope.Rope) {
	l := w.live
	l.candidates = l.candidates[:0]
	lines := src.LineCount()
	body := w.fmLines
	at := l.lowerBound(l.first)
	if len(l.blocks) == 0 {
		l.candidates = w.appendFlowGap(l.candidates, src, body, lines-1, nil, nil)
		return
	}
	for i := at; i <= len(l.blocks); i++ {
		var prev, next *liveBlock
		from, to := body, lines-1
		if i > 0 {
			prev = &l.blocks[i-1]
			from = prev.last + 1
		}
		if i < len(l.blocks) {
			next = &l.blocks[i]
			to = next.first - 1
		}
		if from > l.last+1 {
			break
		}
		if to-from <= 4*liveMargin {
			l.candidates = w.appendFlowGap(l.candidates, src, from, to, prev, next)
		}
		if next == nil || next.hash == 0 {
			continue
		}
		before := float32(0)
		if prev == nil && from > to {
			before = max(next.margin()-flowParagraphGap, 0)
		} else if prev != nil && from > to {
			before = flowGap(prev, next)
		}
		hash := next.hash
		if next.toc {
			hash = l.tocHash(src)
		} else {
			if next.kind == markdown.Heading {
				if hs := w.liveHeadingStyleForLine(next.first); hs != (components.MarkdownHeadingStyle{}) {
					hash ^= maphash.String(l.seed, hs.Prefix+"\x00"+hs.FoldedBadge)
				}
			}
			if next.alertHead {
				// Editing the preceding line can turn a literal marker into a title.
				hash ^= 1 << 63
			}
		}
		l.candidates = append(l.candidates, editorview.DocBlockCandidate{
			StartLine: next.first, EndLine: next.last, ContentHash: hash,
			Flow: editorview.DocBlockFlow{
				Before: before, InsetLeft: next.insetLeft(), InsetRight: next.insetRight(),
			},
		})
	}
}

// linkFlowBlocks derives what a block inherits from the ones before it: the
// list a fenced block or table sits in, and the alert a quote belongs to.
func (l *liveEditor) linkFlowBlocks(src rope.Rope, from int) {
	l.linkFlowRange(src, from, len(l.blocks))
}

func (l *liveEditor) linkFlowRange(src rope.Rope, from, end int) {
	for i := max(from, 0); i < len(l.blocks); i++ {
		b := &l.blocks[i]
		was := *b
		switch b.kind {
		case markdown.Item:
			b.indent = b.level + 1
		case markdown.Paragraph:
			b.indent = b.level
			b.toc = b.first == b.last && b.quote == 0 && src.LineEnd(b.first)-src.LineStart(b.first) < 16 && isTOCMarker(src.Line(b.first))
		case markdown.Code, markdown.Table:
			b.indent = 0
			if i > 0 && l.blocks[i-1].indent > 0 && l.blocks[i-1].quote == b.quote {
				if lead := leadingColumns(src, b.first); lead >= 2 {
					b.indent = min(l.blocks[i-1].indent, max(lead/2, 1))
				}
			}
		default:
			b.indent = 0
		}
		b.alert, b.alertHead = "", false
		if b.quote > 0 {
			if i > 0 && l.blocks[i-1].quote > 0 && sameQuote(src, &l.blocks[i-1], b) {
				b.alert = l.blocks[i-1].alert
			} else if src.LineEnd(b.first)-src.LineStart(b.first) < 256 {
				b.alert, b.alertHead = parseAlertTag(strings.TrimSuffix(src.Line(b.first), "\r"))
				if b.alertHead && continuesQuote(b.first, src.Line, func(line int) bool {
					k := l.lowerBound(line)
					return k < len(l.blocks) && l.blocks[k].first <= line && l.blocks[k].kind == markdown.Code
				}) {
					b.alert, b.alertHead = "", false
				}
			}
		}
		// Only an unchanged block beyond the newly parsed range has a linked tail.
		if i >= end && was == *b && b.quote == 0 && b.indent == 0 {
			return
		}
	}
}

func leadingColumns(src rope.Rope, line int) int {
	columns := 0
	for at := src.LineStart(line); at < src.LineEnd(line); at++ {
		switch src.ByteAt(at) {
		case ' ':
			columns++
		case '\t':
			columns += 4
		default:
			return columns
		}
	}
	return columns
}

func sameQuote(src rope.Rope, prev, next *liveBlock) bool {
	if next.first-prev.last > 64 {
		return false
	}
	for line := prev.last + 1; line < next.first; line++ {
		if src.LineEnd(line)-src.LineStart(line) > 256 {
			return false
		}
		if depth, ok := quoteOnly(src.Line(line)); !ok || depth == 0 {
			return false
		}
	}
	return true
}

func (w *previewWindow) flowBlock(line int) *liveBlock {
	l := w.live
	if l == nil {
		return nil
	}
	i := l.lowerBound(line)
	if i >= len(l.blocks) || l.blocks[i].first > line {
		return nil
	}
	return &l.blocks[i]
}

func (w *previewWindow) liveCodeStyle(startLine int) components.MarkdownCodeStyle {
	opt := w.codeOptions(codeBlockKey{start: w.sourceView.TextSnapshot().LineStart(startLine)})
	style := components.MarkdownCodeStyle{
		HeaderHeight: flowCodeHeaderH,
		NoWrap:       opt.nowrap,
	}
	if opt.numbers {
		style.FirstLine = 1
	}
	return style
}

// layoutFlowBlock sets the type of one block. Indentation is the editor's, so
// every text block is laid out as a plain paragraph.
func (w *previewWindow) layoutFlowBlock(_ *gfx.Canvas, l editorview.DocBlockLayout) {
	b := &l.Doc.Blocks[0]
	style := l.Style
	bodySize := w.around.bodyFontSize()
	codeSize := w.around.codeFontSize()
	style.Size, style.LineHeight = bodySize, bodySize*1.6
	style.CodeSize, style.CodeLineHeight = codeSize, codeSize*1.6
	style.InlineCodePadX, style.InlineCodePadY = 4, 2.5
	style.CodePadX, style.CodePadY = 8, 8
	style.CellPadX, style.CellPadY = flowCellPadX, flowCellPadY
	style.ImageDescent = w.imageDescent
	if _, ok := l.Projection.(*mathBlockProjection); ok {
		layoutMathBlock(style)
		return
	}
	if align := w.htmlBlockAlign(l.StartLine); align != markdown.AlignLeft {
		style.HeadingAlign = align
		style.TextAlign = align
		style.ImageAlign = align
	}
	switch b.Kind {
	case markdown.Heading:
		t := headingType[min(max(b.Level, 1), 6)]
		size := bodySize * t.size
		style.Size = size / vivaHeadingScale
		style.LineHeight = size * t.line / vivaHeadingScale
		style.CodeSize = size
		b.Level, b.Quote = 1, 0
		if hs := w.liveHeadingStyleForLine(l.StartLine); hs != (components.MarkdownHeadingStyle{}) {
			style.HeadingBlock = func(int) components.MarkdownHeadingStyle { return hs }
		}
	case markdown.Item, markdown.Paragraph:
		if toc, ok := l.Projection.(*tocProjection); ok && !toc.editing {
			style.Size = codeSize
			style.LineHeight = style.Size * 1.6
		} else if p, ok := l.Projection.(*inlineProjection); ok && p.definition {
			style.Size = bodySize * 0.9
		}
		b.Kind, b.Level, b.Quote, b.Number = markdown.Paragraph, 0, 0, 0
		if p, ok := l.Projection.(*inlineProjection); ok && p.soleImage() {
			style.ImageAlign = markdown.AlignCenter
		}
	case markdown.Code:
		b.Quote = 0
		line := l.StartLine
		style.CodeBlock = func(int) components.MarkdownCodeStyle {
			return w.liveCodeStyle(line)
		}
	case markdown.Table:
		b.Quote = 0
		for _, cell := range l.Doc.Cells(b)[:min(b.Columns, len(l.Doc.Cells(b)))] {
			spans := l.Doc.CellSpans(cell)
			for i := range spans {
				spans[i].Style |= markdown.Bold
			}
		}
	}
}

// htmlBlockAlign reads common GitHub README alignment attributes on opening
// HTML block tags (<p align="center">, <div align="center">, <center>, <h1 align="center">).
func (w *previewWindow) htmlBlockAlign(startLine int) markdown.Align {
	if w.sourceView == nil {
		return markdown.AlignLeft
	}
	src := w.sourceView.TextSnapshot()
	if startLine < 0 || startLine >= src.LineCount() {
		return markdown.AlignLeft
	}
	line := strings.TrimSpace(strings.TrimSuffix(src.Line(startLine), "\r"))
	if !strings.HasPrefix(line, "<") {
		return markdown.AlignLeft
	}
	lower := strings.ToLower(line)
	if strings.HasPrefix(lower, "<center") {
		return markdown.AlignCenter
	}
	if strings.Contains(lower, `align="center"`) || strings.Contains(lower, `align='center'`) {
		return markdown.AlignCenter
	}
	if strings.Contains(lower, `align="right"`) || strings.Contains(lower, `align='right'`) {
		return markdown.AlignRight
	}
	return markdown.AlignLeft
}

// layoutMathBlock centers a formula, and keeps it in view under its source
// while the source is edited.
func layoutMathBlock(style *components.MarkdownStyle) {
	style.CodeBlock = func(int) components.MarkdownCodeStyle { return components.MarkdownCodeStyle{} }
	style.TextAlign = markdown.AlignCenter
	style.ImageDescent = nil
}

// flowColors are the page's own colors, all derived from the editor theme.
type flowColors struct {
	muted, border, fill, rule, ink, marker gfx.Color
}

func flowPalette(c palette) flowColors {
	return flowColors{
		muted:  c.Editor.Mix(c.Text, 0.62),
		border: c.Editor.Mix(c.Text, 0.16),
		fill:   c.Editor.Mix(c.Text, 0.035),
		rule:   c.Editor.Mix(c.Text, 0.08),
		ink:    c.Text,
		marker: c.Editor.Mix(c.Text, 0.32),
	}
}

func (w *previewWindow) lookFlowBlock(line int, look *components.MarkdownLook) {
	b := w.flowBlock(line)
	if b == nil {
		return
	}
	c := flowPalette(w.liveColors)
	look.InlineCodeFill, look.CodeFill = c.fill, c.fill
	look.Line = c.border
	look.Link = w.liveColors.Accent
	look.InlineCodeBorder, look.InlineCodeRadius, look.Radius = 1, 3, 3
	switch {
	case b.quote > 0 && b.alert == "":
		look.Text = c.muted
	case b.kind == markdown.Heading && b.level == 6:
		look.Text = c.muted
	case b.kind == markdown.Paragraph:
		if p, ok := w.sourceView.DocProjectionAt(line).(*inlineProjection); ok && p.definition {
			look.Text = c.muted
		}
	}
	switch b.kind {
	case markdown.Rule:
		look.Line = gfx.Color{}
	case markdown.Code:
		look.Line = c.rule
		look.Code = w.codeHL.palette.Colors
		look.Muted = c.marker
	}
}

func dimFlow(c gfx.Color, dimmed bool) gfx.Color {
	if dimmed {
		c.Alpha *= 0.35
	}
	return c
}

func (w *previewWindow) paintFlowBlock(canvas *gfx.Canvas, p editorview.DocBlockPaint) {
	c := flowPalette(w.liveColors)
	if !p.Over {
		w.paintQuoteBars(canvas, p, c)
	}
	if p.Spacer {
		return
	}
	b := w.flowBlock(p.StartLine)
	if b == nil {
		return
	}
	area := p.Content
	if p.Over {
		if p.View != nil && p.Doc != nil {
			w.paintFlowUnderlines(canvas, p)
			w.declareNoteHints(canvas, p)
			w.paintMissingImages(canvas, p)
			if math, ok := p.Projection.(*mathBlockProjection); ok {
				w.paintEquationNumbers(canvas, p, math)
			}
		}
		switch b.kind {
		case markdown.Table:
			w.paintTableGrid(canvas, p, dimFlow(c.border, p.Dimmed))
		case markdown.Code:
			if p.View != nil && w.liveCodeStyle(p.StartLine).FirstLine > 0 {
				if codes := p.View.Codes(); len(codes) > 0 {
					x := area.X + codes[0].Body.X - 8
					topY := area.Y + flowCodeHeaderH + 4
					canvas.Fill(gfx.Rect{X: x, Y: topY, Width: 1, Height: max(area.Bottom()-topY-6, 0)}, dimFlow(c.rule, p.Dimmed))
				}
			}
		}
		return
	}
	switch b.kind {
	case markdown.Heading:
		if b.level <= 2 {
			canvas.Fill(gfx.Rect{X: area.X, Y: area.Bottom(), Width: area.Width, Height: 1}, dimFlow(c.rule, p.Dimmed))
		}
		w.paintHeadingBadge(canvas, b, area, c)
	case markdown.Rule:
		canvas.Fill(gfx.Rect{X: area.X, Y: area.Y + area.Height/2 - 1, Width: area.Width, Height: 2}, dimFlow(c.rule, p.Dimmed))
	case markdown.Item:
		w.paintListMarker(canvas, p, b, c)
	case markdown.Table:
		w.paintTableStripes(canvas, p, c)
	}
	if b.alert != "" {
		w.paintAlertTitleIcon(canvas, p, b)
	}
}

func (w *previewWindow) paintQuoteBars(canvas *gfx.Canvas, p editorview.DocBlockPaint, c flowColors) {
	l := w.live
	i := l.lowerBound(p.StartLine)
	depth, alert := 0, ""
	shared := 0
	if p.Spacer {
		if i == 0 {
			return
		}
		prev := &l.blocks[i-1]
		if p.StartLine-prev.last > 64 {
			return
		}
		src := w.sourceView.TextSnapshot()
		q, ok := quoteOnly(src.Line(p.StartLine))
		if !ok {
			return
		}
		below := 0
		if i < len(l.blocks) {
			below = l.blocks[i].quote
		}
		if p.StartLine+1 < src.LineCount() {
			// The quote may go on with an empty paragraph.
			if d, ok := quoteOnly(src.Line(p.StartLine + 1)); ok {
				below = d
			}
		}
		depth, alert = min(q, prev.quote, below), prev.alert
	} else if i >= len(l.blocks) || l.blocks[i].first > p.StartLine {
		q, ok := quoteOnly(w.sourceView.TextSnapshot().Line(p.StartLine))
		if !ok {
			return
		}
		depth = q
		if i > 0 && sameQuote(w.sourceView.TextSnapshot(), &l.blocks[i-1], &liveBlock{first: p.StartLine}) {
			alert = l.blocks[i-1].alert
		}
		if i > 0 && l.blocks[i-1].last+1 == p.StartLine {
			shared = min(depth, l.blocks[i-1].quote)
		}
	} else {
		depth, alert = l.blocks[i].quote, l.blocks[i].alert
		if i > 0 && l.blocks[i-1].last+1 == l.blocks[i].first {
			shared = min(depth, l.blocks[i-1].quote)
		}
	}
	if depth > 0 && alert != "" {
		_, fill := alertPalette(alert, w.around.dark())
		card := gfx.Rect{X: p.Bounds.X, Y: p.Bounds.Y, Width: max(p.Bounds.Width, p.Content.Right()-p.Bounds.X), Height: p.Bounds.Height}
		canvas.Fill(card, dimFlow(fill, p.Dimmed))
	}
	for level := range depth {
		color := c.border
		if level == 0 && alert != "" {
			color, _ = alertPalette(alert, w.around.dark())
		}
		r := gfx.Rect{X: p.Bounds.X + float32(level)*flowQuoteStep, Y: p.Content.Y, Width: flowQuoteBar, Height: p.Content.Height}
		if p.Spacer || level < shared {
			r.Y, r.Height = p.Bounds.Y, p.Bounds.Height
		}
		canvas.Fill(r, dimFlow(color, p.Dimmed))
	}
}

func (w *previewWindow) paintListMarker(canvas *gfx.Canvas, p editorview.DocBlockPaint, b *liveBlock, c flowColors) {
	if b.task {
		return
	}
	ink := dimFlow(c.ink, p.Dimmed)
	area := p.Content
	lineH := w.bodyLineHeight()
	cy := area.Y + lineH/2
	if b.number > 0 || b.ordered {
		label := strconv.Itoa(b.number) + "."
		style := gfx.TextStyle{Size: w.around.bodyFontSize(), Color: ink}
		width := canvas.TextWidthStyle(label, style)
		canvas.Label(label, gfx.Rect{X: area.X - 5 - width, Y: area.Y, Width: width + 1, Height: lineH}, style)
		return
	}
	cx := area.X - flowMarkerGap
	switch b.level {
	case 0:
		canvas.Rounded(gfx.Rect{X: cx - 3, Y: cy - 3, Width: 6, Height: 6}, 3, ink)
	case 1:
		canvas.RoundedBorder(gfx.Rect{X: cx - 3, Y: cy - 3, Width: 6, Height: 6}, 3, 1, ink, gfx.Color{})
	default:
		canvas.Fill(gfx.Rect{X: cx - 2.5, Y: cy - 2.5, Width: 5, Height: 5}, ink)
	}
}

// paintHeadingBadge marks the level of the heading being edited, which has no
// visible number signs.
func (w *previewWindow) paintHeadingBadge(canvas *gfx.Canvas, b *liveBlock, area gfx.Rect, c flowColors) {
	v := w.sourceView
	if b.level < 3 || v.ReadOnly() {
		return
	}
	if w.gutter.hoverValid && w.gutter.hoverLine >= b.first && w.gutter.hoverLine <= b.last {
		return
	}
	_, caret := v.SelectionOffsets()
	if line := v.TextSnapshot().LineOf(caret); line < b.first || line > b.last {
		return
	}
	t := headingType[min(b.level, 6)]
	badgeX := area.X - 24
	if w.liveBlockFoldable(*b) {
		badgeX = area.X - 44
	}
	r := gfx.Rect{X: badgeX, Y: area.Y + (w.around.bodyFontSize()*t.size*t.line-14)/2, Width: 17, Height: 14}
	canvas.RoundedBorder(r, 2, 1, c.border, gfx.Color{})
	label := "h" + strconv.Itoa(b.level)
	style := gfx.TextStyle{Size: 9, Color: c.marker}
	width := canvas.TextWidthStyle(label, style)
	canvas.Label(label, gfx.Rect{X: r.X + (r.Width-width)/2, Y: r.Y, Width: width + 1, Height: r.Height}, style)
}

func (w *previewWindow) paintAlertTitleIcon(canvas *gfx.Canvas, p editorview.DocBlockPaint, b *liveBlock) {
	ip, ok := p.Projection.(*inlineProjection)
	if !ok || ip.alertKind == "" || ip.alertActive {
		return
	}
	accent, _ := alertPalette(b.alert, w.around.dark())
	canvas.DrawIcon(alertIcon(b.alert), gfx.Rect{X: p.Content.X, Y: p.Content.Y + (w.bodyLineHeight()-16)/2, Width: 16, Height: 16}, dimFlow(accent, p.Dimmed))
}

// flowTable is the geometry of the table a block is, relative to its content.
func (w *previewWindow) flowTable(p editorview.DocBlockPaint) (components.MarkdownTable, bool) {
	if p.View == nil {
		return components.MarkdownTable{}, false
	}
	table, ok := p.View.Table(0, w.tableGeometry)
	w.tableGeometry = table
	return table, ok
}

// paintTableGrid adds the lines Viva leaves out: it only rules rows off.
func (w *previewWindow) paintTableGrid(canvas *gfx.Canvas, p editorview.DocBlockPaint, color gfx.Color) {
	t, ok := w.flowTable(p)
	if !ok {
		return
	}
	area := p.Content
	for i, x := range t.Columns {
		if i == len(t.Columns)-1 {
			x--
		}
		canvas.Fill(gfx.Rect{X: area.X + x, Y: area.Y, Width: 1, Height: t.Bounds.Height}, color)
	}
	canvas.Fill(gfx.Rect{X: area.X, Y: area.Y, Width: t.Bounds.Width, Height: 1}, color)
}

// paintTableStripes shades every other body row.
func (w *previewWindow) paintTableStripes(canvas *gfx.Canvas, p editorview.DocBlockPaint, c flowColors) {
	t, ok := w.flowTable(p)
	if !ok {
		return
	}
	for row := 2; row+1 < len(t.Rows); row += 2 {
		canvas.Fill(gfx.Rect{X: p.Content.X, Y: p.Content.Y + t.Rows[row], Width: t.Bounds.Width, Height: t.Rows[row+1] - t.Rows[row]}, dimFlow(c.fill, p.Dimmed))
	}
}

// paintFlowUnderlines draws the line under links and <u> text.
func (w *previewWindow) paintFlowUnderlines(canvas *gfx.Canvas, p editorview.DocBlockPaint) {
	if len(p.Doc.Blocks) == 0 {
		return
	}
	b := &p.Doc.Blocks[0]
	if b.Kind == markdown.Table {
		at := 0
		for _, cell := range p.Doc.Cells(b) {
			at = w.underlineSpans(canvas, p, p.Doc.CellSpans(cell), at) + 1
		}
		return
	}
	if b.Kind != markdown.Code {
		w.underlineSpans(canvas, p, p.Doc.Spans(b), 0)
	}
}

func (w *previewWindow) underlineSpans(canvas *gfx.Canvas, p editorview.DocBlockPaint, spans []markdown.Span, at int) int {
	for _, sp := range spans {
		start := at
		at += len(sp.Text)
		if sp.Image != "" || sp.Text == "" || sp.Style&(alertStyle|syntaxStyle) != 0 || strings.HasPrefix(sp.Link, tocScheme) ||
			sp.Link == "" && sp.Style&underlineStyle == 0 {
			continue
		}
		color := w.liveColors.Text
		if ip, ok := p.Projection.(*inlineProjection); ok && ip.definition {
			color = flowPalette(w.liveColors).muted
		}
		if sp.Link != "" {
			color = w.liveColors.Accent
		}
		w.underlineRange(canvas, p.View, base.TextRange{Anchor: start, Focus: at}, sp.Text, dimFlow(color, p.Dimmed))
	}
	return at
}

// underlineRange walks a span's characters, since it can wrap over lines.
func (w *previewWindow) underlineRange(canvas *gfx.Canvas, view *components.MarkdownView, r base.TextRange, text string, color gfx.Color) {
	from, ok := view.CaretAt(r.Anchor)
	if !ok {
		return
	}
	last := from
	flush := func(to gfx.Rect) {
		if to.X > from.X {
			canvas.Fill(gfx.Rect{X: from.X, Y: from.Y + from.Height/2 + w.around.bodyFontSize()*0.52, Width: to.X - from.X, Height: 1}, color)
		}
	}
	if end, ok := view.CaretAt(r.Focus); ok && end.Y == from.Y {
		flush(end)
		return
	}
	for i := range text {
		at, ok := view.CaretAt(r.Anchor + i)
		if !ok {
			return
		}
		if at.Y != from.Y {
			flush(last)
			from = at
		}
		last = at
	}
	if end, ok := view.CaretAt(r.Focus); ok && end.Y == from.Y {
		last = end
	}
	flush(last)
}

func (w *previewWindow) bodyLineHeight() float32 { return w.around.bodyFontSize() * 1.6 }

// liveFont makes a source row, such as an empty paragraph, as tall as a line of
// body text whatever the code font's own height is.
func liveFont(canvas *gfx.Canvas, face gfx.MonoFace, bodySize float32) editorview.Font {
	f := editorview.Font{Face: face, Size: bodySize, LineSpacing: 1.5}
	if _, h := canvas.MonoCellSize(bodySize, face); h > 0 {
		f.LineSpacing = (bodySize * 1.6) / h
	}
	return f
}
