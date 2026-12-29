package workbench

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

type blockingConflictStageKernel struct {
	*operationConflictKernel
	mu          sync.Mutex
	stageGate   *blockingGate
	layoutGate  *blockingGate
	stageCalls  atomic.Int32
	layoutCalls atomic.Int32
}

func (k *blockingConflictStageKernel) GitStage(ctx context.Context, root string, paths []string) error {
	k.stageCalls.Add(1)
	k.mu.Lock()
	gate := k.stageGate
	k.mu.Unlock()
	if gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return err
		}
	}
	return k.operationConflictKernel.GitStage(ctx, root, paths)
}

func (k *blockingConflictStageKernel) MergeLayout(ctx context.Context, request core.MergeLayoutRequest) (core.MergeLayout, error) {
	k.layoutCalls.Add(1)
	k.mu.Lock()
	gate := k.layoutGate
	k.mu.Unlock()
	if gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.MergeLayout{}, err
		}
	}
	return k.operationConflictKernel.MergeLayout(ctx, request)
}

type blockingUntrackedDialogKernel struct {
	*gitKernel
	mu         sync.Mutex
	stageGate  *blockingGate
	listGate   *blockingGate
	stageCalls atomic.Int32
	listCalls  atomic.Int32
}

func (k *blockingUntrackedDialogKernel) GitStage(ctx context.Context, root string, paths []string) error {
	k.stageCalls.Add(1)
	k.mu.Lock()
	gate := k.stageGate
	k.mu.Unlock()
	if gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return err
		}
	}
	return k.gitKernel.GitStage(ctx, root, paths)
}

func (k *blockingUntrackedDialogKernel) GitUntrackedDirectory(ctx context.Context, root, directory string) ([]core.GitChange, error) {
	k.listCalls.Add(1)
	k.mu.Lock()
	gate := k.listGate
	k.mu.Unlock()
	if gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return nil, err
		}
	}
	return k.gitKernel.GitUntrackedDirectory(ctx, root, directory)
}

type blockingPushPreviewKernel struct {
	*gitKernel
	mu           sync.Mutex
	previewGate  *blockingGate
	wsGate       *blockingGate
	previewCalls atomic.Int32
	wsCalls      atomic.Int32
}

func (k *blockingPushPreviewKernel) GitPushPreviewOf(ctx context.Context, root string, branch core.GitReference, tags core.GitPushTags, target core.PushTargetChoice) (core.GitPushPreview, error) {
	k.previewCalls.Add(1)
	k.mu.Lock()
	gate := k.previewGate
	k.mu.Unlock()
	if gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.GitPushPreview{}, err
		}
	}
	return k.gitKernel.GitPushPreviewOf(ctx, root, branch, tags, target)
}

func (k *blockingPushPreviewKernel) WorkspacePushPreview(ctx context.Context, repositories []core.WorkspaceCommitRepository, tags core.GitPushTags, targets map[string]core.PushTargetChoice) ([]core.WorkspacePushRepository, error) {
	k.wsCalls.Add(1)
	k.mu.Lock()
	gate := k.wsGate
	k.mu.Unlock()
	if gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return nil, err
		}
	}
	return k.gitKernel.WorkspacePushPreview(ctx, repositories, tags, targets)
}

func TestGitConflictDialogNoCloseAndControlGuardsWhileBusy(t *testing.T) {
	const dialogCloseLabel = "Close dialog"

	t.Run("resolving-locks-modal-tabs-file-list-actions-and-whitespace", func(t *testing.T) {
		root := t.TempDir()
		raw := "top\n<<<<<<< ours\nleft\n=======\nright\n>>>>>>> theirs\nbottom\n"
		if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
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
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		h.app.settings.DisableAutoSave = true
		p := h.openCommit(root)
		h.await("conflict paths", func() bool { return len(p.gitHistory.operation.ConflictedPaths) == 2 })
		h.settleChain()

		lang := h.app.language()
		closeBtnLabel := i18n.Shared(lang, "desktop.gitReview.close")
		openEditorLabel := i18n.Shared(lang, "desktop.gitConflicts.openEditor")
		saveLabel := i18n.Shared(lang, "ui.save")
		markResolvedLabel := i18n.Shared(lang, "desktop.gitConflicts.markResolved")
		stagedTabLabel := i18n.Shared(lang, "desktop.gitConflicts.stagedTab")
		unmergedTabLabel := i18n.Shared(lang, "desktop.gitConflicts.unmergedTab")
		whitespaceLabel := i18n.Shared(lang, "desktop.gitMerge.ignoreWhitespace")

		h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
		h.clickNamed("a.txt")
		h.await("a.txt clean merge loaded", func() bool {
			s := p.gitHistory.conflicts.selection
			d := p.docs.byPath(filepath.Join(root, "a.txt"))
			return s != nil && d != nil && s.merge.cleanActive() && s.merge.fresh(d) && s.merge.unresolvedCount() == 1
		})
		h.settleChain()

		// Accept ours and save so Mark as Resolved becomes enabled.
		h.clickNamed(i18n.Shared(lang, "desktop.gitMerge.acceptAllOurs"))
		h.await("accepted ours", func() bool {
			s := p.gitHistory.conflicts.selection
			return s != nil && s.merge.unresolvedCount() == 0 && !s.applying
		})
		h.settleChain()
		h.clickNamed(saveLabel)
		h.await("saved clean result", func() bool {
			d := p.docs.byPath(filepath.Join(root, "a.txt"))
			return d != nil && !d.saving && !d.dirty() && h.app.gitConflictResolvable(p, d)
		})
		h.settleChain()

		if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
			t.Fatal("expected Close dialog button while conflict dialog is idle")
		}
		if hit, ok := h.findPageHit(markResolvedLabel); !ok || hit.Disabled {
			t.Fatalf("Mark as Resolved hit = (%+v, %v), want enabled before clicking", hit, ok)
		}

		stageGate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.stageGate = stageGate
		kernel.mu.Unlock()

		h.sendClick(center(h.pageHit(markResolvedLabel).Bounds))
		pumpBusyFrame(t, h)
		stageGate.AwaitStarted(t, "GitStage")
		pumpBusyFrame(t, h)

		r := &p.gitHistory.conflicts
		if !r.open || !r.resolving {
			t.Fatalf("expected conflict dialog open and resolving: open=%v resolving=%v", r.open, r.resolving)
		}
		if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
			t.Fatal("Close dialog button shown while conflict dialog is resolving")
		}
		for _, label := range []string{closeBtnLabel, openEditorLabel, saveLabel, markResolvedLabel} {
			if hit, ok := h.findPageHit(label); !ok || !hit.Disabled {
				t.Fatalf("%q disabled = %v (found=%v) while resolving, want true", label, hit.Disabled, ok)
			}
		}
		if hit, ok := h.findPageHit(whitespaceLabel); !ok || !hit.Disabled {
			t.Fatalf("Ignore whitespace checkbox disabled = %v (found=%v) while resolving, want true", hit.Disabled, ok)
		}
		if hit, ok := h.findPageHit(stagedTabLabel); !ok || !hit.Disabled {
			t.Fatalf("Staged Markers tab disabled = %v (found=%v) while resolving, want true", hit.Disabled, ok)
		}
		if hit, ok := h.findPageHit(unmergedTabLabel); !ok || !hit.Disabled {
			t.Fatalf("Unmerged tab disabled = %v (found=%v) while resolving, want true", hit.Disabled, ok)
		}

		// Try clicking tabs, checkbox, file row, footer buttons, and pressing Escape while resolving.
		h.sendClick(center(h.pageHit(stagedTabLabel).Bounds))
		h.sendClick(center(h.pageHit(whitespaceLabel).Bounds))
		h.sendClick(center(h.pageHit("b.txt").Bounds))
		h.sendClick(center(h.pageHit(closeBtnLabel).Bounds))
		h.sendClick(center(h.pageHit(openEditorLabel).Bounds))
		h.sendClick(center(h.pageHit(markResolvedLabel).Bounds))
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("escape while resolving: %v", err)
		}
		h.app.post(func(a *App) {
			a.selectGitConflict(p, "b.txt")
			a.markGitConflictResolved(p)
		})
		pumpBusyFrame(t, h)

		if !r.open || r.staged || r.selection == nil || r.selection.path != "a.txt" || r.selection.merge.ignoreWhitespace || kernel.stageCalls.Load() != 1 {
			t.Fatalf("conflict dialog mutated while resolving: open=%v staged=%v sel=%+v whitespace=%v stageCalls=%d",
				r.open, r.staged, r.selection, r.selection.merge.ignoreWhitespace, kernel.stageCalls.Load())
		}

		kernel.mu.Lock()
		kernel.stageGate = nil
		kernel.mu.Unlock()
		stageGate.Release()
		h.await("resolving finished", func() bool { return !r.resolving })
		h.settleChain()

		if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
			t.Fatal("Close dialog button did not return after resolving completed")
		}
		for _, label := range []string{closeBtnLabel, openEditorLabel} {
			if hit, ok := h.findPageHit(label); !ok || hit.Disabled {
				t.Fatalf("%q remained disabled after resolving finished (found=%v disabled=%v)", label, ok, hit.Disabled)
			}
		}
		if hit, ok := h.findPageHit(stagedTabLabel); !ok || hit.Disabled {
			t.Fatalf("Staged Markers tab remained disabled after resolving finished")
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("escape after resolving: %v", err)
		}
		h.settle()
		if r.open {
			t.Fatal("conflict dialog did not close on Escape after resolving finished")
		}
	})

	t.Run("applying-and-saving-lock-dismissal-and-actions", func(t *testing.T) {
		root := t.TempDir()
		raw := "top\n<<<<<<< ours\nleft\n=======\nright\n>>>>>>> theirs\nbottom\n"
		if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		base, ours, theirs := "top\norig\nbottom\n", "top\nleft\nbottom\n", "top\nright\nbottom\n"
		kernel := &blockingConflictStageKernel{
			operationConflictKernel: &operationConflictKernel{
				testKernel: conflictTestKernel(root),
				operation:  core.GitOperation{Kind: "merge", ConflictedPaths: []string{"a.txt", "b.txt"}},
				versions: map[string]core.GitConflictVersions{
					"a.txt": {Base: strPtr(base), Ours: strPtr(ours), Theirs: strPtr(theirs)},
					"b.txt": {Base: strPtr(base), Ours: strPtr(ours), Theirs: strPtr(theirs)},
				},
			},
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		h.app.settings.DisableAutoSave = true
		p := h.openCommit(root)
		h.await("conflict paths", func() bool { return len(p.gitHistory.operation.ConflictedPaths) == 2 })
		h.settleChain()

		lang := h.app.language()
		closeBtnLabel := i18n.Shared(lang, "desktop.gitReview.close")
		openEditorLabel := i18n.Shared(lang, "desktop.gitConflicts.openEditor")
		saveLabel := i18n.Shared(lang, "ui.save")
		whitespaceLabel := i18n.Shared(lang, "desktop.gitMerge.ignoreWhitespace")

		h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
		h.clickNamed("a.txt")
		h.await("a.txt clean merge loaded", func() bool {
			s := p.gitHistory.conflicts.selection
			d := p.docs.byPath(filepath.Join(root, "a.txt"))
			return s != nil && d != nil && s.merge.cleanActive() && s.merge.fresh(d)
		})
		h.settleChain()

		d := p.docs.byPath(filepath.Join(root, "a.txt"))
		s := p.gitHistory.conflicts.selection
		h.app.post(func(a *App) { s.applying = true })
		pumpBusyFrame(t, h)

		if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
			t.Fatal("Close dialog button shown while merge acceptance is applying")
		}
		for _, label := range []string{closeBtnLabel, openEditorLabel, saveLabel, whitespaceLabel} {
			if hit, ok := h.findPageHit(label); !ok || !hit.Disabled {
				t.Fatalf("%q disabled = %v (found=%v) while applying, want true", label, hit.Disabled, ok)
			}
		}
		if h.app.gitConflictResolvable(p, d) {
			t.Fatal("gitConflictResolvable = true while applying, want false")
		}
		h.app.post(func(a *App) {
			a.selectGitConflict(p, "b.txt")
			a.applyAndSaveGitMerge(p, d, s)
		})
		pumpBusyFrame(t, h)
		if !p.gitHistory.conflicts.open || p.gitHistory.conflicts.selection != s || s.path != "a.txt" {
			t.Fatalf("conflict dialog switched or closed while applying: open=%v sel=%+v", p.gitHistory.conflicts.open, p.gitHistory.conflicts.selection)
		}

		// Also verify d.saving locks dismissal, Open in Editor, tabs, and file switching.
		h.app.post(func(a *App) {
			s.applying = false
			d.saving = true
		})
		pumpBusyFrame(t, h)
		if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
			t.Fatal("Close dialog button shown while conflict document is saving")
		}
		for _, label := range []string{closeBtnLabel, openEditorLabel, saveLabel, whitespaceLabel} {
			if hit, ok := h.findPageHit(label); !ok || !hit.Disabled {
				t.Fatalf("%q disabled = %v (found=%v) while saving, want true", label, hit.Disabled, ok)
			}
		}
		h.app.post(func(a *App) {
			d.saving = false
		})
		pumpBusyFrame(t, h)
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("escape after saving: %v", err)
		}
		h.settle()
		if p.gitHistory.conflicts.open {
			t.Fatal("conflict dialog did not close on Escape after saving finished")
		}
	})
}

func TestUntrackedDirectoryDialogStagingLocksNoCloseAndPreventsReentry(t *testing.T) {
	const dialogCloseLabel = "Close dialog"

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
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	p := h.openCommit(dir)
	summary := changeOf(t, p, "bulk/")
	if summary.UntrackedFileCount < 100 {
		t.Fatalf("summary = %+v, want summarized directory", summary)
	}

	lang := h.app.language()
	closeBtnLabel := i18n.Shared(lang, "desktop.gitReview.close")

	h.app.post(func(a *App) { a.openChange(p, summary, surfaceButton) })
	h.await("untracked root listing", func() bool {
		return p.review.untracked.open && !p.review.untracked.loading && len(p.review.untracked.changes) > 0
	})
	h.settleChain()

	// Gate directory listing to verify loading disables "..".
	listGate := newBlockingGate(t)
	kernel.mu.Lock()
	kernel.listGate = listGate
	kernel.mu.Unlock()
	h.app.post(func(a *App) { a.enterUntracked(p, "bulk/inner/") })
	pumpBusyFrame(t, h)
	listGate.AwaitStarted(t, "GitUntrackedDirectory(inner)")
	pumpBusyFrame(t, h)

	if hit, ok := h.findPageHit(".."); !ok || !hit.Disabled {
		t.Fatalf("'..' button disabled = %v (found=%v) while loading, want true", hit.Disabled, ok)
	}
	h.app.post(func(a *App) { a.leaveUntracked(p) })
	pumpBusyFrame(t, h)
	if got := len(p.review.untracked.trail); got != 2 {
		t.Fatalf("leaveUntracked mutated trail while loading: trail=%v", p.review.untracked.trail)
	}

	kernel.mu.Lock()
	kernel.listGate = nil
	kernel.mu.Unlock()
	listGate.Release()
	h.await("untracked inner listing", func() bool { return !p.review.untracked.loading && len(p.review.untracked.changes) > 0 })
	h.settleChain()

	subChange := p.review.untracked.changes[0]
	stageLabel := h.app.text.Commit.StageFile(subChange.Path)
	if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
		t.Fatal("expected Close dialog button while untracked dialog is idle")
	}

	stageGate := newBlockingGate(t)
	kernel.mu.Lock()
	kernel.stageGate = stageGate
	kernel.mu.Unlock()

	h.sendClick(center(h.pageHit(stageLabel).Bounds))
	pumpBusyFrame(t, h)
	stageGate.AwaitStarted(t, "GitStage(untracked)")
	pumpBusyFrame(t, h)

	u := &p.review.untracked
	if !u.open || kernel.stageCalls.Load() != 1 {
		t.Fatalf("expected untracked dialog open with 1 stage call: %+v", *u)
	}
	if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
		t.Fatal("Close dialog button shown while untracked dialog is staging")
	}
	for _, label := range []string{closeBtnLabel, "..", stageLabel} {
		if hit, ok := h.findPageHit(label); !ok || !hit.Disabled {
			t.Fatalf("%q disabled = %v (found=%v) while staging, want true", label, hit.Disabled, ok)
		}
	}

	h.sendClick(center(h.pageHit(closeBtnLabel).Bounds))
	h.sendClick(center(h.pageHit("..").Bounds))
	h.sendClick(center(h.pageHit(stageLabel).Bounds))
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatalf("escape while staging: %v", err)
	}
	h.app.post(func(a *App) {
		a.leaveUntracked(p)
		a.enterUntracked(p, "bulk/")
		a.openUntracked(p, "bulk/")
		a.stageUntracked(p, subChange)
	})
	pumpBusyFrame(t, h)

	if !u.open || len(u.trail) != 2 || kernel.stageCalls.Load() != 1 {
		t.Fatalf("untracked dialog mutated while staging: open=%v trail=%v stageCalls=%d", u.open, u.trail, kernel.stageCalls.Load())
	}

	kernel.mu.Lock()
	kernel.stageGate = nil
	kernel.mu.Unlock()
	stageGate.Release()
	h.await("untracked stage and reload settled", func() bool { return !u.loading && kernel.stageCalls.Load() == 1 && len(u.changes) == 0 })
	h.settleChain()

	if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
		t.Fatal("Close dialog button did not return after staging completed")
	}
	if hit, ok := h.findPageHit(closeBtnLabel); !ok || hit.Disabled {
		t.Fatalf("Close button remained disabled after staging completed")
	}
	h.clickNamed(closeBtnLabel)
	if u.open {
		t.Fatal("untracked dialog did not close after staging completed")
	}
}

func TestPushDialogNoCloseWhileBusyAndDisabledControlsWhileLoading(t *testing.T) {
	const dialogCloseLabel = "Close dialog"

	dir := newTestRepository(t)
	bare := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, filepath.Dir(bare), "init", "--bare", "-b", "main", bare)
	gitRun(t, dir, "remote", "add", "origin", bare)
	gitRun(t, dir, "push", "-q", "-u", "origin", "main")
	gitRun(t, dir, "switch", "-q", "-c", "feature")
	gitRun(t, dir, "branch", "--set-upstream-to=origin/main", "feature")
	commitFile(t, dir, "feat.txt", "feature commit")

	kernel := &blockingPushPreviewKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	p := h.openCommit(dir)

	lang := h.app.language()
	pushTagsLabel := i18n.Shared(lang, "git.pushDialog.pushTags")
	forcePushLabel := i18n.Shared(lang, "git.pushDialog.forcePush")
	pushBtnLabel := i18n.Shared(lang, "git.push")
	publishSameNameLabel := i18n.SharedFormat(lang, "git.pushDialog.publishSameName", map[string]string{"remote": "origin", "branch": "feature"})
	pushToUpstreamLabel := i18n.SharedFormat(lang, "git.pushDialog.pushToUpstream", map[string]string{"branch": "origin/main"})

	h.app.post(func(a *App) { a.openPush(p, surfaceButton) })
	h.await("initial push preview", func() bool { return p.review.push.open && p.review.push.hasPrev && !p.review.push.loading })
	h.settleChain()

	// Gate preview reload via divergent target click, then check all secondary controls are disabled while loading.
	previewGate := newBlockingGate(t)
	kernel.mu.Lock()
	kernel.previewGate = previewGate
	kernel.mu.Unlock()
	callsBefore := kernel.previewCalls.Load()

	h.sendClick(center(h.pageHit(publishSameNameLabel).Bounds))
	pumpBusyFrame(t, h)
	previewGate.AwaitStarted(t, "GitPushPreviewOf(reload)")
	pumpBusyFrame(t, h)

	s := &p.review.push
	if !s.loading || s.target != core.PushTargetPublish {
		t.Fatalf("expected push dialog loading with PushTargetPublish: loading=%v target=%q", s.loading, s.target)
	}
	for _, label := range []string{publishSameNameLabel, pushToUpstreamLabel, forcePushLabel, pushBtnLabel} {
		if hit, ok := h.findPageHit(label); !ok || !hit.Disabled {
			t.Fatalf("%q disabled = %v (found=%v) while loading, want true", label, hit.Disabled, ok)
		}
	}
	if hit, ok := topmostPageHit(h, pushTagsLabel, gfx.RoleCombobox); !ok || !hit.Disabled {
		t.Fatalf("pushTags select disabled = %v (found=%v) while loading, want true", hit.Disabled, ok)
	}

	h.sendClick(center(h.pageHit(pushToUpstreamLabel).Bounds))
	h.sendClick(center(h.pageHit(forcePushLabel).Bounds))
	pumpBusyFrame(t, h)
	if s.target != core.PushTargetPublish || s.force || kernel.previewCalls.Load() != callsBefore+1 {
		t.Fatalf("push dialog mutated while loading: target=%q force=%v calls=%d", s.target, s.force, kernel.previewCalls.Load())
	}

	kernel.mu.Lock()
	kernel.previewGate = nil
	kernel.mu.Unlock()
	previewGate.Release()
	h.await("push preview reload settled", func() bool { return !s.loading })
	h.settleChain()

	for _, label := range []string{publishSameNameLabel, pushToUpstreamLabel, forcePushLabel, pushBtnLabel} {
		if hit, ok := h.findPageHit(label); !ok || hit.Disabled {
			t.Fatalf("%q remained disabled after preview reload (found=%v disabled=%v)", label, ok, hit.Disabled)
		}
	}

	// Simulate busy push with dialog visible: NoClose must hide Close dialog and block Escape/openPushOf/loadPush.
	h.app.post(func(a *App) { s.busy = true })
	pumpBusyFrame(t, h)
	if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
		t.Fatal("Close dialog button shown while push is busy")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatalf("escape while push busy: %v", err)
	}
	callsBefore = kernel.previewCalls.Load()
	h.app.post(func(a *App) {
		a.openPushOf(p, p.root, core.GitReference{FullName: "refs/heads/other", ShortName: "other"}, surfaceButton)
		a.loadPush(p)
	})
	pumpBusyFrame(t, h)
	if !s.open || !s.busy || s.branch.FullName != "" || kernel.previewCalls.Load() != callsBefore {
		t.Fatalf("push dialog mutated while busy: open=%v busy=%v branch=%+v calls=%d", s.open, s.busy, s.branch, kernel.previewCalls.Load())
	}
	h.app.post(func(a *App) {
		s.busy = false
		a.closePush(p)
	})
	h.settle()
	if s.open {
		t.Fatal("push dialog did not close once busy cleared")
	}
}

func TestWorkspacePushDialogNoCloseWhileBusyAndDisabledControlsWhileLoading(t *testing.T) {
	const dialogCloseLabel = "Close dialog"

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
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	p := h.openCommit(alphaDir)
	lang := h.app.language()

	pushTagsLabel := i18n.Shared(lang, "desktop.git.pushAll.pushTags")
	pushBtnLabel := i18n.Shared(lang, "desktop.git.pushAll.push")
	updateBtnLabel := i18n.Shared(lang, "desktop.pushUpdate.action")
	publishSameNameLabel := i18n.SharedFormat(lang, "git.pushDialog.publishSameName", map[string]string{"remote": "origin", "branch": "feature"})
	pushToUpstreamLabel := i18n.SharedFormat(lang, "git.pushDialog.pushToUpstream", map[string]string{"branch": "origin/main"})

	bindings := []core.WorkspaceCommitRepository{{ID: commitRepositoryID, Root: alphaDir}}
	names := map[string]string{commitRepositoryID: "alpha"}
	h.app.post(func(a *App) { a.openWorkspacePush(p, bindings, names, nil, surfaceButton) })
	h.awaitWorkspacePush(p)
	h.settleChain()

	// Add an updatable failed outcome so Update and Push is also exercised while loading.
	h.app.post(func(a *App) {
		p.review.workspacePush.outcomes = map[string]workspacePushOutcome{
			commitRepositoryID: {err: "non-fast-forward", updatable: true},
		}
	})
	h.settleChain()

	wsGate := newBlockingGate(t)
	kernel.mu.Lock()
	kernel.wsGate = wsGate
	kernel.mu.Unlock()
	callsBefore := kernel.wsCalls.Load()

	tagCheck, ok := topmostPageHit(h, pushTagsLabel, gfx.RoleCheckbox)
	if !ok {
		t.Fatalf("missing checkbox %q", pushTagsLabel)
	}
	h.sendClick(center(tagCheck.Bounds))
	pumpBusyFrame(t, h)
	wsGate.AwaitStarted(t, "WorkspacePushPreview(reload)")
	pumpBusyFrame(t, h)

	s := &p.review.workspacePush
	if !s.loading || !s.tagsOn {
		t.Fatalf("expected workspace push loading with tagsOn=true: loading=%v tagsOn=%v", s.loading, s.tagsOn)
	}
	for _, label := range []string{"alpha", publishSameNameLabel, pushToUpstreamLabel, pushTagsLabel, updateBtnLabel, pushBtnLabel} {
		if hit, ok := topmostPageHit(h, label, 0); !ok || !hit.Disabled {
			t.Fatalf("%q disabled = %v (found=%v) while loading, want true", label, hit.Disabled, ok)
		}
	}
	if hit, ok := topmostPageHit(h, pushTagsLabel, gfx.RoleCombobox); !ok || !hit.Disabled {
		t.Fatalf("workspace pushTags select disabled = %v (found=%v) while loading, want true", hit.Disabled, ok)
	}

	if alphaHit, ok := topmostPageHit(h, "alpha", gfx.RoleCheckbox); ok {
		h.sendClick(center(alphaHit.Bounds))
	}
	if pubHit, ok := topmostPageHit(h, publishSameNameLabel, gfx.RoleCheckbox); ok {
		h.sendClick(center(pubHit.Bounds))
	}
	h.app.post(func(a *App) {
		a.chooseWorkspacePushTarget(p, commitRepositoryID, core.PushTargetUpstream)
		a.updateWorkspaceRejectedPush(p, commitRepositoryID)
	})
	pumpBusyFrame(t, h)
	if !s.open || !s.checked[commitRepositoryID] || len(s.targets) != 0 || kernel.wsCalls.Load() != callsBefore+1 {
		t.Fatalf("workspace push mutated while loading: open=%v checked=%v targets=%v calls=%d", s.open, s.checked, s.targets, kernel.wsCalls.Load())
	}

	kernel.mu.Lock()
	kernel.wsGate = nil
	kernel.mu.Unlock()
	wsGate.Release()
	h.await("workspace push preview settled", func() bool { return !s.loading })
	h.settleChain()

	for _, label := range []string{"alpha", publishSameNameLabel, pushToUpstreamLabel, pushTagsLabel} {
		if hit, ok := topmostPageHit(h, label, 0); !ok || hit.Disabled {
			t.Fatalf("%q remained disabled after workspace preview reload", label)
		}
	}

	// Verify busy locks dismissal and blocks loadWorkspacePush.
	h.app.post(func(a *App) { s.busy = true })
	pumpBusyFrame(t, h)
	if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
		t.Fatal("Close dialog button shown while workspace push is busy")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatalf("escape while workspace push busy: %v", err)
	}
	callsBefore = kernel.wsCalls.Load()
	h.app.post(func(a *App) { a.loadWorkspacePush(p) })
	pumpBusyFrame(t, h)
	if !s.open || !s.busy || kernel.wsCalls.Load() != callsBefore {
		t.Fatalf("workspace push mutated while busy: open=%v busy=%v calls=%d", s.open, s.busy, kernel.wsCalls.Load())
	}
	h.app.post(func(a *App) {
		s.busy = false
		a.closeWorkspacePush(p)
	})
	h.settle()
	if s.open {
		t.Fatal("workspace push did not close once busy cleared")
	}
}

type blockingToolsDiscoveryKernel struct {
	*gitKernel
	mu    sync.Mutex
	gate  *blockingGate
	calls atomic.Int32
}

func (k *blockingToolsDiscoveryKernel) DiscoverWorkspaceRepositories(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
	k.calls.Add(1)
	k.mu.Lock()
	gate := k.gate
	k.mu.Unlock()
	if gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.WorkspaceRepositoriesResult{}, err
		}
	}
	return k.gitKernel.DiscoverWorkspaceRepositories(ctx, root)
}

func TestRepositoriesDialogLoadingLocksRefreshAndReopenRecovers(t *testing.T) {
	dir := newTestRepository(t)
	kernel := &blockingToolsDiscoveryKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	p := h.openCommit(dir)
	h.settleChain()

	lang := h.app.language()
	refreshLabel := i18n.Shared(lang, "desktop.gitReview.refresh")
	closeBtnLabel := i18n.Shared(lang, "desktop.gitReview.close")

	gate1 := newBlockingGate(t)
	kernel.mu.Lock()
	kernel.gate = gate1
	kernel.mu.Unlock()
	callsBefore := kernel.calls.Load()

	h.app.post(func(a *App) { a.openTools(p) })
	pumpBusyFrame(t, h)
	gate1.AwaitStarted(t, "DiscoverWorkspaceRepositories(open)")
	pumpBusyFrame(t, h)

	tools := &p.review.tools
	if !tools.open || !tools.loading {
		t.Fatalf("expected tools dialog open and loading: %+v", *tools)
	}
	if hit, ok := h.findPageHit(refreshLabel); !ok || !hit.Disabled {
		t.Fatalf("Refresh disabled = %v (found=%v) while loading, want true", hit.Disabled, ok)
	}
	h.sendClick(center(h.pageHit(refreshLabel).Bounds))
	h.app.post(func(a *App) {
		a.loadTools(p)
		a.openTools(p)
	})
	pumpBusyFrame(t, h)
	if kernel.calls.Load() != callsBefore+1 {
		t.Fatalf("DiscoverWorkspaceRepositories calls = %d while loading, want %d", kernel.calls.Load(), callsBefore+1)
	}

	// Dismiss while loading, let the stale discovery return while closed, and reopen.
	h.sendClick(center(h.pageHit(closeBtnLabel).Bounds))
	h.await("tools dialog closed while loading", func() bool { return !tools.open && !tools.loading })
	kernel.mu.Lock()
	kernel.gate = nil
	kernel.mu.Unlock()
	gate1.Release()
	h.settleChain()

	gate2 := newBlockingGate(t)
	kernel.mu.Lock()
	kernel.gate = gate2
	kernel.mu.Unlock()
	reopenBefore := kernel.calls.Load()
	h.app.post(func(a *App) { a.openTools(p) })
	pumpBusyFrame(t, h)
	gate2.AwaitStarted(t, "DiscoverWorkspaceRepositories(reopen)")
	pumpBusyFrame(t, h)
	if kernel.calls.Load() != reopenBefore+1 {
		t.Fatalf("reopening after close-while-loading did not reload: calls=%d want %d", kernel.calls.Load(), reopenBefore+1)
	}

	kernel.mu.Lock()
	kernel.gate = nil
	kernel.mu.Unlock()
	gate2.Release()
	h.await("tools dialog settled after reopen", func() bool { return tools.open && !tools.loading && len(tools.repositories) > 0 })
	h.settleChain()

	if hit, ok := h.findPageHit(refreshLabel); !ok || hit.Disabled {
		t.Fatalf("Refresh remained disabled after reopen settled (found=%v disabled=%v)", ok, hit.Disabled)
	}
	h.clickNamed(closeBtnLabel)
	if tools.open {
		t.Fatal("tools dialog did not close")
	}
}
