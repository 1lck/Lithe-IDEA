package pluginservice

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// A terminal event ends the pump. The process still owns its files until
// destroy succeeds, even if the session was detached before uninstall began.
type retainedBackendKernel struct {
	*idleWaitKernel
	canDispose atomic.Bool
	refused    atomic.Int32
	disposed   atomic.Int32
}

func (k *retainedBackendKernel) DestroyPluginBackend(context.Context, string) (core.PluginBackendDestroyReceipt, error) {
	if !k.canDispose.Load() {
		k.refused.Add(1)
		return core.PluginBackendDestroyReceipt{}, context.DeadlineExceeded
	}
	k.disposed.Add(1)
	return core.PluginBackendDestroyReceipt{State: "stopped", Destroyed: true}, nil
}

func TestUninstallRetainsUndisposedBackendAcrossDetach(t *testing.T) {
	const id = "dev.lithe.test.retained-backend"
	for _, path := range []string{"active", "detach", "detach all", "idle"} {
		t.Run(path, func(t *testing.T) {
			k := &retainedBackendKernel{idleWaitKernel: newIdleWaitKernel()}
			root := t.TempDir()
			service, err := Open(k, store.At(t.TempDir()), root)
			if err != nil {
				t.Fatal(err)
			}
			installTxFixture(t, root, id)
			files := []string{
				filepath.Join(root, id, "1.0.0", pluginpkg.ManifestFile),
				filepath.Join(pluginpkg.DataRoot(root, id), "cache"),
			}
			if err := os.MkdirAll(files[1], 0o700); err != nil {
				t.Fatal(err)
			}

			serveCtx, stop := context.WithCancel(t.Context())
			session := &BackendSession{
				host: service.Host, PluginID: id, Session: pluginbackend.Session{ID: "retained-session"},
				cancel: stop, done: make(chan struct{}), changed: make(chan struct{}),
			}
			service.Host.mu.Lock()
			service.Host.sessions[id] = session
			service.Host.mu.Unlock()
			go session.serve(serveCtx)
			t.Cleanup(func() {
				stop()
				close(k.idle)
				select {
				case <-session.done:
				case <-time.After(stopDeadline):
					t.Error("backend pump did not finish")
				}
			})
			select {
			case <-k.waiting:
			case <-time.After(stopDeadline):
				t.Fatal("backend pump never entered its event wait")
			}
			switch path {
			case "detach":
				service.Host.Stop(id)
			case "detach all":
				service.Host.StopAll()
			case "idle":
				service.Host.detachIfSame(session)()
			}

			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			err = service.Uninstall(ctx, id, nil)
			if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil || k.refused.Load() == 0 {
				t.Fatalf("uninstall returned %v, want Core's failed disposal, refusals %d", err, k.refused.Load())
			}
			if service.Host.Running(id) != nil {
				t.Fatal("an undisposed backend remained routable")
			}
			for _, file := range files {
				if _, err := os.Stat(file); err != nil {
					t.Fatalf("failed disposal must preserve %s: %v", file, err)
				}
			}

			k.canDispose.Store(true)
			if err := service.Uninstall(ctx, id, nil); err != nil {
				t.Fatalf("uninstall retry: %v", err)
			}
			for _, file := range files {
				if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("successful uninstall left %s: %v", file, err)
				}
			}
			if err := service.StopDisplaced(ctx, id, nil); err != nil {
				t.Fatal(err)
			}
			if got := k.disposed.Load(); got != 1 {
				t.Fatalf("successful destructions = %d, want exactly one", got)
			}
		})
	}
}

// A version replacement can time out between detaching the old session
// and seeing the pump end. Keep the handle for cleanup but reject new calls.
func TestDetachedBackendIsUnroutableBeforePumpExits(t *testing.T) {
	service, _ := lifecycleService(t)
	old := runningBackend(service, "example", func() {})
	old.functions["fixture.echo"] = true
	defer service.Host.StopAll()
	changed := old.changed
	old.markDetached()
	select {
	case <-changed:
	default:
		t.Error("detaching did not wake waiting callers")
	}
	release := service.holdRuntimeStop(old.PluginID)
	defer release()

	if service.Host.Running(old.PluginID) != nil || len(service.Host.RunningPlugins()) != 0 {
		t.Error("detached session still advertised")
	}
	if got, err := service.Host.EnsureBackend(t.Context(), old.PluginID); got != nil || err == nil {
		t.Error("EnsureBackend handed the old session to a new caller")
	}
	if err := old.WaitReady(t.Context()); !errors.Is(err, ErrBackendSuperseded) {
		t.Error("detached session is still ready")
	}
	submitted := false
	_, err := old.invoke(t.Context(), "fixture.echo", nil, func(string) (string, error) {
		submitted = true
		return "", errors.New("unexpected request")
	})
	if submitted || err == nil {
		t.Error("a caller holding the old handle could submit new work")
	}
}

// A plugin can provide both a language server and a backend. Calls must
// lose access to its ready backend before the first blocking Core stop.
func TestStopDisplacedDetachesBackendBeforeLanguageShutdown(t *testing.T) {
	kernel := &gatedStopKernel{
		fakeKernel:  &fakeKernel{},
		stopStarted: make(chan struct{}),
		releaseStop: make(chan struct{}),
	}
	service, err := Open(kernel, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const id = "dev.lithe.test.displaced"
	backend := runningBackend(service, id, func() {})
	language := &LanguageSession{PluginID: id, Session: pluginbackend.Session{ID: "language"}}
	service.registerLanguageSession(language)

	ctx, cancel := context.WithTimeout(t.Context(), stopDeadline)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- service.StopDisplaced(ctx, id, language) }()
	select {
	case <-kernel.stopStarted:
		if service.Host.Running(id) != nil {
			t.Error("backend still advertised while Core is stopping the plugin")
		}
		if got, err := service.Host.EnsureBackend(ctx, id); got != nil || !errors.Is(err, ErrRuntimeBusy) {
			t.Errorf("EnsureBackend returned %v, want the lifecycle barrier to reject the call", err)
		}
		if err := backend.WaitReady(ctx); !errors.Is(err, ErrBackendSuperseded) {
			t.Errorf("captured backend still usable during shutdown: %v", err)
		}
	case <-ctx.Done():
		t.Error("no session entered Core stop")
	}
	close(kernel.releaseStop)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("plugin shutdown did not finish")
	}
}
