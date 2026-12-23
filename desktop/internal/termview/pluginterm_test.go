package termview

import (
	"errors"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shellkind"
)

// fakeShell is a shell the test drives: output is what the next Drain returns, input
// keeps what the view wrote, and kind and busy are what the shell reports.
type fakeShell struct {
	output []byte
	input  []byte
	done   chan struct{}
	err    error
	kind   shellkind.Kind
	busy   bool
}

func (s *fakeShell) Drain(dst []byte) []byte {
	dst = append(dst, s.output...)
	s.output = nil
	return dst
}
func (s *fakeShell) Write(p []byte) bool {
	s.input = append(s.input, p...)
	return true
}
func (s *fakeShell) Resize(int, int)       {}
func (s *fakeShell) Done() <-chan struct{} { return s.done }
func (s *fakeShell) Err() error            { return s.err }
func (s *fakeShell) Close() {
	if s.done != nil {
		select {
		case <-s.done:
		default:
			close(s.done)
		}
	}
}
func (s *fakeShell) Busy() bool           { return s.busy }
func (s *fakeShell) Kind() shellkind.Kind { return s.kind }

type exitStatus int

func (e exitStatus) Error() string   { return "exit" }
func (e exitStatus) ExitStatus() int { return int(e) }

func newFakeView(fake *fakeShell, config Config, started *localshell.Config) *View {
	config.Messages = Messages{
		SessionEnded:       "ended",
		SessionEndedStatus: func(status int) string { return "ended with status" },
		StartFailed:        func(reason string) string { return reason },
	}
	config.start = func(c localshell.Config) (shell, error) {
		*started = c
		return fake, nil
	}
	return testView(config)
}

// A view with an owner reports the program's end once, with its status, does not
// restart on Enter, and keeps the output as a plain-text snapshot.
func TestOwnedViewReportsItsEndOnceAndKeepsRetainedText(t *testing.T) {
	var started localshell.Config
	shell := &fakeShell{done: make(chan struct{}), output: []byte("hello\r\nworld\r\n"), err: exitStatus(3)}
	var statuses []int
	view := newFakeView(shell, Config{
		Shell: "tool", Args: []string{}, Env: func(Program) []string { return []string{"A=1"} }, Unset: []string{"B"}, Dir: "/work",
		Prefill: "old line 1\nold line 2",
		Exited: func(status *int) {
			if status == nil {
				statuses = append(statuses, -1)
				return
			}
			statuses = append(statuses, *status)
		},
	}, &started)
	view.ensureStarted()
	if started.Shell != "tool" || started.Args == nil || len(started.Args) != 0 || started.Env[0] != "A=1" || started.Unset[0] != "B" || started.Dir != "/work" {
		t.Fatalf("start config = %+v", started)
	}
	close(shell.done)
	view.Pump()
	view.Pump()
	if len(statuses) != 1 || statuses[0] != 3 {
		t.Fatalf("exit statuses = %v", statuses)
	}
	if view.restart() {
		t.Fatal("an owned view restarted on its own")
	}
	text := view.RetainedText(1 << 20)
	for _, want := range []string{"old line 1", "old line 2", "hello", "world"} {
		if !strings.Contains(text, want) {
			t.Fatalf("retained text lacks %q: %q", want, text)
		}
	}
	if strings.Index(text, "old line 2") > strings.Index(text, "hello") {
		t.Fatalf("the prefill must come before the new run: %q", text)
	}
	if view.RetainedText(0) != "" {
		t.Fatal("a zero budget retained text")
	}
	cut := view.RetainedText(5)
	if len(cut) > 5 || !strings.HasSuffix(strings.TrimRight(text, "\n "), strings.TrimRight(cut, "\n ")) {
		t.Fatalf("budgeted snapshot = %q of %q", cut, text)
	}
}

func TestRetainedTextNeverSplitsACharacter(t *testing.T) {
	var started localshell.Config
	shell := &fakeShell{done: make(chan struct{}), output: []byte("ab你好")}
	view := newFakeView(shell, Config{Shell: "tool"}, &started)
	view.ensureStarted()
	view.Pump()
	for budget := 1; budget < 12; budget++ {
		got := view.RetainedText(budget)
		if !strings.HasSuffix(got, "好") && got != "" && !strings.HasSuffix(strings.TrimSpace(got), "好") {
			t.Fatalf("budget %d: %q", budget, got)
		}
		for _, r := range got {
			if r == '�' {
				t.Fatalf("budget %d split a character: %q", budget, got)
			}
		}
	}
}

func TestStartFailureIsAnExitOfAnOwnedView(t *testing.T) {
	failed := false
	view := testView(Config{Shell: "missing", Messages: Messages{StartFailed: func(reason string) string { return reason }}, Exited: func(status *int) { failed = status == nil }, start: func(localshell.Config) (shell, error) {
		return nil, errors.New("not found")
	}})
	view.ensureStarted()
	if !failed {
		t.Fatal("a program that cannot start was not reported as ended")
	}
}

// A shell that starts on a fallback (on Windows, the inbox ConPTY in place of the one the
// client carries) runs as usual, and the log is told why it runs degraded.
func TestAShellStartedOnAFallbackIsLoggedAndKeepsRunning(t *testing.T) {
	reason := errors.New("conpty: install conpty.dll: access denied")
	var failures []Failure
	fake := &fakeShell{done: make(chan struct{})}
	view := testView(Config{Shell: "tool", Args: []string{}, Failed: func(f Failure) { failures = append(failures, f) },
		start: func(config localshell.Config) (shell, error) {
			config.Degraded(reason)
			return fake, nil
		}})
	t.Cleanup(func() { view.Close() })
	view.ensureStarted()
	if view.shell != fake || view.ended {
		t.Fatal("a shell started on a fallback did not run in the view")
	}
	want := Failure{Event: eventBackgroundFailed, Operation: operationConPTY, Warn: true, Err: reason}
	if len(failures) != 1 || failures[0] != want {
		t.Fatalf("the view logged %+v, want %+v", failures, want)
	}
}
