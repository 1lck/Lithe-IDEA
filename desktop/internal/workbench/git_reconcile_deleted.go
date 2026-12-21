package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// maxReconcileDeletedSelectionChanges matches Core's per-request limit for
// git.reconcileDeletedSelection.
const maxReconcileDeletedSelectionChanges = 10_000

// deletedGitSelectionReconciler is the optional kernel surface for
// git.reconcileDeletedSelection so narrow test doubles keep compiling.
type deletedGitSelectionReconciler interface {
	GitReconcileDeletedSelection(ctx context.Context, root string, changes []core.GitChange) ([]string, error)
}

type deletedGitSelection struct {
	root    string
	changes []core.GitChange
}

type deletedGitRepoCandidate struct {
	root    string
	changes []core.GitChange
	rel     func(file string) (string, bool)
}

func (p *project) captureDeletedGitSelection(full []string) []deletedGitSelection {
	if p == nil || p.safeMode() || len(full) == 0 {
		return nil
	}
	var candidates []deletedGitRepoCandidate
	ownClean := ""
	if p.git.isRepository() {
		ownRoot := p.git.repositoryRoot(p.root)
		ownClean = filepath.Clean(ownRoot)
		candidates = append(candidates, deletedGitRepoCandidate{
			root:    ownRoot,
			changes: p.git.status.Changes,
			rel:     p.gitRelativePath,
		})
	}
	aliases := p.git.aliases
	for _, repo := range p.nested.repos {
		if !repo.hasSnapshot() || repo.root == "" {
			continue
		}
		if ownClean != "" && filepath.Clean(repo.root) == ownClean {
			continue
		}
		repoRoot := repo.root
		candidates = append(candidates, deletedGitRepoCandidate{
			root:    repoRoot,
			changes: repo.changes,
			rel: func(file string) (string, bool) {
				if rel, ok := gitRelativePath(repoRoot, file); ok {
					return rel, true
				}
				if aliases.projectRoot == p.root && aliases.canonicalProject != "" && aliases.canonicalProject != p.root {
					if rel, ok := gitRelativePathThroughAliases(repoRoot, "", p.root, aliases.canonicalProject, file); ok {
						return rel, true
					}
					if rel, ok := gitRelativePathThroughAliases(repoRoot, "", aliases.canonicalProject, p.root, file); ok {
						return rel, true
					}
				}
				return "", false
			},
		})
	}
	if len(candidates) == 0 {
		return nil
	}

	var order []int
	byRepo := make(map[int][]core.GitChange)
	seen := make(map[int]map[string]bool)
	for _, file := range full {
		bestIdx := -1
		bestRel := ""
		for i, cand := range candidates {
			rel, ok := cand.rel(file)
			if !ok || rel == "" {
				continue
			}
			// Deepest strictly enclosing repository owns the deleted path.
			if bestIdx < 0 || len(rel) < len(bestRel) {
				bestIdx, bestRel = i, rel
			}
		}
		if bestIdx < 0 {
			continue
		}
		prefix := strings.TrimSuffix(bestRel, "/")
		if prefix == "" {
			continue
		}
		for _, ch := range candidates[bestIdx].changes {
			// Core owns A/C vs M/D/R, conflict exclusion, and on-disk checks; here we only
			// skip entries that are not staged two-character statuses so clean/untracked
			// deletes avoid unnecessary Core or remote calls.
			if !ch.Staged || len(ch.Status) != 2 || ch.Path == "" {
				continue
			}
			if ch.Path != prefix && !strings.HasPrefix(ch.Path, prefix+"/") {
				continue
			}
			if seen[bestIdx] == nil {
				seen[bestIdx] = make(map[string]bool)
				order = append(order, bestIdx)
			}
			if seen[bestIdx][ch.Path] {
				continue
			}
			seen[bestIdx][ch.Path] = true
			byRepo[bestIdx] = append(byRepo[bestIdx], ch)
		}
	}
	if len(order) == 0 {
		return nil
	}
	out := make([]deletedGitSelection, 0, len(order))
	for _, idx := range order {
		if len(byRepo[idx]) == 0 {
			continue
		}
		out = append(out, deletedGitSelection{
			root:    candidates[idx].root,
			changes: byRepo[idx],
		})
	}
	return out
}

func mergeDeletedGitSelections(groups []deletedGitSelection) []deletedGitSelection {
	if len(groups) <= 1 {
		return groups
	}
	var order []string
	byRoot := make(map[string][]core.GitChange, len(groups))
	seen := make(map[string]map[string]bool, len(groups))
	for _, group := range groups {
		if len(group.changes) == 0 {
			continue
		}
		if seen[group.root] == nil {
			seen[group.root] = make(map[string]bool, len(group.changes))
			order = append(order, group.root)
		}
		for _, ch := range group.changes {
			if seen[group.root][ch.Path] {
				continue
			}
			seen[group.root][ch.Path] = true
			byRoot[group.root] = append(byRoot[group.root], ch)
		}
	}
	if len(order) == 0 {
		return nil
	}
	out := make([]deletedGitSelection, 0, len(order))
	for _, root := range order {
		out = append(out, deletedGitSelection{root: root, changes: byRoot[root]})
	}
	return out
}

func reconcileDeletedGitSelections(ctx context.Context, kernel Kernel, groups []deletedGitSelection) error {
	if len(groups) == 0 {
		return nil
	}
	reconciler, ok := kernel.(deletedGitSelectionReconciler)
	if !ok {
		return nil
	}
	var firstErr error
	recordErr := func(err error) {
		if err == nil {
			return
		}
		if firstErr == nil || (errors.Is(firstErr, context.Canceled) && !errors.Is(err, context.Canceled)) {
			firstErr = err
		}
	}
	for _, group := range groups {
		for start := 0; start < len(group.changes); start += maxReconcileDeletedSelectionChanges {
			if err := ctx.Err(); err != nil {
				recordErr(err)
				return firstErr
			}
			end := min(start+maxReconcileDeletedSelectionChanges, len(group.changes))
			callCtx, cancel := context.WithTimeout(ctx, gitTimeout)
			_, err := reconciler.GitReconcileDeletedSelection(callCtx, group.root, group.changes[start:end])
			callErr := callCtx.Err()
			cancel()
			if err != nil {
				if errors.Is(callErr, context.DeadlineExceeded) && !errors.Is(err, context.DeadlineExceeded) {
					err = callErr
				} else if errors.Is(ctx.Err(), context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(callErr, context.DeadlineExceeded) {
					err = context.Canceled
				}
				recordErr(err)
				if ctx.Err() != nil {
					return firstErr
				}
			}
		}
	}
	return firstErr
}

func (a *App) recordDeletedGitReconcileFailure(p *project, err error) {
	if err == nil {
		return
	}
	// log-exempt: 用户取消：项目关闭或操作取消后不再记录已删除暂存项的 Git 核对取消。
	if errors.Is(err, context.Canceled) {
		return
	}
	a.backgroundFailed("git_reconcile_deleted_selection", p.logError(err))
}
