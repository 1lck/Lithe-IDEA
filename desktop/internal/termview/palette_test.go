package termview

import (
	"math"
	"testing"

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

func TestRGB8ClampsAndRounds(t *testing.T) {
	if got := rgb8(gfx.Color{Red: -0.2, Green: 0.5, Blue: 1.4, Alpha: 1}); got != ([3]uint8{0, 128, 255}) {
		t.Fatalf("rgb8 clamped/rounded = %v, want [0 128 255]", got)
	}
}
