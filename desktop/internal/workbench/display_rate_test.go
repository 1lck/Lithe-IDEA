package workbench

import (
	"errors"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/sysinfo"
	"github.com/vivaui/viva/gfx"
)

// TestStatusBarFrameReadoutFollowsTheDisplay checks that the readout shows the rate the system
// reports for the display the window is on, however high, that it is read again after the window
// moved to another display but not on every paint, and that a rate that cannot be told keeps the
// one known.
func TestStatusBarFrameReadoutFollowsTheDisplay(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	type answer struct {
		rate int
		err  error
	}
	frame := gfx.Rect{X: 10, Y: 20, Width: 1280, Height: 800}
	answers, asked := make(chan answer, 1), make(chan sysinfo.WindowFrame, 8)
	reader := &h.app.sessions.display
	reader.frame = func() (gfx.Rect, bool) { return frame, true }
	reader.read = func(at sysinfo.WindowFrame) (int, error) {
		asked <- at
		next := <-answers
		return next.rate, next.err
	}
	advance := func(d time.Duration) {
		t.Helper()
		if err := h.driver.Advance(d); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	shows := func(want string) {
		t.Helper()
		h.await("the readout "+want, func() bool { return h.app.chromeStatusText(catalogIndex[itemFPS]) == want && h.shows(want) })
	}

	answers <- answer{rate: 360}
	h.open(t.TempDir())
	shows("360")
	if at := <-asked; at != (sysinfo.WindowFrame{X: 10, Y: 20, Width: 1280, Height: 800}) {
		t.Fatalf("the rate was asked for the frame %+v", at)
	}

	for range 3 {
		advance(displayRateInterval / 5)
	}
	if len(asked) != 0 {
		t.Fatal("a window at rest read the rate again before the interval passed")
	}

	frame.X = 3000
	h.config.OnFrameChange(frame)
	answers <- answer{rate: 60}
	advance(displayRateMovedInterval)
	shows("60")
	if at := <-asked; at.X != 3000 {
		t.Fatalf("the rate after the move was asked for %+v", at)
	}

	for _, unknown := range []answer{{rate: 0}, {err: errors.New("no display")}} {
		answers <- unknown
		advance(displayRateInterval)
		<-asked
		h.app.wait()
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		shows("60")
	}
}
