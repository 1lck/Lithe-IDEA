package workbench

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/sysinfo"
	"github.com/vivaui/viva/gfx"
)

const (
	// displayRateInterval is how often the display's rate is read again while the window
	// paints, for a change of the display's mode; displayRateMovedInterval is how soon after a
	// reading a moved window, which may be on another display, is read for again.
	displayRateInterval      = 10 * time.Second
	displayRateMovedInterval = time.Second
	displayRateTimeout       = 5 * time.Second
)

// displayRateReader reads the refresh rate of the display the window is on for the frame meter.
// The system is asked in the background, and the window repaints only when the rate changed.
type displayRateReader struct {
	// read is sysinfo.WindowRefreshRate and frame the native window's frame, unless a test sets
	// them; read is nil where the system does not say the rate.
	read  func(sysinfo.WindowFrame) (int, error)
	frame func() (gfx.Rect, bool)
	// busy says a reading runs; it is cleared off the window thread.
	busy   atomic.Bool
	readAt time.Time
	// moved says the window moved since the last reading, and failed that a failure was logged
	// since the last change of the rate.
	moved, failed bool
}

// newDisplayRateReader makes the reader of this system.
func newDisplayRateReader() displayRateReader {
	if !sysinfo.ReadsRefreshRate {
		return displayRateReader{}
	}
	return displayRateReader{read: sysinfo.WindowRefreshRate}
}

// sampleDisplayRate starts a background reading of the display's rate when the last one is old
// enough. Every paint calls it, as the log counts dropped frames against the rate whether or not
// the status bar shows the readout; a window that does not paint reads nothing.
func (a *App) sampleDisplayRate(now time.Time) {
	if a.sessions == nil {
		return
	}
	r := &a.sessions.display
	interval := displayRateInterval
	if r.moved {
		interval = displayRateMovedInterval
	}
	if r.read == nil || r.busy.Load() || (!r.readAt.IsZero() && now.Sub(r.readAt) < interval) {
		return
	}
	place := r.frame
	if place == nil {
		if a.window == nil {
			return
		}
		place = a.window.Frame
	}
	frame, ok := place()
	if !ok {
		return
	}
	r.readAt, r.moved = now, false
	r.busy.Store(true)
	read, known, failed := r.read, a.sessions.meter.display, r.failed
	a.background(nil, displayRateTimeout, func(context.Context) func(*App) {
		defer r.busy.Store(false)
		rate, err := read(sysinfo.WindowFrame{
			X: float64(frame.X), Y: float64(frame.Y), Width: float64(frame.Width), Height: float64(frame.Height),
		})
		if err != nil {
			if failed {
				return nil
			}
			return func(a *App) {
				r.failed = true
				a.backgroundFailed("display_refresh_rate", err)
			}
		}
		// Zero is a window that moved while it was looked for; the rate known stays.
		if rate <= 0 || rate == known {
			return nil
		}
		return func(a *App) {
			r.failed = false
			a.sessions.meter.display = rate
		}
	})
}
