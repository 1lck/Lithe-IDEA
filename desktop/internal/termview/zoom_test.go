package termview

import (
	"slices"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func newZoomTestView(t *testing.T, zoom func(int)) *View {
	return New(Config{HitID: gfx.Item(1), BarID: gfx.Item(2), Zoom: zoom})
}

func TestPrimaryWheelZoomsAndRespectsShiftAndOtherModifier(t *testing.T) {
	var deltas []int
	view := newZoomTestView(t, func(delta int) { deltas = append(deltas, delta) })

	// Discrete mouse wheel up enlarges; down shrinks.
	res, ok := view.Scroll(gfx.ScrollEvent{Target: view.cfg.HitID, Modifiers: keymap.Primary, DeltaY: -120})
	if !ok || !res.Handled || !res.Repaint {
		t.Fatalf("wheel up = %+v, %v", res, ok)
	}
	res, ok = view.Scroll(gfx.ScrollEvent{Target: view.cfg.HitID, Modifiers: keymap.Primary, DeltaY: 120})
	if !ok || !res.Handled || !res.Repaint {
		t.Fatalf("wheel down = %+v, %v", res, ok)
	}
	if !slices.Equal(deltas, []int{1, -1}) {
		t.Fatalf("discrete wheel deltas = %v, want [1 -1]", deltas)
	}

	// Precise trackpad scroll accumulates until reaching zoomTrackpadUnit.
	deltas = nil
	res, ok = view.Scroll(gfx.ScrollEvent{Target: view.cfg.HitID, Modifiers: keymap.Primary, DeltaY: -zoomTrackpadUnit / 2, Precise: true})
	if !ok || !res.Handled || res.Repaint || len(deltas) != 0 {
		t.Fatalf("half trackpad unit zoomed early: res=%+v ok=%v deltas=%v", res, ok, deltas)
	}
	res, ok = view.Scroll(gfx.ScrollEvent{Target: view.cfg.HitID, Modifiers: keymap.Primary, DeltaY: -zoomTrackpadUnit / 2, Precise: true})
	if !ok || !res.Handled || !res.Repaint || !slices.Equal(deltas, []int{1}) {
		t.Fatalf("full trackpad unit = res=%+v ok=%v deltas=%v, want [1]", res, ok, deltas)
	}

	for _, event := range []gfx.ScrollEvent{{Target: view.cfg.HitID, Modifiers: keymap.Primary | gfx.ModifierShift, DeltaY: -120}, {Target: view.cfg.HitID, DeltaY: -120}, {Target: view.cfg.BarID, Modifiers: keymap.Primary, DeltaY: -120}} {
		if _, ok := view.Scroll(event); ok {
			t.Fatal("unclaimed scroll not left to provider")
		}
	}
}
func TestTrackpadZoomAccumulatorIsPerView(t *testing.T) {
	var deltas []int
	first := newZoomTestView(t, func(delta int) { deltas = append(deltas, delta) })
	second := newZoomTestView(t, func(delta int) { deltas = append(deltas, delta) })
	half := gfx.ScrollEvent{Target: first.cfg.HitID, Modifiers: keymap.Primary, DeltaY: -zoomTrackpadUnit / 2, Precise: true}

	first.Scroll(half)
	half.Target = second.cfg.HitID
	second.Scroll(half)
	if len(deltas) != 0 {
		t.Fatalf("half a unit across two views zoomed: %v", deltas)
	}
	second.Scroll(half)
	if !slices.Equal(deltas, []int{1}) {
		t.Fatalf("second half unit on second view = %v, want [1]", deltas)
	}
}
