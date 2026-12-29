package workbench

import (
	"context"
	"errors"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestRetiredPluginWindowWaitsForLaunchesAndStaysClosed(t *testing.T) {
	root := t.TempDir()
	preferences := newPluginSnapshotStore(t)
	newTab := func() *App {
		kernel := &testKernel{Client: core.NewClient()}
		return newHarnessWithOptions(t, Options{Kernel: kernel, PluginKernel: kernel, PluginRoot: root, Store: preferences}).app
	}
	a, b := newTab(), newTab()
	id := buildBackendFixturePluginID
	started, finish, err := a.buildProviderLaunches.begin(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	a.unsubscribeSettings()
	if !errors.Is(started.Err(), context.Canceled) {
		t.Fatal("closing the tab did not cancel its launch")
	}
	for _, launches := range []*pluginLaunches{&a.buildProviderLaunches, &a.pluginDiscoveryLaunches} {
		launches.allow(id)
		if _, _, err := launches.begin(t.Context(), id); !errors.Is(err, buildprovider.ErrClosed) {
			t.Fatalf("closed tab admitted a new launch: %v", err)
		}
	}
	peers := b.retiredPluginPeers(nil)
	if len(peers) != 1 {
		t.Fatalf("pending peers=%d", len(peers))
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := peers[0].stop(ctx, id, b.recordEngineFact); !errors.Is(err, context.Canceled) {
		t.Fatalf("uninstall lost the in-flight launch: %v", err)
	}
	finish(context.Canceled)
	if len(b.retiredPluginPeers(nil)) != 0 {
		t.Fatal("retained a window with no pending launches or sessions")
	}
	if _, done, err := b.buildProviderLaunches.begin(t.Context(), id); err != nil {
		t.Fatal(err)
	} else {
		done(nil)
	}
}

func TestRetiredPluginWindowConsumesLaunchErrorOnce(t *testing.T) {
	var launches pluginLaunches
	id := "example"
	_, finish, err := launches.begin(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	wait := launches.stop(id)
	refused := errors.New("launch refused")
	finish(refused)
	if err := wait(t.Context()); !errors.Is(err, refused) {
		t.Fatalf("stop lost the pending launch error: %v", err)
	}
	if err := launches.stop(id)(t.Context()); err != nil {
		t.Fatalf("retry reused a completed launch error: %v", err)
	}
}
