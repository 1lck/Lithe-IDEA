package main

import (
	"maps"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdowntoc"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

const (
	studioSectionFoldSlot float32 = 20
	studioTOCChevronSlot  float32 = 18
	studioTOCSidebarWidth float32 = 248
	outlinePanelWidth     float32 = studioTOCSidebarWidth
)

type studioTOCKey struct {
	seq       uint64
	liveRev   int
	query     string
	numbering bool
	tocGen    uint64
	bodyGen   uint64
	panelOpen bool
}

type studioTOCJob struct {
	key          studioTOCKey
	inputs       []markdowntoc.HeadingInput
	blockCount   int
	tocCollapsed []string
	bodyFolded   []string
}

type studioTOCWorker struct {
	mu        sync.Mutex
	closed    bool
	running   bool
	inflight  studioTOCKey
	hasNext   bool
	nextJob   studioTOCJob
	hasResult bool
	resultKey studioTOCKey
	result    markdowntoc.Response
	onDone    func()
}

type studioTOCState struct {
	filter       string
	tocCollapsed map[string]bool
	bodyFolded   map[string]bool
	tocGen       uint64
	bodyGen      uint64

	appliedValid bool
	appliedKey   studioTOCKey
	worker       studioTOCWorker

	nodes      []markdowntoc.Node
	rows       []markdowntoc.Row
	matchCount int
	hidden     map[int]bool
	byBlock    map[int]int
	byLine     map[int]int // 0-based file line -> node index

	pendingJump     int
	pendingFoldLine int // 0-based line to toggle once projection arrives, -1 for none
	pendingFoldBlk  int // split block index to toggle once projection arrives, -1 for none
}

func (t *studioTOCState) init() {
	if t.tocCollapsed == nil {
		t.tocCollapsed = make(map[string]bool)
	}
	if t.bodyFolded == nil {
		t.bodyFolded = make(map[string]bool)
	}
	if t.hidden == nil {
		t.hidden = make(map[int]bool)
	}
	if t.byBlock == nil {
		t.byBlock = make(map[int]int)
	}
	if t.byLine == nil {
		t.byLine = make(map[int]int)
	}
}

func (t *studioTOCState) reset() {
	t.stopWorker(false)
	t.filter = ""
	clear(t.tocCollapsed)
	clear(t.bodyFolded)
	t.tocGen++
	t.bodyGen++
	t.appliedValid = false
	t.appliedKey = studioTOCKey{}
	t.nodes = t.nodes[:0]
	t.rows = t.rows[:0]
	t.matchCount = 0
	clear(t.hidden)
	clear(t.byBlock)
	clear(t.byLine)
	t.pendingJump = -1
	t.pendingFoldLine = -1
	t.pendingFoldBlk = -1
}

func (t *studioTOCState) stopWorker(closeForever bool) {
	wk := &t.worker
	wk.mu.Lock()
	if closeForever {
		wk.closed = true
	}
	wk.hasNext = false
	wk.hasResult = false
	wk.result = markdowntoc.Response{}
	wk.mu.Unlock()
}

func (w *previewWindow) stopTOC()  { w.toc.stopWorker(false) }
func (w *previewWindow) closeTOC() { w.toc.stopWorker(true) }

func (w *previewWindow) invalidateTOC() {
	w.toc.appliedValid = false
}

func (w *previewWindow) showHeadingNumbers() bool {
	return w.m.settings.get().ShowHeadingNumbers
}

func (w *previewWindow) tocPanelOpen() bool {
	return w.contentsOpen || w.outlinePinned
}

func (w *previewWindow) currentLiveTOCRev() int {
	if w.mode == modePreview && w.live != nil && w.sourceView != nil && w.previewDirty {
		return w.sourceView.Revision()
	}
	return -1
}

func (w *previewWindow) desiredTOCKey() (studioTOCKey, bool) {
	t := &w.toc
	numbering := w.showHeadingNumbers()
	panelOpen := w.tocPanelOpen()
	needed := panelOpen || numbering || len(t.bodyFolded) > 0 || t.pendingJump >= 0 || t.pendingFoldLine >= 0 || t.pendingFoldBlk >= 0
	query := ""
	var tocGen uint64
	if panelOpen {
		query = t.filter
		tocGen = t.tocGen
	}
	return studioTOCKey{
		seq:       w.docSeq,
		liveRev:   w.currentLiveTOCRev(),
		query:     query,
		numbering: numbering,
		tocGen:    tocGen,
		bodyGen:   t.bodyGen,
		panelOpen: panelOpen,
	}, needed
}

func (w *previewWindow) tocMatchesCurrentDoc() bool {
	t := &w.toc
	return t.appliedValid && t.appliedKey.seq == w.docSeq && t.appliedKey.liveRev == w.currentLiveTOCRev()
}

func (w *previewWindow) tocReadyForSplitLayout() bool {
	if len(w.headings) == 0 {
		return true
	}
	numbering := w.showHeadingNumbers()
	if !w.tocPanelOpen() && !numbering && len(w.toc.bodyFolded) == 0 && w.toc.pendingJump < 0 && w.toc.pendingFoldBlk < 0 {
		return true
	}
	return w.tocMatchesCurrentDoc() && w.toc.appliedKey.bodyGen == w.toc.bodyGen && w.toc.appliedKey.numbering == numbering
}

func (w *previewWindow) currentTOCInputs() ([]markdowntoc.HeadingInput, int) {
	if w.mode == modePreview && w.live != nil && w.sourceView != nil && w.previewDirty {
		src := w.sourceView.TextSnapshot()
		inputs := make([]markdowntoc.HeadingInput, 0, w.live.headings)
		for i, b := range w.live.blocks {
			if b.kind != markdown.Heading {
				continue
			}
			inputs = append(inputs, markdowntoc.HeadingInput{
				Level:      b.level,
				Text:       headingLabel(src.Line(b.first)),
				BlockIndex: i,
				Start:      src.LineStart(b.first),
				Line:       b.first + 1,
			})
		}
		return inputs, len(w.live.blocks)
	}
	return w.tocInputSnap, len(w.doc.Blocks)
}

func (w *previewWindow) hasAnyHeadings() bool {
	if w.mode == modePreview && w.live != nil && w.previewDirty {
		return w.live.headings > 0
	}
	return len(w.headings) > 0
}

// pollTOC adopts any completed background TOC projection matching the current document,
// query, numbering, and fold generations, discarding stale results immediately.
func (w *previewWindow) pollTOC() {
	t := &w.toc
	t.init()
	wk := &t.worker
	wk.mu.Lock()
	has := wk.hasResult
	resKey := wk.resultKey
	resp := wk.result
	if has {
		wk.hasResult = false
		wk.result = markdowntoc.Response{}
	}
	wk.mu.Unlock()
	if !has || w.closed {
		return
	}
	want, needed := w.desiredTOCKey()
	if !needed || resKey != want {
		return
	}
	w.applyTOCResponse(resKey, resp)
}

func (w *previewWindow) applyTOCResponse(key studioTOCKey, resp markdowntoc.Response) {
	t := &w.toc
	t.init()
	docChanged := !t.appliedValid || t.appliedKey.seq != key.seq || t.appliedKey.liveRev != key.liveRev
	if docChanged {
		markdowntoc.PruneFoldMap(t.tocCollapsed, resp.Nodes)
		markdowntoc.PruneFoldMap(t.bodyFolded, resp.Nodes)
	}

	nextHidden := make(map[int]bool, len(resp.HiddenBlocks))
	for _, b := range resp.HiddenBlocks {
		nextHidden[b] = true
	}
	hiddenChanged := !maps.Equal(t.hidden, nextHidden)
	numberingChanged := !t.appliedValid || t.appliedKey.numbering != key.numbering

	t.nodes = resp.Nodes
	t.rows = resp.VisibleRows
	t.matchCount = resp.MatchCount
	t.hidden = nextHidden
	clear(t.byBlock)
	clear(t.byLine)
	for i, n := range resp.Nodes {
		t.byBlock[n.BlockIndex] = i
		if n.Line > 0 {
			if _, exists := t.byLine[n.Line-1]; !exists {
				t.byLine[n.Line-1] = i
			}
		}
	}
	t.appliedValid = true
	t.appliedKey = key

	if hiddenChanged || numberingChanged || docChanged {
		w.laidWidth = -1
		if w.live != nil {
			w.live.installed = false
		}
	}
	if w.mode == modePreview && w.live != nil && w.sourceView != nil {
		w.syncLiveSectionFolds(w.sourceView)
	}

	if t.pendingFoldLine >= 0 {
		line := t.pendingFoldLine
		t.pendingFoldLine = -1
		if idx, ok := t.byLine[line]; ok {
			w.toggleBodySectionFold(idx)
			return
		}
	}
	if t.pendingFoldBlk >= 0 {
		blk := t.pendingFoldBlk
		t.pendingFoldBlk = -1
		if idx, ok := t.byBlock[blk]; ok {
			w.toggleBodySectionFold(idx)
			return
		}
	}
	if t.pendingJump >= 0 && t.pendingJump < len(t.nodes) {
		if w.unfoldBodyForJump(t.pendingJump) {
			w.scheduleTOC()
			if w.wakes != nil {
				w.wakes.Invalidate()
			}
			return
		}
		if w.mode == modePreview && w.sourceView != nil {
			idx := t.pendingJump
			t.pendingJump = -1
			w.sourceView.GoToLine(t.nodes[idx].Line)
			w.focusSource = true
		}
	}
}

// scheduleTOC ensures TOC projection runs off the UI thread with single-flight coalescing
// and stale-result discard. When the panel is closed, numbering is off, and no body sections
// are folded, no background projection is scheduled.
func (w *previewWindow) scheduleTOC() {
	if w.closed {
		return
	}
	w.pollTOC()
	t := &w.toc
	t.init()

	if !w.hasAnyHeadings() {
		hadHidden := len(t.hidden) > 0
		w.stopTOC()
		t.nodes = t.nodes[:0]
		t.rows = t.rows[:0]
		t.matchCount = 0
		clear(t.hidden)
		clear(t.byBlock)
		clear(t.byLine)
		clear(t.tocCollapsed)
		clear(t.bodyFolded)
		t.pendingJump = -1
		t.pendingFoldLine = -1
		t.pendingFoldBlk = -1
		want, _ := w.desiredTOCKey()
		t.appliedValid = true
		t.appliedKey = want
		if hadHidden {
			w.laidWidth = -1
		}
		return
	}

	want, needed := w.desiredTOCKey()
	if !needed {
		if len(t.hidden) > 0 {
			clear(t.hidden)
			w.laidWidth = -1
		}
		return
	}
	if t.appliedValid && t.appliedKey == want {
		return
	}

	inputs, blockCount := w.currentTOCInputs()
	var tocCollapsed []string
	if want.panelOpen {
		tocCollapsed = markdowntoc.SortedKeys(t.tocCollapsed)
	}
	bodyFolded := markdowntoc.SortedKeys(t.bodyFolded)
	job := studioTOCJob{
		key:          want,
		inputs:       inputs,
		blockCount:   blockCount,
		tocCollapsed: tocCollapsed,
		bodyFolded:   bodyFolded,
	}

	wk := &t.worker
	wk.mu.Lock()
	if wk.closed {
		wk.mu.Unlock()
		return
	}
	if wk.running {
		if wk.inflight == want && !wk.hasNext {
			wk.mu.Unlock()
			return
		}
		// Coalesce rapid edits or search keystrokes into one latest follow-up job.
		wk.nextJob = job
		wk.hasNext = true
		wk.mu.Unlock()
		return
	}
	wk.running = true
	wk.inflight = want
	wk.mu.Unlock()

	go w.runTOCWorker(job)
}

func (w *previewWindow) runTOCWorker(job studioTOCJob) {
	wk := &w.toc.worker
	for {
		resp := markdowntoc.Project(markdowntoc.Request{
			Headings:     job.inputs,
			BlockCount:   job.blockCount,
			Numbering:    job.key.numbering,
			Query:        job.key.query,
			TocCollapsed: job.tocCollapsed,
			BodyFolded:   job.bodyFolded,
		})

		wk.mu.Lock()
		if wk.closed {
			wk.running = false
			wk.hasNext = false
			wk.mu.Unlock()
			return
		}
		if wk.hasNext {
			// Superseded while computing: drop stale result and immediately process latest job.
			job = wk.nextJob
			wk.hasNext = false
			wk.inflight = job.key
			wk.mu.Unlock()
			continue
		}
		wk.resultKey = job.key
		wk.result = resp
		wk.hasResult = true
		wk.running = false
		notify := wk.onDone
		wk.mu.Unlock()

		if w.wakes != nil {
			w.wakes.Invalidate()
		}
		if notify != nil {
			notify()
		}
		return
	}
}

// ensureTOCSync is a synchronous projection helper for unit tests without a running event loop.
func (w *previewWindow) ensureTOCSync() {
	w.toc.init()
	inputs, blockCount := w.currentTOCInputs()
	want, _ := w.desiredTOCKey()
	resp := markdowntoc.Project(markdowntoc.Request{
		Headings:     inputs,
		BlockCount:   blockCount,
		Numbering:    want.numbering,
		Query:        w.toc.filter,
		TocCollapsed: markdowntoc.SortedKeys(w.toc.tocCollapsed),
		BodyFolded:   markdowntoc.SortedKeys(w.toc.bodyFolded),
	})
	want.query = w.toc.filter
	want.tocGen = w.toc.tocGen
	w.applyTOCResponse(want, resp)
}

func (w *previewWindow) splitHeadingIndexAtBlock(blockIndex int) int {
	i := sort.Search(len(w.headings), func(k int) bool { return w.headings[k].blockIndex >= blockIndex })
	if i < len(w.headings) && w.headings[i].blockIndex == blockIndex {
		return i
	}
	return -1
}

func (w *previewWindow) splitHeadingFoldable(index int) bool {
	if index < 0 || index >= len(w.headings) {
		return false
	}
	cur := w.headings[index]
	curLevel := min(max(cur.level, 1), 6)
	if index+1 < len(w.headings) {
		next := w.headings[index+1]
		nextLevel := min(max(next.level, 1), 6)
		if nextLevel > curLevel {
			return true
		}
		return next.blockIndex > cur.blockIndex+1
	}
	return len(w.doc.Blocks) > cur.blockIndex+1
}

func (w *previewWindow) headingStyleFor(blockIndex int) components.MarkdownHeadingStyle {
	style := components.MarkdownHeadingStyle{}
	if w.tocMatchesCurrentDoc() {
		idx, ok := w.toc.byBlock[blockIndex]
		if !ok || idx < 0 || idx >= len(w.toc.nodes) {
			return style
		}
		node := w.toc.nodes[idx]
		if node.Foldable {
			style.LeftInset = studioSectionFoldSlot
		}
		if w.showHeadingNumbers() && node.Number != "" {
			style.Prefix = node.Number
		}
		if node.Foldable && w.toc.bodyFolded[node.Key] {
			style.FoldedBadge = "…"
		}
		return style
	}
	if hIdx := w.splitHeadingIndexAtBlock(blockIndex); hIdx >= 0 && w.splitHeadingFoldable(hIdx) {
		style.LeftInset = studioSectionFoldSlot
	}
	return style
}

// liveHeadingStyleForLine returns the non-copyable heading number prefix and folded badge
// for a heading starting on 0-based file line in Studio's default live preview mode.
func (w *previewWindow) liveHeadingStyleForLine(line int) components.MarkdownHeadingStyle {
	if !w.tocMatchesCurrentDoc() {
		return components.MarkdownHeadingStyle{}
	}
	idx, ok := w.toc.byLine[line]
	if !ok || idx < 0 || idx >= len(w.toc.nodes) {
		return components.MarkdownHeadingStyle{}
	}
	node := w.toc.nodes[idx]
	style := components.MarkdownHeadingStyle{}
	if w.showHeadingNumbers() && node.Number != "" {
		style.Prefix = node.Number
	}
	if w.toc.bodyFolded[node.Key] && w.liveHeadingFoldRange(idx) != (editorview.FoldRange{}) {
		style.FoldedBadge = "…"
	}
	return style
}

// liveHeadingFoldRange returns the 0-based line fold range [StartLine, EndLine] for heading node idx
// in Studio's live editor, or zero value if the heading has no following content lines before the
// next heading of the same or higher level.
func (w *previewWindow) liveHeadingFoldRange(idx int) editorview.FoldRange {
	if w.sourceView == nil || idx < 0 || idx >= len(w.toc.nodes) {
		return editorview.FoldRange{}
	}
	totalLines := w.sourceView.TextSnapshot().LineCount()
	node := w.toc.nodes[idx]
	startLine := node.Line - 1
	if startLine < 0 || startLine >= totalLines {
		return editorview.FoldRange{}
	}
	endLine := totalLines - 1
	for j := idx + 1; j < len(w.toc.nodes); j++ {
		if w.toc.nodes[j].Level <= node.Level {
			endLine = w.toc.nodes[j].Line - 2
			break
		}
	}
	if endLine <= startLine {
		return editorview.FoldRange{}
	}
	return editorview.FoldRange{StartLine: startLine, EndLine: endLine}
}

// liveBlockFoldable reports in O(log B) whether the live heading block b owns at least one
// following line before the next heading of same or higher level (or end of file).
func (w *previewWindow) liveBlockFoldable(b liveBlock) bool {
	if w.sourceView == nil || w.live == nil || b.kind != markdown.Heading {
		return false
	}
	totalLines := w.sourceView.TextSnapshot().LineCount()
	endLine := totalLines - 1
	startIdx := w.live.lowerBound(b.first)
	for i := startIdx + 1; i < len(w.live.blocks); i++ {
		nb := w.live.blocks[i]
		if nb.kind == markdown.Heading && nb.level <= b.level {
			endLine = nb.first - 1
			break
		}
	}
	return endLine > b.first
}

// syncLiveSectionFolds maps the TOC's bodyFolded state onto the live editor's native line folding.
func (w *previewWindow) syncLiveSectionFolds(v *editorview.View) {
	if v == nil || w.live == nil {
		return
	}
	if !w.tocMatchesCurrentDoc() {
		return
	}
	l := w.live
	rev := v.Revision()
	if l.foldSynced && l.foldSeq == w.docSeq && l.foldRev == rev && l.foldGen == w.toc.bodyGen {
		return
	}
	ranges := make([]editorview.FoldRange, 0, len(w.toc.nodes))
	for i := range w.toc.nodes {
		if r := w.liveHeadingFoldRange(i); r.EndLine > r.StartLine {
			ranges = append(ranges, r)
		}
	}
	v.SetFoldRanges(ranges)
	for i, n := range w.toc.nodes {
		r := w.liveHeadingFoldRange(i)
		if r.EndLine <= r.StartLine {
			continue
		}
		wantFolded := w.toc.bodyFolded[n.Key]
		if v.Folded(r.StartLine) != wantFolded {
			v.ToggleFold(r.StartLine)
		}
	}
	l.foldSynced = true
	l.foldSeq = w.docSeq
	l.foldRev = rev
	l.foldGen = w.toc.bodyGen
}

func (w *previewWindow) blockHidden(blockIndex int) bool {
	if blockIndex < w.splitBlockStart {
		return true
	}
	return w.toc.hidden[blockIndex]
}

func (w *previewWindow) toggleBodySectionFold(nodeIdx int) {
	if !w.tocMatchesCurrentDoc() || nodeIdx < 0 || nodeIdx >= len(w.toc.nodes) {
		return
	}
	node := w.toc.nodes[nodeIdx]
	foldable := node.Foldable
	if w.mode == modePreview && w.sourceView != nil {
		foldable = foldable || w.liveHeadingFoldRange(nodeIdx).EndLine > node.Line-1
	}
	if !foldable {
		return
	}
	w.toc.init()
	if w.toc.bodyFolded[node.Key] {
		delete(w.toc.bodyFolded, node.Key)
	} else {
		w.toc.bodyFolded[node.Key] = true
	}
	w.toc.bodyGen++
	w.laidWidth = -1
	if w.live != nil {
		w.live.installed = false
		if w.mode == modePreview && w.sourceView != nil {
			w.syncLiveSectionFolds(w.sourceView)
		}
	}
	w.scheduleTOC()
	if w.wakes != nil {
		w.wakes.Invalidate()
	}
}

func (w *previewWindow) toggleBodySectionFoldByBlock(blockIndex int) {
	if w.tocMatchesCurrentDoc() {
		if idx, ok := w.toc.byBlock[blockIndex]; ok {
			w.toggleBodySectionFold(idx)
			return
		}
		return
	}
	w.toc.pendingFoldBlk = blockIndex
	w.scheduleTOC()
	if w.wakes != nil {
		w.wakes.Invalidate()
	}
}

func (w *previewWindow) toggleBodySectionFoldByLine(line int) {
	if w.tocMatchesCurrentDoc() {
		if idx, ok := w.toc.byLine[line]; ok {
			w.toggleBodySectionFold(idx)
			return
		}
		return
	}
	w.toc.pendingFoldLine = line
	w.scheduleTOC()
	if w.wakes != nil {
		w.wakes.Invalidate()
	}
}

func (w *previewWindow) toggleTOCBranch(key string) {
	w.toc.init()
	if w.toc.tocCollapsed[key] {
		delete(w.toc.tocCollapsed, key)
	} else {
		w.toc.tocCollapsed[key] = true
	}
	w.toc.tocGen++
	w.scheduleTOC()
	if w.wakes != nil {
		w.wakes.Invalidate()
	}
}

func (w *previewWindow) setAllTOCCollapsed(collapse bool) {
	w.toc.init()
	clear(w.toc.tocCollapsed)
	if collapse {
		for _, n := range w.toc.nodes {
			if n.HasChildren {
				w.toc.tocCollapsed[n.Key] = true
			}
		}
	}
	w.toc.tocGen++
	w.scheduleTOC()
	if w.wakes != nil {
		w.wakes.Invalidate()
	}
}

func (w *previewWindow) unfoldBodyForJump(idx int) bool {
	if !w.tocMatchesCurrentDoc() || idx < 0 || idx >= len(w.toc.nodes) || len(w.toc.bodyFolded) == 0 {
		return false
	}
	unfold := markdowntoc.UnfoldKeys(w.toc.nodes, idx, w.toc.bodyFolded)
	if len(unfold) == 0 {
		return false
	}
	for _, key := range unfold {
		delete(w.toc.bodyFolded, key)
	}
	w.toc.bodyGen++
	w.laidWidth = -1
	if w.live != nil {
		w.live.installed = false
		if w.mode == modePreview && w.sourceView != nil {
			w.syncLiveSectionFolds(w.sourceView)
		}
	}
	return true
}

// declareSectionFoldOverlays renders fold/unfold buttons only for visible headings in Split mode,
// using binary search over laid-out heading Y coordinates to stay O(log H + visible).
func (w *previewWindow) declareSectionFoldOverlays(look windowLook) {
	if w.area.Width <= 0 || w.area.Height <= 0 || len(w.headings) == 0 {
		return
	}
	laid := w.view.Headings()
	if len(laid) == 0 {
		return
	}
	w.pollTOC()
	tocReady := w.tocMatchesCurrentDoc()
	originY := w.area.Y + previewPadding - w.scroll
	c := look.Colors

	start := sort.Search(len(laid), func(i int) bool {
		y := originY + laid[i].Bounds.Y + max((laid[i].LineHeight-18)*0.5, 0)
		return y+18 >= w.area.Y
	})
	for i := start; i < len(laid); i++ {
		h := laid[i]
		y := originY + h.Bounds.Y + max((h.LineHeight-18)*0.5, 0)
		if y > w.area.Y+w.area.Height {
			break
		}
		var (
			foldable bool
			folded   bool
		)
		if tocReady {
			nodeIdx, ok := w.toc.byBlock[h.Block]
			if !ok || nodeIdx < 0 || nodeIdx >= len(w.toc.nodes) {
				continue
			}
			node := w.toc.nodes[nodeIdx]
			foldable = node.Foldable
			folded = w.toc.bodyFolded[node.Key]
		} else {
			hIdx := w.splitHeadingIndexAtBlock(h.Block)
			if hIdx < 0 {
				continue
			}
			foldable = w.splitHeadingFoldable(hIdx)
		}
		if !foldable {
			continue
		}
		icon := icons.ChevronDown
		label := tr(w.lang, "outline.sectionFold")
		if folded {
			icon = icons.ChevronRight
			label = tr(w.lang, "outline.sectionUnfold")
		}
		bounds := ui.Rect{
			X:      w.contentX + h.Bounds.X,
			Y:      y,
			Width:  18,
			Height: 18,
		}
		blk := h.Block
		ui.Key("studio-section-fold-" + strconv.Itoa(h.Block))
		ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: bounds}).Children(func() {
			ui.Part("section-fold-" + strconv.Itoa(h.Block))
			btn := ui.ButtonBase(label).Fill().Center().Radius(4).
				Hover(ui.Look{}.Background(c.Hover)).
				Pressed(ui.Look{}.Background(c.Active)).
				Focus(ui.Look{}.Ring(2, c.Accent)).
				Tooltip(label)
			btn.Children(func() {
				ui.Icon(icon).Size(12, 12).Color(c.Subtle)
			})
			if btn.Clicked() {
				w.toggleBodySectionFoldByBlock(blk)
			}
		})
	}
}

// declareLiveHeadingFoldOverlay declares the section fold/unfold chevron beside a visible
// heading in Studio's default Preview (live editor) mode.
func (w *previewWindow) declareLiveHeadingFoldOverlay(b liveBlock, top, textLeft float32, look windowLook) {
	v := w.sourceView
	if v == nil || b.kind != markdown.Heading {
		return
	}
	var (
		foldable bool
		folded   bool
	)
	if w.tocMatchesCurrentDoc() {
		if idx, ok := w.toc.byLine[b.first]; ok && idx >= 0 && idx < len(w.toc.nodes) {
			node := w.toc.nodes[idx]
			foldable = w.liveHeadingFoldRange(idx).EndLine > b.first
			folded = w.toc.bodyFolded[node.Key]
		}
	} else {
		foldable = w.liveBlockFoldable(b)
		folded = v.Folded(b.first)
	}
	if !foldable {
		return
	}
	y := top + 2
	if bounds, ok := v.DocBlockBounds(b.first); ok {
		y = bounds.Y + max((bounds.Height-18)*0.5, 0)
	}
	// Keep clear of the Notion block gutter ([textLeft-46, textLeft-4]) so
	// hover/click actions on '+' and '⋮⋮' never collide with section folding.
	x := textLeft - blockGutterReserve - 20
	if x < w.sourceArea.X+2 {
		x = min(v.TextRight()+4, w.sourceArea.Right()-20)
	}
	if y+18 < w.sourceArea.Y || y > w.sourceArea.Bottom() {
		return
	}
	c := look.Colors
	icon := icons.ChevronDown
	label := tr(w.lang, "outline.sectionFold")
	if folded {
		icon = icons.ChevronRight
		label = tr(w.lang, "outline.sectionUnfold")
	}
	line := b.first
	ui.Key("studio-live-section-fold-" + strconv.Itoa(line))
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: ui.Rect{X: x, Y: y, Width: 18, Height: 18}}).Children(func() {
		ui.Part("section-fold-live-" + strconv.Itoa(line))
		btn := ui.ButtonBase(label).Fill().Center().Radius(4).
			Hover(ui.Look{}.Background(c.Hover)).
			Pressed(ui.Look{}.Background(c.Active)).
			Focus(ui.Look{}.Ring(2, c.Accent)).
			Tooltip(label)
		btn.Children(func() {
			ui.Icon(icon).Size(12, 12).Color(c.Subtle)
		})
		if btn.Clicked() {
			w.toggleBodySectionFoldByLine(line)
		}
	})
}

func (w *previewWindow) toggleHeadingNumbersAsync() {
	nextVal := !w.showHeadingNumbers()
	w.m.settings.updateAsync(func(s *moduleSettings) {
		s.ShowHeadingNumbers = nextVal
	}, func(err error) {
		w.post(func() {
			if w.closed {
				return
			}
			if err != nil {
				w.reportSettingsSaveError(err)
				w.m.invalidateAll()
			} else {
				w.clearSettingsSaveError()
			}
			if w.wakes != nil {
				w.wakes.Invalidate()
			}
		})
	})
	w.m.invalidateAll()
}

func (w *previewWindow) declareTOCPanel(look windowLook, listState *ui.ListState, isPopover bool, showPin bool, maxHeight float32) {
	w.scheduleTOC()
	c := look.Colors
	numbering := w.showHeadingNumbers()
	hasBranches := false
	for _, n := range w.toc.nodes {
		if n.HasChildren {
			hasBranches = true
			break
		}
	}
	filtering := strings.TrimSpace(w.toc.filter) != ""

	// Header row with numbering toggle, expand/collapse all, and pin/close/unpin.
	ui.Row().FillWidth().Height(32).Shrink(0).PadSides(0, 6, 0, 10).Items(ui.Center).Gap(2).Children(func() {
		ui.Text(tr(w.lang, "outline.title")).FontSize(11.5).Weight(gfx.WeightMedium).Color(c.Subtle).Grow(1).Shrink(1)
		numLabel := tr(w.lang, "outline.numbering")
		ui.Part("outline-numbering")
		numBtn := ui.ButtonBase(numLabel).Size(24, 24).Shrink(0).Center().Radius(4).
			Pressed(ui.Look{}.Background(c.Active)).
			Focus(ui.Look{}.Ring(2, c.Accent)).
			Tooltip(numLabel)
		numInk := c.Subtle
		if numbering {
			numBtn = numBtn.Background(c.Selection)
			numInk = c.Accent
		} else {
			numBtn = numBtn.Hover(ui.Look{}.Background(c.Hover))
		}
		numBtn.Children(func() {
			ui.Text("1.").FontSize(11).Weight(gfx.WeightMedium).Color(numInk)
		})
		if numBtn.Clicked() {
			w.toggleHeadingNumbersAsync()
		}
		if w.codeButton("outline-expand-all", tr(w.lang, "outline.expandAll"), icons.ChevronsUpDown, false, !hasBranches || filtering, look).Clicked() {
			w.setAllTOCCollapsed(false)
		}
		if w.codeButton("outline-collapse-all", tr(w.lang, "outline.collapseAll"), icons.ChevronsDownUp, false, !hasBranches || filtering, look).Clicked() {
			w.setAllTOCCollapsed(true)
		}
		if isPopover {
			if showPin {
				pinLabel := tr(w.lang, "outline.pin")
				if w.outlinePinned {
					pinLabel = tr(w.lang, "outline.unpin")
				}
				if w.codeButton("contents-pin", pinLabel, icons.Pin, w.outlinePinned, false, look).Clicked() {
					w.outlinePinned = !w.outlinePinned
					w.contentsOpen = false
					w.wakes.Invalidate()
				}
			} else {
				// Plain-text popover: close only the popover without mutating outlinePinned.
				if w.codeButton("outline-close", tr(w.lang, "preview.dismiss"), icons.X, false, false, look).Clicked() {
					w.contentsOpen = false
					w.wakes.Invalidate()
				}
			}
		} else {
			if w.codeButton("outline-unpin", tr(w.lang, "outline.unpin"), icons.X, false, false, look).Clicked() {
				w.outlinePinned = false
				w.wakes.Invalidate()
			}
		}
	})
	ui.Row().FillWidth().Height(1).Shrink(0).Background(c.Line)

	// Split layout-cap notice driven by actual laid-out block anchors rather than fixed line count.
	totalLines := w.fileLine(max(len(w.lineStarts)-1, 0)) + 1
	if w.mode == modeSplit && w.splitCapped && w.splitLastLaidLine > 0 {
		rangeText := trFormat(w.lang, "outline.windowRange", map[string]string{
			"start": strconv.Itoa(max(w.splitFirstLaidLine, 1)),
			"end":   strconv.Itoa(min(w.splitLastLaidLine, totalLines)),
			"total": strconv.Itoa(totalLines),
		})
		ui.Row().FillWidth().Shrink(0).PadSides(5, 8, 5, 10).Gap(6).Items(ui.Center).Children(func() {
			ui.Text(rangeText).FontSize(11).Color(c.Subtle).Ellipsis().Grow(1).Shrink(1)
			help := tr(w.lang, "outline.windowRangeHelp")
			ui.Part("outline-window-help")
			ui.ButtonBase(help).Size(16, 16).Shrink(0).Center().
				Radius(4).
				Hover(ui.Look{}.Background(c.Hover)).
				Focus(ui.Look{}.Ring(2, c.Accent)).
				Tooltip(help).Children(func() {
				ui.Icon(icons.Info).Size(12, 12).Color(c.Subtle)
			})
		})
		ui.Row().FillWidth().Height(1).Shrink(0).Background(c.Line)
	}

	if !w.hasAnyHeadings() {
		ui.Column().FillWidth().Center().Pad(16).Children(func() {
			ui.Text(tr(w.lang, "outline.empty")).FontSize(12).Color(c.Subtle)
		})
		return
	}

	// Search bar.
	searchLabel := tr(w.lang, "outline.search")
	ui.Row().FillWidth().Shrink(0).PadSides(6, 8, 4, 8).Gap(6).Items(ui.Center).Children(func() {
		ui.Part("outline-search")
		prevFilter := w.toc.filter
		field := ui.TextField(&w.toc.filter, searchLabel, searchLabel).Icon(icons.Search).Grow(1).MinWidth(0)
		if w.toc.filter != "" {
			field = field.Action(icons.X, tr(w.lang, "outline.clearSearch"))
			if field.ActionClicked() {
				w.toc.filter = ""
				w.scheduleTOC()
				w.wakes.Invalidate()
			}
		}
		if w.toc.filter != prevFilter {
			w.scheduleTOC()
		}
		if strings.TrimSpace(w.toc.filter) != "" && w.toc.appliedValid && w.toc.appliedKey.query == w.toc.filter {
			countText := trFormat(w.lang, "outline.matchCount", map[string]string{
				"matched": strconv.Itoa(w.toc.matchCount),
				"total":   strconv.Itoa(len(w.toc.nodes)),
			})
			ui.Text(countText).FontSize(11).Color(c.Subtle).Shrink(0)
		}
	})

	if len(w.toc.rows) == 0 {
		if w.toc.appliedValid && w.toc.appliedKey.query == w.toc.filter && len(w.toc.nodes) > 0 {
			ui.Column().FillWidth().Center().Pad(16).Children(func() {
				ui.Text(tr(w.lang, "outline.noMatches")).FontSize(12).Color(c.Subtle)
			})
		}
		return
	}

	activeIdx := w.activeHeadingIndex()
	activeRow, activeDirect := markdowntoc.VisibleActiveRow(w.toc.nodes, w.toc.rows, activeIdx)
	filtering = strings.TrimSpace(w.toc.filter) != ""
	jump := -1
	toggleKey := ""
	unfoldBodyNode := -1

	list := ui.List(listState, len(w.toc.rows), func(row ui.ListRow) {
		r := w.toc.rows[row.Index]
		node := w.toc.nodes[r.Index]
		indent := 8 + float32(node.Depth)*12
		isActive := row.Index == activeRow
		ink := c.Text
		if !r.DirectMatch {
			ink = c.Subtle
		} else if isActive {
			ink = c.Accent
		}
		row.Element.FillWidth().Height(26).PadSides(0, 8, 0, indent).Items(ui.Center).Gap(2).
			Radius(4).Hover(ui.Look{}.Background(c.Hover))
		if isActive {
			if activeDirect {
				row.Element = row.Element.Background(c.Selection)
			} else {
				row.Element = row.Element.Background(c.Hover)
			}
		}
		toggledHere := false
		row.Element.Children(func() {
			if node.HasChildren && !filtering {
				branchLabel := tr(w.lang, "outline.collapseBranch")
				chevron := icons.ChevronDown
				if r.TocCollapsed {
					branchLabel = tr(w.lang, "outline.expandBranch")
					chevron = icons.ChevronRight
				}
				ui.Part("studio-toc-branch-" + strconv.Itoa(node.Index))
				toggle := ui.ButtonBase(branchLabel).Size(studioTOCChevronSlot, studioTOCChevronSlot).
					Shrink(0).Center().Radius(4).Hover(ui.Look{}.Background(c.Active)).Tooltip(branchLabel)
				toggle.Children(func() {
					ui.Icon(chevron).Size(12, 12).Color(c.Subtle)
				})
				if toggle.Clicked() {
					toggleKey = node.Key
					toggledHere = true
				}
			} else {
				ui.Row().Size(studioTOCChevronSlot, 1).Shrink(0)
			}
			if numbering && node.Number != "" {
				ui.Text(node.Number).FontSize(11.5).Color(c.Subtle).Shrink(0)
			}
			ui.Text(node.Text).FontSize(12).Color(ink).Ellipsis().Grow(1).Shrink(1)
			if r.BodyFolded {
				hint := tr(w.lang, "outline.sectionFoldedHint")
				ui.Part("studio-toc-body-fold-" + strconv.Itoa(node.Index))
				badge := ui.ButtonBase(hint).Size(16, 16).Shrink(0).Center().
					Radius(4).
					Hover(ui.Look{}.Background(c.Active)).
					Tooltip(hint)
				badge.Children(func() {
					ui.Icon(icons.ChevronsDownUp).Size(11, 11).Color(c.Subtle)
				})
				if badge.Clicked() {
					unfoldBodyNode = node.Index
					toggledHere = true
				}
			}
		})
		if !toggledHere && row.Element.Clicked() {
			jump = node.Index
		}
	}).Scrollbars().Label(tr(w.lang, "outline.title"))

	if maxHeight > 0 {
		list.FillWidth().Height(min(float32(len(w.toc.rows))*26, maxHeight))
	} else {
		list.Fill()
	}

	if rowIdx, ok := listState.Submitted(); ok && rowIdx >= 0 && rowIdx < len(w.toc.rows) {
		jump = w.toc.rows[rowIdx].Index
	}
	if toggleKey != "" {
		w.toggleTOCBranch(toggleKey)
		return
	}
	if unfoldBodyNode >= 0 {
		w.toggleBodySectionFold(unfoldBodyNode)
		return
	}
	if jump >= 0 {
		if isPopover {
			w.contentsOpen = false
		}
		w.jumpHeading(jump)
	}
}
