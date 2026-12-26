//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// TestVisualGitConflictsUntrackedAndPushBusyDisabledInputs captures paired
// idle and busy states for conflict resolution, untracked directory staging,
// repository push, and workspace push modals across dark zh-Hans and light en.
func TestVisualGitConflictsUntrackedAndPushBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, look := range visualDialogLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			captureGitConflictDialogPair(t, out, look)
			captureGitUntrackedDialogPair(t, out, look)
			captureGitPushDialogPair(t, out, look)
			captureGitWorkspacePushDialogPair(t, out, look)
		})
	}
}

func captureGitConflictDialogPair(t *testing.T, out string, look visualDialogLook) {
	t.Helper()
	root := t.TempDir()
	raw := "top\n<<<<<<< ours\nleft\n=======\nright\n>>>>>>> theirs\nbottom\n"
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	base, ours, theirs := "top\norig\nbottom\n", "top\nleft\nbottom\n", "top\nright\nbottom\n"
	kernel := &blockingConflictStageKernel{
		operationConflictKernel: &operationConflictKernel{
			testKernel: conflictTestKernel(root),
			operation:  core.GitOperation{Kind: "merge", ConflictedPaths: []string{"a.txt", "b.txt"}},
			markers:    []string{"a.txt", "b.txt"},
			versions: map[string]core.GitConflictVersions{
				"a.txt": {Base: strPtr(base), Ours: strPtr(ours), Theirs: strPtr(theirs)},
				"b.txt": {Base: strPtr(base), Ours: strPtr(ours), Theirs: strPtr(theirs)},
			},
		},
	}
	h, session := newVisualDialogHarness(t, kernel, look)
	h.app.settings.DisableAutoSave = true
	p := h.openCommit(root)
	h.await("conflict paths", func() bool { return len(p.gitHistory.operation.ConflictedPaths) == 2 })
	h.settleChain()

	lang := h.app.language()
	h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
	h.clickNamed("a.txt")
	h.await("a.txt clean merge loaded", func() bool {
		s := p.gitHistory.conflicts.selection
		d := p.docs.byPath(filepath.Join(root, "a.txt"))
		return s != nil && d != nil && s.merge.cleanActive() && s.merge.fresh(d) && s.merge.unresolvedCount() == 1
	})
	h.settleChain()

	h.clickNamed(i18n.Shared(lang, "desktop.gitMerge.acceptAllOurs"))
	h.await("accepted ours", func() bool {
		s := p.gitHistory.conflicts.selection
		return s != nil && s.merge.unresolvedCount() == 0 && !s.applying
	})
	h.settleChain()

	h.clickNamed(i18n.Shared(lang, "ui.save"))
	h.await("saved clean result", func() bool {
		d := p.docs.byPath(filepath.Join(root, "a.txt"))
		return d != nil && !d.saving && !d.dirty() && h.app.gitConflictResolvable(p, d)
	})
	h.settleChain()

	stageGate := newBlockingGate(t)
	markResolvedLabel := i18n.Shared(lang, "desktop.gitConflicts.markResolved")
	captureDialogPair(t, out, "git-conflict-dialog", look.theme, session, func() {
		kernel.mu.Lock()
		kernel.stageGate = stageGate
		kernel.mu.Unlock()
		h.sendClick(center(h.pageHit(markResolvedLabel).Bounds))
		pumpBusyFrame(t, h)
		stageGate.AwaitStarted(t, "GitStage")
		pumpBusyFrame(t, h)
	}, func() {
		kernel.mu.Lock()
		kernel.stageGate = nil
		kernel.mu.Unlock()
		stageGate.Release()
		h.await("resolving finished", func() bool { return !p.gitHistory.conflicts.resolving })
		h.settleChain()
		h.clickNamed(i18n.Shared(lang, "desktop.gitReview.close"))
	})
}

func captureGitUntrackedDialogPair(t *testing.T, out string, look visualDialogLook) {
	t.Helper()
	dir := newTestRepository(t)
	bulk := filepath.Join(dir, "bulk")
	if err := os.MkdirAll(filepath.Join(bulk, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 101 {
		name := filepath.Join(bulk, "f"+string(rune('a'+i%26))+string(rune('a'+i/26))+".txt")
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bulk, "inner", "subfile.txt"), []byte("sub"), 0o600); err != nil {
		t.Fatal(err)
	}

	kernel := &blockingUntrackedDialogKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
	h, session := newVisualDialogHarness(t, kernel, look)
	p := h.openCommit(dir)
	summary := changeOf(t, p, "bulk/")

	h.app.post(func(a *App) { a.openChange(p, summary, surfaceButton) })
	h.await("untracked root listing", func() bool {
		return p.review.untracked.open && !p.review.untracked.loading && len(p.review.untracked.changes) > 0
	})
	h.settleChain()

	h.app.post(func(a *App) { a.enterUntracked(p, "bulk/inner/") })
	h.await("untracked inner listing", func() bool {
		return !p.review.untracked.loading && len(p.review.untracked.changes) > 0
	})
	h.settleChain()

	stageLabel := h.app.text.Commit.StageFile(p.review.untracked.changes[0].Path)
	stageGate := newBlockingGate(t)
	captureDialogPair(t, out, "git-untracked-dialog", look.theme, session, func() {
		kernel.mu.Lock()
		kernel.stageGate = stageGate
		kernel.mu.Unlock()
		h.sendClick(center(h.pageHit(stageLabel).Bounds))
		pumpBusyFrame(t, h)
		stageGate.AwaitStarted(t, "GitStage(untracked)")
		pumpBusyFrame(t, h)
	}, func() {
		kernel.mu.Lock()
		kernel.stageGate = nil
		kernel.mu.Unlock()
		stageGate.Release()
		h.await("untracked stage settled", func() bool { return !p.review.untracked.loading && len(p.review.untracked.changes) == 0 })
		h.settleChain()
		h.app.post(func(a *App) { a.closeUntracked(p) })
		h.settle()
	})
}

func captureGitPushDialogPair(t *testing.T, out string, look visualDialogLook) {
	t.Helper()
	dir := newTestRepository(t)
	bare := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, filepath.Dir(bare), "init", "--bare", "-b", "main", bare)
	gitRun(t, dir, "remote", "add", "origin", bare)
	gitRun(t, dir, "push", "-q", "-u", "origin", "main")
	gitRun(t, dir, "switch", "-q", "-c", "feature")
	gitRun(t, dir, "branch", "--set-upstream-to=origin/main", "feature")
	commitFile(t, dir, "feat.txt", "feature commit")

	kernel := &blockingPushPreviewKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
	h, session := newVisualDialogHarness(t, kernel, look)
	p := h.openCommit(dir)

	h.app.post(func(a *App) { a.openPush(p, surfaceButton) })
	h.await("initial push preview", func() bool { return p.review.push.open && p.review.push.hasPrev && !p.review.push.loading })
	h.settleChain()

	captureDialogPair(t, out, "git-push-dialog", look.theme, session, func() {
		h.app.post(func(a *App) { p.review.push.busy = true })
		pumpBusyFrame(t, h)
	}, func() {
		h.app.post(func(a *App) {
			p.review.push.busy = false
			a.closePush(p)
		})
		h.settle()
	})
}

func captureGitWorkspacePushDialogPair(t *testing.T, out string, look visualDialogLook) {
	t.Helper()
	root := t.TempDir()
	alphaDir := filepath.Join(root, "alpha")
	remotes := filepath.Join(root, "remotes")
	if err := os.MkdirAll(remotes, 0o700); err != nil {
		t.Fatal(err)
	}
	pushedRepository(t, alphaDir, remotes, "alpha")
	gitRun(t, alphaDir, "switch", "-q", "-c", "feature")
	gitRun(t, alphaDir, "branch", "--set-upstream-to=origin/main", "feature")
	commitFile(t, alphaDir, "feat.txt", "feature commit")

	kernel := &blockingPushPreviewKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
	h, session := newVisualDialogHarness(t, kernel, look)
	p := h.openCommit(alphaDir)

	bindings := []core.WorkspaceCommitRepository{{ID: commitRepositoryID, Root: alphaDir}}
	names := map[string]string{commitRepositoryID: "alpha"}
	h.app.post(func(a *App) { a.openWorkspacePush(p, bindings, names, nil, surfaceButton) })
	h.awaitWorkspacePush(p)
	h.settleChain()

	h.app.post(func(a *App) {
		p.review.workspacePush.outcomes = map[string]workspacePushOutcome{
			commitRepositoryID: {err: "non-fast-forward", updatable: true},
		}
	})
	h.settleChain()

	captureDialogPair(t, out, "git-workspace-push-dialog", look.theme, session, func() {
		h.app.post(func(a *App) { p.review.workspacePush.busy = true })
		pumpBusyFrame(t, h)
	}, func() {
		h.app.post(func(a *App) {
			p.review.workspacePush.busy = false
			a.closeWorkspacePush(p)
		})
		h.settle()
	})
}
