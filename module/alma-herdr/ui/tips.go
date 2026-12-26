package ui

import (
	"math"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/theme"
)

// The tips of the list are those the system gives a title: one line in small
// type, close under what the pointer rests on, so that the rows around it stay
// readable. The tips of the theme are large, wrap, and stand beside.
const (
	tipDelay  = 600 * time.Millisecond
	tipFollow = 80 * time.Millisecond // from one that shows to the next
	tipSize   = 11
	tipHeight = 19
	tipWidest = 640
)

// titleTip is the tip of the element the pointer is on.
type titleTip struct {
	id     gfx.ID
	text   string
	anchor gfx.Rect
	since  time.Duration // on the clock of the canvas
	shown  bool
	gone   bool // a press put it away until the pointer leaves
}

// tipOn gives b, which has an identity, a tip. Of two elements under the pointer
// the one declared last has it, so call it for a row before those in the row.
func (a *App) tipOn(b ui.Box, text string) {
	if text == "" || !b.StateWithin().Hovered {
		return
	}
	id := b.N().ID
	a.tipNext = titleTip{id: id, text: text}
	b.Draw(func(d *ui.DrawContext) {
		if a.tip.id == id {
			a.tip.anchor = d.Rect
		}
	})
}

// renderTip shows the tip that the views before it asked for, once the pointer
// has rested there.
func (a *App) renderTip(p theme.Palette) {
	canvas, next := ui.Canvas(), a.tipNext
	a.tipNext = titleTip{}
	if next.id != a.tip.id {
		next.since = canvas.Now()
		if a.tip.shown {
			next.since -= tipDelay - tipFollow
		}
		a.tip = next
	}
	tip := &a.tip
	tip.text, tip.shown = next.text, false
	if tip.id.IsZero() {
		return
	}
	if !canvas.Pressed().IsZero() {
		tip.gone = true
	}
	if tip.gone {
		return
	}
	if left := tipDelay - (canvas.Now() - tip.since); left > 0 {
		canvas.RequestFrameIn(left)
		return
	}
	tip.shown = true

	page := ui.PageBounds()
	bounds := gfx.Rect{X: tip.anchor.X + 6, Y: tip.anchor.Y + tip.anchor.Height + 1, Height: tipHeight}
	bounds.Width = min(float32(math.Ceil(float64(canvas.TextWidth(tip.text, tipSize))))+14, page.Width-8, tipWidest)
	bounds.X = max(page.X+4, min(bounds.X, page.X+page.Width-4-bounds.Width))
	if bounds.Y+bounds.Height > page.Y+page.Height-2 {
		bounds.Y = tip.anchor.Y - tipHeight - 1
	}
	fill, ink, edge := gfx.RGB(246, 246, 246), gfx.Color{Alpha: .85}, gfx.Color{Alpha: .14}
	if p.Dark {
		fill, ink, edge = gfx.RGB(43, 43, 45), gfx.RGB(255, 255, 255).WithAlpha(.9), gfx.RGB(255, 255, 255).WithAlpha(.16)
	}
	ui.Key("title-tip")
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerDrag, Bounds: bounds}).Children(func() {
		ui.Row().Fill().Items(ui.Center).PadX(6).Radius(theme.RadiusCode).Background(fill).Border(.5, edge).Shadow(gfx.ShadowSM).Children(func() {
			ui.Text(tip.text).FontSize(tipSize).Color(ink).Ellipsis().EllipsisTooltip(false).Shrink(1).MinWidth(0)
		})
	})
}

// tipLine is what a tip says of several things.
func tipLine(parts ...string) string {
	var said []string
	for _, part := range parts {
		if part = cleanSingleLine(part); part != "" {
			said = append(said, part)
		}
	}
	return strings.Join(said, " · ")
}
