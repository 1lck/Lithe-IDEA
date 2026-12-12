package termview

import (
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func newZoomTestView(t *testing.T, zoom func(int)) (*View, *fakeShell) {
	t.Helper()
	fake := &fakeShell{}
	view := New(Config{
		HitID: gfx.Item(1),
		BarID: gfx.Item(2),
		Shell: "tool",
		Args:  []string{},
		Zoom:  zoom,
		start: func(localshell.Config) (shell, error) { return fake, nil },
	})
	t.Cleanup(func() { view.Close() })
	var canvas gfx.Canvas
	canvas.SetCellMeasurer(func(size float32, _ gfx.MonoFace) (float32, float32) { return size / 2, size + 3 })
	view.Paint(&canvas, fontTestArea, fontTestLook)
	view.screen.Write([]byte(strings.Repeat("line\r\n", 60)))
	view.screen.ScrollToBottom()
	return view, fake
}

func TestPrimaryWheelZoomsAndRespectsShiftAndOtherModifier(t *testing.T) {
	var deltas []int
	view, _ := newZoomTestView(t, func(delta int) { deltas = append(deltas, delta) })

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

	// Primary+Shift scrolls history instead of zooming.
	deltas = nil
	before := view.screen.ViewOffset()
	res, ok = view.Scroll(gfx.ScrollEvent{Target: view.cfg.HitID, Modifiers: keymap.Primary | gfx.ModifierShift, DeltaY: -120})
	if !ok || !res.Handled || len(deltas) != 0 || view.screen.ViewOffset() <= before {
		t.Fatalf("primary+Shift wheel: res=%+v ok=%v deltas=%v offset %d->%d", res, ok, deltas, before, view.screen.ViewOffset())
	}

	// The non-primary modifier (Ctrl on macOS, Meta elsewhere) does not zoom.
	other := gfx.ModifierMeta
	if keymap.Primary == gfx.ModifierMeta {
		other = gfx.ModifierControl
	}
	view.screen.ScrollToBottom()
	before = view.screen.ViewOffset()
	res, ok = view.Scroll(gfx.ScrollEvent{Target: view.cfg.HitID, Modifiers: other, DeltaY: -120})
	if !ok || !res.Handled || len(deltas) != 0 || view.screen.ViewOffset() <= before {
		t.Fatalf("other-modifier wheel: res=%+v ok=%v deltas=%v offset %d->%d", res, ok, deltas, before, view.screen.ViewOffset())
	}

	// Scrolling on the scrollbar never triggers font zoom.
	view.screen.ScrollToBottom()
	before = view.screen.ViewOffset()
	res, ok = view.Scroll(gfx.ScrollEvent{Target: view.cfg.BarID, Modifiers: keymap.Primary, DeltaY: -120})
	if !ok || !res.Handled || len(deltas) != 0 || view.screen.ViewOffset() <= before {
		t.Fatalf("scrollbar wheel: res=%+v ok=%v deltas=%v offset %d->%d", res, ok, deltas, before, view.screen.ViewOffset())
	}

	// Without a Zoom callback, Primary+wheel falls back to normal scrolling.
	plain, _ := newZoomTestView(t, nil)
	before = plain.screen.ViewOffset()
	res, ok = plain.Scroll(gfx.ScrollEvent{Target: plain.cfg.HitID, Modifiers: keymap.Primary, DeltaY: -120})
	if !ok || !res.Handled || plain.screen.ViewOffset() <= before {
		t.Fatalf("nil Zoom callback wheel: res=%+v ok=%v offset %d->%d", res, ok, before, plain.screen.ViewOffset())
	}
}

func TestPrimaryWheelForwardsToMouseReportingProgram(t *testing.T) {
	var deltas []int
	view, fake := newZoomTestView(t, func(delta int) { deltas = append(deltas, delta) })
	// Enable button-event SGR mouse reporting as vim/tmux do.
	view.screen.Write([]byte("\x1b[?1002h\x1b[?1006h"))

	res, ok := view.Scroll(gfx.ScrollEvent{
		Target:    view.cfg.HitID,
		Modifiers: keymap.Primary,
		X:         view.layout.left + view.cellW,
		Y:         view.layout.top + view.rowH,
		DeltaY:    -view.rowH,
		Precise:   true,
	})
	if !ok || !res.Handled {
		t.Fatalf("mouse-reported primary+wheel = %+v, %v", res, ok)
	}
	if len(deltas) != 0 {
		t.Fatalf("mouse-reported wheel zoomed with deltas %v", deltas)
	}
	if got := string(fake.input); !strings.HasPrefix(got, "\x1b[<") {
		t.Fatalf("expected SGR mouse report sent to shell, got %q", got)
	}
}

func TestTrackpadZoomAccumulatorIsPerView(t *testing.T) {
	var deltas []int
	first, _ := newZoomTestView(t, func(delta int) { deltas = append(deltas, delta) })
	second, _ := newZoomTestView(t, func(delta int) { deltas = append(deltas, delta) })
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
