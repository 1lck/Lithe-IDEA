package workbench

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"weak"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
)

// A later uninstall can start after the window left settingsWindows.live.
// Keep only outstanding launches and process identities, never the project,
// its native window, or a callback to its service.
var retiredPluginWindows sync.Map // *retiredPluginWindow -> struct{}

type retiredPluginWindow struct {
	root     string
	tab      weak.Pointer[App]
	sessions *pluginbackend.RetiredSessions
	launches map[string][]<-chan struct{}
	pending  atomic.Int32
}

func (w *retiredPluginWindow) release() {
	if w.pending.Add(-1) == 0 {
		retiredPluginWindows.Delete(w)
	}
}

// seal cannot be undone by enabling a plugin in a surviving tab.
func (r *pluginLaunches) seal(w *retiredPluginWindow) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sealed = true
	for launch, id := range r.active {
		w.pending.Add(1)
		launch.retired = w
		w.launches[id] = append(w.launches[id], launch.done)
		launch.cancel()
	}
}

// Called once on the UI thread under settingsWindows before a live tab
// disappears. No process or event pump is awaited under that lock.
func (a *App) retirePluginPrograms() {
	if a.plugins == nil {
		return
	}
	a.retainWindowProviders()
	w := &retiredPluginWindow{root: a.plugins.NormalizedRoot(), tab: weak.Make(a), launches: make(map[string][]<-chan struct{})}
	// The runner and this publication each hold one reference. A launch
	// can complete as soon as we unlock its table, even before Store.
	w.pending.Store(2)
	a.pluginDiscoveryLaunches.seal(w)
	a.buildProviderLaunches.seal(w)
	w.sessions = a.plugins.Backend.Retire(w.release)
	retiredPluginWindows.Store(w, struct{}{})
	w.release()
}

// Take this snapshot after the live one. A concurrent retirement can be
// present in both, so leave tabs already covered by a window to its owners.
func (a *App) retiredPluginPeers(live []*App) []*retiredPluginWindow {
	if a.plugins == nil {
		return nil
	}
	root := a.plugins.NormalizedRoot()
	covered := make(map[*App]bool)
	windows := make(map[*windowSessions]bool)
	for _, tab := range append(a.everyTab(), live...) {
		covered[tab] = true
		if tab.sessions != nil {
			windows[tab.sessions] = true
		}
	}
	var peers []*retiredPluginWindow
	retiredPluginWindows.Range(func(key, _ any) bool {
		w := key.(*retiredPluginWindow)
		if w.root == root {
			if tab := w.tab.Value(); tab == nil || (!covered[tab] && !windows[tab.sessions]) {
				peers = append(peers, w)
			}
		}
		return true
	})
	return peers
}

func (w *retiredPluginWindow) stop(ctx context.Context, id string, facts pluginbackend.LogFacts) error {
	for _, done := range w.launches[id] {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if tab := w.tab.Value(); tab != nil {
		return errors.Join(tab.closePluginProviders(ctx, id), tab.plugins.StopDisplaced(ctx, id, nil))
	}
	return w.sessions.StopOrphans(ctx, id, facts)
}
