package core

import (
	"slices"
	"testing"
)

func executionField(t *testing.T, state GitExecutionState, key string) GitExecutionField {
	t.Helper()
	for _, field := range state.Fields {
		if field.Key == key {
			return field
		}
	}
	t.Fatalf("execution field %q missing", key)
	return GitExecutionField{}
}

func TestGitExecutionInspectConfigureConflictAndReset(t *testing.T) {
	requireGit(t)
	repo := newRepository(t)
	client, ctx := NewClient(), testContext(t)
	runGit(t, repo, "config", "--local", "--add", "fetch.prune", "yes")
	runGit(t, repo, "config", "--local", "--add", "fetch.prune", "false")
	before, err := client.GitExecutionInspect(ctx, repo, GitIdentityLocal)
	if err != nil {
		t.Fatal(err)
	}
	field := executionField(t, before, "fetch.prune")
	if !slices.Equal(field.ConfiguredValues, []string{"yes", "false"}) {
		t.Fatalf("raw baseline = %v, want both occurrences", field.ConfiguredValues)
	}
	if len(before.Fields) != 10 || before.FetchOptions == nil || before.ResolvedFetchBehavior == nil {
		t.Fatalf("incomplete execution snapshot: %+v", before)
	}
	value := "true"
	updated, err := client.GitExecutionConfigure(ctx, GitExecutionConfigureRequest{
		Root: repo, Scope: GitIdentityLocal, Key: field.Key, Value: &value, ExpectedValues: field.ConfiguredValues,
	})
	if err != nil || !slices.Equal(executionField(t, updated, field.Key).ConfiguredValues, []string{value}) {
		t.Fatalf("guarded replace = %+v, %v", updated, err)
	}
	runGit(t, repo, "config", "--local", field.Key, "false")
	_, err = client.GitExecutionConfigure(ctx, GitExecutionConfigureRequest{
		Root: repo, Scope: GitIdentityLocal, Key: field.Key, Value: &value, ExpectedValues: []string{"true"},
	})
	if !IsGitExecutionChanged(err) || runGit(t, repo, "config", "--local", "--get", field.Key) != "false" {
		t.Fatalf("stale save = %v, want conflict without overwrite", err)
	}
	updated, err = client.GitExecutionConfigure(ctx, GitExecutionConfigureRequest{
		Root: repo, Scope: GitIdentityLocal, Key: field.Key, ExpectedValues: []string{"false"},
	})
	if err != nil || len(executionField(t, updated, field.Key).ConfiguredValues) != 0 {
		t.Fatalf("reset = %+v, %v", updated, err)
	}

	// An omitted Go baseline still means "expect absent", never an unguarded edit.
	runGit(t, repo, "config", "--local", "push.default", "current")
	value = "simple"
	_, err = client.GitExecutionConfigure(ctx, GitExecutionConfigureRequest{
		Root: repo, Scope: GitIdentityLocal, Key: "push.default", Value: &value,
	})
	if !IsGitExecutionChanged(err) {
		t.Fatalf("nil baseline bypassed conflict guard: %v", err)
	}
}

func TestGitExecutionGlobalChoicesAndValidation(t *testing.T) {
	requireGit(t)
	repo := newRepository(t)
	client, ctx := NewClient(), testContext(t)
	state, err := client.GitExecutionInspect(ctx, repo, GitIdentityGlobal)
	if err != nil || state.Scope != GitIdentityGlobal || len(state.Fields) != 7 {
		t.Fatalf("global fields = %+v, %v", state, err)
	}
	for _, field := range state.Fields {
		if len(field.Key) >= 6 && field.Key[:6] == "lithe." {
			t.Fatalf("repository fetch preference exposed globally: %s", field.Key)
		}
	}
	value := "matching"
	state, err = client.GitExecutionConfigure(ctx, GitExecutionConfigureRequest{
		Root: repo, Scope: GitIdentityGlobal, Key: "push.default", Value: &value,
	})
	if err != nil || !slices.Equal(executionField(t, state, "push.default").ConfiguredValues, []string{value}) {
		t.Fatalf("global save = %+v, %v", state, err)
	}
	bad := "not-a-policy"
	_, err = client.GitExecutionConfigure(ctx, GitExecutionConfigureRequest{
		Root: repo, Scope: GitIdentityGlobal, Key: "push.default", Value: &bad, ExpectedValues: []string{value},
	})
	requireCode(t, err, CodeInvalidRequest)
	if IsGitExecutionChanged(err) {
		t.Fatalf("unsupported value mistaken for conflict: %v", err)
	}
	valid := "true"
	_, err = client.GitExecutionConfigure(WithProjectCodeAllowed(ctx, func() bool { return false }), GitExecutionConfigureRequest{
		Root: repo, Scope: GitIdentityLocal, Key: "fetch.prune", Value: &valid,
	})
	if !IsGitUntrustedWorkspace(err) {
		t.Fatalf("untrusted write = %v", err)
	}
}
