package sysinfo

/*
#cgo LDFLAGS: -framework CoreGraphics

#include <CoreGraphics/CoreGraphics.h>

// lithe_refresh_rate reads the rate of the display that holds the point, in the global
// coordinates of CGDisplayBounds. It returns a CoreGraphics error, and leaves rate zero when no
// display holds the point or the display does not say its rate.
static int lithe_refresh_rate(double x, double y, double *rate) {
	*rate = 0;
	CGDirectDisplayID display;
	uint32_t count = 0;
	CGError result = CGGetDisplaysWithPoint(CGPointMake(x, y), 1, &display, &count);
	if (result != kCGErrorSuccess || count == 0) {
		return (int)result;
	}
	CGDisplayModeRef mode = CGDisplayCopyDisplayMode(display);
	if (mode != NULL) {
		*rate = CGDisplayModeGetRefreshRate(mode);
		CGDisplayModeRelease(mode);
	}
	if (*rate <= 0 && CGDisplayIsBuiltin(display)) {
		// The panels of Intel notebooks report zero and all run at 60 Hz.
		*rate = 60;
	}
	return 0;
}
*/
import "C"

import "fmt"

// ReadsRefreshRate says whether WindowRefreshRate can read the rate on this system.
const ReadsRefreshRate = true

// windowRefreshRate finds the display by the middle of the frame, whose coordinates are those of
// the system's display bounds.
func windowRefreshRate(frame WindowFrame) (int, error) {
	var rate C.double
	if code := C.lithe_refresh_rate(C.double(frame.X+frame.Width/2), C.double(frame.Y+frame.Height/2), &rate); code != 0 {
		return 0, fmt.Errorf("sysinfo: the display of the window cannot be read: CoreGraphics error %d", int(code))
	}
	return wholeHertz(float64(rate)), nil
}
