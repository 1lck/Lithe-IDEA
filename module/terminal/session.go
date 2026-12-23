package main

import (
	"bytes"
	"encoding/json"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"lithe.local/mottyterminal/internal/term"
)

// LitheTerminalStreamV1 statuses and pump bits. The native bridge checks the
// wire values against the desktop header.
const (
	ok      = 0
	later   = 1
	eof     = 2
	invalid = -1
	gone    = -2
	failed  = -4

	readable = 1
	writable = 2
	tick     = 4
	maxText  = 256 << 10

	readSize  = 32 << 10
	parseSize = 4 << 10 // check time and reply pressure between parser calls
)

type stream interface {
	read([]byte) (int, int)
	write([]byte) (int, int)
	resize(cols, rows, widthPX, heightPX int) int
	wake()
	emit(string)
}

// grid is the size the program was told, with its cells in device pixels.
type grid struct{ cols, rows, cellW, cellH int }

type viewport struct {
	width, height, widthPX, heightPX int
	visible, focused                 bool
	originX, originY                 float32
}

// One instance per owner. All operations, including Motty's synchronous
// reply callback, are serialized by the desktop UI thread.
type session struct {
	host   stream
	screen *term.Terminal
	view   viewport
	grid   grid
	look   look // what the host configured, or the defaults
	flow   flow
	frame  paintFrame
	blink  cursorBlink

	configured                      bool
	started, closing, ended, broken bool
	pending                         []byte
	blocked, reading, dirty         bool
	buf, unread                     []byte

	selection        terminalSelection
	hoverLink        term.Link
	hoverLinkValid   bool
	mouseButton      term.MouseEventButton
	mousePos         term.Position
	mousePosValid    bool
	mouseReport      []byte
	wheelY, wheelX   float32
	bar              scrollbarState
	pointerOnSurface bool
	composing        int // the cells of an input method's composition over the cursor
}

func matchesSelection(data []byte) bool {
	var choice struct{ Provider, Variant, Session, Surface string }
	return len(data) <= maxText && utf8.Valid(data) && json.Unmarshal(data, &choice) == nil &&
		choice.Provider == "dev.lithe.terminal.motty" && choice.Variant == "canvas" &&
		choice.Session == "stream" && choice.Surface == "canvas"
}

func newSession(host stream) *session {
	s := &session{host: host, look: defaultLook()}
	s.screen = term.New(80, 24, s.look.scrollback)
	s.applyLook()
	return s
}

// configure takes the look the user chose in the desktop, before the first
// viewport and whenever it changes. A new cell size reflows the grid here, as
// the host does not repeat a viewport that did not change.
func (s *session) configure(config []byte) int {
	if s.closing {
		return gone
	}
	next, token, valid := parseLook(config)
	if !valid {
		return invalid
	}
	// A theme or option change cannot establish or replace shell identity.
	if !s.started && !s.configured {
		s.screen.SetPromptToken(token)
	}
	s.configured = true
	s.look = next
	s.applyLook()
	s.frame, s.flow.valid = paintFrame{}, false
	if s.view.width > 0 {
		if rc := s.fit(s.view); rc != ok {
			return rc
		}
	}
	s.invalidate()
	if s.dirty && len(s.pending) > 0 {
		s.host.wake() // for the pump alone, as nothing is painted
	}
	return ok
}

func (s *session) applyLook() {
	s.screen.SetScrollbackLimit(s.look.scrollback)
	s.selection.trim(s.screen)
	s.screen.SetDefaultCursor(s.look.shape)
	// A program that asked to hear about the background gets its answer through
	// the reply queue, so not until the next pump.
	s.screen.SetDefaultColors(rgb(s.look.foreground[:3]), rgb(s.look.solid[:3]))
}

// fit gives the grid the cells that fit into the panel inside its margins.
func (s *session) fit(v viewport) int {
	cols := min(1000, max(2, int((float32(v.width)-2*padX)/s.look.cellW)))
	rows := min(500, max(1, int((float32(v.height)-2*padY)/s.look.cellH)))
	cellW := max(1, int(s.look.cellW*float32(v.widthPX)/float32(v.width)+0.5))
	cellH := max(1, int(s.look.cellH*float32(v.heightPX)/float32(v.height)+0.5))
	if next := (grid{cols, rows, cellW, cellH}); next != s.grid {
		if rc := s.host.resize(cols, rows, cols*cellW, rows*cellH); rc != ok {
			return rc
		}
		s.screen.Resize(cols, rows)
		s.screen.SetCellPixels(cellW, cellH)
		s.grid = next
	}
	return ok
}

func (s *session) viewport(v viewport) int {
	if s.closing {
		return gone
	}
	if v.width == 0 || v.height == 0 || v.widthPX == 0 || v.heightPX == 0 {
		if v.visible {
			return invalid
		}
		// Keep the last good grid during a hidden layout pass.
		s.view.visible, s.view.focused = false, false
		s.bar.dragging = false
		s.pointerOnSurface = false
		return ok
	}
	if rc := s.fit(v); rc != ok {
		return rc
	}
	s.view = v
	if v.visible && s.dirty {
		s.invalidate()
	}
	return ok
}

// Hidden sessions keep consuming the stream, but need just one redraw on show.
func (s *session) invalidate() {
	s.dirty = !s.view.visible
	if !s.dirty && !s.closing {
		s.host.wake()
	}
}

func (s *session) prefill(text []byte) int {
	if s.started || s.closing {
		return gone
	}
	if len(text) > maxText || !utf8.Valid(text) {
		return invalid
	}
	// Validate the entire span before changing the screen. In particular
	// UTF-8 C1 controls are active VT introducers too, not printable text.
	for _, r := range string(text) {
		if unicode.IsControl(r) && r != '\t' && r != '\r' && r != '\n' {
			return invalid
		}
	}
	if len(text) > 0 {
		// As in desktop/termview, restore complete lines on the pristine
		// screen. There is no reply sink or stream input path until start.
		lines := bytes.ReplaceAll(text, []byte("\r\n"), []byte("\n"))
		lines = bytes.ReplaceAll(lines, []byte("\n"), []byte("\r\n"))
		s.screen.Write(append(lines, '\r', '\n'))
	}
	return ok
}

func (s *session) snapshot(dst []byte) (int, int) {
	if !s.started {
		return 0, gone
	}
	if len(dst) == 0 || len(dst) > maxText {
		return 0, invalid
	}
	text := s.screen.AppendRetainedText(nil)
	if len(text) > len(dst) {
		text = text[len(text)-len(dst):]
		for len(text) > 0 && !utf8.RuneStart(text[0]) {
			text = text[1:]
		}
	}
	return copy(dst, text), ok
}

// compose follows an input method, whose composition covers the cursor.
func (s *session) compose(text string) {
	cells := 0
	for _, r := range text {
		cells += term.Width(r)
	}
	if s.composing != cells {
		s.composing = cells
		s.invalidate()
	}
}

func (s *session) clear() int {
	if !s.started || s.closing {
		return gone
	}
	// ClearScreen preserves the current prompt. The native Clear operation
	// must not expose that line (or the alternate buffer) in a snapshot.
	s.screen.Reset()
	s.screen.ClearScrollback()
	s.selection.clear()
	s.hoverLinkValid, s.hoverLink = false, term.Link{}
	s.bar.dragging = false
	s.invalidate()
	return ok
}

func (s *session) start(plan []byte) int {
	if s.started || s.closing || string(plan) != "{}" {
		return invalid
	}
	s.started = true
	s.screen.SetReply(func(p []byte) {
		// Motty reuses its reply scratch space on the next escape sequence.
		if len(p) > maxText-len(s.pending) {
			s.broken = true
			return
		}
		s.pending = append(s.pending, p...)
	})
	s.host.emit(`{"event":"ready"}`)
	return ok
}

func (s *session) beginClose() int {
	if s.closing {
		return gone
	}
	s.closing = true
	s.screen.SetReply(nil)
	s.pending = nil
	s.blocked = false
	return ok
}

func (s *session) stop() {
	s.screen.SetPromptToken("")
	s.screen.SetReply(nil)
	s.screen.WaitImages()
	s.host = nil
	s.pending = nil
	s.closing = true
}

func (s *session) canInput() bool {
	return s.started && !s.closing && !s.ended && !s.broken && s.view.visible
}

func (s *session) key(event gfx.KeyEvent) bool {
	if !s.canInput() {
		return false
	}
	data := term.EncodeKeyEventWithModifyOtherKeys(event, s.screen.KeyboardFlags(),
		s.screen.ModifyOtherKeys(), s.screen.Modes().AppCursorKeys, term.DeleteByte)
	return len(data) != 0 && s.input(data)
}

func (s *session) input(data []byte) bool {
	if !s.canInput() || len(data) > maxText-len(s.pending) {
		return false
	}
	moved := s.selection.clear()
	if s.screen.ScrollToBottom() {
		moved = true
	}
	s.pending = append(s.pending, data...)
	s.flush()
	if moved && !s.broken {
		s.invalidate()
	}
	return !s.broken
}

// Both a short OK and Later leave the suffix pending until the next
// Writable. Input and Motty replies share one FIFO across that boundary.
func (s *session) flush() {
	if s.blocked || s.broken || s.closing || len(s.pending) == 0 {
		return
	}
	n, rc := s.host.write(s.pending)
	if rc == later && n == 0 {
		s.blocked = true
		return
	}
	if rc != ok || n <= 0 || n > len(s.pending) {
		s.broken = true
		return
	}
	if n == len(s.pending) {
		s.pending = s.pending[:0]
		return
	}
	s.pending = s.pending[n:]
	s.blocked = true
}

func (s *session) pump(events, budgetUS uint32) int {
	if budgetUS == 0 || events == 0 || events & ^uint32(readable|writable|tick) != 0 {
		return invalid
	}
	if !s.started {
		if s.closing {
			return ok
		}
		return gone
	}
	deadline := time.Now().Add(time.Duration(budgetUS) * time.Microsecond)
	if events&writable != 0 {
		s.blocked = false
	}
	changed := s.screen.ApplyImages()
	readProgress, resume := false, false
	defer func() {
		// The host invalidates on a positive read, not on readiness. A
		// buffered suffix, image completion or EOF can change the screen
		// without any such read. Merge that wake with a budget continuation.
		if changed && !s.view.visible {
			s.dirty = true
		}
		if resume || (changed && !readProgress && s.view.visible && !s.closing) {
			s.host.wake()
		}
	}()
	s.flush()
	if s.broken {
		return failed
	}
	s.reading = s.reading || events&readable != 0
	if !s.reading || s.ended {
		return ok
	}
	if s.buf == nil {
		s.buf = make([]byte, readSize)
	}
	for turn := 0; ; turn++ {
		// Keep room for expanding queries even when writes are blocked.
		// The pending read edge survives until Writable frees that room.
		if len(s.pending) >= maxText/2 {
			return ok
		}
		if turn == 64 || (turn > 0 && time.Now().After(deadline)) {
			resume = true // a Tick suffices, including during hidden drain
			return ok
		}
		if len(s.unread) == 0 {
			n, rc := s.host.read(s.buf)
			switch {
			case rc == later && n == 0:
				s.reading = false
				return ok
			case rc == eof && n == 0:
				s.reading, s.ended = false, true
				changed = true // hide the cursor even on a separate EOF
				s.host.emit(`{"event":"drained"}`)
				return ok
			case rc != ok || n <= 0 || n > len(s.buf):
				return failed
			}
			readProgress = true
			s.unread = s.buf[:n]
		}
		// Amortize host reads without feeding an unbounded burst of replies
		// into one synchronous Write. Never overwrite an unparsed suffix.
		n := min(len(s.unread), parseSize)
		s.screen.Write(s.unread[:n])
		s.selection.trim(s.screen)
		s.unread = s.unread[n:]
		changed = true
		s.flush()
		if s.broken {
			return failed
		}
	}
}
