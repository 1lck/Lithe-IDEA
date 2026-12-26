package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/gfx"
)

// TestDiffOpenFileLandsAtCurrentDifference reproduces #3371: stepping to a difference and then
// using the toolbar Open File button must open the working file at that difference, not at the
// top of the file.
func TestDiffOpenFileLandsAtCurrentDifference(t *testing.T) {
	dir := newTestRepository(t)
	base := newGitJavaLongFile(60)
	base[12] = "int firstOriginal = 1;"
	base[44] = "int secondOriginal = 2;"
	if err := os.WriteFile(filepath.Join(dir, "Main.java"), []byte(strings.Join(base, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "Main.java")
	gitRun(t, dir, "commit", "-m", "initial")

	work := append([]string(nil), base...)
	work[12] = "int firstRenamed = 11;"
	work[44] = "int secondRenamed = 22;"
	if err := os.WriteFile(filepath.Join(dir, "Main.java"), []byte(strings.Join(work, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	d := openDiffTab(t, h, p, "Main.java")
	if d.differences() < 2 {
		t.Fatalf("expected two differences, got %d", d.differences())
	}
	// readDiff already stepped to the first; step to the second.
	d.step(1)
	h.redraw()
	h.settle()
	if d.current != 1 {
		t.Fatalf("current = %d, want 1", d.current)
	}

	h.clickShared("git.openFile")
	h.settleChain()
	mainPath := filepath.Join(dir, "Main.java")
	h.await("Main.java opened via Open File", func() bool {
		doc := p.selectedDocument(p.docs.group)
		return doc != nil && doc.path == mainPath && !doc.tabless
	})
	doc := p.selectedDocument(p.docs.group)
	gotLine, _ := doc.view.CaretUTF16()
	if gotLine != 44 {
		t.Fatalf("Open File landed at line %d, want the current difference at line 44", gotLine)
	}
}

func TestDiffOpenFileAfterSteppingToInsertionFromBeforePane(t *testing.T) {
	for _, tc := range []struct {
		name       string
		insertAt   int
		moveCaret  bool
		wantLine   int
		wantColumn int
	}{
		{name: "before context", insertAt: 44, wantLine: 44},
		{name: "at end", insertAt: 60, wantLine: 60},
		{name: "manual position in following context", insertAt: 44, moveCaret: true, wantLine: 47, wantColumn: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newTestRepository(t)
			commitLongFile(t, dir, numberedLines(60), func(lines []string) []string {
				lines[12] = "first change"
				return slices.Insert(lines, tc.insertAt, "added one", "added two", "added three")
			})
			h := newHarness(t, &gitKernel{Client: core.NewClient()})
			p := h.openCommit(dir)
			d := openDiffTab(t, h, p, "long.txt")
			h.app.setDiffMode(p, d, true, false)
			h.redraw()
			focusDiffSideForTest(t, h, d.before)
			h.clickShared("git.diff.nextDifference")
			if d.differences() != 2 || d.current != 1 || !d.layout.fragments[1].before.empty() {
				t.Fatalf("expected to step to a pure insertion, current = %d", d.current)
			}
			if tc.moveCaret {
				cell, ok := d.before.view.CaretRect()
				if !ok {
					t.Fatal("before caret not painted")
				}
				h.click(gfx.Point{X: cell.X + 2*cell.Width, Y: cell.Y + cell.Height/2})
			}
			h.clickShared("git.openFile")
			h.await("long.txt opened from split diff", func() bool {
				doc := p.selectedDocument(p.docs.group)
				return doc != nil && doc.path == filepath.Join(dir, "long.txt") && !doc.tabless
			})
			line, column := p.selectedDocument(p.docs.group).view.CaretUTF16()
			if line != tc.wantLine || column != tc.wantColumn {
				t.Fatalf("Open File landed at %d:%d, want %d:%d", line, column, tc.wantLine, tc.wantColumn)
			}
		})
	}
}

// TestDiffFocusHighlight checks the deeper tint laid over the current difference on each side.
func TestDiffFocusHighlight(t *testing.T) {
	palette := diffPalette{added: gfx.RGB24(0x2EA043), removed: gfx.RGB24(0xF85149), modified: gfx.RGB24(0x58A6FF)}
	l := &diffLayout{fragments: []diffFragment{
		{before: diffSpan{start: 2, end: 4}, after: diffSpan{start: 2, end: 5}, kind: diffModified},
		{before: diffSpan{start: 8, end: 8}, after: diffSpan{start: 9, end: 11}, kind: diffAdded},
	}}
	if h, ok := diffFocusHighlight(l, 0, false, palette); !ok || h.StartLine != 2 || h.EndLine != 4 || h.Color.Alpha != diffFocusTint {
		t.Fatalf("after side focus = %+v ok=%v, want lines 2..4 at diffFocusTint", h, ok)
	}
	if h, ok := diffFocusHighlight(l, 0, true, palette); !ok || h.StartLine != 2 || h.EndLine != 3 {
		t.Fatalf("before side focus = %+v ok=%v, want lines 2..3", h, ok)
	}
	// A pure insertion has no before lines: the before side gets no focus tint.
	if _, ok := diffFocusHighlight(l, 1, true, palette); ok {
		t.Fatal("before side of a pure insertion must not get a focus tint")
	}
	if _, ok := diffFocusHighlight(l, -1, false, palette); ok {
		t.Fatal("no current difference must not get a focus tint")
	}
	if _, ok := diffFocusHighlight(l, 5, false, palette); ok {
		t.Fatal("out-of-range current difference must not get a focus tint")
	}
}

func TestDiffFocusReusesPaneDecorations(t *testing.T) {
	_, colors := lightLook()
	a := &App{colors: colors}
	v := editorview.New(editorview.Config{HitID: gfx.Item(1), Label: "diff", Content: editorview.Prepare([]byte("x\ny"))})
	t.Cleanup(v.Close)
	l := &diffLayout{}
	for i := range 2 {
		span := diffSpan{start: i, end: i + 1}
		l.after.marks = append(l.after.marks, diffMark{span: span, kind: diffModified})
		l.fragments = append(l.fragments, diffFragment{after: span, kind: diffModified})
	}
	d := &diffTab{layout: l, after: &diffEditor{view: v}}
	a.decorateDiffEditor(d, d.after, false)
	if allocs := testing.AllocsPerRun(100, func() {
		d.current = 1 - d.current
		a.decorateDiffEditor(d, d.after, false)
	}); allocs != 0 {
		t.Fatalf("changing the focus allocated %g times per step, want 0", allocs)
	}
}

func newEditableDiffProject(t *testing.T) (*harness, *project) {
	t.Helper()
	dir := newTestRepository(t)
	base := numberedLines(60)
	base[44] = "😀line 45"
	commitLongFile(t, dir, base, func(lines []string) []string {
		lines[12] = "first change"
		return slices.Insert(lines, 44, "added one", "added two", "added three")
	})
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	return h, p
}

func TestDiffOpenFileAfterSteppingInEditableDiff(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		before, unified, manual bool
	}{
		{name: "folded from left", before: true},
		{name: "folded from right"},
		{name: "whole unified", unified: true},
		{name: "manual UTF16 position", manual: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, p := newEditableDiffProject(t)
			d := openDiffTab(t, h, p, "long.txt")
			h.app.setDiffMode(p, d, !tc.unified, tc.unified)
			h.app.setDiffWhitespace(p, d, true)
			h.await("editable working copy in the diff", func() bool {
				doc := h.app.diffDocument(d)
				return !d.loading && d.plan == nil && doc != nil && doc.tabless && !doc.dirty() && d.after != nil && !d.after.view.ReadOnly()
			})
			if line, column := d.after.view.CaretUTF16(); line != 12 || column != 0 {
				t.Fatalf("first step after loading working copy = %d:%d, want 12:0", line, column)
			}
			h.app.revealDiffLine(d, 45)
			if line, _ := d.after.view.Caret(); d.current != 1 || line != 44 {
				t.Fatalf("reveal after loading = block %d, line %d, want 1 and 44", d.current, line)
			}
			d.step(-1)
			if tc.before {
				focusDiffSideForTest(t, h, d.before)
			} else {
				focusDiffSideForTest(t, h, d.after)
			}
			h.clickShared("git.diff.nextDifference")
			if d.differences() != 2 || d.current != 1 {
				t.Fatalf("expected to step to the insertion, current = %d", d.current)
			}
			l := d.editorLayout()
			tint, ok := diffFocusHighlight(l, d.current, false, h.app.diffPalette())
			if !ok || tint.StartLine != 44 || tint.EndLine != 46 {
				t.Fatalf("editable focus = %+v, want inserted lines 44..46", tint)
			}
			if len(l.after.marks) != 2 || l.after.marks[1].span != (diffSpan{44, 47}) || l.after.lineCount() != 64 {
				t.Fatalf("working marks = %+v, lines = %d", l.after.marks, l.after.lineCount())
			}
			wantLine, wantColumn := 44, 0
			if tc.manual {
				v := d.after.view
				at := strings.Index(v.TextSnapshot().String(), "line 45")
				if at < 0 || !v.SetSelection(at, at) {
					t.Fatal("cannot move to the following context")
				}
				wantLine, wantColumn = 47, 2
			}
			h.clickShared("git.openFile")
			h.await("long.txt opened from editable diff", func() bool {
				doc := p.selectedDocument(p.docs.group)
				return doc != nil && doc.path == filepath.Join(p.root, "long.txt") && !doc.tabless
			})
			line, column := p.selectedDocument(p.docs.group).view.CaretUTF16()
			if line != wantLine || column != wantColumn {
				t.Fatalf("Open File landed at %d:%d, want %d:%d", line, column, wantLine, wantColumn)
			}
		})
	}
}

func TestDiffFocusDocumentProjection(t *testing.T) {
	for _, split := range []bool{true, false} {
		lines := append(paneFoldLines(), paneLine("removed", 43, 0, "gone"))
		original := layoutDiff(lines, nil, nil, split, false, nil, paneFoldText)
		if len(original.folds) != 2 || len(original.fragments) != 2 {
			t.Fatal("expected folded context, a replacement and a final deletion")
		}
		// In a unified diff the removed words share the pane with the added ones.
		change := original.fragments[0].after
		spans := []diffWord{{line: change.end - 1, start: 0, end: 1, kind: diffModified}}
		if !split {
			spans = append([]diffWord{{line: change.start, start: 0, end: 2, kind: diffModified}}, spans...)
		}
		original.after.words = spans
		l := original.forDocument(41)
		if l.fragments[0].after != (diffSpan{20, 21}) || l.fragments[1].after != (diffSpan{41, 41}) {
			t.Fatalf("split=%v: working spans = %+v", split, l.fragments)
		}
		if len(l.after.words) != 1 || l.after.words[0].line != 20 || l.after.labels != nil || len(l.after.notes) != 0 {
			t.Fatalf("split=%v: working decorations = %+v", split, l.after)
		}
		if top, size := diffRulerRange(l.after.marks[1].span, 1, 41, 2); top != 39 || size != 2 {
			t.Fatalf("split=%v: non-current deletion on ruler = %g+%g, want 39+2", split, top, size)
		}
		if !l.after.marks[1].boundary || original.fragments[0].after != change || len(original.after.notes) == 0 {
			t.Fatalf("split=%v: lost the deletion rule or changed the diff pane", split)
		}
		if split {
			mid := float64(l.fragments[0].before.start) / 2
			if forward, back := l.mapLine(mid, true), l.mapLine(10, false); forward != 10 || back != mid {
				t.Fatalf("folded scroll maps %g to %g and 10 back to %g", mid, forward, back)
			}
		}
	}
}

func TestDiffFocusWhenWorkingDocumentArrives(t *testing.T) {
	for _, test := range []struct {
		name                 string
		fromStart, manual    bool
		wantLine, wantColumn int
	}{
		{name: "initial step", fromStart: true, wantLine: 12},
		{name: "step before changing whitespace", wantLine: 44},
		{name: "manual caret", manual: true, wantLine: 47, wantColumn: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, p := newEditableDiffProject(t)
			p.diffs.split, p.diffs.whole, p.diffs.ignoreSpace = true, false, test.fromStart
			d := openDiffTab(t, h, p, "long.txt")
			if !test.fromStart {
				h.app.revealDiffLine(d, 45)
				if d.current != 1 || !d.atInsertionBoundary() {
					t.Fatal("reveal in folded pane missed the second block")
				}
				if test.manual {
					v := d.after.view
					at := strings.Index(v.TextSnapshot().String(), "line 45")
					if at < 0 || !v.SetSelection(at, at) {
						t.Fatal("cannot move to the following context")
					}
				}
				h.app.setDiffWhitespace(p, d, true)
			}
			h.await("editable projection", func() bool {
				return !d.loading && d.workingLayout != nil && d.editedLayout == nil
			})
			line, column := d.after.view.CaretUTF16()
			if line != test.wantLine || column != test.wantColumn {
				t.Fatalf("projected caret = %d:%d, want %d:%d", line, column, test.wantLine, test.wantColumn)
			}
		})
	}
}

func TestDiffFocusPausesWhileEditing(t *testing.T) {
	h, p := newEditableDiffProject(t)
	p.diffs.split, p.diffs.whole, p.diffs.ignoreSpace = true, false, true
	d := openDiffTab(t, h, p, "long.txt")
	h.await("clean working copy", func() bool {
		return !d.loading && d.workingLayout != nil && d.editedLayout == nil
	})
	h.app.settings.DisableAutoSave = true
	doc := h.app.diffDocument(d)
	clean := d.editorLayout()
	for _, v := range []*editorview.View{d.after.view, doc.view} {
		if !v.ApplyEdit(editorview.Edit{StartLine: 0, EndLine: 0, Text: "unsaved\n"}, true) || !doc.dirty() {
			t.Fatal("failed to edit working copy")
		}
		at, col := d.after.view.Caret()
		current := d.current
		d.step(1)
		edited := d.editorLayout()
		if _, ok := diffFocusHighlight(edited, current, false, h.app.diffPalette()); ok ||
			d.current != current || d.differences() != 0 || len(edited.after.marks) != 0 || d.atInsertionBoundary() {
			t.Fatal("dirty editor retained a stale step, focus or ruler position")
		}
		if line, column := d.after.view.Caret(); line != at || column != col {
			t.Fatalf("stepping while dirty moved caret to %d:%d", line, column)
		}
		if !doc.view.Undo() || doc.dirty() || d.editorLayout() != clean || d.differences() != 2 {
			t.Fatal("undo did not restore the clean projection")
		}
	}

}
