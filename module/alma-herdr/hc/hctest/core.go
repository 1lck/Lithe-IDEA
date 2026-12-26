//go:build unix

package hctest

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	creackpty "github.com/creack/pty"

	"alma-herdr/pty"
)

// Core is the small herdr-core. It speaks the same protocol and starts real
// programs, but knows only what this module uses. It holds terminals until the
// test ends.
type Core struct {
	mu        sync.Mutex
	nextTerm  int
	terminals map[string]*terminal
	conns     map[*conn]bool
	down      bool
}

type terminal struct {
	record  map[string]any
	labels  map[string]string
	screen  *pty.Screen
	ptmx    *os.File
	cmd     *exec.Cmd
	viewers map[*viewer]bool
	facts   []string
}

type viewer struct {
	conn    *conn
	channel uint32
}

// New starts a core that ends its programs when the test is over.
func New(t testing.TB) *Core {
	c := &Core{terminals: make(map[string]*terminal), conns: make(map[*conn]bool)}
	t.Cleanup(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		for _, term := range c.terminals {
			_ = term.cmd.Process.Kill()
			_ = term.ptmx.Close()
		}
	})
	return c
}

// Dial opens a connection to the core.
func (c *Core) Dial(context.Context) (io.ReadWriteCloser, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.down {
		return nil, fmt.Errorf("the core is down")
	}
	ours, theirs := net.Pipe()
	conn := &conn{core: c, rw: ours, out: make(chan []byte, 4096), channels: make(map[uint32]*link)}
	c.conns[conn] = true
	go conn.serve()
	return theirs, nil
}

// SetDown cuts every connection and refuses new ones, or takes them again. The
// programs go on.
func (c *Core) SetDown(down bool) {
	c.mu.Lock()
	c.down = down
	conns := slices.Collect(maps.Keys(c.conns))
	c.mu.Unlock()
	if down {
		for _, conn := range conns {
			_ = conn.rw.Close()
		}
	}
}

// Live returns the labels of the terminals whose program runs, by address.
func (c *Core) Live() map[string]map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]map[string]string)
	for address, term := range c.terminals {
		if term.live() {
			out[address] = maps.Clone(term.labels)
		}
	}
	return out
}

// Known returns how many terminals the core has, ended ones included.
func (c *Core) Known() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.terminals)
}

// Facts returns the display facts a terminal was told, oldest first.
func (c *Core) Facts(address string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.terminals[address].facts)
}

// ResizeAs sets a terminal's size the way another program's attach does.
func (c *Core) ResizeAs(address string, cols, rows int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.terminals[address].resize(cols, rows)
}

func (t *terminal) resize(cols, rows int) {
	t.record["cols"], t.record["rows"] = cols, rows
	t.screen.Resize(cols, rows)
	_ = creackpty.Setsize(t.ptmx, &creackpty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

func (t *terminal) live() bool { return t.record["state"] == "live" }

func (t *terminal) finish() {
	t.record["state"], t.record["finished_ms"] = "finished", time.Now().UnixMilli()
	for v := range t.viewers {
		v.conn.send(v.channel, 2, []byte(`{"reason":"exited"}`))
	}
	t.viewers = nil
}

// leave gives a terminal nobody looks at the size herdr-core 0.1 gives it.
func (t *terminal) leave(v *viewer) {
	delete(t.viewers, v)
	if len(t.viewers) == 0 && t.live() {
		t.resize(200, 120)
	}
}

func (t *terminal) view() map[string]any {
	out := maps.Clone(t.record)
	out["labels"] = maps.Clone(t.labels)
	return out
}

// paint is the screen as it is, for a viewer that knows nothing about it.
func (t *terminal) paint(history int) []byte {
	modes := "\x1b[?2004l\x1b[?1l"
	if t.screen.BracketedPaste() {
		modes += "\x1b[?2004h"
	}
	if t.screen.AppCursorKeys() {
		modes += "\x1b[?1h"
	}
	// Like herdr-core, print what is above and push it off with empty lines.
	var above strings.Builder
	snap := t.screen.Snapshot()
	rows := strings.Split(snap.ANSIText(), "\n")
	if count := min(history, snap.Above); count > 0 {
		for _, row := range t.screen.HistoryRows(snap.AboveFirst+snap.Above-count, count) {
			for _, cell := range row {
				above.WriteRune(cell.Rune)
			}
			above.WriteString("\r\n")
		}
		above.WriteString(strings.Repeat("\n", snap.Rows) + "\x1b[H\x1b[2J")
	}
	cursor := fmt.Sprintf("\x1b[%d;%dH", snap.CursorRow+1, snap.CursorCol+1)
	return []byte("\x18\x1b[!p" + modes + "\x1b[H\x1b[2J" + above.String() + strings.Join(rows, "\r\n") + cursor)
}

func (c *Core) run(argv []string, cwd string, env, labels map[string]string, cols, rows int) (*terminal, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	ptmx, err := creackpty.StartWithSize(cmd, &creackpty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return nil, err
	}
	c.nextTerm++
	address := fmt.Sprintf("t%d", c.nextTerm)
	term := &terminal{
		record: map[string]any{
			"address": address, "cwd": cwd, "argv": argv, "cols": cols, "rows": rows,
			"state": "live", "created_ms": time.Now().UnixMilli(), "finished_ms": nil,
		},
		labels: maps.Clone(labels), screen: pty.NewScreen(cols, rows), ptmx: ptmx, cmd: cmd,
		viewers: make(map[*viewer]bool),
	}
	c.terminals[address] = term
	go func() {
		buf := make([]byte, 8192)
		for {
			n, err := ptmx.Read(buf)
			c.mu.Lock()
			if n > 0 {
				_, _ = term.screen.Write(buf[:n])
				_, _ = ptmx.Write(term.screen.TakeReplies())
				for v := range term.viewers {
					v.conn.send(v.channel, 0, buf[:n])
				}
			}
			c.mu.Unlock()
			if err != nil {
				break
			}
		}
		_ = cmd.Wait()
		c.mu.Lock()
		defer c.mu.Unlock()
		term.finish()
	}()
	return term, nil
}

type conn struct {
	core     *Core
	rw       net.Conn
	out      chan []byte
	next     uint32
	channels map[uint32]*link
}

type link struct {
	term   *terminal
	viewer *viewer
}

func (c *conn) send(channel uint32, kind byte, payload []byte) {
	frame := binary.LittleEndian.AppendUint32(nil, channel)
	frame = append(frame, kind)
	frame = binary.LittleEndian.AppendUint32(frame, uint32(len(payload)))
	select {
	case c.out <- append(frame, payload...):
	default: // the test reads too slowly for this simple core
		_ = c.rw.Close()
	}
}

func (c *conn) serve() {
	done := make(chan struct{})
	defer func() {
		close(done)
		_ = c.rw.Close()
		c.core.mu.Lock()
		defer c.core.mu.Unlock()
		delete(c.core.conns, c)
		for _, l := range c.channels {
			l.term.leave(l.viewer)
		}
	}()
	r := bufio.NewReader(c.rw)
	if _, err := r.ReadBytes('\n'); err != nil {
		return
	}
	if _, err := io.WriteString(c.rw, `{"jsonrpc":"2.0","id":0,"result":{"generation":1,"framed":true,"features":["framed","attach"]}}`+"\n"); err != nil {
		return
	}
	go func() {
		for {
			select {
			case frame := <-c.out:
				if _, err := c.rw.Write(frame); err != nil {
					return
				}
			case <-done:
				return
			}
		}
	}()
	header := make([]byte, 9)
	for {
		if _, err := io.ReadFull(r, header); err != nil {
			return
		}
		channel, kind := binary.LittleEndian.Uint32(header), header[4]
		payload := make([]byte, binary.LittleEndian.Uint32(header[5:]))
		if _, err := io.ReadFull(r, payload); err != nil {
			return
		}
		if channel == 0 {
			c.request(payload)
		} else {
			c.input(channel, kind, payload)
		}
	}
}

func (c *conn) input(channel uint32, kind byte, payload []byte) {
	c.core.mu.Lock()
	l := c.channels[channel]
	if l == nil {
		c.core.mu.Unlock()
		return
	}
	defer c.core.mu.Unlock()
	switch kind {
	case 0:
		go func() { _, _ = l.term.ptmx.Write(payload) }()
	case 2:
		delete(c.channels, channel)
		l.term.leave(l.viewer)
		c.send(channel, 2, nil)
	case 3:
		l.term.resize(int(binary.LittleEndian.Uint16(payload)), int(binary.LittleEndian.Uint16(payload[2:])))
	case 5:
		l.term.facts = append(l.term.facts, string(payload))
	}
}

type failure struct{ kind, message string }

type params struct {
	Terminal   string
	Argv       []string
	Cwd        string
	Env        map[string]string
	Labels     map[string]string
	Size       struct{ Cols, Rows int }
	Cols, Rows int
	Resumed    bool
	History    int
	All        bool
}

func (c *conn) request(message []byte) {
	var m struct {
		ID     int64
		Method string
		Params params
	}
	if err := json.Unmarshal(message, &m); err != nil {
		return
	}
	c.core.mu.Lock()
	defer c.core.mu.Unlock()
	answer := map[string]any{"jsonrpc": "2.0", "id": m.ID}
	result, fail := c.handle(m.Method, m.Params)
	if fail != nil {
		answer["error"] = map[string]any{"code": -32000, "message": fail.message, "data": map[string]any{"kind": fail.kind}}
	} else {
		answer["result"] = result
	}
	raw, _ := json.Marshal(answer)
	c.send(0, 0, raw)
	if m.Method == "terminal.attach" && fail == nil {
		c.send(c.next, 0, c.channels[c.next].term.paint(m.Params.History))
	}
}

func (c *conn) handle(method string, p params) (any, *failure) {
	switch method {
	case "terminal.run":
		term, err := c.core.run(p.Argv, p.Cwd, p.Env, p.Labels, p.Size.Cols, p.Size.Rows)
		if err != nil {
			return nil, &failure{"spawn_failed", err.Error()}
		}
		return term.view(), nil
	case "terminal.list":
		found := []any{}
		for _, term := range c.core.terminals {
			lacks := func(k string) bool { return term.labels[k] != p.Labels[k] }
			if (p.All || term.live()) && !slices.ContainsFunc(slices.Collect(maps.Keys(p.Labels)), lacks) {
				found = append(found, term.view())
			}
		}
		return map[string]any{"terminals": found}, nil
	}

	term := c.core.terminals[p.Terminal]
	if term == nil {
		return nil, &failure{"not_found", fmt.Sprintf("no terminal %q", p.Terminal)}
	}
	switch method {
	case "terminal.read":
		return map[string]any{"text": term.screen.PlainText()}, nil
	case "terminal.label":
		for k, v := range p.Labels {
			term.labels[k] = v
			if v == "" {
				delete(term.labels, k)
			}
		}
	case "terminal.kill":
		_ = term.cmd.Process.Kill()
		term.finish()
	case "terminal.rm":
		if term.live() {
			return nil, &failure{"live", "its program runs"}
		}
		delete(c.core.terminals, p.Terminal)
	case "terminal.attach":
		if !term.live() {
			return nil, &failure{"finished", p.Terminal + " has finished"}
		}
		if !p.Resumed {
			term.resize(p.Cols, p.Rows)
		}
		c.next++
		v := &viewer{conn: c, channel: c.next}
		term.viewers[v] = true
		c.channels[c.next] = &link{term: term, viewer: v}
		return map[string]any{"channel": c.next, "terminal": term.view()}, nil
	default:
		return nil, &failure{"unknown", method}
	}
	return term.view(), nil
}
