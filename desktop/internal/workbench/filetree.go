package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// treeNode is a file or a folder of the project tree. A folder's children are listed by the
// kernel the first time it is expanded.
type treeNode struct {
	linked bool
	// id identifies the node's row; it is never reused.
	id int
	// path is relative to the project root with "/" separators; empty for the root.
	path     string
	name     string
	dir      bool
	expanded bool
	// listed says children is the kernel's listing; loading says the listing was asked for.
	listed, loading bool
	// revision advances as native notifications arrive, invalidating older reads.
	revision uint64
	// empty says the kernel knows the folder shows nothing, before or after it is listed.
	empty bool
	// hidden says this row is metadata-hidden and shown only when Show Hidden Files is enabled.
	hidden bool
	// autoExcluded says Core automatically excludes this directory from indexing.
	autoExcluded bool
	// nestedWorktree says this directory is a nested linked Git worktree.
	nestedWorktree bool
	children       []*treeNode
	depth          int
	// head is, for a row, the first folder of the compact chain the row ends, or the row
	// itself; nil for a node that is no row. level is how deep the row is indented, which a
	// chain above it makes less than depth (filetree_compact.go).
	// packageLabel only changes what a row shows. All operations keep using path.
	packageLabel string
	head         *treeNode
	level        int
	// row is relative to its block so a splice need not renumber every row below it.
	width float32 // zero until the row's current label and indent have been measured
	block *treeRowBlock
	row   int
}

// fileTree is the state of the Project tool window's tree of the project folder. The zero
// value is a tree that has not been asked for yet.
type fileTree struct {
	views projectViews
	root  *treeNode
	// byPath indexes only already loaded nodes; it never enumerates disk.
	byPath map[string]*treeNode
	// selected is the node whose row is highlighted, which the arrow keys move.
	selected *treeNode
	// focused remembers focus already observed so pointer focus cannot replace the selection
	// before Core applies the click's modifiers.
	focused gfx.ID
	// marked are the paths a Ctrl or Shift click selected for a batch; anchor is the path a
	// Shift click extends from, and targets what a batch acts on, as Core last said
	// (filetree_batch.go).
	marked  map[string]bool
	anchor  string
	targets []string
	// removal is the Delete dialog, open while the user chooses between the trash and deleting
	// for good (filetree_batch.go). writeMu guards removing, copySources, and copyTargets so
	// concurrent background copy planning and window-thread tree writes cannot overlap an
	// active deletion or copy.
	removal     treeRemoval
	writeMu     sync.Mutex
	removing    map[string]int
	copySources map[string]int
	copyTargets map[string]int
	// Project close waits for filesystem and metadata writes, not refreshes or reads.
	pendingWrites int
	writeWaiters  []func()
	// rowRefs maps the identity of each row the last paint declared (view.RowID, which the row's
	// name labels) to its node, so a drag or drop finds the paths it names (filetree_dnd.go);
	// clip is the cut or copied items.
	rowRefs map[gfx.ID]treeRowRef
	clip    treeClipboard
	// failed is why the root could not be listed; empty otherwise.
	failed string
	next   int
	// rows are the nodes the tree shows, top to bottom, as Core laid them out when the shape of
	// the tree last changed, and rowsDirty says it changed since (filetree_rows.go); view is the
	// Tree that shows them, which declares only the ones in view and scrolls sideways when the
	// widest row is wider than it, by view.RowWidth.
	rows        []*treeNode
	rowsDirty   bool
	dirtyRow    *treeNode // nil for a change that needs the whole tree
	rowsStale   bool      // the last projection failed
	chainExtras int       // additional paths represented by compact rows
	view        ui.TreeState
	// moduleRoots counts how many loaded build projects claim each relative path.
	moduleRoots map[string]int
	// area is where the tree was laid out in the last paint, read by its draw hook.
	area     gfx.Rect
	areaDraw func(*ui.DrawContext)
	// focusNode is the node whose row takes the keyboard once it is declared.
	focusNode *treeNode
	// wake asks for a paint.
	wake func()
	// measureDirty says the rows or their weights changed since the width of the widest row
	// was measured, and measureFont is the font size it was measured with.
	measureDirty bool
	measureFont  float32
	// pending and reading coalesce native events into one bounded Core request.
	pending map[string]*treeNode
	reading bool
	// failureReported says the current run of listing failures was already logged. A
	// user action can need several requests — a frame that paints while the first one
	// is in flight adds more paths — and each of them failing is one error to the user,
	// not one per request.
	failureReported bool
	watches         map[string]*documentWatch
	watchLimitHit   bool
	recursiveWatch  bool
	resyncOnAttach  bool
	eventPending    []string
	eventFiltering  bool
	eventEpoch      uint64
	// reveal is the path of the file the locate button is bringing into view while the
	// folders above it are still being listed, and empty otherwise; revealAsked is the
	// folder whose listing it waits for. show is a row the next frame scrolls to the middle
	// of the list, unless it is in view already.
	reveal      string
	revealAsked *treeNode
	show        *treeNode
	// When a newly created file opens, reveal its row but keep typing in the editor.
	revealInEditor bool
	// newMenu anchors a keyboard-opened New menu to a Project row.
	newMenu struct {
		open   bool
		at     gfx.Point
		folder *treeNode
	}
	// expandingAll says Expand All is still opening folders as their listings arrive.
	// expandSeen is the ids of the folders it opened, each of them once and no more than
	// treeExpandAllLimit of them. refreshing says the refresh button is reading the
	// listings again.
	expandingAll bool
	expandSeen   map[int]bool
	// expandReadsLeft belongs to one Expand All. Empty results never refund reads.
	expandReadsLeft int
	refreshing      bool
	// reopen is the paths of the folders that were open when the project last closed, which open
	// again as the folders above them are listed (layout_memory.go).
	reopen map[string]bool
	// optionsOpen says the menu of the header's view options is open.
	optionsOpen bool
	// prompt is the open New File, New Directory or Rename dialog of a row
	// (see filetree_menu.go). promptSeq identifies each submitted create request so
	// a late response cannot mutate a closed or reopened dialog.
	prompt    treePrompt
	promptSeq uint64
}

// node makes a node of the tree from what the kernel listed.
func (t *fileTree) node(entry core.WorkspaceNode, depth int) *treeNode {
	t.next++
	return &treeNode{
		id:             t.next,
		path:           entry.Path,
		name:           entry.Name,
		dir:            entry.IsDirectory,
		empty:          entry.Leaf,
		hidden:         entry.Hidden,
		autoExcluded:   entry.AutoExcluded,
		nestedWorktree: entry.NestedWorktree,
		depth:          depth,
	}
}

// find is the node at path among the nodes that are listed, and nil when there is none.
func (t *fileTree) find(path string) *treeNode {
	if t.root == nil {
		return nil
	}
	if t.byPath == nil {
		t.byPath = make(map[string]*treeNode)
		var walk func(*treeNode)
		walk = func(n *treeNode) {
			t.byPath[n.path] = n
			for _, child := range n.children {
				walk(child)
			}
		}
		walk(t.root)
	}
	return t.byPath[path]
}

func (t *fileTree) forgetNode(n *treeNode) {
	if t.byPath == nil {
		return
	}
	delete(t.byPath, n.path)
	for _, child := range n.children {
		t.forgetNode(child)
	}
}

// replaceChildren keeps the identities and loaded descendants of entries that still exist.
// When the listing changed what the tree holds, the rows are laid out again after it, which
// moves a selection whose node went away. A folder that is listed again as it was, as when it
// is opened a second time, keeps its rows.
func (p *project) replaceChildren(parent *treeNode, entries []core.WorkspaceNode) {
	t := &p.tree
	changed := len(entries) != len(parent.children)
	old := make(map[string]*treeNode, len(parent.children))
	for _, child := range parent.children {
		old[child.path] = child
	}
	children := make([]*treeNode, 0, len(entries))
	for i, entry := range entries {
		child := old[entry.Path]
		delete(old, entry.Path)
		if child == nil || child.dir != entry.IsDirectory {
			if child != nil {
				t.forgetNode(child)
			}
			child = t.node(entry, parent.depth+1)
			changed = true
		} else {
			changed = changed || child.name != entry.Name || parent.children[i] != child ||
				child.hidden != entry.Hidden || child.autoExcluded != entry.AutoExcluded || child.nestedWorktree != entry.NestedWorktree
			child.name = entry.Name
			child.hidden = entry.Hidden
			child.autoExcluded = entry.AutoExcluded
			child.nestedWorktree = entry.NestedWorktree
			if entry.Leaf {
				changed = changed || !child.empty || !child.listed || len(child.children) > 0
				child.empty = true
				child.listed = true
				for _, descendant := range child.children {
					t.forgetNode(descendant)
				}
				child.children = nil
			} else if child.empty && !child.expanded && !t.recursiveWatch && t.watches[child.path] == nil && !p.remoteWatching() {
				// A collapsed directory without a watch may have changed since its last read.
				child.empty, child.listed = false, false
				changed = true
			}
		}
		if t.byPath != nil {
			t.byPath[child.path] = child
		}
		children = append(children, child)
	}
	for _, removed := range old {
		t.forgetNode(removed)
		changed = true
	}
	parent.children = children
	if changed {
		t.invalidateRows(parent)
	}
}

// listTree asks the kernel for the children of the folders at paths, away from the window
// thread, and puts them into the tree when they arrive. A folder that cannot be listed stays
// collapsed; the root that cannot be listed shows why.
func (a *App) listTree(p *project, paths ...string) {
	t := &p.tree
	if t.pending == nil {
		t.pending = make(map[string]*treeNode)
	}
	for _, path := range paths {
		n := t.find(path)
		if n == nil || !n.dir {
			continue
		}
		a.watchTreeNode(p, n)
		n.revision++
		n.loading = true
		t.pending[path] = n
	}
	if t.resyncOnAttach {
		t.resyncOnAttach = false
		a.resyncTreeListings(p)
	}
	a.pumpTreeListings(p)
}

const treeListingBatch = 64

// Directory reads include native I/O and Git ignore queries, unlike the pure Core
// computations guarded by kernelCallTimeout. Project closure still cancels each read.
const treeListingTimeout = 30 * time.Second

// pumpTreeListings keeps only one bounded request in flight. A notification
// during a read advances its node's revision, so that read cannot publish stale
// children; the queued replacement will use the latest disk state.
func (a *App) pumpTreeListings(p *project) {
	t := &p.tree
	if t.reading || len(t.pending) == 0 {
		return
	}
	type requested struct {
		node     *treeNode
		revision uint64
	}
	batch := make(map[string]requested, treeListingBatch)
	paths := make([]string, 0, treeListingBatch)
	for path, node := range t.pending {
		delete(t.pending, path)
		if t.find(path) != node {
			continue
		}
		batch[path] = requested{node, node.revision}
		paths = append(paths, path)
		if len(paths) == treeListingBatch {
			break
		}
	}
	if len(paths) == 0 {
		return
	}
	t.reading = true
	opts := a.treeListingOptions()
	a.background(p, treeListingTimeout, func(ctx context.Context) func(*App) {
		listings, err := listDirectoriesWithOptions(ctx, a.kernel, p.root, paths, opts)
		return func(a *App) {
			t.reading = false
			if err == nil {
				// The tree listed again, so a later failure is a new one to report.
				t.failureReported = false
			}
			top := treeTopPath(t)
			loggedFailure := t.failureReported
			// rootRead is set when the root was listed in this batch, and rootListed when it
			// could be.
			rootRead, rootListed := false, false
			var reopen []string
			byPath := make(map[string]core.DirectoryListing, len(listings))
			for _, listing := range listings {
				byPath[listing.Path] = listing
			}
			for _, path := range paths {
				req := batch[path]
				n := req.node
				if t.find(path) != n || n.revision != req.revision {
					continue
				}
				n.loading = false
				if err != nil {
					if !loggedFailure {
						// A root that cannot be listed leaves the project without a tree; a
						// folder that cannot be listed just closes again.
						if _, root := batch[t.root.path]; root {
							a.operationFailed("project_tree_list", err)
						} else {
							a.backgroundFailed("project_tree_list", err)
						}
						loggedFailure = true
						t.failureReported = true
					}
					if n == t.root {
						t.failed = i18n.Shared(a.language(), "desktop.project.rootUnavailable")
						rootRead = true
					} else if !n.listed {
						n.expanded = false
						t.invalidateRows(n)
						t.closeCompactHead(n)
					}
					continue
				}
				if listing, ok := byPath[path]; ok {
					n.linked = listing.Linked
					p.replaceChildren(n, listing.Children)
					if n != t.root && !n.listed && len(n.children) == 0 {
						n.expanded = false
						// A deferred probe found no rows to open. Another folder can use its slot.
						delete(t.expandSeen, n.id)
					}
					if empty := len(n.children) == 0; !n.listed || n.empty != empty {
						// The folder is listed for the first time, or shows a chevron it did
						// not or the other way round.
						n.listed, n.empty = true, empty
						t.invalidateRows(n)
					}
					if n == t.root {
						t.failed = ""
						rootRead, rootListed = true, true
					}
					reopen = t.reopenChildren(n, reopen)
				} else {
					if n == t.root {
						a.operationFailed("project_tree_list", errors.New("workspace root unavailable"))
						t.failed = i18n.Shared(a.language(), "desktop.project.rootUnavailable")
						rootRead = true
					} else {
						// log-exempt: 预期的缺失：Core 的列表里没有这个目录，它已被外部删除或隐藏。
						n.expanded = false
						t.invalidateRows(n)
						t.closeCompactHead(n)
					}
				}
			}
			if t.rowsDirty {
				// Rows inserted or removed above the top of the view leave the same row at its top.
				a.refreshTreeRows(p, top)
			}
			if len(reopen) > 0 {
				a.listTree(p, reopen...)
			}
			a.pruneTreeWatches(p)
			if t.failed == "" {
				for _, path := range paths {
					if parent := t.find(path); parent != nil && parent.expanded {
						for _, child := range parent.children {
							if child.dir && child.empty {
								a.watchTreeNode(p, child)
							}
						}
					}
				}
			}
			if rootRead {
				a.remoteTreeRootRead(p, rootListed)
			}
			a.pumpTreeListings(p)
			a.continueTreeActions(p)
		}
	})
}

// reopenChildren opens again the folders of n, just listed, that were open when the project last
// closed, and adds their paths to paths for listing. A folder is reopened once; one the user
// closes since stays closed.
func (t *fileTree) reopenChildren(n *treeNode, paths []string) []string {
	if len(t.reopen) == 0 || n != t.root && !n.expanded {
		return paths
	}
	for _, child := range n.children {
		if child.dir && t.reopen[child.path] {
			delete(t.reopen, child.path)
			if !child.expanded && !child.empty {
				child.expanded = true
				t.invalidateRows(nil)
				paths = append(paths, child.path)
			}
		}
	}
	return paths
}

// toggleFolder expands a collapsed folder, listing it the first time, and collapses an
// expanded one.
func (a *App) toggleFolder(p *project, n *treeNode) {
	if n.empty || a.toggleCompactRow(p, n) {
		return
	}
	if n.expanded {
		n.expanded = false
		p.tree.invalidateRows(n)
		a.pruneTreeWatches(p)
		return
	}
	n.expanded = true
	p.tree.invalidateRows(n)
	// The directory may have changed while collapsed and unobserved.
	a.listTree(p, n.path)
}

// activateTreeNode does what a click or Enter on a row asks for: a folder opens or closes,
// and a file opens in the editor.
func (a *App) activateTreeNode(p *project, n *treeNode) {
	p.tree.selected = n
	if n.dir {
		a.toggleFolder(p, n)
		return
	}
	a.openFile(p, filepath.Join(p.root, filepath.FromSlash(n.path)))
}
