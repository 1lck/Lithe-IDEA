package workbench

import (
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/treelist"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// treeFontSize is the size of the names in the tree.
const treeFontSize = 13

// treeScrollPad is the room after the end of the widest name when the tree is scrolled to its
// right end.
const treeScrollPad = 12

// treeOverscan is how many rows beyond the ones in view Viva's List and Tree declare each way,
// so the first row of the declared range is that many above the one at the top of the view.
const treeOverscan = 2

// treeChevron is the room Viva's Tree gives the chevron of a folder before its content.
const treeChevron = 24

// key, label and describe the rows of the tree to its Tree.
func (t *fileTree) key(i int) int {
	if i >= len(t.rows) {
		return t.views.rows[i-len(t.rows)].key
	}
	return t.rows[i].id
}
func (t *fileTree) label(i int) string {
	if i >= len(t.rows) {
		return t.views.rows[i-len(t.rows)].label
	}
	return t.rows[i].rowLabel()
}

func (t *fileTree) describe(i int) ui.TreeNode {
	if i >= len(t.rows) {
		r := t.views.rows[i-len(t.rows)]
		return ui.TreeNode{Depth: r.depth, Branch: r.branch, Expanded: r.expanded, Selected: r.key == t.views.selected}
	}
	n := t.rows[i]
	selected := t.marked[n.path]
	if len(t.marked) == 0 && t.anchor == "" {
		selected = n == t.selected
	}
	return ui.TreeNode{Depth: n.rowDepth(), Branch: n.dir && !n.empty, Expanded: n.dir && n.expanded, Selected: selected}
}

// projectTree declares the body of the Project tool window: the rows of the project's
// folders and files, nested under the folders that are expanded. The root is listed the first
// time the tree is shown.
func (a *App) projectTree(p *project) {
	t := &p.tree
	t.rowRefs = map[gfx.ID]treeRowRef{}
	if t.wake == nil {
		t.wake = a.invalidator.Invalidate
		t.view.Node = t.describe
		t.view.Key = t.key
		t.view.Label = t.label
		t.view.RowHeight = treelist.RowHeight
		t.view.Indent = treelist.Indent
	}
	if t.root == nil {
		t.root = &treeNode{name: p.name, dir: true, expanded: true}
		t.invalidateRows(nil)
		a.listTree(p, "")
	}
	switch {
	case t.failed != "":
		ui.Column().Fill().Center().Gap(8).Children(func() {
			ui.Paragraph(a.text.Project.Failed(t.failed), 3).FillWidth().TextCenter().Color(a.colors.Subtle)
			if ui.Button(i18n.Shared(a.language(), "ui.retry")).Outline().Clicked() {
				ui.After(func() { a.retryProjectTree(p) })
			}
		})
		return
	case !t.root.listed:
		a.panelMessage(a.text.Project.Loading, a.colors.Subtle)
		return
	}
	// Core lays the loaded rows out again only after the shape of the tree changed; the Tree
	// declares only the viewport and a little beyond it, and opening a folder never enumerates
	// what is under it.
	if t.rowsDirty {
		a.refreshTreeRows(p, nil)
	}
	a.syncProjectViews(p)
	a.syncTreeSelection(ui.Canvas(), t)
	t.view.RowWidth = a.measureTree(ui.Canvas(), t)
	// Names are never cut short: the rows are as wide as the widest one, and the tree
	// scrolls sideways to show the rest of it.
	// IDEA's own disclosure arrows: filled 16 point geometry in the row's existing slot,
	// so only the arrow changes and no row moves.
	t.view.Disclosure = &components.TreeDisclosure{
		Collapsed: fileicons.TreeChevron(false, a.colors.Dark),
		Expanded:  fileicons.TreeChevron(true, a.colors.Dark),
		Size:      16,
	}
	t.view.RowBackground = func(i int) gfx.Color {
		if p.indexing.hideBgTint || i < 0 || i >= len(t.rows) {
			return gfx.Color{}
		}
		n := t.rows[i]
		if n == nil || n == t.root {
			return gfx.Color{}
		}
		entry, ok := p.indexing.presentation[n.path]
		bgHex := ""
		if ok {
			bgHex = entry.BgColor
		} else if n.nestedWorktree || n.autoExcluded {
			bgHex = "#e09b3d"
		}
		if bgHex == "" {
			return gfx.Color{}
		}
		alpha := uint8(34)
		if a.colors.Dark {
			alpha = 42
		}
		if col, ok := parseHexColor(bgHex, alpha); ok {
			return col
		}
		return gfx.Color{}
	}
	tree := ui.Tree(&t.view, len(t.rows)+len(t.views.rows), t.label, func(i int) {
		if i >= len(t.rows) {
			a.drawProjectViewRow(t, i)
			return
		}
		a.drawTreeContent(p, i)
	}).Scrollbars().Grow(1).FillWidth().PadY(treelist.PadY)
	if t.views.selected == 0 {
		a.treeNewShortcuts(p, tree)
		if a.elementShortcut(tree, shortcuts.OpenSelected) {
			ui.After(func() { a.openSelectedTreeFile(p) })
		}
		if tree.Shortcut(ui.Primary, "c") {
			ui.After(func() { a.treeClipboardWrite(p, treeNodePaths(t.batchTargets()), false, surfaceShortcut) })
		}
		if tree.Shortcut(ui.Primary, "x") {
			ui.After(func() { a.treeClipboardWrite(p, treeNodePaths(t.batchTargets()), true, surfaceShortcut) })
		}
		if tree.Shortcut(ui.Primary, "v") {
			ui.After(func() { a.treePasteFrom(p, t.selected, surfaceShortcut) })
		}
		if tree.Shortcut(0, "delete") {
			ui.After(func() { a.openTreeRemoval(p, treeNodePaths(t.batchTargets())) })
		}
	}
	tree.Draw(t.areaHook())
	a.focusTreeRow(ui.Canvas(), t)
	if i, ok := t.view.Toggled(); ok {
		if i >= len(t.rows) {
			a.chooseProjectRow(p, i, true, false, false)
			return
		}
		n := t.rows[i]
		ui.After(func() {
			t.views.selected = 0
			t.selected = n
			a.toggleFolder(p, n)
		})
	}
	// A click opens a file, and opens or closes a folder anywhere on its row, not only on its
	// arrow; Enter does the same. The second click of a double click leaves the folder as the
	// first one left it. Enter is a choice with no click behind it.
	info, clicked := ui.Canvas().ClickInfo()
	repeated := clicked && info.Clicks >= 2
	if i, ok := t.view.Chosen(); ok {
		if i >= len(t.rows) {
			a.chooseProjectRow(p, i, false, clicked && info.Clicks > 0, repeated)
			return
		}
		ui.After(func() { t.views.selected = 0 })
		n := t.rows[i]
		// The row a click chose takes the keyboard, so the arrow keys go on from it.
		ui.Canvas().RequestFocus(t.view.RowID(i))
		if clicked && info.Modifiers&(ui.Primary|gfx.ModifierShift) != 0 {
			mods := info.Modifiers
			ui.After(func() { a.treeModifiedClick(p, n, mods) })
		} else {
			ui.After(func() {
				if !clicked {
					t.selected = n
				} else if !a.reduceTreeSelection(p, core.ChooseRow(n.path)) {
					return
				}
				switch {
				case !n.dir:
					// Keyboard activation is a synthetic click with no pointer click count.
					if clicked && info.Clicks > 0 && !repeated {
						a.openFileWithTreeFocus(p, filepath.Join(p.root, filepath.FromSlash(n.path)), t.view.RowID(i))
					} else {
						a.activateTreeNode(p, n)
					}
				case !repeated:
					a.toggleFolder(p, n)
				}
			})
		}
	}

}

// syncTreeSelection hands the model's selection to the Tree (it is the row Tab reaches) and
// scrolls a row to show to the middle of the view when it is out of view. The selection
// follows the keyboard: the row the arrow keys moved the focus to is the selected one.
func (a *App) syncTreeSelection(canvas *gfx.Canvas, t *fileTree) {
	focused := canvas.Focused()
	focusChanged := focused != t.focused
	t.focused = focused
	// A row added since the previous paint can also have a zero ID.
	if focusChanged && !focused.IsZero() {
		if _, pointer := canvas.PointerOn(focused); !pointer {
			for i := 0; i < len(t.rows)+len(t.views.rows); i++ {
				if t.view.RowID(i) != focused {
					continue
				}
				if i >= len(t.rows) {
					t.selectProjectView(t.key(i))
				} else {
					t.selected = t.rows[i]
					t.views.selected = 0
				}
				break
			}
		}
	}
	selected := t.rowIndex(t.selected)
	if t.views.selected != 0 && t.show == nil {
		selected = len(t.rows) + t.views.selectionIndex
	}
	if i := t.rowIndex(t.show); i >= 0 {
		t.views.selected = 0
		first, last := t.view.Visible()
		if i < first || i > last {
			t.view.ScrollTo(i, ui.ListCenter)
			canvas.RequestFrame()
		}
		if !t.revealInEditor {
			t.focusNode = t.show
		}
		t.revealInEditor = false
		t.show = nil
	}
	if t.view.Selected() != selected {
		t.view.Select(selected)
	}
}

func (t *fileTree) isModuleRoot(n *treeNode) bool {
	_, module := t.moduleRoots[n.path]
	return n.dir && module
}

func (t *fileTree) rowWeight(n *treeNode) float32 {
	if t.isModuleRoot(n) {
		return gfx.WeightBold
	}
	if n == t.root {
		return gfx.WeightSemibold
	}
	return gfx.WeightRegular
}

// measureTree is how wide the widest row is: the width the rows are given so that every name
// shows whole. It is measured again only when the rows, their weights, or the font change.
func (a *App) measureTree(canvas *gfx.Canvas, t *fileTree) float32 {
	font := float32(treeFontSize)
	if !t.measureDirty && t.measureFont == font {
		return t.view.RowWidth
	}
	width := float32(0)
	for i := 0; i < len(t.rows); {
		block := t.rows[i].block
		if block.widest == 0 || t.measureFont != font {
			block.widest = 0
			for _, n := range t.rows[i:block.end] {
				if n.width == 0 || t.measureFont != font {
					// Rows without a chevron keep its room empty.
					n.width = float32(n.rowDepth()*treelist.Indent) + treeChevron + treelist.Icon + treelist.Gap + canvas.TextWidthWeight(n.rowLabel(), font, t.rowWeight(n)) + treelist.Trailing
				}
				block.widest = max(block.widest, n.width)
			}
		}
		width = max(width, block.widest)
		i = block.end
	}
	t.measureDirty, t.measureFont = false, font
	return max(width, t.views.measure(canvas, font)) + treeScrollPad
}

// drawTreeContent declares what a row shows after its chevron: the node's icon and the name
// that labels the row and carries its context menu. Viva's Tree
// starts a row without a chevron (a file, an empty folder) where the chevron of a folder at its
// depth is, so such a row keeps the chevron's room empty, and its icon lines up with the icons
// of the folders beside it.
func (a *App) drawTreeContent(p *project, i int) {
	t := &p.tree
	row, n := t.view.RowID(i), t.rows[i]
	entry, hasMeta := p.indexing.presentation[n.path]
	content := func() {
		var icon gfx.Icon
		iconTint := a.colors.Subtle
		switch {
		case n.dir && hasMeta && (entry.Role != "plain" || entry.Color != ""):
			if entry.Icon == "folder" && entry.Color != "" {
				icon = icons.Folder
			} else {
				icon = a.directoryIconFor(p, entry.Icon)
			}
			if tinted, ok := readableTreeTint(entry.Color, a.colors.Dark); ok {
				iconTint = tinted
			}
		case n.dir && n.nestedWorktree:
			icon = icons.GitBranch
			if tinted, ok := readableTreeTint("#e09b3d", a.colors.Dark); ok {
				iconTint = tinted
			}
		case n.dir && n.autoExcluded:
			icon = fileicons.ForDirectoryMark(fileicons.MarkExcluded, a.colors.Dark)
		case p.tree.isModuleRoot(n):
			icon = fileicons.ForBuildNode(fileicons.BuildProject, a.colors.Dark)
		case n.packageLabel != "":
			icon = fileicons.ForSourceDirectory(n.name, a.colors.Dark)
		case n.dir:
			icon = fileicons.ForDirectory(n.name, a.colors.Dark)
		default:
			icon = fileicons.ForFile(n.name, a.colors.Dark)
		}
		ui.Icon(icon).Size(treelist.Icon, treelist.Icon).Shrink(0).Color(iconTint)
		textColor := a.treeDisplayTextColor(p, n, entry, hasMeta)
		preview := a.sidebarName(row, t.describe(i).Selected)
		preview.File, preview.Tint = !n.dir, t.view.RowBackground(i)
		preview.Style = gfx.TextStyle{Size: treeFontSize, Weight: t.rowWeight(n), Color: textColor}
		name := preview.Label(n.rowLabel())
		tagText, tagColor := "", ""
		if n.dir && !p.indexing.hideTags {
			if hasMeta && entry.Tag != "" {
				tagText, tagColor = entry.Tag, entry.Color
			} else if !hasMeta && n.nestedWorktree {
				tagText, tagColor = i18n.Shared(a.language(), "desktop.files.worktreeTag"), "#e09b3d"
			} else if !hasMeta && n.autoExcluded {
				tagText, tagColor = i18n.Shared(a.language(), "desktop.files.excludedTag"), "#e09b3d"
			}
		}
		if tagText != "" {
			tagFg := a.colors.Subtle
			tagBg := a.colors.Hover
			if tinted, ok := readableTreeTint(tagColor, a.colors.Dark); ok {
				tagFg = tinted
			}
			bgAlpha := uint8(42)
			if a.colors.Dark {
				bgAlpha = 56
			}
			if bg, ok := parseHexColor(tagColor, bgAlpha); ok {
				tagBg = bg
			}
			ui.Row().Shrink(0).PadSides(1, 5, 1, 5).Radius(3).Background(tagBg).Children(func() {
				ui.Text(tagText).FontSize(11).Color(tagFg).Shrink(0)
			})
		}
		a.projectTreeMenu(p, row, n, name)
	}
	if n.dir && !n.empty {
		content()
		return
	}
	ui.Row().Shrink(0).Items(ui.Center).Gap(ui.PageTheme().Metrics.GapItem).PadLeft(treeChevron).Children(content)
}

// focusTreeRow gives the keyboard to the row the locate button brought into view, once the row
// is declared, so the arrow keys go on from the file the editor shows.
func (a *App) focusTreeRow(canvas *gfx.Canvas, t *fileTree) {
	n := t.focusNode
	if n == nil {
		return
	}
	if i := t.rowIndex(n); i >= 0 {
		if first, last := t.view.Visible(); i >= first && i <= last {
			canvas.RequestFrame()
			canvas.RequestFocus(t.view.RowID(i))
			t.focusNode = nil
		}
		return
	}
	t.focusNode = nil
}

// areaHook is the draw hook that notes where the tree was laid out, for the sideways wheel.
func (t *fileTree) areaHook() func(*ui.DrawContext) {
	if t.areaDraw == nil {
		t.areaDraw = func(d *ui.DrawContext) { t.area = d.Rect }
	}
	return t.areaDraw
}

// wheel scrolls the rows sideways, by a sideways swipe or the wheel with Shift held over the
// tree, and reports whether it did. Viva's Tree lays its rows out RowWidth wide but, unlike
// its List, does not take the sideways wheel itself (only List registers a sideways wheel
// route; #1821 item 3); the page leaves such an event to the window's OnScroll, which comes
// here.
func (t *fileTree) wheel(event gfx.ScrollEvent) gfx.EventResult {
	if t.area.Width <= 0 || event.X < t.area.X || event.X >= t.area.Right() || event.Y < t.area.Y || event.Y >= t.area.Bottom() {
		return gfx.EventResult{}
	}
	dx := event.DeltaX
	if dx == 0 && event.Modifiers&gfx.ModifierShift != 0 {
		dx = event.DeltaY
	}
	if dx == 0 {
		return gfx.EventResult{}
	}
	if !event.Precise && dx > -treelist.RowHeight && dx < treelist.RowHeight {
		dx = treelist.RowHeight
		if event.DeltaX < 0 || event.DeltaX == 0 && event.DeltaY < 0 {
			dx = -dx
		}
	}
	t.view.ScrollToX(t.view.ScrollX() + dx)
	t.wake()
	return gfx.EventResult{Handled: true, Repaint: true}
}
