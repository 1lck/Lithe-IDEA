package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

type vcsAndGitKernel struct {
	*testKernel
}

func (k *vcsAndGitKernel) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	return k.testKernel.Client.GitStatus(ctx, root)
}

func newVcsAndGitHarness(t *testing.T, manifest string) *harness {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	preferences := store.At(dir)
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, "dev.lithe.test.provider-tests", "1.0.0")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.Open(executable)
	if err != nil {
		t.Fatal(err)
	}
	target, err := os.OpenFile(filepath.Join(installed, "provider"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		source.Close()
		t.Fatal(err)
	}
	_, copyErr := io.Copy(target, source)
	closeTargetErr := target.Close()
	closeSourceErr := source.Close()
	if copyErr != nil || closeTargetErr != nil || closeSourceErr != nil {
		t.Fatalf("copy provider: %v, close: %v, %v", copyErr, closeTargetErr, closeSourceErr)
	}
	if err := pluginstate.New(preferences).SetEnabled("dev.lithe.test.provider-tests", true); err != nil {
		t.Fatal(err)
	}
	kernel := &vcsAndGitKernel{testKernel: &testKernel{Client: core.NewClient()}}
	return newHarnessWithOptions(t, Options{
		Kernel:                  kernel,
		PluginKernel:            pluginservice.Kernel(kernel),
		PluginRoot:              pluginRoot,
		Store:                   preferences,
		Languages:               []string{"zh-Hans"},
		PluginInitializeTimeout: 60 * time.Second,
	})
}

func setupVcsFixtureWorkspace(t *testing.T, caps map[string]int, extra ...func(root string)) (*harness, string, *project, *vcsView, *vcsRootView) {
	t.Helper()
	h := providerTestsHarnessWith(t, vcsFixtureManifest)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".fakevcs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.txt"), []byte("base line\nsecond line\nlocal wip line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("untracked notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if caps != nil {
		raw, err := json.Marshal(caps)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".fakevcs", "capabilities.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, fn := range extra {
		fn(root)
	}
	h.open(root)
	if err := h.driver.Resize(1280, 1200); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project
	awaitStateWithin(t, h, 20*time.Second, "plugin VCS window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok
	})
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	var view *vcsView
	var state *vcsRootView
	awaitStateWithin(t, h, 60*time.Second, "provider status", func() bool {
		view = p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		state = view.roots[view.root]
		return state != nil && !state.loading && (state.status != nil || state.failure != "")
	})
	if state.failure != "" || view.failure != "" {
		t.Fatalf("provider status failed: %q %q", state.failure, view.failure)
	}
	h.settle()
	return h, root, p, view, state
}

func readVcsRawRequest(t *testing.T, root, name string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".fakevcs", name))
	if err != nil {
		t.Fatalf("missing recorded request %s: %v", name, err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode %s: %v", name, err)
	}
	return out
}

func TestVcsFileHistoryAndAnnotateCapabilityGating(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0,
	}
	h, root, p, _, _ := setupVcsFixtureWorkspace(t, caps)

	// Toolbar must not show Show History or Annotate buttons when capabilities are not negotiated.
	for _, label := range []string{h.shared("desktop.files.showHistory"), h.shared("git.blame.annotate")} {
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Label == label && !hit.IsLabel {
				t.Fatalf("toolbar unexpectedly exposed %q without capability", label)
			}
		}
	}

	// Change row context menu must not offer Show History or Annotate without capabilities.
	h.rightClickNamed("src/main.txt")
	if h.hasPopupMenuItem(h.shared("desktop.files.showHistory")) || h.hasPopupMenuItem(h.shared("git.blame.annotate")) {
		t.Fatalf("change row menu unexpectedly offered fileHistory/annotate without capabilities: %v", h.topMenuItems())
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Editor context menu and gutter menu must omit Show History / Annotate without capabilities.
	mainPath := filepath.Join(root, "src", "main.txt")
	h.app.openFile(p, mainPath)
	h.settleChain()
	d := p.docs.byPath(mainPath)
	if d == nil {
		t.Fatal("expected src/main.txt to open")
	}
	h.app.focusDocument(d.id)
	h.redraw()
	cell, ok := d.view.CaretRect()
	if !ok {
		t.Fatal("editor did not paint caret")
	}
	h.driver.ClickButton(cell.X+20, cell.Y+cell.Height/2, gfx.PointerButtonSecondary)
	h.settleChain()
	if h.hasPopupMenuItem("Fake VCS") {
		h.popupClick("Fake VCS")
		h.settle()
		if h.hasPopupMenuItem(h.shared("desktop.files.showHistory")) || h.hasPopupMenuItem(h.shared("git.blame.annotate")) {
			t.Fatalf("provider submenu offered unnegotiated actions: %v", h.topMenuItems())
		}
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Gutter menu must also omit Annotate without annotate capability.
	h.driver.ClickButton(cell.X-24, cell.Y+cell.Height/2, gfx.PointerButtonSecondary)
	h.settleChain()
	if h.hasPopupMenuItem(h.shared("git.blame.annotate")) {
		t.Fatal("gutter menu unexpectedly offered Annotate without capability")
	}
}

func TestVcsFileHistoryLoadsPaginatesAndClears(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "fileHistory": 0, "annotate": 0,
	}
	h, root, _, view, state := setupVcsFixtureWorkspace(t, caps)

	// Trigger single-file history from change row context menu.
	h.rightClickNamed("src/main.txt")
	if !h.hasPopupMenuItem(h.shared("desktop.files.showHistory")) {
		t.Fatalf("change row menu missing Show History (%q), items=%v", h.shared("desktop.files.showHistory"), h.topMenuItems())
	}
	h.popupClick(h.shared("desktop.files.showHistory"))
	h.await("file history page 1", func() bool {
		return view.tab == vcsTabHistory && state.historyLoaded && !state.historyLoading && len(state.history) == 1
	})
	req := readVcsRawRequest(t, root, "fileHistory.json")
	if req["path"] != "src/main.txt" {
		t.Fatalf("fileHistory request path = %v, want src/main.txt", req["path"])
	}
	if !h.shows("Update output line") || !h.shows("src/main.txt") {
		t.Fatal("file history view did not display scope or page 1 entry")
	}

	// Paginate using Load More.
	h.clickNamed(h.shared("native.loadMore"))
	h.await("file history page 2", func() bool {
		return !state.historyLoading && len(state.history) == 2 && state.cursor == nil
	})
	if !h.shows("Add base implementation") {
		t.Fatal("page 2 entry missing after Load More")
	}

	// Cyclic cursor guard stops repeated cursor loops cleanly.
	if err := os.WriteFile(filepath.Join(root, ".fakevcs", "fileHistory_mode.txt"), []byte("cyclic"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.clickNamed(h.shared("desktop.gitReview.refresh"))
	h.await("cyclic page 1", func() bool {
		return !state.historyLoading && state.cursor != nil && *state.cursor == "loop-cursor"
	})
	h.clickNamed(h.shared("native.loadMore"))
	h.await("cyclic cursor cleared", func() bool {
		return !state.historyLoading && state.cursor == nil
	})

	// Clear file history scope returns to working copy history.
	if err := os.Remove(filepath.Join(root, ".fakevcs", "fileHistory_mode.txt")); err != nil {
		t.Fatal(err)
	}
	h.clickNamed(h.shared("desktop.vcs.showAllHistory"))
	h.await("all working copy history", func() bool {
		return !state.historyLoading && state.historyLoaded && len(state.history) == 1 && h.shows("Initial import")
	})
}

func TestVcsFileHistoryOnlyWithoutRepoHistory(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "fileHistory": 0,
	}
	h, _, _, view, state := setupVcsFixtureWorkspace(t, caps)
	if h.shows(h.shared("native.history")) {
		t.Fatal("History tab unexpectedly shown before fileHistory when repository history capability is absent")
	}

	h.rightClickNamed("src/main.txt")
	h.popupClick(h.shared("desktop.files.showHistory"))
	h.await("fileHistory-only page 1", func() bool {
		return view.tab == vcsTabHistory && state.historyLoaded && !state.historyLoading && len(state.history) == 1
	})
	h.clickNamed(h.shared("native.loadMore"))
	h.await("fileHistory-only page 2", func() bool {
		return !state.historyLoading && len(state.history) == 2 && state.cursor == nil
	})
	if !h.shows("Add base implementation") || !h.shows(h.shared("desktop.vcs.closeFileHistory")) {
		t.Fatal("expected Close File History button and page 2 entry for fileHistory-only provider")
	}
	h.clickNamed(h.shared("desktop.vcs.closeFileHistory"))
	h.settle()
	if view.tab == vcsTabHistory || state.historyPath != "" {
		t.Fatalf("expected Close to exit History tab, got tab=%d path=%q", view.tab, state.historyPath)
	}
}

func TestVcsEditorAnnotateHoverJumpMenuAndModal(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "fileHistory": 0, "annotate": 0,
	}
	h, root, p, view, state := setupVcsFixtureWorkspace(t, caps)
	mainPath := filepath.Join(root, "src", "main.txt")
	h.app.openFile(p, mainPath)
	h.settleChain()
	d := p.docs.byPath(mainPath)
	if d == nil {
		t.Fatal("expected src/main.txt to open")
	}
	h.app.focusDocument(d.id)
	h.redraw()
	textLeftBefore := d.view.TextLeft()

	// Toggle Annotate ON via editor context menu -> Fake VCS -> Annotate.
	cell, ok := d.view.CaretRect()
	if !ok {
		t.Fatal("caret rect unavailable")
	}
	h.driver.ClickButton(cell.X+20, cell.Y+cell.Height/2, gfx.PointerButtonSecondary)
	h.settleChain()
	if !h.hasPopupMenuItem("Fake VCS") {
		t.Fatalf("editor context menu missing Fake VCS submenu; items=%v", h.topMenuItems())
	}
	h.popupClick("Fake VCS")
	h.settle()
	h.popupClick(h.shared("git.blame.annotate"))
	h.await("provider annotations loaded", func() bool {
		return d.annotate.active && !d.annotate.loading && len(d.annotate.blocks) == 3
	})
	h.redraw()
	if !d.view.BlameGutterActive() || d.view.TextLeft() <= textLeftBefore {
		t.Fatalf("expected active annotation gutter expanding textLeft: active=%v before=%v after=%v", d.view.BlameGutterActive(), textLeftBefore, d.view.TextLeft())
	}
	req := readVcsRawRequest(t, root, "annotate.json")
	if req["path"] != "src/main.txt" {
		t.Fatalf("annotate request path = %v, want src/main.txt", req["path"])
	}

	// Hover over line 0 (rev r6, RFC3339 date, multi-line message) and verify floating card.
	blameX := textLeftBefore + 24
	line0Y := d.view.LineTop(0) + d.view.LineHeight()/2
	if err := h.driver.Move(blameX, line0Y); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.redraw()
	if !d.annotate.hoverOpen || !h.shows("r6") || !h.shows("Add base implementation") || !h.shows(h.shared("desktop.git.blame.clickToView")) {
		t.Fatalf("hover card missing expected content: hoverOpen=%v", d.annotate.hoverOpen)
	}

	// Right-click on committed annotation block: Close Annotations, Show in History, Copy Revision Number; NO Show Line History, NO Show Diff.
	if err := h.driver.ClickButton(blameX, line0Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	for _, key := range []string{"git.blame.hide", "desktop.git.blame.showInLog", "git.blame.copyRevision"} {
		if !h.hasPopupMenuItem(h.shared(key)) {
			t.Fatalf("committed provider annotation gutter menu missing %q (%s): %v", h.shared(key), key, h.topMenuItems())
		}
	}
	for _, key := range []string{"desktop.editorMenu.lineHistory", "git.blame.showDiff"} {
		if h.hasPopupMenuItem(h.shared(key)) {
			t.Fatalf("committed provider annotation gutter menu unexpectedly showed %q", h.shared(key))
		}
	}
	h.popupClick(h.shared("git.blame.copyRevision"))
	h.settle()
	if got := h.driver.Clipboard(); got != "6" {
		t.Fatalf("clipboard = %q, want opaque revision ID 6", got)
	}

	// Primary click on line 0 (rev 6) opens provider History tab on page 2 and selects r6.
	h.click(gfx.Point{X: blameX, Y: line0Y})
	h.await("history jumped to r6", func() bool {
		return view.tab == vcsTabHistory && !state.historyLoading && state.revision >= 0 && state.revision < len(state.history) && state.history[state.revision].Revision.ID == "6"
	})

	// Primary click on line 2 (uncommitted null) opens read-only VCS diff against baseContent.
	workingCopy := root
	for _, candidate := range p.vcs.detection.Roots {
		if candidate.ID == view.root {
			workingCopy = candidate.Path
			break
		}
	}
	line2Y := d.view.LineTop(2) + d.view.LineHeight()/2
	h.click(gfx.Point{X: blameX, Y: line2Y})
	h.await("uncommitted VCS diff opened", func() bool {
		diff := p.diffs.showing(workingCopy, "vcs:fakevcs", "src/main.txt")
		return diff != nil && diff.file != nil
	})

	// Return focus to src/main.txt tab and right-click uncommitted line 2: shows Show Diff, hides Show in History / Copy Revision.
	h.app.selectDocument(p, d.id)
	h.redraw()
	line2Y = d.view.LineTop(2) + d.view.LineHeight()/2
	if err := h.driver.ClickButton(blameX, line2Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.hasPopupMenuItem(h.shared("git.blame.showDiff")) {
		t.Fatalf("uncommitted provider annotation gutter menu missing Show Diff: %v", h.topMenuItems())
	}
	if h.hasPopupMenuItem(h.shared("desktop.git.blame.showInLog")) || h.hasPopupMenuItem(h.shared("git.blame.copyRevision")) {
		t.Fatal("uncommitted annotation block must not offer Show in History or Copy Revision")
	}
	h.popupClick(h.shared("git.blame.hide"))
	h.settle()
	if d.view.BlameGutterActive() {
		t.Fatal("expected Close Annotations to turn off gutter")
	}

	// Verify Annotations modal via VCS tool window toolbar button (switch back to Changes tab first).
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.clickNamed(h.shared("native.changes"))
	h.settle()
	h.clickNamed("src/main.txt")
	h.settle()
	h.clickNamed(h.shared("git.blame.annotate"))
	h.await("provider blame modal loaded", func() bool {
		return p.review.blame.open && !p.review.blame.loading
	})
	if p.review.blame.err != "" || len(p.review.blame.lines) != 3 || !h.shows("r6") || !h.shows("2026-11-01 10:00:00") {
		t.Fatalf("blame modal = err=%q lines=%+v", p.review.blame.err, p.review.blame.lines)
	}
	h.clickNamed(h.shared("desktop.gitReview.close"))
	h.settle()

	// Project Tree context menu on src/main.txt offers Fake VCS -> Show History / Annotate.
	h.app.reduceChrome(core.SetChromeOpen(itemProject, true))
	h.settle()
	if dirNode := p.tree.find("src"); dirNode != nil && !dirNode.expanded {
		h.app.toggleFolder(p, dirNode)
		h.settle()
	}
	h.await("src/main.txt tree node", func() bool { return p.tree.find("src/main.txt") != nil })
	h.rightClickAt(h.treeRowHit("main.txt").Bounds)
	h.settleChain()
	if !h.hasPopupMenuItem("Fake VCS") {
		t.Fatalf("project tree context menu missing Fake VCS submenu; items=%v", h.topMenuItems())
	}
	h.popupClick("Fake VCS")
	h.settle()
	if !h.hasPopupMenuItem(h.shared("desktop.files.showHistory")) || !h.hasPopupMenuItem(h.shared("git.blame.annotate")) {
		t.Fatalf("tree Fake VCS submenu missing items: %v", h.topMenuItems())
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Editor tab context menu opens Fake VCS -> Annotate modal (since tab passes d=nil).
	h.rightClickAt(h.tabHit("main.txt"))
	h.settleChain()
	if !h.hasPopupMenuItem("Fake VCS") {
		t.Fatalf("editor tab context menu missing Fake VCS submenu; items=%v", h.topMenuItems())
	}
	h.popupClick("Fake VCS")
	h.settle()
	h.popupClick(h.shared("git.blame.annotate"))
	h.await("tab menu provider blame modal loaded", func() bool {
		return p.review.blame.open && !p.review.blame.loading
	})
	h.clickNamed(h.shared("desktop.gitReview.close"))
	h.settle()

	// Toggle annotation gutter ON from editor gutter menu, verify document save auto-refresh, and verify invalidateVcs closes it.
	h.app.selectDocument(p, d.id)
	h.redraw()
	cell, ok = d.view.CaretRect()
	if !ok {
		t.Fatal("caret rect unavailable before gutter toggle")
	}
	h.driver.ClickButton(cell.X-24, cell.Y+cell.Height/2, gfx.PointerButtonSecondary)
	h.settleChain()
	if !h.hasPopupMenuItem(h.shared("git.blame.annotate")) {
		t.Fatalf("gutter menu missing Annotate; items=%v", h.topMenuItems())
	}
	h.popupClick(h.shared("git.blame.annotate"))
	h.await("gutter menu toggled annotate ON", func() bool {
		return d.annotate.active && !d.annotate.loading && len(d.annotate.blocks) == 3
	})
	beforeCountBytes, err := os.ReadFile(filepath.Join(root, ".fakevcs", "annotate_count.txt"))
	if err != nil {
		t.Fatal(err)
	}
	beforeCount, err := strconv.Atoi(strings.TrimSpace(string(beforeCountBytes)))
	if err != nil {
		t.Fatal(err)
	}
	h.app.focusDocument(d.id)
	h.redraw()
	cell, ok = d.view.CaretRect()
	if !ok {
		t.Fatal("caret rect unavailable after gutter toggle")
	}
	h.click(gfx.Point{X: cell.X + 4, Y: cell.Y + cell.Height/2})
	if err := h.driver.Type(" "); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !d.dirty() {
		t.Fatal("expected editor edit to mark document dirty before save")
	}
	h.app.saveDocument(p, d.id)
	h.await("annotate refreshed on save", func() bool {
		raw, err := os.ReadFile(filepath.Join(root, ".fakevcs", "annotate_count.txt"))
		if err != nil {
			return false
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		return err == nil && n > beforeCount
	})
	h.app.invalidateVcs(p)
	h.settle()
	if d.annotate.active || d.view.BlameGutterActive() {
		t.Fatal("expected invalidateVcs to close active provider annotation gutter")
	}
}

func TestVcsNestedFileMenuOwnershipAndSafeMode(t *testing.T) {
	dir := newTestRepository(t)
	nestedDir := filepath.Join(dir, "services", "legacy")
	ambigDir := filepath.Join(dir, "mixed")
	for _, d := range []string{
		filepath.Join(nestedDir, ".fakevcs"),
		filepath.Join(ambigDir, ".git"),
		filepath.Join(ambigDir, ".fakevcs"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	caps := map[string]int{"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "fileHistory": 0, "annotate": 0}
	rawCaps, _ := json.Marshal(caps)
	if err := os.WriteFile(filepath.Join(nestedDir, ".fakevcs", "capabilities.json"), rawCaps, 0o600); err != nil {
		t.Fatal(err)
	}
	nestedFile := filepath.Join(nestedDir, "main.txt")
	ambigFile := filepath.Join(ambigDir, "a.txt")
	if err := os.WriteFile(nestedFile, []byte("base line\nsecond line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ambigFile, []byte("ambiguous\n"), 0o600); err != nil {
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
	h.await("nested and ambiguous detection and outer git load", func() bool {
		return p.vcs.detected && !p.vcs.detecting && len(p.vcs.detection.Roots) >= 2 && p.git.isRepository()
	})

	// Nested plugin VCS file gets Fake VCS submenu, NOT Git submenu.
	h.app.openFile(p, nestedFile)
	h.settleChain()
	d := p.docs.byPath(nestedFile)
	h.app.focusDocument(d.id)
	h.redraw()
	cell, ok := d.view.CaretRect()
	if !ok {
		t.Fatal("caret rect unavailable")
	}
	h.driver.ClickButton(cell.X+20, cell.Y+cell.Height/2, gfx.PointerButtonSecondary)
	h.settleChain()
	if !h.hasPopupMenuItem("Fake VCS") {
		var viewInfo string
		if view := p.vcs.views[vcsFixtureID]; view != nil {
			st := view.roots[view.root]
			viewInfo = fmt.Sprintf("root=%q caps=%v st=%+v", view.root, view.capabilities, st)
		}
		t.Fatalf("nested plugin VCS file missing Fake VCS submenu; items=%v lookup=%+v roots=%+v ambig=%+v %s",
			h.topMenuItems(), h.app.fileVcsLookup, p.vcs.detection.Roots, p.vcs.detection.Ambiguous, viewInfo)
	}
	if h.hasPopupMenuItem(h.shared("desktop.files.gitSubmenu")) {
		t.Fatal("nested plugin VCS file must not show outer Git submenu")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Unmapped ambiguous file gets neither Fake VCS nor Git submenu.
	h.app.openFile(p, ambigFile)
	h.settleChain()
	dAmbig := p.docs.byPath(ambigFile)
	h.app.focusDocument(dAmbig.id)
	h.redraw()
	cellAmbig, ok := dAmbig.view.CaretRect()
	if !ok {
		t.Fatal("ambiguous file caret rect unavailable")
	}
	h.driver.ClickButton(cellAmbig.X+20, cellAmbig.Y+cellAmbig.Height/2, gfx.PointerButtonSecondary)
	h.settleChain()
	if h.hasPopupMenuItem("Fake VCS") || h.hasPopupMenuItem(h.shared("desktop.files.gitSubmenu")) {
		t.Fatalf("unmapped ambiguous file showed VCS submenu: %v", h.topMenuItems())
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Outer Git file still gets Git submenu.
	outerFile := filepath.Join(dir, "changed.txt")
	h.app.openFile(p, outerFile)
	h.settleChain()
	dOuter := p.docs.byPath(outerFile)
	h.app.focusDocument(dOuter.id)
	h.redraw()
	cellOuter, ok := dOuter.view.CaretRect()
	if !ok {
		t.Fatal("outer file caret rect unavailable")
	}
	h.driver.ClickButton(cellOuter.X+20, cellOuter.Y+cellOuter.Height/2, gfx.PointerButtonSecondary)
	h.settleChain()
	if !h.hasPopupMenuItem(h.shared("desktop.files.gitSubmenu")) {
		t.Fatalf("outer Git file missing Git submenu: %v; vcsLookup=%+v gitLookup=%+v isRepo=%v gitLoaded=%v",
			h.topMenuItems(), h.app.fileVcsLookup, h.app.fileGitLookup, p.git.isRepository(), p.git.loaded)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Even when detection was truncated in a large repo, outer Git file still gets Git submenu.
	p.vcs.detection.Truncated = true
	h.app.clearFileVcsMenu()
	h.app.clearFileGitMenu()
	h.driver.ClickButton(cellOuter.X+20, cellOuter.Y+cellOuter.Height/2, gfx.PointerButtonSecondary)
	h.settleChain()
	if !h.hasPopupMenuItem(h.shared("desktop.files.gitSubmenu")) {
		t.Fatalf("truncated repo outer Git file missing Git submenu: %v", h.topMenuItems())
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	p.vcs.detection.Truncated = false

	// Safe mode closes active provider annotation gutter and disables provider/Git submenus.
	h.app.selectDocument(p, d.id)
	h.redraw()
	cell, ok = d.view.CaretRect()
	if !ok {
		t.Fatal("caret rect unavailable before safe mode check")
	}
	h.driver.ClickButton(cell.X+20, cell.Y+cell.Height/2, gfx.PointerButtonSecondary)
	h.settleChain()
	h.popupClick("Fake VCS")
	h.settle()
	h.popupClick(h.shared("git.blame.annotate"))
	h.await("nested annotate gutter ON before safe mode", func() bool {
		return d.annotate.active && !d.annotate.loading
	})
	h.app.applyProjectTrust(p, false)
	h.settleChain()
	if d.annotate.active || d.view.BlameGutterActive() {
		t.Fatal("revoking trust must close active provider annotation gutter")
	}
	h.redraw()
	cell, ok = d.view.CaretRect()
	if !ok {
		t.Fatal("caret rect unavailable in safe mode")
	}
	h.driver.ClickButton(cell.X+20, cell.Y+cell.Height/2, gfx.PointerButtonSecondary)
	h.settleChain()
	if h.hasPopupMenuItem("Fake VCS") || h.hasPopupMenuItem(h.shared("desktop.files.gitSubmenu")) {
		t.Fatalf("safe mode exposed VCS submenu: %v", h.topMenuItems())
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
}

type failingVcsOwnerKernel struct {
	*testKernel
}

func (k *failingVcsOwnerKernel) VcsOwnerOf(context.Context, []string, []string, []string) ([]core.VcsFileOwner, error) {
	return nil, errors.New("owner lookup injected failure")
}

func TestVcsAnnotateEdgeCasesAndRaceSafety(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "fileHistory": 0, "annotate": 0,
	}
	h, root, p, view, _ := setupVcsFixtureWorkspace(t, caps)
	target, ok := p.vcsTarget(vcsFixtureID, h.app.vcsWindowsShown()[0])
	if !ok {
		t.Fatal("missing fixture target")
	}

	// 1. Revision ID "0" with date: null in modal must not become Uncommitted or "1970-01-01".
	revZeroReply := map[string]any{
		"revisions": []any{
			map[string]any{
				"revision": map[string]any{"id": "0", "display": "r0", "kind": "number"},
				"author":   "carol",
				"date":     nil,
				"message":  "Initial rev zero",
			},
		},
		"lines": []any{"0", "0", "0"},
	}
	rawZero, _ := json.Marshal(revZeroReply)
	if err := os.WriteFile(filepath.Join(root, ".fakevcs", "annotate_reply.json"), rawZero, 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.openVcsBlame(p, target, "src/main.txt", surfaceContextMenu)
	h.await("rev 0 modal loaded", func() bool { return p.review.blame.open && !p.review.blame.loading })
	if p.review.blame.err != "" || !h.shows("r0") || !h.shows("carol") {
		t.Fatalf("expected rev r0 modal entry, got err=%q lines=%+v", p.review.blame.err, p.review.blame.lines)
	}
	if h.shows(h.shared("git.blame.uncommitted")) || h.shows("1970-01-01") || h.shows("1969-12-31") {
		t.Fatalf("rev 0 / null date misformatted in modal (uncommitted=%v 1970=%v)",
			h.shows(h.shared("git.blame.uncommitted")), h.shows("1970-01-01"))
	}
	h.clickNamed(h.shared("desktop.gitReview.close"))
	h.settle()

	// 2. Empty annotate reply shows desktop.vcs.annotate.empty in modal and closes blank editor gutter.
	emptyReply := []byte(`{"revisions":[],"lines":[]}`)
	if err := os.WriteFile(filepath.Join(root, ".fakevcs", "annotate_reply.json"), emptyReply, 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.openVcsBlame(p, target, "src/main.txt", surfaceContextMenu)
	h.await("empty modal loaded", func() bool { return p.review.blame.open && !p.review.blame.loading })
	if !h.shows(h.shared("desktop.vcs.annotate.empty")) {
		t.Fatal("empty annotate modal did not render desktop.vcs.annotate.empty")
	}
	h.clickNamed(h.shared("desktop.gitReview.close"))
	h.settle()

	mainPath := filepath.Join(root, "src", "main.txt")
	h.app.openFile(p, mainPath)
	h.settleChain()
	d := p.docs.byPath(mainPath)
	if d == nil {
		t.Fatal("expected src/main.txt to open")
	}
	h.app.toggleVcsAnnotate(p, d, target, "src/main.txt", surfaceContextMenu)
	h.await("empty editor annotate closed", func() bool { return !d.annotate.loading && !d.annotate.active })
	if err := os.Remove(filepath.Join(root, ".fakevcs", "annotate_reply.json")); err != nil {
		t.Fatal(err)
	}

	// 3. Automatic refreshVcsAnnotate must not overwrite view.root; file rename updates providerRel.
	h.app.toggleVcsAnnotate(p, d, target, "src/main.txt", surfaceContextMenu)
	h.await("default annotate loaded", func() bool { return d.annotate.active && !d.annotate.loading && len(d.annotate.blocks) == 3 })
	otherRoot := core.VcsRoot{ID: "other", Vcs: "fakevcs", Path: filepath.Join(root, "other")}
	p.vcs.detection.Roots = append(p.vcs.detection.Roots, otherRoot)
	view.root = "other"
	h.app.refreshVcsAnnotate(p, d, true)
	h.settleChain()
	if view.root != "other" {
		t.Fatalf("automatic refreshVcsAnnotate mutated view.root to %q, want other", view.root)
	}
	p.vcs.detection.Roots = p.vcs.detection.Roots[:len(p.vcs.detection.Roots)-1]
	view.root = ""

	renamedPath := filepath.Join(root, "src", "renamed.txt")
	if err := os.Rename(mainPath, renamedPath); err != nil {
		t.Fatal(err)
	}
	h.app.moveOpenDocuments(p, mainPath, renamedPath)
	h.settleChain()
	if d.annotate.providerRel != "src/renamed.txt" {
		t.Fatalf("moveOpenDocuments left providerRel=%q, want src/renamed.txt", d.annotate.providerRel)
	}

	// 4. Unversioned file (notes.txt) must not expose Show History or Annotate in provider menu.
	notesPath := filepath.Join(root, "notes.txt")
	h.app.openFile(p, notesPath)
	h.settleChain()
	dNotes := p.docs.byPath(notesPath)
	h.app.selectDocument(p, dNotes.id)
	h.app.focusDocument(dNotes.id)
	h.redraw()
	cellNotes, ok := dNotes.view.CaretRect()
	if !ok {
		t.Fatal("notes.txt caret unavailable")
	}
	h.driver.ClickButton(cellNotes.X+20, cellNotes.Y+cellNotes.Height/2, gfx.PointerButtonSecondary)
	h.settleChain()
	if h.hasPopupMenuItem("Fake VCS") {
		t.Fatalf("unversioned file unexpectedly exposed Fake VCS submenu: %v", h.topMenuItems())
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// 5. Concurrent VcsOwnerOf failure logs via backgroundFailedIn(ctx, ...) without racing a.op.id.
	origKernel := h.app.kernel
	h.app.kernel = &failingVcsOwnerKernel{testKernel: origKernel.(*testKernel)}
	h.app.clearFileVcsMenu()
	h.driver.ClickButton(cellNotes.X+20, cellNotes.Y+cellNotes.Height/2, gfx.PointerButtonSecondary)
	h.app.performed("vcs.refresh", surfaceButton)
	h.settleChain()
	if h.app.fileVcsLookup == nil || h.app.fileVcsLookup.outcome != fileVcsOutcomeNone {
		t.Fatalf("expected fileVcsOutcomeNone on VcsOwnerOf error, got %+v", h.app.fileVcsLookup)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.app.kernel = origKernel
}

func vcsTabHitState(h *harness, label string) (found, selected bool) {
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Role == gfx.RoleTab && hit.Label == label && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() {
			return true, hit.Selected
		}
	}
	return false, false
}

func TestVcsHistoryTabMatchesPaneAcrossPendingAndFailedFileHistory(t *testing.T) {
	caps := map[string]int{
		core.VcsStatus: 0, core.VcsBaseContent: 0, core.VcsCheckin: 0, core.VcsRollback: 0,
	}
	h, _, p, view, state := setupVcsFixtureWorkspace(t, caps)
	window := h.app.vcsWindowsShown()[0]
	target, ok := p.vcsTarget(vcsFixtureID, window)
	if !ok {
		t.Fatal("missing fixture target")
	}

	historyLabel := h.shared("native.history")
	changesLabel := h.shared("native.changes")
	closeFileHistoryLabel := h.shared("desktop.vcs.closeFileHistory")

	if (vcsTarget{id: vcsFixtureID, window: window, view: &vcsView{}, state: &vcsRootView{}}).showsHistory() {
		t.Fatal("expected showsHistory() false without capabilities and without historyPath")
	}

	// 1. Pre-negotiation single-file history (len(capabilities) == 0, historyPath != ""):
	// header History tab must be present & selected alongside the History pane.
	view.capabilities = nil
	view.tab = vcsTabHistory
	state.historyPath = "src/main.txt"
	state.historyLoading = true
	state.historyLoaded = false
	state.historyFailure = ""
	h.redraw()

	hasHistory, historySelected := vcsTabHitState(h, historyLabel)
	hasChanges, changesSelected := vcsTabHitState(h, changesLabel)
	if !hasHistory || !historySelected || !hasChanges || changesSelected {
		t.Fatalf("pre-negotiation tabs mismatch: history=(%v,%v) changes=(%v,%v)",
			hasHistory, historySelected, hasChanges, changesSelected)
	}
	if !h.shows(closeFileHistoryLabel) || !target.showsHistory() {
		t.Fatal("expected History pane file-history bar to render during pre-negotiation load")
	}

	// 2. Failed fileHistory with capabilities populated (without history/fileHistory) and historyFailure set:
	// header History tab stays visible & selected so the failure and Close button remain consistent with the pane.
	view.capabilities = map[string]int{
		core.VcsStatus: 0, core.VcsBaseContent: 0, core.VcsCheckin: 0, core.VcsRollback: 0,
	}
	state.historyLoading = false
	state.historyFailure = "file history failed"
	h.redraw()

	hasHistory, historySelected = vcsTabHitState(h, historyLabel)
	hasChanges, changesSelected = vcsTabHitState(h, changesLabel)
	if !hasHistory || !historySelected || !hasChanges || changesSelected {
		t.Fatalf("failed fileHistory tabs mismatch: history=(%v,%v) changes=(%v,%v)",
			hasHistory, historySelected, hasChanges, changesSelected)
	}
	if !h.shows("file history failed") || !h.shows(closeFileHistoryLabel) {
		t.Fatal("expected failure message and Close File History button in History pane")
	}

	// Clicking Close File History clears historyPath/historyFailure, hides History tab, and returns to Changes.
	h.clickNamed(closeFileHistoryLabel)
	h.settle()
	hasHistory, _ = vcsTabHitState(h, historyLabel)
	hasChanges, changesSelected = vcsTabHitState(h, changesLabel)
	if view.tab != vcsTabChanges || state.historyPath != "" || state.historyFailure != "" || hasHistory || !hasChanges || !changesSelected {
		t.Fatalf("after Close File History: tab=%d path=%q err=%q hasHistory=%v changesSelected=%v",
			view.tab, state.historyPath, state.historyFailure, hasHistory, changesSelected)
	}

	// 3. Stale vcsTabHistory when !showsHistory(): header clamps visually to Changes and pane renders Changes.
	view.tab = vcsTabHistory
	h.redraw()
	hasHistory, _ = vcsTabHitState(h, historyLabel)
	hasChanges, changesSelected = vcsTabHitState(h, changesLabel)
	if hasHistory || !hasChanges || !changesSelected || h.shows(closeFileHistoryLabel) {
		t.Fatalf("stale vcsTabHistory mismatch: hasHistory=%v changes=(%v,%v)", hasHistory, hasChanges, changesSelected)
	}
}
