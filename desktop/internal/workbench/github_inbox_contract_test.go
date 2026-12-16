package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
)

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
