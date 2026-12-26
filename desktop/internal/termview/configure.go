package termview

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/vivaui/viva/gfx"
)

// style is everything the workbench chose for a terminal that the provider draws or acts
// on. It is comparable, so a frame that changed nothing sends nothing.
type style struct {
	look         Look
	font         Font
	cellW, cellH float32
	cursor       Cursor
	options      Options
}

// configuration is style in the shape lithe_native_terminal.h describes for configure.
type configuration struct {
	Colors     *configurationColors  `json:"colors,omitempty"`
	Font       configurationFont     `json:"font"`
	Cursor     configurationCursor   `json:"cursor"`
	Scrollback int                   `json:"scrollback,omitempty"`
	Behavior   configurationBehavior `json:"behavior"`
}

type configurationColors struct {
	Background string     `json:"background"`
	Solid      string     `json:"solid"`
	Foreground string     `json:"foreground"`
	Cursor     string     `json:"cursor"`
	Selection  string     `json:"selection"`
	ANSI       [16]string `json:"ansi"`
}

type configurationFont struct {
	Face       uint32  `json:"face"`
	Size       float32 `json:"size"`
	Weight     float32 `json:"weight"`
	CellWidth  float32 `json:"cellWidth,omitempty"`
	CellHeight float32 `json:"cellHeight,omitempty"`
	Ligatures  bool    `json:"ligatures"`
}

type configurationCursor struct {
	Shape     string `json:"shape,omitempty"`
	Thickness string `json:"thickness,omitempty"`
}

type configurationBehavior struct {
	PromptToken  string `json:"promptToken,omitempty"` // mount only, never part of style or preferences
	NoClickMove  bool   `json:"disableClickMove,omitempty"`
	OptionAsMeta bool   `json:"optionAsMeta,omitempty"`
	WordWrapOff  bool   `json:"disableWordWrap,omitempty"`
}

func (a style) configuration(scrollback int) configuration {
	c := configuration{
		Font: configurationFont{
			Face: uint32(a.font.Face), Size: a.font.Size, Weight: a.font.Weight,
			CellWidth: a.cellW, CellHeight: a.font.rowHeight(a.cellH), Ligatures: a.font.Ligatures,
		},
		Scrollback: scrollback,
		Behavior: configurationBehavior{
			NoClickMove: a.options.NoClickMove, OptionAsMeta: a.options.OptionAsMeta, WordWrapOff: a.options.WordWrapOff,
		},
	}
	// A view that was given no look leaves the provider its own colors.
	if a.look != (Look{}) {
		c.Colors = &configurationColors{
			Background: hexColor(a.look.Background), Solid: hexColor(a.look.solid()),
			Foreground: hexColor(a.look.Foreground), Cursor: hexColor(a.look.Cursor), Selection: hexColor(a.look.Selection),
		}
		for i, rgb := range a.look.ANSI() {
			c.Colors.ANSI[i] = fmt.Sprintf("#%02x%02x%02x", rgb[0], rgb[1], rgb[2])
		}
	}
	switch a.cursor.Shape {
	case CursorBar:
		c.Cursor.Shape = "bar"
	case CursorUnderline:
		c.Cursor.Shape = "underline"
	}
	switch a.cursor.Thickness {
	case CursorThin:
		c.Cursor.Thickness = "thin"
	case CursorThick:
		c.Cursor.Thickness = "thick"
	}
	return c
}

// hexColor is "#rrggbb", with two more digits when the color is translucent: the ground is, where
// a background image shows through it.
func hexColor(color gfx.Color) string {
	rgb := rgb8(color)
	text := fmt.Sprintf("#%02x%02x%02x", rgb[0], rgb[1], rgb[2])
	if alpha := uint8(min(max(color.Alpha, 0), 1)*255 + 0.5); alpha != 255 {
		text += fmt.Sprintf("%02x", alpha)
	}
	return text
}

// rowHeight is the pitch of a row for a character cell glyphH tall: the cell's height times the
// line spacing, on a whole pixel as the cell's own height is, so rows tile without seams. A cell
// that was not measured has no row.
func (f Font) rowHeight(glyphH float32) float32 {
	if !usable(glyphH) {
		return 0
	}
	return max(float32(math.Round(float64(glyphH*f.LineSpacing))), 1)
}

// SetLook names the colors the terminal is drawn in. The workbench calls it with every frame.
func (v *View) SetLook(look Look) { v.look = look }

// SetCell gives the size gfx.Canvas.MonoCellSize measured for the font on the display the
// terminal is on. The display's scale decides the width, so only a frame can tell it. A terminal
// that starts before its first frame has none and the provider estimates one until then.
func (v *View) SetCell(width, height float32) {
	if usable(width) && usable(height) {
		v.cellW, v.cellH = width, height
	}
}

// configure sends the provider the appearance in use when it differs from the last one it was
// given. A provider that has no use for it, or that refuses it, keeps drawing with what it has:
// neither is a reason to end the program that runs in the terminal.
func (v *View) configure(promptToken string) {
	next := style{look: v.look, font: v.font, cellW: v.cellW, cellH: v.cellH, cursor: v.cursor, options: v.options}
	// The launch reads the one and Shortcut the other; the provider has no part in either.
	next.options.PlainShell, next.options.CtrlVSendsToProgram = false, false
	if v.native == nil || !v.mounted || v.configured && v.sent == next {
		return
	}
	v.sent, v.configured = next, true
	config := next.configuration(v.cfg.Scrollback)
	config.Behavior.PromptToken = promptToken
	data, err := json.Marshal(config)
	if err == nil {
		err = v.native.Configure(data)
	}
	var refused *nativeplugin.TerminalCallError
	if errors.As(err, &refused) && refused.Status == nativeplugin.TerminalUnsupported {
		return
	}
	v.report("terminal_configure", err)
}
