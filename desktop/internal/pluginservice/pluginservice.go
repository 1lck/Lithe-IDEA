// Package pluginservice assembles the plugin stack the workbench uses.
//
// Every other plugin package is deliberately narrow and free of the others:
// pluginpkg extracts, plugintrust approves, pluginhost verifies, plugininstall
// orchestrates and pluginbackend runs. This package is the single place that
// knows how they fit together, so the workbench never has to.
//
// It is also where Core's own review type is adapted to the shape the trust rules
// use. That adapter is the only reason this package imports the Core bridge.
package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginsettings"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/1lck/Lithe-IDEA/desktop/internal/processledger"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

// ErrAssembly reports a stack that cannot be built.
var ErrAssembly = errors.New("plugin service cannot be assembled")

// Kernel is the Core client surface the plugin stack needs. *core.Client
// satisfies it.
type Kernel interface {
	PlanPluginSettingsAction(context.Context, core.PluginSettingsActionRequest) (core.PluginSettingsActionPlan, error)
	ReadPluginFile(context.Context, core.PluginFileRequest) (json.RawMessage, error)
	PluginWatchChanges(context.Context, core.PluginWatchChangesRequest) (json.RawMessage, error)
	ReadWorkspaceConfiguration(context.Context, string, int64) (*string, error)
	pluginhost.ManifestValidator
	pluginbackend.Kernel
	ResolveNativeExecution(context.Context, core.NativeExecutionRequest) (core.NativeExecution, error)
	NativeExecutionOptions(context.Context, core.NativeExecutionOptionsRequest) (core.NativeExecutionOptions, error)
	InvokeNativeViewFunction(ctx context.Context, session, operation, plugin, function string, params, workspaceContext json.RawMessage) (string, error)
	pluginsettings.Kernel
	ReadInstalledPluginSettingsState(context.Context, json.RawMessage, string, string) (core.PluginSettingsState, error)
	ApplyPluginViewResult(ctx context.Context, manifest json.RawMessage, surface core.PluginViewSurface, view, result json.RawMessage) (json.RawMessage, bool, error)
	SelectInstalledPluginVersions(context.Context, []core.InstalledPluginFact, bool) (core.InstalledPluginSelection, error)
	pluginmanager.Kernel
	ExpandPluginWorkspaceConfiguration(context.Context, json.RawMessage, string, map[string]json.RawMessage, map[string]json.RawMessage) (json.RawMessage, error)
	UpdatePluginWorkspaceConfiguration(context.Context, string, json.RawMessage) (bool, error)
	ReviewMarketplaceInstall(ctx context.Context, manifest json.RawMessage, expectedID, expectedVersion string, approvedPrograms []json.RawMessage, hostCapabilities map[string][]int) (core.MarketplaceReview, error)
	DecodePluginGrammar(ctx context.Context, manifest json.RawMessage, languageID, source string) (core.PluginEditorLanguage, error)
	SyncPluginDocument(ctx context.Context, request core.PluginDocumentSyncRequest) (core.PluginDocumentSync, error)
	SavePluginDocument(ctx context.Context, session, uri, text string) (sent bool, err error)
	ClosePluginDocument(ctx context.Context, session, uri string) error
	NotifyPluginWorkspaceFilesChanged(ctx context.Context, session string, changes []core.PluginWorkspaceFileChange) error
	ConfigureFunctionRelay(ctx context.Context, plugins []core.RelayPlugin, contexts []core.RelayContext) error
	DecodeRunStart(ctx context.Context, manifest json.RawMessage, workspaceRoot, temporaryDirectory string, params json.RawMessage) (core.RunStart, error)
	DecodeDebugBackendConfiguration(ctx context.Context, manifest json.RawMessage, params json.RawMessage) (core.DebugBackendStart, error)
	DecodeOutputLinkResolution(ctx context.Context, reply json.RawMessage) (*core.OutputLocation, error)
	DecodePluginLanguageServerLaunch(ctx context.Context, manifest json.RawMessage, languageID string, directories core.PluginBackendDirectories, answer json.RawMessage) (core.PluginBackendPlan, error)
	PlanLanguageServerStateRetention(ctx context.Context, request core.LanguageServerStateRetentionRequest) ([]string, error)
	RecordPluginOperation(ctx context.Context, operation core.PluginOperation) error
}

// Service is the assembled plugin stack.
type Service struct {
	toolchainProviders *toolchain.ProviderClient
	toolchainKernel    toolchainProviderKernel
	keymapKernel       keymapImportKernel
	keymapSnapshots    *keymapSnapshotStore
	// ToolchainIssue records discovery failures that left declared fallback sources usable.
	ToolchainIssue func(context.Context, error)
	// BuildConfigurationIssue records native failures opening or rebinding configuration watches.
	BuildConfigurationIssue func(context.Context, error)
	// WorkspaceWatchIssue records native failures establishing or maintaining a workspace stream.
	WorkspaceWatchIssue func(context.Context, error)
	// providers2 holds the editor provider registrations of the window (hostproviders.go).
	providers2 *editorProviderBindings
	// actions holds the editor action registrations of the window (hostactions.go).
	actions *editorActionBindings
	// searchProviders holds custom Search Everywhere provider registrations (hostsearch.go).
	searchProviders *searchProviderBindings
	// runtimeLang is the latest UI language tag supplied by the workbench for UI contribution
	// localization and backend startup.
	runtimeLang atomic.Pointer[string]
	// OnSearchProvidersChanged notifies the workbench when providers are added or removed for root.
	OnSearchProvidersChanged func(root string)
	// ledger records the run processes this app started, so the next start can end leftovers.
	ledger *processledger.Ledger
	// startupLeftovers are the processes an earlier run left behind that are not settled yet.
	// startupLeftoversErr keeps any failure reading leftovers during Open until the caller logs it.
	// leftoversMu guards both, since settling runs off the window thread.
	leftoversMu         sync.Mutex
	startupLeftovers    []processledger.Record
	startupLeftoversErr error
	// Root is the directory installed packages live in.
	Root           string
	normalizedRoot string
	// Manager owns the installed set, uninstall and enablement.
	Manager *pluginmanager.Manager
	// Installer prepares and commits an installation.
	Installer    *plugininstall.Service
	distribution distribution
	// Backend starts and stops plugin backends and answers their host requests.
	Backend *pluginbackend.Runner
	// Commands records the commands the host installed through plugins' command
	// installers, below the plugin root's state directory; Backend's
	// system-command launches look there after PATH.
	Commands *pluginhost.CommandStore
	// Settings reads actual plugin-owned preference layers from native storage.
	Settings *pluginsettings.Store
	// HostServices is the registry a backend's grants are narrowed against.
	HostServices *pluginhost.Services
	// Credentials is the platform secret store behind credentials/*.
	Credentials *credentials.Store
	// Host starts plugin backends on demand and calls their functions.
	Host *BackendHost
	// Contexts holds the workspace contexts plugin backends see.
	Contexts *WorkspaceContexts
	// ContextIssue records a failed relay refresh or workspace notification.
	ContextIssue func(context.Context, error)
	// BackendIssue records a plugin backend event-loop failure other than a host-initiated stop.
	// Production always wires the owning log boundary before starting any backend.
	BackendIssue func(context.Context, error)
	// contextsNotifyMu serializes relay refresh and didChangeContexts delivery
	// with backend activation, and guards both revision trackers.
	contextsNotifyMu        sync.Mutex
	contextsNotified        map[string]workspaceNotificationRevision
	contextsRefreshRevision uint64
	// relayMu orders the replacements of Core's relay view. It is apart from contextsNotifyMu,
	// which a slow backend can hold while a reload has languages to publish.
	relayMu sync.Mutex
	// workbench is the window the document, editor, window and terminal services drive.
	workbench Workbench
	messages  *messageLimiter
	// terminalHost and terminals serve the plugin terminal methods; both are nil
	// when the window cannot start terminals.
	terminalHost TerminalHost
	terminals    *terminalRegistry
	// virtualHost and providers serve content providers; nil without a window.
	virtualHost VirtualDocumentHost
	providers   *contentProviders
	// resources are the subscriptions, providers and terminals backends hold.
	resources       *hostResources
	settingsWatches *settingsWatchRegistry
	workflow        *workflowResources
	viewRefresh     viewRefreshRegistry
	// Test result pages live only while the originating backend handles completion.
	testPages          sync.Map
	testSequence       atomic.Uint64
	workspaceWatchesMu sync.Mutex
	workspaceWatches   map[*remoteWorkspaceWatch]struct{}
	// Runs owns the processes backends start through run/start.
	Runs *Runs
	// Tools resolves a tool a plugin requires for tools/resolve; every request is
	// plugin.host.toolUnresolved while it is nil.
	Tools PluginToolResolver
	// LanguageTool resolves an optional installation for a backend-resolved
	// language server. A nil installation means the tool is unavailable.
	LanguageTool func(context.Context, string, string) (*core.ToolchainSelection, error)
	// RuntimeIssue records a damaged cache being repaired or a native cleanup failure.
	// Production always wires the owning log boundary before preparing any runtime.
	RuntimeIssue func(context.Context, error)
	// RuntimeDownloader is the application's HTTPS transport for pinned dependency archives.
	RuntimeDownloader *marketplace.ArchiveDownloader
	// runtimeBlocked closes preparation admission after disable/uninstall. The
	// cross-window runtimePreparationCoordinator guards it and active preparations.
	runtimeBlocked map[string]bool
	// LogDirectory gives the ${logDir} of a process started for a plugin: the current log
	// session's plugins/<id>/files directory, created by the window's log store. An empty
	// answer, or a nil LogDirectory, means there is no local log store; the process then gets
	// no logDirectory and a launch that names ${logDir} is refused, as the contract says.
	LogDirectory func(ctx context.Context, pluginID string) string
	// RecordFailed reports that Core refused or could not queue the result of a declarative
	// contribution the host ran. A nil RecordFailed drops the error: the result is diagnostics,
	// and the attempt it describes already went its own way.
	RecordFailed func(ctx context.Context, err error)
	// ToolchainBackgroundFailed reports a failed toolchain lookup when discovery can continue.
	ToolchainBackgroundFailed func(ctx context.Context, operation string, err error)
	// LedgerFailed reports a failure reading, recording or forgetting process-ledger entries.
	// Production always wires the owning log boundary before starting runs.
	LedgerFailed func(ctx context.Context, err error)
	// RunCleanupFailed reports a failure removing a run's temporary directory.
	// Production always wires the owning log boundary before starting runs.
	RunCleanupFailed func(ctx context.Context, err error)
	// TempCleanupFailed reports a failure removing a backend-resolved language server's
	// temporary directory. Production always wires the owning log boundary.
	TempCleanupFailed func(ctx context.Context, err error)
	// removeTempDir overrides temporary-directory deletion in package tests.
	removeTempDir func(string) error
	// StateRetentionFailed reports a failure refreshing, planning, or removing
	// per-workspace language server state directories. Production always wires
	// the owning log boundary.
	StateRetentionFailed func(ctx context.Context, err error)
	// now overrides the wall clock for deterministic retention tests.
	now func() time.Time
	// kernel reads what only Core can validate, such as a plugin's grammar.
	kernel Kernel
	// nativeIsolable is nativeplugin.IsolableSurfaces unless a test needs a host that can do less.
	nativeIsolable []string
	preferences    *store.Store
	// lsMu guards the running plugin-owned language servers backends reach.
	lsMu          sync.Mutex
	lsSessions    map[languageKey]*LanguageSession
	lsGenerations map[languageKey]uint64
	// A replacement owns the route. Its predecessor still owns its files
	// until Core confirms destruction, even if a previous stop failed.
	lsOwned map[*LanguageSession]struct{}
}

// ActivatePendingUpdates moves fully approved packages into the installed inventory at startup.
func (s *Service) ActivatePendingUpdates(ctx context.Context) error {
	return s.Installer.ActivatePending(ctx, s.Root, s.BeginRuntimeInstallation, s.prepareNativeUpdate, func(ctx context.Context, id string) (string, error) {
		entries, err := s.CurrentInstalled(ctx)
		if err != nil {
			return "", err
		}
		for _, entry := range entries {
			if entry.Installed.ID == id && entry.Enabled {
				return entry.Installed.Version, nil
			}
		}
		return "", nil
	})
}

// Open assembles the stack over one plugin root and one set of preferences.
func Open(kernel Kernel, preferences *store.Store, root string) (*Service, error) {
	return open(kernel, preferences, root, true)
}

// OpenAnother assembles the stack of another workbench of the same process, over the root and
// preferences the first one opened. It leaves out what only the first may do at start-up: the sweep
// of interrupted installs, which would remove an install the first is running, and the leftover
// processes, which here would be the first's own runs.
func OpenAnother(kernel Kernel, preferences *store.Store, root string) (*Service, error) {
	return open(kernel, preferences, root, false)
}

func open(kernel Kernel, preferences *store.Store, root string, first bool) (*Service, error) {
	if kernel == nil {
		return nil, fmt.Errorf("%w: no kernel", ErrAssembly)
	}
	if preferences == nil {
		return nil, fmt.Errorf("%w: no preferences", ErrAssembly)
	}
	if root == "" || !filepath.IsAbs(root) {
		return nil, fmt.Errorf("%w: the plugin root must be an absolute path", ErrAssembly)
	}
	approvals := plugintrust.New(preferences)
	state := pluginstate.New(preferences)
	hostServices := pluginhost.NewServices()
	// Sweep collects interrupted installations when no other process is using
	// the scratch directories for an installation or removal.
	if first {
		if err := pluginpkg.Sweep(root); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrAssembly, err)
		}
	}
	// The processes an earlier run left behind are only read here: the window's start-up sweep has
	// Core decide each (end it, or ask the user) and settles them through SettleStartupLeftovers.
	// Until then they stay recorded, so a start that ends before the sweep finds them again.
	ledger := processledger.Open(preferences.Dir())
	var leftovers []processledger.Record
	var leftoversErr error
	if first {
		leftovers, leftoversErr = ledger.Leftovers()
	}
	service := &Service{
		startupLeftovers:    leftovers,
		startupLeftoversErr: leftoversErr,
		Root:                root,
		distribution:        packagedDistribution,
		normalizedRoot:      NormalizeRoot(root),
		Manager:             pluginmanager.New(kernel, root, approvals, state),
		Installer:           plugininstall.New(kernel, NewReviewer(kernel), approvals, pluginhost.Declared()),
		Backend:             pluginbackend.New(kernel, hostServices),
		Commands:            &pluginhost.CommandStore{State: filepath.Join(root, pluginpkg.StateDirectory)},
		Settings:            pluginsettings.New(kernel, preferences.Dir()),
		HostServices:        hostServices,
		Credentials:         credentials.Default(),
		kernel:              kernel,
		nativeIsolable:      nativeplugin.IsolableSurfaces(),
		preferences:         preferences,
		resources:           newHostResources(),
		settingsWatches:     newSettingsWatchRegistry(),
		workspaceWatches:    make(map[*remoteWorkspaceWatch]struct{}),
		ledger:              ledger,
		messages:            newMessageLimiter(),
		keymapSnapshots:     newKeymapSnapshotStore(),
		RuntimeDownloader:   marketplace.NewArchiveDownloader(nil),
	}
	if kmKernel, ok := kernel.(keymapImportKernel); ok {
		service.keymapKernel = kmKernel
	}
	service.Backend.SetCommandStore(service.Commands)
	service.Host = newBackendHost(service)
	if providerKernel, ok := kernel.(toolchainProviderKernel); ok {
		service.toolchainKernel = providerKernel
		service.toolchainProviders = &toolchain.ProviderClient{
			Request:      service.queryToolchain,
			FailureReply: providerKernel.ToolchainFailureReply,
			Decode:       providerKernel.DecodeToolchainReply,
			Failed: func(ctx context.Context, err error) {
				if service.ToolchainIssue != nil {
					service.ToolchainIssue(ctx, err)
				}
			},
		}
	}
	service.Runs = newRuns(service)
	service.Contexts = newWorkspaceContexts(filepath.Join(root, pluginpkg.StateDirectory))
	service.Contexts.SetObserver(service.contextsChanged)
	service.Contexts.SetClosedObserver(service.resources.releaseContext)
	if err := service.registerHostServices(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrAssembly, err)
	}
	return service, nil
}

// Capabilities reports the contract capabilities the installer validates against.
func (s *Service) Capabilities() pluginhost.Capabilities {
	return pluginhost.Declared()
}

// Reviewer adapts Core's install review to the shape plugintrust and
// plugininstall use.
type Reviewer struct {
	kernel Kernel
}

// NewReviewer returns a reviewer backed by Core.
func NewReviewer(kernel Kernel) *Reviewer {
	return &Reviewer{kernel: kernel}
}

// ReviewPluginInstall asks Core to validate the package and enumerate its
// programs.
//
// The capabilities passed to Core are the ones this client actually implements,
// so a package that needs an unwired capability is refused here rather than at
// first use.
func (r *Reviewer) ReviewPluginInstall(ctx context.Context, manifest json.RawMessage, expectedID, expectedVersion string, approvedPrograms []json.RawMessage) (plugintrust.Review, error) {
	if r == nil || r.kernel == nil {
		return plugintrust.Review{}, fmt.Errorf("%w: no kernel", ErrAssembly)
	}
	review, err := r.kernel.ReviewMarketplaceInstall(ctx, manifest, expectedID, expectedVersion, approvedPrograms, pluginhost.Declared().Clone())
	if err != nil {
		return plugintrust.Review{}, err
	}
	return plugintrust.Review{
		Permissions: append([]string(nil), review.Permissions...),
		Programs:    cloneRaw(review.Programs),
		NewPrograms: cloneRaw(review.NewPrograms),
	}, nil
}

func cloneRaw(values []json.RawMessage) []json.RawMessage {
	if len(values) == 0 {
		return nil
	}
	cloned := make([]json.RawMessage, len(values))
	for i, value := range values {
		cloned[i] = append(json.RawMessage(nil), value...)
	}
	return cloned
}
