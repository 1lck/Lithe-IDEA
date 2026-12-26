package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// stopDeadline bounds how long a stop may take before the test calls it stuck. The real
// stop must finish in a few milliseconds; the Core idle bound it must not wait for is 5 s,
// so this deadline sits well between the two without being a measurement.
const stopDeadline = 2 * time.Second

// idleWaitKernel models how Core answers WaitBackendEvents: the call returns only when a
// lifecycle event is queued or Core's own idle bound passes. Cancelling the caller's
// context does not wake it, because Core's cancellation is a flag that nothing re-reads
// while the wait sleeps. The test closes idle to stand for the idle bound elapsing.
type idleWaitKernel struct {
	*fakeKernel
	waiting  chan struct{}
	stopping chan struct{}
	idle     chan struct{}
	once     struct{ waiting, stopping sync.Once }
}

func newIdleWaitKernel() *idleWaitKernel {
	return &idleWaitKernel{
		fakeKernel: &fakeKernel{},
		waiting:    make(chan struct{}),
		stopping:   make(chan struct{}),
		idle:       make(chan struct{}),
	}
}

func (k *idleWaitKernel) WaitBackendEvents(_ context.Context, _ string, _ int) ([]core.BackendEvent, error) {
	k.once.waiting.Do(func() { close(k.waiting) })
	select {
	case <-k.stopping:
		return []core.BackendEvent{{Type: "stateChanged", State: "stopped"}}, nil
	case <-k.idle:
		return nil, nil
	}
}

// StopPluginBackend queues the lifecycle event that wakes a blocked wait.
func (k *idleWaitKernel) StopPluginBackend(context.Context, string, int) (core.PluginBackendStopReceipt, error) {
	k.once.stopping.Do(func() { close(k.stopping) })
	return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
}

// Closing the client ends every plugin backend. A backend whose serve loop sits in a Core
// event wait must end when it is asked to stop, not when the wait's idle bound passes.
func TestStopAllWakesABackendBlockedInTheCoreEventWait(t *testing.T) {
	kernel := newIdleWaitKernel()
	service, err := Open(kernel, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	serveCtx, cancel := context.WithCancel(context.Background())
	session := &BackendSession{
		host: service.Host, PluginID: "dev.lithe.test.slow-stop", Session: pluginbackend.Session{ID: "session-slow-stop"},
		cancel: cancel, done: make(chan struct{}),
		functions: map[string]bool{}, waiters: map[string]chan core.BackendEvent{}, progress: map[string]func(json.RawMessage){},
		changed: make(chan struct{}),
	}
	service.Host.mu.Lock()
	service.Host.sessions[session.PluginID] = session
	service.Host.mu.Unlock()
	go session.serve(serveCtx)
	// Release the modelled idle bound last so that a failing run does not leave the serve
	// goroutine blocked after the test returns.
	t.Cleanup(func() {
		close(kernel.idle)
		select {
		case <-session.done:
		case <-time.After(stopDeadline):
			t.Error("the backend serve loop did not end during cleanup")
		}
	})

	select {
	case <-kernel.waiting:
	case <-time.After(stopDeadline):
		t.Fatal("the serve loop never reached the Core event wait")
	}
	stopped := make(chan struct{})
	go func() {
		service.Host.StopAll()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(stopDeadline):
		t.Fatal("StopAll waited for the Core event wait's idle bound instead of waking it")
	}
	if !session.isEnded() {
		t.Fatal("StopAll returned before the backend session ended")
	}
}

type failingWaitKernel struct {
	*fakeKernel
	wait func(ctx context.Context) ([]core.BackendEvent, error)
}

func (k *failingWaitKernel) WaitBackendEvents(ctx context.Context, _ string, _ int) ([]core.BackendEvent, error) {
	return k.wait(ctx)
}

func TestBackendSessionServeReportsUnexpectedErrorAndSkipsStopCancellation(t *testing.T) {
	unexpectedErr := errors.New("event stream broken")
	for _, tc := range []struct {
		name          string
		cancelContext bool
		waitErr       error
		events        []core.BackendEvent
		wantReported  string
	}{
		{name: "unexpected error", waitErr: unexpectedErr, wantReported: unexpectedErr.Error()},
		{name: "deadline exceeded", waitErr: context.DeadlineExceeded, wantReported: context.DeadlineExceeded.Error()},
		{name: "unexpected cancellation", waitErr: context.Canceled, wantReported: context.Canceled.Error()},
		{name: "malformed host request", events: []core.BackendEvent{{Type: pluginbackend.EventHostRequestCancelled, Result: json.RawMessage(`{"hostRequestID":`)}}, wantReported: "invalid hostRequestCancelled payload"},
		{name: "host stop cancellation", cancelContext: true, waitErr: context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kernel := &failingWaitKernel{
				fakeKernel: &fakeKernel{},
				wait: func(context.Context) ([]core.BackendEvent, error) {
					return tc.events, tc.waitErr
				},
			}
			service, err := Open(kernel, store.At(t.TempDir()), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			var mu sync.Mutex
			var reported []error
			service.BackendIssue = func(_ context.Context, err error) {
				mu.Lock()
				reported = append(reported, err)
				mu.Unlock()
			}
			serveCtx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancelContext {
				cancel()
			}
			session := &BackendSession{
				host:      service.Host,
				PluginID:  "dev.lithe.test.serve-issue",
				Session:   pluginbackend.Session{ID: "session-serve-issue"},
				cancel:    cancel,
				done:      make(chan struct{}),
				functions: map[string]bool{},
				waiters:   map[string]chan core.BackendEvent{},
				progress:  map[string]func(json.RawMessage){},
				changed:   make(chan struct{}),
			}
			service.Host.mu.Lock()
			service.Host.sessions[session.PluginID] = session
			service.Host.mu.Unlock()

			go session.serve(serveCtx)
			select {
			case <-session.done:
			case <-time.After(stopDeadline):
				t.Fatal("backend serve loop did not finish before deadline")
			}

			mu.Lock()
			defer mu.Unlock()
			if tc.wantReported == "" {
				if len(reported) != 0 {
					t.Fatalf("reported = %v, want none", reported)
				}
				return
			}
			if len(reported) != 1 || !strings.Contains(reported[0].Error(), tc.wantReported) {
				t.Fatalf("reported = %v, want error containing %q", reported, tc.wantReported)
			}
		})
	}
}
