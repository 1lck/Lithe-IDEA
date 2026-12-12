package editorview

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestStickyHeadersFollowVisibleSourceRows(t *testing.T) {
	text := "class Outer {\n\n  void run() {\n" + strings.Repeat("    work();\n", 16) + "  }\n\n}\n" + strings.Repeat("next\n", 30)
	v := newTestView(t, text)
	layout := NewStickyLayout([]LineSpan{
		{First: 0, Last: 21}, {First: 2, Last: 19}, {First: 0, Last: 21}, // Nested method, declaration line, and duplicate class.
		{First: 4, Last: 10}, {First: 6, Last: 9}, {First: 4, Last: 10}, // Nested scopes may share selection lines.
	})
	v.SetStickyLayout(layout, v.Revision())
	var path [3]LineSpan
	if n := stickyPath(layout.root, 7, &path, 0); n != 3 || path[0].First != 0 || path[1].First != 2 || path[2].First != 4 {
		t.Fatalf("nested declaration path = %v (depth %d)", path, n)
	}
	v.caret, v.anchor = v.text.LineStart(23), v.text.LineStart(23)
	canvas := new(gfx.Canvas)
	paint := func() {
		canvas.Reset()
		v.Paint(canvas, gfx.Rect{Width: 640, Height: 240}, Look{Background: gfx.RGB24(0xffffff)})
	}
	check := func(row, want int) {
		t.Helper()
		v.SetScrollOffset(0, float32(row)*v.LineHeight())
		paint()
		for slot := 0; slot < 3; slot++ {
			if hit := v.StickyHit(v.TextLeft(), (float32(slot)+0.5)*v.LineHeight()); hit != (slot < want) {
				t.Fatalf("row %d, slot %d hit = %v, want %d headers", row, slot, hit, want)
			}
		}
	}
	check(0, 0)
	check(1, 1)
	check(6, 3)
	for _, want := range []string{"Outer", "run()"} {
		seen := false
		for _, label := range canvas.Texts() {
			if strings.Contains(label.Value, want) {
				seen = true
			}
		}
		if !seen {
			t.Errorf("missing off-screen declaration %s", want)
		}
	}
	if n := testing.AllocsPerRun(20, paint); n != 0 {
		t.Errorf("steady sticky paint allocated %v times", n)
	}
	v.SetLineLabels([]string{"-", "+"})
	check(6, 0)
	v.SetLineLabels(nil)
	check(6, 3)
	check(20, 1)
	check(22, 0)
	check(0, 0)
	v.SetFoldRanges([]FoldRange{{StartLine: 2, EndLine: 19}})
	if !v.ToggleFold(2) {
		t.Fatal("method did not fold")
	}
	check(3, 1)
	check(5, 0)
	v.SetStickyLayout(nil, v.Revision())
	check(3, 0)
	v.SetStickyLayout(layout, v.Revision()-1)
	check(3, 0)
}
