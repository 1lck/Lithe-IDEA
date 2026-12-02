package editorview

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestSemanticReplacementKeepsUnchangedTextOutOfEditAndUndo(t *testing.T) {
	before := "alpha\n" + strings.Repeat("unchanged line\n", 8000)
	after := "alphabet\n" + strings.Repeat("unchanged line\n", 8000)
	v := newTestView(t, before)
	var changes []Edit
	v.cfg.OnEdit = func(edit Edit) { changes = append(changes, edit) }
	change := PrepareTextChange(v.TextSnapshot(), after, len("alphabet"))
	if !v.ApplyTextChange(change) {
		t.Fatal("completion was refused")
	}
	if len(changes) != 1 {
		t.Fatalf("edit count = %d, want 1", len(changes))
	}
	if changes[0].StartLine != 0 || changes[0].StartColumn != 5 || changes[0].EndLine != 0 || changes[0].EndColumn != 5 || changes[0].Text != "bet" {
		t.Fatalf("completion reported unchanged document text: edits=%d, inserted bytes=%d", len(changes), len(changes[0].Text))
	}
	if v.contents() != after {
		t.Fatal("completion content differs")
	}
	v.Undo()
	if v.contents() != before {
		t.Fatal("undo lost original content")
	}
	v.Redo()
	if v.contents() != after {
		t.Fatal("redo lost completion")
	}
}

func TestSelectionUTF16AndIndentSettings(t *testing.T) {
	v := newTestView(t, "a😀b\n\tx\n\ty\n")
	if _, _, _, _, ok := v.SelectionUTF16(); ok {
		t.Fatal("an empty selection reported a range")
	}
	v.SelectAll()
	startLine, startColumn, endLine, endColumn, ok := v.SelectionUTF16()
	if !ok || startLine != 0 || startColumn != 0 || endLine != 3 || endColumn != 0 {
		t.Fatalf("selection = %d:%d-%d:%d ok=%v", startLine, startColumn, endLine, endColumn, ok)
	}
	if size, spaces := v.IndentSettings(); size != 4 || spaces {
		t.Fatalf("tab-indented document = %d, %v", size, spaces)
	}
	if size, spaces := newTestView(t, "x\n").IndentSettings(); size != 4 || !spaces {
		t.Fatalf("unindented document = %d, %v", size, spaces)
	}
}

func TestCharAtAndHoveredLinkCursor(t *testing.T) {
	v := newTestView(t, "alpha\n\tbeta\n")
	prepared, err := PrepareInlayHints(t.Context(), v.TextSnapshot(), v.Revision(), []InlayHintSpec{{
		ID: 1, Line: 0, UTF16Column: 0, Label: "hint:",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !v.SetPreparedInlayHints(prepared) {
		t.Fatal("failed to apply inlay hints")
	}
	canvas := new(gfx.Canvas)
	area := gfx.Rect{Width: 400, Height: 200}
	v.Paint(canvas, area, Look{})

	// Gutter (left of textLeft) must not match any character.
	if _, _, ok := v.CharAt(v.textLeft-2, v.area.Y+v.lineH*0.5); ok {
		t.Fatal("gutter point matched a character")
	}
	// Below the last line must not match any character.
	if _, _, ok := v.CharAt(v.textLeft+2, v.area.Y+v.lineH*5); ok {
		t.Fatal("point below last line matched a character")
	}
	// On line 0, cells 0..4 are the 5-cell inlay hint ("hint:"), so source char 0 starts at cell 5.
	if _, _, ok := v.CharAt(v.textLeft+v.cellW*1.5, v.area.Y+v.lineH*0.5); ok {
		t.Fatal("point on inlay hint matched a source character")
	}
	line, col, ok := v.CharAt(v.textLeft+v.cellW*6.2, v.area.Y+v.lineH*0.5)
	if !ok || line != 0 || col != 1 {
		t.Fatalf("line 0 char at cell 6.2 = (%d, %d, %v), want (0, 1, true)", line, col, ok)
	}
	// Past end of line 0 must not match.
	if _, _, ok := v.CharAt(v.textLeft+v.cellW*20, v.area.Y+v.lineH*0.5); ok {
		t.Fatal("point past line end matched a character")
	}
	// On tab-indented line 1 ("\tbeta"), tab occupies cells 0..3, 'b' is cell 4 (column 1).
	line, col, ok = v.CharAt(v.textLeft+v.cellW*4.2, v.area.Y+v.lineH*1.5)
	if !ok || line != 1 || col != 1 {
		t.Fatalf("line 1 char at cell 4.2 = (%d, %d, %v), want (1, 1, true)", line, col, ok)
	}

	// Setting a hovered link switches the editor hit cursor to hand and paints the underline at the tab-shifted cells.
	hitCursor := func() gfx.PointerCursor {
		for _, h := range canvas.Hits() {
			if h.ID == v.cfg.HitID && !h.IsLabel {
				return h.Cursor
			}
		}
		t.Fatal("editor hit missing")
		return 0
	}
	if got := hitCursor(); got != gfx.PointerCursorText {
		t.Fatalf("default cursor = %v, want PointerCursorText", got)
	}
	v.SetHoveredLink(&Link{ID: -1, StartLine: 1, StartColumn: 1, EndLine: 1, EndColumn: 5})
	canvas.Reset()
	v.Paint(canvas, area, Look{})
	if got := hitCursor(); got != gfx.PointerCursorHand {
		t.Fatalf("hovered link cursor = %v, want PointerCursorHand", got)
	}
	linkColor := gfx.RGB24(0x3B76D1)
	var underline gfx.Rect
	foundUnderline := false
	for _, rect := range canvas.Rectangles() {
		if rect.Color == linkColor {
			underline = rect.Bounds
			foundUnderline = true
			break
		}
	}
	if !foundUnderline {
		t.Fatal("hovered link underline not painted")
	}
	wantX := v.textLeft + 4*v.cellW
	wantW := 4 * v.cellW
	if underline.X < wantX-0.5 || underline.X > wantX+0.5 || underline.Width < wantW-0.5 || underline.Width > wantW+0.5 {
		t.Fatalf("hovered link underline = %v, want X=%.2f Width=%.2f", underline, wantX, wantW)
	}
	v.SetHoveredLink(nil)
	canvas.Reset()
	v.Paint(canvas, area, Look{})
	if got := hitCursor(); got != gfx.PointerCursorText {
		t.Fatalf("cleared link cursor = %v, want PointerCursorText", got)
	}
}
