package workbench

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// pluginLaunches owns native starts until they either publish a process or finish
// cleaning it up. stop closes admission before cancelling starts; its waiter must
// finish before the plugin's executable or state can be removed.
type pluginLaunches struct {
	sealed  bool
	mu      sync.Mutex
	blocked map[string]bool
	active  map[*pluginLaunch]string
}

type pluginLaunch struct {
	retired *retiredPluginWindow
	cancel  context.CancelFunc
	done    chan struct{}
	err     error
}

func (r *pluginLaunches) begin(ctx context.Context, id string) (context.Context, func(error), error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sealed || r.blocked[id] {
		return nil, nil, buildprovider.ErrClosed
	}
	ctx, cancel := context.WithCancel(ctx)
	launch := &pluginLaunch{cancel: cancel, done: make(chan struct{})}
	if r.active == nil {
		r.active = make(map[*pluginLaunch]string)
	}
	r.active[launch] = id
	return ctx, func(err error) {
		cancel()
		r.mu.Lock()
		// Cancellation and admission refusal are expected during uninstall. A
		// different error may include failed process cleanup and prevents deletion.
		if err != context.Canceled && err != context.DeadlineExceeded && err != buildprovider.ErrClosed {
			launch.err = err
		}
		// Stop already holds each launch it must wait for. A later retry
		// checks the surviving process owners, not an old launch error.
		delete(r.active, launch)
		close(launch.done)
		retired := launch.retired
		launch.retired = nil
		r.mu.Unlock()
		if retired != nil {
			retired.release()
		}
	}, nil
}

func (r *pluginLaunches) stop(id string) func(context.Context) error {
	r.mu.Lock()
	if r.blocked == nil {
		r.blocked = make(map[string]bool)
	}
	r.blocked[id] = true
	var pending []*pluginLaunch
	for launch, owner := range r.active {
		if owner == id {
			launch.cancel()
			pending = append(pending, launch)
		}
	}
	r.mu.Unlock()
	return func(ctx context.Context) error {
		var failures []error
		for _, launch := range pending {
			select {
			case <-launch.done:
				failures = append(failures, launch.err)
			case <-ctx.Done():
				return errors.Join(append(failures, ctx.Err())...)
			}
		}
		return errors.Join(failures...)
	}
}

func (r *pluginLaunches) allow(id string) {
	r.mu.Lock()
	delete(r.blocked, id)
	r.mu.Unlock()
}

type pluginClient struct {
	table  map[string]*buildprovider.Client
	key    string
	client *buildprovider.Client
}

// takePluginClients snapshots native handles belonging to id. A failed stop
// keeps its handle registered so retrying uninstall must stop it again.
func takePluginClients(clients map[string]*buildprovider.Client, id string) []pluginClient {
	var taken []pluginClient
	for key, client := range clients {
		if strings.HasPrefix(key, id+"\x00") {
			taken = append(taken, pluginClient{table: clients, key: key, client: client})
		}
	}
	return taken
}

func stopPluginClients(ctx context.Context, mu *sync.Mutex, clients []pluginClient) error {
	var failures []error
	for _, owned := range clients {
		if err := owned.client.Close(ctx); err != nil {
			failures = append(failures, err)
			continue
		}
		mu.Lock()
		if owned.table[owned.key] == owned.client {
			delete(owned.table, owned.key)
		}
		mu.Unlock()
	}
	return errors.Join(failures...)
}

func (r *buildRuntime) detachPlugin(id string) func(context.Context) error {
	r.mu.Lock()
	clients := append(takePluginClients(r.providers, id), takePluginClients(r.shared, id)...)
	r.mu.Unlock()
	return func(ctx context.Context) error { return stopPluginClients(ctx, &r.mu, clients) }
}

func (r *vcsRuntime) detachPlugin(id string) func(context.Context) error {
	r.mu.Lock()
	clients := takePluginClients(r.clients, id)
	r.mu.Unlock()
	return func(ctx context.Context) error { return stopPluginClients(ctx, &r.mu, clients) }
}

// detachPluginPrograms takes native handles across the current window and any
// independent native windows sharing the same plugin root, suppresses concurrent
// launches everywhere immediately, and returns the current tab's language server
// along with a bounded stop function awaiting all tabs and peer windows.
// Note: 卸载约束见 .agents/notes/implemented/bug-fix/2026-11-13-viva-plugin-install-enables-and-uninstall-cleans-state.md。
func (a *App) detachPluginPrograms(id string) (*pluginservice.LanguageSession, func(context.Context) error) {
	currentServer, stopLocal := a.detachLocalPluginPrograms(id)
	peers, peerApps := a.peerPluginWindows()
	retired := a.retiredPluginPeers(peerApps)
	var peerWaits []func(context.Context) error
	for _, peer := range peerApps {
		peerWaits = append(peerWaits, peer.suppressPluginLaunches(id)...)
	}
	return currentServer, func(ctx context.Context) error {
		var failures []error
		failures = append(failures, stopLocal(ctx))
		for _, wait := range peerWaits {
			failures = append(failures, wait(ctx))
		}
		for _, w := range retired {
			failures = append(failures, w.stop(ctx, id, a.recordEngineFact))
		}
		type peerDetach struct {
			peer   peerPluginWindow
			ch     chan peerDetachResult
			postTo func(*App)
		}
		dispatched := make([]peerDetach, 0, len(peers))
		for _, peer := range peers {
			ch := make(chan peerDetachResult, 1)
			var once sync.Once
			postTo := func(target *App) {
				target.post(func(win *App) {
					once.Do(func() {
						if win.plugins == nil {
							ch <- peerDetachResult{}
							return
						}
						server, stopTabs := win.detachLocalPluginPrograms(id)
						ch <- peerDetachResult{service: win.plugins, server: server, stop: stopTabs}
					})
				})
			}
			postTo(peer.app)
			dispatched = append(dispatched, peerDetach{peer: peer, ch: ch, postTo: postTo})
		}
		for _, item := range dispatched {
			res, ok := awaitPeerDetach(ctx, item.peer, item.ch, item.postTo, id, &failures)
			if !ok {
				continue
			}
			if res.stop != nil {
				failures = append(failures, res.stop(ctx))
			}
			if res.service != nil {
				failures = append(failures, res.service.StopDisplaced(ctx, id, res.server))
			}
		}
		return errors.Join(failures...)
	}
}

type peerDetachResult struct {
	service *pluginservice.Service
	server  *pluginservice.LanguageSession
	stop    func(context.Context) error
}

type peerSubscription struct {
	app *App
	sub *settingsSubscription
}

type peerPluginWindow struct {
	app  *App
	sub  *settingsSubscription
	subs []peerSubscription
}

func (a *App) peerPluginWindows() ([]peerPluginWindow, []*App) {
	if a.plugins == nil {
		return nil, nil
	}
	localTabs := make(map[*App]bool)
	localSessions := make(map[*windowSessions]bool)
	for _, tab := range a.everyTab() {
		localTabs[tab] = true
		if tab.sessions != nil {
			localSessions[tab.sessions] = true
		}
	}
	settingsWindows.Lock()
	defer settingsWindows.Unlock()
	var peerApps []*App
	bySession := make(map[*windowSessions]int)
	var peers []peerPluginWindow
	for target, sub := range settingsWindows.live {
		if sub == nil || target.plugins == nil || localTabs[target] {
			continue
		}
		if target.sessions != nil && localSessions[target.sessions] {
			continue
		}
		if target.plugins.NormalizedRoot() != a.plugins.NormalizedRoot() {
			continue
		}
		select {
		case <-sub.done:
			continue
		default:
		}
		peerApps = append(peerApps, target)
		if target.sessions == nil {
			peers = append(peers, peerPluginWindow{
				app:  target,
				sub:  sub,
				subs: []peerSubscription{{app: target, sub: sub}},
			})
			continue
		}
		if idx, exists := bySession[target.sessions]; exists {
			peers[idx].subs = append(peers[idx].subs, peerSubscription{app: target, sub: sub})
			continue
		}
		bySession[target.sessions] = len(peers)
		peers = append(peers, peerPluginWindow{
			app:  target,
			sub:  sub,
			subs: []peerSubscription{{app: target, sub: sub}},
		})
	}
	return peers, peerApps
}

func awaitPeerDetach(ctx context.Context, peer peerPluginWindow, ch <-chan peerDetachResult, postTo func(*App), id string, failures *[]error) (peerDetachResult, bool) {
	activeSub := peer.sub
	posted := map[*App]bool{peer.app: true}
	for {
		select {
		case res := <-ch:
			return res, true
		case <-activeSub.done:
			var next *peerSubscription
			for i := range peer.subs {
				candidate := &peer.subs[i]
				select {
				case <-candidate.sub.done:
				default:
					next = candidate
				}
				if next != nil {
					break
				}
			}
			if next != nil {
				activeSub = next.sub
				if !posted[next.app] && postTo != nil {
					posted[next.app] = true
					postTo(next.app)
				}
				continue
			}
			select {
			case res := <-ch:
				return res, true
			default:
			}
			// No UI loop can detach this window now. Services may be
			// shared, but each tab owns its own retired providers.
			seen := make(map[*pluginservice.Service]bool)
			for _, tab := range peer.closedTabs() {
				*failures = append(*failures, tab.closePluginProviders(ctx, id))
				if svc := tab.plugins; svc != nil && !seen[svc] {
					seen[svc] = true
					*failures = append(*failures, svc.StopDisplaced(ctx, id, nil))
				}
			}
			return peerDetachResult{}, false
		case <-ctx.Done():
			*failures = append(*failures, ctx.Err())
			return peerDetachResult{}, false
		}
	}
}

func (peer peerPluginWindow) closedTabs() []*App {
	var tabs []*App
	seen := make(map[*App]bool)
	add := func(tab *App) {
		if tab != nil && !seen[tab] {
			seen[tab] = true
			tabs = append(tabs, tab)
		}
	}
	add(peer.app)
	for _, entry := range peer.subs {
		add(entry.app)
	}
	if peer.app != nil {
		for _, tab := range peer.app.everyTab() {
			add(tab)
		}
	}
	return tabs
}

// retainWindowProviders runs on the UI thread before publishing that a
// peer has closed. Project disposal can run later, after the event loop
// returns. A concurrent uninstall must not read the project from a worker.
func (a *App) retainWindowProviders() {
	p := a.project
	if p == nil {
		return
	}
	remember := func(clients map[string]*buildprovider.Client) {
		for _, client := range clients {
			a.closingBuildProviders.add(p.ctx, client)
		}
	}
	// Seal each table while taking its snapshot. A launch already in
	// progress must dispose its own handle instead of publishing it after
	// the window has lost its UI queue. Project shutdown still drains both.
	p.buildSessions.mu.Lock()
	p.buildSessions.closed = true
	remember(p.buildSessions.providers)
	remember(p.buildSessions.shared)
	p.buildSessions.mu.Unlock()
	if sessions := p.vcs.sessions; sessions != nil {
		sessions.mu.Lock()
		sessions.closed = true
		remember(sessions.clients)
		sessions.mu.Unlock()
	}
}

func (a *App) closePluginProviders(ctx context.Context, id string) error {
	clients := a.closingBuildProviders.snapshot(func(client *buildprovider.Client, _ context.Context) bool {
		return client.Session().PluginID == id
	})
	var failures []error
	for _, client := range clients {
		failures = append(failures, a.closingBuildProviders.close(ctx, client))
	}
	return errors.Join(failures...)
}

// suppressPluginLaunches marks id suppressed and cancels in-flight preparation
// and discovery launches in a mutex-safe way from any thread so peer windows
// cannot start new processes for id while a lifecycle teardown is in progress.
func (a *App) suppressPluginLaunches(id string) []func(context.Context) error {
	a.pluginServerMu.Lock()
	delete(a.pluginServerRestarting, id)
	a.pluginSettingsRestart.Delete(id)
	if a.pluginServerSuppressed == nil {
		a.pluginServerSuppressed = make(map[string]bool)
	}
	a.pluginServerSuppressed[id] = true
	a.pluginServerRevision++
	if a.pluginServerChanges == nil {
		a.pluginServerChanges = make(map[string]uint64)
	}
	a.pluginServerChanges[id] = a.pluginServerRevision
	for _, preparation := range a.pluginServerPreparations {
		if preparation.pluginID == id {
			preparation.stop()
		}
	}
	a.pluginServerMu.Unlock()
	return []func(context.Context) error{
		a.pluginDiscoveryLaunches.stop(id),
		a.buildProviderLaunches.stop(id),
	}
}

// detachLocalPluginPrograms takes native handles on the window's UI thread across
// every tab, returning the receiver's language server and bounded cleanup for the rest.
func (a *App) detachLocalPluginPrograms(id string) (*pluginservice.LanguageSession, func(context.Context) error) {
	var currentServer *pluginservice.LanguageSession
	var stops []func(context.Context) error
	for _, tab := range a.everyTab() {
		service := tab.plugins
		if service == nil {
			continue
		}
		server := tab.detachPluginServer(id)
		stops = append(stops, tab.detachTerminalProvider(id))
		stops = append(stops, tab.pluginDiscoveryLaunches.stop(id))
		stops = append(stops, tab.buildProviderLaunches.stop(id))
		if p := tab.project; p != nil {
			p.revokePluginBuildTests(id)
			stops = append(stops, p.buildSessions.detachPlugin(id))
			stops = append(stops, p.vcs.runtime().detachPlugin(id))
			var debugging []*debugSession
			for _, session := range p.debug.sessions {
				if session.adapter.PluginID == id {
					if session.cleanupDone == nil {
						session.cleanupDone = make(chan struct{})
					}
					debugging = append(debugging, session)
				}
			}
			for _, session := range debugging {
				if p.debug.hasSession(session) {
					tab.endDebugSession(p, session)
				}
			}
			stops = append(stops, func(ctx context.Context) error {
				var failures []error
				for _, session := range debugging {
					select {
					case <-session.cleanupDone:
						failures = append(failures, session.cleanupErr)
					case <-ctx.Done():
						return errors.Join(append(failures, ctx.Err())...)
					}
				}
				return errors.Join(failures...)
			})
		}
		// A provider can still own native files after retirement or project close.
		// Take these after the active starts and sessions above have stopped.
		stops = append(stops, func(ctx context.Context) error {
			return tab.closePluginProviders(ctx, id)
		})
		if tab == a {
			currentServer = server
		} else {
			stops = append(stops, func(ctx context.Context) error {
				return service.StopDisplaced(ctx, id, server)
			})
		}
	}
	return currentServer, func(ctx context.Context) error {
		var failures []error
		for _, stop := range stops {
			failures = append(failures, stop(ctx))
		}
		return errors.Join(failures...)
	}
}

// publishPluginLifecycleChange updates launch admission and refreshes plugin
// state across the current window and any peer windows sharing the plugin root,
// consuming accumulated unpublished intent when ticket is the latest reserved
// transaction for id so failed follow-ups cannot drop prior succeeded activations.
func (a *App) publishPluginLifecycleChange(id string, ticket *pluginservice.LifecycleTicket) {
	allow, reload, ok := ticket.ConsumePublish()
	if !ok {
		return
	}
	if allow {
		a.allowLocalPluginPrograms(id)
	}
	a.applyPluginLifecycleChange(reload)
	peers, _ := a.peerPluginWindows()
	for _, peer := range peers {
		peer.app.post(func(target *App) {
			if allow && ticket != nil && ticket.IsSuppressed() {
				return
			}
			if allow {
				target.allowLocalPluginPrograms(id)
			}
			target.applyPluginLifecycleChange(reload)
		})
	}
	a.settlePluginDependencies()
}

// allowLocalPluginPrograms opens native launch admission across every tab of the
// current window after an installation or explicit enable.
func (a *App) allowLocalPluginPrograms(id string) {
	for _, tab := range a.everyTab() {
		if tab.plugins != nil {
			if err := tab.plugins.AllowRuntimePreparation(id); err != nil {
				tab.operationFailed("plugin_enable", err)
				continue
			}
		}
		tab.pluginServerMu.Lock()
		delete(tab.pluginServerSuppressed, id)
		for languageID, failed := range tab.pluginServerFailed {
			if failed != nil && failed.pluginID == id {
				delete(tab.pluginServerActivation, languageID)
			}
		}
		tab.pluginServerMu.Unlock()
		tab.pluginDiscoveryLaunches.allow(id)
		tab.buildProviderLaunches.allow(id)
	}
}
