package termview

import (
	"math"

	"github.com/vivaui/viva/gfx"
)

// The 16 ANSI colors of the terminal, one table per look. They are the colors the macOS
// terminal draws with, so the same program looks the same on both clients.
var (
	darkANSI = ansiTable([16]uint32{
		0x000000, 0x990001, 0x00A603, 0x999900, 0x5594FA, 0xB200B2, 0x00A5B2, 0xBFBFBF,
		0x8A898A, 0xE50001, 0x00D800, 0xE5E500, 0x3399FF, 0xE500E5, 0x00E5E5, 0xE5E5E5,
	})
	lightANSI = ansiTable([16]uint32{
		0x1F2328, 0xCF222E, 0x1A7F37, 0x9A6700, 0x0969DA, 0x8250DF, 0x0A6670, 0x59636E,
		0x59636E, 0xA40E26, 0x116329, 0x7D4E00, 0x0550AE, 0x6639BA, 0x055B63, 0x3D444D,
	})
)

// ansiTable splits 0xRRGGBB values into RGB channels, so the tables above
// can be written the way a design tool shows them.
func ansiTable(colors [16]uint32) [16][3]uint8 {
	var table [16][3]uint8
	for index, color := range colors {
		table[index] = [3]uint8{uint8(color >> 16), uint8(color >> 8), uint8(color)}
	}
	return table
}

// Look is the workbench's palette for the terminal and for output consoles.
// Background may be clear, over a background image; Solid is then the opaque
// color behind the text. Native and Resolved are compared by address, so the
// caller keeps one table for as long as its colors are the same.
type Look struct {
	Dark                                             bool
	Background, Solid, Foreground, Cursor, Selection gfx.Color
	Native                                           *[16]NativeColor
	Resolved                                         *[16][3]uint8
}
type NativeColor struct {
	RGB [3]uint8
	Set bool
}

func (look Look) solid() gfx.Color {
	if look.Solid != (gfx.Color{}) {
		return look.Solid
	}
	return look.Background
}
func (look Look) ANSI() [16][3]uint8 {
	if look.Resolved != nil {
		return *look.Resolved
	}
	table := lightANSI
	if look.Dark {
		table = darkANSI
	}
	if look.Native != nil {
		background := rgb8(look.solid())
		for i, c := range look.Native {
			if c.Set && contrastRatio(c.RGB, background) >= nativeContrast {
				table[i] = c.RGB
			}
		}
	}
	return table
}

// nativeContrast is the least contrast, by WCAG 2's ratio, a color of the system terminal's
// profile needs against the background to replace the built-in one: the AA level for text.
const nativeContrast = 4.5

// contrastRatio is WCAG 2's contrast ratio of two sRGB colors, from 1 to 21.
func contrastRatio(a, b [3]uint8) float64 {
	la, lb := relativeLuminance(a), relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// relativeLuminance is WCAG 2's relative luminance of an sRGB color.
func relativeLuminance(color [3]uint8) float64 {
	linear := func(channel uint8) float64 {
		value := float64(channel) / 255
		if value <= 0.04045 {
			return value / 12.92
		}
		return math.Pow((value+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(color[0]) + 0.7152*linear(color[1]) + 0.0722*linear(color[2])
}

// rgb8 is the 8-bit channels of a color, the inverse of ui.RGB: each channel is clamped to
// 0 to 1 and rounded to the nearest of 255 steps.
func rgb8(color gfx.Color) [3]uint8 {
	channel := func(value float32) uint8 { return uint8(min(max(value, 0), 1)*255 + 0.5) }
	return [3]uint8{channel(color.Red), channel(color.Green), channel(color.Blue)}
}
