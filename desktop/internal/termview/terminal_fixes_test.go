package termview

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/term"
	"github.com/vivaui/viva/gfx"
)

// firstInkRun prepares the first row of a one-row screen and returns its first
// text run and the background span under it.
func firstInkRun(t *testing.T, pal *palette, input string) (gfx.TextRun, gfx.Color, bool) {
	t.Helper()
	screen := term.New(24, 1, 0)
	screen.Write([]byte(input))
	var cache rowCache
	cache.begin()
	row := cache.row(screen.Row(0), 24, -1, cellSpan{}, pal, false, 0)
	if len(row.runs) == 0 {
		t.Fatal("no text run")
	}
	run := row.runs[0]
	for _, s := range row.spans {
		if int(run.Column) >= s.from && int(run.Column) < s.to {
			return run, s.color, true
		}
	}
	return run, pal.terminal, false
}

func monokaiSodaPalette() palette {
	look := Look{
		Dark:       true,
		Background: gfx.RGB(39, 40, 34),
		Foreground: gfx.RGB(196, 197, 181),
		Cursor:     gfx.RGB(248, 248, 240),
		Selection:  gfx.RGB(70, 71, 61),
	}
	look.Solid = look.Background
	pal := newPalette(look, 1)
	pal.ansi[7] = [3]uint8{196, 197, 181}
	return pal
}

// A program that paints a light background band but leaves the foreground at
// the terminal default must not make its text vanish.
func TestDefaultInkReadsOnProgramBackground(t *testing.T) {
	pal := monokaiSodaPalette()
	run, span, hasSpan := firstInkRun(t, &pal, "\x1b[47mVIM VISUAL\x1b[0m")
	if !hasSpan {
		t.Fatal("expected a background span under the text")
	}
	if run.Color == span {
		t.Fatalf("default ink %v equals the fill %v: the text vanishes", rgb8(run.Color), rgb8(span))
	}
	if c := contrastRatio(rgb8(run.Color), rgb8(span)); c < minBackgroundInkContrast {
		t.Fatalf("default ink contrast on the fill is %.2f, want >= %.2f", c, minBackgroundInkContrast)
	}
}

// A light scheme paints dark fills; the same rescue applies the other way, so
// default ink stays readable on a dark band too.
func TestDefaultInkReadsOnDarkBackgroundInLightScheme(t *testing.T) {
	look := Look{
		Dark:       false,
		Background: gfx.RGB(244, 244, 247),
		Foreground: gfx.RGB(38, 38, 42),
		Cursor:     gfx.RGB(38, 38, 42),
		Selection:  gfx.RGB(200, 200, 220),
	}
	look.Solid = look.Background
	pal := newPalette(look, 1)
	run, span, hasSpan := firstInkRun(t, &pal, "\x1b[40mDARK BAND\x1b[0m")
	if !hasSpan {
		t.Fatal("expected a background span under the text")
	}
	if c := contrastRatio(rgb8(run.Color), rgb8(span)); c < minBackgroundInkContrast {
		t.Fatalf("default ink contrast on the dark fill is %.2f, want >= %.2f", c, minBackgroundInkContrast)
	}
}

// An ink the program sets itself is its own choice and is never changed, even
// when it matches the fill.
func TestExplicitInkOnProgramBackgroundIsKept(t *testing.T) {
	pal := monokaiSodaPalette()
	want := gfx.RGB(pal.ansi[7][0], pal.ansi[7][1], pal.ansi[7][2]) // fg=white (37), bg=white (47)
	run, _, _ := firstInkRun(t, &pal, "\x1b[37;47mSAME INK\x1b[0m")
	if run.Color != want {
		t.Fatalf("explicit ink changed: got %v, want %v", rgb8(run.Color), rgb8(want))
	}
}

// Plain text on no fill keeps the ordinary default foreground.
func TestDefaultInkWithoutBackgroundIsUntouched(t *testing.T) {
	pal := monokaiSodaPalette()
	run, span, hasSpan := firstInkRun(t, &pal, "PLAIN TEXT")
	if hasSpan {
		t.Fatalf("unexpected background span %v", rgb8(span))
	}
	if run.Color != pal.termFG {
		t.Fatalf("plain default ink changed: got %v, want %v", rgb8(run.Color), rgb8(pal.termFG))
	}
}

// A link shortcut click stays the terminal's link gesture even while a program
// has asked for mouse reports.
func TestLinkShortcutOpensLinkWhileProgramTracksMouse(t *testing.T) {
	rig := newFontRig(t)
	var opened string
	rig.view.cfg.OpenLink = func(target string) { opened = target }
	output(rig.view, &rig.shell.fakeShell, "\x1b[?1000h\x1b]8;;https://example.test\aCLICK\x1b]8;;\a")
	rig.paint()
	layout := rig.view.layout
	x := layout.left + 1.5*rig.view.cellW
	y := layout.top + 0.5*rig.view.rowH
	rig.view.Pointer(gfx.PointerEvent{
		Kind: gfx.PointerDown, Button: gfx.PointerButtonPrimary, ClickCount: 1,
		Modifiers: linkModifier(), Target: rig.view.cfg.HitID, X: x, Y: y,
	})
	if opened != "https://example.test" {
		t.Fatalf("opened = %q, want the link under a shortcut click", opened)
	}
}

// Once the shell has ended, mouse reports armed by its program are turned off
// so the text it left can be selected.
func TestEndedShellStopsMouseReports(t *testing.T) {
	view, shell := newOutputView(t, 20, 4)
	output(view, shell, "\x1b[?1002h\x1b[?1006h\x1b[?1004halpha")
	if got := view.screen.Modes().Mouse; got == term.MouseOff {
		t.Fatal("mouse reporting was not armed before the shell ended")
	}
	close(shell.done)
	view.Pump()
	modes := view.screen.Modes()
	if modes.Mouse != term.MouseOff || modes.MouseEncoding != term.MouseEncodingX10 || modes.FocusReporting {
		t.Fatalf("modes after the shell ended = %+v", modes)
	}
}
