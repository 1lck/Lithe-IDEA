package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestPullRequestCheckoutPlanUsesSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("github/pr-checkout-plan-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		ErrorCodes struct {
			BranchExists    string `json:"branchExists"`
			CheckoutChanged string `json:"checkoutChanged"`
		} `json:"errorCodes"`
		Cases []struct {
			Name     string          `json:"name"`
			Request  json.RawMessage `json:"request"`
			Expected struct {
				Allowed  bool     `json:"allowed"`
				Branch   string   `json:"branch"`
				Conflict *string  `json:"conflict"`
				Actions  []string `json:"actions"`
			} `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.ErrorCodes.BranchExists != string(CodeGitBranchExists) {
		t.Fatalf("fixture branchExists = %q, want %q", fixture.ErrorCodes.BranchExists, CodeGitBranchExists)
	}
	if fixture.ErrorCodes.CheckoutChanged != string(CodeGitCheckoutChanged) {
		t.Fatalf("fixture checkoutChanged = %q, want %q", fixture.ErrorCodes.CheckoutChanged, CodeGitCheckoutChanged)
	}

	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			var got GitHubCheckoutPlan
			if err := client.Execute(ctx, "github.pullRequestCheckoutPlan", tc.Request, &got); err != nil {
				t.Fatalf("github.pullRequestCheckoutPlan(%s) error: %v", tc.Name, err)
			}
			if got.Allowed != tc.Expected.Allowed || got.Branch != tc.Expected.Branch {
				t.Fatalf("plan = %+v, want allowed=%v branch=%q", got, tc.Expected.Allowed, tc.Expected.Branch)
			}
			switch {
			case tc.Expected.Conflict == nil && got.Conflict != nil:
				t.Fatalf("conflict = %q, want nil", *got.Conflict)
			case tc.Expected.Conflict != nil && (got.Conflict == nil || *got.Conflict != *tc.Expected.Conflict):
				t.Fatalf("conflict = %v, want %q", got.Conflict, *tc.Expected.Conflict)
			}
			if !slices.Equal(got.Actions, tc.Expected.Actions) {
				t.Fatalf("actions = %v, want %v", got.Actions, tc.Expected.Actions)
			}
		})
	}
}

func TestGitPullRequestCheckoutPreviewAndApply(t *testing.T) {
	mine := committedRepository(t)
	original := runGit(t, mine, "rev-parse", "HEAD")

	writeFile(t, filepath.Join(mine, "pr.txt"), "pull request change\n")
	runGit(t, mine, "add", "pr.txt")
	runGit(t, mine, "commit", "-m", "pull request change")
	prHead := runGit(t, mine, "rev-parse", "HEAD")

	bare := filepath.Join(t.TempDir(), "origin.git")
	runGit(t, filepath.Dir(bare), "init", "--bare", bare)
	runGit(t, mine, "remote", "add", "origin", bare)
	runGit(t, mine, "push", "origin", "HEAD:refs/pull/42/head")
	runGit(t, mine, "reset", "--hard", original)

	client := NewClient()
	ctx := testContext(t)

	// Conflicting local refs (exact, parent, descendant) must reject preview before checkout.
	for _, conflictingRef := range []string{"pr/42-feature-test", "pr", "pr/42-feature-test/child"} {
		runGit(t, mine, "branch", conflictingRef)
		_, err := client.GitPullRequestCheckoutPreview(ctx, mine, 42, "feature/test", nil)
		requireCode(t, err, CodeGitBranchExists)
		runGit(t, mine, "branch", "-D", conflictingRef)
	}

	preview, err := client.GitPullRequestCheckoutPreview(ctx, mine, 42, "feature/test", nil)
	if err != nil {
		t.Fatalf("GitPullRequestCheckoutPreview() error: %v", err)
	}
	if !preview.Plan.Allowed || preview.Plan.Branch != "pr/42-feature-test" || preview.Plan.Conflict != nil ||
		!slices.Equal(preview.Plan.Actions, []string{"fetchPullRequest", "createBranch"}) {
		t.Fatalf("preview.Plan = %+v, want allowed pr/42-feature-test with fetchPullRequest/createBranch", preview.Plan)
	}
	if preview.Head != original {
		t.Fatalf("preview.Head = %q, want %q", preview.Head, original)
	}
	if preview.CurrentBranch == nil || *preview.CurrentBranch != "refs/heads/main" {
		t.Fatalf("preview.CurrentBranch = %v, want refs/heads/main", preview.CurrentBranch)
	}
	if len(preview.OriginFingerprint) != 64 || strings.Contains(preview.OriginFingerprint, bare) {
		t.Fatalf("preview.OriginFingerprint = %q, want opaque 64-char digest", preview.OriginFingerprint)
	}
	if runGit(t, mine, "rev-parse", "HEAD") != original || runGit(t, mine, "branch", "--show-current") != "main" {
		t.Fatal("preview modified repository HEAD or active branch")
	}

	// Post-preview branch collision must refuse without resetting the existing local branch.
	runGit(t, mine, "branch", "pr/42-feature-test", original)
	err = client.GitPullRequestCheckout(ctx, mine, 42, "feature/test", preview, nil)
	requireCode(t, err, CodeGitBranchExists)
	if got := runGit(t, mine, "rev-parse", "refs/heads/pr/42-feature-test"); got != original {
		t.Fatalf("existing branch moved to %q, want %q", got, original)
	}
	if got := runGit(t, mine, "branch", "--show-current"); got != "main" {
		t.Fatalf("current branch = %q, want main", got)
	}
	runGit(t, mine, "branch", "-D", "pr/42-feature-test")

	// Post-preview HEAD move must invalidate the reviewed preview.
	stalePreview, err := client.GitPullRequestCheckoutPreview(ctx, mine, 42, "feature/test", nil)
	if err != nil {
		t.Fatalf("fresh preview before HEAD change error: %v", err)
	}
	writeFile(t, filepath.Join(mine, "local.txt"), "local move\n")
	runGit(t, mine, "add", "local.txt")
	runGit(t, mine, "commit", "-m", "local move")
	err = client.GitPullRequestCheckout(ctx, mine, 42, "feature/test", stalePreview, nil)
	requireCode(t, err, CodeGitCheckoutChanged)

	// Post-preview origin URL change must invalidate the reviewed preview.
	freshPreview, err := client.GitPullRequestCheckoutPreview(ctx, mine, 42, "feature/test", nil)
	if err != nil {
		t.Fatalf("fresh preview before origin change error: %v", err)
	}
	otherBare := filepath.Join(t.TempDir(), "other.git")
	runGit(t, filepath.Dir(otherBare), "init", "--bare", otherBare)
	runGit(t, mine, "remote", "set-url", "origin", otherBare)
	err = client.GitPullRequestCheckout(ctx, mine, 42, "feature/test", freshPreview, nil)
	requireCode(t, err, CodeGitCheckoutChanged)

	// Restore origin, preview cleanly, and verify reviewed checkout creates and switches branch.
	runGit(t, mine, "remote", "set-url", "origin", bare)
	freshPreview, err = client.GitPullRequestCheckoutPreview(ctx, mine, 42, "feature/test", nil)
	if err != nil {
		t.Fatalf("fresh preview before apply error: %v", err)
	}
	if err := client.GitPullRequestCheckout(ctx, mine, 42, "feature/test", freshPreview, nil); err != nil {
		t.Fatalf("GitPullRequestCheckout() error: %v", err)
	}
	if got := runGit(t, mine, "branch", "--show-current"); got != "pr/42-feature-test" {
		t.Fatalf("current branch = %q, want pr/42-feature-test", got)
	}
	if got := runGit(t, mine, "rev-parse", "HEAD"); got != prHead {
		t.Fatalf("HEAD = %q, want PR head %q", got, prHead)
	}
}

func TestGitPullRequestCheckoutPreviewChecksExpectedRepository(t *testing.T) {
	repo := committedRepository(t)
	runGit(t, repo, "remote", "add", "origin", "https://github.com/example/project.git")

	client := NewClient()
	ctx := testContext(t)
	matching := GitHubRepo{Owner: "example", Name: "project"}
	preview, err := client.GitPullRequestCheckoutPreview(ctx, repo, 42, "feature/test", &matching)
	if err != nil {
		t.Fatalf("GitPullRequestCheckoutPreview(matching) error: %v", err)
	}
	if len(preview.OriginFingerprint) != 64 || strings.Contains(preview.OriginFingerprint, "github.com") {
		t.Fatalf("OriginFingerprint = %q, want opaque 64-char digest", preview.OriginFingerprint)
	}

	other := GitHubRepo{Owner: "another", Name: "project"}
	_, err = client.GitPullRequestCheckoutPreview(ctx, repo, 42, "feature/test", &other)
	requireCode(t, err, CodeGitCheckoutChanged)
	if strings.Contains(err.Error(), "github.com") {
		t.Fatalf("repository mismatch error disclosed origin host: %v", err)
	}

	err = client.GitPullRequestCheckout(ctx, repo, 42, "feature/test", preview, &other)
	requireCode(t, err, CodeGitCheckoutChanged)
}

func TestGitRemoteURLAndPullRequestContext(t *testing.T) {
	repo := committedRepository(t)
	const originURL = "https://github.com/example/project.git"
	runGit(t, repo, "remote", "add", "origin", originURL)

	client := NewClient()
	ctx := testContext(t)

	gotOrigin, err := client.GitRemoteURL(ctx, repo, "origin")
	if err != nil {
		t.Fatalf("GitRemoteURL(origin) error: %v", err)
	}
	if gotOrigin == nil || *gotOrigin != originURL {
		t.Fatalf("GitRemoteURL(origin) = %v, want %q", gotOrigin, originURL)
	}

	gotMissing, err := client.GitRemoteURL(ctx, repo, "upstream")
	if err != nil {
		t.Fatalf("GitRemoteURL(upstream) error: %v", err)
	}
	if gotMissing != nil {
		t.Fatalf("GitRemoteURL(upstream) = %q, want nil", *gotMissing)
	}

	cleanCtx, err := client.GitPullRequestContext(ctx, repo)
	if err != nil {
		t.Fatalf("GitPullRequestContext(clean) error: %v", err)
	}
	if cleanCtx.CurrentBranch == nil || *cleanCtx.CurrentBranch != "main" || cleanCtx.Detached || cleanCtx.HasUncommittedChanges {
		t.Fatalf("clean pull-request context = %+v, want clean branch main", cleanCtx)
	}

	writeFile(t, filepath.Join(repo, "base.txt"), "modified\n")
	dirtyCtx, err := client.GitPullRequestContext(ctx, repo)
	if err != nil {
		t.Fatalf("GitPullRequestContext(dirty) error: %v", err)
	}
	if !dirtyCtx.HasUncommittedChanges {
		t.Fatalf("dirty pull-request context = %+v, want HasUncommittedChanges=true", dirtyCtx)
	}

	runGit(t, repo, "checkout", "--detach", "HEAD")
	detachedCtx, err := client.GitPullRequestContext(ctx, repo)
	if err != nil {
		t.Fatalf("GitPullRequestContext(detached) error: %v", err)
	}
	if !detachedCtx.Detached || detachedCtx.CurrentBranch != nil {
		t.Fatalf("detached pull-request context = %+v, want Detached=true and CurrentBranch=nil", detachedCtx)
	}
}
