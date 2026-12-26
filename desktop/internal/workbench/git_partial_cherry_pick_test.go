package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

type partialCherryPickTestKernel struct {
	*gitKernel
	exportFn  func(context.Context, core.GitPatchExportRequest) (core.GitPatchExportResponse, error)
	previewFn func(context.Context, core.GitPatchPreviewRequest) (core.GitPatchPreviewResponse, error)
	applyFn   func(context.Context, core.GitPatchApplyRequest) (core.GitPatchApplyResponse, error)
}

func (k *partialCherryPickTestKernel) GitPatchExport(ctx context.Context, request core.GitPatchExportRequest) (core.GitPatchExportResponse, error) {
	if k.exportFn != nil {
		return k.exportFn(ctx, request)
	}
	return k.gitKernel.GitPatchExport(ctx, request)
}

func (k *partialCherryPickTestKernel) GitPatchPreview(ctx context.Context, request core.GitPatchPreviewRequest) (core.GitPatchPreviewResponse, error) {
	if k.previewFn != nil {
		return k.previewFn(ctx, request)
	}
	return k.gitKernel.GitPatchPreview(ctx, request)
}

func (k *partialCherryPickTestKernel) GitPatchApply(ctx context.Context, request core.GitPatchApplyRequest) (core.GitPatchApplyResponse, error) {
	if k.applyFn != nil {
		return k.applyFn(ctx, request)
	}
	return k.gitKernel.GitPatchApply(ctx, request)
}

func newPartialCherryPickRepository(t *testing.T) (dir string, featureHash string) {
	t.Helper()
	dir = newTestRepository(t)
	write := func(rel, content string) {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("keep.txt", "base keep\n")
	write("skip.txt", "base skip\n")
	write("old.txt", "base old\n")
	write("before.txt", "renamed body\n")
	write("src/one.txt", "base one\n")
	write("src/two.txt", "base two\n")
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-m", "base files")

	gitRun(t, dir, "checkout", "-b", "feature")
	write("keep.txt", "feature keep\n")
	write("skip.txt", "feature skip\n")
	write("added.txt", "feature added\n")
	gitRun(t, dir, "rm", "old.txt")
	gitRun(t, dir, "mv", "before.txt", "after.txt")
	write("src/one.txt", "feature one\n")
	write("src/two.txt", "feature two\n")
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-m", "feature multi-change")
	featureHash = gitRun(t, dir, "rev-parse", "HEAD")

	gitRun(t, dir, "checkout", "main")
	return dir, featureHash
}

func readRepoText(t *testing.T, dir, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func mustNotExist(t *testing.T, dir, rel string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s unexpectedly exists (err=%v)", rel, err)
	}
}

func TestPartialCherryPickCommitMenuAppliesOnlySelectedFilesWithoutCommitting(t *testing.T) {
	dir, featureHash := newPartialCherryPickRepository(t)
	h := newHarness(t, &gitKernel{core.NewClient()})
	p := h.openLog(t, dir)
	headBefore := gitRun(t, dir, "rev-parse", "HEAD")

	h.logRowMenu("feature multi-change")
	menuLabel := h.shared("desktop.gitHistory.partialCherryPickMenu")
	if menuLabel == "" {
		t.Fatal("missing shared key desktop.gitHistory.partialCherryPickMenu")
	}
	item, ok := h.popupHitEntry(menuLabel)
	if !ok || item.Disabled {
		t.Fatalf("commit menu %q = (%+v, ok=%v), want enabled item", menuLabel, item, ok)
	}
	h.click(center(item.Bounds))
	h.await("partial cherry-pick preview ready", func() bool {
		s := &p.gitHistory.partialCherryPick
		return s.open && !s.loading && !s.checking && s.previewReady()
	})
	h.settle()

	if p.gitHistory.partialCherryPick.revision != featureHash {
		t.Fatalf("opened revision = %q, want %q", p.gitHistory.partialCherryPick.revision, featureHash)
	}
	if len(p.gitHistory.partialCherryPick.files) != 7 {
		t.Fatalf("loaded %d files, want 7: %+v", len(p.gitHistory.partialCherryPick.files), p.gitHistory.partialCherryPick.files)
	}

	// Deselect all, then check only keep.txt and renamed before.txt -> after.txt.
	h.click(center(h.popupHit(h.shared("desktop.gitHistory.partialCherryPickDeselectAll"))))
	h.settle()
	if got := p.gitHistory.partialCherryPick.selectedCount(); got != 0 {
		t.Fatalf("after Deselect All selectedCount = %d, want 0", got)
	}
	if p.gitHistory.partialCherryPick.preview.ExpectedState != nil {
		t.Fatal("deselecting all retained ExpectedState")
	}

	h.click(center(h.popupHit("keep.txt")))
	h.settle()
	renameLabel := i18n.SharedFormat(h.app.language(), "desktop.gitPatch.rename", map[string]string{"from": "before.txt", "to": "after.txt"})
	h.click(center(h.popupHit(renameLabel)))
	h.await("partial selection preview ready", func() bool {
		s := &p.gitHistory.partialCherryPick
		return !s.checking && s.selectedCount() == 2 && s.previewReady()
	})

	h.click(center(h.popupHit(h.shared("desktop.gitHistory.partialCherryPickApply"))))
	h.await("partial cherry-pick applied", func() bool {
		s := &p.gitHistory.partialCherryPick
		return !s.open && !s.applying
	})

	if headAfter := gitRun(t, dir, "rev-parse", "HEAD"); headAfter != headBefore {
		t.Fatalf("HEAD changed from %s to %s; partial cherry-pick must not commit", headBefore, headAfter)
	}
	if got := readRepoText(t, dir, "keep.txt"); got != "feature keep\n" {
		t.Fatalf("keep.txt = %q, want feature keep", got)
	}
	if got := readRepoText(t, dir, "after.txt"); got != "renamed body\n" {
		t.Fatalf("after.txt = %q, want renamed body", got)
	}
	mustNotExist(t, dir, "before.txt")
	if got := readRepoText(t, dir, "skip.txt"); got != "base skip\n" {
		t.Fatalf("skip.txt = %q, want base skip", got)
	}
	if got := readRepoText(t, dir, "old.txt"); got != "base old\n" {
		t.Fatalf("old.txt = %q, want base old", got)
	}
	mustNotExist(t, dir, "added.txt")
	// Worktree-only apply leaves index clean against HEAD for keep.txt.
	if staged := gitRun(t, dir, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("staged files = %q, want empty for worktree-only apply", staged)
	}
}

func TestPartialCherryPickStageCheckboxUpdatesIndexWithoutCommitting(t *testing.T) {
	dir, _ := newPartialCherryPickRepository(t)
	h := newHarness(t, &gitKernel{core.NewClient()})
	p := h.openLog(t, dir)
	headBefore := gitRun(t, dir, "rev-parse", "HEAD")

	h.logRowMenu("feature multi-change")
	h.click(center(h.popupHit(h.shared("desktop.gitHistory.partialCherryPickMenu"))))
	h.await("initial preview ready", func() bool {
		s := &p.gitHistory.partialCherryPick
		return s.open && !s.loading && !s.checking && s.previewReady()
	})

	h.click(center(h.popupHit(h.shared("desktop.gitHistory.partialCherryPickDeselectAll"))))
	h.settle()
	h.click(center(h.popupHit("added.txt")))
	h.click(center(h.popupHit(h.shared("desktop.gitPatch.stage"))))
	h.await("staged preview ready", func() bool {
		s := &p.gitHistory.partialCherryPick
		return !s.checking && s.stage && s.previewReady()
	})

	h.click(center(h.popupHit(h.shared("desktop.gitHistory.partialCherryPickApply"))))
	h.await("staged partial cherry-pick applied", func() bool {
		return !p.gitHistory.partialCherryPick.open && !p.gitHistory.partialCherryPick.applying
	})

	if headAfter := gitRun(t, dir, "rev-parse", "HEAD"); headAfter != headBefore {
		t.Fatalf("HEAD changed from %s to %s", headBefore, headAfter)
	}
	if staged := gitRun(t, dir, "diff", "--cached", "--name-only"); staged != "added.txt" {
		t.Fatalf("staged files = %q, want added.txt", staged)
	}
	if got := readRepoText(t, dir, "added.txt"); got != "feature added\n" {
		t.Fatalf("added.txt = %q, want feature added", got)
	}
}

func TestPartialCherryPickChangedFilesPreselectionAndFolderMenu(t *testing.T) {
	dir, featureHash := newPartialCherryPickRepository(t)
	h := newHarness(t, &gitKernel{core.NewClient()})
	p := h.openLog(t, dir)

	h.app.selectCommit(p, featureHash)
	h.await("changed files loaded", func() bool {
		return p.log.filesState == logFilesReady && len(p.log.files) > 0
	})
	h.settle()

	// Right-click a single changed file row and launch partial cherry-pick preselected to that file.
	fileHit, ok := h.logFileHit("keep.txt")
	if !ok {
		t.Fatal("missing changed file hit keep.txt")
	}
	if err := h.driver.ClickButton(center(fileHit.Bounds).X, center(fileHit.Bounds).Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	item, ok := h.popupHitEntry(h.shared("desktop.gitHistory.partialCherryPickSelected"))
	if !ok || item.Disabled {
		t.Fatalf("file context menu partial cherry-pick = (%+v, ok=%v), want enabled", item, ok)
	}
	h.click(center(item.Bounds))
	h.await("preselected single file ready", func() bool {
		s := &p.gitHistory.partialCherryPick
		return s.open && !s.loading && !s.checking && s.previewReady()
	})
	if got := p.gitHistory.partialCherryPick.selectedCount(); got != 1 || !p.gitHistory.partialCherryPick.selected["keep.txt"] {
		t.Fatalf("preselected map = %+v (count=%d), want only keep.txt", p.gitHistory.partialCherryPick.selected, got)
	}
	h.click(center(h.popupHit(h.shared("desktop.gitReview.cancel"))))
	h.settle()

	// Scroll down in the Git Log changed files pane so folder "src" (after top-level files) is in view.
	if err := h.driver.Scroll(gfx.ScrollEvent{X: center(fileHit.Bounds).X, Y: center(fileHit.Bounds).Y, DeltaY: 200, Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	folderHit, ok := h.logToolFileHit("src", 400)
	if !ok {
		t.Fatal("missing changed folder hit src in Git Log")
	}
	h.click(center(folderHit.Bounds))
	h.click(center(h.findPageHitOrFatal(t, h.shared("desktop.gitHistory.partialCherryPickSelected")).Bounds))
	h.await("preselected folder ready", func() bool {
		s := &p.gitHistory.partialCherryPick
		return s.open && !s.loading && !s.checking && s.previewReady()
	})
	if got := p.gitHistory.partialCherryPick.selectedCount(); got != 2 ||
		!p.gitHistory.partialCherryPick.selected["src/one.txt"] ||
		!p.gitHistory.partialCherryPick.selected["src/two.txt"] {
		t.Fatalf("folder preselected = %+v (count=%d), want src/one.txt and src/two.txt", p.gitHistory.partialCherryPick.selected, got)
	}
}

func (h *harness) findPageHitOrFatal(t *testing.T, label string) gfx.Hit {
	t.Helper()
	hit, ok := h.findPageHit(label)
	if !ok {
		t.Fatalf("page hit %q not found", label)
	}
	return hit
}

func (h *harness) logToolFileHit(label string, minY float32) (gfx.Hit, bool) {
	var best gfx.Hit
	found := false
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == label && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() && hit.Bounds.Y >= minY {
			if !found || hit.Bounds.Y > best.Bounds.Y {
				best = hit
				found = true
			}
		}
	}
	return best, found
}

func TestPartialCherryPickConflictDisablesApplyAndLogsRejection(t *testing.T) {
	dir, _ := newPartialCherryPickRepository(t)
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("conflicting local line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "keep.txt")
	gitRun(t, dir, "commit", "-m", "main conflicts keep.txt")

	logger := &treeRecordingLog{}
	h := newHarness(t, &gitKernel{core.NewClient()})
	h.app.logSink = logger
	p := h.openLog(t, dir)

	h.logRowMenu("feature multi-change")
	h.click(center(h.popupHit(h.shared("desktop.gitHistory.partialCherryPickMenu"))))
	h.await("conflict preview finished", func() bool {
		s := &p.gitHistory.partialCherryPick
		return s.open && !s.loading && !s.checking
	})
	h.settle()

	s := &p.gitHistory.partialCherryPick
	if s.preview.Applicable || s.preview.ExpectedState != nil || s.preview.Diagnostic == "" {
		t.Fatalf("expected non-applicable conflict preview with diagnostic, got %+v", s.preview)
	}
	applyHit, ok := h.popupHitEntry(h.shared("desktop.gitHistory.partialCherryPickApply"))
	if !ok || !applyHit.Disabled {
		t.Fatalf("Apply button = (%+v, ok=%v), want disabled on conflict", applyHit, ok)
	}
	if !hasLoggedEvent(logger, "app.notification.operation_rejected", "git_partial_cherry_pick_preview", "not_applicable") {
		t.Fatalf("missing operation_rejected not_applicable event in %+v", logger.events)
	}
}

func TestPartialCherryPickUncheckingAllSkipsEmptyPathsExportAndDisablesApply(t *testing.T) {
	dir, _ := newPartialCherryPickRepository(t)
	var exportPaths [][]string
	var mu sync.Mutex
	real := &gitKernel{core.NewClient()}
	kernel := &partialCherryPickTestKernel{
		gitKernel: real,
		exportFn: func(ctx context.Context, req core.GitPatchExportRequest) (core.GitPatchExportResponse, error) {
			if !req.MetadataOnly {
				mu.Lock()
				exportPaths = append(exportPaths, slices.Clone(req.Paths))
				mu.Unlock()
			}
			return real.GitPatchExport(ctx, req)
		},
	}
	h := newHarness(t, kernel)
	p := h.openLog(t, dir)

	h.logRowMenu("feature multi-change")
	h.click(center(h.popupHit(h.shared("desktop.gitHistory.partialCherryPickMenu"))))
	h.await("initial preview ready", func() bool {
		s := &p.gitHistory.partialCherryPick
		return s.open && !s.loading && !s.checking && s.previewReady()
	})
	mu.Lock()
	beforeCount := len(exportPaths)
	mu.Unlock()

	h.click(center(h.popupHit(h.shared("desktop.gitHistory.partialCherryPickDeselectAll"))))
	h.settle()

	mu.Lock()
	afterCount := len(exportPaths)
	mu.Unlock()
	if afterCount != beforeCount {
		t.Fatalf("Deselect All triggered an export with paths=%v (would export whole commit)", exportPaths)
	}
	applyHit, ok := h.popupHitEntry(h.shared("desktop.gitHistory.partialCherryPickApply"))
	if !ok || !applyHit.Disabled {
		t.Fatalf("Apply button = (%+v, ok=%v), want disabled with 0 selected files", applyHit, ok)
	}
}

func TestPartialCherryPickDiscardsStaleCheckAndCancelsOnClose(t *testing.T) {
	dir, featureHash := newPartialCherryPickRepository(t)
	real := &gitKernel{core.NewClient()}
	releaseOld := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseOld) }) })

	var oldStarted, blockMetadata atomic.Bool
	closedLoadStarted, closedLoadCancelled := make(chan struct{}), make(chan struct{})

	kernel := &partialCherryPickTestKernel{
		gitKernel: real,
		exportFn: func(ctx context.Context, req core.GitPatchExportRequest) (core.GitPatchExportResponse, error) {
			if req.MetadataOnly && blockMetadata.Load() {
				close(closedLoadStarted)
				<-ctx.Done()
				close(closedLoadCancelled)
				return core.GitPatchExportResponse{}, ctx.Err()
			}
			return real.GitPatchExport(ctx, req)
		},
		previewFn: func(ctx context.Context, req core.GitPatchPreviewRequest) (core.GitPatchPreviewResponse, error) {
			if req.Target == core.GitPatchWorktree {
				oldStarted.Store(true)
				select {
				case <-releaseOld:
				case <-time.After(5 * time.Second):
					return core.GitPatchPreviewResponse{}, context.DeadlineExceeded
				}
				token := "stale-worktree-token"
				return core.GitPatchPreviewResponse{Applicable: true, ExpectedState: &token, ByteLength: 10}, nil
			}
			token := "fresh-staged-token"
			return core.GitPatchPreviewResponse{Applicable: true, ExpectedState: &token, ByteLength: 20}, nil
		},
	}

	h := newHarness(t, kernel)
	p := h.openLog(t, dir)
	commit, ok := p.log.commit(featureHash)
	if !ok {
		t.Fatalf("missing commit %s", featureHash)
	}
	h.app.beginPartialCherryPick(p, dir, commit, []string{"keep.txt"}, surfaceContextMenu)
	h.await("initial preview started", oldStarted.Load)

	p.gitHistory.partialCherryPick.stage = true
	h.app.checkPartialCherryPick(p)
	if p.gitHistory.partialCherryPick.preview.ExpectedState != nil || !p.gitHistory.partialCherryPick.checking {
		t.Fatal("changing option retained previous ExpectedState")
	}
	h.await("fresh preview ready", func() bool {
		s := &p.gitHistory.partialCherryPick
		return !s.checking && s.preview.ExpectedState != nil
	})
	releaseOnce.Do(func() { close(releaseOld) })
	h.settle()

	if token := p.gitHistory.partialCherryPick.preview.ExpectedState; token == nil || *token != "fresh-staged-token" {
		t.Fatalf("stale preview overwrote ExpectedState: %v", token)
	}
	h.app.closePartialCherryPick(p)
	if closed := &p.gitHistory.partialCherryPick; closed.root != "" || closed.revision != "" || closed.stage {
		t.Fatalf("closePartialCherryPick left stale fields: %+v", *closed)
	}

	blockMetadata.Store(true)
	h.app.beginPartialCherryPick(p, dir, commit, nil, surfaceContextMenu)
	select {
	case <-closedLoadStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("metadata load did not start")
	}
	h.app.closePartialCherryPick(p)
	if closed := &p.gitHistory.partialCherryPick; closed.root != "" || closed.revision != "" || closed.stage {
		t.Fatalf("closePartialCherryPick left stale fields: %+v", *closed)
	}
	select {
	case <-closedLoadCancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("closing modal did not cancel metadata load")
	}
}

func TestPartialCherryPickRejectsRootCommitAndUnsavedDocuments(t *testing.T) {
	dir, featureHash := newPartialCherryPickRepository(t)
	logger := &treeRecordingLog{}
	h := newHarness(t, &gitKernel{core.NewClient()})
	h.app.logSink = logger
	p := h.openLog(t, dir)

	// Root commit has no parent commit.
	h.logRowMenu("initial")
	h.click(center(h.popupHit(h.shared("desktop.gitHistory.partialCherryPickMenu"))))
	h.settle()
	if p.gitHistory.partialCherryPick.open {
		t.Fatal("partial cherry-pick opened for root commit")
	}
	if !hasLoggedEvent(logger, "app.notification.operation_rejected", "git_partial_cherry_pick", "root_commit_unsupported") {
		t.Fatalf("missing root_commit_unsupported rejection in %+v", logger.events)
	}

	// Unsaved editor document in repo blocks Apply and revokes ExpectedState.
	h.app.settings.DisableAutoSave = true
	keepPath := filepath.Join(dir, "keep.txt")
	h.app.openFile(p, keepPath)
	h.await("keep.txt loaded", func() bool {
		return p.docs.byPath(keepPath) != nil
	})
	h.settle()
	d := p.docs.byPath(keepPath)
	t.Cleanup(func() {
		for d.view.Dirty() && d.view.Undo() {
		}
	})
	input := d.view.TextInput(app.TextInputContext{ID: d.hit})
	if _, err := input.OnEvent(app.TextEvent{Kind: app.TextInsert, Text: "unsaved"}); err != nil {
		t.Fatal(err)
	}

	commit, ok := p.log.commit(featureHash)
	if !ok {
		t.Fatalf("missing commit %s", featureHash)
	}
	h.app.beginPartialCherryPick(p, dir, commit, []string{"keep.txt"}, surfaceContextMenu)
	h.await("preview ready", func() bool {
		s := &p.gitHistory.partialCherryPick
		return s.open && !s.loading && !s.checking && s.previewReady()
	})
	h.app.applyPartialCherryPick(p)
	h.settle()

	s := &p.gitHistory.partialCherryPick
	if !s.open || s.preview.ExpectedState != nil || s.err != h.shared("desktop.gitPatch.unsaved") {
		t.Fatalf("unsaved document did not block apply cleanly: open=%v token=%v err=%q", s.open, s.preview.ExpectedState, s.err)
	}
	if !hasLoggedEventWithOp(logger, "app.notification.operation_rejected", "git_partial_cherry_pick_apply", "unsaved_documents") {
		t.Fatalf("missing unsaved_documents rejection with op in %+v", logger.events)
	}
}

func TestPartialCherryPickApplyFailureLogsOnceAndKeepsDialogOpen(t *testing.T) {
	dir, featureHash := newPartialCherryPickRepository(t)
	logger := &treeRecordingLog{}
	real := &gitKernel{core.NewClient()}
	kernel := &partialCherryPickTestKernel{
		gitKernel: real,
		applyFn: func(context.Context, core.GitPatchApplyRequest) (core.GitPatchApplyResponse, error) {
			return core.GitPatchApplyResponse{}, &core.Error{Command: "git.patchApply", Code: core.CodeProcessFailed, Message: "apply failed"}
		},
	}
	h := newHarness(t, kernel)
	h.app.logSink = logger
	p := h.openLog(t, dir)

	commit, ok := p.log.commit(featureHash)
	if !ok {
		t.Fatalf("missing commit %s", featureHash)
	}
	h.app.beginPartialCherryPick(p, dir, commit, []string{"keep.txt"}, surfaceContextMenu)
	h.await("preview ready", func() bool {
		s := &p.gitHistory.partialCherryPick
		return s.open && !s.loading && !s.checking && s.previewReady()
	})
	h.app.applyPartialCherryPick(p)
	h.await("apply failed", func() bool { return !p.gitHistory.partialCherryPick.applying })

	s := &p.gitHistory.partialCherryPick
	if !s.open || s.err == "" {
		t.Fatalf("expected dialog open with error on failure, got open=%v err=%q", s.open, s.err)
	}
	failedCount := 0
	for _, ev := range logger.events {
		if ev.Event == "app.notification.operation_failed" && ev.Fields["operation"] == "git_partial_cherry_pick_apply" {
			failedCount++
		}
	}
	if failedCount != 1 {
		t.Fatalf("operation_failed count = %d, want 1", failedCount)
	}
}

func TestPartialCherryPickMultiRepoTargetsCommitRepository(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alphaDir := filepath.Join(parent, "alpha")
	betaDir := filepath.Join(parent, "beta")
	gitRun(t, betaDir, "checkout", "-b", "beta-topic")
	if err := os.WriteFile(filepath.Join(betaDir, "beta-only.txt"), []byte("topic\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, betaDir, "add", "beta-only.txt")
	gitRun(t, betaDir, "commit", "-m", "beta topic commit")
	gitRun(t, betaDir, "checkout", "main")

	wantBetaRoot, err := filepath.EvalSymlinks(betaDir)
	if err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &gitKernel{core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	alphaID, betaID := repositoryID(t, p, "alpha"), repositoryID(t, p, "beta")
	h.app.layout.gitTab = gitTabLog
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.click(center(h.button(itemGit)))
	}
	h.settleUntil("alpha history and beta references", func() bool {
		_, read := p.nested.references[betaID]
		return p.logRepoID() == alphaID && !p.log.loading && read
	})

	lang, g := h.app.language(), h.app.text.Git.Repositories
	h.click(center(h.hitLabeled(g.Choose)))
	h.click(center(h.hitLabeled(i18n.SharedFormat(lang, "desktop.nested.rootToggle", map[string]string{"name": "beta"}))))
	h.settleUntil("both repositories in merged log", func() bool {
		return p.walksSeveral() && !p.log.loading && len(p.log.graph.Rows) == 3
	})
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	h.logRowMenu("beta topic commit")
	h.click(center(h.popupHit(h.shared("desktop.gitHistory.partialCherryPickMenu"))))
	h.await("beta partial cherry-pick ready", func() bool {
		s := &p.gitHistory.partialCherryPick
		return s.open && !s.loading && !s.checking && s.previewReady()
	})
	if p.gitHistory.partialCherryPick.root != wantBetaRoot {
		t.Fatalf("partial cherry-pick root = %q, want %q", p.gitHistory.partialCherryPick.root, wantBetaRoot)
	}
	h.click(center(h.popupHit(h.shared("desktop.gitHistory.partialCherryPickApply"))))
	h.await("beta partial cherry-pick applied", func() bool {
		return !p.gitHistory.partialCherryPick.open && !p.gitHistory.partialCherryPick.applying
	})

	if got := readRepoText(t, betaDir, "beta-only.txt"); got != "topic\n" {
		t.Fatalf("beta-only.txt = %q, want topic", got)
	}
	mustNotExist(t, alphaDir, "beta-only.txt")
}

func TestPartialCherryPickPreselectExactTargetAndExportErrorUI(t *testing.T) {
	orig := "a.txt"
	files := []core.GitPatchFile{
		{Path: "a.txt"},
		{Path: "c.txt", OriginalPath: &orig},
	}
	got := applyPartialCherryPickPreselect(files, []string{"a.txt"})
	if len(got) != 1 || !got["a.txt"] || got[partialCherryPickFileKey(files[1])] {
		t.Fatalf("preselected = %+v, want only target a.txt", got)
	}

	dir, featureHash := newPartialCherryPickRepository(t)
	real := &gitKernel{core.NewClient()}
	kernel := &partialCherryPickTestKernel{
		gitKernel: real,
		exportFn: func(ctx context.Context, req core.GitPatchExportRequest) (core.GitPatchExportResponse, error) {
			if req.MetadataOnly {
				return core.GitPatchExportResponse{}, &core.Error{Command: "git.patchExport", Code: core.CodeProcessFailed, Message: "export failed"}
			}
			return real.GitPatchExport(ctx, req)
		},
	}
	h := newHarness(t, kernel)
	p := h.openLog(t, dir)
	commit, ok := p.log.commit(featureHash)
	if !ok {
		t.Fatalf("missing commit %s", featureHash)
	}
	h.app.beginPartialCherryPick(p, dir, commit, nil, surfaceContextMenu)
	h.await("export failure rendered", func() bool {
		s := &p.gitHistory.partialCherryPick
		return s.open && !s.loading && s.err != ""
	})
	h.settle()
	if _, emptyShown := h.popupHitEntry(h.shared("desktop.gitHistory.partialCherryPickEmptyCommit")); emptyShown {
		t.Fatal("dialog showed empty commit placeholder despite export error")
	}
}

func TestPartialCherryPickBlocksSymlinkAndMultiRepoUnsavedDocuments(t *testing.T) {
	// Case 1: Single repository accessed via a symlinked directory where Core canonicalizes
	// s.root while the editor opened d.path via the symlink spelling.
	dir, featureHash := newPartialCherryPickRepository(t)
	realDir := canonicalEvalPath(dir)
	linkParent := t.TempDir()
	linkDir := filepath.Join(linkParent, "repo-link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlinks unsupported on this platform: %v", err)
	}

	logger := &treeRecordingLog{}
	var applyCalled atomic.Bool
	real := &gitKernel{core.NewClient()}
	kernel := &partialCherryPickTestKernel{
		gitKernel: real,
		applyFn: func(ctx context.Context, req core.GitPatchApplyRequest) (core.GitPatchApplyResponse, error) {
			applyCalled.Store(true)
			return real.GitPatchApply(ctx, req)
		},
	}
	h := newHarness(t, kernel)
	h.app.logSink = logger
	h.app.settings.DisableAutoSave = true
	p := h.openLog(t, linkDir)

	keepLink := filepath.Join(linkDir, "keep.txt")
	h.app.openFile(p, keepLink)
	h.await("symlink keep.txt opened", func() bool { return p.docs.byPath(keepLink) != nil })
	h.settle()
	d := p.docs.byPath(keepLink)
	t.Cleanup(func() {
		for d.view.Dirty() && d.view.Undo() {
		}
	})
	input := d.view.TextInput(app.TextInputContext{ID: d.hit})
	if _, err := input.OnEvent(app.TextEvent{Kind: app.TextInsert, Text: "dirty"}); err != nil {
		t.Fatal(err)
	}

	commit, ok := p.log.commit(featureHash)
	if !ok {
		t.Fatalf("missing commit %s", featureHash)
	}
	h.app.beginPartialCherryPick(p, realDir, commit, []string{"keep.txt"}, surfaceContextMenu)
	h.await("symlink preview ready", func() bool {
		s := &p.gitHistory.partialCherryPick
		return s.open && !s.loading && !s.checking && s.previewReady()
	})
	h.app.applyPartialCherryPick(p)
	h.await("symlink unsaved block", func() bool {
		s := &p.gitHistory.partialCherryPick
		return !s.applying && s.err != ""
	})
	if applyCalled.Load() {
		t.Fatal("GitPatchApply was called despite unsaved document via symlinked path")
	}
	if s := &p.gitHistory.partialCherryPick; s.err != h.shared("desktop.gitPatch.unsaved") || s.preview.ExpectedState != nil {
		t.Fatalf("unexpected symlink unsaved state: err=%q token=%v", s.err, s.preview.ExpectedState)
	}
	if got := readRepoText(t, realDir, "keep.txt"); got != "base keep\n" {
		t.Fatalf("disk keep.txt = %q, want base keep", got)
	}
	if !hasLoggedEventWithOp(logger, "app.notification.operation_rejected", "git_partial_cherry_pick_apply", "unsaved_documents") {
		t.Fatalf("missing symlink unsaved_documents rejection with op in %+v", logger.events)
	}

	// Case 2: Multi-repo nested alias (/var vs /private/var canonical root) catches unsaved file
	// in nested repository before GitPatchApply.
	realParent := canonicalEvalPath(newWorkspaceFolder(t, "alpha", "beta"))
	betaReal := filepath.Join(realParent, "beta")
	if err := os.WriteFile(filepath.Join(betaReal, "beta-only.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, betaReal, "add", "beta-only.txt")
	gitRun(t, betaReal, "commit", "-m", "beta base")
	gitRun(t, betaReal, "checkout", "-b", "beta-topic")
	if err := os.WriteFile(filepath.Join(betaReal, "beta-only.txt"), []byte("topic\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, betaReal, "add", "beta-only.txt")
	gitRun(t, betaReal, "commit", "-m", "beta topic")
	gitRun(t, betaReal, "checkout", "main")

	wsLinkParent := t.TempDir()
	wsLink := filepath.Join(wsLinkParent, "ws-link")
	if err := os.Symlink(realParent, wsLink); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	hMulti := newHarness(t, kernel)
	hMulti.app.settings.DisableAutoSave = true
	pMulti := hMulti.openWorkspaceFolder(wsLink)
	betaDoc := filepath.Join(wsLink, "beta", "beta-only.txt")
	hMulti.app.openFile(pMulti, betaDoc)
	hMulti.await("nested beta doc opened", func() bool { return pMulti.docs.byPath(betaDoc) != nil })
	hMulti.settle()
	dMulti := pMulti.docs.byPath(betaDoc)
	t.Cleanup(func() {
		for dMulti.view.Dirty() && dMulti.view.Undo() {
		}
	})
	if _, err := dMulti.view.TextInput(app.TextInputContext{ID: dMulti.hit}).OnEvent(app.TextEvent{Kind: app.TextInsert, Text: "dirty"}); err != nil {
		t.Fatal(err)
	}
	topicHash := gitRun(t, betaReal, "rev-parse", "beta-topic")
	baseHash := gitRun(t, betaReal, "rev-parse", "main")
	hMulti.app.beginPartialCherryPick(pMulti, betaReal, core.GitCommit{Hash: topicHash, ParentHashes: []string{baseHash}, Subject: "beta topic"}, []string{"beta-only.txt"}, surfaceContextMenu)
	hMulti.await("nested preview ready", func() bool {
		s := &pMulti.gitHistory.partialCherryPick
		return s.open && !s.loading && !s.checking && s.previewReady()
	})
	applyCalled.Store(false)
	hMulti.app.applyPartialCherryPick(pMulti)
	hMulti.await("nested unsaved block", func() bool {
		s := &pMulti.gitHistory.partialCherryPick
		return !s.applying && s.err != ""
	})
	if applyCalled.Load() {
		t.Fatal("GitPatchApply was called for nested repo despite unsaved document under alias path")
	}
	if pMulti.gitHistory.partialCherryPick.err != hMulti.shared("desktop.gitPatch.unsaved") {
		t.Fatalf("nested unsaved err = %q, want %q", pMulti.gitHistory.partialCherryPick.err, hMulti.shared("desktop.gitPatch.unsaved"))
	}
}

func TestPartialCherryPickReloadsWorkingTreeDiffTabsOnApply(t *testing.T) {
	dir, featureHash := newPartialCherryPickRepository(t)
	h := newHarness(t, &gitKernel{core.NewClient()})
	p := h.openLog(t, dir)

	tab := h.app.showDiff(p, dir, "", core.GitChange{Path: "keep.txt", Status: "M"}, nil, diffOrigin{})
	if tab == nil {
		t.Fatal("showDiff returned nil")
	}
	h.await("initial empty diff loaded", func() bool { return !tab.loading })
	genBefore := tab.gen
	commit, ok := p.log.commit(featureHash)
	if !ok {
		t.Fatalf("missing commit %s", featureHash)
	}
	h.app.beginPartialCherryPick(p, dir, commit, []string{"keep.txt"}, surfaceContextMenu)
	h.await("ready", func() bool {
		s := &p.gitHistory.partialCherryPick
		return s.open && !s.loading && !s.checking && s.previewReady()
	})
	h.app.applyPartialCherryPick(p)
	h.await("applied and diff reloaded", func() bool {
		return !p.gitHistory.partialCherryPick.open && tab.gen > genBefore && !tab.loading && tab.file != nil && len(tab.file.Lines) > 0 && tab.file.Additions > 0
	})
}

func hasLoggedEventWithOp(logger *treeRecordingLog, event, operation, reason string) bool {
	logger.mu.Lock()
	defer logger.mu.Unlock()
	for _, ev := range logger.events {
		if ev.Event != event || ev.Fields["op"] == "" {
			continue
		}
		if operation != "" && ev.Fields["operation"] != operation {
			continue
		}
		if reason != "" && ev.Fields["reason"] != reason {
			continue
		}
		return true
	}
	return false
}

func hasLoggedEvent(logger *treeRecordingLog, event, operation, reason string) bool {
	logger.mu.Lock()
	defer logger.mu.Unlock()
	for _, ev := range logger.events {
		if ev.Event != event {
			continue
		}
		if operation != "" && ev.Fields["operation"] != operation {
			continue
		}
		if reason != "" && ev.Fields["reason"] != reason {
			continue
		}
		return true
	}
	return false
}
