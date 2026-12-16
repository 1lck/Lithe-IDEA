package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

func TestFileVcsMenuLogsDeadlineExceededAndIgnoresCancel(t *testing.T) {
	sandbox, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks(TempDir): %v", err)
	}
	root := filepath.Join(sandbox, "ws")
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	docPath := filepath.Join(root, "src", "main.txt")
	if err := os.WriteFile(docPath, []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	kernel := &vcsGutterControlledKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	if err := h.driver.Resize(1280, 900); err != nil {
		t.Fatal(err)
	}
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	h.app.setPluginTools(nil, []vcsWindow{{
		PluginID:    "dev.lithe.test.vcs",
		Vcs:         "fakevcs",
		DisplayName: "Fake VCS",
		Manifest:    json.RawMessage(vcsFixtureManifest),
	}})
	h.open(root)
	p := h.app.project
	h.await("initial vcs detection finished", func() bool {
		return p.vcs.detected && !p.vcs.detecting
	})
	h.app.openFile(p, docPath)
	h.settleChain()
	d := p.docs.byPath(docPath)
	if d == nil {
		t.Fatal("missing opened document")
	}
	h.app.selectDocument(p, d.id)
	h.app.focusDocument(d.id)
	h.redraw()
	cell, ok := d.view.CaretRect()
	if !ok {
		t.Fatal("document caret unavailable")
	}
	origCtx := p.ctx

	resetLogger := func() {
		logger.mu.Lock()
		logger.events = nil
		logger.mu.Unlock()
	}

	openEditorMenu := func() {
		t.Helper()
		h.app.clearFileVcsMenu()
		h.driver.ClickButton(cell.X+20, cell.Y+cell.Height/2, gfx.PointerButtonSecondary)
	}
	closeEditorMenu := func() {
		t.Helper()
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	runLookup := func(what string) *fileVcsMenuLookup {
		t.Helper()
		openEditorMenu()
		var lookup *fileVcsMenuLookup
		h.await(what, func() bool {
			lookup = h.app.fileVcsLookup
			return lookup != nil && lookup.outcome != fileVcsOutcomePending
		})
		closeEditorMenu()
		return lookup
	}

	expiredCtx, expiredCancel := context.WithDeadline(origCtx, time.Now().Add(-time.Second))
	t.Cleanup(expiredCancel)

	// 1. Primary VcsOwnerOf call timing out (ctx.Err() == DeadlineExceeded) must log vcs_owner_of.
	resetLogger()
	p.ctx = expiredCtx
	t.Cleanup(func() { p.ctx = origCtx })
	p.vcs.detected = true
	p.vcs.detecting = false
	p.vcs.detection = core.VcsDetection{
		Roots: []core.VcsRoot{{ID: ".", Vcs: "fakevcs", Path: root}},
	}
	kernel.mu.Lock()
	kernel.vcsOwnerOfFn = func(ctx context.Context, _, _, _ []string) ([]core.VcsFileOwner, error) {
		return nil, ctx.Err()
	}
	kernel.mu.Unlock()
	if lookup := runLookup("primary VcsOwnerOf DeadlineExceeded"); lookup.outcome != fileVcsOutcomeNone {
		t.Fatalf("expected fileVcsOutcomeNone on primary timeout, got %v", lookup.outcome)
	}
	if !hasLoggedEvent(logger, backgroundFailedEvent, "vcs_owner_of", "") {
		t.Fatalf("primary VcsOwnerOf DeadlineExceeded was swallowed: %+v", loggedEvents(logger, backgroundFailedEvent))
	}

	// 2. Ambiguous VcsOwnerOf call timing out (ctx.Err() == DeadlineExceeded) must log vcs_owner_of.
	resetLogger()
	p.vcs.detection = core.VcsDetection{
		Roots:     []core.VcsRoot{{ID: ".", Vcs: "fakevcs", Path: root}},
		Ambiguous: []core.VcsAmbiguous{{ID: "ambig"}},
	}
	var ownerCalls atomic.Int32
	kernel.mu.Lock()
	kernel.vcsOwnerOfFn = func(ctx context.Context, _, _, _ []string) ([]core.VcsFileOwner, error) {
		if ownerCalls.Add(1) == 1 {
			return []core.VcsFileOwner{{Root: nil}}, nil
		}
		return nil, ctx.Err()
	}
	kernel.mu.Unlock()
	if lookup := runLookup("ambiguous VcsOwnerOf DeadlineExceeded"); lookup.outcome != fileVcsOutcomeNone {
		t.Fatalf("expected fileVcsOutcomeNone on ambiguous timeout, got %v", lookup.outcome)
	}
	if !hasLoggedEvent(logger, backgroundFailedEvent, "vcs_owner_of", "") {
		t.Fatalf("ambiguous VcsOwnerOf DeadlineExceeded was swallowed: %+v", loggedEvents(logger, backgroundFailedEvent))
	}

	// 3. Cancellation (context.Canceled) must be ignored without logging vcs_owner_of failure.
	resetLogger()
	p.ctx = origCtx
	p.vcs.detection = core.VcsDetection{
		Roots: []core.VcsRoot{{ID: ".", Vcs: "fakevcs", Path: root}},
	}
	var entered atomic.Bool
	var done atomic.Bool
	release := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	kernel.mu.Lock()
	kernel.vcsOwnerOfFn = func(ctx context.Context, _, _, _ []string) ([]core.VcsFileOwner, error) {
		entered.Store(true)
		h.app.invalidator.Invalidate()
		<-ctx.Done()
		done.Store(true)
		h.app.invalidator.Invalidate()
		<-release
		return nil, ctx.Err()
	}
	kernel.mu.Unlock()
	openEditorMenu()
	h.await("VcsOwnerOf entered before cancel", entered.Load)
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	h.await("VcsOwnerOf observed cancellation", done.Load)
	releaseOnce.Do(func() { close(release) })
	h.settleChain()
	if hasLoggedEvent(logger, backgroundFailedEvent, "vcs_owner_of", "") {
		t.Fatalf("cancelled VcsOwnerOf must not log failure: %+v", loggedEvents(logger, backgroundFailedEvent))
	}

	// 4 & 5. Symlink-loop path errors under DeadlineExceeded must log vcs_owner_of.
	t.Run("symlink_loop_deadline_exceeded", func(t *testing.T) {
		loopDir := filepath.Join(sandbox, "loop-dir")
		if err := os.MkdirAll(loopDir, 0o755); err != nil {
			t.Fatal(err)
		}
		loopLink := filepath.Join(loopDir, "self")
		createWorkbenchSymlinkOrSkip(t, loopLink, loopLink)
		t.Cleanup(func() { p.root = root })

		// 4. vcsWorkspaceRelativePath error when ctx.Err() == DeadlineExceeded.
		resetLogger()
		p.ctx = expiredCtx
		p.root = loopLink
		kernel.mu.Lock()
		kernel.vcsOwnerOfFn = nil
		kernel.mu.Unlock()
		if lookup := runLookup("vcsWorkspaceRelativePath error with DeadlineExceeded"); lookup.outcome != fileVcsOutcomeNone {
			t.Fatalf("expected fileVcsOutcomeNone on workspace path error, got %v", lookup.outcome)
		}
		if !hasLoggedEvent(logger, backgroundFailedEvent, "vcs_owner_of", "") {
			t.Fatalf("vcsWorkspaceRelativePath error under DeadlineExceeded was swallowed: %+v", loggedEvents(logger, backgroundFailedEvent))
		}

		// 5. vcsRootRelativePath error when ctx.Err() == DeadlineExceeded.
		resetLogger()
		p.root = root
		p.vcs.detection = core.VcsDetection{
			Roots: []core.VcsRoot{{ID: "loop", Vcs: "fakevcs", Path: loopLink}},
		}
		kernel.mu.Lock()
		kernel.vcsOwnerOfFn = func(context.Context, []string, []string, []string) ([]core.VcsFileOwner, error) {
			rootID := "loop"
			return []core.VcsFileOwner{{Root: &rootID}}, nil
		}
		kernel.mu.Unlock()
		if lookup := runLookup("vcsRootRelativePath error with DeadlineExceeded"); lookup.outcome != fileVcsOutcomeNone {
			t.Fatalf("expected fileVcsOutcomeNone on root path error, got %v", lookup.outcome)
		}
		if !hasLoggedEvent(logger, backgroundFailedEvent, "vcs_owner_of", "") {
			t.Fatalf("vcsRootRelativePath error under DeadlineExceeded was swallowed: %+v", loggedEvents(logger, backgroundFailedEvent))
		}
	})
}
