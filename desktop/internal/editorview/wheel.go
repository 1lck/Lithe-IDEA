package editorview

import (
	"time"

	"github.com/vivaui/viva/gfx"
)

const wheelDuration = 125 * time.Millisecond

// Each axis has one destination, not a queue of notches. The other axis may
// still be finishing a gesture when a Shift-wheel starts.
type wheelMotion struct {
	x, y wheelAxis
}

type wheelAxis struct {
	start              time.Duration
	from, last, target float32
}

func (a *wheelAxis) step(now time.Duration, pos, delta, limit float32) float32 {
	if delta == 0 {
		return pos
	}
	base := pos
	if a.from != a.target && pos == a.last && (a.target-pos)*delta > 0 {
		base = a.target
	}
	// Give feedback in the input pass itself, including on reversal. Moving
	// part of the remaining distance also bounds lag during repeated notches.
	target := min(max(base+delta, 0), limit)
	first := pos + (target-pos)/4
	if first == pos || first == target {
		// At large offsets even a whole notch can be just one float32 step.
		*a = wheelAxis{}
		return target
	}
	*a = wheelAxis{start: now, from: first, last: first, target: target}
	return first
}

func (a *wheelAxis) advance(now time.Duration, pos, limit float32, animate bool) float32 {
	if a.from == a.target || pos != a.last {
		// A layout anchor (wrap, font, inlays or rendered comments) took over.
		*a = wheelAxis{}
		return pos
	}
	// Clip permanently when the range shrinks; do not move backwards if
	// the shorter curve would pass through an offset already shown.
	a.target = min(a.target, limit)
	elapsed := now - a.start
	if animate && elapsed >= 0 && elapsed < wheelDuration && pos < limit && pos != a.target {
		progress := gfx.EaseOut.At(float32(elapsed) / float32(wheelDuration))
		next := a.from + (a.target-a.from)*progress
		if a.target > pos {
			next = max(next, pos)
		}
		if next != a.target {
			a.last = next
			return next
		}
	}
	pos = a.target
	*a = wheelAxis{}
	return pos
}

func (v *View) advanceWheel(canvas *gfx.Canvas) {
	w := &v.wheel
	if *w == (wheelMotion{}) {
		return
	}
	animate := canvas.HasClock() && !canvas.ReduceMotion()
	v.scrollX = w.x.advance(v.clock, v.scrollX, v.maxScrollX(), animate)
	v.scroll = w.y.advance(v.clock, v.scroll, v.maxScroll(), animate)
	if *w != (wheelMotion{}) {
		canvas.RequestFrame()
	}
}
