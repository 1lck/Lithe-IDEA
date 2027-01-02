package editorview

import (
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func lineBandsOf(bands []lineBand) [][2]int {
	var lines [][2]int
	for _, band := range bands {
		lines = append(lines, [2]int{int(band.first), int(band.last)})
	}
	return lines
}

func lineDecorations(lines ...[2]int) []LineDecoration {
	var decorations []LineDecoration
	for _, span := range lines {
		decorations = append(decorations, LineDecoration{StartLine: span[0], EndLine: span[1], Light: "#112233", Dark: "#445566"})
	}
	return decorations
}

func TestLineDecorationsFillWholeLinesAndTheGutterEdge(t *testing.T) {
	v := newTestView(t, "one\ntwo\nthree\nfour\nfive")
	prepared := PrepareLineDecorations(v.TextSnapshot(),
		[]LineDecoration{{StartLine: 1, EndLine: 2, Light: "#102030", Dark: "#405060"}},
		[]LineDecoration{{StartLine: 3, EndLine: 3, Light: "#708090", Dark: "#A0B0C0"}})
	if !v.SetPreparedLineDecorations(prepared) {
		t.Fatal("bands were rejected for the current text")
	}
	host := gfx.RGBA(0, 200, 0, 0.2)
	v.SetLineHighlights([]LineHighlight{{StartLine: 1, EndLine: 1, Color: host}})
	for _, appearance := range []struct {
		dark            bool
		background, bar uint32
	}{{false, 0x102030, 0x708090}, {true, 0x405060, 0xA0B0C0}} {
		canvas := new(gfx.Canvas)
		v.Paint(canvas, gfx.Rect{Width: 600, Height: 400}, Look{Dark: appearance.dark})
		gutter := v.textLeft - textPad
		backgrounds := fills(canvas, gfx.RGB24(appearance.background))
		if len(backgrounds) != 1 || backgrounds[0] != (gfx.Rect{X: gutter, Y: v.lineH, Width: v.textRight - gutter, Height: 2 * v.lineH}) {
			t.Fatalf("dark=%t backgrounds = %+v", appearance.dark, backgrounds)
		}
		bars := fills(canvas, gfx.RGB24(appearance.bar))
		if len(bars) != 1 || bars[0] != (gfx.Rect{X: gutter - providerBarWidth, Y: 3 * v.lineH, Width: providerBarWidth, Height: v.lineH}) {
			t.Fatalf("dark=%t bars = %+v", appearance.dark, bars)
		}
		if len(fills(canvas, host)) != 1 {
			t.Fatal("the host's highlight is gone")
		}
	}
	v.ClearLineDecorations()
	canvas := new(gfx.Canvas)
	v.Paint(canvas, gfx.Rect{Width: 600, Height: 400}, Look{})
	if len(fills(canvas, gfx.RGB24(0x102030)))+len(fills(canvas, gfx.RGB24(0x708090))) != 0 {
		t.Fatal("withdrawn bands are still painted")
	}
}

func TestPrepareLineDecorationsDropsWhatItCannotPaint(t *testing.T) {
	v := newTestView(t, "a\nb\nc\nd")
	prepared := PrepareLineDecorations(v.TextSnapshot(), append(
		lineDecorations([2]int{0, 1}, [2]int{1, 2}, [2]int{2, 1}, [2]int{2, 2}, [2]int{3, 4}),
		LineDecoration{StartLine: 3, EndLine: 3, Light: "red", Dark: "#000000"}), nil)
	if got := lineBandsOf(prepared.backgrounds); !slices.Equal(got, [][2]int{{0, 1}, {2, 2}}) || len(prepared.palette) != 1 {
		t.Fatalf("bands = %v with %d colors", got, len(prepared.palette))
	}
}

func TestLineDecorationsFollowEditsUndoAndReload(t *testing.T) {
	text := "l0\nl1\nl2\nl3\nl4\nl5\nl6"
	v := newTestView(t, text)
	prepared := PrepareLineDecorations(v.TextSnapshot(), lineDecorations([2]int{1, 2}, [2]int{3, 3}, [2]int{5, 6}), lineDecorations([2]int{4, 4}))
	v.SetPreparedLineDecorations(prepared)
	expect := func(step string, backs, bars [][2]int) {
		t.Helper()
		if got := lineBandsOf(v.decor.lineBacks); !slices.Equal(got, backs) {
			t.Fatalf("%s: backgrounds = %v, want %v", step, got, backs)
		}
		if got := lineBandsOf(v.decor.lineBars); !slices.Equal(got, bars) {
			t.Fatalf("%s: bars = %v, want %v", step, got, bars)
		}
	}
	at := strings.Index(text, "l1")
	v.edit(at+1, at+1, "x", editOther)
	expect("typing in a line", [][2]int{{1, 2}, {3, 3}, {5, 6}}, [][2]int{{4, 4}})
	if v.SetPreparedLineDecorations(prepared) {
		t.Fatal("bands prepared for the old text were accepted")
	}
	v.Undo()
	v.edit(at+2, at+2, "\nnew", editOther)
	expect("a new line inside a band", [][2]int{{1, 3}, {4, 4}, {6, 7}}, [][2]int{{5, 5}})
	v.Undo()
	expect("undo", [][2]int{{1, 2}, {3, 3}, {5, 6}}, [][2]int{{4, 4}})
	// Joining lines 2 to 5 keeps what reached them from before and the rest of the band after.
	v.edit(strings.Index(text, "l2")+1, strings.Index(text, "l5")+1, "", editOther)
	expect("joined lines", [][2]int{{1, 2}, {3, 3}}, nil)

	formatted := newTestView(t, text)
	formatted.SetPreparedLineDecorations(PrepareLineDecorations(formatted.TextSnapshot(), lineDecorations([2]int{3, 4}), nil))
	edit, err := PrepareEdits(formatted.TextSnapshot(), formatted.SavedSnapshot(), []TextEdit{{Range{0, 0}, "\n\n"}})
	if err != nil || !formatted.ApplyPreparedEdit(edit) {
		t.Fatalf("the prepared edit was refused: %v", err)
	}
	if got := lineBandsOf(formatted.decor.lineBacks); !slices.Equal(got, [][2]int{{5, 6}}) {
		t.Fatalf("prepared edit: bands = %v", got)
	}

	clean := newTestView(t, text)
	clean.SetPreparedLineDecorations(PrepareLineDecorations(clean.TextSnapshot(), lineDecorations([2]int{0, 6}), nil))
	if !clean.Reload(Prepare([]byte("x"))) || clean.decor.lineBacks != nil {
		t.Fatal("reload kept the bands of the replaced text")
	}
}

func TestLineDecorationPaintDoesNotAllocate(t *testing.T) {
	v := newTestView(t, strings.Repeat("line\n", 200))
	v.hl.Close()
	var all [][2]int
	for line := 0; line < 200; line += 2 {
		all = append(all, [2]int{line, line})
	}
	v.SetPreparedLineDecorations(PrepareLineDecorations(v.TextSnapshot(), lineDecorations(all...), lineDecorations(all...)))
	canvas := new(gfx.Canvas)
	paint := func() { canvas.Reset(); v.Paint(canvas, gfx.Rect{Width: 600, Height: 220}, Look{}) }
	paint()
	if allocs := testing.AllocsPerRun(20, paint); allocs != 0 {
		t.Fatalf("warm line decoration paint allocated %v times", allocs)
	}
}
