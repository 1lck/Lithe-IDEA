package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestGitHooksDialogListToggleAndCustomPathReadOnly(t *testing.T) {
	dir := newTestRepository(t)
	hookPath := filepath.Join(dir, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(hookPath, []byte("#!/bin/sh\necho 'hook blocked' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	samplePath := filepath.Join(dir, ".git", "hooks", "pre-push.sample")
	if err := os.WriteFile(samplePath, []byte("#!/bin/sh\nexit 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openCommit(dir)
	s := &p.hooks

	h.app.openGitHooks(p, surfacePalette)
	h.await("hooks loaded", func() bool { return s.hasSnap && !s.loading })
	if s.loadErr != "" {
		t.Fatalf("unexpected loadErr: %s", s.loadErr)
	}
	if !s.snapshot.Editable || s.snapshot.Source != core.GitHooksSourceDefault {
		t.Fatalf("unexpected snapshot provenance: %+v", s.snapshot)
	}

	var preCommit core.GitHook
	var found bool
	for _, hook := range s.snapshot.Hooks {
		if hook.Name == "pre-commit" {
			preCommit = hook
			found = true
		}
	}
	if !found || !preCommit.Enabled || !preCommit.Toggleable {
		t.Fatalf("expected active toggleable pre-commit hook, got %+v", s.snapshot.Hooks)
	}

	h.app.toggleGitHook(p, preCommit, false)
	h.await("hook disabled", func() bool { return s.toggling == "" })
	if s.toggleErr != "" {
		t.Fatalf("unexpected toggleErr: %s", s.toggleErr)
	}
	for _, hook := range s.snapshot.Hooks {
		if hook.Name == "pre-commit" && hook.Enabled {
			t.Fatalf("expected pre-commit to be disabled after toggle, got %+v", hook)
		}
	}

	// Switch repository to custom core.hooksPath and confirm read-only protection.
	huskyDir := filepath.Join(dir, ".husky")
	if err := os.MkdirAll(huskyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(huskyDir, "pre-commit"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "config", "core.hooksPath", ".husky")
	h.app.loadGitHooks(p)
	h.await("custom hooksPath loaded", func() bool { return !s.loading && !s.snapshot.Editable })
	if s.snapshot.ReadOnlyReason != "customHooksPath" || s.snapshot.ConfiguredPath != ".husky" {
		t.Fatalf("expected customHooksPath read-only snapshot, got %+v", s.snapshot)
	}
	if len(s.snapshot.Hooks) != 1 || s.snapshot.Hooks[0].Toggleable {
		t.Fatalf("expected single read-only hook, got %+v", s.snapshot.Hooks)
	}

	// A deferred switch callback must not act on a previous snapshot.
	h.app.toggleGitHook(p, preCommit, false)
	if s.toggling != "" {
		t.Fatal("stale hook started a write after a read-only refresh")
	}

	h.app.closeGitHooks(p)
	if s.open {
		t.Fatal("expected hooks dialog to be closed")
	}
}

func TestCommitNoVerifyBypassesFailingHookAndResetsAfterCommit(t *testing.T) {
	dir := newTestRepository(t)
	hookPath := filepath.Join(dir, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(hookPath, []byte("#!/bin/sh\necho 'pre-commit denied' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openCommit(dir)
	if err := os.WriteFile(filepath.Join(dir, "changed.txt"), []byte("bypass me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "changed.txt")

	h.app.post(func(a *App) {
		p.commit.messageField.SetText("feat: bypass failing pre-commit hook")
		p.commit.noVerify = true
		a.startCommitIn(p, p.projectCommit(), false, surfaceButton)
	})
	h.awaitWithin(gitTimeout, "no-verify commit succeeded and reset flag", func() bool {
		return !p.commit.busy && !p.commit.checking &&
			gitRun(t, dir, "log", "-1", "--format=%s") == "feat: bypass failing pre-commit hook"
	})
	if p.commit.noVerify {
		t.Fatal("expected commit.noVerify to reset to false after successful commit")
	}
}

func TestCommitViewOutputOpensGitConsoleInSharedDockZone(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openCommit(dir)

	h.app.post(func(a *App) {
		a.reduceChrome(core.MoveChrome(itemGit, core.ZoneLeftTop, ""))
		a.reduceChrome(core.SetChromeOpen(itemGit, false))
		a.reduceChrome(core.SetChromeOpen(itemCommit, true))
		a.layout.gitTab = gitTabLog
		p.commit.attempt = &core.WorkspaceCommitSession{
			OrderedIDs: []string{commitRepositoryID},
			Results: map[string]core.WorkspaceCommitResult{
				commitRepositoryID: {Status: core.CommitFailed, Detail: "pre-commit blocked"},
			},
			Succeeded: false,
		}
	})
	h.redraw()
	if got := h.app.chrome.zoneOf(catalogIndex[itemGit]); got != h.app.chrome.zoneOf(catalogIndex[itemCommit]) {
		t.Fatalf("expected Git (%v) and Commit (%v) to share a dock zone", got, h.app.chrome.zoneOf(catalogIndex[itemCommit]))
	}
	if h.app.chrome.isOpen(catalogIndex[itemGit]) {
		t.Fatal("expected Git tool window to start closed")
	}

	h.clickNamed(i18n.Shared(h.app.language(), "desktop.commit.viewOutput"))
	if h.app.layout.gitTab != gitTabConsole || !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		t.Fatalf("after View Output: gitTab=%d, gitOpen=%v; want Console open", h.app.layout.gitTab, h.app.chrome.isOpen(catalogIndex[itemGit]))
	}
}
