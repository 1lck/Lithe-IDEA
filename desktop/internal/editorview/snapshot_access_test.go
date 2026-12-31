package editorview

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/vivaui/viva/gfx"
)

func BenchmarkSnapshotText(b *testing.B) {
	source := strings.Repeat("update(value);  ", 1<<17)
	r := rope.FromString(source)
	middle := len(source) / 2
	edited := r.Insert(middle, []byte("!"))
	for _, tc := range []struct {
		name string
		text rope.Rope
		want string
	}{
		{"original2MiB", r, source},
		{"edited2MiB", edited, source[:middle] + "!" + source[middle:]},
	} {
		b.Run(tc.name, func(b *testing.B) {
			if tc.text.String() != tc.want {
				b.Fatal("snapshot contents")
			}
			b.ReportAllocs()
			for b.Loop() {
				_ = tc.text.String()
			}
		})
	}
}

func BenchmarkPositionRoundTrip(b *testing.B) {
	for _, tc := range []struct {
		name, token string
		units       int
	}{
		{"ascii2MiB", "update(value);  ", 16},
		{"mixed2MiB", "a中文😀abcde", 10},
	} {
		b.Run(tc.name, func(b *testing.B) {
			const repeats = 1 << 17
			text := rope.FromString(strings.Repeat(tc.token, repeats))
			v := View{text: text}
			check := func(at int) {
				line, col := SnapshotUTF16(text, at*len(tc.token))
				offset, ok := v.ByteOffset(line, col)
				if !ok || line != 0 || col != at*tc.units || offset != at*len(tc.token) {
					b.Fatalf("token %d: position (%d,%d), offset %d", at, line, col, offset)
				}
			}
			check(repeats - 1)
			i := 0
			b.ReportAllocs()
			for b.Loop() {
				i = (i + 7919) % repeats
				check(i)
			}
		})
	}
}

func BenchmarkMatchSelection(b *testing.B) {
	const row = "target := append(result, value)\n"
	text := rope.FromString(strings.Repeat(row, 4096))
	for _, tc := range []struct {
		name          string
		selectMatches func(*View) bool
		count         int
	}{
		{"next4096", (*View).AddNextOccurrence, 2},
		{"all4096", (*View).SelectAllOccurrences, 4096},
	} {
		b.Run(tc.name, func(b *testing.B) {
			v := View{text: text, caret: len("target")}
			if !tc.selectMatches(&v) || len(v.extra)+1 != tc.count {
				b.Fatal("selection count")
			}
			b.ReportAllocs()
			for b.Loop() {
				v.anchor, v.caret, v.extra = 0, len("target"), nil
				tc.selectMatches(&v)
			}
		})
	}
}

func BenchmarkStreamSelection(b *testing.B) {
	const needle = "target"
	row := needle + strings.Repeat(" ", 4096-len(needle)-1) + "\n"
	part := strings.Repeat(row, 32)
	var builder rope.Builder
	for range 4 {
		builder.Append(strings.Clone(part))
	}
	v := View{text: builder.Rope(), caret: len(needle)}
	if !v.SelectAllOccurrences() || len(v.extra) != 127 {
		b.Fatal("missing streamed matches")
	}
	b.ReportAllocs()
	for b.Loop() {
		v.anchor, v.caret, v.extra = 0, len(needle), nil
		v.SelectAllOccurrences()
	}
}

func BenchmarkSelectionPaint(b *testing.B) {
	const row = "target := append(result, value)\n"
	for _, count := range []int{4096, 65536} {
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			v := New(Config{HitID: gfx.Item(1), Label: "test", Content: Prepare([]byte(strings.Repeat(row, count)))})
			b.Cleanup(v.Close)
			v.SetPresentation(Presentation{DisableCursorBlink: true})
			all := make([]span, count)
			for i := range all {
				all[i] = span{i * len(row), i*len(row) + len("target")}
			}
			v.setSpans(all, count/2)
			canvas := new(gfx.Canvas)
			area := gfx.Rect{Width: 900, Height: 600}
			look := Look{Selection: gfx.RGB24(0x315580), Caret: gfx.RGB24(0xffffff)}
			paint := func() {
				canvas.Reset()
				canvas.SetInteraction(gfx.ID{}, gfx.ID{}, v.cfg.HitID, true)
				v.Paint(canvas, area, look)
			}
			paint()
			v.scroll = float32(count/2-8) * v.lineH
			paint()
			if !v.focused || len(v.extra) != count-1 || len(lineLabels(canvas, v)) == 0 {
				b.Fatal("missing editor selections or focus")
			}
			b.ReportAllocs()
			for b.Loop() {
				paint()
			}
		})
	}
}

func TestVisibleExtraSelections(t *testing.T) {
	v := newTestView(t, strings.Repeat("abcd\n", 12))
	// Only lines 4 and 5 are in view. Include a backward selection that
	// starts above them, two adjacent ranges, and the newline on line 5.
	v.setSpans([]span{{0, 0}, {3, 5}, {21, 18}, {21, 22}, {22, 24}, {25, 25}, {30, 29}, {42, 43}}, 0)
	for i, want := range [][][2]int{
		{{0, 1}, {1, 2}, {2, 4}},
		{{4, 5}},
	} {
		line := 4 + i
		if got := v.extraSelectionCells(v.ref(line), nil); !slices.Equal(got, want) {
			t.Fatalf("line %d: %v, want %v", line, got, want)
		}
	}
	canvas := new(gfx.Canvas)
	v.Paint(canvas, gfx.Rect{Width: 600, Height: 200}, Look{})
	canvas.Reset()
	v.paintExtraCarets(canvas, Look{Caret: gfx.RGB24(0xffffff)}, 4, 5)
	if got := len(canvas.Rectangles()); got != 4 || v.caret != 0 {
		t.Fatalf("painted %d extra carets, primary at %d", got, v.caret)
	}
}

func TestMatchSelectionAfterEditAndUndo(t *testing.T) {
	text := "cat 1, cat 2, cat 3"
	v := newTestView(t, text)
	v.anchor, v.caret = 10, 7
	if !v.SelectAllOccurrences() || v.anchor != 7 || v.caret != 10 || v.selectedTexts() != "cat\ncat\ncat" {
		t.Fatalf("primary %d:%d, extra %+v", v.anchor, v.caret, v.extra)
	}
	v.insertAll("月\nemoji😃\nx", editOther, true)
	if got := v.contents(); got != "月 1, emoji😃 2, x 3" {
		t.Fatalf("paste: %q", got)
	}
	all, primary := v.spans()
	if primary != 1 || !slices.Equal(all, []span{{3, 3}, {16, 16}, {21, 21}}) {
		t.Fatalf("after paste: %v primary %d", all, primary)
	}
	if !v.Undo() || v.contents() != text || v.anchor != 7 || v.caret != 10 || len(v.extra) != 2 {
		t.Fatal("undo did not restore text and all selections")
	}
	v.ClearExtraCarets()
	for _, want := range []int{14, 0} {
		if !v.AddNextOccurrence() || v.anchor != want {
			t.Fatalf("wrapped to %d, want %d", v.anchor, want)
		}
	}
	if v.AddNextOccurrence() {
		t.Fatal("wrap repeated a selection")
	}
}

func TestMatchSelectionOverlapAndBoundary(t *testing.T) {
	v := newTestView(t, "aaaaaa")
	v.anchor, v.caret = 1, 3
	if !v.SelectAllOccurrences() || v.anchor != 0 || v.caret != 2 || !slices.Equal(v.extra, []span{{2, 4}, {4, 6}}) {
		t.Fatalf("adjacent matches: %d:%d %v", v.anchor, v.caret, v.extra)
	}
	v.ClearExtraCarets()
	v.setSpans([]span{{2, 2}, {4, 6}}, 1)
	if !v.AddNextOccurrence() || v.anchor != 0 || v.caret != 2 || !slices.Equal(v.extra, []span{{4, 6}}) {
		t.Fatal("wrapped selection should absorb the empty caret")
	}
}

func TestVimSearchWrapAndOverlap(t *testing.T) {
	v := newVimTestView(t, "aaa catx 中cat cat")
	for i, want := range []int{1, 0, 1} {
		if !v.vimSearchFrom("aa", i > 0) || v.caret != want {
			t.Fatalf("step %d: caret at %d, want %d", i, v.caret, want)
		}
	}
	v.vim.wholeWord = true
	for _, back := range []bool{false, true, false} {
		if !v.vimSearchFrom("cat", back) || v.caret != len("aaa catx 中cat ") {
			t.Fatalf("whole word at %d", v.caret)
		}
	}
	if v.vimSearchFrom("missing", false) || v.vimSearchFrom("", true) {
		t.Fatal("unexpected match")
	}
}

func TestLongLineSnapshotPositions(t *testing.T) {
	prefix := strings.Repeat("abc\n", 8000)
	line := strings.Repeat("a中文😀", 10000)
	v := newTestView(t, prefix+line+"\r\nz")
	const row = 8000
	final := len(prefix) + len(line)
	if off, ok := v.ByteOffset(row, 49999); !ok || off != final-4 {
		t.Fatalf("surrogate midpoint: %d, %v", off, ok)
	}
	if _, err := OffsetOfSnapshot(v.text, row, 49999); err != ErrPosition {
		t.Fatalf("surrogate midpoint: %v", err)
	}
	if _, err := OffsetOfSnapshot(v.text, row, 50001); err != ErrPosition {
		t.Fatalf("inside CRLF: %v", err)
	}
	if !v.GoToNavigation(row, 50001, false) || v.caret != final {
		t.Fatal("navigation crossed CRLF")
	}
	if l, c := SnapshotUTF16(v.text, final); l != row || c != 50000 {
		t.Fatalf("snapshot position: %d:%d", l, c)
	}
}
