package workbench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type compareGatedKernel struct {
	*testKernel
	mu         sync.Mutex
	gateFirst  bool
	firstStart chan struct{}
	firstGate  chan struct{}
	firstDone  chan struct{}
	firstErr   error
	calls      int
}

func (k *compareGatedKernel) CompareTexts(ctx context.Context, oldText, newText string) (core.GitDiffFile, error) {
	k.mu.Lock()
	k.calls++
	call := k.calls
	gate := k.gateFirst && call == 1
	start := k.firstStart
	release := k.firstGate
	done := k.firstDone
	k.mu.Unlock()
	if gate {
		if start != nil {
			close(start)
		}
		select {
		case <-release:
		case <-ctx.Done():
			return core.GitDiffFile{}, ctx.Err()
		}
		res, err := k.testKernel.CompareTexts(ctx, oldText, newText)
		k.mu.Lock()
		k.firstErr = err
		k.mu.Unlock()
		if done != nil {
			close(done)
		}
		return res, err
	}
	return k.testKernel.CompareTexts(ctx, oldText, newText)
}

func rightClickEditorDocument(t *testing.T, h *harness, d *document) {
	t.Helper()
	cell, ok := d.view.CaretRect()
	if !ok {
		t.Fatal("the editor has not painted")
	}
	if err := h.driver.ClickButton(cell.X+1, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
}

func diffLinesContent(tab *diffTab) []string {
	if tab == nil || tab.file == nil {
		return nil
	}
	out := make([]string, 0, len(tab.file.Lines))
	for _, line := range tab.file.Lines {
		out = append(out, line.LineType+"|"+line.Content)
	}
	return out
}

func TestEditorContextMenuCompareWithClipboardWholeFileAndSelection(t *testing.T) {
	root := t.TempDir()
	mainPath := filepath.Join(root, "main.go")
	if err := os.WriteFile(mainPath, []byte("line 1\nline 2\nline 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	p := h.openTree(t, root)
	h.app.openFile(p, mainPath)
	h.await("open main.go", func() bool { return p.docs.byPath(mainPath) != nil })
	d := p.docs.byPath(mainPath)
	h.settleChain()

	// Dirty buffer edit that has not been saved to disk.
	data, _ := d.view.Text()
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: len(data)}, Text: "line 1\neditor unsaved\nline 3\n"}}); err != nil {
		t.Fatal(err)
	}
	h.redraw()

	// Whole-file Compare with Clipboard.
	h.driver.SetClipboard("line 1\nclipboard old\nline 3\n")
	d.view.GoToNavigation(0, 0, false)
	h.redraw()
	rightClickEditorDocument(t, h, d)
	clipLabel := h.shared("desktop.contextMenu.compareWithClipboard")
	if !h.hasPopupMenuItem(clipLabel) {
		t.Fatalf("editor context menu missing %q", clipLabel)
	}
	h.click(center(h.popupHit(clipLabel)))

	var tab *diffTab
	h.await("whole-file compare with clipboard tab", func() bool {
		if len(p.diffs.list) == 1 && !p.diffs.list[0].loading && p.diffs.list[0].file != nil {
			tab = p.diffs.list[0]
			return true
		}
		return false
	})
	h.settle()
	if tab.saved == nil || tab.saved.kind != diffSourceClipboard {
		t.Fatalf("saved source = %+v, want diffSourceClipboard", tab.saved)
	}
	wantTitle := i18nSharedFormat(h, "desktop.contextMenu.compareWithClipboardTitle", map[string]string{"name": "main.go"})
	if tab.name() != wantTitle {
		t.Fatalf("tab name = %q, want %q", tab.name(), wantTitle)
	}
	leftLabel, rightLabel := h.app.diffSideLabels(tab)
	if leftLabel != h.shared("desktop.contextMenu.compareSideClipboard") || rightLabel != h.shared("desktop.contextMenu.compareSideEditor") {
		t.Fatalf("side labels = (%q, %q)", leftLabel, rightLabel)
	}
	if tab.saved.beforePath != "" || tab.saved.afterPath != "main.go" {
		t.Fatalf("side paths = (%q, %q), want (\"\", \"main.go\")", tab.saved.beforePath, tab.saved.afterPath)
	}
	joined := strings.Join(diffLinesContent(tab), "\n")
	if !strings.Contains(joined, "clipboard old") || !strings.Contains(joined, "editor unsaved") {
		t.Fatalf("diff lines missing expected content:\n%s", joined)
	}

	// Updating clipboard and re-invoking reuses the same Diff tab without duplicating tabs.
	h.driver.SetClipboard("line 1\nclipboard v2\nline 3\n")
	h.app.selectDocument(p, d.id)
	h.settle()
	d.view.GoToNavigation(0, 0, false)
	h.redraw()
	rightClickEditorDocument(t, h, d)
	h.click(center(h.popupHit(clipLabel)))
	h.await("reused clipboard diff tab updated", func() bool {
		if len(p.diffs.list) != 1 || p.diffs.list[0].loading || p.diffs.list[0].file == nil {
			return false
		}
		return strings.Contains(strings.Join(diffLinesContent(p.diffs.list[0]), "\n"), "clipboard v2")
	})
	if p.diffs.list[0].id != tab.id {
		t.Fatalf("expected same diff tab id %d to be reused, got %d", tab.id, p.diffs.list[0].id)
	}

	// Selection Compare with Clipboard uses selection text and preserves line offset for Jump to Source.
	h.app.selectDocument(p, d.id)
	h.settle()
	startOff, err := d.view.OffsetOf(1, 0)
	if err != nil {
		t.Fatal(err)
	}
	endOff, err := d.view.OffsetOf(2, 0)
	if err != nil {
		t.Fatal(err)
	}
	d.view.SetSelection(startOff, endOff)
	h.redraw()
	h.driver.SetClipboard("clipboard sel\n")
	rightClickEditorDocument(t, h, d)
	h.click(center(h.popupHit(clipLabel)))

	var selTab *diffTab
	h.await("selection compare with clipboard tab", func() bool {
		if len(p.diffs.list) == 2 {
			for _, candidate := range p.diffs.list {
				if candidate.id != tab.id && !candidate.loading && candidate.file != nil {
					selTab = candidate
					return true
				}
			}
		}
		return false
	})
	h.settle()
	wantSelTitle := i18nSharedFormat(h, "desktop.contextMenu.compareSelectionWithClipboardTitle", map[string]string{"name": "main.go"})
	if selTab.name() != wantSelTitle {
		t.Fatalf("selection tab name = %q, want %q", selTab.name(), wantSelTitle)
	}
	if _, rightSelLabel := h.app.diffSideLabels(selTab); rightSelLabel != h.shared("desktop.contextMenu.compareSideSelection") {
		t.Fatalf("selection right side label = %q", rightSelLabel)
	}
	selJoined := strings.Join(diffLinesContent(selTab), "\n")
	if !strings.Contains(selJoined, "editor unsaved") || strings.Contains(selJoined, "line 1") {
		t.Fatalf("selection diff should only contain selected lines:\n%s", selJoined)
	}

	// Jump to Source on selection diff lands on line 1 (zero-based) in main.go.
	selTab.after.view.GoToNavigation(0, 2, false)
	selTab.lastFocused = selTab.after
	h.settle()
	rightClickDiffPane(t, h, selTab.after)
	if hit := popupMenuItemHit(t, h, h.shared("git.jumpToSource")); hit.Disabled {
		t.Fatal("Jump to Source should be enabled for Compare with Clipboard diff")
	}
	h.click(center(h.popupHit(h.shared("git.jumpToSource"))))
	h.await("jumped back to main.go selection line", func() bool {
		line, _ := d.view.CaretUTF16()
		return p.selectedDocument(p.docs.group) == d && line == 1
	})
}

func TestEditorContextMenuCompareWithFileOpensTwoFileDiffAndHandlesCancel(t *testing.T) {
	root := t.TempDir()
	mainPath := filepath.Join(root, "main.go")
	otherPath := filepath.Join(t.TempDir(), "external.go")
	if err := os.WriteFile(mainPath, []byte("alpha\nbeta\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(otherPath, []byte("alpha\ngamma\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	log := &treeRecordingLog{}
	h.app.logSink = log
	t.Cleanup(func() { h.app.logSink = nil })
	p := h.openTree(t, root)
	h.app.openFile(p, mainPath)
	h.await("open main.go", func() bool { return p.docs.byPath(mainPath) != nil })
	d := p.docs.byPath(mainPath)
	h.settleChain()

	compareWithLabel := h.shared("desktop.contextMenu.compareWith")

	// 1. Cancel dialog opens nothing and logs no operation_failed.
	if err := h.driver.QueueOpenFiles(nil, app.ErrCanceled); err != nil {
		t.Fatal(err)
	}
	rightClickEditorDocument(t, h, d)
	if !h.hasPopupMenuItem(compareWithLabel) {
		t.Fatalf("editor menu missing %q", compareWithLabel)
	}
	h.click(center(h.popupHit(compareWithLabel)))
	h.settle()
	if len(p.diffs.list) != 0 || h.app.notice != "" {
		t.Fatalf("cancel left diffs=%d notice=%q", len(p.diffs.list), h.app.notice)
	}
	if countOperationFailed(log) != 0 {
		t.Fatalf("cancel logged operation_failed: %+v", log.events)
	}

	// 2. Pick external.go -> opens two-file diff tab and verifies dialog title + Jump to Source on both sides.
	if err := h.driver.QueueOpenFiles([]string{otherPath}, nil); err != nil {
		t.Fatal(err)
	}
	rightClickEditorDocument(t, h, d)
	h.click(center(h.popupHit(compareWithLabel)))
	var tab *diffTab
	h.await("compare-with-file diff tab", func() bool {
		if len(p.diffs.list) == 1 && !p.diffs.list[0].loading && p.diffs.list[0].file != nil {
			tab = p.diffs.list[0]
			return true
		}
		return false
	})
	h.settle()
	opts, asked := h.driver.LastOpenFilesRequest()
	if !asked || opts.Title != h.shared("desktop.contextMenu.compareWithDialogTitle") {
		t.Fatalf("LastOpenFilesRequest = (%v, %+v)", asked, opts)
	}
	if tab.saved == nil || tab.saved.kind != diffSourceFiles {
		t.Fatalf("saved = %+v, want diffSourceFiles", tab.saved)
	}
	joined := strings.Join(diffLinesContent(tab), "\n")
	if !strings.Contains(joined, "beta") || !strings.Contains(joined, "gamma") {
		t.Fatalf("diff missing expected lines:\n%s", joined)
	}

	// Right pane Jump to Source opens external.go.
	h.app.setDiffMode(p, tab, true, true)
	h.redraw()
	h.settle()
	tab.after.view.GoToNavigation(1, 0, false)
	tab.lastFocused = tab.after
	h.settle()
	rightClickDiffPane(t, h, tab.after)
	h.click(center(h.popupHit(h.shared("git.jumpToSource"))))
	h.await("external.go opened from right pane Jump to Source", func() bool {
		return p.docs.byPath(otherPath) != nil
	})
}

func TestProjectTreeSingleFileCompareMenuAndFolderExclusion(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "a.go", "sub/keep.go")
	aPath := filepath.Join(root, "a.go")
	if err := os.WriteFile(aPath, []byte("from disk a\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	p := h.openTree(t, root)

	// Folder menu must NOT show Compare With… or Compare with Clipboard.
	rightClickProjectTreePath(t, h, p, "sub")
	if h.hasPopupMenuItem(h.shared("desktop.contextMenu.compareWith")) || h.hasPopupMenuItem(h.shared("desktop.contextMenu.compareWithClipboard")) {
		t.Fatal("folder context menu must not offer file comparison items")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Closed file compares disk contents against clipboard.
	h.driver.SetClipboard("from clipboard\n")
	rightClickProjectTreePath(t, h, p, "a.go")
	clipLabel := h.shared("desktop.contextMenu.compareWithClipboard")
	if !h.hasPopupMenuItem(clipLabel) || !h.hasPopupMenuItem(h.shared("desktop.contextMenu.compareWith")) {
		t.Fatal("single file project tree menu missing compare actions")
	}
	h.click(center(h.popupHit(clipLabel)))
	var tab *diffTab
	h.await("tree file compare with clipboard tab", func() bool {
		if len(p.diffs.list) == 1 && !p.diffs.list[0].loading && p.diffs.list[0].file != nil {
			tab = p.diffs.list[0]
			return true
		}
		return false
	})
	if !strings.Contains(strings.Join(diffLinesContent(tab), "\n"), "from disk a") {
		t.Fatalf("expected closed file disk content in diff, got %v", diffLinesContent(tab))
	}
}

func TestProjectTreeBatchMenuCompareTwoFilesOnly(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "a.go", "b.go", "c.go", "dir/d.go")
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("one\nleft\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.go"), []byte("one\nright\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	p := h.openTree(t, root)

	compareFilesLabel := h.shared("desktop.contextMenu.compareFiles")

	// Mark 2 files -> Compare Files appears and opens diff tab.
	h.app.treeModifiedClick(p, p.tree.find("a.go"), ui.Primary)
	h.app.treeModifiedClick(p, p.tree.find("b.go"), ui.Primary)
	h.settle()
	rightClickProjectTreePath(t, h, p, "b.go")
	if !h.hasPopupMenuItem(compareFilesLabel) {
		t.Fatalf("2-file batch menu missing %q", compareFilesLabel)
	}
	h.click(center(h.popupHit(compareFilesLabel)))
	var tab *diffTab
	h.await("2-file compare diff tab", func() bool {
		if len(p.diffs.list) == 1 && !p.diffs.list[0].loading && p.diffs.list[0].file != nil {
			tab = p.diffs.list[0]
			return true
		}
		return false
	})
	joined := strings.Join(diffLinesContent(tab), "\n")
	if !strings.Contains(joined, "left") || !strings.Contains(joined, "right") {
		t.Fatalf("2-file diff missing expected lines:\n%s", joined)
	}

	// Mark 3 files -> Compare Files must NOT appear.
	h.app.treeModifiedClick(p, p.tree.find("c.go"), ui.Primary)
	h.settle()
	rightClickProjectTreePath(t, h, p, "c.go")
	if h.hasPopupMenuItem(compareFilesLabel) {
		t.Fatal("3-file batch menu must not show Compare Files")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Clear and mark 1 file + 1 folder -> Compare Files must NOT appear.
	h.app.treeModifiedClick(p, p.tree.find("b.go"), ui.Primary)
	h.app.treeModifiedClick(p, p.tree.find("c.go"), ui.Primary)
	h.app.treeModifiedClick(p, p.tree.find("dir"), ui.Primary)
	h.settle()
	rightClickProjectTreePath(t, h, p, "dir")
	if h.hasPopupMenuItem(compareFilesLabel) {
		t.Fatal("1-file + 1-folder batch menu must not show Compare Files")
	}
}

func TestCompareHandlesBinaryFailureLoggingAndStaleAsyncResult(t *testing.T) {
	root := t.TempDir()
	binPath := filepath.Join(root, "blob.bin")
	textPath := filepath.Join(root, "text.txt")
	if err := os.WriteFile(binPath, []byte{0x00, 0x01, 0x02}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(textPath, []byte("initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	gk := &compareGatedKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		firstStart: make(chan struct{}),
		firstGate:  make(chan struct{}),
		firstDone:  make(chan struct{}),
	}
	h := newHarnessWithLanguages(t, gk, []string{"en-US"})
	var closeGateOnce sync.Once
	releaseFirst := func() { closeGateOnce.Do(func() { close(gk.firstGate) }) }
	t.Cleanup(releaseFirst)
	log := &treeRecordingLog{}
	h.app.logSink = log
	t.Cleanup(func() { h.app.logSink = nil })
	p := h.openTree(t, root)

	// Binary read failure notifies and logs operation_failed with no diff tab opened.
	h.driver.SetClipboard("hello\n")
	rightClickProjectTreePath(t, h, p, "blob.bin")
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.compareWithClipboard"))))
	h.await("binary compare error notice and log", func() bool {
		return h.app.notice != "" && countOperationFailed(log) == 1
	})
	if len(p.diffs.list) != 0 {
		t.Fatalf("binary compare should not open a diff tab, got %d", len(p.diffs.list))
	}

	// Overlapping async CompareTexts: first blocks, second finishes first, then first unblocks and must NOT overwrite.
	triggerTreeCompareWithoutSettle := func() {
		pt := center(projectTreeRowBounds(t, h, p, "text.txt"))
		if err := h.driver.ClickButton(pt.X, pt.Y, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		h.app.invalidator.Invalidate()
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		h.sendClick(center(h.popupHit(h.shared("desktop.contextMenu.compareWithClipboard"))))
	}

	gk.mu.Lock()
	gk.gateFirst = true
	gk.mu.Unlock()
	h.driver.SetClipboard("stale-clipboard\n")
	triggerTreeCompareWithoutSettle()
	awaitTaskGroupSignal(t, gk.firstStart, "first CompareTexts started")

	h.driver.SetClipboard("fresh-clipboard\n")
	triggerTreeCompareWithoutSettle()
	h.await("second comparison rendered", func() bool {
		return len(p.diffs.list) == 1 && !p.diffs.list[0].loading && p.diffs.list[0].file != nil &&
			strings.Contains(strings.Join(diffLinesContent(p.diffs.list[0]), "\n"), "fresh-clipboard")
	})

	releaseFirst()
	awaitTaskGroupSignal(t, gk.firstDone, "first CompareTexts finished")
	gk.mu.Lock()
	firstErr := gk.firstErr
	gk.mu.Unlock()
	if firstErr != nil {
		t.Fatalf("first CompareTexts exited with %v instead of completing cleanly after second", firstErr)
	}
	h.settle()
	if strings.Contains(strings.Join(diffLinesContent(p.diffs.list[0]), "\n"), "stale-clipboard") {
		t.Fatal("stale comparison result overwrote newer comparison result")
	}
}

func TestRemoteWorkspaceCompareMenuAvailability(t *testing.T) {
	h, k, _, _ := remoteWorkspaceHarness(t)
	k.initRemoteFS(map[string]string{
		"a.go": "package main\nvar a = 1\n",
		"b.go": "package main\nvar b = 2\n",
	})
	p := h.openRemoteTestProject(t)
	h.await("remote tree files listed", func() bool {
		return p.tree.find("a.go") != nil && p.tree.find("b.go") != nil
	})

	// Single remote file offers Compare with Clipboard, omits local-picker Compare With…
	rightClickProjectTreePath(t, h, p, "a.go")
	if !h.hasPopupMenuItem(h.shared("desktop.contextMenu.compareWithClipboard")) {
		t.Fatal("remote single file menu missing Compare with Clipboard")
	}
	if h.hasPopupMenuItem(h.shared("desktop.contextMenu.compareWith")) {
		t.Fatal("remote single file menu should omit local Compare With… picker")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Two remote files offer Compare Files and compare remote bytes.
	h.app.reduceTreeSelection(p, core.ChooseRow("a.go"))
	h.app.treeModifiedClick(p, p.tree.find("b.go"), ui.Primary)
	h.redraw()
	if got := len(p.tree.batchTargets()); got != 2 {
		t.Fatalf("batchTargets = %d (%v, marked=%v), want 2", got, p.tree.targets, p.tree.marked)
	}
	rightClickProjectTreePath(t, h, p, "b.go")
	if !h.hasPopupMenuItem(h.shared("desktop.contextMenu.compareFiles")) {
		t.Fatal("remote 2-file batch menu missing Compare Files")
	}
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.compareFiles"))))
	var tab *diffTab
	h.await("remote 2-file compare diff tab", func() bool {
		if len(p.diffs.list) == 1 && !p.diffs.list[0].loading && p.diffs.list[0].file != nil {
			tab = p.diffs.list[0]
			return true
		}
		if h.app.notice != "" {
			t.Fatalf("unexpected notice=%q diffs=%d", h.app.notice, len(p.diffs.list))
		}
		return false
	})
	joined := strings.Join(diffLinesContent(tab), "\n")
	if !strings.Contains(joined, "var a = 1") || !strings.Contains(joined, "var b = 2") {
		t.Fatalf("remote 2-file diff missing expected host file lines:\n%s", joined)
	}
}

func i18nSharedFormat(h *harness, id string, params map[string]string) string {
	return i18n.SharedFormat(h.app.language(), id, params)
}

func countOperationFailed(log *treeRecordingLog) int {
	log.mu.Lock()
	defer log.mu.Unlock()
	n := 0
	for _, ev := range log.events {
		if ev.Event == "app.notification.operation_failed" {
			n++
		}
	}
	return n
}
