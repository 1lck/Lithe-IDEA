package workbench

import (
	"context"
	"errors"
	"maps"
	"sort"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdowntoc"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// markdownTOCWideMinWidth is the preview pane width at or above which the native TOC docks
	// along the right edge and stays open across jumps; narrower panes show a dismissible popover.
	markdownTOCWideMinWidth float32 = 600
	markdownTOCSidebarWidth float32 = 248
	markdownTOCRowHeight    float32 = 26
	markdownTOCChevronSlot  float32 = 18
	markdownSectionFoldSlot float32 = 20
	markdownSectionLeadPx   float32 = 16
)

type markdownTocKernel interface {
	MarkdownToc(ctx context.Context, in core.MarkdownTocRequest) (core.MarkdownTocResponse, error)
}

type tocRequestKey struct {
	rev       int
	windowed  bool
	window    markdownWindow
	query     string
	numbering bool
	tocGen    uint64
	bodyGen   uint64
	tocOpen   bool
}

// markdownTOCState holds the native Markdown preview's floating TOC tree, search filter,
// independent TOC collapse state, and independent body section fold state.
type markdownTOCState struct {
	filter         string
	tocCollapsed   map[string]bool
	bodyFolded     map[string]bool
	tocOffRecency  []string
	bodyOffRecency []string
	tocGen         uint64
	bodyGen        uint64

	// Async Core projection coordinates (all fields owned by UI thread).
	appliedValid   bool
	appliedKey     tocRequestKey
	inflight       bool
	inflightKey    tocRequestKey
	inflightCancel context.CancelFunc
	reqSeq         uint64

	nodes      []markdowntoc.Node
	rows       []markdowntoc.Row
	matchCount int
	hidden     map[int]bool
	byBlock    map[int]int

	list        ui.ListState
	pendingJump int
	pendingFold int // blockIndex to toggle once projection arrives, -1 for none
}

func (t *markdownTOCState) init() {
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
}

func (t *markdownTOCState) reset() {
	if t.inflightCancel != nil {
		t.inflightCancel()
		t.inflightCancel = nil
	}
	t.inflight = false
	t.reqSeq++
	t.filter = ""
	clear(t.tocCollapsed)
	clear(t.bodyFolded)
	t.tocOffRecency = t.tocOffRecency[:0]
	t.bodyOffRecency = t.bodyOffRecency[:0]
	t.tocGen++
	t.bodyGen++
	t.appliedValid = false
	t.appliedKey = tocRequestKey{}
	t.nodes = t.nodes[:0]
	t.rows = t.rows[:0]
	t.matchCount = 0
	clear(t.hidden)
	clear(t.byBlock)
	t.list = ui.ListState{}
	t.pendingJump = -1
	t.pendingFold = -1
}

// setMarkdownHeadingNumbers saves the user's choice of hierarchical heading numbering in native
// Markdown previews and immediately publishes the change across all open workbench tabs/windows.
func (a *App) setMarkdownHeadingNumbers(value bool) {
	if a.settings.MarkdownHeadingNumbers == value {
		return
	}
	a.settings.MarkdownHeadingNumbers = value
	a.invalidateMarkdownHeadingNumbers()
	a.saveSettings()
	a.invalidator.Invalidate()
}

func (a *App) invalidateMarkdownHeadingNumbers() {
	if p := a.project; p != nil {
		for _, d := range p.docs.list {
			if d.markdown != nil {
				d.markdown.laidRevision = -1
			}
		}
	}
	a.invalidator.Invalidate()
}

func (s *markdownPreviewState) nativeTOCWide(d *document) bool {
	if s.pageArea.Width > 0 {
		return s.pageArea.Width >= markdownTOCWideMinWidth
	}
	return d.pageMode == pageOnly
}

func (s *markdownPreviewState) headingIndexAtBlock(blockIndex int) int {
	i := sort.Search(len(s.headings), func(k int) bool { return s.headings[k].blockIndex >= blockIndex })
	if i < len(s.headings) && s.headings[i].blockIndex == blockIndex {
		return i
	}
	return -1
}

func (s *markdownPreviewState) headingFoldable(index int) bool {
	if index < 0 || index >= len(s.headings) {
		return false
	}
	cur := s.headings[index]
	curLevel := min(max(cur.level, 1), 6)
	if index+1 < len(s.headings) {
		next := s.headings[index+1]
		nextLevel := min(max(next.level, 1), 6)
		if nextLevel > curLevel {
			return true
		}
		return next.blockIndex > cur.blockIndex+1
	}
	return len(s.doc.Blocks) > cur.blockIndex+1
}

func (s *markdownPreviewState) tocMatchesDoc() bool {
	t := &s.toc
	return t.appliedValid &&
		t.appliedKey.rev == s.revision &&
		t.appliedKey.windowed == s.windowed &&
		t.appliedKey.window == s.shown
}

func (s *markdownPreviewState) tocReadyForLayout(numbering bool) bool {
	if len(s.headings) == 0 {
		return true
	}
	t := &s.toc
	if !s.contentsOpen && !numbering && len(t.bodyFolded) == 0 && t.pendingFold < 0 && t.pendingJump < 0 {
		return true
	}
	return s.tocMatchesDoc() && t.appliedKey.bodyGen == t.bodyGen && t.appliedKey.numbering == numbering
}

func (a *App) desiredMarkdownTOCKey(s *markdownPreviewState) (tocRequestKey, bool) {
	t := &s.toc
	numbering := a.settings.MarkdownHeadingNumbers
	needed := s.contentsOpen || numbering || len(t.bodyFolded) > 0 || t.pendingFold >= 0 || t.pendingJump >= 0
	query := ""
	var tocGen uint64
	if s.contentsOpen {
		query = t.filter
		tocGen = t.tocGen
	}
	return tocRequestKey{
		rev:       s.revision,
		windowed:  s.windowed,
		window:    s.shown,
		query:     query,
		numbering: numbering,
		tocGen:    tocGen,
		bodyGen:   t.bodyGen,
		tocOpen:   s.contentsOpen,
	}, needed
}

// scheduleMarkdownTOC keeps the native TOC projection up to date asynchronously off the UI
// thread, coalescing rapid edits/search input, skipping work when the TOC is closed and unused,
// and discarding stale results whose document revision, window, query, or fold generation moved.
func (a *App) scheduleMarkdownTOC(p *project, d *document, s *markdownPreviewState) {
	t := &s.toc
	t.init()

	if len(s.headings) == 0 {
		hadHidden := len(t.hidden) > 0
		if t.inflightCancel != nil {
			t.inflightCancel()
			t.inflightCancel = nil
		}
		t.inflight = false
		t.reqSeq++
		t.nodes = t.nodes[:0]
		t.rows = t.rows[:0]
		t.matchCount = 0
		clear(t.hidden)
		clear(t.byBlock)
		if !s.windowed {
			clear(t.tocCollapsed)
			clear(t.bodyFolded)
		}
		t.pendingFold = -1
		t.pendingJump = -1
		want, _ := a.desiredMarkdownTOCKey(s)
		t.appliedValid = true
		t.appliedKey = want
		if hadHidden {
			s.laidRevision = -1
		}
		return
	}

	want, needed := a.desiredMarkdownTOCKey(s)
	if !needed {
		if t.inflightCancel != nil {
			t.inflightCancel()
			t.inflightCancel = nil
			t.inflight = false
			t.reqSeq++
		}
		if len(t.hidden) > 0 {
			clear(t.hidden)
			s.laidRevision = -1
		}
		return
	}

	if t.appliedValid && t.appliedKey == want {
		return
	}
	if t.inflight {
		if t.inflightKey == want {
			return
		}
		// Coalesce rapid updates: cancel superseded work and dispatch the latest key when it exits.
		if t.inflightCancel != nil {
			t.inflightCancel()
			t.inflightCancel = nil
		}
		return
	}

	// Snapshot immutable inputs for the background worker. s.tocInputs is built once per sync.
	inputs := s.tocInputs
	blockCount := len(s.doc.Blocks)
	var tocCollapsed []string
	if want.tocOpen {
		tocCollapsed = markdowntoc.SortedKeys(t.tocCollapsed)
	}
	bodyFolded := markdowntoc.SortedKeys(t.bodyFolded)
	kernel, hasKernel := a.kernel.(markdownTocKernel)

	t.reqSeq++
	seq := t.reqSeq
	t.inflight = true
	t.inflightKey = want

	reqCtx, cancel := context.WithCancel(context.Background())
	t.inflightCancel = cancel

	a.background(p, kernelCallTimeout, func(bgCtx context.Context) func(*App) {
		ctx, stop := context.WithCancel(bgCtx)
		done := context.AfterFunc(reqCtx, stop)
		defer func() {
			done()
			stop()
			cancel()
		}()

		var (
			resp        markdowntoc.Response
			fallbackErr error
		)
		if hasKernel {
			coreResp, err := kernel.MarkdownToc(ctx, core.MarkdownTocRequest{
				Headings:     inputs,
				BlockCount:   blockCount,
				Windowed:     want.windowed,
				Numbering:    want.numbering,
				Query:        want.query,
				TocCollapsed: tocCollapsed,
				BodyFolded:   bodyFolded,
			})
			if err == nil {
				resp = convertCoreTOCResponse(coreResp)
			} else if errors.Is(err, context.Canceled) {
				// log-exempt: 用户取消：文档更新、窗口切换或新目录请求取消了过期的后台投影。
				return func(a *App) {
					if d.markdown != s {
						return
					}
					if t.reqSeq == seq {
						t.inflight = false
						t.inflightCancel = nil
					}
					a.scheduleMarkdownTOC(p, d, s)
				}
			} else {
				fallbackErr = err
				resp = projectTOCLocal(inputs, blockCount, want.windowed, want.numbering, want.query, tocCollapsed, bodyFolded)
			}
		} else {
			resp = projectTOCLocal(inputs, blockCount, want.windowed, want.numbering, want.query, tocCollapsed, bodyFolded)
		}

		return func(a *App) {
			if d.markdown != s {
				return
			}
			if t.reqSeq == seq {
				t.inflight = false
				t.inflightCancel = nil
			}
			if fallbackErr != nil {
				a.backgroundFailed("markdown_toc", fallbackErr)
			}
			if t.reqSeq != seq {
				a.scheduleMarkdownTOC(p, d, s)
				return
			}
			curWant, stillNeeded := a.desiredMarkdownTOCKey(s)
			if !stillNeeded {
				return
			}
			if curWant != want {
				// Discard stale projection and coalesce into a single fresh request.
				a.scheduleMarkdownTOC(p, d, s)
				return
			}

			docChanged := !t.appliedValid || t.appliedKey.rev != want.rev || t.appliedKey.windowed != want.windowed || t.appliedKey.window != want.window
			a.applyMarkdownTOCResponse(p, d, s, want, resp, docChanged)
		}
	})
}

func (a *App) applyMarkdownTOCResponse(p *project, d *document, s *markdownPreviewState, key tocRequestKey, resp markdowntoc.Response, docChanged bool) {
	t := &s.toc
	if docChanged {
		if key.windowed {
			markdowntoc.RetainWindowedFoldMap(t.tocCollapsed, &t.tocOffRecency, resp.Nodes, markdowntoc.MaxFoldStateKeys)
			markdowntoc.RetainWindowedFoldMap(t.bodyFolded, &t.bodyOffRecency, resp.Nodes, markdowntoc.MaxFoldStateKeys)
		} else {
			markdowntoc.PruneFoldMap(t.tocCollapsed, resp.Nodes)
			markdowntoc.PruneFoldMap(t.bodyFolded, resp.Nodes)
		}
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
	for i, n := range resp.Nodes {
		t.byBlock[n.BlockIndex] = i
	}
	t.appliedValid = true
	t.appliedKey = key

	if hiddenChanged || numberingChanged || docChanged {
		s.laidRevision = -1
	}

	if t.pendingFold >= 0 {
		block := t.pendingFold
		t.pendingFold = -1
		if idx, ok := t.byBlock[block]; ok {
			a.toggleBodySectionFold(p, d, s, idx)
			return
		}
	}

	if t.pendingJump >= 0 && t.pendingJump < len(t.nodes) {
		unfold := markdowntoc.UnfoldKeys(t.nodes, t.pendingJump, t.bodyFolded)
		if len(unfold) > 0 {
			for _, k := range unfold {
				delete(t.bodyFolded, k)
			}
			t.bodyGen++
			s.laidRevision = -1
			a.scheduleMarkdownTOC(p, d, s)
			a.invalidator.Invalidate()
			return
		}
	}

	a.invalidator.Invalidate()
}

func convertCoreTOCResponse(resp core.MarkdownTocResponse) markdowntoc.Response {
	out := markdowntoc.Response{
		Nodes:        make([]markdowntoc.Node, len(resp.Nodes)),
		VisibleRows:  make([]markdowntoc.Row, len(resp.VisibleRows)),
		MatchCount:   resp.MatchCount,
		HiddenBlocks: resp.HiddenBlocks,
		UnfoldKeys:   resp.UnfoldKeys,
	}
	for i, n := range resp.Nodes {
		out.Nodes[i] = markdowntoc.Node{
			Index:           n.Index,
			Key:             n.Key,
			Level:           n.Level,
			Text:            n.Text,
			Number:          n.Number,
			Depth:           n.Depth,
			Parent:          n.Parent,
			HasChildren:     n.HasChildren,
			BlockIndex:      n.BlockIndex,
			SectionEndBlock: n.SectionEndBlock,
			Foldable:        n.Foldable,
			Start:           n.Start,
			Line:            n.Line,
		}
	}
	for i, r := range resp.VisibleRows {
		out.VisibleRows[i] = markdowntoc.Row{
			Index:        r.Index,
			DirectMatch:  r.DirectMatch,
			TocCollapsed: r.TocCollapsed,
			BodyFolded:   r.BodyFolded,
		}
	}
	return out
}

func projectTOCLocal(inputs []core.MarkdownTocHeadingInput, blockCount int, windowed, numbering bool, query string, tocCollapsed, bodyFolded []string) markdowntoc.Response {
	local := make([]markdowntoc.HeadingInput, len(inputs))
	for i, h := range inputs {
		local[i] = markdowntoc.HeadingInput{
			Level:      h.Level,
			Text:       h.Text,
			BlockIndex: h.BlockIndex,
			Start:      h.Start,
			Line:       h.Line,
		}
	}
	return markdowntoc.Project(markdowntoc.Request{
		Headings:     local,
		BlockCount:   blockCount,
		Windowed:     windowed,
		Numbering:    numbering,
		Query:        query,
		TocCollapsed: tocCollapsed,
		BodyFolded:   bodyFolded,
	})
}

func (s *markdownPreviewState) activeHeadingIndex() int {
	if len(s.toc.nodes) == 0 {
		return -1
	}
	if idx, ok := markdowntoc.ActiveHeadingByLayoutTop(s.toc.nodes, s.scroll+markdownSectionLeadPx, s.view.BlockAnchorTop); ok {
		return idx
	}
	if offset, ok := s.view.SourceAtY(s.source, s.scroll+markdownSectionLeadPx); ok {
		return markdowntoc.ActiveHeadingByOffset(s.toc.nodes, offset)
	}
	return 0
}

func (a *App) headingStyleFor(s *markdownPreviewState, blockIndex int) components.MarkdownHeadingStyle {
	style := components.MarkdownHeadingStyle{}
	if s.tocMatchesDoc() {
		idx, ok := s.toc.byBlock[blockIndex]
		if !ok || idx < 0 || idx >= len(s.toc.nodes) {
			return style
		}
		node := s.toc.nodes[idx]
		if node.Foldable {
			style.LeftInset = markdownSectionFoldSlot
		}
		if a.settings.MarkdownHeadingNumbers && node.Number != "" {
			style.Prefix = node.Number
		}
		if node.Foldable && s.toc.bodyFolded[node.Key] {
			style.FoldedBadge = "…"
		}
		return style
	}
	// When the TOC panel is closed and numbering/folding are unused, reserve fold gutter in O(log H).
	if hIdx := s.headingIndexAtBlock(blockIndex); hIdx >= 0 && s.headingFoldable(hIdx) {
		style.LeftInset = markdownSectionFoldSlot
	}
	return style
}

func (s *markdownPreviewState) blockHidden(blockIndex int) bool {
	return s.toc.hidden[blockIndex]
}

// toggleBodySectionFold toggles body folding for the heading at nodeIdx without affecting TOC
// tree collapse state.
func (a *App) toggleBodySectionFold(p *project, d *document, s *markdownPreviewState, nodeIdx int) {
	if !s.tocMatchesDoc() || nodeIdx < 0 || nodeIdx >= len(s.toc.nodes) {
		return
	}
	node := s.toc.nodes[nodeIdx]
	if !node.Foldable {
		return
	}
	s.toc.init()
	if s.toc.bodyFolded[node.Key] {
		delete(s.toc.bodyFolded, node.Key)
	} else {
		s.toc.bodyFolded[node.Key] = true
	}
	s.toc.bodyGen++
	s.laidRevision = -1
	a.scheduleMarkdownTOC(p, d, s)
	a.invalidator.Invalidate()
}

func (a *App) toggleBodySectionFoldByBlock(p *project, d *document, s *markdownPreviewState, blockIndex int) {
	if s.tocMatchesDoc() {
		if idx, ok := s.toc.byBlock[blockIndex]; ok {
			a.toggleBodySectionFold(p, d, s, idx)
			return
		}
		return
	}
	s.toc.pendingFold = blockIndex
	a.scheduleMarkdownTOC(p, d, s)
	a.invalidator.Invalidate()
}

// toggleTOCBranch collapses or expands sub-headings in the TOC tree only; body sections stay untouched.
func (a *App) toggleTOCBranch(p *project, d *document, s *markdownPreviewState, key string) {
	s.toc.init()
	if s.toc.tocCollapsed[key] {
		delete(s.toc.tocCollapsed, key)
	} else {
		s.toc.tocCollapsed[key] = true
	}
	s.toc.tocGen++
	a.scheduleMarkdownTOC(p, d, s)
	a.invalidator.Invalidate()
}

func (a *App) setAllTOCCollapsed(p *project, d *document, s *markdownPreviewState, collapse bool) {
	s.toc.init()
	if collapse {
		for _, n := range s.toc.nodes {
			if n.HasChildren {
				s.toc.tocCollapsed[n.Key] = true
			}
		}
	} else {
		if s.windowed {
			for _, n := range s.toc.nodes {
				delete(s.toc.tocCollapsed, n.Key)
			}
		} else {
			clear(s.toc.tocCollapsed)
		}
	}
	s.toc.tocGen++
	a.scheduleMarkdownTOC(p, d, s)
	a.invalidator.Invalidate()
}

// jumpMarkdownHeading jumps to heading index, automatically unfolding any collapsed body ancestor
// sections and the target section itself before scrolling to its laid-out top.
func (a *App) jumpMarkdownHeading(p *project, d *document, s *markdownPreviewState, index int) {
	if index < 0 || index >= len(s.headings) {
		return
	}
	if s.web != nil {
		s.jump(d, index)
		return
	}
	if len(s.toc.bodyFolded) == 0 {
		s.jump(d, index)
		return
	}
	if !s.tocMatchesDoc() {
		s.toc.pendingJump = index
		a.scheduleMarkdownTOC(p, d, s)
		a.invalidator.Invalidate()
		return
	}
	unfold := markdowntoc.UnfoldKeys(s.toc.nodes, index, s.toc.bodyFolded)
	if len(unfold) > 0 {
		s.toc.init()
		for _, key := range unfold {
			delete(s.toc.bodyFolded, key)
		}
		s.toc.bodyGen++
		s.laidRevision = -1
		s.toc.pendingJump = index
		a.scheduleMarkdownTOC(p, d, s)
		a.invalidator.Invalidate()
		return
	}
	s.jump(d, index)
}

// unfoldMarkdownLine unfolds any collapsed body section hiding 0-based file line without changing scroll.
func (a *App) unfoldMarkdownLine(p *project, d *document, s *markdownPreviewState, line int) bool {
	if s.web != nil || s.windowed || len(s.toc.bodyFolded) == 0 || !s.tocMatchesDoc() {
		return false
	}
	targetLine := line + 1
	idx := s.headingIndexAtLine(targetLine)
	if idx < 0 {
		idx = markdowntoc.ActiveHeadingByLine(s.toc.nodes, targetLine)
	}
	if idx < 0 {
		return false
	}
	unfold := markdowntoc.UnfoldKeys(s.toc.nodes, idx, s.toc.bodyFolded)
	if len(unfold) == 0 {
		return false
	}
	for _, k := range unfold {
		delete(s.toc.bodyFolded, k)
	}
	s.toc.bodyGen++
	s.laidRevision = -1
	a.scheduleMarkdownTOC(p, d, s)
	a.invalidator.Invalidate()
	return true
}

// showMarkdownLine navigates the native preview to 0-based file line, unfolding any collapsed
// body section hiding that line (for example when triggered from the workbench Structure panel).
func (a *App) showMarkdownLine(p *project, d *document, s *markdownPreviewState, line int) {
	if s.web != nil {
		s.showLine(d, line)
		return
	}
	targetLine := line + 1
	if !s.windowed {
		if idx := s.headingIndexAtLine(targetLine); idx >= 0 {
			a.jumpMarkdownHeading(p, d, s, idx)
			return
		}
		if a.unfoldMarkdownLine(p, d, s, line) {
			s.pendingLine = line
			return
		}
	}
	s.showLine(d, line)
}

func (s *markdownPreviewState) headingIndexAtLine(line int) int {
	for i, h := range s.headings {
		if int(h.line) == line {
			return i
		}
	}
	return -1
}

// declareSectionFoldOverlays declares fold/unfold buttons only for visible foldable headings,
// using binary search on laid-out heading Y coordinates so frames remain O(log H + visible).
func (a *App) declareSectionFoldOverlays(p *project, d *document, s *markdownPreviewState) {
	if s.area.Width <= 0 || s.area.Height <= 0 || len(s.headings) == 0 {
		return
	}
	laid := s.view.Headings()
	if len(laid) == 0 {
		return
	}
	lang := a.language()
	originX := s.paintX
	if originX == 0 {
		originX = s.area.X + markdownPadding
	}
	originY := s.area.Y + markdownPadding - s.scroll
	tocReady := s.tocMatchesDoc()

	start := sort.Search(len(laid), func(i int) bool {
		y := originY + laid[i].Bounds.Y + max((laid[i].LineHeight-18)*0.5, 0)
		return y+18 >= s.area.Y
	})
	for i := start; i < len(laid); i++ {
		h := laid[i]
		y := originY + h.Bounds.Y + max((h.LineHeight-18)*0.5, 0)
		if y > s.area.Y+s.area.Height {
			break
		}
		var (
			foldable bool
			folded   bool
		)
		if tocReady {
			nodeIdx, ok := s.toc.byBlock[h.Block]
			if !ok || nodeIdx < 0 || nodeIdx >= len(s.toc.nodes) {
				continue
			}
			node := s.toc.nodes[nodeIdx]
			foldable = node.Foldable
			folded = s.toc.bodyFolded[node.Key]
		} else {
			hIdx := s.headingIndexAtBlock(h.Block)
			if hIdx < 0 {
				continue
			}
			foldable = s.headingFoldable(hIdx)
		}
		if !foldable {
			continue
		}
		icon := icons.ChevronDown
		label := i18n.Shared(lang, "desktop.markdown.sectionFold")
		if folded {
			icon = icons.ChevronRight
			label = i18n.Shared(lang, "desktop.markdown.sectionUnfold")
		}
		bounds := ui.Rect{
			X:      originX + h.Bounds.X,
			Y:      y,
			Width:  18,
			Height: 18,
		}
		blockIdx := h.Block
		ui.Key("md-section-fold-" + strconv.Itoa(h.Block))
		ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: bounds}).Children(func() {
			ui.Part("section-fold-" + strconv.Itoa(h.Block))
			btn := ui.ButtonBase(label).Fill().Center().Radius(a.theme.Metrics.RadiusItem()).
				Hover(ui.Look{}.Background(a.colors.Hover)).
				Pressed(ui.Look{}.Background(a.colors.Active)).
				Focus(ui.Look{}.Ring(2, a.theme.Ring)).
				Tooltip(label)
			btn.Children(func() {
				ui.Icon(icon).Size(12, 12).Color(a.colors.Subtle)
			})
			if btn.Clicked() {
				ui.After(func() { a.toggleBodySectionFoldByBlock(p, d, s, blockIdx) })
			}
		})
	}
}

// declareNativeTOCPanel renders the native Markdown table of contents (search, numbering toggle,
// expand/collapse all, windowed range caption, and virtualized collapsible tree list).
// When closeOnJump is true (narrow overlay), jumping to a heading closes the TOC.
func (a *App) declareNativeTOCPanel(p *project, d *document, s *markdownPreviewState, closeOnJump bool, maxListHeight float32) {
	a.scheduleMarkdownTOC(p, d, s)
	lang := a.language()
	title := i18n.Shared(lang, "desktop.markdown.contents")

	// Header: title, heading numbering toggle, expand/collapse all, close button.
	ui.Row().FillWidth().Height(32).Shrink(0).PadSides(0, 6, 0, 10).Items(ui.Center).Gap(2).Children(func() {
		ui.Text(title).FontSize(11.5).Weight(gfx.WeightMedium).Color(a.colors.Subtle).Grow(1).Shrink(1)
		numLabel := i18n.Shared(lang, "desktop.markdown.tocNumberingToggle")
		ui.Part("toc-numbering")
		numBtn := ui.ButtonBase(numLabel).Size(shellHideSize, shellHideSize).Shrink(0).Center().
			Radius(a.theme.Metrics.RadiusItem()).
			Pressed(ui.Look{}.Background(a.colors.Active)).
			Focus(ui.Look{}.Ring(2, a.theme.Ring)).
			Tooltip(numLabel)
		numInk := a.colors.Subtle
		if a.settings.MarkdownHeadingNumbers {
			numBtn = numBtn.Background(a.colors.Active)
			numInk = a.colors.Text
		} else {
			numBtn = numBtn.Hover(ui.Look{}.Background(a.colors.Hover))
		}
		numBtn.Children(func() {
			ui.Text("1.").FontSize(11).Weight(gfx.WeightMedium).Color(numInk)
		})
		if numBtn.Clicked() {
			ui.After(func() { a.setMarkdownHeadingNumbers(!a.settings.MarkdownHeadingNumbers) })
		}
		hasBranches := false
		for _, n := range s.toc.nodes {
			if n.HasChildren {
				hasBranches = true
				break
			}
		}
		filtering := strings.TrimSpace(s.toc.filter) != ""
		ui.Part("toc-expand-all")
		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.markdown.tocExpandAll"), icons.ChevronsUpDown, false, !hasBranches || filtering); hit {
			ui.After(func() { a.setAllTOCCollapsed(p, d, s, false) })
		}
		ui.Part("toc-collapse-all")
		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.markdown.tocCollapseAll"), icons.ChevronsDownUp, false, !hasBranches || filtering); hit {
			ui.After(func() { a.setAllTOCCollapsed(p, d, s, true) })
		}
		ui.Part("toc-close")
		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.markdown.tocClose"), icons.X, false, false); hit {
			ui.After(func() { s.showContents(false) })
		}
	})
	ui.Row().FillWidth().Height(1).Shrink(0).Background(a.colors.Line)

	// Window range caption for > 1 MiB windowed documents.
	if s.windowed && s.totalLines > 0 {
		rangeText := i18n.SharedFormat(lang, "desktop.markdown.tocWindowRange", map[string]string{
			"start": strconv.Itoa(s.windowStartLine),
			"end":   strconv.Itoa(s.windowEndLine),
			"total": strconv.Itoa(s.totalLines),
		})
		helpText := i18n.Shared(lang, "desktop.markdown.tocWindowRangeHelp")
		ui.Part("toc-window-range")
		ui.Row().FillWidth().Shrink(0).PadSides(5, 8, 5, 10).Gap(6).Items(ui.Center).Background(a.colors.Panel).Children(func() {
			ui.Text(rangeText).FontSize(11).Color(a.colors.Subtle).Ellipsis().Grow(1).Shrink(1)
			infoBtn := ui.ButtonBase(helpText).Size(16, 16).Shrink(0).Center().Radius(8).
				Hover(ui.Look{}.Background(a.colors.Hover)).
				Focus(ui.Look{}.Ring(2, a.theme.Ring)).
				Tooltip(helpText)
			infoBtn.Children(func() {
				ui.Icon(icons.Info).Size(12, 12).Color(a.colors.Subtle)
			})
		})
		ui.Row().FillWidth().Height(1).Shrink(0).Background(a.colors.Line)
	}

	// Empty state when the document (or current window) has no headings.
	if len(s.headings) == 0 {
		ui.Column().FillWidth().Pad(16).Center().Children(func() {
			ui.Text(i18n.Shared(lang, "desktop.markdown.tocEmpty")).FontSize(12).Color(a.colors.Subtle)
		})
		return
	}

	// Search input with clear button and match count.
	searchLabel := i18n.Shared(lang, "desktop.markdown.tocSearch")
	ui.Row().FillWidth().Shrink(0).PadSides(6, 8, 4, 8).Gap(6).Items(ui.Center).Children(func() {
		ui.Part("toc-search")
		prevFilter := s.toc.filter
		field := ui.TextField(&s.toc.filter, searchLabel, searchLabel).Icon(icons.Search).Grow(1).MinWidth(0)
		if s.toc.filter != "" {
			field = field.Action(icons.X, i18n.Shared(lang, "native.clearSearch"))
			if field.ActionClicked() {
				ui.After(func() {
					s.toc.filter = ""
					a.scheduleMarkdownTOC(p, d, s)
				})
			}
		}
		if s.toc.filter != prevFilter {
			a.scheduleMarkdownTOC(p, d, s)
		}
		if strings.TrimSpace(s.toc.filter) != "" && s.toc.appliedValid && s.toc.appliedKey.query == s.toc.filter {
			countText := i18n.SharedFormat(lang, "desktop.markdown.tocMatchCount", map[string]string{
				"matched": strconv.Itoa(s.toc.matchCount),
				"total":   strconv.Itoa(len(s.toc.nodes)),
			})
			ui.Text(countText).FontSize(11).Color(a.colors.Subtle).Shrink(0)
		}
	})

	if len(s.toc.rows) == 0 {
		if s.toc.appliedValid && s.toc.appliedKey.query == s.toc.filter && len(s.toc.nodes) > 0 {
			ui.Column().FillWidth().Pad(16).Center().Children(func() {
				ui.Text(i18n.Shared(lang, "desktop.markdown.tocNoMatches")).FontSize(12).Color(a.colors.Subtle)
			})
		}
		return
	}

	activeIdx := s.activeHeadingIndex()
	activeRow, activeDirect := markdowntoc.VisibleActiveRow(s.toc.nodes, s.toc.rows, activeIdx)
	filtering := strings.TrimSpace(s.toc.filter) != ""
	jumpNode := -1
	toggleKey := ""
	unfoldBodyNode := -1

	list := ui.List(&s.toc.list, len(s.toc.rows), func(row ui.ListRow) {
		r := s.toc.rows[row.Index]
		node := s.toc.nodes[r.Index]
		indent := markdownContentsInset + float32(node.Depth)*markdownContentsIndent
		isActive := row.Index == activeRow

		ink := a.colors.Text
		if !r.DirectMatch {
			ink = a.colors.Subtle
		} else if isActive {
			ink = a.colors.Accent
		}

		row.Element.FillWidth().Height(markdownTOCRowHeight).PadSides(0, markdownContentsInset, 0, indent).
			Items(ui.Center).Gap(2).Radius(a.theme.Metrics.RadiusItem()).
			Hover(ui.Look{}.Background(a.colors.Hover))
		if isActive {
			if activeDirect {
				row.Element = row.Element.Background(a.colors.Selection)
			} else {
				row.Element = row.Element.Background(a.colors.Hover)
			}
		}

		toggledHere := false
		row.Element.Children(func() {
			if node.HasChildren && !filtering {
				branchLabel := i18n.Shared(lang, "desktop.markdown.tocCollapseBranch")
				chevron := icons.ChevronDown
				if r.TocCollapsed {
					branchLabel = i18n.Shared(lang, "desktop.markdown.tocExpandBranch")
					chevron = icons.ChevronRight
				}
				ui.Part("toc-branch-" + strconv.Itoa(node.Index))
				toggle := ui.ButtonBase(branchLabel).Size(markdownTOCChevronSlot, markdownTOCChevronSlot).
					Shrink(0).Center().Radius(a.theme.Metrics.RadiusItem()).
					Hover(ui.Look{}.Background(a.colors.Active)).
					Tooltip(branchLabel)
				toggle.Children(func() {
					ui.Icon(chevron).Size(12, 12).Color(a.colors.Subtle)
				})
				if toggle.Clicked() {
					toggleKey = node.Key
					toggledHere = true
				}
			} else {
				ui.Row().Size(markdownTOCChevronSlot, 1).Shrink(0)
			}

			if a.settings.MarkdownHeadingNumbers && node.Number != "" {
				ui.Text(node.Number).FontSize(11.5).Color(a.colors.Subtle).Shrink(0)
			}
			ui.Text(node.Text).FontSize(12.5).Color(ink).Ellipsis().Grow(1).Shrink(1)
			if r.BodyFolded {
				hint := i18n.Shared(lang, "desktop.markdown.sectionFoldedHint")
				ui.Part("toc-body-fold-" + strconv.Itoa(node.Index))
				badge := ui.ButtonBase(hint).Size(16, 16).Shrink(0).Center().
					Radius(a.theme.Metrics.RadiusItem()).
					Hover(ui.Look{}.Background(a.colors.Active)).
					Tooltip(hint)
				badge.Children(func() {
					ui.Icon(icons.ChevronsDownUp).Size(11, 11).Color(a.colors.Subtle)
				})
				if badge.Clicked() {
					unfoldBodyNode = node.Index
					toggledHere = true
				}
			}
		})
		if !toggledHere && row.Element.Clicked() {
			jumpNode = node.Index
		}
	}).Scrollbars().Label(title)

	if maxListHeight > 0 {
		h := min(float32(len(s.toc.rows))*markdownTOCRowHeight, maxListHeight)
		list.FillWidth().Height(h)
	} else {
		list.Fill()
	}

	if rowIdx, ok := s.toc.list.Submitted(); ok && rowIdx >= 0 && rowIdx < len(s.toc.rows) {
		jumpNode = s.toc.rows[rowIdx].Index
	}
	if toggleKey != "" {
		k := toggleKey
		ui.After(func() { a.toggleTOCBranch(p, d, s, k) })
		return
	}
	if unfoldBodyNode >= 0 {
		idx := unfoldBodyNode
		ui.After(func() { a.toggleBodySectionFold(p, d, s, idx) })
		return
	}
	if jumpNode >= 0 && jumpNode < len(s.headings) {
		target := jumpNode
		ui.After(func() {
			if closeOnJump {
				s.showContents(false)
			}
			a.jumpMarkdownHeading(p, d, s, target)
		})
	}
}
