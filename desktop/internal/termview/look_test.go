package termview

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

// A clear Background lets what is behind the terminal show through, while the terminal's own
// color stays the Solid one: the ink of the text under the cursor and the color programs are
// told the terminal has.
func TestAClearBackgroundKeepsTheSolidColorForInkAndQueries(t *testing.T) {
	solid := gfx.RGB(10, 20, 30)
	look := Look{Background: gfx.RGB(0, 0, 0)}
	look.Background = gfx.Color{}
	look.Solid = solid

	if look.solid() != solid || look.Background != (gfx.Color{}) {
		t.Fatal("transparent ground replaced the opaque color")
	}
}
func TestNoSolidColorTakesTheBackground(t *testing.T) {
	look := Look{Background: gfx.RGB(1, 2, 3)}
	if look.solid() != look.Background {
		t.Fatal("lost background")
	}
}

// The system terminal's colors are measured against the Solid color, not the clear ground:
// against a clear ground every color would read as black and pass or fail at random.
func TestNativeColorsAreMeasuredAgainstTheSolidColor(t *testing.T) {
	white := [3]uint8{255, 255, 255}
	var native [16]NativeColor
	native[1] = NativeColor{RGB: white, Set: true}
	look := Look{Dark: true, Background: gfx.Color{}, Solid: gfx.RGB(255, 255, 255), Native: &native}
	if got := look.ANSI()[1]; got == white {
		t.Fatalf("white replaced ANSI red although it cannot be read on the white Solid color")
	}
	look.Solid = gfx.RGB(0, 0, 0)
	if got := look.ANSI()[1]; got != white {
		t.Fatalf("ANSI red = %v, want the native white, which reads on the black Solid color", got)
	}
}
