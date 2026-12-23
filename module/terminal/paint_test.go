package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

type paintOp struct {
	x, y, w, h int
	color      rgb
	bold       bool
	text       string
}

type recording []paintOp

func (r *recording) rect(x, y, w, h int, color rgb) int {
	*r = append(*r, paintOp{x, y, w, h, color, false, ""})
	return 0
}

func (r *recording) text(x, y, w int, color rgb, bold bool, data []byte) int {
	*r = append(*r, paintOp{x, y, w, cellHeight, color, bold, string(data)})
	return 0
}

func TestCanvasGrid(t *testing.T) {
	s := newSession(&fakeStream{})
	defer s.stop()
	s.viewport(viewport{width: 800, height: 528, widthPX: 1600, heightPX: 1056, visible: true, focused: true})
	s.screen.Write([]byte("\x1b[1;31;44m中\x1b[0;38;2;1;2;3me\u0301\x1b[8msecret\x1b[m"))
	var ops recording
	if s.paint(&ops, 800, 528) != 0 || len(ops) != 5 {
		t.Fatalf("unexpected paint operations: %+v", ops)
	}
	if ops[0].color != background || ops[1].color != palette[4] || ops[1].w != 2*cellWidth ||
		ops[2].text != "中" || ops[2].color != palette[1] || !ops[2].bold ||
		ops[3].text != "e\u0301" || ops[3].color != (rgb{1, 2, 3}) || ops[3].x != 2*cellWidth ||
		ops[4].x != 9*cellWidth || ops[4].h != 2 {
		t.Fatalf("grid: %+v", ops)
	}
	s.screen.Write([]byte("\x1b[?25l"))
	ops = nil
	if s.paint(&ops, 800, 528) != 0 || len(ops) != 4 {
		t.Fatalf("hidden cursor: %+v", ops)
	}
}

func TestCanvasCacheAndGaps(t *testing.T) {
	s := newSession(&fakeStream{})
	defer s.stop()
	s.viewport(viewport{width: 800, height: 44, widthPX: 800, heightPX: 44, visible: true, focused: false})
	s.screen.Write([]byte("first\r\n\x1b[44m  ab\x1b[31m中文\x1b[8mxx\x1b[28mce\u0301  \x1b[m"))
	var a, b recording
	if s.paint(&a, 800, 44) != ok || len(a) != 6 || a[1].color != palette[4] || a[1].w != 140 ||
		a[3].text != "ab" || a[3].x != 20 || a[4].text != "中文" || a[4].x != 40 || a[4].w != 40 ||
		a[5].text != "ce\u0301" || a[5].x != 100 || a[5].color != palette[1] {
		t.Fatalf("style or column mismatch: %+v", a)
	}
	cached := s.frame.rows[1]
	if s.paint(&b, 800, 44) != ok || !reflect.DeepEqual(a, b) {
		t.Fatal("unchanged frame did not replay")
	}
	s.screen.Write([]byte("\r\nlast"))
	b = nil
	if s.paint(&b, 800, 44) != ok || s.frame.rows[0] != cached || b[2].y != 0 || b[2].text != "ab" || b[5].text != "last" {
		t.Fatalf("scroll did not reuse and relocate row: %+v", b)
	}
	s.screen.Write([]byte("\rnew!\x1b[?5h"))
	b = nil
	if s.paint(&b, 800, 44) != ok || len(b) == 0 || b[0].color != foreground {
		t.Fatalf("stale reverse: %+v", b)
	}
	var line strings.Builder
	for _, op := range b {
		if op.y != cellHeight || op.text == "" {
			continue
		}
		if op.color != background || op.x != line.Len()*cellWidth || op.w != len(op.text)*cellWidth || op.bold {
			t.Fatalf("incorrect reverse style or position: %+v", op)
		}
		line.WriteString(op.text)
	}
	if line.String() != "new!" {
		t.Fatalf("stale reverse text: %+v", b)
	}
	s.screen.Write([]byte("\x1b[2J"))
	b = nil
	if s.paint(&b, 800, 44) != ok || len(b) != 1 {
		t.Fatalf("stale cleared frame: %+v", b)
	}
}

func TestCanvasBatchCounts(t *testing.T) {
	s := newSession(&fakeStream{})
	defer s.stop()
	var data strings.Builder
	for y := 0; y < 23; y++ {
		fmt.Fprintf(&data, "\x1b[%dm%06d 中文 %s\x1b[0m\r\n", 31+y%6, y, strings.Repeat(string(rune('a'+y)), 39))
	}
	s.screen.Write([]byte(data.String()))
	var ops recording
	if s.paint(&ops, 800, 528) != ok || len(ops) >= 392 {
		t.Fatalf("scroll operations: %d", len(ops))
	}
	at := 1
	for y := 0; y < 23; y++ {
		if ops[at].text != fmt.Sprintf("%06d", y) || ops[at+1].text != "中文" || ops[at+1].x != 70 {
			t.Fatalf("line %d: %+v", y, ops[at:at+2])
		}
		at += 2
		var word string
		for at < len(ops) && ops[at].y == y*cellHeight {
			if ops[at].x != (12+len(word))*cellWidth || ops[at].text == "" || ops[at].color != palette[1+y%6] {
				t.Fatalf("misplaced run: %+v", ops[at])
			}
			word += ops[at].text
			at++
		}
		if word != strings.Repeat(string(rune('a'+y)), 39) {
			t.Fatalf("line %d lost text: %q", y, word)
		}
	}
	t.Logf("scroll: %d operations", len(ops))
	data.Reset()
	for y := 0; y < 24; y++ {
		fmt.Fprintf(&data, "\x1b[%d;1H", y+1)
		for x := 0; x < 18; x++ {
			text := fmt.Sprintf("%04d", y*18+x)
			if x%6 == 0 {
				text = "中文"
			}
			fmt.Fprintf(&data, "\x1b[%d;%dm%s", 31+(x+y)%6, 40+(x+y+3)%6, text)
		}
	}
	s.screen.Write([]byte(data.String()))
	ops = nil
	if s.paint(&ops, 800, 528) != ok || len(s.frame.layers) != 1 || len(ops) != 1+2*432 {
		t.Fatalf("dense operations: %d", len(ops))
	}
	for i := 0; i < 432; i++ {
		x, y := i%18, i/18
		bg, label := ops[i+1], ops[i+433]
		want := fmt.Sprintf("%04d", i)
		if x%6 == 0 {
			want = "中文"
		}
		if bg.x != x*40 || bg.y != y*22 || bg.w != 40 || bg.color != palette[(x+y+3)%6] ||
			label.x != bg.x || label.y != bg.y || label.w != bg.w || label.color != palette[1+(x+y)%6] || label.text != want {
			t.Fatalf("run %d: %+v %+v", i, bg, label)
		}
	}
	t.Logf("dense: %d operations", len(ops))
}

func TestCanvasWideTransitions(t *testing.T) {
	s := newSession(&fakeStream{})
	defer s.stop()
	s.screen.Write([]byte("\x1b[?25lW中文abc"))
	var ops recording
	if s.paint(&ops, 800, 528) != ok || len(ops) != 4 || ops[1].text != "W" || ops[2].text != "中文" ||
		ops[2].x != 10 || ops[2].w != 40 || ops[3].x != 50 || ops[3].text != "abc" {
		t.Fatalf("width transition: %+v", ops)
	}
}

func TestCanvasBudget(t *testing.T) {
	s := newSession(&fakeStream{})
	defer s.stop()
	s.viewport(viewport{width: 5000, height: 2200, widthPX: 5000, heightPX: 2200, visible: true, focused: true})
	row := strings.Repeat("\x1b[31m红\x1b[44;32m绿\x1b[m", 125)
	s.screen.Write([]byte(strings.Repeat(row, 100)))
	f := s.prepare()
	if len(f.layers) < 2 {
		t.Fatal("expected multiple paint callbacks")
	}
	var red, green, fills int
	for layer := range f.layers {
		var ops recording
		if s.paintLayer(&ops, 5000, 2200, layer) != 0 || len(ops) > maxPaintOps {
			t.Fatalf("layer %d: %d operations", layer, len(ops))
		}
		n := 0
		for _, op := range ops {
			if !utf8.ValidString(op.text) {
				t.Fatal("split UTF-8 rune")
			}
			n += len(op.text)
			switch {
			case op.text == "红" && op.color == palette[1]:
				red++
			case op.text == "绿" && op.color == palette[2]:
				green++
			case op.text == "" && op.color == palette[4] && op.w == 2*cellWidth:
				fills++
			case op.text != "":
				t.Fatalf("lost style: %+v", op)
			}
		}
		if n > maxPaintText {
			t.Fatalf("layer %d painted %d bytes", layer, n)
		}
	}
	if red != 12500 || green != red || fills != red {
		t.Fatalf("incomplete frame: red=%d green=%d backgrounds=%d", red, green, fills)
	}
}
