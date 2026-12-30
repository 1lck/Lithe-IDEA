package main

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdowntoc"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	studioSectionFoldSlot float32 = 20
	studioTOCChevronSlot  float32 = 18
	studioTOCSidebarWidth float32 = 248
)

type studioTOCState struct {
	filter       string
	tocCollapsed map[string]bool
	bodyFolded   map[string]bool
	tocGen       uint64
	bodyGen      uint64

	valid           bool
	cachedSeq       uint64
	cachedQuery     string
	cachedNumbering bool
	cachedTocGen    uint64
	cachedBodyGen   uint64

	nodes      []markdowntoc.Node
	rows       []markdowntoc.Row
	matchCount int
	hidden     map[int]bool
	byBlock    map[int]int

	pendingJump int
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
}

func (t *studioTOCState) reset() {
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
	t.pendingJump = -1
}

func (w *previewWindow) showHeadingNumbers() bool {
	return w.m.settings.get().ShowHeadingNumbers
}

func (w *previewWindow) tocInputs() []markdowntoc.HeadingInput {
	inputs := make([]markdowntoc.HeadingInput, len(w.headings))
	for i, h := range w.headings {
		inputs[i] = markdowntoc.HeadingInput{
			Level:      h.level,
			Text:       h.text,
			BlockIndex: h.blockIndex,
			Start:      h.start,
			Line:       h.line,
		}
	}
	return inputs
}

func (w *previewWindow) ensureTOC() {
	t := &w.toc
	t.init()
	numbering := w.showHeadingNumbers()
	if t.valid &&
		t.cachedSeq == w.docSeq &&
		t.cachedQuery == t.filter &&
		t.cachedNumbering == numbering &&
		t.cachedTocGen == t.tocGen &&
		t.cachedBodyGen == t.bodyGen {
		return
	}
	docChanged := !t.valid || t.cachedSeq != w.docSeq
	inputs := w.tocInputs()
	resp := markdowntoc.Project(markdowntoc.Request{
		Headings:     inputs,
		BlockCount:   len(w.doc.Blocks),
		Numbering:    numbering,
		Query:        t.filter,
		TocCollapsed: markdowntoc.SortedKeys(t.tocCollapsed),
		BodyFolded:   markdowntoc.SortedKeys(t.bodyFolded),
	})
	if docChanged {
		markdowntoc.PruneFoldMap(t.tocCollapsed, resp.Nodes)
		markdowntoc.PruneFoldMap(t.bodyFolded, resp.Nodes)
		resp = markdowntoc.Project(markdowntoc.Request{
			Headings:     inputs,
			BlockCount:   len(w.doc.Blocks),
			Numbering:    numbering,
			Query:        t.filter,
			TocCollapsed: markdowntoc.SortedKeys(t.tocCollapsed),
			BodyFolded:   markdowntoc.SortedKeys(t.bodyFolded),
		})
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
	t.cachedSeq = w.docSeq
	t.cachedQuery = t.filter
	t.cachedNumbering = numbering
	t.cachedTocGen = t.tocGen
	t.cachedBodyGen = t.bodyGen
}

func (w *previewWindow) headingStyleFor(blockIndex int) components.MarkdownHeadingStyle {
	w.ensureTOC()
	idx, ok := w.toc.byBlock[blockIndex]
	if !ok || idx < 0 || idx >= len(w.toc.nodes) {
		return components.MarkdownHeadingStyle{}
	}
	node := w.toc.nodes[idx]
	style := components.MarkdownHeadingStyle{}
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

func (w *previewWindow) blockHidden(blockIndex int) bool {
	return w.toc.hidden[blockIndex]
}

func (w *previewWindow) toggleBodySectionFold(nodeIdx int) {
	w.ensureTOC()
	if nodeIdx < 0 || nodeIdx >= len(w.toc.nodes) {
		return
	}
	node := w.toc.nodes[nodeIdx]
	if !node.Foldable {
		return
	}
	w.toc.init()
	if w.toc.bodyFolded[node.Key] {
		delete(w.toc.bodyFolded, node.Key)
	} else {
		w.toc.bodyFolded[node.Key] = true
	}
	w.toc.bodyGen++
	w.toc.valid = false
	w.laidWidth = -1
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
	w.toc.valid = false
	if w.wakes != nil {
		w.wakes.Invalidate()
	}
}

func (w *previewWindow) setAllTOCCollapsed(collapse bool) {
	w.ensureTOC()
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
	w.toc.valid = false
	if w.wakes != nil {
		w.wakes.Invalidate()
	}
}

func (w *previewWindow) unfoldBodyForJump(idx int) bool {
	w.ensureTOC()
	if idx < 0 || idx >= len(w.toc.nodes) || len(w.toc.bodyFolded) == 0 {
		return false
	}
	resp := markdowntoc.Project(markdowntoc.Request{
		Headings:     w.tocInputs(),
		BlockCount:   len(w.doc.Blocks),
		Numbering:    w.showHeadingNumbers(),
		Query:        w.toc.filter,
		TocCollapsed: markdowntoc.SortedKeys(w.toc.tocCollapsed),
		BodyFolded:   markdowntoc.SortedKeys(w.toc.bodyFolded),
		JumpIndex:    &idx,
	})
	if len(resp.UnfoldKeys) == 0 {
		return false
	}
	for _, key := range resp.UnfoldKeys {
		delete(w.toc.bodyFolded, key)
	}
	w.toc.bodyGen++
	w.toc.valid = false
	w.laidWidth = -1
	return true
}

func (w *previewWindow) declareSectionFoldOverlays(look windowLook) {
	if w.area.Width <= 0 || w.area.Height <= 0 {
		return
	}
	w.ensureTOC()
	if len(w.toc.nodes) == 0 {
		return
	}
	originY := w.area.Y + previewPadding - w.scroll
	c := look.Colors
	for _, h := range w.view.Headings() {
		nodeIdx, ok := w.toc.byBlock[h.Block]
		if !ok || nodeIdx < 0 || nodeIdx >= len(w.toc.nodes) {
			continue
		}
		node := w.toc.nodes[nodeIdx]
		if !node.Foldable {
			continue
		}
		y := originY + h.Bounds.Y + max((h.LineHeight-18)*0.5, 0)
		if y+18 < w.area.Y || y > w.area.Y+w.area.Height {
			continue
		}
		folded := w.toc.bodyFolded[node.Key]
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
		idx := nodeIdx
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
				w.toggleBodySectionFold(idx)
			}
		})
	}
}

func (w *previewWindow) declareTOCPanel(look windowLook, listState *ui.ListState, closeOnJump bool, showPin bool, maxHeight float32) {
	w.syncPreview()
	w.ensureTOC()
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

	// Header row with numbering toggle, expand/collapse all, and pin/unpin.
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
			if err := w.m.settings.update(func(s *moduleSettings) { s.ShowHeadingNumbers = !numbering }); err != nil {
				w.reportSettingsSaveError(err)
			} else {
				w.clearSettingsSaveError()
				w.toc.valid = false
				w.laidWidth = -1
			}
			w.wakes.Invalidate()
		}
		if w.codeButton("outline-expand-all", tr(w.lang, "outline.expandAll"), icons.ChevronsUpDown, false, !hasBranches || filtering, look).Clicked() {
			w.setAllTOCCollapsed(false)
		}
		if w.codeButton("outline-collapse-all", tr(w.lang, "outline.collapseAll"), icons.ChevronsDownUp, false, !hasBranches || filtering, look).Clicked() {
			w.setAllTOCCollapsed(true)
		}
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
			if w.codeButton("outline-unpin", tr(w.lang, "outline.unpin"), icons.X, false, false, look).Clicked() {
				w.outlinePinned = false
				w.wakes.Invalidate()
			}
		}
	})
	ui.Row().FillWidth().Height(1).Shrink(0).Background(c.Line)

	// Large-file layout cap notice when document exceeds live/preview line limits.
	totalLines := w.fileLine(max(len(w.lineStarts)-1, 0)) + 1
	if w.liveTooLarge() || totalLines > 20000 {
		rangeText := trFormat(w.lang, "outline.windowRange", map[string]string{
			"shown": strconv.Itoa(min(totalLines, 20000)),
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

	if len(w.toc.nodes) == 0 {
		ui.Column().FillWidth().Center().Pad(16).Children(func() {
			ui.Text(tr(w.lang, "outline.empty")).FontSize(12).Color(c.Subtle)
		})
		return
	}

	// Search bar.
	searchLabel := tr(w.lang, "outline.search")
	ui.Row().FillWidth().Shrink(0).PadSides(6, 8, 4, 8).Gap(6).Items(ui.Center).Children(func() {
		ui.Part("outline-search")
		field := ui.TextField(&w.toc.filter, searchLabel, searchLabel).Icon(icons.Search).Grow(1).MinWidth(0)
		if w.toc.filter != "" {
			field = field.Action(icons.X, tr(w.lang, "outline.clearSearch"))
			if field.ActionClicked() {
				w.toc.filter = ""
				w.toc.valid = false
				w.wakes.Invalidate()
			}
		}
		w.ensureTOC()
		if strings.TrimSpace(w.toc.filter) != "" {
			countText := trFormat(w.lang, "outline.matchCount", map[string]string{
				"matched": strconv.Itoa(w.toc.matchCount),
				"total":   strconv.Itoa(len(w.toc.nodes)),
			})
			ui.Text(countText).FontSize(11).Color(c.Subtle).Shrink(0)
		}
	})

	if len(w.toc.rows) == 0 {
		ui.Column().FillWidth().Center().Pad(16).Children(func() {
			ui.Text(tr(w.lang, "outline.noMatches")).FontSize(12).Color(c.Subtle)
		})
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
		if closeOnJump {
			w.contentsOpen = false
		}
		w.jumpHeading(jump)
	}
}
