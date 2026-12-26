package ui

import (
	"math"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/theme"
)

const (
	workingPeriod = 1600 * time.Millisecond // one pass of the light
	workingStep   = 80 * time.Millisecond
	workingStill  = 2.0 / 7 // where the light rests under reduced motion
)

// renderWorkingDots is an agent at work: a matrix of nine fine dots with a soft
// band of light that drifts through it from the top left to the bottom right.
// All of them share one clock, so a column of rows breathes in step.
func renderWorkingDots(col gfx.Color, size float32) ui.Box {
	return ui.Container().Size(size, size).Shrink(0).Draw(func(d *ui.DrawContext) {
		phase := workingStill
		if !d.Canvas.ReduceMotion() {
			phase = float64(d.Canvas.Now()%workingPeriod) / float64(workingPeriod)
			if d.Frame.Visible(d.Node) {
				d.Canvas.RequestFrameIn(workingStep)
			}
		}
		r := d.Rect
		dot, pitch := r.Width/6, r.Width*3/8
		x, y := r.X+(r.Width-2*pitch-dot)/2, r.Y+(r.Height-2*pitch-dot)/2
		for i, light := range workingLevels(phase) {
			at := gfx.Rect{X: x + float32(i%3)*pitch, Y: y + float32(i/3)*pitch, Width: dot, Height: dot}
			d.Canvas.Rounded(at, dot/2, col.WithAlpha(col.Alpha*d.Opacity*(.2+.8*light)))
		}
	})
}

// workingLevels is the light of each dot at phase, from 0 to 1. The band goes
// round a loop of seven diagonals, five of which are the matrix's, so that it
// comes back in without a jump.
func workingLevels(phase float64) (levels [9]float32) {
	const span, sigma = 7, 0.95
	for i := range levels {
		diagonal := float64(i/3 + i%3)
		off := math.Mod(diagonal-phase*span+span*1.5, span) - span/2.0
		levels[i] = float32(math.Exp(-off * off / (2 * sigma * sigma)))
	}
	return levels
}

// renderShimmer draws text with a band of light that passes over it every two
// seconds.
func renderShimmer(p theme.Palette, text string) ui.Box {
	const (
		period = 2 * time.Second
		step   = 50 * time.Millisecond
		band   = 64
	)
	light := [...]float32{.15, .45, .8, 1, .8, .45, .15}
	return ui.Text(text).FontSize(theme.FontBody).Color(p.Foreground.WithAlpha(.45)).Ellipsis().DrawOver(func(d *ui.DrawContext) {
		if d.Canvas.ReduceMotion() {
			return
		}
		if d.Frame.Visible(d.Node) {
			d.Canvas.RequestFrameIn(step)
		}
		// The words again in more ink, through slits that move.
		style := gfx.TextStyle{Size: theme.FontBody}
		width := min(d.Canvas.TextWidth(text, style.Size), d.Rect.Width)
		at := d.Rect.X - band + (width+band)*float32(d.Canvas.Now()%period)/float32(period)
		for i, share := range light {
			slit := d.Rect
			slit.X, slit.Width = at+float32(i)*band/float32(len(light)), band/float32(len(light))
			style.Color = p.Foreground.WithAlpha(.8 * share * d.Opacity)
			d.Canvas.Clip(slit)
			d.Canvas.LabelEllipsis(text, d.Rect, style)
			d.Canvas.Unclip()
		}
	})
}

// clock is the time the views go by: that of the demo, when its sessions are.
func (a *App) clock() time.Time {
	if demo, ok := a.backend.(*DemoStore); ok {
		return demo.now
	}
	return time.Now()
}
