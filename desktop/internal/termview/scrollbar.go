package termview

import (
	"math"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
)

// scrollbarShown reports whether the terminal has history to scroll through. The
// alternate screen has none: the program on it owns the whole grid.
func (v *View) scrollbarShown() bool {
	return !v.screen.Modes().AltScreen && v.screen.Scrollback() > 0
}

// scrollArea is the terminal's text as a scroll area: the history above the screen and the
// screen itself, one row height per line. It paints only the bar, over the right edge of the
// grid, in the terminal's own colors since the window theme has no say in what the terminal's
// ground looks like. A nil canvas gives the geometry alone. fade scales the bar's opacity, 0
// being hidden.
func (v *View) scrollArea(canvas *gfx.Canvas, area gfx.Rect, fade float32) components.ScrollArea {
	history := float32(v.screen.Scrollback()) * v.rowH
	// Painting the bar reads only these two colors of the theme: the thumb at rest and the
	// thumb under the pointer. The focus ring is not painted since the bar never takes focus.
	theme := gfx.Theme{
		Border:          withAlpha(v.pal.termFG, 0.22*fade),
		MutedForeground: withAlpha(v.pal.termFG, 0.55*fade),
	}
	return components.BeginScrollArea(canvas, theme, area, gfx.Size{Width: area.Width, Height: area.Height + history}).
		Bars(components.ScrollBarStyle{Size: 11, HoverSize: 5, Inset: 1, MinThumb: 20}).
		Offset(0, float32(v.screen.Scrollback()-v.screen.ViewOffset())*v.rowH).
		VerticalScrollbar(v.cfg.BarID, v.cfg.Messages.ScrollbarLabel, "")
}

// barFade is how opaque the scrollbar is in this frame. The bar is lit while the pointer is
// anywhere over the terminal or its bar and while it is dragged, and fades out when the
// pointer leaves. A view moved by the keyboard lights it for barLinger, since the pointer may
// be elsewhere. It asks for the frame that starts the fade.
func (v *View) barFade(canvas *gfx.Canvas) float32 {
	id := v.cfg.BarID
	now := canvas.Now()
	offset := v.screen.ViewOffset()
	over := v.bar.dragging || canvas.Pressed() == id || canvas.Hovered() == id || canvas.Hovered() == v.cfg.HitID
	if offset != v.bar.offset {
		v.bar.offset, v.bar.since, v.bar.lit = offset, now, true
	}
	target := float32(0)
	if over {
		target = 1
	} else if v.bar.lit {
		if remaining := barLinger - (now - v.bar.since); remaining > 0 {
			target = 1
			canvas.RequestFrameIn(remaining)
		} else {
			v.bar.lit = false
		}
	}
	return canvas.Animate(id, 0, target, gfx.DefaultMotion())
}

// horizontalBarArea is the strip along the bottom of the grid for the
// horizontal scrollbar when unwrapped content extends past the right edge.
func (v *View) horizontalBarArea() (gfx.Rect, bool) {
	if !v.unwrapActive() || v.unwrapped.limit <= 0 || v.cellW <= 0 || v.rowH <= 0 {
		return gfx.Rect{}, false
	}
	cols, rows := v.screen.Size()
	height := float32(10)
	area := gfx.Rect{
		X:      v.layout.left,
		Y:      v.layout.top + float32(rows)*v.rowH - height,
		Width:  float32(cols) * v.cellW,
		Height: height,
	}
	return area, true
}

// horizontalScrollArea declares the horizontal scrollbar over the bottom edge.
func (v *View) horizontalScrollArea(canvas *gfx.Canvas, area gfx.Rect) components.ScrollArea {
	theme := gfx.Theme{
		Border:          withAlpha(v.pal.termFG, 0.22),
		MutedForeground: withAlpha(v.pal.termFG, 0.55),
	}
	content := gfx.Size{
		Width:  float32(v.layout.cols+v.unwrapped.limit) * v.cellW,
		Height: area.Height,
	}
	return components.BeginScrollArea(canvas, theme, area, content).
		Bars(components.ScrollBarStyle{Size: 11, HoverSize: 5, Inset: 1, MinThumb: 20}).
		Offset(float32(v.unwrapped.offset)*v.cellW, 0).
		HorizontalScrollbar(v.cfg.HBarID, v.cfg.Messages.ScrollbarLabel, "")
}

// paintScrollbar draws the vertical and horizontal scrollbars over the edges of the grid.
// The vertical bar is only drawn while the view moves or the pointer is over the terminal,
// but its track always takes hits while there is history, so moving to the right edge brings
// it back. The horizontal bar appears whenever unwrapped lines extend past the right edge.
func (v *View) paintScrollbar(canvas *gfx.Canvas) {
	if area, ok := v.horizontalBarArea(); ok {
		bar := v.horizontalScrollArea(canvas, area)
		bar.EndContent()
	}
	if !v.scrollbarShown() || v.rowH <= 0 {
		return
	}
	fade := v.barFade(canvas)
	area := v.scrollArea(canvas, v.layout.area, fade)
	area.EndContent()
}

// hbarPointer drags the horizontal thumb and pages when its track is pressed.
func (v *View) hbarPointer(event gfx.PointerEvent) (gfx.EventResult, bool) {
	area, ok := v.horizontalBarArea()
	if !ok || v.cellW <= 0 {
		v.hbar.dragging = false
		return gfx.EventResult{}, false
	}
	bounds := v.horizontalScrollArea(nil, area).Geometry()
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary && event.Button != gfx.PointerButtonNone {
			return gfx.EventResult{}, false
		}
		thumb := bounds.HorizontalThumb
		switch {
		case event.X < thumb.X:
			v.unwrapped.offset = max(0, v.unwrapped.offset-v.layout.cols/2)
			return gfx.EventResult{Handled: true, Repaint: true}, true
		case event.X >= thumb.X+thumb.Width:
			v.unwrapped.offset = min(v.unwrapped.limit, v.unwrapped.offset+v.layout.cols/2)
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		v.hbar.dragging = true
		v.hbar.grab = event.X - thumb.X
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.PointerMove, gfx.PointerUp:
		if !v.hbar.dragging {
			return gfx.EventResult{}, false
		}
		offset := bounds.HorizontalOffsetForThumb(event.X - v.hbar.grab)
		v.unwrapped.offset = max(0, min(v.unwrapped.limit, int(math.Round(float64(offset/v.cellW)))))
		if event.Kind == gfx.PointerUp {
			v.hbar.dragging = false
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.PointerExit:
		if !v.hbar.dragging {
			return gfx.EventResult{}, false
		}
		v.hbar.dragging = false
		return gfx.EventResult{Handled: true}, true
	}
	return gfx.EventResult{}, false
}

// barPointer drags the thumb and pages when the track beside it is pressed. It reports false
// for what is not the bar's, so the event goes on to the grid.
func (v *View) barPointer(event gfx.PointerEvent) (gfx.EventResult, bool) {
	if v.rowH <= 0 {
		return gfx.EventResult{}, false
	}
	if !v.scrollbarShown() {
		v.bar.dragging = false
		return gfx.EventResult{}, false
	}
	bounds := v.scrollArea(nil, v.layout.area, 1).Geometry()
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary && event.Button != gfx.PointerButtonNone {
			return gfx.EventResult{}, false
		}
		thumb := bounds.VerticalThumb
		switch {
		case event.Y < thumb.Y:
			return v.scrollView(v.layout.rows - 1), true
		case event.Y >= thumb.Y+thumb.Height:
			return v.scrollView(-(v.layout.rows - 1)), true
		}
		v.bar.dragging = true
		v.bar.grab = event.Y - thumb.Y
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.PointerMove, gfx.PointerUp:
		if !v.bar.dragging {
			return gfx.EventResult{}, false
		}
		offset := bounds.VerticalOffsetForThumb(event.Y - v.bar.grab)
		line := int(math.Round(float64(offset / v.rowH)))
		result := v.scrollView(v.screen.Scrollback() - line - v.screen.ViewOffset())
		if event.Kind == gfx.PointerUp {
			v.bar.dragging = false
		}
		return result, true
	case gfx.PointerExit:
		if !v.bar.dragging {
			return gfx.EventResult{}, false
		}
		v.bar.dragging = false
		return gfx.EventResult{Handled: true}, true
	}
	return gfx.EventResult{}, false
}
