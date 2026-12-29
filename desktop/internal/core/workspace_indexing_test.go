package core

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func initIndexingGitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "init", "--quiet")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, out)
	}
	return root
}

func indexingSearchContains(matches []WorkspaceSearchMatch, want string) bool {
	for _, m := range matches {
		if m.Path == want {
			return true
		}
	}
	return false
}

func TestRefreshIndexingRevalidatesGitRulesAndPreservesLease(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	root := initIndexingGitRepo(t)
	excluded := filepath.Join(root, "ignored", "deep", "Excluded.txt")
	if err := os.MkdirAll(filepath.Dir(excluded), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(excluded, []byte("needle_core_refresh_indexing\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	client := NewClient()
	policy := IndexingPolicy{
		ManualExcludedDirectories: []string{},
		IncludedDirectories:       []string{},
		GitIgnoreEnabled:          true,
	}
	initial, err := client.ConfigureIndexing(ctx, root, "owner-1", policy, false)
	if err != nil {
		t.Fatalf("ConfigureIndexing: %v", err)
	}
	defer func() {
		releaseCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		_, _ = client.ReleaseIndexing(releaseCtx, root, "owner-1", initial.Revision)
	}()

	matches, err := client.SearchWorkspace(ctx, WorkspaceSearchRequest{Root: root, Query: "needle_core_refresh_indexing", MaxResults: 10})
	if err != nil || !indexingSearchContains(matches, "ignored/deep/Excluded.txt") {
		t.Fatalf("before .gitignore: matches=%+v err=%v", matches, err)
	}

	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("ignored/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	refreshed, err := client.RefreshIndexing(ctx, root, "owner-1", initial.Revision)
	if err != nil {
		t.Fatalf("RefreshIndexing (.gitignore added): %v", err)
	}
	if refreshed.Revision != initial.Revision {
		t.Fatalf("RefreshIndexing changed release token: got %d, want %d", refreshed.Revision, initial.Revision)
	}
	matches, err = client.SearchWorkspace(ctx, WorkspaceSearchRequest{Root: root, Query: "needle_core_refresh_indexing", MaxResults: 10})
	if err != nil || indexingSearchContains(matches, "ignored/deep/Excluded.txt") {
		t.Fatalf("after .gitignore added: matches=%+v err=%v", matches, err)
	}

	if err := os.WriteFile(filepath.Join(root, ".gitignore"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	refreshed, err = client.RefreshIndexing(ctx, root, "owner-1", initial.Revision)
	if err != nil || refreshed.Revision != initial.Revision {
		t.Fatalf("RefreshIndexing (.gitignore cleared): status=%+v err=%v", refreshed, err)
	}
	matches, err = client.SearchWorkspace(ctx, WorkspaceSearchRequest{Root: root, Query: "needle_core_refresh_indexing", MaxResults: 10})
	if err != nil || !indexingSearchContains(matches, "ignored/deep/Excluded.txt") {
		t.Fatalf("after .gitignore cleared: matches=%+v err=%v", matches, err)
	}

	excludePath := filepath.Join(root, ".git", "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(excludePath, []byte("ignored/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	refreshed, err = client.RefreshIndexing(ctx, root, "owner-1", initial.Revision)
	if err != nil || refreshed.Revision != initial.Revision {
		t.Fatalf("RefreshIndexing (info/exclude updated): status=%+v err=%v", refreshed, err)
	}
	matches, err = client.SearchWorkspace(ctx, WorkspaceSearchRequest{Root: root, Query: "needle_core_refresh_indexing", MaxResults: 10})
	if err != nil || indexingSearchContains(matches, "ignored/deep/Excluded.txt") {
		t.Fatalf("after info/exclude updated: matches=%+v err=%v", matches, err)
	}
}

func TestRefreshIndexingPreservesMultipleOwnersAndRejectsClosedLeases(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	root := initIndexingGitRepo(t)
	client := NewClient()
	policy := IndexingPolicy{
		ManualExcludedDirectories: []string{},
		IncludedDirectories:       []string{},
		GitIgnoreEnabled:          true,
	}

	first, err := client.ConfigureIndexing(ctx, root, "owner-1", policy, false)
	if err != nil {
		t.Fatalf("ConfigureIndexing owner-1: %v", err)
	}
	owner1Released := false
	defer func() {
		releaseCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if !owner1Released {
			_, _ = client.ReleaseIndexing(releaseCtx, root, "owner-1", first.Revision)
		}
	}()
	second, err := client.ConfigureIndexing(ctx, root, "owner-2", policy, false)
	if err != nil {
		t.Fatalf("ConfigureIndexing owner-2: %v", err)
	}
	owner2Released := false
	defer func() {
		releaseCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if !owner2Released {
			_, _ = client.ReleaseIndexing(releaseCtx, root, "owner-2", second.Revision)
		}
	}()

	if status, err := client.RefreshIndexing(ctx, root, "owner-1", first.Revision); err != nil || status.Revision != first.Revision {
		t.Fatalf("RefreshIndexing owner-1: status=%+v err=%v", status, err)
	}
	if status, err := client.RefreshIndexing(ctx, root, "owner-2", second.Revision); err != nil || status.Revision != second.Revision {
		t.Fatalf("RefreshIndexing owner-2: status=%+v err=%v", status, err)
	}

	if released, err := client.ReleaseIndexing(ctx, root, "owner-1", first.Revision); err != nil || !released {
		t.Fatalf("ReleaseIndexing owner-1: released=%v err=%v", released, err)
	}
	owner1Released = true
	if _, err := client.RefreshIndexing(ctx, root, "owner-1", first.Revision); !isCoreCode(err, CodeCancelled) {
		t.Fatalf("RefreshIndexing closed owner-1: err=%v, want cancelled", err)
	}
	if released, err := client.ReleaseIndexing(ctx, root, "owner-2", second.Revision); err != nil || !released {
		t.Fatalf("ReleaseIndexing owner-2: released=%v err=%v", released, err)
	}
	owner2Released = true

	reopened, err := client.ConfigureIndexing(ctx, root, "owner-2", policy, false)
	if err != nil {
		t.Fatalf("ConfigureIndexing reopened owner-2: %v", err)
	}
	defer func() {
		releaseCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		_, _ = client.ReleaseIndexing(releaseCtx, root, "owner-2", reopened.Revision)
	}()
	if _, err := client.RefreshIndexing(ctx, root, "owner-1", first.Revision); !isCoreCode(err, CodeCancelled) {
		t.Fatalf("RefreshIndexing stale owner-1 after reopen: err=%v, want cancelled", err)
	}
	if status, err := client.RefreshIndexing(ctx, root, "owner-2", reopened.Revision); err != nil || status.Revision != reopened.Revision {
		t.Fatalf("RefreshIndexing reopened owner-2 after stale rejection: status=%+v err=%v", status, err)
	}
}

func TestRefreshIndexingRejectsMissingRoot(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	missing := filepath.Join(t.TempDir(), "does-not-exist")
	if _, err := NewClient().RefreshIndexing(ctx, missing, "owner-1", 1); err == nil {
		t.Fatal("expected RefreshIndexing on missing root to fail")
	}
}

func isCoreCode(err error, code ErrorCode) bool {
	var coreErr *Error
	return errors.As(err, &coreErr) && coreErr.Code == code
}
