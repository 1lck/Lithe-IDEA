package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func issueFixtureResponse(req core.GitHubRequest) (json.RawMessage, error) {
	switch req.Operation {
	case "getIssue":
		return json.Marshal(githubIssue{Number: req.PullNumber, Title: "Editor loses focus", State: "open", Author: githubapi.User{Login: "alice"},
			Body: "## Steps\n\n1. Open **Settings**\n2. Press `Esc`", URL: "https://github.com/fixture/workspace/issues/7", CommentsCount: 2})
	case "listIssueComments":
		if req.Page == 1 {
			return json.RawMessage(`[{"id":1,"author":{"login":"bob"},"body":"Reproduced on **macOS**."}]`), nil
		}
		return json.RawMessage(`[{"id":2,"author":{"login":"alice"},"body":"Thanks!"}]`), nil
	case "createIssueComment":
		return json.Marshal(githubapi.Comment{ID: 3, Author: githubapi.User{Login: "me"}, Body: *req.Body})
	default:
		return pullRequestFixtureResponse(req)
	}
}

func fixtureIssueRow(repo core.GitHubRepo, number uint64) githubInboxRow {
	return githubInboxRow{repo: repo, InboxItem: githubapi.InboxItem{Kind: "issue", Number: number, UpdatedAt: "2026-01-01T00:00:00Z"}}
}

// showFixtureIssue installs a ready, offline editor without replacing the PR client.
func showFixtureIssue(h *harness, pr *pullRequestTab) *pullRequestTab {
	session, _ := h.app.issueAccount()
	req := core.GitHubRequest{Operation: "getIssue", PullNumber: 7}
	raw, err := issueFixtureResponse(req)
	s := &githubIssueTab{session: session, page: 1, more: true}
	if err != nil || json.Unmarshal(raw, &s.detail) != nil {
		h.t.Fatal("invalid issue fixture")
	}
	tab := &pullRequestTab{open: true, issue: s, root: pr.root, repo: pr.repo, selected: s.detail.Number, descriptionText: newPullRequestMarkdown(s.detail.Body)}
	tab.replyMarkdown.editing = true
	tab.addIssueComments([]githubapi.Comment{{ID: 1, Author: githubapi.User{Login: "bob"}, Body: "Reproduced on **macOS**."}})
	installFixturePullRequestTab(h, tab)
	return tab
}

func TestIssueCloseWhileSending(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a, p := h.app, h.app.project
	started := make(chan context.Context, 1)
	release := make(chan struct{})
	defer close(release)
	client.respond = func(ctx context.Context, req core.GitHubRequest) (json.RawMessage, error) {
		if req.Operation == "createIssueComment" {
			started <- ctx
			<-release
		}
		return issueFixtureResponse(req)
	}
	tab := showFixtureIssue(h, p.pullRequestTabs.list[0])
	tab.replyField.SetText("only once")
	a.postIssueComment(p, tab)
	select {
	case ctx := <-started:
		a.closePullRequestTab(p, tab)
		if ctx.Err() == nil || tab.open {
			t.Fatal("close did not cancel the pending reply")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("reply did not start")
	}
	a.openIssueTab(p, tab.root, fixtureIssueRow(*tab.repo, tab.selected))
	a.postIssueComment(p, tab)
	if !tab.open || !tab.replyPending || len(p.pullRequestTabs.list) != 2 || len(client.requests("createIssueComment")) != 1 {
		t.Fatal("reopening bypassed the submission guard")
	}
	a.closePullRequestTab(p, tab)
	release <- struct{}{}
	h.await("discard late reply", func() bool { return tab.issue == nil })
	if len(p.pullRequestTabs.list) != 1 || len(tab.comments) != 0 {
		t.Fatal("late reply restored closed issue state")
	}
}

func TestInboxIssueEditorAndReply(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a, p := h.app, h.app.project
	pr := &a.pullRequests
	var sends atomic.Int32
	client.respond = func(_ context.Context, req core.GitHubRequest) (json.RawMessage, error) {
		if req.Operation == "createIssueComment" && sends.Add(1) == 1 {
			return nil, errors.New("offline")
		}
		return issueFixtureResponse(req)
	}
	row := fixtureIssueRow(*pr.repo, 7)
	pr.inbox.apply([]githubInboxResult{{repo: row.repo, items: []githubapi.InboxItem{row.InboxItem}}})
	pr.inbox.open = true
	a.openGitHubInboxRow(p, row)
	a.openGitHubInboxRow(p, row)
	pr.inbox.close()
	if len(p.pullRequestTabs.list) != 2 || pr.inbox.unreadCount != 0 {
		t.Fatal("issue did not reuse a distinct, read editor member alongside PR #7")
	}
	tab := p.pullRequestTabs.list[1]
	h.await("issue", func() bool { return tab.issue != nil && tab.issue.page == 1 })
	if tab.detail != nil || tab.issue.detail.Author.Login != "alice" || tab.descriptionText.source != tab.issue.detail.Body || len(tab.commentTexts) != 1 || !tab.issue.more {
		t.Fatal("incorrect issue detail or conversation")
	}
	for _, key := range []string{"desktop.github.approve", "desktop.github.requestChanges", "desktop.github.reviewCheckout"} {
		if h.showsControl(i18n.Shared(a.language(), key)) {
			t.Fatalf("issue exposed %s", key)
		}
	}
	tab.replyField.SetText("  ")
	a.postIssueComment(p, tab)
	const draft = "**Ready**\n\n    code"
	tab.replyField.SetText(draft)
	a.loadPullRequestDetail(p, tab)
	h.await("refresh", func() bool { return tab.detailCancel == nil })
	if tab.replyField.Text() != draft || len(client.requests("createIssueComment")) != 0 || len(client.requests("getIssue")) != 2 {
		t.Fatal("refresh or blank submission changed the draft or sent a comment")
	}
	a.postIssueComment(p, tab)
	a.postIssueComment(p, tab)
	a.loadPullRequestDetail(p, tab)
	h.await("failed reply", func() bool { return !tab.replyPending })
	if tab.detailErr == "" || tab.replyField.Text() != draft || sends.Load() != 1 {
		t.Fatal("failed reply did not retain draft or was sent twice")
	}
	a.postIssueComment(p, tab)
	h.await("posted reply", func() bool { return !tab.replyPending })
	if tab.replyField.Text() != "" || len(tab.comments) != 2 || tab.commentTexts[1].source != draft || tab.detailErr != "" {
		t.Fatal("created reply not immediately visible")
	}
	a.loadIssuePage(p, tab, 2)
	a.loadIssuePage(p, tab, 2)
	h.await("second page", func() bool { return tab.issue.page == 2 })
	pages := client.requests("listIssueComments")
	if len(pages) != 3 || pages[2].Page != 2 || pages[2].PerPage != issuePageSize || tab.issue.more || len(tab.comments) != 3 || tab.comments[2].ID != 3 {
		t.Fatalf("invalid pagination: %+v", pages)
	}
	writes := client.requests("createIssueComment")
	if len(writes) != 2 || *writes[1].Repository != row.repo || writes[1].PullNumber != 7 || *writes[1].Body != draft || len(client.requests("createPullRequestComment")) != 0 {
		t.Fatalf("unexpected writes: %+v", writes)
	}
}

func TestIssueReadCancellationAndIsolation(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a, p := h.app, h.app.project
	started := make(chan context.Context, 1)
	var reads atomic.Int32
	client.respond = func(ctx context.Context, req core.GitHubRequest) (json.RawMessage, error) {
		if req.Operation == "getIssue" && reads.Add(1) == 1 {
			started <- ctx
			<-ctx.Done()
			return json.RawMessage(`{"number":7,"title":"stale"}`), nil
		}
		return issueFixtureResponse(req)
	}
	repo := *a.pullRequests.repo
	a.openIssueTab(p, p.root, fixtureIssueRow(repo, 7))
	tab := p.pullRequestTabs.list[1]
	select {
	case ctx := <-started:
		a.loadPullRequestDetail(p, tab)
		if ctx.Err() == nil {
			t.Fatal("refresh did not cancel stale request")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("issue read did not start")
	}
	h.await("new detail", func() bool { return tab.issue.page == 1 })
	tab.replyField.SetText("private")
	a.openIssueTab(p, p.root, fixtureIssueRow(repo, 8))
	a.openIssueTab(p, p.root, fixtureIssueRow(core.GitHubRepo{Owner: repo.Owner, Name: "other"}, 7))
	if len(p.pullRequestTabs.list) != 4 || tab.issue.detail.Title == "stale" || a.pullRequests.selected != 7 {
		t.Fatal("repository/number collision or stale response")
	}
	for _, other := range p.pullRequestTabs.list[2:] {
		if other.replyField.Text() != "" {
			t.Fatal("draft crossed issue boundary")
		}
	}
	a.closePullRequestTab(p, p.pullRequestTabs.list[3])
	a.finishGitHubSignIn(a.github.gen, "second-fixture-token", "second", nil)(a)
	if tab.open || tab.issue != nil || tab.replyField.Text() != "" || len(p.pullRequestTabs.list) != 1 {
		t.Fatal("account change retained private issue state or closed a PR")
	}
	a.openIssueTab(p, p.root, fixtureIssueRow(repo, 7))
	fresh := p.pullRequestTabs.list[1]
	h.await("second account", func() bool { return fresh.issue.page == 1 })
	if fresh == tab || fresh.replyField.Text() != "" {
		t.Fatal("old account draft restored")
	}
}

func TestIssueDetailShowsInboxLabels(t *testing.T) {
	h, client := newPullRequestHarness(t)
	client.respond = func(_ context.Context, req core.GitHubRequest) (json.RawMessage, error) {
		return issueFixtureResponse(req)
	}
	a, p := h.app, h.app.project
	row := fixtureIssueRow(*a.pullRequests.repo, 7)
	row.Labels = []string{"needs-triage", "help wanted"}
	a.openIssueTab(p, p.root, row)
	tab := p.pullRequestTabs.list[1]
	h.await("issue detail with labels", func() bool { return tab.issue != nil && tab.issue.page == 1 })
	if !slices.Equal(tab.issue.detail.Labels, row.Labels) || !h.shows("needs-triage") || !h.shows("help wanted") {
		t.Fatalf("issue detail must keep the row labels: %v", tab.issue.detail.Labels)
	}
}
