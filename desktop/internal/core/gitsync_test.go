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
	if pre.Upstream != "origin/main" || pre.Ahead != 0 || pre.Behind != 1 || pre.Diverged {
		t.Fatalf("preflight = %+v, want 1 behind origin/main", pre)
	}
	if err := client.GitPull(ctx, mine, GitPullFastForward); err != nil {
		t.Fatalf("GitPull() error: %v", err)
	}
	if got := runGit(t, mine, "rev-list", "--count", "main..origin/main"); got != "0" {
		t.Fatalf("commits behind after the pull = %q, want 0", got)
	}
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

func TestGitDefaultPullStrategyHandlesUnsetConfiguredStrategy(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	strategy, err := client.GitDefaultPullStrategy(ctx, GitPullPreflight{Upstream: "origin/main", Behind: 2}, true)
	if err != nil {
		t.Fatalf("GitDefaultPullStrategy() error: %v", err)
	}
	if strategy != GitPullFastForward {
		t.Fatalf("strategy = %q, want %q", strategy, GitPullFastForward)
	}
}

func TestGitUpdatePlanMatchesSharedCoreFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/update-plan-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	type fixturePreflight struct {
		Upstream           *string         `json:"upstream"`
		Ahead              int             `json:"ahead"`
		Behind             int             `json:"behind"`
		Diverged           bool            `json:"diverged"`
		HasLocalChanges    bool            `json:"hasLocalChanges"`
		ConfiguredStrategy GitPullStrategy `json:"configuredStrategy"`
	}
	toPreflight := func(f fixturePreflight) GitPullPreflight {
		upstream := ""
		if f.Upstream != nil {
			upstream = *f.Upstream
		}
		return GitPullPreflight{
			Upstream:           upstream,
			Ahead:              f.Ahead,
			Behind:             f.Behind,
			Diverged:           f.Diverged,
			HasLocalChanges:    f.HasLocalChanges,
			ConfiguredStrategy: f.ConfiguredStrategy,
		}
	}
	type fixtureRequest struct {
		Stage               string           `json:"stage"`
		Preflight           fixturePreflight `json:"preflight"`
		Interactive         bool             `json:"interactive"`
		ExplicitSource      bool             `json:"explicitSource"`
		Strategy            GitPullStrategy  `json:"strategy"`
		FastForwardPossible bool             `json:"fastForwardPossible"`
		Confirmation        *struct {
			Strategy  GitPullStrategy  `json:"strategy"`
			Preflight fixturePreflight `json:"preflight"`
		} `json:"confirmation"`
	}
	var fixture struct {
		Cases []struct {
			Name    string         `json:"name"`
			Request fixtureRequest `json:"request"`
			Plan    GitUpdatePlan  `json:"plan"`
		} `json:"cases"`
		Invalid []struct {
			Name    string         `json:"name"`
			Request fixtureRequest `json:"request"`
		} `json:"invalid"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}

	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			switch tc.Request.Stage {
			case "inspect":
				var conf *GitUpdateConfirmation
				if tc.Request.Confirmation != nil {
					conf = &GitUpdateConfirmation{
						Strategy:  tc.Request.Confirmation.Strategy,
						Preflight: toPreflight(tc.Request.Confirmation.Preflight),
					}
				}
				got, err := client.GitUpdatePlanInspect(ctx, GitUpdateInspectRequest{
					Preflight:      toPreflight(tc.Request.Preflight),
					Interactive:    tc.Request.Interactive,
					ExplicitSource: tc.Request.ExplicitSource,
					Strategy:       tc.Request.Strategy,
					Confirmation:   conf,
				})
				if err != nil {
					t.Fatalf("GitUpdatePlanInspect() error: %v", err)
				}
				if got != tc.Plan {
					t.Fatalf("plan = %+v, want %+v", got, tc.Plan)
				}
			case "defaultStrategy":
				got, err := client.GitDefaultPullStrategy(ctx, toPreflight(tc.Request.Preflight), tc.Request.FastForwardPossible)
				if err != nil {
					t.Fatalf("GitDefaultPullStrategy() error: %v", err)
				}
				if got != tc.Plan.Strategy {
					t.Fatalf("strategy = %q, want %q", got, tc.Plan.Strategy)
				}
			}
		})
	}
	for _, tc := range fixture.Invalid {
		if tc.Request.Stage != "inspect" {
			continue
		}
		t.Run("invalid/"+tc.Name, func(t *testing.T) {
			var conf *GitUpdateConfirmation
			if tc.Request.Confirmation != nil {
				conf = &GitUpdateConfirmation{
					Strategy:  tc.Request.Confirmation.Strategy,
					Preflight: toPreflight(tc.Request.Confirmation.Preflight),
				}
			}
			_, err := client.GitUpdatePlanInspect(ctx, GitUpdateInspectRequest{
				Preflight:      toPreflight(tc.Request.Preflight),
				Interactive:    tc.Request.Interactive,
				ExplicitSource: tc.Request.ExplicitSource,
				Strategy:       tc.Request.Strategy,
				Confirmation:   conf,
			})
			requireCode(t, err, CodeInvalidRequest)
		})
	}
}

func TestGitPullBranchGuardsCheckedOutBranchAndFreezesUpstream(t *testing.T) {
	_, mine, other := remoteWithClones(t)
	client := NewClient()
	ctx := testContext(t)

	publish(t, other, "first.txt")
	if err := client.GitFetch(ctx, mine, nil); err != nil {
		t.Fatalf("GitFetch() error: %v", err)
	}
	wantRevision := runGit(t, mine, "rev-parse", "origin/main")

	// Advance origin again without fetching in mine. GitPullBranch must integrate the frozen
	// fetched commit instead of starting another network pull.
	publish(t, other, "second.txt")

	if err := client.GitPullBranch(ctx, mine, "main", GitPullFastForward); err != nil {
		t.Fatalf("GitPullBranch(main) error: %v", err)
	}
	if got := runGit(t, mine, "rev-parse", "HEAD"); got != wantRevision {
		t.Fatalf("HEAD = %q, want frozen upstream commit %q", got, wantRevision)
	}
	if _, err := os.Stat(filepath.Join(mine, "second.txt")); !os.IsNotExist(err) {
		t.Fatalf("second.txt should not have been fetched/merged by GitPullBranch, err=%v", err)
	}

	runGit(t, mine, "checkout", "-b", "other-branch")
	requireCode(t, client.GitPullBranch(ctx, mine, "main", GitPullFastForward), CodeInvalidRequest)
	requireCode(t, client.GitPullBranch(ctx, mine, "", GitPullFastForward), CodeInvalidRequest)
}
