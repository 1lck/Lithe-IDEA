package termview

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/term"
)

// Paste sends text to the live shell as a paste, the way the clipboard is pasted:
// bracketed when the program asked for bracketed paste, so a shell inserts it at the
// prompt without running it. It reports whether the shell took it.
func (v *View) Paste(text string) bool {
	if !v.live() || text == "" {
		return false
	}
	return v.sendPaste(text)
}

// sendPaste encodes text as a paste and sends it to the shell. A bracketed paste
// with a line break starts a multiline edit so a later click can move the shell's
// cursor across those lines.
func (v *View) sendPaste(text string) bool {
	bracketed := v.screen.Modes().BracketedPaste
	if bracketed && strings.ContainsAny(text, "\r\n") {
		v.screen.BeginMultilineInput()
	}
	return v.sendInput(term.EncodePaste(text, bracketed))
}
