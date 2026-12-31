package core

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

// rejectedPush commits name in mine, lets other publish a commit first and pushes mine's
// review, which the remote refuses because it lacks other's commit.
func rejectedPush(t *testing.T, client *Client, mine, other, name, contents string) error {
	t.Helper()
	ctx := testContext(t)
	writeFile(t, filepath.Join(mine, name), contents)
	runGit(t, mine, "add", name)
	runGit(t, mine, "commit", "-m", "mine")
	preview, err := client.GitPushPreviewOf(ctx, mine, GitReference{}, GitPushTagsNone, "")
	if err != nil {
		t.Fatalf("GitPushPreviewOf() error: %v", err)
	}
	publish(t, other, "theirs.txt")
	return client.GitPush(ctx, mine, preview, GitPushTagsNone, "", false, false)
}

func TestGitPushRejectionIsClassifiedAndMergedBeforePushingAgain(t *testing.T) {
	bare, mine, other := remoteWithClones(t)
	client := NewClient()
	ctx := testContext(t)

	err := rejectedPush(t, client, mine, other, "mine.txt", "mine\n")
	rejection, ok := PushRejectionOf(err)
	var kernel *Error
	if !ok || rejection.Reason != GitPushRejectedFetchFirst || !rejection.Updatable || !errors.As(err, &kernel) || kernel.Code != CodeGitPushRejected {
		t.Fatalf("GitPush() = %v (%+v), want an updatable fetchFirst git_push_rejected error", err, rejection)
	}

	preflight, err := client.GitPullPreflight(ctx, mine)
	if err != nil {
		t.Fatalf("GitPullPreflight() error: %v", err)
	}
	// The branch configures no strategy: Core's null must reach the plan as null, not "".
	plan, err := client.GitPushUpdatePlanOf(ctx, preflight, true, false, false)
	if err != nil || !plan.Ask || plan.DefaultStrategy != GitPullMerge || !slices.Equal(plan.Strategies, []GitPullStrategy{GitPullMerge, GitPullRebase}) || plan.AutoStash {
		t.Fatalf("GitPushUpdatePlanOf() = %+v, %v; want to ask merge or rebase with merge preselected", plan, err)
	}
	if plan, err := client.GitPushUpdatePlanOf(ctx, preflight, true, true, true); err != nil || plan.Ask || plan.DefaultStrategy != GitPullMerge {
		t.Fatalf("automatic GitPushUpdatePlanOf() keeping local commits = %+v, %v; want to merge at once", plan, err)
	}
	if plan, err := client.GitPushUpdatePlanOf(ctx, preflight, false, false, true); err != nil || !plan.Blocked {
		t.Fatalf("GitPushUpdatePlanOf() of a branch not checked out = %+v, %v; want it blocked", plan, err)
	}

	result, err := client.GitPushUpdate(ctx, mine, GitPushUpdateRequest{Branch: "main", Strategy: GitPullMerge, Tags: GitPushTagsNone})
	if err != nil || result.Conflicts {
		t.Fatalf("GitPushUpdate() = %+v, %v; want the merge pushed", result, err)
	}
	if got := runGit(t, bare, "log", "-1", "--format=%s", "main"); got != "Merge remote-tracking branch 'origin/main'" {
		t.Fatalf("remote tip = %q, want the merge commit", got)
	}
}

func TestGitDefaultPullStrategyReadsAnUnconfiguredPreflight(t *testing.T) {
	_, mine, _ := remoteWithClones(t)
	client := NewClient()
	ctx := testContext(t)
	preflight, err := client.GitPullPreflight(ctx, mine)
	if err != nil {
		t.Fatalf("GitPullPreflight() error: %v", err)
	}
	if strategy, err := client.GitDefaultPullStrategy(ctx, preflight, true); err != nil || strategy != GitPullFastForward {
		t.Fatalf("GitDefaultPullStrategy() = %q, %v; want ffOnly", strategy, err)
	}
}

func TestGitPushUpdateReportsConflictsWithoutPushing(t *testing.T) {
	bare, mine, other := remoteWithClones(t)
	client := NewClient()
	ctx := testContext(t)
	// Both sides add theirs.txt with different contents, so the rebase stops on it.
	if _, ok := PushRejectionOf(rejectedPush(t, client, mine, other, "theirs.txt", "mine\n")); !ok {
		t.Fatal("GitPush() was not rejected")
	}
	remoteTip := runGit(t, bare, "rev-parse", "main")

	result, err := client.GitPushUpdate(ctx, mine, GitPushUpdateRequest{Branch: "main", Strategy: GitPullRebase, Tags: GitPushTagsNone})
	if err != nil || !result.Conflicts || result.Operation.Kind != "rebase" || !slices.Equal(result.Operation.ConflictedPaths, []string{"theirs.txt"}) {
		t.Fatalf("GitPushUpdate() = %+v, %v; want a rebase stopped on theirs.txt", result, err)
	}
	if got := runGit(t, bare, "rev-parse", "main"); got != remoteTip {
		t.Fatalf("remote moved to %s during a conflicted update, want %s", got, remoteTip)
	}
}

// Git can finish the merge and then fail to restore the uncommitted changes it stashed. The
// result says the paths are still unmerged, names the stash entry Git kept, and nothing is pushed.
func TestGitPushUpdateReportsChangesTheAutostashCouldNotRestore(t *testing.T) {
	bare, mine, other := remoteWithClones(t)
	client := NewClient()
	ctx := testContext(t)
	writeFile(t, filepath.Join(other, "base.txt"), "theirs\n")
	runGit(t, other, "commit", "-am", "theirs base")
	if _, ok := PushRejectionOf(rejectedPush(t, client, mine, other, "mine.txt", "mine\n")); !ok {
		t.Fatal("GitPush() was not rejected")
	}
	writeFile(t, filepath.Join(mine, "base.txt"), "uncommitted\n")
	remoteTip := runGit(t, bare, "rev-parse", "main")

	result, err := client.GitPushUpdate(ctx, mine, GitPushUpdateRequest{Branch: "main", Strategy: GitPullMerge, AutoStash: true, Tags: GitPushTagsNone})
	if err != nil || result.Conflicts || !result.Unresolved || result.StashReference != "stash@{0}" || !slices.Equal(result.Operation.ConflictedPaths, []string{"base.txt"}) {
		t.Fatalf("GitPushUpdate() = %+v, %v; want base.txt unmerged with the changes kept in stash@{0}", result, err)
	}
	if got := runGit(t, bare, "rev-parse", "main"); got != remoteTip {
		t.Fatalf("remote moved to %s while paths were unmerged, want %s", got, remoteTip)
	}
}
