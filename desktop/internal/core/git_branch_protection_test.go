package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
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

	if !payloadOnlyCommands["git.branchProtectionCheck"] {
		t.Fatal("git.branchProtectionCheck must be in payloadOnlyCommands")
	}
	if !gitConsoleUnrecorded["git.branchProtectionCheck"] {
		t.Fatal("git.branchProtectionCheck must be in gitConsoleUnrecorded")
	}

	client, ctx := NewClient(), testContext(t)

	// Empty request returns Core's built-in defaults in EffectiveRules.
	emptyRes, err := client.GitBranchProtectionCheck(ctx, BranchProtectionCheckRequest{})
	if err != nil {
		t.Fatalf("GitBranchProtectionCheck({}) error = %v", err)
	}
	wantDefaults := []BranchProtectionRule{
		{Pattern: "main", BlockForcePush: true, BlockDelete: true, Source: BranchProtectionSourceLocal},
		{Pattern: "master", BlockForcePush: true, BlockDelete: true, Source: BranchProtectionSourceLocal},
	}
	if !reflect.DeepEqual(emptyRes.EffectiveRules, wantDefaults) {
		t.Fatalf("EffectiveRules for {} = %+v, want %+v", emptyRes.EffectiveRules, wantDefaults)
	}
	if emptyRes.InputIssue != "" {
		t.Fatalf("InputIssue for {} = %q, want empty", emptyRes.InputIssue)
	}

	// Explicit empty global list disables protection.
	emptyRules := []BranchProtectionRule{}
	clearedRes, err := client.GitBranchProtectionCheck(ctx, BranchProtectionCheckRequest{
		Rules: &emptyRules,
	})
	if err != nil {
		t.Fatalf("GitBranchProtectionCheck(empty rules) error = %v", err)
	}
	if len(clearedRes.EffectiveRules) != 0 {
		t.Fatalf("EffectiveRules for [] = %+v, want empty", clearedRes.EffectiveRules)
	}

	// RepositoryRules replaces Rules/defaults, and explicit empty RepositoryRules clears protection.
	customGlobal := []BranchProtectionRule{{Pattern: "develop", BlockForcePush: true, Source: BranchProtectionSourceLocal}}
	customRepo := []BranchProtectionRule{{Pattern: "release/*", BlockDirectPush: true, Source: BranchProtectionSourceLocal}}
	repoRes, err := client.GitBranchProtectionCheck(ctx, BranchProtectionCheckRequest{
		Rules:           &customGlobal,
		RepositoryRules: &customRepo,
	})
	if err != nil {
		t.Fatalf("GitBranchProtectionCheck(repo override) error = %v", err)
	}
	if !reflect.DeepEqual(repoRes.EffectiveRules, customRepo) {
		t.Fatalf("EffectiveRules with repo override = %+v, want %+v", repoRes.EffectiveRules, customRepo)
	}
	clearedRepoRes, err := client.GitBranchProtectionCheck(ctx, BranchProtectionCheckRequest{
		Rules:           &customGlobal,
		RepositoryRules: &emptyRules,
	})
	if err != nil {
		t.Fatalf("GitBranchProtectionCheck(empty repo override) error = %v", err)
	}
	if len(clearedRepoRes.EffectiveRules) != 0 {
		t.Fatalf("EffectiveRules with empty repo override = %+v, want empty", clearedRepoRes.EffectiveRules)
	}

	for _, gc := range fixture.GlobCases {
		rules := []BranchProtectionRule{{Pattern: gc.Pattern, BlockForcePush: true}}
		candidates := append(append([]string(nil), gc.Matches...), gc.NonMatches...)
		res, err := client.GitBranchProtectionCheck(ctx, BranchProtectionCheckRequest{
			Rules:    &rules,
			Branches: candidates,
		})
		if err != nil {
			t.Fatalf("%s: GitBranchProtectionCheck() error = %v", gc.Name, err)
		}
		if len(res.Evaluations) != len(candidates) {
			t.Fatalf("%s: len(evals) = %d, want %d", gc.Name, len(res.Evaluations), len(candidates))
		}
		for i, wantMatch := range gc.Matches {
			if !res.Evaluations[i].BlockForcePush || len(res.Evaluations[i].MatchedRules) != 1 {
				t.Errorf("%s match %q: got %+v", gc.Name, wantMatch, res.Evaluations[i])
			}
		}
		for i, nonMatch := range gc.NonMatches {
			eval := res.Evaluations[len(gc.Matches)+i]
			if eval.BlockForcePush || len(eval.MatchedRules) != 0 {
				t.Errorf("%s non-match %q: got %+v", gc.Name, nonMatch, eval)
			}
		}
	}

	for _, ec := range fixture.EvaluationCases {
		rules := ec.Rules
		res, err := client.GitBranchProtectionCheck(ctx, BranchProtectionCheckRequest{
			Rules:    &rules,
			Branches: []string{ec.Branch},
		})
		if err != nil {
			t.Fatalf("%s: GitBranchProtectionCheck() error = %v", ec.Name, err)
		}
		if len(res.Evaluations) != 1 {
			t.Fatalf("%s: len(evals) = %d, want 1", ec.Name, len(res.Evaluations))
		}
		if ec.Expected == nil {
			got := res.Evaluations[0]
			if got.BlockForcePush || got.BlockDelete || got.BlockDirectPush || len(got.MatchedRules) != 0 {
				t.Errorf("%s: got %+v, want unmatched evaluation", ec.Name, got)
			}
		} else if !reflect.DeepEqual(res.Evaluations[0], *ec.Expected) {
			t.Errorf("%s: got %+v, want %+v", ec.Name, res.Evaluations[0], *ec.Expected)
		}
	}

	for _, ip := range fixture.InvalidPatterns {
		// Invalid stored rule returns invalid_request.
		rules := []BranchProtectionRule{{Pattern: ip.Pattern, BlockForcePush: true}}
		_, err := client.GitBranchProtectionCheck(ctx, BranchProtectionCheckRequest{
			Rules:    &rules,
			Branches: []string{"main"},
		})
		requireCode(t, err, CodeInvalidRequest)

		// Invalid candidatePattern returns inputIssue without altering EffectiveRules.
		pat := ip.Pattern
		candRes, err := client.GitBranchProtectionCheck(ctx, BranchProtectionCheckRequest{
			CandidatePattern: &pat,
		})
		if err != nil {
			t.Fatalf("%s: candidatePattern check error = %v", ip.Name, err)
		}
		if candRes.InputIssue == "" {
			t.Errorf("%s: expected non-empty InputIssue for candidatePattern %q", ip.Name, ip.Pattern)
		}
		if !reflect.DeepEqual(candRes.EffectiveRules, wantDefaults) {
			t.Errorf("%s: candidatePattern mutated EffectiveRules: %+v", ip.Name, candRes.EffectiveRules)
		}
	}

	// Verify all five InputIssue values explicitly, plus editing existing pattern at limit (256).
	issueCases := []struct {
		name    string
		pattern string
		want    BranchProtectionPatternIssue
	}{
		{"empty", "", BranchProtectionIssueEmpty},
		{"tooLong", strings.Repeat("a", 257), BranchProtectionIssueTooLong},
		{"whitespace", "main branch", BranchProtectionIssueWhitespace},
		{"slashes", "/main", BranchProtectionIssueSlashes},
	}
	for _, tc := range issueCases {
		pat := tc.pattern
		res, err := client.GitBranchProtectionCheck(ctx, BranchProtectionCheckRequest{
			CandidatePattern: &pat,
		})
		if err != nil {
			t.Fatalf("%s: error = %v", tc.name, err)
		}
		if res.InputIssue != tc.want {
			t.Fatalf("%s: InputIssue = %q, want %q", tc.name, res.InputIssue, tc.want)
		}
		if !reflect.DeepEqual(res.EffectiveRules, wantDefaults) {
			t.Fatalf("%s: EffectiveRules modified = %+v", tc.name, res.EffectiveRules)
		}
	}

	atLimit := make([]BranchProtectionRule, 256)
	for i := range atLimit {
		atLimit[i] = BranchProtectionRule{Pattern: fmt.Sprintf("branch-%d", i), BlockForcePush: true, Source: BranchProtectionSourceLocal}
	}
	newPat := "branch-new"
	tooManyRes, err := client.GitBranchProtectionCheck(ctx, BranchProtectionCheckRequest{
		Rules:            &atLimit,
		CandidatePattern: &newPat,
	})
	if err != nil {
		t.Fatalf("candidate at limit error = %v", err)
	}
	if tooManyRes.InputIssue != BranchProtectionIssueTooMany {
		t.Fatalf("InputIssue at limit for new pattern = %q, want %q", tooManyRes.InputIssue, BranchProtectionIssueTooMany)
	}
	if !reflect.DeepEqual(tooManyRes.EffectiveRules, atLimit) {
		t.Fatalf("EffectiveRules modified at limit")
	}

	existingPat := "branch-2"
	editRes, err := client.GitBranchProtectionCheck(ctx, BranchProtectionCheckRequest{
		Rules:            &atLimit,
		CandidatePattern: &existingPat,
	})
	if err != nil {
		t.Fatalf("editing existing pattern at limit error = %v", err)
	}
	if editRes.InputIssue != "" {
		t.Fatalf("InputIssue when editing existing pattern at limit = %q, want empty", editRes.InputIssue)
	}
	if !reflect.DeepEqual(editRes.EffectiveRules, atLimit) {
		t.Fatalf("EffectiveRules modified when editing existing pattern")
	}
}

func TestBranchProtectionRequestJSONAndContextCloneSafety(t *testing.T) {
	// Empty request marshals as {} (uses Core defaults).
	raw, err := json.Marshal(BranchProtectionCheckRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "{}" {
		t.Fatalf("BranchProtectionCheckRequest{} JSON = %s, want {}", raw)
	}

	// Non-nil pointers wrapping nil slices serialize as [], never JSON null.
	var nilSlice []BranchProtectionRule
	clonedRules := cloneBranchProtectionRulePtr(&nilSlice)
	clonedRepo := cloneBranchProtectionRulePtr(&nilSlice)
	if clonedRules == nil || *clonedRules == nil || clonedRepo == nil || *clonedRepo == nil {
		t.Fatalf("cloneBranchProtectionRulePtr(&nilSlice) must return non-nil pointer to non-nil empty slice")
	}
	raw, err = json.Marshal(BranchProtectionCheckRequest{
		Rules:           clonedRules,
		RepositoryRules: clonedRepo,
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"rules":[],"repositoryRules":[]}` {
		t.Fatalf("cleared request JSON = %s, want {\"rules\":[],\"repositoryRules\":[]}", raw)
	}

	// CandidatePattern pointing to "" MUST marshal as "" (not omitted).
	empty := ""
	raw, err = json.Marshal(BranchProtectionCheckRequest{
		CandidatePattern: cloneStringPtr(&empty),
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"candidatePattern":""}` {
		t.Fatalf("empty candidatePattern JSON = %s, want {\"candidatePattern\":\"\"}", raw)
	}

	// Deep-clone isolation for context helpers and per-repo non-nil empty slices.
	src := []BranchProtectionRule{{Pattern: "main", BlockForcePush: true}}
	ctx := WithBranchProtectionRules(t.Context(), src)
	src[0].Pattern = "mutated"
	gotRules, ok := branchProtectionRulesOf(ctx)
	if !ok || len(gotRules) != 1 || gotRules[0].Pattern != "main" || gotRules[0].Source != BranchProtectionSourceLocal {
		t.Fatalf("branchProtectionRulesOf() = %+v, ok=%v", gotRules, ok)
	}
	gotRules[0].Pattern = "mutated-again"
	gotAgain, _ := branchProtectionRulesOf(ctx)
	if gotAgain[0].Pattern != "main" {
		t.Fatalf("context rules mutated by caller: %+v", gotAgain)
	}

	wsCtx := WithWorkspaceBranchProtectionRules(t.Context(), nil, map[string][]BranchProtectionRule{
		"repoA": nil,
		"repoB": {},
	})
	_, perRepo, ok := workspaceBranchProtectionRulesOf(wsCtx)
	if !ok {
		t.Fatal("workspaceBranchProtectionRulesOf() returned ok=false")
	}
	wsJSON, err := json.Marshal(workspacePushPreviewRequest{
		Repositories:                    []WorkspaceCommitRepository{},
		RepositoryBranchProtectionRules: perRepo,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wsJSON), `"repoA":[]`) || !strings.Contains(string(wsJSON), `"repoB":[]`) {
		t.Fatalf("workspace perRepo JSON = %s, want non-null [] for repoA and repoB", wsJSON)
	}
}

func branchProtectionClones(t *testing.T) (mine, other string) {
	t.Helper()
	bare, mine, other := remoteWithClones(t)
	// A detached Git maintenance process can still touch objects/pack
	// during TempDir cleanup. Keep housekeeping inside each test command.
	for _, repo := range []string{bare, mine, other} {
		runGit(t, repo, "config", "--local", "maintenance.detach", "false")
		runGit(t, repo, "config", "--local", "gc.autoDetach", "false")
	}
	return mine, other
}

func TestGitBranchProtectionPushAndPushUpdateGates(t *testing.T) {
	mine, other := branchProtectionClones(t)
	client, baseCtx := NewClient(), testContext(t)

	// Make a local commit ahead of origin/main.
	writeFile(t, filepath.Join(mine, "local.txt"), "local\n")
	runGit(t, mine, "add", "local.txt")
	runGit(t, mine, "commit", "-m", "local ahead")

	// Resolve Core's default rules and pass EffectiveRules into preview/write.
	defaultRes, err := client.GitBranchProtectionCheck(baseCtx, BranchProtectionCheckRequest{})
	if err != nil {
		t.Fatalf("GitBranchProtectionCheck({}) error = %v", err)
	}
	defaultCtx := WithBranchProtectionRules(baseCtx, defaultRes.EffectiveRules)
	preview, err := client.GitPushPreviewOf(defaultCtx, mine, GitReference{}, GitPushTagsNone, "")
	if err != nil {
		t.Fatalf("GitPushPreviewOf() error = %v", err)
	}
	if preview.BranchProtection == nil || !preview.BranchProtection.BlockForcePush || !preview.BranchProtection.BlockDelete || preview.BranchProtection.BlockDirectPush {
		t.Fatalf("preview.BranchProtection = %+v, want force+delete blocked and direct allowed", preview.BranchProtection)
	}

	err = client.GitPush(defaultCtx, mine, preview, GitPushTagsNone, "", true, false)
	requireCode(t, err, CodeGitBranchProtected)
	v, ok := BranchProtectionOf(err)
	if !ok || v.Branch != "main" || v.Action != BranchProtectionActionForcePush || len(v.MatchedRules) != 1 || v.MatchedRules[0].Pattern != "main" {
		t.Fatalf("BranchProtectionOf(forcePush) = %+v, %v", v, ok)
	}

	// Empty resolved rules leave preview.BranchProtection nil.
	clearedCtx := WithBranchProtectionRules(baseCtx, []BranchProtectionRule{})
	clearedPreview, err := client.GitPushPreviewOf(clearedCtx, mine, GitReference{}, GitPushTagsNone, "")
	if err != nil {
		t.Fatalf("GitPushPreviewOf(cleared) error = %v", err)
	}
	if clearedPreview.BranchProtection != nil {
		t.Fatalf("clearedPreview.BranchProtection = %+v, want nil", clearedPreview.BranchProtection)
	}

	// Direct push blocked rule blocks both GitPush and GitPushUpdate.
	directBlocked := []BranchProtectionRule{{Pattern: "main", BlockDirectPush: true, Source: BranchProtectionSourceLocal}}
	directCtx := WithBranchProtectionRules(baseCtx, directBlocked)
	err = client.GitPush(directCtx, mine, preview, GitPushTagsNone, "", false, false)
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

	// Ordinary direct push succeeds with Core default rules (BlockDirectPush == false).
	runGit(t, mine, "pull", "--no-rebase", "--no-edit", "origin", "main")
	preview, err = client.GitPushPreviewOf(defaultCtx, mine, GitReference{}, GitPushTagsNone, "")
	if err != nil {
		t.Fatalf("GitPushPreviewOf() after pull error = %v", err)
	}
	if err := client.GitPush(defaultCtx, mine, preview, GitPushTagsNone, "", false, false); err != nil {
		t.Fatalf("direct GitPush() under default rules failed: %v", err)
	}

	// publishBranch is also blocked when BlockDirectPush is true.
	runGit(t, mine, "switch", "-c", "release/1.0")
	writeFile(t, filepath.Join(mine, "rel.txt"), "rel\n")
	runGit(t, mine, "add", "rel.txt")
	runGit(t, mine, "commit", "-m", "release")
	releaseRules := []BranchProtectionRule{{Pattern: "release/*", BlockDirectPush: true}}
	releaseCtx := WithBranchProtectionRules(baseCtx, releaseRules)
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
	mine, other := branchProtectionClones(t)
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
	repoA, _ := branchProtectionClones(t)
	repoB, _ := branchProtectionClones(t)
	client, baseCtx := NewClient(), testContext(t)

	writeFile(t, filepath.Join(repoA, "a.txt"), "a\n")
	runGit(t, repoA, "add", "a.txt")
	runGit(t, repoA, "commit", "-m", "a")
	writeFile(t, filepath.Join(repoB, "b.txt"), "b\n")
	runGit(t, repoB, "add", "b.txt")
	runGit(t, repoB, "commit", "-m", "b")

	// Core default rules apply force+delete protection on main.
	defaultRes, err := client.GitBranchProtectionCheck(baseCtx, BranchProtectionCheckRequest{})
	if err != nil {
		t.Fatalf("GitBranchProtectionCheck({}) error = %v", err)
	}
	defaultRepos, err := client.WorkspacePushPreview(
		WithWorkspaceBranchProtectionRules(baseCtx, defaultRes.EffectiveRules, nil),
		[]WorkspaceCommitRepository{{ID: "repoA", Root: repoA}},
		GitPushTagsNone,
		nil,
	)
	if err != nil {
		t.Fatalf("WorkspacePushPreview(default) error = %v", err)
	}
	if len(defaultRepos) != 1 || defaultRepos[0].Preview == nil || defaultRepos[0].Preview.BranchProtection == nil || !defaultRepos[0].Preview.BranchProtection.BlockForcePush {
		t.Fatalf("WorkspacePushPreview(default) = %+v, want Core default force-push protection", defaultRepos)
	}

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
