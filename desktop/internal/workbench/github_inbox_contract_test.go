package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
)

func TestGitHubInboxFilterFieldsRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	const body = `{"data":{"viewer":{"login":"me"},"repository":{
		"pullRequests":{"nodes":[{"number":7,"title":"Editor","url":"p","updatedAt":"2026-12-02T00:00:00Z",
			"headRefOid":"aaa","reviews":{"nodes":[]},
			"labels":{"nodes":[{"name":"needs work"},{"name":"UI"}],"pageInfo":{"hasNextPage":true}},
			"assignees":{"nodes":[{"login":"alice"}]},
			"reviewRequests":{"nodes":[{"requestedReviewer":{"login":"ME"}},{"requestedReviewer":{}},{"requestedReviewer":{"login":"bob"}}]}}]},
		"issues":{"nodes":[{"number":8,"title":"Crash","url":"i","updatedAt":"2026-12-01T00:00:00Z",
			"labels":{"nodes":[{"name":"bug"}]},"assignees":{"nodes":[{"login":"me"},{"login":"sam"}]}}]}
	}}}`
	raw, err := core.NewClient().GitHubNormalizeResponse(ctx, "listRepositoryInbox", nil, 200, body)
	if err != nil {
		t.Fatal(err)
	}
	items, err := githubapi.DecodeRepositoryInbox(raw)
	if err != nil || len(items) != 2 {
		t.Fatalf("inbox: %v %s", err, raw)
	}
	pr, issue := items[0], items[1]
	if pr.Kind != "pullRequest" || pr.Viewer != "me" || !pr.Partial || pr.ReviewStatus != "reviewRequested" ||
		!slices.Equal(pr.Labels, []string{"needs work", "UI"}) || !slices.Equal(pr.Assignees, []string{"alice"}) ||
		!slices.Equal(pr.RequestedReviewers, []string{"ME", "bob"}) {
		t.Fatalf("PR filters: %+v", pr)
	}
	if issue.Kind != "issue" || issue.Viewer != "me" || issue.Partial ||
		!slices.Equal(issue.Labels, []string{"bug"}) || !slices.Equal(issue.Assignees, []string{"me", "sam"}) ||
		issue.RequestedReviewers == nil || len(issue.RequestedReviewers) != 0 {
		t.Fatalf("issue filters: %+v", issue)
	}
}

// Exercise the linked Rust planner and normalizer, not a mock of either side.
func TestGitHubInboxReviewRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := core.NewClient()
	repo := core.GitHubRepo{Owner: "example", Name: "project"}
	var inbox githubInboxState
	for _, step := range []struct{ head, requests, want string }{
		{"aaa", `[]`, "waitingForAuthor"},
		{"bbb", `[]`, "updatedSinceReview"},
		{"bbb", `[{"requestedReviewer":{"login":"ME"}}]`, "reReviewRequested"},
	} {
		pr := fmt.Sprintf(`{"number":7,"title":"Editor","url":"https://github.com/example/project/pull/7","updatedAt":"2026-12-01T00:00:00Z","headRefOid":%q,"baseRefOid":"ccc","reviewRequests":{"nodes":%s},"reviews":{"nodes":[{"author":{"login":"me"},"state":"CHANGES_REQUESTED","commit":{"oid":"aaa"},"submittedAt":"2026-12-01T00:00:00Z","body":"Add a test"},{"author":{"login":"me"},"state":"COMMENTED","commit":{"oid":"aaa"},"submittedAt":"2026-12-02T00:00:00Z"}]},"reviewThreads":{"nodes":[{"id":"T1","path":"editor.go","isResolved":false,"comments":{"nodes":[{"author":{"login":"author"},"body":"Updated"}]}}]}}`, step.head, step.requests)
		for _, op := range []string{"listRepositoryInbox", "pullRequestReviewHistory"} {
			req := core.GitHubRequest{Operation: op, Repository: &repo}
			if op == "pullRequestReviewHistory" {
				req.PullNumber = 7
			}
			plan, err := client.GitHubRequestPlan(ctx, req)
			if err != nil || plan.Path != "/graphql" || !plan.RequiresAuthentication || plan.Method != "POST" {
				t.Fatalf("%s plan: %v %s", op, err, plan.Path)
			}
			body := fmt.Sprintf(`{"data":{"viewer":{"login":"me"},"repository":{"pullRequests":{"nodes":[%s]},"issues":{"nodes":[]},"pullRequest":%s}}}`, pr, pr)
			raw, err := client.GitHubNormalizeResponse(ctx, op, nil, 200, body)
			if err != nil {
				t.Fatal(err)
			}
			if op == "listRepositoryInbox" {
				items, err := githubapi.DecodeRepositoryInbox(raw)
				if err != nil || len(items) != 1 {
					t.Fatalf("inbox: %v %s", err, raw)
				}
				inbox.apply([]githubInboxResult{{repo: repo, items: items}})
				inbox.markAllRead()
				if got := inbox.rows[0].reviewStatus(); got != step.want || len(inbox.indices[step.want]) != 1 {
					t.Fatalf("got %s, want %s", got, step.want)
				}
			} else {
				var h githubReviewHistory
				if err := json.Unmarshal(raw, &h); err != nil {
					t.Fatal(err)
				}
				if h.Partial || h.HeadSHA != step.head || h.BaseSHA != "ccc" || h.ReviewStatus != step.want || len(h.Threads) != 1 || len(h.Threads[0].Comments.Nodes) != 1 || h.Threads[0].Comments.Nodes[0].Body != "Updated" || len(h.Reviews) != 2 {
					t.Fatalf("history: %s", raw)
				}
			}
		}
	}
}
