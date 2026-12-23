package termview

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// SendLine is an explicit workbench command, not a synthetic key event.
func (v *View) SendLine(text string) bool {
	v.ensureStarted()
	return v.sendInput(text + "\r")
}

func (v *View) sendInput(text string) bool {
	if !v.live() || text == "" {
		return false
	}
	if len(text) <= maxQueuedInput && v.stream.send([]byte(text)) {
		return true
	}
	v.failed(Failure{Event: eventInputFailed, Stage: stageSend, Err: errInputBacklog})
	return false
}

// Paste is for host-originated plain text (e.g. a dropped, quoted path).
// V1 has no paste action. Never forward control sequences or line breaks
// as unbracketed keystrokes; native editing/paste belongs to the provider.
func (v *View) Paste(text string) bool {
	if len(text) > maxQueuedInput || !utf8.ValidString(text) || strings.IndexFunc(text, unicode.IsControl) >= 0 {
		return false
	}
	return v.sendInput(text)
}

func (v *View) PasteClipboard() {
	if !v.live() {
		return
	}
	text, err := v.cfg.Clipboard()
	if err != nil || text == "" {
		if v.cfg.PasteImage != nil {
			v.cfg.PasteImage()
		}
		return
	}
	v.Paste(text)
}
