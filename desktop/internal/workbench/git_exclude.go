package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// This file excludes an untracked file or folder from Git on this machine only (matrix id
// workspace-indexing-exclusions): the pattern is added to the common directory's info/exclude,
// which Git reads like .gitignore but which is never committed. The repository's common
// directory comes from Core's watch context, so a linked worktree or a submodule writes to the
// right place. Directory exclusions from the search index are not implemented.

type gitLocalExcludeKernel interface {
	GitWatchContextWithIgnoreCase(ctx context.Context, root string) (core.GitWatchContext, bool, error)
	GitLocalExcludePlan(ctx context.Context, path string, existing []byte, ignoreCase bool) (string, error)
}

// excludeLocally adds the change's pattern to the repository's info/exclude and reads the status
// again. A remote workspace's repository is on its host, where the file is written
// (remoteDocuments.appendInfoExclude).
func (a *App) excludeLocally(p *project, change core.GitChange) {
	kernel, ok := a.kernel.(gitLocalExcludeKernel)
	if !ok {
		return
	}
	a.performed("git.excludeLocally", surfaceContextMenu)
	root := p.git.repositoryRoot(p.root)
	host := a.remoteDocuments(p)
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		watch, found, err := kernel.GitWatchContextWithIgnoreCase(ctx, root)
		if err == nil && !found {
			err = errors.New("not a Git repository")
		}
		ignoreCase := watch.IgnoreCase != nil && *watch.IgnoreCase
		plan := func(existing []byte) (string, error) {
			return kernel.GitLocalExcludePlan(ctx, change.Path, existing, ignoreCase)
		}
		if err == nil && host != nil {
			err = host.appendInfoExclude(ctx, watch.GitCommonDirectory, plan)
		} else if err == nil {
			err = appendInfoExclude(watch.GitCommonDirectory, plan)
		}
		return func(a *App) {
			if err != nil {
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.git.excludeFailed", map[string]string{"reason": a.excludeFailureReason(err)}))
				a.operationFailed("git_exclude", p.logError(documentLogError(err)))
			} else {
				a.notifySuccess(i18n.SharedFormat(a.language(), "desktop.git.excludeDone", map[string]string{"path": change.Path}))
			}
			a.reloadGit(p)
		}
	})
}

// excludeFailureReason is the words for a failed exclusion: a remote workspace's own reasons, such
// as a lost connection, or the error itself.
func (a *App) excludeFailureReason(err error) string {
	if reason, ok := a.remoteDocumentReason(err); ok {
		return reason
	}
	return reviewReason(err)
}

// appendInfoExclude reads the checkout-local file and appends the bytes Core
// planned. It creates the file and its directory only if an append is needed.
func appendInfoExclude(commonDir string, plan func([]byte) (string, error)) error {
	dir := filepath.Join(commonDir, "info")
	file := filepath.Join(dir, "exclude")
	existing, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	addition, err := plan(existing)
	if err != nil || addition == "" {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	if _, err := out.WriteString(addition); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
