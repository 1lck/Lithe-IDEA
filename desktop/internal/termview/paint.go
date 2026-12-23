package termview

import (
	"math"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// Viewport updates the content bounds, not a guessed character grid. A
// zero-area layout hides the terminal without losing its last usable size.
func (v *View) Viewport(next nativeplugin.TerminalViewport) error {
	if v.closed {
		return ErrClosed
	}
	if !next.Visible || next.Width == 0 || next.Height == 0 || next.WidthPX == 0 || next.HeightPX == 0 {
		if next.Width == 0 || next.Height == 0 || next.WidthPX == 0 || next.HeightPX == 0 {
			next = v.viewport
		}
		next.Visible, next.Focused = false, false
	}
	if !usable(next.Scale) {
		next.Scale = 1
	}
	if v.viewport == next {
		return nil
	}
	v.viewport = next
	if v.running {
		if err := v.native.Viewport(next); err != nil {
			v.fail(err)
			return err
		}
	}
	return nil
}

// Hide is for a tab that was not declared in this frame. It does not stop
// pumping or release the provider. Do not hide and re-show on every frame.
func (v *View) Hide() error {
	next := v.viewport
	next.Visible, next.Focused = false, false
	if err := v.Viewport(next); err != nil {
		return err
	}
	// Notify only once the provider knows that it must not repaint. A hidden
	// program can still ask about the background through its stream.
	if v.running && v.sent.look != v.look {
		v.configure("")
	}
	return nil
}

// Layout may run in a container's measurement callback. Only View declares
// the native subtree, from the page declaration (never a Draw callback).
func (v *View) Layout(area gfx.Rect, scale float32, focused bool) error {
	if !usable(area.Width) || !usable(area.Height) {
		return v.Hide()
	}
	if !usable(scale) {
		scale = 1
	}
	dimension := func(n float32) uint32 { return uint32(max(1, math.Round(float64(n)))) }
	v.configure("")
	origin := func(n float32) float32 {
		if math.IsNaN(float64(n)) || math.IsInf(float64(n), 0) {
			return 0
		}
		return n
	}
	return v.Viewport(nativeplugin.TerminalViewport{
		Width: dimension(area.Width), Height: dimension(area.Height),
		WidthPX: dimension(area.Width * scale), HeightPX: dimension(area.Height * scale),
		Scale: scale, OriginX: origin(area.X), OriginY: origin(area.Y),
		Visible: true, Focused: focused,
	})
}

// View declares the provider's own Viva controls. The host must not also
// register a second text input, IME or pointer surface over them.
func (v *View) View() error {
	if v.closed {
		return ErrClosed
	}
	if !v.viewport.Visible {
		return nil
	}
	v.ensureStarted()
	if !v.running {
		return nil
	}
	if err := v.native.View(); err != nil {
		v.fail(err)
		return err
	}
	return nil
}

// PlaceComposition puts an input method's composition over the provider's cursor, in the font
// and color of the terminal's text. The control the provider declares says none of it, and Viva
// would lay the composition out at the terminal's top left in the size of the page's text.
func (v *View) PlaceComposition(ctx app.TextInputContext, input *app.TextInput) {
	if input == nil || ctx.ID.IsZero() || ctx.ID != v.control || !v.running {
		return
	}
	caret, err := v.native.Caret()
	if err != nil || !usable(caret.Width) || !usable(caret.Height) {
		return
	}
	// The text sits centered in its row, whatever the line spacing adds to it.
	height := caret.Height
	if usable(v.cellH) {
		height = min(height, v.cellH)
	}
	input.Bounds = gfx.Rect{
		X: ctx.Bounds.X + caret.X, Y: ctx.Bounds.Y + caret.Y + (caret.Height-height)/2,
		Width: caret.Width, Height: height,
	}
	input.FontSize, input.Weight, input.MonoFace = v.font.Size, v.font.Weight, v.font.Face
	input.Color = v.look.Foreground
}
