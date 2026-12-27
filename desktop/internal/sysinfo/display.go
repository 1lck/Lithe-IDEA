package sysinfo

import "math"

// WindowFrame is where a window of this process is on screen: its content area in logical
// pixels from the top-left corner of the primary display, y down.
type WindowFrame struct {
	X, Y, Width, Height float64
}

// WindowRefreshRate is the refresh rate, in whole hertz, that the system runs the display at
// which the window with the frame is on. It is zero when no display or window matches the frame,
// as while the window moves, or when the system does not say the rate. The rate has no upper
// limit. Where ReadsRefreshRate is false it returns errors.ErrUnsupported. It may be called from
// any goroutine, and is best kept off the window thread: a display driver can take its time.
func WindowRefreshRate(frame WindowFrame) (int, error) { return windowRefreshRate(frame) }

// wholeHertz rounds the rate a display reports, as 59.94 to 60; zero when it reports none.
func wholeHertz(rate float64) int {
	if !(rate >= 1) || math.IsInf(rate, 0) {
		return 0
	}
	return int(math.Round(rate))
}
