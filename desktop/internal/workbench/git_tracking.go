package workbench

import (
	"context"
	"errors"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/ui"
)

// This file is the Branch Tracking & Push Targets dialog: where every local branch of a
// repository pulls from (upstream) and pushes to (branch.<name>.pushRemote, remote.pushDefault,
// upstream or fallback), plus detection and repair of gone or missing-remote upstreams. Core
// computes the overview and runs every Git write; the dialog is declared in git_tracking_view.go.

// gitTrackingKernel is the part of the kernel the tracking dialog uses. *core.Client implements it.
type gitTrackingKernel interface {
	GitTrackingOverview(ctx context.Context, root string) (core.GitTrackingOverview, error)
	GitReferences(ctx context.Context, root string) (core.GitReferences, error)
	GitSetPushRemote(ctx context.Context, root, branch, remote string) error
	GitSetPushDefault(ctx context.Context, root, remote string) error
	GitSetUpstream(ctx context.Context, root string, branch, upstream core.GitReference) error
	GitUnsetUpstream(ctx context.Context, root string, branch core.GitReference) error
}

// gitTrackingState is what the dialog holds. gen discards answers from an earlier open or
// repository switch.
type gitTrackingState struct {
	open             bool
	gen              int
	root             string
	repos            []workspaceRepository
	repo             int
	loading, running bool
	overview         core.GitTrackingOverview
	remoteRefs       []core.GitReference
	loadErr          string
	writeErr         string
	selected         int
	list             ui.ListState
}

// selectedBranch returns the branch currently selected in the list.
func (s *gitTrackingState) selectedBranch() (core.GitTrackedBranch, bool) {
	if s.selected < 0 || s.selected >= len(s.overview.Branches) {
		return core.GitTrackedBranch{}, false
	}
	return s.overview.Branches[s.selected], true
}

// staleCount counts branches whose upstream is gone or refers to a removed remote.
func (s *gitTrackingState) staleCount() int {
	n := 0
	for _, b := range s.overview.Branches {
		if b.State == "gone" || b.State == "remoteMissing" {
			n++
		}
	}
	return n
}

// canManageGitTracking reports whether the dialog can be opened for p.
func (a *App) canManageGitTracking(p *project) bool {
	_, ok := a.kernel.(gitTrackingKernel)
	return ok && p.hasRepository()
}

// openGitTracking opens the Branch Tracking & Push Targets dialog for the repository the log
// walks (or the first workspace repository) and selects pickBranch if non-empty, else the
// checked-out branch.
func (a *App) openGitTracking(p *project, surface actionSurface, pickBranch string) {
	if !a.canManageGitTracking(p) {
		return
	}
	a.performed("git.branchTracking", surface)
	s := &p.tracking
	gen := s.gen + 1
	repos := p.workspaceRepositories()
	if len(repos) == 0 {
		return
	}
	selected := 0
	for i, repo := range repos {
		if repo.id == p.logRepoID() {
			selected = i
			break
		}
	}
	*s = gitTrackingState{open: true, gen: gen, root: repos[selected].root, repos: repos, repo: selected}
	a.loadGitTracking(p, pickBranch)
}

// closeGitTracking closes the dialog and invalidates in-flight reads.
func (a *App) closeGitTracking(p *project) {
	s := &p.tracking
	s.open, s.running = false, false
	s.gen++
}

// loadGitTracking reads the repository's tracking overview and remote-tracking branches.
func (a *App) loadGitTracking(p *project, pickBranch string) {
	kernel, ok := a.kernel.(gitTrackingKernel)
	if !ok {
		return
	}
	s := &p.tracking
	s.loading = true
	gen, root := s.gen, s.root
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		overview, err := kernel.GitTrackingOverview(ctx, root)
		var remoteRefs []core.GitReference
		var refErr error
		if err == nil {
			var refs core.GitReferences
			refs, refErr = kernel.GitReferences(ctx, root)
			if refErr == nil {
				for _, r := range refs.References {
					if r.Kind == "remote" {
						remoteRefs = append(remoteRefs, r)
					}
				}
			}
		}
		return func(a *App) {
			s := &p.tracking
			if s.gen != gen {
				return
			}
			s.loading = false
			if err != nil {
				s.loadErr = reviewReason(err)
				a.operationFailed("git_tracking_read", p.logError(err))
				return
			}
			// log-exempt: 用户取消：对话框关闭或切换了仓库。
			if refErr != nil && !errors.Is(refErr, context.Canceled) {
				a.backgroundFailed("git_tracking_refs", refErr)
			}
			prevName := ""
			if b, ok := s.selectedBranch(); ok {
				prevName = b.Name
			}
			s.loadErr, s.overview, s.remoteRefs = "", overview, remoteRefs
			target := pickBranch
			if target == "" {
				target = prevName
			}
			picked := -1
			if target != "" {
				picked = slices.IndexFunc(overview.Branches, func(b core.GitTrackedBranch) bool { return b.Name == target })
			}
			if picked < 0 {
				picked = slices.IndexFunc(overview.Branches, func(b core.GitTrackedBranch) bool { return b.Current })
			}
			if picked < 0 {
				picked = 0
			}
			s.selected = min(max(picked, 0), max(len(overview.Branches)-1, 0))
		}
	})
}

// runGitTrackingWrite executes one tracking configuration write, reloads the overview and
// refreshes the Git status and log views.
func (a *App) runGitTrackingWrite(p *project, action, op, pickBranch string, fn func(context.Context, gitTrackingKernel, string) error) {
	kernel, ok := a.kernel.(gitTrackingKernel)
	s := &p.tracking
	if !ok || s.running || s.loading {
		return
	}
	a.performed(action, surfaceButton)
	s.running, s.writeErr = true, ""
	gen, root := s.gen, s.root
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		err := fn(ctx, kernel, root)
		return func(a *App) {
			s := &p.tracking
			if s.gen != gen {
				if err != nil {
					a.operationFailed(op, p.logError(err))
				}
				return
			}
			s.running = false
			if err != nil {
				s.writeErr = reviewReason(err)
				a.operationFailed(op, p.logError(err))
			}
			a.loadGitTracking(p, pickBranch)
			a.reloadGit(p)
			if p.log.started {
				a.loadLog(p)
			}
		}
	})
}

// setGitTrackingPushDefault sets or clears remote.pushDefault for the dialog's repository.
func (a *App) setGitTrackingPushDefault(p *project, remote string) {
	a.runGitTrackingWrite(p, "git.tracking.pushDefault", "git_set_push_default", "", func(ctx context.Context, k gitTrackingKernel, root string) error {
		return k.GitSetPushDefault(ctx, root, remote)
	})
}

// setGitTrackingPushRemote sets or clears branch.<branch>.pushRemote.
func (a *App) setGitTrackingPushRemote(p *project, branch, remote string) {
	a.runGitTrackingWrite(p, "git.tracking.pushRemote", "git_set_push_remote", branch, func(ctx context.Context, k gitTrackingKernel, root string) error {
		return k.GitSetPushRemote(ctx, root, branch, remote)
	})
}

// setGitTrackingUpstream sets branch's upstream to upstream, or unsets it when upstream is nil.
func (a *App) setGitTrackingUpstream(p *project, branch string, upstream *core.GitReference) {
	localRef := core.GitReference{Kind: "local", ShortName: branch, FullName: "refs/heads/" + branch}
	a.runGitTrackingWrite(p, "git.tracking.upstream", "git_set_upstream", branch, func(ctx context.Context, k gitTrackingKernel, root string) error {
		if upstream == nil {
			return k.GitUnsetUpstream(ctx, root, localRef)
		}
		return k.GitSetUpstream(ctx, root, localRef, *upstream)
	})
}

// trackingCandidateTarget builds the remote-tracking reference for candidate remote on branch.
func trackingCandidateTarget(b core.GitTrackedBranch, remote string) core.GitReference {
	branchName := b.UpstreamBranch
	if branchName == "" {
		branchName = b.Name
	}
	return core.GitReference{
		Kind:      "remote",
		ShortName: remote + "/" + branchName,
		FullName:  "refs/remotes/" + remote + "/" + branchName,
	}
}
