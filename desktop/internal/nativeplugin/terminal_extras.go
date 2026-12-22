package nativeplugin

import (
	"errors"
	"runtime"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

// TerminalFeatures excludes session bits: those are fixed by the selection.
type TerminalFeatures uint32

const (
	TerminalFind TerminalFeatures = 1 << (iota + 2)
	TerminalCopy
	TerminalClear
	TerminalRetainedText
	TerminalInteractive
	TerminalHiddenStart

	terminalKnownFeatures = TerminalFind | TerminalCopy | TerminalClear | TerminalRetainedText | TerminalInteractive | TerminalHiddenStart
	TerminalMaxTextBytes  = 256 << 10
)

var ErrTerminalFeature = errors.New("nativeplugin: terminal feature unavailable")

// Features reports usable capabilities, not the plugin's claims. During
// draining only a final snapshot of an already started session is available.
func (t *Terminal) Features() TerminalFeatures {
	if t.enter() != nil {
		return 0
	}
	defer t.mu.Unlock()
	return t.featuresLocked()
}

func (t *Terminal) featuresLocked() TerminalFeatures {
	features := TerminalFeatures(t.plugin.features) & t.allowed
	if t.closing {
		if !t.callbacks.started.Load() {
			return 0
		}
		return features & TerminalRetainedText
	}
	return features
}

// Like enter, success leaves the lock held through the native call. The
// display-only prefill is the sole operation allowed before Start.
func (t *Terminal) enterExtra(feature TerminalFeatures, prefill bool) error {
	if err := t.enter(); err != nil {
		return err
	}
	if t.callbacks.started.Load() == prefill || t.closing && (prefill || feature != TerminalRetainedText) {
		t.mu.Unlock()
		return errTerminalState
	}
	if t.featuresLocked()&feature == 0 {
		t.mu.Unlock()
		return ErrTerminalFeature
	}
	return nil
}

// Find presents the provider's search UI. The legacy presentation hook has
// its own status space and is never retried via the extras table.
func (t *Terminal) Find() error {
	if err := t.enterExtra(TerminalFind, false); err != nil {
		return err
	}
	defer t.mu.Unlock()
	err := terminalCall("find", t.extras.find, t.slot.InstancePointer())
	if err == nil {
		t.invalidate()
	} else if t.module.find != 0 {
		return &TerminalCallError{Operation: "find", Status: TerminalFailed}
	}
	return err
}

func (t *Terminal) Clear() error {
	if err := t.enterExtra(TerminalClear, false); err != nil {
		return err
	}
	defer t.mu.Unlock()
	if err := terminalCall("clear", t.extras.clear, t.slot.InstancePointer()); err != nil {
		return err
	}
	t.invalidate()
	return nil
}

// Copy returns selection text. Only the host may decide to use a clipboard.
func (t *Terminal) Copy(limit int) (string, error) {
	if err := t.enterExtra(TerminalCopy, false); err != nil {
		return "", err
	}
	defer t.mu.Unlock()
	return terminalText("copy", t.extras.copy, t.slot.InstancePointer(), limit)
}

// Snapshot takes a plain-text tail. The caller supplies the current byte
// budget (including any close override); zero disables capture without a call.
func (t *Terminal) Snapshot(limit int) (string, error) {
	if err := t.enterExtra(TerminalRetainedText, false); err != nil {
		return "", err
	}
	defer t.mu.Unlock()
	if limit == 0 {
		return "", nil
	}
	return terminalText("snapshot", t.extras.snapshot, t.slot.InstancePointer(), limit)
}

func terminalText(op string, fn, instance uintptr, limit int) (string, error) {
	if limit <= 0 || limit > TerminalMaxTextBytes {
		return "", errors.New("nativeplugin: invalid terminal text budget")
	}
	buf := make([]byte, limit)
	var n uint32
	var pins runtime.Pinner
	defer pins.Unpin()
	pins.Pin(&buf[0])
	pins.Pin(&n)
	if err := terminalCall(op, fn, instance, uintptr(unsafe.Pointer(&buf[0])), uintptr(limit), uintptr(unsafe.Pointer(&n))); err != nil {
		return "", err
	}
	if n > uint32(limit) {
		return "", errors.New("nativeplugin: terminal text exceeds budget")
	}
	text := string(buf[:n])
	if !terminalPlainText(text) {
		return "", errors.New("nativeplugin: invalid terminal text")
	}
	return text, nil
}

func terminalPlainText(text string) bool {
	if !utf8.ValidString(text) {
		return false
	}
	for _, r := range text {
		if unicode.IsControl(r) && r != '\t' && r != '\r' && r != '\n' {
			return false
		}
	}
	return true
}

// Prefill restores display text only. Stream I/O is still gated by Start;
// this operation never falls back to a write, paste or launch parameter.
func (t *Terminal) Prefill(text string) error {
	if err := t.enterExtra(TerminalRetainedText, true); err != nil {
		return err
	}
	defer t.mu.Unlock()
	if len(text) > TerminalMaxTextBytes || !terminalPlainText(text) {
		return errors.New("nativeplugin: invalid terminal prefill")
	}
	if text == "" {
		return nil
	}
	data := []byte(text)
	var pins runtime.Pinner
	defer pins.Unpin()
	pins.Pin(&data[0])
	if err := terminalCall("prefill", t.extras.prefill, t.slot.InstancePointer(), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data))); err != nil {
		return err
	}
	t.invalidate()
	return nil
}
