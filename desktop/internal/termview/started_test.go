package termview

import (
	"errors"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
)

type pidFakeShell struct {
	fakeShell
	pid int
}

func (s *pidFakeShell) PID() int { return s.pid }

func TestViewStartedReportsPIDOnce(t *testing.T) {
	var cfg localshell.Config
	fake := &pidFakeShell{fakeShell: fakeShell{done: make(chan struct{})}, pid: 4321}
	var calls []int
	var errs []error
	view := testView(Config{
		Messages: Messages{
			SessionEnded:       "ended",
			SessionEndedStatus: func(int) string { return "ended" },
			StartFailed:        func(reason string) string { return reason },
		},
		Started: func(pid int, err error) {
			calls = append(calls, pid)
			errs = append(errs, err)
		},
		start: func(c localshell.Config) (shell, error) {
			cfg = c
			return fake, nil
		},
	})
	view.Start()
	if len(calls) != 1 || calls[0] != 4321 || errs[0] != nil {
		t.Fatalf("Started calls = %v errs = %v, want [4321] [nil]", calls, errs)
	}
	if cfg.Args != nil {
		t.Fatalf("unexpected args %v", cfg.Args)
	}
	close(fake.done)
	view.Pump()
	view.Close()
	if len(calls) != 1 {
		t.Fatalf("Started fired %d times, want 1", len(calls))
	}
}

func TestViewStartedFiresBeforeExitedOnSpawnFailure(t *testing.T) {
	wantErr := errors.New("boom")
	var order []string
	var gotErr error
	view := testView(Config{
		Messages: Messages{
			SessionEnded:       "ended",
			SessionEndedStatus: func(int) string { return "ended" },
			StartFailed:        func(reason string) string { return reason },
		},
		Started: func(pid int, err error) {
			if pid != 0 {
				t.Errorf("Started pid = %d, want 0 on failure", pid)
			}
			gotErr = err
			order = append(order, "started")
		},
		Exited: func(*int) {
			order = append(order, "exited")
		},
		start: func(localshell.Config) (shell, error) {
			return nil, wantErr
		},
	})
	view.Start()
	view.Close()
	if !errors.Is(gotErr, wantErr) {
		t.Fatalf("Started err = %v, want %v", gotErr, wantErr)
	}
	if len(order) != 2 || order[0] != "started" || order[1] != "exited" {
		t.Fatalf("callback order = %v, want [started exited]", order)
	}
}

func TestViewStartedReportsClosedWhenClosedWhileLaunching(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	woke := make(chan struct{}, 1)
	var calls int
	var gotErr error
	fake := &pidFakeShell{fakeShell: fakeShell{done: make(chan struct{})}, pid: 9876}
	view := testView(Config{
		Notify: func() {
			select {
			case woke <- struct{}{}:
			default:
			}
		},
		Started: func(pid int, err error) {
			calls++
			if pid != 0 {
				t.Errorf("Started pid = %d, want 0 on Close", pid)
			}
			gotErr = err
		},
		start: func(localshell.Config) (shell, error) {
			close(entered)
			<-release
			return fake, nil
		},
	})
	view.Start()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("start hook did not begin")
	}
	closed := view.Close()
	if calls != 1 || !errors.Is(gotErr, ErrClosed) {
		t.Fatalf("Started calls = %d err = %v, want 1 ErrClosed", calls, gotErr)
	}
	close(fake.done)
	close(release)
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not finish after releasing start hook")
	}
	view.Pump()
	if calls != 1 {
		t.Fatalf("Started fired %d times after Close+Pump, want 1", calls)
	}
}
