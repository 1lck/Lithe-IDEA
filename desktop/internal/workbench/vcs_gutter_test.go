package workbench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/gfx"
)

func setupVcsGutterWorkspace(t *testing.T, openVcsWindow bool, extra ...func(root string)) (*harness, string, *project) {
	t.Helper()
	h := providerTestsHarnessWith(t, vcsFixtureManifest)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".fakevcs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.txt"), []byte("base line\nchanged line\nadded line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("untracked one\nuntracked two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFakeVcsJSON(t, root, "capabilities.json", map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "annotate": 0,
	})
	writeFakeVcsJSON(t, root, "base_contents.json", map[string]any{
		"src/main.txt": map[string]any{"content": "base line\nsecond line\n", "binary": false},
	})
	for _, fn := range extra {
		fn(root)
	}
	h.open(root)
	if err := h.driver.Resize(1280, 1000); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project
	h.awaitWithin(20*time.Second, "plugin VCS chrome item", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok && p.vcs.detected && !p.vcs.detecting
	})
	if openVcsWindow {
		h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
		h.awaitWithin(60*time.Second, "provider status loaded", func() bool {
			view := p.vcs.views[vcsFixtureID]
			if view == nil {
				return false
			}
			st := view.roots[view.root]
			return st != nil && !st.loading && (st.status != nil || st.failure != "")
		})
		st := p.vcs.views[vcsFixtureID].roots[p.vcs.views[vcsFixtureID].root]
		if st.failure != "" {
			t.Fatalf("provider status failed: %q", st.failure)
		}
		h.settle()
	}
	return h, root, p
}

func (h *harness) viewLineCenterY(d *document, line int) float32 {
	return d.view.LineTop(line) + d.view.LineHeight()/2
}

func TestVcsGutterShowsMarkersOnStatusAndSaveWithoutPreStartingProvider(t *testing.T) {
	h, root, p := setupVcsGutterWorkspace(t, false, func(root string) {
		if err := os.WriteFile(filepath.Join(root, "ignored.txt"), []byte("ignored change\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "blob.bin"), []byte("fake binary working copy\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
			{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
			{"path": "notes.txt", "oldPath": nil, "status": "unversioned", "flags": []string{}},
			{"path": "ignored.txt", "oldPath": nil, "status": "ignored", "flags": []string{}},
			{"path": "blob.bin", "oldPath": nil, "status": "modified", "flags": []string{}},
		})
		writeFakeVcsJSON(t, root, "base_contents.json", map[string]any{
			"src/main.txt": map[string]any{"content": "base line\nsecond line\n", "binary": false},
			"blob.bin":     map[string]any{"content": nil, "binary": true},
		})
	})

	mainPath := filepath.Join(root, "src", "main.txt")
	h.app.openFile(p, mainPath)
	h.settleChain()
	d := p.docs.byPath(mainPath)
	if d == nil {
		t.Fatal("expected src/main.txt to open")
	}
	if p.vcs.sessions != nil && len(p.vcs.sessions.clients) > 0 {
		t.Fatalf("opening file must not pre-start VCS provider session, got %d sessions", len(p.vcs.sessions.clients))
	}
	if len(d.gutter.hunks) != 0 || d.gutter.provider != nil {
		t.Fatalf("expected no gutter hunks/provider before status loads, got hunks=%d provider=%+v", len(d.gutter.hunks), d.gutter.provider)
	}

	// Open the provider window so status loads on demand and triggers gutter markers.
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.awaitWithin(60*time.Second, "provider gutter hunks loaded", func() bool {
		return len(d.gutter.hunks) > 0 && d.gutter.provider != nil
	})
	if d.gutter.provider.vcs != "fakevcs" || d.gutter.provider.rel != "src/main.txt" {
		t.Fatalf("gutter provider = %+v, want fakevcs src/main.txt", d.gutter.provider)
	}
	if got := d.gutter.hunks[0].kind; got != editorview.GutterModified {
		t.Fatalf("first hunk kind = %v, want GutterModified", got)
	}

	// Edit and save src/main.txt; gutter markers must refresh from saved content.
	h.app.focusDocument(d.id)
	h.redraw()
	d.view.GoToLine(3)
	if err := h.driver.Type("\nextra saved line"); err != nil {
		t.Fatal(err)
	}
	h.app.saveDocument(p, d.id)
	h.await("saved line reflected in gutter hunk", func() bool {
		for _, hunk := range d.gutter.hunks {
			if hunk.change.ModifiedEnd >= 5 {
				return true
			}
		}
		return false
	})

	// Unversioned file shows Added markers against empty base; ignored & binary files show 0 markers.
	notesPath := filepath.Join(root, "notes.txt")
	h.app.openFile(p, notesPath)
	h.settleChain()
	dNotes := p.docs.byPath(notesPath)
	h.await("unversioned file gutter hunks", func() bool {
		return dNotes != nil && dNotes.gutter.provider != nil && len(dNotes.gutter.hunks) == 1 && dNotes.gutter.hunks[0].kind == editorview.GutterAdded
	})

	ignoredPath := filepath.Join(root, "ignored.txt")
	h.app.openFile(p, ignoredPath)
	h.settleChain()
	var dIgnored *document
	h.await("ignored file owned by provider with 0 hunks", func() bool {
		dIgnored = p.docs.byPath(ignoredPath)
		return dIgnored != nil && dIgnored.gutter.cancel == nil && dIgnored.gutter.provider != nil
	})
	if len(dIgnored.gutter.hunks) != 0 {
		t.Fatalf("ignored file must have 0 gutter hunks, got %+v", dIgnored.gutter.hunks)
	}

	blobPath := filepath.Join(root, "blob.bin")
	h.app.openFile(p, blobPath)
	h.settleChain()
	var dBlob *document
	h.await("binary baseContent file owned by provider with 0 hunks", func() bool {
		dBlob = p.docs.byPath(blobPath)
		return dBlob != nil && dBlob.gutter.cancel == nil && dBlob.gutter.provider != nil
	})
	if len(dBlob.gutter.hunks) != 0 {
		t.Fatalf("binary baseContent file must have 0 gutter hunks, got %+v", dBlob.gutter.hunks)
	}
}

func TestVcsGutterPeekAndMenuNavigateAndOpenProviderDiffWithoutStage(t *testing.T) {
	h, root, p := setupVcsGutterWorkspace(t, true, func(root string) {
		var working strings.Builder
		var base strings.Builder
		for i := 1; i <= 16; i++ {
			switch i {
			case 3:
				base.WriteString("old-line-3\n")
				working.WriteString("new-line-3\n")
			case 12:
				base.WriteString("line-12\n")
				working.WriteString("line-12\nadded-line-13\n")
			default:
				line := "steady-line\n"
				base.WriteString(line)
				working.WriteString(line)
			}
		}
		if err := os.WriteFile(filepath.Join(root, "src", "main.txt"), []byte(working.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		writeFakeVcsJSON(t, root, "base_contents.json", map[string]any{
			"src/main.txt": map[string]any{"content": base.String(), "binary": false},
		})
	})

	mainPath := filepath.Join(root, "src", "main.txt")
	h.app.openFile(p, mainPath)
	h.settleChain()
	d := p.docs.byPath(mainPath)
	h.await("provider hunks loaded for peek test", func() bool {
		return d != nil && d.gutter.provider != nil && len(d.gutter.hunks) == 2
	})
	h.app.focusDocument(d.id)
	h.redraw()

	// Click first gutter marker (line 3 -> 0-based line 2).
	h.click(gfx.Point{X: d.lastArea.X + 3, Y: d.view.LineTop(2) + d.view.LineHeight()/2})
	h.settle()
	if !d.gutter.peekOpen {
		t.Fatal("clicking plugin VCS gutter marker did not open peek popover")
	}
	if !h.shows("old-line-3") {
		t.Fatal("peek popover did not display original line text")
	}
	if _, hasStage := h.findPageHit(h.shared("desktop.git.gutter.stage")); hasStage {
		t.Fatal("plugin VCS gutter peek must not expose Stage This Change")
	}
	if _, hasDiff := h.findPageHit(h.shared("desktop.files.showDiff")); !hasDiff {
		t.Fatal("plugin VCS gutter peek missing Show Diff button")
	}

	// Step next from line 0 moves to first hunk (line 2), then second hunk (line 12), and
	// Previous steps back to line 2.
	h.clickNamed(h.shared("desktop.git.gutter.next"))
	h.settle()
	caretLine, _ := d.view.CaretUTF16()
	if caretLine != 2 {
		t.Fatalf("First Next Change caret line = %d, want 2", caretLine)
	}
	h.clickNamed(h.shared("desktop.git.gutter.next"))
	h.settle()
	caretLine, _ = d.view.CaretUTF16()
	if caretLine != 12 {
		t.Fatalf("Second Next Change caret line = %d, want 12", caretLine)
	}
	h.clickNamed(h.shared("desktop.git.gutter.previous"))
	h.settle()
	caretLine, _ = d.view.CaretUTF16()
	if caretLine != 2 {
		t.Fatalf("Previous Change caret line = %d, want 2", caretLine)
	}

	// Click Show Diff opens a provider diff tab and closes peek.
	h.clickNamed(h.shared("desktop.files.showDiff"))
	h.await("provider diff tab opened from gutter peek", func() bool {
		return len(p.diffs.list) == 1 && p.diffs.list[0].commit == "vcs:fakevcs" && !d.gutter.peekOpen
	})

	// Return to editor and verify gutter context menu.
	h.app.selectDocument(p, d.id)
	h.app.focusDocument(d.id)
	h.redraw()
	cell, ok := d.view.CaretRect()
	if !ok {
		t.Fatal("caret rect unavailable")
	}
	h.driver.ClickButton(cell.X-24, h.viewLineCenterY(d, 2), gfx.PointerButtonSecondary)
	h.settleChain()
	if !h.hasPopupMenuItem(h.shared("desktop.contextMenu.gitChange")) {
		t.Fatalf("gutter menu missing Change submenu: %v", h.topMenuItems())
	}
	if !h.hasPopupMenuItem(h.shared("desktop.contextMenu.showChangeMarkers")) {
		t.Fatalf("gutter menu missing VCS-neutral Show Change Markers toggle: %v", h.topMenuItems())
	}
	if h.hasPopupMenuItem(h.shared("desktop.git.settings.gutter")) {
		t.Fatal("plugin VCS gutter menu must not show Git-specific Show Git Change Markers label")
	}

	// Expand Change submenu and verify Show Change / Show Diff without Stage.
	h.popupClick(h.shared("desktop.contextMenu.gitChange"))
	h.settle()
	if !h.hasPopupMenuItem(h.shared("desktop.contextMenu.showGitChange")) || !h.hasPopupMenuItem(h.shared("desktop.files.showDiff")) {
		t.Fatalf("Change submenu missing expected items: %v", h.topMenuItems())
	}
	if h.hasPopupMenuItem(h.shared("desktop.git.gutter.stage")) {
		t.Fatal("plugin VCS Change submenu must not expose Stage This Change")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Toggle Show Change Markers off clears markers immediately; toggling back on via menu restores them.
	h.driver.ClickButton(cell.X-24, h.viewLineCenterY(d, 2), gfx.PointerButtonSecondary)
	h.settleChain()
	h.popupClick(h.shared("desktop.contextMenu.showChangeMarkers"))
	h.settle()
	if len(d.gutter.hunks) != 0 || d.gutter.provider != nil {
		t.Fatalf("toggling Show Change Markers off did not clear gutter: hunks=%+v provider=%+v", d.gutter.hunks, d.gutter.provider)
	}
	h.driver.ClickButton(cell.X-24, h.viewLineCenterY(d, 2), gfx.PointerButtonSecondary)
	h.settleChain()
	h.popupClick(h.shared("desktop.contextMenu.showChangeMarkers"))
	h.await("re-enabling change markers restores provider hunks", func() bool {
		return d.gutter.provider != nil && len(d.gutter.hunks) == 2
	})
}

func TestVcsGutterRespectsCoreOwnershipInNestedAndAmbiguousRepos(t *testing.T) {
	dir, err := filepath.EvalSymlinks(newTestRepository(t))
	if err != nil {
		t.Fatal(err)
	}
	nestedDir := filepath.Join(dir, "services", "legacy")
	ambigDir := filepath.Join(dir, "mixed")
	for _, sub := range []string{
		filepath.Join(nestedDir, ".fakevcs"),
		filepath.Join(ambigDir, ".git"),
		filepath.Join(ambigDir, ".fakevcs"),
	} {
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Commit mixed/a.txt in the outer Git repository and modify it on disk; Core vcs.ownerOf
	// assigns mixed/ to no root while unmapped, so outer Git must NOT leak gutter markers to it.
	ambigFile := filepath.Join(ambigDir, "a.txt")
	if err := os.WriteFile(ambigFile, []byte("ambig-old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "mixed/a.txt")
	gitRun(t, dir, "commit", "-m", "add ambiguous sample")
	if err := os.WriteFile(ambigFile, []byte("ambig-new\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	writeFakeVcsJSON(t, nestedDir, "capabilities.json", map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0,
	})
	writeFakeVcsJSON(t, nestedDir, "changes.json", []map[string]any{
		{"path": "main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
	})
	writeFakeVcsJSON(t, nestedDir, "base_contents.json", map[string]any{
		"main.txt": map[string]any{"content": "base line\nsecond line\n", "binary": false},
	})
	nestedFile := filepath.Join(nestedDir, "main.txt")
	if err := os.WriteFile(nestedFile, []byte("base line\nnested changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newVcsAndGitHarness(t, vcsFixtureManifest)
	h.open(dir)
	if err := h.driver.Resize(1280, 1000); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.app.reloadPluginLanguages()
	h.settleChain()
	p := h.app.project
	h.awaitWithin(20*time.Second, "nested and ambiguous detection and outer git load", func() bool {
		return p.vcs.detected && !p.vcs.detecting && len(p.vcs.detection.Roots) >= 2 && p.git.isRepository()
	})
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.awaitWithin(60*time.Second, "nested provider status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		st := view.roots["services/legacy"]
		return st != nil && !st.loading && st.status != nil
	})

	outerFile := filepath.Join(dir, "changed.txt")
	h.app.openFile(p, outerFile)
	h.settleChain()
	dOuter := p.docs.byPath(outerFile)
	h.await("outer Git file gutter loaded", func() bool {
		return dOuter != nil && len(dOuter.gutter.hunks) == 1 && dOuter.gutter.provider == nil
	})

	h.app.openFile(p, nestedFile)
	h.settleChain()
	dNested := p.docs.byPath(nestedFile)
	h.await("nested plugin VCS file gutter loaded", func() bool {
		return dNested != nil && dNested.gutter.provider != nil && len(dNested.gutter.hunks) == 1
	})
	if dNested.gutter.provider.vcs != "fakevcs" || dNested.gutter.provider.rootID != "services/legacy" || dNested.gutter.hunks[0].kind != editorview.GutterModified {
		t.Fatalf("nested gutter unexpected: provider=%+v hunks=%+v", dNested.gutter.provider, dNested.gutter.hunks)
	}

	h.app.openFile(p, ambigFile)
	h.settleChain()
	dAmbig := p.docs.byPath(ambigFile)
	if len(dAmbig.gutter.hunks) != 0 || dAmbig.gutter.provider != nil {
		t.Fatalf("unmapped ambiguous file must not receive enclosing Git gutter markers: provider=%+v hunks=%+v", dAmbig.gutter.provider, dAmbig.gutter.hunks)
	}

	// Disabling the last VCS plugin while root detection is in flight reconciles stale visible Git markers.
	h.app.selectDocument(p, dOuter.id)
	h.settle()
	dOuter.gutter.hunks = nil
	dOuter.gutter.stale = true
	p.vcs.detecting = true
	h.app.setPluginTools(nil, nil)
	h.await("disabling last VCS plugin refreshes stale Git gutter", func() bool {
		return !dOuter.gutter.stale && len(dOuter.gutter.hunks) == 1
	})
}

func TestVcsGutterLazyBackgroundTabSafeModeErrorAndCleanSync(t *testing.T) {
	h, root, p := setupVcsGutterWorkspace(t, true)
	mainPath := filepath.Join(root, "src", "main.txt")
	notesPath := filepath.Join(root, "notes.txt")
	h.app.openFile(p, mainPath)
	h.settleChain()
	h.app.openFile(p, notesPath)
	h.settleChain()
	dMain := p.docs.byPath(mainPath)
	dNotes := p.docs.byPath(notesPath)
	h.await("notes foreground gutter loaded", func() bool {
		return dNotes != nil && dNotes.gutter.provider != nil && len(dNotes.gutter.hunks) == 1
	})

	// Clear main hunks, simulate status refresh while main is in background: main is marked stale
	// and refreshes lazily when selected.
	dMain.gutter.hunks = nil
	dMain.gutter.stale = false
	target, ok := p.vcsTarget(vcsFixtureID, h.app.vcsWindowsShown()[0])
	if !ok {
		t.Fatal("missing fixture target")
	}
	h.app.refreshVcsStatus(p, target)
	h.await("background tab marked stale after status refresh", func() bool {
		return !target.state.loading && dMain.gutter.stale
	})
	if len(dMain.gutter.hunks) != 0 {
		t.Fatalf("background tab should wait for selection before refreshing, got %+v", dMain.gutter.hunks)
	}
	h.app.selectDocument(p, dMain.id)
	h.await("lazy refresh populated selected tab gutter", func() bool {
		return !dMain.gutter.stale && dMain.gutter.provider != nil && len(dMain.gutter.hunks) > 0
	})

	// Error reading baseContent preserves prior markers and logs background failure.
	priorCount := len(dMain.gutter.hunks)
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	writeFakeVcsJSON(t, root, "base_contents.json", map[string]any{
		"src/main.txt": map[string]any{"error": "injected baseContent failure"},
	})
	h.app.refreshGitGutter(p, dMain)
	h.await("baseContent failure logged and gutter request settled", func() bool {
		return dMain.gutter.cancel == nil && hasLoggedEvent(logger, backgroundFailedEvent, "vcs_gutter", "")
	})
	if len(dMain.gutter.hunks) != priorCount {
		t.Fatalf("baseContent failure dropped prior markers: got %d, want %d", len(dMain.gutter.hunks), priorCount)
	}

	// Check-in drops src/main.txt from status and refreshes cleanly: markers and open peek clear.
	h.app.openGitGutterPeek(p, dMain, dMain.gutter.hunks[0], 1)
	if !dMain.gutter.peekOpen {
		t.Fatal("expected peekOpen before check-in")
	}
	h.app.executeVcsCommit(p, target, []string{"src/main.txt"}, "clean src/main.txt")
	h.await("check-in clears src/main.txt gutter markers and peek", func() bool {
		return !target.view.isBusy() && !target.state.loading && len(dMain.gutter.hunks) == 0 && !dMain.gutter.peekOpen
	})

	// Open peek on notes.txt, then revoking trust clears markers and closes peek.
	h.app.selectDocument(p, dNotes.id)
	h.await("notes gutter ready before safe mode", func() bool {
		return len(dNotes.gutter.hunks) == 1
	})
	h.app.openGitGutterPeek(p, dNotes, dNotes.gutter.hunks[0], 0)
	if !dNotes.gutter.peekOpen {
		t.Fatal("expected notes peekOpen before trust revocation")
	}
	h.app.applyProjectTrust(p, false)
	h.settleChain()
	if len(dNotes.gutter.hunks) != 0 || dNotes.gutter.peekOpen || dNotes.gutter.provider != nil {
		t.Fatalf("safe mode must clear provider gutter markers and close peek: hunks=%d peekOpen=%v provider=%+v",
			len(dNotes.gutter.hunks), dNotes.gutter.peekOpen, dNotes.gutter.provider)
	}

	// Re-trusting, loading status, and calling invalidateVcs clears provider gutter markers too.
	h.app.applyProjectTrust(p, true)
	h.awaitWithin(20*time.Second, "re-trusted vcs roots detected", func() bool {
		return p.vcs.detected && !p.vcs.detecting && len(p.vcs.detection.Roots) > 0
	})
	target, ok = p.vcsTarget(vcsFixtureID, h.app.vcsWindowsShown()[0])
	if !ok {
		t.Fatal("missing fixture target after re-trust")
	}
	h.app.refreshVcsStatus(p, target)
	h.awaitWithin(60*time.Second, "notes gutter restored after re-trust", func() bool {
		return dNotes.gutter.provider != nil && len(dNotes.gutter.hunks) == 1
	})
	// Close the VCS tool window so the next frame does not auto-redetect, then invalidateVcs
	// and verify provider gutter markers and peek clear without pre-starting a session.
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, false))
	h.settle()
	h.app.invalidateVcs(p)
	h.settleChain()
	if len(dNotes.gutter.hunks) != 0 || dNotes.gutter.provider != nil || dNotes.gutter.peekOpen {
		t.Fatalf("invalidateVcs must clear provider gutter markers: hunks=%d provider=%+v peekOpen=%v",
			len(dNotes.gutter.hunks), dNotes.gutter.provider, dNotes.gutter.peekOpen)
	}
}

type vcsGutterControlledKernel struct {
	*testKernel
	mu             sync.Mutex
	gitDiffFn      func(context.Context, core.GitDiffRequest) ([]core.GitDiffFile, error)
	vcsOwnerOfFn   func(context.Context, []string, []string, []string) ([]core.VcsFileOwner, error)
	compareTextsFn func(context.Context, string, string) (core.GitDiffFile, error)
}

func (k *vcsGutterControlledKernel) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	return k.testKernel.Client.GitStatus(ctx, root)
}

func (k *vcsGutterControlledKernel) GitDiff(ctx context.Context, req core.GitDiffRequest) ([]core.GitDiffFile, error) {
	k.mu.Lock()
	fn := k.gitDiffFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return k.testKernel.GitDiff(ctx, req)
}

func (k *vcsGutterControlledKernel) VcsOwnerOf(ctx context.Context, roots, ambiguous, paths []string) ([]core.VcsFileOwner, error) {
	k.mu.Lock()
	fn := k.vcsOwnerOfFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, roots, ambiguous, paths)
	}
	return k.testKernel.VcsOwnerOf(ctx, roots, ambiguous, paths)
}

func (k *vcsGutterControlledKernel) CompareTexts(ctx context.Context, oldText, newText string) (core.GitDiffFile, error) {
	k.mu.Lock()
	fn := k.compareTextsFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, oldText, newText)
	}
	return k.testKernel.CompareTexts(ctx, oldText, newText)
}

func TestVcsGutterCancelsInFlightGitDiffWithoutMarkersOrErrorLog(t *testing.T) {
	dir, err := filepath.EvalSymlinks(newTestRepository(t))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "changed.txt")
	logger := &treeRecordingLog{}
	kernel := &vcsGutterControlledKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	h.app.logSink = logger
	h.open(dir)
	p := h.app.project
	h.awaitWithin(10*time.Second, "git repository loaded", func() bool {
		return p.git.loaded && p.git.isRepository()
	})
	h.app.openFile(p, file)
	h.settleChain()
	d := p.docs.byPath(file)
	if d == nil {
		t.Fatal("missing opened document")
	}

	// Reset markers, start a gated GitDiff that returns stale hunks after cancel, and verify
	// starting VCS root detection cancels and drops it via gen++ without writing markers.
	h.app.clearDocumentGutter(d)
	var entered atomic.Bool
	var cancelled atomic.Bool
	release := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	kernel.mu.Lock()
	kernel.gitDiffFn = func(ctx context.Context, _ core.GitDiffRequest) ([]core.GitDiffFile, error) {
		entered.Store(true)
		h.app.invalidator.Invalidate()
		<-ctx.Done()
		cancelled.Store(true)
		h.app.invalidator.Invalidate()
		<-release
		lineOne := 1
		return []core.GitDiffFile{{
			Path: "changed.txt",
			Lines: []core.GitDiffLine{{
				LineType: "added",
				Content:  "added",
				NewLine:  &lineOne,
			}},
		}}, nil
	}
	kernel.mu.Unlock()

	h.app.refreshGitGutter(p, d)
	h.await("in-flight GitDiff entered", entered.Load)
	p.vcs.detecting = true
	h.app.refreshGitGutterWithStatusShortcut(p, d, false)
	if !d.gutter.stale {
		t.Fatal("expected d.gutter.stale during p.vcs.detecting")
	}
	h.await("GitDiff context cancelled during detecting", cancelled.Load)
	releaseOnce.Do(func() { close(release) })
	h.settleChain()
	if len(d.gutter.hunks) != 0 {
		t.Fatalf("cancelled GitDiff must not write markers while detecting: %+v", d.gutter.hunks)
	}
	if hasLoggedEvent(logger, backgroundFailedEvent, "git_gutter", "") {
		t.Fatalf("cancelled GitDiff during detecting must not log git_gutter failure: %+v", logger.events)
	}

	// Repeat with safe-mode trust revocation cancelling an in-flight GitDiff that returns context.Canceled.
	p.vcs.detecting = false
	d.gutter.stale = false
	var entered2 atomic.Bool
	var cancelled2 atomic.Bool
	release2 := make(chan struct{})
	var release2Once sync.Once
	t.Cleanup(func() { release2Once.Do(func() { close(release2) }) })
	kernel.mu.Lock()
	kernel.gitDiffFn = func(ctx context.Context, _ core.GitDiffRequest) ([]core.GitDiffFile, error) {
		entered2.Store(true)
		h.app.invalidator.Invalidate()
		<-ctx.Done()
		cancelled2.Store(true)
		h.app.invalidator.Invalidate()
		<-release2
		return nil, ctx.Err()
	}
	kernel.mu.Unlock()

	h.app.refreshGitGutter(p, d)
	h.await("second in-flight GitDiff entered", entered2.Load)
	h.app.applyProjectTrust(p, false)
	h.await("GitDiff context cancelled on trust revocation", cancelled2.Load)
	release2Once.Do(func() { close(release2) })
	h.settleChain()
	if len(d.gutter.hunks) != 0 {
		t.Fatalf("safe-mode cancelled GitDiff must keep 0 markers: %+v", d.gutter.hunks)
	}
	if hasLoggedEvent(logger, backgroundFailedEvent, "git_gutter", "") {
		t.Fatalf("cancelled GitDiff under safe mode must not log git_gutter failure: %+v", logger.events)
	}
}

func TestVcsGutterLogsDeadlineExceededAndIgnoresCancel(t *testing.T) {
	h, root, p := setupVcsGutterWorkspace(t, true)
	notesPath := filepath.Join(root, "notes.txt")
	h.app.openFile(p, notesPath)
	h.settleChain()
	var dNotes *document
	h.await("notes gutter loaded", func() bool {
		dNotes = p.docs.byPath(notesPath)
		return dNotes != nil && dNotes.gutter.provider != nil && len(dNotes.gutter.hunks) == 1
	})

	logger := &treeRecordingLog{}
	h.app.logSink = logger
	kernel := &vcsGutterControlledKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h.app.kernel = kernel

	// 1. VcsOwnerOf timeout (context.DeadlineExceeded) must be logged as vcs_owner_of failure.
	kernel.mu.Lock()
	kernel.vcsOwnerOfFn = func(context.Context, []string, []string, []string) ([]core.VcsFileOwner, error) {
		return nil, context.DeadlineExceeded
	}
	kernel.mu.Unlock()
	h.app.refreshGitGutter(p, dNotes)
	h.await("vcs_owner_of DeadlineExceeded logged", func() bool {
		return dNotes.gutter.cancel == nil && hasLoggedEvent(logger, backgroundFailedEvent, "vcs_owner_of", "")
	})

	// 2. VcsOwnerOf cancellation (context.Canceled) must be ignored cleanly without logging.
	logger.mu.Lock()
	logger.events = nil
	logger.mu.Unlock()
	var ownerEntered atomic.Bool
	var ownerDone atomic.Bool
	kernel.mu.Lock()
	kernel.vcsOwnerOfFn = func(ctx context.Context, _, _, _ []string) ([]core.VcsFileOwner, error) {
		ownerEntered.Store(true)
		h.app.invalidator.Invalidate()
		<-ctx.Done()
		ownerDone.Store(true)
		h.app.invalidator.Invalidate()
		return nil, ctx.Err()
	}
	kernel.mu.Unlock()
	h.app.refreshGitGutter(p, dNotes)
	h.await("VcsOwnerOf entered", ownerEntered.Load)
	dNotes.gutter.cancelPending()
	h.await("VcsOwnerOf cancelled", ownerDone.Load)
	h.settleChain()
	if hasLoggedEvent(logger, backgroundFailedEvent, "vcs_owner_of", "") {
		t.Fatalf("cancelled VcsOwnerOf must not log failure: %+v", logger.events)
	}

	// 3. CompareTexts timeout (context.DeadlineExceeded) in refreshVcsDocumentGutter must log vcs_gutter.
	kernel.mu.Lock()
	kernel.vcsOwnerOfFn = nil
	kernel.compareTextsFn = func(context.Context, string, string) (core.GitDiffFile, error) {
		return core.GitDiffFile{}, context.DeadlineExceeded
	}
	kernel.mu.Unlock()
	h.app.refreshGitGutter(p, dNotes)
	h.await("vcs_gutter DeadlineExceeded logged", func() bool {
		return dNotes.gutter.cancel == nil && hasLoggedEvent(logger, backgroundFailedEvent, "vcs_gutter", "")
	})

	// 4. CompareTexts cancellation (context.Canceled) in refreshVcsDocumentGutter must not log vcs_gutter.
	logger.mu.Lock()
	logger.events = nil
	logger.mu.Unlock()
	var cmpEntered atomic.Bool
	var cmpDone atomic.Bool
	kernel.mu.Lock()
	kernel.compareTextsFn = func(ctx context.Context, _, _ string) (core.GitDiffFile, error) {
		cmpEntered.Store(true)
		h.app.invalidator.Invalidate()
		<-ctx.Done()
		cmpDone.Store(true)
		h.app.invalidator.Invalidate()
		return core.GitDiffFile{}, ctx.Err()
	}
	kernel.mu.Unlock()
	h.app.refreshGitGutter(p, dNotes)
	h.await("CompareTexts entered", cmpEntered.Load)
	dNotes.gutter.cancelPending()
	h.await("CompareTexts cancelled", cmpDone.Load)
	h.settleChain()
	if hasLoggedEvent(logger, backgroundFailedEvent, "vcs_gutter", "") {
		t.Fatalf("cancelled CompareTexts must not log vcs_gutter failure: %+v", logger.events)
	}
}
