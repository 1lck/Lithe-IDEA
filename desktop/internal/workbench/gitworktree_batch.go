package workbench

import (
	"context"
	"errors"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// The confirmation owns its snapshot. Never look up targets by a live row number after review.
type worktreeRemovalBatch struct {
	root           string
	targets        []core.GitWorktree
	count, removed int
	failures       []error
	list           ui.ListState
}

func (a *App) reviewChosenWorktrees(p *project) {
	w, s := &p.worktrees, &a.worktreeView.choice
	if a.project != p || w.busy || w.loading || len(s.indices) < 2 || s.removable == 0 {
		return
	}
	b := &worktreeRemovalBatch{root: p.git.repositoryRoot(p.root), count: s.removable, targets: make([]core.GitWorktree, 0, len(s.indices))}
	for _, i := range s.indices {
		b.targets = append(b.targets, s.rows[i])
	}
	w.batch, w.dialog = b, worktreeDialogBatchRemove
}

func (a *App) removeChosenWorktrees(p *project, b *worktreeRemovalBatch) {
	const op = "git_worktree_remove"
	w := &p.worktrees
	if a.project != p || w.busy || w.dialog != worktreeDialogBatchRemove || w.batch != b || b == nil {
		return
	}
	w.dialog, w.batch = worktreeDialogNone, nil
	if b.root != p.git.repositoryRoot(p.root) {
		a.rejectWorktreeRemoval(op)
		return
	}
	// A single write slot and a single refresh, even when Git refuses part of the batch.
	a.runWorktreeWrite(p, op, true, func(ctx context.Context, k Kernel, root string) error {
		b.failures = make([]error, len(b.targets))
		for i, target := range b.targets {
			if !target.Actions.Remove.Allowed {
				continue
			}
			err := ctx.Err()
			if err == nil {
				err = checkWorktreeRemoval(ctx, k, root, target)
			}
			if err == nil {
				err = k.GitRemoveWorktree(ctx, root, target.Path, false)
			}
			b.failures[i] = err
			if err == nil {
				b.removed++
			}
		}
		// Per-target errors belong to the result list, not the single-checkout force dialog.
		return nil
	}, nil, func(a *App) {
		for _, err := range b.failures {
			if errors.Is(err, errWorktreeRemovalChanged) {
				a.operationRejected(op, "worktree_changed")
			} else if err != nil {
				a.operationFailed(op, err)
			}
		}
		if a.project != p {
			return
		}
		if b.removed == len(b.targets) {
			a.notifySuccess(b.result(a))
			return
		}
		if !a.canPresentGitResult(p) || !a.chrome.isOpen(catalogIndex[itemGit]) || a.layout.gitTab != gitTabWorktrees {
			a.notifyError(b.result(a))
			return
		}
		b.list = ui.ListState{}
		w.batch, w.dialog = b, worktreeDialogBatchResult
	})
}

func (b *worktreeRemovalBatch) prompt(a *App) string {
	lang := a.language()
	if b.count == 1 {
		return i18n.Shared(lang, "desktop.worktree.batchPromptOne")
	}
	return i18n.SharedFormat(lang, "desktop.worktree.batchPrompt", map[string]string{"count": strconv.Itoa(b.count)})
}

func (b *worktreeRemovalBatch) result(a *App) string {
	return i18n.SharedFormat(a.language(), "desktop.worktree.batchResult", map[string]string{"removed": strconv.Itoa(b.removed), "remaining": strconv.Itoa(len(b.targets) - b.removed)})
}

func (b *worktreeRemovalBatch) rowStatus(a *App, i int) string {
	t, lang := &a.text.Worktrees, a.language()
	target := b.targets[i]
	if !target.Actions.Remove.Allowed {
		return i18n.SharedFormat(lang, "desktop.worktree.batchSkip", map[string]string{"reason": worktreeRemoveBlocked(t, target)})
	}
	if b.failures == nil {
		return t.Remove
	}
	err := b.failures[i]
	switch {
	case err == nil:
		return i18n.Shared(lang, "desktop.worktree.batchRemoved")
	case errors.Is(err, errWorktreeRemovalChanged):
		return i18n.Shared(lang, "desktop.worktree.removeSelectionChanged")
	case worktreeErrorCode(err) == core.CodeGitWorktreeHasChanges:
		return i18n.Shared(lang, "desktop.worktree.batchDirty")
	default:
		return worktreeFailureText(t, true, err)
	}
}
