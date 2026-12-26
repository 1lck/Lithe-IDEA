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

func intPtr(n int) *int { return &n }

func TestLocalHistorySelectionUnitDiffFilterAndEditPlan(t *testing.T) {
	t.Run("filter-excludes-outside-changes-and-preserves-line-numbers", func(t *testing.T) {
		compared := core.GitDiffFile{
			Path:   "main.go",
			Status: "M",
			Lines: []core.GitDiffLine{
				{LineType: "removed", Content: "top-old", OldLine: intPtr(1)},
				{LineType: "added", Content: "top-new", NewLine: intPtr(1)},
				{LineType: "context", Content: "keep-2", OldLine: intPtr(2), NewLine: intPtr(2)},
				{LineType: "removed", Content: "mid-old", OldLine: intPtr(3)},
				{LineType: "added", Content: "mid-new", NewLine: intPtr(3)},
				{LineType: "context", Content: "keep-4", OldLine: intPtr(4), NewLine: intPtr(4)},
				{LineType: "removed", Content: "bot-old", OldLine: intPtr(5)},
				{LineType: "added", Content: "bot-new", NewLine: intPtr(5)},
			},
			Rows: []core.GitDiffRow{
				{OldLine: intPtr(1), NewLine: intPtr(1), Left: "top-old", Right: "top-new", Kind: "changed"},
				{OldLine: intPtr(2), NewLine: intPtr(2), Left: "keep-2", Kind: "context"},
				{OldLine: intPtr(3), NewLine: intPtr(3), Left: "mid-old", Right: "mid-new", Kind: "changed", LeftChanges: [][2]int{{4, 7}}, RightChanges: [][2]int{{4, 7}}},
				{OldLine: intPtr(4), NewLine: intPtr(4), Left: "keep-4", Kind: "context"},
				{OldLine: intPtr(5), NewLine: intPtr(5), Left: "bot-old", Right: "bot-new", Kind: "changed"},
			},
		}

		res := filterLocalHistoryDiffForSelection(compared, localHistorySelection{start: 3, end: 4})
		if res.file.Additions != 1 || res.file.Deletions != 1 {
			t.Fatalf("filtered counts = +%d -%d, want +1 -1", res.file.Additions, res.file.Deletions)
		}
		if len(res.file.Lines) != 3 {
			t.Fatalf("filtered lines = %+v, want 3 lines", res.file.Lines)
		}
		if res.file.Lines[0].OldLine == nil || *res.file.Lines[0].OldLine != 3 ||
			res.file.Lines[1].NewLine == nil || *res.file.Lines[1].NewLine != 3 ||
			res.file.Lines[2].NewLine == nil || *res.file.Lines[2].NewLine != 4 {
			t.Fatalf("filtered line numbers = %+v", res.file.Lines)
		}
		if len(res.file.Rows) != 2 || len(res.file.Rows[0].LeftChanges) != 1 {
			t.Fatalf("filtered rows = %+v, want 2 rows keeping word highlight", res.file.Rows)
		}
		if !res.restore.valid || res.restore.startLine != 3 || res.restore.endLine != 4 {
			t.Fatalf("restore range = %+v, want valid [3..4]", res.restore)
		}
		if !slices.Equal(res.restore.restoreLines, []string{"mid-old", "keep-4"}) {
			t.Fatalf("restoreLines = %v", res.restore.restoreLines)
		}
		if !slices.Equal(res.restore.expectedCurrentLines, []string{"mid-new", "keep-4"}) {
			t.Fatalf("expectedCurrentLines = %v", res.restore.expectedCurrentLines)
		}
	})

	t.Run("filter-pure-deletion-boundaries", func(t *testing.T) {
		compared := core.GitDiffFile{
			Path:   "notes.txt",
			Status: "M",
			Lines: []core.GitDiffLine{
				{LineType: "removed", Content: "top-del", OldLine: intPtr(1)},
				{LineType: "context", Content: "line-1", OldLine: intPtr(2), NewLine: intPtr(1)},
				{LineType: "removed", Content: "mid-del", OldLine: intPtr(3)},
				{LineType: "context", Content: "line-2", OldLine: intPtr(4), NewLine: intPtr(2)},
				{LineType: "removed", Content: "bot-del", OldLine: intPtr(5)},
			},
		}

		// Selecting lines 1..2 includes mid-del, top-del (since start==1), and bot-del (since end==totalNew).
		all := filterLocalHistoryDiffForSelection(compared, localHistorySelection{start: 1, end: 2})
		if all.file.Deletions != 3 || !slices.Equal(all.restore.restoreLines, []string{"top-del", "line-1", "mid-del", "line-2", "bot-del"}) {
			t.Fatalf("whole-range deletions = %+v", all)
		}

		// Selecting only line 1 excludes mid-del (between 1 and 2) and bot-del (after 2).
		onlyFirst := filterLocalHistoryDiffForSelection(compared, localHistorySelection{start: 1, end: 1})
		if onlyFirst.file.Deletions != 1 || !slices.Equal(onlyFirst.restore.restoreLines, []string{"top-del", "line-1"}) {
			t.Fatalf("first-line deletion = %+v", onlyFirst)
		}

		// Selecting only line 2 excludes top-del and mid-del.
		onlySecond := filterLocalHistoryDiffForSelection(compared, localHistorySelection{start: 2, end: 2})
		if onlySecond.file.Deletions != 1 || !slices.Equal(onlySecond.restore.restoreLines, []string{"line-2", "bot-del"}) {
			t.Fatalf("second-line deletion = %+v", onlySecond)
		}
	})

	t.Run("filter-atomic-replacement-and-line-wise-pure-addition", func(t *testing.T) {
		replacement := core.GitDiffFile{
			Path:   "a.txt",
			Status: "M",
			Lines: []core.GitDiffLine{
				{LineType: "context", Content: "1", OldLine: intPtr(1), NewLine: intPtr(1)},
				{LineType: "removed", Content: "old-a", OldLine: intPtr(2)},
				{LineType: "removed", Content: "old-b", OldLine: intPtr(3)},
				{LineType: "added", Content: "new-a", NewLine: intPtr(2)},
				{LineType: "added", Content: "new-b", NewLine: intPtr(3)},
				{LineType: "context", Content: "4", OldLine: intPtr(4), NewLine: intPtr(4)},
			},
		}
		// Selecting just line 2 keeps the straddling replacement hunk atomic (lines 2..3).
		straddle := filterLocalHistoryDiffForSelection(replacement, localHistorySelection{start: 2, end: 2})
		if !straddle.restore.valid || straddle.restore.startLine != 2 || straddle.restore.endLine != 3 {
			t.Fatalf("straddle restore = %+v, want [2..3]", straddle.restore)
		}
		if !slices.Equal(straddle.restore.restoreLines, []string{"old-a", "old-b"}) {
			t.Fatalf("straddle restoreLines = %v", straddle.restore.restoreLines)
		}

		// Pure addition lines filter line-by-line so restoring line 3 deletes only line 3.
		pureAdd := core.GitDiffFile{
			Path:   "a.txt",
			Status: "M",
			Lines: []core.GitDiffLine{
				{LineType: "context", Content: "1", OldLine: intPtr(1), NewLine: intPtr(1)},
				{LineType: "added", Content: "ins-2", NewLine: intPtr(2)},
				{LineType: "added", Content: "ins-3", NewLine: intPtr(3)},
				{LineType: "added", Content: "ins-4", NewLine: intPtr(4)},
				{LineType: "context", Content: "5", OldLine: intPtr(2), NewLine: intPtr(5)},
			},
		}
		midAdd := filterLocalHistoryDiffForSelection(pureAdd, localHistorySelection{start: 3, end: 3})
		if !midAdd.restore.valid || midAdd.restore.startLine != 3 || midAdd.restore.endLine != 3 ||
			len(midAdd.restore.restoreLines) != 0 || !slices.Equal(midAdd.restore.expectedCurrentLines, []string{"ins-3"}) {
			t.Fatalf("mid pure addition = %+v", midAdd.restore)
		}
	})

	t.Run("filter-out-of-range-invalid", func(t *testing.T) {
		compared := core.GitDiffFile{
			Path:   "a.txt",
			Status: "M",
			Lines:  []core.GitDiffLine{{LineType: "context", Content: "only", OldLine: intPtr(1), NewLine: intPtr(1)}},
		}
		out := filterLocalHistoryDiffForSelection(compared, localHistorySelection{start: 4, end: 5})
		if out.restore.valid || len(out.file.Lines) != 0 {
			t.Fatalf("out-of-range result = %+v, want invalid empty", out)
		}
		partialOut := filterLocalHistoryDiffForSelection(compared, localHistorySelection{start: 1, end: 2})
		if partialOut.restore.valid || len(partialOut.file.Lines) != 0 {
			t.Fatalf("partial out-of-range result = %+v, want invalid empty", partialOut)
		}
	})

	t.Run("edit-plan-replacements-deletions-crlf-and-stale", func(t *testing.T) {
		apply := func(src string, plan selectionRestorePlan) (string, bool) {
			edit, ok := selectionLineReplaceEdit([]byte(src), plan)
			if !ok {
				return "", false
			}
			return src[:edit.Range.Start] + edit.Text + src[edit.Range.End:], true
		}

		// Multi-line expand/shrink replacement with LF.
		got, ok := apply("one\ntwo-new\nthree\n", selectionRestorePlan{
			valid:                true,
			startLine:            2,
			endLine:              2,
			restoreLines:         []string{"two-a", "two-b"},
			expectedCurrentLines: []string{"two-new"},
		})
		if !ok || got != "one\ntwo-a\ntwo-b\nthree\n" {
			t.Fatalf("expand replace = (%q, %v)", got, ok)
		}

		// CRLF preservation.
		gotCRLF, ok := apply("one\r\ntwo-new\r\nthree\r\n", selectionRestorePlan{
			valid:                true,
			startLine:            2,
			endLine:              2,
			restoreLines:         []string{"two-a", "two-b"},
			expectedCurrentLines: []string{"two-new"},
		})
		if !ok || gotCRLF != "one\r\ntwo-a\r\ntwo-b\r\nthree\r\n" {
			t.Fatalf("CRLF replace = (%q, %v)", gotCRLF, ok)
		}

		// Pure deletion in middle (with trailing newline).
		gotDelMid, ok := apply("one\nins\nthree\n", selectionRestorePlan{
			valid:                true,
			startLine:            2,
			endLine:              2,
			restoreLines:         nil,
			expectedCurrentLines: []string{"ins"},
		})
		if !ok || gotDelMid != "one\nthree\n" {
			t.Fatalf("pure delete middle = (%q, %v)", gotDelMid, ok)
		}

		// Pure deletion on final line without trailing newline.
		gotDelLast, ok := apply("one\nins", selectionRestorePlan{
			valid:                true,
			startLine:            2,
			endLine:              2,
			restoreLines:         nil,
			expectedCurrentLines: []string{"ins"},
		})
		if !ok || gotDelLast != "one" {
			t.Fatalf("pure delete last without trailing LF = (%q, %v)", gotDelLast, ok)
		}

		// Pure deletion of entire file.
		gotDelAll, ok := apply("ins1\nins2", selectionRestorePlan{
			valid:                true,
			startLine:            1,
			endLine:              2,
			restoreLines:         nil,
			expectedCurrentLines: []string{"ins1", "ins2"},
		})
		if !ok || gotDelAll != "" {
			t.Fatalf("pure delete all = (%q, %v)", gotDelAll, ok)
		}

		// Stale content rejected.
		if _, ok := apply("one\ndrifted\nthree\n", selectionRestorePlan{
			valid:                true,
			startLine:            2,
			endLine:              2,
			restoreLines:         []string{"two-old"},
			expectedCurrentLines: []string{"two-new"},
		}); ok {
			t.Fatal("stale line content should be rejected")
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
	if p.history.selectionRestore.current != nil {
		t.Fatal("closed window retained selection buffer")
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
