package core

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func initHooksTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.name", "Hooks Test"},
		{"config", "user.email", "hooks@example.invalid"},
		{"config", "commit.gpgSign", "false"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

func TestGitHooksListToggleAndNoVerify(t *testing.T) {
	dir := initHooksTestRepo(t)
	ctx := context.Background()
	client := NewClient()

	hookPath := filepath.Join(dir, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(hookPath, []byte("#!/bin/sh\necho 'blocked by hook' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	snap, err := client.GitHooks(ctx, dir)
	if err != nil {
		t.Fatalf("GitHooks() error: %v", err)
	}
	if snap.Source != GitHooksSourceDefault || !snap.Editable {
		t.Fatalf("unexpected snapshot provenance: %+v", snap)
	}
	var found bool
	for _, h := range snap.Hooks {
		if h.Name == "pre-commit" {
			found = true
			if !h.Enabled || !h.Toggleable || !h.Standard || h.Status != GitHookStatusActive {
				t.Fatalf("unexpected pre-commit entry: %+v", h)
			}
		}
	}
	if !found {
		t.Fatalf("pre-commit not listed in %+v", snap.Hooks)
	}

	// Stage a file and verify WorkspaceCommitPrepare with NoVerify bypasses the failing hook.
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := client.GitStage(ctx, dir, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	prep, err := client.WorkspaceCommitPrepare(ctx, WorkspaceCommitRequest{
		Repositories: []WorkspaceCommitRepository{{ID: ".", Root: dir}},
		Message:      "bypass hook",
		NoVerify:     true,
	})
	if err != nil {
		t.Fatalf("WorkspaceCommitPrepare(NoVerify) error: %v", err)
	}
	if !prep.Session.NoVerify {
		t.Fatalf("expected session.NoVerify = true")
	}
	sess := prep.Session
	for !sess.Finished {
		sess, err = client.WorkspaceCommitStep(ctx, sess)
		if err != nil {
			t.Fatalf("WorkspaceCommitStep() error: %v", err)
		}
	}
	if !sess.Succeeded {
		t.Fatalf("expected NoVerify commit to succeed, got %+v", sess.Results)
	}

	// Disable the hook and verify toggling round-trip.
	disabled, err := client.GitSetHookEnabled(ctx, dir, "pre-commit", false)
	if err != nil {
		t.Fatalf("GitSetHookEnabled(false) error: %v", err)
	}
	if disabled.Enabled {
		t.Fatalf("expected disabled hook, got %+v", disabled)
	}
	reenabled, err := client.GitSetHookEnabled(ctx, dir, "pre-commit", true)
	if err != nil {
		t.Fatalf("GitSetHookEnabled(true) error: %v", err)
	}
	if !reenabled.Enabled {
		t.Fatalf("expected re-enabled hook, got %+v", reenabled)
	}
}
