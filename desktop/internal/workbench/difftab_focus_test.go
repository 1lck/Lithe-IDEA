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
