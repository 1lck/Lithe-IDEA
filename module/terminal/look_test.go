package main

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/vivaui/viva/gfx"
	"lithe.local/mottyterminal/internal/term"
)

// The tests draw on round cells, so their numbers can be read.
const (
	cellWidth  = 10
	cellHeight = 22
	testFont   = `"font":{"size":15,"cellWidth":10,"cellHeight":22}`
)

func configure(t *testing.T, s *session, members string) {
	t.Helper()
	config := "{" + testFont + "}"
	if members != "" {
		config = "{" + testFont + "," + members + "}"
	}
	if s.configure([]byte(config)) != ok {
		t.Fatalf("configuration refused: %s", config)
	}
}

// gridView is a viewport the grid fills exactly, its margins left out.
func gridView(cols, rows int) viewport {
	w, h := cols*cellWidth+2*padX, rows*cellHeight+2*padY
	return viewport{width: w, height: h, widthPX: w, heightPX: h, visible: true, focused: true}
}

func newGrid(t *testing.T, cols, rows int, members string) (*session, *fakeStream) {
	t.Helper()
	h := &fakeStream{credit: 64 << 10}
	s := newSession(h)
	t.Cleanup(s.stop)
	configure(t, s, members)
	if s.viewport(gridView(cols, rows)) != ok || s.start([]byte("{}")) != ok {
		t.Fatal("session did not start")
	}
	if c, r := s.screen.Size(); c != cols || r != rows {
		t.Fatalf("grid %dx%d, want %dx%d", c, r, cols, rows)
	}
	return s, h
}

const lightLook = `"colors":{"background":"#ffffff80","solid":"#fafbfc","foreground":"#1f2328","cursor":"#0000ff",
"selection":"#b0d1fa","ansi":["#24292f","#cf222e","#1a7f37","#9a6700","#0969da","#8250df","#1b7c83","#6e7781",
"#57606a","#a40e26","#116329","#633c01","#218bff","#a475f9","#3192aa","#8c959f"]}`

func TestParseLook(t *testing.T) {
	l, _, valid := parseLook([]byte(`{` + lightLook + `,"font":{"face":7,"size":13,"weight":0.2,"cellWidth":7.5,"cellHeight":20,"ligatures":true},
"cursor":{"shape":"bar","thickness":"thick"},"scrollback":1234,
"behavior":{"disableClickMove":true,"optionAsMeta":true,"disableWordWrap":true},"later":{"unknown":1}}`))
	want := defaultLook()
	want.ground, want.solid = rgba{255, 255, 255, 128}, rgba{0xfa, 0xfb, 0xfc, 255}
	want.foreground, want.cursor, want.selection = rgba{0x1f, 0x23, 0x28, 255}, rgba{0, 0, 255, 255}, rgba{0xb0, 0xd1, 0xfa, 255}
	want.ansi = l.ansi
	want.face, want.size, want.weight, want.cellW, want.cellH, want.ligatures = 7, 13, 0.2, 7.5, 20, true
	want.shape, want.bar, want.underline, want.scrollback = term.CursorBar, 5, 3, 1234
	want.noClickMove, want.optionAsMeta, want.noWrap = true, true, true
	if !valid || !reflect.DeepEqual(l, want) || l.ansi[1] != (rgb{0xcf, 0x22, 0x2e}) || l.ansi[15] != (rgb{0x8c, 0x95, 0x9f}) {
		t.Fatalf("look = %+v (%v)\nwant  %+v", l, valid, want)
	}
	if l, _, valid := parseLook([]byte(`{}`)); !valid || !reflect.DeepEqual(l, defaultLook()) {
		t.Fatalf("empty configuration = %+v", l)
	}
	// Unusable values keep the defaults, and a cell that was not measured is estimated.
	l, _, valid = parseLook([]byte(`{"colors":{"background":"red","ansi":["#1","#010203"]},"font":{"size":20,"weight":-0.3,"cellWidth":-1},"scrollback":-5}`))
	if !valid || l.ground != defaultLook().ground || l.ansi[0] != defaultLook().ansi[0] || l.ansi[1] != (rgb{1, 2, 3}) ||
		l.cellW != 12 || l.cellH != 26 || l.weight != 0 || l.scrollback != 0 {
		t.Fatalf("partial configuration = %+v (%v)", l, valid)
	}
	for _, bad := range []string{"", "[]", "{", `{"font":3}`, "\xff"} {
		if _, _, valid := parseLook([]byte(bad)); valid {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestLookOfCells(t *testing.T) {
	l, _, _ := parseLook([]byte("{" + lightLook + "}"))
	dark := defaultLook()
	bright := term.Indexed(9)
	for _, tt := range []struct {
		name string
		look look
		cell term.Cell
		want style
	}{
		{"default", l, term.Cell{}, style{ink: l.foreground}},
		{"bold takes the bright color", l, term.Cell{FG: term.Indexed(1), Attr: term.Bold}, style{ink: rgba{0xa4, 0x0e, 0x26, 255}, bold: true}},
		{"bright stays", l, term.Cell{FG: bright, Attr: term.Bold}, style{ink: rgba{0xa4, 0x0e, 0x26, 255}, bold: true}},
		{"dim", l, term.Cell{Attr: term.Dim}, style{ink: rgba{0x1f, 0x23, 0x28, 153}}},
		{"inverse has an opaque ink", l, term.Cell{Attr: term.Inverse}, style{ink: l.solid, fill: l.foreground}},
		{"dark ink on a dark fill", l, term.Cell{BG: term.RGB(0x20, 0x20, 0x20)}, style{ink: l.solid, fill: rgba{0x20, 0x20, 0x20, 255}}},
		{"light ink on a light fill", dark, term.Cell{BG: term.RGB(0xf0, 0xf0, 0xf0)}, style{ink: dark.solid, fill: rgba{0xf0, 0xf0, 0xf0, 255}}},
		{"a chosen ink stays", dark, term.Cell{FG: term.RGB(0xff, 0xff, 0xff), BG: term.RGB(0xf0, 0xf0, 0xf0)},
			style{ink: rgba{255, 255, 255, 255}, fill: rgba{0xf0, 0xf0, 0xf0, 255}}},
	} {
		if got := tt.look.cell(tt.cell); got != tt.want {
			t.Errorf("%s: %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

// Every default color must be readable on the ground the desktop gave.
func TestPaintUsesTheConfiguredColors(t *testing.T) {
	s, _ := newGrid(t, 20, 3, lightLook+`,"cursor":{"shape":"bar"}`)
	s.screen.Write([]byte("ink \x1b[31mred\x1b[m\x1b[7minv\x1b[m"))
	var ops recording
	if s.paint(&ops, moment{}, 228, 82) != ok || len(ops) != 6 {
		t.Fatalf("operations: %+v", ops)
	}
	l := s.look
	if ops[0].color != (rgba{255, 255, 255, 128}) || ops[1].color != l.foreground || ops[2].text != "ink" || ops[2].color != l.foreground ||
		ops[3].color != (rgba{0xcf, 0x22, 0x2e, 255}) || ops[4].text != "inv" || ops[4].color != l.solid || ops[5].color != (rgba{0, 0, 255, 255}) {
		t.Fatalf("colors: %+v", ops)
	}
	// A theme that changes repaints rows that did not.
	configure(t, s, "")
	ops = nil
	if s.paint(&ops, moment{}, 228, 82) != ok || ops[0].color != defaultLook().ground || ops[2].color != defaultLook().foreground {
		t.Fatalf("stale colors: %+v", ops)
	}
}

func TestConfigureRefitsTheGrid(t *testing.T) {
	s, h := newGrid(t, 80, 24, "")
	h.sizes, h.wakes = nil, 0
	s.screen.Write([]byte("kept"))
	// The host does not repeat a viewport that did not change.
	if s.configure([]byte(`{"font":{"size":30,"cellWidth":20,"cellHeight":44}}`)) != ok {
		t.Fatal("configuration refused")
	}
	if c, r := s.screen.Size(); c != 40 || r != 12 || len(h.sizes) != 1 || h.sizes[0] != [4]int{40, 12, 800, 528} || h.wakes != 1 {
		t.Fatalf("grid %dx%d, resizes %v, wakes %d", c, r, h.sizes, h.wakes)
	}
	if got := snapshot(t, s, 64); got != "kept" {
		t.Fatalf("retained %q", got)
	}
	// The same cell needs no resize.
	if s.configure([]byte(`{"font":{"size":30,"cellWidth":20,"cellHeight":44},"cursor":{"shape":"bar"}}`)) != ok || len(h.sizes) != 1 {
		t.Fatalf("resizes %v", h.sizes)
	}
	for _, bad := range []string{"", "nothing"} {
		if s.configure([]byte(bad)) != invalid || s.look.cellW != 20 {
			t.Fatalf("%q replaced the look", bad)
		}
	}
	h.resizeStatus = failed
	if s.configure([]byte(`{}`)) != failed {
		t.Fatal("resize rejection ignored")
	}
	if s.beginClose() != ok || s.configure([]byte(`{}`)) != gone {
		t.Fatal("configured while closing")
	}
}

func TestConfigureScrollback(t *testing.T) {
	s, _ := newGrid(t, 20, 2, `"scrollback":5`)
	for i := range 20 {
		s.screen.Write([]byte(fmt.Sprintf("line %d\r\n", i)))
	}
	if got := s.screen.Scrollback(); got != 5 {
		t.Fatalf("scrollback = %d, want 5", got)
	}
}

// A program that subscribed to the color scheme (mode 2031) hears of a new one,
// and only through the pump: configure itself must not write.
func TestConfigureReportsTheScheme(t *testing.T) {
	s, h := newGrid(t, 20, 2, "")
	h.output.WriteString("\x1b[?2031h")
	if s.pump(readable, 100000) != ok {
		t.Fatal("pump")
	}
	if got := h.input.String(); got != "\x1b]11;rgb:1717/1d1d/2727\x1b\\\x1b[?997;1n" {
		t.Fatalf("scheme report = %q", got)
	}
	h.input.Reset()
	s.viewport(viewport{}) // a hidden terminal must hear of it too
	h.wakes = 0
	configure(t, s, lightLook)
	if h.input.Len() != 0 || h.wakes == 0 {
		t.Fatalf("configure wrote %q and woke the host %d times", h.input.String(), h.wakes)
	}
	if s.pump(tick, 100000) != ok || h.input.String() != "\x1b]11;rgb:fafa/fbfb/fcfc\x1b\\\x1b[?997;2n" {
		t.Fatalf("scheme report = %q", h.input.String())
	}
}

func TestStrokeWeight(t *testing.T) {
	l := defaultLook()
	if l.strokeWeight(false) != gfx.WeightRegular || l.strokeWeight(true) != gfx.WeightBold {
		t.Fatal("regular text")
	}
	if l.weight = 0.6; l.strokeWeight(false) != 0.6 || l.strokeWeight(true) != 0.6 {
		t.Fatal("bold text lighter than the text around it")
	}
}

func TestOptionsReachTheSession(t *testing.T) {
	s, h := newGrid(t, 30, 5, `"behavior":{"disableClickMove":true,"promptToken":"t"}`)
	s.screen.Write([]byte("\x1b]133;C;motty=t\x07\x1b]133;D;0;motty=t\x07\x1b]133;A;motty=t\x07$ \x1b]133;B;motty=t\x07echo hello"))
	x, y := float32(padX+2*cellWidth+1), float32(padY+5)
	for range 2 {
		h.input.Reset()
		s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, x: x, y: y})
		s.pointer(pointerEvent{kind: pointerUp, button: pointerButtonPrimary, flags: pointerCaptured, x: x, y: y})
		if moved := h.input.Len() > 0; moved == s.look.noClickMove {
			t.Fatalf("click sent %q with the switch at %v", h.input.String(), s.look.noClickMove)
		}
		configure(t, s, "")
	}
}
