package pluginservice

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// The launching window can leave the peer list while Core is starting its
// process. The shared preparation barrier must then own any late reply.
func TestUninstallRetainsLateBackendStartFromOtherWindow(t *testing.T) {
	const id = "dev.lithe.test.managed-environment"
	manifest, _, pkg := runtimeFixture(t)
	root, prefs := t.TempDir(), store.At(t.TempDir())
	installed := installRuntimeFixture(t, root, pkg, manifest)
	k := &runtimeResolverKernel{Client: core.NewClient(), queues: make(map[string]chan core.BackendEvent)}
	owner, err := Open(k, prefs, root)
	if err != nil {
		t.Fatal(err)
	}
	other, err := OpenAnother(k, prefs, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Manager.SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	entered, done := make(chan struct{}), make(chan struct{})
	k.start = func(work context.Context, _ core.PluginBackendStart) error {
		close(entered)
		select {
		case <-work.Done():
			// Native creation succeeded even though the caller cancelled.
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	var canDispose atomic.Bool
	var refused, destroyed atomic.Int32
	k.destroy = func(context.Context, string) error {
		if !canDispose.Load() {
			refused.Add(1)
			return context.DeadlineExceeded
		}
		destroyed.Add(1)
		return nil
	}
	var started *BackendSession
	var startErr error
	go func() {
		defer close(done)
		started, startErr = other.Host.EnsureBackend(ctx, id)
	}()
	t.Cleanup(func() {
		cancel()
		joinRuntimeWorker(t, done, "late backend start")
		canDispose.Store(true)
		other.Host.StopAll()
	})
	select {
	case <-entered:
	case <-done:
		t.Fatalf("launch ended before Core start: %v", startErr)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	err = owner.Uninstall(ctx, id, nil)
	waitRuntimeSignal(t, ctx, done, "cancelled backend start")
	if started != nil || startErr == nil || other.Host.Running(id) != nil {
		t.Fatalf("published a cancelled start, session=%v err=%v", started != nil, startErr)
	}
	if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil || refused.Load() == 0 {
		t.Fatalf("uninstall=%v, want failed process disposal, refusals=%d", err, refused.Load())
	}
	if _, err := os.Stat(installed); err != nil {
		t.Fatalf("removed a package that still owns a process: %v", err)
	}
	canDispose.Store(true)
	if err := owner.Uninstall(ctx, id, nil); err != nil {
		t.Fatalf("retry uninstall: %v", err)
	}
	if _, err := os.Stat(installed); !errors.Is(err, os.ErrNotExist) || destroyed.Load() != 1 {
		t.Fatalf("retry package stat=%v successful disposals=%d, want one", err, destroyed.Load())
	}
}
