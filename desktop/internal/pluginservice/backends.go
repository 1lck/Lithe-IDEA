package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginlsp"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

// BackendRequest is the workspace a language server serves.
type BackendRequest struct {
	// ProviderSelected binds the pending start to the exact selected package
	// before preparing any runtime. The caller may cancel a superseded start.
	ProviderSelected func(pluginID, version string)
	// RootURI and WorkingDirectory are the workspace root.
	RootURI          any
	WorkingDirectory string
	// Context is captured while the window owns WorkingDirectory. A background
	// start cannot adopt a new context after the same path is reopened.
	Context ContextRef
	// Architecture is the platform architecture Core plans for.
	Architecture string
	// ProjectCodeAllowed is whether the user trusts the workspace. Without it Core plans no
	// language server that would run project code, and the start fails with
	// core.LaunchUntrustedWorkspace.
	ProjectCodeAllowed bool
	// RequirePlugin, when set, accepts only that plugin's server: a build provider or a debugger
	// that lives in it cannot use another one. The start fails with ErrServerNotSelected when the
	// user runs a different server for the language.
	RequirePlugin string
	// RuntimeProgress reports cancellable preparation before the bounded server
	// launch. It may be called from a worker goroutine.
	RuntimeProgress func(pluginruntime.Progress)
}

// LanguageSession is one running language server.
type LanguageSession struct {
	// PluginID and Version identify the package that is running.
	PluginID string
	Version  string
	// PluginName labels workspace preparation when there is no editor yet.
	PluginName string
	// LanguageID identifies the exact declaration used by this session.
	LanguageID string
	// ServerKey is the chosen server's key in the user's configuration, and Script the tuning
	// script that changed its start, empty without one.
	ServerKey string
	Script    string
	// Configured marks sessions whose choice or launch came from a user configuration.
	Configured bool
	// ConfigurationIssue is what of the user's configuration could not apply, for a notification.
	ConfigurationIssue error
	overrides          core.ServerOverrides
	// Warnings preserves partial discovery failures for the owning log boundary.
	Warnings  error
	manifest  json.RawMessage
	workspace string
	// Session is Core's session.
	Session pluginbackend.Session
	// Documents keeps the session's open documents in step with the editor.
	Documents *pluginlsp.Tracker
	// ContextID and ContextGeneration name the workspace context the server was
	// started for. A plugin backend reaches the server through them.
	ContextID         string
	ContextGeneration uint64
	// WorkspaceID is the opaque, stable per-workspace-root identity used to scope
	// Core log channels across restarts and project reopens without exposing paths.
	WorkspaceID string
	// Generation is raised each time the server starts for the context, so a
	// backend can tell which process a state or a notification belongs to.
	Generation uint64
	// temporary is the scratch directory of one backend-resolved start; it is
	// removed when the process ends.
	temporary string
	// launch is set when the backend's launch answer carried the server's
	// workspace configuration; an immediate setting change asks it again.
	launch *launchConfiguration
	languageSessionState
}

// LanguageServerProviderID returns the provider identifier passed to Core when starting the
// language server owned by pluginID.
func LanguageServerProviderID(pluginID string) string {
	return pluginID + "/language-server"
}

// LanguageServerProviderIDForWorkspace returns the provider identifier passed to Core when
// starting pluginID's language server for an opaque workspaceID, keeping distinct open
// projects on separate Core log channels while preserving log continuity when the same
// project is closed and reopened without exposing workspace paths.
func LanguageServerProviderIDForWorkspace(pluginID, workspaceID string) string {
	if workspaceID == "" {
		return LanguageServerProviderID(pluginID)
	}
	return pluginID + "/language-server/" + workspaceID
}

// StartLanguageServer starts the configured custom or plugin server for languageID.
//
// It returns a nil session and no error when nothing serves the language: that is
// the ordinary case for most files, not a failure.
func (s *Service) StartLanguageServer(ctx context.Context, entries []pluginmanager.Entry, languageID string, request BackendRequest) (*LanguageSession, error) {
	provider, choice, ok, err := s.chooseLanguageServer(ctx, entries, languageID, request)
	entry := provider.entry
	if !ok {
		return nil, err
	}
	if request.RequirePlugin != "" && (provider.custom || entry.Installed.ID != request.RequirePlugin) {
		return nil, errors.Join(err, ErrServerNotSelected)
	}
	if provider.custom {
		session, startErr := s.startCustomServer(ctx, languageID, choice, request)
		if session != nil {
			return s.publishCustomServer(ctx, session, request, err)
		}
		return nil, errors.Join(err, startErr)
	}
	if request.ProviderSelected != nil {
		request.ProviderSelected(entry.Installed.ID, entry.Installed.Version)
		if cancelErr := ctx.Err(); cancelErr != nil {
			return nil, errors.Join(err, cancelErr)
		}
	}
	ctx, preparation, preparationErr := s.beginRuntimePreparation(ctx, entry.Installed.ID)
	if preparationErr != nil {
		return nil, errors.Join(err, preparationErr)
	}
	var cleanupErr error
	defer func() { preparation.finish(cleanupErr) }()
	// The start is one attempt of the plugin's languageServers declaration. What fails before
	// the runner hands it to Core is the host's to record, as a launch it could not resolve;
	// Core records everything after the handoff.
	attempt := core.StartPluginAttempt(entry.Installed.ID, core.OperationLanguageServerStart, core.OriginOf(ctx).Operation)
	fail := func(cause error) (*LanguageSession, error) {
		s.EndAttempt(ctx, attempt, core.StageResolve, cause)
		return nil, errors.Join(err, cause)
	}
	// Runtime preparation, its verification and the launch each resolve tools. They
	// describe one moment, so every installation answers its version once.
	ctx = toolchain.ShareProbes(ctx)
	if choice.RequiresTrust && !request.ProjectCodeAllowed {
		return fail(untrustedLaunch())
	}
	manifest := provider.manifest
	workspaceContext, contextErr := s.workspaceForBackend(ctx, request)
	if contextErr != nil {
		return fail(contextErr)
	}
	settings, settingsErr := s.Settings.Load(ctx, manifest, request.WorkingDirectory)
	if settingsErr != nil {
		return fail(settingsErr)
	}
	var runtimes RuntimeEnvironment
	if provider.declared.HasManagedRuntimes {
		var runtimeErr error
		runtimes, runtimeErr = s.ensureRuntimes(ctx, manifest, entry.Installed.Path, entry.Installed.ID, entry.Installed.Version, false, &settings.State, request.RuntimeProgress)
		if runtimeErr != nil {
			return fail(runtimeErr)
		}
	}
	if _, contextErr := s.workspaceForBackend(ctx, request); contextErr != nil {
		return fail(contextErr)
	}
	// Downloads have their own cancellation and transport stall limits. Apply
	// the process-start budget only after the environment is ready, so slow
	// healthy downloads do not repeatedly lose their progress.
	ctx, cancelStart := context.WithTimeout(ctx, 2*time.Minute)
	defer cancelStart()
	// State lives beside the installed versions, never inside one: an installed
	// package is read-only for the host, and a version directory that changed
	// would no longer match the digest the user approved. Plugin-wide state
	// survives version updates and is removed on uninstall.
	stateDirectory := pluginpkg.DataRoot(s.Root, entry.Installed.ID)
	if stateErr := os.MkdirAll(stateDirectory, 0o700); stateErr != nil {
		return fail(stateErr)
	}
	workspaceID := ""
	if workspaceContext.Path != "" && s.Contexts != nil {
		workspaceID = s.Contexts.RootID(entry.Installed.ID, workspaceContext.Path)
	}
	start := pluginbackend.StartRequest{
		Manifest:           manifest,
		PackageDirectory:   entry.Installed.Path,
		PluginID:           entry.Installed.ID,
		ProviderID:         LanguageServerProviderIDForWorkspace(entry.Installed.ID, workspaceID),
		LanguageID:         languageID,
		Attempt:            attempt,
		StateDirectory:     stateDirectory,
		LogDirectory:       s.logDirectory(ctx, entry.Installed.ID),
		Architecture:       request.Architecture,
		Settings:           settings.State.Settings,
		ProjectSettings:    settings.State.ProjectSettings,
		RootURI:            request.RootURI,
		WorkingDirectory:   request.WorkingDirectory,
		ManagedTools:       runtimes.Tools,
		ProjectCodeAllowed: request.ProjectCodeAllowed,
	}
	temporary := ""
	var launch *launchConfiguration
	retention, hasRetention := declaredLanguageServerStateRetention(manifest, languageID)
	if provider.server.BackendLaunch {
		resolved, resolveErr := s.resolveBackendLaunch(ctx, entry.Installed.ID, entry.Installed.Version, manifest, languageID, workspaceContext, start, runtimes, provider.declared.RequiresTools)
		if resolveErr != nil {
			if choice.Overrides.Command == "" || ctx.Err() != nil {
				return fail(resolveErr)
			}
			// The user replaced the program, so a plugin that cannot find its own does not
			// stop the start; what it would have configured is missing and reported.
			choice.Issues = errors.Join(choice.Issues, resolveErr)
			resolved.plan = &core.PluginBackendPlan{}
		}
		start.Plan = resolved.plan
		start.WorkspaceStateDirectory = resolved.directories.workspaceState
		temporary = resolved.directories.temporary
		start.ServerTemporaryDirectory = temporary
		launch = resolved.configuration
	} else if hasRetention && workspaceContext.Path != "" {
		workspaceState, dirErr := languageServerWorkspaceStateDir(s.Root, entry.Installed.ID, languageID, workspaceContext.Path)
		if dirErr != nil {
			return fail(dirErr)
		}
		if mkdirErr := os.MkdirAll(workspaceState, 0o700); mkdirErr != nil {
			return fail(mkdirErr)
		}
		s.touchLanguageServerWorkspaceState(ctx, workspaceState)
		start.WorkspaceStateDirectory = workspaceState
	}
	if _, contextErr := s.workspaceForBackend(ctx, request); contextErr != nil {
		s.removeTemporary(ctx, temporary)
		return fail(contextErr)
	}
	scriptErr, tuneErr := s.tunePluginStart(ctx, &start, choice, languageID, request)
	if tuneErr != nil {
		s.removeTemporary(ctx, temporary)
		return fail(tuneErr)
	}
	started, startErr := s.Backend.Start(ctx, start)
	if startErr != nil {
		s.removeTemporary(ctx, temporary)
		return fail(startErr)
	}
	session := &LanguageSession{
		PluginID:          entry.Installed.ID,
		Version:           entry.Installed.Version,
		LanguageID:        languageID,
		PluginName:        provider.declared.Identity.DisplayName,
		Warnings:          err,
		manifest:          append(json.RawMessage(nil), manifest...),
		workspace:         request.WorkingDirectory,
		Session:           started,
		Documents:         pluginlsp.New(s.kernel, started.ID),
		ContextID:         workspaceContext.ContextID,
		ContextGeneration: workspaceContext.Generation,
		WorkspaceID:       workspaceID,
		temporary:         temporary,
		launch:            launch,
	}
	if choice.Server != nil {
		s.finishTuning(session, choice, scriptErr)
	}
	_, contextErr = s.workspaceForBackend(ctx, request)
	if contextErr == nil {
		contextErr = preparation.publish(ctx, func() { s.registerLanguageSession(session) })
	}
	if contextErr != nil {
		preparation.retryCleanup = func(stopCtx context.Context) error {
			return session.disposal.run(stopCtx, func() (bool, error) {
				disposed, err := s.Backend.StopAndDispose(stopCtx, started)
				if disposed {
					s.removeTemporary(stopCtx, temporary)
				}
				return disposed, s.runtimeStopFailure(stopCtx, disposed, err)
			})
		}
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backendStopTimeout)
		cleanupErr = preparation.retryCleanup(stopCtx)
		cancel()
		return fail(errors.Join(contextErr, cleanupErr))
	}
	if hasRetention && workspaceContext.Path != "" {
		s.pruneLanguageServerState(ctx, entry.Installed.ID, languageID, retention, workspaceContext.Path)
	}
	return session, nil
}

func (s *Service) workspaceForBackend(ctx context.Context, request BackendRequest) (WorkspaceContext, error) {
	if err := ctx.Err(); err != nil {
		return WorkspaceContext{}, err
	}
	if request.WorkingDirectory == "" {
		return WorkspaceContext{}, nil
	}
	workspace, err := s.checkedWorkspaceContext(ctx, request.Context)
	if err != nil {
		return WorkspaceContext{}, err
	}
	if filepath.Clean(workspace.Path) != filepath.Clean(request.WorkingDirectory) {
		return WorkspaceContext{}, ErrContextExpired
	}
	return workspace, nil
}

// ServeLanguageSession answers the session's host requests until it ends or ctx is
// done, passing every other event to observe, which may be nil.
func (s *Service) ServeLanguageSession(ctx context.Context, session *LanguageSession, observe pluginbackend.EventObserver) error {
	if session == nil {
		return nil
	}
	// Register cancellation before the reader can acquire the drain gate.
	// Teardown either cancels this wait or prevents it from starting.
	session.mu.Lock()
	if session.ended {
		session.mu.Unlock()
		return nil
	}
	if session.cancelServe != nil {
		session.mu.Unlock()
		return errors.New("language session already has an event reader")
	}
	reader, cancel := context.WithCancel(ctx)
	session.cancelServe = cancel
	session.mu.Unlock()
	// The service sees the events plugin backends depend on (completions of the
	// requests they forward, lifecycle changes, forwarded notifications) before
	// the window's observer, which keeps owning diagnostics and semantic answers.
	defer session.end()
	err := s.Backend.Serve(reader, session.Session, func(event core.BackendEvent) {
		if reader.Err() != nil {
			return
		}
		s.observeLanguage(session, event)
		if observe != nil {
			observe(event)
		}
	})
	if errors.Is(err, context.Canceled) && reader.Err() != nil && ctx.Err() == nil {
		return nil
	}
	return err
}

// RequestLanguageSession submits one semantic request to the session and returns
// the operation ID a later requestCompleted event carries.
func (s *Service) RequestLanguageSession(ctx context.Context, session *LanguageSession, request core.PluginSemanticRequest) (string, error) {
	if session == nil {
		return "", pluginbackend.ErrNoSession
	}
	return s.Backend.Request(ctx, session.Session, request)
}

// StopLanguageServer shuts a session down and disposes it.
func (s *Service) StopLanguageServer(ctx context.Context, session *LanguageSession) error {
	if session == nil {
		return nil
	}
	return session.disposal.run(ctx, func() (bool, error) {
		session.end()
		s.observeLanguage(session, core.BackendEvent{Type: "stateChanged", State: "stopped"})
		disposed, err := s.Backend.StopAndDispose(ctx, session.Session)
		if disposed {
			s.unregisterLanguageSession(session)
			s.removeTemporary(ctx, session.temporary)
		}
		return disposed, err
	})
}

func (s *Service) removeTemporary(ctx context.Context, directory string) {
	if directory == "" {
		return
	}
	removeAll := os.RemoveAll
	if s != nil && s.removeTempDir != nil {
		removeAll = s.removeTempDir
	}
	err := removeAll(directory)
	if err == nil {
		return
	}
	// log-exempt: 预期的缺失：临时目录尚未创建或已被移除。
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if s != nil && s.TempCleanupFailed != nil {
		if ctx == nil {
			ctx = context.Background()
		}
		s.TempCleanupFailed(ctx, err)
	}
}

// chooseLanguageServer picks the server the user's configuration selects for languageID.
func (s *Service) chooseLanguageServer(ctx context.Context, entries []pluginmanager.Entry, languageID string, request BackendRequest) (languageProvider, LanguageServerChoice, bool, error) {
	if s == nil || languageID == "" {
		return languageProvider{}, LanguageServerChoice{}, false, nil
	}
	snapshot, err := s.ReadInstalled(ctx, entries)
	err = errors.Join(err, snapshot.catalogErr)
	if s.serverKernel == nil {
		provider, ok := snapshot.languageServerProvider(languageID, "")
		return provider, LanguageServerChoice{}, ok, err
	}
	choice, resolveErr := s.resolveServers(ctx, snapshot, languageID, request.WorkingDirectory, request.ProjectCodeAllowed)
	if resolveErr != nil {
		return languageProvider{}, choice, false, errors.Join(err, resolveErr)
	}
	if choice.Server == nil {
		return languageProvider{}, choice, false, err
	}
	if choice.Server.Kind == core.ServerKindCustom {
		return languageProvider{custom: true}, choice, true, err
	}
	provider, ok := snapshot.languageServerProvider(languageID, choice.Server.PluginID)
	return provider, choice, ok, err
}

// tunePluginStart applies the user's configuration to a plugin server's start.
func (s *Service) tunePluginStart(ctx context.Context, start *pluginbackend.StartRequest, choice LanguageServerChoice, languageID string, request BackendRequest) (*ScriptError, error) {
	if choice.Server == nil || choice.Overrides.Empty() && choice.Script == nil {
		return nil, nil
	}
	plan := start.Plan
	if plan == nil {
		planned, err := s.kernel.PlanPluginLanguageServer(ctx, start.Manifest, languageID, start.Directories())
		if err != nil {
			return nil, err
		}
		plan = &planned
	}
	tuned, scriptErr, err := s.tune(ctx, plan, choice, languageID, request)
	if err != nil {
		return nil, err
	}
	start.Plan = &tuned
	if tuned.Launch.Kind == core.LaunchCommand {
		if start.Executable, err = ResolveServerProgram(tuned.Launch.Command, request.WorkingDirectory); err != nil {
			return nil, err
		}
	}
	return scriptErr, nil
}

// publishCustomServer registers a started server of the user's own, unless its workspace closed
// while it started.
func (s *Service) publishCustomServer(ctx context.Context, session *LanguageSession, request BackendRequest, warnings error) (*LanguageSession, error) {
	session.Warnings = warnings
	session.Documents = pluginlsp.New(s.kernel, session.Session.ID)
	if _, err := s.workspaceForBackend(ctx, request); err != nil {
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backendStopTimeout)
		defer cancel()
		_, stopErr := s.Backend.StopAndDispose(stopCtx, session.Session)
		return nil, errors.Join(err, stopErr)
	}
	s.registerLanguageSession(session)
	return session, nil
}

// LanguageServerProvider reports the enabled plugin that serves languageID.
//
// Only the newest installed version of each plugin is considered, which is the
// same rule the language contributions use: installing a version does not remove
// the earlier one, and the older version must not answer for the plugin.
//
// The error summarises plugins whose manifests could not be read; the others are
// still searched, so one broken package does not hide a working provider.
func (s *Service) LanguageServerProvider(ctx context.Context, entries []pluginmanager.Entry, languageID string) (pluginmanager.Entry, bool, error) {
	provider, ok, err := s.languageServerProvider(ctx, entries, languageID)
	return provider.entry, ok, err
}

type languageProvider struct {
	installedManifest
	// custom marks a server of the user's own, which has no package.
	custom   bool
	declared core.PluginContributions
	server   core.ContributedLanguageServer
}

func (s *Service) languageServerProvider(ctx context.Context, entries []pluginmanager.Entry, languageID string) (languageProvider, bool, error) {
	if s == nil || languageID == "" {
		return languageProvider{}, false, nil
	}
	snapshot, err := s.ReadInstalled(ctx, entries)
	provider, ok := snapshot.languageServerProvider(languageID, "")
	return provider, ok, errors.Join(err, snapshot.catalogErr)
}

// languageServerProvider finds the server pluginID declares for languageID, or the first
// plugin's when pluginID is empty.
func (snapshot InstalledSnapshot) languageServerProvider(languageID, pluginID string) (languageProvider, bool) {
	for i, installed := range snapshot.manifests {
		if pluginID != "" && installed.entry.Installed.ID != pluginID {
			continue
		}
		declared := snapshot.contributions(i)
		for _, server := range declared.LanguageServers {
			if server.LanguageID == languageID {
				return languageProvider{installedManifest: installed, declared: declared, server: server}, true
			}
		}
	}
	return languageProvider{}, false
}
