package term

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSelectedTextUsesCellsAndPreservesHardLineEndings(t *testing.T) {
	tests := []struct {
		name       string
		cols, rows int
		input      string
		anchor     Position
		focus      Position
		want       string
	}{
		{"forward", 12, 3, "alpha beta\r\ngamma\r\n", Position{0, 2}, Position{1, 2}, "pha beta\ngam"},
		{"backward", 12, 3, "alpha beta\r\ngamma\r\n", Position{1, 2}, Position{0, 2}, "pha beta\ngam"},
		{"wide and combining", 12, 2, "A世éZ", Position{0, 1}, Position{0, 4}, "世éZ"},
		{"soft wrap", 4, 3, "abcdefgh", Position{0, 1}, Position{1, 2}, "bcdefg"},
		{"trailing blanks", 8, 2, "ab", Position{0, 0}, Position{0, 7}, "ab"},
		{"clamped", 8, 2, "top\r\nbottom", Position{-9, -4}, Position{20, 20}, "top\nbottom"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, chunk := range []int{len(test.input), 1} {
				screen := New(test.cols, test.rows, 10)
				for input := []byte(test.input); len(input) > 0; {
					n := min(chunk, len(input))
					screen.Write(input[:n])
					input = input[n:]
				}
				if got := screen.SelectedText(test.anchor, test.focus); got != test.want {
					t.Fatalf("chunk %d selected %q, want %q", chunk, got, test.want)
				}
			}
		})
	}
}

// A space written on the last column only soft-wraps once the next character
// arrives, so it stays in the row. The line goes on below it, which makes the
// space the middle of one line rather than the blank padding past the end of
// one, and copying the line has to keep it.
func TestSelectedTextKeepsASpaceAtASoftWrap(t *testing.T) {
	const cols = 8
	spaced := New(cols, 2, 0)
	spaced.Write([]byte(strings.Repeat("x", cols-1) + " y"))
	top, _ := spaced.RetainedFrom()
	from, to := Point{Line: top}, Point{Line: top + 1, Column: 0}
	want := strings.Repeat("x", cols-1) + " y"
	if got := spaced.SelectedRange(from, to); got != want {
		t.Errorf("selected %q, want %q", got, want)
	}

	// The one cell a wide character leaves unwritten when it moves to the next
	// row is still not text: the wrap adds no space of its own.
	wide := New(5, 2, 0)
	wide.Write([]byte("abcd世"))
	top, _ = wide.RetainedFrom()
	from, to = Point{Line: top}, Point{Line: top + 1, Column: 1}
	if got := wide.SelectedRange(from, to); got != "abcd世" {
		t.Errorf("selected %q, want %q", got, "abcd世")
	}
}

func TestCopySelectionFiltersControlsAndHonorsSliceLength(t *testing.T) {
	screen := New(8, 2, 0)
	screen.Write([]byte("aX界z"))
	// Inject a control at the grid boundary since the VT parser consumes it.
	screen.main.lines[0].cells[1].R = '\x07'
	from, to := screen.PointAt(Position{}), screen.PointAt(Position{Column: 4})
	for _, block := range []bool{false, true} {
		buf := []byte("........")
		if n := screen.CopySelection(buf[:3], from, to, block); n != 1 || string(buf) != "a......." {
			t.Fatalf("block=%v: wrote %d bytes to %q", block, n, buf)
		}
		if n := screen.CopySelection(buf, from, to, block); string(buf[:n]) != "a界z" {
			t.Fatalf("block=%v: got %q", block, buf[:n])
		}
	}
}

func TestCopyPackedSelectionClipsColumnsBeforeTrimming(t *testing.T) {
	screen := New(10, 2, 10)
	screen.Write([]byte("abc   def\r\naXbc\r\na\x1b[4Gb"))
	screen.main.lines[0].cells[1].R = '\x7f'
	screen.Write([]byte("\r\n\r\n"))
	first, _ := screen.RetainedFrom()
	from, to := Point{Line: first, Column: 1}, Point{Line: first + 2, Column: 5}
	for _, test := range []struct {
		block bool
		want  string
	}{
		{false, "bc   def\nabc\na  b"},
		{true, "bc\nbc\n  b"},
	} {
		buf := make([]byte, len(test.want)+1)
		for limit := 0; limit <= len(buf); limit++ {
			n := screen.CopySelection(buf[:limit], to, from, test.block)
			if want := test.want[:min(limit, len(test.want))]; string(buf[:n]) != want {
				t.Fatalf("block=%t limit=%d: got %q, want %q", test.block, limit, buf[:n], want)
			}
		}
	}
}

func TestWordBoundsRespectWideCharactersAndWordClasses(t *testing.T) {
	screen := New(24, 2, 0)
	screen.Write([]byte("go_name 世界 !!"))
	for _, test := range []struct {
		at         Position
		start, end Position
		want       string
	}{
		{Position{0, 2}, Position{0, 0}, Position{0, 6}, "go_name"},
		{Position{0, 8}, Position{0, 8}, Position{0, 11}, "世界"},
		{Position{0, 9}, Position{0, 8}, Position{0, 11}, "世界"},
		{Position{0, 13}, Position{0, 13}, Position{0, 14}, "!!"},
	} {
		start, end := screen.WordBounds(test.at)
		if start != test.start || end != test.end || screen.SelectedText(start, end) != test.want {
			t.Errorf("at %+v bounds %+v..%+v text %q, want %+v..%+v %q", test.at, start, end, screen.SelectedText(start, end), test.start, test.end, test.want)
		}
	}
}

func TestWordRangeAcrossWrappedRowsInScrollback(t *testing.T) {
	// A wide glyph wraps before the final column. The middle row ends
	// on a wide tail; the first two rows have already scrolled out of view.
	screen := New(5, 2, 10)
	screen.Write([]byte("abcd世e界fg\r\nnext"))
	for _, at := range []Point{{Line: 1, Column: 1}, {Line: 2, Column: 4}, {Line: 3}} {
		from, to := screen.WordRange(at)
		if got := screen.SelectedRange(from, to); got != "abcd世e界fg" {
			t.Errorf("word at %+v = %q, want abcd世e界fg", at, got)
		}
	}
	screen.Scroll(2)
	from, to := screen.WordBounds(Position{Row: 1, Column: 4})
	if got := screen.SelectedText(from, to); got != "abcd世e界" {
		t.Errorf("visible word = %q, want abcd世e界", got)
	}
}

func TestWordRangeStopsAtBlanksAtAWrap(t *testing.T) {
	for _, input := range []string{"foo   NEXT", "foobarNEXT\x1b[1;4H\x1b[3X"} {
		screen := New(6, 2, 0)
		screen.Write([]byte(input))
		for _, test := range []struct {
			at   Point
			want string
		}{{Point{Line: 1}, "foo"}, {Point{Line: 2}, "NEXT"}} {
			from, to := screen.WordRange(test.at)
			if got := screen.SelectedRange(from, to); got != test.want {
				t.Errorf("input %q, word at %+v = %q, want %q", input, test.at, got, test.want)
			}
		}
	}
}

func TestCustomWordSeparatorsKeepPathsTogetherAndPreserveWideCells(t *testing.T) {
	screen := New(30, 2, 0)
	screen.Write([]byte("path/to-file 世界!next"))
	for _, test := range []struct {
		separators string
		column     int
		want       string
	}{
		{"", 1, "path/to-file"},
		{"-", 1, "path/to"},
		{"-", 8, "file"},
		{"-", 14, "世界!next"},
		{"-/", 1, "path"},
	} {
		screen.SetWordSeparators(test.separators)
		start, end := screen.WordBounds(Position{Column: test.column})
		if got := screen.SelectedText(start, end); got != test.want {
			t.Errorf("separators %q at %d: got %q, want %q", test.separators, test.column, got, test.want)
		}
	}
}

// A double click on a path, an address or a version takes the whole thing: the
// punctuation inside them belongs to the word without any setting. Whitespace
// and punctuation that does not appear in them still end a word, so prose and
// CJK text keep selecting by word.
func TestDefaultWordSelectionKeepsPathsAndAddressesWhole(t *testing.T) {
	line := "/drives/C/Users/admin/Desktop/ user@host:22 v1.2.3-rc1 hello, world"
	screen := New(90, 1, 0)
	screen.Write([]byte(line))
	for _, test := range []struct{ needle, want string }{
		{"C", "/drives/C/Users/admin/Desktop/"},
		{"Desktop", "/drives/C/Users/admin/Desktop/"},
		{"host:22", "user@host:22"},
		{"rc1", "v1.2.3-rc1"},
		{"hello", "hello"},
	} {
		start, end := screen.WordBounds(Position{Column: strings.Index(line, test.needle)})
		if got := screen.SelectedText(start, end); got != test.want {
			t.Errorf("double click on %q selected %q, want %q", test.needle, got, test.want)
		}
	}

	// A full-width comma still ends the word: the path set must not swallow
	// whole sentences of CJK text.
	cjk := New(20, 1, 0)
	cjk.Write([]byte("中文，句子"))
	if start, end := cjk.WordBounds(Position{Column: 0}); cjk.SelectedText(start, end) != "中文" {
		t.Errorf("double click in CJK text selected %q, want 中文", cjk.SelectedText(start, end))
	}
}

func TestBlockRangeTakesTheRectangleAcrossRows(t *testing.T) {
	tests := []struct {
		name       string
		cols, rows int
		input      string
		anchor     Position
		focus      Position
		want       string
	}{
		{"aligned column", 16, 4, "name    value\r\nalpha   1234\r\nbeta    5678\r\n", Position{0, 8}, Position{2, 12}, "value\n1234\n5678"},
		{"backward", 16, 4, "name    value\r\nalpha   1234\r\nbeta    5678\r\n", Position{2, 12}, Position{0, 8}, "value\n1234\n5678"},
		{"trailing blanks", 8, 2, "ab\r\ncd", Position{0, 1}, Position{1, 5}, "b\nd"},
		{"wide head kept whole", 6, 1, "A世Z", Position{0, 2}, Position{0, 3}, "世Z"},
		{"combining mark", 6, 1, "A世éZ", Position{0, 3}, Position{0, 4}, "éZ"},
		{"soft wrap rows stay separate", 4, 3, "abcdefgh", Position{0, 1}, Position{1, 2}, "bc\nfg"},
		{"blank rows stay empty", 5, 3, "\r\n\r\nab", Position{0, 0}, Position{1, 4}, "\n"},
		{"clamped", 8, 2, "top\r\nbottom", Position{-9, -4}, Position{20, 20}, "top\nbottom"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, chunk := range []int{len(test.input), 1} {
				screen := New(test.cols, test.rows, 10)
				for input := []byte(test.input); len(input) > 0; {
					n := min(chunk, len(input))
					screen.Write(input[:n])
					input = input[n:]
				}
				if got := screen.BlockRange(
					screen.PointAt(screen.clampPosition(test.anchor)),
					screen.PointAt(screen.clampPosition(test.focus)),
				); got != test.want {
					t.Fatalf("chunk %d block %q, want %q", chunk, got, test.want)
				}
			}
		})
	}
}

func TestBlockRangeFollowsItsLinesThroughScrolling(t *testing.T) {
	screen := New(10, 4, 4)
	screen.Write([]byte("one\r\ntwo\r\nthree\r\n"))
	from, to := screen.PointAt(Position{Row: 0, Column: 1}), screen.PointAt(Position{Row: 1, Column: 2})
	if got := screen.BlockRange(from, to); got != "ne\nwo" {
		t.Fatalf("before output %q", got)
	}
	screen.Write([]byte("four\r\nfive\r\n"))
	if got := screen.BlockRange(from, to); got != "ne\nwo" {
		t.Fatalf("after the lines moved into history %q", got)
	}
	screen.Scroll(2)
	if got := screen.BlockRange(from, to); got != "ne\nwo" {
		t.Fatalf("after scrolling back %q", got)
	}
}

func FuzzSelectedText(f *testing.F) {
	f.Add([]byte("plain\r\n世界 e\xcc\x81"), uint8(0), uint8(0), uint8(2), uint8(7))
	f.Add([]byte("\x1b[31mred\x1b[0m\r\nnext"), uint8(3), uint8(12), uint8(1), uint8(0))
	f.Fuzz(func(t *testing.T, input []byte, rowA, colA, rowB, colB uint8) {
		screen := New(24, 6, 12)
		for _, value := range input {
			screen.Write([]byte{value})
		}
		anchor := Position{Row: int(rowA), Column: int(colA)}
		focus := Position{Row: int(rowB), Column: int(colB)}
		selected := screen.SelectedText(anchor, focus)
		if !utf8.ValidString(selected) {
			t.Fatalf("selection is not UTF-8: %q", selected)
		}
		if block := screen.BlockRange(screen.PointAt(anchor), screen.PointAt(focus)); !utf8.ValidString(block) {
			t.Fatalf("block is not UTF-8: %q", block)
		}
	})
}

func BenchmarkSelectedText(b *testing.B) {
	screen := New(120, 40, DefaultScrollback)
	line := strings.Repeat("The quick brown fox 你好 ", 6) + "\r\n"
	screen.Write([]byte(strings.Repeat(line, 40)))
	b.ReportAllocs()
	var selected string
	for b.Loop() {
		selected = screen.SelectedText(Position{0, 0}, Position{39, 119})
	}
	_ = selected
}

func BenchmarkWordBounds(b *testing.B) {
	for _, test := range []struct{ name, separators string }{
		{"default", ""}, {"custom", "-/."},
	} {
		b.Run(test.name, func(b *testing.B) {
			screen := New(100, 2, 0)
			screen.Write([]byte(strings.Repeat("path/to-file_世界 ", 5)))
			screen.SetWordSeparators(test.separators)
			b.ReportAllocs()
			for b.Loop() {
				screen.WordBounds(Position{Column: 13})
			}
		})
	}
}

func TestSelectedRangeFollowsTextThroughScrollingAndHistoryTrim(t *testing.T) {
	screen := New(10, 4, 4)
	screen.Write([]byte("one\r\ntwo\r\nthree\r\n"))
	from, to := screen.PointAt(Position{Row: 0}), screen.PointAt(Position{Row: 1, Column: 9})
	if got := screen.SelectedRange(from, to); got != "one\ntwo" {
		t.Fatalf("before output %q", got)
	}
	screen.Write([]byte("four\r\nfive\r\n"))
	if got := screen.SelectedRange(from, to); got != "one\ntwo" {
		t.Fatalf("after the lines moved into history %q", got)
	}
	screen.Scroll(2)
	if got := screen.SelectedRange(from, to); got != "one\ntwo" {
		t.Fatalf("after scrolling back %q", got)
	}
	screen.Write([]byte("six\r\nseven\r\neight\r\n"))
	if got := screen.SelectedRange(from, to); got == "one\ntwo" || strings.Contains(got, "three") {
		t.Fatalf("dropped lines were not clamped away: %q", got)
	}
}
