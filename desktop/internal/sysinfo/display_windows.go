package sysinfo

import (
	"errors"
	"math"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ReadsRefreshRate says whether WindowRefreshRate can read the rate on this system.
const ReadsRefreshRate = true

var (
	user32                 = windows.NewLazySystemDLL("user32.dll")
	findWindowEx           = user32.NewProc("FindWindowExW")
	getClientRect          = user32.NewProc("GetClientRect")
	clientToScreen         = user32.NewProc("ClientToScreen")
	getDPIForWindow        = user32.NewProc("GetDpiForWindow")
	monitorFromWindow      = user32.NewProc("MonitorFromWindow")
	getMonitorInfo         = user32.NewProc("GetMonitorInfoW")
	enumDisplaySettings    = user32.NewProc("EnumDisplaySettingsW")
	errDisplayModeNotFound = errors.New("sysinfo: the display mode of the window's monitor cannot be read")
)

const (
	monitorDefaultToNearest = 2
	// enumCurrentSettings asks EnumDisplaySettings for the mode the display runs in now.
	enumCurrentSettings = 0xFFFFFFFF
	// topLevelWindowLimit bounds the walk over the desktop's windows, which other processes
	// open and close while it runs.
	topLevelWindowLimit = 16384
)

// monitorInfoEx is MONITORINFOEXW.
type monitorInfoEx struct {
	size          uint32
	monitor, work windows.Rect
	flags         uint32
	device        [32]uint16
}

// displayMode is DEVMODEW with the display members of its unions.
type displayMode struct {
	deviceName                                                        [32]uint16
	specVersion, driverVersion, size, driverExtra                     uint16
	fields                                                            uint32
	display                                                           [4]uint32
	color, duplex, yResolution, ttOption, collate                     int16
	formName                                                          [32]uint16
	logPixels                                                         uint16
	bitsPerPixel, width, height, flags, frequency                     uint32
	icmMethod, icmIntent, mediaType, ditherType, reserved1, reserved2 uint32
	panningWidth, panningHeight                                       uint32
}

// windowRefreshRate finds this process's window by its frame and reads the mode of its monitor.
// The frame is in the window's own scale, so on displays of different scales it does not say by
// itself which display it is on; the window does.
func windowRefreshRate(frame WindowFrame) (int, error) {
	window := windowWithFrame(frame)
	if window == 0 {
		return 0, nil
	}
	monitor, _, _ := monitorFromWindow.Call(uintptr(window), monitorDefaultToNearest)
	info := monitorInfoEx{size: uint32(unsafe.Sizeof(monitorInfoEx{}))}
	if ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return 0, errDisplayModeNotFound
	}
	mode := displayMode{size: uint16(unsafe.Sizeof(displayMode{}))}
	if ok, _, _ := enumDisplaySettings.Call(uintptr(unsafe.Pointer(&info.device[0])), enumCurrentSettings, uintptr(unsafe.Pointer(&mode))); ok == 0 {
		return 0, errDisplayModeNotFound
	}
	return modeHertz(mode.frequency), nil
}

// modeHertz is the rate of a display mode's frequency. Zero and one stand for the hardware's
// default rate, which the mode does not name. Windows cuts the fraction off, so the 59.94, 119.88
// and 143.98 Hz of common displays read 59, 119 and 143; they are taken as the rate one above.
func modeHertz(frequency uint32) int {
	switch {
	case frequency <= 1:
		return 0
	case (frequency+1)%24 == 0, (frequency+1)%30 == 0, frequency == 74, frequency == 164:
		return int(frequency) + 1
	}
	return int(frequency)
}

// windowWithFrame is the visible top-level window of this process whose content area is at frame,
// or zero.
func windowWithFrame(frame WindowFrame) windows.HWND {
	pid := uint32(os.Getpid())
	previous := uintptr(0)
	for range topLevelWindowLimit {
		window, _, _ := findWindowEx.Call(0, previous, 0, 0)
		if window == 0 {
			return 0
		}
		previous = window
		var owner uint32
		if _, err := windows.GetWindowThreadProcessId(windows.HWND(window), &owner); err != nil || owner != pid {
			continue
		}
		if windows.IsWindowVisible(windows.HWND(window)) && contentAt(window, frame) {
			return windows.HWND(window)
		}
	}
	return 0
}

// contentAt says whether the content area of window is at frame, to within a pixel.
func contentAt(window uintptr, frame WindowFrame) bool {
	var client windows.Rect
	if ok, _, _ := getClientRect.Call(window, uintptr(unsafe.Pointer(&client))); ok == 0 {
		return false
	}
	var origin struct{ x, y int32 }
	if ok, _, _ := clientToScreen.Call(window, uintptr(unsafe.Pointer(&origin))); ok == 0 {
		return false
	}
	scale := 1.0
	if getDPIForWindow.Find() == nil {
		if dpi, _, _ := getDPIForWindow.Call(window); dpi > 0 {
			scale = float64(dpi) / 96
		}
	}
	near := func(pixels int32, logical float64) bool { return math.Abs(float64(pixels)-logical*scale) <= 1 }
	return near(origin.x, frame.X) && near(origin.y, frame.Y) &&
		near(client.Right-client.Left, frame.Width) && near(client.Bottom-client.Top, frame.Height)
}
