package workbench

import (
	"context"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/ui"
)

// The rows of the project tree and its selection follow Core's rules (matrix id
// workspace-tree-batch-files): which loaded nodes show, where a selection goes when its node
// goes away or a closed folder hides it, and what a click with or without Cmd, Ctrl or Shift
// does to the selected row, the marked rows and the anchor. The tree keeps the nodes it listed,
// which folders are open, focus, scrolling and painting, and asks Core once per change of the
// tree's shape, never per paint.

// refreshTreeRows has Core lay out the rows of the tree after its shape changed, keep the
// selection on a row that shows, and scroll the row named by top, the path of the row at the
// top of the view before the change, back to the top; nil leaves the scroll as it is. It
// reports whether the selection moved. When Core cannot say, the banner says why and the rows
// stay as they were.
func (a *App) refreshTreeRows(p *project, top *string) bool {
	t := &p.tree
	if t.root == nil {
		return false
	}
	t.rowsDirty = false
	// As many as the last time, so the walk does not grow them step by step.
	order := make([]*treeNode, 0, t.loaded)
	nodes := make([]core.ProjectTreeNode, 0, t.loaded)
	var walk func(*treeNode)
	walk = func(n *treeNode) {
		order = append(order, n)
		nodes = append(nodes, core.ProjectTreeNode{Path: n.path, Depth: n.depth, Open: n.dir && n.expanded, Folder: n.dir, Listed: n.listed, Alone: p.keepsOwnRow(n)})
		for _, child := range n.children {
			walk(child)
		}
	}
	walk(t.root)
	t.loaded = len(order)
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	result, err := a.kernel.ProjectTreeRows(ctx, core.ProjectTreeQuery{Nodes: nodes, Selection: t.selection(), Top: top, Compact: a.compactFolders()})
	if err != nil {
		a.operationFailed("project_tree_rows", err)
		a.notifyError(a.text.Errors.Core(err.Error()))
		return false
	}
	for _, n := range order {
		n.row = -1
	}
	t.rows = t.rows[:0]
	for _, i := range result.Rows {
		order[i].row = len(t.rows)
		t.rows = append(t.rows, order[i])
	}
	list, closed := t.adoptHeads(order, result)
	t.adopt(result.Selection, result.Targets)
	if result.TopRow != nil {
		t.view.ScrollTo(*result.TopRow, ui.ListStart)
	}
	t.measureDirty = true
	a.refreshDirectoryPresentation(p)
	if closed {
		a.pruneTreeWatches(p)
	}
	if len(list) > 0 {
		a.listTree(p, list...)
	}
	return result.SelectionMoved
}

// treeTopPath is the path of the row at the top of the view, and nil while the view is
// scrolled to its top, where the first row stays in view whatever comes above the others.
func treeTopPath(t *fileTree) *string {
	first, last := t.view.Visible()
	if first <= 0 || first > last || first+treeOverscan >= len(t.rows) {
		return nil
	}
	return new(t.rows[first+treeOverscan].path)
}

// reduceTreeSelection applies a click on a row, or the end of a batch, to the tree's selection
// as Core says. It reports whether the selection changed: a click on a row that went away
// changes nothing, and when Core cannot say the banner says why.
func (a *App) reduceTreeSelection(p *project, action core.RowAction) bool {
	t := &p.tree
	if t.rowsDirty {
		a.refreshTreeRows(p, nil)
	}
	selection := t.selection()
	rows := t.rowsRead(action, selection)
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	result, err := a.kernel.ReduceRowSelection(ctx, rows, selection, action)
	if err != nil {
		a.operationFailed("project_tree_selection", err)
		a.notifyError(a.text.Errors.Core(err.Error()))
		return false
	}
	if result.Rejection != "" {
		return false
	}
	t.adopt(result.Selection, result.Targets)
	return true
}

// rowsRead is the paths of the rows Core reads to apply action to selection, top to bottom: the
// rows the action looks up that the tree shows, and for a Shift click every row between them.
// A click then costs what it touches, not what the tree holds.
func (t *fileTree) rowsRead(action core.RowAction, selection core.RowSelection) []string {
	paths, between := action.Reads(selection)
	low, high := len(t.rows), -1
	shown := make([]int, 0, len(paths))
	for _, path := range paths {
		n := t.find(path)
		if n == nil || n.row < 0 || n.row >= len(t.rows) || t.rows[n.row] != n || slices.Contains(shown, n.row) {
			continue
		}
		shown = append(shown, n.row)
		low, high = min(low, n.row), max(high, n.row)
	}
	if high < 0 {
		return nil
	}
	if !between {
		slices.Sort(shown)
		rows := make([]string, len(shown))
		for i, at := range shown {
			rows[i] = t.rows[at].path
		}
		return rows
	}
	rows := make([]string, 0, high-low+1)
	for _, n := range t.rows[low : high+1] {
		rows = append(rows, n.path)
	}
	return rows
}

// selection is the tree's selection as Core takes it.
func (t *fileTree) selection() core.RowSelection {
	s := core.RowSelection{Anchor: t.anchor}
	if t.selected != nil {
		s.Selected = new(t.selected.path)
	}
	for at := range t.marked {
		s.Marked = append(s.Marked, at)
	}
	return s
}

// adopt takes the selection and the batch targets Core answered.
func (t *fileTree) adopt(selection core.RowSelection, targets []string) {
	t.selected = nil
	if selection.Selected != nil {
		t.selected = t.find(*selection.Selected)
	}
	t.marked = nil
	if len(selection.Marked) > 0 {
		t.marked = make(map[string]bool, len(selection.Marked))
		for _, at := range selection.Marked {
			t.marked[at] = true
		}
	}
	t.anchor, t.targets = selection.Anchor, targets
}
