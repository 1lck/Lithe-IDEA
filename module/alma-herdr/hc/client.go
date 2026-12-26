// Package hc is a client of herdr-core. That program holds terminals in a
// process of its own, so what runs in them goes on when this app closes, and is
// found again when it opens.
//
// The protocol: https://github.com/herdrdev/herdr-core/blob/master/schema/README.md
package hc

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"alma-herdr/core"
	"alma-herdr/proc"
	"alma-herdr/pty"
)

// ErrUnavailable means herdr-core cannot be talked to at the moment. What runs
// in its terminals is not affected.
var ErrUnavailable = errors.New("herdr-core cannot be reached")

// Dialer opens a connection that speaks herdr-core's protocol.
type Dialer func(ctx context.Context) (io.ReadWriteCloser, error)

// Find returns the path of the installed herdr-core command, or "". It looks in
// the same places as Alma, first where the installer puts it: an app started
// from the desktop does not get the shell's PATH.
func Find() string {
	name := "herdr-core"
	home, _ := os.UserHomeDir()
	own := filepath.Join(home, ".local", "bin")
	if runtime.GOOS == "windows" {
		name += ".exe"
		own = filepath.Join(cmp.Or(os.Getenv("LOCALAPPDATA"), filepath.Join(home, "AppData", "Local")), "Programs", "herdr-core")
	}
	dirs := append([]string{os.Getenv("HC_INSTALL_DIR"), own}, filepath.SplitList(os.Getenv("PATH"))...)
	if runtime.GOOS != "windows" {
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	}
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		path := filepath.Join(dir, name)
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			return path
		}
	}
	return ""
}

// Command dials with `hc connect`, which starts herdr-core when it is not
// running. A nil env is this process's own.
func Command(path string, env []string) Dialer {
	return func(context.Context) (io.ReadWriteCloser, error) {
		cmd := exec.Command(path, "connect")
		cmd.Env = env
		proc.HideWindow(cmd)
		p := &process{cmd: cmd}
		cmd.Stderr = &p.stderr
		var err error
		if p.WriteCloser, err = cmd.StdinPipe(); err != nil {
			return nil, err
		}
		if p.stdout, err = cmd.StdoutPipe(); err != nil {
			return nil, err
		}
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		return p, nil
	}
}

type process struct {
	io.WriteCloser
	stdout io.ReadCloser
	cmd    *exec.Cmd
	stderr tail
	once   sync.Once
}

func (p *process) Read(buf []byte) (int, error) {
	n, err := p.stdout.Read(buf)
	if err == io.EOF {
		if said := p.stderr.String(); said != "" {
			err = errors.New(said)
		}
	}
	return n, err
}

func (p *process) Close() error {
	p.once.Do(func() {
		_ = p.WriteCloser.Close()
		go func() {
			kill := time.AfterFunc(2*time.Second, func() { _ = p.cmd.Process.Kill() })
			defer kill.Stop()
			_ = p.cmd.Wait()
		}()
	})
	return nil
}

// tail keeps the end of what a command complains about.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	t.buf = t.buf[max(0, len(t.buf)-1024):]
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(bytes.TrimSpace(t.buf))
}

// Record is what herdr-core tells about a terminal.
type Record struct {
	Address    string            `json:"address"` // such as "t7", never used again on the same core
	Cwd        string            `json:"cwd"`
	Cols       int               `json:"cols"`
	Rows       int               `json:"rows"`
	State      string            `json:"state"` // "live" or "finished"
	Labels     map[string]string `json:"labels"`
	CreatedMS  int64             `json:"created_ms"`
	FinishedMS int64             `json:"finished_ms"`
}

// Live reports whether its program still runs.
func (r Record) Live() bool { return r.State == "live" }

// Created is when its program was started.
func (r Record) Created() time.Time { return time.UnixMilli(r.CreatedMS) }

// Finished is when its program ended.
func (r Record) Finished() time.Time { return time.UnixMilli(r.FinishedMS) }

// Spec describes a program to start.
type Spec struct {
	Argv       []string
	Cwd        string
	Env        map[string]string // on top of herdr-core's own environment
	Labels     map[string]string
	Cols, Rows int
	Colors     core.TerminalColors
}

// Client talks to one herdr-core and holds on to the terminals it attached. A
// lost connection is opened again and the terminals are attached to it.
type Client struct {
	dial Dialer

	dialing chan struct{} // taken by the one that opens the connection

	mu       sync.Mutex
	conn     *conn
	closed   bool
	failedAt time.Time
	attached map[string]*Terminal
}

// New returns a client that connects when it is first used.
func New(dial Dialer) *Client {
	return &Client{dial: dial, dialing: make(chan struct{}, 1), attached: make(map[string]*Terminal)}
}

const (
	connectLimit = 15 * time.Second // herdr-core may have to be started first
	callLimit    = 10 * time.Second
)

// Connect makes sure there is a connection.
func (c *Client) Connect(ctx context.Context) error {
	_, err := c.connect(ctx)
	return err
}

func (c *Client) current() (*conn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, fmt.Errorf("%w: closed", ErrUnavailable)
	}
	if c.conn != nil && c.conn.alive() {
		return c.conn, nil
	}
	return nil, nil
}

func (c *Client) connect(ctx context.Context) (*conn, error) {
	if conn, err := c.current(); conn != nil || err != nil {
		return conn, err
	}
	select {
	case c.dialing <- struct{}{}:
		defer func() { <-c.dialing }()
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, ctx.Err())
	}
	if conn, err := c.current(); conn != nil || err != nil {
		return conn, err
	}
	ctx, cancel := context.WithTimeout(ctx, connectLimit)
	defer cancel()
	rw, err := c.dial(ctx)
	var opened *conn
	if err == nil {
		opened, err = open(ctx, rw)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.failedAt = time.Now()
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if c.closed {
		opened.close()
		return nil, fmt.Errorf("%w: closed", ErrUnavailable)
	}
	c.failedAt = time.Time{}
	c.conn = opened
	return opened, nil
}

func (c *Client) call(ctx context.Context, method string, params, result any) error {
	ctx, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	conn, err := c.connect(ctx)
	if err != nil {
		return err
	}
	raw, err := conn.call(ctx, method, params, nil)
	if err != nil || result == nil {
		return err
	}
	return json.Unmarshal(raw, result)
}

// retryAfter is how long List leaves a herdr-core alone that did not answer.
const retryAfter = 30 * time.Second

// List returns the terminals that carry all the labels, ended ones too. It also
// brings attached terminals in line whose size was changed by someone else.
func (c *Client) List(ctx context.Context, labels map[string]string) ([]Record, error) {
	c.mu.Lock()
	failed := !c.failedAt.IsZero() && time.Since(c.failedAt) < retryAfter
	c.mu.Unlock()
	if failed {
		return nil, ErrUnavailable
	}
	var out struct{ Terminals []Record }
	if err := c.call(ctx, "terminal.list", map[string]any{"labels": labels, "all": true}, &out); err != nil {
		return nil, err
	}
	here := out.Terminals[:0]
	for _, r := range out.Terminals {
		if strings.Contains(r.Address, "/") {
			continue // on another machine, with other folders and transcripts
		}
		here = append(here, r)
		c.mu.Lock()
		t := c.attached[r.Address]
		c.mu.Unlock()
		if t != nil && r.Live() {
			t.follow(r)
		}
	}
	return here, nil
}

// Remove forgets a terminal whose program has ended.
func (c *Client) Remove(ctx context.Context, address string) error {
	return ignoreGone(c.call(ctx, "terminal.rm", map[string]any{"terminal": address}, nil))
}

// SetLabels changes labels of a terminal; an empty value removes the label.
func (c *Client) SetLabels(ctx context.Context, address string, labels map[string]string) error {
	return c.call(ctx, "terminal.label", map[string]any{"terminal": address, "labels": labels}, nil)
}

func ignoreGone(err error) error {
	if isKind(err, "not_found", "finished") {
		return nil
	}
	return err
}

// Run starts a program in a new terminal and attaches it.
func (c *Client) Run(ctx context.Context, agent core.AgentKind, spec Spec) (*Terminal, error) {
	var r Record
	err := c.call(ctx, "terminal.run", map[string]any{
		"argv":    spec.Argv,
		"cwd":     spec.Cwd,
		"env":     nonNil(spec.Env),
		"labels":  nonNil(spec.Labels),
		"size":    map[string]int{"cols": spec.Cols, "rows": spec.Rows},
		"display": display(spec.Colors),
		// It belongs to nobody, also when this app was itself started in one of
		// herdr-core's terminals.
		"no_parent":      true,
		"no_notify":      true,
		"outlive_parent": true,
	}, &r)
	if err != nil {
		return nil, err
	}
	r.Cols, r.Rows = spec.Cols, spec.Rows
	return c.attach(ctx, agent, r, spec.Colors, true), nil
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// The size herdr-core gives a terminal that nobody looks at.
const vacantCols, vacantRows = 200, 120

// Attach takes a terminal found by List. It gets the size cols x rows if nobody
// looks at it, and otherwise keeps its own until Resize.
func (c *Client) Attach(ctx context.Context, agent core.AgentKind, r Record, colors core.TerminalColors, cols, rows int) *Terminal {
	vacant := r.Cols == vacantCols && r.Rows == vacantRows
	if vacant {
		r.Cols, r.Rows = cols, rows
	}
	return c.attach(ctx, agent, r, colors, vacant)
}

func (c *Client) attach(ctx context.Context, agent core.AgentKind, r Record, colors core.TerminalColors, lead bool) *Terminal {
	hold, cancel := context.WithCancel(context.Background())
	t := &Terminal{
		client: c, address: r.Address, colors: colors, lead: lead,
		cols: r.Cols, rows: r.Rows,
		ctx: hold, cancel: cancel,
		ready: make(chan struct{}), stopped: make(chan struct{}),
	}
	t.Console = pty.NewConsole(r.Address, agent, pty.NewScreen(r.Cols, r.Rows), t.write)
	c.mu.Lock()
	c.attached[r.Address] = t
	c.mu.Unlock()
	go t.hold()
	select {
	case <-t.ready:
	case <-ctx.Done():
	case <-time.After(callLimit):
	}
	return t
}

// Close lets go of every terminal and of the connection. The programs go on.
func (c *Client) Close() {
	c.mu.Lock()
	c.closed = true
	conn := c.conn
	attached := make([]*Terminal, 0, len(c.attached))
	for _, t := range c.attached {
		attached = append(attached, t)
	}
	c.mu.Unlock()
	for _, t := range attached {
		_ = t.Detach()
	}
	if conn != nil {
		conn.close()
	}
}

func display(colors core.TerminalColors) map[string]any {
	out := map[string]any{}
	set := func(name string, color uint32) {
		if r, g, b, ok := core.DecodeCellRGB(color); ok {
			out[name] = fmt.Sprintf("#%02x%02x%02x", r, g, b)
		}
	}
	set("fg", colors.Foreground)
	set("bg", colors.Background)
	return out
}
