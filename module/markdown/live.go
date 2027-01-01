// Local reparse adapted from MarkStack internal/markdownedit/reparse.go.
// Copyright 2026 MarkStack Contributors. Apache-2.0, see LICENSE.markstack.
// Lithe indexes Viva blocks by line and reads fragments from the editor rope.

package main

import (
	"hash/maphash"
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
	first, last int
	kind        markdown.Kind
	level       int
	hash        uint64
}

type liveEditor struct {
	seed        maphash.Seed
	blocks      []liveBlock
	headings    int
	refDefs     string
	refLines    []int
	fragment    markdown.Document
	candidates  []editorview.DocBlockCandidate
	first, last int
	installed   bool
}

// The editor rope is authoritative until another view needs a full snapshot.
func (w *previewWindow) draftText() string {
	if w.previewDirty {
		return w.sourceView.TextSnapshot().String()
	}
	return w.rawSource
}

func (w *previewWindow) syncPreview() {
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
	if len(w.parsed.Blocks) > 0 && w.parsed.Blocks[0].Kind == markdown.Table && w.parsed.Blocks[0].Start == at-w.fmOffset {
		b := w.parsed.Blocks[0]
		if cells := tableRanges(w.parsed.Source()[b.Start:b.End], b.Columns); len(cells) > 0 {
			at += cells[0].start
			v.SetSelection(at, at)
			return
		}
	}
	if src.LineEnd(line)-at <= maxLiveBlockBytes {
		prefix := stripBlockRe.FindString(src.Line(line))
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

const liveCodeHeaderHeight float32 = 28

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
		l.blocks = l.index(&w.parsed, w.lineStarts, w.fmLines)
		l.headings = countLiveHeadings(l.blocks)
		l.refDefs, l.refLines = collectLinkRefDefs(w.parsed.Source(), w.fmLines)
		w.live = l
		v.SetWrap(true)
		v.SetDocRenderDefault(true)
		v.SetDocBlockCallbacks(editorview.DocBlockCallbacks{
			DecorateSpan:              w.decorateInline,
			Inline:                    true,
			FillTables:                true,
			CodeHeaderHeight:          liveCodeHeaderHeight,
			LinkClickRequiresModifier: true,
			RequestParse:              w.parseLiveBlock,
			SourceOffset:              liveSourceOffset,
			OnLinkClick:               func(dest string, _ uint64) { w.followLink(dest) },
			HighlightCode:             w.highlightLiveCodeLine,
			Image:                     w.previewImage,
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
	})
	w.syncCodeHighlights()
	l := w.live
	first, last, ok := v.VisibleLineRange()
	if !ok {
		first, last = 0, liveMargin
	}
	if l.installed && first >= l.first && last <= l.last {
		return
	}
	l.first, l.last = first-liveMargin, last+liveMargin
	l.candidates = l.candidates[:0]
	for _, block := range l.blocks[l.lowerBound(l.first):] {
		if block.first > l.last {
			break
		}
		if block.hash != 0 {
			l.candidates = append(l.candidates, editorview.DocBlockCandidate{
				StartLine: block.first, EndLine: block.last, ContentHash: block.hash,
			})
		}
	}
	v.SetDocBlockCandidates(1, v.Revision(), l.candidates)
	l.installed = true
}

func (w *previewWindow) parseLiveBlock(gen uint64, rev int, id uint64, first, last int, hash uint64, _, _ string) {
	v := w.sourceView
	src := v.TextSnapshot()
	text, _ := src.Substring(src.LineStart(first), src.LineEnd(last))
	var doc markdown.Document
	_, _, _, _, fenced := parseFenceLine(text)
	if !fenced && (strings.ContainsRune(text, '<') || strings.Contains(text, "![[") || containsVideoSyntax(text)) {
		processed := preprocessRichMarkdown(text)
		var rawDoc markdown.Document
		markdownhtml.Parse(&rawDoc, processed)
		w.restoreWorkspaceLinks(&rawDoc, processed)
		applyStudioHTML(&doc, &rawDoc, processed)
	} else {
		doc.Parse(text)
		w.restoreWorkspaceLinks(&doc, text)
	}
	// Format GitHub Alert marker lines cleanly in live preview blocks too.
	if len(doc.Blocks) > 0 && doc.Blocks[0].Quote > 0 {
		firstLine, _, _ := strings.Cut(text, "\n")
		if kind, ok := parseAlertTag(strings.TrimSuffix(firstLine, "\r")); ok {
			if spans := doc.Spans(&doc.Blocks[0]); len(spans) > 0 {
				marker := "[!" + strings.ToUpper(kind) + "]"
				if strings.EqualFold(strings.TrimSpace(spans[0].Text), marker) {
					spans[0].Text = alertDisplayLabel(w.lang, kind)
					spans[0].Style |= markdown.Bold
				}
			}
		}
	}
	// Parsing a single item out of its list loses its parent's indentation.
	if i := w.live.lowerBound(first); i < len(w.live.blocks) && len(doc.Blocks) == 1 {
		doc.Blocks[0].Level = w.live.blocks[i].level
	}
	prepared := editorview.PreparedDocBlock{
		DocGeneration: gen, Revision: rev, BlockID: id, ContentHash: hash, Doc: doc,
	}
	refDefs := ""
	if w.live != nil {
		refDefs = w.live.refDefs
	}
	projection := newInlineProjection(&doc, text, refDefs)
	if projection != nil {
		if projection.alertKind != "" {
			projection.setAlertLabel(alertDisplayLabel(w.lang, projection.alertKind))
		}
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
		// checkbox marker (rendered by the interactive checkbox overlay) and
		// strike completed tasks in reading mode.
		spans := doc.Spans(&doc.Blocks[0])
		if m := taskLineRe.FindStringSubmatchIndex(text); m != nil && len(spans) > 0 && strings.HasPrefix(spans[0].Text, text[m[3]:m[5]+1]) {
			spans[0].Text = strings.TrimLeft(spans[0].Text[3:], " \t")
			if text[m[4]] != ' ' {
				for i := range spans {
					spans[i].Style |= markdown.Strike
				}
			}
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

func (l *liveEditor) index(doc *markdown.Document, starts []int, base int) []liveBlock {
	blocks := make([]liveBlock, 0, len(doc.Blocks))
	for _, b := range doc.Blocks {
		block := liveBlock{
			first: base + lineOfOffset(starts, b.Start),
			last:  base + lineOfOffset(starts, b.End),
			kind:  b.Kind, level: b.Level,
		}
		if b.End-b.Start <= maxLiveBlockBytes {
			block.hash = maphash.String(l.seed, doc.Source()[b.Start:b.End]) ^ uint64(b.Level)
		}
		blocks = append(blocks, block)
	}
	return blocks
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
	l.blocks = l.index(&w.parsed, w.lineStarts, w.fmLines)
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
	hi := lo
	for hi < len(l.blocks) && l.blocks[hi].first <= edit.EndLine {
		b := l.blocks[hi]
		if b.kind == markdown.Code && (first <= b.first || edit.EndLine >= b.last) {
			return false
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
	if lo > 0 && l.blocks[lo-1].last == first-1 {
		lo--
	}
	if hi < len(l.blocks) && l.blocks[hi].first == edit.EndLine+1 {
		hi++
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
	markdownhtml.Parse(&l.fragment, text)
	next := l.index(&l.fragment, computeLineStarts(text), first)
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
	l.blocks = slices.Replace(l.blocks, lo, hi, next...)
	l.installed = false
	return true
}

func (b liveBlock) nested() bool {
	return b.level > 0 && (b.kind == markdown.Item || b.kind == markdown.Paragraph)
}
