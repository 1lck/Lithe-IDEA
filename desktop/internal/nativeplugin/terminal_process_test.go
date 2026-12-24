//go:build darwin && cgo

package nativeplugin

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/window"
	"golang.org/x/sys/unix"
)

// What the fixture takes as an order to break, from the shell or the keyboard.
const (
	fixtureSegfault = "\x01"
	fixtureAbort    = "\x02"
	fixtureHang     = "\x03"
	fixtureKill     = "\x04"
	fixtureOverflow = "\x05"
)

// processTerminal is a terminal in its own process with a scripted shell.
type processTerminal struct {
	*terminalProcess
	t      *testing.T
	wake   chan struct{}
	events chan string

	output   []byte
	ended    bool
	typed    string
	sizes    [][4]uint32
	restarts int
	err      error // what ended the terminal
	canvas   bool  // a canvas measures the font
}

func openProcessTerminal(t *testing.T, flags ...string) (*processTerminal, error) {
	t.Helper()
	s := &processTerminal{t: t, wake: make(chan struct{}, 1), events: make(chan string, 16)}
	o := terminalFixture(t, "terminal_process", flags...)
	o.Selection.Session = "stream"
	o.SelectedFeatures, o.GrantedFeatures = TerminalRetainedText, TerminalRetainedText
	o.Wake = func() {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	o.Emit = func(event json.RawMessage) TerminalStatus {
		select {
		case s.events <- string(event):
			return TerminalOK
		default:
			return TerminalLater
		}
	}
	o.Stream = &TerminalStream{
		Read: func(dst []byte) (int, TerminalStatus) {
			n := copy(dst, s.output)
			s.output = s.output[n:]
			switch {
			case n > 0:
				return n, TerminalOK
			case s.ended:
				return 0, TerminalEOF
			}
			return 0, TerminalLater
		},
		Write: func(src []byte) (int, TerminalStatus) { s.typed += string(src); return len(src), TerminalOK },
		Resize: func(c, r, w, h uint32) TerminalStatus {
			s.sizes = append(s.sizes, [4]uint32{c, r, w, h})
			return TerminalOK
		},
	}
	executable, err := os.Executable()
	checkTerminal(t, err)
	o.Executable = executable
	p, err := openTerminalProcess(t.Context(), o)
	if err != nil {
		return nil, err
	}
	s.terminalProcess = p
	t.Cleanup(func() { checkTerminal(t, p.Close()) })
	return s, nil
}

func startProcessTerminal(t *testing.T, flags ...string) *processTerminal {
	t.Helper()
	s, err := openProcessTerminal(t, flags...)
	checkTerminal(t, err)
	checkTerminal(t, s.Mount())
	checkTerminal(t, s.Configure(json.RawMessage(`{"font":1}`)))
	checkTerminal(t, s.Viewport(testViewport(true)))
	checkTerminal(t, s.Start(nil))
	return s
}

// shown is the text of the frame on screen.
func (s *processTerminal) shown() string {
	if s.frame == nil {
		return ""
	}
	for _, op := range s.frame.paint {
		if len(op.lines) > 0 {
			return op.lines[0].text
		}
	}
	return ""
}

// until pumps whenever the terminal asks for it, as the desktop does, and answers
// for the canvas, which these tests do not have.
func (s *processTerminal) until(what string, done func() bool) {
	s.t.Helper()
	limit := time.NewTimer(20 * time.Second)
	defer limit.Stop()
	for {
		err := s.Pump(TerminalReadable, 1000)
		if restarted, ok := errors.AsType[*TerminalRestartedError](err); ok {
			s.t.Log(restarted)
			s.restarts++
		} else if err != nil {
			s.err = err
		}
		if !s.canvas {
			for _, cell := range s.cells {
				s.link.send(procCell, 0, appendFloats(appendWords(nil, cell.face), cell.size, 8, 20))
			}
			s.cells = nil
		}
		if done() {
			return
		}
		if s.err != nil {
			s.t.Fatalf("waiting for %s: %v", what, s.err)
		}
		select {
		case <-s.wake:
		case <-limit.C:
			s.t.Fatalf("no %s; shown %q, typed %q, restarts %d", what, s.shown(), s.typed, s.restarts)
		}
	}
}

func (s *processTerminal) show(output, want string) {
	s.t.Helper()
	s.output = append(s.output, output...)
	s.until(fmt.Sprintf("%q on screen", want), func() bool { return s.link != nil && s.shown() == want })
}

func waitClosed(t *testing.T, what string, c <-chan struct{}) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(20 * time.Second):
		t.Fatal("still waiting for " + what)
	}
}

func TestTerminalProcessLayout(t *testing.T) {
	compileNative(t, t.TempDir(), "terminal_process_layout")
}

func TestTerminalProcess(t *testing.T) {
	s := startProcessTerminal(t)
	s.show("first\nhello", "hello")
	if want := [][4]uint32{{80, 12, 1280, 480}}; !slices.Equal(s.sizes, want) {
		t.Fatalf("the shell got the sizes %v", s.sizes)
	}
	if caret, err := s.Caret(); err != nil || caret != (gfx.Rect{X: 4, Y: 5, Width: 8, Height: 20}) {
		t.Fatal(caret, err)
	}
	if text, err := s.Snapshot(1 << 10); err != nil || text != "hello" {
		t.Fatal(text, err)
	}
	if s.Features()&TerminalRetainedText == 0 || !errors.Is(s.Clear(), ErrTerminalFeature) {
		t.Fatal("wrong features")
	}

	s.output = []byte("?")
	s.until("the answer to the program", func() bool { return s.typed == "answer" })
	if !s.keyEvent(gfx.KeyEvent{Text: "k"}).Handled || s.keyEvent(gfx.KeyEvent{}).Handled {
		t.Fatal("wrong answer for a key")
	}
	state, err := s.textEvent(window.TextEvent{Kind: window.TextSetMarked, Text: "拼音"})
	if want := (window.TextRange{End: 6}); err != nil || state.Value != "拼音" || !state.Composing || state.Composition != want {
		t.Fatalf("composition %+v, %v", state, err)
	}
	_, err = s.textEvent(window.TextEvent{Kind: window.TextInsert, Text: "字"})
	checkTerminal(t, err)
	s.until("what was typed", func() bool { return s.typed == "answerk字" })

	link := s.link
	checkTerminal(t, s.BeginClose(1))
	checkTerminal(t, s.Close())
	waitClosed(t, "the process to end", link.dead)
	if !link.command.ProcessState.Success() || s.restarts != 0 {
		t.Fatalf("%s, %d restarts", link.command.ProcessState, s.restarts)
	}
}

// The desktop takes a few events at a time. None may be lost or overtake another.
func TestTerminalProcessEvents(t *testing.T) {
	s := startProcessTerminal(t)
	select {
	case event := <-s.events: // Start waited for it
		if event != `{"event":"ready"}` {
			t.Fatal(event)
		}
	default:
		t.Fatal("no event from Start")
	}
	s.output = []byte("!")
	next := 0
	s.until("100 events", func() bool {
		for {
			select {
			case event := <-s.events:
				if event != fmt.Sprintf(`{"n":%d}`, next) {
					t.Fatalf("event %d is %s", next, event)
				}
				next++
				continue
			default:
			}
			return next == 100
		}
	})
}

// More output than the window, all of it, and in order.
func TestTerminalProcessFlood(t *testing.T) {
	s := startProcessTerminal(t)
	var flood strings.Builder
	for i := range 200_000 {
		fmt.Fprintf(&flood, "line %d\n", i)
	}
	s.show(flood.String()+"end", "end")
	s.ended = true
	s.until("the end of the output", func() bool { return s.terminalProcess.ended })
}

func TestTerminalProcessCrash(t *testing.T) {
	kill := func(s *processTerminal) { checkTerminal(t, s.link.command.Process.Kill()) }
	size := func(rows uint32) [4]uint32 { return [4]uint32{80, rows, 1280, 480} }
	for _, tc := range []struct {
		name     string
		crash    func(*processTerminal)
		restarts int
		after    string
		sizes    [][4]uint32
	}{
		// The picture before the crash comes back and the program's question is not
		// answered a second time.
		{"killed", kill, 1, "beforemore", nil},
		{"key", func(s *processTerminal) { s.keyEvent(gfx.KeyEvent{Text: fixtureKill}) }, 1, "beforemore", nil},
		// Output that crashes the library does so again when it is shown again, and
		// is left out the second time. The program then has to draw its screen again.
		{"output", func(s *processTerminal) { s.output = []byte(fixtureSegfault) }, 2, "more", [][4]uint32{size(11), size(12)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := startProcessTerminal(t)
			s.show("?old\nbefore", "before")
			s.until("an answer", func() bool { return s.typed == "answer" })
			s.sizes = nil
			tc.crash(s)
			s.until("a new process", func() bool { return s.restarts == tc.restarts && s.link != nil })
			s.show("more", tc.after)
			if !slices.Equal(s.sizes, tc.sizes) {
				t.Fatalf("the shell got the sizes %v", s.sizes)
			}
			if s.keyEvent(gfx.KeyEvent{Text: "k"}); s.typed != "answer" && s.typed != "answerk" {
				t.Fatalf("the shell got %q", s.typed)
			}
			s.until("the key", func() bool { return s.typed == "answerk" })
			if s.restarts != tc.restarts {
				t.Fatalf("%d restarts", s.restarts)
			}
		})
	}
}

// A process that dies from a signal makes macOS say that Lithe quit unexpectedly.
func TestTerminalProcessCrashIsNoAppCrash(t *testing.T) {
	s := startProcessTerminal(t)
	for _, tc := range []struct{ key, signal string }{{fixtureSegfault, "segmentation fault"}, {fixtureAbort, "abort trap"}, {fixtureOverflow, "segmentation fault"}} {
		s.crashes, s.err = terminalCrashes{}, nil
		link, last := s.link, s.frame
		s.keyEvent(gfx.KeyEvent{Text: tc.key})
		s.until("the picture of a new process", func() bool { return s.frame != last })
		waitClosed(t, "the process to end", link.dead)
		if state := link.command.ProcessState; !state.Exited() || !strings.HasSuffix(link.err.Error(), "signal: "+tc.signal) {
			t.Errorf("want %s: %s, %v", tc.signal, state, link.err)
		}
	}
}

func TestTerminalProcessKeepsCrashing(t *testing.T) {
	s := startProcessTerminal(t)
	for range terminalMaxCrashes - 1 {
		last := s.frame
		s.keyEvent(gfx.KeyEvent{Text: fixtureKill})
		s.until("the picture of a new process", func() bool { return s.frame != last })
	}
	s.keyEvent(gfx.KeyEvent{Text: fixtureKill})
	s.until("the end of the terminal", func() bool { return s.err != nil })
	if !strings.Contains(s.err.Error(), "keeps ending") || s.restarts != terminalMaxCrashes-1 {
		t.Fatalf("%v after %d restarts", s.err, s.restarts)
	}
	checkTerminal(t, s.Close())
}

func TestTerminalProcessHang(t *testing.T) {
	defer func(limit time.Duration) { terminalHangLimit = limit }(terminalHangLimit)
	terminalHangLimit = 2 * time.Second
	s := startProcessTerminal(t)
	s.show("before", "before")
	stuck := s.link
	begin := time.Now()
	s.keyEvent(gfx.KeyEvent{Text: fixtureHang})
	s.keyEvent(gfx.KeyEvent{Text: "lost"})
	checkTerminal(t, s.Configure(json.RawMessage(`{}`)))
	if took := time.Since(begin); took > terminalHangLimit/2 {
		t.Fatalf("a stuck library held up the UI thread for %v", took)
	}
	s.until("a new process", func() bool { return s.restarts == 1 && s.link != nil })
	if waitClosed(t, "the stuck process to end", stuck.dead); !errors.Is(stuck.err, errTerminalStuck) {
		t.Fatal(stuck.err)
	}
	s.show("more", "beforemore")
}

func TestTerminalProcessCloseStuck(t *testing.T) {
	s := startProcessTerminal(t)
	s.keyEvent(gfx.KeyEvent{Text: fixtureHang})
	link := s.link
	checkTerminal(t, s.Close())
	waitClosed(t, "the stuck process to end", link.dead)
}

func TestTerminalProcessAdmission(t *testing.T) {
	for _, tc := range []struct {
		flag string
		want error
	}{{"-DBROKEN_OPEN", ErrLaunch}, {"-DOTHER_VIVA", ErrTerminalViva}} {
		if _, err := openProcessTerminal(t, tc.flag); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", tc.flag, err)
		}
	}
	s, err := openProcessTerminal(t, "-DUNSUPPORTED")
	checkTerminal(t, err)
	checkTerminal(t, s.Mount())
	checkTerminal(t, s.Viewport(testViewport(true)))
	if err := s.Start(nil); err == nil || !strings.Contains(err.Error(), "not available to a terminal in its own process") {
		t.Fatal(err)
	}
}

// A process whose library is stuck still ends with a desktop that is gone.
func TestTerminalProcessOutlivesNoDesktop(t *testing.T) {
	const role = "LITHE_TEST_TERMINAL_DESKTOP"
	if os.Getenv(role) != "" {
		s := startProcessTerminal(t)
		s.keyEvent(gfx.KeyEvent{Text: fixtureHang})
		fmt.Printf("terminal %d\n", s.link.command.Process.Pid)
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil { // until it is killed
			t.Error(err)
		}
		return
	}
	executable, err := os.Executable()
	checkTerminal(t, err)
	desktop := exec.CommandContext(t.Context(), executable, "-test.run=^"+t.Name()+"$", "-test.timeout=60s")
	desktop.Env = append(os.Environ(), role+"=1")
	desktop.Stderr = os.Stderr
	stdin, err := desktop.StdinPipe()
	checkTerminal(t, err)
	stdout, err := desktop.StdoutPipe()
	checkTerminal(t, err)
	checkTerminal(t, desktop.Start())
	defer func() {
		if err := stdin.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			t.Error(err)
		}
	}()
	pid := 0
	for lines := bufio.NewScanner(stdout); pid == 0 && lines.Scan(); {
		if _, err := fmt.Sscanf(lines.Text(), "terminal %d", &pid); err != nil {
			t.Log(lines.Text())
		}
	}
	queue, err := unix.Kqueue()
	checkTerminal(t, err)
	defer func() { checkTerminal(t, unix.Close(queue)) }()
	var exit unix.Kevent_t
	unix.SetKevent(&exit, pid, unix.EVFILT_PROC, unix.EV_ADD)
	exit.Fflags = unix.NOTE_EXIT
	if _, err = unix.Kevent(queue, []unix.Kevent_t{exit}, nil, nil); pid == 0 || err != nil {
		t.Fatalf("terminal process %d: %v", pid, err)
	}
	checkTerminal(t, desktop.Process.Kill())
	if err := desktop.Wait(); err == nil {
		t.Error("the desktop ended by itself")
	}
	limit := unix.NsecToTimespec(int64(20 * time.Second))
	n, err := unix.Kevent(queue, nil, []unix.Kevent_t{exit}, &limit)
	for errors.Is(err, unix.EINTR) {
		n, err = unix.Kevent(queue, nil, []unix.Kevent_t{exit}, &limit)
	}
	if n != 1 || err != nil {
		t.Errorf("the terminal process outlived the desktop: %v", err)
		checkTerminal(t, syscall.Kill(pid, syscall.SIGKILL))
	}
}

func testFrameMessage() []byte {
	b := appendFloats(nil, 1, 2, 3, 4)
	b = appendWords(b, 0, uint32(gfx.RoleTerminal), 1, 8, 5, 5) // caret status, role, cursor, text flags, label, operations
	b = append(b, "Label\x00\x00\x00"...)
	b = append(appendFloats(appendWords(b, procPaintRect), 0, 0, 10, 10), 1, 2, 3, 255)
	b = appendWords(appendFloats(appendWords(b, procPaintClip), 0, 0, 10, 10, 2), 1)
	b = appendWords(appendFloats(appendWords(b, procPaintGrid), 13, 8), 0, 1, 1)
	b = appendWords(appendFloats(appendWords(b, 7, 0), 0, 0, 100, 20), 5, 1)
	b = append(b, "hello\x00\x00\x00"...)
	b = append(appendWords(b, 0, 5, 5, 0), 9, 8, 7, 255, 0, 0, 0, 0)
	b = appendWords(b, 0)
	b = appendWords(b, procPaintUnclip)
	return appendFloats(appendWords(b, procPaintImage, 1, 0), 0, 0, 10, 10)
}

func TestTerminalProcessFrameMessage(t *testing.T) {
	message := testFrameMessage()
	frame, err := decodeTerminalFrame(message, nil)
	if err != nil || frame.label != "Label" || len(frame.paint) < 3 {
		t.Fatalf("%+v, %v", frame, err)
	}
	for n := range len(message) {
		if _, err := decodeTerminalFrame(message[:n], nil); err == nil {
			t.Fatalf("accepted the first %d of %d bytes", n, len(message))
		}
	}
	for at := range message { // must not panic, whatever it says
		for _, b := range []byte{0, 1, 0x7f, 0x80, 0xff} {
			broken := slices.Clone(message)
			broken[at] = b
			_, err := decodeTerminalFrame(broken, nil)
			if err != nil && !errors.Is(err, errTerminalMessage) {
				t.Fatal(err)
			}
		}
	}
	link := &terminalLink{wake: func() {}, images: map[uint64]gfx.Bitmap{}, hang: time.AfterFunc(time.Hour, func() {})}
	defer link.hang.Stop()
	for kind := range uint32(256) {
		if err := link.receive(kind, 0, 0, []byte{1}); err == nil && kind != procInput && kind != procEvent && kind != procFailed {
			t.Errorf("message %d with one byte was accepted", kind)
		}
	}
}
