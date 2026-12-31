package workbench

import (
	"context"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// This file is the Git Hooks dialog: every hook in a repository's effective hooks directory,
// its provenance (default .git/hooks vs core.hooksPath), executability, and safe toggle.
// Core resolves the hooks directory and performs platform-appropriate enable/disable; this
// file owns dialog state, stale-generation guards, and actions. The dialog is declared in
// git_hooks_view.go.

// gitHooksKernel is the part of the kernel the Git Hooks dialog uses. *core.Client implements it.
type gitHooksKernel interface {
	GitHooks(ctx context.Context, root string) (core.GitHooksSnapshot, error)
	GitSetHookEnabled(ctx context.Context, root, name string, enabled bool) (core.GitHook, error)
}

// gitHooksState is what the Git Hooks dialog holds. gen discards stale completions after
// close, reopen, or repository switch.
type gitHooksState struct {
	open      bool
	gen       int
	root      string
	repos     []workspaceRepository
	repo      int
	loading   bool
	toggling  string
	snapshot  core.GitHooksSnapshot
	hasSnap   bool
	loadErr   string
	toggleErr string
	selected  int
	list      ui.ListState
}

// selectedHook is the chosen hook entry when selected points inside snapshot.Hooks.
func (s *gitHooksState) selectedHook() (core.GitHook, bool) {
	if s.selected < 0 || s.selected >= len(s.snapshot.Hooks) {
		return core.GitHook{}, false
	}
	return s.snapshot.Hooks[s.selected], true
}

// busy reports whether the dialog is loading or toggling a hook.
func (s *gitHooksState) busy() bool {
	return s.loading || s.toggling != ""
}

// canOpenGitHooks reports whether the Git Hooks dialog can be opened for p.
func (a *App) canOpenGitHooks(p *project) bool {
	_, ok := a.kernel.(gitHooksKernel)
	return ok && p.hasRepository()
}

// openGitHooks opens the Git Hooks dialog on the repository the log walks, else the first one.
func (a *App) openGitHooks(p *project, surface actionSurface) {
	if !a.canOpenGitHooks(p) {
		return
	}
	repos := p.workspaceRepositories()
	if len(repos) == 0 {
		return
	}
	a.performed("git.hooks", surface)
	selected := 0
	for i, repo := range repos {
		if repo.id == p.logRepoID() {
			selected = i
			break
		}
	}
	s := &p.hooks
	*s = gitHooksState{
		open: true, gen: s.gen + 1, root: repos[selected].root,
		repos: repos, repo: selected, selected: -1,
	}
	a.loadGitHooks(p)
}

// closeGitHooks closes the dialog; any in-flight read or toggle completion is ignored.
func (a *App) closeGitHooks(p *project) {
	s := &p.hooks
	s.open, s.loading, s.toggling = false, false, ""
	s.gen++
}

// selectGitHooksRepository switches the dialog to the repository at index and reloads.
func (a *App) selectGitHooksRepository(p *project, index int) {
	s := &p.hooks
	if s.busy() || index < 0 || index >= len(s.repos) || index == s.repo {
		return
	}
	s.gen++
	s.repo, s.root = index, s.repos[index].root
	s.snapshot, s.hasSnap, s.selected = core.GitHooksSnapshot{}, false, -1
	s.loadErr, s.toggleErr, s.list = "", "", ui.ListState{}
	a.loadGitHooks(p)
}

// loadGitHooks reads the effective hooks directory and entries of the selected repository.
func (a *App) loadGitHooks(p *project) {
	kernel, ok := a.kernel.(gitHooksKernel)
	if !ok {
		return
	}
	s := &p.hooks
	if s.busy() {
		return
	}
	s.loading, s.loadErr, s.toggleErr = true, "", ""
	gen, root := s.gen, s.root
	keep, _ := s.selectedHook()
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		snapshot, err := kernel.GitHooks(ctx, root)
		return func(a *App) {
			s := &p.hooks
			if !s.open || s.gen != gen {
				return
			}
			s.loading = false
			if err != nil {
				s.loadErr = reviewReason(err)
				a.operationFailed("git_hooks_read", p.logError(err))
				return
			}
			s.loadErr, s.snapshot, s.hasSnap, s.selected = "", snapshot, true, -1
			for i, hook := range snapshot.Hooks {
				if hook.Name == keep.Name && hook.Path == keep.Path {
					s.selected = i
					break
				}
			}
		}
	})
}

// toggleGitHook enables or disables one toggleable hook and updates its row in place.
func (a *App) toggleGitHook(p *project, hook core.GitHook, enabled bool) {
	kernel, ok := a.kernel.(gitHooksKernel)
	if !ok {
		return
	}
	s := &p.hooks
	// A deferred UI callback can outlive the listing it was built from.
	// Recheck the current repository and entry before dispatching a write.
	if !s.open || s.busy() || !s.hasSnap || !s.snapshot.Editable || !hook.Toggleable ||
		!slices.Contains(s.snapshot.Hooks, hook) {
		return
	}
	s.toggling, s.toggleErr = hook.Name, ""
	gen, root, name := s.gen, s.root, hook.Name
	a.performed("git.hooks.toggle", surfaceButton)
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		updated, err := kernel.GitSetHookEnabled(ctx, root, name, enabled)
		return func(a *App) {
			s := &p.hooks
			if !s.open || s.gen != gen {
				return
			}
			s.toggling = ""
			if err != nil {
				s.toggleErr = i18n.SharedFormat(a.language(), "desktop.gitHooks.toggleFailed", map[string]string{
					"name":   name,
					"reason": reviewReason(err),
				})
				a.operationFailed("git_hooks_toggle", p.logError(err))
				return
			}
			for i := range s.snapshot.Hooks {
				if s.snapshot.Hooks[i] == hook {
					s.snapshot.Hooks[i] = updated
					break
				}
			}
		}
	})
}

// openGitHookFile closes the dialog and opens the selected hook script in the editor.
func (a *App) openGitHookFile(p *project, hook core.GitHook) {
	if hook.Path == "" {
		return
	}
	a.closeGitHooks(p)
	a.openFile(p, hook.Path)
}
