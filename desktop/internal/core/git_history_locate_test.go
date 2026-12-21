package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestGitHistoryLocateDecodesSharedFixtures(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/history-locate-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Request        GitHistoryLocateRequest
		MinimalRequest GitHistoryLocateRequest
		Responses      map[string]json.RawMessage
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.Request.Root != "." || fixture.Request.Order != "topo" || fixture.Request.Limit != 100 || fixture.Request.MaxPages != 20 {
		t.Fatalf("unexpected fixture request: %+v", fixture.Request)
	}
	if fixture.MinimalRequest.Root != "." || len(fixture.MinimalRequest.Target) != 40 {
		t.Fatalf("unexpected minimal fixture request: %+v", fixture.MinimalRequest)
	}
	for _, name := range []string{"found", "foundTracked", "exhausted", "budgetExhausted", "historyChanged"} {
		t.Run(name, func(t *testing.T) {
			raw, ok := fixture.Responses[name]
			if !ok {
				t.Fatalf("missing fixture response %q", name)
			}
			var decoded GitHistoryLocateResponse
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatal(err)
			}
			switch name {
			case "found":
				if !decoded.Found || !decoded.HasMore || decoded.PagesLoaded != 2 || len(decoded.Commits) != 1 || decoded.NextCursor == "" {
					t.Fatalf("unexpected found response: %+v", decoded)
				}
			case "foundTracked":
				if !decoded.Found || !decoded.HasMore || decoded.ResumeToken == "" || decoded.NextCursor == "" || len(decoded.Commits) != 1 {
					t.Fatalf("unexpected foundTracked response: %+v", decoded)
				}
			case "exhausted":
				if decoded.Found || decoded.HasMore || decoded.NextCursor != "" || decoded.PagesLoaded != 1 || len(decoded.Commits) != 0 {
					t.Fatalf("unexpected exhausted response: %+v", decoded)
				}
			case "budgetExhausted":
				if decoded.Found || !decoded.HasMore || decoded.NextCursor == "" || decoded.PagesLoaded != 3 {
					t.Fatalf("unexpected budgetExhausted response: %+v", decoded)
				}
			case "historyChanged":
				if decoded.Found || decoded.HasMore || !decoded.HistoryChanged || decoded.PagesLoaded != 0 || decoded.NextCursor != "" {
					t.Fatalf("unexpected historyChanged response: %+v", decoded)
				}
			}
		})
	}
}

func makeHistoryLocateRepo(t *testing.T, count int) (string, []string) {
	t.Helper()
	repo := committedRepository(t)
	var hashes []string
	hashes = append(hashes, runGit(t, repo, "rev-parse", "HEAD"))
	for i := 1; i < count; i++ {
		writeFile(t, filepath.Join(repo, "history.txt"), fmt.Sprintf("commit %d\n", i))
		runGit(t, repo, "add", "history.txt")
		runGit(t, repo, "commit", "-qm", fmt.Sprintf("commit %d", i))
		hashes = append(hashes, runGit(t, repo, "rev-parse", "HEAD"))
	}
	return repo, hashes
}

func TestGitHistoryLocateAcrossRealPages(t *testing.T) {
	repo, hashes := makeHistoryLocateRepo(t, 12)
	client := NewClient()
	ctx := testContext(t)

	page, err := client.GitHistoryPage(ctx, repo, "", "", 3, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if !page.HasMore || page.NextCursor == "" || page.ResumeToken == "" {
		t.Fatalf("expected tracked continuation from page 1, got %+v", page)
	}
	target := hashes[3] // older commits sit in later pages (newest is hashes[11])
	resp, err := client.GitHistoryLocate(ctx, GitHistoryLocateRequest{
		Root:        repo,
		Order:       "date",
		Target:      strings.ToUpper(target),
		Cursor:      page.NextCursor,
		ResumeToken: page.ResumeToken,
		Limit:       3,
		MaxPages:    5,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if resp.NextCursor != "" {
			if _, closeErr := client.CloseGitHistoryCursor(ctx, repo, resp.NextCursor); closeErr != nil {
				t.Errorf("close cursor failed: %v", closeErr)
			}
		}
	}()
	if !resp.Found || resp.PagesLoaded != 2 || !resp.HasMore || resp.NextCursor == "" || resp.ResumeToken == "" {
		t.Fatalf("unexpected locate response: %+v", resp)
	}
	foundTarget := false
	for _, commit := range resp.Commits {
		if commit.Hash == target {
			foundTarget = true
		}
		if commit.ParentHashes == nil {
			t.Fatalf("commit %s has nil ParentHashes", commit.Hash)
		}
	}
	if !foundTarget {
		t.Fatalf("target %s missing from returned commits", target)
	}
}

func TestGitHistoryLocateBudgetExhaustedAndExhaustedHistory(t *testing.T) {
	repo, hashes := makeHistoryLocateRepo(t, 10)
	client := NewClient()
	ctx := testContext(t)

	page, err := client.GitHistoryPage(ctx, repo, "", "", 2, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	target := hashes[1]
	first, err := client.GitHistoryLocate(ctx, GitHistoryLocateRequest{
		Root:        repo,
		Order:       "date",
		Target:      target,
		Cursor:      page.NextCursor,
		ResumeToken: page.ResumeToken,
		Limit:       2,
		MaxPages:    1,
	})
	if err != nil {
		t.Fatal(err)
	}
	activeCursor := first.NextCursor
	defer func() {
		if activeCursor != "" {
			if _, closeErr := client.CloseGitHistoryCursor(ctx, repo, activeCursor); closeErr != nil {
				t.Errorf("close cursor failed: %v", closeErr)
			}
		}
	}()
	if first.Found || !first.HasMore || first.NextCursor == "" || first.PagesLoaded != 1 {
		t.Fatalf("expected budget exhaustion, got %+v", first)
	}
	second, err := client.GitHistoryLocate(ctx, GitHistoryLocateRequest{
		Root:        repo,
		Order:       "date",
		Target:      target,
		Cursor:      first.NextCursor,
		ResumeToken: first.ResumeToken,
		Limit:       2,
		MaxPages:    5,
	})
	if err != nil {
		t.Fatal(err)
	}
	activeCursor = second.NextCursor
	if !second.Found {
		t.Fatalf("follow-up locate did not find target %s: %+v", target, second)
	}

	missing, err := client.GitHistoryLocate(ctx, GitHistoryLocateRequest{
		Root:     repo,
		Order:    "date",
		Target:   strings.Repeat("a", 40),
		Limit:    5,
		MaxPages: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if missing.Found || missing.HasMore || missing.NextCursor != "" || missing.Commits == nil {
		t.Fatalf("expected exhausted history for missing commit, got %+v", missing)
	}
}

func TestGitHistoryLocateHistoryChanged(t *testing.T) {
	repo, hashes := makeHistoryLocateRepo(t, 8)
	client := NewClient()
	ctx := testContext(t)

	page, err := client.GitHistoryPage(ctx, repo, "", "", 2, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.CloseGitHistoryCursor(ctx, repo, page.NextCursor); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "history.txt"), "new head\n")
	runGit(t, repo, "add", "history.txt")
	runGit(t, repo, "commit", "-qm", "new head")

	resp, err := client.GitHistoryLocate(ctx, GitHistoryLocateRequest{
		Root:        repo,
		Order:       "date",
		Target:      hashes[0],
		Cursor:      page.NextCursor,
		ResumeToken: page.ResumeToken,
		Limit:       2,
		MaxPages:    5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !resp.HistoryChanged || resp.Found || resp.HasMore || resp.PagesLoaded != 0 || len(resp.Commits) != 0 || resp.Commits == nil {
		t.Fatalf("expected historyChanged response, got %+v", resp)
	}
}

func TestGitHistoryLocateRejectsInvalidInputs(t *testing.T) {
	repo := committedRepository(t)
	client := NewClient()
	ctx := testContext(t)
	validTarget := strings.Repeat("0", 40)
	for _, tc := range []struct {
		name string
		req  GitHistoryLocateRequest
	}{
		{name: "short target", req: GitHistoryLocateRequest{Root: repo, Target: "deadbeef"}},
		{name: "non-hex target", req: GitHistoryLocateRequest{Root: repo, Target: strings.Repeat("z", 40)}},
		{name: "limit too large", req: GitHistoryLocateRequest{Root: repo, Target: validTarget, Limit: 501}},
		{name: "maxPages too large", req: GitHistoryLocateRequest{Root: repo, Target: validTarget, MaxPages: 101}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.GitHistoryLocate(ctx, tc.req)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("err = %v, want core %s", err, CodeInvalidRequest)
			}
		})
	}
}
