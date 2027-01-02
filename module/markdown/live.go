// Local reparse adapted from MarkStack internal/markdownedit/reparse.go.
// Copyright 2026 MarkStack Contributors. Apache-2.0, see LICENSE.markstack.
// Lithe indexes Viva blocks by line and reads fragments from the editor rope.

package main

import (
	"hash/maphash"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdownhtml"
	"github.com/vivaui/viva/markdown"
)

const (
	maxLiveBytes      = 2 << 20
	maxLiveLines      = 50000
	maxLiveBlockBytes = 32 << 10
	liveMargin        = 48
)

// Only line ranges and fingerprints survive outside the editor layout cache.
type liveBlock struct {
	first, last       int
	kind              markdown.Kind
	level             int
	quote             int
	number            int
	indent            int // list levels the block is indented by
	ordered           bool
	task              bool
	toc               bool
	definition        bool // one link or footnote definition
	literal           bool // a marker without its space, still plain text
	alertHead         bool // only the opening paragraph replaces its marker with a title
	html              bool
	structure         bool
	hasImage          bool
	align             markdown.Align
	containers        string
	alert             string
	hash              uint64
	quoted, underline bool
}

type liveEditor struct {
	seed        maphash.Seed
	blocks      []liveBlock
	units       []sourceUnit
	headings    int
	refDefs     string
	refLines    []int
	fragment    markdown.Document
	candidates  []editorview.DocBlockCandidate
	first, last int
	installed   bool
}

var bareMarkerRe = regexp.MustCompile(`^(?:#{1,6}|[-+*]|[0-9]{1,9}[.)])$`)

// The editor rope is authoritative until another view needs a full snapshot.
func (w *previewWindow) draftText() string {
	if w.previewDirty {
		return w.sourceView.TextSnapshot().String()
	}
	return w.rawSource
}

func (w *previewWindow) syncPreview() {
	w.cancelSplitRebuild()
	if w.previewDirty {
		w.setSource(w.draftText())
	}
}

func (w *previewWindow) matchesDraft(text string) bool {
	if !w.previewDirty {
		return w.rawSource == text
	}
	src := w.sourceView.TextSnapshot()
	if src.Len() != len(text) {
		return false
	}
	src.Chunks(0, src.Len(), func(chunk string) bool {
		if !strings.HasPrefix(text, chunk) {
			return false
		}
		text = text[len(chunk):]
		return true
	})
	return text == ""
}

func (w *previewWindow) liveTooLarge() bool {
	if w.sourceView == nil {
		return len(w.rawSource) > maxLiveBytes || len(w.lineStarts)+w.fmLines > maxLiveLines
	}
	src := w.sourceView.TextSnapshot()
	return src.Len() > maxLiveBytes || src.LineCount() > maxLiveLines
}

func (w *previewWindow) stopLiveEditing() {
	if w.live == nil {
		return
	}
	v := w.sourceView
	first, _, visible := v.VisibleLineRange()
	y := v.LineTop(first)
	v.ClearDocBlocks()
	if visible {
		x, scroll := v.ScrollOffset()
		v.SetScrollOffset(x, scroll+v.LineTop(first)-y)
	}
	v.SetDocBlockCallbacks(editorview.DocBlockCallbacks{})
	v.SetDocRenderDefault(false)
	v.SetWrap(false)
	v.UnfoldAll()
	v.SetFoldRanges(nil)
	v.SetFocusRangeFunc(nil)
	prefs := w.m.settings.get()
	v.SetPresentation(editorview.Presentation{
		FocusMode:      prefs.FocusMode,
		TypewriterMode: prefs.TypewriterMode,
	})
	w.live = nil
}

// The initial insertion point belongs before the first visible word, after
// any structural prefix. Home and Left can still reach the source markers.
func (w *previewWindow) placeBodyCaret(v *editorview.View, line int) {
	src := v.TextSnapshot()
	at := src.LineStart(line)
	if line == 0 && w.fmLines == 0 {
		at += w.fmOffset
	}
	// Opening a README at the start of a raw HTML image block would
	// immediately expand it to source. Use its following blank line instead.
	if len(w.parsed.Blocks) > 0 {
		b := &w.parsed.Blocks[0]
		if b.Kind == markdown.Paragraph && b.Start == at-w.fmOffset && b.End-b.Start <= maxLiveBlockBytes && htmlImgAttrRe.MatchString(w.source[b.Start:b.End]) {
			next := w.fileLine(lineOfOffset(w.lineStarts, b.End)) + 1
			if next < src.LineCount() && src.LineStart(next) == src.LineEnd(next) {
				at = src.LineStart(next)
				v.SetSelection(at, at)
				return
			}
		}
	}
	if len(w.parsed.Blocks) > 0 && w.parsed.Blocks[0].Kind == markdown.Table && w.parsed.Blocks[0].Start == at-w.fmOffset {
		b := w.parsed.Blocks[0]
		if cells := tableRanges(w.parsed.Source()[b.Start:b.End], b.Columns); len(cells) > 0 {
			at += cells[0].start
			v.SetSelection(at, at)
			return
		}
	}
	if src.LineEnd(line)-at <= maxLiveBlockBytes {
		text, _ := src.Substring(at, src.LineEnd(line))
		prefix := stripBlockRe.FindString(text)
		at += len(prefix)
	}
	v.SetSelection(at, at)
}

func (w *previewWindow) collapseFrontMatterInLive(v *editorview.View) {
	v.SetFoldRanges(nil)
	if w.frontMatter == nil || w.fmLines < 2 {
		v.SetHiddenPrefixLines(0)
		return
	}
	src := v.TextSnapshot()
	if w.fmLines >= src.LineCount() {
		v.SetHiddenPrefixLines(0)
		return
	}
	if a, b := v.Selection(); a == 0 && b == 0 {
		bodyLine := w.fmLines
		for bodyLine < src.LineCount()-1 && strings.TrimSpace(src.Line(bodyLine)) == "" {
			bodyLine++
		}
		w.placeBodyCaret(v, bodyLine)
	}
	v.SetHiddenPrefixLines(w.fmLines)
}

func (w *previewWindow) liveContentMargins(paneWidth float32) (padLeft, padRight float32) {
	layout := resolveLayout(w.m.settings.get(), float64(paneWidth), float64(previewPadding), 0, "")
	padLeft = float32(layout.OffsetX) + previewPadding
	padRight = float32(layout.OffsetX) + previewPadding
	if paneWidth >= 420 && padLeft < blockGutterReserve {
		padLeft = blockGutterReserve
	}
	return padLeft, padRight
}

func (w *previewWindow) prepareLiveEditing(v *editorview.View) {
	if w.liveTooLarge() {
		return
	}
	if w.live == nil {
		w.syncPreview()
		l := &liveEditor{seed: maphash.MakeSeed()}
		l.blocks = l.indexDocument(w)
		l.linkFlowBlocks(v.TextSnapshot(), 0)
		l.headings = countLiveHeadings(l.blocks)
		l.refDefs, l.refLines = collectLinkRefDefs(w.parsed.Source(), w.fmLines)
		w.live = l
		v.SetWrap(true)
		v.SetDocRenderDefault(true)
		v.SetDocBlockCallbacks(editorview.DocBlockCallbacks{
			DecorateSpan:              w.decorateInline,
			Inline:                    true,
			Flow:                      true,
			FillTables:                true,
			LayoutBlock:               w.layoutFlowBlock,
			LookBlock:                 w.lookFlowBlock,
			PaintBlock:                w.paintFlowBlock,
			LinkClickRequiresModifier: true,
			RequestParse:              w.parseLiveBlock,
			SourceOffset:              liveSourceOffset,
			OnLinkClick: func(dest string, _ uint64) {
				if !w.followTOC(dest) && !w.followNote(dest) {
					w.followLink(dest)
				}
			},
			PlainClickLink: func(dest string) bool {
				return strings.HasPrefix(dest, tocScheme) || strings.HasPrefix(dest, noteBackScheme)
			},
			HighlightCode: w.highlightPreviewCodeLine,
			Image:         w.previewImage,
		})
		v.SetFocusRangeFunc(w.liveFocusRange)
		w.collapseFrontMatterInLive(v)
	}
	prefs := w.m.settings.get()
	padLeft, padRight := w.liveContentMargins(w.sourceArea.Width)
	v.SetPresentation(editorview.Presentation{
		HideLineNumbers: !w.showSourceLineNumbers(),
		FocusMode:       prefs.FocusMode,
		TypewriterMode:  prefs.TypewriterMode,
		ContentPadLeft:  padLeft,
		ContentPadRight: padRight,
		// Typora's page margins. A short pane keeps them too.
		ContentPadTop:    flowPadTop + w.flowFrontMatterHeight(),
		ContentPadBottom: flowPadBottom,
	})
	w.syncCodeHighlights()
	w.codeHL.palette.Use(w.liveColors.Dark, nil)
	l := w.live
	first, last, ok := v.VisibleLineRange()
	if !ok {
		first, last = 0, liveMargin
	}
	if l.installed && first >= l.first && last <= l.last {
		return
	}
	l.first, l.last = first-liveMargin, last+liveMargin
	w.buildFlowCandidates(v.TextSnapshot())
	v.SetDocBlockCandidates(1, v.Revision(), l.candidates)
	l.installed = true
}

func (w *previewWindow) parseLiveBlock(gen uint64, rev int, id uint64, first, last int, hash uint64, _, _ string) {
	v := w.sourceView
	src := v.TextSnapshot()
	text, _ := src.Substring(src.LineStart(first), src.LineEnd(last))
	if first == 0 {
		text = strings.TrimPrefix(text, utf8BOM)
	}
	var doc markdown.Document
	quoted, quoteLine := quoteOnly(text)
	b := w.flowBlock(first)
	if quoteLine && quoted > 0 || b != nil && b.literal {
		projection := newFlatProjection(text, quoted)
		if projection == nil {
			return
		}
		projection.SetCaret(&doc, -1)
		v.InstallPreparedDocBlock(editorview.PreparedDocBlock{
			DocGeneration: gen, Revision: rev, BlockID: id, ContentHash: hash, Doc: doc,
			Projection: projection, EstimatedIRBytes: projection.bytes() + doc.AllocatedBytes(),
		})
		return
	}
	_, _, _, _, fenced := parseFenceLine(text)
	refDefs := w.live.refDefs
	// Simple inline tags stay editable in place. Other HTML needs the whole
	// block rewritten, which has no exact mapping to the source.
	inline := false
	wiki := strings.Contains(text, "![[")
	if !fenced && (strings.ContainsRune(text, '<') || wiki && !containsVideoSyntax(text)) {
		doc.Parse(text)
		inline = newInlineProjection(&doc, text, refDefs) != nil || newTableProjection(&doc, text, refDefs) != nil
	}
	if !fenced && !inline && (strings.ContainsRune(text, '<') || wiki || containsVideoSyntax(text)) {
		processed := preprocessRichMarkdown(text)
		var rawDoc markdown.Document
		markdownhtml.Parse(&rawDoc, processed)
		w.restoreWorkspaceLinks(&rawDoc, processed)
		applyStudioHTML(&doc, &rawDoc, processed)
	} else {
		doc.Parse(text)
		// The isolated block must keep the same quote depth as the index.
		if w.correctedFences != nil && b != nil && b.kind == markdown.Code && b.quote > 0 &&
			len(doc.Blocks) > 0 && doc.Blocks[0].Kind == markdown.Code {
			var body strings.Builder
			if readQuotedFence(strings.Lines(text), b.quote, &body) == len(text) {
				doc.Blocks = doc.Blocks[:1]
				doc.Blocks[0].Text = body.String()
				doc.Blocks[0].End = len(text)
			}
		}
		w.restoreWorkspaceLinks(&doc, text)
	}
	if b != nil && b.alertHead && len(doc.Blocks) > 0 {
		w.formatAlertTitle(doc.Spans(&doc.Blocks[0]), b.alert)
	}
	// Parsing a single item out of its list loses its parent's indentation.
	if b != nil && len(doc.Blocks) == 1 && doc.Blocks[0].Kind == b.kind {
		doc.Blocks[0].Level = b.level
	}
	prepared := editorview.PreparedDocBlock{
		DocGeneration: gen, Revision: rev, BlockID: id, ContentHash: hash, Doc: doc,
	}
	if isTOCMarker(text) {
		toc := newTOCProjection(&prepared.Doc, text, w.live.tocEntries(src))
		prepared.Projection = toc
		prepared.EstimatedIRBytes = 2 * prepared.Doc.AllocatedBytes()
		v.InstallPreparedDocBlock(prepared)
		return
	}
	projection := newInlineProjection(&doc, text, refDefs)
	if projection != nil {
		if b == nil || !b.alertHead {
			projection.alertKind = ""
		} else {
			projection.setAlertLabel(alertDisplayLabel(w.lang, projection.alertKind))
		}
		projection.noteHint = tr(w.lang, "footnote.hint")
		projection.SetCaret(&prepared.Doc, -1)
		prepared.Projection = projection
		prepared.EstimatedIRBytes = projection.bytes() + prepared.Doc.AllocatedBytes()
	} else if mathBlock := newMathBlockProjection(&prepared.Doc, text); mathBlock != nil {
		prepared.Projection = mathBlock
		prepared.EstimatedIRBytes = mathBlock.bytes() + prepared.Doc.AllocatedBytes()
	} else if technicalBlocks(&prepared.Doc, text, false) {
		v.InstallPreparedDocBlock(prepared)
		return
	} else if code := newFenceProjection(&doc, text); code != nil {
		w.scheduleCodeHighlight(code.info, code.body)
		prepared.Projection = code
		prepared.EstimatedIRBytes = code.bytes() + prepared.Doc.AllocatedBytes()
	} else if table := newTableProjection(&prepared.Doc, text, refDefs); table != nil {
		prepared.Projection = table
		prepared.EstimatedIRBytes = table.bytes() + prepared.Doc.AllocatedBytes()
	} else if len(doc.Blocks) == 1 && doc.Blocks[0].Kind == markdown.Item {
		// Even when complex markup needs source editing, strip the raw
		// checkbox marker. The interactive checkbox overlay draws it.
		spans := doc.Spans(&doc.Blocks[0])
		if m := taskLineRe.FindStringSubmatchIndex(text); m != nil && len(spans) > 0 && strings.HasPrefix(spans[0].Text, text[m[3]:m[5]+1]) {
			spans[0].Text = strings.TrimLeft(spans[0].Text[3:], " \t")
		}
	}
	v.InstallPreparedDocBlock(prepared)
}

func (l *liveEditor) lowerBound(line int) int {
	return sort.Search(len(l.blocks), func(i int) bool { return l.blocks[i].last >= line })
}

func (w *previewWindow) liveFocusRange(selStartLine, selEndLine int) (int, int, bool) {
	l := w.live
	if l == nil || len(l.blocks) == 0 {
		return 0, 0, false
	}
	// Keep selected separator lines without expanding across a blank edge
	// into the adjacent unselected block.
	first, last := selStartLine, selEndLine
	if i := l.lowerBound(first); i < len(l.blocks) && l.blocks[i].first <= first {
		first = l.blocks[i].first
	}
	if i := l.lowerBound(last); i < len(l.blocks) && l.blocks[i].first <= last {
		last = l.blocks[i].last
	}
	return first, last, true
}

func countLiveHeadings(blocks []liveBlock) int {
	count := 0
	for _, b := range blocks {
		if b.kind == markdown.Heading {
			count++
		}
	}
	return count
}

func (l *liveEditor) indexDocument(w *previewWindow) []liveBlock {
	if w.correctedFences == nil {
		return l.index(&w.parsed, w.lineStarts, w.fmLines)
	}
	var doc markdown.Document
	parseAroundQuotedFences(&doc, w.source, w.lineStarts, w.correctedFences)
	// Fingerprint the actual code, including the quote markers.
	return l.indexSource(&doc, w.source, w.lineStarts, w.fmLines)
}

func (l *liveEditor) index(doc *markdown.Document, starts []int, base int) []liveBlock {
	return l.indexSource(doc, doc.Source(), starts, base)
}

func (l *liveEditor) indexSource(doc *markdown.Document, source string, starts []int, base int) []liveBlock {
	blocks := make([]liveBlock, 0, len(doc.Blocks))
	for i, b := range doc.Blocks {
		if b.Kind == markdown.Paragraph && b.Quote == 0 {
			if l.indexDefinitions(&blocks, doc.Source()[b.Start:b.End], base+lineOfOffset(starts, b.Start)) {
				continue
			}
		}
		block := liveBlock{
			first: base + lineOfOffset(starts, b.Start),
			last:  base + lineOfOffset(starts, b.End),
			kind:  b.Kind, level: b.Level, quote: b.Quote, number: b.Number,
		}
		if b.Kind == markdown.Item {
			line, _, _ := strings.Cut(doc.Source()[b.Start:b.End], "\n")
			block.task = taskLineRe.MatchString(strings.TrimSuffix(line, "\r"))
			block.ordered = b.Number > 0 || orderedItemRe.MatchString(line)
		}
		raw := doc.Source()[b.Start:b.End]
		block.quoted = b.Quote > 0
		block.underline = b.Kind == markdown.Rule && setextLevel(raw) == 2
		if b.End-b.Start <= maxLiveBlockBytes {
			text := source[b.Start:b.End]
			block.hasImage = strings.Contains(text, "![") || strings.Contains(text, "<") && htmlImgAttrRe.MatchString(text)
			block.hash = maphash.String(l.seed, text) ^ uint64(b.Level)
			if b.Kind == markdown.Paragraph && b.Quote == 0 {
				text = strings.TrimSpace(text)
				if strings.HasPrefix(text, "<") {
					block.html = true
					block.structure = structureOnly.MatchString(text) || htmlAnchor(text) != ""
				}
			}
		}
		if l.bareMarker(doc, starts, i) {
			block.kind, block.level, block.number = markdown.Paragraph, 0, 0
			block.ordered, block.task, block.literal = false, false, true
			block.hash ^= 1
		}
		blocks = append(blocks, block)
	}
	return blocks
}

// bareMarker reports whether block i is only a heading or list marker, before
// the space that makes it one. CommonMark already takes `#` and `-` for an
// empty heading and item, which would restyle the line halfway through typing
// `**bold**`, `#tag` or `1.5`. Next to other items it is an empty item.
func (l *liveEditor) bareMarker(doc *markdown.Document, starts []int, i int) bool {
	b := &doc.Blocks[i]
	if b.Kind != markdown.Heading && b.Kind != markdown.Item || b.Quote > 0 || b.Level > 0 && b.Kind == markdown.Item || b.End-b.Start > 16 {
		return false
	}
	if !bareMarkerRe.MatchString(strings.TrimRight(doc.Source()[b.Start:b.End], "\r\n")) {
		return false
	}
	if b.Kind == markdown.Heading {
		return true
	}
	line := lineOfOffset(starts, b.Start)
	if i > 0 && doc.Blocks[i-1].Kind == markdown.Item && lineOfOffset(starts, doc.Blocks[i-1].End) >= line-1 {
		return false
	}
	return i+1 == len(doc.Blocks) || doc.Blocks[i+1].Kind != markdown.Item || lineOfOffset(starts, doc.Blocks[i+1].Start) > line+1
}

// indexDefinitions gives each line of a run of link and footnote definitions a
// block of its own.
func (l *liveEditor) indexDefinitions(blocks *[]liveBlock, text string, line int) bool {
	text = strings.TrimRight(text, "\r\n")
	if !strings.HasPrefix(strings.TrimLeft(text, " "), "[") || len(text) > maxLiveBlockBytes {
		return false
	}
	for s := range strings.SplitSeq(text, "\n") {
		if !isDefinition(strings.TrimSuffix(s, "\r")) {
			return false
		}
	}
	for s := range strings.SplitSeq(text, "\n") {
		*blocks = append(*blocks, liveBlock{
			first: line, last: line, kind: markdown.Paragraph, definition: true, hash: maphash.String(l.seed, s),
		})
		line++
	}
	return true
}

func (w *previewWindow) liveEdited(edit editorview.Edit) {
	w.technical.trimOnEdit()
	w.codeHL.trimOnEdit()
	if w.live == nil {
		return
	}
	if w.liveTooLarge() {
		w.stopLiveEditing()
		return
	}
	if !w.live.reparse(w.sourceView.TextSnapshot(), edit, w.fmLines) {
		// A changed fence, front matter delimiter, or link reference definition
		// can reinterpret the tail. Re-index in place without tearing down live
		// mode so unchanged blocks keep their layouts and never flash raw source.
		w.rebuildLiveIndex()
	}
}

func (w *previewWindow) rebuildLiveIndex() {
	l := w.live
	if l == nil || w.sourceView == nil {
		return
	}
	prevFM := w.fmLines
	w.syncPreview()
	l.blocks = l.indexDocument(w)
	l.linkFlowBlocks(w.sourceView.TextSnapshot(), 0)
	l.headings = countLiveHeadings(l.blocks)
	l.refDefs, l.refLines = collectLinkRefDefs(w.parsed.Source(), w.fmLines)
	l.installed = false
	if prevFM != w.fmLines {
		if w.frontMatter == nil || w.fmLines < 2 {
			w.sourceView.SetHiddenPrefixLines(0)
		} else if w.sourceView.HiddenPrefixLines() > 0 {
			w.sourceView.SetHiddenPrefixLines(w.fmLines)
		}
	}
}

// Reparse complete neighbors so Enter, Backspace, table separators and list
// markers can split or join paragraphs. Only a line count change moves the tail.
func (l *liveEditor) reparse(src rope.Rope, edit editorview.Edit, body int) bool {
	first := edit.StartLine
	last := first + strings.Count(edit.Text, "\n")
	delta := last - edit.EndLine
	if first < body {
		return false
	}
	// A deleted definition no longer has a marker in the new text. Its
	// references may be in distant blocks, outside the local reparse.
	ref := sort.SearchInts(l.refLines, first)
	if ref < len(l.refLines) && l.refLines[ref] <= edit.EndLine {
		return false
	}
	lo := l.lowerBound(first)
	// Restoring a missing prefix can extend a quoted fence that previously
	// stopped just before the edit. The fragment below skips that fence.
	if lo > 0 && l.blocks[lo-1].last == first-1 {
		prev := l.blocks[lo-1]
		if prev.kind == markdown.Code && prev.quote > 0 &&
			(lo == len(l.blocks) || l.blocks[lo].first > first || l.blocks[lo].quote < prev.quote) {
			if _, depth := stripBlockquotePrefixes(src.Line(first)); depth >= prev.quote {
				return false
			}
		}
	}
	hi := lo
	for hi < len(l.blocks) && l.blocks[hi].first <= edit.EndLine {
		b := l.blocks[hi]
		if b.kind == markdown.Code {
			if first <= b.first || edit.EndLine >= b.last {
				return false
			}
			// Viva can keep the same closing marker even when the quote ends early.
			if b.quote > 0 {
				for line := first; line <= last; line++ {
					if _, depth := stripBlockquotePrefixes(src.Line(line)); depth < b.quote {
						return false
					}
				}
			}
		}
		hi++
	}
	changed, _ := src.Substring(src.LineStart(first), src.LineEnd(last))
	if body == 0 && (first == 0 || strings.Contains(changed, "---") || strings.Contains(changed, "...")) &&
		isYAMLOpen(strings.TrimSuffix(strings.TrimPrefix(src.Line(0), utf8BOM), "\r")) {
		return false
	}
	if strings.Contains(changed, "```") || strings.Contains(changed, "~~~") {
		return false
	}
	if isLinkRefDefCandidate(changed) {
		return false
	}
	// A closed fence cannot join the following paragraph. A fence below
	// the edit can only become part of a table through a pipe row.
	if lo > 0 && l.blocks[lo-1].last == first-1 &&
		(l.blocks[lo-1].kind != markdown.Code || lo == len(l.blocks)) {
		lo--
	}
	if hi < len(l.blocks) && l.blocks[hi].first == edit.EndLine+1 &&
		(l.blocks[hi].kind != markdown.Code || strings.Contains(changed, "|")) {
		hi++
	}
	// Without its marker a definition's line joins those around it.
	for lo > 0 && lo < len(l.blocks) && l.blocks[lo-1].definition && l.blocks[lo-1].last == l.blocks[lo].first-1 {
		lo--
	}
	for hi > 0 && hi < len(l.blocks) && l.blocks[hi].definition && l.blocks[hi-1].last == l.blocks[hi].first-1 {
		hi++
	}
	// An indented paragraph can belong to a list before the blank line.
	if lo > 0 && l.blocks[lo-1].inList() && strings.IndexAny(src.Line(first), " \t>") == 0 {
		lo--
	}
	for lo > 0 && lo < len(l.blocks) && l.blocks[lo].nested() {
		lo--
	}
	for hi < len(l.blocks) && l.blocks[hi].nested() {
		hi++
	}
	if hi > lo {
		first = min(first, l.blocks[lo].first)
		last = max(last, l.blocks[hi-1].last+delta)
	}
	text, _ := src.Substring(src.LineStart(first), src.LineEnd(last))
	if first == 0 {
		text = strings.TrimPrefix(text, utf8BOM)
	}
	markdownhtml.Parse(&l.fragment, text)
	next := l.index(&l.fragment, computeLineStarts(text), first)
	// Breaking a table can expose a fence in an untouched row. Its end
	// in the fragment may be artificial, so re-index before splicing.
	// Restoring a table heading can absorb a pipe row beyond the
	// separator, even if that row used to start an independent fence.
	if len(next) != 0 && next[len(next)-1].kind == markdown.Table &&
		hi < len(l.blocks) && l.blocks[hi].first+delta == last+1 &&
		strings.Contains(src.Line(last+1), "|") {
		return false
	}
	if !sameLiveFences(l.blocks[lo:hi], next, edit.EndLine, delta) {
		return false
	}
	if delta != 0 {
		for i := ref; i < len(l.refLines); i++ {
			l.refLines[i] += delta
		}
		for i := hi; i < len(l.blocks); i++ {
			l.blocks[i].first += delta
			l.blocks[i].last += delta
		}
	}
	l.headings += countLiveHeadings(next) - countLiveHeadings(l.blocks[lo:hi])
	l.units = nil
	l.blocks = slices.Replace(l.blocks, lo, hi, next...)
	l.linkFlowRange(src, lo, lo+len(next))
	l.installed = false
	return true
}

func sameLiveFences(before, after []liveBlock, endLine, delta int) bool {
	isCode := func(b liveBlock) bool { return b.kind == markdown.Code }
	for {
		i, j := slices.IndexFunc(before, isCode), slices.IndexFunc(after, isCode)
		if i < 0 || j < 0 {
			return i == j
		}
		old, next := before[i], after[j]
		if old.first > endLine {
			old.first += delta
		}
		if old.last > endLine {
			old.last += delta
		}
		if old.first != next.first || old.last != next.last || old.quote != next.quote {
			return false
		}
		before, after = before[i+1:], after[j+1:]
	}
}

func (b liveBlock) nested() bool {
	return b.level > 0 && (b.kind == markdown.Item || b.kind == markdown.Paragraph)
}
