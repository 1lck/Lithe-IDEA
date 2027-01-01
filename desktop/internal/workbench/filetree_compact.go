package workbench

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// Compact folders (matrix id workspace-tree-compact-folders): as IntelliJ IDEA's "Compact
// Middle Packages" and VS Code's explorer.compactFolders, a folder other than the root that
// holds one folder and nothing else shares that folder's row, whose label is the names of the
// chain joined by "/", such as main/java/com. Core says which folders share a row
// (workspace.projectTree.rows with compact); the tree keeps one open state per row by giving
// every folder of the chain the open state of its first folder, the head, so the watches,
// which follow the open folders, cover the chain as a whole. A folder is only part of a chain
// once it is listed, so a row whose head is open but whose own folder was not listed yet is
// listed, and the chain grows as the listings arrive; nothing is read for a closed row. As
// IntelliJ IDEA keeps them, a folder whose row shows something of its own, a build module root
// or a folder marked itself (a role such as sources or excluded, a color), keeps that row: it
// is in no chain, while the folders inside it, which only take its tint, still share rows.
// Marks are resolved for the rows and the folders their chains stand for, and the rows are
// laid out again when one of them gains or loses its mark.

// directoryListingOptionsKernel is implemented by Core clients that accept tree listing options.
type directoryListingOptionsKernel interface {
	ListDirectoriesWithOptions(ctx context.Context, root string, paths []string, opts core.DirectoryListingOptions) ([]core.DirectoryListing, error)
}

func listDirectoriesWithOptions(ctx context.Context, kernel Kernel, root string, paths []string, opts core.DirectoryListingOptions) ([]core.DirectoryListing, error) {
	if !opts.IncludeHidden && opts.IncludeExcluded {
		return kernel.ListDirectories(ctx, root, paths)
	}
	if optKernel, ok := kernel.(directoryListingOptionsKernel); ok {
		return optKernel.ListDirectoriesWithOptions(ctx, root, paths, opts)
	}
	return kernel.ListDirectories(ctx, root, paths)
}

// treeListingOptions returns the active project-tree visibility and exclusion options.
func (a *App) treeListingOptions() core.DirectoryListingOptions {
	return core.DirectoryListingOptions{
		IncludeHidden:   a.showHiddenFiles(),
		IncludeExcluded: a.showExcludedDirectories(),
	}
}

// showExcludedDirectories reports whether excluded, auto-excluded, and nested worktree
// directories are shown in the project tree; they are shown by default.
func (a *App) showExcludedDirectories() bool { return !a.settings.HideExcludedDirectories }

// setShowExcludedDirectories toggles excluded directory visibility across every open tab and
// persists the choice.
func (a *App) setShowExcludedDirectories(show bool) {
	if a.settings.HideExcludedDirectories == !show {
		return
	}
	a.settings.HideExcludedDirectories = !show
	a.resyncOpenProjectTrees()
	a.saveSettings()
}

// showHiddenFiles reports whether metadata-hidden entries (.git, .lithe, .DS_Store, plugin
// VCS metadata) are shown in the project tree; off by default.
func (a *App) showHiddenFiles() bool { return a.settings.ShowHiddenFiles }

// setShowHiddenFiles toggles metadata-hidden entry visibility across every open tab and
// persists the choice.
func (a *App) setShowHiddenFiles(show bool) {
	if a.settings.ShowHiddenFiles == show {
		return
	}
	a.settings.ShowHiddenFiles = show
	a.resyncOpenProjectTrees()
	a.saveSettings()
}

func (a *App) resyncOpenProjectTrees() {
	for _, tab := range a.openTabs() {
		p := tab.project
		if p != nil && p.tree.root != nil && p.tree.failed == "" {
			tab.resyncTreeListings(p)
		}
	}
}

// compactFolders says whether folders that hold one folder share its row; they do by default.
func (a *App) compactFolders() bool { return !a.settings.DisableCompactFolders }

// setCompactFolders turns compact folders on or off in every open tab's project tree and
// Commit window, and keeps the choice.
func (a *App) setCompactFolders(compact bool) {
	if a.settings.DisableCompactFolders == !compact {
		return
	}
	a.settings.DisableCompactFolders = !compact
	if p := a.project; p != nil {
		p.tree.invalidateRows(nil)
		p.commit.files.invalidate()
	}
	a.saveSettings()
}

// rowLabel is what the row of n shows: its name, or, for the last folder of a compact chain,
// its path from the folder above the chain's head.
func (n *treeNode) rowLabel() string {
	if n.packageLabel != "" {
		return n.packageLabel
	}
	return n.folderLabel()
}

func (n *treeNode) folderLabel() string {
	h := n.head
	if h == nil || h == n {
		return n.name
	}
	above := treeParentPath(h.path)
	if above == "" {
		return n.path
	}
	return n.path[len(above)+1:]
}

// rowDepth is how deep the row of n is indented, as Core said: a chain above it takes one
// level whatever its length.
func (n *treeNode) rowDepth() int {
	if n.head != nil {
		return n.level
	}
	return n.depth
}

// chain is the folders that share the row of n, from the head down to n; just n when it heads
// its own row.
func (t *fileTree) chain(n *treeNode) []*treeNode {
	h := n.head
	if h == nil || h == n {
		return []*treeNode{n}
	}
	var folders []*treeNode
	for x := n; x != nil; x = t.find(treeParentPath(x.path)) {
		folders = append([]*treeNode{x}, folders...)
		if x == h || x.path == "" {
			break
		}
	}
	return folders
}

// chainAbove is the paths of the folders that share the row of n above it, from the head down.
func (t *fileTree) chainAbove(n *treeNode) []string {
	folders := t.chain(n)
	paths := make([]string, 0, len(folders)-1)
	for _, folder := range folders[:len(folders)-1] {
		paths = append(paths, folder.path)
	}
	return paths
}

// keepsOwnRow says whether the folder n shows something of its own on its row, so it shares
// that row with no other folder.
func (p *project) keepsOwnRow(n *treeNode) bool {
	if !n.dir || n.path == "" {
		return false
	}
	if n.hidden || n.autoExcluded || n.nestedWorktree {
		return true
	}
	entry := p.indexing.presentation[n.path]
	return p.tree.isModuleRoot(n) || (marksRow(entry) && !(pluginPackage(entry) && p.packagePath(n)))
}

// marksRow says whether a folder is marked itself, with a role (sources, excluded and the like)
// or a color, by the user, the team's shared rules, a plugin, a type's pattern or Git. What a
// folder takes from a marked folder above it, the tint of a source root over its packages,
// marks nothing, so the folders inside a source root share rows as IntelliJ IDEA's packages do.
func marksRow(entry core.ResolvedDirectoryEntry) bool {
	switch entry.Source {
	case "", "plain", "inherited":
		return false
	}
	return entry.Role != "plain" || entry.Color != ""
}

// ownRowsChanged says whether one of the paths gains or loses a mark between two presentations,
// so compact rows are laid out again.
func ownRowsChanged(before, after map[string]core.ResolvedDirectoryEntry, paths []string) bool {
	for _, path := range paths {
		was, is := before[path], after[path]
		if marksRow(was) != marksRow(is) || packageRoot(was) != packageRoot(is) || pluginPackage(was) != pluginPackage(is) {
			return true
		}
	}
	return false
}

// adoptHeads takes the head and the indent Core gave each row, and every folder of a chain
// takes the open state of its head. It returns the folders to list: those it opened, which
// have no watch yet, and the last folder of an open chain when it is not listed yet, so the
// chain can go on; closed says it closed a folder, whose watch is to be dropped.
func (t *fileTree) adoptHeads(order []*treeNode, result core.ProjectTreeRows) (list []string, closed bool) {
	for _, n := range order {
		n.head = nil
	}
	for i, at := range result.Rows {
		n, h := order[at], order[result.Heads[i]]
		n.head, n.level = h, result.Depths[i]
		if h == n {
			continue
		}
		for _, folder := range t.chain(n)[1:] {
			if folder.expanded == h.expanded {
				continue
			}
			folder.expanded = h.expanded
			if h.expanded && folder.listed && !folder.loading {
				list = append(list, folder.path)
			}
			closed = closed || !h.expanded
		}
		if h.expanded && n.dir && !n.listed && !n.loading && !n.empty {
			list = append(list, n.path)
		}
	}
	return list, closed
}

// toggleCompactRow opens or closes the row of n when it ends a compact chain, every folder of
// the chain with it, and reports whether it did; an open chain is read again, since its
// folders may have changed while it was closed and unobserved.
func (a *App) toggleCompactRow(p *project, n *treeNode) bool {
	t := &p.tree
	folders := t.chain(n)
	if len(folders) < 2 {
		return false
	}
	open := !folders[0].expanded
	paths := make([]string, len(folders))
	for i, folder := range folders {
		folder.expanded, paths[i] = open, folder.path
	}
	t.invalidateRows(n)
	if !open {
		a.pruneTreeWatches(p)
		return true
	}
	a.listTree(p, paths...)
	return true
}

// closeCompactHead closes the chain whose row n is when n could not be listed, so the open
// head does not ask for the listing again and again.
func (t *fileTree) closeCompactHead(n *treeNode) {
	if h := n.head; h != nil && h != n {
		for _, folder := range t.chain(n) {
			folder.expanded = false
		}
	}
}
