package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/vivaui/viva/gfx"
)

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
		red, blue, yellow := gfx.RGB24(0xE5484D), gfx.RGB24(0x3485F6), gfx.RGB24(0xEAB308)
		for i, want := range []gfx.Color{red, red, blue, yellow, {}, {}, {}, {}, {}} {
			if got := githubInboxColor(s.rows[i].reviewStatus()); got != want {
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
