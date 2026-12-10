package termview

import (
	"math"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/term"
	"github.com/vivaui/viva/gfx"
)

func TestLookANSIDefaultTablesWithoutNative(t *testing.T) {
	if got := (Look{Dark: true}).ANSI(); got != darkANSI {
		t.Fatalf("dark ANSI() = %v, want darkANSI %v", got, darkANSI)
	}
	if got := (Look{Dark: false}).ANSI(); got != lightANSI {
		t.Fatalf("light ANSI() = %v, want lightANSI %v", got, lightANSI)
	}
}

func TestLookANSINativeContrastThresholdAndUnsetSlots(t *testing.T) {
	// Against #000000: gray 117 has ratio ~4.558 (>= 4.5), gray 116 has ~4.493 (< 4.5).
	passDark := [3]uint8{117, 117, 117}
	failDark := [3]uint8{116, 116, 116}
	var darkNative [16]NativeColor
	darkNative[1] = NativeColor{RGB: passDark, Set: true}
	darkNative[2] = NativeColor{RGB: failDark, Set: true}
	darkNative[3] = NativeColor{RGB: [3]uint8{255, 255, 255}, Set: false}

	darkLook := Look{Dark: true, Background: gfx.RGB(0, 0, 0), Native: &darkNative}
	gotDark := darkLook.ANSI()
	if gotDark[1] != passDark {
		t.Errorf("dark slot 1 = %v, want native %v (contrast %.3f)", gotDark[1], passDark, contrastRatio(passDark, [3]uint8{0, 0, 0}))
	}
	if gotDark[2] != darkANSI[2] {
		t.Errorf("dark slot 2 = %v, want fallback darkANSI %v (contrast %.3f)", gotDark[2], darkANSI[2], contrastRatio(failDark, [3]uint8{0, 0, 0}))
	}
	if gotDark[3] != darkANSI[3] {
		t.Errorf("dark unset slot 3 = %v, want fallback darkANSI %v", gotDark[3], darkANSI[3])
	}

	// Against #FFFFFF: gray 118 has ratio ~4.542 (>= 4.5), gray 119 has ~4.478 (< 4.5).
	passLight := [3]uint8{118, 118, 118}
	failLight := [3]uint8{119, 119, 119}
	var lightNative [16]NativeColor
	lightNative[1] = NativeColor{RGB: passLight, Set: true}
	lightNative[2] = NativeColor{RGB: failLight, Set: true}
	lightNative[3] = NativeColor{RGB: [3]uint8{0, 0, 0}, Set: false}

	lightLook := Look{Dark: false, Background: gfx.RGB(255, 255, 255), Native: &lightNative}
	gotLight := lightLook.ANSI()
	if gotLight[1] != passLight {
		t.Errorf("light slot 1 = %v, want native %v (contrast %.3f)", gotLight[1], passLight, contrastRatio(passLight, [3]uint8{255, 255, 255}))
	}
	if gotLight[2] != lightANSI[2] {
		t.Errorf("light slot 2 = %v, want fallback lightANSI %v (contrast %.3f)", gotLight[2], lightANSI[2], contrastRatio(failLight, [3]uint8{255, 255, 255}))
	}
	if gotLight[3] != lightANSI[3] {
		t.Errorf("light unset slot 3 = %v, want fallback lightANSI %v", gotLight[3], lightANSI[3])
	}
}

func TestLookANSINativeAdaptsAcrossDarkAndLightThemes(t *testing.T) {
	brightYellow := [3]uint8{255, 230, 80}
	deepNavy := [3]uint8{20, 40, 130}
	var native [16]NativeColor
	native[3] = NativeColor{RGB: brightYellow, Set: true}
	native[4] = NativeColor{RGB: deepNavy, Set: true}

	dark := (Look{Dark: true, Background: gfx.RGB(0, 0, 0), Native: &native}).ANSI()
	if dark[3] != brightYellow {
		t.Errorf("dark slot 3 = %v, want brightYellow %v", dark[3], brightYellow)
	}
	if dark[4] != darkANSI[4] {
		t.Errorf("dark slot 4 = %v, want fallback darkANSI %v", dark[4], darkANSI[4])
	}

	light := (Look{Dark: false, Background: gfx.RGB(255, 255, 255), Native: &native}).ANSI()
	if light[3] != lightANSI[3] {
		t.Errorf("light slot 3 = %v, want fallback lightANSI %v", light[3], lightANSI[3])
	}
	if light[4] != deepNavy {
		t.Errorf("light slot 4 = %v, want deepNavy %v", light[4], deepNavy)
	}
}

func TestContrastRatioAndRelativeLuminance(t *testing.T) {
	black := [3]uint8{0, 0, 0}
	white := [3]uint8{255, 255, 255}
	if got := contrastRatio(black, white); math.Abs(got-21) > 1e-9 {
		t.Fatalf("contrastRatio(black, white) = %v, want 21", got)
	}
	if got := contrastRatio(white, black); math.Abs(got-21) > 1e-9 {
		t.Fatalf("contrastRatio(white, black) = %v, want 21", got)
	}
	sample := [3]uint8{45, 130, 210}
	if got := contrastRatio(sample, sample); math.Abs(got-1) > 1e-9 {
		t.Fatalf("contrastRatio(sample, sample) = %v, want 1", got)
	}
	if got, rev := contrastRatio(sample, white), contrastRatio(white, sample); math.Abs(got-rev) > 1e-12 {
		t.Fatalf("contrastRatio not symmetric: %v != %v", got, rev)
	}

	// Channel value 10/255 = 0.0392156... <= 0.04045 (linear branch),
	// whereas 11/255 = 0.043137... > 0.04045 (gamma branch).
	wantLinear10 := (10.0 / 255.0) / 12.92
	if got := relativeLuminance([3]uint8{10, 10, 10}); math.Abs(got-wantLinear10) > 1e-12 {
		t.Fatalf("relativeLuminance(10,10,10) = %.15f, want %.15f", got, wantLinear10)
	}
	wantGamma11 := math.Pow(((11.0/255.0)+0.055)/1.055, 2.4)
	if got := relativeLuminance([3]uint8{11, 11, 11}); math.Abs(got-wantGamma11) > 1e-12 {
		t.Fatalf("relativeLuminance(11,11,11) = %.15f, want %.15f", got, wantGamma11)
	}
	// Primary weights: 0.2126 R + 0.7152 G + 0.0722 B.
	if got := relativeLuminance([3]uint8{255, 0, 0}); math.Abs(got-0.2126) > 1e-9 {
		t.Fatalf("relativeLuminance(red) = %v, want 0.2126", got)
	}
	if got := relativeLuminance([3]uint8{0, 255, 0}); math.Abs(got-0.7152) > 1e-9 {
		t.Fatalf("relativeLuminance(green) = %v, want 0.7152", got)
	}
	if got := relativeLuminance([3]uint8{0, 0, 255}); math.Abs(got-0.0722) > 1e-9 {
		t.Fatalf("relativeLuminance(blue) = %v, want 0.0722", got)
	}
}

func TestRGB8BrightenWithAlphaAndTermColor(t *testing.T) {
	if got := rgb8(gfx.Color{Red: -0.2, Green: 0.5, Blue: 1.4, Alpha: 1}); got != ([3]uint8{0, 128, 255}) {
		t.Fatalf("rgb8 clamped/rounded = %v, want [0 128 255]", got)
	}
	scaled := withAlpha(gfx.Color{Red: 0.2, Green: 0.4, Blue: 0.6, Alpha: 0.5}, 0.4)
	if math.Abs(float64(scaled.Alpha)-0.2) > 1e-6 || scaled.Red != 0.2 {
		t.Fatalf("withAlpha = %+v, want Alpha=0.2 and unchanged RGB", scaled)
	}

	for i := range uint8(8) {
		if got := brighten(term.Indexed(i)); got != term.Indexed(i+8) {
			t.Errorf("brighten(Indexed(%d)) = %v, want Indexed(%d)", i, got, i+8)
		}
	}
	for _, untouched := range []term.Color{term.Indexed(8), term.Indexed(196), term.RGB(10, 20, 30), term.Color(0)} {
		if got := brighten(untouched); got != untouched {
			t.Errorf("brighten(%v) = %v, want unchanged", untouched, got)
		}
	}

	var native [16]NativeColor
	native[1] = NativeColor{RGB: [3]uint8{250, 90, 90}, Set: true}
	pal := newPalette(Look{Dark: true, Background: gfx.RGB(0, 0, 0), Native: &native}, 1)
	fallback := gfx.RGB(12, 34, 56)
	if got := pal.termColor(term.Color(0), fallback); got != fallback {
		t.Errorf("DefaultColor = %+v, want fallback %+v", got, fallback)
	}
	if got := pal.termColor(term.Indexed(1), fallback); got != gfx.RGB(250, 90, 90) {
		t.Errorf("Indexed(1) = %+v, want native RGB(250,90,90)", got)
	}
	// 256-color cube index 196 = (5, 0, 0) -> (255, 0, 0) is independent of native[0..15].
	if got := pal.termColor(term.Indexed(196), fallback); got != gfx.RGB(255, 0, 0) {
		t.Errorf("Indexed(196) = %+v, want RGB(255,0,0)", got)
	}
	if got := pal.termColor(term.RGB(1, 2, 3), fallback); got != gfx.RGB(1, 2, 3) {
		t.Errorf("TrueColor = %+v, want RGB(1,2,3)", got)
	}
}

func TestViewPaintAppliesNativePaletteCachesEpochAndUpdatesOnThemeSwitch(t *testing.T) {
	brightCoral := [3]uint8{255, 140, 120} // passes on black (~9.27), fails on white (~2.26)
	darkTeal := [3]uint8{0, 115, 120}      // fails on black (~3.72), passes on white (~5.64)
	brightSky := [3]uint8{110, 190, 255}   // passes on black (~10.47), fails on white (~2.01)
	var native [16]NativeColor
	native[1] = NativeColor{RGB: brightCoral, Set: true}
	native[2] = NativeColor{RGB: darkTeal, Set: true}
	native[12] = NativeColor{RGB: brightSky, Set: true}

	rig := newFontRig(t)
	var replies []string
	rig.view.screen.SetReply(func(b []byte) { replies = append(replies, string(b)) })
	rig.print("\x1b[31mRED\r\n\x1b[32mGRN\r\n\x1b[1;34mBLU\x1b[0m")

	darkLook := Look{
		Dark:       true,
		Background: gfx.RGB(0, 0, 0),
		Foreground: gfx.RGB(240, 240, 240),
		Cursor:     gfx.RGB(255, 0, 0),
		Selection:  gfx.RGB(0, 0, 255),
		Native:     &native,
	}
	rig.canvas.Reset()
	rig.view.Paint(rig.canvas, fontTestArea, darkLook)

	rgbGfx := func(c [3]uint8) gfx.Color { return gfx.RGB(c[0], c[1], c[2]) }
	assertLineColor := func(text string, want gfx.Color) {
		t.Helper()
		runs := rig.canvas.TextRuns(labelOf(t, rig.canvas, text))
		if len(runs) != 1 {
			t.Fatalf("%q runs = %d, want 1", text, len(runs))
		}
		if runs[0].Color != want {
			t.Fatalf("%q color = %+v, want %+v", text, runs[0].Color, want)
		}
	}

	assertLineColor("RED", rgbGfx(brightCoral))
	assertLineColor("GRN", rgbGfx(darkANSI[2]))
	assertLineColor("BLU", rgbGfx(brightSky))

	epochAfterDark := rig.view.pal.epoch
	buildsAfterDark := rig.view.cache.builds

	// Repainting with the same Look and Native pointer keeps epoch and avoids rebuilding rows.
	rig.canvas.Reset()
	rig.view.Paint(rig.canvas, fontTestArea, darkLook)
	if rig.view.pal.epoch != epochAfterDark || rig.view.cache.builds != buildsAfterDark {
		t.Fatalf("unchanged Look rebuilt palette/rows: epoch %d->%d, builds %d->%d",
			epochAfterDark, rig.view.pal.epoch, buildsAfterDark, rig.view.cache.builds)
	}

	// Switching to a light Look with the same Native pointer starts a new epoch, flips
	// contrast adoption/fallback, rebuilds rows, and updates OSC 10/11 default colors.
	lightLook := Look{
		Dark:       false,
		Background: gfx.Color{},
		Solid:      gfx.RGB(255, 255, 255),
		Foreground: gfx.RGB(30, 31, 34),
		Cursor:     gfx.RGB(46, 110, 201),
		Selection:  gfx.RGB(176, 209, 250),
		Native:     &native,
	}
	rig.canvas.Reset()
	rig.view.Paint(rig.canvas, fontTestArea, lightLook)
	if rig.view.pal.epoch != epochAfterDark+1 {
		t.Fatalf("epoch after theme switch = %d, want %d", rig.view.pal.epoch, epochAfterDark+1)
	}
	if rig.view.cache.builds <= buildsAfterDark {
		t.Fatalf("cache builds after theme switch = %d, want > %d", rig.view.cache.builds, buildsAfterDark)
	}

	assertLineColor("RED", rgbGfx(lightANSI[1]))
	assertLineColor("GRN", rgbGfx(darkTeal))
	assertLineColor("BLU", rgbGfx(lightANSI[12]))

	rig.print("\x1b]10;?\x07\x1b]11;?\x07")
	wantReplies := []string{
		"\x1b]10;rgb:1e1e/1f1f/2222\x1b\\",
		"\x1b]11;rgb:ffff/ffff/ffff\x1b\\",
	}
	if len(replies) != len(wantReplies) || replies[0] != wantReplies[0] || replies[1] != wantReplies[1] {
		t.Fatalf("OSC 10/11 replies = %q, want %q", replies, wantReplies)
	}
}
