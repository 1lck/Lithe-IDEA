package workbench

import (
	"context"
	"fmt"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// normalizeGitChanges asks Core (git.normalizeChangeTargets) to drop entries covered
// by a selected untracked directory summary of root. Single-item and empty selections
// cannot contain a strict descendant of another selected summary and return a clone.
// Any Core error or invalid index fails closed, logs git_normalize_change_targets,
// and notifies the user so callers never act on an ambiguous target list.
func (a *App) normalizeGitChanges(p *project, root string, changes []core.GitChange) ([]core.GitChange, bool) {
	if len(changes) <= 1 {
		return slices.Clone(changes), true
	}
	targets := make([]core.GitChangeTarget, len(changes))
	for i, change := range changes {
		targets[i] = core.GitChangeTarget{
			Root:               root,
			Path:               change.Path,
			UntrackedDirectory: change.IsUntrackedDirectorySummary(),
		}
	}
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	indices, err := a.kernel.GitNormalizeChangeTargets(ctx, targets)
	if err == nil {
		normalized := make([]core.GitChange, 0, len(indices))
		prev := -1
		for _, at := range indices {
			if at < 0 || at >= len(changes) || at <= prev {
				err = fmt.Errorf("git.normalizeChangeTargets returned invalid index %d of %d changes", at, len(changes))
				break
			}
			prev = at
			normalized = append(normalized, changes[at])
		}
		if err == nil {
			return normalized, true
		}
	}
	logErr := err
	if p != nil {
		logErr = p.logError(err)
	}
	a.operationFailed("git_normalize_change_targets", logErr)
	a.notifyError(a.text.Errors.Core(err.Error()))
	return nil, false
}
