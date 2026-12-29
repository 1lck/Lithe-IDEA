package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
)

type closedWindowKernel struct {
	*controllableStopBackendKernel
	packageDir   string
	destroys     atomic.Int32
	removedEarly atomic.Bool
}

func (k *closedWindowKernel) DestroyPluginBackend(context.Context, string) (core.PluginBackendDestroyReceipt, error) {
	if _, err := os.Stat(k.packageDir); err != nil {
		k.removedEarly.Store(true)
	}
	return core.PluginBackendDestroyReceipt{State: "stopped", Destroyed: k.destroys.Add(1) > 1}, nil
}

// A window can lose its UI subscription before another window even starts
// uninstalling. The first failed destruction still belongs to the original Core.
func TestPluginUninstallAfterPeerUnsubscribed(t *testing.T) {
	for _, role := range []string{"language", "host"} {
		t.Run(role, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			root, prefs := t.TempDir(), newPluginSnapshotStore(t)
			id := buildBackendFixturePluginID
			if role == "language" {
				id = "io.github.example.closed-language"
				writeTxServerExecutable(t, writeTxPluginPackage(t, root, id, "1.0.0", txLanguageManifest(id, "TxLang"), false))
			} else {
				installBuildBackendFixturePackage(t, root, id, "1.0.0", "fixture-maven", "Fixture Maven", "pom.xml")
			}
			if err := pluginstate.New(prefs).SetEnabled(id, true); err != nil {
				t.Fatal(err)
			}
			kernel := &closedWindowKernel{
				controllableStopBackendKernel: &controllableStopBackendKernel{testKernel: &testKernel{Client: core.NewClient()}},
				packageDir:                    filepath.Join(root, id, "1.0.0"),
			}
			a := newHarnessWithOptions(t, Options{Kernel: kernel, PluginKernel: kernel, PluginRoot: root, Store: prefs}).app
			newPeer := func(root string) *App {
				k := &testKernel{Client: core.NewClient()}
				return newHarnessWithOptions(t, Options{Kernel: k, PluginKernel: k, PluginRoot: root, Store: prefs}).app
			}
			b, unrelated := newPeer(root), newPeer(t.TempDir())
			// Even after a failed assertion, release the original owner's retained session.
			t.Cleanup(func() {
				cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := a.plugins.StopDisplaced(cleanup, id, nil); err != nil {
					t.Errorf("owner cleanup: %v", err)
				}
				if got := kernel.destroys.Load(); got > 2 {
					t.Errorf("confirmed destruction was repeated: %d attempts", got)
				}
			})
			if role == "language" {
				entries, err := a.plugins.Manager.Installed()
				if err != nil {
					t.Fatal(err)
				}
				language, err := a.plugins.StartLanguageServer(ctx, entries, "txlang", pluginservice.BackendRequest{Architecture: core.PluginArchitecture(), ProjectCodeAllowed: true})
				if err != nil || language == nil {
					t.Fatalf("start language server: %v", err)
				}
				if err := a.plugins.StopLanguageServer(ctx, language); err == nil {
					t.Fatal("negative destruction receipt accepted")
				}
			} else {
				backend, err := a.plugins.Host.EnsureBackend(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				if err := backend.WaitReady(ctx); err != nil {
					t.Fatal(err)
				}
				a.plugins.Host.Stop(id)
			}
			if got := kernel.destroys.Load(); got != 1 {
				t.Fatalf("initial destruction attempts = %d, want 1", got)
			}
			a.unsubscribeSettings()
			stop := func(window *App) {
				t.Helper()
				server, native := window.detachPluginPrograms(id)
				if err := window.plugins.StopDisplaced(ctx, id, server, native); err != nil {
					t.Fatal(err)
				}
			}
			stop(unrelated)
			if got := kernel.destroys.Load(); got != 1 {
				t.Fatalf("different root retried destruction: %d attempts", got)
			}
			server, native := b.detachPluginPrograms(id)
			if err := b.plugins.Uninstall(ctx, id, server, native); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(kernel.packageDir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("uninstall left the package: %v", err)
			}
			if got := kernel.destroys.Load(); got != 2 {
				t.Fatalf("uninstall missed the closed window: %d destruction attempts, want 2", got)
			}
			if kernel.removedEarly.Load() {
				t.Fatal("uninstall removed files before confirmed destruction")
			}
			stop(b)
		})
	}
}
