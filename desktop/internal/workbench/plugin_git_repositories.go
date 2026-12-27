package workbench

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// repositoryKernel is the Core that finds the repository of a folder and its worktrees.
type repositoryKernel interface {
	GitRepositoryRoot(ctx context.Context, root string) (string, error)
	GitWorktrees(ctx context.Context, root string) ([]core.GitWorktree, error)
}

// GitRepositories answers lithe/host/git/repositories (plan API-42) with what Git says now, which
// may be ahead of what the window shows. Git reads nothing in a workspace the user has not trusted.
func (w pluginWorkbench) GitRepositories(ctx context.Context, root string) ([]pluginservice.GitRepository, error) {
	kernel, ok := w.app.kernel.(repositoryKernel)
	if !ok {
		return nil, hostError(pluginservice.CodeUnavailable, "This window cannot read repositories.")
	}
	folder, err := onWindow(w.app, ctx, func(a *App) (string, error) {
		p, err := a.localProjectAt(root)
		if err != nil {
			return "", err
		}
		if p.safeMode() {
			return "", hostError(pluginhost.CodePermissionDenied, "The user has not trusted this workspace.")
		}
		return p.root, nil
	})
	if err != nil {
		return nil, err
	}
	checkout, err := kernel.GitRepositoryRoot(ctx, folder)
	if err != nil || checkout == "" {
		return nil, err
	}
	worktrees, err := kernel.GitWorktrees(ctx, folder)
	if err != nil {
		return nil, err
	}
	return []pluginservice.GitRepository{gitRepositoryOf(checkout, worktrees)}, nil
}

// gitRepositoryOf is the repository checked out at checkout, whose worktrees Git listed.
func gitRepositoryOf(checkout string, worktrees []core.GitWorktree) pluginservice.GitRepository {
	worktrees = slices.DeleteFunc(slices.Clone(worktrees), func(w core.GitWorktree) bool { return w.IsBare || w.Path == "" })
	current := slices.IndexFunc(worktrees, func(w core.GitWorktree) bool { return w.IsCurrent })
	if current < 0 {
		// Git names a submodule's main worktree by its Git directory instead of the checkout.
		if current = slices.IndexFunc(worktrees, func(w core.GitWorktree) bool { return w.IsPrimary }); current < 0 {
			worktrees, current = append(worktrees, core.GitWorktree{}), len(worktrees)
		}
		worktrees[current].Path = checkout
	}
	repository := pluginservice.GitRepository{Worktrees: make([]pluginservice.GitCheckout, len(worktrees))}
	for at, worktree := range worktrees {
		repository.Worktrees[at] = pluginservice.GitCheckout{
			Root:   filepath.FromSlash(worktree.Path),
			Branch: strings.TrimPrefix(worktree.Branch, "refs/heads/"),
		}
	}
	repository.Root, repository.Branch = repository.Worktrees[current].Root, repository.Worktrees[current].Branch
	return repository
}
