package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func openDefaultGitHubRepository(t *testing.T, h *harness) *pullRequestClientStub {
	t.Helper()
	a := h.app
	client := &pullRequestClientStub{respond: func(_ context.Context, req core.GitHubRequest) (json.RawMessage, error) {
		return issueFixtureResponse(req)
	}}
	a.github.mu.Lock()
	a.github.client, a.github.token = client, "fixture-token"
	a.github.mu.Unlock()
	h.clickNamed(a.text.Tools.GitHub)
	h.await("default GitHub repository", func() bool { return a.pullRequests.loaded })
	h.settleChain()
	return client
}

func checkDefaultGitHubRepository(t *testing.T, h *harness, client *pullRequestClientStub) {
	t.Helper()
	a := h.app
	if a.pullRequests.inbox.open || !h.showsControl(i18n.Shared(a.language(), "desktop.github.inbox.search")) ||
		!h.showsControl(i18n.Shared(a.language(), "desktop.github.inbox.filters")) ||
		!h.shows("Editor loses focus") || !h.shows("Restore editor tabs") {
		t.Fatalf("default sidebar must show search, funnel, issue and PR without the bell; repository reads=%d, PR reads=%d", len(client.requests("listRepositoryInbox")), len(client.requests("listPullRequests")))
	}
}

func TestGitHubDefaultRepositoryFilters(t *testing.T) {
	h := newHarness(t, &pullRequestRepositoryKernel{testKernel: &testKernel{Client: core.NewClient()}})
	h.open(t.TempDir())
	client := openDefaultGitHubRepository(t, h)
	checkDefaultGitHubRepository(t, h, client)
	a := h.app
	label := func(key string) string { return i18n.Shared(a.language(), "desktop.github.inbox."+key) }
	h.pageHit(i18n.Shared(a.language(), "desktop.github.repository.add"))
	h.pageHit(i18n.Shared(a.language(), "desktop.github.filter.label"))
	h.clickNamed("Issues 1")
	if !h.shows("Editor loses focus") || h.shows("Restore editor tabs") {
		t.Fatal("Issues tab did not filter the default list")
	}
	h.clickNamed("PR 2")
	h.clickNamed("@maya")
	if h.shows("Preview markdown") || len(a.project.pullRequestTabs.list) != 0 {
		t.Fatal("quick filter opened a detail or left another author visible")
	}
	h.clickNamed(label("clear"))
	h.clickNamed(label("search"))
	h.typeText("is:pr author:maya review-requested:@me")
	h.settleChain()
	if !h.shows("Restore editor tabs") || h.shows("Editor loses focus") || h.shows("Preview markdown") {
		t.Fatal("structured search did not isolate the requested PR")
	}
	h.clickNamed("fixture/workspace Restore editor tabs")
	h.await("repository PR detail", func() bool { return h.shows("Fixture change") })
	h.clickNamed(label("closeSearch"))
	h.clickNamed(label("filters"))
	h.clickNamed(label("reset"))
	h.clickNamed(label("author"))
	h.clickNamed("@alice")
	h.clickNamed(i18n.SharedFormat(a.language(), "desktop.github.inbox.show", map[string]string{"count": "1"}))
	if h.shows("Restore editor tabs") || h.shows("Preview markdown") {
		t.Fatal("advanced author filter did not isolate the issue")
	}
	h.clickNamed("fixture/workspace Editor loses focus")
	h.await("repository issue detail", func() bool { return h.showsControl(i18n.Shared(a.language(), "desktop.github.issue.send")) })
	reads := client.requests("listRepositoryInbox")
	if len(reads) != 1 || reads[0].State != "open" || reads[0].Repository == nil || githubRepositoryName(*reads[0].Repository) != "fixture/workspace" ||
		len(client.requests("listPullRequests")) != 0 || a.pullRequests.inbox.open || a.pullRequests.inbox.timer != nil {
		t.Fatalf("unexpected repository reads or polling: %+v", reads)
	}
}

func TestGitHubDefaultRepositoryAndBellAreIndependent(t *testing.T) {
	h := newHarness(t, &pullRequestRepositoryKernel{testKernel: &testKernel{Client: core.NewClient()}})
	h.open(t.TempDir())
	client := openDefaultGitHubRepository(t, h)
	a := h.app
	pr := &a.pullRequests
	defer pr.inbox.stop()
	lang := a.language()
	refresh := center(h.pageHit(i18n.Shared(lang, "desktop.github.refresh")).Bounds)
	h.clickNamed("fixture/workspace Editor loses focus")
	h.await("origin issue detail", func() bool { return len(client.requests("getIssue")) == 1 })
	h.clickNamed("@maya")
	h.clickNamed(i18n.Shared(lang, "desktop.github.repository.add"))
	h.typeText("other/tools, team/library")
	h.clickNamed(i18n.Shared(lang, "desktop.github.repository.confirm"))
	h.await("newly registered repository", func() bool { return pr.repositoryForm == nil && pr.loaded })
	h.settleChain()
	reads := client.requests("listRepositoryInbox")
	if len(reads) != 2 || githubRepositoryName(*reads[1].Repository) != "other/tools" || !h.showsControl("other/tools Editor loses focus") ||
		!h.pageHit(i18n.Shared(lang, "desktop.github.newPullRequest")).Disabled {
		t.Fatalf("registration must reset filters and read only the selected remote: %+v", reads)
	}
	h.clickNamed("Issues 1")
	h.clickNamed("other/tools Editor loses focus")
	h.await("remote issue detail", func() bool { return len(client.requests("getIssue")) == 2 })
	h.click(refresh)
	h.await("refresh selected repository", func() bool { return pr.loaded && len(client.requests("listRepositoryInbox")) == 3 })
	if details := client.requests("getIssue"); len(details) != 3 || githubRepositoryName(*details[2].Repository) != "other/tools" {
		t.Fatal("repository refresh should only reload the selected repository's issue")
	}
	h.clickNamed(i18n.Shared(lang, "desktop.github.inbox.title"))
	h.await("cross-repository snapshot", func() bool { return pr.inbox.timer != nil })
	h.settleChain()
	h.pageHit("PR 4")
	h.pageHit("team/library Restore editor tabs")
	h.clickNamed("PR 4")
	h.clickNamed(i18n.Shared(lang, "desktop.github.inbox.back"))
	h.settleChain()
	if pr.inbox.timer != nil || pr.inbox.open || !h.showsControl("other/tools Editor loses focus") || h.shows("Restore editor tabs") ||
		h.showsControl("team/library Editor loses focus") || len(client.requests("listRepositoryInbox")) != 5 || len(client.requests("listPullRequests")) != 0 {
		t.Fatal("returning from the bell changed the repository filter, leaked rows or triggered an extra read")
	}
}

func TestGitHubRepositoryRefreshFailureAndLateResponse(t *testing.T) {
	h := newHarness(t, &pullRequestRepositoryKernel{testKernel: &testKernel{Client: core.NewClient()}})
	h.open(t.TempDir())
	client := openDefaultGitHubRepository(t, h)
	a, pr := h.app, &h.app.pullRequests
	client.respond = func(context.Context, core.GitHubRequest) (json.RawMessage, error) {
		return nil, errors.New("offline")
	}
	refresh := i18n.Shared(a.language(), "desktop.github.refresh")
	h.clickNamed(refresh)
	h.await("failed refresh", func() bool { return pr.loaded && len(pr.repositoryList.failed) == 1 })
	h.settleChain()
	if !h.shows("Editor loses focus") || !h.showsWrapped(i18n.SharedFormat(a.language(), "desktop.github.inbox.failed", map[string]string{"repositories": "fixture/workspace"})) {
		t.Fatal("refresh failure must show the warning and retain the last good snapshot")
	}
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	client.respond = func(ctx context.Context, req core.GitHubRequest) (json.RawMessage, error) {
		if req.Repository.Owner == "fixture" {
			close(started)
			select {
			case <-ctx.Done():
			case <-release:
			}
			return json.RawMessage(`[{"kind":"issue","number":99,"title":"Late response"}]`), nil
		}
		return json.RawMessage(`[]`), nil
	}
	h.sendNamed(refresh)
	waitPullRequestSignal(t, started, "pending refresh")
	a.changeGitHubRepository(a.project, core.GitHubRepo{Owner: "other", Name: "empty"}, false)
	h.await("empty repository snapshot", func() bool { return pr.loaded })
	h.settleChain()
	if h.shows("Late response") || h.shows("Editor loses focus") || len(pr.repositoryList.failed) != 0 || !h.showsWrapped(i18n.Shared(a.language(), "desktop.github.inbox.empty")) {
		t.Fatal("old refresh or stale failure replaced the selected repository")
	}
}

func TestGitHubInboxFilterClicks(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a := h.app
	s := &a.pullRequests.inbox
	s.open = true
	s.apply([]githubInboxResult{{repo: *a.pullRequests.repo, items: []githubapi.InboxItem{
		{Kind: "issue", Number: 12, Title: "First ticket", Author: githubapi.User{Login: "Alex"}},
		{Kind: "issue", Number: 13, Title: "Second ticket", Author: githubapi.User{Login: "alexander"}},
		{Kind: "pullRequest", Number: 14, Title: "Editor change", Author: githubapi.User{Login: "ALEX"}, ReviewStatus: "reviewRequested"},
		{Kind: "pullRequest", Number: 15, Title: "Other change", Author: githubapi.User{Login: "bob"}},
	}}})
	a.invalidator.Invalidate()
	h.settleChain()
	h.clickNamed("Issues 2")
	if !h.shows("First ticket") || h.shows("Editor change") {
		t.Fatal("issue filter did not change the rendered rows")
	}
	h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.filters"))
	h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.author"))
	h.typeText("@aLe")
	h.settleChain()
	if !slices.Equal(s.authors, []string{"Alex", "alexander", "bob"}) || !h.shows("@Alex") || !h.shows("@alexander") || h.shows("@bob") {
		t.Fatalf("author suggestions: %v", s.authors)
	}
	h.clickNamed("@Alex")
	h.clickNamed(i18n.SharedFormat(a.language(), "desktop.github.inbox.show", map[string]string{"count": "1"}))
	if !h.shows("First ticket") || h.shows("Second ticket") {
		t.Fatal("selected author must match exactly")
	}
	h.clickNamed("PR 1")
	h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.search"))
	h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.keyword"))
	h.typeText("#14")
	h.settleChain()
	if !h.shows("Editor change") || h.shows("Other change") {
		t.Fatalf("combined filters: %+v", s.filter)
	}
	h.key(gfx.KeyEscape)
	h.clickNamed("Issues 0")
	if !h.shows(i18n.Shared(a.language(), "desktop.github.inbox.empty")) {
		t.Fatal("missing empty result hint")
	}
	h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.clear"))
	h.settleChain()
	if len(s.visible) != 4 || !h.shows("Second ticket") || s.filter != (githubInboxFilter{}) {
		t.Fatal("clear did not restore the full snapshot")
	}
	for _, keyword := range []string{"EDITOR", "Fixture/Work", "14", "#14"} {
		s.setFilter(githubInboxFilter{kind: "pullRequest", review: "reviewRequested", author: "alex", keyword: keyword})
		if !slices.Equal(s.visible, []int{2}) {
			t.Fatalf("combined search %q: %v", keyword, s.visible)
		}
	}
	a.invalidator.Invalidate()
	h.settleChain()
	h.clickNamed("Issues 0")
	if s.filter.review != "" || s.filter.kind != "issue" {
		t.Fatalf("issue selection retained a PR review filter: %+v", s.filter)
	}
	a.resetGitHubInbox()
	if s.filter != (githubInboxFilter{}) || len(s.authors)+len(s.repositories)+len(s.visible) != 0 || s.keywordField.Text() != "" {
		t.Fatal("account reset retained private filters or options")
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.calls) != 0 {
		t.Fatalf("unexpected requests: %v", client.calls)
	}
}

func TestGitHubInboxSearchTerms(t *testing.T) {
	var s githubInboxState
	s.apply([]githubInboxResult{
		{repo: core.GitHubRepo{Owner: "Team", Name: "Core"}, items: []githubapi.InboxItem{
			{Kind: "pullRequest", Number: 14, Title: "Restore editor focus", Author: githubapi.User{Login: "Alex"}, Viewer: "Pat", RequestedReviewers: []string{"pat", "sam"}, Assignees: []string{"Sue"}, Labels: []string{"bug", "good first issue"}},
			{Kind: "issue", Number: 140, Title: "Restore tabs", Author: githubapi.User{Login: "alexander"}, Viewer: "Pat", Assignees: []string{"PAT"}, Labels: []string{"Bug"}},
		}},
		{repo: core.GitHubRepo{Owner: "Org", Name: "UI"}, items: []githubapi.InboxItem{
			{Kind: "issue", Number: 14, Title: "Panel", Author: githubapi.User{Login: "PAT"}, Viewer: "Pat"},
			{Kind: "issue", Number: 15, Title: "Unknown viewer"},
		}},
	})
	for query, want := range map[string][]int{
		`is:pr author:alex review-requested:@me repo:TEAM/core label:"good first issue"`: {0},
		`is:issue assignee:@me label:bug`:                                                {1},
		`author:@me`:                                                                     {2}, `@me`: {0, 1, 2}, `author:@alex`: {0}, `assignee:@sue review-requested:sam`: {0},
		`repo:core Restore`: {0, 1}, `#14`: {0, 2}, `"EDITOR focus"`: {0}, `repo:org/ui #14`: {2},
		`is:issue author:alex`: {}, `label:bu`: {}, `review-requested:pa`: {}, `is:pr assignee:@me`: {},
	} {
		s.setFilter(githubInboxFilter{keyword: query})
		if !slices.Equal(s.visible, want) {
			t.Errorf("%q: got %v, want %v", query, s.visible, want)
		}
	}
}

func TestGitHubInboxQuickFiltersAndDismissal(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a := h.app
	s := &a.pullRequests.inbox
	s.open = true
	s.apply([]githubInboxResult{
		{repo: *a.pullRequests.repo, items: []githubapi.InboxItem{
			{Kind: "pullRequest", Number: 18, Title: "Fix editor", Author: githubapi.User{Login: "maya"}, Labels: []string{"bug"}, ReviewStatus: "reviewRequested", Viewer: "dev", Assignees: []string{"bob"}, RequestedReviewers: []string{"dev"}},
		}},
		{repo: core.GitHubRepo{Owner: "other", Name: "tools"}, items: []githubapi.InboxItem{
			{Kind: "issue", Number: 22, Title: "Another ticket", Author: githubapi.User{Login: "mayank"}, Viewer: "dev"},
		}},
	})
	a.invalidator.Invalidate()
	h.settleChain()
	filters := i18n.Shared(a.language(), "desktop.github.inbox.filters")
	keyword := i18n.Shared(a.language(), "desktop.github.inbox.keyword")
	if h.showsControl(keyword) {
		t.Fatal("form visible before opening popover")
	}
	row := h.pageHit("fixture/workspace Fix editor").Bounds
	h.clickNamed(filters)
	if !s.filterOpen || !h.showsControl(keyword) || row != h.pageHit("fixture/workspace Fix editor").Bounds {
		t.Fatal("popover changed list bounds")
	}
	h.key(gfx.KeyEscape)
	h.settleChain()
	if s.filterOpen || h.showsControl(keyword) {
		t.Fatal("Escape did not dismiss filters")
	}
	h.clickNamed(filters)
	h.click(gfx.Point{X: row.X + 20, Y: row.Y + 10})
	if s.filterOpen || h.showsControl(keyword) {
		t.Fatal("outside press did not dismiss filters")
	}
	// The row keeps three capsules: #number, @author and status. Repository names
	// and GitHub labels no longer appear in the row.
	if !rowShows(h, row, "#18") || !rowShows(h, row, "@maya") || !rowShows(h, row, i18n.Shared(a.language(), "desktop.github.inbox.shortReview")) {
		t.Fatal("row must show the number, author and status chips")
	}
	for _, hidden := range []string{"workspace", "bug", "·"} {
		if rowShows(h, row, hidden) {
			t.Fatalf("row must not show %q", hidden)
		}
	}
	for _, label := range []string{"@maya", githubInboxLabel(a.language(), "reviewRequested")} {
		for _, want := range []int{1, 2} {
			b := h.pageHit(label).Bounds
			h.click(center(b))
			if len(s.visible) != want || h.shows("Another ticket") != (want == 2) {
				t.Fatalf("click %s: %+v, visible %v", label, s.filter, s.visible)
			}
			if len(a.project.pullRequestTabs.list) != 1 || s.unreadCount != 2 {
				t.Fatalf("click %s also opened detail", label)
			}
		}
	}
	h.clickNamed(filters)
	for _, choice := range []struct{ key, value string }{
		{"desktop.github.inbox.repositories", "fixture/workspace"},
		{"desktop.github.inbox.labels", "bug"},
		{"desktop.github.inbox.assignees", "bob"},
		{"desktop.github.inbox.reviewers", "dev"},
		{"desktop.github.inbox.reviews", githubInboxLabel(a.language(), "reviewRequested")},
	} {
		h.clickNamed(i18n.Shared(a.language(), choice.key))
		h.clickNamed(choice.value)
	}
	h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.mine"))
	h.clickNamed(keyword)
	h.typeText("#18")
	h.settleChain()
	if !s.filterOpen || len(s.filter.summary(a.language())) != 7 || len(s.visible) != 1 || !h.showsControl(i18n.SharedFormat(a.language(), "desktop.github.inbox.show", map[string]string{"count": "1"})) {
		t.Fatalf("combined popover: %+v", s.filter)
	}
	h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.reset"))
	if s.filter != (githubInboxFilter{}) || len(s.visible) != 2 || s.keywordField.Text() != "" {
		t.Fatal("reset did not clear controls and rows")
	}
	h.key(gfx.KeyEscape)
	h.settleChain()
	h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.search"))
	h.typeText("is:pr author:maya review-requested:@me")
	h.settleChain()
	if len(s.visible) != 1 || row != h.pageHit("fixture/workspace Fix editor").Bounds {
		t.Fatalf("inline search: %+v", s.filter)
	}
	h.key(gfx.KeyEnter)
	h.settleChain()
	if s.searching || !h.showsControl("PR 1") || h.showsControl(keyword) {
		t.Fatal("Enter did not return to tabs")
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.calls) != 0 {
		t.Fatalf("filtering triggered network: %v", client.calls)
	}
}

func TestGitHubInboxAcrossRepositories(t *testing.T) {
	origin := core.GitHubRepo{Owner: "Team", Name: "one"}
	other := core.GitHubRepo{Owner: "team", Name: "two"}
	repos := githubInboxRepositories([]core.GitHubRepo{other, {Owner: "team", Name: "one"}}, &origin)
	if len(repos) != 2 || repos[0] != other || !sameGitHubRepository(repos[1], origin) {
		t.Fatalf("repositories = %+v", repos)
	}
	client := &pullRequestClientStub{respond: func(_ context.Context, req core.GitHubRequest) (json.RawMessage, error) {
		if req.Operation != "listRepositoryInbox" || req.Repository == nil || req.State != "open" {
			return nil, errors.New("unexpected inbox request")
		}
		if *req.Repository == other {
			return json.RawMessage(`[{"kind":"issue","number":1,"title":"bug","updatedAt":"2026-01-01T00:00:00Z"}]`), nil
		}
		return json.RawMessage(`[{"kind":"pullRequest","number":1,"title":"fix","updatedAt":"2026-01-02T00:00:00Z"}]`), nil
	}}
	results := readGitHubInbox(t.Context(), client, "fixture-token", repos)
	var s githubInboxState
	s.apply(results)
	if len(s.rows) != 2 || s.rows[0].Title != "fix" || s.rows[0].id == s.rows[1].id || len(client.requests("listRepositoryInbox")) != 2 {
		t.Fatalf("inbox = %+v", s)
	}
	if s.unreadCount != 2 {
		t.Fatal("expected two unread rows")
	}
	id := s.rows[1].id
	s.markAllRead()
	s.apply(results)
	if s.unreadCount != 0 {
		t.Fatal("unchanged refresh resurrected read items")
	}
	results[0].items[0].UpdatedAt = "2026-01-03T00:00:00Z"
	results[1].err = errors.New("unavailable")
	s.apply(results)
	if s.unreadCount != 1 || !s.unread(s.rows[0]) || len(s.rows) != 2 || s.rows[0].id != id || !slices.Equal(s.failed, []string{"team/one"}) {
		t.Fatalf("partial refresh = %+v", s)
	}
	s.apply([]githubInboxResult{{repo: other}})
	if len(s.rows)+len(s.seen)+len(s.failed) != 0 {
		t.Fatalf("removed or empty repository left stale rows: %+v", s)
	}
}

func TestGitHubInboxStopAndReset(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a := &App{}
	s := &a.pullRequests.inbox
	s.loading, s.cancel = true, cancel
	timer := time.AfterFunc(time.Hour, func() {})
	defer timer.Stop()
	s.timer = timer
	s.apply([]githubInboxResult{{repo: core.GitHubRepo{Owner: "o", Name: "r"}, items: []githubapi.InboxItem{{Kind: "issue", Number: 5}}}})
	s.open = true
	s.close()
	if s.open || ctx.Err() == nil || timer.Stop() || s.loading || s.timer != nil || s.cancel != nil || len(s.rows) != 1 {
		t.Fatal("closing should stop polling but retain the snapshot")
	}
	gen := s.generation
	a.resetGitHubInbox()
	if s.generation == gen || len(s.rows) != 0 {
		t.Fatal("account reset must invalidate pending callbacks and clear private rows")
	}
}

func TestGitHubInboxRefreshLifecycle(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a, p := h.app, h.app.project
	pr := &a.pullRequests
	s := &pr.inbox
	defer s.stop()
	client.respond = func(_ context.Context, req core.GitHubRequest) (json.RawMessage, error) {
		if req.Operation == "listRepositoryInbox" {
			return json.RawMessage(`[{"kind":"issue","number":2,"title":"Inbox fixture"}]`), nil
		}
		return pullRequestFixtureResponse(req)
	}
	a.refreshGitHubInbox(p)
	if s.loading || s.timer != nil || s.cancel != nil {
		t.Fatal("hidden inbox started polling")
	}
	repo := *pr.repo
	pr.repositories.Registered = []core.GitHubRepo{repo}
	pr.repo = nil
	s.open = true
	a.refreshGitHubInbox(p)
	h.await("inbox snapshot and next refresh", func() bool { return len(s.rows) == 1 && s.timer != nil })
	if s.loading || s.rows[0].Title != "Inbox fixture" || !sameGitHubRepository(s.rows[0].repo, repo) {
		t.Fatalf("unexpected inbox snapshot: %+v", s)
	}
	timer := s.timer
	a.closePullRequests()
	if timer.Stop() || s.timer != nil || s.cancel != nil {
		t.Fatal("hiding the GitHub panel left polling active")
	}
}

func TestGitHubInboxIssueURL(t *testing.T) {
	if !githubInboxIssueURL("https://github.com/o/r/issues/5") {
		t.Fatal("valid issue link rejected")
	}
	for _, raw := range []string{"", "file:///tmp/issue", "https://github.com.example.org/", "https://user@github.com/", "http://github.com/"} {
		if githubInboxIssueURL(raw) {
			t.Fatalf("unexpected issue URL accepted: %s", raw)
		}
	}
}

// rowShows reports whether a painted text inside row contains value.
func rowShows(h *harness, row gfx.Rect, value string) bool {
	for _, label := range h.driver.Snapshot().Labels {
		if strings.Contains(label.Value, value) && label.Bounds.X >= row.X && label.Bounds.X < row.X+row.Width &&
			label.Bounds.Y >= row.Y && label.Bounds.Y < row.Y+row.Height {
			return true
		}
	}
	return false
}

func TestGitHubInboxRowChips(t *testing.T) {
	h, _ := newPullRequestHarness(t)
	a := h.app
	s := &a.pullRequests.inbox
	s.open = true
	longAuthor := "reviewer-with-long-handle"
	s.apply([]githubInboxResult{{repo: *a.pullRequests.repo, items: []githubapi.InboxItem{
		{Kind: "pullRequest", Number: 1, Title: "Draft change", Author: githubapi.User{Login: longAuthor}, ReviewStatus: "draft", Labels: []string{"review: high"}},
		{Kind: "pullRequest", Number: 2, Title: "Reviewed change", Author: githubapi.User{Login: "maya"}, ReviewStatus: "reviewed"},
		{Kind: "pullRequest", Number: 3, Title: "Ready change", Author: githubapi.User{Login: "sam"}},
		{Kind: "issue", Number: 4, Title: "Open issue", Author: githubapi.User{Login: "alice"}, Labels: []string{"bug"}},
	}}})
	a.invalidator.Invalidate()
	h.settleChain()
	lang := a.language()
	rows := []struct {
		title, number, author, status string
		hidden                        []string
	}{
		{"fixture/workspace Draft change", "#1", "@" + longAuthor, i18n.Shared(lang, "desktop.github.inbox.draft"), []string{"review: high", "workspace"}},
		{"fixture/workspace Reviewed change", "#2", "@maya", i18n.Shared(lang, "desktop.github.inbox.reviewed"), []string{"workspace"}},
		{"fixture/workspace Ready change", "#3", "@sam", i18n.Shared(lang, "desktop.languageStatus.ready"), []string{"workspace"}},
		{"fixture/workspace Open issue", "#4", "@alice", i18n.Shared(lang, "desktop.github.filter.open"), []string{"bug", "workspace"}},
	}
	for _, want := range rows {
		row := h.pageHit(want.title).Bounds
		for _, text := range []string{want.number, want.author, want.status} {
			if !rowShows(h, row, text) {
				t.Fatalf("%s: missing chip %q", want.title, text)
			}
		}
		for _, hidden := range want.hidden {
			if rowShows(h, row, hidden) {
				t.Fatalf("%s: row must not show %q", want.title, hidden)
			}
		}
	}
	// The author chip shows the complete login, never an ellipsized prefix.
	row := h.pageHit("fixture/workspace Draft change").Bounds
	found := false
	for _, label := range h.driver.Snapshot().Labels {
		if label.Value == "@"+longAuthor && label.Bounds.X >= row.X && label.Bounds.X < row.X+row.Width && label.Bounds.Y >= row.Y && label.Bounds.Y < row.Y+row.Height {
			found = true
		}
	}
	if !found {
		t.Fatal("author chip must show the complete login")
	}
}

// A long author login stays complete in a narrow inbox row: the row clips its
// trailing status chip instead of ellipsizing the author.
func TestGitHubInboxNarrowRowKeepsAuthorComplete(t *testing.T) {
	h, _ := newPullRequestHarness(t)
	a := h.app
	s := &a.pullRequests.inbox
	s.open = true
	longAuthor := "reviewer-with-very-long-handle"
	title := "Reviewed change"
	s.apply([]githubInboxResult{{repo: *a.pullRequests.repo, items: []githubapi.InboxItem{
		{Kind: "pullRequest", Number: 2, Title: title, Author: githubapi.User{Login: longAuthor}, ReviewStatus: "reviewed"},
	}}})
	h.app.post(func(a *App) { a.layout.left = 190 })
	a.invalidator.Invalidate()
	h.settleChain()

	row := h.pageHit("fixture/workspace " + title).Bounds
	if row.Width > 220 {
		t.Fatalf("row width = %.1f, want a narrow row", row.Width)
	}
	for _, label := range h.driver.Snapshot().Labels {
		if label.Value == "@"+longAuthor && label.Bounds.X >= row.X && label.Bounds.X < row.X+row.Width &&
			label.Bounds.Y >= row.Y && label.Bounds.Y < row.Y+row.Height {
			return
		}
	}
	t.Fatalf("narrow inbox row (width %.1f) must show the complete author login @%s", row.Width, longAuthor)
}

// A shortened inbox row title does not open Viva's automatic full-text tooltip on hover.
func TestGitHubInboxRowSuppressesEllipsisTooltip(t *testing.T) {
	h, _ := newPullRequestHarness(t)
	a := h.app
	s := &a.pullRequests.inbox
	s.open = true
	longTitle := "Investigate why repeated checkout requests under concurrency return HTTP 500 instead of reusing the idempotent order result"
	s.apply([]githubInboxResult{{repo: *a.pullRequests.repo, items: []githubapi.InboxItem{
		{Kind: "pullRequest", Number: 12, Title: longTitle, Author: githubapi.User{Login: "maya"}, ReviewStatus: "reviewed"},
	}}})
	a.invalidator.Invalidate()
	h.settleChain()

	row := h.pageHit("fixture/workspace " + longTitle).Bounds
	titleRect := h.cutLabel(longTitle, func(r gfx.Rect) bool {
		return r.X >= row.X && r.X < row.X+row.Width && r.Y >= row.Y && r.Y < row.Y+row.Height
	})
	if tip, _ := h.restForTip(titleRect); tip != "" {
		t.Fatalf("truncated inbox row title showed tooltip %q, want none", tip)
	}
}

func TestGitHubInboxStatusColor(t *testing.T) {
	h, _ := newPullRequestHarness(t)
	a := h.app
	red, orange, yellow, blue := gfx.RGB24(0xE5484D), gfx.RGB24(0xE8710A), gfx.RGB24(0xC99A00), gfx.RGB24(0x3574F0)
	green, gray, purple := gfx.RGB24(0x2E9E4F), gfx.RGB24(0x7A7F8A), gfx.RGB24(0x8B5CF6)
	for status, want := range map[string]gfx.Color{
		"draft":              gray,
		"reviewed":           blue,
		"":                   green,
		"reviewRequested":    red,
		"reReviewRequested":  orange,
		"waitingForAuthor":   yellow,
		"updatedSinceReview": purple,
		"unknown":            a.colors.Subtle,
	} {
		if got := a.inboxStatusColor(status); got != want {
			t.Fatalf("status %q: got %v, want %v", status, got, want)
		}
	}
	// A color chosen in Settings replaces the default and resetting brings it back.
	a.setGitHubInboxColor("waitingForAuthor", "#8b5cf6")
	if got := a.inboxStatusColor("waitingForAuthor"); got != gfx.RGB24(0x8B5CF6) {
		t.Fatalf("chosen color = %v", got)
	}
	if a.settings.GitHubInboxColors["waitingForAuthor"] != "#8b5cf6" {
		t.Fatalf("stored colors = %v", a.settings.GitHubInboxColors)
	}
	a.setGitHubInboxColor("", "")
	if got := a.inboxStatusColor("waitingForAuthor"); got != yellow {
		t.Fatalf("reset color = %v", got)
	}
	lang := a.language()
	if got := githubInboxStatusText(lang, "issue", ""); got != i18n.Shared(lang, "desktop.github.filter.open") {
		t.Fatalf("issue status text = %q", got)
	}
	if got := githubInboxStatusText(lang, "pullRequest", ""); got != i18n.Shared(lang, "desktop.languageStatus.ready") {
		t.Fatalf("ready status text = %q", got)
	}
	if got := githubInboxStatusText(lang, "pullRequest", "reviewRequested"); got != i18n.Shared(lang, "desktop.github.inbox.shortReview") {
		t.Fatalf("review status text = %q", got)
	}
}

func TestGitHubInboxReviewColorsIndependentOfReadState(t *testing.T) {
	items, err := githubapi.DecodeRepositoryInbox(json.RawMessage(`[
 {"kind":"pullRequest","number":1,"reviewStatus":"reviewRequested","partial":true},
 {"kind":"pullRequest","number":2,"reviewStatus":"reReviewRequested","partial":true},
 {"kind":"pullRequest","number":3,"reviewStatus":"waitingForAuthor"},
 {"kind":"pullRequest","number":4,"reviewStatus":"updatedSinceReview"},
 {"kind":"issue","number":5,"reviewStatus":"reviewRequested"},
 {"kind":"pullRequest","number":6,"reviewStatus":"none"},
 {"kind":"pullRequest","number":7,"reviewStatus":"draft"},
 {"kind":"pullRequest","number":8,"reviewStatus":"reviewed"},
 {"kind":"pullRequest","number":9,"reviewStatus":"unknown"}
 ]`))
	if err != nil {
		t.Fatal(err)
	}
	var s githubInboxState
	results := []githubInboxResult{{repo: core.GitHubRepo{Owner: "o", Name: "r"}, items: items}}
	s.apply(results)
	if !slices.Equal(s.partial, []string{"o/r"}) {
		t.Fatalf("partial = %v", s.partial)
	}
	check := func() {
		t.Helper()
		for filter, count := range map[string]int{"reviewRequested": 1, "reReviewRequested": 1, "waitingForAuthor": 1, "pullRequest": 8, "issue": 1, "all": 9} {
			if len(s.indices[filter]) != count {
				t.Fatalf("%s: %v", filter, s.indices[filter])
			}
		}
		a := &App{github: &githubAccount{}}
		red, orange, yellow, blue := gfx.RGB24(0xE5484D), gfx.RGB24(0xE8710A), gfx.RGB24(0xC99A00), gfx.RGB24(0x3574F0)
		green, gray, purple := gfx.RGB24(0x2E9E4F), gfx.RGB24(0x7A7F8A), gfx.RGB24(0x8B5CF6)
		for i, want := range []gfx.Color{red, orange, yellow, purple, green, green, gray, blue, {}} {
			if got := a.inboxStatusColor(s.rows[i].reviewStatus()); got != want {
				t.Fatalf("row %d: got %v, want %v", i, got, want)
			}
		}
	}
	check()
	s.markRead(s.rows[0])
	s.markRead(s.rows[2])
	if s.unreadCount != 7 {
		t.Fatal("individual read failed")
	}
	check()
	s.markAllRead()
	s.apply(results)
	if s.unreadCount != 0 {
		t.Fatal("read state lost")
	}
	check()
	items[0].ReviewStatus = "reviewed"
	items[0].Partial, items[1].Partial = false, false
	s.apply(results)
	if len(s.partial) != 0 || len(s.indices["reviewRequested"]) != 0 || s.unreadCount != 0 {
		t.Fatal("stale snapshot metadata")
	}
}

func TestGitHubInboxNumberChipModifierClickOpensBrowser(t *testing.T) {
	h, _ := newPullRequestHarness(t)
	a := h.app
	s := &a.pullRequests.inbox
	s.open = true
	link := "https://github.com/fixture/workspace/issues/4"
	s.apply([]githubInboxResult{{repo: *a.pullRequests.repo, items: []githubapi.InboxItem{
		{Kind: "issue", Number: 4, Title: "Open issue", URL: link, Author: githubapi.User{Login: "alice"}},
	}}})
	a.invalidator.Invalidate()
	h.settleChain()
	tabs := len(a.project.pullRequestTabs.list)
	opened := []string{}
	previous := openURL
	openURL = func(url string) error { opened = append(opened, url); return nil }
	t.Cleanup(func() { openURL = previous })
	point := center(h.pageHit("#4").Bounds)
	if err := h.driver.KeyDown(linkModifierTestKey(), ""); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Move(point.X, point.Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Click(point.X, point.Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.KeyUp(linkModifierTestKey(), ""); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if len(opened) != 1 || opened[0] != link {
		t.Fatalf("opened = %v, want [%s]", opened, link)
	}
	if len(a.project.pullRequestTabs.list) != tabs {
		t.Fatal("modifier-click must open the browser, not the issue tab")
	}
}
