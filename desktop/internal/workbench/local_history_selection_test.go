package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
)

func TestLocalHistorySelectionCoreCompareSelection(t *testing.T) {
	client := core.NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	t.Run("excludes-outside-changes-and-preserves-line-numbers-and-highlights", func(t *testing.T) {
		oldText := "top-old\nkeep-2\nmid-old\nkeep-4\nbot-old\n"
		newText := "top-new\nkeep-2\nmid-new\nkeep-4\nbot-new\n"
		got, err := client.CompareSelection(ctx, oldText, newText, 3, 4)
		if err != nil {
			t.Fatalf("CompareSelection failed: %v", err)
		}
		if got.File.Additions != 1 || got.File.Deletions != 1 {
			t.Fatalf("counts = +%d -%d, want +1 -1", got.File.Additions, got.File.Deletions)
		}
		if len(got.File.Lines) != 3 {
			t.Fatalf("lines = %+v, want 3 lines", got.File.Lines)
		}
		if got.File.Lines[0].OldLine == nil || *got.File.Lines[0].OldLine != 3 ||
			got.File.Lines[1].NewLine == nil || *got.File.Lines[1].NewLine != 3 ||
			got.File.Lines[2].NewLine == nil || *got.File.Lines[2].NewLine != 4 {
			t.Fatalf("line numbers = %+v", got.File.Lines)
		}
		if len(got.File.Rows) != 2 || len(got.File.Rows[0].LeftChanges) != 1 {
			t.Fatalf("rows = %+v, want 2 rows keeping word highlight", got.File.Rows)
		}
		if !got.Restore.Valid || !got.Restore.Changed || got.Restore.StartLine != 3 || got.Restore.EndLine != 4 || got.Restore.Edit == nil {
			t.Fatalf("restore = %+v, want valid changed [3..4] with edit", got.Restore)
		}
		applied := newText[:got.Restore.Edit.StartByte] + got.Restore.Edit.Text + newText[got.Restore.Edit.EndByte:]
		if applied != "top-new\nkeep-2\nmid-old\nkeep-4\nbot-new\n" {
			t.Fatalf("applied restore = %q", applied)
		}
	})

	t.Run("pure-deletion-boundaries", func(t *testing.T) {
		oldText := "top-del\nline-1\nmid-del\nline-2\nbot-del\n"
		newText := "line-1\nline-2\n"

		all, err := client.CompareSelection(ctx, oldText, newText, 1, 2)
		if err != nil {
			t.Fatal(err)
		}
		if all.File.Deletions != 3 || all.Restore.Edit == nil || all.Restore.Edit.Text != "top-del\nline-1\nmid-del\nline-2\nbot-del" {
			t.Fatalf("whole-range deletions = %+v", all)
		}

		onlyFirst, err := client.CompareSelection(ctx, oldText, newText, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		if onlyFirst.File.Deletions != 1 || onlyFirst.Restore.Edit == nil || onlyFirst.Restore.Edit.Text != "top-del\nline-1" {
			t.Fatalf("first-line deletion = %+v", onlyFirst)
		}

		onlySecond, err := client.CompareSelection(ctx, oldText, newText, 2, 2)
		if err != nil {
			t.Fatal(err)
		}
		if onlySecond.File.Deletions != 1 || onlySecond.Restore.Edit == nil || onlySecond.Restore.Edit.Text != "line-2\nbot-del" {
			t.Fatalf("second-line deletion = %+v", onlySecond)
		}
	})

	t.Run("atomic-replacement-and-line-wise-pure-addition", func(t *testing.T) {
		straddle, err := client.CompareSelection(ctx, "1\nold-a\nold-b\n4\n", "1\nnew-a\nnew-b\n4\n", 2, 2)
		if err != nil {
			t.Fatal(err)
		}
		if !straddle.Restore.Valid || straddle.Restore.StartLine != 2 || straddle.Restore.EndLine != 3 || straddle.Restore.Edit == nil || straddle.Restore.Edit.Text != "old-a\nold-b" {
			t.Fatalf("straddle restore = %+v, want [2..3] old-a/old-b", straddle.Restore)
		}

		midAdd, err := client.CompareSelection(ctx, "1\n5\n", "1\nins-2\nins-3\nins-4\n5\n", 3, 3)
		if err != nil {
			t.Fatal(err)
		}
		if !midAdd.Restore.Valid || !midAdd.Restore.Changed || midAdd.Restore.StartLine != 3 || midAdd.Restore.EndLine != 3 || midAdd.Restore.Edit == nil || midAdd.Restore.Edit.Text != "" {
			t.Fatalf("mid pure addition = %+v", midAdd.Restore)
		}
	})

	t.Run("out-of-range-invalid", func(t *testing.T) {
		out, err := client.CompareSelection(ctx, "only\n", "only\n", 4, 5)
		if err != nil {
			t.Fatal(err)
		}
		if out.Restore.Valid || len(out.File.Lines) != 0 {
			t.Fatalf("out-of-range result = %+v, want invalid empty", out)
		}
		partialOut, err := client.CompareSelection(ctx, "only\n", "only\n", 1, 2)
		if err != nil {
			t.Fatal(err)
		}
		if partialOut.Restore.Valid || len(partialOut.File.Lines) != 0 {
			t.Fatalf("partial out-of-range result = %+v, want invalid empty", partialOut)
		}
	})

	t.Run("crlf-and-lone-cr-edit-plans", func(t *testing.T) {
		crlf, err := client.CompareSelection(ctx, "one\r\ntwo-a\r\ntwo-b\r\nthree\r\n", "one\r\ntwo-new\r\nthree\r\n", 2, 2)
		if err != nil {
			t.Fatal(err)
		}
		if !crlf.Restore.Valid || !crlf.Restore.Changed || crlf.Restore.Edit == nil {
			t.Fatalf("CRLF restore = %+v", crlf.Restore)
		}
		curCRLF := "one\r\ntwo-new\r\nthree\r\n"
		if got := curCRLF[:crlf.Restore.Edit.StartByte] + crlf.Restore.Edit.Text + curCRLF[crlf.Restore.Edit.EndByte:]; got != "one\r\ntwo-a\r\ntwo-b\r\nthree\r\n" {
			t.Fatalf("CRLF applied = %q", got)
		}

		loneCR, err := client.CompareSelection(ctx, "alpha\rbeta\ngamma\n", "alpha\rBETA\ngamma\n", 1, 2)
		if err != nil {
			t.Fatal(err)
		}
		if !loneCR.Restore.Valid || !loneCR.Restore.Changed || loneCR.Restore.Edit == nil {
			t.Fatalf("lone CR restore = %+v", loneCR.Restore)
		}
		curLoneCR := "alpha\rBETA\ngamma\n"
		if got := curLoneCR[:loneCR.Restore.Edit.StartByte] + loneCR.Restore.Edit.Text + curLoneCR[loneCR.Restore.Edit.EndByte:]; got != "alpha\rbeta\ngamma\n" {
			t.Fatalf("lone CR applied = %q", got)
		}
	})
}

func selectEditorLines(t *testing.T, h *harness, d *document, startLineZeroBased, endLineZeroBased, endChars int) {
	t.Helper()
	h.click(center(h.topHit(d.hit)))
	d.view.GoToNavigation(startLineZeroBased, 0, false)
	h.redraw()
	for range endLineZeroBased - startLineZeroBased {
		if err := h.driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
			t.Fatal(err)
		}
	}
	for range endChars {
		if err := h.driver.Key(gfx.KeyRight, gfx.ModifierShift); err != nil {
			t.Fatal(err)
		}
	}
	h.settle()
}

func rightClickInsideEditorSelection(t *testing.T, h *harness, d *document) {
	t.Helper()
	cell, ok := d.view.CaretRect()
	if !ok {
		t.Fatal("editor caret geometry unavailable")
	}
	if err := h.driver.ClickButton(cell.X-cell.Width/2, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
}

func commandByID(a *App, id string) (command, bool) {
	for _, c := range a.commands() {
		if c.id == id {
			return c, true
		}
	}
	return command{}, false
}

func TestLocalHistorySelectionMenuAndCommandRegistered(t *testing.T) {
	action, ok := shortcuts.Find("localHistory.showSelection")
	if !ok {
		t.Fatalf("shortcuts.Find(%q) = false, want registered command", "localHistory.showSelection")
	}
	if action.Group != shortcuts.GroupProject {
		t.Fatalf("localHistory.showSelection group = %v, want %v", action.Group, shortcuts.GroupProject)
	}

	root := t.TempDir()
	writeTreeFiles(t, root, "src/sample.txt")
	path := filepath.Join(root, "src", "sample.txt")
	if err := os.WriteFile(path, []byte("line 1\nline 2\nline 3\nline 4\nline 5\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	p := h.openTree(t, root)
	h.app.openFile(p, path)
	h.await("open sample.txt", func() bool { return p.docs.byPath(path) != nil })
	d := p.docs.byPath(path)
	h.settle()

	subLabel := h.shared("native.localHistory")
	selLabel := h.shared("desktop.contextMenu.showSelectionHistory")

	// 1. Without a selection, editor menu item is disabled and command is disabled.
	d.view.GoToNavigation(1, 0, false)
	h.settle()
	if cmd, found := commandByID(h.app, "localHistory.showSelection"); !found || cmd.enabled {
		t.Fatalf("without selection command = (%+v, found=%v), want enabled=false", cmd, found)
	}
	h.rightClickAt(h.topHit(d.hit))
	h.popupClick(subLabel)
	item, found := h.popupHitEntry(selLabel)
	if !found || !item.Disabled {
		t.Fatalf("Show History for Selection menu item = (%+v, found=%v), want disabled item without selection", item, found)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// 2. Selection ending at column 0 of line 4 covers 1-based lines 2..3 (excludes line 4).
	selectEditorLines(t, h, d, 1, 3, 0)
	sel, hasSel := selectedEditorLineRange(d)
	if !hasSel || sel != (localHistorySelection{start: 2, end: 3}) {
		t.Fatalf("selectedEditorLineRange ending at col 0 = (%+v, %v), want {2, 3}", sel, hasSel)
	}

	// 3. Selection ending mid-line on line 4 enables both menu item and command.
	selectEditorLines(t, h, d, 1, 3, 4)
	sel, hasSel = selectedEditorLineRange(d)
	if !hasSel || sel != (localHistorySelection{start: 2, end: 4}) {
		t.Fatalf("selectedEditorLineRange mid-line = (%+v, %v), want {2, 4}", sel, hasSel)
	}
	if cmd, found := commandByID(h.app, "localHistory.showSelection"); !found || !cmd.enabled {
		t.Fatalf("with selection command = (%+v, found=%v), want enabled=true", cmd, found)
	}
	rightClickInsideEditorSelection(t, h, d)
	h.popupClick(subLabel)
	item, found = h.popupHitEntry(selLabel)
	if !found || item.Disabled {
		t.Fatalf("Show History for Selection with selection = (%+v, found=%v), want enabled", item, found)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// 4. Tab and project tree menus omit Show History for Selection.
	h.rightClickAt(h.tabHit("sample.txt"))
	h.popupClick(subLabel)
	if h.hasPopupItem(selLabel) {
		t.Fatalf("editor tab Local History submenu must omit %q", selLabel)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	srcNode := p.tree.find("src")
	if srcNode != nil && !srcNode.expanded {
		h.app.toggleFolder(p, srcNode)
		h.await("src expanded", func() bool { return srcNode.listed && p.tree.find("src/sample.txt") != nil })
		h.settle()
	}
	rightClickProjectTreePath(t, h, p, "src/sample.txt")
	h.popupClick(subLabel)
	if h.hasPopupItem(selLabel) {
		t.Fatalf("project tree file Local History submenu must omit %q", selLabel)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// 5. Standalone, remote, and missing-kernel omit localHistory.showSelection.
	outside := filepath.Join(t.TempDir(), "standalone.txt")
	if err := os.WriteFile(outside, []byte("a\nb\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.openStandaloneFile(outside)
	h.await("standalone opened", func() bool {
		return h.app.project != nil && h.app.project.standalone && h.app.project.docs.byPath(outside) != nil
	})
	if hasCommand(h.app, "localHistory.showSelection") {
		t.Fatal("standalone project must omit localHistory.showSelection")
	}

	hr, kr, _, _ := remoteWorkspaceHarness(t)
	kr.put(remoteTestReadme, "# Remote\nLine 2\n")
	pr := hr.openRemoteTestProject(t)
	if dr := hr.openRemoteFile(t, pr, "README.md"); dr == nil {
		t.Fatal("remote file did not open")
	}
	if hasCommand(hr.app, "localHistory.showSelection") {
		t.Fatal("remote project must omit localHistory.showSelection")
	}

	hn := newHarnessWithLanguages(t, nonLocalHistoryKernel{&testKernel{Client: core.NewClient()}}, []string{"en-US"})
	pn := hn.openTree(t, root)
	hn.app.openFile(pn, path)
	hn.await("open non-history doc", func() bool { return pn.docs.byPath(path) != nil })
	if hasCommand(hn.app, "localHistory.showSelection") {
		t.Fatal("non-localHistory kernel must omit localHistory.showSelection")
	}
}

func TestLocalHistorySelectionFiltersDiffAndRestoresOnlySelectedLines(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "src/sample.txt")
	path := filepath.Join(root, "src", "sample.txt")
	v1 := "line 1\nline 2\nline 3 v1\nline 4 v1\nline 5\nline 6\n"
	v2 := "line 1 disk\nline 2\nline 3 v1\nline 4 v1\nline 5\nline 6\n"
	if err := os.WriteFile(path, []byte(v2), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })
	h.app.settings.DisableAutoSave = true

	p := h.openTree(t, root)
	// Record v1 (older) and v2 (newer, matching current selection lines 3..4 while line 1 differs).
	h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte(v1), after: []byte(v2)}, historyByUser)
	h.settle()

	h.app.openFile(p, path)
	h.await("open sample.txt", func() bool { return p.docs.byPath(path) != nil })
	d := p.docs.byPath(path)
	cur, _ := d.view.Text()
	edited := "line 1 unsaved\nline 2\nline 3 v3\nline 4 v3\nline 5\nline 6\n"
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: len(cur)}, Text: edited}}); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Select lines 3..4 (0-based lines 2..3) and open via editor context menu.
	selectEditorLines(t, h, d, 2, 3, 4)
	rightClickInsideEditorSelection(t, h, d)
	h.popupClick(h.shared("native.localHistory"))
	h.popupClick(h.shared("desktop.contextMenu.showSelectionHistory"))

	words := h.app.text.History
	h.await("selection history ready", func() bool {
		return p.history.open && !p.history.loading && len(p.history.entries) == 2 &&
			p.history.ready && p.history.diff != nil && p.history.diff.file != nil && !p.history.diff.loading
	})
	h.settle()

	if p.history.selection != (localHistorySelection{start: 3, end: 4}) {
		t.Fatalf("history.selection = %+v, want {3, 4}", p.history.selection)
	}
	if !h.shows(words.TitleForSelection("sample.txt")) || !h.shows(words.SelectionLines("src/sample.txt", 3, 4)) {
		t.Fatalf("missing selection title or line description in dialog")
	}

	// Filtered diff only includes lines 3..4 with original 1-based line numbers.
	diffLines := p.history.diff.file.Lines
	if len(diffLines) != 4 {
		t.Fatalf("filtered diff lines = %+v, want 4 lines (2 removed + 2 added)", diffLines)
	}
	for _, line := range diffLines {
		if strings.Contains(line.Content, "line 1") || strings.Contains(line.Content, "line 6") {
			t.Fatalf("outside line leaked into selection diff: %+v", line)
		}
		if line.OldLine != nil && (*line.OldLine < 3 || *line.OldLine > 4) {
			t.Fatalf("unexpected OldLine %d outside [3..4]", *line.OldLine)
		}
		if line.NewLine != nil && (*line.NewLine < 3 || *line.NewLine > 4) {
			t.Fatalf("unexpected NewLine %d outside [3..4]", *line.NewLine)
		}
	}

	// Selecting a snapshot where lines 3..4 match shows the selection-identical banner.
	h.app.recordLocalHistory(p, path, "save", historyTexts{after: []byte("line 1 other\nline 2\nline 3 v3\nline 4 v3\nline 5\nline 6\n")}, historyByUser)
	h.settle()
	h.app.openLocalHistorySelection(p, path, localHistorySelection{start: 3, end: 4})
	h.await("selection history reloaded", func() bool {
		return p.history.open && !p.history.loading && len(p.history.entries) == 3 &&
			p.history.ready && p.history.diff != nil && p.history.diff.file != nil && !p.history.diff.loading
	})
	h.settle()
	if p.history.diff.differences() != 0 || !h.shows(words.SelectionIdentical) {
		t.Fatalf("expected 0 selection diffs and identical banner, got diffs=%d", p.history.diff.differences())
	}

	if !h.pageHit(words.RestoreSelection).Disabled {
		t.Fatal("identical selection should disable restore")
	}
	// Select oldest v1 snapshot and click Restore Selection.
	h.app.selectLocalHistory(p, len(p.history.entries)-1)
	h.await("v1 comparison ready", func() bool {
		return p.history.ready && p.history.diff != nil && p.history.diff.file != nil && !p.history.diff.loading && p.history.selectionRestore.valid
	})
	h.settle()
	restoreHit := h.pageHit(words.RestoreSelection)
	if restoreHit.Disabled {
		t.Fatal("Restore Selection button must be enabled for differing selection")
	}
	h.click(center(restoreHit.Bounds))
	h.settle()

	if p.history.open || p.history.diff != nil || len(p.diffs.list) != 0 {
		t.Fatalf("modal should close and release diff after Restore Selection (open=%v diff=%v)", p.history.open, p.history.diff)
	}
	if p.history.selectionRestore.valid || p.history.selectionRestore.changed || p.history.selectionRestore.currentLen != 0 || p.history.selectionRestore.currentHash != ([32]byte{}) {
		t.Fatal("closed window retained selection restore plan")
	}
	afterRestore, _ := d.view.Text()
	wantAfterRestore := "line 1 unsaved\nline 2\nline 3 v1\nline 4 v1\nline 5\nline 6\n"
	if string(afterRestore) != wantAfterRestore {
		t.Fatalf("buffer after Restore Selection = %q, want %q", string(afterRestore), wantAfterRestore)
	}

	// Editor Undo reverts the scoped restore cleanly in one step.
	if !d.view.Undo() {
		t.Fatal("Undo failed after Restore Selection")
	}
	afterUndo, _ := d.view.Text()
	if string(afterUndo) != edited {
		t.Fatalf("buffer after Undo = %q, want %q", string(afterUndo), edited)
	}

	// Restore snapshot was recorded and performed actions logged.
	storage, _ := h.app.localHistoryDirectory(root)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entries, err := h.app.kernel.(localHistoryKernel).HistoryEntries(ctx, root, storage, "src/sample.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(entries, func(e core.HistoryEntry) bool { return e.Reason == "restored" }) {
		t.Fatalf("expected restored snapshot in history entries: %+v", entries)
	}
	actions := recordedPerformedActions(logger)
	if !slices.Contains(actions, [2]string{"localHistory.showSelection", string(surfaceContextMenu)}) ||
		!slices.Contains(actions, [2]string{"localHistory.restoreSelection", string(surfaceButton)}) {
		t.Fatalf("recorded performed actions = %v", actions)
	}
}

func TestLocalHistorySelectionRenameDeleteAndStaleDocument(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "src/sample.txt")
	path := filepath.Join(root, "src", "sample.txt")
	v1 := "a\nb1\nc1\nd\n"
	v2 := "a\nb2\nc2\nd\n"
	if err := os.WriteFile(path, []byte(v2), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })
	h.app.settings.DisableAutoSave = true

	p := h.openTree(t, root)
	h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte(v1), after: []byte(v2)}, historyByUser)
	h.settle()

	h.app.openFile(p, path)
	h.await("open sample.txt", func() bool { return p.docs.byPath(path) != nil })
	d := p.docs.byPath(path)

	sel := localHistorySelection{start: 2, end: 3}
	h.app.openLocalHistorySelection(p, path, sel)
	h.await("selection history loaded", func() bool {
		return p.history.open && !p.history.loading && len(p.history.entries) == 2 &&
			p.history.ready && p.history.diff != nil && !p.history.diff.loading
	})
	h.settle()

	// 1. Rename preserves selection scope across reload.
	words := h.app.text.History
	p.history.label.SetText("Checkpoint sel")
	h.settle()
	h.click(center(localHistoryRenameButton(h).Bounds))
	h.await("rename complete", func() bool {
		return !p.history.busy && !p.history.loading && len(p.history.entries) == 2 && p.history.entries[0].Label == "Checkpoint sel"
	})
	if p.history.selection != sel {
		t.Fatalf("selection lost after rename: got %+v, want %+v", p.history.selection, sel)
	}

	// 2. Delete preserves selection scope across reload.
	h.click(center(h.pageHit(words.Delete).Bounds))
	h.await("delete complete", func() bool {
		return !p.history.busy && !p.history.loading && len(p.history.entries) == 1 &&
			p.history.ready && p.history.diff != nil && !p.history.diff.loading
	})
	if p.history.selection != sel {
		t.Fatalf("selection lost after delete: got %+v, want %+v", p.history.selection, sel)
	}

	// 3. Stale document mutation rejects Restore Selection, refreshes diff, and leaves text intact.
	cur, _ := d.view.Text()
	drifted := "changed above\nb2\nc2\nd\n"
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: len(cur)}, Text: drifted}}); err != nil {
		t.Fatal(err)
	}
	h.click(center(h.pageHit(words.RestoreSelection).Bounds))
	h.await("stale comparison refreshed", func() bool {
		return p.history.open && p.history.ready && p.history.diff != nil && !p.history.diff.loading && p.history.failure == words.SelectionChanged
	})
	gotBuf, _ := d.view.Text()
	if string(gotBuf) != drifted {
		t.Fatalf("stale restore altered document: got %q, want %q", string(gotBuf), drifted)
	}
	if slices.Contains(recordedPerformedActions(logger), [2]string{"localHistory.restoreSelection", string(surfaceButton)}) {
		t.Fatal("stale selection logged as restored")
	}
	rejected := false
	logger.mu.Lock()
	events := slices.Clone(logger.events)
	logger.mu.Unlock()
	for _, ev := range events {
		if ev.Event == "app.notification.operation_rejected" &&
			ev.Fields["operation"] == "local_history_restore_selection" &&
			ev.Fields["reason"] == "stale_selection" {
			rejected = true
			break
		}
	}
	if !rejected {
		t.Fatalf("expected operation_rejected for stale_selection, got events: %+v", events)
	}

	// 4. Shrinking file so selection is partially or fully out of range surfaces
	// SelectionOutOfRange, disables restore, and never shows the identical banner.
	cur, _ = d.view.Text()
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: len(cur)}, Text: "only line 1\nonly line 2\n"}}); err != nil {
		t.Fatal(err)
	}
	h.app.openLocalHistorySelection(p, path, localHistorySelection{start: 2, end: 4})
	h.await("partial out-of-range check settled", func() bool {
		return p.history.open && !p.history.loading && p.history.ready && p.history.failure == words.SelectionOutOfRange
	})
	h.settle()
	if !h.pageHit(words.RestoreSelection).Disabled {
		t.Fatal("Restore Selection must be disabled when selected range is partially out of bounds")
	}
	if h.shows(words.SelectionIdentical) {
		t.Fatal("SelectionIdentical banner must not show on partial out-of-range failure")
	}

	cur, _ = d.view.Text()
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: len(cur)}, Text: "only one line\n"}}); err != nil {
		t.Fatal(err)
	}
	h.app.openLocalHistorySelection(p, path, localHistorySelection{start: 3, end: 4})
	h.await("out-of-range check settled", func() bool {
		return p.history.open && !p.history.loading && p.history.ready && p.history.failure == words.SelectionOutOfRange
	})
	h.settle()
	if !h.pageHit(words.RestoreSelection).Disabled {
		t.Fatal("Restore Selection must be disabled when selected range is out of bounds")
	}
	if h.shows(words.SelectionIdentical) {
		t.Fatal("SelectionIdentical banner must not show on out-of-range failure")
	}
	h.app.closeLocalHistory(p)
}

func TestLocalHistorySelectionCRLFEndToEnd(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "src/crlf.txt")
	path := filepath.Join(root, "src", "crlf.txt")
	v1 := "top-old\r\nkeep\r\nmid-old-1\r\nmid-old-2\r\nbot\r\n"
	v2 := "top-new\r\nkeep\r\nmid-new\r\nbot\r\n"
	if err := os.WriteFile(path, []byte(v2), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	p := h.openTree(t, root)
	h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte(v1), after: []byte(v2)}, historyByUser)
	h.settle()

	h.app.openFile(p, path)
	h.await("open crlf.txt", func() bool { return p.docs.byPath(path) != nil })
	d := p.docs.byPath(path)

	h.app.openLocalHistorySelection(p, path, localHistorySelection{start: 3, end: 3})
	h.await("crlf history ready", func() bool {
		return p.history.open && !p.history.loading && len(p.history.entries) == 2 &&
			p.history.ready && p.history.diff != nil && !p.history.diff.loading
	})
	h.app.selectLocalHistory(p, 1)
	h.await("crlf v1 diff ready", func() bool {
		return p.history.ready && p.history.diff != nil && !p.history.diff.loading && p.history.selectionRestore.changesText()
	})
	h.settle()

	if p.history.failure != "" {
		t.Fatalf("unexpected failure for CRLF file: %q", p.history.failure)
	}
	h.click(center(h.pageHit(h.app.text.History.RestoreSelection).Bounds))
	h.settle()

	got, _ := d.view.Text()
	want := "top-new\r\nkeep\r\nmid-old-1\r\nmid-old-2\r\nbot\r\n"
	if string(got) != want {
		t.Fatalf("CRLF restore = %q, want %q", string(got), want)
	}
	if !d.view.Undo() {
		t.Fatal("Undo failed after CRLF restore")
	}
	undone, _ := d.view.Text()
	if string(undone) != v2 {
		t.Fatalf("CRLF undo = %q, want %q", string(undone), v2)
	}
}

func TestLocalHistorySelectionLoneCREndToEnd(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "src/lonecr.txt")
	path := filepath.Join(root, "src", "lonecr.txt")
	v1 := "top-old\nkeep\nalpha\rbeta\nbot\n"
	v2 := "top-new\nkeep\nalpha\rBETA\nbot\n"
	if err := os.WriteFile(path, []byte(v2), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	p := h.openTree(t, root)
	h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte(v1), after: []byte(v2)}, historyByUser)
	h.settle()

	h.app.openFile(p, path)
	h.await("open lonecr.txt", func() bool { return p.docs.byPath(path) != nil })
	d := p.docs.byPath(path)

	h.app.openLocalHistorySelection(p, path, localHistorySelection{start: 3, end: 3})
	h.await("lone CR history ready", func() bool {
		return p.history.open && !p.history.loading && len(p.history.entries) == 2 &&
			p.history.ready && p.history.diff != nil && !p.history.diff.loading
	})
	h.app.selectLocalHistory(p, 1)
	h.await("lone CR v1 diff ready", func() bool {
		return p.history.ready && p.history.diff != nil && !p.history.diff.loading
	})
	h.settle()

	if p.history.failure != "" {
		t.Fatalf("lone CR file should not report failure (got %q)", p.history.failure)
	}
	if !p.history.selectionRestore.valid || !p.history.selectionRestore.changesText() {
		t.Fatalf("lone CR restore plan invalid: %+v", p.history.selectionRestore)
	}
	if len(p.history.diff.file.Lines) != 2 {
		t.Fatalf("lone CR filtered diff lines = %+v, want 2", p.history.diff.file.Lines)
	}
	restoreHit := h.pageHit(h.app.text.History.RestoreSelection)
	if restoreHit.Disabled {
		t.Fatal("Restore Selection must be enabled for lone CR file")
	}
	h.click(center(restoreHit.Bounds))
	h.settle()

	got, _ := d.view.Text()
	want := "top-new\nkeep\nalpha\rbeta\nbot\n"
	if string(got) != want {
		t.Fatalf("lone CR restore = %q, want %q", string(got), want)
	}
}

func TestLocalHistorySelectionClosedDocumentOpenWaiters(t *testing.T) {
	setup := func(t *testing.T) (*harness, *project, *treeRecordingLog, string, string, string) {
		t.Helper()
		root := t.TempDir()
		writeTreeFiles(t, root, "src/closed.txt")
		path := filepath.Join(root, "src", "closed.txt")
		v1 := "top\nmid-old\nend\n"
		v2 := "top\nmid-new\nend\n"
		if err := os.WriteFile(path, []byte(v2), 0o600); err != nil {
			t.Fatal(err)
		}
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		logger := &treeRecordingLog{}
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })
		h.app.settings.DisableAutoSave = true
		p := h.openTree(t, root)
		h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte(v1), after: []byte(v2)}, historyByUser)
		h.settle()

		h.app.openFile(p, path)
		h.await("open closed.txt", func() bool { return p.docs.byPath(path) != nil })
		d := p.docs.byPath(path)
		h.app.openLocalHistorySelection(p, path, localHistorySelection{start: 2, end: 2})
		h.await("history ready", func() bool {
			return p.history.open && !p.history.loading && len(p.history.entries) == 2 &&
				p.history.ready && p.history.diff != nil && !p.history.diff.loading
		})
		h.app.selectLocalHistory(p, 1)
		h.await("v1 ready", func() bool {
			return p.history.ready && p.history.diff != nil && !p.history.diff.loading && p.history.selectionRestore.changesText()
		})
		h.app.closeDocument(p, d.id)
		h.await("document closed", func() bool { return p.docs.byPath(path) == nil })
		h.settle()
		return h, p, logger, path, v1, v2
	}

	t.Run("restores-when-reopened", func(t *testing.T) {
		h, p, logger, path, v1, _ := setup(t)
		h.click(center(h.pageHit(h.app.text.History.RestoreSelection).Bounds))
		h.await("reopened and restored", func() bool {
			d := p.docs.byPath(path)
			if d == nil {
				return false
			}
			got, _ := d.view.Text()
			return !p.history.open && !p.history.restoreOpening && string(got) == v1
		})
		if !slices.Contains(recordedPerformedActions(logger), [2]string{"localHistory.restoreSelection", string(surfaceButton)}) {
			t.Fatalf("expected restoreSelection performed action, got %v", recordedPerformedActions(logger))
		}
	})

	t.Run("stale-on-disk-drift", func(t *testing.T) {
		h, p, logger, path, _, _ := setup(t)
		drifted := "top-drifted\nmid-new\nend\n"
		if err := os.WriteFile(path, []byte(drifted), 0o600); err != nil {
			t.Fatal(err)
		}
		words := h.app.text.History
		h.click(center(h.pageHit(words.RestoreSelection).Bounds))
		h.await("stale detected and refreshed", func() bool {
			return p.history.open && !p.history.restoreOpening && p.history.ready &&
				p.history.diff != nil && !p.history.diff.loading && p.history.failure == words.SelectionChanged
		})
		d := p.docs.byPath(path)
		if d == nil {
			t.Fatal("expected document to be open after stale check")
		}
		got, _ := d.view.Text()
		if string(got) != drifted {
			t.Fatalf("drifted document altered: got %q, want %q", string(got), drifted)
		}
		if slices.Contains(recordedPerformedActions(logger), [2]string{"localHistory.restoreSelection", string(surfaceButton)}) {
			t.Fatal("drifted document must not log restoreSelection")
		}
	})

	t.Run("deleted-file-open-failure-clears-restorable", func(t *testing.T) {
		h, p, _, path, _, _ := setup(t)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		words := h.app.text.History
		h.click(center(h.pageHit(words.RestoreSelection).Bounds))
		h.await("open failure cleared restore state", func() bool {
			return p.history.open && !p.history.restoreOpening && !p.history.ready && !p.history.selectionRestore.changesText()
		})
		h.settle()
		if !h.pageHit(words.RestoreSelection).Disabled {
			t.Fatal("Restore Selection must be disabled after open failure")
		}
	})

	t.Run("double-click-does-not-enqueue-duplicate-waiter", func(t *testing.T) {
		h, p, logger, path, v1, _ := setup(t)
		h.app.restoreLocalHistorySelection(p)
		h.app.restoreLocalHistorySelection(p)
		cleanPath := filepath.Clean(path)
		if !p.history.restoreOpening {
			t.Fatal("expected restoreOpening to be true while document is opening")
		}
		if got := len(p.docs.openWaiters[cleanPath]); got != 1 {
			t.Fatalf("openWaiters count = %d, want 1", got)
		}
		h.await("reopened and restored once", func() bool {
			d := p.docs.byPath(cleanPath)
			if d == nil {
				return false
			}
			got, _ := d.view.Text()
			return !p.history.open && !p.history.restoreOpening && string(got) == v1
		})
		count := 0
		for _, act := range recordedPerformedActions(logger) {
			if act == [2]string{"localHistory.restoreSelection", string(surfaceButton)} {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("restoreSelection performed %d times, want 1", count)
		}
	})
}

func TestLocalHistorySelectionAtomicReplacementSubtitleAndRestore(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "src/block.txt")
	path := filepath.Join(root, "src", "block.txt")
	v1 := "header\nold-a\nold-b\nfooter\n"
	v2 := "header\nnew-a\nnew-b\nfooter\n"
	if err := os.WriteFile(path, []byte(v2), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	p := h.openTree(t, root)
	h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte(v1), after: []byte(v2)}, historyByUser)
	h.settle()

	h.app.openFile(p, path)
	h.await("open block.txt", func() bool { return p.docs.byPath(path) != nil })
	d := p.docs.byPath(path)

	// Select only line 2, which straddles the [2..3] replacement block.
	h.app.openLocalHistorySelection(p, path, localHistorySelection{start: 2, end: 2})
	h.await("selection history ready", func() bool {
		return p.history.open && !p.history.loading && len(p.history.entries) == 2 &&
			p.history.ready && p.history.diff != nil && !p.history.diff.loading
	})
	h.app.selectLocalHistory(p, 1)
	h.await("v1 diff ready", func() bool {
		return p.history.ready && p.history.diff != nil && !p.history.diff.loading && p.history.selectionRestore.changesText()
	})
	h.settle()

	words := h.app.text.History
	if p.history.selectionRestore.startLine != 2 || p.history.selectionRestore.endLine != 3 {
		t.Fatalf("expanded restore range = [%d..%d], want [2..3]", p.history.selectionRestore.startLine, p.history.selectionRestore.endLine)
	}
	wantSubtitle := words.SelectionLines("src/block.txt", 2, 3)
	if !h.shows(wantSubtitle) {
		t.Fatalf("modal subtitle missing expanded range %q", wantSubtitle)
	}

	h.click(center(h.pageHit(words.RestoreSelection).Bounds))
	h.settle()
	got, _ := d.view.Text()
	if string(got) != v1 {
		t.Fatalf("atomic replacement restore = %q, want %q", string(got), v1)
	}
}

func TestLocalHistorySelectionCommandPaletteEndToEnd(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "src/palette.txt")
	path := filepath.Join(root, "src", "palette.txt")
	v1 := "top-old\nkeep-1\nmid-old\nkeep-2\nend-old\n"
	v2 := "top-new\nkeep-1\nmid-new\nkeep-2\nend-new\n"
	if err := os.WriteFile(path, []byte(v2), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	p := h.openTree(t, root)
	h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte(v1), after: []byte(v2)}, historyByUser)
	h.settle()

	h.app.openFile(p, path)
	h.await("open palette.txt", func() bool { return p.docs.byPath(path) != nil })
	d := p.docs.byPath(path)
	selectEditorLines(t, h, d, 2, 2, 4)

	if !runCommand(h.app, "localHistory.showSelection") {
		t.Fatal("command palette failed to run localHistory.showSelection")
	}
	h.await("palette history modal ready", func() bool {
		return p.history.open && !p.history.loading && len(p.history.entries) == 2 &&
			p.history.ready && p.history.diff != nil && !p.history.diff.loading
	})
	h.app.selectLocalHistory(p, 1)
	h.await("v1 diff ready", func() bool {
		return p.history.ready && p.history.diff != nil && !p.history.diff.loading && p.history.selectionRestore.changesText()
	})
	h.settle()
	if p.history.selection != (localHistorySelection{start: 3, end: 3}) {
		t.Fatalf("selection = %+v, want {3, 3}", p.history.selection)
	}

	h.click(center(h.pageHit(h.app.text.History.RestoreSelection).Bounds))
	h.settle()
	got, _ := d.view.Text()
	want := "top-new\nkeep-1\nmid-old\nkeep-2\nend-new\n"
	if string(got) != want {
		t.Fatalf("command palette restore = %q, want %q", string(got), want)
	}
}
