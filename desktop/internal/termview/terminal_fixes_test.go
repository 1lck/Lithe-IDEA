package termview

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
)

func TestExitAfterFinalReadAndSeparateEOF(t *testing.T) {
	var exit []int
	v, p, n := liveTestView(t, Config{Exited: func(code *int) {
		if code == nil {
			t.Fatal("missing status")
		}
		exit = append(exit, *code)
	}})
	n.chunk = 1
	payload := []byte{0xff, 0, 27, 'A'}
	p.output = payload
	p.err = exitStatus(7)
	close(p.done)
	for range payload {
		v.Pump()
		if len(exit) != 0 {
			t.Fatal("exited before EOF")
		}
	}
	v.Pump()
	v.Pump()
	if !bytes.Equal(n.input, payload) || !slices.Equal(exit, []int{7}) || len(n.pumps) != len(payload)+1 {
		t.Fatal(n.input, exit, n.pumps)
	}
	if _, status := n.Stream.Write([]byte{1}); status != nativeplugin.TerminalGone {
		t.Fatal("accepted write after exit")
	}
}

func TestNoProgressDoesNotScheduleAnotherTurn(t *testing.T) {
	v, p, n := liveTestView(t, Config{})
	wakes := 0
	v.stream.notify = func() { wakes++ }
	n.pause = true
	p.output = []byte("one")
	v.Pump()
	if wakes != 0 {
		t.Fatal("unconsumed output scheduled another pump")
	}
	n.pause = false
	n.Wake()
	n.Wake()
	if wakes != 1 {
		t.Fatal("did not merge wakes")
	}
	v.Pump()
	if string(n.input) != "one" {
		t.Fatal("lost pending output")
	}
	v.Close()
	n.Wake()
	if wakes != 1 {
		t.Fatal("stale wake escaped")
	}
}

type fullStream struct {
	fakeShell
	full bool
}

func (s *fullStream) Write(src []byte) bool {
	if s.full {
		return false
	}
	return s.fakeShell.Write(src)
}

func TestStreamBoundedEarlyWritesAndWritableEdge(t *testing.T) {
	s := newEndpoint(t.Context(), nil)
	defer s.cancel()
	if !s.send(make([]byte, maxQueuedInput-1)) {
		t.Fatal("early input refused")
	}
	buf := []byte("ab")
	if n, status := s.write(buf); n != 1 || status != nativeplugin.TerminalOK {
		t.Fatal(n, status)
	}
	buf[0] = 'X'
	if n, status := s.write(buf); n != 0 || status != nativeplugin.TerminalLater || len(s.input) != maxQueuedInput {
		t.Fatal(n, status)
	}
	p := &fullStream{fakeShell: fakeShell{done: make(chan struct{})}, full: true}
	s.attach(p, s.cols, s.rows)
	if flags := s.prepare(transportWake); flags != 0 {
		t.Fatal(flags)
	}
	p.full = false
	if flags := s.prepare(transportWake); flags != nativeplugin.TerminalWritable || len(p.input) != maxQueuedInput || p.input[len(p.input)-1] != 'a' {
		t.Fatal(flags, len(p.input))
	}
	if flags := s.prepare(transportWake); flags != 0 {
		t.Fatal("repeated writable without a blocked writer")
	}
}

func TestFinalCloseErrorIsReportedWithoutRetry(t *testing.T) {
	var failures []Failure
	v, _, n := liveTestView(t, Config{Failed: func(f Failure) { failures = append(failures, f) }})
	n.fail = "close"
	within(t, v.Close(), "final close error")
	if len(failures) != 1 || failures[0].Operation != "terminal_close" || v.pendingClose != nil {
		t.Fatal(failures)
	}
}

func TestUIRetryClosesBusyNativeAfterTabRemoval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		posted := make(chan func(), 1)
		v, _, n := liveTestView(t, Config{Post: func(fn func()) { posted <- fn }})
		n.closeBusy = true
		done := v.Close()
		select {
		case <-done:
			t.Fatal("ignored busy")
		default:
		}
		// test-stability: allow(go-real-sleep) reason: advance the synctest virtual clock until the posted retry runs.
		time.Sleep(time.Millisecond)
		synctest.Wait()
		select {
		case fn := <-posted:
			fn()
		default:
			t.Fatal("retry not posted")
		}
		within(t, done, "native drain")
	})
}

type heldLoad struct{ mounts, closes int }

func (l *heldLoad) Mount() (Terminal, error) {
	l.mounts++
	return nil, errors.New("refused")
}
func (l *heldLoad) Close() error { l.closes++; return nil }

func TestCancelWhileOpenIsStillBlocked(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	woken := make(chan struct{}, 1)
	load := &heldLoad{}
	var order []string
	v := New(Config{
		Context: ctx,
		Notify: func() {
			select {
			case woken <- struct{}{}:
			default:
			}
		},
		OpenTerminal: func(context.Context, OpenOptions) (Load, error) {
			close(entered)
			select {
			case <-release:
			case <-time.After(launchDeadline):
				return nil, errors.New("release timeout")
			}
			return load, nil
		},
		Started: func(pid int, err error) {
			if pid != 0 || !errors.Is(err, context.Canceled) {
				t.Errorf("start: %d, %v", pid, err)
			}
			order = append(order, "start")
		},
		Exited: func(*int) { order = append(order, "exit") },
	})
	v.Start()
	within(t, entered, "open entered")
	cancel()
	within(t, woken, "cancellation wake")
	v.Pump()
	v.Pump()
	if !slices.Equal(order, []string{"start", "exit"}) {
		t.Fatal(order)
	}
	done := v.Close()
	close(release)
	within(t, done, "discard cancelled open")
	if load.mounts != 0 || load.closes != 1 {
		t.Fatal(load)
	}
}

type failedWriter struct{ fakeShell }

func (*failedWriter) StreamError() error { return errors.New("broken pipe") }

func TestSimultaneousWriteErrorDoesNotDiscardExitTail(t *testing.T) {
	p := &failedWriter{fakeShell{done: make(chan struct{}), output: []byte("tail"), err: exitStatus(3)}}
	var failures []Failure
	var status *int
	v := testView(Config{Open: func(int, int) (Stream, error) { return p, nil }, Failed: func(f Failure) { failures = append(failures, f) }, Exited: func(code *int) { status = code }})
	defer v.Close()
	v.Start()
	close(p.done)
	v.Pump()
	if status == nil || *status != 3 || v.RetainedText(64) != "tail" || len(failures) != 1 || failures[0].Operation != "terminal_write" {
		t.Fatal(status, failures)
	}
}

func TestStalledFinalReadHasBoundedDrain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var failures []Failure
		exits := 0
		v, p, n := liveTestView(t, Config{
			Failed: func(f Failure) { failures = append(failures, f) },
			Exited: func(code *int) {
				if code != nil {
					t.Error("unexpected success")
				}
				exits++
			},
		})
		n.pause = true
		p.output = []byte("last")
		close(p.done)
		v.Pump()
		if exits != 0 {
			t.Fatal("did not allow final read")
		}
		// test-stability: allow(go-real-sleep) reason: advance the synctest virtual clock to the native drain deadline.
		time.Sleep(drainTimeout)
		synctest.Wait()
		v.Pump()
		v.Pump()
		within(t, v.Close(), "drain timeout")
		if exits != 1 || len(failures) != 1 || len(n.pumps) != 1 {
			t.Fatal(exits, failures, n.pumps)
		}
	})
}

func TestRemoteReadyResumesBlockedWriteAndPendingRead(t *testing.T) {
	p := &fullStream{fakeShell: fakeShell{done: make(chan struct{})}, full: true}
	var ready func()
	v := testView(Config{OpenStream: func(_ context.Context, _, _ int, _ []string, r func()) (Stream, error) {
		ready = r
		return p, nil
	}})
	defer v.Close()
	v.Start()
	n := v.native.(*peer)
	// Use explicit edges, not the compatibility path for callers without Notify.
	v.cfg.Notify = func() {}
	v.Pump()
	if count, status := n.Stream.Write([]byte("key")); count != 0 || status != nativeplugin.TerminalLater {
		t.Fatal(count, status)
	}
	p.full = false
	p.output = []byte("reply")
	n.pause = true
	ready()
	ready()
	v.Pump()
	v.Pump()
	if !slices.Equal(n.pumps, []uint32{nativeplugin.TerminalReadable | nativeplugin.TerminalWritable}) {
		t.Fatal(n.pumps)
	}
	if count, status := n.Stream.Write([]byte("key")); count != 3 || status != nativeplugin.TerminalOK {
		t.Fatal(count, status)
	}
	n.pause = false
	n.Wake()
	n.Wake()
	v.Pump()
	v.Pump()
	if len(n.pumps) != 2 || n.pumps[1] != nativeplugin.TerminalTick|nativeplugin.TerminalReadable || string(n.input) != "reply" || string(p.input) != "key" {
		t.Fatal(n.pumps, n.input, p.input)
	}
}

func TestRetiredOpenDiscardsLateLibraryWithoutMount(t *testing.T) {
	load := &heldLoad{}
	entered := make(chan struct{})
	var start error
	v := New(Config{OpenTerminal: func(ctx context.Context, o OpenOptions) (Load, error) {
		if o.Stream == nil || o.Emit == nil || o.Wake == nil || !slices.Contains(o.RequiredFeatures, "hiddenStart") {
			t.Error("incomplete stream request")
		}
		close(entered)
		select {
		case <-ctx.Done():
		case <-time.After(launchDeadline):
			return nil, errors.New("not cancelled")
		}
		return load, nil
	}, Started: func(_ int, err error) { start = err }})
	v.Start()
	within(t, entered, "open")
	within(t, v.Close(), "late load cleanup")
	v.Pump()
	if load.mounts != 0 || load.closes != 1 || !errors.Is(start, ErrClosed) {
		t.Fatal(load, start)
	}
}
