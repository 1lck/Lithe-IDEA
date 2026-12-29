package fileclipboard

import "golang.org/x/sys/windows"

var clipboardSequence = windows.NewLazySystemDLL("user32.dll").NewProc("GetClipboardSequenceNumber")

// Revision identifies the system clipboard's current write without opening it.
func Revision() (uint64, bool) {
	value, _, _ := clipboardSequence.Call()
	// Windows returns zero when the calling process cannot access the window station.
	return uint64(value), value != 0
}
