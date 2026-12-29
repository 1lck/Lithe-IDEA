package workbench

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/ui"
)

// This file is the Reflog dialog: every move of HEAD in a repository, newest first, with the
// commits no branch, tag or remote-tracking branch reaches marked, so a commit lost to a reset,
// an amend, a rebase or a deleted branch can be found and recovered. Core reads the reflog; the
// dialog's actions open the log's own New Branch, checkout and reset on the chosen commit. The
// dialog is declared in git_reflog_view.go.

// gitReflogKernel is the part of the kernel the dialog uses. *core.Client implements it.
type gitReflogKernel interface {
	GitReflog(ctx context.Context, root string, limit int) (core.GitReflog, error)
}

// gitReflogLimit is how many entries the dialog reads, newest first.
const gitReflogLimit = 500

// gitReflogState is what the dialog holds. gen discards answers from an earlier open or
// repository switch.
type gitReflogState struct {
	open    bool
	gen     int
	root    string
	repos   []workspaceRepository
	repo    int
	loading bool
	reflog  core.GitReflog
	loadErr string
	// lostOnly hides the entries whose commit a reference still reaches.
	lostOnly bool
	// selected is the index in reflog.Entries of the chosen entry, -1 for none.
	selected int
	list     ui.ListState
}

// visible is the indexes in reflog.Entries of the entries the list shows.
func (s *gitReflogState) visible() []int {
	shown := make([]int, 0, len(s.reflog.Entries))
	for i, entry := range s.reflog.Entries {
		if !s.lostOnly || !entry.Referenced {
			shown = append(shown, i)
		}
	}
	return shown
}

// selectedEntry is the chosen entry, while the list shows it.
func (s *gitReflogState) selectedEntry() (core.GitReflogEntry, bool) {
	if s.selected < 0 || s.selected >= len(s.reflog.Entries) {
		return core.GitReflogEntry{}, false
	}
	entry := s.reflog.Entries[s.selected]
	if s.lostOnly && entry.Referenced {
		return core.GitReflogEntry{}, false
	}
	return entry, true
}

// lostCount counts the entries whose commit only the reflog keeps.
func (s *gitReflogState) lostCount() int {
	n := 0
	for _, entry := range s.reflog.Entries {
		if !entry.Referenced {
			n++
		}
	}
	return n
}

// canOpenGitReflog reports whether the dialog can be opened for p.
func (a *App) canOpenGitReflog(p *project) bool {
	_, ok := a.kernel.(gitReflogKernel)
	return ok && p.hasRepository()
}

// openGitReflog opens the dialog on the repository the log walks, else the first one.
func (a *App) openGitReflog(p *project, surface actionSurface) {
	if !a.canOpenGitReflog(p) {
		return
	}
	repos := p.workspaceRepositories()
	if len(repos) == 0 {
		return
	}
	a.performed("git.reflog", surface)
	selected := 0
	for i, repo := range repos {
		if repo.id == p.logRepoID() {
			selected = i
			break
		}
	}
	s := &p.reflog
	*s = gitReflogState{open: true, gen: s.gen + 1, root: repos[selected].root, repos: repos, repo: selected, selected: -1}
	a.loadGitReflog(p)
}

// gitReflogBusy reports whether the Reflog dialog cannot switch repositories or start an
// action because a read or an overlapping branch/history write is running.
func (a *App) gitReflogBusy(p *project) bool {
	return p.reflog.loading || a.branch.busy || p.historyBusy()
}

// selectGitReflogRepository reads the reflog of the workspace repository at index.
func (a *App) selectGitReflogRepository(p *project, index int) {
	s := &p.reflog
	if a.gitReflogBusy(p) || index < 0 || index >= len(s.repos) || index == s.repo {
		return
	}
	s.gen++
	s.repo, s.root = index, s.repos[index].root
	s.reflog, s.selected, s.loadErr, s.list = core.GitReflog{}, -1, "", ui.ListState{}
	a.loadGitReflog(p)
}

// closeGitReflog closes the dialog; a read still running is dropped.
func (a *App) closeGitReflog(p *project) {
	s := &p.reflog
	s.open, s.loading = false, false
	s.gen++
}

// loadGitReflog reads the reflog again, keeping the chosen commit chosen when it is still there.
func (a *App) loadGitReflog(p *project) {
	kernel, ok := a.kernel.(gitReflogKernel)
	if !ok {
		return
	}
	s := &p.reflog
	if s.loading {
		return
	}
	s.loading = true
	gen, root := s.gen, s.root
	keep, _ := s.selectedEntry()
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		reflog, err := kernel.GitReflog(ctx, root, gitReflogLimit)
		return func(a *App) {
			s := &p.reflog
			if s.gen != gen {
				return
			}
			s.loading = false
			if err != nil {
				s.loadErr = reviewReason(err)
				a.operationFailed("git_reflog_read", p.logError(err))
				return
			}
			s.loadErr, s.reflog, s.selected = "", reflog, -1
			for i, entry := range reflog.Entries {
				if entry.Selector == keep.Selector && entry.OID == keep.OID {
					s.selected = i
				}
			}
		}
	})
}

// gitReflogAction is what the dialog does with the chosen entry's commit.
type gitReflogAction int

const (
	gitReflogNewBranch gitReflogAction = iota
	gitReflogCheckout
	gitReflogReset
)

// runGitReflogAction closes the dialog and opens action on the commit of entry, in the
// repository the dialog reads, as the log's menu does for a commit.
func (a *App) runGitReflogAction(p *project, entry core.GitReflogEntry, action gitReflogAction) {
	if a.gitReflogBusy(p) {
		return
	}
	root := p.reflog.root
	a.closeGitReflog(p)
	switch action {
	case gitReflogNewBranch:
		a.beginBranchAt(p, root, entry.OID)
	case gitReflogCheckout:
		a.checkoutRevisionAt(p, root, entry.OID)
	case gitReflogReset:
		a.beginHistoryReset(p, root, entry.OID)
	}
}
