package workbench

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file is the right border of a popover that the user drags, or moves with the arrow keys, to
// make it wider or narrower: the branch popup (branch_view.go) and the line history
// (gitlinehistory_view.go).

const (
	// popoverResizeMargin is the room a resized popover keeps from the edges of the window.
	popoverResizeMargin = 8
	// popoverResizeInside and popoverResizeOutside are how far the grip reaches to either side of
	// the border.
	popoverResizeInside  = 12
	popoverResizeOutside = 8
	popoverResizeKeyStep = 16
)

// popoverResize keeps the temporary width and left edge of a popover whose right border resizes
// it. Only a completed drag or a keyboard adjustment changes the preferred width.
type popoverResize struct {
	input                           ui.Handlers
	viewport                        gfx.Rect
	anchorX, left, origin           float32
	width, startX, startWidth, live float32
	minWidth                        float32
	chosenWidth                     *float32
	active, placed                  bool
}

// layout is the width of the popover and its offset from the anchor in this paint: *chosenWidth,
// or fallback while the user chose none, within the viewport. A drag makes it no narrower than
// minWidth.
func (d *popoverResize) layout(viewport gfx.Rect, chosenWidth *float32, fallback, minWidth float32) (width, offset float32) {
	if d.viewport != viewport && !d.active {
		d.placed = false
	}
	d.viewport, d.chosenWidth, d.minWidth = viewport, chosenWidth, minWidth

	left := viewport.X + popoverResizeMargin
	right := viewport.Right() - popoverResizeMargin
	if d.placed {
		left = max(left, min(d.origin, right-d.minWidth))
		offset = left - d.anchorX
	}
	width = *chosenWidth
	if width == 0 {
		width = fallback
	}
	if d.active {
		width = d.live
	}
	d.width = min(width, max(1, right-left))
	return d.width, offset
}

// reset forgets a drag and where it held the left edge, for a popover that closed.
func (d *popoverResize) reset() { d.active, d.placed = false, false }

func (d *popoverResize) recordAnchor(ctx *ui.DrawContext) { d.anchorX = ctx.Rect.X }

func (d *popoverResize) recordPanel(ctx *ui.DrawContext) {
	// The full-width inner column has the same inset on both sides.
	d.left = ctx.Rect.X - (d.width-ctx.Rect.Width)/2
}

// handle declares the grip along the right border, inside a full-width column with padding around it.
func (d *popoverResize) handle(label string, padding float32, focusColor gfx.Color) {
	if d.input.Key == nil {
		d.input = ui.Handlers{Role: gfx.RoleSeparator, Key: d.key, Pointer: d.pointer, Cursor: gfx.PointerCursorResizeHorizontal}
	}
	// Straddle the border without taking the content's or scrollbar's hit area.
	gripWidth := min(padding, popoverResizeInside) + popoverResizeOutside
	ui.Control(label, &d.input).Absolute().Top(-padding).Bottom(-padding).Right(-padding - popoverResizeOutside).
		Width(gripWidth).Focus(ui.Look{}.Ring(2, focusColor)).Draw(d.pointerStrip)
}

func (d *popoverResize) pointerStrip(ctx *ui.DrawContext) {
	// The focusable separator handles keys. Its pointer part keeps the current
	// focus when grabbed, so a mouse drag does not interrupt typing in the popover.
	ctx.Canvas.HitWithOptions(d.input.Parts().At(0), ctx.Rect, "", gfx.HitOptions{
		Cursor: gfx.PointerCursorResizeHorizontal, Presentational: true,
	})
}

func (d *popoverResize) limit(width float32) float32 {
	right := d.viewport.Right() - popoverResizeMargin
	return min(max(1, right-d.left), max(d.minWidth, width))
}

func (d *popoverResize) key(event gfx.KeyEvent) gfx.EventResult {
	if event.Release || event.Modifiers != 0 || d.active {
		return gfx.EventResult{}
	}
	width := d.width
	switch event.Key {
	case gfx.KeyLeft:
		width -= popoverResizeKeyStep
	case gfx.KeyRight:
		width += popoverResizeKeyStep
	case gfx.KeyHome:
		width = d.minWidth
	case gfx.KeyEnd:
		width = d.viewport.Width
	default:
		return gfx.EventResult{}
	}
	width = d.limit(width)
	if width == d.width {
		return gfx.EventResult{Handled: true}
	}
	d.origin, d.placed = d.left, true
	if d.chosenWidth != nil {
		*d.chosenWidth = width
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (d *popoverResize) finish() {
	if d.chosenWidth != nil && d.live != d.startWidth {
		*d.chosenWidth = d.live
	}
	d.active = false
}

func (d *popoverResize) pointer(event gfx.PointerEvent) gfx.EventResult {
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		d.origin, d.placed = d.left, true
		d.startX, d.startWidth, d.live, d.active = event.ScreenX, d.width, d.width, true
	case gfx.PointerMove:
		if !d.active {
			return gfx.EventResult{}
		}
		if !event.Captured {
			d.finish()
			return gfx.EventResult{Repaint: true}
		}
		// Keep the laid-out left edge still as the right edge follows the pointer.
		next := d.limit(d.startWidth + event.ScreenX - d.startX)
		if next == d.live {
			return gfx.EventResult{Handled: true}
		}
		d.live = next
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.PointerUp, gfx.PointerExit:
		if !d.active {
			return gfx.EventResult{}
		}
		d.finish()
		return gfx.EventResult{Handled: true, Repaint: true}
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true}
}
