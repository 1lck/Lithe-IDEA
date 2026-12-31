package workbench

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/ui"
)

// pluginServerPreparation owns one start, including an optional runtime repair.
// Progress is written by the worker and read by the status bar; identity and
// cancellation remain protected by pluginServerMu.
type pluginServerPreparation struct {
	project              *project
	remote               *core.RemoteWorkspaceConnection
	cancel               context.CancelFunc
	progress             atomic.Pointer[pluginruntime.Progress]
	cancelled            atomic.Bool
	notifiedDownload     atomic.Bool
	pluginID             string
	revision             uint64
	retryWithoutProvider bool
	// noticeToast and noticeTab are read and written only on the UI thread.
	noticeToast ui.ToastID
	noticeTab   *App
}

func (p *pluginServerPreparation) stop() {
	p.cancelled.Store(true)
	p.cancel()
}

const (
	// pluginServerStartTimeout bounds resolving and launching one language server.
	pluginServerStartTimeout = 2 * time.Minute
	// pluginServerStopTimeout bounds a shutdown. Core keeps the session until it is
	// disposed, so this covers both the graceful stop and the disposal.
	pluginServerStopTimeout = 30 * time.Second
)

// failedPluginServer records a language server that failed to start or exited
// abnormally in the open project so the status bar and menu can surface the
// error and offer a retry without treating it as a live session.
type failedPluginServer struct {
	pluginID   string
	languageID string
	providerID string
	channel    string
	version    string
	project    *project
	message    string
	// untrusted is set when Core planned no server because the project is in safe mode and the
	// server may run the project's code (#2208). It is no failure: the status bar says safe
	// mode, and trusting the project starts the server (applyProjectTrust).
	untrusted bool
}

func (f *failedPluginServer) displayID() string {
	if f == nil {
		return ""
	}
	if f.pluginID != "" {
		return f.pluginID
	}
	return f.languageID
}

// pluginServer is one running language server the window started.
type pluginServer struct {
	// Serialize native preference reread plus Core publication for this session.
	// A newer revision supersedes queued work without starting another process.
	settingsGate     chan struct{}
	settingsRevision atomic.Uint64
	session          *pluginservice.LanguageSession
	// project is the project the server was started for. An event that arrives
	// after the window moved to another project is stale and is dropped.
	project *project
	// cancel ends the serve loop; the session itself is disposed by the stop call.
	cancel context.CancelFunc
	// done closes when the serve loop returns.
	done chan struct{}
	// completionTriggers are the characters the server declared to open completion, from
	// Core's featuresChanged event. Only the window thread reads or writes them; nil
	// means the server declared none.
	completionTriggers      []string
	signatureHelpTriggers   []string
	signatureHelpRetriggers []string
	workspaceEdits          map[string]context.CancelFunc
	codeActionCommand       *deferredCodeActionCommand
	// features are the features the server offers, from Core's featuresChanged event
	// (documentSymbols, semanticTokens and so on). Only the window thread reads or writes it.
	features map[string]bool
	// state is the last state Core reported (starting, ready, failed, stopped); only the window
	// thread reads or writes it.
	state string
	// preparingProject is the UI's view of Core's request gates. The
	// transport can be ready for editing while project queries still wait.
	preparingProject bool
	// sharedState is state again for other windows: the settings window's plugin page asks
	// whether the plugin is running from its own thread, so it reads this copy, which the
	// window thread writes whenever it writes state.
	sharedState atomic.Pointer[string]
	// buildMu guards both the attached clients and readiness. A ready event and
	// an attach race through the same lock, so a client either receives the
	// event or is marked ready from the recorded state, never both and never
	// neither.
	buildMu      sync.Mutex
	buildReady   bool
	buildEnded   bool
	buildClients map[*buildprovider.Client]struct{}
}

func (s *pluginServer) attachBuild(runner *pluginbackend.Runner, session pluginbackend.Session) *buildprovider.Client {
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	client := buildprovider.Attach(runner, session, s.buildReady && !s.buildEnded)
	if s.buildEnded {
		_ = client.Close(context.Background())
		return client
	}
	if s.buildClients == nil {
		s.buildClients = make(map[*buildprovider.Client]struct{})
	}
	s.buildClients[client] = struct{}{}
	return client
}

func (s *pluginServer) detachBuild(client *buildprovider.Client) {
	s.buildMu.Lock()
	delete(s.buildClients, client)
	s.buildMu.Unlock()
}

func (s *pluginServer) forwardBuild(event core.BackendEvent) {
	s.buildMu.Lock()
	if event.Type == "stateChanged" && event.State == "ready" {
		s.buildReady = true
	}
	if event.Type == "stateChanged" && (event.State == "stopped" || event.State == "failed") {
		s.buildEnded = true
	}
	clients := make([]*buildprovider.Client, 0, len(s.buildClients))
	for client := range s.buildClients {
		if client.Closed() {
			delete(s.buildClients, client)
			continue
		}
		clients = append(clients, client)
	}
	s.buildMu.Unlock()
	for _, client := range clients {
		client.Observe(event)
	}
}

// isReady reports whether Core announced the session's language server ready.
func (s *pluginServer) isReady() bool {
	if s == nil {
		return false
	}
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	return s.buildReady && !s.buildEnded
}

func (s *pluginServer) endBuild() {
	s.buildMu.Lock()
	s.buildEnded = true
	clients := make([]*buildprovider.Client, 0, len(s.buildClients))
	for client := range s.buildClients {
		clients = append(clients, client)
	}
	s.buildClients = nil
	s.buildMu.Unlock()
	for _, client := range clients {
		_ = client.Close(context.Background())
	}
}

// startPluginServer starts the language server for languageID when an enabled
// plugin provides one.
//
// A language nothing serves is the ordinary case for most files, so a missing
// provider is not an error and nothing is logged for it.
func (a *App) startPluginServer(languageID string) {
	a.requestPluginServer(languageID, false, false)
}

// startPluginServerExplicit starts or restarts the language server for languageID
// in response to an explicit user, trust, or plugin lifecycle action.
func (a *App) startPluginServerExplicit(languageID string) {
	a.requestPluginServer(languageID, false, true)
}

func cloneLSPActivationState(state *core.LSPActivationState) *core.LSPActivationState {
	if state == nil {
		return nil
	}
	copy := *state
	return &copy
}

func (a *App) lspActivationNowMs() uint64 {
	a.pluginServerMu.Lock()
	clock := a.lspActivationClock
	if clock == nil {
		if a.pluginActivationEpoch.IsZero() {
			a.pluginActivationEpoch = time.Now()
		}
		epoch := a.pluginActivationEpoch
		a.pluginServerMu.Unlock()
		elapsed := time.Since(epoch)
		if elapsed < 0 {
			return 0
		}
		return uint64(elapsed / time.Millisecond)
	}
	a.pluginServerMu.Unlock()
	return clock()
}

// evaluateLSPActivation asks Core whether an automatic or explicit server transition
// is allowed. Callers must not hold a.pluginServerMu.
func (a *App) evaluateLSPActivation(prev *core.LSPActivationState, event core.LSPActivationEvent) (core.LSPActivationResult, bool) {
	if a.kernel == nil {
		return core.LSPActivationResult{Decision: core.LSPActivationAllow}, true
	}
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	result, err := a.kernel.EvaluateLSPActivation(ctx, prev, event, a.lspActivationNowMs())
	if err != nil {
		a.backgroundFailed("lsp_activation_policy", err)
		return core.LSPActivationResult{}, false
	}
	return result, true
}

func (a *App) setLSPActivationStateLocked(languageID string, state *core.LSPActivationState) {
	if state == nil {
		delete(a.pluginServerActivation, languageID)
		return
	}
	if a.pluginServerActivation == nil {
		a.pluginServerActivation = make(map[string]*core.LSPActivationState)
	}
	a.pluginServerActivation[languageID] = cloneLSPActivationState(state)
}

func (a *App) recordLSPActivationFailure(p *project, languageID string) {
	if a.project != p || languageID == "" {
		return
	}
	a.pluginServerMu.Lock()
	prev := cloneLSPActivationState(a.pluginServerActivation[languageID])
	a.pluginServerMu.Unlock()
	result, ok := a.evaluateLSPActivation(prev, core.LSPActivationStartFailed)
	if !ok {
		return
	}
	a.pluginServerMu.Lock()
	if a.project == p {
		a.setLSPActivationStateLocked(languageID, result.State)
	}
	a.pluginServerMu.Unlock()
}

func (a *App) recordPluginServerReady(server *pluginServer) {
	if server == nil || server.session == nil {
		return
	}
	pluginID := server.session.PluginID
	p := server.project
	a.pluginServerMu.Lock()
	if a.pluginServers[pluginID] != server {
		a.pluginServerMu.Unlock()
		return
	}
	seen := make(map[string]bool)
	var languages []string
	for lang, owner := range a.pluginServerLanguages {
		if owner == pluginID && !seen[lang] {
			seen[lang] = true
			languages = append(languages, lang)
		}
	}
	if server.session.LanguageID != "" && !seen[server.session.LanguageID] {
		languages = append(languages, server.session.LanguageID)
	}
	slices.Sort(languages)
	prevs := make([]*core.LSPActivationState, len(languages))
	for i, lang := range languages {
		prevs[i] = cloneLSPActivationState(a.pluginServerActivation[lang])
	}
	a.pluginServerMu.Unlock()
	for i, lang := range languages {
		result, ok := a.evaluateLSPActivation(prevs[i], core.LSPActivationReady)
		if !ok {
			continue
		}
		a.pluginServerMu.Lock()
		if a.project == p && a.pluginServers[pluginID] == server {
			a.setLSPActivationStateLocked(lang, result.State)
		}
		a.pluginServerMu.Unlock()
	}
}

func (a *App) languageServerStarting(languageID string) bool {
	a.pluginServerMu.Lock()
	defer a.pluginServerMu.Unlock()
	return a.pluginServerStarting[languageID]
}

func (a *App) requestPluginServer(languageID string, providersChanged, explicit bool) {
	if a.plugins == nil || languageID == "" {
		return
	}
	request := a.pluginBackendRequest()
	if a.project != nil && a.project.remote != nil && request.RemoteConnection == nil {
		return
	}
	a.pluginServerMu.Lock()
	if a.pluginServers == nil {
		a.pluginServers = make(map[string]*pluginServer)
		a.pluginServerLanguages = make(map[string]string)
		a.pluginServerStarting = make(map[string]bool)
	}
	if provider, ok := a.pluginServerLanguages[languageID]; ok && a.pluginServers[provider] != nil {
		a.pluginServerMu.Unlock()
		return
	}
	if a.pluginServerStarting[languageID] {
		// Opening several files of one language at once must not launch several
		// servers. A registry change can arrive after this start read the
		// old registry, so repeat selection if it returns without a provider.
		if preparation := a.pluginServerPreparations[languageID]; providersChanged && preparation != nil {
			preparation.retryWithoutProvider = true
		}
		a.pluginServerMu.Unlock()
		return
	}
	p := a.project
	prev := cloneLSPActivationState(a.pluginServerActivation[languageID])
	a.pluginServerMu.Unlock()
	event := core.LSPActivationAutomaticStart
	if explicit {
		event = core.LSPActivationExplicitStart
	}
	result, ok := a.evaluateLSPActivation(prev, event)
	if !ok {
		return
	}
	a.pluginServerMu.Lock()
	if a.project != p {
		a.pluginServerMu.Unlock()
		return
	}
	if provider, ok := a.pluginServerLanguages[languageID]; ok && a.pluginServers[provider] != nil {
		a.pluginServerMu.Unlock()
		return
	}
	if a.pluginServerStarting[languageID] {
		if preparation := a.pluginServerPreparations[languageID]; providersChanged && preparation != nil {
			preparation.retryWithoutProvider = true
		}
		a.pluginServerMu.Unlock()
		return
	}
	a.setLSPActivationStateLocked(languageID, result.State)
	if result.Decision != core.LSPActivationAllow {
		a.pluginServerMu.Unlock()
		return
	}
	a.pluginServerStarting[languageID] = true
	if a.pluginServerPreparations == nil {
		a.pluginServerPreparations = make(map[string]*pluginServerPreparation)
	}
	parent := context.Background()
	if p != nil && p.ctx != nil {
		parent = p.ctx
	}
	ctx, cancel := context.WithCancel(core.WithoutRemoteWorkspace(a.operationContext(parent)))
	preparation := &pluginServerPreparation{project: p, remote: request.RemoteConnection, cancel: cancel, revision: a.pluginServerRevision}
	a.pluginServerPreparations[languageID] = preparation
	a.pluginServerMu.Unlock()
	request.RuntimeProgress = func(progress pluginruntime.Progress) {
		a.reportRuntimePreparationProgress(preparation, languageID, progress)
	}
	// This task must return even after a project change to dispose a late session.
	// The preparation's context is nevertheless canceled with its project/window.
	a.background(nil, 0, func(context.Context) func(*App) {
		defer cancel()
		if request.WorkingDirectory != "" {
			uri, uriErr := a.kernel.PluginDocumentURI(ctx, request.WorkingDirectory, "auto")
			if uriErr != nil {
				return func(a *App) { a.finishPluginServerPreparation(preparation, languageID, "", "", nil, uriErr) }
			}
			request.RootURI = uri
		}
		entries, err := a.plugins.Manager.Installed()
		if err != nil {
			return func(a *App) { a.finishPluginServerPreparation(preparation, languageID, "", "", nil, err) }
		}
		var failedPluginID, failedVersion string
		request.ProviderSelected = func(id, version string) {
			failedPluginID, failedVersion = id, version
			a.pluginServerMu.Lock()
			preparation.pluginID = failedPluginID
			if a.pluginServerSuppressed[failedPluginID] || a.pluginServerChanges[failedPluginID] > preparation.revision {
				cancel()
			}
			a.pluginServerMu.Unlock()
		}
		session, err := a.plugins.StartLanguageServer(ctx, entries, languageID, request)
		return func(a *App) {
			a.finishPluginServerPreparation(preparation, languageID, failedPluginID, failedVersion, session, err)
		}
	})
}

func (a *App) reportRuntimePreparationProgress(preparation *pluginServerPreparation, languageID string, progress pluginruntime.Progress) {
	if preparation == nil {
		return
	}
	copy := progress
	preparation.progress.Store(&copy)
	a.invalidator.Invalidate()
	if (progress.Phase == "downloading" || progress.Phase == "repairing") && preparation.notifiedDownload.CompareAndSwap(false, true) {
		a.post(func(a *App) {
			a.notifyRuntimePreparationStarted(preparation, languageID)
		})
	}
}

func (a *App) notifyRuntimePreparationStarted(preparation *pluginServerPreparation, languageID string) {
	if preparation == nil || a.project != preparation.project || preparation.cancelled.Load() {
		return
	}
	a.pluginServerMu.Lock()
	current := a.pluginServerPreparations[languageID] == preparation
	a.pluginServerMu.Unlock()
	if !current {
		return
	}
	language := a.language()
	title := i18n.Shared(language, "desktop.lsp.runtimePreparingTitle")
	detail := i18n.SharedFormat(language, "desktop.lsp.runtimePreparingDetail", map[string]string{
		"language": languageID,
	})
	actionLabel := i18n.Shared(language, "desktop.lsp.runtimePreparingAction")
	owner := a
	target := owner.shownTab()
	target.notifyActions(
		title,
		detail,
		ui.ToastInfo,
		actionLabel,
		func(app *App) {
			if owner.project != preparation.project || preparation.cancelled.Load() {
				return
			}
			owner.pluginServerMu.Lock()
			active := owner.pluginServerPreparations[languageID] == preparation
			owner.pluginServerMu.Unlock()
			if !active {
				return
			}
			if owner.sessions != nil {
				if !slices.Contains(owner.sessions.list, owner) {
					return
				}
				if owner != app {
					owner.sessions.activate(owner)
				}
			}
			owner.openLSPStatusMenu(surfaceNotification)
		},
		"",
		nil,
	)
	if len(target.notifications.list) > 0 {
		preparation.noticeTab = target
		preparation.noticeToast = target.notifications.list[0].toast
	}
}

func (a *App) dismissRuntimePreparationNotice(preparation *pluginServerPreparation) {
	if preparation == nil || preparation.noticeToast == 0 || preparation.noticeTab == nil {
		return
	}
	target := preparation.noticeTab
	toastID := preparation.noticeToast
	target.overlay.toaster.Close(toastID)
	for index := range target.notifications.list {
		if target.notifications.list[index].toast == toastID {
			target.notifications.list[index].act = nil
			target.notifications.list[index].actLabel = ""
			break
		}
	}
	preparation.noticeToast = 0
	preparation.noticeTab = nil
}

func (a *App) finishPluginServerPreparation(preparation *pluginServerPreparation, languageID, pluginID, version string, session *pluginservice.LanguageSession, err error) {
	a.dismissRuntimePreparationNotice(preparation)
	a.pluginServerMu.Lock()
	current := a.pluginServerPreparations[languageID] == preparation
	owner := pluginID
	if session != nil {
		owner = session.PluginID
	}
	changed := a.pluginServerChanges[owner] > preparation.revision
	retryWithoutProvider := preparation.retryWithoutProvider
	if current {
		delete(a.pluginServerPreparations, languageID)
	}
	a.pluginServerMu.Unlock()
	if !current || changed || (preparation.remote != nil && !preparation.remote.IsCurrent()) {
		// A result from the previous project or connection cannot clear a newer start's marker.
		a.stopPluginSession(session)
		if current {
			a.pluginServerMu.Lock()
			delete(a.pluginServerStarting, languageID)
			a.pluginServerMu.Unlock()
			a.resumeStartingCompletion(preparation.project, languageID)
			a.resumeStartingHover(preparation.project, languageID)
			a.resumeStartingNavigation(preparation.project, languageID)
		}
		return
	}
	if preparation.cancelled.Load() && err == nil {
		// Cancel may be clicked after the worker finishes but before its queued
		// result reaches this window. It must still dispose that late session.
		a.stopPluginSession(session)
		session, err = nil, context.Canceled
	}
	a.finishPluginServerStart(preparation.project, languageID, pluginID, version, session, err)
	if retryWithoutProvider && session == nil && err == nil && a.project == preparation.project {
		a.startPluginServer(languageID)
	}
	if session == nil {
		a.resumeStartingCompletion(preparation.project, languageID)
		if preparation.project != nil && a.project == preparation.project && !a.languageServerStarting(languageID) {
			a.resumeStartingHover(preparation.project, languageID)
			a.resumeStartingNavigation(preparation.project, languageID)
			for _, d := range preparation.project.docs.list {
				if !d.virtual && d.languageID == languageID {
					a.requestSemanticTokens(preparation.project, d)
				}
			}
			a.invalidator.Invalidate()
		}
	}
}

// finishPluginServerStart takes the started session back on the window thread and
// runs its serve loop.
func (a *App) finishPluginServerStart(p *project, languageID, failedPluginID, failedVersion string, session *pluginservice.LanguageSession, err error) {
	a.pluginServerMu.Lock()
	delete(a.pluginServerStarting, languageID)
	suppressed := failedPluginID != "" && a.pluginServerSuppressed[failedPluginID]
	a.pluginServerMu.Unlock()
	if err != nil {
		if a.project != p || suppressed {
			return
		}
		if errors.Is(err, context.Canceled) {
			a.recordPluginServerFailure(p, languageID, failedPluginID, failedVersion, errors.New(i18n.Shared(a.language(), "desktop.lsp.preparationCancelled")))
			a.recordLSPActivationFailure(p, languageID)
			return
		}
		if core.IsLaunchUntrustedWorkspace(err) {
			if p.trust.allowed() {
				// The project was trusted while Core planned this start: plan it again.
				a.startPluginServerExplicit(languageID)
				return
			}
			a.backgroundFailed("plugin_server_safe_mode", err)
			a.recordPluginServerSafeMode(p, languageID, failedPluginID, failedVersion)
			return
		}
		a.operationFailed("plugin_server_start", err)
		a.recordPluginServerFailure(p, languageID, failedPluginID, failedVersion, err)
		a.recordLSPActivationFailure(p, languageID)
		a.notifyPluginServerFailure(p, languageID, err)
		return
	}
	if session == nil {
		a.pluginServerMu.Lock()
		delete(a.pluginServerFailed, languageID)
		delete(a.pluginServerNotifiedErrors, languageID)
		delete(a.pluginServerActivation, languageID)
		a.pluginServerMu.Unlock()
		return
	}
	if session.Warnings != nil {
		a.backgroundFailed("plugin_server_selection", session.Warnings)
	}
	if a.plugins == nil {
		a.stopPluginSession(session)
		return
	}
	// A server started for a project the window has since replaced must not be
	// registered: it would outlive the workspace it was planned for.
	if a.project != p {
		a.stopPluginSession(session)
		return
	}
	a.pluginServerMu.Lock()
	if a.pluginServerSuppressed[session.PluginID] {
		a.pluginServerMu.Unlock()
		// The user disabled or removed the plugin while this start was resolving.
		// Do not register a server the plugin no longer owns.
		a.stopPluginSession(session)
		return
	}
	if existing := a.pluginServers[session.PluginID]; existing != nil {
		a.pluginServerMu.Unlock()
		// Another start won the race; the extra session is disposed rather than
		// left running beside the one the window uses.
		a.stopPluginSession(session)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	server := &pluginServer{session: session, project: a.project, cancel: cancel, done: make(chan struct{})}
	a.pluginServers[session.PluginID] = server
	a.pluginSettingsRestart.Delete(session.PluginID)
	if a.settingsWindow != nil {
		a.settingsWindow.Invalidate()
	}
	a.pluginServerLanguages[languageID] = session.PluginID
	a.clearFailedPluginServerLocked(session.PluginID, languageID)
	a.pluginServerMu.Unlock()
	// A restarted server has to republish everything: keeping the previous
	// process's diagnostics would show problems the new one may already have fixed.
	a.clearPluginDiagnostics(session.PluginID)
	// A manual completion waiting for discovery predates the session being replaced.
	waiting := a.semantics.startingCompletion
	hover := a.semantics.startingHover
	navigation := a.semantics.startingNavigation
	a.releasePluginDocuments(session.PluginID)
	a.semantics.startingHover = hover
	a.semantics.startingNavigation = navigation
	if waiting != nil {
		a.semantics.startingCompletion = waiting
		a.semantics.project = waiting.project
		a.semantics.documentID = waiting.documentID
	} else if navigation != nil {
		a.semantics.project = navigation.project
		a.semantics.documentID = navigation.documentID
	} else if hover != nil {
		a.semantics.project = hover.project
		a.semantics.documentID = hover.documentID
	}
	a.openDocumentsForPlugin(p, server, languageID)
	a.syncLSPWorkspaceWatch(p)
	a.servePluginServer(server, ctx)
}

// servePluginServer runs one language server's event loop and forwards
// diagnostics to the window and build events to attached build providers.
func (a *App) servePluginServer(server *pluginServer, ctx context.Context) {
	a.tasks.running.Add(1)
	go func() {
		defer a.tasks.running.Done()
		defer close(server.done)
		defer server.endBuild()
		observe := func(event core.BackendEvent) {
			server.forwardBuild(event)
			if event.Type == "stateChanged" || event.Type == pluginServerReadinessChanged {
				a.post(func(a *App) { a.recordServerEvent(server, event) })
			}
			switch event.Type {
			case "stateChanged":
				if event.State == "ready" {
					a.post(func(a *App) {
						if a.isCurrentPluginServer(server.session.PluginID, server) {
							a.recordPluginServerReady(server)
							a.resumeDeferredSemantics()
							a.resumeEverywhereSymbols(server.project)
							if p := a.project; p != nil && p == server.project {
								for _, d := range p.docs.list {
									a.scheduleEditorActions(p, d)
								}
							}
						}
					})
				}
			case pluginFeaturesChanged:
				a.post(func(a *App) { a.applyServerFeatures(server, event) })
			case pluginSemanticTokensRefresh:
				a.post(func(a *App) { a.semanticTokensRefresh(server) })
			case pluginInlayHintsRefresh:
				a.post(func(a *App) { a.inlayHintsRefresh(server) })
			case pluginWorkspaceApplyEdit:
				a.post(func(a *App) { a.applyServerWorkspaceEdit(server, event) })
			case pluginWorkspaceApplyEditCancelled:
				a.post(func(a *App) { a.cancelServerWorkspaceEdit(server, event) })
			case pluginSemanticCompleted:
				// The answer is handed to the window thread with the session it
				// belongs to, so a retired server cannot reopen a popup.
				a.post(func(a *App) { a.applyPluginSemanticEvent(server, event) })
			case pluginbackend.EventDiagnostics:
				decoded, decodeErr := core.PluginDiagnosticsFromEvent(event)
				if decodeErr != nil {
					return
				}
				a.post(func(a *App) { a.applyServerDiagnostics(server, decoded) })
			}
		}
		serveErr := a.plugins.ServeLanguageSession(ctx, server.session, observe)
		if ctx.Err() != nil {
			serveErr = nil
		}
		// A server that exits on its own, crashes, or ends after a stop must not
		// leave its last diagnostics behind. The window thread removes the entry
		// only when this is still the session it recorded, so a restart that
		// already replaced it keeps the new server's state.
		a.post(func(a *App) { a.pluginServerExited(server.session.PluginID, server, serveErr) })
	}()
}

// applyServerDiagnostics stores one event only while it still belongs to the
// project and session that received it. A retired server must not repopulate a
// diagnostics list after a project switch or a restart.
func (a *App) applyServerDiagnostics(server *pluginServer, event core.PluginDiagnosticsEvent) {
	if server == nil || server.session == nil {
		return
	}
	if a.project != server.project || !a.isCurrentPluginServer(server.session.PluginID, server) {
		return
	}
	a.applyPluginDiagnostics(server.session.PluginID, event)
}

// pluginServerExited forgets a serve loop that ended and withdraws the
// diagnostics its process published. A session that was already replaced by a
// newer start is left alone.
func (a *App) pluginServerExited(pluginID string, server *pluginServer, serveErr error) {
	a.pluginServerMu.Lock()
	if a.pluginServers[pluginID] != server {
		a.pluginServerMu.Unlock()
		return
	}
	delete(a.pluginServers, pluginID)
	var languages []string
	seenLang := make(map[string]bool)
	for languageID, provider := range a.pluginServerLanguages {
		if provider == pluginID {
			delete(a.pluginServerLanguages, languageID)
			if !seenLang[languageID] {
				seenLang[languageID] = true
				languages = append(languages, languageID)
			}
		}
	}
	if server.session != nil && server.session.LanguageID != "" && !seenLang[server.session.LanguageID] {
		languages = append(languages, server.session.LanguageID)
	}
	suppressed := a.pluginServerSuppressed[pluginID]
	a.pluginServerMu.Unlock()
	a.clearPluginDiagnostics(pluginID)
	a.releasePluginDocuments(pluginID)
	a.syncLSPWorkspaceWatch(a.project)
	if serveErr != nil {
		a.operationFailed("plugin_server", serveErr)
		if a.project == server.project && !suppressed {
			var providerID, channel, version string
			if server.session != nil {
				providerID = server.session.Session.ProviderID
				if providerID == "" && server.session.WorkspaceID != "" {
					providerID = pluginservice.LanguageServerProviderIDForWorkspace(pluginID, server.session.WorkspaceID)
				}
				channel = server.session.Session.Channel
				version = server.session.Version
			}
			if providerID == "" {
				providerID = a.languageServerProviderID(server.project, pluginID)
			}
			slices.Sort(languages)
			for i, languageID := range languages {
				a.recordPluginServerSessionFailure(server.project, languageID, pluginID, providerID, channel, version, serveErr)
				a.recordLSPActivationFailure(server.project, languageID)
				if i == 0 {
					a.notifyPluginServerFailure(server.project, languageID, serveErr)
				}
			}
		}
	}
}

// stopPluginServer stops the language server of one plugin, if it is running, and
// withdraws the diagnostics it published whether or not the process is still
// tracked.
func (a *App) stopPluginServer(pluginID string) {
	a.stopPluginSession(a.detachPluginServer(pluginID))
}

// detachPluginServer takes a plugin's server out of the workbench, so no request
// reaches it and no start registers it again, and returns its session for the
// caller to stop; nil when none runs.
func (a *App) detachPluginServer(pluginID string) *pluginservice.LanguageSession {
	var session *pluginservice.LanguageSession
	a.pluginServerMu.Lock()
	delete(a.pluginServerRestarting, pluginID)
	a.pluginSettingsRestart.Delete(pluginID)
	if a.pluginServerSuppressed == nil {
		a.pluginServerSuppressed = make(map[string]bool)
	}
	// A start that is still resolving must not register this plugin afterwards.
	a.pluginServerSuppressed[pluginID] = true
	a.pluginServerRevision++
	if a.pluginServerChanges == nil {
		a.pluginServerChanges = make(map[string]uint64)
	}
	a.pluginServerChanges[pluginID] = a.pluginServerRevision
	var stoppedPreparations []*pluginServerPreparation
	for languageID, preparation := range a.pluginServerPreparations {
		if preparation.pluginID == pluginID {
			preparation.stop()
			stoppedPreparations = append(stoppedPreparations, preparation)
			delete(a.pluginServerPreparations, languageID)
			delete(a.pluginServerStarting, languageID)
			delete(a.pluginServerActivation, languageID)
		}
	}
	if server, ok := a.pluginServers[pluginID]; ok {
		delete(a.pluginServers, pluginID)
		for languageID, provider := range a.pluginServerLanguages {
			if provider == pluginID {
				delete(a.pluginServerLanguages, languageID)
				delete(a.pluginServerActivation, languageID)
			}
		}
		server.cancel()
		session = server.session
	}
	for languageID, failed := range a.pluginServerFailed {
		if failed != nil && failed.pluginID == pluginID {
			delete(a.pluginServerActivation, languageID)
		}
	}
	a.clearFailedPluginServerLocked(pluginID, "")
	a.pluginServerMu.Unlock()
	for _, preparation := range stoppedPreparations {
		a.dismissRuntimePreparationNotice(preparation)
	}
	a.clearPluginDiagnostics(pluginID)
	a.releasePluginDocuments(pluginID)
	a.syncLSPWorkspaceWatch(a.project)
	return session
}

// activatePluginWorkspace starts the backends that asked for onWorkspaceOpen
// using the identity the window already owns. It runs after the window shows
// the project, off the window thread, so it never delays opening the workspace.
func (a *App) activatePluginWorkspace(p *project) {
	if a.plugins == nil {
		return
	}
	workspace := p.pluginContext
	a.background(p, pluginServerStartTimeout, func(ctx context.Context) func(*App) {
		entries, err := a.plugins.Manager.Installed()
		if err == nil {
			err = a.plugins.ActivateWorkspace(core.WithoutRemoteWorkspace(ctx), entries, workspace)
		}
		return func(a *App) {
			if err != nil && p.pluginContext == workspace {
				a.operationFailed("plugin_backend_start", err)
			}
		}
	})
}

// closePluginBackends ends the workspace contexts and stops every plugin backend,
// bounded and off the window thread.
func (a *App) closePluginBackends() {
	if a.plugins == nil {
		return
	}
	// The sessions leave the host now, so a backend started for the next project
	// is never the one this stop ends.
	stop := a.plugins.DetachWorkspaces()
	a.background(nil, pluginServerStopTimeout, func(context.Context) func(*App) {
		stop()
		return nil
	})
}

// stopAllPluginServers stops every language server the window started. It runs when
// the project closes and when the client quits.
func (a *App) stopAllPluginServers() {
	a.stopLSPLog()
	a.closePluginBackends()
	a.stopLanguageServers()
}

// stopLanguageServers withdraws workspace sessions while keeping local plugin
// backends alive across a remote reconnection.
func (a *App) stopLanguageServers() {
	a.pluginServerMu.Lock()
	stoppedPreparations := make([]*pluginServerPreparation, 0, len(a.pluginServerPreparations))
	for _, preparation := range a.pluginServerPreparations {
		preparation.stop()
		stoppedPreparations = append(stoppedPreparations, preparation)
	}
	a.pluginServerPreparations = nil
	for id := range a.pluginServerRestarting {
		delete(a.pluginServerSuppressed, id)
	}
	a.pluginServerRestarting = nil
	a.pluginSettingsRestart.Clear()
	a.pluginServerFailed = nil
	a.pluginServerNotifiedErrors = nil
	a.pluginServerActivation = nil
	servers := a.pluginServers
	a.pluginServers = nil
	a.pluginServerLanguages = nil
	a.pluginServerStarting = nil
	a.pluginServerMu.Unlock()
	// Release document synchronization state after dropping pluginServerMu because pre-commit
	// release hooks re-enter documentSyncServer.
	a.releaseAllPluginDocuments()
	a.detachLSPWorkspaceWatch(a.project)
	for _, preparation := range stoppedPreparations {
		a.dismissRuntimePreparationNotice(preparation)
	}
	if len(servers) == 0 {
		return
	}
	for pluginID, server := range servers {
		server.cancel()
		a.clearPluginDiagnostics(pluginID)
		a.stopPluginSession(server.session)
	}
}

// stopPluginSession disposes one session away from the window thread.
func (a *App) stopPluginSession(session *pluginservice.LanguageSession) {
	if a.plugins == nil || session == nil {
		return
	}
	a.background(nil, pluginServerStopTimeout, func(ctx context.Context) func(*App) {
		err := a.plugins.StopLanguageServer(ctx, session)
		return func(a *App) {
			if err != nil {
				a.backgroundFailed("plugin_server_stop", err)
			}
		}
	})
}

// pluginBackendRequest is the workspace a language server serves.
func (a *App) pluginBackendRequest() pluginservice.BackendRequest {
	request := pluginservice.BackendRequest{Architecture: core.PluginArchitecture()}
	if a.project != nil {
		// The root URI is resolved by Core from the absolute path in the start
		// goroutine; a map here would not fit lsp.startServer's string field.
		request.WorkingDirectory = a.project.root
		request.Context = a.project.pluginContext
		if remote := a.project.remote; remote != nil && remote.binding != nil {
			request.RemoteConnection = remote.binding.CaptureConnection()
		}
		// In safe mode Core plans only a server that declares it runs no project code; the
		// others wait for trust (finishPluginServerStart).
		request.ProjectCodeAllowed = a.project.trust.allowed()
	}
	return request
}

// isCurrentPluginServer reads the shared registry while a build may register a server.
func (a *App) isCurrentPluginServer(pluginID string, server *pluginServer) bool {
	a.pluginServerMu.Lock()
	defer a.pluginServerMu.Unlock()
	return a.pluginServers[pluginID] == server
}

// clearFailedPluginServerLocked drops recorded failure and dedup state for
// pluginID and languageID. Caller must hold a.pluginServerMu.
func (a *App) clearFailedPluginServerLocked(pluginID, languageID string) {
	if languageID != "" {
		delete(a.pluginServerFailed, languageID)
		delete(a.pluginServerNotifiedErrors, languageID)
	}
	if pluginID == "" {
		return
	}
	for lang, failed := range a.pluginServerFailed {
		if failed != nil && failed.pluginID == pluginID {
			delete(a.pluginServerFailed, lang)
			delete(a.pluginServerNotifiedErrors, lang)
		}
	}
}

func (a *App) languageServerProviderID(p *project, pluginID string) string {
	if pluginID == "" {
		return ""
	}
	workspaceID := ""
	if p != nil && p.root != "" && a.plugins != nil && a.plugins.Contexts != nil {
		workspaceID = a.plugins.Contexts.RootID(pluginID, p.root)
	}
	return pluginservice.LanguageServerProviderIDForWorkspace(pluginID, workspaceID)
}

func (a *App) recordPluginServerFailure(p *project, languageID, pluginID, version string, err error) {
	a.recordPluginServerSessionFailure(p, languageID, pluginID, a.languageServerProviderID(p, pluginID), "", version, err)
}

func (a *App) recordPluginServerSessionFailure(p *project, languageID, pluginID, providerID, channel, version string, err error) {
	if a.project != p || err == nil || languageID == "" {
		return
	}
	reason := strings.TrimSpace(err.Error())
	a.pluginServerMu.Lock()
	if a.pluginServerFailed == nil {
		a.pluginServerFailed = make(map[string]*failedPluginServer)
	}
	a.pluginServerFailed[languageID] = &failedPluginServer{
		pluginID:   pluginID,
		languageID: languageID,
		providerID: providerID,
		channel:    channel,
		version:    version,
		project:    p,
		message:    reason,
	}
	a.pluginServerMu.Unlock()
	a.invalidator.Invalidate()
}

// recordPluginServerSafeMode records that Core planned no server for languageID because the
// project is in safe mode and the server may run the project's code. The status bar, its menu
// and the LSP log say so and offer to trust the project, which starts the server.
func (a *App) recordPluginServerSafeMode(p *project, languageID, pluginID, version string) {
	if a.project != p || languageID == "" {
		return
	}
	message := i18n.Shared(a.language(), "desktop.trust.lspSafeMode")
	a.pluginServerMu.Lock()
	if a.pluginServerFailed == nil {
		a.pluginServerFailed = make(map[string]*failedPluginServer)
	}
	a.pluginServerFailed[languageID] = &failedPluginServer{
		pluginID:   pluginID,
		languageID: languageID,
		providerID: a.languageServerProviderID(p, pluginID),
		version:    version,
		project:    p,
		message:    message,
		untrusted:  true,
	}
	a.pluginServerMu.Unlock()
	a.invalidator.Invalidate()
}

func (a *App) notifyPluginServerFailure(p *project, languageID string, err error) {
	if a.project != p || err == nil {
		return
	}
	reason := strings.TrimSpace(err.Error())
	a.pluginServerMu.Lock()
	if a.pluginServerNotifiedErrors == nil {
		a.pluginServerNotifiedErrors = make(map[string]string)
	}
	if prev, ok := a.pluginServerNotifiedErrors[languageID]; ok && prev == reason {
		a.pluginServerMu.Unlock()
		return
	}
	a.pluginServerNotifiedErrors[languageID] = reason
	a.pluginServerMu.Unlock()

	lang := a.language()
	if reason == "" {
		a.notifyError(i18n.Shared(lang, "native.languageServerFailedToStart"))
		return
	}
	a.notifyError(i18n.SharedFormat(lang, "native.languageServerFailedToStart.variant2", map[string]string{"arg1": reason}))
}

// retryFailedLSPServer clears the recorded failure for languageID and starts
// its language server again.
func (a *App) retryFailedLSPServer(languageID string) {
	if a.project == nil || languageID == "" {
		return
	}
	a.pluginServerMu.Lock()
	if failed := a.pluginServerFailed[languageID]; failed != nil && failed.pluginID != "" {
		delete(a.pluginServerSuppressed, failed.pluginID)
	}
	delete(a.pluginServerFailed, languageID)
	delete(a.pluginServerNotifiedErrors, languageID)
	a.pluginServerMu.Unlock()
	a.invalidator.Invalidate()
	a.startPluginServerExplicit(languageID)
}

// retryFailedPluginServers re-triggers startup for any failed or unstarted
// language servers in the open project after toolchain settings change.
func (a *App) retryFailedPluginServers() {
	if a.project == nil || a.plugins == nil {
		return
	}
	seen := make(map[string]bool)
	var languages []string
	a.pluginServerMu.Lock()
	for lang, failed := range a.pluginServerFailed {
		if failed != nil && failed.project == a.project && !seen[lang] {
			seen[lang] = true
			languages = append(languages, lang)
			if failed.pluginID != "" {
				delete(a.pluginServerSuppressed, failed.pluginID)
			}
		}
	}
	a.pluginServerFailed = nil
	for _, doc := range a.project.docs.list {
		if doc.languageID == "" || seen[doc.languageID] {
			continue
		}
		if provider := a.pluginServerLanguages[doc.languageID]; provider != "" && a.pluginServers[provider] != nil {
			continue
		}
		if a.pluginServerStarting[doc.languageID] {
			continue
		}
		seen[doc.languageID] = true
		languages = append(languages, doc.languageID)
	}
	a.pluginServerMu.Unlock()
	a.invalidator.Invalidate()
	for _, lang := range languages {
		a.startPluginServerExplicit(lang)
	}
}
