package workbench

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// startHeldRun starts an operation that ends when its gate is released or it is cancelled.
func startHeldRun(t *testing.T, h *harness, p *project, root, operation, label string) (*syncRun, *blockingGate) {
	t.Helper()
	gate := newBlockingGate(t)
	run := h.app.runSyncAt(p, root, operation, label, nil, func(ctx context.Context, _ Kernel, _ string) (func(*App), error) {
		return nil, gate.SignalAndWait(ctx)
	})
	if run == nil {
		t.Fatalf("%s %q did not start", operation, label)
	}
	gate.AwaitStarted(t, label)
	return run, gate
}

// Operations run side by side: each is cancelled alone, and the same request is not started twice.
func TestSyncOperationsRunSideBySide(t *testing.T) {
	h, p, _, dir := newSyncDialogsHarness(t)
	s := &p.log.sync
	push, pushGate := startHeldRun(t, h, p, dir, "git_push", "Pushing main")
	update, _ := startHeldRun(t, h, p, dir, "git_update_branch", "Updating main")
	if len(s.runs) != 2 {
		t.Fatalf("%d operations run, want 2", len(s.runs))
	}
	again := h.app.runSyncAt(p, dir, "git_push", "Pushing main", nil, func(context.Context, Kernel, string) (func(*App), error) {
		t.Error("the same push ran twice")
		return nil, nil
	})
	if again != nil || len(s.runs) != 2 {
		t.Fatal("the same push started twice")
	}

	h.app.cancelSync(p, update)
	h.await("the cancelled update", func() bool { return s.find(dir, "git_update_branch", "Updating main") == nil })
	if s.last(dir, "git_push") != push {
		t.Fatal("cancelling the update ended the push")
	}
	pushGate.Release()
	h.await("the push", func() bool { return !s.active() })
}

// Reads answer while a push and a fetch are held, and only the push counts as writing files.
func TestGitReadsDoNotWaitForSyncOperations(t *testing.T) {
	h, p, _, dir := newSyncDialogsHarness(t)
	s := &p.log.sync
	_, fetchGate := startHeldRun(t, h, p, dir, "git_fetch", "Fetching")
	if p.docs.hostWrites.running != 0 {
		t.Fatal("a fetch, which changes no file, counts as writing files")
	}
	_, pushGate := startHeldRun(t, h, p, dir, "git_push", "Pushing main")

	gitRun(t, dir, "commit", "--allow-empty", "-m", "made during the push")
	h.app.loadLog(p)
	h.await("the log read during the push", func() bool {
		return !p.log.loading && len(p.log.commits) > 0 && p.log.commits[0].Subject == "made during the push"
	})
	if !h.app.gitPatchExportable(p) {
		t.Fatal("exporting a patch waits for the push")
	}
	if len(s.runs) != 2 {
		t.Fatalf("%d operations run after the reads, want both still held", len(s.runs))
	}
	fetchGate.Release()
	pushGate.Release()
	h.await("both operations", func() bool { return !s.active() })
}

// A question an operation ends with waits for the dialog the user is filling in.
func TestSyncQuestionWaitsForTheOpenDialog(t *testing.T) {
	h, p, _, dir := newSyncDialogsHarness(t)
	s := &p.log.sync
	h.app.openFetchOptions(p)
	h.await("the fetch dialog", func() bool { return s.dialog == syncDialogFetch && !s.settingsLoading })
	s.ask(func() {
		s.dialog, s.root, s.branch = syncDialogDiverged, dir, "main"
		s.preflight = core.GitPullPreflight{Upstream: "origin/main", Ahead: 1, Behind: 1, Diverged: true}
	})
	if s.dialog != syncDialogFetch {
		t.Fatal("the question replaced the open dialog")
	}
	s.closeDialog()
	if s.dialog != syncDialogDiverged {
		t.Fatal("the question was lost when the dialog closed")
	}
	s.closeDialog()
	if s.dialog != syncDialogNone {
		t.Fatal("the question came back after it was closed")
	}
}
