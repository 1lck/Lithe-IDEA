package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestGitBranchProtectionCheckFollowsSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/branch-protection-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		ErrorCode string `json:"errorCode"`
		GlobCases []struct {
			Name       string   `json:"name"`
			Pattern    string   `json:"pattern"`
			Matches    []string `json:"matches"`
			NonMatches []string `json:"nonMatches"`
		} `json:"globCases"`
		EvaluationCases []struct {
			Name     string                      `json:"name"`
			Rules    []BranchProtectionRule      `json:"rules"`
			Branch   string                      `json:"branch"`
			Expected *BranchProtectionEvaluation `json:"expected"`
		} `json:"evaluationCases"`
		InvalidPatterns []struct {
			Name    string `json:"name"`
			Pattern string `json:"pattern"`
		} `json:"invalidPatterns"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.ErrorCode != string(CodeGitBranchProtected) {
		t.Fatalf("fixture errorCode = %q, want %q", fixture.ErrorCode, CodeGitBranchProtected)
	}

	client, ctx := NewClient(), testContext(t)
	if !payloadOnlyCommands["git.branchProtectionCheck"] {
		t.Fatal("git.branchProtectionCheck must be in payloadOnlyCommands")
	}

	for _, gc := range fixture.GlobCases {
		rules := []BranchProtectionRule{{Pattern: gc.Pattern, BlockForcePush: true}}
		candidates := append(append([]string(nil), gc.Matches...), gc.NonMatches...)
		evals, err := client.GitBranchProtectionCheck(ctx, rules, candidates)
		if err != nil {
			t.Fatalf("%s: GitBranchProtectionCheck() error = %v", gc.Name, err)
		}
		if len(evals) != len(candidates) {
			t.Fatalf("%s: len(evals) = %d, want %d", gc.Name, len(evals), len(candidates))
		}
		for i, wantMatch := range gc.Matches {
			if !evals[i].BlockForcePush || len(evals[i].MatchedRules) != 1 {
				t.Errorf("%s match %q: got %+v", gc.Name, wantMatch, evals[i])
			}
		}
		for i, nonMatch := range gc.NonMatches {
			eval := evals[len(gc.Matches)+i]
			if eval.BlockForcePush || len(eval.MatchedRules) != 0 {
				t.Errorf("%s non-match %q: got %+v", gc.Name, nonMatch, eval)
			}
		}
	}

	for _, ec := range fixture.EvaluationCases {
		evals, err := client.GitBranchProtectionCheck(ctx, ec.Rules, []string{ec.Branch})
		if err != nil {
			t.Fatalf("%s: GitBranchProtectionCheck() error = %v", ec.Name, err)
		}
		if len(evals) != 1 {
			t.Fatalf("%s: len(evals) = %d, want 1", ec.Name, len(evals))
		}
		if ec.Expected == nil {
			if evals[0].BlockForcePush || evals[0].BlockDelete || evals[0].BlockDirectPush || len(evals[0].MatchedRules) != 0 {
				t.Errorf("%s: got %+v, want unmatched evaluation", ec.Name, evals[0])
			}
		} else if !reflect.DeepEqual(evals[0], *ec.Expected) {
			t.Errorf("%s: got %+v, want %+v", ec.Name, evals[0], *ec.Expected)
		}
	}

	for _, ip := range fixture.InvalidPatterns {
		_, err := client.GitBranchProtectionCheck(ctx, []BranchProtectionRule{{Pattern: ip.Pattern, BlockForcePush: true}}, []string{"main"})
		requireCode(t, err, CodeInvalidRequest)
	}
}

func TestDefaultBranchProtectionRules(t *testing.T) {
	defaults := DefaultBranchProtectionRules()
	want := []BranchProtectionRule{
		{Pattern: "main", BlockForcePush: true, BlockDelete: true, BlockDirectPush: false, Source: BranchProtectionSourceLocal},
		{Pattern: "master", BlockForcePush: true, BlockDelete: true, BlockDirectPush: false, Source: BranchProtectionSourceLocal},
	}
	if !reflect.DeepEqual(defaults, want) {
		t.Fatalf("DefaultBranchProtectionRules() = %+v, want %+v", defaults, want)
	}
}

func TestGitBranchProtectionPushAndPushUpdateGates(t *testing.T) {
	_, mine, other := remoteWithClones(t)
	client, baseCtx := NewClient(), testContext(t)

	// Make a local commit ahead of origin/main.
	writeFile(t, filepath.Join(mine, "local.txt"), "local\n")
	runGit(t, mine, "add", "local.txt")
	runGit(t, mine, "commit", "-m", "local ahead")

	// Default rules block force push on main, allow direct push.
	defaultCtx := WithBranchProtectionRules(baseCtx, DefaultBranchProtectionRules())
	preview, err := client.GitPushPreviewOf(defaultCtx, mine, GitReference{}, GitPushTagsNone, "")
	if err != nil {
		t.Fatalf("GitPushPreviewOf() error = %v", err)
	}
	if preview.BranchProtection == nil || !preview.BranchProtection.BlockForcePush || !preview.BranchProtection.BlockDelete || preview.BranchProtection.BlockDirectPush {
		t.Fatalf("preview.BranchProtection = %+v, want force+delete blocked and direct allowed", preview.BranchProtection)
	}

	err = client.GitPush(defaultCtx, mine, preview, GitPushTagsNone, "", true)
	requireCode(t, err, CodeGitBranchProtected)
	v, ok := BranchProtectionOf(err)
	if !ok || v.Branch != "main" || v.Action != BranchProtectionActionForcePush || len(v.MatchedRules) != 1 || v.MatchedRules[0].Pattern != "main" {
		t.Fatalf("BranchProtectionOf(forcePush) = %+v, %v", v, ok)
	}

	// Direct push blocked rule blocks both GitPush and GitPushUpdate.
	directBlocked := []BranchProtectionRule{{Pattern: "main", BlockDirectPush: true, Source: BranchProtectionSourceLocal}}
	directCtx := WithBranchProtectionRules(baseCtx, directBlocked)
	err = client.GitPush(directCtx, mine, preview, GitPushTagsNone, "", false)
	requireCode(t, err, CodeGitBranchProtected)
	v, ok = BranchProtectionOf(err)
	if !ok || v.Action != BranchProtectionActionDirectPush {
		t.Fatalf("BranchProtectionOf(directPush) = %+v, %v", v, ok)
	}

	// Advance other so pushUpdate has something to integrate, and verify GitPushUpdate is blocked.
	publish(t, other, "remote.txt")
	_, err = client.GitPushUpdate(directCtx, mine, GitPushUpdateRequest{
		Branch:   "main",
		Strategy: GitPullMerge,
	})
	if err == nil {
		t.Fatal("GitPushUpdate() succeeded on direct-push-protected branch")
	}
	requireCode(t, err, CodeGitBranchProtected)
	v, ok = BranchProtectionOf(err)
	if !ok || v.Action != BranchProtectionActionDirectPush {
		t.Fatalf("BranchProtectionOf(pushUpdate) = %+v, %v", v, ok)
	}

	// Ordinary direct push succeeds with default rules (BlockDirectPush == false).
	runGit(t, mine, "pull", "--no-rebase", "--no-edit", "origin", "main")
	preview, err = client.GitPushPreviewOf(defaultCtx, mine, GitReference{}, GitPushTagsNone, "")
	if err != nil {
		t.Fatalf("GitPushPreviewOf() after pull error = %v", err)
	}
	if err := client.GitPush(defaultCtx, mine, preview, GitPushTagsNone, "", false); err != nil {
		t.Fatalf("direct GitPush() under default rules failed: %v", err)
	}

	// publishBranch is also blocked when BlockDirectPush is true.
	runGit(t, mine, "switch", "-c", "release/1.0")
	writeFile(t, filepath.Join(mine, "rel.txt"), "rel\n")
	runGit(t, mine, "add", "rel.txt")
	runGit(t, mine, "commit", "-m", "release")
	releaseCtx := WithBranchProtectionRules(baseCtx, []BranchProtectionRule{{Pattern: "release/*", BlockDirectPush: true}})
	err = client.gitWrite(releaseCtx, gitWriteRequest{
		Root:      mine,
		Operation: "publishBranch",
		Name:      "release/1.0",
	})
	requireCode(t, err, CodeGitBranchProtected)
	v, ok = BranchProtectionOf(err)
	if !ok || v.Branch != "release/1.0" || v.Action != BranchProtectionActionDirectPush {
		t.Fatalf("BranchProtectionOf(publishBranch) = %+v, %v", v, ok)
	}
}

func TestGitBranchProtectionDeleteGates(t *testing.T) {
	_, mine, other := remoteWithClones(t)
	client, baseCtx := NewClient(), testContext(t)

	// Create a local branch "release/1.0" and a remote branch "origin/release/1.0".
	runGit(t, other, "switch", "-c", "release/1.0")
	publish(t, other, "rel.txt")
	if err := client.GitFetch(baseCtx, mine, nil); err != nil {
		t.Fatal(err)
	}
	runGit(t, mine, "branch", "release/1.0", "HEAD")
	tip := runGit(t, mine, "rev-parse", "release/1.0")

	rules := []BranchProtectionRule{{Pattern: "release/*", BlockDelete: true}}
	protectedCtx := WithBranchProtectionRules(baseCtx, rules)

	localRef := GitReference{FullName: "refs/heads/release/1.0", ShortName: "release/1.0", Kind: "local"}
	remoteRef := GitReference{FullName: "refs/remotes/origin/release/1.0", ShortName: "origin/release/1.0", Kind: "remote"}

	// Normal local delete blocked.
	_, err := client.GitDeleteBranch(protectedCtx, mine, localRef)
	requireCode(t, err, CodeGitBranchProtected)
	v, ok := BranchProtectionOf(err)
	if !ok || v.Branch != "release/1.0" || v.Action != BranchProtectionActionDeleteLocal {
		t.Fatalf("BranchProtectionOf(deleteLocal) = %+v, %v", v, ok)
	}

	// Force local delete blocked.
	_, err = client.GitForceDeleteBranch(protectedCtx, mine, localRef, tip)
	requireCode(t, err, CodeGitBranchProtected)
	v, ok = BranchProtectionOf(err)
	if !ok || v.Branch != "release/1.0" || v.Action != BranchProtectionActionDeleteLocal {
		t.Fatalf("BranchProtectionOf(forceDeleteLocal) = %+v, %v", v, ok)
	}

	// Remote delete blocked.
	err = client.GitDeleteRemoteBranch(protectedCtx, mine, remoteRef)
	requireCode(t, err, CodeGitBranchProtected)
	v, ok = BranchProtectionOf(err)
	if !ok || v.Branch != "release/1.0" || v.Action != BranchProtectionActionDeleteRemote {
		t.Fatalf("BranchProtectionOf(deleteRemote) = %+v, %v", v, ok)
	}

	// Context without branch protection rules allows deleting local & remote branches.
	if _, err := client.GitDeleteBranch(baseCtx, mine, localRef); err != nil {
		t.Fatalf("unprotected GitDeleteBranch() error = %v", err)
	}
	if err := client.GitDeleteRemoteBranch(baseCtx, mine, remoteRef); err != nil {
		t.Fatalf("unprotected GitDeleteRemoteBranch() error = %v", err)
	}
}

func TestWorkspaceBranchProtectionOverridesClearGlobalRules(t *testing.T) {
	_, repoA, _ := remoteWithClones(t)
	_, repoB, _ := remoteWithClones(t)
	client, baseCtx := NewClient(), testContext(t)

	writeFile(t, filepath.Join(repoA, "a.txt"), "a\n")
	runGit(t, repoA, "add", "a.txt")
	runGit(t, repoA, "commit", "-m", "a")
	writeFile(t, filepath.Join(repoB, "b.txt"), "b\n")
	runGit(t, repoB, "add", "b.txt")
	runGit(t, repoB, "commit", "-m", "b")

	global := []BranchProtectionRule{{Pattern: "main", BlockDirectPush: true}}
	perRepo := map[string][]BranchProtectionRule{
		"repoB": {}, // Explicit empty override clears global rules for repoB.
	}
	wsCtx := WithWorkspaceBranchProtectionRules(baseCtx, global, perRepo)
	repos, err := client.WorkspacePushPreview(wsCtx, []WorkspaceCommitRepository{
		{ID: "repoA", Root: repoA},
		{ID: "repoB", Root: repoB},
	}, GitPushTagsNone, nil)
	if err != nil {
		t.Fatalf("WorkspacePushPreview() error = %v", err)
	}
	if len(repos) != 2 {
		t.Fatalf("len(repos) = %d, want 2", len(repos))
	}
	for _, r := range repos {
		switch r.ID {
		case "repoA":
			if r.Preview == nil || r.Preview.BranchProtection == nil || !r.Preview.BranchProtection.BlockDirectPush {
				t.Fatalf("repoA preview = %+v, want BlockDirectPush = true", r.Preview)
			}
		case "repoB":
			if r.Preview == nil || r.Preview.BranchProtection != nil {
				t.Fatalf("repoB preview.BranchProtection = %+v, want nil (global cleared by explicit empty override)", r.Preview)
			}
		}
	}
}
