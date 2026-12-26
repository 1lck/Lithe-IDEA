package termview

import (
	"math"

	"github.com/vivaui/viva/gfx"
)

// defaultFontSize is the size, in points, of a font that names none.
const defaultFontSize = float32(13)

// Font is the fixed-pitch font a View draws the terminal's cells with.
type Font struct {
	// Face is the family (gfx.MonoSystem, or a face from gfx.MonoFamily).
	Face gfx.MonoFace
	// Size is the size in points; zero or less is 13.
	Size float32
	// Weight is the Viva TextStyle weight the text is drawn in; from light (100) through black (900).
	Weight float32
	// LineSpacing is the height of a row as a multiple of the character cell's height; zero or
	// less is 1.
	LineSpacing float32
	// Ligatures draws the character sequences the font joins (->, !=) joined.
	Ligatures bool
}

// DefaultFont is the font a new View draws with: the system face, 13 points, spacing 1,
// ligatures on. It is what the view drew with before its font could be chosen.
func DefaultFont() Font {
	return Font{Face: gfx.MonoSystem, Size: defaultFontSize, LineSpacing: 1, Ligatures: true}
}

// normalized is the font with every field that names no usable value set to its default, so
// two fonts that draw the same compare equal. A size or spacing that is zero, negative, not a
// number or infinite names none.
func (f Font) normalized() Font {
	if !usable(f.Size) {
		f.Size = defaultFontSize
	}
	if !(f.Weight >= gfx.WeightLight && f.Weight <= 0.74) {
		f.Weight = gfx.WeightRegular
	}
	if !usable(f.LineSpacing) {
		f.LineSpacing = 1
	}
	return f
}

// usable reports whether value is a finite number greater than zero. A NaN fails the
// comparison, so it is not usable either.
func usable(value float32) bool {
	return value > 0 && !math.IsInf(float64(value), 0)
}

// SetFont stores the workbench preference. The grid and the PTY dimensions
// that follow from it belong to the provider (see SetCell and configure).
func (v *View) SetFont(f Font) { v.font = f.normalized() }

// Font is the font in use, with its defaults filled in.
func (v *View) Font() Font { return v.font }
