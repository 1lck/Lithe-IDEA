package workbench

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// This file moves and copies project items from the project tree (matrix id workspace-files):
// dragging a row onto a folder moves the item into it (Viva's drag source and drop target), and
// the context menu and tree shortcuts copy local files through the system clipboard. A moved item
// keeps its open tabs, and a name that is taken gets the copy suffix when it is pasted or copied.

// treeRowRef is what a tree row's hit identity names: the project-relative path and whether it is
// a folder.
type treeRowRef struct {
	path string
	dir  bool
}

// treeClipboard holds the items a cut or copy took; cut says a paste moves them.
type treeClipboard struct {
	paths []string
	cut   bool
	// revision binds a local cut to one system clipboard write, not just its paths.
	revision uint64
	tracked  bool
}

// rememberRow records the node a row's hit identity names for the rest of this paint.
func (t *fileTree) rememberRow(id gfx.ID, n *treeNode) {
	if t.rowRefs == nil {
		t.rowRefs = map[gfx.ID]treeRowRef{}
	}
	t.rowRefs[id] = treeRowRef{path: n.path, dir: n.dir}
}

// treeDragAccept says whether the row of source can be dropped on the row of target: a folder
// other than the source itself, its own parent or one of its descendants.
func (a *App) treeDragAccept(source, target gfx.ID) bool {
	p := a.project
	if p == nil {
		return false
	}
	src, ok := p.tree.rowRefs[source]
	dst, ok2 := p.tree.rowRefs[target]
	if !ok || !ok2 || !dst.dir {
		return false
	}
	if dst.path == src.path || path.Dir(src.path) == dst.path || strings.HasPrefix(dst.path, src.path+"/") {
		return false
	}
	to := path.Join(dst.path, path.Base(src.path))
	return p.tree.writeConflict(true, src.path, dst.path, to) == treeWriteClear
}

// treeDragDrop moves the dragged item into the folder it was dropped on.
func (a *App) treeDragDrop(source, target gfx.ID) {
	p := a.project
	if p == nil {
		return
	}
	src, ok := p.tree.rowRefs[source]
	dst, ok2 := p.tree.rowRefs[target]
	if !ok || !ok2 || !dst.dir {
		return
	}
	a.performed("workspace.file.dragMove", surfaceDragDrop)
	a.moveTreeItem(p, src.path, dst.path)
}

// moveTreeItem moves the item at rel into the folder dir (project-relative). The open files below
// it are saved first and follow the new path; a name the folder already has is refused.
func (a *App) moveTreeItem(p *project, rel, dir string) {
	if p.remote != nil {
		a.remoteMoveTreeItem(p, rel, dir)
		return
	}
	to := path.Join(dir, path.Base(rel))
	checkPaths := []string{rel, to}
	if dir != "" {
		checkPaths = append(checkPaths, dir)
	}
	if a.rejectTreeWrite(p, "project_tree_move", true, checkPaths...) {
		return
	}
	newFull := filepath.Join(p.root, filepath.FromSlash(to))
	if _, err := os.Lstat(newFull); err == nil {
		a.operationRejected("project_tree_move", "entry_exists")
		a.notify(i18n.Shared(a.language(), "desktop.files.nameExists"))
		return
	}
	a.commitTreeMove(p, rel, to)
}

// treeCut and treeCopy put the item of n on the tree clipboard.
func (a *App) treeCut(p *project, n *treeNode) {
	a.treeClipboardWrite(p, []string{n.path}, true, surfaceContextMenu)
}

func (a *App) treeCopy(p *project, n *treeNode) {
	a.treeClipboardWrite(p, []string{n.path}, false, surfaceContextMenu)
}

// treeClipboardHas reports that there is something to paste.
func (a *App) treeClipboardHas(p *project) bool {
	// Reading another application's clipboard can block. Inspect it only after Paste,
	// never while declaring a menu or painting a frame.
	return p.remote == nil || len(p.tree.clip.paths) > 0
}

// treePaste puts the clipboard items into the folder n (or the folder of n when it is a file).
// A cut item moves; a copied item is copied under a free name in the folder.
func (a *App) treePaste(p *project, n *treeNode) {
	a.treePasteFrom(p, n, surfaceContextMenu)
}
