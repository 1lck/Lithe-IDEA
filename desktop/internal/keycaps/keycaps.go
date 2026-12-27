// Package keycaps writes a chord as a menu of this platform does. It is apart from package
// shortcuts, whose action catalog comes from Core.
package keycaps

import (
	"runtime"
	"strings"

	"github.com/vivaui/viva/keymap"
)

// Of is a chord as a menu writes it on this platform: "⌘⇧O" on macOS, "Ctrl+Shift+O" elsewhere.
func Of(c keymap.Chord) string {
	caps := c.Keycaps(nil)
	if runtime.GOOS == "darwin" {
		return strings.Join(caps, "")
	}
	return strings.Join(caps, "+")
}
