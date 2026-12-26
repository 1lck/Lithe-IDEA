package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// remoteWithClones is a bare origin, a clone that tracks it and a second clone that publishes
// commits to it.
func remoteWithClones(t *testing.T) (bare, mine, other string) {
	t.Helper()
	seed := committedRepository(t)
	bare = filepath.Join(t.TempDir(), "origin.git")
	runGit(t, seed, "clone", "--bare", seed, bare)
	mine = filepath.Join(t.TempDir(), "mine")
	runGit(t, seed, "clone", bare, mine)
	other = filepath.Join(t.TempDir(), "other")
	runGit(t, seed, "clone", bare, other)
	return bare, mine, other
}

func publish(t *testing.T, clone, name string) {
	t.Helper()
	writeFile(t, filepath.Join(clone, name), name+"\n")
	runGit(t, clone, "add", name)
	runGit(t, clone, "commit", "-m", name)
	runGit(t, clone, "push", "origin", "HEAD")
}

func TestGitFetchAndPull(t *testing.T) {
	_, mine, other := remoteWithClones(t)
	client := NewClient()
	ctx := testContext(t)
	publish(t, other, "one.txt")

	if err := client.GitFetch(ctx, mine, nil); err != nil {
		t.Fatalf("GitFetch() error: %v", err)
	}
	if got := runGit(t, mine, "rev-list", "--count", "main..origin/main"); got != "1" {
		t.Fatalf("commits fetched but not merged = %q, want 1", got)
	}
	pre, err := client.GitPullPreflight(ctx, mine)
	if err != nil {
		t.Fatalf("GitPullPreflight() error: %v", err)
	}
	if pre.Upstream != "origin/main" || pre.Behind != 1 || pre.Diverged || pre.IsUpToDate() {
		t.Fatalf("preflight = %+v, want 1 behind origin/main", pre)
	}
	if err := client.GitPull(ctx, mine, GitPullFastForward); err != nil {
		t.Fatalf("GitPull() error: %v", err)
	}
	if got := runGit(t, mine, "rev-list", "--count", "main..origin/main"); got != "0" {
		t.Fatalf("commits behind after the pull = %q, want 0", got)
	}
}

func TestGitTrackingOverviewMatchesCoreFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/tracking-overview-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Fetch   string
			Missing GitTrackedBranch
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("empty tracking overview fixture")
	}
	for _, tc := range fixture.Cases {
		want := tc.Missing
		t.Run(want.UpstreamRef, func(t *testing.T) {
			_, mine, _ := remoteWithClones(t)
			runGit(t, mine, "update-ref", "-d", "refs/remotes/origin/main")
			runGit(t, mine, "config", "remote.origin.fetch", tc.Fetch)
			client, ctx := NewClient(), testContext(t)
			tracking, err := client.GitTrackingOverview(ctx, mine)
			if err != nil {
				t.Fatal(err)
			}
			if len(tracking.Branches) != 1 || !tracking.Branches[0].Current {
				t.Fatalf("expected one current branch, got %+v", tracking.Branches)
			}
			got := tracking.Branches[0]
			if got.State != want.State || got.Upstream != want.Upstream || got.UpstreamRef == "" || got.UpstreamRef != want.UpstreamRef ||
				got.UpstreamRemote != want.UpstreamRemote || got.UpstreamSourceRef != want.UpstreamSourceRef {
				t.Fatalf("missing tracking ref: got %+v, want %+v", got, want)
			}
			if err := client.GitFetch(ctx, mine, nil); err != nil {
				t.Fatal(err)
			}
			pre, err := client.GitPullPreflight(ctx, mine)
			if err != nil {
				t.Fatal(err)
			}
			if pre.UpdateTarget.Upstream != got.UpstreamRef {
				t.Fatalf("restored %q, want %q", pre.UpdateTarget.Upstream, got.UpstreamRef)
			}
		})
	}
}

func TestGitPullReviewedBindsPreflight(t *testing.T) {
	_, mine, other := remoteWithClones(t)
	client := NewClient()
	ctx := testContext(t)
	publish(t, other, "reviewed.txt")
	if err := client.GitFetch(ctx, mine, nil); err != nil {
		t.Fatal(err)
	}
	pre, err := client.GitPullPreflight(ctx, mine)
	if err != nil {
		t.Fatal(err)
	}
	want := GitUpdateTarget{
		Branch: "refs/heads/main", Head: runGit(t, mine, "rev-parse", "HEAD"),
		UpstreamRemote: "origin", UpstreamSourceRef: "refs/heads/main",
		Upstream: "refs/remotes/origin/main", UpstreamHead: runGit(t, other, "rev-parse", "HEAD"),
	}
	if pre.UpdateTarget != want {
		t.Fatalf("update target %+v, want %+v", pre.UpdateTarget, want)
	}
	publish(t, other, "unreviewed.txt")
	if err := client.GitPullReviewed(ctx, mine, GitPullFastForward, pre.UpdateTarget); err != nil {
		t.Fatal(err)
	}
	if got := runGit(t, mine, "rev-parse", "HEAD"); got != want.UpstreamHead {
		t.Fatalf("updated to %s, want reviewed tip %s", got, want.UpstreamHead)
	}
	requireCode(t, client.GitPullReviewed(ctx, mine, GitPullFastForward, pre.UpdateTarget), CodeGitCheckoutChanged)
}

func TestGitFetchOptionsAndDivergedPull(t *testing.T) {
	_, mine, other := remoteWithClones(t)
	client := NewClient()
	ctx := testContext(t)
	publish(t, other, "remote.txt")
	writeFile(t, filepath.Join(mine, "local.txt"), "local\n")
	runGit(t, mine, "add", "local.txt")
	runGit(t, mine, "commit", "-m", "local")

	remote := "origin"
	options := DefaultGitFetchOptions()
	options.Remote = &remote
	options.Tags = GitFetchTagsAll
	if err := client.GitFetch(ctx, mine, &options); err != nil {
		t.Fatalf("GitFetch(options) error: %v", err)
	}
	pre, err := client.GitPullPreflight(ctx, mine)
	if err != nil || !pre.Diverged || pre.Ahead != 1 || pre.Behind != 1 {
		t.Fatalf("preflight = %+v, %v; want diverged 1/1", pre, err)
	}
	requireCode(t, client.GitPull(ctx, mine, GitPullFastForward), CodeProcessFailed)
	if err := client.GitPull(ctx, mine, GitPullRebase); err != nil {
		t.Fatalf("GitPull(rebase) error: %v", err)
	}
	if got := runGit(t, mine, "rev-list", "--count", "origin/main..main"); got != "1" {
		t.Fatalf("local commits on top of upstream = %q, want 1", got)
	}
	unknown := "nowhere"
	options.Remote = &unknown
	if err := client.GitFetch(ctx, mine, &options); err == nil {
		t.Fatal("GitFetch(unknown remote) succeeded")
	}
}

func TestGitUpdateOtherBranch(t *testing.T) {
	_, mine, other := remoteWithClones(t)
	client := NewClient()
	ctx := testContext(t)
	runGit(t, mine, "checkout", "-b", "work")
	publish(t, other, "later.txt")
	if err := client.GitUpdateBranch(ctx, mine, localBranch("main")); err != nil {
		t.Fatalf("GitUpdateBranch() error: %v", err)
	}
	if got := runGit(t, mine, "rev-list", "--count", "HEAD..main"); got != "1" {
		t.Fatalf("main after the update is %q commits ahead of work, want 1", got)
	}
}

func TestIsAuthenticationFailure(t *testing.T) {
	if !IsAuthenticationFailure(&Error{Code: CodeGitAuthenticationFailed}) {
		t.Fatal("git_authentication_failed code not recognised")
	}
	// Stderr text alone must not be matched: only Core's code counts.
	text := &Error{Code: CodeProcessFailed, Message: "fatal: Authentication failed for 'https://h/'"}
	if IsAuthenticationFailure(text) || IsAuthenticationFailure(&Error{Message: "other"}) || IsAuthenticationFailure(nil) {
		t.Fatal("non-authentication error recognised as authentication failure")
	}
}

func TestGitFetchReportsProgressPhases(t *testing.T) {
	_, mine, other := remoteWithClones(t)
	client := NewClient()
	ctx := testContext(t)
	publish(t, other, "progress.txt")

	var phases []GitProgress
	err := client.GitFetch(WithGitProgress(ctx, func(p GitProgress) { phases = append(phases, p) }), mine, nil)
	if err != nil {
		t.Fatalf("GitFetch() error: %v", err)
	}
	if len(phases) == 0 {
		t.Fatal("a fetch that transferred objects reported no progress")
	}
	for _, p := range phases {
		if p.Stage == "" || (p.Percent != nil && (*p.Percent < 0 || *p.Percent > 100)) {
			t.Fatalf("malformed progress %+v", p)
		}
	}
	if got := runGit(t, mine, "rev-list", "--count", "main..origin/main"); got != "1" {
		t.Fatalf("commits fetched = %q, want 1", got)
	}
}

func TestGitFetchWithoutProgressObserverStillWorks(t *testing.T) {
	_, mine, other := remoteWithClones(t)
	publish(t, other, "quiet.txt")
	if err := NewClient().GitFetch(testContext(t), mine, nil); err != nil {
		t.Fatalf("GitFetch() error: %v", err)
	}
}

func TestGitFetchSettingsEchoTheRepositoryConfigurationWithoutWritingIt(t *testing.T) {
	_, mine, _ := remoteWithClones(t)
	client := NewClient()
	ctx := testContext(t)

	settings, err := client.GitFetchSettingsOf(ctx, mine)
	if err != nil {
		t.Fatalf("GitFetchSettingsOf() error: %v", err)
	}
	if settings.Invalid || settings.Options.Remote != nil || !settings.Options.Prune || settings.Options.Tags != GitFetchTagsInherit {
		t.Fatalf("default settings = %+v", settings)
	}
	if settings.Sources["prune"] != "application" {
		t.Fatalf("prune source = %q, want application", settings.Sources["prune"])
	}

	runGit(t, mine, "config", "lithe.fetch.prune", "false")
	runGit(t, mine, "config", "lithe.fetch.tags", "all")
	configPath := filepath.Join(mine, ".git", "config")
	before, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	settings, err = client.GitFetchSettingsOf(ctx, mine)
	if err != nil {
		t.Fatalf("GitFetchSettingsOf() error: %v", err)
	}
	if settings.Options.Prune || settings.Options.Tags != GitFetchTagsAll {
		t.Fatalf("settings = %+v, want prune off and all tags", settings.Options)
	}
	if settings.Sources["prune"] != "local" || settings.Sources["tags"] != "local" {
		t.Fatalf("sources = %v, want local", settings.Sources)
	}
	after, err := os.ReadFile(configPath)
	if err != nil || string(before) != string(after) {
		t.Fatalf("reading the settings changed the configuration: %v", err)
	}

	runGit(t, mine, "config", "lithe.fetch.tags", "bogus")
	settings, err = client.GitFetchSettingsOf(ctx, mine)
	if err != nil || !settings.Invalid {
		t.Fatalf("invalid configuration: settings %+v, err %v", settings, err)
	}
}

// GitDeleteRemoteBranch deletes the branch from its remote and the remote-tracking branch with it,
// and refuses a local branch.
func TestGitDeleteRemoteBranch(t *testing.T) {
	bare, mine, _ := remoteWithClones(t)
	client := NewClient()
	ctx := testContext(t)
	runGit(t, mine, "push", "origin", "HEAD:refs/heads/feature")
	runGit(t, mine, "fetch", "origin")
	feature := GitReference{FullName: "refs/remotes/origin/feature", ShortName: "origin/feature", Kind: "remote"}

	requireCode(t, client.GitDeleteRemoteBranch(ctx, mine, localBranch("main")), CodeInvalidRequest)
	if err := client.GitDeleteRemoteBranch(ctx, mine, feature); err != nil {
		t.Fatalf("GitDeleteRemoteBranch() error: %v", err)
	}
	if got := runGit(t, bare, "branch", "--list", "feature"); got != "" {
		t.Fatalf("the origin still has feature: %q", got)
	}
	if got := runGit(t, mine, "branch", "-r", "--list", "origin/feature"); got != "" {
		t.Fatalf("the remote-tracking branch is still there: %q", got)
	}
}

func TestGitUpdatePlanMatchesCoreFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/update-plan-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name    string          `json:"name"`
			Request json.RawMessage `json:"request"`
			Plan    GitUpdatePlan   `json:"plan"`
		} `json:"cases"`
		Invalid []struct {
			Name    string          `json:"name"`
			Request json.RawMessage `json:"request"`
		} `json:"invalid"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}

	client := NewClient()
	ctx := testContext(t)
	runCase := func(raw json.RawMessage) (GitUpdatePlan, bool, error) {
		var head struct {
			Stage string `json:"stage"`
		}
		if err := json.Unmarshal(raw, &head); err != nil {
			t.Fatal(err)
		}
		switch head.Stage {
		case "route":
			var req struct {
				Branch struct {
					FullName  string  `json:"fullName"`
					Upstream  *string `json:"upstream"`
					IsCurrent bool    `json:"isCurrent"`
				} `json:"branch"`
				Worktrees []struct {
					Path      string  `json:"path"`
					Branch    *string `json:"branch"`
					IsCurrent bool    `json:"isCurrent"`
				} `json:"worktrees"`
			}
			if err := json.Unmarshal(raw, &req); err != nil {
				t.Fatal(err)
			}
			ref := GitReference{FullName: req.Branch.FullName, IsCurrent: req.Branch.IsCurrent}
			if req.Branch.Upstream != nil {
				ref.UpstreamShortName = *req.Branch.Upstream
			}
			worktrees := make([]GitWorktree, 0, len(req.Worktrees))
			for _, w := range req.Worktrees {
				wt := GitWorktree{Path: w.Path, IsCurrent: w.IsCurrent}
				if w.Branch != nil {
					wt.Branch = *w.Branch
				}
				worktrees = append(worktrees, wt)
			}
			got, err := client.GitUpdatePlanRoute(ctx, ref, worktrees)
			return got, true, err
		case "inspect":
			var req struct {
				Preflight      GitPullPreflight `json:"preflight"`
				Interactive    bool             `json:"interactive"`
				ExplicitSource bool             `json:"explicitSource"`
				Strategy       GitPullStrategy  `json:"strategy"`
				Confirmation   *struct {
					Strategy  GitPullStrategy  `json:"strategy"`
					Preflight GitPullPreflight `json:"preflight"`
				} `json:"confirmation"`
			}
			if err := json.Unmarshal(raw, &req); err != nil {
				t.Fatal(err)
			}
			inspectReq := GitUpdatePlanInspectRequest{
				Preflight:      req.Preflight,
				Interactive:    req.Interactive,
				ExplicitSource: req.ExplicitSource,
				Strategy:       req.Strategy,
			}
			if req.Confirmation != nil {
				inspectReq.Confirmation = &GitUpdatePlanConfirmation{
					Strategy:  req.Confirmation.Strategy,
					Preflight: req.Confirmation.Preflight,
				}
			}
			got, err := client.GitUpdatePlanInspect(ctx, inspectReq)
			return got, true, err
		default:
			return GitUpdatePlan{}, false, nil
		}
	}

	testedCases := 0
	for _, tc := range fixture.Cases {
		got, handled, err := runCase(tc.Request)
		if !handled {
			continue
		}
		testedCases++
		if err != nil {
			t.Fatalf("%s: unexpected error %v", tc.Name, err)
		}
		if got != tc.Plan {
			t.Fatalf("%s: got %+v, want %+v", tc.Name, got, tc.Plan)
		}
	}
	if testedCases == 0 {
		t.Fatal("tested zero route/inspect cases from fixture")
	}

	for _, tc := range fixture.Invalid {
		_, handled, err := runCase(tc.Request)
		if !handled {
			continue
		}
		requireCode(t, err, CodeInvalidRequest)
	}
}

func TestGitPullBranchGuardedByExpectedBranch(t *testing.T) {
	_, mine, other := remoteWithClones(t)
	client := NewClient()
	ctx := testContext(t)
	publish(t, other, "guarded.txt")
	if err := client.GitFetch(ctx, mine, nil); err != nil {
		t.Fatalf("GitFetch() error: %v", err)
	}
	if err := client.GitPullBranch(ctx, mine, GitPullFastForward, "refs/heads/main"); err != nil {
		t.Fatalf("GitPullBranch(refs/heads/main) error: %v", err)
	}
	if got := runGit(t, mine, "rev-list", "--count", "main..origin/main"); got != "0" {
		t.Fatalf("commits behind after GitPullBranch = %q, want 0", got)
	}

	publish(t, other, "moved.txt")
	if err := client.GitFetch(ctx, mine, nil); err != nil {
		t.Fatalf("GitFetch() error: %v", err)
	}
	runGit(t, mine, "checkout", "-b", "other")
	requireCode(t, client.GitPullBranch(ctx, mine, GitPullFastForward, "refs/heads/main"), CodeInvalidRequest)
}
