package workbench

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// This file holds the file operations of the project tree that the menu runs without a dialog
// (matrix id workspace-files): Duplicate copies a file or folder beside itself under a Core-chosen
// "copy" name via workspace.planDuplicate and workspace.copyEntry.

const (
	duplicateRetryLimit  = 512
	maxDuplicateExisting = 100_000
)

// duplicateTreeItem copies the row's file or folder next to it as "<name> copy", "<name> copy 2"
// and so on through Core without blocking the window thread, and shows the copy in the tree.
func (a *App) duplicateTreeItem(p *project, n *treeNode) {
	if n == nil || n == p.tree.root {
		return
	}
	if p.remote != nil {
		a.remoteDuplicateTreeItem(p, n)
		return
	}
	sourceRel := n.path
	if a.rejectTreeWrite(p, "project_tree_duplicate", false, sourceRel) {
		return
	}
	if parent := treeParentPath(sourceRel); parent != "" && a.rejectTreeWrite(p, "project_tree_duplicate", true, parent) {
		return
	}
	a.performed("workspace.file.duplicate", surfaceContextMenu)
	p.tree.beginCopySource(sourceRel)
	root, kernel, tree := p.root, a.kernel, &p.tree
	a.background(p, 0, func(ctx context.Context) func(*App) {
		entry, err := duplicateTreeEntry(ctx, kernel, tree, root, sourceRel)
		return func(a *App) {
			defer tree.endCopySource(sourceRel)
			if err != nil {
				a.operationFailed("project_tree_duplicate", documentLogError(err))
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.files.duplicateFailed", map[string]string{"reason": treeErrorReason(err)}))
				return
			}
			a.listTree(p, treeDir(p, entry.FullPath))
			a.loadGit(p)
			a.refreshActiveVcsStatuses(p)
		}
	})
}

// duplicateTreeEntry supplies native sibling facts to Core's workspace.planDuplicate and copies
// through workspace.copyEntry without replacing an existing entry, replanning on collision
// within a bounded retry budget.
func duplicateTreeEntry(ctx context.Context, kernel Kernel, tree *fileTree, root, sourceRel string) (core.WorkspaceEntry, error) {
	if kernel == nil {
		return core.WorkspaceEntry{}, errors.ErrUnsupported
	}
	sourceFull := filepath.Join(root, filepath.FromSlash(sourceRel))
	info, err := os.Lstat(sourceFull)
	if err != nil {
		return core.WorkspaceEntry{}, err
	}
	entries, err := os.ReadDir(filepath.Dir(sourceFull))
	if err != nil {
		return core.WorkspaceEntry{}, err
	}
	existing := make([]string, 0, min(len(entries), maxDuplicateExisting))
	for _, entry := range entries {
		if len(existing) == maxDuplicateExisting {
			break
		}
		existing = append(existing, entry.Name())
	}
	sourceDir := path.Dir(sourceRel)
	for attempt := 0; attempt < duplicateRetryLimit; attempt++ {
		if err := ctx.Err(); err != nil {
			return core.WorkspaceEntry{}, err
		}
		chosen, err := kernel.PlanWorkspaceDuplicate(ctx, filepath.Base(sourceFull), info.IsDir(), existing, false)
		if err != nil {
			return core.WorkspaceEntry{}, err
		}
		target := path.Join(sourceDir, chosen)
		if tree != nil && tree.reserveCopyTarget(target) != copyTargetReserved {
			if len(existing) >= maxDuplicateExisting {
				return core.WorkspaceEntry{}, &core.Error{Code: core.CodeEntryExists, Command: "workspace.copyEntry"}
			}
			existing = append(existing, chosen)
			continue
		}
		entry, err := kernel.CopyWorkspaceEntry(ctx, root, sourceRel, target)
		if tree != nil {
			tree.releaseCopyTarget(target)
		}
		var refusal *core.Error
		if !errors.As(err, &refusal) || refusal.Code != core.CodeEntryExists {
			return entry, err
		}
		if len(existing) >= maxDuplicateExisting {
			return core.WorkspaceEntry{}, err
		}
		existing = append(existing, chosen)
	}
	return core.WorkspaceEntry{}, &core.Error{Code: core.CodeEntryExists, Command: "workspace.copyEntry"}
}
