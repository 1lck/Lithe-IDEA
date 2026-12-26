package pluginservice

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

type gatedStopKernel struct {
	*fakeKernel
	stopStarted  chan struct{}
	releaseStop  chan struct{}
	startedOnce  sync.Once
	failDispose  atomic.Bool
	stopCalls    atomic.Int32
	destroyCalls atomic.Int32
}

func (k *gatedStopKernel) StopPluginBackend(ctx context.Context, _ string, _ int) (core.PluginBackendStopReceipt, error) {
	k.stopCalls.Add(1)
	k.startedOnce.Do(func() { close(k.stopStarted) })
	select {
	case <-k.releaseStop:
	case <-ctx.Done():
		return core.PluginBackendStopReceipt{}, ctx.Err()
	}
	return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
}

func (k *gatedStopKernel) DestroyPluginBackend(context.Context, string) (core.PluginBackendDestroyReceipt, error) {
	k.destroyCalls.Add(1)
	if k.failDispose.Load() {
		return core.PluginBackendDestroyReceipt{}, errors.New("destroy refused")
	}
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
}

func TestStopLanguageServerSerializesConcurrentAndMultiTabTeardown(t *testing.T) {
	kernel := &gatedStopKernel{
		fakeKernel:  &fakeKernel{},
		stopStarted: make(chan struct{}),
		releaseStop: make(chan struct{}),
	}
	service, err := Open(kernel, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	temporary := filepath.Join(t.TempDir(), "ls-scratch")
	if err := os.MkdirAll(temporary, 0o700); err != nil {
		t.Fatal(err)
	}
	session := &LanguageSession{
		PluginID:   "org.example.lsp",
		LanguageID: "fixture",
		ContextID:  "ctx-1",
		Session:    pluginbackend.Session{ID: "session-concurrent-1"},
		temporary:  temporary,
	}
	service.registerLanguageSession(session)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	errs := make(chan error, 3)
	go func() { errs <- service.StopLanguageServer(ctx, session) }()
	select {
	case <-kernel.stopStarted:
	case <-ctx.Done():
		t.Fatal("first StopLanguageServer never entered Core stop")
	}

	go func() { errs <- service.StopLanguageServer(ctx, session) }()
	go func() { errs <- service.StopDisplaced(ctx, session.PluginID, session) }()

	cancelledCtx, cancelWaiter := context.WithCancel(context.Background())
	cancelWaiter()
	if err := service.StopLanguageServer(cancelledCtx, session); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled StopLanguageServer = %v, want context.Canceled", err)
	}

	close(kernel.releaseStop)
	for completed := range cap(errs) {
		select {
		case err := <-errs:
			if err != nil {
				t.Errorf("concurrent teardown returned error: %v", err)
			}
		case <-ctx.Done():
			t.Fatalf("only %d of %d concurrent teardowns returned: %v", completed, cap(errs), ctx.Err())
		}
	}

	if kernel.stopCalls.Load() != 1 || kernel.destroyCalls.Load() != 1 {
		t.Fatalf("Core calls = (stop:%d, destroy:%d), want (1, 1)", kernel.stopCalls.Load(), kernel.destroyCalls.Load())
	}
	if _, err := os.Stat(temporary); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary directory remained after disposal: %v", err)
	}
	if found, _ := service.languageSession(session.PluginID, session.LanguageID, session.ContextID); found != nil {
		t.Fatalf("disposed session remained registered: %+v", found)
	}

	if err := service.stopPlugin(ctx, session.PluginID, session); err != nil {
		t.Fatalf("repeat stopPlugin: %v", err)
	}
	if err := service.StopLanguageServer(ctx, session); err != nil {
		t.Fatalf("repeat StopLanguageServer: %v", err)
	}
	if kernel.stopCalls.Load() != 1 || kernel.destroyCalls.Load() != 1 {
		t.Fatalf("idempotent repeats called Core again: (stop:%d, destroy:%d)", kernel.stopCalls.Load(), kernel.destroyCalls.Load())
	}
}

func TestStopLanguageServerRetriesAfterFailedDisposal(t *testing.T) {
	kernel := &gatedStopKernel{
		fakeKernel:  &fakeKernel{},
		stopStarted: make(chan struct{}),
		releaseStop: make(chan struct{}),
	}
	kernel.failDispose.Store(true)
	close(kernel.releaseStop)

	service, err := Open(kernel, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	temporary := filepath.Join(t.TempDir(), "ls-retry")
	if err := os.MkdirAll(temporary, 0o700); err != nil {
		t.Fatal(err)
	}
	session := &LanguageSession{
		PluginID:   "org.example.lsp",
		LanguageID: "fixture",
		ContextID:  "ctx-2",
		Session:    pluginbackend.Session{ID: "session-retry-1"},
		temporary:  temporary,
	}
	service.registerLanguageSession(session)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := service.StopLanguageServer(ctx, session); err == nil {
		t.Fatal("failed disposal succeeded")
	}
	if _, err := os.Stat(temporary); err != nil {
		t.Fatalf("failed disposal removed temporary directory: %v", err)
	}
	if found, _ := service.languageSession(session.PluginID, session.LanguageID, session.ContextID); found != session {
		t.Fatalf("failed disposal unregistered session: %+v", found)
	}

	kernel.failDispose.Store(false)
	if err := service.StopLanguageServer(ctx, session); err != nil {
		t.Fatalf("retry StopLanguageServer: %v", err)
	}
	if kernel.stopCalls.Load() != 2 || kernel.destroyCalls.Load() != 2 {
		t.Fatalf("after retry Core calls = (stop:%d, destroy:%d), want (2, 2)", kernel.stopCalls.Load(), kernel.destroyCalls.Load())
	}
	if _, err := os.Stat(temporary); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary directory remained after successful retry: %v", err)
	}
	if err := service.StopLanguageServer(ctx, session); err != nil {
		t.Fatalf("post-retry repeat StopLanguageServer: %v", err)
	}
	if kernel.stopCalls.Load() != 2 || kernel.destroyCalls.Load() != 2 {
		t.Fatalf("post-retry repeat called Core again: (stop:%d, destroy:%d)", kernel.stopCalls.Load(), kernel.destroyCalls.Load())
	}
}

// A new generation can take over routing before the old one releases its
// workspace. Uninstall and retention must still see the old owner.
func TestStopLanguageServerRetainsSupersededOwner(t *testing.T) {
	kernel := &gatedStopKernel{fakeKernel: &fakeKernel{}, stopStarted: make(chan struct{}), releaseStop: make(chan struct{})}
	close(kernel.releaseStop)
	service, err := Open(kernel, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const id = "org.example.lsp"
	start := func(name string) *LanguageSession {
		t.Helper()
		session := &LanguageSession{
			PluginID: id, LanguageID: "fixture", ContextID: "ctx",
			Session: pluginbackend.Session{ID: name}, workspace: t.TempDir(),
			temporary: filepath.Join(t.TempDir(), "scratch"),
		}
		if err := os.Mkdir(session.temporary, 0o700); err != nil {
			t.Fatal(err)
		}
		service.registerLanguageSession(session)
		return session
	}
	old := start("old")
	kernel.failDispose.Store(true)
	if err := service.StopLanguageServer(t.Context(), old); err == nil {
		t.Fatal("expected disposal refusal")
	}
	next := start("next")
	if got, _ := service.languageSession(id, "fixture", "ctx"); got != next {
		t.Fatal("new generation unreachable")
	}
	if keys := service.activeLanguageServerWorkspaceKeys(id, "fixture"); len(keys) != 2 {
		t.Errorf("prune would miss a live workspace: %v", keys)
	}
	kernel.failDispose.Store(false)
	if err := service.StopDisplaced(t.Context(), id, nil); err != nil {
		t.Fatal(err)
	}
	for _, session := range []*LanguageSession{old, next} {
		if _, err := os.Stat(session.temporary); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("session %s not collected: %v", session.Session.ID, err)
		}
	}
	if got := kernel.destroyCalls.Load(); got != 3 {
		t.Fatalf("destroy calls=%d, want 3", got)
	}
	if keys := service.activeLanguageServerWorkspaceKeys(id, "fixture"); len(keys) != 0 {
		t.Fatal("disposed sessions still tracked")
	}
}

type idleLanguageKernel struct {
	*gatedStopKernel
	waiting chan struct{}
	calls   atomic.Int32
}

func (k *idleLanguageKernel) WaitBackendEvents(ctx context.Context, _ string, _ int) ([]core.BackendEvent, error) {
	if k.calls.Add(1) != 1 {
		return nil, errors.New("wait resumed after teardown")
	}
	close(k.waiting)
	<-ctx.Done()
	return nil, ctx.Err()
}

// Closing all tabs of a peer leaves the service as the last owner. There
// is no window left to cancel an idle event wait before requesting disposal.
func TestStopLanguageServerCancelsIdleWaitAfterPeerClosure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		kernel := &idleLanguageKernel{
			gatedStopKernel: &gatedStopKernel{fakeKernel: &fakeKernel{}, stopStarted: make(chan struct{}), releaseStop: make(chan struct{})},
			waiting:         make(chan struct{}),
		}
		close(kernel.releaseStop)
		service := &Service{Backend: pluginbackend.New(kernel, nil)}
		session := &LanguageSession{PluginID: "org.example.lsp", LanguageID: "fixture", Session: pluginbackend.Session{ID: "idle-peer"}}
		service.registerLanguageSession(session)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		finished := make(chan error, 1)
		go func() { finished <- service.ServeLanguageSession(ctx, session, nil) }()
		<-kernel.waiting
		if err := service.StopLanguageServer(ctx, session); err != nil {
			t.Fatalf("idle event wait blocked disposal: %v", err)
		}
		synctest.Wait()
		select {
		case err := <-finished:
			if err != nil {
				t.Errorf("intentional stop failed: %v", err)
			}
		default:
			t.Fatal("event reader is still running after disposal")
		}
		if err := service.ServeLanguageSession(ctx, session, nil); err != nil {
			t.Fatalf("late serve: %v", err)
		}
		// A callback may have passed the reader's cancellation check
		// just before the last owner stopped the session.
		service.observeLanguage(session, core.BackendEvent{Type: "stateChanged", State: "ready"})
		if session.state != "stopped" {
			t.Fatalf("late event changed final state to %q", session.state)
		}
		if kernel.calls.Load() != 1 || kernel.destroyCalls.Load() != 1 {
			t.Fatalf("waits=%d destroys=%d", kernel.calls.Load(), kernel.destroyCalls.Load())
		}
	})
}
