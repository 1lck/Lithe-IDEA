package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type vcsDisposalKernel struct {
	*buildBackendTestKernel
	mode     string
	attempts atomic.Int32
}

func (k *vcsDisposalKernel) WaitBackendEvents(ctx context.Context, id string, wait int) ([]core.BackendEvent, error) {
	if k.mode == "startup" {
		return nil, errors.New("provider exited before initialize")
	}
	events, err := k.buildBackendTestKernel.WaitBackendEvents(ctx, id, wait)
	if err != nil || k.mode == "negotiation" {
		return events, err
	}
	return append([]core.BackendEvent{{Type: "vcsProvider", Result: json.RawMessage(`{"vcs":"fakevcs"}`)}}, events...), nil
}

func (k *vcsDisposalKernel) DestroyPluginBackend(context.Context, string) (core.PluginBackendDestroyReceipt, error) {
	if k.attempts.Add(1) == 1 {
		return core.PluginBackendDestroyReceipt{}, errors.New("first disposal failed")
	}
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
}

func TestVcsDisposalRetriedBeforeRemovingPlugin(t *testing.T) {
	for _, mode := range []string{"startup", "negotiation", "refresh", "replacement", "reopen"} {
		t.Run(mode, func(t *testing.T) {
			kernel := &vcsDisposalKernel{buildBackendTestKernel: &buildBackendTestKernel{testKernel: &testKernel{Client: core.NewClient()}}, mode: mode}
			if mode == "replacement" {
				kernel.onStartBackend = func(_ context.Context, id string) error {
					if kernel.startCount(id) > 1 {
						return errors.New("previous handle is still in use")
					}
					return nil
				}
			}
			h := providerTestsHarnessWith(t, vcsFixtureManifest, kernel)
			root := t.TempDir()
			h.open(root)
			p := h.app.project
			const id = "dev.lithe.test.provider-tests"
			window := vcsWindow{PluginID: id, Version: "1.0.0", Directory: filepath.Join(h.app.plugins.Root, id, "1.0.0"), Manifest: json.RawMessage(vcsFixtureManifest), Vcs: "fakevcs"}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			uri, err := h.app.kernel.PluginDocumentURI(ctx, root, "auto")
			if err != nil {
				t.Fatal(err)
			}
			sessions := p.vcs.runtime()
			start := func() (*buildprovider.Client, error) {
				return sessions.session(ctx, h.app, p, uri, window, core.PluginSettingsState{}, nil)
			}
			if mode == "reopen" {
				_, stop := h.app.detachLocalPluginPrograms(id)
				if err := stop(ctx); err != nil {
					t.Fatal(err)
				}
				root = t.TempDir()
				h.app.openProjectHere(root)
				h.settle()
				if h.app.project == nil || h.app.project == p {
					t.Fatal("the new project was not opened")
				}
				p = h.app.project
				sessions = p.vcs.runtime()
				uri, err = h.app.kernel.PluginDocumentURI(ctx, root, "auto")
				if err != nil {
					t.Fatal(err)
				}
				// A stale request must stop before creating any files or launching a process.
				window.Manifest = nil
				if client, err := start(); client != nil || !errors.Is(err, buildprovider.ErrClosed) {
					t.Fatalf("project switch reopened launch admission during removal: %v", err)
				}
				return
			}
			client, err := start()
			if mode == "startup" || mode == "negotiation" {
				if err == nil || client != nil {
					t.Fatalf("invalid provider published: %v", err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := client.Close(ctx); err != nil {
						t.Errorf("cleanup: %v", err)
					}
				}()
				if mode == "refresh" {
					h.app.invalidateVcs(p)
					h.settle()
				} else {
					// The event loop has ended, but Core still owns the native process.
					client.Observe(core.BackendEvent{Type: "stateChanged", State: "stopped"})
					if next, err := start(); err == nil || next != nil || kernel.startCount(id) != 1 {
						t.Fatal("replaced the existing provider without confirming disposal")
					}
				}
			}
			if got := kernel.attempts.Load(); got != 1 {
				t.Fatalf("expected one failed disposal, got %d", got)
			}
			_, stop := h.app.detachLocalPluginPrograms(id)
			if err := stop(ctx); err != nil {
				t.Fatal(err)
			}
			if got := kernel.attempts.Load(); got != 2 {
				t.Fatalf("uninstall forgot the provider after failed disposal: %d attempts", got)
			}
		})
	}
}
