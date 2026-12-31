package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
)

// EventWorkspaceOpen is the activation event that starts a backend when a
// workspace opens.
const EventWorkspaceOpen = "onWorkspaceOpen"

// BuildBackendTarget names one installed plugin version whose backend should
// start on demand after Core build detection matched one of its build systems.
type BuildBackendTarget struct {
	PluginID string
	Version  string
}

type workspaceNotificationRevision struct {
	sessionID string
	revision  uint64
}

// SyncFunctionRelay sends Core the complete view the cross-plugin relay checks
// calls and channels against: the enabled plugins that declare pluginFunctions
// or pluginExtensions, copied from their normalised manifests without
// interpretation, and the live workspace contexts. Each call replaces the
// previous view, so installing, updating, disabling and uninstalling a plugin
// take effect at once.
func (s *Service) SyncFunctionRelay(ctx context.Context, entries []pluginmanager.Entry) error {
	if s == nil || s.Contexts == nil {
		return nil
	}
	if s.kernel == nil {
		return fmt.Errorf("%w: no kernel", ErrAssembly)
	}
	snapshot, readErr := s.ReadInstalled(ctx, entries)
	if err := ctx.Err(); err != nil {
		if errors.Is(readErr, err) {
			return readErr
		}
		return errors.Join(readErr, err)
	}
	return errors.Join(readErr, snapshot.catalogErr, s.configureFunctionRelay(ctx, snapshot))
}

// RefreshFunctionRelay is SyncFunctionRelay for a reload that has read the inventory already, and
// that reports the manifests it could not read itself. Without it a plugin installed or updated
// while a project stays open is unknown to the plugins it connects to.
func (s *Service) RefreshFunctionRelay(ctx context.Context, snapshot InstalledSnapshot) error {
	if s == nil || s.Contexts == nil {
		return nil
	}
	if s.kernel == nil {
		return fmt.Errorf("%w: no kernel", ErrAssembly)
	}
	s.relayMu.Lock()
	defer s.relayMu.Unlock()
	return s.configureFunctionRelay(ctx, snapshot)
}

// configureFunctionRelay replaces Core's view with snapshot and the contexts there are now.
func (s *Service) configureFunctionRelay(ctx context.Context, snapshot InstalledSnapshot) error {
	var plugins []core.RelayPlugin
	for index, installed := range snapshot.manifests {
		declared := snapshot.contributions(index)
		plugin := core.RelayPlugin{PluginID: installed.entry.Installed.ID}
		if declared.Functions != nil {
			plugin.Exports, plugin.Calls = declared.Functions.Exports, declared.Functions.Calls
		}
		if extensions := declared.PluginExtensions; len(extensions) > 0 && string(extensions) != "null" {
			plugin.PluginExtensions = extensions
		} else if declared.Functions == nil {
			continue
		}
		plugins = append(plugins, plugin)
	}
	_, workspaces := s.Contexts.List()
	contexts := make([]core.RelayContext, 0, len(workspaces))
	for _, workspace := range workspaces {
		contexts = append(contexts, core.RelayContext{ContextID: workspace.ContextID, Generation: workspace.Generation, Authority: workspace.authorityKind()})
	}
	if err := s.kernel.ConfigureFunctionRelay(ctx, plugins, contexts); err != nil {
		return fmt.Errorf("configure function relay: %w", err)
	}
	return nil
}

// ActivateWorkspace consumes the context the window opened and starts the backends
// that asked for onWorkspaceOpen, one plugin at a time. It belongs on a background
// goroutine: starting a backend never delays opening the workspace, and a backend
// that fails to start is reported without blocking the others.
func (s *Service) ActivateWorkspace(ctx context.Context, entries []pluginmanager.Entry, workspace ContextRef) error {
	if s == nil || s.Contexts == nil || s.Host == nil {
		return nil
	}
	if _, err := s.checkedWorkspaceContext(ctx, workspace); err != nil {
		return err
	}
	snapshot, readErr := s.ReadInstalled(ctx, entries)
	return errors.Join(readErr, s.activateWorkspace(ctx, snapshot, workspace))
}

func (s *Service) activateWorkspace(ctx context.Context, snapshot InstalledSnapshot, workspace ContextRef) error {
	var failures []error
	if _, err := s.checkedWorkspaceContext(ctx, workspace); err != nil {
		return errors.Join(append(failures, err)...)
	}
	for i, installed := range snapshot.manifests {
		entry := installed.entry
		if !activates(snapshot.contributions(i), EventWorkspaceOpen) {
			continue
		}
		if _, err := s.checkedWorkspaceContext(ctx, workspace); err != nil {
			return errors.Join(append(failures, err)...)
		}
		if err := s.activateWorkspaceBackend(ctx, entry.Installed.ID, workspace); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", entry.Installed.ID, err))
		}
	}
	return errors.Join(append(failures, snapshot.catalogErr)...)
}

// ActivateBuildBackends starts the backends Core build detection projected for
// workspace, one deduplicated plugin at a time, pinned to the detected package
// version so a concurrent update or disable does not launch a mismatched build.
func (s *Service) ActivateBuildBackends(ctx context.Context, workspace ContextRef, targets []BuildBackendTarget) error {
	if s == nil || s.Contexts == nil || s.Host == nil {
		return nil
	}
	if _, err := s.checkedWorkspaceContext(ctx, workspace); err != nil {
		return err
	}
	if len(targets) == 0 {
		return nil
	}
	var failures []error
	seen := make(map[BuildBackendTarget]struct{}, len(targets))
	for _, target := range targets {
		if target.PluginID == "" {
			continue
		}
		if strings.TrimSpace(target.Version) == "" {
			failures = append(failures, fmt.Errorf("%s: %w: missing target version", target.PluginID, ErrBackendSuperseded))
			continue
		}
		if _, dup := seen[target]; dup {
			continue
		}
		seen[target] = struct{}{}
		if _, err := s.checkedWorkspaceContext(ctx, workspace); err != nil {
			return errors.Join(append(failures, err)...)
		}
		if err := s.activateWorkspaceBackendVersion(ctx, target.PluginID, target.Version, workspace); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", target.PluginID, err))
		}
	}
	return errors.Join(failures...)
}

// activateWorkspaceBackend replays the current context revision after initialization. An open
// notification sent before this backend existed cannot bootstrap its workspace providers.
func (s *Service) activateWorkspaceBackend(ctx context.Context, pluginID string, workspace ContextRef) error {
	return s.activateWorkspaceBackendVersion(ctx, pluginID, "", workspace)
}

func (s *Service) activateWorkspaceBackendVersion(ctx context.Context, pluginID, version string, workspace ContextRef) error {
	session, err := s.Host.EnsureBackendVersion(ctx, pluginID, version)
	if err != nil {
		return err
	}
	if err := session.WaitReady(ctx); err != nil {
		return err
	}
	s.contextsNotifyMu.Lock()
	defer s.contextsNotifyMu.Unlock()
	if _, err := s.checkedWorkspaceContext(ctx, workspace); err != nil {
		return err
	}
	if current := s.Host.Running(pluginID); current != session {
		if session.isDetached() || current != nil {
			return ErrBackendSuperseded
		}
		return ErrBackendUnavailable
	}
	if !session.granted(grantWorkspace) {
		return nil
	}
	revision := s.Contexts.Revision()
	params, err := json.Marshal(map[string]uint64{"revision": revision})
	if err != nil {
		return err
	}
	return s.notifyWorkspaceContextSessionLocked(ctx, session, revision, params)
}

// checkedWorkspaceContext never creates an owner on behalf of delayed work.
// Closing and reopening a path invalidates the captured ID/generation even when
// the new project's native root is identical.
func (s *Service) checkedWorkspaceContext(ctx context.Context, ref ContextRef) (WorkspaceContext, error) {
	if err := ctx.Err(); err != nil {
		return WorkspaceContext{}, err
	}
	if s == nil || s.Contexts == nil {
		return WorkspaceContext{}, ErrContextExpired
	}
	return s.Contexts.Lookup(ref)
}

// DetachWorkspaces ends every workspace context and removes every backend from
// the host at once, returning the function that stops the detached processes
// (bounded). It runs when the project closes: a backend is shared by the windows
// that are open, and this client has one. Detaching now and stopping later keeps
// a stop on a background goroutine from ending a backend the next project starts.
func (s *Service) DetachWorkspaces() func() {
	if s == nil || s.Contexts == nil || s.Host == nil {
		return func() {}
	}
	stopObserving := s.toolchainProviders.Invalidate()
	s.Contexts.CloseAll()
	if s.workflow != nil {
		s.workflow.httpMu.Lock()
		if s.workflow.transport != nil {
			s.workflow.transport.CloseIdleConnections()
		}
		s.workflow.httpMu.Unlock()
	}
	stopBackend := s.Host.DetachAll()
	return func() {
		stopObserving()
		stopBackend()
	}
}

// contextsChanged tells running backends the contexts changed and refreshes the
// relay view. It is the observer of WorkspaceContexts and runs on its own
// goroutine so a slow backend never blocks opening or closing a project.
func (s *Service) contextsChanged() {
	go s.refreshWorkspaceContexts(context.Background())
}

func (s *Service) refreshWorkspaceContexts(ctx context.Context) {
	err := s.refreshWorkspaceContextsOnce(ctx)
	// log-exempt: 用户取消：只有取消原因时无需记录，超时和混合故障仍报告。
	if err != nil && !contextRefreshCanceled(err) && s.ContextIssue != nil {
		s.ContextIssue(ctx, err)
	}
}

// refreshWorkspaceContextsOnce keeps relay replacement and backend delivery
// ordered with other refreshes. Its caller reports failures after unlocking.
func (s *Service) refreshWorkspaceContextsOnce(ctx context.Context) error {
	s.contextsNotifyMu.Lock()
	defer s.contextsNotifyMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	revision := s.Contexts.Revision()
	if revision <= s.contextsRefreshRevision {
		return nil
	}
	// Queued observers can converge on the same revision. A later context change
	// can retry a failure. The deadline starts once this refresh owns the lock.
	s.contextsRefreshRevision = revision
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	relayErr := s.syncInstalledRelay(ctx)
	notifyErr := s.notifyWorkspaceContextsLocked(ctx, "", s.Contexts.Revision())
	return errors.Join(relayErr, notifyErr)
}

// syncInstalledRelay reads the inventory and hands it to Core as one step, so it cannot replace
// what a reload read after a later installation.
func (s *Service) syncInstalledRelay(ctx context.Context) error {
	s.relayMu.Lock()
	defer s.relayMu.Unlock()
	entries, err := s.Manager.Installed()
	if err != nil {
		return fmt.Errorf("list installed plugins for function relay: %w", err)
	}
	return s.SyncFunctionRelay(ctx, entries)
}

// A partial failure can contain both cancellation and a diagnostic failure.
func contextRefreshCanceled(err error) bool {
	switch wrapped := err.(type) {
	case interface{ Unwrap() []error }:
		for _, cause := range wrapped.Unwrap() {
			if !contextRefreshCanceled(cause) {
				return false
			}
		}
		return true
	case interface{ Unwrap() error }:
		return contextRefreshCanceled(wrapped.Unwrap())
	default:
		return errors.Is(err, context.Canceled)
	}
}

// notifyWorkspaceContextsLocked sends the newest revision once to each ready backend session.
// Callers hold contextsNotifyMu so activation and simultaneous open/close notifications cannot
// be delivered out of order. A new backend session always starts with no delivered revision.
func (s *Service) notifyWorkspaceContextsLocked(ctx context.Context, onlyPlugin string, revision uint64) error {
	if s.contextsNotified == nil {
		s.contextsNotified = make(map[string]workspaceNotificationRevision)
	}
	params, err := json.Marshal(map[string]uint64{"revision": revision})
	if err != nil {
		return err
	}
	ids := s.Host.RunningPlugins()
	for pluginID := range s.contextsNotified {
		if s.Host.Running(pluginID) == nil {
			delete(s.contextsNotified, pluginID)
		}
	}
	var failures []error
	for _, pluginID := range ids {
		if onlyPlugin != "" && pluginID != onlyPlugin {
			continue
		}
		session := s.Host.Running(pluginID)
		if err := s.notifyWorkspaceContextSessionLocked(ctx, session, revision, params); err != nil {
			if errors.Is(err, ErrBackendSuperseded) {
				continue
			}
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// notifyWorkspaceContextSessionLocked delivers revision directly to the captured
// session ID and records success against that exact session so concurrent
// replacement cannot redirect delivery or stamp a newer session's revision.
func (s *Service) notifyWorkspaceContextSessionLocked(ctx context.Context, session *BackendSession, revision uint64, params json.RawMessage) error {
	if session == nil {
		return nil
	}
	if session.isDetached() {
		return ErrBackendSuperseded
	}
	if !session.granted(grantWorkspace) || !session.isReady() {
		return nil
	}
	if s.contextsNotified == nil {
		s.contextsNotified = make(map[string]workspaceNotificationRevision)
	}
	last := s.contextsNotified[session.PluginID]
	if last.sessionID == session.Session.ID && last.revision >= revision {
		return nil
	}
	delivered, err := s.Host.NotifySession(ctx, session, grantWorkspace, notifyDidChangeCtxs, params)
	if err != nil {
		if session.isDetached() {
			return ErrBackendSuperseded
		}
		return fmt.Errorf("%s: %w", session.PluginID, err)
	}
	if !delivered {
		if session.isDetached() {
			return ErrBackendSuperseded
		}
		return fmt.Errorf("%s: workspace change notification was not delivered", session.PluginID)
	}
	s.contextsNotified[session.PluginID] = workspaceNotificationRevision{sessionID: session.Session.ID, revision: revision}
	return nil
}
