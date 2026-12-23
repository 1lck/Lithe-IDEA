package main

import (
	"encoding/hex"
	"encoding/json"
	"math"
	"strings"

	"lithe.local/mottyterminal/internal/term"
)

type (
	rgb  = [3]uint8
	rgba = [4]uint8
)

const (
	regularWeight = 0   // Viva's scale: 0 is 400 and 0.4 is 700
	boldWeight    = 0.4 // Viva paints no weight below regular in a plugin's grid

	// A program's background may leave the default ink unreadable. Below this
	// WCAG contrast the text takes the ground color instead, if that reads better.
	minBackgroundInkContrast = 3.0
)

// look is what the user chose for the terminals in the desktop and the host
// handed over with configure. The zero configuration gives defaultLook.
type look struct {
	ground     rgba // behind the grid, translucent over a background image
	solid      rgba // the opaque ground: ink on reversed cells and under a block cursor
	foreground rgba
	cursor     rgba
	selection  rgba
	ansi       [16]rgb

	face         uint32 // the host's Viva mono face, 0 is the system's
	size, weight float32
	cellW, cellH float32 // logical pixels, the height with the line spacing in it
	ligatures    bool

	shape          term.CursorStyle
	bar, underline float32 // thickness of the thin cursors
	scrollback     int

	noClickMove, optionAsMeta, noWrap bool
}

func defaultLook() look {
	return look{
		ground:     rgba{23, 29, 39, 255},
		solid:      rgba{23, 29, 39, 255},
		foreground: rgba{222, 230, 240, 255},
		cursor:     rgba{222, 230, 240, 255},
		selection:  rgba{48, 86, 138, 255},
		ansi: [16]rgb{
			{24, 28, 36}, {237, 103, 110}, {141, 203, 130}, {232, 190, 98},
			{101, 159, 232}, {188, 139, 211}, {94, 198, 202}, {203, 211, 220},
			{106, 116, 132}, {255, 132, 135}, {167, 228, 153}, {255, 218, 132},
			{133, 188, 255}, {216, 165, 245}, {134, 222, 224}, {255, 255, 255},
		},
		size: 12, cellW: 7, cellH: 16, bar: 3, underline: 2, scrollback: term.DefaultScrollback,
	}
}

// parseLook reads the object configure documents in lithe_native_terminal.h.
// A missing or unusable member keeps the default; only a document that is no
// JSON object is refused.
func parseLook(data []byte) (look, string, bool) {
	l := defaultLook()
	var c struct {
		Colors struct {
			Background, Solid, Foreground, Cursor, Selection string
			ANSI                                             []string
		}
		Font struct {
			Face                                uint32
			Size, Weight, CellWidth, CellHeight float32
			Ligatures                           bool
		}
		Cursor     struct{ Shape, Thickness string }
		Scrollback *int
		Behavior   struct {
			DisableClickMove, OptionAsMeta, DisableWordWrap bool
			PromptToken                                     string
		}
	}
	if json.Unmarshal(data, &c) != nil {
		return l, "", false
	}
	if color, ok := hexColor(c.Colors.Background); ok {
		l.ground = color
		l.solid = rgba{color[0], color[1], color[2], 255}
	}
	if color, ok := hexColor(c.Colors.Solid); ok {
		l.solid = color
	}
	if color, ok := hexColor(c.Colors.Foreground); ok {
		l.foreground = color
	}
	l.cursor = l.foreground
	if color, ok := hexColor(c.Colors.Cursor); ok {
		l.cursor = color
	}
	if color, ok := hexColor(c.Colors.Selection); ok {
		l.selection = color
	}
	for i := range min(len(c.Colors.ANSI), len(l.ansi)) {
		if color, ok := hexColor(c.Colors.ANSI[i]); ok {
			l.ansi[i] = rgb(color[:3])
		}
	}
	l.face, l.ligatures = c.Font.Face, c.Font.Ligatures
	if c.Font.Size >= 1 && c.Font.Size <= 512 {
		l.size = c.Font.Size
		// Until the first frame measured the font, about the shape of a mono cell.
		l.cellW, l.cellH = l.size*0.6, float32(math.Round(float64(l.size)*1.3))
	}
	if c.Font.CellWidth >= 1 && c.Font.CellHeight >= 1 && c.Font.CellWidth <= 1024 && c.Font.CellHeight <= 1024 {
		l.cellW, l.cellH = c.Font.CellWidth, c.Font.CellHeight
	}
	l.weight = min(max(c.Font.Weight, regularWeight), 1)
	switch c.Cursor.Shape {
	case "bar":
		l.shape = term.CursorBar
	case "underline":
		l.shape = term.CursorUnderline
	}
	switch c.Cursor.Thickness {
	case "thin":
		l.bar, l.underline = 2, 1
	case "thick":
		l.bar, l.underline = 5, 3
	}
	if c.Scrollback != nil {
		l.scrollback = min(max(*c.Scrollback, 0), 1_000_000)
	}
	l.noClickMove, l.optionAsMeta = c.Behavior.DisableClickMove, c.Behavior.OptionAsMeta
	l.noWrap = c.Behavior.DisableWordWrap
	token := c.Behavior.PromptToken
	if len(token) > 128 || strings.Trim(token, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
		token = ""
	}
	return l, token, true
}

// hexColor reads #rrggbb, opaque, or #rrggbbaa.
func hexColor(text string) (rgba, bool) {
	digits, ok := strings.CutPrefix(text, "#")
	value, err := hex.DecodeString(digits)
	if !ok || err != nil || len(value) != 3 && len(value) != 4 {
		return rgba{}, false
	}
	color := rgba{3: 255}
	copy(color[:], value)
	return color, true
}

// strokeWeight is the weight a run is drawn in: the chosen one, and at least
// bold for what the program emphasized.
func (l *look) strokeWeight(bold bool) float32 {
	if bold {
		return max(l.weight, boldWeight)
	}
	return l.weight
}

func (l *look) resolve(c term.Color, fallback rgba) rgba {
	switch c.Kind() {
	case term.TrueColor:
		r, g, b := c.Components()
		return rgba{r, g, b, 255}
	case term.PaletteColor:
		r, g, b := term.Resolve(c.Index(), &l.ansi)
		return rgba{r, g, b, 255}
	}
	return fallback
}

// style is what a cell looks like. A fill without alpha leaves the ground,
// which may be translucent, as it is.
type style struct {
	ink, fill rgba
	bold      bool
}

// cell resolves a cell's colors and attributes. Bold text takes the bright
// variant of its color. Inverted cells swap the program's own two colors, with
// the opaque ground for a background it did not set.
func (l *look) cell(c term.Cell) style {
	st := style{bold: c.Attr&term.Bold != 0}
	if c.Attr&term.Inverse != 0 {
		st.ink, st.fill = l.resolve(c.BG, l.solid), l.resolve(c.FG, l.foreground)
	} else {
		fg := c.FG
		if st.bold && fg.Kind() == term.PaletteColor && fg.Index() < 8 {
			fg = term.Indexed(fg.Index() + 8)
		}
		st.ink = l.resolve(fg, l.foreground)
		if c.BG.Kind() != term.DefaultColor {
			st.fill = l.resolve(c.BG, l.solid)
			if c.FG.Kind() == term.DefaultColor {
				st.ink = l.readable(st.ink, st.fill)
			}
		}
	}
	if c.Attr&term.Dim != 0 {
		st.ink[3] = uint8(uint16(st.ink[3]) * 3 / 5)
	}
	return st
}

// readable keeps a background the program painted without choosing an ink from
// swallowing the default one, as a pager's light band does in a dark scheme.
func (l *look) readable(ink, fill rgba) rgba {
	contrast := contrastRatio(ink, fill)
	if contrast < minBackgroundInkContrast && contrastRatio(l.solid, fill) > contrast {
		return l.solid
	}
	return ink
}

// reversed is the look of a screen in reverse video (DECSCNM): the default
// ink and the ground trade places, and the colors a program names stay.
func (l look) reversed() look {
	l.ground, l.solid, l.foreground = l.foreground, l.foreground, l.solid
	l.cursor = l.foreground
	return l
}

func contrastRatio(a, b rgba) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func luminance(c rgba) float64 {
	channel := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.04045 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(c[0]) + 0.7152*channel(c[1]) + 0.0722*channel(c[2])
}

func withAlpha(c rgba, alpha uint8) rgba {
	c[3] = uint8(uint16(c[3]) * uint16(alpha) / 255)
	return c
}
