package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"lithe.local/mottyterminal/internal/term"
)

// paintOp is a rectangle or, with text, one run of a grid line. Its place is
// relative to the first cell, so the backdrop starts at -padX, -padY.
type paintOp struct {
	x, y, w, h float32
	color      rgba
	text       string
	bold       bool
	flags      uint8
	item       uint64
}

type recording []paintOp

func (r *recording) rect(area pixelRect, color rgba) int {
	*r = append(*r, paintOp{x: area.x - padX, y: area.y - padY, w: area.w, h: area.h, color: color})
	return ok
}

// gridLine refuses what Viva does: runs that overlap, and bytes no run owns.
func (r *recording) gridLine(item uint64, x, y, width float32, runs []run, data []byte) int {
	if item == 0 || len(runs) == 0 || width < float32(runs[len(runs)-1].right)*cellWidth {
		return invalid
	}
	first := runs[0].start
	end, right := first, uint16(0)
	for _, run := range runs {
		if run.start != end || run.end <= run.start || run.left < right || run.right <= run.left {
			return invalid
		}
		end, right = run.end, run.right
		text := data[run.start-first : run.end-first]
		if !utf8.Valid(text) {
			return invalid
		}
		*r = append(*r, paintOp{x: x - padX + float32(run.left)*cellWidth, y: y - padY, w: float32(run.right-run.left) * cellWidth,
			h: cellHeight, color: run.color, text: string(text), bold: run.bold, flags: run.flags, item: item})
	}
	if int(end-first) != len(data) {
		return invalid
	}
	return ok
}

func (r *recording) frameIn(time.Duration) int { return ok }

func (r recording) texts() (lines []string) {
	y := float32(-1)
	for _, op := range r {
		if op.text == "" {
			continue
		}
		if op.y != y {
			lines, y = append(lines, ""), op.y
		}
		lines[len(lines)-1] += op.text
	}
	return lines
}

func paint(t *testing.T, s *session) recording {
	t.Helper()
	var ops recording
	if s.paint(&ops, moment{}, float32(s.view.width), float32(s.view.height)) != ok {
		t.Fatalf("paint refused after %+v", ops)
	}
	return ops
}

func opaque(c rgb) rgba { return rgba{c[0], c[1], c[2], 255} }

func TestCanvasStyles(t *testing.T) {
	s, _ := newGrid(t, 80, 24, `"cursor":{"shape":"underline"}`)
	l := defaultLook()
	s.screen.Write([]byte("\x1b[1;31;44m中\x1b[0;38;2;1;2;3me\u0301\x1b[8msecret\x1b[m"))
	want := recording{
		{x: -padX, y: -padY, w: 828, h: 544, color: l.ground},
		{w: 20, h: 22, color: opaque(l.ansi[4])},
		{w: 20, h: 22, color: opaque(l.ansi[9]), text: "中", bold: true},
		{x: 20, w: 10, h: 22, color: rgba{1, 2, 3, 255}, text: "e\u0301"},
		{x: 90, y: 20, w: 10, h: 2, color: l.cursor},
	}
	ops := paint(t, s)
	for i := range ops {
		ops[i].item = 0
	}
	if !reflect.DeepEqual(ops, want) {
		t.Fatalf("grid: %+v\nwant %+v", ops, want)
	}
	s.screen.Write([]byte("\x1b[?25l"))
	if ops := paint(t, s); len(ops) != 4 {
		t.Fatalf("hidden cursor: %+v", ops)
	}
}

func TestCanvasRunsAndScroll(t *testing.T) {
	s, _ := newGrid(t, 80, 2, `"cursor":{"shape":"underline"}`)
	l := defaultLook()
	s.screen.Write([]byte("\x1b[44m    \x1b[m\r\n  Wm中文e\u0301\x1b[8mXX\x1b[m\x1b[1;2;3;4;9;31mA \x1b[m"))
	ops := paint(t, s)
	if len(ops) != 8 || ops[1].color != opaque(l.ansi[4]) || ops[1].w != 40 || ops[7].x != 130 || ops[7].y != 42 {
		t.Fatalf("background or cursor: %+v", ops)
	}
	for i, want := range []paintOp{
		{x: 20, w: 20, text: "Wm"}, {x: 40, w: 20, text: "中"}, {x: 60, w: 20, text: "文"}, {x: 80, w: 10, text: "e\u0301"},
		{x: 110, w: 20, text: "A ", bold: true, flags: gridItalic | gridUnderline | gridStrike, color: withAlpha(opaque(l.ansi[9]), 153)},
	} {
		want.y, want.h, want.item = 22, 22, s.screen.Row(1).ID
		if want.color == (rgba{}) {
			want.color = l.foreground
		}
		if ops[2+i] != want {
			t.Fatalf("run %d: %+v\nwant %+v", i, ops[2+i], want)
		}
	}
	// A row that scrolls keeps its identity and its encoding.
	item, cached := s.screen.Row(1).ID, s.frame.rows[1]
	s.screen.Write([]byte("\r\nnext"))
	ops = paint(t, s)
	if s.frame.rows[0] != cached || ops[1].item != item || ops[1].y != 0 || ops[6].text != "next" || ops[6].item == item {
		t.Fatalf("scroll identity: %+v", ops)
	}
	if again := paint(t, s); !reflect.DeepEqual(ops, again) {
		t.Fatal("an unchanged frame did not replay")
	}
	s.screen.Write([]byte("\rnew!\x1b[?5h"))
	ops = paint(t, s)
	if ops[0].color != l.foreground || ops[len(ops)-2].text != "new!" || ops[len(ops)-2].color != l.solid {
		t.Fatalf("reverse video: %+v", ops)
	}
	s.screen.Write([]byte("\x1b[2J\x1b[?25l"))
	if ops = paint(t, s); len(ops) != 1 {
		t.Fatalf("stale rows after clear: %+v", ops)
	}
}

func TestCanvasLigatures(t *testing.T) {
	s, _ := newGrid(t, 20, 2, "")
	s.screen.Write([]byte("\x1b[?25l=> x"))
	if ops := paint(t, s); ops[1].text != "=>" || ops[1].flags != 0 {
		t.Fatalf("ligatures without being asked for: %+v", ops)
	}
	if s.configure([]byte(`{"font":{"size":15,"cellWidth":10,"cellHeight":22,"ligatures":true}}`)) != ok {
		t.Fatal("configuration refused")
	}
	if ops := paint(t, s); ops[1].flags != gridLigatures || ops[2].text != "x" || ops[2].flags != 0 {
		t.Fatalf("ligatures: %+v", ops)
	}
}

func TestCanvasDense(t *testing.T) {
	s, _ := newGrid(t, 80, 24, "")
	l := defaultLook()
	s.screen.Write([]byte("\x1b[?25l"))
	for y := range 24 {
		fmt.Fprintf(screenWriter{s}, "\x1b[%d;1H", y+1)
		for x := range 18 {
			word := "Wm01"
			if x%6 == 0 {
				word = "中文"
			}
			fmt.Fprintf(screenWriter{s}, "\x1b[%d;%dm%s", 31+(x+y)%6, 40+(x+y+3)%6, word)
		}
	}
	ops := paint(t, s)
	if len(s.frame.layers) != 1 || len(ops) != 1+24*18+24*21 {
		t.Fatalf("layers=%d operations=%d", len(s.frame.layers), len(ops))
	}
	for y, line := range ops.texts() {
		if line != strings.Repeat("中文"+strings.Repeat("Wm01", 5), 3) {
			t.Fatalf("line %d: %q", y, line)
		}
	}
	for i, op := range ops[1+24*18:] {
		y := i / 21
		x := int(op.x) / 40
		bg := ops[1+y*18+x]
		if op.color != opaque(l.ansi[1+(x+y)%6]) || op.y != float32(y*22) || bg != (paintOp{x: float32(40 * x), y: float32(y * 22), w: 40, h: 22, color: opaque(l.ansi[(x+y+3)%6])}) {
			t.Fatalf("run %d: %+v on %+v", i, op, bg)
		}
	}
}

type screenWriter struct{ s *session }

func (w screenWriter) Write(p []byte) (int, error) {
	w.s.screen.Write(p)
	return len(p), nil
}

// However much a screen holds, every layer stays within what Viva takes from
// one callback, and together they paint all of it.
func TestCanvasLayerBudgets(t *testing.T) {
	for _, tt := range []struct {
		name, row string
		layers    int
	}{
		{"runs", strings.Repeat("\x1b[31mx\x1b[32my", 500), 3},
		{"bytes", strings.Repeat("中", 500), 2},
		{"fills", strings.Repeat("\x1b[41mx\x1b[42my", 500), 82},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := newGrid(t, 1000, 80, "")
			s.screen.Write([]byte(strings.Repeat(tt.row, 80)))
			// Everything that may lie over the fills and the text.
			first, last := s.screen.LineNumber(0), s.screen.LineNumber(79)
			s.selection = terminalSelection{anchor: term.Point{Line: first}, focus: term.Point{Line: last, Column: 999}, selected: true}
			f := s.prepare()
			if len(f.layers) != tt.layers {
				t.Fatalf("layers=%d want %d", len(f.layers), tt.layers)
			}
			rows, fills, selected, ends := 0, 0, 0, 0
			for i := range f.layers {
				var ops recording
				if s.paintLayer(&ops, moment{}, 10028, 1776, i) != ok {
					t.Fatalf("invalid layer %d", i)
				}
				size, spans, rects, lines := 0, 0, 0, map[float32]bool{}
				for _, op := range ops {
					switch {
					case op.text != "":
						spans++
						size += len(op.text)
						if !lines[op.y] && (op.y != float32(rows*22) || op.item != s.screen.Row(rows).ID) {
							t.Fatalf("missing row %d: %+v", rows, op)
						} else if !lines[op.y] {
							rows++
						}
						lines[op.y] = true
						if op.x+op.w == 10000 {
							ends++
						}
					case op.color == f.look.selection:
						selected++
						rects++
					default:
						rects++
						if op.w == cellWidth && op.h == cellHeight && op.color != f.look.cursor {
							fills++
						}
					}
				}
				if size > maxPaintText || spans > maxGridRuns || rects+len(lines)+2 > maxPaintOps {
					t.Fatalf("layer %d over budget: %d rects, %d lines", i, rects, len(lines))
				}
			}
			if rows != 80 || ends != 80 || selected != 80 || (tt.name == "fills") != (fills == 80000) {
				t.Fatalf("rows=%d ends=%d selected=%d fills=%d", rows, ends, selected, fills)
			}
		})
	}
}
