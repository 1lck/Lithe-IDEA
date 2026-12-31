package workbench

import (
	"context"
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

// markdownTOCState holds the native Markdown preview's floating TOC tree, search filter,
// independent TOC collapse state, and independent body section fold state.
type markdownTOCState struct {
	filter       string
	tocCollapsed map[string]bool
	bodyFolded   map[string]bool
	tocGen       uint64
	bodyGen      uint64

	// Cache coordinates for the latest Core/local projection.
	valid           bool
	cachedRev       int
	cachedWindowed  bool
	cachedWindow    markdownWindow
	cachedQuery     string
	cachedNumbering bool
	cachedTocGen    uint64
	cachedBodyGen   uint64

	nodes      []markdowntoc.Node
	rows       []markdowntoc.Row
	matchCount int
	hidden     map[int]bool
	byBlock    map[int]int

	list        ui.ListState
	pendingJump int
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
	t.filter = ""
	clear(t.tocCollapsed)
	clear(t.bodyFolded)
	t.tocGen++
	t.bodyGen++
	t.valid = false
	t.nodes = t.nodes[:0]
	t.rows = t.rows[:0]
	t.matchCount = 0
	clear(t.hidden)
	clear(t.byBlock)
	t.list = ui.ListState{}
	t.pendingJump = -1
}

// setMarkdownHeadingNumbers saves the user's choice of hierarchical heading numbering in native
// Markdown previews and immediately re-lays out open native Markdown tabs.
func (a *App) setMarkdownHeadingNumbers(value bool) {
	if a.settings.MarkdownHeadingNumbers == value {
		return
	}
	a.settings.MarkdownHeadingNumbers = value
	a.saveSettings()
	if p := a.project; p != nil {
		for _, d := range p.docs.list {
			if d.markdown != nil {
				d.markdown.laidRevision = -1
				d.markdown.toc.valid = false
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

func (s *markdownPreviewState) tocHeadingInputs() []markdowntoc.HeadingInput {
	inputs := make([]markdowntoc.HeadingInput, len(s.headings))
	for i, h := range s.headings {
		inputs[i] = markdowntoc.HeadingInput{
			Level:      h.level,
			Text:       h.text,
			BlockIndex: h.blockIndex,
			Start:      h.start,
			Line:       int(h.line),
		}
	}
	return inputs
}

func (a *App) projectMarkdownTOC(s *markdownPreviewState, jumpIndex *int) markdowntoc.Response {
	// Prose-only edits have no sections to project. The caller still
	// clears stale rows, hidden blocks and fold keys after the last heading goes.
	if len(s.headings) == 0 {
		return markdowntoc.Response{}
	}
	inputs := s.tocHeadingInputs()
	tocCollapsed := markdowntoc.SortedKeys(s.toc.tocCollapsed)
	bodyFolded := markdowntoc.SortedKeys(s.toc.bodyFolded)

	if kernel, ok := a.kernel.(markdownTocKernel); ok {
		coreInputs := make([]core.MarkdownTocHeadingInput, len(inputs))
		for i, h := range inputs {
			coreInputs[i] = core.MarkdownTocHeadingInput{
				Level:      h.Level,
				Text:       h.Text,
				BlockIndex: h.BlockIndex,
				Start:      h.Start,
				Line:       h.Line,
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), kernelCallTimeout)
		resp, err := kernel.MarkdownToc(ctx, core.MarkdownTocRequest{
			Headings:     coreInputs,
			BlockCount:   len(s.doc.Blocks),
			Numbering:    a.settings.MarkdownHeadingNumbers,
			Query:        s.toc.filter,
			TocCollapsed: tocCollapsed,
			BodyFolded:   bodyFolded,
			JumpIndex:    jumpIndex,
		})
		cancel()
		if err == nil {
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
		a.operationFailed("markdown_toc", err)
	}

	return markdowntoc.Project(markdowntoc.Request{
		Headings:     inputs,
		BlockCount:   len(s.doc.Blocks),
		Numbering:    a.settings.MarkdownHeadingNumbers,
		Query:        s.toc.filter,
		TocCollapsed: tocCollapsed,
		BodyFolded:   bodyFolded,
		JumpIndex:    jumpIndex,
	})
}

// ensureMarkdownTOC refreshes the cached Core TOC projection whenever the document revision,
// window, search filter, numbering setting, or fold generations changed.
func (a *App) ensureMarkdownTOC(s *markdownPreviewState) {
	t := &s.toc
	t.init()
	numbering := a.settings.MarkdownHeadingNumbers
	if t.valid &&
		t.cachedRev == s.revision &&
		t.cachedWindowed == s.windowed &&
		t.cachedWindow == s.shown &&
		t.cachedQuery == t.filter &&
		t.cachedNumbering == numbering &&
		t.cachedTocGen == t.tocGen &&
		t.cachedBodyGen == t.bodyGen {
		return
	}
	docChanged := !t.valid || t.cachedRev != s.revision || t.cachedWindowed != s.windowed || t.cachedWindow != s.shown
	resp := a.projectMarkdownTOC(s, nil)
	if docChanged {
		treeEvicted := markdowntoc.PruneFoldMap(t.tocCollapsed, resp.Nodes)
		bodyEvicted := markdowntoc.PruneFoldMap(t.bodyFolded, resp.Nodes)
		if treeEvicted || bodyEvicted {
			resp = a.projectMarkdownTOC(s, nil)
		}
	}
	t.nodes = resp.Nodes
	t.rows = resp.VisibleRows
	t.matchCount = resp.MatchCount
	clear(t.hidden)
	for _, b := range resp.HiddenBlocks {
		t.hidden[b] = true
	}
	clear(t.byBlock)
	for i, n := range resp.Nodes {
		t.byBlock[n.BlockIndex] = i
	}
	t.valid = true
	t.cachedRev = s.revision
	t.cachedWindowed = s.windowed
	t.cachedWindow = s.shown
	t.cachedQuery = t.filter
	t.cachedNumbering = numbering
	t.cachedTocGen = t.tocGen
	t.cachedBodyGen = t.bodyGen
}

func (s *markdownPreviewState) activeHeadingIndex() int {
	if len(s.toc.nodes) == 0 {
		return -1
	}
	if offset, ok := s.view.SourceAtY(s.source, s.scroll+markdownSectionLeadPx); ok {
		return markdowntoc.ActiveHeadingByOffset(s.toc.nodes, offset)
	}
	return 0
}

func (a *App) headingStyleFor(s *markdownPreviewState, blockIndex int) components.MarkdownHeadingStyle {
	idx, ok := s.toc.byBlock[blockIndex]
	if !ok || idx < 0 || idx >= len(s.toc.nodes) {
		return components.MarkdownHeadingStyle{}
	}
	node := s.toc.nodes[idx]
	style := components.MarkdownHeadingStyle{}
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

func (s *markdownPreviewState) blockHidden(blockIndex int) bool {
	return s.toc.hidden[blockIndex]
}

// toggleBodySectionFold toggles body folding for the heading at nodeIdx without affecting TOC
// tree collapse state.
func (a *App) toggleBodySectionFold(s *markdownPreviewState, nodeIdx int) {
	if nodeIdx < 0 || nodeIdx >= len(s.toc.nodes) {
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
	s.toc.valid = false
	s.laidRevision = -1
	a.invalidator.Invalidate()
}

// toggleTOCBranch collapses or expands sub-headings in the TOC tree only; body sections stay untouched.
func (a *App) toggleTOCBranch(s *markdownPreviewState, key string) {
	s.toc.init()
	if s.toc.tocCollapsed[key] {
		delete(s.toc.tocCollapsed, key)
	} else {
		s.toc.tocCollapsed[key] = true
	}
	s.toc.tocGen++
	s.toc.valid = false
	a.invalidator.Invalidate()
}

func (a *App) setAllTOCCollapsed(s *markdownPreviewState, collapse bool) {
	s.toc.init()
	clear(s.toc.tocCollapsed)
	if collapse {
		for _, n := range s.toc.nodes {
			if n.HasChildren {
				s.toc.tocCollapsed[n.Key] = true
			}
		}
	}
	s.toc.tocGen++
	s.toc.valid = false
	a.invalidator.Invalidate()
}

// jumpMarkdownHeading jumps to heading index, automatically unfolding any collapsed body ancestor
// sections and the target section itself before scrolling to its laid-out top.
func (a *App) jumpMarkdownHeading(d *document, s *markdownPreviewState, index int) {
	if index < 0 || index >= len(s.headings) {
		return
	}
	if s.web != nil {
		s.jump(d, index)
		return
	}
	a.ensureMarkdownTOC(s)
	resp := a.projectMarkdownTOC(s, &index)
	if len(resp.UnfoldKeys) > 0 {
		s.toc.init()
		for _, key := range resp.UnfoldKeys {
			delete(s.toc.bodyFolded, key)
		}
		s.toc.bodyGen++
		s.toc.valid = false
		s.laidRevision = -1
		s.toc.pendingJump = index
		a.invalidator.Invalidate()
		return
	}
	s.jump(d, index)
}

// declareSectionFoldOverlays declares fold/unfold buttons only for visible foldable headings.
func (a *App) declareSectionFoldOverlays(s *markdownPreviewState) {
	if s.area.Width <= 0 || s.area.Height <= 0 || len(s.toc.nodes) == 0 {
		return
	}
	lang := a.language()
	originX := s.area.X + markdownPadding
	originY := s.area.Y + markdownPadding - s.scroll
	for _, h := range s.view.Headings() {
		nodeIdx, ok := s.toc.byBlock[h.Block]
		if !ok || nodeIdx < 0 || nodeIdx >= len(s.toc.nodes) {
			continue
		}
		node := s.toc.nodes[nodeIdx]
		if !node.Foldable {
			continue
		}
		y := originY + h.Bounds.Y + max((h.LineHeight-18)*0.5, 0)
		if y+18 < s.area.Y || y > s.area.Y+s.area.Height {
			continue
		}
		folded := s.toc.bodyFolded[node.Key]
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
		idx := nodeIdx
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
				ui.After(func() { a.toggleBodySectionFold(s, idx) })
			}
		})
	}
}

// declareNativeTOCPanel renders the native Markdown table of contents (search, numbering toggle,
// expand/collapse all, windowed range caption, and virtualized collapsible tree list).
// When closeOnJump is true (narrow overlay), jumping to a heading closes the TOC.
func (a *App) declareNativeTOCPanel(d *document, s *markdownPreviewState, closeOnJump bool, maxListHeight float32) {
	a.ensureMarkdownTOC(s)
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
			ui.After(func() { a.setAllTOCCollapsed(s, false) })
		}
		ui.Part("toc-collapse-all")
		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.markdown.tocCollapseAll"), icons.ChevronsDownUp, false, !hasBranches || filtering); hit {
			ui.After(func() { a.setAllTOCCollapsed(s, true) })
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
	if len(s.toc.nodes) == 0 {
		ui.Column().FillWidth().Pad(16).Center().Children(func() {
			ui.Text(i18n.Shared(lang, "desktop.markdown.tocEmpty")).FontSize(12).Color(a.colors.Subtle)
		})
		return
	}

	// Search input with clear button and match count.
	searchLabel := i18n.Shared(lang, "desktop.markdown.tocSearch")
	ui.Row().FillWidth().Shrink(0).PadSides(6, 8, 4, 8).Gap(6).Items(ui.Center).Children(func() {
		ui.Part("toc-search")
		field := ui.TextField(&s.toc.filter, searchLabel, searchLabel).Icon(icons.Search).Grow(1).MinWidth(0)
		if s.toc.filter != "" {
			field = field.Action(icons.X, i18n.Shared(lang, "native.clearSearch"))
			if field.ActionClicked() {
				ui.After(func() { s.toc.filter = ""; s.toc.valid = false })
			}
		}
		a.ensureMarkdownTOC(s)
		if strings.TrimSpace(s.toc.filter) != "" {
			countText := i18n.SharedFormat(lang, "desktop.markdown.tocMatchCount", map[string]string{
				"matched": strconv.Itoa(s.toc.matchCount),
				"total":   strconv.Itoa(len(s.toc.nodes)),
			})
			ui.Text(countText).FontSize(11).Color(a.colors.Subtle).Shrink(0)
		}
	})

	if len(s.toc.rows) == 0 {
		ui.Column().FillWidth().Pad(16).Center().Children(func() {
			ui.Text(i18n.Shared(lang, "desktop.markdown.tocNoMatches")).FontSize(12).Color(a.colors.Subtle)
		})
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
		ui.After(func() { a.toggleTOCBranch(s, k) })
		return
	}
	if unfoldBodyNode >= 0 {
		idx := unfoldBodyNode
		ui.After(func() { a.toggleBodySectionFold(s, idx) })
		return
	}
	if jumpNode >= 0 && jumpNode < len(s.headings) {
		target := jumpNode
		ui.After(func() {
			if closeOnJump {
				s.showContents(false)
			}
			a.jumpMarkdownHeading(d, s, target)
		})
	}
}
