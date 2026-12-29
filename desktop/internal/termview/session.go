package termview

import (
	"context"
	"crypto/rand"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
)

// Workers publish immutable results by closing done. Only unmounted native
// objects can be abandoned on a worker. The UI owns every mounted instance.
type opening struct {
	done     chan struct{}
	result   Terminal
	err      error
	required nativeplugin.TerminalFeatures
}
type launch struct {
	done       chan struct{}
	shell      Stream
	err        error
	degraded   []error
	cols, rows int
}

// Start also works behind another tab. No shell is opened until binding,
// feature negotiation, display-only prefill and native Start have succeeded.
func (v *View) Start() { v.ensureStarted() }
func (v *View) ensureStarted() {
	if v.closed || v.ended || v.stream != nil || v.pendingClose != nil {
		return
	}
	if v.open == nil {
		v.fail(ErrNoProvider)
		return
	}
	s := newEndpoint(v.cfg.Context, v.cfg.Notify)
	v.stream = s
	required := v.cfg.RequiredFeatures
	if !v.viewport.Visible {
		required |= nativeplugin.TerminalHiddenStart
	}
	if v.cfg.Prefill != "" {
		required |= nativeplugin.TerminalRetainedText
	}
	o := &opening{done: make(chan struct{}), required: required}
	v.opening = o
	open, notify := v.open, v.cfg.Notify
	if notify != nil {
		s.stopNotify = context.AfterFunc(s.ctx, notify)
	}
	async := v.cfg.OpenTerminal != nil
	run := func() {
		if o.err = s.ctx.Err(); o.err == nil {
			o.result, o.err = open(s.ctx, s.options(required))
		}
		close(o.done)
		if async && notify != nil && s.ctx.Err() == nil {
			notify()
		}
	}
	// The public opener must never verify or load a library on the UI thread.
	if async {
		go run()
		return
	}
	run()
	v.settle()
}

func (v *View) settle() bool {
	if o := v.opening; o != nil {
		select {
		case <-o.done:
		default:
			return false
		}
		v.opening = nil
		v.native = o.result
		if o.err != nil {
			v.fail(o.err)
			return true
		}
		c := v.shellConfig()
		if err := v.mount(o.required, c.PromptToken); err != nil {
			v.fail(err)
			return true
		}
		// The provider emitted ready before its start returned.
		s := v.stream
		v.deliver(s)
		if v.stream != s {
			return true
		}
		if v.cfg.Env != nil {
			c.Env = v.cfg.Env(s.program)
		}
		v.launch(c)
		return true
	}
	if l := v.launching; l != nil {
		select {
		case <-l.done:
			v.launched()
			return true
		default:
		}
	}
	return false
}

func (v *View) mount(required nativeplugin.TerminalFeatures, promptToken string) error {
	if v.native == nil {
		return ErrNoProvider
	}
	if err := v.stream.ctx.Err(); err != nil {
		return err
	}
	if err := v.native.Mount(); err != nil {
		return err
	}
	v.mounted = true
	if !v.viewport.Visible {
		required |= nativeplugin.TerminalHiddenStart
	}
	if required&^v.native.Features() != 0 {
		return nativeplugin.ErrTerminalFeature
	}
	// Ahead of the first viewport: the cell decides the grid the shell starts with.
	v.configured = false
	v.configure(promptToken)
	initial := v.viewport
	initial.Visible, initial.Focused = false, false
	if err := v.native.Viewport(initial); err != nil {
		return err
	}
	if text := v.cfg.Prefill; text != "" {
		if err := v.native.Prefill(tail(text, nativeplugin.TerminalMaxTextBytes)); err != nil {
			return err
		}
	}
	if err := v.native.Start(nil); err != nil {
		return err
	}
	v.running = true
	if v.viewport.Visible {
		if err := v.native.Viewport(v.viewport); err != nil {
			return err
		}
	}
	return v.stream.ctx.Err()
}

// Decide integration once per mount, before either side sees any stream bytes.
func (v *View) shellConfig() localshell.Config {
	c := localshell.Config{
		Shell: v.cfg.Shell, Dir: v.cfg.Dir,
		Unset: v.cfg.Unset, Args: v.cfg.Args, RawCommandLine: v.cfg.RawCommandLine,
	}
	if v.cfg.OpenStream == nil && v.cfg.Open == nil && c.Args == nil && c.RawCommandLine == "" {
		c.Args = localshell.ArgsFor(c.Shell)
		if c.Args == nil && !v.options.PlainShell && !strings.EqualFold(filepath.Base(c.Shell), "cmd.exe") {
			c.PromptToken = rand.Text()
		}
	}
	return c
}

func (v *View) launch(c localshell.Config) {
	s := v.stream
	l := &launch{done: make(chan struct{}), cols: s.cols, rows: s.rows}
	v.launching = l
	c.Cols, c.Rows, c.Notify = s.cols, s.rows, s.ready
	c.Degraded = func(err error) { l.degraded = append(l.degraded, err) }
	start, remote, legacy, notify := v.cfg.start, v.cfg.OpenStream, v.cfg.Open, v.cfg.Notify
	run := func() {
		switch {
		case s.ctx.Err() != nil:
			l.err = s.ctx.Err()
		case remote != nil:
			l.shell, l.err = remote(s.ctx, c.Cols, c.Rows, c.Env, s.ready)
		case legacy != nil:
			l.shell, l.err = legacy(c.Cols, c.Rows)
		default:
			l.shell, l.err = start(c)
		}
		close(l.done)
		if notify != nil && s.ctx.Err() == nil {
			notify()
		}
	}
	if notify != nil || v.cfg.OpenTerminal != nil {
		go run()
		return
	}
	run()
	v.launched()
}

func (v *View) launched() {
	l := v.launching
	v.launching = nil
	for _, err := range l.degraded {
		v.report(operationConPTY, err)
	}
	v.shell = l.shell
	if l.err == nil {
		l.err = v.stream.ctx.Err()
	}
	if l.err == nil && l.shell == nil {
		l.err = errors.New("termview: transport returned no process")
	}
	if l.err != nil {
		v.fail(l.err)
		return
	}
	s := v.stream
	// A failed transport launch must not consume the saved history.
	v.cfg.Prefill = ""
	s.attach(l.shell, l.cols, l.rows)
	// Even a process that exited before its launch was published can have
	// output. Also flush early input before reporting the real PID.
	s.signals.Or(transportWake)
	if len(s.input) > 0 {
		select {
		case <-l.shell.Done():
		default:
			if l.shell.Write(s.input) {
				s.input = nil
			}
		}
	}
	pid := 0
	if identified, ok := l.shell.(interface{ PID() int }); ok {
		pid = identified.PID()
	}
	v.started(pid, nil)
}

func (v *View) started(pid int, err error) {
	if !v.startSent {
		v.startSent = true
		if v.cfg.Started != nil {
			v.cfg.Started(pid, err)
		}
	}
}

func (v *View) exited(code *int) {
	if !v.exitSent {
		v.exitSent = true
		if v.cfg.Exited != nil {
			v.cfg.Exited(code)
		}
	}
}

func (v *View) live() bool { return !v.closed && !v.ended && v.stream != nil && !v.stream.finished }
func (v *View) Ended() bool {
	return v.ended && !v.closed && v.cfg.Exited == nil && !v.cfg.NoRestart && v.pendingClose == nil
}

func (v *View) Restart() bool { return v.restart() }
func (v *View) restart() bool {
	if !v.Ended() {
		return false
	}
	if v.running && v.Features()&nativeplugin.TerminalRetainedText != 0 {
		v.cfg.Prefill = v.RetainedText(nativeplugin.TerminalMaxTextBytes)
	}
	v.done = v.retire()
	if v.pendingClose != nil {
		return false
	}
	v.ended = false
	v.done = nil
	v.message, v.retained = "", ""
	v.ensureStarted()
	return true
}

func (v *View) status(line string) {
	if v.cfg.Exited == nil && !v.cfg.NoRestart && v.cfg.Messages.RestartHint != "" {
		line += "\n" + v.cfg.Messages.RestartHint
	}
	v.message = strings.TrimSpace(line)
}

func (v *View) fail(err error) {
	if v.closed {
		return
	}
	alreadyEnded := v.ended
	v.ended = true
	if !v.startSent || v.launching != nil || v.shell == nil && !alreadyEnded {
		line := err.Error()
		if format := v.cfg.Messages.StartFailed; format != nil {
			line = format(line)
		}
		v.status(line)
		v.failed(Failure{Event: eventStartFailed, Stage: stageSpawn, Warn: true, Err: err})
	} else {
		v.status(v.cfg.Messages.SessionEnded)
		v.report("terminal_provider", err)
	}
	v.done = v.retire()
	v.started(0, err)
	if !alreadyEnded {
		v.exited(nil)
	}
}

func (v *View) shellEnded() {
	s := v.stream
	if s.drainTimer != nil {
		s.drainTimer.Stop()
	}
	err := v.shell.Err()
	// A failed write can race Done. Report it after EOF, without dropping
	// final output or replacing the actual exit status.
	if source, ok := v.shell.(interface{ StreamError() error }); ok {
		v.report("terminal_write", source.StreamError())
	}
	v.shell.Close()
	v.shell, s.process = nil, nil
	s.input = nil
	v.ended = true
	var status *int
	var exit interface{ ExitStatus() int }
	if errors.As(err, &exit) {
		code := exit.ExitStatus()
		status = &code
	} else if err == nil {
		status = new(int)
	} else {
		v.report("terminal_stream", err)
	}
	line := v.cfg.Messages.SessionEnded
	if status != nil && *status != 0 && v.cfg.Messages.SessionEndedStatus != nil {
		line = v.cfg.Messages.SessionEndedStatus(*status)
	}
	v.status(line)
	// Keep the native display read-only until its owner takes the snapshot
	// and closes the tab, or the user explicitly restarts it.
	v.exited(status)
}

// Close is idempotent. The returned channel includes late launch results,
// process cleanup and any deferred native lease drain, not just cancellation.
func (v *View) Close() <-chan struct{} {
	if v.closed {
		return v.done
	}
	v.closed = true
	v.done = v.retire()
	v.started(0, ErrClosed)
	return v.done
}

type retirement struct {
	native Terminal
	done   chan struct{}
	ready  atomic.Bool
	delay  time.Duration
}

func (v *View) retire() <-chan struct{} {
	s := v.stream
	if s == nil {
		if v.done != nil {
			return v.done
		}
		return closedChannel
	}
	v.stream = nil
	v.selectedSnapshot = ""
	if s.stopNotify != nil {
		s.stopNotify()
	}
	s.retired = true
	if s.drainTimer != nil {
		s.drainTimer.Stop()
	}
	if v.mounted && v.running {
		v.report("terminal_begin_close", v.native.BeginClose(0))
		if v.cfg.RetainBytes != nil {
			v.retained = v.RetainedText(v.cfg.RetainBytes())
		}
	}
	s.cancel()
	var nativeDone <-chan struct{} = closedChannel
	if v.native != nil {
		r := &retirement{native: v.native, done: make(chan struct{}), delay: time.Millisecond}
		nativeDone = r.done
		v.pendingClose = r
		r.ready.Store(true)
		v.retryClose()
	}
	v.native = nil
	v.mounted, v.running = false, false
	o, l, p := v.opening, v.launching, v.shell
	v.opening, v.launching, v.shell = nil, nil, nil
	s.process = nil
	s.input, s.output = nil, nil
	if p != nil {
		p.Close()
	}
	if o == nil && l == nil && p == nil {
		return nativeDone
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if o != nil {
			<-o.done
			if o.result != nil {
				if err := o.result.Close(); err != nil { // Unmounted results cannot own a Viva lease.
					if post := v.cfg.Post; post != nil {
						post(func() { v.report("terminal_close", err) })
					}
				}
			}
		}
		if l != nil {
			<-l.done
			p = l.shell
			if p != nil {
				p.Close()
			}
		}
		if p != nil {
			<-p.Done()
		}
		<-nativeDone
	}()
	return done
}

// Close is retryable after a busy callback or Viva drain timeout. Never try
// again on the callback's stack, destroy from a worker, or busy-poll the UI.
func (v *View) retryClose() {
	r := v.pendingClose
	if r == nil || !r.ready.Swap(false) {
		return
	}
	if err := r.native.Close(); err != nil {
		if r.delay == time.Millisecond {
			v.report("terminal_close", err)
		}
		// A provider may report a final error even after releasing the slot.
		// Only in-flight callbacks and the pinned Viva drain timeout retain it.
		if !errors.Is(err, nativeplugin.ErrTerminalBusy) && !strings.Contains(err.Error(), "capi: timed out draining in-flight calls") {
			v.pendingClose = nil
			close(r.done)
			return
		}
		delay := r.delay
		r.delay = min(2*r.delay, time.Second)
		post, notify := v.cfg.Post, v.cfg.Notify
		time.AfterFunc(delay, func() {
			r.ready.Store(true)
			if post != nil {
				post(v.retryClose)
			} else if notify != nil {
				notify()
			}
		})
		return
	}
	v.pendingClose = nil
	close(r.done)
}

var closedChannel = func() chan struct{} { c := make(chan struct{}); close(c); return c }()
