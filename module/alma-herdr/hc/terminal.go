package hc

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"alma-herdr/core"
	"alma-herdr/pty"
)

// Terminal is a program running in one of herdr-core's terminals.
type Terminal struct {
	*pty.Console
	client  *Client
	address string

	ctx     context.Context // ends when this app lets go of the terminal
	cancel  context.CancelFunc
	ready   chan struct{} // closed once it was attached, or found to have ended
	stopped chan struct{} // closed when hold returns

	mu         sync.Mutex
	colors     core.TerminalColors
	lead       bool // the next attach sets the size, instead of taking the one it has
	cols, rows int
	resizedAt  time.Time
	painted    bool
	anew       bool // the next output is all there is, from the first line on
	link       *link
}

// link is where an attached terminal's input goes.
type link struct {
	conn    *conn
	channel uint32
	*stream
}

var _ pty.Driver = (*Terminal)(nil)

// Address names the terminal, as in `hc attach t7`.
func (t *Terminal) Address() string { return t.address }

const (
	reattachMin = 250 * time.Millisecond
	reattachMax = 5 * time.Second
)

// hold keeps the terminal attached until its program ends or this app lets go.
// A stream can end for other reasons than the program: whether it did is what
// herdr-core answers to the next attach.
func (t *Terminal) hold() {
	defer close(t.stopped)
	pause := reattachMin
	for {
		attachedAt := time.Now()
		l, err := t.attach()
		switch {
		case t.ctx.Err() != nil:
			t.release(l)
			return
		case isKind(err, "finished", "not_found"):
			t.end()
			return
		case err == nil:
			t.markReady()
			select {
			case <-l.done:
			case <-t.ctx.Done():
				t.release(l)
				return
			}
			t.mu.Lock()
			t.link, t.lead = nil, false
			t.mu.Unlock()
			if time.Since(attachedAt) > time.Second {
				pause = reattachMin
				continue
			}
		}
		select {
		case <-time.After(pause):
			pause = min(2*pause, reattachMax)
		case <-t.ctx.Done():
			return
		}
	}
}

func (t *Terminal) markReady() {
	select {
	case <-t.ready:
	default:
		close(t.ready)
	}
}

func (t *Terminal) attach() (*link, error) {
	ctx, cancel := context.WithTimeout(t.ctx, callLimit)
	defer cancel()
	conn, err := t.client.connect(ctx)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	params := map[string]any{
		"terminal": t.address, "cols": t.cols, "rows": t.rows,
		"display": display(t.colors), "resumed": !t.lead, "history": pty.HistoryLimit,
	}
	t.mu.Unlock()

	_, err = conn.call(ctx, "terminal.attach", params, func(raw json.RawMessage) error {
		var out struct {
			Channel  uint32
			Terminal Record
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return err
		}
		opened := &link{conn: conn, channel: out.Channel, stream: &stream{data: t.print, done: make(chan struct{})}}
		if ctx.Err() != nil {
			// Nobody waits for it any more.
			go t.release(opened)
			return ctx.Err()
		}
		t.mu.Lock()
		if !t.lead {
			t.cols, t.rows = out.Terminal.Cols, out.Terminal.Rows
		}
		t.Screen().Resize(t.cols, t.rows)
		t.link, t.anew = opened, true
		t.mu.Unlock()
		conn.addStream(out.Channel, opened.stream)
		return nil
	})
	t.mu.Lock()
	l := t.link
	t.mu.Unlock()
	if err != nil {
		t.release(l) // the answer came just as the wait for it ended
		return nil, err
	}
	return l, nil
}

// print draws the program's output. The first bytes after an attach are the
// lines that scrolled off the screen and the screen as it is.
func (t *Terminal) print(data []byte) {
	t.mu.Lock()
	anew := t.anew
	t.painted, t.anew = true, false
	t.mu.Unlock()
	if anew {
		t.Screen().Reset()
	}
	_, _ = t.Screen().Write(data)
	// herdr-core has answered the program's questions about the terminal.
	t.Screen().TakeReplies()
}

// release tells herdr-core that nobody looks at the stream any more.
func (t *Terminal) release(l *link) {
	t.mu.Lock()
	t.link = nil
	t.mu.Unlock()
	if l != nil {
		_ = l.conn.send(l.channel, frameClose, nil)
	}
}

// end is called when the program is over. What it left on the screen stays
// readable here, so herdr-core does not need to keep it.
func (t *Terminal) end() {
	ctx, cancel := context.WithTimeout(t.ctx, callLimit)
	defer cancel()
	t.mu.Lock()
	painted := t.painted
	t.mu.Unlock()
	if !painted {
		var out struct{ Text string }
		if t.client.call(ctx, "terminal.read", map[string]any{"terminal": t.address}, &out) == nil {
			t.print([]byte(strings.ReplaceAll(out.Text, "\n", "\r\n")))
		}
	}
	_ = t.client.Remove(ctx, t.address)
	t.client.mu.Lock()
	delete(t.client.attached, t.address)
	t.client.mu.Unlock()
	t.SetExited()
	t.markReady()
}

func (t *Terminal) write(data []byte) error {
	if !t.Alive() {
		return pty.ErrClosed
	}
	return t.send(frameData, data)
}

func (t *Terminal) send(kind byte, payload []byte) error {
	t.mu.Lock()
	l := t.link
	t.mu.Unlock()
	if l == nil {
		return ErrUnavailable
	}
	return l.conn.send(l.channel, kind, payload)
}

// Resize sets the size of the terminal, for everyone who looks at it.
func (t *Terminal) Resize(cols, rows int) error {
	if cols < 1 || rows < 1 || cols > 0xffff || rows > 0xffff {
		return nil
	}
	size := binary.LittleEndian.AppendUint16(nil, uint16(cols))
	size = binary.LittleEndian.AppendUint16(size, uint16(rows))
	if err := t.send(frameResize, size); err != nil {
		return err
	}
	t.mu.Lock()
	t.cols, t.rows, t.resizedAt = cols, rows, time.Now()
	t.mu.Unlock()
	t.Screen().Resize(cols, rows)
	return nil
}

// follow notices that someone else, such as `hc attach`, changed the size. The
// screen is then taken anew, as output for another size does not fit this one.
func (t *Terminal) follow(r Record) {
	t.mu.Lock()
	l := t.link
	same := r.Cols == t.cols && r.Rows == t.rows || time.Since(t.resizedAt) < time.Second
	t.mu.Unlock()
	if l != nil && !same {
		_ = l.conn.send(l.channel, frameClose, nil)
	}
}

// SetColors sets what the program learns when it asks for the terminal's colors.
func (t *Terminal) SetColors(colors core.TerminalColors) {
	t.mu.Lock()
	t.colors = colors
	t.mu.Unlock()
	if facts, err := json.Marshal(display(colors)); err == nil {
		_ = t.send(frameFacts, facts)
	}
}

// SetLabels changes the terminal's labels; an empty value removes one.
func (t *Terminal) SetLabels(ctx context.Context, labels map[string]string) error {
	return t.client.SetLabels(ctx, t.address, labels)
}

// Close ends the program.
func (t *Terminal) Close() error {
	if !t.Alive() || t.ctx.Err() != nil {
		return nil
	}
	if err := ignoreGone(t.client.call(t.ctx, "terminal.kill", map[string]any{"terminal": t.address}, nil)); err != nil {
		return err
	}
	select {
	case <-t.stopped:
	case <-time.After(callLimit):
	}
	return nil
}

// Detach lets go of the terminal and leaves its program running.
func (t *Terminal) Detach() error {
	t.cancel()
	t.client.mu.Lock()
	delete(t.client.attached, t.address)
	t.client.mu.Unlock()
	select {
	case <-t.stopped:
	case <-time.After(time.Second):
	}
	return nil
}
