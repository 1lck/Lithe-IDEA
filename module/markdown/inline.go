package main

import (
	"slices"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Private to the module: Viva passes span styles through to DecorateSpan.
const (
	underlineStyle markdown.Style = 1 << 4
	alertStyle     markdown.Style = 1 << 5
	syntaxStyle    markdown.Style = 1 << 6
	highlightStyle markdown.Style = 1 << 7

	// Viva has no bits left. An alert title never combines with these.
	footnoteStyle = alertStyle | syntaxStyle
	keyStyle      = alertStyle | highlightStyle
	// definitionStyle is the label of a link or footnote definition.
	definitionStyle = syntaxStyle | highlightStyle
	// imageSourceStyle is an image shown as its source.
	imageSourceStyle = alertStyle | syntaxStyle | highlightStyle
)

func (w *previewWindow) alertKindForLabel(label string) string {
	for _, k := range alertKindsOrder {
		if label == alertDisplayLabel(w.lang, k) || strings.EqualFold(label, k) {
			return k
		}
	}
	return "note"
}

func (w *previewWindow) decorateInline(s markdown.Span) (components.MarkdownSpanDecoration, bool) {
	c := flowPalette(w.liveColors)
	switch {
	case s.Style&imageSourceStyle == imageSourceStyle:
		return components.MarkdownSpanDecoration{Color: c.ink, Lead: missingImageLead}, true
	case s.Style&footnoteStyle == footnoteStyle:
		return components.MarkdownSpanDecoration{Fill: c.fill, Color: c.muted, Radius: 4, PadX: 4, PadY: 1, Size: flowSupSize, Raise: flowSupRaise, NoUnderline: true}, true
	case s.Style&definitionStyle == definitionStyle:
		return components.MarkdownSpanDecoration{PadX: 5}, true
	case s.Style&keyStyle == keyStyle:
		return components.MarkdownSpanDecoration{Fill: w.liveColors.Panel, Border: c.marker, BorderWidth: 1, Radius: 3, PadX: 7, PadY: 0.5, Size: flowKeySize}, true
	case s.Style&alertStyle != 0:
		// Leave room for the icon painted in front of the title.
		accent, _ := alertPalette(w.alertKindForLabel(s.Text), w.around.dark())
		return components.MarkdownSpanDecoration{Color: accent, PadX: 21}, true
	}
	if s.Style&highlightStyle != 0 {
		fill := gfx.RGB24(0xffdf65)
		if w.around.dark() {
			fill = gfx.RGB24(0x765817)
		}
		return components.MarkdownSpanDecoration{Fill: fill, Radius: 3, PadX: 2}, true
	}
	if s.Style&syntaxStyle != 0 {
		return components.MarkdownSpanDecoration{Color: c.marker}, true
	}
	return components.MarkdownSpanDecoration{}, false
}

type inlineRunKind uint8

const (
	runInline      inlineRunKind = iota // flat run with optional open/close markers (also used by tableProjection)
	runText                             // visible body text with start == body
	runPrefix                           // heading # / trailing ## / list / task prefix
	runQuotePrefix                      // blockquote > prefix on any line of the block
	runDelim                            // paired inline delimiter belonging to a revealGroup
	runEscape                           // backslash escape pair (e.g. \*): start..body is `\`, body..end is escaped byte
	runNewline                          // intra-block newline
	runReplace                          // source shown as other text, such as an emoji name
	runBreak                            // a <br> tag: the tag, then a new line
)

type revealGroupKind uint8

const (
	groupInline revealGroupKind = iota
	groupPrefix
	groupQuote
)

type revealGroup struct {
	kind               revealGroupKind
	start, end         int
	bodyStart, bodyEnd int
	parent             int
	isLink             bool
	trailing           bool // true for trailing closing ATX heading hashes (` ##`)
}

// Each run consumes an exact slice of the original buffer. Never search for a
// label in the rendered text: a URL may contain the same label many times.
type inlineRun struct {
	start, body, end int
	span             markdown.Span
	kind             inlineRunKind
	group            int // revealGroup index, or -1
}

type inlineProjection struct {
	groups        []revealGroup
	quoteGroup    int // index of shared groupQuote, or -1
	leadPrefixGrp int // index of leading heading/list/task groupPrefix, or -1
	task, checked bool
	definition    bool   // a link or footnote definition
	note          string // the label of a footnote definition
	noteEmpty     bool
	noteHint      string // shown in place of an empty footnote
	alertKind     string
	alertLabel    string
	alertStart    int
	alertEnd      int
	alertActive   bool
	source        string
	block         markdown.Block
	runs          []inlineRun
	active        int    // active standalone run index (flat runs, escapes, inline math), -2 before first SetCaret
	activeMask    uint64 // active revealGroup bitset for group indices < 64
	activeExtra   []bool // overflow active flags when len(groups) >= 64
	compCaret     int    // block-local source offset of active IME composition, or -1
	compText      string // active IME preedit text
	compVisStart  int    // visible byte start of reserved composition space
	compVisEnd    int    // visible byte end of reserved composition space
	parts         []locatorPart
	outSpans      []markdown.Span
}

const (
	maxInlineRuns  = 512
	maxNestedDepth = 24
	maxRefDefCount = 256
	maxRefDefBytes = 16 << 10
)

var inlineASTParser = goldmark.New(
	goldmark.WithExtensions(extension.Strikethrough, extension.Linkify),
	goldmark.WithParserOptions(parser.WithInlineParsers(util.Prioritized(inlineMathParser{}, 150))),
).Parser()

// Parse math only where Goldmark expects inline content. Link destinations,
// autolinks and code are consumed by their own parsers, with no byte rewriting.
type inlineMathParser struct{}

type inlineMathNode struct {
	ast.BaseInline
	segment text.Segment
}

var kindInlineMath = ast.NewNodeKind("InlineMath")

func (*inlineMathNode) Kind() ast.NodeKind { return kindInlineMath }
func (n *inlineMathNode) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, nil, nil)
}

func (inlineMathParser) Trigger() []byte { return []byte{'$'} }

func (inlineMathParser) Parse(_ ast.Node, r text.Reader, _ parser.Context) ast.Node {
	line, seg := r.PeekLine()
	if len(line) > 1 && line[1] == '$' {
		// Consume the entire display delimiter, not just its first dollar.
		n := 2
		for n < len(line) && line[n] == '$' {
			n++
		}
		r.Advance(n)
		return ast.NewTextSegment(seg.WithStop(seg.Start + n))
	}
	end := inlineMathEnd(line)
	if end == 0 {
		return nil
	}
	r.Advance(end)
	return &inlineMathNode{segment: seg.WithStop(seg.Start + end)}
}

type strippedLine struct {
	lineStart  int // source byte offset of line start
	quoteEnd   int // source byte offset right after quote prefixes
	prefixEnd  int // source byte offset right after heading/list/task/indent prefix
	bodyEnd    int // source byte offset of body end (before trailing ATX ## / \r)
	trailEnd   int // source byte offset before \r / \n (includes trailing ATX ##)
	lineEnd    int // source byte offset of \n (or len(src))
	plainStart int // byte offset in stripped plain string
	plainEnd   int // byte offset in stripped plain string
}

// blockLines maps between block-local source bytes and the container-stripped
// plain body passed to Goldmark, preserving exact multi-line quote and list
// prefixes.
type blockLines struct {
	plain string
	lines []strippedLine
}

func (bl *blockLines) toSource(plainOff int) int {
	if len(bl.lines) == 0 {
		return 0
	}
	for _, ln := range bl.lines {
		if plainOff <= ln.plainEnd {
			return ln.prefixEnd + max(0, plainOff-ln.plainStart)
		}
	}
	last := bl.lines[len(bl.lines)-1]
	return last.bodyEnd
}

// newInlineProjection builds a lossless editable projection for a Heading,
// Paragraph, or Item block. Transformed media, raw HTML, and syntax without an
// exact byte alignment return nil and retain source editing.
func newInlineProjection(doc *markdown.Document, src string, refDefs string) *inlineProjection {
	if len(doc.Blocks) != 1 || doc.Source() != src {
		return nil
	}
	b := doc.Blocks[0]
	if b.Kind != markdown.Heading && b.Kind != markdown.Item && b.Kind != markdown.Paragraph {
		return nil
	}
	spans := doc.Spans(&b)
	if len(spans) > maxInlineRuns {
		return nil
	}
	for _, s := range spans {
		if strings.HasPrefix(s.Image, videoSlotScheme) {
			return nil
		}
	}

	p := &inlineProjection{
		source:        src,
		block:         b,
		quoteGroup:    -1,
		leadPrefixGrp: -1,
		active:        -2,
		compCaret:     -1,
		runs:          make([]inlineRun, 0, max(len(spans)+4, 8)),
	}
	bl, ok := p.stripBlockLines()
	if !ok {
		return nil
	}

	// Display math blocks (`$$...$$`) are handled by mathBlockProjection instead.
	if isDisplayMathText(bl.plain) {
		return nil
	}

	// Fast path: no inline markup characters, math delimiters, or entities.
	if p.buildDefinition(&bl, refDefs) {
		return p
	}
	if !strings.ContainsAny(bl.plain, "*_~=`[\\&<$:.@") {
		if !p.buildFlatLines(&bl) {
			return nil
		}
		p.detectAlertHeader(&bl)
		return p
	}

	if loneInlineTag(bl.plain) {
		// An opening tag on its own line is an HTML block to the parser until
		// its text follows.
		if !p.buildFlatLines(&bl) {
			return nil
		}
		return p
	}
	if !p.buildASTLines(&bl, refDefs) {
		return nil
	}
	if !p.applyInlineHighlights() {
		return nil
	}
	if len(p.runs) > maxInlineRuns {
		return nil
	}
	p.detectAlertHeader(&bl)
	return p
}

// newFlatProjection shows a paragraph's text as it is, without its quote
// markers.
func newFlatProjection(src string, quote int) *inlineProjection {
	p := &inlineProjection{
		source: src, block: markdown.Block{Kind: markdown.Paragraph, Quote: quote},
		quoteGroup: -1, leadPrefixGrp: -1, active: -2, compCaret: -1,
	}
	bl, ok := p.stripBlockLines()
	if !ok || !p.buildFlatLines(&bl) {
		return nil
	}
	return p
}

func (p *inlineProjection) detectAlertHeader(bl *blockLines) {
	if p.block.Quote <= 0 || len(bl.lines) == 0 {
		return
	}
	ln := bl.lines[0]
	if kind, ok := parseAlertTag(p.source[ln.lineStart:ln.trailEnd]); ok {
		p.alertKind = kind
		p.alertLabel = strings.ToUpper(kind)
		p.alertStart = ln.prefixEnd
		p.alertEnd = ln.bodyEnd
	}
}

func (p *inlineProjection) setAlertLabel(label string) {
	if p.alertKind != "" && label != "" {
		p.alertLabel = label
	}
}

// appendInlineCell parses one table cell byte slice [cellStart, cellEnd) of
// p.source using the unified AST/escape/highlight/math/image engine so cells
// with escaped pipes (`\|`), nested styles, images, and inline math stay
// editable in place.
func (p *inlineProjection) appendInlineCell(cellStart, cellEnd int, refDefs string) bool {
	if cellStart >= cellEnd {
		return true
	}
	cellText := p.source[cellStart:cellEnd]
	bl := blockLines{
		plain: cellText,
		lines: []strippedLine{{
			lineStart:  cellStart,
			quoteEnd:   cellStart,
			prefixEnd:  cellStart,
			bodyEnd:    cellEnd,
			trailEnd:   cellEnd,
			lineEnd:    cellEnd,
			plainStart: 0,
			plainEnd:   len(cellText),
		}},
	}
	if !strings.ContainsAny(cellText, "*_~=`[\\&<$:.@") {
		p.runs = append(p.runs, inlineRun{
			start: cellStart, body: cellStart, end: cellEnd,
			span: markdown.Span{Text: cellText},
			kind: runText, group: -1,
		})
		return len(p.runs) <= maxInlineRuns
	}
	return p.buildASTLines(&bl, refDefs)
}

// stripBlockLines extracts per-line quote, heading, list, task, and trailing
// ATX heading prefixes without modifying p.source.
func (p *inlineProjection) stripBlockLines() (blockLines, bool) {
	src := p.source
	b := p.block
	var bl blockLines
	var plain strings.Builder
	plain.Grow(len(src))

	lineIdx := 0
	for pos := 0; pos <= len(src); lineIdx++ {
		nl := strings.IndexByte(src[pos:], '\n')
		lineEnd := len(src)
		if nl >= 0 {
			lineEnd = pos + nl
		}
		rawEnd := lineEnd
		if rawEnd > pos && src[rawEnd-1] == '\r' {
			rawEnd--
		}
		cur := pos
		// Skip leading spaces/tabs before quote/block markers.
		for cur < rawEnd && (src[cur] == ' ' || src[cur] == '\t') {
			cur++
		}
		quoteStart := pos
		quoteEnd := pos
		if b.Quote > 0 {
			q := cur
			matched := 0
			for matched < b.Quote && q < rawEnd && src[q] == '>' {
				q++
				matched++
				if q < rawEnd && (src[q] == ' ' || src[q] == '\t') {
					q++
				}
				for q < rawEnd && matched < b.Quote && (src[q] == ' ' || src[q] == '\t') {
					q++
				}
			}
			if matched > 0 {
				quoteEnd = q
				cur = q
			}
		}
		prefixEnd := cur
		if lineIdx == 0 {
			switch b.Kind {
			case markdown.Heading:
				hashes := strings.Repeat("#", b.Level)
				if !strings.HasPrefix(src[cur:rawEnd], hashes) {
					return blockLines{}, false
				}
				cur += len(hashes)
				for cur < rawEnd && (src[cur] == ' ' || src[cur] == '\t') {
					cur++
				}
				prefixEnd = cur
			case markdown.Item:
				lineStr := src[cur:rawEnd]
				k := strings.IndexAny(lineStr, " \t")
				if k < 0 {
					return blockLines{}, false
				}
				cur += k
				for cur < rawEnd && (src[cur] == ' ' || src[cur] == '\t') {
					cur++
				}
				if m := taskLineRe.FindStringSubmatchIndex(src[pos:rawEnd]); m != nil {
					p.task = true
					p.checked = src[pos+m[4]] != ' '
					if pos+m[1] > cur {
						cur = pos + m[1]
					}
				}
				prefixEnd = cur
			default:
				if quoteEnd > quoteStart {
					prefixEnd = quoteEnd
				} else {
					prefixEnd = pos
				}
			}
		} else {
			if quoteEnd > quoteStart {
				prefixEnd = quoteEnd
			} else if b.Kind == markdown.Item || b.Level > 0 {
				prefixEnd = cur
			} else {
				prefixEnd = pos
			}
		}

		bodyEnd := rawEnd
		if lineIdx == 0 && b.Kind == markdown.Heading {
			bodyEnd = trimATXClosingHashes(src, prefixEnd, rawEnd)
		}

		if lineIdx > 0 {
			plain.WriteByte('\n')
		}
		pStart := plain.Len()
		plain.WriteString(src[prefixEnd:bodyEnd])
		pEnd := plain.Len()

		bl.lines = append(bl.lines, strippedLine{
			lineStart:  pos,
			quoteEnd:   quoteEnd,
			prefixEnd:  prefixEnd,
			bodyEnd:    bodyEnd,
			trailEnd:   rawEnd,
			lineEnd:    lineEnd,
			plainStart: pStart,
			plainEnd:   pEnd,
		})
		if nl < 0 {
			break
		}
		pos = lineEnd + 1
	}
	bl.plain = plain.String()
	return bl, len(bl.lines) > 0
}

// trimATXClosingHashes returns the end offset before an optional CommonMark
// closing ATX hash sequence (` ##` followed only by spaces/tabs).
func trimATXClosingHashes(src string, start, end int) int {
	i := end
	for i > start && (src[i-1] == ' ' || src[i-1] == '\t') {
		i--
	}
	hashEnd := i
	for i > start && src[i-1] == '#' {
		i--
	}
	if i == hashEnd {
		return end
	}
	// Closing hashes must be preceded by space/tab (or consume the entire heading).
	if i == start {
		return start
	}
	if src[i-1] == ' ' || src[i-1] == '\t' {
		for i > start && (src[i-1] == ' ' || src[i-1] == '\t') {
			i--
		}
		return i
	}
	return end
}

func (p *inlineProjection) ensureQuoteGroup() int {
	if p.quoteGroup < 0 {
		p.quoteGroup = len(p.groups)
		p.groups = append(p.groups, revealGroup{kind: groupQuote, start: -1, end: -1, parent: -1})
	}
	return p.quoteGroup
}

func (p *inlineProjection) emitLinePrefix(ln strippedLine, lineIdx int) {
	if ln.quoteEnd > ln.lineStart {
		qg := p.ensureQuoteGroup()
		p.runs = append(p.runs, inlineRun{
			start: ln.lineStart, body: ln.quoteEnd, end: ln.quoteEnd,
			kind: runQuotePrefix, group: qg,
		})
		if ln.prefixEnd > ln.quoteEnd {
			g := len(p.groups)
			p.groups = append(p.groups, revealGroup{
				kind: groupPrefix, start: ln.quoteEnd, end: ln.prefixEnd, parent: -1,
			})
			if lineIdx == 0 && p.leadPrefixGrp < 0 {
				p.leadPrefixGrp = g
			}
			p.runs = append(p.runs, inlineRun{
				start: ln.quoteEnd, body: ln.prefixEnd, end: ln.prefixEnd,
				kind: runPrefix, group: g,
			})
		}
		return
	}
	if ln.prefixEnd > ln.lineStart {
		g := len(p.groups)
		p.groups = append(p.groups, revealGroup{
			kind: groupPrefix, start: ln.lineStart, end: ln.prefixEnd, parent: -1,
		})
		if lineIdx == 0 && p.leadPrefixGrp < 0 {
			p.leadPrefixGrp = g
		}
		p.runs = append(p.runs, inlineRun{
			start: ln.lineStart, body: ln.prefixEnd, end: ln.prefixEnd,
			kind: runPrefix, group: g,
		})
	}
}

func (p *inlineProjection) emitLineTrail(ln strippedLine) {
	if ln.trailEnd > ln.bodyEnd {
		g := len(p.groups)
		p.groups = append(p.groups, revealGroup{
			kind: groupPrefix, start: ln.bodyEnd, end: ln.trailEnd, parent: -1, trailing: true,
		})
		p.runs = append(p.runs, inlineRun{
			start: ln.bodyEnd, body: ln.trailEnd, end: ln.trailEnd,
			kind: runPrefix, group: g,
		})
	}
}

func (p *inlineProjection) buildFlatLines(bl *blockLines) bool {
	for i, ln := range bl.lines {
		p.emitLinePrefix(ln, i)
		if ln.bodyEnd > ln.prefixEnd {
			p.runs = append(p.runs, inlineRun{
				start: ln.prefixEnd, body: ln.prefixEnd, end: ln.bodyEnd,
				span: markdown.Span{Text: p.source[ln.prefixEnd:ln.bodyEnd]},
				kind: runText, group: -1,
			})
		}
		p.emitLineTrail(ln)
		if i+1 < len(bl.lines) {
			nlAt := ln.lineEnd
			p.runs = append(p.runs, inlineRun{
				start: nlAt, body: nlAt, end: nlAt + 1,
				span: markdown.Span{Text: markdown.Newline},
				kind: runNewline, group: -1,
			})
		}
		if len(p.runs) > maxInlineRuns {
			return false
		}
	}
	return true
}

func isEscapedAt(src string, pos int) bool {
	slashes := 0
	for i := pos - 1; i >= 0 && src[i] == '\\'; i-- {
		slashes++
	}
	return slashes%2 == 1
}

func (p *inlineProjection) buildASTLines(bl *blockLines, refDefs string) bool {
	plain := bl.plain
	if plain == "" {
		return p.buildFlatLines(bl)
	}
	input := plain
	appendedRefs := false
	if refDefs != "" && strings.ContainsRune(plain, '[') && strings.ContainsRune(plain, ']') {
		input = plain + "\n\n" + refDefs
		appendedRefs = true
	}
	docNode := inlineASTParser.Parse(text.NewReader([]byte(input)))
	root := docNode.FirstChild()
	if root == nil || root.Kind() != ast.KindParagraph {
		return false
	}
	if !appendedRefs && root.NextSibling() != nil {
		return false
	}
	if appendedRefs {
		if lines := root.Lines(); lines.Len() > 0 && lines.At(lines.Len()-1).Stop > len(plain) {
			return false
		}
		for sib := root.NextSibling(); sib != nil; sib = sib.NextSibling() {
			if lines := sib.Lines(); lines.Len() > 0 && lines.At(0).Start < len(plain) {
				return false
			}
		}
	}

	lineIdx := 0
	p.emitLinePrefix(bl.lines[0], 0)
	plainAt := 0

	// Advance past a newline in plain and emit the trailing heading / newline / next line prefix.
	advanceNewline := func() bool {
		if lineIdx >= len(bl.lines) {
			return false
		}
		ln := bl.lines[lineIdx]
		// Emit any trailing spaces before the newline.
		if plainAt < ln.plainEnd {
			for plainAt < ln.plainEnd && (plain[plainAt] == ' ' || plain[plainAt] == '\t') {
				sAt := bl.toSource(plainAt)
				spaceStart := plainAt
				for plainAt < ln.plainEnd && (plain[plainAt] == ' ' || plain[plainAt] == '\t') {
					plainAt++
				}
				sEnd := bl.toSource(plainAt)
				p.runs = append(p.runs, inlineRun{
					start: sAt, body: sAt, end: sEnd,
					span: markdown.Span{Text: p.source[sAt:sEnd]},
					kind: runText, group: -1,
				})
				_ = spaceStart
			}
		}
		if plainAt != ln.plainEnd {
			return false
		}
		p.emitLineTrail(ln)
		if lineIdx+1 >= len(bl.lines) || plainAt >= len(plain) || plain[plainAt] != '\n' {
			return false
		}
		nlSrc := ln.lineEnd
		p.runs = append(p.runs, inlineRun{
			start: nlSrc, body: nlSrc, end: nlSrc + 1,
			span: markdown.Span{Text: markdown.Newline},
			kind: runNewline, group: -1,
		})
		plainAt++
		lineIdx++
		p.emitLinePrefix(bl.lines[lineIdx], lineIdx)
		return true
	}

	emitDelim := func(plainStart, plainEnd int, grp int) {
		s0, s1 := bl.toSource(plainStart), bl.toSource(plainEnd)
		p.runs = append(p.runs, inlineRun{
			start: s0, body: s1, end: s1,
			kind: runDelim, group: grp,
		})
	}

	// emitLiteral shows syntax that means nothing yet as the text it is, so the
	// rest of the block keeps its formatting while the syntax is being typed.
	emitLiteral := func(plainStart, plainEnd int, style markdown.Style, link string, grp int) {
		s0, s1 := bl.toSource(plainStart), bl.toSource(plainEnd)
		p.runs = append(p.runs, inlineRun{
			start: s0, body: s0, end: s1,
			span: markdown.Span{Text: p.source[s0:s1], Style: style, Link: link},
			kind: runText, group: grp,
		})
		plainAt = plainEnd
	}

	var walk func(ast.Node, markdown.Style, string, int, int) bool
	walk = func(parent ast.Node, style markdown.Style, link string, parentGrp int, depth int) bool {
		if depth > maxNestedDepth {
			return false
		}
		var tags []htmlTagScope
		for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
			if len(p.runs) >= maxInlineRuns {
				return false
			}
			switch v := node.(type) {
			case *ast.RawHTML:
				if v.Segments.Len() != 1 {
					return false
				}
				seg := v.Segments.At(0)
				if seg.Start != plainAt || seg.Stop > len(plain) {
					return false
				}
				tag := parseInlineTag(plain[seg.Start:seg.Stop])
				if literalTag(node, tag, len(tags) > 0 && tags[len(tags)-1].name == tag.name, plain) {
					emitLiteral(seg.Start, seg.Stop, style, link, parentGrp)
					continue
				}
				switch {
				case tag.lineBreak:
					s0, s1 := bl.toSource(seg.Start), bl.toSource(seg.Stop)
					p.runs = append(p.runs, inlineRun{start: s0, body: s0, end: s1, kind: runBreak, group: parentGrp})
				case tag.name == "" && !tag.comment:
					return false
				case tag.closing:
					n := len(tags)
					if n == 0 || tags[n-1].name != tag.name {
						return false
					}
					g := &p.groups[tags[n-1].group]
					g.bodyEnd = bl.toSource(seg.Start)
					g.end = bl.toSource(seg.Stop)
					emitDelim(seg.Start, seg.Stop, tags[n-1].group)
					style, parentGrp = tags[n-1].style, tags[n-1].parent
					tags = tags[:n-1]
				default:
					gIdx := len(p.groups)
					g := revealGroup{
						kind: groupInline, start: bl.toSource(seg.Start), bodyStart: bl.toSource(seg.Stop), parent: parentGrp,
					}
					paired := !tag.comment && closesInlineTag(node, tag.name, plain)
					if !paired {
						if !tag.comment {
							return false
						}
						g.bodyEnd, g.end = g.bodyStart, g.bodyStart
					}
					p.groups = append(p.groups, g)
					emitDelim(seg.Start, seg.Stop, gIdx)
					if paired {
						tags = append(tags, htmlTagScope{name: tag.name, group: gIdx, parent: parentGrp, style: style})
						style |= tag.style
						parentGrp = gIdx
					}
				}
				plainAt = seg.Stop
			case *ast.Text:
				segStart := v.Segment.Start
				segStop := v.Segment.Stop
				// An unmatched bracket splits plain text. Join it again so
				// shorthands such as [^1] are seen whole.
				for !v.SoftLineBreak() && !v.HardLineBreak() {
					next, ok := node.NextSibling().(*ast.Text)
					if !ok || next.Segment.Start != segStop || next.Segment.Padding != 0 {
						break
					}
					node, v, segStop = next, next, next.Segment.Stop
				}
				if segStop > len(plain) || segStart > segStop || v.Segment.Padding != 0 {
					return false
				}
				if segStart != plainAt {
					return false
				}
				if segStop > segStart {
					s0, s1 := bl.toSource(segStart), bl.toSource(segStop)
					if s1-s0 != segStop-segStart || !p.emitTextWithEscapes(s0, s1, style, link, parentGrp) {
						return false
					}
					plainAt = segStop
				}
				if v.SoftLineBreak() || v.HardLineBreak() {
					// Hard break using trailing backslash `\<newline>`.
					if v.HardLineBreak() && plainAt < len(plain) && plain[plainAt] == '\\' {
						s0, s1 := bl.toSource(plainAt), bl.toSource(plainAt+1)
						gIdx := len(p.groups)
						p.groups = append(p.groups, revealGroup{
							kind:     groupPrefix,
							start:    s0,
							end:      s1,
							parent:   parentGrp,
							trailing: true,
						})
						p.runs = append(p.runs, inlineRun{
							start: s0, body: s1, end: s1,
							kind: runDelim, group: gIdx,
						})
						plainAt++
					}
					if !advanceNewline() {
						return false
					}
				}
			case *inlineMathNode:
				seg := v.segment
				if seg.Start != plainAt || seg.Stop > len(plain) || seg.Padding != 0 {
					return false
				}
				s0, s1 := bl.toSource(seg.Start), bl.toSource(seg.Stop)
				if s1-s0 != seg.Stop-seg.Start {
					return false
				}
				raw := p.source[s0:s1]
				sp := technicalSpan("inline", raw[1:len(raw)-1], raw)
				sp.Style, sp.Link = style, link
				p.runs = append(p.runs, inlineRun{start: s0, body: s0, end: s1, span: sp, kind: runText, group: parentGrp})
				plainAt = seg.Stop
			case *ast.CodeSpan:
				bt := 0
				for plainAt+bt < len(plain) && plain[plainAt+bt] == '`' {
					bt++
				}
				if bt == 0 {
					return false
				}
				closePos := findClosingBackticks(plain, plainAt+bt, bt)
				if closePos < 0 {
					return false
				}
				rawInner := plain[plainAt+bt : closePos]
				if strings.ContainsRune(rawInner, '\n') {
					return false
				}
				bodyLo, bodyHi := plainAt+bt, closePos
				// CommonMark strips one leading and one trailing space if both
				// exist and the content is not solely spaces.
				if len(rawInner) >= 2 && rawInner[0] == ' ' && rawInner[len(rawInner)-1] == ' ' && strings.Trim(rawInner, " ") != "" {
					bodyLo++
					bodyHi--
				}
				gIdx := len(p.groups)
				p.groups = append(p.groups, revealGroup{
					kind:      groupInline,
					start:     bl.toSource(plainAt),
					end:       bl.toSource(closePos + bt),
					bodyStart: bl.toSource(bodyLo),
					bodyEnd:   bl.toSource(bodyHi),
					parent:    parentGrp,
				})
				emitDelim(plainAt, bodyLo, gIdx)
				if bodyHi > bodyLo {
					s0, s1 := bl.toSource(bodyLo), bl.toSource(bodyHi)
					if !p.emitTextWithEscapes(s0, s1, style|markdown.Mono, link, gIdx) {
						return false
					}
				}
				emitDelim(bodyHi, closePos+bt, gIdx)
				plainAt = closePos + bt
			case *ast.Emphasis:
				n := v.Level
				if n <= 0 || plainAt+n > len(plain) {
					return false
				}
				delim := plain[plainAt : plainAt+n]
				if delim[0] != '*' && delim[0] != '_' {
					return false
				}
				nextStyle := style
				if n == 2 {
					nextStyle |= markdown.Bold
				} else {
					nextStyle |= markdown.Italic
				}
				gIdx := len(p.groups)
				p.groups = append(p.groups, revealGroup{
					kind:      groupInline,
					start:     bl.toSource(plainAt),
					bodyStart: bl.toSource(plainAt + n),
					parent:    parentGrp,
				})
				emitDelim(plainAt, plainAt+n, gIdx)
				plainAt += n
				runsBefore := len(p.runs)
				if !walk(v, nextStyle, link, gIdx, depth+1) || len(p.runs) == runsBefore {
					return false
				}
				if !strings.HasPrefix(plain[plainAt:], delim) {
					return false
				}
				p.groups[gIdx].bodyEnd = bl.toSource(plainAt)
				emitDelim(plainAt, plainAt+n, gIdx)
				plainAt += n
				p.groups[gIdx].end = bl.toSource(plainAt)
			case *extast.Strikethrough:
				if !strings.HasPrefix(plain[plainAt:], "~~") {
					// Strikethrough takes two tildes. One is ordinary text.
					tilde := func() bool {
						if plainAt >= len(plain) || plain[plainAt] != '~' {
							return false
						}
						s0 := bl.toSource(plainAt)
						plainAt++
						return p.emitTextWithEscapes(s0, s0+1, style, link, parentGrp)
					}
					if !tilde() || !walk(v, style, link, parentGrp, depth+1) || !tilde() {
						return false
					}
					continue
				}
				gIdx := len(p.groups)
				p.groups = append(p.groups, revealGroup{
					kind:      groupInline,
					start:     bl.toSource(plainAt),
					bodyStart: bl.toSource(plainAt + 2),
					parent:    parentGrp,
				})
				emitDelim(plainAt, plainAt+2, gIdx)
				plainAt += 2
				runsBefore := len(p.runs)
				if !walk(v, style|markdown.Strike, link, gIdx, depth+1) || len(p.runs) == runsBefore {
					return false
				}
				if !strings.HasPrefix(plain[plainAt:], "~~") {
					return false
				}
				p.groups[gIdx].bodyEnd = bl.toSource(plainAt)
				emitDelim(plainAt, plainAt+2, gIdx)
				plainAt += 2
				p.groups[gIdx].end = bl.toSource(plainAt)
			case *ast.Link:
				if plainAt >= len(plain) || plain[plainAt] != '[' {
					return false
				}
				dest := string(v.Destination)
				if v.FirstChild() == nil || dest == "" || !isSafeRelativeHref(dest) && !isRemoteHTTPURL(dest) && !strings.HasPrefix(dest, "mailto:") && !strings.HasPrefix(dest, "#") {
					// No label or address yet, or one that must not open.
					emitLiteral(plainAt, plainAt+1, style, link, parentGrp)
					if !walk(v, style, link, parentGrp, depth+1) {
						return false
					}
					n := linkTail(plain[plainAt:])
					if n < 0 {
						return false
					}
					emitLiteral(plainAt, plainAt+n, style, link, parentGrp)
					continue
				}
				gIdx := len(p.groups)
				p.groups = append(p.groups, revealGroup{
					kind:      groupInline,
					start:     bl.toSource(plainAt),
					bodyStart: bl.toSource(plainAt + 1),
					parent:    parentGrp,
					isLink:    true,
				})
				emitDelim(plainAt, plainAt+1, gIdx)
				plainAt++
				runsBefore := len(p.runs)
				if !walk(v, style, dest, gIdx, depth+1) || len(p.runs) == runsBefore {
					return false
				}
				p.groups[gIdx].bodyEnd = bl.toSource(plainAt)
				closeLen := linkTail(plain[plainAt:])
				if closeLen < 0 {
					return false
				}
				emitDelim(plainAt, plainAt+closeLen, gIdx)
				plainAt += closeLen
				p.groups[gIdx].end = bl.toSource(plainAt)
			case *ast.Image:
				if plainAt+1 >= len(plain) || plain[plainAt] != '!' || plain[plainAt+1] != '[' {
					return false
				}
				closeBracket := findClosingBracket(plain, plainAt+2)
				if closeBracket < 0 {
					return false
				}
				imgEnd := -1
				switch {
				case strings.HasPrefix(plain[closeBracket:], "]("):
					end := linkEnd(plain[closeBracket+2:])
					if end < 0 {
						return false
					}
					imgEnd = closeBracket + 3 + end
				case strings.HasPrefix(plain[closeBracket:], "]["):
					tail := plain[closeBracket+2:]
					end := strings.IndexByte(tail, ']')
					if end < 0 || strings.ContainsAny(tail[:end], "[\n\r") {
						return false
					}
					imgEnd = closeBracket + 3 + end
				case strings.HasPrefix(plain[closeBracket:], "]") && len(v.Destination) > 0:
					imgEnd = closeBracket + 1
				default:
					return false
				}
				s0, s1 := bl.toSource(plainAt), bl.toSource(imgEnd)
				if s1-s0 != imgEnd-plainAt {
					return false
				}
				rawImg := p.source[s0:s1]
				dest := strings.TrimSpace(string(v.Destination))
				imageDest := ""
				if isRemoteHTTPURL(dest) || (isSafeRelativeHref(dest) && !strings.HasPrefix(dest, "#")) {
					imageDest = dest
				}
				// Keep raw Markdown as alternate text so broken, missing, or
				// blocked remote images always preserve editable source visibly.
				sp := markdown.Span{Text: rawImg, Image: imageDest, Style: style | markdown.Mono | imageSourceStyle, Link: link}
				p.runs = append(p.runs, inlineRun{
					start: s0, body: s0, end: s1,
					span: sp,
					kind: runText, group: parentGrp,
				})
				plainAt = imgEnd
			case *ast.AutoLink:
				if plainAt < len(plain) && plain[plainAt] != '<' {
					label := string(v.Label([]byte(input)))
					if label == "" || !strings.HasPrefix(plain[plainAt:], label) {
						return false
					}
					dest := string(v.URL([]byte(input)))
					if v.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(dest), "mailto:") {
						dest = "mailto:" + dest
					}
					s0 := bl.toSource(plainAt)
					p.runs = append(p.runs, inlineRun{
						start: s0, body: s0, end: s0 + len(label),
						span: markdown.Span{Text: label, Style: style, Link: dest},
						kind: runText, group: parentGrp,
					})
					plainAt += len(label)
					continue
				}
				if plainAt >= len(plain) || plain[plainAt] != '<' {
					return false
				}
				end := strings.IndexByte(plain[plainAt+1:], '>')
				if end <= 0 || strings.ContainsAny(plain[plainAt+1:plainAt+1+end], " \t\r\n<") {
					return false
				}
				label := plain[plainAt+1 : plainAt+1+end]
				dest := string(v.URL([]byte(input)))
				if v.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(dest), "mailto:") {
					dest = "mailto:" + dest
				}
				if !isRemoteHTTPURL(dest) && !strings.HasPrefix(strings.ToLower(dest), "mailto:") {
					return false
				}
				gIdx := len(p.groups)
				p.groups = append(p.groups, revealGroup{
					kind:      groupInline,
					start:     bl.toSource(plainAt),
					bodyStart: bl.toSource(plainAt + 1),
					bodyEnd:   bl.toSource(plainAt + 1 + end),
					end:       bl.toSource(plainAt + 2 + end),
					parent:    parentGrp,
					isLink:    true,
				})
				emitDelim(plainAt, plainAt+1, gIdx)
				s0, s1 := bl.toSource(plainAt+1), bl.toSource(plainAt+1+end)
				p.runs = append(p.runs, inlineRun{
					start: s0, body: s0, end: s1,
					span: markdown.Span{Text: label, Style: style, Link: dest},
					kind: runText, group: gIdx,
				})
				emitDelim(plainAt+1+end, plainAt+2+end, gIdx)
				plainAt += end + 2
			default:
				return false
			}
		}
		return len(tags) == 0
	}

	// An item whose first line is empty starts with its marker alone.
	for plainAt < len(plain) && plain[plainAt] == '\n' {
		if !advanceNewline() {
			return false
		}
	}
	if !walk(root, 0, "", -1, 0) {
		return false
	}
	// Consume any trailing whitespace on the last line and emit trailing ATX hashes.
	lastLine := bl.lines[lineIdx]
	if plainAt < lastLine.plainEnd {
		for plainAt < lastLine.plainEnd && (plain[plainAt] == ' ' || plain[plainAt] == '\t') {
			s0 := bl.toSource(plainAt)
			for plainAt < lastLine.plainEnd && (plain[plainAt] == ' ' || plain[plainAt] == '\t') {
				plainAt++
			}
			s1 := bl.toSource(plainAt)
			p.runs = append(p.runs, inlineRun{
				start: s0, body: s0, end: s1,
				span: markdown.Span{Text: p.source[s0:s1]},
				kind: runText, group: -1,
			})
		}
	}
	if plainAt != len(plain) || lineIdx != len(bl.lines)-1 {
		return false
	}
	p.emitLineTrail(lastLine)
	return len(p.runs) <= maxInlineRuns
}

// emitTextWithEscapes splits CommonMark backslash escapes (`\` + ASCII punctuation)
// inside [s0, s1) into runEscape entries so backslashes stay hidden when inactive
// and reveal cleanly when the caret enters them.
func (p *inlineProjection) emitTextWithEscapes(s0, s1 int, style markdown.Style, link string, group int) bool {
	cur := s0
	for i := s0; i < s1; {
		// Code preserves literal backslashes except for a table's structural pipe escape.
		if p.source[i] == '\\' && i+1 < s1 && isASCIIPunct(p.source[i+1]) &&
			(style&markdown.Mono == 0 || p.block.Kind == markdown.Table && p.source[i+1] == '|') {
			if i > cur {
				p.runs = append(p.runs, inlineRun{
					start: cur, body: cur, end: i,
					span: markdown.Span{Text: p.source[cur:i], Style: style, Link: link},
					kind: runText, group: group,
				})
			}
			p.runs = append(p.runs, inlineRun{
				start: i, body: i + 1, end: i + 2,
				span: markdown.Span{Text: p.source[i+1 : i+2], Style: style, Link: link},
				kind: runEscape, group: group,
			})
			i += 2
			cur = i
			if len(p.runs) > maxInlineRuns {
				return false
			}
			continue
		}
		if style&markdown.Mono == 0 && link == "" && (p.source[i] == ':' || p.source[i] == '[') {
			if sp, n := shorthandSpan(p.source[i:s1], style); n > 0 {
				if i > cur {
					p.runs = append(p.runs, inlineRun{
						start: cur, body: cur, end: i,
						span: markdown.Span{Text: p.source[cur:i], Style: style, Link: link},
						kind: runText, group: group,
					})
				}
				p.runs = append(p.runs, inlineRun{start: i, body: i, end: i + n, span: sp, kind: runReplace, group: group})
				i += n
				cur = i
				if len(p.runs) > maxInlineRuns {
					return false
				}
				continue
			}
		}
		i++
	}
	if cur < s1 {
		p.runs = append(p.runs, inlineRun{
			start: cur, body: cur, end: s1,
			span: markdown.Span{Text: p.source[cur:s1], Style: style, Link: link},
			kind: runText, group: group,
		})
	}
	return len(p.runs) <= maxInlineRuns
}

func findClosingBackticks[S ~string | ~[]byte](s S, from, width int) int {
	for i := from; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		start := i
		for i < len(s) && s[i] == '`' {
			i++
		}
		if i-start == width {
			return start
		}
	}
	return -1
}

// findClosingBracket finds the closing `]` of an image alt text starting at
// from (just after `![`), respecting backslash escapes, nested brackets, and
// inline code backticks.
func findClosingBracket(s string, from int) int {
	depth := 0
	for i := from; i < len(s); {
		switch s[i] {
		case '\\':
			i += 2
		case '`':
			w := 0
			for i+w < len(s) && s[i+w] == '`' {
				w++
			}
			close := findClosingBackticks(s, i+w, w)
			if close < 0 {
				i += w
			} else {
				i = close + w
			}
		case '[':
			depth++
			i++
		case ']':
			if depth == 0 {
				return i
			}
			depth--
			i++
		case '\n', '\r':
			return -1
		default:
			i++
		}
	}
	return -1
}

// isDisplayMathText reports whether trimmed plain text is a standalone display
// math block (`$$...$$`).
func isDisplayMathText(plain string) bool {
	trimmed := strings.TrimSpace(plain)
	if len(trimmed) <= 4 || !strings.HasPrefix(trimmed, "$$") || !strings.HasSuffix(trimmed, "$$") {
		return false
	}
	inner := trimmed[2 : len(trimmed)-2]
	if strings.Contains(inner, "$$") {
		return false
	}
	body := strings.TrimSpace(inner)
	return len(body) > 0 && len(body) <= maxTechnicalSource
}

// inlineMathEnd returns the byte length of a formula starting at a single
// dollar, or zero. Share the delimiter rules with split preview without
// copying Goldmark's byte slices to strings on the input path.
func inlineMathEnd[S ~string | ~[]byte](s S) int {
	if len(s) < 3 || s[1] == ' ' || s[1] == '\t' || s[1] == '\n' || s[1] == '\r' {
		return 0
	}
	for j := 1; j < len(s) && j <= maxTechnicalSource+1; {
		switch s[j] {
		case '\n', '\r':
			return 0
		case '\\':
			j += 2
		case '`':
			start := j
			for j < len(s) && s[j] == '`' {
				j++
			}
			if findClosingBackticks(s, j, j-start) >= 0 {
				return 0
			}
		case '$':
			if j == 1 || s[j-1] == ' ' || s[j-1] == '\t' ||
				(j+1 < len(s) && (s[j+1] == '$' || s[j+1] >= '0' && s[j+1] <= '9')) {
				return 0
			}
			return j + 1
		default:
			j++
		}
	}
	return 0
}

// findInlineMathRanges locates valid inline LaTeX `$...$` byte spans in plain
// outside backtick code spans. It skips `\$` escapes, `$$` runs, currency-like
// `$5` tokens, and malformed/unclosed `$` without aborting later formulas on
// the same line.
func findInlineMathRanges(plain string) []locatorSpan {
	if !strings.ContainsRune(plain, '$') {
		return nil
	}
	var ranges []locatorSpan
	for i := 0; i < len(plain); {
		switch plain[i] {
		case '\\':
			i += 2
			continue
		case '`':
			w := 0
			for i+w < len(plain) && plain[i+w] == '`' {
				w++
			}
			if close := findClosingBackticks(plain, i+w, w); close >= 0 {
				i = close + w
			} else {
				i += w
			}
			continue
		case '$':
			// Skip `$$` runs so inline scanning never splits display delimiters.
			if i+1 < len(plain) && plain[i+1] == '$' {
				for i < len(plain) && plain[i] == '$' {
					i++
				}
				continue
			}
			if n := inlineMathEnd(plain[i:]); n > 0 {
				ranges = append(ranges, locatorSpan{start: i, end: i + n})
				if len(ranges) >= maxInlineRuns/2 {
					return ranges
				}
				i += n
				continue
			}
			i++
		default:
			i++
		}
	}
	return ranges
}

// applyInlineHighlights scans non-code text runs for paired `==...==` spans,
// supporting both flat highlights (`==text==`), highlights inside formatting
// (`**==bold==**`), and highlights wrapping nested formatting (`==**bold**==`),
// while rejecting `\==` escapes, `===` runs, and whitespace-padded markers.
func (p *inlineProjection) applyInlineHighlights() bool {
	if !strings.Contains(p.source, "==") {
		return true
	}
	// Track candidate unescaped `==` positions in non-code runText slices.
	type eqPos struct {
		runIdx int
		off    int // byte offset within runs[runIdx].span.Text
		srcAt  int // byte offset in p.source
		group  int // enclosing revealGroup
	}
	openByGroup := make(map[int]eqPos)
	type hlPair struct {
		open, close eqPos
	}
	var pairs []hlPair

	for i, r := range p.runs {
		if r.kind == runNewline {
			clear(openByGroup)
			continue
		}
		if r.kind != runText || r.span.Style&markdown.Mono != 0 {
			continue
		}
		// Never strip `==` inside an autolink URL whose visible text is the URL itself.
		if r.span.Link != "" && strings.Contains(r.span.Link, r.span.Text) && strings.Contains(r.span.Text, "==") {
			continue
		}
		txt := r.span.Text
		for at := 0; at+2 <= len(txt); {
			k := strings.Index(txt[at:], "==")
			if k < 0 {
				break
			}
			pos := at + k
			at = pos + 2
			srcAt := r.body + pos
			// Reject `===` runs and backslash-escaped `\==`.
			if srcAt > 0 && p.source[srcAt-1] == '=' {
				continue
			}
			if srcAt+2 < len(p.source) && p.source[srcAt+2] == '=' {
				continue
			}
			if isEscapedAt(p.source, srcAt) {
				continue
			}
			cand := eqPos{runIdx: i, off: pos, srcAt: srcAt, group: r.group}
			if op, ok := openByGroup[cand.group]; ok {
				// Validate non-empty content without leading/trailing whitespace.
				inner := p.source[op.srcAt+2 : cand.srcAt]
				if len(inner) > 0 && strings.TrimSpace(inner) == inner {
					pairs = append(pairs, hlPair{open: op, close: cand})
					delete(openByGroup, cand.group)
					continue
				}
			}
			openByGroup[cand.group] = cand
		}
	}
	if len(pairs) == 0 {
		return true
	}

	// Rebuild runs splitting at each matched highlight delimiter.
	type splitMark struct {
		runIdx int
		off    int
		pairID int
		isOpen bool
	}
	marks := make([]splitMark, 0, len(pairs)*2)
	hlGroupIDs := make([]int, len(pairs))
	for pid, pr := range pairs {
		gIdx := len(p.groups)
		p.groups = append(p.groups, revealGroup{
			kind:      groupInline,
			start:     pr.open.srcAt,
			bodyStart: pr.open.srcAt + 2,
			bodyEnd:   pr.close.srcAt,
			end:       pr.close.srcAt + 2,
			parent:    pr.open.group,
		})
		hlGroupIDs[pid] = gIdx
		// Re-parent any nested inline groups strictly inside this highlight pair.
		for gi := range gIdx {
			g := &p.groups[gi]
			if g.kind == groupInline && g.parent == pr.open.group && g.start >= pr.open.srcAt+2 && g.end <= pr.close.srcAt {
				g.parent = gIdx
			}
		}
		marks = append(marks,
			splitMark{runIdx: pr.open.runIdx, off: pr.open.off, pairID: pid, isOpen: true},
			splitMark{runIdx: pr.close.runIdx, off: pr.close.off, pairID: pid, isOpen: false},
		)
	}
	slices.SortFunc(marks, func(a, b splitMark) int {
		if a.runIdx != b.runIdx {
			return a.runIdx - b.runIdx
		}
		return a.off - b.off
	})

	out := make([]inlineRun, 0, len(p.runs)+len(marks)*2)
	mi := 0
	var hlStack []int
	activeHL := func() int {
		if len(hlStack) == 0 {
			return -1
		}
		return hlStack[len(hlStack)-1]
	}
	for i, r := range p.runs {
		if mi >= len(marks) || marks[mi].runIdx != i {
			if hl := activeHL(); hl >= 0 && (r.kind == runText || r.kind == runEscape) {
				r.span.Style |= highlightStyle
				if r.group == p.groups[hl].parent {
					r.group = hl
				}
			}
			out = append(out, r)
			continue
		}
		txt := r.span.Text
		cur := 0
		for mi < len(marks) && marks[mi].runIdx == i {
			m := marks[mi]
			mi++
			if m.off > cur {
				seg := r
				seg.start = r.body + cur
				seg.body = r.body + cur
				seg.end = r.body + m.off
				seg.span.Text = txt[cur:m.off]
				if hl := activeHL(); hl >= 0 {
					seg.span.Style |= highlightStyle
					if seg.group == p.groups[hl].parent {
						seg.group = hl
					}
				}
				out = append(out, seg)
			}
			gID := hlGroupIDs[m.pairID]
			s0 := r.body + m.off
			out = append(out, inlineRun{
				start: s0, body: s0 + 2, end: s0 + 2,
				kind: runDelim, group: gID,
			})
			if m.isOpen {
				hlStack = append(hlStack, gID)
			} else if len(hlStack) > 0 {
				if hlStack[len(hlStack)-1] == gID {
					hlStack = hlStack[:len(hlStack)-1]
				} else if k := slices.Index(hlStack, gID); k >= 0 {
					hlStack = slices.Delete(hlStack, k, k+1)
				}
			}
			cur = m.off + 2
		}
		if cur < len(txt) {
			seg := r
			seg.start = r.body + cur
			seg.body = r.body + cur
			seg.end = r.end
			seg.span.Text = txt[cur:]
			if hl := activeHL(); hl >= 0 {
				seg.span.Style |= highlightStyle
				if seg.group == p.groups[hl].parent {
					seg.group = hl
				}
			}
			out = append(out, seg)
		}
	}
	if len(out) > maxInlineRuns {
		return false
	}
	p.runs = out
	return true
}

// The split preview has no caret projection. Reuse the same delimiter rules
// while keeping the original block offsets for synchronized scrolling.
func highlightPreview(spans []markdown.Span) []markdown.Span {
	var p inlineProjection
	for _, s := range spans {
		p.appendRun(inlineRun{span: s, end: len(s.Text)})
		if len(p.runs) > maxInlineRuns {
			return spans
		}
	}
	out := make([]markdown.Span, len(p.runs))
	for j, r := range p.runs {
		out[j] = r.span
	}
	return out
}

// appendRun is kept for tableProjection's flat inline cells and split preview
// highlight decoration, with escape and `===` boundary protection.
func (p *inlineProjection) appendRun(r inlineRun) {
	if r.start == r.body && r.span.Style == 0 && r.span.Link == "" && r.span.Image == "" {
		src := p.source
		base := r.start
		if base < 0 || base+len(r.span.Text) > len(src) {
			src = r.span.Text
			base = 0
		}
		for len(p.runs) < maxInlineRuns {
			idx := findUnescapedHighlightOpen(src, base, r.span.Text)
			if idx < 0 {
				break
			}
			closeRel := findUnescapedHighlightOpen(src, base+idx+2, r.span.Text[idx+2:])
			if closeRel < 0 {
				break
			}
			before := r.span.Text[:idx]
			text := r.span.Text[idx+2 : idx+2+closeRel]
			after := r.span.Text[idx+2+closeRel+2:]
			if text == "" || strings.TrimSpace(text) != text {
				break
			}
			at := r.start + len(before)
			if before != "" {
				p.runs = append(p.runs, inlineRun{start: r.start, body: r.start, end: at, span: markdown.Span{Text: before}, group: -1})
			}
			end := at + len(text) + 4
			p.runs = append(p.runs, inlineRun{start: at, body: at + 2, end: end, span: markdown.Span{Text: text, Style: highlightStyle}, group: -1})
			if after == "" {
				return
			}
			r.start, r.body, r.span.Text = end, end, after
			base += idx + 2 + closeRel + 2
		}
	}
	r.group = -1
	p.runs = append(p.runs, r)
}

func findUnescapedHighlightOpen(src string, base int, sub string) int {
	for at := 0; at+2 <= len(sub); {
		k := strings.Index(sub[at:], "==")
		if k < 0 {
			return -1
		}
		pos := at + k
		at = pos + 2
		srcAt := base + pos
		if srcAt > 0 && src[srcAt-1] == '=' {
			continue
		}
		if srcAt+2 < len(src) && src[srcAt+2] == '=' {
			continue
		}
		if isEscapedAt(src, srcAt) {
			continue
		}
		return pos
	}
	return -1
}

func matchInline(src string, at int, s markdown.Span) (inlineRun, bool) {
	r := inlineRun{start: at, body: at, span: s, group: -1}
	rest := src[at:]
	var marker string
	switch s.Style {
	case markdown.Bold, markdown.Italic, markdown.Bold | markdown.Italic:
		n := 0
		if s.Style&markdown.Bold != 0 {
			n += 2
		}
		if s.Style&markdown.Italic != 0 {
			n++
		}
		if len(rest) < n || (rest[0] != '*' && rest[0] != '_') {
			return r, false
		}
		marker = rest[:n]
	case markdown.Strike:
		marker = "~~"
	case markdown.Mono:
		marker = rest[:len(rest)-len(strings.TrimLeft(rest, "`"))]
	case 0:
	default:
		return r, false
	}
	if strings.HasPrefix(rest, "[") && strings.HasPrefix(rest[1:], s.Text) && strings.HasPrefix(rest[1+len(s.Text):], "](") {
		dst := at + len(s.Text) + 3
		n := linkEnd(src[dst:])
		if n < 0 {
			return r, false
		}
		r.body = at + 1
		r.end = dst + n + 1
		return r, true
	}
	if !strings.HasPrefix(rest, marker) {
		return r, false
	}
	r.body += len(marker)
	if !strings.HasPrefix(src[r.body:], s.Text) {
		return r, false
	}
	close := r.body + len(s.Text)
	if !strings.HasPrefix(src[close:], marker) {
		return r, false
	}
	r.end = close + len(marker)
	return r, true
}

// soleImage reports a block that holds one image and nothing else.
func (p *inlineProjection) soleImage() bool {
	found := false
	for i := range p.runs {
		switch r := &p.runs[i]; {
		case r.kind == runPrefix || r.kind == runQuotePrefix:
		case r.span.Image != "" && !found:
			found = true
		default:
			return false
		}
	}
	return found
}

func (p *inlineProjection) bytes() int {
	return int(unsafe.Sizeof(*p)) +
		cap(p.groups)*int(unsafe.Sizeof(revealGroup{})) +
		cap(p.runs)*int(unsafe.Sizeof(inlineRun{})) +
		cap(p.parts)*int(unsafe.Sizeof(locatorPart{})) +
		cap(p.outSpans)*int(unsafe.Sizeof(markdown.Span{})) +
		cap(p.activeExtra) +
		len(p.source)
}

func (p *inlineProjection) isGroupActive(idx int) bool {
	if idx < 0 || idx >= len(p.groups) {
		return false
	}
	if idx < 64 {
		return p.activeMask&(1<<uint(idx)) != 0
	}
	extra := idx - 64
	return extra < len(p.activeExtra) && p.activeExtra[extra]
}

func (p *inlineProjection) prefixRevealed() bool {
	return p.isGroupActive(p.leadPrefixGrp) || p.isGroupActive(p.quoteGroup) || (p.active == 0 && len(p.runs) > 0 && p.runs[0].span.Text == "")
}

func (p *inlineProjection) isRunActive(i int) bool {
	if i < 0 || i >= len(p.runs) {
		return false
	}
	r := p.runs[i]
	if r.kind == runDelim || r.kind == runPrefix || r.kind == runQuotePrefix {
		return p.isGroupActive(r.group)
	}
	return i == p.active
}

func (p *inlineProjection) updateActive(caret int) bool {
	var nextMask uint64
	var nextExtra []bool
	if len(p.groups) > 64 {
		nextExtra = make([]bool, len(p.groups)-64)
	}
	markGroup := func(idx int) {
		for idx >= 0 && idx < len(p.groups) {
			g := p.groups[idx]
			// Keep long link URLs hidden while editing inside the label so
			// paragraphs never jump or re-wrap; short marks inside links
			// (`[**bold**](url)`) still reveal their muted delimiters.
			if g.kind == groupInline && g.isLink && g.bodyEnd > g.bodyStart && caret >= g.bodyStart && caret <= g.bodyEnd {
				idx = g.parent
				continue
			}
			if idx < 64 {
				nextMask |= 1 << uint(idx)
			} else {
				nextExtra[idx-64] = true
			}
			idx = g.parent
		}
	}

	nextRun := -1
	if caret >= 0 {
		// Block markers (`# `, `> `, `- `, `- [ ] `) never show: the page already
		// shows what they mean, and SnapCaret keeps the caret out of them.
		for gi, g := range p.groups {
			if g.kind != groupPrefix {
				continue
			}
			if g.trailing {
				if caret > g.start && caret <= g.end {
					markGroup(gi)
				}
			}
		}
		// 3. Check inline groups (innermost match activates short formatting
		// delimiters in muted gray, while link URLs stay hidden and editable
		// via the stable anchored inspector popover).
		innermost := -1
		innerSpan := int(^uint(0) >> 1)
		for gi, g := range p.groups {
			if g.kind != groupInline {
				continue
			}
			if caret > g.start && caret < g.end {
				if span := g.end - g.start; span < innerSpan {
					innerSpan = span
					innermost = gi
				}
			}
		}
		if innermost >= 0 {
			markGroup(innermost)
		}
		// 4. Check standalone runs: escape pairs (`\*`), emoji replacements,
		// and flat inline runs (used by tableProjection). Images and inline
		// formulas (`r.span.Image != ""`) stay stably rendered in place so the
		// paragraph never jumps height; they are edited via the anchored inspector.
		for i, r := range p.runs {
			if caret < r.start {
				break
			}
			if r.span.Image != "" && caret > r.start && caret < r.end {
				break
			}
			if r.kind == runReplace && caret > r.start && caret < r.end {
				nextRun = i
				break
			}
			if r.kind == runEscape && caret > r.start && caret <= r.body {
				nextRun = i
				break
			}
			if r.kind == runInline && r.group < 0 && caret < r.end && r.start != r.body && (caret > r.start || r.span.Text == "") {
				if r.span.Link != "" && r.span.Text != "" && caret <= r.body+len(r.span.Text) {
					break
				}
				nextRun = i
				break
			}
		}
	}

	nextAlertActive := p.alertKind != "" && caret >= 0 && (caret >= p.alertStart && caret <= p.alertEnd || p.quoteGroup >= 0 && (p.quoteGroup < 64 && nextMask&(1<<uint(p.quoteGroup)) != 0))
	changed := p.active != nextRun || p.activeMask != nextMask || p.alertActive != nextAlertActive || !slices.Equal(p.activeExtra, nextExtra)
	if !changed {
		return false
	}
	p.active = nextRun
	p.activeMask = nextMask
	p.activeExtra = nextExtra
	p.alertActive = nextAlertActive
	return true
}

// inlineTarget describes a long-source inline element (link, image, or inline
// math) at the caret so the UI can offer a stable anchored inspector popover
// without expanding raw syntax inline.
type inlineTarget struct {
	kind  string // "link", "image", "math"
	start int    // block-local source start byte
	end   int    // block-local source end byte
	label string // link text or image alt
	dest  string // URL, image path, or LaTeX formula body
}

func (p *inlineProjection) targetAt(local int) (inlineTarget, bool) {
	if p == nil || local < 0 || local > len(p.source) {
		return inlineTarget{}, false
	}
	// Check images & inline math runs first (touching or inside).
	for _, r := range p.runs {
		if r.span.Image == "" {
			continue
		}
		if local >= r.start && local <= r.end {
			raw := p.source[r.start:r.end]
			if body, ok := strings.CutPrefix(r.span.Image, technicalScheme+"inline:"); ok {
				return inlineTarget{kind: "math", start: r.start, end: r.end, dest: body}, true
			}
			alt := ""
			if strings.HasPrefix(raw, "![") {
				if closeBracket := strings.Index(raw[2:], "]("); closeBracket >= 0 {
					alt = raw[2 : 2+closeBracket]
				}
			}
			return inlineTarget{kind: "image", start: r.start, end: r.end, label: alt, dest: r.span.Image}, true
		}
	}
	// Check link groups (caret inside label or delimiters).
	for _, g := range p.groups {
		if g.kind == groupInline && g.isLink && local >= g.start && local <= g.end {
			label := ""
			if g.bodyStart >= 0 && g.bodyEnd >= g.bodyStart && g.bodyEnd <= len(p.source) {
				label = p.source[g.bodyStart:g.bodyEnd]
			}
			dest := ""
			for _, r := range p.runs {
				if r.start >= g.start && r.end <= g.end && r.span.Link != "" {
					dest = r.span.Link
					break
				}
			}
			if dest == "" && g.bodyEnd+2 <= g.end && strings.HasPrefix(p.source[g.bodyEnd:g.end], "](") && strings.HasSuffix(p.source[g.bodyEnd:g.end], ")") {
				dest = strings.TrimSpace(p.source[g.bodyEnd+2 : g.end-1])
			}
			return inlineTarget{kind: "link", start: g.start, end: g.end, label: label, dest: dest}, true
		}
	}
	// Check flat link runs (e.g. table cells).
	for _, r := range p.runs {
		if r.span.Link != "" && !strings.HasPrefix(r.span.Link, noteScheme) && !strings.HasPrefix(r.span.Link, noteBackScheme) && local >= r.start && local <= r.end {
			return inlineTarget{kind: "link", start: r.start, end: r.end, label: r.span.Text, dest: r.span.Link}, true
		}
	}
	return inlineTarget{}, false
}

func (p *inlineProjection) SetCaret(doc *markdown.Document, caret int) bool {
	if !p.updateActive(caret) {
		return false
	}
	p.rebuildDoc(doc)
	return true
}

// SetComposition reserves inline layout space inside the rendered block while
// an IME is composing so trailing prose flows smoothly at the actual heading
// or inline font size.
func (p *inlineProjection) SetComposition(doc *markdown.Document, caret int, text string) bool {
	if text == "" {
		caret = -1
	}
	if caret == p.compCaret && text == p.compText {
		return false
	}
	p.compCaret = caret
	p.compText = text
	if caret >= 0 {
		p.updateActive(caret)
	}
	p.rebuildDoc(doc)
	return true
}

// CompositionRange returns the visible byte range reserved for active IME
// composition inside the rendered markdown.Document.
func (p *inlineProjection) CompositionRange() (int, int, bool) {
	if p.compText == "" || p.compVisEnd <= p.compVisStart {
		return 0, 0, false
	}
	return p.compVisStart, p.compVisEnd, true
}

func compositionSpacer(text string) string {
	var b strings.Builder
	b.Grow(len(text) * 3)
	for _, r := range text {
		if r >= 0x1100 {
			b.WriteString("\u2003") // em-space for CJK / wide glyphs
		} else {
			b.WriteString("\u2002") // en-space for ASCII / narrow glyphs
		}
	}
	return b.String()
}

func (p *inlineProjection) rebuildDoc(doc *markdown.Document) {
	if cap(p.parts) < len(p.runs)+4 {
		p.parts = make([]locatorPart, 0, len(p.runs)+4)
	}
	l := liveLocator{parts: p.parts[:0]}
	if cap(p.outSpans) < len(p.runs)+4 {
		p.outSpans = make([]markdown.Span, 0, len(p.runs)+4)
	}
	out := p.outSpans[:0]

	p.compVisStart, p.compVisEnd = 0, 0
	compInserted := p.compText == "" || p.compCaret < 0
	emitCompIfDue := func(srcOffset int) {
		if compInserted || p.compCaret > srcOffset {
			return
		}
		spacer := compositionSpacer(p.compText)
		p.compVisStart = l.visible
		out = l.appendSpan(out, p.compCaret, p.compCaret, markdown.Span{Text: spacer})
		p.compVisEnd = l.visible
		compInserted = true
	}

	lineHasContent := false
	lineAt := len(p.source)
	if len(p.runs) > 0 {
		lineAt = p.runs[0].start
	}
	alertEmitted := false
	for i, r := range p.runs {
		emitCompIfDue(r.start)

		if p.alertKind != "" && r.kind != runPrefix && r.kind != runQuotePrefix && r.kind != runNewline &&
			r.start >= p.alertStart && r.end <= p.alertEnd {
			if !p.alertActive {
				if !alertEmitted {
					out = l.appendSpan(out, p.alertStart, p.alertEnd, markdown.Span{Text: p.alertLabel, Style: markdown.Bold | alertStyle})
					alertEmitted = true
					lineHasContent = true
				}
				continue
			}
			// Reveal raw `[!KIND]` tag with subtle syntax highlight when editing line 0.
			sp := r.span
			sp.Style |= syntaxStyle
			if !compInserted && p.compCaret > r.body && p.compCaret < r.end {
				left := sp
				left.Text = p.source[r.body:p.compCaret]
				out = l.appendSpan(out, r.body, p.compCaret, left)
				emitCompIfDue(p.compCaret)
				right := sp
				right.Text = p.source[p.compCaret:r.end]
				out = l.appendSpan(out, p.compCaret, r.end, right)
			} else {
				out = l.appendSpan(out, r.body, r.end, sp)
			}
			lineHasContent = true
			continue
		}

		if r.span.Image != "" {
			sp := r.span
			if i == p.active {
				sp.Image, sp.Link = "", ""
				if !compInserted && p.compCaret > r.start && p.compCaret < r.end {
					left := sp
					left.Text = p.source[r.start:p.compCaret]
					out = l.appendSpan(out, r.start, p.compCaret, left)
					emitCompIfDue(p.compCaret)
					right := sp
					right.Text = p.source[p.compCaret:r.end]
					out = l.appendSpan(out, p.compCaret, r.end, right)
				} else {
					out = l.appendSpan(out, r.start, r.end, sp)
				}
				// The image stays in view under its source.
				out = l.appendPlaceholder(out, r.end, markdown.Newline)
				out = append(out, markdown.Span{Image: r.span.Image})
				lineHasContent = true
				continue
			}
			out = l.appendSpan(out, r.start, r.end, sp)
			lineHasContent = true
			continue
		}

		switch r.kind {
		case runDelim, runPrefix, runQuotePrefix:
			if p.isGroupActive(r.group) {
				if !compInserted && p.compCaret > r.start && p.compCaret < r.body {
					out = l.appendSpan(out, r.start, p.compCaret, markdown.Span{Text: p.source[r.start:p.compCaret], Style: syntaxStyle})
					emitCompIfDue(p.compCaret)
					out = l.appendSpan(out, p.compCaret, r.body, markdown.Span{Text: p.source[p.compCaret:r.body], Style: syntaxStyle})
				} else {
					out = l.appendSpan(out, r.start, r.body, markdown.Span{Text: p.source[r.start:r.body], Style: syntaxStyle})
				}
				lineHasContent = true
			} else if !lineHasContent {
				lineAt = r.end
			}
		case runEscape:
			sp := r.span
			if i == p.active {
				out = l.appendSpan(out, r.start, r.body, markdown.Span{Text: p.source[r.start:r.body], Style: syntaxStyle})
				emitCompIfDue(r.body)
				out = l.appendSpan(out, r.body, r.end, sp)
			} else {
				out = l.appendSpan(out, r.body, r.end, sp)
			}
			lineHasContent = true
		case runReplace:
			sp := r.span
			if i == p.active {
				sp = markdown.Span{Text: p.source[r.start:r.end], Style: r.span.Style &^ (alertStyle | syntaxStyle)}
			}
			out = l.appendSpan(out, r.start, r.end, sp)
			lineHasContent = true
		case runBreak:
			if i+1 < len(p.runs) && p.runs[i+1].kind == runNewline {
				// The source breaks here as well.
				out = l.appendSpan(out, r.start, r.end, markdown.Span{Text: p.source[r.start:r.end], Style: syntaxStyle})
			} else {
				out = l.appendBreak(out, p.source, r, i+1 == len(p.runs))
			}
			lineHasContent = true
		case runNewline:
			if !lineHasContent {
				out = l.appendPlaceholder(out, lineAt, "\u200b")
			}
			out = l.appendSpan(out, r.body, r.end, r.span)
			lineHasContent = false
			lineAt = r.end
		case runText:
			sp := r.span
			if !compInserted && p.compCaret > r.body && p.compCaret < r.end {
				left := sp
				left.Text = p.source[r.body:p.compCaret]
				out = l.appendSpan(out, r.body, p.compCaret, left)
				emitCompIfDue(p.compCaret)
				right := sp
				right.Text = p.source[p.compCaret:r.end]
				out = l.appendSpan(out, p.compCaret, r.end, right)
			} else {
				out = l.appendSpan(out, r.body, r.end, sp)
			}
			lineHasContent = true
		default: // runInline (legacy flat runs)
			sp := r.span
			r.span = sp
			out = l.appendInline(out, p.source, r, i == p.active)
			lineHasContent = true
		}
	}
	emitCompIfDue(len(p.source))
	if p.note != "" {
		if p.noteEmpty && p.noteHint != "" {
			l.addPlaceholder(len(p.source), len(p.noteHint))
			out = append(out, markdown.Span{Text: p.noteHint, Style: syntaxStyle})
		}
		out = l.appendPlaceholder(out, len(p.source), " ")
		l.addPlaceholder(len(p.source), len(noteBackText))
		out = append(out, markdown.Span{Text: noteBackText, Link: noteBackScheme + p.note})
	}
	if !lineHasContent && p.compText == "" {
		out = l.appendPlaceholder(out, lineAt, "\u200b")
	}
	// Ensure empty blocks still carry at least one anchor part so VisibleOffset/SourceOffset stay valid.
	if len(l.parts) == 0 {
		l.add(len(p.source), len(p.source), 0)
	}
	p.parts = l.parts
	p.outSpans = out

	doc.Reset()
	b := p.block
	if p.isGroupActive(p.quoteGroup) {
		b.Quote = 0
	}
	if p.isGroupActive(p.leadPrefixGrp) {
		if b.Kind == markdown.Item {
			b.Kind = markdown.Paragraph
		}
	}
	switch b.Kind {
	case markdown.Item:
		doc.AppendItem(b.Quote, b.Level, b.Number, out)
	case markdown.Heading:
		doc.AppendHeading(b.Quote, b.Level, out)
	default:
		doc.AppendParagraph(b.Quote, b.Level, out)
	}
}

func (l *liveLocator) appendSpan(out []markdown.Span, start, end int, s markdown.Span) []markdown.Span {
	l.add(start, end, len(s.Text))
	return append(out, s)
}

func (l *liveLocator) appendPlaceholder(out []markdown.Span, at int, text string) []markdown.Span {
	l.addPlaceholder(at, len(text))
	return append(out, markdown.Span{Text: text})
}

// appendBreak shows a <br> tag and ends the line. The place after the tag is
// the start of the next line, which needs something to hold the caret when
// nothing follows.
func (l *liveLocator) appendBreak(out []markdown.Span, src string, r inlineRun, last bool) []markdown.Span {
	l.add(r.start, r.end-1, r.end-1-r.start)
	l.add(r.end-1, r.end, 1+len(markdown.Newline))
	out = append(out, markdown.Span{Text: src[r.start:r.end], Style: syntaxStyle}, markdown.Span{Text: markdown.Newline})
	if last {
		out = l.appendPlaceholder(out, r.end, "\u200b")
	}
	return out
}

func (l *liveLocator) appendInline(out []markdown.Span, src string, r inlineRun, active bool) []markdown.Span {
	if active && r.body > r.start {
		out = l.appendSpan(out, r.start, r.body, markdown.Span{Text: src[r.start:r.body], Style: syntaxStyle})
	}
	if r.span.Text == "" {
		return out
	}
	end := r.body + len(r.span.Text)
	out = l.appendSpan(out, r.body, end, r.span)
	if active && r.end > end {
		out = l.appendSpan(out, end, r.end, markdown.Span{Text: src[end:r.end], Style: syntaxStyle})
	}
	return out
}

func (p *inlineProjection) VisibleOffset(source int) int {
	if len(p.parts) == 0 {
		return 0
	}
	// Input methods place their window at the start of what is being composed.
	if start, _, ok := p.CompositionRange(); ok && source == p.compCaret {
		return start
	}
	for _, part := range p.parts {
		if part.placeholder && source <= part.source.end {
			return part.visible.start
		}
		if part.source.start == part.source.end && source >= part.source.end {
			continue
		}
		if source <= part.source.end {
			if part.source.end-part.source.start == part.visible.end-part.visible.start {
				return part.visible.start + max(0, source-part.source.start)
			}
			if source <= part.source.start {
				return part.visible.start
			}
			return part.visible.end
		}
	}
	return p.parts[len(p.parts)-1].visible.end
}

func (p *inlineProjection) SourceOffset(visible int, upstream bool) int {
	if len(p.parts) == 0 {
		return 0
	}
	l := liveLocator{parts: p.parts, visible: p.parts[len(p.parts)-1].visible.end}
	return l.visibleToSource(visible, upstream)
}

// StepSource implements editorview.DocVisualStepper so both normal Left/Right
// and Shift+Left/Right move smoothly across hidden inline delimiters and links
// without getting stuck between paired markers (e.g. `*|*`) or walking across
// hidden link URLs byte-by-byte.
func (p *inlineProjection) StepSource(source int, dir int, extend bool) (int, bool) {
	if len(p.parts) == 0 {
		return 0, false
	}
	if dir < 0 {
		if from, ok := p.prefixBefore(source); ok {
			if from == 0 {
				return -1, true
			}
			from--
			if from > 0 && p.source[from-1] == '\r' {
				from--
			}
			return from, true
		}
	}
	if !extend {
		return p.stepCaretAcrossDelimiters(source, dir)
	}
	totalVis := p.parts[len(p.parts)-1].visible.end
	curVis := p.VisibleOffset(source)
	if dir < 0 {
		if curVis <= 0 {
			if source > 0 {
				// Step cleanly out of the block rather than getting stuck in a hidden prefix.
				return -1, true
			}
			return -1, true
		}
		// Find the part containing curVis-1 and step back one UTF-8 rune.
		for i := len(p.parts) - 1; i >= 0; i-- {
			pt := p.parts[i]
			if pt.visible.start >= curVis || pt.visible.end == pt.visible.start {
				continue
			}
			if pt.source.start == pt.source.end {
				// Zero-width synthetic part (task spacer or IME spacer): skip past it.
				curVis = pt.visible.start
				continue
			}
			if pt.source.end-pt.source.start == pt.visible.end-pt.visible.start {
				endOff := pt.source.start + min(curVis, pt.visible.end) - pt.visible.start
				if endOff > pt.source.start {
					_, sz := utf8.DecodeLastRuneInString(p.source[pt.source.start:endOff])
					next := endOff - max(sz, 1)
					if next > 0 && next < len(p.source) && p.source[next] == '\n' && p.source[next-1] == '\r' {
						next--
					}
					return next, true
				}
			}
			return pt.source.start, true
		}
		return -1, true
	}
	// dir > 0
	if curVis >= totalVis {
		return len(p.source) + 1, true
	}
	for _, pt := range p.parts {
		if pt.visible.end <= curVis || pt.visible.end == pt.visible.start {
			continue
		}
		if pt.source.start == pt.source.end {
			curVis = pt.visible.end
			continue
		}
		if pt.source.end-pt.source.start == pt.visible.end-pt.visible.start {
			startOff := pt.source.start + max(curVis-pt.visible.start, 0)
			if startOff < pt.source.end {
				_, sz := utf8.DecodeRuneInString(p.source[startOff:pt.source.end])
				return startOff + max(sz, 1), true
			}
		}
		return pt.source.end, true
	}
	return len(p.source) + 1, true
}

// stepCaretAcrossDelimiters makes plain Left/Right feel like Typora:
//   - entering a hidden inline formatting group jumps straight to its content edge
//     (revealing delimiters cleanly without stopping inside `*|*` or at the end of a URL);
//   - exiting an active non-link formatting group jumps cleanly over its closing/opening
//     delimiter run in one keystroke instead of stalling between `*|*`.
func (p *inlineProjection) stepCaretAcrossDelimiters(source int, dir int) (int, bool) {
	if dir > 0 {
		// 1. Entering one or more nested hidden inline groups at their start.
		bestBody := -1
		for gi, g := range p.groups {
			if g.kind != groupInline || p.isGroupActive(gi) || g.bodyStart <= g.start {
				continue
			}
			if source == g.start && g.bodyStart > bestBody {
				bestBody = g.bodyStart
			}
		}
		if bestBody > source {
			// Include immediately adjacent nested opening delimiters (e.g. `***x***`).
			cur := bestBody
			for changed := true; changed; {
				changed = false
				for gi, g := range p.groups {
					if g.kind == groupInline && !p.isGroupActive(gi) && g.start == cur && g.bodyStart > cur {
						cur = g.bodyStart
						changed = true
					}
				}
			}
			return cur, true
		}
		// 2. Exiting an active non-link inline group from its right content boundary.
		bestEnd := -1
		for gi, g := range p.groups {
			if g.kind != groupInline || g.isLink || !p.isGroupActive(gi) || g.end <= g.bodyEnd {
				continue
			}
			if source == g.bodyEnd && g.end > bestEnd {
				bestEnd = g.end
			}
		}
		if bestEnd > source {
			cur := bestEnd
			for changed := true; changed; {
				changed = false
				for gi, g := range p.groups {
					if g.kind == groupInline && !g.isLink && p.isGroupActive(gi) && g.bodyEnd == cur && g.end > cur {
						cur = g.end
						changed = true
					}
				}
			}
			return cur, true
		}
		return 0, false
	}
	// dir < 0
	// 1. Entering one or more nested hidden inline groups (including links) from their right edge.
	bestBody := len(p.source) + 1
	for gi, g := range p.groups {
		if g.kind != groupInline || p.isGroupActive(gi) || g.end <= g.bodyEnd {
			continue
		}
		if source == g.end && g.bodyEnd < bestBody {
			bestBody = g.bodyEnd
		}
	}
	if bestBody < source {
		cur := bestBody
		for changed := true; changed; {
			changed = false
			for gi, g := range p.groups {
				if g.kind == groupInline && !p.isGroupActive(gi) && g.end == cur && g.bodyEnd < cur {
					cur = g.bodyEnd
					changed = true
				}
			}
		}
		return cur, true
	}
	// 2. Exiting an active non-link inline group from its left content boundary.
	bestStart := len(p.source) + 1
	for gi, g := range p.groups {
		if g.kind != groupInline || g.isLink || !p.isGroupActive(gi) || g.bodyStart <= g.start {
			continue
		}
		if source == g.bodyStart && g.start < bestStart {
			bestStart = g.start
		}
	}
	if bestStart < source {
		cur := bestStart
		for changed := true; changed; {
			changed = false
			for gi, g := range p.groups {
				if g.kind == groupInline && !g.isLink && p.isGroupActive(gi) && g.bodyStart == cur && g.start < cur {
					cur = g.start
					changed = true
				}
			}
		}
		return cur, true
	}
	return 0, false
}

// BalanceSelection implements editorview.DocSelectionBalancer so intra-block
// forward and reverse mouse drags across hidden delimiters never select half
// of a paired marker (such as `bb**` without the opening `**`).
func (p *inlineProjection) BalanceSelection(anchor, focus int) (int, int) {
	reverse := focus < anchor
	lo, hi := anchor, focus
	if reverse {
		lo, hi = focus, anchor
	}
	changed := true
	for changed {
		changed = false
		for gi, g := range p.groups {
			if g.kind != groupInline || p.isGroupActive(gi) {
				continue
			}
			// Reverse drag from past closing delimiter stopping right after opening delimiter.
			if lo == g.bodyStart && hi >= g.end && g.start < lo {
				lo = g.start
				changed = true
			}
			// Forward drag from before opening delimiter stopping right before closing delimiter.
			if lo <= g.start && hi == g.bodyEnd && g.end > hi {
				hi = g.end
				changed = true
			}
		}
	}
	if reverse {
		return hi, lo
	}
	return lo, hi
}

// expandDeletedLink returns an expanded deletion range when [start, end) covers
// the entire visible label of one or more hidden links, preventing empty shells
// like `[](https://example.org)` after Backspace/Delete.
func (p *inlineProjection) expandDeletedLink(start, end int) (int, int, bool) {
	if start >= end {
		return start, end, false
	}
	lo, hi := start, end
	for gi, g := range p.groups {
		if !g.isLink || p.isGroupActive(gi) {
			continue
		}
		if lo <= g.bodyStart && hi >= g.bodyEnd {
			lo = min(lo, g.start)
			hi = max(hi, g.end)
		}
	}
	return lo, hi, lo != start || hi != end
}

func isLinkRefDefCandidate(s string) bool {
	for line := range strings.SplitSeq(s, "\n") {
		trimmed := strings.TrimLeft(strings.TrimSuffix(line, "\r"), " \t")
		if len(trimmed) > 3 && trimmed[0] == '[' && strings.Contains(trimmed, "]:") {
			return true
		}
	}
	return false
}

// collectLinkRefDefs extracts bounded top-level Markdown link reference
// definitions (`[label]: destination`) outside fenced code blocks so single-block
// live projections preserve link styling for `[text][label]` references.
// The returned line numbers include the front matter offset.
func collectLinkRefDefs(src string, body int) (string, []int) {
	if !strings.Contains(src, "]:") {
		return "", nil
	}
	var b strings.Builder
	var lines []int
	lineNo := body - 1
	var fence byte
	fenceLen := 0
	for line := range strings.SplitSeq(src, "\n") {
		lineNo++
		raw := strings.TrimSuffix(line, "\r")
		if ch, n, rest, quoted, ok := parseFenceLine(raw); ok && !quoted {
			if fence == 0 {
				if ch != '`' || strings.IndexByte(rest, '`') < 0 {
					fence, fenceLen = ch, n
				}
				continue
			}
			if ch == fence && n >= fenceLen && strings.TrimSpace(rest) == "" {
				fence, fenceLen = 0, 0
			}
			continue
		}
		if fence != 0 {
			continue
		}
		trimmed := strings.TrimLeft(raw, " ")
		if len(raw)-len(trimmed) > 3 || len(trimmed) < 4 || trimmed[0] != '[' {
			continue
		}
		closeIdx := strings.Index(trimmed, "]:")
		if closeIdx <= 1 || strings.ContainsRune(trimmed[1:closeIdx], '[') {
			continue
		}
		dest := strings.TrimSpace(trimmed[closeIdx+2:])
		if dest == "" {
			continue
		}
		if len(lines) >= maxRefDefCount || b.Len()+len(raw)+1 > maxRefDefBytes {
			break
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(raw)
		lines = append(lines, lineNo)
	}
	return b.String(), lines
}
