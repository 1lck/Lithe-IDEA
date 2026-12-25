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

// Model a change after session selection but before dispatch. Producing the
// arguments is the last part of preparing a VCS request.
type vcsArgumentChange func()

func (change vcsArgumentChange) MarshalJSON() ([]byte, error) {
	change()
	return []byte("{}"), nil
}

type vcsDisposalKernel struct {
	*buildBackendTestKernel
	mode     string
	attempts atomic.Int32
	requests atomic.Int32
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

func (k *vcsDisposalKernel) RequestPluginVcs(context.Context, core.PluginVcsRequest) (string, error) {
	k.requests.Add(1)
	return "", errors.New("fixture received the request")
}

func (k *vcsDisposalKernel) DestroyPluginBackend(context.Context, string) (core.PluginBackendDestroyReceipt, error) {
	first := k.attempts.Add(1) == 1
	if first && (k.mode == "startup" || k.mode == "negotiation" || k.mode == "refresh" || k.mode == "replacement") {
		return core.PluginBackendDestroyReceipt{}, errors.New("first disposal failed")
	}
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
}

func TestVcsDisposalRetriedBeforeRemovingPlugin(t *testing.T) {
	for _, mode := range []string{"startup", "negotiation", "refresh", "replacement", "reopen", "live", "revoked", "reload", "closed-peer", "live-peer", "closing-peer", "closed-first", "live-first"} {
		t.Run(mode, func(t *testing.T) {
			kernel := &vcsDisposalKernel{buildBackendTestKernel: &buildBackendTestKernel{testKernel: &testKernel{Client: core.NewClient()}}, mode: mode}
			if mode == "closed-peer" || mode == "closed-first" {
				kernel.mode = "startup"
			}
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
			if mode == "closing-peer" {
				// A peer may discover this window just before its native loop ends,
				// then suppress launches after the last UI callback has returned.
				kernel.mu.Lock()
				kernel.onStartBackend = func(context.Context, string) error {
					h.app.unsubscribeSettings()
					return nil
				}
				kernel.mu.Unlock()
			}
			client, err := start()
			if mode == "closing-peer" {
				if client != nil {
					_ = client.Close(ctx)
					t.Fatal("late startup published a provider after peer closure")
				}
				// Sealing cancels an active handshake. A ready handshake
				// can race that cancellation and reach the closed table.
				rejected := errors.Is(err, buildprovider.ErrClosed) || errors.Is(err, context.Canceled)
				if !rejected || kernel.attempts.Load() != 1 {
					t.Fatalf("late provider cleanup: %v, attempts=%d", err, kernel.attempts.Load())
				}
				return
			}
			closedFirst := mode == "closed-first" || mode == "live-first"
			if mode == "closed-peer" || mode == "live-peer" || closedFirst {
				want := int32(0)
				if mode == "closed-peer" || mode == "closed-first" {
					want = 1
					if client != nil || err == nil {
						t.Fatal("failed startup published a client")
					}
				} else if client == nil || err != nil {
					t.Fatalf("start live provider: %v", err)
				}
				if got := kernel.attempts.Load(); got != want {
					t.Fatalf("before peer closure: %d attempts, want %d", got, want)
				}
				otherKernel := &testKernel{Client: core.NewClient()}
				other := newHarnessWithOptions(t, Options{Kernel: otherKernel, PluginKernel: otherKernel, PluginRoot: h.app.plugins.Root, Store: h.store, Languages: []string{"zh-Hans"}})
				if closedFirst {
					h.app.unsubscribeSettings()
				}
				_, stop := other.app.detachPluginPrograms(id)
				if !closedFirst {
					h.app.unsubscribeSettings()
				}
				if err := stop(ctx); err != nil {
					t.Fatal(err)
				}
				if got := kernel.attempts.Load(); got != want+1 {
					t.Fatalf("peer closure left a VCS owner: %d attempts, want %d", got, want+1)
				}
				return
			}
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
				if mode == "revoked" || mode == "reload" {
					expected := buildprovider.ErrClosed
					change := vcsArgumentChange(func() { sessions.detach(true) })
					if mode == "revoked" {
						expected = errVcsSafeMode
						change = func() { p.trust.codeAllowed.Store(false) }
					}
					call := vcsCall{window: window, operation: "status", root: root, arguments: change, timeout: time.Second}
					_, _, err := h.app.runVcs(ctx, h.app.kernel, p, sessions, call)
					if !errors.Is(err, expected) || kernel.requests.Load() != 0 {
						t.Fatalf("obsolete VCS call reached the provider: %v, calls=%d", err, kernel.requests.Load())
					}
					return
				}
				if mode == "live" {
					call := vcsCall{window: window, operation: "status", root: root, arguments: struct{}{}, timeout: time.Second}
					if _, _, err := h.app.runVcs(ctx, h.app.kernel, p, sessions, call); err == nil || kernel.requests.Load() != 1 {
						t.Fatalf("fixture did not receive the first request: %v", err)
					}
					_, stop := h.app.detachLocalPluginPrograms(id)
					// Client.Close runs later on a worker. A queued call can
					// still see the healthy session during that interval.
					_, _, err := h.app.runVcs(ctx, h.app.kernel, p, sessions, call)
					if stopErr := stop(ctx); stopErr != nil {
						t.Fatal(stopErr)
					}
					if !errors.Is(err, buildprovider.ErrClosed) || kernel.requests.Load() != 1 {
						t.Fatalf("a detached provider accepted a new request: %v, calls=%d", err, kernel.requests.Load())
					}
					return
				}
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
