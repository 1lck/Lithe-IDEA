package editorview

import (
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

type wheelRig struct {
	*View
	canvas gfx.Canvas
	now    time.Duration
	bounds gfx.Rect
}

func newWheelRig(t *testing.T) *wheelRig {
	t.Helper()
	v := newChromeView(t, numberedLines(300)+strings.Repeat("x", 300))
	r := &wheelRig{View: v, bounds: gfx.Rect{Width: 800, Height: 360}}
	r.canvas.SetClock(func() time.Duration { return r.now })
	r.frame(0)
	return r
}

// Use Viva's real frame boundary: each frame must renew its own request.
func (r *wheelRig) frame(dt time.Duration) bool {
	r.now += dt
	r.canvas.Reset()
	r.canvas.BeginFrame()
	r.Paint(&r.canvas, r.bounds, Look{})
	r.canvas.EndFrame()
	_, ok := r.canvas.NextFrame()
	return ok
}

func (r *wheelRig) rest(t *testing.T, x, y float32) {
	t.Helper()
	for _, dt := range []time.Duration{125 * time.Millisecond, time.Second} {
		if more := r.frame(dt); more || !near(r.scrollX, x) || !near(r.scroll, y) {
			t.Fatalf("offset (%v, %v), next frame %v; want (%v, %v) at rest", r.scrollX, r.scroll, more, x, y)
		}
	}
}

func TestWheelFollowsFrameTime(t *testing.T) {
	var midpoint float32
	for _, hz := range []int{60, 120} {
		r := newWheelRig(t)
		r.now = time.Minute // the last paint may have been long before this event
		res, ok := r.Scroll(gfx.ScrollEvent{Target: testMinimap, DeltaY: 120})
		if !ok || !res.Handled || !res.Repaint || r.scroll <= 0 || r.scroll >= 120 || !r.frame(0) {
			t.Fatalf("%d Hz: first step = %v, result %+v", hz, r.scroll, res)
		}
		for range hz / 20 {
			prev := r.scroll
			if !r.frame(time.Second/time.Duration(hz)) || r.scroll <= prev || r.scroll >= 120 {
				t.Fatalf("%d Hz: stopped or reversed at %v -> %v", hz, prev, r.scroll)
			}
		}
		if midpoint != 0 && !near(midpoint, r.scroll) {
			t.Fatalf("different offsets at 50 ms: %v and %v", midpoint, r.scroll)
		}
		midpoint = r.scroll
		if more := r.frame(time.Minute + 125*time.Millisecond - r.now); more || r.scroll != 120 {
			t.Fatalf("%d Hz: at deadline offset %v, next frame %v", hz, r.scroll, more)
		}
	}
}

func TestWheelMergesAndReversesPerAxis(t *testing.T) {
	r := newWheelRig(t)
	r.SetScrollOffset(100, 100)
	r.Scroll(gfx.ScrollEvent{Target: testSideways, DeltaY: 1, Modifiers: gfx.ModifierShift})
	r.Scroll(gfx.ScrollEvent{Target: testVertical, DeltaX: 40, DeltaY: 100})
	r.frame(24 * time.Millisecond)
	y := r.scroll
	r.Scroll(gfx.ScrollEvent{Target: r.cfg.HitID, DeltaY: -1})
	if r.scroll >= y || r.scroll <= y-r.lineH {
		t.Fatalf("reversal did not start from %v: %v", y, r.scroll)
	}
	r.rest(t, 140+r.lineH, y-r.lineH)
}

func TestWheelDirectInput(t *testing.T) {
	for _, event := range []gfx.ScrollEvent{
		{Precise: true, DeltaY: 0.5, DeltaX: -1},
		{Phase: gfx.ScrollPhaseMomentum, DeltaY: 0.25},
		{Phase: gfx.ScrollPhaseFinger, DeltaX: 0.5},
		{Phase: gfx.ScrollPhaseEnd},
	} {
		r := newWheelRig(t)
		r.Scroll(gfx.ScrollEvent{Target: r.cfg.HitID, DeltaX: 120, DeltaY: 120})
		x, y := r.ScrollOffset()
		event.Target = r.cfg.HitID
		r.Scroll(event)
		r.rest(t, x+event.DeltaX, y+event.DeltaY)
	}
	r := newWheelRig(t)
	r.Scroll(gfx.ScrollEvent{Target: r.cfg.HitID, DeltaX: 60, DeltaY: 80})
	r.canvas.SetReduceMotion(true)
	if r.frame(time.Millisecond) || r.scrollX != 60 || r.scroll != 80 {
		t.Fatal("enabling reduced motion did not finish both axes immediately")
	}
	r.Scroll(gfx.ScrollEvent{Target: r.cfg.HitID, DeltaY: 1})
	if r.scroll != 80+r.lineH || r.frame(0) {
		t.Fatal("reduced motion must take the whole notch without scheduling")
	}
}

func TestWheelStopsAtBounds(t *testing.T) {
	r := newWheelRig(t)
	if res, _ := r.Scroll(gfx.ScrollEvent{Target: testVertical, DeltaY: -10, DeltaX: -10}); res.Repaint || r.frame(0) {
		t.Fatal("requested a frame at the origin")
	}
	r.Scroll(gfx.ScrollEvent{Target: testVertical, DeltaY: 1e6, DeltaX: 1e6})
	r.rest(t, r.maxScrollX(), r.maxScroll())
	if res, _ := r.Scroll(gfx.ScrollEvent{Target: testSideways, DeltaX: 10, DeltaY: 10}); res.Repaint || r.frame(0) {
		t.Fatal("requested a frame past the end")
	}
	r.SetScrollOffset(0, 0)
	r.Scroll(gfx.ScrollEvent{Target: testVertical, DeltaX: 120, DeltaY: 120})
	r.bounds.Width = 10000
	if !r.frame(20*time.Millisecond) || r.scrollX != 0 {
		t.Fatal("losing horizontal overflow must not stop the vertical movement")
	}
	r.bounds.Height = 10000
	if r.frame(time.Millisecond) {
		t.Fatal("frame requested after both ranges disappeared")
	}
	r.bounds = gfx.Rect{Width: 800, Height: 360}
	r.rest(t, 0, 0)
}

func TestWheelYieldsToPositioning(t *testing.T) {
	for name, position := range map[string]func(*View){
		"restore": func(v *View) { v.SetScrollOffset(v.ScrollOffset()) },
		"center":  func(v *View) { v.CenterLine(50) },
		"reveal":  func(v *View) { v.GoToLine(100) },
		"page":    func(v *View) { v.press(gfx.KeyPageDown, 0) },
		"replace": func(v *View) { v.ShowContent(Prepare([]byte(numberedLines(200)))) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newWheelRig(t)
			r.Scroll(gfx.ScrollEvent{Target: testVertical, DeltaX: 100, DeltaY: 120})
			position(r.View)
			if r.frame(time.Millisecond) {
				t.Fatal("positioning left a wheel frame pending")
			}
			r.rest(t, r.scrollX, r.scroll)
		})
	}
}

func TestWheelYieldsToDocAnchor(t *testing.T) {
	v, _ := setupSimpleDocView(t, numberedLines(200), []DocBlockCandidate{
		{StartLine: 5, EndLine: 6, ContentHash: 101, ShellKind: "line", Dialect: "godoc"},
	}, map[uint64]markdown.Document{101: makeTestMarkdownDoc("# Entry")}, map[uint64][]DocBlockAnchor{101: {{ID: "entry"}}})
	r := &wheelRig{View: v, bounds: v.area}
	r.canvas.SetClock(func() time.Duration { return r.now })
	r.frame(0)
	r.Scroll(gfx.ScrollEvent{Target: v.cfg.HitID, DeltaY: 300})
	if !v.JumpToDocAnchor("entry") {
		t.Fatal("anchor not found")
	}
	r.rest(t, 0, v.scroll)
}

func TestWheelYieldsToDrag(t *testing.T) {
	for _, id := range []gfx.ID{testVertical, testSideways, testMinimap, gfx.Item(1)} {
		r := newWheelRig(t)
		event := gfx.ScrollEvent{Target: id, DeltaX: 100, DeltaY: 120}
		r.Scroll(event)
		x, y := r.textLeft+10, float32(40)
		switch id {
		case testVertical:
			thumb, _ := r.verticalThumb()
			x, y = thumb.X, thumb.Y+2
		case testSideways:
			thumb, _ := r.horizontalThumb()
			x, y = thumb.X+2, thumb.Y
		case testMinimap:
			x, y = r.mm.rect.X+5, r.minimapLayout().sliderTop+2
		}
		if !pointer(r.View, gfx.PointerDown, id, x, y) {
			t.Fatalf("press on %v was not handled", id)
		}
		// Pressed thumbs animate their tint independently of wheel motion.
		px, py := r.ScrollOffset()
		r.frame(20 * time.Millisecond)
		if r.scrollX != px || r.scroll != py {
			t.Fatalf("press on %v did not stop the wheel", id)
		}
		before := r.scroll
		r.Scroll(event)
		if r.scroll != before+120 {
			t.Fatalf("wheel during drag on %v: %v -> %v", id, before, r.scroll)
		}
		pointer(r.View, gfx.PointerMove, id, x+20, y+20)
		pointer(r.View, gfx.PointerUp, id, x+20, y+20)
		r.frame(0) // start the thumb's release tint
		r.frame(gfx.DefaultMotion().Duration)
		r.rest(t, r.scrollX, r.scroll)
	}
}

func TestWheelMotionDoesNotAllocate(t *testing.T) {
	r := newWheelRig(t)
	r.hl.Close()
	cycle := func() {
		r.SetScrollOffset(0, 0)
		r.Scroll(gfx.ScrollEvent{Target: testMinimap, DeltaY: 80, DeltaX: 40})
		r.frame(16 * time.Millisecond)
		r.frame(125 * time.Millisecond)
	}
	cycle()
	if n := testing.AllocsPerRun(20, cycle); n != 0 {
		t.Fatalf("wheel and paints allocated %v times", n)
	}
}
