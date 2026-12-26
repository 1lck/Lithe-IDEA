package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/documentio"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

type gitPatchTestKernel struct {
	*testKernel
	exportFn  func(context.Context, core.GitPatchExportRequest) (core.GitPatchExportResponse, error)
	previewFn func(context.Context, core.GitPatchPreviewRequest) (core.GitPatchPreviewResponse, error)
	applyFn   func(context.Context, core.GitPatchApplyRequest) (core.GitPatchApplyResponse, error)
}

func (k *gitPatchTestKernel) GitPatchExport(ctx context.Context, request core.GitPatchExportRequest) (core.GitPatchExportResponse, error) {
	if k.exportFn != nil {
		return k.exportFn(ctx, request)
	}
	return core.GitPatchExportResponse{}, nil
}

func (k *gitPatchTestKernel) GitPatchPreview(ctx context.Context, request core.GitPatchPreviewRequest) (core.GitPatchPreviewResponse, error) {
	if k.previewFn != nil {
		return k.previewFn(ctx, request)
	}
	return checkedGitPatch("reviewed"), nil
}

func (k *gitPatchTestKernel) GitPatchApply(ctx context.Context, request core.GitPatchApplyRequest) (core.GitPatchApplyResponse, error) {
	if k.applyFn != nil {
		return k.applyFn(ctx, request)
	}
	return core.GitPatchApplyResponse{}, nil
}

func checkedGitPatch(token string) core.GitPatchPreviewResponse {
	additions, deletions := uint64(2), uint64(1)
	return core.GitPatchPreviewResponse{Applicable: true, ExpectedState: &token, ByteLength: 125,
		Files: []core.GitPatchFile{{Path: "file.txt", Additions: &additions, Deletions: &deletions}}}
}

func gitPatchHarness(t *testing.T, kernel *gitPatchTestKernel) (*harness, *project) {
	t.Helper()
	if kernel.testKernel == nil {
		kernel.testKernel = &testKernel{Client: core.NewClient()}
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	root := t.TempDir()
	kernel.status = core.GitStatus{RepositoryRoot: root}
	h.open(root)
	return h, h.app.project
}

func TestGitPatchPreviewDiscardsStaleResultAndAppliesReviewedOptions(t *testing.T) {
	started, released := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	var got core.GitPatchApplyRequest
	kernel := &gitPatchTestKernel{
		previewFn: func(ctx context.Context, request core.GitPatchPreviewRequest) (core.GitPatchPreviewResponse, error) {
			if !request.Reverse {
				close(started)
				// Deliberately finish an old native response after its replacement was accepted.
				select {
				case <-released:
				case <-time.After(5 * time.Second):
					return core.GitPatchPreviewResponse{}, context.DeadlineExceeded
				}
				return checkedGitPatch("old"), nil
			}
			return checkedGitPatch("new"), nil
		},
		applyFn: func(_ context.Context, request core.GitPatchApplyRequest) (core.GitPatchApplyResponse, error) {
			got = request
			return core.GitPatchApplyResponse{}, nil
		},
	}
	h, p := gitPatchHarness(t, kernel)
	t.Cleanup(func() { releaseOnce.Do(func() { close(released) }) })
	h.app.openGitPatch(p, p.root, "changes.patch", "exact patch\r\n")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("old preview did not start")
	}
	p.patch.reverse, p.patch.stage = true, true
	h.app.checkGitPatch(p)
	if p.patch.preview.ExpectedState != nil || !p.patch.checking {
		t.Fatal("changing options retained a token")
	}
	h.await("new patch preview", func() bool { return !p.patch.checking && p.patch.preview.ExpectedState != nil })
	releaseOnce.Do(func() { close(released) })
	h.settle()
	if token := p.patch.preview.ExpectedState; token == nil || *token != "new" {
		t.Fatalf("stale preview replaced latest token: %v", token)
	}
	h.app.applyGitPatch(p)
	h.settle()
	if got.Root != p.root || got.Patch != "exact patch\r\n" || got.Target != core.GitPatchIndexAndWorktree || !got.Reverse || got.ExpectedState != "new" {
		t.Fatalf("applied options differ from reviewed preview: %+v", got)
	}
	if p.patch.open || p.patch.patch != "" || p.patch.applying {
		t.Fatalf("successful apply retained preview: %+v", p.patch)
	}
}

func TestGitPatchCloseCancelsPreview(t *testing.T) {
	started, cancelled := make(chan struct{}), make(chan struct{})
	kernel := &gitPatchTestKernel{previewFn: func(ctx context.Context, _ core.GitPatchPreviewRequest) (core.GitPatchPreviewResponse, error) {
		close(started)
		select {
		case <-ctx.Done():
			close(cancelled)
			return core.GitPatchPreviewResponse{}, ctx.Err()
		case <-time.After(5 * time.Second):
			return core.GitPatchPreviewResponse{}, context.DeadlineExceeded
		}
	}}
	h, p := gitPatchHarness(t, kernel)
	h.app.openGitPatch(p, p.root, "one.patch", "patch")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("preview did not start")
	}
	h.app.closeGitPatch(p)
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("closing preview did not cancel Core request")
	}
	h.settle()
	if p.patch.open || p.patch.patch != "" || p.patch.preview.ExpectedState != nil {
		t.Fatal("closed preview retained data or reopened")
	}
}

func TestGitPatchApplyFailureRevokesTokenAndRefreshesOpenDocument(t *testing.T) {
	var path string
	kernel := &gitPatchTestKernel{applyFn: func(_ context.Context, _ core.GitPatchApplyRequest) (core.GitPatchApplyResponse, error) {
		if err := os.WriteFile(path, []byte("changed on disk\n"), 0600); err != nil {
			return core.GitPatchApplyResponse{}, err
		}
		return core.GitPatchApplyResponse{}, &core.Error{Command: "git.patchApply", Code: core.CodeProcessFailed, Message: "apply failed"}
	}}
	h, p := gitPatchHarness(t, kernel)
	path = filepath.Join(p.root, "file.txt")
	if err := os.WriteFile(path, []byte("original\n"), 0600); err != nil {
		t.Fatal(err)
	}
	h.app.openFile(p, path)
	h.settle()
	d := p.docs.byPath(path)
	if d == nil {
		t.Fatal("document did not open")
	}
	h.app.openGitPatch(p, p.root, "one.patch", "patch")
	h.settle()
	before := p.gitStatusGeneration.Load()
	h.app.applyGitPatch(p)
	h.await("failed apply and document refresh", func() bool {
		return !p.patch.applying && p.patch.err != "" && d.view.TextSnapshot().String() == "changed on disk\n"
	})
	if !p.patch.open || p.patch.preview.ExpectedState != nil || p.gitStatusGeneration.Load() <= before {
		t.Fatalf("failed apply retained token or skipped status refresh: %+v", p.patch)
	}
	if len(h.app.notifications.list) == 0 {
		t.Fatal("failed apply did not surface feedback")
	}
}

func TestGitPatchNativePickersPreserveBytesAndFilters(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	var exported core.GitPatchExportRequest
	const patch = "diff --git a/file.txt b/file.txt\r\n+中文\r\n"
	kernel := &gitPatchTestKernel{exportFn: func(_ context.Context, request core.GitPatchExportRequest) (core.GitPatchExportResponse, error) {
		exported = request
		return core.GitPatchExportResponse{Patch: patch, ByteLength: uint64(len(patch))}, nil
	}}
	h, p := gitPatchHarness(t, kernel)
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	// The picker controls the destination; select the installed copy's isolated cache
	// so the shared immutability helper can also verify the output is outside the package.
	path := filepath.Join(cache, "git-patch-test", "export.patch")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.QueueSaveFile(path, nil); err != nil {
		t.Fatal(err)
	}
	h.app.exportGitPatch(p, core.GitPatchExportRequest{Root: p.root, Source: core.GitPatchStaged}, surfaceMenu)
	h.await("patch save", func() bool { return !p.patch.exporting })
	data, err := os.ReadFile(path)
	if err != nil || string(data) != patch || exported.Source != core.GitPatchStaged || exported.Root != p.root {
		t.Fatalf("patch export = %q, %+v, %v", data, exported, err)
	}
	installedpackagetest.Outside(t, path)
	options, asked := h.driver.LastSaveFileRequest()
	if !asked || options.SuggestedName != "changes.patch" || len(options.Filters) != 1 || options.Filters[0].Pattern != "*.patch" {
		t.Fatalf("save picker = %+v, %v", options, asked)
	}
	if err := h.driver.QueueOpenFiles([]string{path}, nil); err != nil {
		t.Fatal(err)
	}
	h.app.chooseGitPatch(p, p.root, surfaceMenu)
	h.await("imported patch preview", func() bool { return p.patch.open && !p.patch.checking })
	if p.patch.patch != patch || p.patch.name != "export.patch" {
		t.Fatalf("patch import changed bytes: %q", p.patch.patch)
	}
	opened, asked := h.driver.LastOpenFilesRequest()
	if !asked || opened.AllowMultiple || len(opened.Filters) != 1 || opened.Filters[0].Pattern != "*.patch;*.diff" {
		t.Fatalf("open picker = %+v, %v", opened, asked)
	}
	h.app.closeGitPatch(p)
	if err := h.driver.QueueOpenFiles(nil, app.ErrCanceled); err != nil {
		t.Fatal(err)
	}
	h.app.chooseGitPatch(p, p.root, surfaceMenu)
	h.await("cancelled patch picker", func() bool { return !p.patch.picking })
	if p.patch.open {
		t.Fatal("cancelled picker opened patch dialog")
	}
}

func TestGitPatchApplyRequiresApplicablePreviewAndSavedBuffers(t *testing.T) {
	called := false
	kernel := &gitPatchTestKernel{applyFn: func(context.Context, core.GitPatchApplyRequest) (core.GitPatchApplyResponse, error) {
		called = true
		return core.GitPatchApplyResponse{}, nil
	}}
	h, p := gitPatchHarness(t, kernel)
	path := filepath.Join(p.root, "file.txt")
	if err := os.WriteFile(path, []byte("saved\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.openFile(p, path)
	h.settle()
	doc := p.docs.byPath(path)
	if doc == nil {
		t.Fatal("document did not open")
	}
	t.Cleanup(func() {
		for doc.view.Dirty() && doc.view.Undo() {
		}
	})
	h.app.openGitPatch(p, p.root, "changes.patch", "patch")
	h.settle()
	p.patch.preview.Applicable = false
	h.app.applyGitPatch(p)
	if called || p.patch.applying {
		t.Fatal("a failed check authorized apply")
	}
	p.patch.preview = checkedGitPatch("reviewed")
	p.docs.hostWrites.running++
	if !h.app.gitPatchExportable(p) {
		t.Fatal("exporting a patch only reads, but waited for a write")
	}
	h.app.applyGitPatch(p)
	p.docs.hostWrites.running--
	if called || p.patch.applying {
		t.Fatal("apply started while another Git write was running")
	}
	input := doc.view.TextInput(app.TextInputContext{ID: doc.hit})
	if _, err := input.OnEvent(app.TextEvent{Kind: app.TextInsert, Text: "unsaved"}); err != nil {
		t.Fatal(err)
	}
	h.app.applyGitPatch(p)
	if called || p.patch.applying || p.patch.preview.ExpectedState != nil || p.patch.err != h.shared("desktop.gitPatch.unsaved") {
		t.Fatalf("unsaved buffer did not revoke apply: called=%v state=%+v", called, p.patch)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "saved\n" {
		t.Fatalf("rejected apply changed disk: %q, %v", data, err)
	}
}

func TestGitPatchApplyingDialogCannotCloseOrApplyTwice(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	var calls int
	kernel := &gitPatchTestKernel{applyFn: func(ctx context.Context, _ core.GitPatchApplyRequest) (core.GitPatchApplyResponse, error) {
		calls++
		close(started)
		select {
		case <-release:
			return core.GitPatchApplyResponse{}, nil
		case <-ctx.Done():
			return core.GitPatchApplyResponse{}, ctx.Err()
		}
	}}
	h, p := gitPatchHarness(t, kernel)
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	h.app.openGitPatch(p, p.root, "changes.patch", "patch")
	h.settle()
	h.app.applyGitPatch(p)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("apply did not start")
	}
	h.app.applyGitPatch(p)
	h.key(gfx.KeyEscape)
	if !p.patch.open || !p.patch.applying || calls != 1 {
		t.Fatalf("Escape closed an active apply or repeated it: calls=%d state=%+v", calls, p.patch)
	}
	releaseOnce.Do(func() { close(release) })
	h.await("patch application", func() bool { return !p.patch.applying && !p.patch.open })
}

func TestGitPatchSelectedCommitUsesFirstParent(t *testing.T) {
	var exported core.GitPatchExportRequest
	kernel := &gitPatchTestKernel{exportFn: func(_ context.Context, request core.GitPatchExportRequest) (core.GitPatchExportResponse, error) {
		exported = request
		return core.GitPatchExportResponse{}, nil
	}}
	h, p := gitPatchHarness(t, kernel)
	h.app.exportCommitGitPatch(p, p.root, core.GitCommit{Hash: "merge", ParentHashes: []string{"first", "second"}})
	h.await("commit patch export", func() bool { return !p.patch.exporting })
	if exported.Source != core.GitPatchCommits || exported.BaseRevision != "first" || exported.TargetRevision != "merge" || exported.Root != p.root {
		t.Fatalf("selected commit export = %+v", exported)
	}
	exported = core.GitPatchExportRequest{}
	h.app.exportCommitGitPatch(p, p.root, core.GitCommit{Hash: "initial"})
	h.settle()
	if exported.Root != "" || p.patch.exporting || !h.shows(h.shared("desktop.gitPatch.rootCommit")) {
		t.Fatal("initial commit did not show its explicit limitation")
	}
}

func TestGitPatchRejectsNonUTF8BeforeCore(t *testing.T) {
	kernel := &gitPatchTestKernel{previewFn: func(context.Context, core.GitPatchPreviewRequest) (core.GitPatchPreviewResponse, error) {
		t.Error("non-UTF-8 bytes reached Core")
		return core.GitPatchPreviewResponse{}, nil
	}}
	h, p := gitPatchHarness(t, kernel)
	path := filepath.Join(t.TempDir(), "invalid.diff")
	if err := os.WriteFile(path, []byte{0xff, 0xfe}, 0600); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.QueueOpenFiles([]string{path}, nil); err != nil {
		t.Fatal(err)
	}
	h.app.chooseGitPatch(p, p.root, surfaceMenu)
	h.await("encoding rejection", func() bool { return !p.patch.picking })
	if p.patch.open || len(h.app.notifications.list) != 1 {
		t.Fatalf("invalid encoding feedback: open=%v notifications=%d", p.patch.open, len(h.app.notifications.list))
	}
}

func TestGitPatchAtomicSaveAndLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "changes.patch")
	if err := writeGitPatch(path, "first\r\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeGitPatch(path, "replacement\r\n"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "replacement\r\n" {
		t.Fatalf("guarded replacement = %q, %v", data, err)
	}
	if err := writeGitPatch(path, strings.Repeat("a", core.MaxPatchBytes+1)); !errors.Is(err, documentio.ErrTooLarge) {
		t.Fatalf("oversized write = %v", err)
	}
	data, err = os.ReadFile(path)
	if err != nil || string(data) != "replacement\r\n" {
		t.Fatalf("failed save changed destination: %q, %v", data, err)
	}
}

func TestGitPatchFailureLoggingDistinguishesCancellationAndTimeout(t *testing.T) {
	ctx := core.WithOrigin(context.Background(), core.Origin{Operation: "patch-op", Trigger: "git.patch.check"})
	for _, sample := range []struct {
		name string
		err  error
		logs bool
	}{
		{"success", nil, false},
		{"native picker cancelled", app.ErrCanceled, false},
		{"preview cancelled", context.Canceled, false},
		{"wrapped cancellation", errors.Join(errors.New("preview ended"), context.Canceled), false},
		{"deadline exceeded", context.DeadlineExceeded, true},
		{"permission denied", os.ErrPermission, true},
		{"invalid encoding", errGitPatchEncoding, true},
		{"core error", &core.Error{Command: "git.patchPreview", Code: core.CodeProcessFailed, Message: "check failed"}, true},
	} {
		t.Run(sample.name, func(t *testing.T) {
			logger := &opRecordingLog{}
			a := &App{logSink: logger}
			a.logGitPatchFailure(ctx, "git_patch_preview", sample.err)
			ops := logger.ops(operationFailedEvent)
			if sample.logs {
				if len(ops) != 1 || ops[0] != "patch-op" {
					t.Fatalf("failure records = %q, want one record under the request's op", ops)
				}
			} else if len(ops) != 0 {
				t.Fatalf("cancelled or successful operation emitted failure records: %q", ops)
			}
		})
	}
}
