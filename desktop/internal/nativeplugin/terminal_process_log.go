//go:build cgo

package nativeplugin

import (
	"bytes"
	"compress/flate"
	"io"
	"slices"
	"sync"
)

const (
	terminalChunkBytes = 256 << 10
	// What a terminal remembers. Past either limit only the last output is kept.
	terminalLogBytes    = 32 << 20
	terminalPackedBytes = 4 << 20
	terminalRecentBytes = 256 << 10
)

// terminalLog is everything that decides the state of a terminal's library: the
// messages that configured and resized it and the output of the shell, in the order
// they were sent. Playing it to a new process brings that to the same state, down to
// the modes a program set long ago and the lines that scrolled away.
//
// A terminal that printed too much for that keeps its last output only. A new
// process then shows the end of it, which is good after a crash and at no other time.
type terminalLog struct {
	chunks []*terminalChunk
	tail   []byte // messages, or plain output once cut
	size   int    // of all chunks, unpacked
	cut    bool
	torn   bool // tail starts in the middle of the output

	// The state a cut log starts from. The first configuration also carries the
	// prompt's token.
	first, config, viewport []byte
	ended                   bool
}

// terminalChunk is a full part of the log. It is packed on a worker: a flood of
// output must not cost the UI thread anything.
type terminalChunk struct {
	mu     sync.Mutex
	data   []byte
	packed bool
}

// One at a time, so that a flood of output does not take every core.
var terminalPacking = make(chan struct{}, 1)

// Log chunks and sleeping terminals may be packed concurrently. Reset the
// compressor between streams so each snapshot remains independently readable.
var terminalCompressors = sync.Pool{New: func() any {
	w, err := flate.NewWriter(io.Discard, flate.BestSpeed)
	if err != nil {
		panic(err) // a fixed, valid compression level
	}
	return w
}}

func packTerminalBytes(data []byte) []byte {
	var packed bytes.Buffer
	w := terminalCompressors.Get().(*flate.Writer)
	w.Reset(&packed)
	_, err := w.Write(data)
	if err == nil {
		err = w.Close()
	}
	if err != nil {
		panic(err) // a buffer takes everything
	}
	w.Reset(io.Discard)
	terminalCompressors.Put(w)
	return bytes.Clone(packed.Bytes())
}

func (c *terminalChunk) pack() {
	terminalPacking <- struct{}{}
	packed := packTerminalBytes(c.data) // only this worker ever replaces it
	<-terminalPacking
	c.mu.Lock()
	c.data, c.packed = packed, true
	c.mu.Unlock()
}

func (c *terminalChunk) content() (data []byte, packed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.data, c.packed
}

// add remembers a message that went to the library, if it changes its state.
func (g *terminalLog) add(kind uint32, body []byte) {
	switch kind {
	case procConfigure:
		g.config = bytes.Clone(body)
		if g.first == nil {
			g.first = g.config
		}
	case procViewport:
		g.viewport = bytes.Clone(body)
	case procOutput:
		if g.cut {
			g.keep(body)
		}
	case procOutputEnd:
		g.ended = true
	case procClear:
		if g.cut { // cleared output must not come back
			g.forget()
		}
	case procPrefill, procStart:
	default:
		return
	}
	if g.cut {
		return
	}
	g.tail = appendMessage(g.tail, kind, body)
	if len(g.tail) < terminalChunkBytes {
		return
	}
	full := &terminalChunk{data: g.tail}
	packed := 0
	for _, c := range g.chunks {
		if data, done := c.content(); done {
			packed += len(data)
		}
	}
	g.chunks, g.size, g.tail = append(g.chunks, full), g.size+len(g.tail), nil
	if g.size > terminalLogBytes || packed > terminalPackedBytes {
		g.chunks, g.cut, g.torn = nil, true, true
		for m := range terminalMessages(full.data) {
			if m.kind == procOutput {
				g.keep(m.body)
			}
		}
		return
	}
	go full.pack()
}

func (g *terminalLog) keep(output []byte) {
	if len(g.tail)+len(output) > 2*terminalRecentBytes {
		g.tail, g.torn = slices.Delete(g.tail, 0, max(0, len(g.tail)-terminalRecentBytes)), true
	}
	g.tail = append(g.tail, output...)
}

// forget leaves out what was printed so far.
func (g *terminalLog) forget() {
	g.chunks, g.tail, g.cut, g.torn = nil, nil, true, false
}

// recent is the end of the output of a log that was cut.
func (g *terminalLog) recent() []byte {
	recent := g.tail[max(0, len(g.tail)-terminalRecentBytes):]
	if g.torn || len(recent) < len(g.tail) { // perhaps inside a character or an escape sequence
		if at := bytes.IndexByte(recent, '\n'); at >= 0 {
			recent = recent[at+1:]
		}
	}
	return recent
}

// play returns what writes the log. The log may grow meanwhile.
func (g *terminalLog) play() func(io.Writer) error {
	chunks, tail := slices.Clone(g.chunks), g.tail
	if g.cut {
		tail = nil
		if g.first != nil {
			tail = appendMessage(appendMessage(tail, procConfigure, g.first), procConfigure, g.config)
		}
		tail = appendMessage(tail, procViewport, g.viewport)
		tail = appendMessage(tail, procStart, nil)
		tail = appendMessage(tail, procOutput, g.recent())
		if g.ended {
			tail = appendMessage(tail, procOutputEnd, nil)
		}
	}
	return func(w io.Writer) error {
		for _, c := range chunks {
			data, packed := c.content()
			var from io.Reader = bytes.NewReader(data)
			if packed {
				from = flate.NewReader(from)
			}
			if _, err := io.Copy(w, from); err != nil {
				return err
			}
		}
		_, err := w.Write(tail)
		return err
	}
}

type terminalMessage struct {
	kind uint32
	body []byte
}

func terminalMessages(data []byte) func(func(terminalMessage) bool) {
	return func(yield func(terminalMessage) bool) {
		for m := (wireReader{data: data}); m.at < len(data); {
			kind, size := m.u32(), m.u32()
			m.take(procHeaderSize - 8)
			if body := m.take(int(size)); m.bad || !yield(terminalMessage{kind, body}) {
				return
			}
		}
	}
}
