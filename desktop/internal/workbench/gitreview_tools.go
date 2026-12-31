package workbench

import (
	"context"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// This file keeps the state and the actions of the Push dialog and of the repositories
// dialog. Core resolves the push destination and validates every write; the dialogs
// show its answers and send the reviewed ones back.

// pushTagChoices are the tag policies of the Push dialog, in the order of its select.
var pushTagChoices = []core.GitPushTags{core.GitPushTagsNone, core.GitPushTagsReachable, core.GitPushTagsAll}

// pushState is the open Push dialog.
type pushState struct {
	open    bool
	loading bool
	gen     int
	err     string
	preview core.GitPushPreview
	hasPrev bool
	// tags indexes pushTagChoices; force asks for a force push bound to the reviewed commit;
	// noVerify skips Git hooks (--no-verify) for this push only.
	tags     int
	force    bool
	noVerify bool
	// target answers a divergent destination; empty until the user picks one.
	target core.PushTargetChoice
	// root is the repository the dialog pushes from, and branch the local branch it pushes,
	// empty for the checked-out one.
	root   string
	branch core.GitReference
	// busy is set while the push runs.
	busy bool
}

// openPush opens the Push dialog on the branch checked out in the repository the log walks.
func (a *App) openPush(p *project, surface actionSurface) {
	a.openPushOf(p, p.logRepositoryRoot(), core.GitReference{}, surface)
}

// openPushOf opens the Push dialog on the local branch of the repository at root, the
// checked-out one when branch is empty, and reads Core's preview. surface is where the user
// asked.
func (a *App) openPushOf(p *project, root string, branch core.GitReference, surface actionSurface) {
	if _, ok := a.reviewKernel(); !ok || !p.hasRepository() {
		return
	}
	s := &p.review.push
	if s.busy {
		return
	}
	*s = pushState{open: true, gen: s.gen + 1, root: root, branch: branch}
	a.performed("git.push.open", surface)
	a.loadPush(p)
}

// closePush closes the dialog; it stays open while a push runs, which has its own Cancel.
func (a *App) closePush(p *project) {
	s := &p.review.push
	if s.busy {
		return
	}
	s.open = false
	s.gen++
}

// loadPush reads the push preview with the choices made so far.
func (a *App) loadPush(p *project) {
	kernel, ok := a.reviewKernel()
	s := &p.review.push
	if !ok || !s.open || s.busy {
		return
	}
	s.loading, s.err, s.gen = true, "", s.gen+1
	gen, tags, target, root, branch := s.gen, pushTagChoices[s.tags], s.target, s.root, s.branch
	policy := a.branchProtectionPolicy(p, root)
	check := a.branchProtectionChecker()
	a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		rules, err := resolveBranchProtectionRules(ctx, check, policy)
		var preview core.GitPushPreview
		if err == nil {
			preview, err = kernel.GitPushPreviewOf(core.WithBranchProtectionRules(ctx, rules), root, branch, tags, target)
		}
		return func(a *App) {
			s := &p.review.push
			if !s.open || s.gen != gen {
				return
			}
			s.loading = false
			if err != nil {
				s.err, s.hasPrev = i18n.Shared(a.language(), "git.pushDialog.previewFailed")+" "+reviewReason(err), false
				a.operationFailed("git_push_preview", err)
				return
			}
			s.preview, s.hasPrev = preview, true
			if preview.BranchProtection != nil && (preview.BranchProtection.BlockForcePush || preview.BranchProtection.BlockDirectPush) {
				s.force = false
			}
		}
	})
}

// canPush reports that the reviewed preview may be sent: it has commits or a new branch to
// publish, and a divergent destination has been answered.
func (s *pushState) canPush() bool {
	if !s.hasPrev || s.loading || s.busy {
		return false
	}
	if s.preview.BranchProtection != nil && s.preview.BranchProtection.BlockDirectPush {
		return false
	}
	if s.preview.TargetKind == "divergent" && s.target == "" {
		return false
	}
	return len(s.preview.Commits) > 0 || s.preview.CreatesRemoteBranch
}

// submitPush closes the dialog immediately and sends the reviewed commits in the background,
// showing progress in the status bar and reporting the outcome through the notifications window.
func (a *App) submitPush(p *project) {
	s := &p.review.push
	// Another push of this repository is refused here; anything else Core queues or runs beside it.
	if !s.canPush() || p.log.sync.running(s.root, "git_push") {
		return
	}
	preview, tagsIndex, tags, target, force, noVerify, root, branch := s.preview, s.tags, pushTagChoices[s.tags], s.target, s.force, s.noVerify, s.root, s.branch
	policy := a.branchProtectionPolicy(p, root)
	check := a.branchProtectionChecker()
	a.performed("git.push", surfaceButton)
	s.busy = true
	s.open = false
	run := a.runSyncAt(p, root, "git_push", i18n.Shared(a.language(), "git.pushing"), nil, func(ctx context.Context, kernel Kernel, root string) (func(*App), error) {
		pusher, ok := kernel.(gitReviewKernel)
		if !ok {
			return nil, errors.New("push is not available")
		}
		rules, err := resolveBranchProtectionRules(ctx, check, policy)
		if err != nil {
			return nil, err
		}
		if err := pusher.GitPush(core.WithBranchProtectionRules(ctx, rules), root, preview, tags, target, force, noVerify); err != nil {
			return nil, err
		}
		return func(a *App) { a.notifySuccess(i18n.Shared(a.language(), "git.changesPushed")) }, nil
	})
	review := func(a *App) {
		if a.project != p || p.review.push.busy {
			return
		}
		// Recreate the review for the failed push's own repository and branch even if the user
		// opened Push for another branch in the meantime.
		p.review.push = pushState{
			open:   true,
			gen:    p.review.push.gen + 1,
			root:   root,
			branch: branch,
			tags:   tagsIndex,
			target: target,
			force:  force,
		}
		a.loadPush(p)
	}
	if run == nil {
		s.busy = false
		return
	}
	run.done = func(a *App, err error) {
		s := &p.review.push
		s.busy = false
		if err == nil || errors.Is(err, context.Canceled) || core.IsAuthenticationFailure(err) {
			return
		}
		if updatableRejection(err) {
			a.updateRejectedPush(p, rejectedPush{
				root: root, branch: preview.LocalBranch, upstream: preview.Remote + "/" + preview.RemoteBranch,
				tags: tags, target: target, checkedOut: branch.FullName == "" || branch.IsCurrent, noVerify: noVerify, review: review,
			})
			return
		}
		lang := a.language()
		title := i18n.SharedFormat(lang, "desktop.gitReview.operationFailed", map[string]string{"reason": pushFailureReason(lang, err)})
		a.notifyOperationAction(title, "", i18n.Shared(lang, "desktop.gitReview.pushReviewAction"), review)
	}
}

// --- Repositories ---

// toolsState is the open dialog of the repositories Core discovered under the project folder.
// The stashes have the Commit tool window's Stash tab (stash.go) and the worktrees the Git tool
// window's Worktrees tab (gitworktree.go).
type toolsState struct {
	open    bool
	loading bool
	gen     int
	// err is why the last read failed.
	err string

	repositories []core.WorkspaceRepository
	repoList     ui.ListState
}

// openTools opens the repositories dialog and reads the list.
func (a *App) openTools(p *project) {
	if _, ok := a.reviewKernel(); !ok {
		return
	}
	t := &p.review.tools
	if !t.open {
		t.open, t.loading, t.err = true, false, ""
	} else if t.loading {
		return
	} else {
		t.err = ""
	}
	a.performed("git.tools.open", surfaceMenu)
	a.loadTools(p)
}

// closeTools closes the dialog.
func (a *App) closeTools(p *project) {
	t := &p.review.tools
	t.open, t.loading = false, false
	t.gen++
}

// loadTools reads the repositories of the dialog in the background.
func (a *App) loadTools(p *project) {
	kernel, ok := a.reviewKernel()
	t := &p.review.tools
	if !ok || !t.open || t.loading {
		return
	}
	t.loading, t.gen = true, t.gen+1
	gen, folder := t.gen, p.root
	a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		discovery, err := kernel.DiscoverWorkspaceRepositories(ctx, folder)
		return func(a *App) {
			t := &p.review.tools
			if !t.open || t.gen != gen {
				return
			}
			t.loading, t.repositories = false, discovery.Repositories
			if err != nil {
				t.err = reviewReason(err)
				a.operationFailed("git_repositories", err)
				return
			}
			t.err = ""
		}
	})
}
