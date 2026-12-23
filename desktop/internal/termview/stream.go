package termview

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
)

const (
	maxQueuedInput = 4 << 20
	maxOutputBatch = 8 << 20
	pumpBudgetUS   = 2000
	drainTimeout   = 5 * time.Second
)

// endpoint belongs to exactly one provider and one process. Stream methods
// are UI-only; worker callbacks touch only ctx, notify, events and signals.
type endpoint struct {
	ctx                             context.Context
	cancel                          context.CancelFunc
	stopNotify                      func() bool
	notify                          func()
	signals                         atomic.Uint32
	events                          chan json.RawMessage
	program                         Program
	process                         Stream
	cols, rows                      int
	input, output                   []byte
	blocked, finished, eof, retired bool
	progress                        int
	fault                           error
	drainTimer                      *time.Timer
}

func newEndpoint(ctx context.Context, notify func()) *endpoint {
	ctx, cancel := context.WithCancel(ctx)
	return &endpoint{ctx: ctx, cancel: cancel, notify: notify, events: make(chan json.RawMessage, 8), cols: 80, rows: 24}
}

const (
	transportWake uint32 = 1 << (iota + 8)
	eventWake
	drainExpired
)

func (s *endpoint) signal(bits uint32) {
	if s.ctx.Err() == nil && s.signals.Or(bits) == 0 && s.notify != nil {
		s.notify()
	}
}

func (s *endpoint) wake()  { s.signal(nativeplugin.TerminalTick) }
func (s *endpoint) ready() { s.signal(transportWake) }
func (s *endpoint) emit(data json.RawMessage) nativeplugin.TerminalStatus {
	if s.ctx.Err() != nil {
		return nativeplugin.TerminalGone
	}
	// nativeplugin validates and copies before invoking Emit. No event can
	// confirm a launch, initiate input or acquire clipboard access here.
	select {
	case s.events <- data:
		s.signal(eventWake)
		return nativeplugin.TerminalOK
	default:
		return nativeplugin.TerminalLater
	}
}

func (s *endpoint) resize(cols, rows, w, h uint32) nativeplugin.TerminalStatus {
	if s.retired || s.ctx.Err() != nil {
		return nativeplugin.TerminalGone
	}
	// ConPTY uses signed 16-bit dimensions. Do not wrap untrusted sizes.
	if cols == 0 || rows == 0 || cols > 32767 || rows > 32767 || w == 0 || h == 0 {
		return nativeplugin.TerminalInvalid
	}
	if int(cols) != s.cols || int(rows) != s.rows {
		s.cols, s.rows = int(cols), int(rows)
		if s.process != nil && !s.finished {
			s.process.Resize(s.cols, s.rows)
		}
	}
	return nativeplugin.TerminalOK
}

// Never drain another batch on top of a suffix. The transport remains the
// high-water mark and backpressures its reader while the plugin catches up.
func (s *endpoint) fill() {
	if s.process == nil || len(s.output) != 0 || s.eof || s.fault != nil {
		return
	}
	s.output = s.process.Drain(nil)
	if len(s.output) > maxOutputBatch {
		s.output = nil
		s.fault = errors.New("termview: transport output overflow")
	}
}

func (s *endpoint) read(dst []byte) (int, nativeplugin.TerminalStatus) {
	if s.retired || s.ctx.Err() != nil {
		return 0, nativeplugin.TerminalGone
	}
	if len(dst) == 0 {
		return 0, nativeplugin.TerminalInvalid
	}
	s.fill()
	if s.fault != nil {
		return 0, nativeplugin.TerminalFailed
	}
	if len(s.output) > 0 {
		n := copy(dst, s.output)
		s.output = s.output[n:]
		s.progress += n
		if len(s.output) == 0 {
			s.output = nil
		}
		return n, nativeplugin.TerminalOK
	}
	if s.finished {
		s.eof = true
		return 0, nativeplugin.TerminalEOF
	}
	return 0, nativeplugin.TerminalLater
}

// Before the real launch completes, input and device replies share a bounded
// FIFO. After attachment the transport is the queue. A refused native write
// consumes nothing; the provider retains its suffix until Writable.
func (s *endpoint) write(src []byte) (int, nativeplugin.TerminalStatus) {
	if s.retired || s.ctx.Err() != nil || s.finished {
		return 0, nativeplugin.TerminalGone
	}
	if len(src) == 0 {
		return 0, nativeplugin.TerminalInvalid
	}
	if s.process == nil {
		n := min(len(src), maxQueuedInput-len(s.input))
		if n > 0 {
			s.input = append(s.input, src[:n]...)
			if n < len(src) {
				s.blocked = true
			}
			return n, nativeplugin.TerminalOK
		}
	} else if len(s.input) == 0 && s.process.Write(src) {
		return len(src), nativeplugin.TerminalOK
	}
	s.blocked = true
	return 0, nativeplugin.TerminalLater
}

func (s *endpoint) send(data []byte) bool {
	if s.blocked || len(data) > maxQueuedInput-len(s.input) {
		return false
	}
	n, status := s.write(data)
	if status != nativeplugin.TerminalOK {
		s.blocked = false
		return false
	}
	return n == len(data)
}

func (s *endpoint) attach(p Stream, cols, rows int) {
	s.process = p
	if s.cols != cols || s.rows != rows {
		p.Resize(s.cols, s.rows)
	}
}

// Arm a single deadline only for an exited process whose provider has not
// consumed EOF. No timer or repeated pump is needed on an idle connection.
func (s *endpoint) prepare(bits uint32) uint32 {
	flags := bits & (nativeplugin.TerminalTick | nativeplugin.TerminalReadable)
	if s.process == nil || s.eof {
		return flags
	}
	if bits&drainExpired != 0 {
		s.fault = errors.New("termview: native terminal did not drain output")
		return 0
	}
	// Delivery of an unrelated event is not readiness. A provider wake,
	// however, can resume a previous partial read even if the process has
	// not produced a second output edge.
	if bits&(transportWake|nativeplugin.TerminalTick|nativeplugin.TerminalReadable) == 0 {
		return flags
	}
	if !s.finished {
		select {
		case <-s.process.Done():
			s.finished = true
			s.drainTimer = time.AfterFunc(drainTimeout, func() { s.signal(drainExpired) })
		default:
		}
	}
	if source, ok := s.process.(interface{ StreamError() error }); ok && !s.finished {
		if err := source.StreamError(); err != nil {
			s.fault = err
			return 0
		}
	}
	if bits&transportWake != 0 || s.finished {
		s.fill()
	}
	if len(s.output) > 0 || s.finished {
		flags |= nativeplugin.TerminalReadable
	}
	if bits&transportWake != 0 && !s.finished {
		if len(s.input) > 0 && s.process.Write(s.input) {
			s.input = nil
		}
		if len(s.input) == 0 && s.blocked {
			flags |= nativeplugin.TerminalWritable
			s.blocked = false
		}
	}
	return flags
}

// Pump advances at most one native turn. Read progress may leave more bytes
// even without another transport edge. No progress waits for a provider wake.
func (v *View) Pump() bool {
	if v.pendingClose != nil {
		v.retryClose()
	}
	if v.closed {
		return false
	}
	if s := v.stream; s != nil && s.ctx.Err() != nil {
		v.fail(s.ctx.Err())
		return true
	}
	changed := v.settle()
	s := v.stream
	if s == nil || !v.running {
		return changed
	}
	if err := s.ctx.Err(); err != nil {
		v.fail(err)
		return true
	}
	bits := s.signals.Swap(0)
	// Older remote endpoints wake the window directly. Harvest a bounded
	// batch on that wake, without calling a native pump on an idle connection.
	if v.cfg.Open != nil && v.cfg.OpenStream == nil || v.cfg.Notify == nil {
		bits |= transportWake
	}
	if bits == 0 {
		return changed
	}
	flags := s.prepare(bits)
	s.progress = 0
	if flags != 0 && s.fault == nil {
		err := v.native.Pump(flags, pumpBudgetUS)
		if restarted, ok := errors.AsType[*nativeplugin.TerminalRestartedError](err); ok {
			v.report("terminal_provider_restart", restarted)
			err = nil
		}
		var call *nativeplugin.TerminalCallError
		if err != nil && !(errors.As(err, &call) && (call.Status == nativeplugin.TerminalLater || call.Status == nativeplugin.TerminalEOF && s.eof)) {
			s.fault = err
		}
		if s.progress > 0 && !s.eof {
			s.fill()
			if len(s.output) > 0 || s.finished {
				s.signal(nativeplugin.TerminalReadable)
			}
		}
		changed = changed || v.viewport.Visible && (s.progress > 0 || flags&nativeplugin.TerminalTick != 0)
	}
	if s.fault != nil {
		v.fail(s.fault)
		return true
	}
	if bits&eventWake != 0 {
		v.deliver(s)
	}
	if v.stream == s && s.eof && v.shell != nil {
		v.shellEnded()
		return true
	}
	return changed
}

// deliver handles the events queued so far. A handler may retire s.
func (v *View) deliver(s *endpoint) {
	for n := len(s.events); n > 0 && v.stream == s; n-- {
		event := <-s.events
		v.handleEvent(event)
		if v.cfg.Event != nil {
			v.cfg.Event(event)
		}
	}
}

func (v *View) handleEvent(event json.RawMessage) {
	var payload struct {
		Event          string `json:"event"`
		URI            string `json:"uri"`
		Text           string `json:"text"`
		Program        string `json:"program"`
		ProgramVersion string `json:"programVersion"`
	}
	if err := json.Unmarshal(event, &payload); err != nil {
		return
	}
	switch payload.Event {
	case "ready":
		v.stream.program = declaredProgram(payload.Program, payload.ProgramVersion)
	case "openLink":
		if v.cfg.OpenLink != nil && payload.URI != "" {
			v.cfg.OpenLink(payload.URI)
		}
	case "openTextLink":
		if v.cfg.OpenTextLink != nil && payload.Text != "" {
			v.cfg.OpenTextLink(payload.Text)
		}
	}
}
