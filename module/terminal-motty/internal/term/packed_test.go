package term

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// Whatever a line holds comes back exactly, also what no program can print.
func TestPackedCellsComeBack(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	styles := []Cell{{}, {FG: 5}, {FG: 1<<32 - 1, BG: 7, Attr: Bold | Inverse}, {BG: 3}, {tab: 5}, {tab: -3}, {Attr: WideHead}, {Attr: WideTail}, {Attr: WideHead | Dim}}
	runes := []rune{0, ' ', 'a', 'z', 0x7f, 0x80, 'é', '中', '😀', 0x10ffff}
	check := func(cells []Cell) {
		t.Helper()
		packed := packCells(nil, cells)
		if got := unpackCells(nil, packed); !slices.Equal(got, cells) {
			t.Fatalf("%+v\npacked to %x and came back as\n%+v", cells, packed, got)
		}
		if again := packCells([]byte("before"), cells); !bytes.Equal(again, append([]byte("before"), packed...)) {
			t.Fatalf("packing %+v depends on what is there: %x, %x", cells, packed, again)
		}
	}
	check(nil)
	for range 20_000 {
		var cells []Cell
		for len(cells) < random.IntN(200) {
			style := styles[random.IntN(len(styles))]
			for range 1 + random.IntN(1+random.IntN(150)) {
				cell := style
				if cell.R = 'x'; random.IntN(4) == 0 {
					cell.R = runes[random.IntN(len(runes))]
				}
				cells = append(cells, cell)
				if style.Attr&WideHead != 0 && random.IntN(8) != 0 {
					tail := style
					tail.Attr = tail.Attr&^WideHead | WideTail
					cells = append(cells, tail)
				}
			}
		}
		check(cells)
	}
}

// The history is what a terminal's memory goes to. A line of text must cost about
// its characters and not 16 bytes for each.
func TestHistoryIsPacked(t *testing.T) {
	for name, line := range map[string]string{
		"text":   strings.Repeat("The quick brown fox jumps over the lazy dog. ", 3)[:100],
		"colors": "\x1b[01;34mdirectory\x1b[0m  \x1b[01;32mexecutable\x1b[0m  plain.txt  \x1b[38;5;208marchive.tar.gz\x1b[0m",
		"wide":   strings.Repeat("中文输出", 12),
	} {
		terminal := New(120, 40, 1000)
		terminal.Write([]byte(strings.Repeat(line+"\r\n", 1100)))
		perLine := terminal.histBytes/terminal.histCount - historyLineOverhead
		if limit := len(line)*3/2 + 16; perLine > limit {
			t.Errorf("%s: a line of %d bytes keeps %d, want at most %d", name, len(line), perLine, limit)
		}
	}
}

// Reading the history unpacks lines. None of them stays unpacked once output goes on,
// and reading all of it does not hold all of it.
func TestThawedLinesFreezeAgain(t *testing.T) {
	terminal := New(40, 10, 3000)
	terminal.Write([]byte(strings.Repeat("some text\r\n", 3100)))
	unpacked := func() (n int) {
		for i := range terminal.histCount {
			if terminal.histLine(i).cells != nil {
				n++
			}
		}
		return n
	}
	if n := unpacked(); n != 0 {
		t.Fatalf("%d lines of the history were stored unpacked", n)
	}
	terminal.Scroll(500)
	row := terminal.Row(3)
	if matches, _ := terminal.Search(nil, "text", 5000); len(matches) < 1000 {
		t.Fatalf("found %d lines", len(matches))
	}
	if text := terminal.AppendRetainedText(nil); bytes.Count(text, []byte("some text")) < 1000 {
		t.Fatalf("the retained text has %d bytes", len(text))
	}
	if n := unpacked(); n == 0 || n > 10 {
		t.Fatalf("%d lines are unpacked after a search", n)
	}
	if row.Cells[0].R != 's' || len(row.Cells) != len("some text") {
		t.Fatalf("a search changed a row somebody holds: %+v", row.Cells)
	}
	first, _ := terminal.RetainedFrom()
	if text := terminal.SelectedRange(Point{Line: first}, Point{Line: first + 2999, Column: 9}); strings.Count(text, "some text") != 3000 {
		t.Fatalf("selected %d lines", strings.Count(text, "some text"))
	}
	if n := unpacked(); n > thawedLines || len(terminal.thawed) != n {
		t.Fatalf("%d lines are unpacked after selecting everything, %d are remembered", n, len(terminal.thawed))
	}
	if row.Cells[0].R != 's' {
		t.Fatalf("a selection changed a row somebody holds: %+v", row.Cells)
	}
	terminal.Write([]byte("x"))
	if n := unpacked(); n != 0 || len(terminal.thawed) != 0 {
		t.Fatalf("%d lines stay unpacked, %d are remembered", n, len(terminal.thawed))
	}
	checkInvariants(t, terminal)
}

func TestScansReusePackedRowsWithoutChangingVisibleRows(t *testing.T) {
	terminal := New(60, 4, thawedLines+32)
	terminal.Write([]byte(strings.Repeat("see https://example.test/one now\r\n", thawedLines+40)))
	terminal.Write([]byte("中 https://example.test/two\r\n"))
	terminal.Scroll(10)
	row := terminal.Row(0)
	held := slices.Clone(row.Cells)
	before := slices.Clone(terminal.thawed)
	if len(held) == 0 || len(before) == 0 {
		t.Fatal("expected a visible history row")
	}
	checkCache := func() {
		t.Helper()
		if !slices.Equal(terminal.thawed, before) || !slices.Equal(row.Cells, held) {
			t.Fatal("scan changed the visible history cache")
		}
	}
	pos := BufferPosition{Line: 0, Column: 9}
	link, ok := terminal.LinksAt(pos)
	if !ok || link.Target != "https://example.test/one" {
		t.Fatalf("early link = %+v, %v", link, ok)
	}
	checkCache()
	if token, ok := terminal.LinkTokenAt(pos); !ok || token != link.Target {
		t.Fatalf("token = %q, %v", token, ok)
	}
	checkCache()
	links, truncated := terminal.Links(nil, terminal.bufferLineCount()+1)
	if truncated || len(links) <= thawedLines || links[len(links)-1].Target != "https://example.test/two" {
		t.Fatalf("link count = %d, truncated = %v", len(links), truncated)
	}
	checkCache()
	if len(terminal.spareCells) == 0 {
		t.Fatal("scan did not return a reusable buffer")
	}
	spare := &terminal.spareCells[0]
	terminal.Links(links[:0], 1)
	if len(terminal.spareCells) == 0 || spare != &terminal.spareCells[0] {
		t.Fatal("limited scan did not reuse the previous buffer")
	}
	checkCache()
	for _, options := range []SearchOptions{{}, {MatchCase: true, WholeWord: true}} {
		matches, _ := terminal.SearchWith(nil, "one", options, 16)
		if len(matches) == 0 {
			t.Fatal("search found no retained links")
		}
		checkCache()
	}
	checkInvariants(t, terminal)
}

func benchHistory(b *testing.B) (*Terminal, []byte) {
	stream := []byte(strings.Repeat(strings.Repeat("The quick brown fox jumps over the lazy dog. ", 3)[:100]+"\r\n", 10040))
	terminal := New(120, 40, 10000)
	terminal.Write(stream)
	if terminal.histCount != 10000 {
		b.Fatalf("the history has %d lines", terminal.histCount)
	}
	b.ReportAllocs()
	return terminal, stream
}

// A new terminal that gets 10,000 lines of text. B/op is about what they keep.
func BenchmarkFillHistory(b *testing.B) {
	_, stream := benchHistory(b)
	for b.Loop() {
		New(120, 40, 10000).Write(stream)
	}
}

// Dragging the edge of a window with a long history: each line wraps or joins again.
func BenchmarkResizeHistory(b *testing.B) {
	terminal, _ := benchHistory(b)
	for i := 0; b.Loop(); i++ {
		terminal.Resize(80+40*(i%2), 40)
	}
}
