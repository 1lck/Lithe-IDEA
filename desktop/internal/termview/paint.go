package termview

import (
	"math"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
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
	return v.Viewport(next)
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
