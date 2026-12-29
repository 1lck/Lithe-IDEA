package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
)

const (
	// backendStartTimeout bounds resolving and launching one plugin backend.
	backendStartTimeout = 2 * time.Minute
	// backendReadyTimeout bounds waiting for a started backend to finish
	// initialize and register the function a call needs.
	backendReadyTimeout = 60 * time.Second
	// backendStopTimeout bounds one shutdown. Core keeps the session until it is
	// disposed, so it covers both the graceful stop and the disposal.
	backendStopTimeout = 30 * time.Second
	// backendFunctionTimeout is a call's deadline when the caller gives none.
	backendFunctionTimeout = 60 * time.Second
	// DefaultBackendIdleTimeout is how long an idle backend with no active calls,
	// open channels, host resources, or live sessions stays alive before being stopped to return
	// memory to the OS.
	DefaultBackendIdleTimeout = 5 * time.Minute
)

// Errors a backend call reports.
var (
	// ErrBackendUnavailable reports a plugin that declares no backend, is not
	// installed or enabled, or whose backend stopped.
	ErrBackendUnavailable = errors.New("plugin backend is not available")
	// ErrBackendSuperseded reports that a backend activation target no longer
	// matches the enabled plugin version or was detached/replaced by the host.
	// It wraps ErrBackendUnavailable so callers matching ErrBackendUnavailable
	// keep working while lifecycle callers can separate routine supersession
	// from an unexpected startup crash.
	ErrBackendSuperseded = fmt.Errorf("plugin backend target was superseded: %w", ErrBackendUnavailable)
)

// FunctionError is a plugin function that ended with an error.
type FunctionError struct {
	// Code is Core's code, such as plugin.function.failed.
	Code string
	// Message is the backend's message.
	Message string
	// PluginCode is the plugin's own error code, when it supplied one.
	PluginCode string
}

func (e *FunctionError) Error() string { return e.Code + ": " + e.Message }

// PluginWebError preserves the structured failure when a backend call crosses
// the desktop page adapter. Embedded event failures inherit this conversion.
func (e *FunctionError) PluginWebError() core.PluginWebError {
	return core.PluginWebError{Code: e.Code, Message: e.Message, PluginErrorCode: e.PluginCode}
}

// BackendHost keeps at most one backend process per plugin and starts it on
// demand: when a workspace opens for a plugin that asks for it, when its
// language server needs a launch answer, or when another plugin calls it.
//
// It owns the serve loop of each session, so a call can wait for its completion
// event without the caller owning an event loop.
type BackendHost struct {
	service *Service
	mu      sync.Mutex
	// sessions are the running backends by plugin ID.
	sessions map[string]*BackendSession
	// Retiring sessions no longer receive calls. Keep their identity until
	// Core releases the files, even across a restart of the same plugin.
	retiring map[*BackendSession]struct{}
	// starting makes concurrent EnsureBackend calls for one plugin share a start.
	starting map[string]*backendStart
	// idleTimeout, when positive, stops idle backends that have no active calls,
	// open channels, host resources, or external holds reported by canIdleStop.
	idleTimeout time.Duration
	canIdleStop func(pluginID string) bool
	nextOp      atomic.Uint64
}

type backendStart struct {
	done   chan struct{}
	cancel context.CancelFunc
}

func (s *backendStart) stop() {
	s.cancel()
	select {
	case <-s.done:
	case <-time.After(backendStopTimeout):
	}
}

func newBackendHost(service *Service) *BackendHost {
	return &BackendHost{service: service, sessions: make(map[string]*BackendSession), starting: make(map[string]*backendStart), retiring: make(map[*BackendSession]struct{})}
}

// BackendSession is one running plugin backend and its serve loop.
type BackendSession struct {
	manifest json.RawMessage
	host     *BackendHost
	PluginID string
	Version  string
	Session  pluginbackend.Session
	cancel   context.CancelFunc
	done     chan struct{}
	// stopErr is published by closing done, after native shutdown/disposal.
	stopErr  error
	disposed bool
	disposal sessionDisposal

	mu                    sync.Mutex
	ready                 bool
	ended                 bool
	detached              bool
	functions             map[string]bool
	keymapImportProviders map[string]bool
	waiters               map[string]chan core.BackendEvent
	// progress receives the requestProgress results of calls that asked for them.
	progress map[string]func(json.RawMessage)
	// changed is closed and replaced whenever ready, functions or ended change.
	changed chan struct{}
	// openChannels is how many channels to other plugins' backends Core last reported.
	openChannels int
	// openViews is how many windows the backend draws itself are open (processview.go).
	openViews int
	// lastActive and idleTimer track idle lifetime for optional idle reclamation.
	lastActive time.Time
	idleTimer  *time.Timer
}

// SetIdlePolicy configures automatic shutdown of idle plugin backends after
// timeout. When canStop is non-nil, a backend is only stopped if canStop(pluginID)
// returns true. Passing timeout <= 0 disables idle reclamation.
func (h *BackendHost) SetIdlePolicy(timeout time.Duration, canStop func(pluginID string) bool) {
	h.mu.Lock()
	h.idleTimeout = timeout
	h.canIdleStop = canStop
	running := make([]*BackendSession, 0, len(h.sessions))
	for _, session := range h.sessions {
		running = append(running, session)
	}
	h.mu.Unlock()
	for _, session := range running {
		session.touch()
	}
}

// Running returns the running backend of a plugin, or nil.
func (h *BackendHost) Running(pluginID string) *BackendSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	session := h.sessions[pluginID]
	if session != nil && session.isEnded() {
		return nil
	}
	return session
}

// RunningPlugins lists the plugins whose backend is running, sorted.
func (h *BackendHost) RunningPlugins() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := make([]string, 0, len(h.sessions))
	for id, session := range h.sessions {
		if !session.isEnded() {
			ids = append(ids, id)
		}
	}
	return ids
}

// EnsureBackend starts the plugin's backend when it is not running and returns
// its session. It does not wait for the backend to finish initialize; Call does.
func (h *BackendHost) EnsureBackend(ctx context.Context, pluginID string) (*BackendSession, error) {
	return h.ensureBackend(ctx, pluginID, "")
}

// RefreshBackends brings already active backends to the versions Core selected
// for the refreshed inventory. Unused plugins stay stopped; ordinary function
// calls keep their in-memory fast path instead of rescanning installed packages.
// Call it off the UI thread before publishing the new contribution catalogs.
// Note: 更新边界见 .agents/notes/implemented/bug-fix/2026-12-08-plugin-backend-version-refresh.md。
func (s *Service) RefreshBackends(ctx context.Context, snapshot InstalledSnapshot) error {
	if s == nil || s.Host == nil {
		return nil
	}
	var failures []error
	for _, installed := range snapshot.manifests {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		id, version := installed.entry.Installed.ID, installed.entry.Installed.Version
		s.Host.mu.Lock()
		previous, starting := s.Host.sessions[id], s.Host.starting[id] != nil
		active := starting || (previous != nil && !previous.isEnded() && previous.Version != version)
		s.Host.mu.Unlock()
		if !active {
			continue
		}
		// A start that predates the inventory refresh must finish before the
		// version check. ensureBackend also rejects a superseded snapshot before
		// touching the current process.
		session, err := s.Host.ensureBackend(ctx, id, version)
		if err == nil && session.granted(grantWorkspace) {
			// The old session's workspace registrations were released. Replay
			// the latest contexts only after the replacement can handle them.
			readyCtx, cancel := context.WithTimeout(ctx, backendReadyTimeout)
			err = session.waitFor(readyCtx, func() bool { return session.ready })
			cancel()
			if err == nil {
				s.contextsNotifyMu.Lock()
				err = s.notifyWorkspaceContextsLocked(ctx, id, s.Contexts.Revision())
				s.contextsNotifyMu.Unlock()
			}
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("refresh backend %s@%s: %w", id, version, err))
		}
	}
	return errors.Join(failures...)
}

// EnsureBackendVersion starts the plugin's backend only when the selected enabled
// package matches version (or any enabled version when version is empty).
func (h *BackendHost) EnsureBackendVersion(ctx context.Context, pluginID, version string) (*BackendSession, error) {
	return h.ensureBackend(ctx, pluginID, version)
}

// A registry refresh, build activation, or toolchain query names Core's selected
// version. Updating the package can change its functions or provider behavior
// without changing their IDs.
func (h *BackendHost) ensureBackend(ctx context.Context, pluginID, version string) (*BackendSession, error) {
	for {
		h.mu.Lock()
		if wait, busy := h.starting[pluginID]; busy {
			h.mu.Unlock()
			select {
			case <-wait.done:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		previous := h.sessions[pluginID]
		if previous != nil && !previous.isEnded() && (version == "" || previous.Version == version) {
			h.mu.Unlock()
			return previous, nil
		}
		startCtx, cancel := context.WithCancel(ctx)
		start := &backendStart{done: make(chan struct{}), cancel: cancel}
		h.starting[pluginID] = start
		h.mu.Unlock()
		// Participate in the same admission barrier as language servers. A
		// start detached while Core launches it can still return a process.
		// Publish its ownership before releasing the barrier.
		work, preparation, err := h.service.beginRuntimePreparation(startCtx, pluginID)
		var session *BackendSession
		if err == nil {
			session, err = h.start(work, pluginID, version, previous)
		}
		h.mu.Lock()
		if h.starting[pluginID] != start {
			err = context.Canceled
		} else {
			delete(h.starting, pluginID)
			if session != nil {
				err = preparation.publish(work, func() { h.sessions[pluginID] = session })
			}
		}
		cancel()
		if session != nil {
			serveCtx, stop := context.WithCancel(context.Background())
			session.cancel = stop
			if err != nil {
				h.retiring[session] = struct{}{}
				session.markDetached()
				stop()
			}
			go session.serve(serveCtx)
		}
		h.mu.Unlock()
		var cleanupErr error
		if session != nil && err != nil {
			preparation.retryCleanup = session.stopAndConfirm
			stopCtx, release := context.WithTimeout(context.WithoutCancel(ctx), backendStopTimeout)
			cleanupErr = preparation.retryCleanup(stopCtx)
			release()
			err = errors.Join(err, cleanupErr)
			session = nil
		} else if session != nil {
			session.touch()
		}
		if preparation != nil {
			preparation.finish(cleanupErr)
		}
		close(start.done)
		return session, err
	}
}

func (h *BackendHost) start(ctx context.Context, pluginID, version string, previous *BackendSession) (*BackendSession, error) {
	s := h.service
	installed, declared, err := s.selectedManifest(ctx, pluginID, version)
	if err != nil {
		return nil, err
	}
	entry, manifest := installed.entry, installed.manifest
	if !declared.HasBackend {
		return nil, fmt.Errorf("%w: %s declares no backend", ErrBackendUnavailable, pluginID)
	}
	// Validate the current package before ending the old session. A delayed
	// query for a superseded version must leave the new session alone.
	if previous != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		previous.markDetached()
		if err := previous.stopAndConfirm(ctx); err != nil {
			return nil, err
		}
	}
	settings, err := s.Settings.Load(ctx, manifest, "")
	if err != nil {
		return nil, err
	}
	directories := s.backendDirectories(ctx, entry.Installed.ID, entry.Installed.Version)
	if err := directories.create(); err != nil {
		return nil, err
	}
	startCtx, cancelStart := context.WithTimeout(ctx, backendStartTimeout)
	defer cancelStart()
	started, err := s.Backend.Start(startCtx, pluginbackend.StartRequest{
		Manifest:              manifest,
		PackageDirectory:      entry.Installed.Path,
		PluginID:              entry.Installed.ID,
		ProviderID:            entry.Installed.ID + "/backend",
		ToolchainProviders:    declared.ToolchainProviderIDs,
		KeymapImportProviders: manifestKeymapImportProviderIDs(manifest),
		StateDirectory:        directories.state,
		LogDirectory:          directories.log,
		Architecture:          core.PluginArchitecture(),
		Settings:              settings.State.Settings,
		ProjectSettings:       settings.State.ProjectSettings,
		// A backend belongs to no workspace: it starts with its plugin-wide state
		// directory as root and working directory.
		RootURI:          fileURI(directories.state),
		WorkingDirectory: directories.state,
	})
	if err != nil {
		return nil, err
	}
	session := &BackendSession{
		host: h, manifest: manifest, PluginID: pluginID, Version: entry.Installed.Version, Session: started,
		done:      make(chan struct{}),
		functions: make(map[string]bool), waiters: make(map[string]chan core.BackendEvent), progress: make(map[string]func(json.RawMessage)),
		changed:    make(chan struct{}),
		lastActive: time.Now(),
	}
	return session, nil
}

// Stop ends one plugin's backend, bounded. A missing backend is not an error.
func (h *BackendHost) Stop(pluginID string) { h.Detach(pluginID)() }

// Detach removes one plugin's backend from the host at once, so a later start
// begins a new session, and returns the function that stops the detached process
// (bounded). Detaching synchronously and stopping later keeps a stop that runs on
// a background goroutine from killing a backend started after it.
func (h *BackendHost) Detach(pluginID string) func() {
	h.mu.Lock()
	session := h.sessions[pluginID]
	if session != nil {
		h.retireLocked(session)
	}
	start := h.starting[pluginID]
	delete(h.starting, pluginID)
	h.mu.Unlock()
	if session != nil {
		session.markDetached()
	}
	if start != nil {
		start.cancel()
	}
	return func() {
		if start != nil {
			start.stop()
		}
		if session != nil {
			session.stop()
		}
	}
}

// StopAll ends every backend, bounded. It runs when the project closes, the
// plugin set changes and the client quits.
func (h *BackendHost) StopAll() { h.DetachAll()() }

// DetachAll is Detach for every backend.
func (h *BackendHost) DetachAll() func() {
	h.mu.Lock()
	sessions := make([]*BackendSession, 0, len(h.sessions))
	for _, session := range h.sessions {
		sessions = append(sessions, session)
		h.retireLocked(session)
	}
	starts := h.starting
	h.starting = make(map[string]*backendStart)
	h.mu.Unlock()
	for _, session := range sessions {
		session.markDetached()
	}
	for _, start := range starts {
		start.cancel()
	}
	return func() {
		var group sync.WaitGroup
		for _, session := range sessions {
			group.Go(session.stop)
		}
		for _, start := range starts {
			group.Go(start.stop)
		}
		group.Wait()
	}
}

// Notify sends a host notification to a running backend that holds the grant.
// A backend that is not running or not granted never sees it.
func (h *BackendHost) Notify(ctx context.Context, pluginID, grant, method string, params json.RawMessage) {
	_, _ = h.NotifyResult(ctx, pluginID, grant, method, params)
}

// NotifyResult reports whether a negotiated notification reached a ready backend.
// Unlike Notify, it lets lifecycle callers retry from current state when a session started
// after the state change that normally causes the notification.
func (h *BackendHost) NotifyResult(ctx context.Context, pluginID, grant, method string, params json.RawMessage) (bool, error) {
	return h.NotifySession(ctx, h.Running(pluginID), grant, method, params)
}

// NotifySession sends a host notification directly to a captured ready session
// without re-looking up the plugin, so a concurrent replacement cannot redirect
// delivery to a different session ID.
func (h *BackendHost) NotifySession(ctx context.Context, session *BackendSession, grant, method string, params json.RawMessage) (bool, error) {
	if session == nil || session.isDetached() || !session.granted(grant) || !session.isReady() {
		return false, nil
	}
	return h.service.kernel.SendPluginHostNotification(ctx, session.Session.ID, method, params)
}

// Call invokes one function of the plugin's backend, starting it first, and
// waits for the answer. workspaceContext may be nil for a call that names none.
func (h *BackendHost) Call(ctx context.Context, pluginID, function string, params, workspaceContext json.RawMessage, timeout time.Duration) (json.RawMessage, error) {
	session, err := h.EnsureBackend(ctx, pluginID)
	if err != nil {
		return nil, err
	}
	return session.Call(ctx, function, params, workspaceContext, timeout)
}

// CallWithProgress is Call that hands progress, the requestProgress results
// `{ message?, percentage? }` of the call, to progress as they arrive.
func (h *BackendHost) CallWithProgress(ctx context.Context, pluginID, function string, params, workspaceContext json.RawMessage, timeout time.Duration, progress func(json.RawMessage)) (json.RawMessage, error) {
	session, err := h.EnsureBackend(ctx, pluginID)
	if err != nil {
		return nil, err
	}
	return session.call(ctx, function, params, workspaceContext, timeout, progress)
}

// Functions starts the plugin's backend and returns the sorted IDs of the
// functions it registered once it is ready.
func (h *BackendHost) Functions(ctx context.Context, pluginID string) ([]string, error) {
	session, err := h.EnsureBackend(ctx, pluginID)
	if err != nil {
		return nil, err
	}
	waitCtx, cancel := context.WithTimeout(ctx, backendReadyTimeout)
	defer cancel()
	var functions []string
	err = session.waitFor(waitCtx, func() bool {
		if !session.ready {
			return false
		}
		functions = make([]string, 0, len(session.functions))
		for id := range session.functions {
			functions = append(functions, id)
		}
		return true
	})
	sort.Strings(functions)
	return functions, err
}

// WaitReady waits until this captured backend session finishes initialize,
// ends, or ctx is done, without starting another backend if it was detached.
func (b *BackendSession) WaitReady(ctx context.Context) error {
	waitCtx, cancel := context.WithTimeout(ctx, backendReadyTimeout)
	defer cancel()
	return b.waitFor(waitCtx, func() bool { return b.ready })
}

// Call invokes one function and waits for its completion event.
func (b *BackendSession) Call(ctx context.Context, function string, params, workspaceContext json.RawMessage, timeout time.Duration) (json.RawMessage, error) {
	return b.call(ctx, function, params, workspaceContext, timeout, nil)
}

func (b *BackendSession) call(ctx context.Context, function string, params, workspaceContext json.RawMessage, timeout time.Duration, progress func(json.RawMessage)) (json.RawMessage, error) {
	if timeout <= 0 {
		timeout = backendFunctionTimeout
	}
	return b.invoke(ctx, function, progress, func(operation string) (string, error) {
		return b.host.service.kernel.InvokePluginFunctionInContext(ctx, b.Session.ID, operation, b.PluginID, function, params, workspaceContext, int(timeout/time.Millisecond))
	})
}

func (b *BackendSession) callNativeView(ctx context.Context, function string, params, workspaceContext json.RawMessage) (json.RawMessage, error) {
	return b.invoke(ctx, function, nil, func(operation string) (string, error) {
		return b.host.service.kernel.InvokeNativeViewFunction(ctx, b.Session.ID, operation, b.PluginID, function, params, workspaceContext)
	})
}

func (b *BackendSession) invoke(ctx context.Context, function string, progress func(json.RawMessage), submit func(string) (string, error)) (json.RawMessage, error) {
	// Initialization and function registration are bounded, not the business call.
	waitCtx, cancel := context.WithTimeout(ctx, backendReadyTimeout)
	err := b.waitFor(waitCtx, func() bool { return b.ready && b.functions[function] })
	cancel()
	if err != nil {
		return nil, fmt.Errorf("plugin function %s is not available: %w", function, err)
	}
	operation := fmt.Sprintf("host-call-%d", b.host.nextOp.Add(1))
	completed := make(chan core.BackendEvent, 1)
	b.mu.Lock()
	if b.detached {
		b.mu.Unlock()
		return nil, ErrBackendSuperseded
	}
	if b.ended {
		b.mu.Unlock()
		return nil, ErrBackendUnavailable
	}
	b.waiters[operation] = completed
	if progress != nil {
		b.progress[operation] = progress
	}
	b.lastActive = time.Now()
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.waiters, operation)
		delete(b.progress, operation)
		b.mu.Unlock()
		b.touch()
	}()
	if _, err := submit(operation); err != nil {
		return nil, err
	}
	select {
	case event := <-completed:
		return decodeCompletion(event)
	case <-ctx.Done():
		cancelCtx, cancelDone := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelDone()
		_ = b.host.service.kernel.CancelPluginOperation(cancelCtx, b.Session.ID, operation)
		return nil, ctx.Err()
	}
}

// decodeCompletion turns a requestCompleted event into a value or an error.
func decodeCompletion(event core.BackendEvent) (json.RawMessage, error) {
	if event.Type == "" && len(event.Error) == 0 && len(event.Result) == 0 {
		return nil, ErrBackendUnavailable
	}
	if len(event.Error) != 0 && string(event.Error) != "null" {
		failure := decodeEventError(event.Error)
		return nil, failure
	}
	var result struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(event.Result, &result); err != nil {
		return nil, fmt.Errorf("decode function result: %w", err)
	}
	if len(result.Value) == 0 {
		return json.RawMessage("null"), nil
	}
	return result.Value, nil
}

// eventFailure is a completed request that failed, with Core's code and details.
type eventFailure struct {
	FunctionError
	Details json.RawMessage
}

// Unwrap lets callers outside this package find the FunctionError, whose message is the plugin's own.
func (e *eventFailure) Unwrap() error { return &e.FunctionError }

func decodeEventError(raw json.RawMessage) *eventFailure {
	var decoded struct {
		Code       string          `json:"code"`
		Message    string          `json:"message"`
		PluginCode string          `json:"pluginErrorCode"`
		Details    json.RawMessage `json:"details"`
	}
	_ = json.Unmarshal(raw, &decoded)
	if decoded.Code == "" {
		decoded.Code = "plugin.host.failed"
	}
	return &eventFailure{FunctionError: FunctionError{Code: decoded.Code, Message: decoded.Message, PluginCode: decoded.PluginCode}, Details: decoded.Details}
}

// waitFor blocks until check (called with the session lock held) is true, the
// session ended or ctx is done.
func (b *BackendSession) waitFor(ctx context.Context, check func() bool) error {
	for {
		b.mu.Lock()
		if b.detached {
			b.mu.Unlock()
			return ErrBackendSuperseded
		}
		if b.ended {
			b.mu.Unlock()
			return ErrBackendUnavailable
		}
		if check() {
			b.mu.Unlock()
			return nil
		}
		changed := b.changed
		b.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (b *BackendSession) signal() {
	close(b.changed)
	b.changed = make(chan struct{})
}

// hasFunction reports whether the backend registered a function.
func (b *BackendSession) hasFunction(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.functions[id]
}

func (b *BackendSession) isEnded() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ended || b.detached
}

func (b *BackendSession) isReady() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ready && !b.ended && !b.detached
}

func (b *BackendSession) markDetached() {
	b.mu.Lock()
	if !b.detached {
		b.detached = true
		b.signal()
	}
	b.mu.Unlock()
}

func (b *BackendSession) isDetached() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.detached
}

func (b *BackendSession) granted(grant string) bool {
	for _, name := range b.Session.Granted {
		if name == grant {
			return true
		}
	}
	return false
}

// serve runs the session's event loop until it ends.
func (b *BackendSession) serve(ctx context.Context) {
	defer close(b.done)
	defer b.stopIdleTimer()
	err := b.host.service.Backend.Serve(ctx, b.Session, b.observe)
	b.mu.Lock()
	b.ended = true
	for _, waiter := range b.waiters {
		select {
		case waiter <- core.BackendEvent{}:
		default:
		}
	}
	b.signal()
	b.mu.Unlock()
	// log-exempt: 用户取消：停止或替换后台会话时主动 cancel 结束事件循环。
	if err != nil && !(errors.Is(ctx.Err(), context.Canceled) && errors.Is(err, context.Canceled)) && b.host.service.BackendIssue != nil {
		b.host.service.BackendIssue(ctx, err)
	}
	// Everything the session created in the host goes with it.
	b.host.service.resources.releaseSession(b.Session.ID)
	b.host.service.keymapSnapshots.revokeSession(b.Session.ID)
	// Keep the session registered until its process is disposed so the next
	// start can wait for it, even if the event loop has already ended.
	stopCtx, cancel := context.WithTimeout(context.Background(), backendStopTimeout)
	defer cancel()
	b.disposed, b.stopErr = b.host.service.Backend.StopAndDispose(stopCtx, b.Session)
	if b.disposed {
		b.host.forget(b)
	}
}

// retireLocked transfers the current route to the retained set under h.mu.
func (h *BackendHost) retireLocked(session *BackendSession) {
	delete(h.sessions, session.PluginID)
	h.retiring[session] = struct{}{}
}

func (h *BackendHost) forget(session *BackendSession) {
	h.mu.Lock()
	delete(h.retiring, session)
	if h.sessions[session.PluginID] == session {
		delete(h.sessions, session.PluginID)
	}
	h.mu.Unlock()
}

func (h *BackendHost) detachIfSame(session *BackendSession) func() {
	h.mu.Lock()
	if h.sessions[session.PluginID] != session {
		h.mu.Unlock()
		return func() {}
	}
	h.retireLocked(session)
	h.mu.Unlock()
	session.markDetached()
	return session.stop
}

func (h *BackendHost) idlePolicy() (time.Duration, func(string) bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.idleTimeout, h.canIdleStop
}

func (b *BackendSession) touch() {
	timeout, _ := b.host.idlePolicy()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lastActive = time.Now()
	if timeout <= 0 || b.ended || b.detached {
		if b.idleTimer != nil {
			b.idleTimer.Stop()
			b.idleTimer = nil
		}
		return
	}
	if b.idleTimer == nil {
		b.idleTimer = time.AfterFunc(timeout, b.checkIdle)
		return
	}
	b.idleTimer.Reset(timeout)
}

func (b *BackendSession) stopIdleTimer() {
	b.mu.Lock()
	timer := b.idleTimer
	b.idleTimer = nil
	b.mu.Unlock()
	if timer != nil {
		timer.Stop()
	}
}

// idleBlocked checks holds owned outside the session. The policy callback
// can inspect the running backend, so no registry or session lock may be held.
func (b *BackendSession) idleBlocked(canStop func(string) bool) bool {
	service := b.host.service
	return service.resources.hasSession(b.Session.ID) ||
		service.keymapSnapshots.hasSession(b.Session.ID) ||
		(service.Runs != nil && len(service.Runs.Active()) > 0) ||
		(canStop != nil && !canStop(b.PluginID))
}

// caller holds b.mu.
func (b *BackendSession) hasActivityLocked() bool {
	return len(b.waiters) > 0 || b.openChannels > 0 || b.openViews > 0
}

func (b *BackendSession) checkIdle() {
	timeout, canStop := b.host.idlePolicy()
	if timeout <= 0 {
		return
	}
	b.mu.Lock()
	if b.ended || b.detached {
		b.mu.Unlock()
		return
	}
	// The end of a call, of the last channel or of the last view starts the timer again.
	if b.hasActivityLocked() {
		b.mu.Unlock()
		return
	}
	remaining := timeout - time.Since(b.lastActive)
	if remaining > 0 {
		if b.idleTimer != nil {
			b.idleTimer.Reset(remaining)
		}
		b.mu.Unlock()
		return
	}
	b.mu.Unlock()

	if b.idleBlocked(canStop) {
		b.mu.Lock()
		if !b.ended && !b.detached && b.idleTimer != nil {
			b.idleTimer.Reset(timeout)
		}
		b.mu.Unlock()
		return
	}
	b.host.detachIfSame(b)()
}

// observe records the lifecycle facts calls depend on and routes completions.
func (b *BackendSession) observe(event core.BackendEvent) {
	switch event.Type {
	case "stateChanged":
		if event.State == "ready" {
			b.mu.Lock()
			b.ready = true
			b.signal()
			b.mu.Unlock()
		}
	case "functionsChanged":
		var change struct {
			Functions []string `json:"functions"`
			Removed   []string `json:"removed"`
		}
		if json.Unmarshal(event.Result, &change) == nil {
			b.mu.Lock()
			for _, id := range change.Functions {
				b.functions[id] = true
			}
			for _, id := range change.Removed {
				delete(b.functions, id)
			}
			b.signal()
			b.mu.Unlock()
			if len(change.Removed) > 0 {
				b.host.service.withdrawEditorProviderFunctions(b.PluginID, b.Session.ID, change.Removed)
			}
		}
	case "keymapImportProviders":
		var negotiated struct {
			Providers []string `json:"providers"`
		}
		if json.Unmarshal(event.Result, &negotiated) == nil {
			b.mu.Lock()
			b.keymapImportProviders = make(map[string]bool, len(negotiated.Providers))
			for _, id := range negotiated.Providers {
				b.keymapImportProviders[id] = true
			}
			b.signal()
			b.mu.Unlock()
		}
	case "requestCompleted":
		b.mu.Lock()
		waiter := b.waiters[event.OperationID]
		b.mu.Unlock()
		if waiter != nil {
			select {
			case waiter <- event:
			default:
			}
		}
	case "requestProgress":
		b.mu.Lock()
		report := b.progress[event.OperationID]
		b.mu.Unlock()
		if report != nil {
			report(event.Result)
		}
	case "pluginChannelsChanged":
		var channels struct {
			Open int `json:"open"`
		}
		if json.Unmarshal(event.Result, &channels) == nil {
			b.mu.Lock()
			b.openChannels = channels.Open
			b.mu.Unlock()
			b.touch()
		}
	case "functionProviderStartRequired":
		// Core holds a cross-plugin call or a channel until the other plugin's
		// backend is ready; starting it is plain I/O the host owes.
		var request struct {
			PluginID string `json:"pluginID"`
		}
		if json.Unmarshal(event.Result, &request) == nil && request.PluginID != "" {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), backendStartTimeout)
				defer cancel()
				_, _ = b.host.EnsureBackend(ctx, request.PluginID)
			}()
		}
	}
}

// stop ends the serve loop and the Core session, bounded.
//
// It asks Core to stop the session before cancelling the serve loop. The loop sits in a Core
// event wait of up to five seconds that a context cancellation does not wake, so cancelling
// first would make every stop wait out a random part of that idle bound. The stop request
// queues a lifecycle event that wakes the wait at once; the cancellation then covers a loop
// that was between waits. One deadline bounds both steps. Stopping several sessions runs them
// in parallel (see DetachAll), so quitting costs the slowest backend's own shutdown.
func (b *BackendSession) stop() {
	ctx, release := context.WithTimeout(context.Background(), backendStopTimeout)
	defer release()
	if err := b.stopAndWait(ctx); err != nil && b.host.service.BackendIssue != nil {
		b.host.service.BackendIssue(ctx, err)
	}
}

func (b *BackendSession) stopAndWait(ctx context.Context) error {
	// A loop that already ended is not blocked, and its StopAndDispose is under way.
	b.mu.Lock()
	pumpEnded := b.ended
	b.mu.Unlock()
	if !pumpEnded {
		// log-exempt: 同一次失败已经记录过：serve 随后的 StopAndDispose 重复这个幂等停止请求，Core 的会话生命周期事件经 forwardLog 记录失败。
		_ = b.host.service.Backend.RequestStop(ctx, b.Session)
	}
	b.cancel()
	select {
	case <-b.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// detachOwned removes every route before a language server can block
// shutdown. The lifecycle barrier has already canceled and awaited launches.
// Keep sessions from idle, project close and async detach until confirmation.
func (h *BackendHost) detachOwned(id string) []*BackendSession {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	if b := h.sessions[id]; b != nil {
		h.retireLocked(b)
	}
	var pending []*BackendSession
	for b := range h.retiring {
		if b.PluginID == id {
			pending = append(pending, b)
		}
	}
	h.mu.Unlock()
	for _, b := range pending {
		b.markDetached()
	}
	return pending
}

// The event pump owns the first disposal. Its result is immutable after done.
// Only a later attempt may retry an unconfirmed disposal, and concurrent
// callers share one successful receipt.
func (b *BackendSession) stopAndConfirm(ctx context.Context) error {
	return b.disposal.run(ctx, func() (bool, error) {
		var retry bool
		select {
		case <-b.done:
			retry = true
		default:
			if err := b.stopAndWait(ctx); err != nil {
				return false, err
			}
		}
		disposed, err := b.disposed, b.stopErr
		if retry && !disposed {
			disposed, err = b.host.service.Backend.StopAndDispose(ctx, b.Session)
		}
		if disposed {
			b.host.forget(b)
		}
		return disposed, b.host.service.runtimeStopFailure(ctx, disposed, err)
	})
}

// pluginDirectories are the writable locations of one start.
type pluginDirectories struct {
	state, workspaceState, log, temporary string
}

func (d pluginDirectories) create() error {
	for _, directory := range []string{d.state, d.workspaceState, d.log} {
		if directory == "" {
			continue
		}
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// backendDirectories places the plugin-wide state beside the installed versions,
// never inside one: an installed package is read-only for the host, and a
// version directory that changed would no longer match the digest the user
// approved. The plugin root is the platform's plugin storage, not the app bundle.
// The log directory is the log session's, which the log store has already created.
func (s *Service) backendDirectories(ctx context.Context, pluginID, _ string) pluginDirectories {
	return pluginDirectories{
		state: pluginpkg.DataRoot(s.Root, pluginID),
		log:   s.logDirectory(ctx, pluginID),
	}
}

// logDirectory is the ${logDir} of a process started for pluginID, or empty when the window
// has no local log store.
func (s *Service) logDirectory(ctx context.Context, pluginID string) string {
	if s.LogDirectory == nil {
		return ""
	}
	return s.LogDirectory(ctx, pluginID)
}

// fileURI is the file URL of an absolute native path.
func fileURI(path string) string {
	slashed := filepath.ToSlash(path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	return (&url.URL{Scheme: "file", Path: slashed}).String()
}
