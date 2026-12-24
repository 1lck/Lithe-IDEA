package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func canPrepareCommitChange(change core.GitChange) bool {
	return !change.Conflicted && change.CanToggleStaging && len(change.Status) == 2 && change.Path != ""
}

func canPrepareProjectCommitChanges(p *project, changes []core.GitChange) bool {
	if p == nil || p.safeMode() || len(changes) == 0 {
		return false
	}
	for _, change := range changes {
		if !canPrepareCommitChange(change) {
			return false
		}
	}
	if p.lists.inUse() {
		if !p.listsReady() {
			return false
		}
		targetList := p.changeListOf(changes[0])
		for _, change := range changes[1:] {
			if p.changeListOf(change) != targetList {
				return false
			}
		}
	}
	return true
}

func commitSelectionRoots(p *project) []string {
	if p == nil {
		return nil
	}
	var roots []string
	seen := make(map[string]bool)
	add := func(root string) {
		if root == "" {
			return
		}
		cleaned := filepath.Clean(root)
		if seen[cleaned] {
			return
		}
		seen[cleaned] = true
		roots = append(roots, cleaned)
	}
	if p.git.isRepository() {
		add(p.git.repositoryRoot(p.root))
	}
	for _, repo := range p.nested.repos {
		if repo.hasSnapshot() {
			add(repo.root)
		}
	}
	slices.Sort(roots)
	return roots
}

func commitSelectionItems(changes []core.GitChange) []core.GitCommitSelectionItem {
	items := make([]core.GitCommitSelectionItem, len(changes))
	for i, change := range changes {
		items[i] = core.GitCommitSelectionItem{
			Path:         change.Path,
			OriginalPath: change.OriginalPath,
			Status:       change.Status,
		}
	}
	return items
}

func commitSelectionRepositories(p *project, targetRoot string, selected []core.GitChange) []core.GitCommitSelectionRepository {
	targetClean := filepath.Clean(targetRoot)
	roots := commitSelectionRoots(p)
	if !slices.Contains(roots, targetClean) {
		roots = append(roots, targetClean)
		slices.Sort(roots)
	}
	items := commitSelectionItems(selected)
	repos := make([]core.GitCommitSelectionRepository, len(roots))
	for i, root := range roots {
		var chosen []core.GitCommitSelectionItem
		if root == targetClean {
			chosen = items
		} else {
			chosen = []core.GitCommitSelectionItem{}
		}
		repos[i] = core.GitCommitSelectionRepository{
			Root:     root,
			Selected: chosen,
		}
	}
	return repos
}

func commitSelectionBusy(cs *commitState) bool {
	return cs == nil || cs.busy || cs.stagingActive() || cs.review != nil || cs.checks != nil
}

func canOfferPrepareCommitSelection(p *project, changes []core.GitChange) bool {
	return p != nil && !commitSelectionBusy(&p.commit) && canPrepareProjectCommitChanges(p, changes)
}

func canOfferPrepareNestedCommitSelection(p *project, change core.GitChange) bool {
	return p != nil && !p.safeMode() && !commitSelectionBusy(&p.commit) && canPrepareCommitChange(change)
}

func canOfferPrepareWorktreeCommitSelection(p *project, root string, change core.GitChange) bool {
	if p == nil || p.safeMode() || root == "" {
		return false
	}
	entry := p.worktrees.changes[root]
	if entry == nil || entry.busy || entry.loading || entry.err != nil {
		return false
	}
	if p.projectCheckout(root) {
		return canOfferPrepareCommitSelection(p, []core.GitChange{change})
	}
	if cs := p.worktrees.commits[root]; cs != nil && commitSelectionBusy(cs) {
		return false
	}
	return canPrepareCommitChange(change)
}

func (p *project) nestedRepoAvailable(targetRoot string) bool {
	session, trusted := p.gitSession()
	if !trusted || session != p.nested.discoveredSession {
		return false
	}
	targetClean := filepath.Clean(targetRoot)
	for _, repo := range p.nested.repos {
		if filepath.Clean(repo.root) == targetClean && repo.err == nil {
			return true
		}
	}
	return false
}

// prepareCommitSelection prepares the real Git index(es) for changes in targetRoot
// via Core's git.prepareCommitSelection, keeping partial staged content of selected
// paths intact and unstaging unrelated entries across workspace repositories, then
// focuses the commit message field without clearing the draft or auto-committing.
func (a *App) prepareCommitSelection(p *project, targetRoot string, changes []core.GitChange, openCommitPanel bool, surface actionSurface) {
	a.prepareCommitSelectionIn(p, targetRoot, changes, openCommitPanel, "", surface)
}

func (a *App) prepareCommitSelectionIn(p *project, targetRoot string, changes []core.GitChange, openCommitPanel bool, worktreeFocusRoot string, surface actionSurface) {
	if a.project != p || p == nil || p.safeMode() || targetRoot == "" || len(changes) == 0 {
		return
	}
	if commitSelectionBusy(&p.commit) {
		return
	}
	a.performed("git.prepareCommitSelection", surface)
	changes, ok := a.normalizeGitChanges(p, targetRoot, changes)
	if !ok {
		return
	}
	targetIsOwnRepo := p.git.isRepository() && filepath.Clean(targetRoot) == filepath.Clean(p.git.repositoryRoot(p.root))
	if !targetIsOwnRepo && !p.nestedRepoAvailable(targetRoot) {
		a.operationRejected("git_prepare_commit_selection", "selection_changed")
		a.notify(i18n.Shared(a.language(), "vcs.commitFiles.stagingChanged"))
		return
	}
	eligible := false
	if targetIsOwnRepo {
		eligible = canPrepareProjectCommitChanges(p, changes)
	} else {
		eligible = len(changes) > 0
		for _, change := range changes {
			if !canPrepareCommitChange(change) {
				eligible = false
				break
			}
		}
	}
	if !eligible {
		a.operationRejected("git_prepare_commit_selection", "selection_ineligible")
		a.notify(i18n.Shared(a.language(), "vcs.commitFiles.stagingChanged"))
		return
	}
	hadLists := targetIsOwnRepo && p.lists.inUse()
	targetList := ""
	if hadLists {
		targetList = p.changeListOf(changes[0])
		if targetList != p.lists.activeID() {
			a.discardListResults(p)
			p.commit.busy = true
			action := core.ChangeListAction{Type: "activate", ID: targetList}
			a.queueChangeLists(p, changeListJob{action: &action, then: func(a *App, err error) {
				if err != nil {
					p.commit.busy = false
					// log-exempt: 用户取消：项目关闭或请求取消后放弃切换活动变更列表，不记为失败。
					if errors.Is(err, context.Canceled) {
						return
					}
					a.changeListFailed(err)
					return
				}
				if p.safeMode() || p.commit.stagingActive() || p.commit.review != nil || p.commit.checks != nil {
					p.commit.busy = false
					a.operationRejected("git_prepare_commit_selection", "selection_changed")
					a.notify(i18n.Shared(a.language(), "vcs.commitFiles.stagingChanged"))
					return
				}
				if !p.lists.inUse() || !p.listsReady() || p.lists.activeID() != targetList || !commitSelectionChangesInList(p, changes, targetList) {
					p.commit.busy = false
					a.operationRejected("git_prepare_commit_selection", "selection_changed")
					a.notify(i18n.Shared(a.language(), "vcs.commitFiles.stagingChanged"))
					return
				}
				a.runPrepareCommitSelection(p, targetRoot, targetIsOwnRepo, changes, hadLists, targetList, openCommitPanel, worktreeFocusRoot)
			}})
			return
		}
	}
	a.runPrepareCommitSelection(p, targetRoot, targetIsOwnRepo, changes, hadLists, targetList, openCommitPanel, worktreeFocusRoot)
}

func commitSelectionChangesInList(p *project, changes []core.GitChange, targetList string) bool {
	for _, change := range changes {
		if p.changeListOf(change) != targetList {
			return false
		}
	}
	return true
}

func (a *App) runPrepareCommitSelection(p *project, targetRoot string, targetIsOwnRepo bool, changes []core.GitChange, hadLists bool, targetList string, openCommitPanel bool, worktreeFocusRoot string) {
	initialRoots := commitSelectionRoots(p)
	targetClean := filepath.Clean(targetRoot)
	if !slices.Contains(initialRoots, targetClean) {
		initialRoots = append(initialRoots, targetClean)
		slices.Sort(initialRoots)
	}
	selectedSet := make(map[string]bool, len(changes))
	for _, change := range changes {
		selectedSet[change.Path] = true
	}
	repos := commitSelectionRepositories(p, targetRoot, changes)
	kernel := a.kernel
	p.commit.busy = true
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		err := kernel.GitPrepareCommitSelection(ctx, repos)
		return func(a *App) {
			p.commit.busy = false
			// Core requires refreshing affected repositories on both success and failure/cancellation
			// because earlier writes in a multi-repository batch may already have completed.
			if targetIsOwnRepo || worktreeFocusRoot != "" {
				a.checkoutWritten(p, targetRoot)
			} else {
				a.reloadGit(p)
			}
			if len(repos) > 1 || !targetIsOwnRepo {
				a.refreshNestedRepoStatuses(p)
			}
			if err != nil {
				a.reportPrepareCommitSelectionError(p, err)
				return
			}
			currentRoots := commitSelectionRoots(p)
			if !slices.Equal(currentRoots, initialRoots) {
				a.operationRejected("git_prepare_commit_selection", "selection_changed")
				a.notify(i18n.Shared(a.language(), "vcs.commitFiles.stagingChanged"))
				return
			}
			if hadLists {
				if !p.lists.inUse() || !p.listsReady() || p.lists.activeID() != targetList {
					a.operationRejected("git_prepare_commit_selection", "selection_changed")
					a.notify(i18n.Shared(a.language(), "vcs.commitFiles.stagingChanged"))
					return
				}
				for _, ch := range p.git.status.Changes {
					if selectedSet[ch.Path] && p.changeListOf(ch) != targetList {
						a.operationRejected("git_prepare_commit_selection", "selection_changed")
						a.notify(i18n.Shared(a.language(), "vcs.commitFiles.stagingChanged"))
						return
					}
				}
			}
			if worktreeFocusRoot != "" {
				if p.worktrees.selected == worktreeFocusRoot && a.worktreeView.tab == worktreeTabChanges {
					a.worktreeView.commitFocus = true
				}
				a.invalidator.Invalidate()
				return
			}
			if openCommitPanel {
				p.nested.focus = ""
				a.openCommit()
				return
			}
			a.commitView.focus = true
			a.invalidator.Invalidate()
		}
	})
}

func (a *App) prepareWorktreeCommitSelection(p *project, root string, changes []core.GitChange, surface actionSurface) {
	if a.project != p || p == nil || p.safeMode() || root == "" || len(changes) == 0 {
		return
	}
	entry := p.worktrees.changes[root]
	if entry == nil || entry.busy || entry.loading || entry.err != nil {
		return
	}
	if p.projectCheckout(root) {
		a.prepareCommitSelectionIn(p, p.git.repositoryRoot(p.root), changes, false, root, surface)
		return
	}
	target := p.worktreeCommit(root)
	if commitSelectionBusy(target.state) {
		return
	}
	a.performed("git.prepareCommitSelection", surface)
	changes, ok := a.normalizeGitChanges(p, root, changes)
	if !ok {
		return
	}
	for _, change := range changes {
		if !canPrepareCommitChange(change) {
			a.operationRejected("git_prepare_commit_selection", "selection_ineligible")
			a.notify(i18n.Shared(a.language(), "vcs.commitFiles.stagingChanged"))
			return
		}
	}
	repos := []core.GitCommitSelectionRepository{{
		Root:     filepath.Clean(root),
		Selected: commitSelectionItems(changes),
	}}
	kernel := a.kernel
	target.state.busy = true
	entry.busy = true
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		err := kernel.GitPrepareCommitSelection(ctx, repos)
		return func(a *App) {
			target.state.busy = false
			entry.busy = false
			a.checkoutWritten(p, root)
			if err != nil {
				a.reportPrepareCommitSelectionError(p, err)
				return
			}
			if p.worktrees.selected == root && a.worktreeView.tab == worktreeTabChanges {
				a.worktreeView.commitFocus = true
			}
			a.invalidator.Invalidate()
		}
	})
}

func (a *App) reportPrepareCommitSelectionError(p *project, err error) {
	// log-exempt: 用户取消：项目关闭或请求取消后放弃准备所选提交文件，不记为失败。
	if errors.Is(err, context.Canceled) {
		return
	}
	if core.IsGitCommitSelectionStale(err) {
		a.operationRejected("git_prepare_commit_selection", "selection_stale")
		a.notify(i18n.Shared(a.language(), "vcs.commitFiles.stagingChanged"))
		return
	}
	a.operationFailed("git_prepare_commit_selection", p.logError(err))
	a.notifyError(a.text.Commit.StageFailed(err.Error()))
}
