package workbench

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/vivaui/viva/ui"
)

const issuePageSize = 30

type githubIssue struct {
	Number        uint64         `json:"number"`
	Title         string         `json:"title"`
	State         string         `json:"state"`
	Body          string         `json:"body"`
	URL           string         `json:"url"`
	Author        githubapi.User `json:"author"`
	CreatedAt     string         `json:"createdAt"`
	UpdatedAt     string         `json:"updatedAt"`
	CommentsCount int            `json:"commentsCount"`
	// Labels come from the inbox row; the getIssue response does not carry them yet.
	Labels []string `json:"labels"`
}

type githubIssueTab struct {
	session     int
	detail      githubIssue
	page        int
	more        bool
	cancelWrite context.CancelFunc
}

func (a *App) issueAccount() (int, string) {
	g := a.github
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.issueSession, g.token
}

func (a *App) closeIssueTabs() {
	p := a.project
	if p == nil {
		return
	}
	for _, tab := range slices.Clone(p.pullRequestTabs.list) {
		if tab.issue != nil {
			tab.replyPending = false // Account changes discard even a pending draft.
			a.closePullRequestTab(p, tab)
		}
	}
}

func (a *App) openIssueTab(p *project, root string, row githubInboxRow) bool {
	session, token := a.issueAccount()
	if token == "" || row.Number == 0 || row.repo.Owner == "" || row.repo.Name == "" {
		return false
	}
	set := &p.pullRequestTabs
	for _, tab := range set.list {
		if tab.issue == nil || tab.issue.session != session || tab.root != root || tab.selected != row.Number || !sameGitHubRepository(*tab.repo, row.repo) {
			continue
		}
		if !tab.open {
			if _, ok := a.placeEditorMember(p, pullRequestMember(tab.id)); !ok {
				return false
			}
			tab.open = true
		}
		a.selectPullRequestEditorTab(p, tab.id)
		return true
	}
	id := set.next + 1
	if _, ok := a.placeEditorMember(p, pullRequestMember(id)); !ok {
		return false
	}
	issue := &githubIssueTab{session: session, detail: githubIssue{Number: row.Number, Title: row.Title, URL: row.URL, Labels: slices.Clone(row.Labels)}}
	tab := &pullRequestTab{id: id, open: true, root: root, repo: &row.repo, selected: row.Number, issue: issue, replyMarkdown: pullRequestMarkdownDraft{editing: true}}
	set.next, set.list = id, append(set.list, tab)
	a.selectPullRequestEditorTab(p, id)
	a.loadIssuePage(p, tab, 1)
	return true
}

// Page one refreshes the snapshot. Later pages extend it; the cursor advances
// only on success, independently of replies appended before their page arrives.
func (a *App) loadIssuePage(p *project, tab *pullRequestTab, page int) {
	s := tab.issue
	session, token := a.issueAccount()
	client := a.githubAPI()
	if !tab.open || s == nil || s.session != session || client == nil || token == "" || tab.replyPending {
		return
	}
	if page != 1 && (!s.more || page != s.page+1 || tab.detailCancel != nil) {
		return
	}
	if tab.detailCancel != nil {
		tab.detailCancel()
	}
	tab.detailGen++
	tab.detailErr = ""
	gen, repo, number := tab.detailGen, *tab.repo, tab.selected
	tab.detailCancel = a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		req := core.GitHubRequest{Operation: "getIssue", Repository: &repo, PullNumber: number}
		var detail githubIssue
		var comments []githubapi.Comment
		var err error
		if page == 1 {
			var raw json.RawMessage
			raw, err = client.Do(ctx, req, token)
			if err == nil {
				err = json.Unmarshal(raw, &detail)
				if err == nil && detail.Number != number {
					err = errors.New("unexpected GitHub issue number")
				}
			}
		}
		if err == nil && ctx.Err() == nil {
			req.Operation, req.Page, req.PerPage = "listIssueComments", page, issuePageSize
			var raw json.RawMessage
			raw, err = client.Do(ctx, req, token)
			if err == nil {
				comments, err = githubapi.DecodeComments(raw)
			}
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		a.githubOperationFailedIn(ctx, "github_issue_detail", err)
		return func(a *App) {
			current, _ := a.issueAccount()
			if !tab.open || tab.issue != s || current != session || tab.detailGen != gen {
				return
			}
			tab.detailCancel = nil
			if err != nil {
				tab.detailErr = githubFailure(a.language(), err)
				return
			}
			if page == 1 {
				tab.closeMarkdown()
				tab.comments, tab.commentTexts = nil, nil
				tab.conversationList = ui.ListState{}
				// getIssue does not return labels yet; keep the ones the inbox row brought.
				if len(detail.Labels) == 0 {
					detail.Labels = s.detail.Labels
				}
				s.detail = detail
				tab.descriptionText = newPullRequestMarkdown(detail.Body)
			}
			tab.addIssueComments(comments)
			s.page = page
			s.more = len(comments) > 0 && len(tab.comments) < s.detail.CommentsCount
		}
	})
}

func (tab *pullRequestTab) addIssueComments(comments []githubapi.Comment) {
	for _, comment := range comments {
		// GitHub returns oldest first. Insert before any locally posted replies.
		i, found := slices.BinarySearchFunc(tab.comments, comment.ID, func(c githubapi.Comment, id uint64) int {
			return cmp.Compare(c.ID, id)
		})
		if !found {
			tab.comments = slices.Insert(tab.comments, i, comment)
			tab.commentTexts = slices.Insert(tab.commentTexts, i, newPullRequestMarkdown(comment.Body))
		}
	}
}

func (a *App) postIssueComment(p *project, tab *pullRequestTab) {
	s := tab.issue
	session, token := a.issueAccount()
	client := a.githubAPI()
	body := tab.replyField.Text()
	if !tab.open || s == nil || s.session != session || token == "" || client == nil || s.page == 0 || tab.detailCancel != nil || tab.replyPending || strings.TrimSpace(body) == "" {
		return
	}
	repo, number, gen := *tab.repo, tab.selected, tab.detailGen
	tab.replyPending, tab.detailErr = true, ""
	s.cancelWrite = a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		raw, err := client.Do(ctx, core.GitHubRequest{Operation: "createIssueComment", Repository: &repo, PullNumber: number, Body: &body}, token)
		var comment githubapi.Comment
		if err == nil {
			err = json.Unmarshal(raw, &comment)
			if err == nil && comment.ID == 0 {
				err = errors.New("missing GitHub comment ID")
			}
		}
		a.githubOperationFailedIn(ctx, "github_issue_comment", err)
		return func(a *App) {
			current, _ := a.issueAccount()
			if tab.issue != s || current != session {
				return
			}
			s.cancelWrite, tab.replyPending = nil, false
			if !tab.open {
				tab.dispose()
				p.pullRequestTabs.remove(tab)
				return
			}
			if tab.detailGen != gen {
				// Reopened while cancellation was in flight: reconcile from GitHub.
				a.loadIssuePage(p, tab, 1)
				return
			}
			if err != nil {
				tab.detailErr = githubFailure(a.language(), err)
				return
			}
			tab.addIssueComments([]githubapi.Comment{comment})
			s.detail.CommentsCount++
			tab.conversationList.ScrollToEnd()
			if tab.replyField.Text() == body {
				tab.replyField.SetText("")
				tab.replyMarkdown.preview.close()
				tab.replyMarkdown = pullRequestMarkdownDraft{editing: true}
			}
		}
	})
}
