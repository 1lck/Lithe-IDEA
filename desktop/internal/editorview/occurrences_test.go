package editorview

import (
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

func BenchmarkOccurrenceSequence(b *testing.B) {
	const row = "item := data[i]\n"
	const count = 1024
	v := View{text: rope.FromString(strings.Repeat(row, count)), caret: len("item")}
	b.ReportAllocs()
	for b.Loop() {
		for i := 1; i < count; i++ {
			if !v.AddNextOccurrence() || v.anchor != i*len(row) {
				b.Fatalf("add %d: primary at %d", i, v.anchor)
			}
		}
		for i := count - 2; i >= 0; i-- {
			if !v.UnselectOccurrence() || v.anchor != i*len(row) {
				b.Fatalf("remove %d: primary at %d", i, v.anchor)
			}
		}
	}
}

func BenchmarkReselect(b *testing.B) {
	const count = 4096
	row := "item := data[i]" + strings.Repeat(" ", 496) + "\n"
	text := rope.FromString(strings.Repeat(row, count))
	for _, mode := range []string{"first", "repeat", "alternate"} {
		b.Run(mode, func(b *testing.B) {
			v := View{text: text}
			index := 0
			b.ReportAllocs()
			for b.Loop() {
				if mode == "first" {
					v = View{text: text}
				}
				index = (index + 131) % count
				at := index * len(row)
				if mode == "alternate" && index%2 != 0 {
					at += len("item := ")
				}
				v.ClearExtraCarets()
				v.SetSelection(at, at+4)
				if !v.SelectAllOccurrences() || len(v.extra) != count-1 || v.anchor != at {
					b.Fatalf("primary %d, extras %d", v.anchor, len(v.extra))
				}
			}
		})
	}
}

func BenchmarkMirrorLongLine(b *testing.B) {
	const token = "a中文😀abcde"
	const repeats = 1 << 17
	const column = (repeats - 1) * 10
	v := New(Config{Content: Prepare([]byte(strings.Repeat(token, repeats)))})
	b.Cleanup(v.Close)
	edit := Edit{StartColumn: column, EndColumn: column + 1, Text: "b"}
	b.ReportAllocs()
	for b.Loop() {
		if !v.ApplyEdit(edit, false) || v.text.ByteAt((repeats-1)*len(token)) != edit.Text[0] {
			b.Fatal("edit landed at the wrong column")
		}
		if edit.Text == "b" {
			edit.Text = "a"
		} else {
			edit.Text = "b"
		}
	}
}

func TestMirrorLongLineEdit(t *testing.T) {
	prefix := strings.Repeat("a中文😀", 4096)
	const column = 4096 * 5
	v := newTestView(t, "a\n"+prefix+"😀b\r\nz")
	for _, tc := range []struct {
		col, offset int
		ok          bool
	}{
		{-1, 0, false},
		{column, 2 + len(prefix), true},
		{column + 1, 2 + len(prefix) + 4, true},
		{column + 2, 2 + len(prefix) + 4, true},
		{column + 4, 2 + len(prefix) + 6, true},
		{column + 5, 0, false},
	} {
		edit := Edit{StartLine: 1, EndLine: 1, StartColumn: tc.col, EndColumn: tc.col}
		if offset, end, ok := v.mirrorRange(edit); offset != tc.offset || end != offset || ok != tc.ok {
			t.Fatalf("column %d: offset %d, %v", tc.col, offset, ok)
		}
	}
	lookup := Edit{StartLine: 1, EndLine: 1, StartColumn: column, EndColumn: column + 1}
	if allocs := testing.AllocsPerRun(5, func() { v.mirrorRange(lookup) }); allocs != 0 {
		t.Fatalf("mirror lookup allocated %v times", allocs)
	}
	change := Edit{StartLine: 1, StartColumn: column + 1, EndLine: 1, EndColumn: column + 3, Text: "z"}
	if !v.ApplyEdit(change, true) || v.contents() != "a\n"+prefix+"😀z\r\nz" {
		t.Fatal("mirror must round a split surrogate forward")
	}
	change.EndColumn = column + 5
	if v.ApplyEdit(change, true) || !v.Undo() || v.contents() != "a\n"+prefix+"😀b\r\nz" {
		t.Fatal("invalid range changed text or undo history")
	}
}

func TestMirrorRangeBoundaries(t *testing.T) {
	v := newTestView(t, "😀a🍒\n中b")
	// Even reversed columns can resolve to the same byte when the start
	// or end falls in a surrogate pair.
	offsets := []int{0, 4, 4, 5, 9, 9}
	for i, start := range offsets {
		for j, end := range offsets {
			from, to, ok := v.mirrorRange(Edit{StartColumn: i, EndColumn: j})
			if ok != (start <= end) || ok && (from != start || to != end) {
				t.Fatalf("columns %d..%d: got %d..%d, %v", i, j, from, to, ok)
			}
		}
	}
	if !v.ApplyEdit(Edit{StartColumn: 1, EndLine: 1, EndColumn: 1, Text: "-"}, false) || v.contents() != "😀-b" {
		t.Fatal("cross-line replacement")
	}
}

func TestOccurrenceSequence(t *testing.T) {
	v := newTestView(t, "xyxyxyxy")
	v.SetSelection(4, 2)
	for _, want := range []int{4, 6, 0} {
		if !v.AddNextOccurrence() || v.anchor != want || v.caret != want+2 {
			t.Fatalf("next %d: %d..%d", want, v.anchor, v.caret)
		}
	}
	if v.AddNextOccurrence() || !v.UnselectOccurrence() || v.anchor != 4 || v.caret != 2 {
		t.Fatal("lost reversed selection on wrap")
	}
	v.setSpans([]span{{0, 0}, {2, 0}}, 1)
	if !v.AddNextOccurrence() || v.anchor != 2 || !slices.Equal(v.extra, []span{{0, 2}}) {
		t.Fatalf("touching empty selection: %+v", v.extra)
	}
}

func TestReselectAfterChange(t *testing.T) {
	padding := strings.Repeat(" ", 1<<17)
	v := newTestView(t, "aaaaaa bb bb"+padding)
	check := func(at, primary int, want []span) {
		t.Helper()
		v.ClearExtraCarets()
		if !v.SetSelection(at+2, at) || !v.SelectAllOccurrences() {
			t.Fatalf("select at %d", at)
		}
		all, p := v.spans()
		if p != primary || !slices.Equal(all, want) {
			t.Fatalf("at %d: got %v, primary %d, want %v, primary %d", at, all, p, want, primary)
		}
	}
	aa := []span{{0, 2}, {2, 4}, {4, 6}}
	check(0, 0, aa)
	check(4, 2, aa)
	if !v.UnselectOccurrence() || !v.AddNextOccurrence() {
		t.Fatal("unselect and extend")
	}
	check(2, 1, aa)
	check(1, 0, aa)
	check(7, 0, []span{{7, 9}, {10, 12}})
	check(2, 1, aa)
	if !v.ApplyEdit(Edit{EndColumn: 2, Text: "--"}, true) {
		t.Fatal("edit")
	}
	check(2, 0, aa[1:])
	if !v.Undo() {
		t.Fatal("undo")
	}
	check(2, 1, aa)
	if !v.Redo() {
		t.Fatal("redo")
	}
	check(2, 0, aa[1:])
	v.ShowContent(Prepare([]byte("--aa----aa" + padding)))
	check(2, 0, []span{{2, 4}, {8, 10}})
	prepared, err := PrepareSingleEdit(v.TextSnapshot(), v.SavedSnapshot(), TextEdit{Range{8, 10}, "--"}, 0)
	if err != nil || !v.ApplyPreparedEdit(prepared) {
		t.Fatalf("prepared edit: %v", err)
	}
	check(2, 0, []span{{2, 4}})
	check(2, 0, []span{{2, 4}})
}

func TestOccurrenceRetention(t *testing.T) {
	v := newTestView(t, strings.Repeat("ab ", minOccurrenceDocument))
	v.SetSelection(0, 2)
	if !v.SelectAllOccurrences() || len(v.extra) != minOccurrenceDocument-1 {
		t.Fatal("storage limit lost matches")
	}
	v.ClearExtraCarets()
	if cap(v.occurrences.extra) != 0 {
		t.Fatal("large result retained after deselection")
	}
	v.ShowContent(Prepare([]byte("xy xy xy" + strings.Repeat(" ", minOccurrenceDocument))))
	if allocs := testing.AllocsPerRun(10, func() {
		v.ClearExtraCarets()
		v.SetSelection(0, 2)
		v.SelectAllOccurrences()
		v.ClearExtraCarets()
		v.SetSelection(3, 5)
		v.SelectAllOccurrences()
	}); allocs != 0 || v.anchor != 3 || !slices.Equal(v.extra, []span{{0, 2}, {6, 8}}) {
		t.Fatalf("reselection allocated %v times, primary %d, extra %v", allocs, v.anchor, v.extra)
	}
}
