package workbench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/processledger"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

const (
	buildRequestTimeout = 30 * time.Minute
	buildStopTimeout    = 15 * time.Second
	buildOutputMaxLines = 4000
	buildOutputBytes    = 4 << 20
)

// buildToolProbeTimeout bounds one version probe of a build tool or runtime candidate so a
// stalled wrapper or SDK cannot block model loading or candidate fallback. Tests shorten it.
var buildToolProbeTimeout = 10 * time.Second

// runPreparationTimeout bounds what precedes a run's process: planning, resolving its tools and
// the provider's preparation. The process itself runs until it exits, the user stops it or the
// project closes: a service runs for as long as the user works with it. Tests shorten it.
var runPreparationTimeout = buildRequestTimeout

// buildState is the Run tool window's state for one project. All fields are
// read and written on the window thread; provider and process objects may be
// used from background goroutines but their own operations are synchronized.
type buildState struct {
	loaded  bool
	loading bool
	failed  string
	// options is the Build options dialog (build_options.go) and optionsSessions counts its openings.
	options         buildOptionsEditor
	optionsSessions int
	// optionsRevision increments whenever stored build options change or a build state resets.
	optionsRevision uint64
	// reloadPending says a stored option changed while a detection was running, so the instances are
	// detected again when that detection ends.
	reloadPending bool
	// optionSaving says a toggle on an option choice of the tree or of the toolbar is being saved
	// to the local document.
	optionSaving bool
	// toolbarIconsRead are the package icons of toolbar toggles already asked for, by plugin and
	// icon, so each is read once (build_toolbar_options.go).
	toolbarIconsRead map[string]bool
	// status is the last result line of the current or latest execution.
	status string

	pluginIgnoredPaths      []core.BuildPluginIgnoredPaths
	systems                 []core.BuildSystemSummary
	modelInputProducers     map[string]buildModelInputProducer
	modelInputsTracker      *modelInputRevisionTracker
	modelInputSeq           uint64
	backendTargets          []pluginservice.BuildBackendTarget
	backendActivationCancel context.CancelFunc
	backendActivationSeq    uint64
	watchAttached           bool
	watchReady              bool
	watchResyncPending      bool
	watchErrorReported      bool
	markerRefreshing        bool
	markerRefreshCancel     context.CancelFunc
	markerRefreshSeq        uint64
	markerRefreshPending    bool
	markerRefreshPaths      []string
	markerRefreshReloadAll  bool
	markerProbeSeq          uint64
	markerProbeCancel       context.CancelFunc
	markerProbePending      []buildMarkerProbeItem
	markerProbeActive       []buildMarkerProbeItem
	markerProbeRunning      bool
	deferredDirProbes       []deferredBuildDirProbe
	modelLoadSeq            uint64
	modelLoadLimiter        *buildModelLoadLimiter
	savedMarkerStamps       map[buildMarkerReloadKey]buildFileStamp
	watchMarkerStamps       map[buildMarkerReloadKey]buildFileStamp
	linkedRoots             map[string][]string
	localLinkedRoots        map[string][]string
	teamLinkedRoots         map[string][]string
	markerNames             map[string]struct{}
	syncWatchPaths          map[string]struct{}
	canonicalRoot           string
	pendingLocalWrites      []func()
	dispatchingLocalWrite   bool
	dismissedBannerPaths    map[string]bool
	instances               []buildInstance
	selected                int
	pendingSelectID         string
	projectID               string
	targetID                string
	taskID                  string

	// operation is the Build window's one task, model or IDE API build at a time; running are
	// the applications and services that run, any number at once but one per run key
	// (buildOperation.key), oldest first.
	operation *buildOperation
	running   []*buildOperation
	// newest is the execution begun last, which the Run window shows when a control starts
	// one; it may have ended since.
	newest *buildOperation
	// runs are the Run window's sessions, oldest first: the host's executions and the
	// runs plugins started. view is the ID of the one it shows, and sessions numbers the
	// host's executions.
	runs     []*runEntry
	view     string
	sessions int
	// focusConsole requests moving keyboard focus to the Run console on its next paint.
	focusConsole bool
	// generation rejects a detection or model load that a newer one replaced.
	generation uint64
	// dependencies are the loaded dependency trees by instance and project
	// (build_dependencies.go).
	dependencies map[string]*buildDependencies
	// discovered are the discovered tests by instance (build_tests.go).
	discovered map[string]*buildDiscoveredTests
	// testOutcomes keeps each build instance's merged per-test outcome history
	// (test_outcomes.go), keyed by instance ID and merged via Core build.mergeTestOutcomes.
	testOutcomes    map[string]*buildTestOutcomes
	testOutcomesRev uint64
	// executionProviders are the enabled plugins' declarative per-language run/test
	// providers captured from the latest installed-plugin snapshot.
	executionProviders []pluginservice.ExecutionProvider
}

type buildInstance struct {
	core.BuildInstance
	PluginID         string
	Version          string
	Manifest         json.RawMessage
	PackageDirectory string
	System           pluginservice.BuildSystemDeclaration
	Model            core.BuildModel
	// Pending choices belong to the editors until the model is refreshed.
	// Operations targeting that model continue using its original Options.
	pendingOptions     *core.BuildInstanceOptionState
	modelLoaded        bool
	modelLoading       bool
	modelLoadSeq       uint64
	modelReloadPending bool
	modelCancel        context.CancelFunc
	modelStale         bool
	// presentModuleRoots caches Model.Projects paths verified to exist on disk
	// off the window thread when the model loaded, so absent virtual module
	// roots do not arm deletion tracking or trigger Windows parent-mtime storms.
	presentModuleRoots []string
	// syncFingerprint is Core's build.syncFingerprint digest for the currently
	// loaded model (empty while unloaded), and syncWatch lists the normalized
	// workspace-relative paths Core reported as inputs to that digest.
	syncFingerprint string
	syncWatch       []string
	// modelError says why the last load did not bring a model; modelStopped says the user stopped
	// it, which shows without the warning of a failure.
	modelError   string
	modelStopped bool
	// modelUntrusted says the model was left unloaded because the project is in safe mode;
	// trusting the project clears it and loads the model.
	modelUntrusted bool
	// modelVersion counts the models the instance loaded, so a tree laid out from an earlier
	// one is known stale; trees are the Build window's trees of the model (build_tree.go).
	modelVersion uint64
	trees        buildTrees
}

// buildOperation is one Build execution the window runs: a task or a run, from the moment its
// start is accepted until it ends. beginBuildOperation takes it before the plan, the saves and
// the provider request, so a second start is refused, or replaces a run of the same key, and
// Stop works while the execution is still being prepared; the provider request or host process it started is
// attached once it exists. Its fields belong to the window thread; the goroutine preparing it
// reads only stopped, through bind.
type buildOperation struct {
	// configuration is the run configuration the operation runs, "" for anything else.
	configuration string
	// key names what an application run runs: its configuration, or its target or command
	// entry when it has none; "" for a task. A second start of the same key replaces the run
	// (startRun), as IDEA stops and reruns a configuration that runs.
	key string
	// status is the operation's last line: preparing, running, stopping or how it ended.
	status string
	// then starts the run that replaces this one once it ended (startRun).
	// onComplete notifies an internal observer (such as pre-commit checks) when the run settles.
	then       func(*App, *project)
	onComplete func(*App, *project, string, *int, string)
	provider   *buildprovider.Client
	request    *buildprovider.Operation
	process    runProcess
	cancelled  bool
	// stopped is closed by stop.
	stopped chan struct{}
	// ide is the execution's IDE API identity and state (ide_api_dispatch.go).
	ide *ideAPIOperation
	// session is the execution's tab in the Run window, which holds its console.
	session *runEntry
	// decoder decodes the execution's output on the goroutines that read it.
	decoder *outputDecoder
	// debug is the adapter and port of a service run started for registry connection
	// debugging, nil for a plain run; debugSession is the session attached to it, once it is.
	debug        *connectionDebug
	debugSession *debugSession
	// Configured runs keep the same attachment through saves, steps and launch.
	connection *core.RemoteWorkspaceConnection
	// modelInputSlots tracks shared producer slots bound to this operation;
	// launchState guards the transition from preparing (0) to launching/launched (1) or revoked (2).
	modelInputSlots []core.BuildModelInputSlot
	launchState     atomic.Int32
}

// beginBuildOperation makes a new operation the window's current one and gives it the IDE
// identity of the execution. kind is "build" for a task and "run" for an application run;
// label names it in the operations list and on its Run window tab, and restart starts it again
// from that tab. Every path that follows ends it with finishBuildTask, finishBuildRun or
// finishBuildError for this operation.
func (a *App) beginBuildOperation(p *project, kind, label, configuration string, restart func(*App, *project)) *buildOperation {
	return a.beginOperation(p, kind, label, configuration, "", restart)
}

// beginRunOperation begins an application run of key, which runs beside the Build window's
// operation and the other runs (beginOperation).
func (a *App) beginRunOperation(p *project, label, configuration, key string, restart func(*App, *project)) *buildOperation {
	return a.beginOperation(p, "run", label, configuration, key, restart)
}

// beginOperation begins a task, or with key an application run, as beginBuildOperation says.
func (a *App) beginOperation(p *project, kind, label, configuration, key string, restart func(*App, *project)) *buildOperation {
	operation := &buildOperation{configuration: configuration, key: key, stopped: make(chan struct{}), decoder: newOutputDecoder(a.kernel, a.outputEncodingPolicy())}
	p.build.sessions++
	operation.session = &runEntry{
		id: "build-" + strconv.Itoa(p.build.sessions), label: label, restart: restart, operation: operation, configuration: configuration,
		running: true, started: a.now(), output: newOutputBuffer(buildOutputMaxLines, buildOutputBytes),
		remote: p.remote != nil,
	}
	a.addRunSession(p, operation.session)
	operation.ide = p.recordIDEOperation(kind, label, configuration)
	operation.ide.output = &operation.session.output
	if key != "" {
		p.build.running = append(p.build.running, operation)
	} else {
		p.build.operation = operation
	}
	p.build.newest = operation
	a.setOperationStatus(p, operation, a.text.Build.Preparing)
	return operation
}

// setOperationStatus makes text op's line and the Build window's latest one.
func (a *App) setOperationStatus(p *project, op *buildOperation, text string) {
	op.status = text
	p.build.status = text
}

// owns reports whether op is still one of the window's executions: not ended, and not detached
// by a closing project or a plugin change. Everything that arrives for an operation checks it,
// so late output and results of an execution that ended change nothing.
func (b *buildState) owns(op *buildOperation) bool {
	return op != nil && (b.operation == op || slices.Contains(b.running, op))
}

// release drops op from the window's executions.
func (b *buildState) release(op *buildOperation) {
	if b.operation == op {
		b.operation = nil
	}
	b.running = slices.DeleteFunc(b.running, func(running *buildOperation) bool { return running == op })
}

// runOf is the application run of key that runs, or nil.
func (b *buildState) runOf(key string) *buildOperation {
	for _, op := range b.running {
		if op.key == key {
			return op
		}
	}
	return nil
}

// latest is the execution a control without a tab of its own acts on, such as the Build
// window's Stop or the console a start shows: the execution begun last while it runs, else the
// Build window's operation, else the newest run.
func (b *buildState) latest() *buildOperation {
	if b.owns(b.newest) {
		return b.newest
	}
	if b.operation != nil {
		return b.operation
	}
	if len(b.running) > 0 {
		return b.running[len(b.running)-1]
	}
	return nil
}

// active reports whether any execution runs.
func (b *buildState) active() bool { return b.operation != nil || len(b.running) > 0 }

// startRun starts the application run of key through start, at once when none of that key
// runs; otherwise it stops the one that runs and starts the new one once it ended, so the two
// never share a port or files. A start that is asked again while one waits replaces it.
//
// In safe mode the user is first asked to trust the project, since a run runs its code.
func (a *App) startRun(p *project, key string, start func(*App, *project)) {
	if p.safeMode() {
		a.askToTrustProject(p, func() { a.startRun(p, key, start) })
		return
	}
	running := p.build.runOf(key)
	if running == nil {
		start(a, p)
		return
	}
	running.then = start
	if !running.cancelled {
		a.stopOperation(p, running)
	}
}

// restartWithInstance is a session's restart that selects the build instance it ran under
// again, by ID, before start runs it; an instance that is gone starts nothing.
func restartWithInstance(instanceID string, start func(a *App, p *project)) func(*App, *project) {
	return func(a *App, p *project) {
		index := slices.IndexFunc(p.build.instances, func(instance buildInstance) bool { return instance.ID == instanceID })
		if index < 0 {
			a.notifyError(a.text.Build.TargetMissing)
			return
		}
		p.build.selected = index
		start(a, p)
	}
}

// bind returns ctx ending also when the operation is stopped, so the kernel and provider calls
// that prepare the execution end at once. A host process is not started with it: Stop ends a
// process through its own termination. The preparing goroutine calls cancel when it is done.
func (o *buildOperation) bind(ctx context.Context) (context.Context, context.CancelFunc) {
	return bindStopped(ctx, o.stopped)
}

// bindStopped returns ctx ending also when stopped closes; cancel ends it and its watcher.
func bindStopped(ctx context.Context, stopped <-chan struct{}) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-stopped:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// stop ends the operation's preparation and its process. The first stop asks the process tree
// to stop and gives it the stop time; stopping again kills it at once. A provider request is
// cancelled by the caller, which owns the bounded wait for the provider's answer.
func (o *buildOperation) stop() {
	if o == nil {
		return
	}
	again := o.cancelled
	if !again && o.stopped != nil {
		close(o.stopped)
	}
	o.cancelled = true
	if o.process == nil {
		return
	}
	if again {
		o.process.Kill()
	} else {
		o.process.Stop()
	}
}

// buildRefusal is a start the window refused before it reserved an operation. code is the
// IDE API failure code a tool call reports for it; the Build window shows nothing for one,
// because its controls never offer the refused start.
type buildRefusal struct {
	code, message string
}

func (r *buildRefusal) Error() string { return r.message }

// The IDE API failure codes a refused start maps to (Lithe-core-rust rust/contracts/ide-api/v1.md).
const (
	refusalInvalid      = "INVALID_ARGUMENTS"
	refusalNotFound     = "NOT_FOUND"
	refusalNotReady     = "NOT_READY"
	refusalNotSupported = "NOT_SUPPORTED"
	refusalBusy         = "BUSY"
)

// refuseBuild returns the refusal of a start with the IDE API code and message.
func refuseBuild(code, message string) error { return &buildRefusal{code: code, message: message} }

// errBuildBusy refuses a start while the window runs another execution.
var errBuildBusy = refuseBuild(refusalBusy, "the Build window is already running an operation")

// errRunRunning refuses a tool call's start of a run configuration that already runs; the Run
// window stops and reruns it instead (startRun).
var errRunRunning = refuseBuild(refusalBusy, "the run configuration is already running")

// runProcess is an operation's process as stop ends it: a process of this computer
// (*buildprocess.Process) or a remote workspace's process on its host (*remoteProcess).
type runProcess interface {
	// Stop asks the process tree to end and kills it once the stop time passed.
	Stop()
	// Kill ends the process tree at once.
	Kill()
	// Pid is the process's id on this computer, 0 for one that runs elsewhere.
	Pid() int
}

// attachProcess makes process the operation's process once it started. It reports false, and
// stops the process, when the operation was stopped or replaced while the process started.
func (a *App) attachProcess(p *project, op *buildOperation, process runProcess) bool {
	if op.cancelled || !p.build.owns(op) {
		process.Stop()
		return false
	}
	op.launchState.CompareAndSwap(0, 1)
	op.process = process
	op.ide.start()
	op.session.processRunning = true
	a.setOperationStatus(p, op, a.text.Build.Running)
	if pid := process.Pid(); pid > 0 {
		debugPort := 0
		if op.debug != nil {
			debugPort = op.debug.launch.Target.Port
		}
		a.startRunPortSampling(p, op.session, pid, debugPort)
	}
	return true
}

// buildRuntime owns provider sessions for one project. A session is keyed by
// plugin and build system, so two projects never share a process.
type buildRuntime struct {
	mu         sync.Mutex
	providers  map[string]*buildprovider.Client
	launchKeys map[string]buildProviderLaunchKey
	// shared maps a plugin and language to the client attached to that
	// language server's session.
	shared map[string]*buildprovider.Client
	closed bool
	// detached counts detaches: a start that began before one belongs to the sessions it took
	// and is stopped instead of kept.
	detached uint64
}

type buildProviderLaunchKey struct {
	settings      string
	connection    *core.RemoteWorkspaceConnection
	commands      []core.RequiredCommand
	commandPath   string
	usesToolchain bool
	toolchain     toolchain.SourceRevision
}

func (key buildProviderLaunchKey) equal(other buildProviderLaunchKey) bool {
	return key.sameWorkspace(other) && key.commandPath == other.commandPath && key.usesToolchain == other.usesToolchain && key.toolchain.Equal(other.toolchain)
}

func (key buildProviderLaunchKey) sameWorkspace(other buildProviderLaunchKey) bool {
	return key.settings == other.settings &&
		((key.connection == nil && other.connection == nil) || key.connection.SameAttachment(other.connection))
}

var errBuildProviderSourceChanged = errors.New("build provider source changed during launch")

// standaloneBuildProvider starts a process outside the session lock. Only a
// start from the current project and saved toolchain sources can be published.
func (a *App) standaloneBuildProvider(ctx context.Context, p *project, instance buildInstance, rootURI string, settings core.PluginSettingsState, launchKey buildProviderLaunchKey, target core.RemotePlatform, detached uint64) (*buildprovider.Client, error) {
	r := &p.buildSessions
	connection := launchKey.connection
	key := instance.PluginID + "\x00" + instance.BuildSystemID
	r.mu.Lock()
	if err := ctx.Err(); err != nil {
		r.mu.Unlock()
		return nil, err
	}
	if r.closed || r.detached != detached || (connection != nil && !connection.IsCurrent()) {
		r.mu.Unlock()
		return nil, buildprovider.ErrClosed
	}
	client := r.providers[key]
	if cached := r.launchKeys[key]; client != nil && !client.Closed() && cached.sameWorkspace(launchKey) {
		if !cached.usesToolchain && len(cached.commands) == 0 {
			r.mu.Unlock()
			return client, nil
		}
		r.mu.Unlock()
		path := a.buildCommandPath(instance.PluginID, cached.commands)
		var revision toolchain.SourceRevision
		if cached.usesToolchain {
			var err error
			revision, err = a.buildToolchainSource(ctx, p)
			if err != nil {
				return nil, err
			}
		}
		r.mu.Lock()
		if r.closed || r.detached != detached {
			r.mu.Unlock()
			return nil, buildprovider.ErrClosed
		}
		if err := ctx.Err(); err != nil {
			r.mu.Unlock()
			return nil, err
		}
		if r.providers[key] != client {
			r.mu.Unlock()
			return nil, errBuildProviderSourceChanged
		}
		if !client.Closed() && cached.commandPath == path && cached.toolchain.Equal(revision) {
			r.mu.Unlock()
			return client, nil
		}
	}
	if client != nil {
		// Register retirement before releasing the lock that uninstall uses to
		// take active sessions. There must be no gap in native ownership.
		a.closingBuildProviders.add(p.ctx, client)
		delete(r.providers, key)
		delete(r.launchKeys, key)
	}
	r.mu.Unlock()
	if client != nil {
		a.retireBuildProvider(ctx, client)
	}

	prepareLocal := func(ctx context.Context, request *pluginbackend.StartRequest) error {
		request.StateDirectory = buildStateDirectory(a.plugins.Root, p.root, instance)
		request.WorkspaceStateDirectory = filepath.Join(request.StateDirectory, "workspace")
		request.TemporaryDirectory = filepath.Join(request.StateDirectory, "tmp")
		for _, directory := range []string{request.WorkspaceStateDirectory, request.TemporaryDirectory} {
			if err := os.MkdirAll(directory, 0o700); err != nil {
				return err
			}
		}
		request.LogDirectory = a.pluginLogDirectory(ctx, instance.PluginID)
		if connection == nil {
			request.BeforeResolveTool = func(ctx context.Context) error {
				revision, err := a.buildToolchainSource(ctx, p)
				if err != nil {
					return err
				}
				launchKey.toolchain, launchKey.usesToolchain = revision, true
				return nil
			}
		}
		return nil
	}
	start := pluginbackend.StartRequest{
		Manifest:         instance.Manifest,
		PackageDirectory: instance.PackageDirectory,
		PluginID:         instance.PluginID,
		ProviderID:       instance.PluginID + "/" + instance.BuildSystemID,
		BuildSystemID:    instance.BuildSystemID,
		Role:             "build",
		Architecture:     core.PluginArchitecture(),
		RemoteConnection: connection,
		Settings:         settings.Settings,
		ProjectSettings:  settings.ProjectSettings,
		RootURI:          rootURI,
		WorkingDirectory: p.root,
		// Core plans no provider process that runs project code in safe mode; the requests
		// that would reach it already ask to trust the project first.
		ProjectCodeAllowed: p.trust.allowed(),
		BuildCommandPath: func(ctx context.Context) (string, error) {
			requirements, err := a.kernel.CommandInstallerRequirements(ctx, instance.Manifest, archivePlatform())
			if err != nil {
				return "", err
			}
			launchKey.commands = buildCommands(requirements, instance.BuildSystemID)
			launchKey.commandPath = a.buildCommandPath(instance.PluginID, launchKey.commands)
			return launchKey.commandPath, nil
		},
	}
	if connection == nil {
		if err := prepareLocal(ctx, &start); err != nil {
			return nil, err
		}
	} else {
		start.Architecture = target.Arch
		start.PrepareUI = prepareLocal
		installed := pluginpkg.Installed{ID: instance.PluginID, Version: instance.Version, Path: instance.PackageDirectory}
		start.PrepareRemote = a.plugins.RemoteDeployment(installed, instance.Manifest, target, nil)
		start.PrepareRemoteTools = func(ctx context.Context) (map[string]pluginbackend.ToolExecutable, error) {
			return a.plugins.RemoteTools(ctx, installed, instance.Manifest, connection, target)
		}
	}
	started, startErr := buildprovider.Launch(ctx, a.plugins.Backend, start)
	var shared *pluginbackend.SharedProviderError
	if errors.As(startErr, &shared) {
		return nil, startErr
	}
	if startErr == nil {
		startErr = started.WaitReady(ctx)
	}
	var latest toolchain.SourceRevision
	var revisionErr error
	if launchKey.usesToolchain {
		latest, revisionErr = a.buildToolchainSource(ctx, p)
	}
	latestPath := a.buildCommandPath(instance.PluginID, launchKey.commands)
	r.mu.Lock()
	open := !r.closed && r.detached == detached && ctx.Err() == nil && (connection == nil || connection.IsCurrent())
	current := open && launchKey.commandPath == latestPath && revisionErr == nil && launchKey.toolchain.Equal(latest)
	client = r.providers[key]
	if current && startErr == nil && client == nil {
		if r.providers == nil {
			r.providers = make(map[string]*buildprovider.Client)
			r.launchKeys = make(map[string]buildProviderLaunchKey)
		}
		r.providers[key] = started
		r.launchKeys[key] = launchKey
		r.mu.Unlock()
		return started, nil
	}
	matched := client != nil && !client.Closed() && r.launchKeys[key].equal(launchKey)
	if started != nil {
		a.closingBuildProviders.add(p.ctx, started)
	}
	r.mu.Unlock()
	if started != nil {
		stopCtx, cancel := context.WithTimeout(context.Background(), buildStopTimeout)
		defer cancel()
		if err := a.closingBuildProviders.close(stopCtx, started); err != nil {
			return nil, &trackedBuildProviderStopError{cause: errors.Join(startErr, revisionErr, err)}
		}
	}
	if !open {
		// log-exempt: teardown：关闭项目会撤销被替换的启动，进程清理错误已在上方返回。
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, buildprovider.ErrClosed
	}
	if revisionErr == errBuildProviderSourceChanged {
		return nil, errBuildProviderSourceChanged
	}
	if revisionErr != nil {
		return nil, errors.Join(startErr, revisionErr)
	}
	if !current {
		// log-exempt: 预期的缺失：过期启动结果随旧配置一起丢弃，调用方在同一期限内重试。
		return nil, errBuildProviderSourceChanged
	}
	if matched {
		// log-exempt: 预期的缺失：同一配置的并发启动已有可复用的进程。
		return client, nil
	}
	if startErr != nil {
		return nil, startErr
	}
	return nil, errBuildProviderSourceChanged
}

// buildSettingsKey identifies the plugin settings a provider starts with: the global values and
// the project's, each keyed by setting ID. encoding/json writes map keys sorted, so equal settings
// give equal keys.
func buildSettingsKey(settings core.PluginSettingsState) (string, error) {
	encoded, err := json.Marshal(struct {
		Settings        map[string]json.RawMessage `json:"settings"`
		ProjectSettings map[string]json.RawMessage `json:"projectSettings"`
	}{settings.Settings, settings.ProjectSettings})
	if err != nil {
		return "", fmt.Errorf("encode build provider settings: %w", err)
	}
	return string(encoded), nil
}

// detach takes every session the runtime holds, its own providers before the clients attached to
// language servers, and leaves it empty. With closing set the runtime refuses new sessions, as for
// a project that closes; without it the next detection starts fresh ones, as after the build
// plugins changed.
func (r *buildRuntime) detach(closing bool) []*buildprovider.Client {
	r.mu.Lock()
	defer r.mu.Unlock()
	clients := make([]*buildprovider.Client, 0, len(r.providers)+len(r.shared))
	for _, provider := range r.providers {
		clients = append(clients, provider)
	}
	for _, provider := range r.shared {
		clients = append(clients, provider)
	}
	r.providers, r.launchKeys, r.shared = nil, nil, nil
	r.detached++
	if closing {
		r.closed = true
	}
	return clients
}

func workspaceDigest(root string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(root)))
	return hex.EncodeToString(sum[:8])
}

func buildStateDirectory(pluginRoot, workspace string, instance buildInstance) string {
	return filepath.Join(pluginpkg.StateRoot(pluginRoot, instance.PluginID), "build", workspaceDigest(workspace))
}

// buildProvider starts a provider process, or attaches to the language server
// that shares it. The caller runs this away from the window thread with a
// kernel captured on the window thread.
func (a *App) buildProvider(ctx context.Context, kernel Kernel, p *project, instance buildInstance) (client *buildprovider.Client, err error) {
	var connection *core.RemoteWorkspaceConnection
	if p.remote != nil {
		connection = p.remote.binding.CapturedConnection(ctx)
		if !connection.IsCurrent() {
			return nil, &core.Error{Code: core.CodeConnectionClosed, Message: "The workspace connection changed."}
		}
	}
	ctx, finish, err := a.buildProviderLaunches.begin(ctx, instance.PluginID)
	if err != nil {
		return nil, err
	}
	defer func() {
		var tracked *trackedBuildProviderStopError
		if errors.As(err, &tracked) {
			// The launch finished. Uninstall can retry disposal through the workbench.
			finish(nil)
			return
		}
		finish(err)
	}()
	p.buildSessions.mu.Lock()
	detached := p.buildSessions.detached
	p.buildSessions.mu.Unlock()
	const maxSourceAttempts = 3
	for range maxSourceAttempts {
		client, err = a.buildProviderWithSources(ctx, kernel, p, instance, connection, detached)
		// log-exempt: 预期的缺失：读取或启动期间工具链来源已更新，在原请求期限内重试。
		if err == errBuildProviderSourceChanged {
			continue
		}
		return client, err
	}
	return nil, toolchain.ErrPinConflict
}

func (a *App) buildToolchainSource(ctx context.Context, p *project) (toolchain.SourceRevision, error) {
	revision, err := toolchain.ReadSourceRevision(ctx, a.kernel, p.root, a.globalToolchainRoot(), buildPlatform())
	if errors.Is(err, configfile.ErrConflict) {
		return revision, errBuildProviderSourceChanged
	}
	return revision, err
}

func (a *App) buildProviderWithSources(ctx context.Context, kernel Kernel, p *project, instance buildInstance, connection *core.RemoteWorkspaceConnection, detached uint64) (*buildprovider.Client, error) {
	var target core.RemotePlatform
	if connection != nil {
		workspace, ok := a.plugins.Contexts.ByPath(p.root)
		if !ok || !connection.IsCurrent() {
			return nil, pluginservice.ErrContextExpired
		}
		target = workspace.HostPlatform()
	}
	state, err := a.loadPluginPreferenceSources(ctx, kernel, instance.Manifest, p.root)
	if err != nil {
		return nil, err
	}
	settingsKey, err := buildSettingsKey(state)
	if err != nil {
		return nil, err
	}
	rootURI, err := kernel.PluginDocumentURI(ctx, p.root, "auto")
	if err != nil {
		return nil, err
	}
	launchKey := buildProviderLaunchKey{settings: settingsKey, connection: connection}
	client, err := a.standaloneBuildProvider(ctx, p, instance, rootURI, state, launchKey, target, detached)
	var shared *pluginbackend.SharedProviderError
	if !errors.As(err, &shared) {
		return client, err
	}
	return a.sharedBuildProvider(ctx, p, instance, shared.LanguageID, connection, detached)
}

// sharedBuildProvider attaches a build client to the language server of the
// same plugin. If no server runs yet, it starts one and publishes it as the
// window's language server so both build and editor requests reuse it.
func (a *App) sharedBuildProvider(ctx context.Context, p *project, instance buildInstance, languageID string, connection *core.RemoteWorkspaceConnection, detached uint64) (*buildprovider.Client, error) {
	key := instance.PluginID + "\x00" + languageID
	if connection != nil {
		key += "\x00" + strconv.FormatUint(connection.Revision(), 10)
	}
	p.buildSessions.mu.Lock()
	if p.buildSessions.closed || p.buildSessions.detached != detached || (connection != nil && !connection.IsCurrent()) {
		p.buildSessions.mu.Unlock()
		return nil, buildprovider.ErrClosed
	}
	if client := p.buildSessions.shared[key]; client != nil && !client.Closed() {
		p.buildSessions.mu.Unlock()
		return client, nil
	}
	p.buildSessions.mu.Unlock()

	a.pluginServerMu.Lock()
	if server := a.pluginServers[instance.PluginID]; server != nil && server.project == p && server.session.ServesAttachment(connection) {
		a.pluginServerMu.Unlock()
		return a.attachSharedBuildClient(ctx, p, key, server, connection, detached)
	}
	a.pluginServerMu.Unlock()

	entries, err := a.plugins.Manager.Installed()
	if err != nil {
		return nil, err
	}
	rootURI, err := a.kernel.PluginDocumentURI(ctx, p.root, "auto")
	if err != nil {
		return nil, err
	}
	workspace, _ := a.plugins.Contexts.ByPath(p.root)
	session, err := a.plugins.StartLanguageServer(ctx, entries, languageID, pluginservice.BackendRequest{
		RootURI:            rootURI,
		WorkingDirectory:   p.root,
		Context:            workspace.ContextRef,
		Architecture:       core.PluginArchitecture(),
		RemoteConnection:   connection,
		ProjectCodeAllowed: p.trust.allowed(),
	})
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, errors.New("no enabled plugin serves the shared provider language")
	}
	if session.Warnings != nil {
		a.emitIn(ctx, backgroundFailedLevel, backgroundFailedEvent, operationFailedFields("plugin_server_selection", session.Warnings))
	}
	server := &pluginServer{session: session, project: p, done: make(chan struct{})}
	serveCtx, serveCancel := context.WithCancel(context.Background())
	server.cancel = serveCancel

	a.pluginServerMu.Lock()
	if ctx.Err() != nil || p.ctx.Err() != nil || a.pluginServerSuppressed[instance.PluginID] ||
		(connection != nil && !connection.IsCurrent()) {
		a.pluginServerMu.Unlock()
		serveCancel()
		a.stopPluginSession(session)
		return nil, buildprovider.ErrClosed
	}
	if a.pluginServers == nil {
		a.pluginServers = make(map[string]*pluginServer)
		a.pluginServerLanguages = make(map[string]string)
		a.pluginServerStarting = make(map[string]bool)
	}
	if existing := a.pluginServers[instance.PluginID]; existing != nil {
		a.pluginServerMu.Unlock()
		// Another start won; attach to it and dispose the extra session.
		serveCancel()
		a.stopPluginSession(session)
		if existing.project != p || !existing.session.ServesAttachment(connection) {
			return nil, buildprovider.ErrClosed
		}
		return a.attachSharedBuildClient(ctx, p, key, existing, connection, detached)
	}
	a.pluginServers[instance.PluginID] = server
	if a.pluginServerLanguages == nil {
		a.pluginServerLanguages = make(map[string]string)
	}
	a.pluginServerLanguages[languageID] = instance.PluginID
	a.clearFailedPluginServerLocked(instance.PluginID, languageID)
	a.pluginServerMu.Unlock()
	a.servePluginServer(server, serveCtx)
	a.post(func(a *App) {
		if a.project != p || !a.isCurrentPluginServer(instance.PluginID, server) {
			return
		}
		a.clearPluginDiagnostics(instance.PluginID)
		a.releasePluginDocuments(instance.PluginID)
		a.openDocumentsForPlugin(p, server, languageID)
		a.syncLSPWorkspaceWatch(p)
	})
	return a.attachSharedBuildClient(ctx, p, key, server, connection, detached)
}

// attachSharedBuildClient waits for the session's real ready event before it
// returns. A language server that is already ready is recorded by pluginServer,
// so Attach can mark this client ready without inventing a ready state. detached
// is the runtime's detach count when the caller began: a client attached after
// another detach belongs to the sessions it took and is dropped.
func (a *App) attachSharedBuildClient(ctx context.Context, p *project, key string, server *pluginServer, connection *core.RemoteWorkspaceConnection, detached uint64) (*buildprovider.Client, error) {
	if !server.session.ServesAttachment(connection) {
		return nil, buildprovider.ErrClosed
	}
	client := server.attachBuild(a.plugins.Backend, server.session.Session)
	if err := client.WaitReady(ctx); err != nil {
		server.detachBuild(client)
		_ = client.Close(context.Background())
		return nil, err
	}
	p.buildSessions.mu.Lock()
	if p.buildSessions.closed || p.buildSessions.detached != detached || ctx.Err() != nil || p.ctx.Err() != nil ||
		(connection != nil && !connection.IsCurrent()) {
		p.buildSessions.mu.Unlock()
		server.detachBuild(client)
		_ = client.Close(context.Background())
		return nil, buildprovider.ErrClosed
	}
	if existing := p.buildSessions.shared[key]; existing != nil && !existing.Closed() {
		p.buildSessions.mu.Unlock()
		server.detachBuild(client)
		_ = client.Close(context.Background())
		return existing, nil
	}
	if p.buildSessions.shared == nil {
		p.buildSessions.shared = make(map[string]*buildprovider.Client)
	}
	p.buildSessions.shared[key] = client
	p.buildSessions.mu.Unlock()
	return client, nil
}

// loadBuildSystems detects provider-backed build systems in the open project.
func (a *App) loadBuildSystems(p *project) {
	if p == nil || p.build.loading {
		return
	}
	var connection *core.RemoteWorkspaceConnection
	if p.remote != nil {
		connection = p.remote.binding.CaptureConnection()
		if connection == nil {
			return
		}
	}
	if a.plugins == nil || a.plugins.Backend == nil {
		p.build.loaded = true
		p.build.failed = a.text.Build.PluginsUnavailable
		// Built-in process runs start without any plugin.
		a.refreshRunConfigurations(p)
		return
	}
	a.cancelBuildMarkerRefresh(p, true)
	a.cancelBuildBackendActivation(p)
	p.build.savedMarkerStamps = nil
	p.build.watchMarkerStamps = nil
	p.build.loading = true
	p.build.failed = ""
	p.build.generation++
	generation := p.build.generation
	kernel, prefs := a.kernel, a.buildPrefsStore()
	language := a.language().Code()
	workspaceRoot, canonicalRoot := p.root, p.build.canonicalRoot
	a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		ctx = attachedWorkspaceContext(ctx, connection)
		var docs buildprefs.Documents
		var docsErr error
		if connection != nil {
			docs, docsErr = buildprefs.ReadRemote(ctx, prefs, workspaceRoot, kernel.ReadWorkspaceConfiguration)
		} else {
			docs, docsErr = buildprefs.Read(ctx, prefs, workspaceRoot)
		}
		if docsErr != nil {
			return func(a *App) {
				if a.project == p && p.build.generation == generation {
					p.build.executionProviders = nil
					if safeErr := buildLogError(docsErr); safeErr != nil {
						a.backgroundFailed("build_detection", safeErr)
					}
					// log-exempt: 用户取消：取消或关闭项目后放弃读取构建选项，不记为后台故障。
				}
				a.finishBuildDetectionWithProducers(p, generation, nil, nil, nil, nil, nil, nil, canonicalRoot, nil, nil, docsErr)
			}
		}
		snapshot, err := a.detectProjectBuildSystems(ctx, kernel, language, workspaceRoot, canonicalRoot, docs)
		return func(a *App) {
			if connection != nil && !connection.IsCurrent() {
				return
			}
			if a.project == p && p.build.generation == generation {
				p.build.executionProviders = snapshot.executionProviders
				// log-exempt: 用户取消：仅包含 context.Canceled 的辅助探测错误不记为后台故障。
				if safeErr := buildLogError(snapshot.diagErr); safeErr != nil {
					a.backgroundFailed("build_marker_refresh", safeErr)
				}
				// log-exempt: 用户取消：仅包含 context.Canceled 的指纹计算错误不记为后台故障。
				if safeErr := buildLogError(snapshot.syncErr); safeErr != nil {
					a.backgroundFailed("build_sync_fingerprint", safeErr)
				}
				// log-exempt: 用户取消：取消或关闭项目后放弃构建系统检测，不记为后台故障。
				if safeErr := buildLogError(err); safeErr != nil {
					a.backgroundFailed("build_detection", safeErr)
				}
			}
			a.finishBuildDetectionWithProducers(p, generation, snapshot.instances, snapshot.systems, snapshot.modelInputProducers, snapshot.linkedRoots, snapshot.localLinkedRoots, snapshot.teamLinkedRoots, snapshot.canonicalRoot, snapshot.pluginIgnoredPaths, snapshot.backendTargets, err)
		}
	})
}

func (a *App) finishBuildDetection(p *project, generation uint64, instances []buildInstance, pluginIgnoredPaths []core.BuildPluginIgnoredPaths, err error) {
	a.finishBuildDetectionWithProducers(p, generation, instances, nil, nil, nil, nil, nil, "", pluginIgnoredPaths, nil, err)
}

func (a *App) finishBuildDetectionWith(p *project, generation uint64, instances []buildInstance, systems []core.BuildSystemSummary, linkedRoots, localLinkedRoots, teamLinkedRoots map[string][]string, canonicalRoot string, pluginIgnoredPaths []core.BuildPluginIgnoredPaths, backendTargets []pluginservice.BuildBackendTarget, err error) {
	a.finishBuildDetectionWithProducers(p, generation, instances, systems, nil, linkedRoots, localLinkedRoots, teamLinkedRoots, canonicalRoot, pluginIgnoredPaths, backendTargets, err)
}

func (a *App) finishBuildDetectionWithProducers(p *project, generation uint64, instances []buildInstance, systems []core.BuildSystemSummary, modelInputProducers map[string]buildModelInputProducer, linkedRoots, localLinkedRoots, teamLinkedRoots map[string][]string, canonicalRoot string, pluginIgnoredPaths []core.BuildPluginIgnoredPaths, backendTargets []pluginservice.BuildBackendTarget, err error) {
	if a.project != p || p.build.generation != generation {
		return
	}
	p.build.loading = false
	reloading := p.build.reloadPending
	if reloading {
		p.build.reloadPending = false
		defer a.loadBuildSystems(p)
	} else {
		defer a.settleTitleAction(p)
	}
	p.build.loaded = true
	p.build.systems = systems
	p.build.markerNames = buildMarkerNameSet(systems)
	p.build.backendTargets = backendTargets
	a.syncBuildMarkerWatch(p)
	if canonicalRoot != "" && p.build.canonicalRoot == "" {
		p.build.canonicalRoot = canonicalRoot
	}
	// If another reload is already queued after a local preference save, preserve the newer
	// linked-root maps until that follow-up detection answers.
	if !reloading {
		p.build.linkedRoots = linkedRoots
		p.build.localLinkedRoots = localLinkedRoots
		p.build.teamLinkedRoots = teamLinkedRoots
	}
	reportSnapshotErr := func(snapshotErr error) {
		a.backgroundFailed("build_model_input_snapshot", snapshotErr)
	}
	beforeProducerSlots := snapshotProducerSlots(p.build.modelInputProducers, p.build.instances, reportSnapshotErr)
	p.build.pluginIgnoredPaths = pluginIgnoredPaths
	a.applyStaticModelErrors(instances)
	p.build.modelInputProducers = modelInputProducers
	p.build.instances = instances
	p.invalidateRunConfigGroups()
	if !reloading {
		a.reconcileBuildTools(p)
	}
	p.build.syncWatchPaths = buildSyncWatchPathSet(instances)
	afterProducerSlots := snapshotProducerSlots(p.build.modelInputProducers, p.build.instances, reportSnapshotErr)
	if changedSlots := diffProducerSlots(beforeProducerSlots, afterProducerSlots); len(changedSlots) > 0 {
		a.notifyModelInputProducerChanged(p, changedSlots...)
	}
	a.pruneBuildDiagnostics(instances)
	p.tree.clearModuleRoots()
	for _, instance := range instances {
		if instance.modelLoaded {
			p.tree.changeModuleRoots(instance.Model.Projects, 1)
		}
	}
	a.publishWorkspaceBuildOptions(p)
	p.revokeAllBuildTests()
	p.resetDeclarativeTests()
	if p.build.pendingSelectID != "" {
		if idx := slices.IndexFunc(instances, func(inst buildInstance) bool { return inst.ID == p.build.pendingSelectID }); idx >= 0 {
			p.build.selected = idx
			p.build.projectID, p.build.targetID, p.build.taskID = "", "", ""
			p.setBuildGroupOpen(idx, true)
			p.build.pendingSelectID = ""
		} else if !reloading {
			p.build.pendingSelectID = ""
		}
	}
	if p.build.selected >= len(instances) {
		p.build.selected = 0
	}
	if err != nil && len(instances) == 0 {
		p.build.failed = a.launchFailureText(err)
	} else if err != nil {
		p.build.status = a.launchFailureText(err)
	}
	// The configurations are resolved after every detection: a model that came with detection
	// is loaded already, so no model answer turns its runs into configurations, and built-in
	// process runs need no build system at all, so a failed or empty detection lists them too.
	a.refreshRunConfigurations(p)
	if !reloading {
		if p.build.markerRefreshPending {
			p.build.markerRefreshPending = false
			defer a.refreshBuildMarkers(p)
		} else if len(p.build.markerProbePending) > 0 {
			defer a.runBuildMarkerDirProbe(p)
		}
	}
	if len(instances) == 0 {
		p.build.deferredDirProbes = nil
		a.cancelBuildBackendActivation(p)
		p.build.status = a.text.Build.NoBuildSystems
		return
	}
	if !reloading {
		if !p.safeMode() && len(p.build.backendTargets) > 0 {
			a.activatePluginBuildBackends(p)
		} else {
			a.cancelBuildBackendActivation(p)
		}
	}
	// The instance the Build window shows loads first, then every other one, whose runs the
	// title bar lists too.
	if sel := p.selectedBuildInstance(); sel != nil && sel.modelError == "" {
		a.loadBuildModel(p, p.build.selected)
	}
	a.loadTitleRunConfigs(p)
}

// loadBuildModel loads the model of an instance whose detection did not carry one (a
// command or provider model) once.
func (a *App) loadBuildModel(p *project, index int) {
	a.loadBuildModelWith(p, index, false)
}

// loadBuildModelWith loads the model of one instance. refresh tells a provider the load is a
// reload the user or the files asked for, so it re-reads what it caches.
func (a *App) loadBuildModelWith(p *project, index int, refresh bool) {
	if p == nil || index < 0 || index >= len(p.build.instances) {
		return
	}
	instance := &p.build.instances[index]
	if instance.modelLoaded || instance.modelLoading {
		return
	}
	// Loading a model runs the build tool on the project, which safe mode does not allow: a
	// reload the user asked for asks to trust the project, which then loads every model.
	if p.safeMode() {
		a.skipUntrustedModel(instance)
		if refresh {
			a.askToTrustProject(p, nil)
		}
		return
	}
	connection, ok := captureWorkspaceConnection(p)
	if !ok {
		return
	}
	p.build.modelLoadSeq++
	loadSeq := p.build.modelLoadSeq
	instance.modelLoadSeq = loadSeq
	instance.modelLoading = true
	instance.modelError, instance.modelStopped = "", false
	captured := *instance
	if captured.System.ModelSharing {
		a.notifyModelInputProducerChanged(p, core.BuildModelInputSlot{
			PluginID:      captured.PluginID,
			BuildSystemID: captured.BuildSystemID,
		})
	}
	inputCapture := p.captureBuildModelInputs(captured)
	loadCtx, modelCancel := context.WithCancel(p.ctx)
	instance.modelCancel = modelCancel
	generation := p.build.generation
	kernel := a.kernel
	messages := a.text.Build
	// The load is a session of the Run window, which shows what the tool prints meanwhile.
	feed := a.beginBuildSync(p, instance)
	var modelTicket *buildModelLoadTicket
	if captured.ModelSource != "" && captured.ModelSource != "static" {
		if p.build.modelLoadLimiter == nil {
			p.build.modelLoadLimiter = newBuildModelLoadLimiter(buildModelLoadsAtOnce)
		}
		modelTicket = p.build.modelLoadLimiter.enqueue()
	}
	a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		defer modelCancel()
		defer modelTicket.release()
		ctx, cancel := feed.bind(attachedWorkspaceContext(ctx, connection))
		defer cancel()
		ctx, cancelLoad := bindStopped(ctx, loadCtx.Done())
		defer cancelLoad()
		inputCtx, releaseInputs, _, bindErr := bindBuildModelInputs(ctx, inputCapture)
		if bindErr != nil {
			return func(a *App) {
				a.endBuildSync(feed.session, bindErr)
				if a.project != p || p.build.generation != generation {
					// log-exempt: 用户取消：构建检测已换代或项目已关闭，放弃过期构建模型加载结果。
					return
				}
				a.finishBuildModelWithInputs(p, buildInstanceIdentityOf(captured), loadSeq, inputCapture, core.BuildModel{}, nil, core.BuildSyncFingerprint{}, false, bindErr)
			}
		}
		defer releaseInputs()
		var model core.BuildModel
		var err error
		if waitErr := modelTicket.wait(inputCtx); waitErr != nil {
			if !inputCapture.isCurrent() {
				err = errBuildModelInputsRevoked
			} else {
				err = waitErr
			}
		} else {
			func() {
				defer modelTicket.release()
				model, err = a.buildModelWithInputs(inputCtx, p, captured, kernel, feed, messages, refresh, inputCapture)
			}()
		}
		if err != nil && !errors.Is(err, errBuildModelInputsRevoked) && feed.stopRequested() {
			err = errBuildModelStopped
		}
		var presentRoots []string
		var rootsErr error
		var sync core.BuildSyncFingerprint
		var syncComputed bool
		var syncErr error
		if err == nil && p.remote == nil {
			presentRoots, rootsErr = existingModuleRoots(p.root, model.Projects)
			sync, syncComputed, syncErr = computeBuildSyncFingerprint(inputCtx, kernel, p.root, captured, buildProjectPaths(model.Projects))
		}
		return func(a *App) {
			a.endBuildSync(feed.session, err)
			if a.project != p || p.build.generation != generation || (connection != nil && !connection.IsCurrent()) {
				// log-exempt: 用户取消：构建检测已换代或项目已关闭，放弃过期构建模型加载结果。
				return
			}
			if rootsErr != nil {
				a.backgroundFailed("build_marker_watch", rootsErr)
			}
			// log-exempt: 用户取消：仅包含 context.Canceled 的指纹计算错误不记为后台故障。
			if safeErr := buildLogError(syncErr); safeErr != nil {
				a.backgroundFailed("build_sync_fingerprint", safeErr)
			}
			a.finishBuildModelWithInputs(p, buildInstanceIdentityOf(captured), loadSeq, inputCapture, model, presentRoots, sync, syncComputed, err)
		}
	})
}

// reloadBuildModel asks a detected build plugin to load or reload its project model. It
// clears the decoded model first so finishBuildModel replaces it instead of keeping the
// old one; a read that is still in flight is not started twice.
func (a *App) reloadBuildModel(p *project, index int) {
	if p == nil || index < 0 || index >= len(p.build.instances) {
		return
	}
	instance := &p.build.instances[index]
	if pending := instance.pendingOptions; pending != nil {
		// These project/target/task identities belong to the old invocation.
		// They must stay unavailable if the replacement load stops or fails.
		if instance.ModelSource != "" {
			p.unloadBuildModel(instance)
			instance.Model = core.BuildModel{}
			instance.trees.invalidate()
		}
		instance.Options, instance.DroppedOptions, instance.OptionFingerprint = pending.Options, pending.DroppedOptions, pending.OptionFingerprint
		instance.pendingOptions = nil
	}
	a.reloadAppliedBuildModel(p, index)
}

// reloadAppliedBuildModel rereads just this instance with its applied options.
// A saved marker file must not commit the user's pending checkbox edits.
func (a *App) reloadAppliedBuildModel(p *project, index int) {
	instance := &p.build.instances[index]
	p.reloadBuildDependencies()
	p.revokeBuildTests(instance.ID)
	if instance.ModelSource == "" {
		return
	}
	if instance.modelLoading {
		instance.modelReloadPending = true
		if instance.System.ModelSharing {
			a.notifyModelInputProducerChanged(p, core.BuildModelInputSlot{
				PluginID:      instance.PluginID,
				BuildSystemID: instance.BuildSystemID,
			})
		}
		return
	}
	p.unloadBuildModel(instance)
	instance.modelError, instance.modelStopped = "", false
	a.loadBuildModelWith(p, index, true)
}

// buildModel loads the model from the source Core named at detection. A build system without a
// model contributes only its declaration. resolved, when supplied, is the caller's build executable.
func (a *App) buildModel(ctx context.Context, p *project, instance buildInstance, kernel Kernel, feed *buildSyncFeed, messages i18n.BuildMessages, refresh bool, resolved ...buildExecution) (core.BuildModel, error) {
	return a.buildModelWithInputs(ctx, p, instance, kernel, feed, messages, refresh, buildModelInputCapture{}, resolved...)
}

func (a *App) buildModelWithInputs(ctx context.Context, p *project, instance buildInstance, kernel Kernel, feed *buildSyncFeed, messages i18n.BuildMessages, refresh bool, inputCapture buildModelInputCapture, resolved ...buildExecution) (core.BuildModel, error) {
	switch instance.ModelSource {
	case "":
		return core.BuildModel{}, nil
	case "static":
		return kernel.DecodeBuildModel(ctx, instance.Manifest, instance.BuildSystemID, core.BuildDecodeModelRequest{
			WorkspaceRoot: p.root, Root: instance.Root, Options: instance.Options,
		})
	case "command":
		return a.commandModelWithInputs(ctx, p, instance, kernel, feed, messages, inputCapture, resolved...)
	default:
		return a.providerModelWithInputs(ctx, p, instance, kernel, feed, messages, refresh, inputCapture, resolved...)
	}
}

// commandModel runs a command-sourced model plan and decodes its output. The
// output file, when the plan uses one, is host-allocated under the plugin's
// writable state and removed after decoding. No plugin process runs the command, so the
// host records the load as the plugin's lithe/build/model operation, at the stage
// buildCommandStage describes. feed, when set, is the load's Run window session, which shows the
// command's log as it prints it.
func (a *App) commandModel(ctx context.Context, p *project, instance buildInstance, kernel Kernel, feed *buildSyncFeed, messages i18n.BuildMessages, resolved ...buildExecution) (core.BuildModel, error) {
	return a.commandModelWithInputs(ctx, p, instance, kernel, feed, messages, buildModelInputCapture{}, resolved...)
}

func (a *App) commandModelWithInputs(ctx context.Context, p *project, instance buildInstance, kernel Kernel, feed *buildSyncFeed, messages i18n.BuildMessages, inputCapture buildModelInputCapture, resolved ...buildExecution) (core.BuildModel, error) {
	attempt := core.StartPluginAttempt(instance.PluginID, core.OperationBuildModel, core.OriginOf(ctx).Operation)
	fail := func(stage core.PluginStage, err error) (core.BuildModel, error) {
		a.plugins.EndAttempt(ctx, attempt, stage, err)
		return core.BuildModel{}, err
	}
	modelInputs, err := resolveBuildModelInputs(ctx, kernel, inputCapture)
	if err != nil {
		return fail(core.StagePlan, err)
	}
	if p.remote != nil && p.remote.binding.CapturedConnection(ctx) == nil {
		return fail(core.StagePlan, errRemoteSessionClosed)
	}
	scratch, err := a.prepareBuildScratch(ctx, p, instance, "model")
	if err != nil {
		if !inputCapture.isCurrent() {
			return fail(core.StagePlan, errBuildModelInputsRevoked)
		}
		return fail(core.StagePlan, err)
	}
	defer scratch.release()
	planRequest := core.BuildPlanRequest{
		Root:                    instance.Root,
		Options:                 instance.Options,
		PluginDirectory:         scratch.packageDirectory,
		WorkspaceStateDirectory: scratch.state,
		WorkspaceRoot:           p.root,
		OutputFile:              scratch.output,
		ModelInputs:             modelInputs,
		ProjectCodeAllowed:      p.trust.allowed(),
	}
	plan, err := kernel.PlanBuildModel(ctx, instance.Manifest, instance.BuildSystemID, planRequest)
	if err != nil {
		return fail(core.StagePlan, err)
	}
	if p.remote != nil && len(plan.RequiredPackagePaths) != 0 {
		installed := pluginpkg.Installed{ID: instance.PluginID, Version: instance.Version, Path: instance.PackageDirectory}
		deploy := a.plugins.RemoteDeployment(installed, instance.Manifest, p.remote.platform, nil)
		planRequest.PluginDirectory, err = deploy(ctx, plan.RequiredPackagePaths)
		if err != nil {
			return fail(core.StagePlan, err)
		}
		plan, err = kernel.PlanBuildModel(ctx, instance.Manifest, instance.BuildSystemID, planRequest)
		if err != nil {
			return fail(core.StagePlan, err)
		}
		if len(plan.RequiredPackagePaths) != 0 {
			return fail(core.StagePlan, errors.New("the model command still requires a deployed package"))
		}
	}
	if plan.Provider != nil {
		return fail(core.StagePlan, errors.New("the build system answered with a provider model"))
	}
	var execution buildExecution
	if len(resolved) > 0 {
		execution = resolved[0]
	} else {
		execution, err = a.resolveBuildExecutableWithTools(ctx, kernel, p, instance, messages, nil)
	}
	if err != nil {
		if !inputCapture.isCurrent() {
			return fail(core.StageResolve, errBuildModelInputsRevoked)
		}
		return fail(core.StageResolve, err)
	}
	workingDirectory := filepath.Join(p.root, filepath.FromSlash(plan.WorkingDirectory))
	toFile := plan.Output == "outputFile"
	output, runErr := a.captureWorkspaceBuildProcess(ctx, p, execution, plan.Arguments, workingDirectory, plan.Environment, !toFile, feed.logger())
	if !inputCapture.isCurrent() {
		return fail(buildCommandStage(runErr), errBuildModelInputsRevoked)
	}
	runErr = withBuildOutput(runErr, output.combined)
	request := core.BuildDecodeModelRequest{WorkspaceRoot: p.root, Root: instance.Root, Options: instance.Options}
	if toFile {
		request.OutputFile = scratch.output
	} else {
		request.Output = output.stdout
	}
	model, decodeErr := kernel.DecodeBuildModel(ctx, instance.Manifest, instance.BuildSystemID, request)
	if decodeErr != nil {
		if !inputCapture.isCurrent() {
			return fail(buildCommandStage(runErr), errBuildModelInputsRevoked)
		}
		return fail(buildCommandStage(runErr), errors.Join(runErr, decodeErr))
	}
	if !inputCapture.isCurrent() {
		return fail(buildCommandStage(runErr), errBuildModelInputsRevoked)
	}
	a.plugins.EndAttempt(ctx, attempt, buildCommandStage(runErr), runErr)
	return model, runErr
}

// buildCommandStage is the stage at which a build command source that ran ends, given how its
// process ended: one that did not start is a launch failure, and one that failed is an exit,
// which also explains output that does not decode. Only a command that succeeded can end at
// decode, when its output is not a valid document.
//
// Preparing the plan and its output file is the plan stage and finding the build tool is the
// resolve stage; a deadline is a timeout at any stage, and a load the project's close cancels
// records nothing. A provider request is the plugin's own to log, so it is never recorded here.
func buildCommandStage(runErr error) core.PluginStage {
	var launch *buildLaunchError
	switch {
	case errors.As(runErr, &launch):
		return core.StageLaunch
	case runErr != nil:
		return core.StageExit
	default:
		return core.StageDecode
	}
}

// A failed build command's error ends with the last lines the tool printed, which say why it
// failed (a JAVA_HOME that is no JDK, a network error, a plugin it could not resolve); the exit
// status alone does not. The tool's words are shown as written, not translated.
const (
	buildFailureOutputLines     = 12
	buildFailureOutputLineBytes = 400
)

// terminalEscape matches a terminal control sequence, such as the colors a build tool prints.
var terminalEscape = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]")

// buildCommandFailure is a build command that ran and failed, with the end of its output.
type buildCommandFailure struct {
	cause  error
	output string
}

func (e *buildCommandFailure) Error() string { return e.cause.Error() + "\n" + e.output }
func (e *buildCommandFailure) Unwrap() error { return e.cause }

// withBuildOutput gives err, a build command's end, the last lines the command printed. A
// command that did not start printed nothing, and one that succeeded needs no explanation.
func withBuildOutput(err error, output string) error {
	var launch *buildLaunchError
	if err == nil || errors.As(err, &launch) {
		return err
	}
	tail := buildOutputTail(output)
	if tail == "" {
		return err
	}
	return &buildCommandFailure{cause: err, output: tail}
}

// buildOutputTail is the last non-empty lines of output, without terminal control sequences
// and each bounded in length.
func buildOutputTail(output string) string {
	output = strings.ToValidUTF8(terminalEscape.ReplaceAllString(output, ""), "\uFFFD")
	lines := strings.Split(output, "\n")
	kept := make([]string, 0, buildFailureOutputLines)
	for index := len(lines) - 1; index >= 0 && len(kept) < buildFailureOutputLines; index-- {
		line := strings.TrimRight(strings.ReplaceAll(lines[index], "\r", ""), " \t")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(line) > buildFailureOutputLineBytes {
			line = strings.ToValidUTF8(line[:buildFailureOutputLineBytes], "") + "…"
		}
		kept = append(kept, line)
	}
	slices.Reverse(kept)
	return strings.Join(kept, "\n")
}

// buildLaunchError is a build command whose process did not start, as opposed to one that ran
// and failed. Its text is the start's own.
type buildLaunchError struct{ cause error }

func (e *buildLaunchError) Error() string { return e.cause.Error() }
func (e *buildLaunchError) Unwrap() error { return e.cause }

// providerModel asks the build system's provider for the model. feed, when set, is the load's Run
// window session, which shows the output and status the provider reports while it works.
func (a *App) providerModel(ctx context.Context, p *project, instance buildInstance, kernel Kernel, feed *buildSyncFeed, messages i18n.BuildMessages, refresh bool, resolved ...buildExecution) (core.BuildModel, error) {
	return a.providerModelWithInputs(ctx, p, instance, kernel, feed, messages, refresh, buildModelInputCapture{}, resolved...)
}

func (a *App) providerModelWithInputs(ctx context.Context, p *project, instance buildInstance, kernel Kernel, feed *buildSyncFeed, messages i18n.BuildMessages, refresh bool, inputCapture buildModelInputCapture, resolved ...buildExecution) (core.BuildModel, error) {
	// The host resolves the build tool the provider runs with, so the provider never searches
	// for it; an explicit tool setting that does not exist fails here, as it does for commands.
	var tool *core.BuildTool
	var execution buildExecution
	var err error
	if len(resolved) > 0 {
		execution = resolved[0]
	} else {
		execution, err = a.resolveBuildExecutableWithTools(ctx, kernel, p, instance, messages, nil)
	}
	if err != nil {
		if !inputCapture.isCurrent() {
			return core.BuildModel{}, errBuildModelInputsRevoked
		}
		return core.BuildModel{}, err
	}
	if execution.Executable != "" {
		tool = &core.BuildTool{Executable: execution.Executable, Environment: execution.Environment}
	}
	modelInputs, err := resolveBuildModelInputs(ctx, kernel, inputCapture)
	if err != nil {
		return core.BuildModel{}, err
	}
	plan, err := kernel.PlanBuildModel(ctx, instance.Manifest, instance.BuildSystemID, core.BuildPlanRequest{
		Root:                    instance.Root,
		Options:                 instance.Options,
		WorkspaceRoot:           p.root,
		WorkspaceStateDirectory: "",
		Refresh:                 refresh,
		Tool:                    tool,
		ModelInputs:             modelInputs,
		ProjectCodeAllowed:      p.trust.allowed(),
	})
	if err != nil {
		if !inputCapture.isCurrent() {
			return core.BuildModel{}, errBuildModelInputsRevoked
		}
		return core.BuildModel{}, err
	}
	if plan.Provider == nil {
		return core.BuildModel{}, errors.New("the build system answered with a command model")
	}
	client, err := a.buildProvider(ctx, kernel, p, instance)
	if err != nil {
		if !inputCapture.isCurrent() {
			return core.BuildModel{}, errBuildModelInputsRevoked
		}
		return core.BuildModel{}, err
	}
	operation, err := client.Execute(ctx, plan.Provider.Method, plan.Provider.Params, int(buildRequestTimeout/time.Millisecond))
	if err != nil {
		if !inputCapture.isCurrent() {
			return core.BuildModel{}, errBuildModelInputsRevoked
		}
		return core.BuildModel{}, err
	}
	detachCancel := attachBuildProviderCancel(ctx, a, p, client, operation)
	defer detachCancel()
	// The progress channel closes when the provider answered; Wait then returns at once.
	for done := false; !done; {
		select {
		case progress, ok := <-operation.Progress():
			if !ok {
				done = true
				break
			}
			feed.output(progress.Output)
			feed.status(progress.Message)
		case <-ctx.Done():
			done = true
		}
	}
	if feed.stopRequested() || ctx.Err() != nil {
		// The load was stopped or revoked, so the provider is asked to stop its work too.
		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), buildStopTimeout)
		a.cancelBuildProviderRequest(stop, p, client, operation)
		cancel()
	}
	result, err := operation.Wait(ctx)
	if err != nil {
		if !inputCapture.isCurrent() {
			return core.BuildModel{}, errBuildModelInputsRevoked
		}
		return core.BuildModel{}, err
	}
	if !inputCapture.isCurrent() {
		return core.BuildModel{}, errBuildModelInputsRevoked
	}
	model, err := kernel.DecodeBuildModel(ctx, instance.Manifest, instance.BuildSystemID, core.BuildDecodeModelRequest{
		WorkspaceRoot: p.root,
		Root:          instance.Root,
		Result:        result,
		Options:       instance.Options,
	})
	if err != nil {
		if !inputCapture.isCurrent() {
			return core.BuildModel{}, errBuildModelInputsRevoked
		}
		return core.BuildModel{}, err
	}
	if !inputCapture.isCurrent() {
		return core.BuildModel{}, errBuildModelInputsRevoked
	}
	return model, nil
}

func (a *App) finishBuildModel(p *project, id string, model core.BuildModel, err error) {
	a.finishBuildModelFor(p, buildInstanceIdentity{id: id}, model, err)
}

func (a *App) finishBuildModelFor(p *project, identity buildInstanceIdentity, model core.BuildModel, err error) {
	a.finishBuildModelWithRoots(p, identity, model, nil, err)
}

func (a *App) finishBuildModelWithRoots(p *project, identity buildInstanceIdentity, model core.BuildModel, presentModuleRoots []string, err error) {
	a.finishBuildModelWithSync(p, identity, model, presentModuleRoots, core.BuildSyncFingerprint{}, false, err)
}

func (a *App) finishBuildModelWithSync(p *project, identity buildInstanceIdentity, model core.BuildModel, presentModuleRoots []string, sync core.BuildSyncFingerprint, syncComputed bool, err error) {
	a.finishBuildModelWithInputs(p, identity, 0, buildModelInputCapture{}, model, presentModuleRoots, sync, syncComputed, err)
}

func (a *App) finishBuildModelWithInputs(p *project, identity buildInstanceIdentity, loadSeq uint64, inputCapture buildModelInputCapture, model core.BuildModel, presentModuleRoots []string, sync core.BuildSyncFingerprint, syncComputed bool, err error) {
	if a.project != p {
		// log-exempt: 用户取消：项目已切换或关闭，放弃过期构建模型加载结果。
		return
	}
	for index := range p.build.instances {
		if !identity.matches(p.build.instances[index]) {
			continue
		}
		instance := &p.build.instances[index]
		if loadSeq != 0 && instance.modelLoadSeq != loadSeq {
			a.reconcileDeferredBuildDirProbes(p, false)
			// log-exempt: 用户取消：过期模型加载结果已被更新的加载或共享输入撤销取代。
			return
		}
		if errors.Is(err, errBuildModelInputsRevoked) || !inputCapture.isCurrent() {
			instance.modelCancel = nil
			instance.modelLoading = false
			instance.modelReloadPending = false
			instance.modelStale = true
			if !instance.modelLoaded {
				p.runConfigs.pending = titleActionNone
				p.runConfigs.pendingCurrentFile = titleActionNone
			}
			a.reconcileDeferredBuildDirProbes(p, false)
			// log-exempt: 用户取消：共享构建模型输入已变化，静默丢弃过期模型结果。
			return
		}
		instance.modelCancel = nil
		instance.modelLoading = false
		notifySlot := func() {
			if instance.System.ModelSharing {
				a.notifyModelInputProducerChanged(p, core.BuildModelInputSlot{
					PluginID:      instance.PluginID,
					BuildSystemID: instance.BuildSystemID,
				})
			}
		}
		if errors.Is(err, errBuildModelStopped) {
			// A load the user stopped stays stopped, even when the files changed meanwhile: it
			// ends as a failed one does, so nothing loads it again until the user reloads it.
			instance.modelReloadPending = false
			instance.modelError, instance.modelStopped = i18n.Shared(a.language(), "desktop.build.modelStopped"), true
			p.build.status = instance.modelError
			a.reconcileDeferredBuildDirProbes(p, false)
			notifySlot()
			a.settleTitleAction(p)
			return
		}
		if instance.ModelSource != "static" && p.safeMode() {
			instance.modelReloadPending = false
			p.unloadBuildModel(instance)
			if err != nil {
				a.backgroundFailed("plugin_model_superseded", err)
			}
			a.skipUntrustedModel(instance)
			a.reconcileDeferredBuildDirProbes(p, false)
			notifySlot()
			a.settleTitleAction(p)
			return
		}
		if instance.modelReloadPending {
			instance.modelReloadPending = false
			p.unloadBuildModel(instance)
			if err != nil {
				a.backgroundFailed("plugin_model_superseded", err)
			}
			// The title bar lists the runs of every instance, so a superseded model loads again
			// whether or not the Build window shows its instance.
			if instance.ModelSource == "static" {
				a.reloadStaticBuildModelWithAppliedOptions(p, index)
			} else {
				a.loadBuildModelWith(p, index, true)
			}
			a.settleTitleAction(p)
			return
		}
		if err != nil {
			if instance.ModelSource == "static" {
				instance.BuildInstance.Model = nil
				instance.BuildInstance.ModelError = nil
			}
			p.build.instances[index].modelError = a.launchFailureText(err)
			// The status line has room for one line; the tree row shows the rest on hover.
			p.build.status, _, _ = strings.Cut(p.build.instances[index].modelError, "\n")
			a.reconcileDeferredBuildDirProbes(p, false)
			notifySlot()
			a.settleTitleAction(p)
			return
		}
		p.unloadBuildModel(instance)
		if instance.ModelSource == "static" {
			instance.BuildInstance.Model = nil
			instance.BuildInstance.ModelError = nil
		}
		instance.Model = model
		instance.presentModuleRoots = presentModuleRoots
		if syncComputed {
			instance.syncFingerprint = sync.Fingerprint
			if len(sync.Watch) > 0 {
				instance.syncWatch = sync.Watch
			}
		}
		instance.modelLoaded = true
		instance.modelStale = false
		instance.modelUntrusted = false
		instance.modelStopped = false
		instance.modelError = ""
		instance.modelVersion++
		p.build.syncWatchPaths = buildSyncWatchPathSet(p.build.instances)
		p.tree.changeModuleRoots(model.Projects, 1)
		p.build.status = ""
		a.reconcileDeferredBuildDirProbes(p, true)
		notifySlot()
		// The runs the model offers become run configurations.
		a.refreshRunConfigurations(p)
		return
	}
	a.reconcileDeferredBuildDirProbes(p, false)
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, errBuildModelStopped) {
		a.backgroundFailed("plugin_model_superseded", err)
	}
	// log-exempt: 用户取消：原构建实例已被新的检测结果取代或移除，被取消/手动停止的过期加载不记为故障。
}

// selectBuildInstance changes the instance and loads its model.
func (a *App) selectBuildInstance(p *project, index int) {
	if p == nil || index < 0 || index >= len(p.build.instances) {
		return
	}
	p.build.selected = index
	p.build.projectID, p.build.targetID, p.build.taskID = "", "", ""
	a.loadBuildModel(p, index)
}

// selectedBuildInstance returns the current instance, or nil.
func (p *project) selectedBuildInstance() *buildInstance {
	if p == nil || p.build.selected < 0 || p.build.selected >= len(p.build.instances) {
		return nil
	}
	return &p.build.instances[p.build.selected]
}

// runSelectedBuildTask runs the selected declared or model task. A model task runs on the
// project it belongs to, and a declared task on what buildTaskSelection makes of the selection
// for the scopes it declares: a task row of the tree selects the project and target Core
// placed it under, a run configuration or the header button may leave them to be fitted.
func (a *App) runSelectedBuildTask(p *project) {
	projectID, targetID := p.build.projectID, p.build.targetID
	if instance := p.selectedBuildInstance(); instance != nil && p.build.operation == nil {
		switch task, modelTask := buildTaskByID(instance, p.build.taskID); {
		case modelTask != nil:
			projectID, targetID = modelTask.ProjectID, ""
		case task != nil:
			var ok bool
			if projectID, targetID, ok = buildTaskSelection(instance, task, projectID, targetID); !ok {
				a.notify(a.text.Build.ChooseTaskScope)
				return
			}
		}
	}
	_, _ = a.runBuildTask(p, projectID, targetID, p.build.taskID, nil)
}

// buildTaskSelection is the project and target a declared task runs on from the window's
// selection, and false when the task accepts none that can be told. Core takes the scope from
// what a request carries (a target, else a project, else the workspace) and refuses one the
// task does not declare (plugin.build.invalidSelection), so the selection is fitted to the
// declared scopes, in this order:
//   - the chosen target, when the task runs on targets with one of the target's tags;
//   - the chosen project, or the chosen target's, when the task runs on projects;
//   - the workspace, when the task runs on it;
//   - with no project chosen, the project at the build root, else the only project;
//   - with no target chosen, the only target the task applies to, in the chosen project if any.
//
// A chosen target the model no longer has is kept for runBuildTask to report.
func buildTaskSelection(instance *buildInstance, task *pluginservice.BuildTaskDeclaration, projectID, targetID string) (string, string, bool) {
	declares := func(scope string) bool { return slices.Contains(task.Scopes, scope) }
	applies := func(target core.BuildTarget) bool {
		return len(task.TargetTags) == 0 || slices.ContainsFunc(target.Tags, func(tag string) bool { return slices.Contains(task.TargetTags, tag) })
	}
	model := &instance.Model
	if targetID != "" {
		target, ok := buildTargetByID(*model, targetID)
		if !ok {
			return projectID, targetID, true
		}
		if declares("target") && applies(target) {
			return target.ProjectID, target.ID, true
		}
		projectID = target.ProjectID
	}
	if projectID != "" && declares("project") {
		return projectID, "", true
	}
	if declares("workspace") {
		return "", "", true
	}
	if projectID == "" && declares("project") {
		for _, project := range model.Projects {
			if project.Path == "." {
				return project.ID, "", true
			}
		}
		if len(model.Projects) == 1 {
			return model.Projects[0].ID, "", true
		}
	}
	if targetID == "" && declares("target") {
		var only *core.BuildTarget
		for index := range model.Targets {
			if target := model.Targets[index]; applies(target) && (projectID == "" || target.ProjectID == projectID) {
				if only != nil {
					return "", "", false
				}
				only = &model.Targets[index]
			}
		}
		if only != nil {
			return only.ProjectID, only.ID, true
		}
	}
	return "", "", false
}

// runBuildTask runs one declared or model task of the selected instance. The Build window
// passes its stored selection and no user arguments; the IDE API passes the identities a
// client chose. It returns the execution it reserved; validation refusals are returned instead
// so a tool call can report them, and the Build window keeps its notification and ignores them.
func (a *App) runBuildTask(p *project, projectID, targetID, taskID string, userArguments []string) (*buildOperation, error) {
	// A task runs the build tool on the project: in safe mode the user is asked to trust it
	// first, and the task starts once trusted. The caller, such as the IDE API, is refused.
	connection, ok := captureWorkspaceConnection(p)
	if !ok {
		return nil, refuseBuild(refusalNotReady, "the workspace is disconnected")
	}
	if p.safeMode() {
		a.askToTrustProject(p, func() { _, _ = a.runBuildTask(p, projectID, targetID, taskID, userArguments) })
		return nil, refuseBuild(refusalNotReady, "the workspace is not trusted")
	}
	instance := p.selectedBuildInstance()
	if instance == nil || taskID == "" {
		a.notify(a.text.Build.ChooseTask)
		return nil, refuseBuild(refusalInvalid, "choose a build task")
	}
	if p.build.operation != nil {
		return nil, errBuildBusy
	}
	task, modelTask := buildTaskByID(instance, taskID)
	if task == nil && modelTask == nil {
		return nil, refuseBuild(refusalNotFound, "unknown build task")
	}
	request := core.BuildPlanRequest{
		Root:               instance.Root,
		Options:            instance.Options,
		WorkspaceRoot:      p.root,
		UserArguments:      append([]string(nil), userArguments...),
		ProjectCodeAllowed: p.trust.allowed(),
	}
	if projectID != "" {
		project, ok := buildProjectByID(instance.Model, projectID)
		if !ok {
			a.operationRejected("build_task", "project_missing")
			a.notifyError(a.text.Build.ProjectMissing)
			return nil, refuseBuild(refusalNotFound, "unknown build project")
		}
		request.Project = &core.BuildSelection{Name: project.Name, Path: project.Path, Properties: project.Properties}
	}
	if targetID != "" {
		target, ok := buildTargetByID(instance.Model, targetID)
		if !ok {
			a.operationRejected("build_task", "target_missing")
			a.notifyError(a.text.Build.TargetMissing)
			return nil, refuseBuild(refusalNotFound, "unknown build target")
		}
		request.Target = &core.BuildSelection{Name: target.Name, Path: target.Path, Tags: target.Tags, Properties: target.Properties}
	}
	if modelTask != nil {
		request.Task = modelTask.Template
		request.ModelTask = &core.BuildSelection{
			Name: modelTask.Name, Path: modelTask.Path, Execution: modelTask.Execution, Properties: modelTask.Properties,
		}
	} else {
		request.Task = task.ID
		if task.RequiresUserArguments && len(userArguments) == 0 {
			a.notify(a.text.Build.ArgumentsRequired)
			return nil, refuseBuild(refusalInvalid, "this task requires user arguments")
		}
	}
	captured := *instance
	inputCapture := p.captureBuildModelInputs(captured)
	startGen := p.build.generation
	kernel := a.kernel
	messages := a.text.Build
	logs := a.logSink
	userArguments = append([]string(nil), userArguments...)
	op := a.beginBuildOperation(p, "build", ideAPIBuildLabel(instance, taskID), "", restartWithInstance(instance.ID, func(a *App, p *project) {
		_, _ = a.runBuildTask(p, projectID, targetID, taskID, userArguments)
	}))
	op.setModelInputs(inputCapture.slots)
	setRunGroupFromInstance(p, op.session, instance)
	a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		ctx = attachedWorkspaceContext(ctx, connection)
		prepare, release := op.bind(ctx)
		defer release()
		inputCtx, releaseInputs, _, bindErr := bindBuildModelInputs(prepare, inputCapture)
		if bindErr != nil {
			return func(a *App) { a.finishBuildError(p, op, bindErr) }
		}
		defer releaseInputs()
		modelInputs, err := resolveBuildModelInputs(inputCtx, kernel, inputCapture)
		if err != nil {
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		request.ModelInputs = modelInputs
		plan, err := kernel.PlanBuildTask(inputCtx, captured.Manifest, captured.BuildSystemID, request)
		if err != nil {
			if !inputCapture.isCurrent() {
				err = errBuildModelInputsRevoked
			}
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		if plan.Provider == nil {
			if err := a.runCommandTask(ctx, inputCtx, p, op, kernel, captured, plan, messages, logs, true, startGen); err != nil {
				return func(a *App) { a.finishBuildError(p, op, err) }
			}
			return nil
		}
		client, err := a.buildProvider(inputCtx, kernel, p, captured)
		if err != nil {
			if !inputCapture.isCurrent() {
				err = errBuildModelInputsRevoked
			}
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		a.runProviderOperationWithInputs(ctx, inputCtx, p, op, kernel, captured, startGen, client, plan, inputCapture)
		return nil
	})
	return op, nil
}

// runCommandTask expands a command plan through Core, resolves the build tool
// in Core's candidate order, and runs it as a host-owned process. prepare is ctx ending also
// when the operation is stopped; the process runs under ctx and ends through Stop.
func (a *App) runCommandTask(ctx, prepare context.Context, p *project, op *buildOperation, kernel Kernel, instance buildInstance, plan core.BuildPlan, messages i18n.BuildMessages, logs core.LogEmitter, decodeDiagnostics bool, startGen uint64) error {
	execution, err := a.resolveBuildExecutableWithTools(prepare, kernel, p, instance, messages, nil)
	if err != nil {
		return err
	}
	workingDirectory := filepath.Join(p.root, filepath.FromSlash(plan.WorkingDirectory))
	span := startRunProcessSpan(ctx, logs, execution.Executable)
	var diagOut buildDiagnosticOutput
	process, err := a.startBuildExecution(ctx, p, execution, plan.Arguments, workingDirectory, plan.Environment, func(stream buildprocess.Stream, text string) {
		if decodeDiagnostics {
			diagOut.append(stream, text)
		}
		a.streamBuildOutput(p, op, text)
	})
	if err != nil {
		span.finishStartError(ctx, op, err, err)
		return err
	}
	a.post(func(a *App) { a.attachProcess(p, op, process) })
	err = process.Wait()
	span.finishExit(ctx, op, err, err)
	var decoded []core.BuildDiagnostic
	applyDiag := false
	if decodeDiagnostics {
		decoded, applyDiag = a.decodeBuildDiagnostics(ctx, prepare, p, op, kernel, instance, diagOut.text())
	}
	a.post(func(a *App) {
		if applyDiag {
			a.applyBuildDiagnostics(p, op, startGen, instance, decoded)
		}
		a.finishBuildRun(p, op, err)
	})
	return nil
}

// addBuildToolHintWithTools gives a provider's run or debug preparation the build executable the host
// resolves for instance, as dependency and test requests already carry it, so a provider that
// builds with the user's tool (a Maven wrapper, the configured executable) uses the same one.
// Ordinary resolution misses are logged and omitted so the provider reports what it lacks;
// terminal preference/pin errors are returned so callers fail closed.
func (a *App) addBuildToolHintWithTools(ctx context.Context, kernel Kernel, p *project, instance buildInstance, messages i18n.BuildMessages, request *core.BuildPlanRequest, runTools map[string]core.ToolchainFixed) error {
	execution, err := a.resolveBuildExecutableWithTools(ctx, kernel, p, instance, messages, runTools)
	if err != nil {
		if isTerminalBuildToolHintError(err) {
			return err
		}
		a.backgroundFailedIn(ctx, "build_run_tool", err)
		return nil
	}
	if execution.Executable != "" {
		request.Tool = &core.BuildTool{Executable: execution.Executable, Environment: execution.Environment}
	}
	return nil
}

// resolveBuildExecutableWithTools asks Core for the ordered candidates, checks them in
// that order, and probes the declared minimum version. It never falls back to
// a guessed tool name.
func (a *App) resolveBuildExecutableWithTools(ctx context.Context, kernel Kernel, p *project, instance buildInstance, messages i18n.BuildMessages, runTools map[string]core.ToolchainFixed) (buildExecution, error) {
	return a.resolveBuildExecutableWithPolicy(ctx, kernel, p, instance, messages, runTools, true, nil)
}

// resolveBuildExecutableWithPolicy is resolveBuildExecutableWithTools with an optional
// guard against probing or selecting project-supplied wrapper executables before consent.
func (a *App) resolveBuildExecutableWithPolicy(ctx context.Context, kernel Kernel, p *project, instance buildInstance, messages i18n.BuildMessages, runTools map[string]core.ToolchainFixed, allowProjectFile bool, projectFileErr error) (buildExecution, error) {
	if kernel == nil {
		return buildExecution{}, errors.New("build executable kernel is unavailable")
	}
	settings, err := a.loadPluginPreferenceSources(ctx, kernel, instance.Manifest, p.root)
	if err != nil {
		return buildExecution{}, err
	}
	invocation, err := kernel.PlanBuildInvocation(ctx, instance.Manifest, instance.BuildSystemID, core.BuildInvocationRequest{Root: instance.Root, Platform: p.buildPlatform(), Settings: settings.Settings})
	if err != nil {
		return buildExecution{}, err
	}
	consumer := buildConsumerID(instance)
	runtimes := make(map[string]buildExecution, len(invocation.RuntimeDependencies))
	validateCandidate := func(requirementID, minimum string, versionSpec *core.BuildVersionProbe) func(buildExecution) error {
		if minimum == "" || versionSpec == nil {
			return nil
		}
		return func(candidate buildExecution) error {
			output, probeErr := a.probeWorkspaceBuildTool(ctx, p, candidate, versionSpec.Arguments)
			if probeErr != nil {
				return probeErr
			}
			version, checkErr := kernel.CheckBuildToolVersion(ctx, instance.Manifest, instance.BuildSystemID, requirementID, output)
			if checkErr != nil {
				return checkErr
			}
			if !version.Satisfied {
				return errors.New(messages.VersionTooOld(minimum, version.Version))
			}
			return nil
		}
	}
	var runtimeEnvironment core.ToolchainSelection
	for _, requirement := range invocation.RuntimeDependencies {
		resolved, err := a.resolveAndCheckBuildCandidates(
			ctx, kernel, p, consumer, instance.Root, requirement.Executables, requirement.MinimumVersion,
			messages, runtimes, runTools, runtimeEnvironment,
			validateCandidate(requirement.ID, requirement.MinimumVersion, requirement.Version),
			allowProjectFile, projectFileErr,
		)
		if err != nil {
			return buildExecution{}, err
		}
		if requirement.PathVariable != "" {
			if resolved.Environment == nil {
				resolved.Environment = make(map[string]string)
			}
			resolved.Environment[requirement.PathVariable] = resolved.Executable
		}
		selection := resolved.selection()
		if p.remote != nil {
			runtimeEnvironment.PathPrepend = append(append([]string(nil), resolved.PathPrepend...), runtimeEnvironment.PathPrepend...)
			selection.PathPrepend = nil
		}
		runtimeEnvironment.Environment = applyToolchainSelection(runtimeEnvironment.Environment, selection)
		runtimes[requirement.ID] = resolved
	}
	execution, err := a.resolveAndCheckBuildCandidates(
		ctx, kernel, p, consumer, instance.Root, invocation.Executables, invocation.MinimumVersion,
		messages, runtimes, runTools, runtimeEnvironment,
		validateCandidate("", invocation.MinimumVersion, invocation.Version),
		allowProjectFile, projectFileErr,
	)
	if err != nil {
		return buildExecution{}, err
	}
	return execution, nil
}

// Native candidate lookup consumes Core's order and runtime bindings. Runtime
// exports and version probes are applied before the build tool itself starts.
func (a *App) resolveBuildCandidates(ctx context.Context, kernel Kernel, p *project, consumer, directory string, candidates []core.BuildExecutableCandidate, minimum string, messages i18n.BuildMessages, runtimes map[string]buildExecution, runTools map[string]core.ToolchainFixed) (buildExecution, error) {
	return a.resolveAndCheckBuildCandidates(ctx, kernel, p, consumer, directory, candidates, minimum, messages, runtimes, runTools, core.ToolchainSelection{}, nil, true, nil)
}

func (a *App) resolveAndCheckBuildCandidates(
	ctx context.Context, kernel Kernel, p *project, consumer, directory string,
	candidates []core.BuildExecutableCandidate, minimum string,
	messages i18n.BuildMessages, runtimes map[string]buildExecution,
	runTools map[string]core.ToolchainFixed,
	inherited core.ToolchainSelection, validate func(buildExecution) error,
	allowProjectFile bool, projectFileErr error,
) (buildExecution, error) {
	var lastErr error
	for _, candidate := range candidates {
		execution, terminal, resolved, err := a.resolveOneBuildCandidate(ctx, kernel, p, consumer, directory, candidate, minimum, runtimes, runTools)
		if err != nil {
			return buildExecution{}, err
		}
		if !resolved || execution.Executable == "" {
			continue
		}
		// A runtime candidate keeps the source of the runtime it named.
		if candidate.Kind != "runtime" {
			execution.Source.Kind, execution.Source.Variable = candidate.Kind, candidate.Variable
		}
		if !allowProjectFile && execution.Source.Kind == "projectFile" {
			return buildExecution{}, projectFileErr
		}
		execution.Environment = applyToolchainSelection(execution.Environment, core.ToolchainSelection{Environment: inherited.Environment})
		if len(inherited.PathPrepend) != 0 {
			execution.PathPrepend = append(append([]string(nil), execution.PathPrepend...), inherited.PathPrepend...)
		}
		if validate != nil {
			if checkErr := validate(execution); checkErr != nil {
				if terminal || ctx.Err() != nil {
					return buildExecution{}, checkErr
				}
				lastErr = checkErr
				continue
			}
		}
		return execution, nil
	}
	if lastErr != nil {
		return buildExecution{}, lastErr
	}
	return buildExecution{}, errors.New(messages.ExecutableMissing)
}

func (a *App) resolveOneBuildCandidate(ctx context.Context, kernel Kernel, p *project, consumer, directory string, candidate core.BuildExecutableCandidate, minimum string, runtimes map[string]buildExecution, runTools map[string]core.ToolchainFixed) (buildExecution, bool, bool, error) {
	if p.remote != nil && candidate.Kind != "toolchain" && candidate.Kind != "runtime" {
		return a.remoteBuildCandidate(ctx, p, candidate)
	}
	var execution buildExecution
	terminal := false
	resolved := false
	switch candidate.Kind {
	case "projectFile":
		path := filepath.Join(p.root, filepath.FromSlash(candidate.Path))
		if !buildRequiresPresent(path, candidate.Requires, p.root) {
			return buildExecution{}, false, false, nil
		}
		if info, statErr := os.Stat(path); statErr == nil && info.Mode().IsRegular() && (runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0) {
			execution.Executable = path
			resolved = true
		}
	case "environment":
		base := os.Getenv(candidate.Variable)
		if base == "" {
			return buildExecution{}, false, false, nil
		}
		path := filepath.Join(base, filepath.FromSlash(candidate.Path))
		if info, statErr := os.Stat(path); statErr == nil && info.Mode().IsRegular() {
			execution.Executable = path
			resolved = true
		}
	case "setting":
		if candidate.Path == "" {
			return buildExecution{}, false, false, nil
		}
		// An explicit setting is terminal: native lookup or version failure must not
		// silently select a different installed program.
		path, lookupErr := exec.LookPath(candidate.Path)
		if lookupErr != nil {
			return buildExecution{}, true, false, lookupErr
		}
		execution.Executable = path
		execution.PathPrepend = []string{filepath.Dir(path)}
		terminal, resolved = true, true
	case "command":
		if path, lookupErr := exec.LookPath(candidate.Command); lookupErr == nil {
			execution.Executable = path
			resolved = true
		}
	case "runtime":
		// The tool runs on one of its declared runtimes, all resolved before the tool's
		// own candidates; Core rejects a runtime that names another runtime.
		if rt, ok := runtimes[candidate.Runtime]; ok {
			execution = rt
			resolved = true
		}
	case "toolchain":
		if p.remote != nil && core.RemoteWorkspaceOf(ctx) == nil {
			return buildExecution{}, true, false, errors.New("remote toolchain resolution has no workspace attachment")
		}
		var fixed *core.ToolchainFixed
		if choice, ok := runTools[candidate.ToolchainID]; ok {
			copied := choice
			fixed = &copied
		}
		selection, selectErr := a.resolveConsumerToolchainSelection(ctx, kernel, p.root, directory, consumer, candidate.ToolchainID, minimum, fixed)
		if selectErr != nil {
			var unavailable *toolchain.UnavailableError
			if errors.As(selectErr, &unavailable) && !unavailable.Terminal {
				return buildExecution{}, false, false, nil
			}
			return buildExecution{}, true, false, selectErr
		}
		execution.Executable = selection.Executable
		execution.Environment = selection.Environment
		execution.PathPrepend = selection.PathPrepend
		execution.Source.Version, execution.Source.Layer = selection.Version, selection.Layer
		terminal = selection.Layer == "pinned"
		resolved = true
	}
	return execution, terminal, resolved, nil
}

func buildRequiresPresent(path string, required []string, root string) bool {
	for _, name := range required {
		candidate := filepath.Join(root, filepath.FromSlash(name))
		if info, err := os.Stat(candidate); err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	_, err := os.Stat(path)
	return err == nil
}

func (a *App) probeWorkspaceBuildTool(ctx context.Context, p *project, execution buildExecution, arguments []string) (string, error) {
	return probeBuildOutput(ctx, func(probeCtx context.Context) (buildCommandOutput, error) {
		return a.captureWorkspaceBuildProcess(probeCtx, p, execution, arguments, p.root, nil, false, nil)
	})
}

func probeBuildTool(ctx context.Context, executable string, arguments []string, workingDirectory string, environment map[string]string) (string, error) {
	return defaultBuildToolProbePool.run(ctx, executable, arguments, workingDirectory, environment)
}

func probeBuildOutput(ctx context.Context, capture func(context.Context) (buildCommandOutput, error)) (string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, buildToolProbeTimeout)
	defer cancel()
	output, waitErr := capture(probeCtx)
	if waitErr != nil {
		if errors.Is(probeCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return "", fmt.Errorf("version check timed out after %s: %w", buildToolProbeTimeout, waitErr)
		}
		return "", waitErr
	}
	return output.combined, nil
}

type buildModelLoadTicket struct {
	limiter *buildModelLoadLimiter
	ready   chan struct{}
	granted bool
	once    sync.Once
}

// buildModelLoadLimiter serializes excess non-static model loads in FIFO order.
// Callers enqueue synchronously on the window thread so the selected build root
// and sibling instances strictly preserve submission order regardless of
// goroutine scheduling.
type buildModelLoadLimiter struct {
	mu      sync.Mutex
	limit   int
	active  int
	waiters []*buildModelLoadTicket
}

func newBuildModelLoadLimiter(limit int) *buildModelLoadLimiter {
	if limit <= 0 {
		limit = buildModelLoadsAtOnce
	}
	return &buildModelLoadLimiter{limit: limit}
}

func (l *buildModelLoadLimiter) enqueue() *buildModelLoadTicket {
	l.mu.Lock()
	defer l.mu.Unlock()
	limit := l.limit
	if limit <= 0 {
		limit = buildModelLoadsAtOnce
	}
	if l.active < limit && len(l.waiters) == 0 {
		l.active++
		return &buildModelLoadTicket{limiter: l, granted: true}
	}
	ticket := &buildModelLoadTicket{limiter: l, ready: make(chan struct{})}
	l.waiters = append(l.waiters, ticket)
	return ticket
}

func (l *buildModelLoadLimiter) releaseLocked() {
	if len(l.waiters) > 0 {
		next := l.waiters[0]
		copy(l.waiters, l.waiters[1:])
		l.waiters[len(l.waiters)-1] = nil
		l.waiters = l.waiters[:len(l.waiters)-1]
		next.granted = true
		close(next.ready)
		return
	}
	if l.active > 0 {
		l.active--
	}
}

func (t *buildModelLoadTicket) wait(ctx context.Context) error {
	if t == nil {
		return nil
	}
	if t.ready != nil {
		select {
		case <-t.ready:
		case <-ctx.Done():
			t.release()
			return ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		t.release()
		return err
	}
	return nil
}

func (t *buildModelLoadTicket) release() {
	if t == nil {
		return
	}
	t.once.Do(func() {
		l := t.limiter
		l.mu.Lock()
		defer l.mu.Unlock()
		if t.granted {
			l.releaseLocked()
			return
		}
		if idx := slices.Index(l.waiters, t); idx >= 0 {
			copy(l.waiters[idx:], l.waiters[idx+1:])
			l.waiters[len(l.waiters)-1] = nil
			l.waiters = l.waiters[:len(l.waiters)-1]
		}
	})
}

// buildCaptureBytes bounds each text captureBuildProcess keeps of a build command's output.
const buildCaptureBytes = 4 << 20

// buildCommandOutput is what a build command printed: stdout, which holds the document of a plan
// that reads its result from stdout, and both streams in the order they arrived, whose last lines
// explain a failure.
type buildCommandOutput struct {
	stdout, combined string
}

// captureBuildProcess runs a build command to its end and keeps what it printed. log, when set,
// receives the command's log as it prints it, on the goroutines that read it: both streams, or
// stderr alone when documentOnStdout says stdout is the document the host decodes, which is no
// one's log. What a tool reports on stderr while it works, as go does while it downloads
// modules, then never lands in the document.
func captureBuildProcess(ctx context.Context, executable string, arguments []string, workingDirectory string, environment map[string]string, documentOnStdout bool, log func(string)) (buildCommandOutput, error) {
	return collectBuildOutput(documentOnStdout, log, func(output func(buildprocess.Stream, string)) (buildProcess, error) {
		return buildprocess.Start(ctx, buildprocess.Spec{
			Kind:             processledger.KindBuild,
			Executable:       executable,
			Arguments:        arguments,
			WorkingDirectory: workingDirectory,
			Environment:      environment,
		}, output)
	})
}

func collectBuildOutput(documentOnStdout bool, log func(string), start func(func(buildprocess.Stream, string)) (buildProcess, error)) (buildCommandOutput, error) {
	var stdout, combined strings.Builder
	var outputMu sync.Mutex
	process, err := start(func(stream buildprocess.Stream, text string) {
		outputMu.Lock()
		if stream == buildprocess.Stdout && stdout.Len() < buildCaptureBytes {
			stdout.WriteString(text)
		}
		if combined.Len() < buildCaptureBytes {
			combined.WriteString(text)
		}
		outputMu.Unlock()
		if log != nil && (stream == buildprocess.Stderr || !documentOnStdout) {
			log(text)
		}
	})
	if err != nil {
		return buildCommandOutput{}, &buildLaunchError{cause: err}
	}
	waitErr := process.Wait()
	outputMu.Lock()
	defer outputMu.Unlock()
	return buildCommandOutput{stdout: stdout.String(), combined: combined.String()}, waitErr
}

func buildPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	default:
		return "linux"
	}
}

func (p *project) buildPlatform() string {
	if p.remote != nil {
		return "linux"
	}
	return buildPlatform()
}

// buildTargetRunEntries returns the command Run entries Core derived for targetID, in Core's
// order. Provider runs are not among them; the Build window lists those from the declarations.
func buildTargetRunEntries(instance *buildInstance, targetID string) []core.BuildRunEntry {
	var entries []core.BuildRunEntry
	for _, entry := range instance.Model.Run {
		if entry.BuildSystem.TargetID == targetID {
			entries = append(entries, entry)
		}
	}
	return entries
}

// runBuildEntry runs one command Run entry of the selected instance, such as `go run` of a
// main package. The build tool resolves as for a task and runs the command line Core expanded
// when it decoded the model; a changed option detects the instances again, so the entry is
// never older than the options.
func (a *App) runBuildEntry(p *project, entryID string) {
	instance := p.selectedBuildInstance()
	if instance == nil {
		return
	}
	for index := range instance.Model.Run {
		entry := &instance.Model.Run[index]
		if entry.ID == entryID && entry.RunType != nil {
			id, ok, err := p.generatedRunTypeConfigurationID(*entry)
			if err != nil {
				a.backgroundFailed("run_configuration_match", err)
			}
			if ok {
				a.runConfiguration(p, id)
				return
			}
			a.operationRejected("build_run_entry", "target_missing")
			a.notifyError(a.text.Build.TargetMissing)
			return
		}
	}
	instanceID := instance.ID
	a.startRun(p, "entry:"+instanceID+"/"+entryID, func(a *App, p *project) { a.startBuildEntry(p, instanceID, entryID) })
}

// startBuildEntry runs the command Run entry entryID of the instance instanceID, which is
// selected, once no run of it runs (runBuildEntry).
func (a *App) startBuildEntry(p *project, instanceID, entryID string) {
	connection, ok := captureWorkspaceConnection(p)
	if !ok {
		return
	}
	instance := p.selectedBuildInstance()
	if instance == nil || instance.ID != instanceID {
		return
	}
	var entry *core.BuildRunEntry
	for index := range instance.Model.Run {
		if instance.Model.Run[index].ID == entryID {
			entry = &instance.Model.Run[index]
			break
		}
	}
	if entry == nil {
		a.operationRejected("build_run_entry", "target_missing")
		a.notifyError(a.text.Build.TargetMissing)
		return
	}
	plan := core.BuildPlan{
		Arguments:        append([]string(nil), entry.Arguments...),
		WorkingDirectory: entry.WorkingDirectory,
		Environment:      entry.Environment,
	}
	captured := *instance
	kernel := a.kernel
	messages := a.text.Build
	logs := a.logSink
	op := a.beginRunOperation(p, entry.Name, "", "entry:"+instanceID+"/"+entryID, restartWithInstance(instance.ID, func(a *App, p *project) {
		a.runBuildEntry(p, entryID)
	}))
	setRunGroupFromInstance(p, op.session, instance)
	a.background(p, 0, func(ctx context.Context) func(*App) {
		ctx = attachedWorkspaceContext(ctx, connection)
		bounded, cancel := context.WithTimeout(ctx, runPreparationTimeout)
		defer cancel()
		prepare, release := op.bind(bounded)
		defer release()
		if err := a.runCommandTask(ctx, prepare, p, op, kernel, captured, plan, messages, logs, false, 0); err != nil {
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		return nil
	})
}

// runBuildTarget runs one target of the selected instance through the provider's run
// declaration runID, under the project the target belongs to.
func (a *App) runBuildTarget(p *project, targetID, runID string) {
	instance := p.selectedBuildInstance()
	if instance == nil {
		return
	}
	run, ok := buildRunDeclaration(instance.System, runID)
	if !ok {
		a.operationRejected("build_run_target", "run_missing")
		a.notifyError(a.text.Build.TargetMissing)
		return
	}
	a.startBuildTarget(p, targetID, run, nil)
}

// startBuildTarget runs one target of the selected instance through run, a target the user
// chose without a run configuration: an application run sends no launch options, as older
// providers expect, and a service or task run the empty ones Core requires. debug, when set,
// prepares the service suspended for its adapter.
func (a *App) startBuildTarget(p *project, targetID string, run pluginservice.BuildRunDeclaration, debug *connectionDebug) {
	instance := p.selectedBuildInstance()
	if instance == nil {
		return
	}
	key, instanceID := targetRunKey(instance.ID, targetID, run.ID), instance.ID
	a.startRun(p, key, func(a *App, p *project) {
		if debug != nil && debug.connection != nil && !debug.connection.IsCurrent() {
			return
		}
		if selected := p.selectedBuildInstance(); selected != nil && selected.ID == instanceID {
			a.beginBuildTarget(p, key, targetID, run, debug)
		}
	})
}

// targetRunKey is the run key of target targetID of an instance run through run runID.
func targetRunKey(instanceID, targetID, runID string) string {
	return "target:" + instanceID + "/" + targetID + "/" + runID
}

// beginBuildTarget begins the run startBuildTarget asked for, once no run of key runs.
func (a *App) beginBuildTarget(p *project, key, targetID string, run pluginservice.BuildRunDeclaration, debug *connectionDebug) {
	instance := p.selectedBuildInstance()
	target, ok := buildTargetByID(instance.Model, targetID)
	if !ok {
		a.operationRejected("build_run_target", "target_missing")
		a.notifyError(a.text.Build.TargetMissing)
		return
	}
	runID := run.ID
	op := a.beginRunOperation(p, target.Name, "", key, restartWithInstance(instance.ID, func(a *App, p *project) {
		if debug != nil {
			a.debugBuildTarget(p, targetID, runID)
			return
		}
		a.runBuildTarget(p, targetID, runID)
	}))
	setRunGroupFromInstance(p, op.session, instance)
	var options *core.RunLaunchOptions
	if (run.Execution != "" && run.Execution != "application") || debug != nil {
		options = &core.RunLaunchOptions{Execution: run.Execution, RuntimeArguments: []string{}, Arguments: []string{}, Environment: map[string]string{}}
	}
	if debug != nil {
		op.debug = debug
		op.connection = debug.connection
		options.Debug = &debug.launch
	}
	a.runBuildTargetWith(p, op, instance, target.ProjectID, targetID, runID, options, nil, nil)
}

// debugBuildTarget debugs one target of the Build window's selected instance and project
// through the provider's run declaration runID: through the adapter of the run's own plugin
// when it names one, otherwise as a service the registered adapter of its type attaches to.
func (a *App) debugBuildTarget(p *project, targetID, runID string) {
	instance := p.selectedBuildInstance()
	if instance == nil {
		return
	}
	if run, ok := buildRunDeclaration(instance.System, runID); ok && run.DebugAdapter == "" && run.DebugConfigurationType != "" {
		a.debugServiceTarget(p, targetID, run)
		return
	}
	a.debugProviderTarget(p, p.build.selected, p.build.projectID, targetID, runID)
}

// debugProviderTarget prepares one target of the instance at index for debugging through the
// run declaration runID and starts the adapter that run names on the program the provider
// prepared. Unsaved documents are saved first, since the provider builds the files on disk. A
// run that declares no adapter, or a preparation already in flight, starts nothing.
func (a *App) debugProviderTarget(p *project, index int, projectID, targetID, runID string) {
	if p == nil || index < 0 || index >= len(p.build.instances) || p.debug.preparing {
		return
	}
	connection, connected := captureWorkspaceConnection(p)
	if !connected {
		return
	}
	instance := &p.build.instances[index]
	run, ok := buildRunDeclaration(instance.System, runID)
	if !ok || run.DebugAdapter == "" {
		a.operationFailed("build_debug_prepare", errors.New("the run declares no debug adapter"))
		a.notifyError(i18n.Shared(a.language(), "desktop.build.noDebugAdapter"))
		return
	}
	project, ok := buildProjectByID(instance.Model, projectID)
	if !ok {
		a.operationRejected("build_debug_target", "project_missing")
		a.notifyError(a.text.Build.ProjectMissing)
		return
	}
	target, ok := buildTargetByID(instance.Model, targetID)
	if !ok {
		a.operationRejected("build_debug_target", "target_missing")
		a.notifyError(a.text.Build.TargetMissing)
		return
	}
	captured := *instance
	if p.safeMode() {
		reference := core.RunProviderReference{PluginID: captured.PluginID, BuildSystemID: captured.BuildSystemID, Root: captured.Root}
		a.askToTrustProject(p, func() {
			if connection == nil || connection.IsCurrent() {
				a.redebugProviderTarget(p, reference, projectID, targetID, runID)
			}
		})
		return
	}
	kernel := a.kernel
	messages := a.text.Build
	// Rerun prepares the same target again, through the instance detection names the same way,
	// so it debugs the program built from the files as they are then.
	reference := core.RunProviderReference{PluginID: captured.PluginID, BuildSystemID: captured.BuildSystemID, Root: captured.Root}
	rerun := func() { a.redebugProviderTarget(p, reference, projectID, targetID, runID) }
	request := core.BuildPlanRequest{
		Root:               captured.Root,
		Options:            captured.Options,
		WorkspaceRoot:      p.root,
		Run:                runID,
		Project:            &core.BuildSelection{Name: project.Name, Path: project.Path, Properties: project.Properties},
		Target:             &core.BuildSelection{Name: target.Name, Path: target.Path, Tags: target.Tags, Properties: target.Properties},
		ProjectCodeAllowed: p.trust.allowed(),
	}
	p.debug.preparing = true
	var inputCapture buildModelInputCapture
	fail := func(err error) func(*App) {
		return func(a *App) {
			p.debug.preparing = false
			// log-exempt: 用户取消：原工作区连接已经关闭。
			if connection != nil && !connection.IsCurrent() {
				return
			}
			if errors.Is(err, errBuildModelInputsRevoked) || !inputCapture.isCurrent() {
				// log-exempt: 用户取消：共享构建模型输入已变化，中止过期的调试准备。
				return
			}
			a.operationFailed("build_debug_prepare", err)
			a.notifyError(a.launchFailureText(err))
		}
	}
	a.saveProjectDocuments(p, func(saved bool) {
		if !saved || (connection != nil && !connection.IsCurrent()) {
			p.debug.preparing = false
			return
		}
		inputCapture = p.captureBuildModelInputs(captured)
		a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
			ctx = attachedWorkspaceContext(ctx, connection)
			inputCtx, releaseInputs, releaseLeaseOnly, bindErr := bindBuildModelInputs(ctx, inputCapture)
			if bindErr != nil {
				return fail(bindErr)
			}
			defer releaseInputs()
			if err := a.addBuildToolHintWithTools(inputCtx, kernel, p, captured, messages, &request, nil); err != nil {
				return fail(err)
			}
			modelInputs, err := resolveBuildModelInputs(inputCtx, kernel, inputCapture)
			if err != nil {
				return fail(err)
			}
			request.ModelInputs = modelInputs
			plan, err := kernel.PlanBuildDebug(inputCtx, captured.Manifest, captured.BuildSystemID, request)
			if err != nil {
				return fail(err)
			}
			if plan.Provider == nil {
				return fail(errors.New(messages.CommandUnsupported))
			}
			client, err := a.buildProvider(inputCtx, kernel, p, captured)
			if err != nil {
				return fail(err)
			}
			operation, err := client.Execute(inputCtx, plan.Provider.Method, plan.Provider.Params, int(buildRequestTimeout/time.Millisecond))
			if err != nil {
				return fail(err)
			}
			detachCancel := attachBuildProviderCancel(inputCtx, a, p, client, operation)
			defer detachCancel()
			result, err := operation.Wait(inputCtx)
			if err != nil {
				return fail(err)
			}
			if !inputCapture.isCurrent() {
				return fail(errBuildModelInputsRevoked)
			}
			preparation, err := kernel.DecodeBuildDebug(inputCtx, captured.Manifest, captured.BuildSystemID, core.BuildDecodeDebugRequest{
				WorkspaceRoot: p.root,
				Root:          captured.Root,
				Run:           runID,
				Result:        result,
			})
			if err != nil {
				return fail(err)
			}
			if !inputCapture.isCurrent() {
				return fail(errBuildModelInputsRevoked)
			}
			releaseLeaseOnly()
			return func(a *App) {
				p.debug.preparing = false
				if !inputCapture.isCurrent() {
					// log-exempt: 用户取消：共享构建模型输入已变化，放弃过期的调试准备结果。
					return
				}
				a.startProviderDebug(p, captured.PluginID, preparation, rerun, connection)
			}
		})
	})
}

// redebugProviderTarget prepares a provider's target for debugging again. The instance is found
// again by its plugin, build system and root, since detection may have run since; an instance
// that is gone says so.
func (a *App) redebugProviderTarget(p *project, reference core.RunProviderReference, projectID, targetID, runID string) {
	index := p.buildInstanceIndex(reference)
	if index < 0 {
		a.operationFailed("debug_rerun", errors.New("the debugged build instance is no longer detected"))
		a.notifyError(a.text.Build.TargetMissing)
		return
	}
	a.debugProviderTarget(p, index, projectID, targetID, runID)
}

// buildRunDeclaration is the run declaration id of system.
func buildRunDeclaration(system pluginservice.BuildSystemDeclaration, id string) (pluginservice.BuildRunDeclaration, bool) {
	for _, runs := range [][]pluginservice.BuildRunDeclaration{system.Runs, system.EntrypointRuns} {
		for _, run := range runs {
			if run.ID == id {
				return run, true
			}
		}
	}
	return pluginservice.BuildRunDeclaration{}, false
}

// startProviderDebug starts the prepared program under the adapter the preparation names, which
// Core checked belongs to the same plugin. The installed adapters are read first when the Debug
// window has not read them yet. Core answers workspace-relative paths; the adapter gets them
// absolute. rerun prepares the program again for the Debug window's Rerun.
func (a *App) startProviderDebug(p *project, pluginID string, preparation core.BuildDebugPreparation, rerun func(), connection *core.RemoteWorkspaceConnection) {
	a.whenDebugAdaptersLoaded(p, func() {
		if connection != nil && !connection.IsCurrent() {
			return
		}
		for _, adapter := range p.debug.adapters {
			if adapter.PluginID != pluginID || adapter.Declaration.ID != preparation.Adapter || !adapter.Declaration.Serves("launch") {
				continue
			}
			program := filepath.Join(p.root, filepath.FromSlash(preparation.Program))
			arguments := preparation.Arguments
			if arguments == nil {
				arguments = []string{}
			}
			environment := preparation.Environment
			if environment == nil {
				environment = map[string]string{}
			}
			a.beginDebug(p, debugStart{
				adapter: adapter, request: "launch", ended: make(chan *int, 1), rerun: rerun, connection: connection,
				launchTarget: &core.DebugTargetFacts{
					Kind: "executable", Path: program, Executable: program,
					WorkingDirectory: filepath.Join(p.root, filepath.FromSlash(preparation.WorkingDirectory)),
					Arguments:        arguments, Environment: environment,
				},
			})
			return
		}
		a.operationFailed("build_debug_start", errors.New("the plugin does not install the adapter its run names"))
		a.notifyError(i18n.Shared(a.language(), "desktop.build.noDebugAdapter"))
	})
}

// runBuildTargetWith runs one target of instance through the provider's run declaration runID
// as the reserved operation op. options are the run configuration's launch choices, nil for a
// launch without any. A project or target the model no longer has ends op as failed. Command
// run declarations do not come here: Core expands them into the model's Run entries, which
// runBuildEntry runs.
func (a *App) runBuildTargetWith(p *project, op *buildOperation, instance *buildInstance, projectID, targetID, runID string, options *core.RunLaunchOptions, overrides map[string]json.RawMessage, runTools map[string]core.ToolchainFixed) {
	connection, connected := captureWorkspaceConnection(p)
	if op.connection != nil {
		connection, connected = op.connection, op.connection.IsCurrent()
	}
	if !connected {
		a.finishBuildError(p, op, &core.Error{Code: core.CodeConnectionClosed, Message: "The workspace connection changed."})
		return
	}
	project, ok := buildProjectByID(instance.Model, projectID)
	if !ok {
		a.notifyError(a.text.Build.ProjectMissing)
		a.finishBuildError(p, op, errors.New(a.text.Build.ProjectMissing))
		return
	}
	// An entrypoint run names no target: it starts launchOptions.entrypoint in the project.
	var selectedTarget *core.BuildSelection
	if targetID != "" {
		target, ok := buildTargetByID(instance.Model, targetID)
		if !ok {
			a.notifyError(a.text.Build.TargetMissing)
			a.finishBuildError(p, op, errors.New(a.text.Build.TargetMissing))
			return
		}
		selectedTarget = &core.BuildSelection{Name: target.Name, Path: target.Path, Tags: target.Tags, Properties: target.Properties}
	}
	captured := *instance
	inputCapture := p.captureBuildModelInputs(captured)
	op.setModelInputs(inputCapture.slots)
	kernel := a.kernel
	messages := a.text.Build
	logs := a.logSink
	a.background(p, 0, func(ctx context.Context) func(*App) {
		ctx = attachedWorkspaceContext(ctx, connection)
		bounded, cancel := context.WithTimeout(ctx, runPreparationTimeout)
		defer cancel()
		prepare, release := op.bind(bounded)
		defer release()
		inputCtx, releaseInputs, releaseLeaseOnly, bindErr := bindBuildModelInputs(prepare, inputCapture)
		if bindErr != nil {
			return func(a *App) { a.finishBuildError(p, op, bindErr) }
		}
		defer releaseInputs()
		modelInputs, err := resolveBuildModelInputs(inputCtx, kernel, inputCapture)
		if err != nil {
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		request := core.BuildPlanRequest{
			Root:               captured.Root,
			Options:            captured.Options,
			WorkspaceRoot:      p.root,
			Run:                runID,
			Project:            &core.BuildSelection{Name: project.Name, Path: project.Path, Properties: project.Properties},
			Target:             selectedTarget,
			LaunchOptions:      options,
			OptionOverrides:    overrides,
			ModelInputs:        modelInputs,
			ProjectCodeAllowed: p.trust.allowed(),
		}
		if err := a.addBuildToolHintWithTools(inputCtx, kernel, p, captured, messages, &request, runTools); err != nil {
			if !inputCapture.isCurrent() {
				err = errBuildModelInputsRevoked
			}
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		plan, err := kernel.PlanBuildRun(inputCtx, captured.Manifest, captured.BuildSystemID, request)
		if err != nil {
			if !inputCapture.isCurrent() {
				err = errBuildModelInputsRevoked
			}
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		if plan.Provider == nil {
			return func(a *App) { a.finishBuildError(p, op, errors.New(messages.CommandUnsupported)) }
		}
		client, err := a.buildProvider(inputCtx, kernel, p, captured)
		if err != nil {
			if !inputCapture.isCurrent() {
				err = errBuildModelInputsRevoked
			}
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		operation, err := client.Execute(inputCtx, plan.Provider.Method, plan.Provider.Params, int(buildRequestTimeout/time.Millisecond))
		if err != nil {
			if !inputCapture.isCurrent() {
				err = errBuildModelInputsRevoked
			}
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		detachCancel := attachBuildProviderCancel(inputCtx, a, p, client, operation)
		a.post(func(a *App) { a.attachRequest(p, op, client, operation, false) })
		// The provider builds before it answers; what it prints meanwhile, such as a compile
		// error, is the run's console output, which the user reads when the preparation fails.
		result, _, err := a.awaitProviderOperation(inputCtx, p, op, operation, nil)
		detachCancel()
		if err != nil {
			if !inputCapture.isCurrent() {
				err = errBuildModelInputsRevoked
			}
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		if !inputCapture.isCurrent() {
			return func(a *App) { a.finishBuildError(p, op, errBuildModelInputsRevoked) }
		}
		launch, err := kernel.DecodeBuildRun(inputCtx, captured.Manifest, captured.BuildSystemID, core.BuildDecodeRunRequest{
			WorkspaceRoot: p.root,
			Root:          captured.Root,
			Result:        result,
			LaunchOptions: options,
		})
		if err != nil {
			if !inputCapture.isCurrent() {
				err = errBuildModelInputsRevoked
			}
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		if !inputCapture.isCurrent() {
			return func(a *App) { a.finishBuildError(p, op, errBuildModelInputsRevoked) }
		}
		execution := buildExecution{Placement: launch.Placement}
		executionRoot, executionInstance := p.root, captured.Root
		resolveContext := inputCtx
		remoteProcess := connection != nil && launch.Placement != core.ProcessPlacementUI
		if op.debug != nil && connection != nil && !remoteProcess {
			return func(a *App) { a.finishBuildError(p, op, errors.New(messages.CommandUnsupported)) }
		}
		if connection != nil && !remoteProcess {
			if !connection.IsCurrent() {
				return func(a *App) {
					a.finishBuildError(p, op, &core.Error{Code: core.CodeConnectionClosed, Message: "The workspace connection changed."})
				}
			}
			runContext, cancelRun := context.WithCancel(ctx)
			defer cancelRun()
			stopDetach := connection.AfterDetach(cancelRun)
			defer stopDetach()
			stopPrepare := context.AfterFunc(runContext, release)
			defer stopPrepare()
			ctx = runContext
			resolveContext = core.WithoutRemoteWorkspace(inputCtx)
			executionRoot = buildStateDirectory(a.plugins.Root, p.root, captured)
			executionInstance = "."
			if err := os.MkdirAll(executionRoot, 0o700); err != nil {
				return func(a *App) { a.finishBuildError(p, op, err) }
			}
		}
		switch launch.Executable.Kind {
		case "command":
			var executable string
			environment := launch.Environment
			var lookupErr error
			if !remoteProcess {
				executable, environment, lookupErr = a.resolveBuildRunCommand(resolveContext, captured, launch.Executable.Value, launch.Environment, p.trust.allowed())
			} else {
				executable, lookupErr = a.kernel.ResolveRemoteExecutable(prepare, core.RemoteExecutableRequest{Kind: "program", Value: launch.Executable.Value})
				if lookupErr == nil && executable == "" {
					lookupErr = errors.New(messages.ExecutableMissing)
				}
			}
			if lookupErr != nil {
				if !inputCapture.isCurrent() {
					lookupErr = errBuildModelInputsRevoked
				}
				return func(a *App) { a.finishBuildError(p, op, lookupErr) }
			}
			execution.Executable = executable
			launch.Environment = environment
		case "toolchain":
			var fixed *core.ToolchainFixed
			if choice, ok := runTools[launch.Executable.Value]; ok {
				copied := choice
				fixed = &copied
			}
			selection, selectErr := a.resolveConsumerToolchainSelection(resolveContext, kernel, executionRoot, executionInstance, buildConsumerID(captured), launch.Executable.Value, "", fixed)
			if selectErr != nil {
				if !inputCapture.isCurrent() {
					selectErr = errBuildModelInputsRevoked
				}
				return func(a *App) { a.finishBuildError(p, op, selectErr) }
			}
			execution.Executable = selection.Executable
			execution.Environment = selection.Environment
			execution.PathPrepend = selection.PathPrepend
		default:
			return func(a *App) {
				a.finishBuildError(p, op, errors.New(messages.ToolchainGap(launch.Executable.Value)))
			}
		}
		if !inputCapture.isCurrent() {
			return func(a *App) { a.finishBuildError(p, op, errBuildModelInputsRevoked) }
		}
		if inputCtx.Err() != nil {
			return func(a *App) { a.finishBuildError(p, op, inputCtx.Err()) }
		}
		if !op.beginLaunch() {
			return func(a *App) { a.finishBuildError(p, op, errBuildModelInputsRevoked) }
		}
		releaseLeaseOnly()
		if connection != nil && !connection.IsCurrent() {
			return func(a *App) {
				a.finishBuildError(p, op, &core.Error{Code: core.CodeConnectionClosed, Message: "The workspace connection changed."})
			}
		}
		workingDirectory := filepath.Join(executionRoot, filepath.FromSlash(launch.WorkingDirectory))
		op.decoder.declare(launch.OutputEncoding)
		span := startRunProcessSpan(ctx, logs, execution.Executable)
		process, err := a.startBuildExecution(ctx, p, execution, launch.Arguments, workingDirectory, launch.Environment, func(_ buildprocess.Stream, text string) {
			a.streamBuildOutput(p, op, text)
		})
		if err != nil {
			span.finishStartError(ctx, op, err, err)
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		a.post(func(a *App) { a.attachProcess(p, op, process) })
		ended := make(chan struct{})
		if op.debug != nil {
			go a.attachServiceDebugger(ctx, p, op, *op.debug, process, ended)
		}
		err = process.Wait()
		close(ended)
		span.finishExit(ctx, op, err, err)
		return func(a *App) { a.finishBuildRun(p, op, err) }
	})
}

// attachRequest makes the accepted provider request the operation's request, so Stop cancels
// it. execution says the request is the execution itself, a task, rather than the plan of a
// run's process. A request accepted after the operation was stopped or replaced is cancelled.
func (a *App) attachRequest(p *project, op *buildOperation, client *buildprovider.Client, request *buildprovider.Operation, execution bool) {
	if op.cancelled || !p.build.owns(op) {
		a.background(p, buildStopTimeout, func(ctx context.Context) func(*App) {
			a.cancelBuildProviderRequest(ctx, p, client, request)
			return nil
		})
		return
	}
	op.provider, op.request = client, request
	if execution {
		op.ide.start()
		p.build.status = a.text.Build.Running
	}
}

func buildRequestDone(request *buildprovider.Operation) bool {
	if request == nil || request.Done() == nil {
		return false
	}
	select {
	case <-request.Done():
		return true
	default:
		return false
	}
}

// filterBuildCancelError removes benign cancel outcomes (user/project cancellation
// and already-closed sessions or finished requests) while retaining timeouts and
// unexpected failures.
func filterBuildCancelError(err error, client *buildprovider.Client, request *buildprovider.Operation) error {
	gone := client.Closed() || buildRequestDone(request)
	return filterErrorTree(err, func(leaf error) bool {
		if errors.Is(leaf, context.DeadlineExceeded) {
			return false
		}
		if errors.Is(leaf, context.Canceled) ||
			errors.Is(leaf, pluginbackend.ErrNoSession) ||
			errors.Is(leaf, buildprovider.ErrClosed) {
			return true
		}
		var coreErr *core.Error
		if errors.As(leaf, &coreErr) {
			return coreErr.Code == core.CodeConnectionClosed || (gone && coreErr.Code == core.CodeInvalidRequest)
		}
		return false
	})
}

func (a *App) cancelBuildProviderRequest(ctx context.Context, p *project, client *buildprovider.Client, request *buildprovider.Operation) {
	if err := client.Cancel(ctx, request); err != nil {
		// log-exempt: 用户取消：取消或项目关闭引发的取消结果不记为后台故障；超时与其他失败照常记录。
		// log-exempt: 预期的缺失：请求或会话已结束（ErrClosed、ErrNoSession、connection_closed 或已终态的 invalid_request）。
		if remaining := filterBuildCancelError(err, client, request); remaining != nil {
			a.backgroundFailedIn(ctx, "build_provider_cancel", p.logError(remaining))
		}
	}
}

func decodeBuildTaskResult(result json.RawMessage) (output string, exitCode *int, outputErr, exitErr error) {
	if len(result) == 0 {
		return "", nil, nil, nil
	}
	var execution struct {
		Output string `json:"output"`
	}
	if err := json.Unmarshal(result, &execution); err != nil {
		var typeErr *json.UnmarshalTypeError
		if !json.Valid(result) || (errors.As(err, &typeErr) && typeErr.Field == "") {
			return "", nil, err, nil
		}
		outputErr = err
	}
	var status struct {
		ExitCode *int `json:"exitCode"`
	}
	if err := json.Unmarshal(result, &status); err != nil {
		return execution.Output, nil, outputErr, err
	}
	return execution.Output, status.ExitCode, outputErr, nil
}

// runProviderOperation sends one provider task and forwards progress and its final output into
// the bounded window output. prepare ends also when the operation is stopped and bounds only the
// request's start; once the provider accepted it, a stop cancels it and the terminal answer
// still ends the operation, so a replacement cannot start before the provider answered.
func (a *App) runProviderOperation(ctx, prepare context.Context, p *project, op *buildOperation, kernel Kernel, instance buildInstance, startGen uint64, client *buildprovider.Client, plan core.BuildPlan) {
	a.runProviderOperationWithInputs(ctx, prepare, p, op, kernel, instance, startGen, client, plan, buildModelInputCapture{})
}

func (a *App) runProviderOperationWithInputs(ctx, prepare context.Context, p *project, op *buildOperation, kernel Kernel, instance buildInstance, startGen uint64, client *buildprovider.Client, plan core.BuildPlan, inputCapture buildModelInputCapture) {
	operation, err := client.Execute(prepare, plan.Provider.Method, plan.Provider.Params, int(buildRequestTimeout/time.Millisecond))
	if err != nil {
		if !inputCapture.isCurrent() {
			err = errBuildModelInputsRevoked
		}
		a.post(func(a *App) { a.finishBuildError(p, op, err) })
		return
	}
	detachCancel := attachBuildProviderCancel(prepare, a, p, client, operation)
	a.post(func(a *App) { a.attachRequest(p, op, client, operation, true) })
	var diagOut buildDiagnosticOutput
	result, sawProgress, err := a.awaitProviderOperation(prepare, p, op, operation, func(text string) {
		diagOut.append(buildprocess.Stdout, text)
	})
	detachCancel()
	if err != nil {
		if !inputCapture.isCurrent() {
			err = errBuildModelInputsRevoked
		}
		a.post(func(a *App) { a.finishBuildError(p, op, err) })
		return
	}
	if !inputCapture.isCurrent() {
		a.post(func(a *App) { a.finishBuildError(p, op, errBuildModelInputsRevoked) })
		return
	}
	output, exitCode, outputErr, exitErr := decodeBuildTaskResult(result)
	if outputErr != nil {
		a.backgroundFailedIn(ctx, "build_diagnostics_decode", p.logError(outputErr))
	}
	if exitErr != nil {
		a.backgroundFailedIn(ctx, "build_task_result_decode", p.logError(exitErr))
	}
	if !sawProgress && output != "" {
		a.streamBuildOutput(p, op, output)
	}
	diagText := diagOut.text()
	if output != "" {
		// Core contract: result.output holds the complete bounded diagnostic text,
		// so prefer it over progress chunks that may have been dropped under backpressure.
		var finalOut buildDiagnosticOutput
		finalOut.append(buildprocess.Stdout, output)
		diagText = finalOut.text()
	}
	decoded, applyDiag := a.decodeBuildDiagnostics(ctx, prepare, p, op, kernel, instance, diagText)
	if !inputCapture.isCurrent() {
		a.post(func(a *App) { a.finishBuildError(p, op, errBuildModelInputsRevoked) })
		return
	}
	a.post(func(a *App) {
		if !inputCapture.isCurrent() {
			a.finishBuildError(p, op, errBuildModelInputsRevoked)
			return
		}
		if applyDiag {
			a.applyBuildDiagnostics(p, op, startGen, instance, decoded)
		}
		a.finishBuildTaskWithExitCode(p, op, exitCode)
	})
}

// awaitProviderOperation waits for the provider's answer to operation and meanwhile shows its
// progress as op's: output in op's console, messages as the window's status. sawOutput says
// whether any progress carried output. It runs off the window thread.
func (a *App) awaitProviderOperation(ctx context.Context, p *project, op *buildOperation, operation *buildprovider.Operation, onOutput func(string)) (result json.RawMessage, sawOutput bool, err error) {
	for {
		select {
		case progress, ok := <-operation.Progress():
			if !ok {
				result, err = operation.Wait(ctx)
				return result, sawOutput, err
			}
			if progress.Output != "" {
				sawOutput = true
				if onOutput != nil {
					onOutput(progress.Output)
				}
				a.streamBuildOutput(p, op, progress.Output)
			}
			if progress.Message != "" {
				a.post(func(a *App) {
					if p.build.owns(op) && !op.cancelled {
						a.setOperationStatus(p, op, progress.Message)
					}
				})
			}
		case <-ctx.Done():
			return nil, sawOutput, ctx.Err()
		}
	}
}

// endBuildOperation clears op as the window's operation, records how it ended in its session and
// settles its IDE state; status is the window's last line about it. It reports false when op is
// no longer the window's operation: a closed project or a plugin change already detached and
// settled it, and its late terminal event changes nothing.
func (a *App) endBuildOperation(p *project, op *buildOperation, state string, exitCode *int, failure, status string) bool {
	if a.project != p || !p.build.owns(op) {
		return false
	}
	p.build.release(op)
	a.setOperationStatus(p, op, status)
	a.endBuildSession(op, state, status)
	op.ide.settle(state, exitCode, op.session.output.sequence, failure)
	if done := op.onComplete; done != nil {
		op.onComplete = nil
		done(a, p, state, exitCode, status)
	}
	if then := op.then; then != nil {
		op.then = nil
		then(a, p)
	}
	return true
}

// endBuildSession records in op's session that the execution ended in state, the IDE API's
// "completed", "failed" or "cancelled", with status as its summary.
func (a *App) endBuildSession(op *buildOperation, state, status string) {
	session := op.session
	if session == nil || !session.running {
		return
	}
	stopRunSampling(session)
	stopRunPortSampling(session)
	session.output.seal()
	session.running, session.operation, session.ended, session.summary = false, nil, a.now(), status
	switch state {
	case "completed":
		session.outcome = runSucceeded
	case "cancelled":
		session.outcome = runStopped
	default:
		session.outcome = runFailed
	}
}

// finishBuildTask ends a provider task with its result. A stopped task is cancelled whatever
// the provider answered; a result without an exit code completes with a null one.
func (a *App) finishBuildTask(p *project, op *buildOperation, result json.RawMessage) {
	var execution struct {
		ExitCode *int `json:"exitCode"`
	}
	if len(result) > 0 {
		if err := json.Unmarshal(result, &execution); err != nil {
			a.backgroundFailed("build_task_result_decode", p.logError(err))
		}
	}
	a.finishBuildTaskWithExitCode(p, op, execution.ExitCode)
}

func (a *App) finishBuildTaskWithExitCode(p *project, op *buildOperation, code *int) {
	switch {
	case op.cancelled:
		a.endBuildOperation(p, op, "cancelled", code, "", a.text.Build.Cancelled)
	case code != nil && *code != 0:
		a.endBuildOperation(p, op, "failed", code, "", a.text.Build.Exited(*code))
	default:
		a.endBuildOperation(p, op, "completed", code, "", a.text.Build.Succeeded)
	}
}

// finishBuildRun ends a host process with how it exited: a non-zero exit fails with its code,
// and a process that could not be waited for or ended on a signal fails without one. A process
// that exited is summarized with its exit code, as a run a plugin reports is, not as a build.
func (a *App) finishBuildRun(p *project, op *buildOperation, err error) {
	a.endServiceDebugSession(p, op)
	// A local process's *exec.ExitError and a host process's remoteRunExit both carry the code.
	var exit interface{ ExitCode() int }
	switch {
	case op.cancelled:
		a.endBuildOperation(p, op, "cancelled", nil, "", a.text.Build.Cancelled)
	case errors.As(err, &exit) && exit.ExitCode() > 0:
		code := exit.ExitCode()
		a.endBuildOperation(p, op, "failed", &code, "", a.text.Run.Exited(code))
	case err != nil:
		a.endBuildOperation(p, op, "failed", nil, "", a.text.Build.ProcessFailed(err.Error()))
	default:
		code := 0
		a.endBuildOperation(p, op, "completed", &code, "", a.text.Run.Exited(code))
	}
}

// finishBuildError ends op with err. A stopped operation is cancelled; an execution that failed
// before it launched keeps err as the reason its start failed.
func (a *App) finishBuildError(p *project, op *buildOperation, err error) {
	if err == nil {
		return
	}
	if op.cancelled || errors.Is(err, context.Canceled) || errors.Is(err, errBuildModelInputsRevoked) {
		a.endBuildOperation(p, op, "cancelled", nil, "", a.text.Build.Cancelled)
		return
	}
	message := a.launchFailureText(err)
	failure := ""
	if op.ide != nil && op.ide.State == "preparing" {
		failure = message
	}
	if a.endBuildOperation(p, op, "failed", nil, failure, message) {
		// A remote workspace's reason may name the host or a host path, which the log does not keep.
		a.operationFailed("build", p.logError(err))
	}
}

// stopBuildOperation stops the execution a control without a tab of its own acts on: the Build
// window's operation, else the newest run (buildState.latest).
func (a *App) stopBuildOperation(p *project) {
	if p == nil {
		return
	}
	a.stopOperation(p, p.build.latest())
}

// stopOperation stops one execution: its preparation ends, its process is asked to stop and the
// provider is asked to cancel its request. Stopping an execution that is already stopping kills
// its process at once instead of waiting out the stop time. The terminal event still clears the
// operation, so a replacement cannot start until the execution really ended.
func (a *App) stopOperation(p *project, operation *buildOperation) {
	if p == nil || !p.build.owns(operation) {
		return
	}
	if operation.cancelled {
		operation.stop()
		return
	}
	operation.stop()
	operation.ide.stopping()
	a.setOperationStatus(p, operation, a.text.Build.Stopping)
	if operation.provider != nil && operation.request != nil {
		client, request := operation.provider, operation.request
		a.background(p, buildStopTimeout, func(ctx context.Context) func(*App) {
			a.cancelBuildProviderRequest(ctx, p, client, request)
			return nil
		})
	}
}

// stopBuild cancels the current operation and stops every provider this project started, for a
// project that closes.
func (a *App) stopBuild(p *project) {
	a.cancelBuildMarkerRefresh(p, false)
	a.cancelBuildBackendActivation(p)
	a.detachBuildMarkerWatch(p)
	a.stopBuildSessions(p, true)
}

// stopBuildSessions cancels every execution and stops the sessions the project holds on a
// background task with a bounded wait. The sessions are detached from the project first, so the
// task closes exactly them whatever the project starts next; with closing set the project starts no
// session again.
func (a *App) stopBuildSessions(p *project, closing bool) {
	if p == nil {
		return
	}
	operations := slices.Clone(p.build.running)
	if p.build.operation != nil {
		operations = append(operations, p.build.operation)
	}
	p.build.operation, p.build.running = nil, nil
	for _, operation := range operations {
		// Its terminal event finds the operation detached, so it settles here; a run waiting to
		// replace it is dropped with it.
		operation.then = nil
		operation.stop()
		a.endBuildSession(operation, "cancelled", a.text.Build.Cancelled)
		operation.ide.settle("cancelled", nil, operation.session.output.sequence, "")
		if done := operation.onComplete; done != nil {
			operation.onComplete = nil
			done(a, p, "cancelled", nil, a.text.Build.Cancelled)
		}
	}
	for _, client := range p.buildSessions.detach(closing) {
		a.closingBuildProviders.add(p.ctx, client)
	}
	clients := a.closingBuildProviders.snapshot(func(_ *buildprovider.Client, owner context.Context) bool {
		return owner == p.ctx
	})
	origin := a.operationContext(context.Background())
	a.tasks.running.Add(1)
	go func() {
		defer a.tasks.running.Done()
		ctx, cancel := context.WithTimeout(origin, buildStopTimeout)
		defer cancel()
		for _, operation := range operations {
			if operation.request != nil && operation.provider != nil {
				// log-exempt: teardown：a provider that cannot cancel is closed right after.
				_ = operation.provider.Cancel(ctx, operation.request)
			}
		}
		for _, client := range clients {
			if err := a.closingBuildProviders.close(ctx, client); err != nil {
				a.backgroundFailedIn(ctx, "build_provider_stop", err)
			}
		}
	}()
}

// invalidateBuild drops a project's detected models and provider sessions after
// an install, enablement or uninstall changed the build plugins.
func (a *App) invalidateBuild(p *project) {
	if p == nil {
		return
	}
	a.cancelBuildMarkerRefresh(p, false)
	a.cancelBuildBackendActivation(p)
	a.detachBuildMarkerWatch(p)
	a.stopTestsForProject(p)
	a.stopBuildSessions(p, false)
	p.revokeAllBuildTests()
	// The Run window's sessions are what ran, not the models, so they stay.
	// generation and async sequence counters keep rising so any in-flight
	// detection, refresh, probe, or activation invalidated here cannot land
	// stale state or clear a newer cancellation handle afterward.
	modelInputSeq := p.build.modelInputSeq
	var revokeCancels []context.CancelFunc
	if p.build.modelInputsTracker != nil {
		if seq := p.build.modelInputsTracker.currentSeq(); seq > modelInputSeq {
			modelInputSeq = seq
		}
		revokeCancels = append(revokeCancels, p.build.modelInputsTracker.revokeAll()...)
	}
	for i := range p.build.instances {
		if p.build.instances[i].modelCancel != nil {
			revokeCancels = append(revokeCancels, p.build.instances[i].modelCancel)
			p.build.instances[i].modelCancel = nil
		}
	}
	invokeCancels(revokeCancels)
	modelInputSeq++
	runs, view, sessions := p.build.runs, p.build.view, p.build.sessions
	modelLoadLimiter := p.build.modelLoadLimiter
	generation := p.build.generation + 1
	activationSeq := p.build.backendActivationSeq + 1
	refreshSeq := p.build.markerRefreshSeq + 1
	probeSeq := p.build.markerProbeSeq + 1
	modelLoadSeq := p.build.modelLoadSeq + 1
	testOutcomesRev := p.build.testOutcomesRev + 1
	optionsRevision := p.build.optionsRevision + 1
	p.build = buildState{
		runs:                 runs,
		view:                 view,
		sessions:             sessions,
		generation:           generation,
		modelInputSeq:        modelInputSeq,
		modelInputsTracker:   newModelInputRevisionTracker(modelInputSeq),
		backendActivationSeq: activationSeq,
		markerRefreshSeq:     refreshSeq,
		markerProbeSeq:       probeSeq,
		modelLoadSeq:         modelLoadSeq,
		modelLoadLimiter:     modelLoadLimiter,
		testOutcomesRev:      testOutcomesRev,
		optionsRevision:      optionsRevision,
	}
	p.tree.clearModuleRoots()
	a.publishBuildNativeConfigs(p)
	if a.project == p {
		a.clearAllBuildDiagnostics()
	}
}

// streamBuildOutput decodes text op wrote, on the goroutine that read it, and posts the decoded
// lines to the window thread. It never runs on the window thread.
func (a *App) streamBuildOutput(p *project, op *buildOperation, text string) {
	if text == "" {
		return
	}
	op.decoder.deliver(text, func(chunk outputChunk, failure error) {
		a.post(func(a *App) {
			a.reportOutputStyleFailure(failure)
			a.applyBuildOutput(p, op, chunk)
		})
	})
}

// writeBuildOutputNow adds text to op's console on the window thread at once, for a line the
// window writes right before it ends op: a posted line would arrive after op ended and be dropped.
func (a *App) writeBuildOutputNow(p *project, op *buildOperation, text string) {
	if text == "" {
		return
	}
	op.decoder.deliver(text, func(chunk outputChunk, failure error) {
		a.reportOutputStyleFailure(failure)
		a.applyBuildOutput(p, op, chunk)
	})
}

// applyBuildOutput adds decoded output to op's console. Output of an operation the window no
// longer runs is dropped, so it never lands in a later execution's console.
func (a *App) applyBuildOutput(p *project, op *buildOperation, chunk outputChunk) {
	if p == nil || a.project != p || !p.build.owns(op) {
		return
	}
	op.session.output.apply(chunk)
}

func buildProjectByID(model core.BuildModel, id string) (core.BuildProject, bool) {
	for _, project := range model.Projects {
		if project.ID == id {
			return project, true
		}
	}
	return core.BuildProject{}, false
}

func buildTargetByID(model core.BuildModel, id string) (core.BuildTarget, bool) {
	for _, target := range model.Targets {
		if target.ID == id {
			return target, true
		}
	}
	return core.BuildTarget{}, false
}

func buildTaskByID(instance *buildInstance, id string) (*pluginservice.BuildTaskDeclaration, *core.BuildTask) {
	for index := range instance.System.Tasks {
		task := &instance.System.Tasks[index]
		if task.ID == id && !task.FromModel {
			return task, nil
		}
	}
	for index := range instance.Model.Tasks {
		task := &instance.Model.Tasks[index]
		if task.ID == id {
			return nil, task
		}
	}
	return nil, nil
}
