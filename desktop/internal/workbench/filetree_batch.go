package workbench

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pathset"
	"github.com/1lck/Lithe-IDEA/desktop/internal/trash"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file is the batch side of the project tree (matrix id workspace-tree-batch-files): a
// Ctrl or Cmd click adds a row to the marked set, a Shift click marks the rows between the anchor
// and the clicked row, and the context menu of a marked row applies to every marked row: delete
// them, or move the changed files among them to a change list. A folder marked with a file inside
// it stands for its own contents, so the file is left out of the batch. Single-row behaviour is in
// filetree_menu.go and filetree_actions.go.
//
// Delete is one menu item for one item or many, as in the IDE: it opens a dialog that moves the
// items to the system trash, which is the default and can be undone, or deletes them for good.

// treeRemoval is the Delete dialog: open while the user chooses, paths the project-relative
// paths it removes. The project tree and the Git review both open it.
type treeRemoval struct {
	open  bool
	paths []string
}

// treeMoveToTrash moves a file or folder to the system trash; tests replace it, since the trash
// of the machine running them is not theirs to fill.
var treeMoveToTrash = func(full string) error { return trash.Move(context.Background(), full) }

// treePathWithin reports whether at is the ancestor path itself or inside it. The empty path is
// the project root.
func treePathWithin(ancestor, at string) bool {
	return ancestor == "" || at == ancestor || strings.HasPrefix(at, ancestor+"/")
}

type treeWriteBlock uint8

const (
	treeWriteClear treeWriteBlock = iota
	treeWriteRemoving
	treeWriteCopying
)

type copyTargetReservation uint8

const (
	copyTargetReserved copyTargetReservation = iota
	copyTargetBusy
	copyTargetRemoving
)

// treeConflictIn reports whether a path holds, or lies in, one of the active paths.
func treeConflictIn(active map[string]int, paths ...string) bool {
	if len(active) == 0 {
		return false
	}
	for _, at := range paths {
		if pathset.HeldBy(active, at) {
			return true
		}
	}
	written := pathset.Of(paths)
	for root := range active {
		if pathset.HeldBy(written, root) {
			return true
		}
	}
	return false
}

func treeIncrementPaths(counts *map[string]int, paths ...string) {
	if *counts == nil {
		*counts = make(map[string]int, len(paths))
	}
	for _, at := range paths {
		(*counts)[at]++
	}
}

func treeDecrementPaths(counts map[string]int, paths ...string) {
	for _, at := range paths {
		count := counts[at]
		if count <= 1 {
			delete(counts, at)
		} else {
			counts[at] = count - 1
		}
	}
}

// removalConflicts reports whether any project-relative write path is a root being removed, sits
// inside one, or contains one.
func (t *fileTree) removalConflicts(paths ...string) bool {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	return treeConflictIn(t.removing, paths...)
}

// writeConflict reports whether any project-relative write path overlaps an active removal or
// copy. When includeCopySources is true, active copy sources are also treated as blocked.
func (t *fileTree) writeConflict(includeCopySources bool, paths ...string) treeWriteBlock {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if treeConflictIn(t.removing, paths...) {
		return treeWriteRemoving
	}
	if treeConflictIn(t.copyTargets, paths...) {
		return treeWriteCopying
	}
	if includeCopySources && treeConflictIn(t.copySources, paths...) {
		return treeWriteCopying
	}
	return treeWriteClear
}

func (t *fileTree) beginRemoval(paths []string) {
	t.beginWrite()
	t.writeMu.Lock()
	treeIncrementPaths(&t.removing, paths...)
	t.writeMu.Unlock()
}

// endRemoval releases the confirmed roots and the deletion's write slot.
func (t *fileTree) endRemoval(paths []string) {
	t.writeMu.Lock()
	treeDecrementPaths(t.removing, paths...)
	t.writeMu.Unlock()
	t.endWrite()
}

func (t *fileTree) beginCopySource(source string) {
	t.beginWrite()
	t.writeMu.Lock()
	treeIncrementPaths(&t.copySources, source)
	t.writeMu.Unlock()
}

func (t *fileTree) endCopySource(source string) {
	t.writeMu.Lock()
	treeDecrementPaths(t.copySources, source)
	t.writeMu.Unlock()
	t.endWrite()
}

func (t *fileTree) reserveCopyTarget(target string) copyTargetReservation {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if treeConflictIn(t.removing, target) {
		return copyTargetRemoving
	}
	if treeConflictIn(t.copyTargets, target) || treeConflictIn(t.copySources, target) {
		return copyTargetBusy
	}
	treeIncrementPaths(&t.copyTargets, target)
	return copyTargetReserved
}

func (t *fileTree) releaseCopyTarget(target string) {
	t.writeMu.Lock()
	treeDecrementPaths(t.copyTargets, target)
	t.writeMu.Unlock()
}

// Writes are registered and released on the window thread. A move's completion
// registers its history and directory-rule writes before releasing its own slot.
func (t *fileTree) beginWrite() { t.pendingWrites++ }

func (t *fileTree) endWrite() {
	t.pendingWrites--
	if t.pendingWrites != 0 {
		return
	}
	waiters := t.writeWaiters
	t.writeWaiters = nil
	for _, done := range waiters {
		t.afterWrites(done) // An earlier waiter can start a save of its own.
	}
}

func (t *fileTree) afterWrites(done func()) {
	if t.pendingWrites == 0 {
		done()
		return
	}
	t.writeWaiters = append(t.writeWaiters, done)
}

// rejectTreeWrite refuses a project-tree write that overlaps a removal or copy already in
// progress. Keeping concurrent writes out of that subtree prevents files added after deletion
// confirmation from being deleted with it, and prevents partial folder copies from being
// renamed, moved, or deleted mid-copy.
func (a *App) rejectTreeWrite(p *project, operation string, includeCopySources bool, paths ...string) bool {
	switch p.tree.writeConflict(includeCopySources, paths...) {
	case treeWriteRemoving:
		a.operationRejected(operation, "removal_in_progress")
		a.notifyError(i18n.Shared(a.language(), "desktop.files.removalInProgress"))
		return true
	case treeWriteCopying:
		a.operationRejected(operation, "copy_in_progress")
		a.notifyError(i18n.Shared(a.language(), "desktop.files.copyInProgress"))
		return true
	default:
		return false
	}
}

// treeModifiedClick applies a Ctrl, Cmd or Shift click on the row of n to the marked set, as
// Core says (filetree_rows.go).
func (a *App) treeModifiedClick(p *project, n *treeNode, mods gfx.Modifiers) {
	if n == nil {
		return
	}
	action := core.ExtendRow(n.path)
	if mods&ui.Primary != 0 {
		action = core.ToggleRow(n.path)
	}
	a.reduceTreeSelection(p, action)
}

// batchTargets are the nodes a batch operation acts on: the marked rows, without those inside
// another marked folder, in path order, as Core said. Without marks it is the selected row
// alone.
func (t *fileTree) batchTargets() []*treeNode {
	var nodes []*treeNode
	for _, at := range t.targets {
		if n := t.byPath[at]; n != nil && n != t.root {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 && t.selected != nil && t.selected != t.root {
		nodes = []*treeNode{t.selected}
	}
	return nodes
}

// treeBatchMenu declares the context menu of a marked row when several rows are marked: the
// clipboard and the paths of all of them, deleting them, and the Git actions on the changes at or
// below them.
func (a *App) treeBatchMenu(p *project, menu *ui.MenuItems, nodes []*treeNode) {
	lang := a.language()
	count := strconv.Itoa(len(nodes))
	paths := make([]string, 0, len(nodes))
	for _, n := range nodes {
		paths = append(paths, n.path)
	}
	if menu.Item(i18n.Shared(lang, "desktop.files.cut")).Icon(a.actionIcon(actionicons.Cut)).Clicked() {
		ui.After(func() {
			a.treeClipboardWrite(p, paths, true, surfaceContextMenu)
		})
	}
	if menu.Item(i18n.Shared(lang, "desktop.files.copy")).Icon(a.actionIcon(actionicons.Copy)).Clicked() {
		ui.After(func() {
			a.treeClipboardWrite(p, paths, false, surfaceContextMenu)
		})
	}
	menu.Sub(i18n.Shared(lang, "native.copyPathReference"), func(sub *ui.MenuItems) {
		if sub.Item(i18n.SharedFormat(lang, "desktop.contextMenu.copyPaths", map[string]string{"count": count})).Clicked() {
			ui.After(func() { a.copyTreePaths(p, paths, false) })
		}
		if sub.Item(i18n.SharedFormat(lang, "desktop.contextMenu.copyRelativePaths", map[string]string{"count": count})).Clicked() {
			ui.After(func() { a.copyTreePaths(p, paths, true) })
		}
	})
	menu.Separator()
	if menu.Item(i18n.Shared(lang, "desktop.contextMenu.findInSelectedScope")).Icon(a.actionIcon(actionicons.Search)).Clicked() {
		ui.After(func() {
			a.performed("workspace.search.openInScope", surfaceContextMenu)
			a.openFindInFilesInScope(p, paths, false)
		})
	}
	if a.canCompareTexts() && len(nodes) == 2 && !nodes[0].dir && !nodes[1].dir {
		leftPath := filepath.Join(p.root, filepath.FromSlash(nodes[0].path))
		rightPath := filepath.Join(p.root, filepath.FromSlash(nodes[1].path))
		if menu.Item(i18n.Shared(lang, "desktop.contextMenu.compareFiles")).Icon(a.actionIcon(actionicons.Diff)).Clicked() {
			ui.After(func() { a.compareTwoPaths(p, leftPath, rightPath, surfaceContextMenu) })
		}
	}
	menu.Separator()
	if menu.Item(i18n.SharedFormat(lang, "desktop.files.batchDelete", map[string]string{"count": count})).Icon(a.actionIcon(actionicons.Delete)).Clicked() {
		ui.After(func() { a.openTreeRemoval(p, paths) })
	}
	if p.remote == nil {
		a.appendBatchBuildLinkMenu(p, menu, nodes)
	}
	changes := changesUnderNodes(p, nodes)
	if len(changes) == 0 {
		return
	}
	menu.Separator()
	menu.Sub(i18n.Shared(lang, "desktop.files.gitSubmenu"), func(sub *ui.MenuItems) {
		committable := committableBatchChanges(changes)
		if len(committable) > 0 {
			if sub.Item(commitFilesLabel(lang, len(committable))).Icon(a.actionIcon(actionicons.Commit)).Disabled(p.commit.busy).Clicked() {
				ui.After(func() { a.commitTreeBatchChanges(p, committable) })
			}
		}
		stageable := len(stagingPaths(changes)) > 0
		if stageable && sub.Item(i18n.Shared(lang, "git.diff.stage")).Disabled(p.commit.busy).Clicked() {
			ui.After(func() {
				if a.project != p || p == nil {
					return
				}
				a.stageChanges(p, changes, surfaceContextMenu)
			})
		}
		staged := stagedPaths(changes)
		if len(staged) > 0 && sub.Item(i18n.Shared(lang, "git.diff.unstage")).Disabled(p.commit.busy).Clicked() {
			ui.After(func() {
				if a.project != p || p == nil || p.commit.busy {
					return
				}
				normalized, ok := a.normalizeGitChanges(p, p.git.repositoryRoot(p.root), changes)
				if !ok {
					return
				}
				paths := stagedPaths(normalized)
				if len(paths) == 0 {
					return
				}
				a.performed("git.unstageAll", surfaceContextMenu)
				a.writeStaging(p, false, paths)
			})
		}
		if len(committable) > 0 || stageable || len(staged) > 0 {
			sub.Separator()
		}
		if sub.Item(i18n.Shared(lang, "git.rollback")).Icon(a.actionIcon(actionicons.Revert)).Destructive().Clicked() {
			ui.After(func() {
				if a.project != p || p == nil {
					return
				}
				a.openRollback(p, changes)
			})
		}
		sub.Separator()
		sub.Sub(i18n.Shared(lang, "native.moveToChangeList"), func(lists *ui.MenuItems) {
			for _, list := range p.lists.state.Lists {
				id := list.ID
				if lists.Item(a.changeListName(list)).Clicked() {
					ui.After(func() {
						if a.project != p || p == nil {
							return
						}
						a.moveToChangeList(p, changes, id)
					})
				}
			}
		})
	}).Icon(a.actionIcon(actionicons.Vcs))
}

func committableBatchChanges(changes []core.GitChange) []core.GitChange {
	var out []core.GitChange
	for _, change := range changes {
		if change.Staged || change.CanToggleStaging {
			out = append(out, change)
		}
	}
	return out
}

func commitFilesLabel(lang i18n.Language, count int) string {
	if count == 1 {
		return i18n.Shared(lang, "desktop.contextMenu.commitFile")
	}
	return i18n.SharedFormat(lang, "desktop.contextMenu.commitFiles", map[string]string{"count": strconv.Itoa(count)})
}

// stagingPaths are the paths that stage every unstaged or partly staged change.
func stagingPaths(changes []core.GitChange) []string {
	var paths []string
	for _, change := range changes {
		if change.CanToggleStaging && stagesChange(change) {
			paths = append(paths, change.StagingPaths()...)
		}
	}
	return paths
}

// commitTreeBatchChanges stages any unstaged changes among changes without unstaging already
// staged entries, then opens the Commit tool window on its Changes tab.
func (a *App) commitTreeBatchChanges(p *project, changes []core.GitChange) {
	if a.project != p || p == nil || len(changes) == 0 || p.commit.busy {
		return
	}
	changes, ok := a.normalizeGitChanges(p, p.git.repositoryRoot(p.root), changes)
	if !ok || len(changes) == 0 {
		return
	}
	paths := stagingPaths(changes)
	a.performed("git.contextMenu.commitFiles", surfaceContextMenu)
	if len(paths) > 0 {
		a.writeStaging(p, true, paths)
	}
	p.nested.focus = ""
	a.openCommit()
}

// copyTreePaths copies the paths of the project-relative paths, one a line: their absolute paths,
// or their paths relative to the project when relative is set.
func (a *App) copyTreePaths(p *project, paths []string, relative bool) {
	action := "workspace.tree.copyPathBatch"
	if relative {
		action = "workspace.tree.copyRelativePathBatch"
	}
	a.performed(action, surfaceContextMenu)
	lines := make([]string, 0, len(paths))
	for _, at := range paths {
		if relative {
			lines = append(lines, at)
			continue
		}
		lines = append(lines, p.remoteHostPath(filepath.Join(p.root, filepath.FromSlash(at))))
	}
	a.copyMenuText(strings.Join(lines, "\n"))
}

// changesUnderNodes are the changes of the project's repository at or below the nodes. The
// changes are named by their path below the repository root, which holds the project or is it.
func changesUnderNodes(p *project, nodes []*treeNode) []core.GitChange {
	var below []string
	everything := false
	for _, n := range nodes {
		full := filepath.Join(p.root, filepath.FromSlash(n.path))
		if rel, ok := p.gitRelativePath(full); ok {
			below = append(below, rel)
		} else if p.isRepositoryRootPath(full) {
			everything = true
		}
	}
	if everything {
		return slices.Clone(p.git.status.Changes)
	}
	// The batch menu asks on every frame it is open.
	selected := pathset.Of(below)
	var out []core.GitChange
	for _, change := range p.git.status.Changes {
		if pathset.HeldBy(selected, strings.TrimSuffix(change.Path, "/")) {
			out = append(out, change)
		}
	}
	return out
}

// removalPaths are the full paths of the project-relative paths and the open documents at or
// below any of them.
func (a *App) removalPaths(p *project, paths []string) (full []string, docs []*document) {
	seen := map[*document]bool{}
	for _, at := range paths {
		f := filepath.Join(p.root, filepath.FromSlash(at))
		full = append(full, f)
		for _, d := range a.documentsUnder(p, f) {
			if !seen[d] {
				seen[d] = true
				docs = append(docs, d)
			}
		}
	}
	return full, docs
}

// openTreeRemoval opens the Delete dialog for the project-relative paths. The project root is
// never removed, so a path that names it is left out.
func (a *App) openTreeRemoval(p *project, paths []string) {
	kept := slices.DeleteFunc(pathset.Unique(paths), func(at string) bool { return at == "" || at == "." })
	if len(kept) == 0 {
		return
	}
	p.tree.removal = treeRemoval{open: true, paths: kept}
}

// removeTreeItems moves the project-relative paths to the system trash or, when permanent,
// deletes them from disk. The open files at or below them are saved and their tabs closed first,
// so neither loses an edit. Removal then runs in the background: trash commands and large
// permanent deletions must not block the window thread.
func (a *App) removeTreeItems(p *project, paths []string, permanent bool) {
	if p.remote != nil {
		a.remoteRemoveTreeItems(p, paths, permanent)
		return
	}
	if a.rejectTreeWrite(p, "project_tree_remove", true, paths...) {
		return
	}
	if a.shouldRouteTreeFileOps(p) {
		a.removeVcsAwareTreeItems(p, paths, permanent)
		return
	}
	full, docs := a.removalPaths(p, paths)
	parents := treeParents(paths)
	remove, performed, failure := treeMoveToTrash, "workspace.file.trash", trashFailedText
	if permanent {
		remove, performed, failure = os.RemoveAll, "workspace.file.delete", deleteFailedText
	}
	if len(paths) > 1 {
		performed += "Batch"
	}
	// The deletion is confirmed before its documents are saved. Guard the roots for the whole
	// preparation too; otherwise a file moved into one while saving would be deleted moments later.
	p.tree.beginRemoval(paths)
	snapshot := a.prepareHistorySnapshot(p)
	a.saveDocumentsThenOrAbort(p, docs, func() {
		a.closeOpenDocuments(p, docs)
		// The confirmed batch is consumed before the write starts. Ending it here, rather
		// than when the write returns, cannot erase a selection the user makes while it runs.
		a.reduceTreeSelection(p, core.ClearRows())
		kernel := a.kernel
		reconcile := p.captureDeletedGitSelection(full)
		a.background(p, 0, func(ctx context.Context) func(*App) {
			// The files are snapshotted after their editors saved them, so the history keeps
			// what is deleted, and a deleted file can be restored from its folder's history.
			snapshot.take(ctx, "beforeDelete", paths, nil)
			if ctx.Err() != nil {
				// log-exempt: 用户取消：项目已取消这次操作，释放删除占用并保留文件。
				return func(*App) { p.tree.endRemoval(paths) }
			}
			failed := 0
			var reason error
			var removed []string
			for i, f := range full {
				if err := remove(f); err != nil {
					failed++
					reason = err
				} else if i < len(paths) {
					removed = append(removed, paths[i])
				}
			}
			reconcileErr := reconcileDeletedGitSelections(ctx, kernel, reconcile)
			return func(a *App) {
				for _, rel := range removed {
					a.relocateDirectoryRules(p, rel, "")
				}
				a.finishRemoval(p, paths, parents, performed, failed, reason, failure, reconcileErr)
			}
		})
	}, func() {
		p.tree.endRemoval(paths)
	})
}

// closeOpenDocuments closes the tabs of docs that are still open in the project.
func (a *App) closeOpenDocuments(p *project, docs []*document) {
	for _, d := range docs {
		if a.project == p && p.docs.find(d.id) == d && !d.dirty() && !d.saving && (d.view == nil || !d.view.IsComposing()) {
			a.removeDocument(p, d)
		}
	}
}

// treeParents are the directories the project-relative paths sit in, each once, as the tree
// lists them again.
func treeParents(paths []string) []string {
	dirs := make([]string, len(paths))
	for i, at := range paths {
		dirs[i] = path.Dir(at)
	}
	return pathset.Unique(dirs)
}

// finishRemoval lists the directories again and reads the status. A failure is reported once,
// with the last reason, since the rest of a batch still ran; failure words it.
func (a *App) finishRemoval(p *project, paths, parents []string, performed string, failed int, reason error, failure func(i18n.Language, string) string, reconcileErr error) {
	a.performed(performed, surfaceButton)
	if failed > 0 && reason != nil {
		a.operationFailed("project_tree_remove", documentLogError(reason))
		a.notifyError(failure(a.language(), treeErrorReason(reason)))
	}
	a.recordDeletedGitReconcileFailure(p, reconcileErr)
	for _, dir := range parents {
		a.listTree(p, dir)
	}
	a.loadGit(p)
	p.tree.endRemoval(paths)
}

// treeRemovalDialog declares the open Delete dialog: what it removes, Cancel, Delete Permanently,
// and Move to Trash, the default, since the trash can give the items back.
func (a *App) treeRemovalDialog(p *project) {
	r := &p.tree.removal
	if !r.open || len(r.paths) == 0 {
		return
	}
	lang := a.language()
	open := true
	title := i18n.Shared(lang, "desktop.files.deleteTitle")
	description := i18n.SharedFormat(lang, "desktop.files.deleteMessage", map[string]string{"name": path.Base(r.paths[0])})
	if len(r.paths) > 1 {
		title = i18n.Shared(lang, "desktop.files.batchDeleteTitle")
		description = i18n.SharedFormat(lang, "desktop.files.batchDeletePrompt", map[string]string{"count": strconv.Itoa(len(r.paths))})
	}
	run := func(permanent bool) {
		paths := r.paths
		ui.After(func() {
			p.tree.removal = treeRemoval{}
			a.removeTreeItems(p, paths, permanent)
		})
		open = false
	}
	var body func()
	if a.treeRemovalUsesVcsProvider(p, r.paths) {
		body = func() {
			ui.Column().FillWidth().Children(func() {
				ui.Paragraph(i18n.Shared(lang, "vcs.commitFiles.vcsDeleteWarning"), 3).FillWidth().FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning)
			})
		}
	}
	closed := ui.Modal(&open, title, ui.ModalSpec{Description: description, Width: 440}, body, func() {
		if ui.Button(i18n.Shared(lang, "desktop.files.cancel")).Outline().Clicked() {
			open = false
		}
		if ui.Button(i18n.Shared(lang, "desktop.files.deletePermanently")).Danger().Clicked() {
			run(true)
		}
		if ui.Button(i18n.Shared(lang, "desktop.files.moveToTrash")).Primary().Clicked() {
			run(false)
		}
	})
	if closed || !open {
		ui.After(func() { p.tree.removal = treeRemoval{} })
	}
}

// trashFailedText is the message of a trash an item of failed for reason.
func trashFailedText(lang i18n.Language, reason string) string {
	return i18n.SharedFormat(lang, "desktop.files.trashFailed", map[string]string{"reason": reason})
}

// deleteFailedText is the message of a delete an item of failed for reason.
func deleteFailedText(lang i18n.Language, reason string) string {
	return i18n.SharedFormat(lang, "desktop.files.deleteFailed", map[string]string{"reason": reason})
}
