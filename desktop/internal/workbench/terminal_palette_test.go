package workbench

import (
	"runtime"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeterm"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
	"github.com/vivaui/viva/gfx"
)

func stubNativeTerminalColors(t *testing.T, fn func() *[16]termview.NativeColor) {
	t.Helper()
	prev := nativeTerminalColors
	nativeTerminalColors = fn
	t.Cleanup(func() { nativeTerminalColors = prev })
}

func TestNativeColorsFromProfileMapsNilAndAllSixteenSlots(t *testing.T) {
	if got := nativeColorsFromProfile(nil); got != nil {
		t.Fatalf("nativeColorsFromProfile(nil) = %+v, want nil", got)
	}

	var profile nativeterm.Colors
	for i := range 16 {
		profile.ANSI[i] = [3]uint8{uint8(5 + i*10), uint8(250 - i*11), uint8(40 + i*7)}
		profile.Set[i] = i%3 != 0
	}

	got := nativeColorsFromProfile(&profile)
	if got == nil {
		t.Fatal("nativeColorsFromProfile(non-nil) = nil")
	}
	for i := range 16 {
		want := termview.NativeColor{RGB: profile.ANSI[i], Set: profile.Set[i]}
		if got[i] != want {
			t.Errorf("slot %d = %+v, want %+v", i, got[i], want)
		}
	}
}

func TestTerminalLookUsesNativePaletteAndMeasuresContrastAgainstOpaqueGround(t *testing.T) {
	// Against dark ground #191A1C: gray 130 passes (~4.53), gray 129 fails (~4.47).
	// Against light ground #FFFFFF: gray 118 passes (~4.54), gray 119 fails (~4.48).
	// brightCoral passes on dark (~7.69) and fails on light (~2.26).
	// deepCrimson fails on dark (~2.17) and passes on light (~8.04).
	passDark := [3]uint8{130, 130, 130}
	failDark := [3]uint8{129, 129, 129}
	brightCoral := [3]uint8{255, 140, 120}
	deepCrimson := [3]uint8{160, 20, 30}

	var native [16]termview.NativeColor
	native[1] = termview.NativeColor{RGB: brightCoral, Set: true}
	native[2] = termview.NativeColor{RGB: deepCrimson, Set: true}
	native[3] = termview.NativeColor{RGB: passDark, Set: true}
	native[4] = termview.NativeColor{RGB: failDark, Set: true}
	native[5] = termview.NativeColor{RGB: [3]uint8{255, 255, 255}, Set: false}

	stubNativeTerminalColors(t, func() *[16]termview.NativeColor { return &native })

	_, darkPal := darkLook()
	a := &App{colors: darkPal}

	look1 := a.terminalLook()
	look2 := a.terminalLook()
	if look1.Native != &native || look2.Native != &native {
		t.Fatalf("Look.Native pointer = %p/%p, want stable %p", look1.Native, look2.Native, &native)
	}
	if !look1.Dark || look1.Background != darkPal.Editor || look1.Solid != darkPal.Ground || look1.Foreground != darkPal.Text {
		t.Fatalf("dark terminalLook = %+v, want Editor=%+v Ground=%+v Text=%+v", look1, darkPal.Editor, darkPal.Ground, darkPal.Text)
	}

	// Clear Editor (as when a backdrop image shows) while Ground stays opaque: contrast
	// must still be checked against Ground (#191A1C), not clear (0,0,0).
	a.colors.Editor = gfx.Color{}
	backdropLook := a.terminalLook()
	if backdropLook.Background != (gfx.Color{}) || backdropLook.Solid != darkPal.Ground {
		t.Fatalf("backdrop terminalLook = %+v, want clear Background and Ground %+v", backdropLook, darkPal.Ground)
	}

	darkBuiltIn := (termview.Look{Dark: true}).ANSI()
	darkResolved := backdropLook.ANSI()
	if darkResolved[1] != brightCoral {
		t.Errorf("dark slot 1 = %v, want %v", darkResolved[1], brightCoral)
	}
	if darkResolved[2] != darkBuiltIn[2] {
		t.Errorf("dark slot 2 = %v, want built-in %v", darkResolved[2], darkBuiltIn[2])
	}
	if darkResolved[3] != passDark {
		t.Errorf("dark slot 3 = %v, want %v", darkResolved[3], passDark)
	}
	if darkResolved[4] != darkBuiltIn[4] {
		t.Errorf("dark slot 4 (129 on #191A1C) = %v, want built-in %v", darkResolved[4], darkBuiltIn[4])
	}
	if darkResolved[5] != darkBuiltIn[5] {
		t.Errorf("dark unset slot 5 = %v, want built-in %v", darkResolved[5], darkBuiltIn[5])
	}

	// Switch the workbench to the light palette with the same native profile.
	_, lightPal := lightLook()
	a.colors = lightPal
	lightResolved := a.terminalLook().ANSI()
	lightBuiltIn := (termview.Look{Dark: false}).ANSI()
	if lightResolved[1] != lightBuiltIn[1] {
		t.Errorf("light slot 1 = %v, want built-in %v", lightResolved[1], lightBuiltIn[1])
	}
	if lightResolved[2] != deepCrimson {
		t.Errorf("light slot 2 = %v, want %v", lightResolved[2], deepCrimson)
	}

	// nil native colors fall back cleanly to built-in tables.
	stubNativeTerminalColors(t, func() *[16]termview.NativeColor { return nil })
	if got := a.terminalLook(); got.Native != nil || got.ANSI() != lightBuiltIn {
		t.Fatalf("nil native terminalLook gave Native=%v ANSI=%v, want nil and %v", got.Native, got.ANSI(), lightBuiltIn)
	}
}

func TestOutputInkInheritsTerminalNativePalette(t *testing.T) {
	brightCoral := [3]uint8{255, 140, 120} // passes on dark #191A1C, fails on light #FFFFFF
	brightSky := [3]uint8{110, 190, 255}   // passes on dark #191A1C, fails on light #FFFFFF
	deepCrimson := [3]uint8{160, 20, 30}   // fails on dark #191A1C, passes on light #FFFFFF
	var native [16]termview.NativeColor
	native[1] = termview.NativeColor{RGB: brightCoral, Set: true}
	native[2] = termview.NativeColor{RGB: deepCrimson, Set: true}
	native[12] = termview.NativeColor{RGB: brightSky, Set: true}

	stubNativeTerminalColors(t, func() *[16]termview.NativeColor { return &native })

	_, darkPal := darkLook()
	a := &App{colors: darkPal}
	ink := a.outputInk()

	idx := func(v int) *core.OutputColor { return &core.OutputColor{Index: &v} }
	if got, ok := ink.color(idx(1), false); !ok || got != rgbColor(brightCoral[0], brightCoral[1], brightCoral[2]) {
		t.Fatalf("dark outputInk(1) = (%+v, %v), want native brightCoral", got, ok)
	}
	if got, ok := ink.color(idx(4), true); !ok || got != rgbColor(brightSky[0], brightSky[1], brightSky[2]) {
		t.Fatalf("dark outputInk(4, bold) = (%+v, %v), want native brightSky (slot 12)", got, ok)
	}

	_, lightPal := lightLook()
	a.colors = lightPal
	lightInk := a.outputInk()
	lightBuiltIn := (termview.Look{Dark: false}).ANSI()
	if got, ok := lightInk.color(idx(1), false); !ok || got != rgbColor(lightBuiltIn[1][0], lightBuiltIn[1][1], lightBuiltIn[1][2]) {
		t.Fatalf("light outputInk(1) = (%+v, %v), want built-in light slot 1", got, ok)
	}
	if got, ok := lightInk.color(idx(2), false); !ok || got != rgbColor(deepCrimson[0], deepCrimson[1], deepCrimson[2]) {
		t.Fatalf("light outputInk(2) = (%+v, %v), want native deepCrimson", got, ok)
	}
}

func TestDefaultNativeTerminalColorsPointerIsStable(t *testing.T) {
	first := nativeTerminalColors()
	second := nativeTerminalColors()
	if first != second {
		t.Fatalf("nativeTerminalColors() pointers differ: %p != %p", first, second)
	}
	if runtime.GOOS != "darwin" && first != nil {
		t.Fatalf("nativeTerminalColors() on %s = %+v, want nil", runtime.GOOS, first)
	}
}
