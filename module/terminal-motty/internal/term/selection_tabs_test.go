package term

import "testing"

func TestSelectionPreservesTabsWrittenByTheTerminal(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		from, to    int
		want        string
	}{
		{"two fields", "a\tb", 0, 8, "a\tb"},
		{"empty fields", "\t\tb\t", 0, 23, "\t\tb\t"},
		{"literal spaces", "a       b", 0, 8, "a       b"},
		{"mixed", "a \tb", 0, 8, "a \tb"},
		{"start inside tab", "a\tb", 3, 8, "     b"},
		{"end inside tab", "a\tb", 0, 3, "a   "},
		{"only tab", "a\tb", 1, 7, "\t"},
		{"width one", "1234567\tb", 6, 8, "7\tb"},
		{"custom tab stop", "\x1b[3g\x1b[5G\x1bH\ra\tb", 0, 4, "a\tb"},
		{"wide cell", "界\tb", 0, 8, "界\tb"},
		{"cursor tabulation", "a\x1b[Ib", 0, 8, "a       b"},
		{"tab over text", "abc\r\tX", 0, 8, "abc     X"},
		{"overwrite", "a\tb\x1b[1;4HX", 0, 8, "a  X    b"},
		{"erase interior", "a\tb\x1b[1;4H\x1b[X", 0, 8, "a       b"},
		{"delete from adjacent tabs", "\t\tb\x1b[1;4H\x1b[8P", 0, 8, "        b"},
		{"insert inside tab", "a\tb\x1b[1;4H\x1b[@", 0, 9, "a        b"},
		{"insert before tab", "a\tb\r\x1b[@", 0, 9, " a\tb"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			screen := New(32, 2, 4)
			screen.Write([]byte(tc.input))
			if got := screen.SelectedText(Position{0, tc.from}, Position{0, tc.to}); got != tc.want {
				t.Errorf("selected %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTabsOnAnOtherwiseEmptyLineSurviveDisplayErase(t *testing.T) {
	screen := New(20, 2, 4)
	point := screen.PointAt(Position{})
	screen.Write([]byte("\t\t\x1b[2J"))
	if got := screen.SelectedRange(point, Point{Line: point.Line, Column: 19}); got != "\t\t" {
		t.Errorf("tabs retained in scrollback after erase = %q", got)
	}
}

func TestSelectedTabsSurviveScrollbackAndSoftWraps(t *testing.T) {
	screen := New(20, 2, 20)
	top := screen.PointAt(Position{})
	screen.Write([]byte("abc\tdef\r\nsecond\r\nthird"))
	if got := screen.SelectedRange(top, Point{Line: top.Line, Column: 10}); got != "abc\tdef" {
		t.Fatalf("scrollback selection = %q", got)
	}
	screen.Resize(5, 6)
	screen.Scroll(screen.Scrollback())
	top = screen.PointAt(Position{})
	if got := screen.SelectedRange(top, Point{Line: top.Line + 2, Column: 0}); got != "abc\tdef" {
		t.Errorf("selection across a reflowed tab = %q", got)
	}
}

func TestBlockSelectionKeepsTabColumns(t *testing.T) {
	screen := New(12, 2, 0)
	screen.Write([]byte("a\tb\r\nx\ty"))
	first, last := screen.PointAt(Position{}), screen.PointAt(Position{1, 8})
	if got := screen.BlockRange(first, last); got != "a       b\nx       y" {
		t.Errorf("block selection = %q", got)
	}
}
