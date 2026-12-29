package workbench

import (
	"context"
	"errors"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// This file is the Branch Tracking & Push Targets dialog: where every local branch of a
// repository pulls from (upstream) and pushes to (branch.<name>.pushRemote, remote.pushDefault,
// upstream or fallback), plus detection and repair of gone or missing-remote upstreams. Push
// configuration changes stay in a local draft until the user clicks Apply, which checks the
// loaded baseline against current Git config before writing and reloads effective values. Core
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
	// Source-backed drafts for remote.pushDefault and per-branch branch.<name>.pushRemote.
	draftPushDefault string
	draftPushRemotes map[string]string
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

// draftPushRemote returns the draft pushRemote value for branch.
func (s *gitTrackingState) draftPushRemote(branch string) string {
	if v, ok := s.draftPushRemotes[branch]; ok {
		return v
	}
	for _, b := range s.overview.Branches {
		if b.Name == branch {
			return b.PushRemote
		}
	}
	return ""
}

// hasDraftChanges reports whether any push setting draft differs from the loaded Git baseline.
func (s *gitTrackingState) hasDraftChanges() bool {
	if s.draftPushDefault != s.overview.PushDefault {
		return true
	}
	for _, b := range s.overview.Branches {
		if s.draftPushRemote(b.Name) != b.PushRemote {
			return true
		}
	}
	return false
}

// resetDrafts initializes push setting drafts from the loaded overview.
func (s *gitTrackingState) resetDrafts() {
	s.draftPushDefault = s.overview.PushDefault
	s.draftPushRemotes = make(map[string]string, len(s.overview.Branches))
	for _, b := range s.overview.Branches {
		s.draftPushRemotes[b.Name] = b.PushRemote
	}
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
	a.openGitTrackingAt(p, "", surface, pickBranch)
}

// openGitTrackingAt opens the Branch Tracking & Push Targets dialog on repoRoot if non-empty
// and present in workspaceRepositories, otherwise defaulting to the Git Log repository.
func (a *App) openGitTrackingAt(p *project, repoRoot string, surface actionSurface, pickBranch string) {
	if !a.canManageGitTracking(p) || p.tracking.running {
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
	if repoRoot != "" {
		for i, repo := range repos {
			if repo.root == repoRoot {
				selected = i
				break
			}
		}
	} else {
		for i, repo := range repos {
			if repo.id == p.logRepoID() {
				selected = i
				break
			}
		}
	}
	*s = gitTrackingState{open: true, gen: gen, root: repos[selected].root, repos: repos, repo: selected}
	a.loadGitTracking(p, pickBranch, false)
}

// closeGitTracking closes the dialog when no Git write is running, discarding any unapplied
// draft changes and invalidating in-flight reads.
func (a *App) closeGitTracking(p *project) {
	s := &p.tracking
	if s.running {
		return
	}
	s.open, s.loading = false, false
	s.draftPushDefault, s.draftPushRemotes = "", nil
	s.gen++
}

// loadGitTracking reads the repository's tracking overview and remote-tracking branches. When
// preserveDrafts is set, modified push drafts are kept across the reload.
func (a *App) loadGitTracking(p *project, pickBranch string, preserveDrafts bool) {
	kernel, ok := a.kernel.(gitTrackingKernel)
	s := &p.tracking
	if !ok || s.running {
		return
	}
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
			oldPushDefault := s.overview.PushDefault
			hadDraftDefault := s.draftPushDefault != oldPushDefault
			oldDraftDefault := s.draftPushDefault
			oldBaseRemotes := make(map[string]string, len(s.overview.Branches))
			for _, b := range s.overview.Branches {
				oldBaseRemotes[b.Name] = b.PushRemote
			}
			oldDraftRemotes := s.draftPushRemotes
			s.loadErr, s.overview, s.remoteRefs = "", overview, remoteRefs
			if preserveDrafts {
				if hadDraftDefault {
					s.draftPushDefault = oldDraftDefault
				} else {
					s.draftPushDefault = overview.PushDefault
				}
				s.draftPushRemotes = make(map[string]string, len(overview.Branches))
				for _, b := range overview.Branches {
					draft := b.PushRemote
					if oldDraft, ok := oldDraftRemotes[b.Name]; ok && oldDraft != oldBaseRemotes[b.Name] {
						draft = oldDraft
					}
					s.draftPushRemotes[b.Name] = draft
				}
			} else {
				s.resetDrafts()
			}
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

// applyGitTrackingDrafts checks that the repository's Git push config has not changed externally
// since the dialog loaded, then writes all modified push settings and reloads effective values.
func (a *App) applyGitTrackingDrafts(p *project) {
	kernel, ok := a.kernel.(gitTrackingKernel)
	s := &p.tracking
	if !ok || s.running || s.loading || !s.hasDraftChanges() {
		return
	}
	basePushDefault := s.overview.PushDefault
	wantPushDefault := s.draftPushDefault
	pushDefaultChanged := wantPushDefault != basePushDefault
	type branchChange struct {
		name string
		base string
		want string
	}
	var branchChanges []branchChange
	for _, b := range s.overview.Branches {
		want := s.draftPushRemote(b.Name)
		if want != b.PushRemote {
			branchChanges = append(branchChanges, branchChange{name: b.Name, base: b.PushRemote, want: want})
		}
	}
	a.performed("git.tracking.apply", surfaceButton)
	s.running, s.writeErr = true, ""
	gen, root := s.gen, s.root
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		current, err := kernel.GitTrackingOverview(ctx, root)
		conflict := false
		if err == nil {
			if pushDefaultChanged {
				if current.PushDefault != basePushDefault || (wantPushDefault != "" && !slices.Contains(current.Remotes, wantPushDefault)) {
					conflict = true
				}
			}
			if !conflict {
				for _, ch := range branchChanges {
					idx := slices.IndexFunc(current.Branches, func(b core.GitTrackedBranch) bool { return b.Name == ch.name })
					if idx < 0 || current.Branches[idx].PushRemote != ch.base || (ch.want != "" && !slices.Contains(current.Remotes, ch.want)) {
						conflict = true
						break
					}
				}
			}
		}
		pushDefaultWritten := false
		writtenBranches := make(map[string]string)
		if err == nil && !conflict {
			if pushDefaultChanged {
				err = kernel.GitSetPushDefault(ctx, root, wantPushDefault)
				if err == nil {
					pushDefaultWritten = true
				}
			}
			for _, ch := range branchChanges {
				if err != nil {
					break
				}
				err = kernel.GitSetPushRemote(ctx, root, ch.name, ch.want)
				if err == nil {
					writtenBranches[ch.name] = ch.want
				}
			}
		}
		return func(a *App) {
			s := &p.tracking
			if s.gen != gen {
				if err != nil {
					a.operationFailed("git_tracking_apply", p.logError(err))
				}
				return
			}
			s.running = false
			if conflict {
				s.writeErr = i18n.Shared(a.language(), "desktop.gitTracking.conflict")
				a.operationRejected("git_tracking_apply", "config_conflict")
				a.loadGitTracking(p, "", false)
				return
			}
			if err != nil {
				if pushDefaultWritten {
					s.overview.PushDefault = wantPushDefault
				}
				for i := range s.overview.Branches {
					if v, written := writtenBranches[s.overview.Branches[i].Name]; written {
						s.overview.Branches[i].PushRemote = v
					}
				}
				if pushDefaultWritten || len(writtenBranches) > 0 {
					a.reloadGit(p)
					if p.log.started {
						a.loadLog(p)
					}
				}
				// Preserve the user's draft on write failure so they can retry or adjust.
				s.writeErr = reviewReason(err)
				a.operationFailed("git_tracking_apply", p.logError(err))
				return
			}
			a.loadGitTracking(p, "", false)
			a.reloadGit(p)
			if p.log.started {
				a.loadLog(p)
			}
		}
	})
}

// runGitTrackingWrite executes one immediate upstream action, reloads the overview and refreshes
// the Git status and log views.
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
			a.loadGitTracking(p, pickBranch, true)
			a.reloadGit(p)
			if p.log.started {
				a.loadLog(p)
			}
		}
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
