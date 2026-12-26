//go:build cgo

package nativeplugin

import (
	"bytes"
	"compress/flate"
	"fmt"
	"io"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// How long nothing has to happen in a hidden terminal before it sleeps. Tests
// shorten it.
var terminalSleepAfter = time.Minute

// terminalSleep lets a hidden terminal in which nothing happens do without a process,
// which is all of its memory but the packed log. It wakes when it is shown or its
// program prints something: a new process plays the log, while the desktop still has
// the last picture. The program behind the shell notices nothing of it.
type terminalSleep struct {
	timer   *time.Timer
	due     atomic.Bool // set by the timer
	parting bool        // the last question is on its way
	asleep  bool
	held    bool   // see touched
	text    []byte // packed: what Snapshot answers without a process
}

// stir says that something happened, and starts to wait for the next quiet time.
func (p *terminalProcess) stir() {
	s := &p.sleep
	s.parting = false
	s.due.Store(false)
	if !p.started || p.closing || p.closed || p.viewport.Visible {
		if s.timer != nil {
			s.timer.Stop()
		}
		return
	}
	if s.timer == nil {
		wake := p.wake
		s.timer = time.AfterFunc(terminalSleepAfter, func() {
			s.due.Store(true)
			wake()
		})
		return
	}
	s.timer.Reset(terminalSleepAfter)
}

// touched keeps track of what only the library knows and the log does not tell: a
// selection, or that the user scrolled up. Typing ends both.
func (p *terminalProcess) touched(moved, typed bool) {
	p.sleep.held = !typed && (moved || p.sleep.held)
}

// doze first asks for the text of the terminal, which may be wanted while it sleeps,
// and lets the process go once the answer is there and still nothing happened.
func (p *terminalProcess) doze(answer *processAnswer) {
	s := &p.sleep
	if s.held || p.log.cut || len(p.input) > 0 || len(p.events) > 0 {
		s.parting = false
		return
	}
	retains := p.Features()&TerminalRetainedText != 0
	if s.due.Swap(false) {
		s.parting = true
		parted := func(box *terminalInbox, answer processAnswer) { box.parted = &answer }
		if retains {
			p.link.expect(parted, procSnapshot, appendWords(nil, TerminalMaxTextBytes))
		} else {
			p.link.expect(parted, procSync)
		}
		return
	}
	if answer == nil || !s.parting {
		return
	}
	s.parting = false
	if retains {
		if answer.status != 0 || !terminalPlainText(string(answer.body)) {
			return
		}
		s.text = packTerminalBytes(answer.body)
	}
	p.drop()
	p.cells = nil
	s.asleep = true
}

func (p *terminalProcess) rouse() {
	if p.sleep.asleep {
		p.sleep.asleep = false
		p.forget()
		p.replace()
	}
}

// unpackTerminalText returns the end of a packed text, as Snapshot does.
func unpackTerminalText(packed []byte, limit int) (string, error) {
	text, err := io.ReadAll(flate.NewReader(bytes.NewReader(packed)))
	if err != nil {
		return "", fmt.Errorf("nativeplugin: terminal text: %w", err)
	}
	text = text[max(0, len(text)-limit):]
	for len(text) > 0 && !utf8.RuneStart(text[0]) {
		text = text[1:]
	}
	return string(text), nil
}
