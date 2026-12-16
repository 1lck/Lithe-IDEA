package workbench

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// PR tabs are ordinary Core editor members. Their response and view state lives
// for this project session, independent of the sidebar's repository selection.
const pullRequestMemberPrefix = "github-pr:"

type pullRequestTabSet struct {
	next int
	list []*pullRequestTab
}

func pullRequestMember(id int) string { return pullRequestMemberPrefix + strconv.Itoa(id) }

func memberPullRequest(member string) (int, bool) {
	rest, ok := strings.CutPrefix(member, pullRequestMemberPrefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.Atoi(rest)
	return id, err == nil && id > 0
}

func (s *pullRequestTabSet) find(id int) *pullRequestTab {
	for _, tab := range s.list {
		if tab.id == id && tab.open {
			return tab
		}
	}
	return nil
}

func (s *pullRequestTabSet) remove(tab *pullRequestTab) {
	s.list = slices.DeleteFunc(s.list, func(t *pullRequestTab) bool { return t == tab })
}

func (p *project) selectedPullRequestTab(group string) *pullRequestTab {
	if g := p.terms.bench.Group(group); g != nil {
		if id, ok := memberPullRequest(g.Selected); ok {
			return p.pullRequestTabs.find(id)
		}
	}
	return nil
}

func (a *App) openPullRequestTab(p *project, root string, repo core.GitHubRepo, number uint64) {
	set := &p.pullRequestTabs
	for _, tab := range set.list {
		if tab.issue == nil && tab.root == root && tab.repo != nil && sameGitHubRepository(*tab.repo, repo) && tab.selected == number {
			if !tab.open {
				// A submitted merge outlives closing its tab. Reopening that PR reuses
				// the busy state, so closing cannot enable a duplicate submission.
				if _, ok := a.placeEditorMember(p, pullRequestMember(tab.id)); !ok {
					return
				}
				tab.open = true
				a.loadPullRequestDetail(p, tab)
			}
			a.selectPullRequestEditorTab(p, tab.id)
			return
		}
	}
	id := set.next + 1
	if _, ok := a.placeEditorMember(p, pullRequestMember(id)); !ok {
		return
	}
	tab := &pullRequestTab{id: id, open: true, root: root, repo: &repo, selected: number, tab: pullRequestOverview, mergeMethod: "squash"}
	set.next, set.list = id, append(set.list, tab)
	a.selectPullRequestEditorTab(p, id)
	a.loadPullRequestDetail(p, tab)
}

func (a *App) selectPullRequestEditorTab(p *project, id int) {
	member := pullRequestMember(id)
	g := p.terms.bench.GroupOf(member)
	if g == nil {
		return
	}
	if g.Selected != member && !a.reduceTerminals(p, p.terms.bench, core.ActivateEditor(g.ID, member)) {
		return
	}
	p.docs.group, a.focus = g.ID, focusTarget{}
	a.updatePullRequestVisibility(p)
	if tab := p.pullRequestTabs.find(id); tab != nil && tab.issue == nil {
		sidebar := &a.pullRequests
		if sidebar.owner == p && sidebar.root == tab.root && sidebar.repo != nil && sameGitHubRepository(*sidebar.repo, *tab.repo) {
			sidebar.selected, sidebar.listSelectionPending = tab.selected, true
		}
	}
}

func (a *App) closePullRequestTab(p *project, tab *pullRequestTab) {
	if g := p.terms.bench.GroupOf(pullRequestMember(tab.id)); g != nil {
		group := g.ID
		if !a.reduceTerminals(p, p.terms.bench, core.CloseEditor(group, pullRequestMember(tab.id), emptyPolicy(group), core.SelectAdjacent)) {
			return
		}
		a.focusSelected(p, group)
	}
	if tab.issue != nil && tab.replyPending {
		// Keep the submission guard until the cancelled write actually returns.
		tab.open = false
		tab.detailGen++
		tab.issue.cancelWrite()
		return
	}
	tab.dispose()
	if !tab.mergePending {
		p.pullRequestTabs.remove(tab)
	}
}

// dispose releases all tab-owned responses, text layouts and reads. An already
// submitted write still belongs to the project's bounded background context.
func (pr *pullRequestTab) dispose() {
	if pr.issue != nil && pr.issue.cancelWrite != nil {
		pr.issue.cancelWrite()
	}
	pr.resetReviewHistory()
	pr.closeMarkdown()
	pr.replyMarkdown.preview.close()
	for _, cancel := range []context.CancelFunc{pr.detailCancel, pr.checkCancel, pr.refreshCancel, pr.filesCancel, pr.diffCancel} {
		if cancel != nil {
			cancel()
		}
	}
	*pr = pullRequestTab{id: pr.id, root: pr.root, repo: pr.repo, selected: pr.selected, detailGen: pr.detailGen + 1, checkGen: pr.checkGen + 1,
		tab: pr.tab, mergeMethod: pr.mergeMethod, mergePending: pr.mergePending}
}

func (pr *pullRequestTab) closeMarkdown() {
	pr.descriptionText.close()
	for _, text := range pr.commentTexts {
		text.close()
	}
	for _, row := range pr.reviewRows {
		row.text.close()
	}
}

// Layout selection is the visibility authority even when several editor groups
// show PRs together. Inactive tabs retain their content but stop check polling
// and lose any outstanding merge confirmation.
func (a *App) updatePullRequestVisibility(p *project) {
	for _, tab := range p.pullRequestTabs.list {
		g := p.terms.bench.GroupOf(pullRequestMember(tab.id))
		if g != nil && g.Selected == pullRequestMember(tab.id) {
			if tab.detail != nil && tab.checkCancel == nil && (!tab.checksLoaded || tab.checksRunning()) {
				a.loadPullRequestChecks(p, tab)
			}
			continue
		}
		tab.resetReviewHistory()
		tab.mergeConfirm = nil
		if tab.checkCancel != nil {
			tab.checkCancel()
			tab.checkCancel = nil
			tab.checkGen++
		}
		if tab.refreshCancel != nil {
			tab.refreshCancel()
			tab.refreshCancel = nil
		}
	}
}

func (a *App) drawPullRequestEditor(p *project, tab *pullRequestTab) {
	ui.KeyInt(tab.id)
	ui.Column().Fill().MinHeight(0).Clip().Children(func() {
		a.drawPullRequestDetail(p, tab)
	})
}

func (a *App) pullRequestEditorTitle(tab *pullRequestTab) string {
	if tab.issue != nil {
		return a.issueEditorTitle(tab)
	}
	title := ""
	if tab.detail != nil {
		title = tab.detail.Title
	}
	return i18n.SharedFormat(a.language(), "desktop.github.editorTab.title", map[string]string{"number": strconv.FormatUint(tab.selected, 10), "repository": githubRepositoryName(*tab.repo), "title": title})
}
