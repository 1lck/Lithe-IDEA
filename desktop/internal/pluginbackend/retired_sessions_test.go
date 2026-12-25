package pluginbackend

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"weak"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestRetiredSessionsRetryAfterOriginalRunnerIsGone(t *testing.T) {
	kernel := &fakeKernel{plan: packagedPlan(), started: core.PluginBackendStarted{SessionID: "old"}, destroyReceipt: &core.PluginBackendDestroyReceipt{}}
	runner := New(kernel, nil)
	request := startRequest(backendPackage(t))
	session, err := runner.Start(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	var released atomic.Int32
	retired := runner.Retire(func() { released.Add(1) })
	if _, err := runner.Start(t.Context(), request); err == nil || len(kernel.startedHistory) != 1 {
		t.Fatal("retired window started a new process")
	}
	if err := runner.Stop(t.Context(), session); err == nil || released.Load() != 0 {
		t.Fatal("negative receipt released the process")
	}
	// Simulate collection without relying on GC or a finalizer deadline.
	retired.runner = weak.Pointer[Runner]{}
	kernel.destroyReceipt = nil
	if err := retired.StopOrphans(t.Context(), "another"); err != nil || kernel.destroyCalls != 1 {
		t.Fatalf("unrelated cleanup touched the process: %v", err)
	}
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() {
			if err := retired.StopOrphans(t.Context(), request.PluginID); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Go(func() {
		if err := runner.Stop(t.Context(), session); err != nil {
			t.Error(err)
		}
	})
	workers.Wait()
	if released.Load() != 1 || kernel.destroyCalls != 2 {
		t.Fatalf("releases=%d destroys=%d", released.Load(), kernel.destroyCalls)
	}
}

type retiringKernel struct {
	*fakeKernel
	retire func()
}

func (k *retiringKernel) StartPluginBackend(ctx context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error) {
	k.retire()
	return k.fakeKernel.StartPluginBackend(ctx, request)
}

func TestRetiredSessionsWaitForStartsInCore(t *testing.T) {
	for _, fail := range []bool{false, true} {
		kernel := &retiringKernel{fakeKernel: &fakeKernel{plan: packagedPlan(), started: core.PluginBackendStarted{SessionID: "pending"}}}
		if fail {
			kernel.startErr = errors.New("start refused")
		}
		runner := New(kernel, nil)
		request := startRequest(backendPackage(t))
		released := 0
		var retired *RetiredSessions
		kernel.retire = func() {
			retired = runner.Retire(func() { released++ })
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if err := retired.StopOrphans(ctx, request.PluginID); !errors.Is(err, context.Canceled) || released != 0 {
				t.Fatalf("forgot an in-flight launch: %v", err)
			}
		}
		_, err := runner.Start(t.Context(), request)
		if !errors.Is(err, kernel.startErr) {
			t.Fatal(err)
		}
		if err := retired.StopOrphans(t.Context(), request.PluginID); err != nil {
			t.Fatal(err)
		}
		if released != 1 || kernel.destroyed == fail {
			t.Fatalf("failed start=%t releases=%d destroyed=%t", fail, released, kernel.destroyed)
		}
	}
}

// Only the private server directory follows an orphan. Other provider
// directories can still be in use by another session after disposal.
func TestRetiredSessionsRemoveOnlyTheDisposedServerDirectory(t *testing.T) {
	kernel := &fakeKernel{plan: packagedPlan(), started: core.PluginBackendStarted{SessionID: "server"}, destroyReceipt: &core.PluginBackendDestroyReceipt{}}
	runner := New(kernel, nil)
	request := startRequest(backendPackage(t))
	request.ServerTemporaryDirectory = t.TempDir()
	request.TemporaryDirectory = t.TempDir()
	if _, err := runner.Start(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	released := 0
	retired := runner.Retire(func() { released++ })
	retired.runner = weak.Pointer[Runner]{}
	if err := retired.StopOrphans(t.Context(), request.PluginID); err == nil || released != 0 {
		t.Fatal("negative receipt released the process")
	}
	if _, err := os.Stat(request.ServerTemporaryDirectory); err != nil {
		t.Fatalf("server directory lost before confirmation: %v", err)
	}
	kernel.destroyReceipt = nil
	if err := retired.StopOrphans(t.Context(), request.PluginID); err != nil || released != 1 {
		t.Fatalf("releases=%d cleanup=%v", released, err)
	}
	if _, err := os.Stat(request.ServerTemporaryDirectory); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("server directory still present: %v", err)
	}
	if _, err := os.Stat(request.TemporaryDirectory); err != nil {
		t.Fatalf("shared directory removed: %v", err)
	}
}
