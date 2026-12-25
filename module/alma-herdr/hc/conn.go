package hc

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// Kinds of frames, see "Framed mode" in herdr-core's schema/README.md.
const (
	frameData   = 0
	frameCredit = 1
	frameClose  = 2
	frameResize = 3
	frameFacts  = 5
)

const (
	frameHeader = 9
	frameLimit  = 16 << 20
)

// Error is herdr-core's own answer to a request it could not fulfil.
type Error struct {
	Message string
	Kind    string // stable, such as "not_found"
}

func (e *Error) Error() string { return e.Message }

func isKind(err error, kinds ...string) bool {
	var e *Error
	if errors.As(err, &e) {
		for _, k := range kinds {
			if e.Kind == k {
				return true
			}
		}
	}
	return false
}

// conn is one framed connection. Requests on it run side by side with the
// streams of the attached terminals.
type conn struct {
	rw io.ReadWriteCloser

	writeMu sync.Mutex

	mu      sync.Mutex
	nextID  int64
	calls   map[int64]*call
	streams map[uint32]*stream
	credit  map[uint32]uint32 // consumed and not reported yet
	err     error

	creditReady chan struct{}
	done        chan struct{}
}

type call struct {
	reply chan reply
	// took runs before the next frame is read, so that a stream the answer
	// opened is known when its first bytes arrive.
	took func(json.RawMessage) error
}

type reply struct {
	result json.RawMessage
	err    error
}

// stream takes what one attached terminal prints.
type stream struct {
	data func([]byte)
	done chan struct{} // closed when the stream or its connection has ended
}

// open shakes hands over rw and switches it to framed mode.
func open(ctx context.Context, rw io.ReadWriteCloser) (*conn, error) {
	stop := context.AfterFunc(ctx, func() { _ = rw.Close() })
	r := bufio.NewReaderSize(rw, 64<<10)
	err := func() error {
		if _, err := io.WriteString(rw, `{"jsonrpc":"2.0","id":0,"method":"hello","params":{"generation":1,"framed":true}}`+"\n"); err != nil {
			return err
		}
		line, err := r.ReadBytes('\n')
		if err != nil {
			return err
		}
		var hello struct {
			Result struct{ Framed bool }
		}
		if _, err := parseReply(line); err != nil {
			return err
		}
		if err := json.Unmarshal(line, &hello); err != nil {
			return err
		}
		if !hello.Result.Framed {
			return errors.New("herdr-core did not switch to framed mode")
		}
		return nil
	}()
	if !stop() {
		err = ctx.Err()
	}
	if err != nil {
		_ = rw.Close()
		return nil, err
	}
	c := &conn{
		rw:          rw,
		calls:       make(map[int64]*call),
		streams:     make(map[uint32]*stream),
		credit:      make(map[uint32]uint32),
		creditReady: make(chan struct{}, 1),
		done:        make(chan struct{}),
	}
	go c.readLoop(r)
	go c.creditLoop()
	return c, nil
}

func (c *conn) alive() bool {
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

func (c *conn) send(channel uint32, kind byte, payload []byte) error {
	frame := make([]byte, frameHeader, frameHeader+len(payload))
	binary.LittleEndian.PutUint32(frame, channel)
	frame[4] = kind
	binary.LittleEndian.PutUint32(frame[5:], uint32(len(payload)))
	frame = append(frame, payload...)

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if _, err := c.rw.Write(frame); err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return nil
}

// call sends a request and waits for its answer.
func (c *conn) call(ctx context.Context, method string, params any, took func(json.RawMessage) error) (json.RawMessage, error) {
	in := &call{reply: make(chan reply, 1), took: took}
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return nil, c.err
	}
	c.nextID++
	id := c.nextID
	c.calls[id] = in
	c.mu.Unlock()

	request, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err == nil && len(request) > frameLimit {
		err = errors.New("request too large for herdr-core")
	}
	if err == nil {
		err = c.send(0, frameData, request)
	}
	if err != nil {
		c.mu.Lock()
		delete(c.calls, id)
		c.mu.Unlock()
		return nil, err
	}
	select {
	case out := <-in.reply:
		return out.result, out.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func parseReply(message []byte) (json.RawMessage, error) {
	var m struct {
		Result json.RawMessage
		Error  *struct {
			Message string
			Data    struct{ Kind string }
		}
	}
	if err := json.Unmarshal(message, &m); err != nil {
		return nil, fmt.Errorf("herdr-core sent something else than JSON: %w", err)
	}
	if m.Error != nil {
		return nil, &Error{Message: m.Error.Message, Kind: m.Error.Data.Kind}
	}
	return m.Result, nil
}

func (c *conn) readLoop(r *bufio.Reader) {
	header := make([]byte, frameHeader)
	for {
		if _, err := io.ReadFull(r, header); err != nil {
			c.fail(err)
			return
		}
		channel, kind, size := binary.LittleEndian.Uint32(header), header[4], binary.LittleEndian.Uint32(header[5:])
		if size > frameLimit {
			c.fail(fmt.Errorf("frame of %d bytes", size))
			return
		}
		payload := make([]byte, size)
		if _, err := io.ReadFull(r, payload); err != nil {
			c.fail(err)
			return
		}
		switch {
		case channel == 0 && kind == frameData:
			c.answer(payload)
		case channel == 0:
		case kind == frameData:
			c.mu.Lock()
			s := c.streams[channel]
			c.mu.Unlock()
			if s != nil {
				s.data(payload)
			}
			c.consumed(channel, size)
		case kind == frameClose:
			c.mu.Lock()
			s := c.streams[channel]
			delete(c.streams, channel)
			delete(c.credit, channel)
			c.mu.Unlock()
			if s != nil {
				close(s.done)
			}
		}
	}
}

func (c *conn) answer(message []byte) {
	var m struct{ ID *int64 }
	if json.Unmarshal(message, &m) != nil || m.ID == nil {
		return
	}
	c.mu.Lock()
	in := c.calls[*m.ID]
	delete(c.calls, *m.ID)
	c.mu.Unlock()
	if in == nil {
		return
	}
	result, err := parseReply(message)
	if err == nil && in.took != nil {
		err = in.took(result)
	}
	in.reply <- reply{result, err}
}

// addStream has s take the bytes of channel. It is called while the answer that
// names the channel is handled.
func (c *conn) addStream(channel uint32, s *stream) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		close(s.done)
		return
	}
	c.streams[channel] = s
}

// consumed counts bytes herdr-core may send again. They are reported from
// another goroutine: the one that reads must never wait for a write.
func (c *conn) consumed(channel, size uint32) {
	c.mu.Lock()
	c.credit[channel] += size
	c.mu.Unlock()
	select {
	case c.creditReady <- struct{}{}:
	default:
	}
}

func (c *conn) creditLoop() {
	for {
		select {
		case <-c.done:
			return
		case <-c.creditReady:
		}
		c.mu.Lock()
		credit := c.credit
		c.credit = make(map[uint32]uint32)
		c.mu.Unlock()
		for channel, size := range credit {
			if c.send(channel, frameCredit, binary.LittleEndian.AppendUint32(nil, size)) != nil {
				return
			}
		}
	}
}

func (c *conn) close() { c.fail(errors.New("closed")) }

// fail ends the connection and everything that waits for it.
func (c *conn) fail(err error) {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return
	}
	c.err = fmt.Errorf("%w: %w", ErrUnavailable, err)
	calls, streams := c.calls, c.streams
	c.calls, c.streams = nil, nil
	c.mu.Unlock()

	close(c.done)
	for _, in := range calls {
		in.reply <- reply{err: c.err}
	}
	for _, s := range streams {
		close(s.done)
	}
	_ = c.rw.Close()
}
