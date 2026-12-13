package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// This file keeps an untracked file or folder out of Git. Exclude Locally adds its pattern to
// the common directory's info/exclude (matrix id workspace-indexing-exclusions), which Git reads
// like .gitignore but which is never committed; Add to .gitignore adds it to the .gitignore at the
// repository's root, which is shared with the repository. Core plans the line for either file
// from what it already holds. The repository's common directory comes from Core's watch context,
// so a linked worktree or a submodule writes to the right place. Directory exclusions from the
// search index are not implemented.

type gitLocalExcludeKernel interface {
	GitWatchContextWithIgnoreCase(ctx context.Context, root string) (core.GitWatchContext, bool, error)
	GitLocalExcludePlan(ctx context.Context, path string, existing []byte, ignoreCase bool) (string, error)
}

// excludeLocally adds the change's pattern to the repository's info/exclude and reads the status
// again.
func (a *App) excludeLocally(p *project, change core.GitChange) {
	a.ignoreChange(p, change, false)
}

// addToGitignore adds the change's pattern to the .gitignore at the repository's root and reads
// the status again.
func (a *App) addToGitignore(p *project, change core.GitChange) {
	a.ignoreChange(p, change, true)
}

// ignoreChange adds the change's pattern to the repository's root .gitignore when shared, else
// to its info/exclude. A remote workspace's repository is on its host, where the file is written
// (remoteDocuments.appendIgnoreFile).
func (a *App) ignoreChange(p *project, change core.GitChange, shared bool) {
	kernel, ok := a.kernel.(gitLocalExcludeKernel)
	if !ok {
		return
	}
	action, operation := "git.excludeLocally", "git_exclude"
	if shared {
		action, operation = "git.addToGitignore", "git_gitignore"
	}
	a.performed(action, surfaceContextMenu)
	root := p.git.repositoryRoot(p.root)
	host := a.remoteDocuments(p)
	a.backgroundHostWrite(p, gitTimeout, func(ctx context.Context) func(*App) {
		watch, found, err := kernel.GitWatchContextWithIgnoreCase(ctx, root)
		if err == nil && !found {
			err = errors.New("not a Git repository")
		}
		ignoreCase := watch.IgnoreCase != nil && *watch.IgnoreCase
		plan := func(existing []byte) (string, error) {
			return kernel.GitLocalExcludePlan(ctx, change.Path, existing, ignoreCase)
		}
		file := filepath.Join(watch.GitCommonDirectory, "info", "exclude")
		if shared {
			file = filepath.Join(root, ".gitignore")
		}
		if err == nil && host != nil {
			err = host.appendIgnoreFile(ctx, file, plan)
		} else if err == nil {
			err = appendIgnoreFile(file, plan)
		}
		return func(a *App) {
			if err != nil {
				reason := a.excludeFailureReason(err)
				if shared {
					a.notifyError(i18n.SharedFormat(a.language(), "desktop.git.gitignoreFailed", map[string]string{"reason": reason}))
				} else {
					a.notifyError(i18n.SharedFormat(a.language(), "desktop.git.excludeFailed", map[string]string{"reason": reason}))
				}
				a.operationFailed(operation, p.logError(documentLogError(err)))
			} else if shared {
				a.notifySuccess(i18n.SharedFormat(a.language(), "desktop.git.gitignoreDone", map[string]string{"path": change.Path}))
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

// appendIgnoreFile reads the ignore file and appends the bytes Core planned. It creates the
// file and its directory only if an append is needed.
func appendIgnoreFile(file string, plan func([]byte) (string, error)) error {
	existing, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	addition, err := plan(existing)
	if err != nil || addition == "" {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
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
