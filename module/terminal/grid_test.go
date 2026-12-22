package main

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

type gridRecord struct {
	recording
	lines []paintRow
	ys    []int
}

func (g *gridRecord) gridLine(item uint64, y, width int, runs []run, data []byte) int {
	if item == 0 || width < int(runs[len(runs)-1].right)*cellWidth {
		return invalid
	}
	var end, right uint16
	for _, r := range runs {
		if r.start != end || r.end <= r.start || r.left < right || r.right <= r.left || !utf8.Valid(data[r.start:r.end]) {
			return invalid
		}
		end, right = r.end, r.right
	}
	if int(end) != len(data) {
		return invalid
	}
	g.lines = append(g.lines, paintRow{item: item, labels: runs, data: data})
	g.ys = append(g.ys, y)
	return ok
}

func TestGridMixedAndScroll(t *testing.T) {
	s := newSession(&fakeStream{})
	defer s.stop()
	s.grid = true
	s.viewport(viewport{width: 800, height: 44, widthPX: 800, heightPX: 44, visible: true, focused: true})
	s.screen.Write([]byte("\x1b[44m    \x1b[m\r\n  Wm中文e\u0301\x1b[8mXX\x1b[m\x1b[1;2;3;4;9;31mA \x1b[m"))
	var g gridRecord
	if s.paint(&g, 800, 44) != ok || len(g.lines) != 1 || g.ys[0] != 22 || len(g.recording) != 3 {
		t.Fatalf("unexpected grid: %+v", g)
	}
	if bg, cursor := g.recording[1], g.recording[2]; bg.color != palette[4] || bg.w != 40 || cursor.x != 130 || cursor.y != 42 {
		t.Fatalf("background/cursor: %+v", g.recording)
	}
	row := g.lines[0]
	if row.item != s.screen.Row(1).ID || string(row.data) != "Wm中文e\u0301A " || len(row.labels) != 5 {
		t.Fatalf("bad grid line %+v %q", row, row.data)
	}
	for i, want := range [][4]uint16{{2, 4, 2, 8}, {4, 6, 3, 0}, {6, 8, 3, 0}, {8, 9, 3, 0}, {11, 13, 2, 15}} {
		r := row.labels[i]
		if got := [4]uint16{r.left, r.right, r.end - r.start, uint16(r.flags)}; got != want {
			t.Fatalf("run %d: got %v want %v", i, got, want)
		}
	}
	if r := row.labels[4]; !r.bold || !r.dim || r.color != palette[1] {
		t.Fatalf("lost ANSI style: %+v", r)
	}
	s.screen.Write([]byte("\r\nnext"))
	var moved gridRecord
	if s.paint(&moved, 800, 44) != ok || len(moved.lines) != 2 || moved.lines[0].item != row.item || moved.ys[0] != 0 ||
		moved.lines[1].item == row.item || string(moved.lines[1].data) != "next" {
		t.Fatalf("scroll identity: %+v", moved)
	}
	s.screen.Write([]byte("\x1b[2J\x1b[?25l"))
	var empty gridRecord
	if s.paint(&empty, 800, 44) != ok || len(empty.lines) != 0 || len(empty.recording) != 1 {
		t.Fatalf("stale grid after clear: %+v", empty)
	}
}

func TestGridDense(t *testing.T) {
	s := newSession(&fakeStream{})
	defer s.stop()
	s.grid = true
	s.viewport(viewport{width: 800, height: 528, widthPX: 800, heightPX: 528, visible: true, focused: false})
	for y := 0; y < 24; y++ {
		s.screen.Write([]byte(fmt.Sprintf("\x1b[%d;1H", y+1)))
		for x := 0; x < 18; x++ {
			word := "Wm01"
			if x%6 == 0 {
				word = "中文"
			}
			s.screen.Write([]byte(fmt.Sprintf("\x1b[%d;%dm%s", 31+(x+y)%6, 40+(x+y+3)%6, word)))
		}
	}
	var g gridRecord
	if s.paint(&g, 800, 528) != ok || len(s.frame.layers) != 1 || len(g.lines) != 24 || len(g.recording) != 433 {
		t.Fatalf("layers=%d lines=%d rects=%d", len(s.frame.layers), len(g.lines), len(g.recording))
	}
	for y, line := range g.lines {
		if len(line.labels) != 21 || string(line.data) != strings.Repeat("中文"+strings.Repeat("Wm01", 5), 3) {
			t.Fatalf("line %d: %q, %d runs", y, line.data, len(line.labels))
		}
		for _, r := range line.labels {
			x := int(r.left) / 4
			bg := g.recording[1+y*18+x]
			if r.color != palette[1+(x+y)%6] || bg.x != 40*x || bg.y != y*22 || bg.w != 40 || bg.color != palette[(x+y+3)%6] {
				t.Fatalf("row %d: %+v %+v", y, r, bg)
			}
		}
	}
}

func TestGridLayerBudgets(t *testing.T) {
	for _, tt := range []struct {
		name, row string
		layers    int
	}{
		{"runs", strings.Repeat("\x1b[31mx\x1b[32my", 500), 3},
		{"bytes", strings.Repeat("中", 500), 2},
		{"fills", strings.Repeat("\x1b[41mx\x1b[42my", 500), 81},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSession(&fakeStream{})
			defer s.stop()
			s.grid = true
			s.viewport(viewport{width: 10000, height: 1760, widthPX: 10000, heightPX: 1760, visible: true, focused: true})
			s.screen.Write([]byte(strings.Repeat(tt.row, 80)))
			f := s.prepare()
			if len(f.layers) != tt.layers {
				t.Fatalf("layers=%d want %d", len(f.layers), tt.layers)
			}
			rows, rects := 0, 0
			for i := range f.layers {
				var g gridRecord
				if s.paintLayer(&g, 10000, 1760, i) != ok {
					t.Fatalf("invalid layer %d", i)
				}
				n, spans := 0, 0
				for j, line := range g.lines {
					if line.item != s.screen.Row(rows).ID || g.ys[j] != rows*22 || line.labels[len(line.labels)-1].right != 1000 {
						t.Fatalf("missing or partial row %d", rows)
					}
					rows++
					n += len(line.data)
					spans += len(line.labels)
				}
				rects += len(g.recording)
				if n > maxPaintText || spans > maxGridRuns || len(g.recording)+len(g.lines)+1 > maxPaintOps {
					t.Fatalf("layer %d over budget", i)
				}
			}
			if rows != 80 || (tt.name == "fills" && rects != 80002) {
				t.Fatalf("rows=%d rects=%d", rows, rects)
			}
		})
	}
}
