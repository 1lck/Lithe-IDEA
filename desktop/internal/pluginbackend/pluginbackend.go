// Package pluginbackend runs a plugin backend process through Core.
//
// Core owns the process, the protocol and the event stream; this package decides
// what may be started and answers what the process asks the host for. Both halves
// are refusals: a launch plan is verified against the installed package before a
// single byte is executed, and a forwarded host request is answered only through
// a handler that was registered for exactly that method.
//
// The package imports the Core bridge because it is the bridge's caller. Its
// tests therefore need the Core static library, which scripts/desktop/desktop-go.sh
// builds and links.
package pluginbackend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"weak"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

const (
	// EventHostRequest is the runtime event carrying one forwarded host request.
	EventHostRequest = "hostRequest"
	// eventWaitMilliseconds bounds one event wait. Core returns as soon as an
	// event arrives, so this is an idle bound rather than a delay.
	eventWaitMilliseconds = 5000
	defaultStopTimeout    = 30 * time.Second
	// maxStopWaitMilliseconds is the longest bounded wait Core accepts in one stop.
	maxStopWaitMilliseconds = core.MaxStopWaitMilliseconds
	destroyCleanupTimeout   = 5 * time.Second
)

var (
	// ErrNoSession reports work asked of a session that was never opened.
	ErrNoSession = errors.New("plugin backend session is not open")
	// ErrRequest reports a start request this host will not run.
	ErrRequest             = errors.New("plugin backend start request is not usable")
	errHostResponseAborted = errors.New("plugin host request did not finish")
)

// SharedProviderError reports a provider that reuses a language-server session.
// The caller that owns that session must attach the build request to it rather
// than let this runner start a second process.
type SharedProviderError struct {
	BuildSystemID string
	LanguageID    string
}

func (e *SharedProviderError) Error() string {
	return fmt.Sprintf("build provider %s shares the %s language-server session", e.BuildSystemID, e.LanguageID)
}

// SessionUnavailableError reports that a plugin server is not running and
// preserves any startup or exit diagnostic recorded for the user.
type SessionUnavailableError struct {
	PluginID   string
	LanguageID string
	Detail     string
}

func (e *SessionUnavailableError) Error() string {
	base := fmt.Sprintf("the %s language server of %s is not running", e.LanguageID, e.PluginID)
	if e.Detail != "" {
		return base + ": " + e.Detail
	}
	return base
}

func (e *SessionUnavailableError) Unwrap() error {
	return ErrNoSession
}

// Kernel is the part of the Core client this package uses. *core.Client
// satisfies it.
type Kernel interface {
	PlanPluginBackend(ctx context.Context, manifest json.RawMessage, directories core.PluginBackendDirectories) (core.PluginBackendPlan, error)
	PlanPluginLanguageServer(ctx context.Context, manifest json.RawMessage, languageID string, directories core.PluginBackendDirectories) (core.PluginBackendPlan, error)
	PlanPluginBuildProvider(ctx context.Context, manifest json.RawMessage, buildSystemID string, directories core.PluginBackendDirectories) (core.PluginBackendPlan, error)
	PlanPluginVcsProvider(ctx context.Context, manifest json.RawMessage, vcsProviderID string, directories core.PluginBackendDirectories) (core.PluginBackendPlan, error)
	StartPluginBackend(ctx context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error)
	StartPluginLanguageServer(ctx context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error)
	WaitBackendEvents(ctx context.Context, session string, timeoutMilliseconds int) ([]core.BackendEvent, error)
	StopPluginBackend(ctx context.Context, session string, waitMilliseconds int) (core.PluginBackendStopReceipt, error)
	DestroyPluginBackend(ctx context.Context, session string) (core.PluginBackendDestroyReceipt, error)
	SetDetailedDiagnostics(ctx context.Context, session string, enabled bool) error
	RespondPluginHostRequest(ctx context.Context, session, requestID string, result json.RawMessage, failure *core.PluginHostFailure) error
	DescribePluginHostAPI(ctx context.Context) ([]core.PluginHostAPIMethod, error)
	AuthorizePluginHostAPI(ctx context.Context, method, service string, grants []string) (core.PluginHostAPIAuthorization, error)
	RequestPluginSemantics(ctx context.Context, request core.PluginSemanticRequest) (string, error)
	RequestPluginBuild(ctx context.Context, request core.PluginBuildProviderRequest) (string, error)
	RequestPluginVcs(ctx context.Context, request core.PluginVcsRequest) (string, error)
	InvokePluginFunction(ctx context.Context, session, operation, plugin, function string, params json.RawMessage) (string, error)
	InvokePluginFunctionInContext(ctx context.Context, session, operation, plugin, function string, params, workspaceContext json.RawMessage, timeoutMilliseconds int) (string, error)
	SendPluginHostNotification(ctx context.Context, session, method string, params json.RawMessage) (bool, error)
	PluginServerRequest(ctx context.Context, session, operation, plugin, server, method string, params json.RawMessage, timeoutMilliseconds int) (string, error)
	PluginServerNotify(ctx context.Context, session, plugin, server, method string, params json.RawMessage) (bool, error)
	CancelPluginOperation(ctx context.Context, session, operation string) error
}

// StartRequest is everything the host must supply before a backend can run.
type StartRequest struct {
	// Manifest is Core's normalised manifest, not the bytes read from disk.
	Manifest json.RawMessage
	// PackageDirectory is the installed package root.
	PackageDirectory string
	// PluginID and ProviderID identify what will run.
	PluginID   string
	ProviderID string
	// LanguageID selects a language server declaration. Empty starts the
	// plugin's backend instead.
	LanguageID string
	// BuildSystemID selects a build-system provider instead of a language
	// server or generic backend. It is empty for those roles.
	BuildSystemID string
	// VcsProviderID selects a VCS provider the same way. It is empty for the
	// other roles.
	VcsProviderID string
	// ToolchainProviders are the provider IDs from the approved backend manifest.
	ToolchainProviders []string
	// KeymapImportProviders are the shortcut import provider IDs from the approved backend manifest.
	KeymapImportProviders []string
	// Role is the Core session role. Empty keeps the historical backend role;
	// a build provider names "build" and a VCS provider "vcs".
	Role string
	// Locale overrides the runner's current UI language tag for this start when non-empty.
	Locale string
	// StateDirectory and the other directories are writable locations the host
	// created before starting.
	StateDirectory          string
	WorkspaceStateDirectory string
	LogDirectory            string
	TemporaryDirectory      string
	// ServerTemporaryDirectory is a private, host-created launch directory
	// for one language server. Only an orphan cleanup takes ownership.
	// TemporaryDirectory can be shared and must never be removed here.
	ServerTemporaryDirectory string
	// Architecture is the platform Core plans for.
	Architecture string
	// RemoteConnection binds a workspace process to the attachment
	// captured when its owner requested the launch.
	RemoteConnection *core.RemoteWorkspaceConnection
	// PrepareUI provides local storage if Core places a process serving a
	// remote workspace on the UI host. Workspace processes never call it.
	PrepareUI func(context.Context, *StartRequest) error
	// PrepareRemote deploys the package files Core selected to the captured host.
	PrepareRemote func(context.Context, []string) (string, error)
	// PrepareRemoteTools installs pinned runtimes needed by a launch after
	// Core has confirmed that the process runs on the workspace host.
	PrepareRemoteTools     func(context.Context) (map[string]ToolExecutable, error)
	remotePackageDirectory string
	// Settings are the plugin's own settings, opaque to this package.
	Settings map[string]json.RawMessage
	// ProjectSettings is the separately captured project override layer.
	ProjectSettings map[string]json.RawMessage
	// ProjectCodeAllowed is whether the user trusts the workspace. Without it Core plans no
	// language server, build provider process or VCS provider that would run project code
	// (core.LaunchUntrustedWorkspace).
	ProjectCodeAllowed bool
	// Environment is added to the provider process environment. It is for host
	// integration tests and host-owned facts, never plugin-controlled secrets.
	Environment map[string]string
	// BuildCommandPath is consulted only for a standalone packaged build provider.
	BuildCommandPath func(context.Context) (string, error)
	// ManagedTools are per-launch installations verified by the managed runtime resolver.
	// They are never stored as global defaults or used by a different plugin/session.
	ManagedTools map[string]ToolExecutable
	// ManagedToolConnection binds remote tool paths to their verified attachment.
	// Local installations leave it nil.
	ManagedToolConnection *core.RemoteWorkspaceConnection
	// BeforeResolveTool lets a launch owner capture the sources that determine
	// the selected installation. It runs only before host toolchain resolution.
	BeforeResolveTool func(context.Context) error
	// Preparation starts a private resolver without workspace services or the
	// cross-plugin function relay. Only direct host invocations may reach it.
	Preparation bool
	// RootURI and WorkingDirectory are the workspace the backend serves.
	RootURI          any
	WorkingDirectory string
	// Plan is an already decoded launch plan, such as the one Core returns for
	// the answer of a backend-resolved language-server launch.
	// When set the runner does not plan again; the plan is still verified
	// against the installed package exactly like a planned one.
	Plan *core.PluginBackendPlan
	// InitializeTimeoutMilliseconds bounds the provider's startup handshake.
	// Zero keeps Core's default. A host test whose fixture is a large
	// instrumented binary raises it so scheduler load cannot masquerade as a
	// provider failure.
	InitializeTimeoutMilliseconds int
	// Attempt is the languageServer/start attempt of a language-server start. The runner hands
	// it to Core with the start itself, so the host records only what fails before that and
	// Core records the rest. It is nil for every other role.
	Attempt *core.PluginAttempt
}

// Session is one running plugin backend.
type Session struct {
	owner *sessionOwner
	// ID is Core's session identifier.
	ID string
	// PluginID and ProviderID identify what is running; Channel is the v2 log
	// channel Core assigned when starting the session.
	PluginID   string
	ProviderID string
	Channel    string
	// Version comes from Core's validated launch plan, not a pathname or UI draft.
	Version string
	// ProcessID is the operating system process, when Core reports one.
	ProcessID int
	// Granted is the host-service grant list the session started with: the
	// plan's list narrowed to what this host answers. A host notification is
	// only sent for a service in it.
	Granted []string
}

// Runner plans, starts, serves and stops plugin backends.
type Runner struct {
	sessions *RetiredSessions
	kernel   Kernel
	services *pluginhost.Services
	// lookup resolves a bare command name for a system-command launch. It is
	// exec.LookPath in production and a test replaces it to describe a machine.
	lookup func(name string) (string, error)
	// commands adds the directories the host installed each plugin's commands
	// into to lookup. Nil looks up PATH only.
	commands *pluginhost.CommandStore
	// tools resolves a plan's {kind: "tool"} launch to an executable. Nil refuses
	// such a launch rather than guessing a program.
	tools       ToolResolver
	toolEntries ToolEntryResolver
	// initializeTimeout is the startup-handshake deadline applied to a request
	// that does not carry its own. Zero keeps Core's default.
	initializeTimeout time.Duration
	// logFacts receives the catalog facts Core attaches to runtime events. Nil
	// drops them.
	logFacts LogFacts
	// eventGates serializes each session's drain-and-forward step, so Serve and
	// StopAndDispose never interleave their batches' catalog facts.
	eventGates struct {
		mu       sync.Mutex
		sessions map[string]*eventGate
	}
	// hostAPIFailed receives Core host-API catalog or authorization failures.
	hostAPIFailed atomic.Pointer[HostAPIFailed]
	// trace is the detailed-diagnostics switch of the sessions this runner started.
	trace traceSwitch
	// locale holds the UI's current BCP 47 language tag for newly started sessions.
	locale atomic.Pointer[string]
}

// LogFacts receives one catalog fact Core attached to a session's runtime event:
// the catalog level, the event id and the fields Core already validated and
// redacted. The writer derives the channel from them exactly as Core did. It runs
// on the goroutine that read the event, so it must queue the fact, not write it.
type LogFacts func(level core.LogLevel, event string, fields map[string]any)

// HostAPI failure stages passed to HostAPIFailed.
const (
	HostAPIStageDescribe  = "describe"
	HostAPIStageAuthorize = "authorize"
)

// HostAPIFailed receives failures from Core's plugins.hostApi.describe or
// plugins.hostApi.authorize calls.
type HostAPIFailed func(ctx context.Context, stage string, err error)

// SetHostAPIFailed installs the sink for host-API catalog and authorization
// failures. It may be called safely at startup before sessions run.
func (r *Runner) SetHostAPIFailed(sink HostAPIFailed) {
	if sink == nil {
		r.hostAPIFailed.Store(nil)
		return
	}
	r.hostAPIFailed.Store(&sink)
}

func (r *Runner) reportHostAPIFailure(ctx context.Context, stage string, err error) {
	if r == nil || err == nil {
		return
	}
	if sink := r.hostAPIFailed.Load(); sink != nil && *sink != nil {
		(*sink)(ctx, stage, err)
	}
}

// SetLogFacts installs the sink of the facts on runtime events. It must be called
// before the first Start.
func (r *Runner) SetLogFacts(sink LogFacts) { r.logFacts = sink }

// forwardLog hands the catalog fact event carries to the sink, once. Core puts a
// fact on any event type, terminal stateChanged events included, and leaves the
// identity off a fact that failed its own catalog check, so only an event with
// an id and a level is a fact. Numbers are kept as written, so a large integer is
// not rounded on its way to the writer.
func (r *Runner) forwardLog(event core.BackendEvent) {
	if r.logFacts == nil || event.Event == "" || event.Level == "" {
		return
	}
	fields := map[string]any{}
	if len(event.Fields) != 0 {
		decoder := json.NewDecoder(bytes.NewReader(event.Fields))
		decoder.UseNumber()
		if decoder.Decode(&fields) != nil {
			return
		}
	}
	r.logFacts(core.LogLevel(event.Level), event.Event, fields)
}

func (r *Runner) forwardLogBatch(events []core.BackendEvent) {
	if r.logFacts == nil || len(events) == 0 {
		return
	}
	for _, event := range events {
		r.forwardLog(event)
	}
}

// eventGate serializes one session's drain-and-forward steps. Serve and StopAndDispose
// both drain the session's event queue; a batch must reach the sink before the next
// batch is drained, or a later batch can overtake an earlier one.
type eventGate struct {
	held chan struct{}
	refs int
}

// Each session drains and forwards a whole batch in order. Waiting for an
// earlier drain must respect the caller's deadline, even if Core or a log
// sink has not yet returned. The reference includes queued callers.
func (r *Runner) lockEventGate(ctx context.Context, sessionID string) (func(), error) {
	r.eventGates.mu.Lock()
	if r.eventGates.sessions == nil {
		r.eventGates.sessions = make(map[string]*eventGate)
	}
	gate := r.eventGates.sessions[sessionID]
	if gate == nil {
		gate = &eventGate{held: make(chan struct{}, 1)}
		r.eventGates.sessions[sessionID] = gate
	}
	gate.refs++
	r.eventGates.mu.Unlock()
	drop := func() {
		r.eventGates.mu.Lock()
		gate.refs--
		if gate.refs == 0 {
			delete(r.eventGates.sessions, sessionID)
		}
		r.eventGates.mu.Unlock()
	}
	select {
	case gate.held <- struct{}{}:
		unlock := func() { <-gate.held; drop() }
		if err := ctx.Err(); err != nil {
			unlock()
			return nil, err
		}
		return unlock, nil
	case <-ctx.Done():
		drop()
		return nil, ctx.Err()
	}
}

// waitAndForward drains the session's next event batch and forwards its catalog facts
// under the session's drain gate, so facts reach the sink in Core's order.
func (r *Runner) waitAndForward(ctx context.Context, sessionID string) ([]core.BackendEvent, error) {
	release, err := r.lockEventGate(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	defer release()
	events, err := r.kernel.WaitBackendEvents(ctx, sessionID, eventWaitMilliseconds)
	if err != nil {
		return nil, err
	}
	r.forwardLogBatch(events)
	return events, nil
}

// destroyAndForward disposes the session and forwards the facts of the events Core
// drained into the receipt, under the session's drain gate.
func (r *Runner) destroyAndForward(
	ctx context.Context,
	sessionID string,
) (core.PluginBackendDestroyReceipt, error) {
	release, err := r.lockEventGate(ctx, sessionID)
	if err != nil {
		return core.PluginBackendDestroyReceipt{}, err
	}
	defer release()
	receipt, err := r.kernel.DestroyPluginBackend(ctx, sessionID)
	if len(receipt.Events) > 0 {
		r.forwardLogBatch(receipt.Events)
	}
	return receipt, err
}

// SetInitializeTimeout sets the startup-handshake deadline of every backend
// whose request does not name one. A host test whose fixture is a large
// instrumented binary raises it so scheduler load cannot masquerade as a
// provider failure. It must be called before the first Start; zero keeps
// Core's default.
func (r *Runner) SetInitializeTimeout(timeout time.Duration) { r.initializeTimeout = timeout }

// SetLocale updates the UI language tag forwarded to subsequent backend, language
// server, build provider, and VCS starts without restarting running sessions.
func (r *Runner) SetLocale(locale string) {
	if r == nil {
		return
	}
	value := locale
	r.locale.Store(&value)
}

// Locale returns the UI language tag currently configured on this runner.
func (r *Runner) Locale() string {
	if r == nil {
		return ""
	}
	selected := r.locale.Load()
	if selected == nil {
		return ""
	}
	return *selected
}

// ToolExecutable is the installation a tool launch resolved to: the program and
// the environment its selection declares (such as the tool's home and PATH).
type ToolExecutable struct {
	Path        string
	Home        string
	Environment map[string]string
	PathPrepend []string
	// Arguments are the complete vector Core instantiated for a package entry.
	Arguments []string
}

// ToolEntryLaunch contains verified native paths and the opaque inputs to
// Core's tool template. No host code interprets a tool's entry grammar.
type ToolEntryLaunch struct {
	Tool, Executable, Home, Entry, MinimumVersion string
	RuntimeArguments, Arguments                   []string
}

// ToolEntryResolver applies a Core-owned tool template to verified native facts.
type ToolEntryResolver func(context.Context, string, string, ToolEntryLaunch) (ToolExecutable, error)

// SetToolEntryResolver installs the entry planner before any backend starts.
func (r *Runner) SetToolEntryResolver(resolver ToolEntryResolver) { r.toolEntries = resolver }

// ToolResolver resolves the tool definition a plugin launch names to the
// executable the host runs, using the host's toolchain layers for the workspace
// the process serves (workingDirectory, empty for a process with no workspace).
type ToolResolver func(ctx context.Context, pluginID, workingDirectory, tool string) (ToolExecutable, error)

// SetToolResolver installs the resolver for tool launches. It must be called
// before the first Start.
func (r *Runner) SetToolResolver(resolver ToolResolver) { r.tools = resolver }

// SetCommandStore installs the record of the commands the host installed for
// plugins, so a plugin's system-command launches find them after PATH. It must
// be called before the first Start.
func (r *Runner) SetCommandStore(store *pluginhost.CommandStore) { r.commands = store }

// New returns a runner that answers host requests with services.
func New(kernel Kernel, services *pluginhost.Services) *Runner {
	if services == nil {
		// A runner always holds a registry: a nil one would panic the first time a
		// backend asked the host for anything.
		services = pluginhost.NewServices()
	}
	r := &Runner{kernel: kernel, services: services, lookup: exec.LookPath}
	r.sessions = &RetiredSessions{runner: weak.Make(r), kernel: kernel}
	return r
}

// Start resolves Core's launch plan, verifies every path it names against the
// installed package, narrows the host services to what this host can answer and
// then starts the process.
func (r *Runner) Start(ctx context.Context, request StartRequest) (Session, error) {
	if r == nil || r.kernel == nil {
		return Session{}, errors.New("pluginbackend: no kernel")
	}
	if err := checkStartRequest(request); err != nil {
		return Session{}, err
	}
	ctx = core.WithoutRemoteWorkspace(ctx)
	attachment := request.RemoteConnection
	plan, err := r.plan(ctx, request, request.PrepareUI != nil || request.PrepareRemote != nil)
	if err != nil {
		return Session{}, err
	}
	if request.BuildSystemID != "" {
		if plan.BuildProvider == nil {
			return Session{}, fmt.Errorf("%w: the plan names no build provider", ErrRequest)
		}
		if plan.BuildProvider.LanguageServer != "" {
			// A shared provider keeps one process per language. Returning the
			// session it already uses is the caller's job; starting a second
			// process would violate the contract.
			return Session{}, &SharedProviderError{
				BuildSystemID: request.BuildSystemID,
				LanguageID:    plan.BuildProvider.LanguageServer,
			}
		}
	}
	uiProcess := attachment != nil && plan.Placement == "ui"
	if uiProcess && request.PrepareUI != nil {
		if err := request.PrepareUI(ctx, &request); err != nil {
			return Session{}, err
		}
		plan, err = r.plan(ctx, request, false)
		if err != nil {
			return Session{}, err
		}
	}
	remote := attachment
	processDirectory := request.WorkingDirectory
	if uiProcess {
		remote = nil
		processDirectory = request.StateDirectory
		if !filepath.IsAbs(processDirectory) {
			return Session{}, fmt.Errorf("%w: a UI process requires a local state directory", ErrRequest)
		}
	}
	if request.VcsProviderID != "" && plan.VcsProvider == nil {
		return Session{}, fmt.Errorf("%w: the plan names no VCS provider", ErrRequest)
	}
	if plan.Owner != nil && plan.Owner.PluginID != request.PluginID {
		return Session{}, fmt.Errorf("%w: launch plan belongs to another plugin", ErrRequest)
	}
	var resolved pluginhost.Resolved
	if remote != nil {
		if request.LanguageID == "" && request.VcsProviderID == "" && request.BuildSystemID == "" {
			return Session{}, fmt.Errorf("%w: the backend must run on the UI host", ErrRequest)
		}
		if len(plan.RequiredPackagePaths) != 0 {
			if request.PrepareRemote == nil {
				return Session{}, fmt.Errorf("%w: the plugin has no deployment adapter", ErrRequest)
			}
			directory, prepareErr := request.PrepareRemote(remote.Context(ctx), plan.RequiredPackagePaths)
			if prepareErr != nil {
				return Session{}, prepareErr
			}
			request.remotePackageDirectory = directory
			request.Plan = nil
			plan, err = r.plan(ctx, request, false)
			if err != nil {
				return Session{}, err
			}
		}
		systemCommand := plan.Launch.Kind == pluginhost.LaunchSystemCommand && len(plan.Launch.Commands) != 0
		tool := plan.Launch.Kind == pluginhost.LaunchTool && plan.Launch.Tool != ""
		packaged := plan.Launch.Kind == pluginhost.LaunchPackaged && plan.Launch.RemoteExecutable != ""
		if (!systemCommand && !tool && !packaged) ||
			len(plan.RequiredDirectories) != 0 || len(plan.WritablePaths) != 0 {
			return Session{}, fmt.Errorf("%w: the plan has no available launch on the workspace host", ErrRequest)
		}
		if tool && plan.Launch.RemoteExecutable == "" && request.PrepareRemoteTools != nil {
			request.ManagedTools, err = request.PrepareRemoteTools(remote.Context(ctx))
			if err != nil {
				return Session{}, err
			}
			request.ManagedToolConnection = remote
		}
		resolved.Executable = plan.Launch.RemoteExecutable
		resolved.Entry = plan.Launch.Entry
	} else {
		resolved, err = pluginhost.VerifyLaunch(request.PackageDirectory, LaunchFromPlan(plan))
		if err != nil {
			return Session{}, err
		}
	}
	var granted []string
	if !request.Preparation && len(plan.Backend.HostServices) > 0 && r.services != nil {
		catalog, err := r.kernel.DescribePluginHostAPI(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return Session{}, ctx.Err()
			}
			r.reportHostAPIFailure(ctx, HostAPIStageDescribe, err)
		} else {
			granted = pluginhost.GrantServices(plan.Backend.HostServices, catalog, r.services)
		}
	}
	// A packaged launch runs the program the package ships; a runtime launch runs the
	// packaged runtime, which VerifyLaunch put in Runtime; a system-command launch
	// names a bare command the host resolves itself.
	executable := resolved.Executable
	if executable == "" {
		executable = resolved.Runtime
	}
	if executable == "" && remote == nil && plan.Launch.Kind == pluginhost.LaunchSystemCommand {
		executable, err = pluginhost.ResolveCommand(plan.Launch.Commands, r.commands.Lookup(request.PluginID, r.lookup))
		if err != nil {
			return Session{}, err
		}
	}
	if executable == "" && plan.Launch.Kind == pluginhost.LaunchRuntime && plan.Launch.Tool != "" {
		// A runtime launch without a packaged runtime names the host runtime
		// that loads the package's entry. The host resolves the tool; the entry
		// was already verified above.
		executable, err = pluginhost.ResolveCommand([]string{plan.Launch.Tool}, r.lookup)
		if err != nil {
			return Session{}, err
		}
	}
	arguments := Arguments(plan, resolved.Entry)
	// A tool entry is instantiated by Core using its declaring plugin's
	// template after native path verification. This also covers packaged tools.
	var toolEnvironment map[string]string
	var toolPathPrepend []string
	if plan.Launch.Kind == pluginhost.LaunchTool && resolved.Entry != "" {
		if r.toolEntries == nil {
			return Session{}, fmt.Errorf("%w: this host cannot instantiate tool entries", ErrRequest)
		}
		toolCtx := ctx
		home := ""
		if remote != nil {
			toolCtx = remote.Context(ctx)
			if executable == "" && remote.SameAttachment(request.ManagedToolConnection) {
				managed := request.ManagedTools[plan.Launch.Tool]
				executable, home = managed.Path, managed.Home
			}
		}
		if executable == "" && request.BeforeResolveTool != nil {
			if err := request.BeforeResolveTool(ctx); err != nil {
				return Session{}, err
			}
		}
		tool, err := r.toolEntries(toolCtx, request.PluginID, processDirectory, ToolEntryLaunch{
			Tool: plan.Launch.Tool, Executable: executable, Home: home, Entry: resolved.Entry,
			MinimumVersion: plan.Launch.MinimumVersion, RuntimeArguments: plan.Launch.RuntimeArguments, Arguments: plan.Arguments,
		})
		if err != nil {
			return Session{}, err
		}
		executable, toolEnvironment, arguments = tool.Path, tool.Environment, tool.Arguments
		toolPathPrepend = tool.PathPrepend
	}
	// A bare tool launch uses the selected installation and the opaque args.
	if executable == "" && plan.Launch.Kind == pluginhost.LaunchTool {
		tool, managed := request.ManagedTools[plan.Launch.Tool]
		managedOnHost := remote == nil && request.ManagedToolConnection == nil ||
			remote.SameAttachment(request.ManagedToolConnection)
		if !managed || !managedOnHost {
			if r.tools == nil {
				return Session{}, fmt.Errorf("%w: this host cannot resolve tool launches", ErrRequest)
			}
			if request.BeforeResolveTool != nil {
				if err := request.BeforeResolveTool(ctx); err != nil {
					return Session{}, err
				}
			}
			toolCtx := ctx
			if remote != nil {
				toolCtx = remote.Context(ctx)
			}
			var err error
			tool, err = r.tools(toolCtx, request.PluginID, processDirectory, plan.Launch.Tool)
			if err != nil {
				return Session{}, err
			}
		}
		executable, toolEnvironment, toolPathPrepend = tool.Path, tool.Environment, tool.PathPrepend
	}
	if executable == "" && (remote == nil || plan.Launch.Kind == pluginhost.LaunchTool) {
		return Session{}, fmt.Errorf("%w: the plan names no program", ErrRequest)
	}
	role := request.Role
	if role == "" {
		role = "backend"
	}
	locale := request.Locale
	if locale == "" {
		locale = r.Locale()
	}
	start := core.PluginBackendStart{
		ProviderID:             request.ProviderID,
		PluginID:               request.PluginID,
		Role:                   role,
		Locale:                 locale,
		ExecutablePath:         executable,
		UIProcess:              uiProcess,
		Arguments:              arguments,
		Environment:            mergeEnvironment(mergeEnvironment(toolEnvironment, plan.Environment), request.Environment),
		SessionPolicy:          plan.SessionPolicy,
		RootURI:                request.RootURI,
		WorkingDirectory:       processDirectory,
		HostServices:           granted,
		ToolchainProviders:     request.ToolchainProviders,
		KeymapImportProviders:  request.KeymapImportProviders,
		HostOptions:            hostOptions(granted, r.services),
		InitializationOptions:  plan.InitializationOptions,
		WorkspaceConfiguration: plan.WorkspaceConfiguration,

		InitializeTimeoutMilliseconds: request.InitializeTimeoutMilliseconds,
	}
	if request.BuildSystemID != "" && plan.Launch.Kind == pluginhost.LaunchPackaged && request.BuildCommandPath != nil {
		extra, err := request.BuildCommandPath(ctx)
		if err != nil {
			return Session{}, err
		}
		if extra != "" {
			start.Environment = AppendBuildPath(start.Environment, extra)
		}
	}
	if start.InitializeTimeoutMilliseconds == 0 && r.initializeTimeout > 0 {
		start.InitializeTimeoutMilliseconds = int(r.initializeTimeout / time.Millisecond)
	}
	if request.Preparation {
		enabled := false
		start.FunctionRelayEnabled = &enabled
	}
	if remote != nil {
		start.ExecutablePath = ""
		start.RemoteCommands = plan.Launch.Commands
		start.RemoteExecutablePath = executable
		start.RemotePathPrepend = toolPathPrepend
	}
	if attachment != nil {
		ctx = attachment.Context(ctx)
	}
	owner, err := r.sessions.begin(request.PluginID)
	if err != nil {
		return Session{}, err
	}
	var started core.PluginBackendStarted
	if request.LanguageID != "" {
		// From here Core owns the attempt: it records the launch, the early exit, the
		// initialize failure, the deadline or the finish.
		start.StartupOperation = request.Attempt.HandOff()
		started, err = r.kernel.StartPluginLanguageServer(ctx, start)
	} else {
		started, err = r.kernel.StartPluginBackend(ctx, start)
	}
	if err != nil {
		close(owner.ready)
		r.sessions.forget(owner)
		return Session{}, err
	}
	owner.id = started.SessionID
	owner.temporary = request.ServerTemporaryDirectory
	close(owner.ready)
	session := Session{
		owner:      owner,
		ID:         started.SessionID,
		PluginID:   request.PluginID,
		ProviderID: request.ProviderID,
		Channel:    started.Channel,
		Granted:    granted,
	}
	if plan.Owner != nil {
		session.Version = plan.Owner.Version
	}
	if started.ProcessID != nil {
		session.ProcessID = *started.ProcessID
	}
	r.trackTrace(session.ID)
	return session, nil
}

func (r *Runner) plan(ctx context.Context, request StartRequest, probeLocalPlacement bool) (core.PluginBackendPlan, error) {
	if request.Plan != nil {
		return *request.Plan, nil
	}
	directories := core.PluginBackendDirectories{
		PluginDirectory:         request.PackageDirectory,
		RemotePluginDirectory:   request.remotePackageDirectory,
		StateDirectory:          request.StateDirectory,
		WorkspaceStateDirectory: request.WorkspaceStateDirectory,
		LogDirectory:            request.LogDirectory,
		TemporaryDirectory:      request.TemporaryDirectory,
		Architecture:            request.Architecture,
		RemoteWorkspace:         request.RemoteConnection != nil,
		ProbeLocalPlacement:     probeLocalPlacement,
		Settings:                request.Settings,
		ProjectSettings:         request.ProjectSettings,
		ProjectCodeAllowed:      request.ProjectCodeAllowed,
	}
	switch {
	case request.BuildSystemID != "":
		return r.kernel.PlanPluginBuildProvider(ctx, request.Manifest, request.BuildSystemID, directories)
	case request.VcsProviderID != "":
		return r.kernel.PlanPluginVcsProvider(ctx, request.Manifest, request.VcsProviderID, directories)
	case request.LanguageID != "":
		return r.kernel.PlanPluginLanguageServer(ctx, request.Manifest, request.LanguageID, directories)
	default:
		return r.kernel.PlanPluginBackend(ctx, request.Manifest, directories)
	}
}

// AppendBuildPath adds validated directories only to the child environment.
func AppendBuildPath(environment map[string]string, extra string) map[string]string {
	return appendBuildPath(environment, extra, runtime.GOOS == "windows")
}

// Never edit the shared plan or os.Environ. Windows accepts Path and PATH as
// the same variable, so emit a single key even for mixed-case input.
func appendBuildPath(environment map[string]string, extra string, windows bool) map[string]string {
	result := make(map[string]string, len(environment)+1)
	base, explicit := environment["PATH"]
	for key, value := range environment {
		if windows && strings.EqualFold(key, "PATH") {
			if !explicit {
				base, explicit = value, true
			}
			continue
		}
		result[key] = value
	}
	if !explicit {
		base = os.Getenv("PATH")
	}
	if base != "" {
		extra = base + string(os.PathListSeparator) + extra
	}
	result["PATH"] = extra
	return result
}

// mergeEnvironment layers the host's variables over a launch answer's.
func mergeEnvironment(plan, host map[string]string) map[string]string {
	if len(plan) == 0 {
		return host
	}
	merged := make(map[string]string, len(plan)+len(host))
	for name, value := range plan {
		merged[name] = value
	}
	for name, value := range host {
		merged[name] = value
	}
	return merged
}

// Stop shuts a session down and disposes it. Stopping is attempted even when the
// shutdown request fails, because Core keeps owning the session until it is
// disposed.
func (r *Runner) Stop(ctx context.Context, session Session) error {
	_, err := r.StopAndDispose(ctx, session)
	return err
}

// RequestStop asks Core to begin shutting the session down without disposing it.
//
// A caller that ends a session served by Serve calls this before cancelling the serve
// context. Core's event wait sleeps until an event is queued or its idle bound passes, and
// cancelling the caller's context does not wake it, so a cancelled Serve would sit in the wait
// for up to eventWaitMilliseconds. The stop request queues the lifecycle event that wakes the
// wait at once. It is idempotent: the StopAndDispose that follows repeats it and reports any
// failure, so a caller may ignore the error here.
func (r *Runner) RequestStop(ctx context.Context, session Session) error {
	if r == nil || r.kernel == nil {
		return errors.New("pluginbackend: no kernel")
	}
	if session.ID == "" {
		return ErrNoSession
	}
	_, err := r.kernel.StopPluginBackend(ctx, session.ID, 0)
	return err
}

// StopAndDispose also reports whether Core released the session. A graceful
// shutdown can fail while disposal succeeds; file owners must not retry an
// already-destroyed session or mistake that diagnostic for a live process.
func (r *Runner) StopAndDispose(ctx context.Context, session Session) (bool, error) {
	return r.stopAndDispose(ctx, session, false)
}

func (r *Runner) stopAndDispose(ctx context.Context, session Session, orphan bool) (bool, error) {
	if r == nil || r.kernel == nil {
		return false, errors.New("pluginbackend: no kernel")
	}
	if session.ID == "" {
		return false, ErrNoSession
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultStopTimeout)
		defer cancel()
	}
	if owner := session.owner; owner != nil {
		// The last workbench reference can disappear during a background stop.
		// An orphan retry and its original owner must share the same receipt.
		select {
		case owner.gate <- struct{}{}:
			defer func() { <-owner.gate }()
		case <-ctx.Done():
			return false, ctx.Err()
		}
		if owner.disposed {
			if owner.temporary != "" {
				return true, r.sessions.cleanup(owner)
			}
			return true, nil
		}
	}
	r.untrackTrace(session.ID)
	deadline, _ := ctx.Deadline()
	var stopErrs error
	for {
		if err := ctx.Err(); err != nil {
			return false, errors.Join(stopErrs, err)
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return false, errors.Join(stopErrs, context.DeadlineExceeded)
		}
		waitMs := 1
		if remaining >= time.Millisecond {
			waitMs = int(remaining / time.Millisecond)
		}
		if waitMs > maxStopWaitMilliseconds {
			waitMs = maxStopWaitMilliseconds
		}
		receipt, stopErr := r.kernel.StopPluginBackend(ctx, session.ID, waitMs)
		if stopErr != nil && !errors.Is(stopErrs, stopErr) {
			stopErrs = errors.Join(stopErrs, stopErr)
		}
		if receipt.Disposable {
			break
		}
		if receipt.State != "stopping" {
			if stopErr == nil {
				stopErrs = errors.Join(stopErrs, fmt.Errorf("pluginbackend: lsp.stopServer returned a non-disposable session in state %q", receipt.State))
			}
			return false, stopErrs
		}
	}
	destroyCtx, cancelDestroy := context.WithTimeout(context.WithoutCancel(ctx), destroyCleanupTimeout)
	defer cancelDestroy()
	destroyReceipt, destroyErr := r.destroyAndForward(destroyCtx, session.ID)
	disposed := destroyErr == nil && destroyReceipt.Destroyed
	if destroyErr == nil && !disposed {
		// A negative receipt without a transport failure still means Core kept the
		// session: callers must keep ownership and its files until a later disposal.
		destroyErr = fmt.Errorf(
			"pluginbackend: lsp.destroyServer left the session undisposed (state %q)",
			destroyReceipt.State,
		)
	}
	if disposed && session.owner != nil {
		session.owner.disposed = true
		if !orphan {
			// The service owns its normal temporary cleanup and diagnostics.
			session.owner.temporary = ""
		}
		destroyErr = errors.Join(destroyErr, r.sessions.cleanup(session.owner))
	}
	return disposed, errors.Join(stopErrs, destroyErr)
}

// EventDiagnostics is the runtime event carrying a language server's diagnostics
// for one document.
const EventDiagnostics = "diagnostics"

// EventObserver sees the events the runner does not act on itself, such as
// diagnostics and completed requests. It runs on the serve goroutine, so it must
// hand the event to its owner rather than block or touch the owner's state.
type EventObserver func(event core.BackendEvent)

// Serve answers forwarded host requests until the session ends or ctx is done.
//
// Every answer goes through pluginhost.Services, so a method the host never
// registered is refused with the contract's methodNotDeclared code rather than
// leaving the plugin waiting. Every event the runner does not act on is passed to
// observe, which may be nil.
//
// Returning nil means Core reported a terminal "stopped" stateChanged event (a
// terminal "failed" event returns a CodeProcessFailed error), not that the Core
// session is gone: Core keeps it until it is disposed, so the caller must still
// call Stop. Serve does not dispose it itself, because a caller that stops the
// session concurrently would then dispose it twice.
func (r *Runner) Serve(ctx context.Context, session Session, observe EventObserver) error {
	if r == nil || r.kernel == nil {
		return errors.New("pluginbackend: no kernel")
	}
	if session.ID == "" {
		return ErrNoSession
	}
	// A host request can wait much longer than the event loop may be blocked: a
	// language-server request waits for the server, and the backend's own call
	// completions arrive through this same loop. Each request is therefore
	// answered on its own goroutine, bounded by Core's per-session limit of
	// pending requests, and cancelled when the backend cancels it.
	answers := newAnswerGroup(ctx)
	defer answers.wait()
	// Once nothing serves the session it has ended or is being stopped: a trace switch
	// would only be refused.
	defer r.untrackTrace(session.ID)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := answers.failure(); err != nil {
			return err
		}
		events, err := r.waitAndForward(ctx, session.ID)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		terminalState := ""
		for _, event := range events {
			switch event.Type {
			case EventHostRequest:
				id, err := hostRequestID(event)
				if err != nil {
					return err
				}
				if id == "" {
					return errors.New("pluginbackend: a host request carries no identifier")
				}
				answers.start(id, func(answerCtx context.Context) error {
					return r.answer(answerCtx, session, event)
				})
			case EventHostRequestCancelled:
				id, err := hostRequestID(event)
				if err != nil {
					return err
				}
				if id == "" {
					return errors.New("pluginbackend: a host request cancellation carries no identifier")
				}
				answers.cancel(id)
			default:
				if event.Type == "stateChanged" && (event.State == "stopped" || event.State == "failed") {
					terminalState = event.State
				}
				if observe != nil {
					observe(event)
				}
			}
		}
		switch terminalState {
		case "stopped":
			return nil
		case "failed":
			return &core.Error{
				Command: "lsp.waitEvents",
				Code:    core.CodeProcessFailed,
				Message: "Language-server session is no longer running.",
				Details: "sessionFailed",
			}
		}
	}
}

// EventHostRequestCancelled reports a host request the backend cancelled; the host
// stops the work, and Core has already answered the backend.
const EventHostRequestCancelled = "hostRequestCancelled"

// hostRequestID reads the identifier a hostRequest or hostRequestCancelled event
// carries. It returns a fixed error on invalid JSON so malformed payloads are
// never echoed into logs.
func hostRequestID(event core.BackendEvent) (string, error) {
	if len(event.Result) == 0 {
		return "", nil
	}
	var payload struct {
		HostRequestID string `json:"hostRequestID"`
	}
	if err := json.Unmarshal(event.Result, &payload); err != nil {
		return "", fmt.Errorf("pluginbackend: invalid %s payload", event.Type)
	}
	return payload.HostRequestID, nil
}

// answerGroup runs the answers of one Serve call.
type answerGroup struct {
	ctx     context.Context
	cancels sync.Map
	group   sync.WaitGroup
	mu      sync.Mutex
	err     error
}

func newAnswerGroup(ctx context.Context) *answerGroup { return &answerGroup{ctx: ctx} }

func (g *answerGroup) start(id string, run func(context.Context) error) {
	ctx, cancel := context.WithCancel(g.ctx)
	if id != "" {
		g.cancels.Store(id, cancel)
	}
	g.group.Add(1)
	go func() {
		defer g.group.Done()
		defer cancel()
		if id != "" {
			defer g.cancels.Delete(id)
		}
		if err := run(ctx); err != nil && g.ctx.Err() == nil {
			if ctx.Err() == context.Canceled && errors.Is(err, context.Canceled) {
				return
			}
			g.mu.Lock()
			if g.err == nil {
				g.err = err
			}
			g.mu.Unlock()
		}
	}()
}

func (g *answerGroup) cancel(id string) {
	if cancel, ok := g.cancels.Load(id); ok {
		cancel.(context.CancelFunc)()
	}
}

func (g *answerGroup) failure() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.err
}

// answerGrace is how long Serve lets answers in flight finish after the session
// ended before it cancels them.
const answerGrace = 500 * time.Millisecond

// wait gives the answers still running a short grace, cancels what is left and
// waits for it, so Serve never returns while a goroutine of it can still call
// Core.
func (g *answerGroup) wait() {
	finished := make(chan struct{})
	go func() { g.group.Wait(); close(finished) }()
	select {
	case <-finished:
		return
	case <-time.After(answerGrace):
	}
	g.cancels.Range(func(_, cancel any) bool {
		cancel.(context.CancelFunc)()
		return true
	})
	g.group.Wait()
}

// answer relays one forwarded host request through the registered handlers.
func (r *Runner) answer(ctx context.Context, session Session, event core.BackendEvent) error {
	var payload struct {
		HostRequestID string          `json:"hostRequestID"`
		Service       string          `json:"service"`
		Params        json.RawMessage `json:"params"`
	}
	if len(event.Result) != 0 {
		if err := json.Unmarshal(event.Result, &payload); err != nil {
			return fmt.Errorf("decode host request: %w", err)
		}
	}
	if payload.HostRequestID == "" {
		return errors.New("pluginbackend: a host request carries no identifier")
	}
	method := event.Method
	service := payload.Service
	ctx, settle := pluginhost.TrackResponse(ctx)
	// Release dependent calls even if dispatch or the wire reply panics.
	receiptErr := errHostResponseAborted
	defer func() { settle(receiptErr) }()
	authCtx := ctx
	if _, bounded := ctx.Deadline(); !bounded {
		var cancel context.CancelFunc
		authCtx, cancel = context.WithTimeout(ctx, pluginhost.RequestTimeout)
		defer cancel()
	}
	var result json.RawMessage
	var failure *pluginhost.Failure
	decision, authErr := r.kernel.AuthorizePluginHostAPI(authCtx, method, service, session.Granted)
	switch {
	case authErr != nil:
		// log-exempt: 用户取消：会话结束或后端取消请求时中止宿主 API 授权核验。
		if errors.Is(ctx.Err(), context.Canceled) && errors.Is(authErr, context.Canceled) {
			receiptErr = ctx.Err()
			return ctx.Err()
		}
		r.reportHostAPIFailure(ctx, HostAPIStageAuthorize, authErr)
		failure = &pluginhost.Failure{Code: pluginhost.CodePermissionDenied, Message: "Host API authorization failed."}
	case !decision.Allowed:
		code := decision.Code
		if code == "" {
			code = pluginhost.CodePermissionDenied
		}
		message := "The plugin does not declare the permission for this host service."
		if code == pluginhost.CodeUnavailable {
			message = "The host offers no such service to this plugin process."
		}
		failure = &pluginhost.Failure{Code: code, Message: message}
	default:
		result, failure = r.services.Respond(pluginhost.WithCaller(ctx, pluginhost.Caller{PluginID: session.PluginID, SessionID: session.ID}), method, payload.Params)
	}
	var hostFailure *core.PluginHostFailure
	if failure != nil {
		hostFailure = &core.PluginHostFailure{
			Code:    failure.Code,
			Message: failure.Message,
			Details: failure.Details,
		}
	}
	err := r.kernel.RespondPluginHostRequest(ctx, session.ID, payload.HostRequestID, result, hostFailure)
	receiptErr = err
	if receiptErr == nil && failure != nil {
		receiptErr = errors.New(failure.Code)
	}
	return err
}

// Request submits one semantic request to a session and returns Core's operation
// ID.
//
// The request is asynchronous: the operation ID is what a later requestCompleted
// event carries, so the caller keeps it to match the answer. A request that names
// no operation is refused here rather than sent, because Core would answer with a
// protocol error that reads like a server problem.
func (r *Runner) Request(ctx context.Context, session Session, request core.PluginSemanticRequest) (string, error) {
	if r == nil || r.kernel == nil {
		return "", errors.New("pluginbackend: no kernel")
	}
	if session.ID == "" {
		return "", ErrNoSession
	}
	if request.Operation == "" {
		return "", fmt.Errorf("%w: the request names no operation", ErrRequest)
	}
	request.SessionID = session.ID
	return r.kernel.RequestPluginSemantics(ctx, request)
}

// RequestBuild submits one typed build-provider request to a session that
// negotiated the protocol and returns Core's operation ID.
func (r *Runner) RequestBuild(ctx context.Context, session Session, request core.PluginBuildProviderRequest) (string, error) {
	if r == nil || r.kernel == nil {
		return "", errors.New("pluginbackend: no kernel")
	}
	if session.ID == "" {
		return "", ErrNoSession
	}
	request.SessionID = session.ID
	return r.kernel.RequestPluginBuild(ctx, request)
}

// ResolveCommand finds the first of commands the way a system-command launch of
// pluginID does, for a tool a provider runs itself rather than one the runner
// launches, such as the client a VCS provider drives.
func (r *Runner) ResolveCommand(pluginID string, commands []string) (string, error) {
	if r == nil {
		return "", errors.New("pluginbackend: no runner")
	}
	return pluginhost.ResolveCommand(commands, r.commands.Lookup(pluginID, r.lookup))
}

// RequestVcs submits one VCS operation to a session that negotiated the
// protocol and returns Core's operation ID.
func (r *Runner) RequestVcs(ctx context.Context, session Session, request core.PluginVcsRequest) (string, error) {
	if r == nil || r.kernel == nil {
		return "", errors.New("pluginbackend: no kernel")
	}
	if session.ID == "" {
		return "", ErrNoSession
	}
	request.SessionID = session.ID
	return r.kernel.RequestPluginVcs(ctx, request)
}

// RequestFunction uses the owner of the running session. Core validates the
// function declaration, negotiated protocol and request payload; the adapter
// cannot retarget a settings action to another plugin. Completion and progress
// share Serve's existing ordered event stream and Cancel's operation identity.
func (r *Runner) RequestFunction(ctx context.Context, session Session, operation, function string, params json.RawMessage) (string, error) {
	if r == nil || r.kernel == nil {
		return "", errors.New("pluginbackend: no kernel")
	}
	if session.ID == "" || session.PluginID == "" {
		return "", ErrNoSession
	}
	return r.kernel.InvokePluginFunction(ctx, session.ID, operation, session.PluginID, function, params)
}

// Cancel asks Core to cancel one outstanding build operation.
func (r *Runner) Cancel(ctx context.Context, session Session, operation string) error {
	if r == nil || r.kernel == nil {
		return errors.New("pluginbackend: no kernel")
	}
	if session.ID == "" {
		return ErrNoSession
	}
	if operation == "" {
		return fmt.Errorf("%w: the operation is empty", ErrRequest)
	}
	return r.kernel.CancelPluginOperation(ctx, session.ID, operation)
}

// LaunchFromPlan extracts the fields pluginhost verifies from a Core plan.
func LaunchFromPlan(plan core.PluginBackendPlan) pluginhost.Launch {
	return pluginhost.Launch{
		Kind:            plan.Launch.Kind,
		Path:            plan.Launch.Path,
		Entry:           plan.Launch.Entry,
		PackagedRuntime: plan.Launch.PackagedRuntime,
		Tool:            plan.Launch.Tool,
		Commands:        plan.Launch.Commands,
		Required:        plan.RequiredPackagePaths,
	}
}

// Arguments composes the process arguments a plan describes.
//
// Core reports a packaged runtime's own arguments and the entry file separately, so
// the order is: runtime arguments, the entry file, then the plan's arguments. entry
// must be the path VerifyLaunch resolved, not the plan's package-relative one: the
// runtime resolves a relative path against its working directory, so the file that
// was verified and the file that is loaded would differ.
func Arguments(plan core.PluginBackendPlan, entry string) []string {
	arguments := make([]string, 0, len(plan.Launch.RuntimeArguments)+1+len(plan.Arguments))
	arguments = append(arguments, plan.Launch.RuntimeArguments...)
	if plan.Launch.Kind == pluginhost.LaunchRuntime && entry != "" {
		arguments = append(arguments, entry)
	}
	arguments = append(arguments, plan.Arguments...)
	return arguments
}

func checkStartRequest(request StartRequest) error {
	if len(request.Manifest) == 0 {
		return fmt.Errorf("%w: no manifest", ErrRequest)
	}
	if request.PackageDirectory == "" || !filepath.IsAbs(request.PackageDirectory) {
		return fmt.Errorf("%w: the package directory must be absolute", ErrRequest)
	}
	if request.PluginID == "" || request.ProviderID == "" {
		return fmt.Errorf("%w: no plugin or provider identity", ErrRequest)
	}
	if request.RemoteConnection == nil && !filepath.IsAbs(request.StateDirectory) {
		return fmt.Errorf("%w: the state directory must be absolute", ErrRequest)
	}
	return nil
}

// hostOptions describes the host's registered methods. Core reports options
// only for methods the backend was actually granted.
func hostOptions(granted []string, services *pluginhost.Services) *core.PluginHostOptions {
	if len(granted) == 0 {
		return nil
	}
	options := &core.PluginHostOptions{MethodAuthorities: services.MethodAuthorities()}
	for _, method := range granted {
		switch method {
		case pluginhost.MethodPrefix + "editor/registerActions", pluginhost.MethodPrefix + "editor/registerProviders":
			editor := core.EditorHost
			options.Editor = &editor
		case "functions":
			options.MethodAuthorities[pluginhost.MethodPrefix+"functions/providers"] = core.PluginAuthorityBoth
			options.MethodAuthorities[pluginhost.MethodPrefix+"functions/invoke"] = core.PluginAuthorityBoth
		}
	}
	return options
}
