// Package workbench is the window of the Lithe desktop client: the start screen and the
// workbench of an open project, painted with Viva. The settings and the logs open in windows
// of their own (packages settingswindow and logwindow).
//
// The package keeps the state of the window and turns user gestures into kernel calls.
// It decides nothing the kernel decides: the order of recent projects, the arrangement
// of the rearrangeable buttons and what Git reports all come from the kernel (package
// core), and the window only remembers the answers and paints them. The tool windows are
// still empty shells; their contents come with the features that fill them.
//
// Everything runs on the window thread except kernel calls that run Git and the system's
// folder dialog, which run through App.background and hand their results back in OnWake.
package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/documentio"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/processledger"
	"github.com/1lck/Lithe-IDEA/desktop/internal/projectgen"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteconn"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteserver"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/wslpath"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Kernel is what the window asks the kernel. *core.Client implements it; tests replace
// the calls that read the disk or run Git, so a screen can be checked against answers the
// test chooses.
type Kernel interface {
	workspaceReadKernel
	PlanCLILaunch(context.Context, []string) (core.CLILaunch, error)
	CLIOpenTarget(context.Context, string) (core.CLITarget, error)
	ReadSourceSettings(context.Context, json.RawMessage) (core.SourceSettingsState, error)
	PlanSourceSettingsEdits(context.Context, core.SourceSettingsSnapshot, []core.SourceSettingsEdits, bool) ([]core.SourceSettingsWrite, error)
	DecodeSourceSettingsReceipt(context.Context, core.SourceSettingsWrite, json.RawMessage) (core.SourceSettingsReceipt, error)
	SelectPluginFunctionProvider(context.Context, string, string, string, string, []core.PluginFunctionProviderCandidate) (string, error)
	ReduceRecentProjects(ctx context.Context, entries []core.RecentProject, action core.RecentAction, capacity int) (core.RecentProjectsResult, error)
	GitCheckoutBranch(ctx context.Context, text string) (string, error)
	GitDirectoryPointer(ctx context.Context, text string) (string, error)
	ReduceChromeLayout(ctx context.Context, catalog []core.ChromeItem, state core.ChromeLayout, action core.ChromeAction) (core.ChromeLayout, bool, error)
	ReduceNotificationReadState(ctx context.Context, state core.NotificationReadState, action core.NotificationReadAction) (core.NotificationReadReduction, error)
	SearchActions(ctx context.Context, query string, candidates []core.ActionSearchCandidate) ([]int, error)
	OrderWorkspaceEntries(ctx context.Context, entries []core.WorkspaceOrderEntry, directoriesFirst bool) ([]int, error)
	PlanEditorTextEdits(ctx context.Context, request core.EditorTextEditPlanRequest) (core.EditorTextEditPlan, error)
	EvaluateLSPActivation(ctx context.Context, state *core.LSPActivationState, event core.LSPActivationEvent, nowMs uint64) (core.LSPActivationResult, error)
	NormalizeWorkspaceSession(ctx context.Context, session core.WorkspaceSession) (core.WorkspaceSession, error)
	PlanWorkspaceSessionRestore(ctx context.Context, req core.WorkspaceSessionRestoreRequest) (core.WorkspaceSessionRestorePlan, error)
	GitStatus(ctx context.Context, root string) (core.GitStatus, error)
	GitReferences(ctx context.Context, root string) (core.GitReferences, error)
	GitHistoryPage(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error)
	DetectBuildSystems(ctx context.Context, workspaceRoot string, manifests []json.RawMessage) (core.BuildDetection, error)
	LocalizeBuildOptions(ctx context.Context, language string, plugins []core.BuildOptionPlugin) (core.BuildOptionTexts, error)
	DetectBuildSystemsWithOptions(ctx context.Context, workspaceRoot string, manifests []json.RawMessage, options core.BuildDetectOptions) (core.BuildDetection, error)
	ValidateBuildProjectOptions(ctx context.Context, document json.RawMessage) (json.RawMessage, error)
	ResolveStoredBuildOptions(ctx context.Context, document, local json.RawMessage) (core.BuildStoredOptions, error)
	ReadBuildInstanceOptionState(ctx context.Context, manifest json.RawMessage, systemID, root string, team, local json.RawMessage) (core.BuildInstanceOptionState, error)
	ResolveBuildOptions(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildResolveOptionsRequest) (core.BuildResolvedOptions, error)
	EditStoredBuildOption(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildOptionEditRequest) (core.BuildOptionEdit, error)
	EditBuildIgnoredPaths(ctx context.Context, request core.BuildIgnoredPathsEditRequest) (core.BuildIgnoredPathsEdit, error)
	EditBuildLinkedRoots(ctx context.Context, request core.BuildLinkedRootsEditRequest) (core.BuildLinkedRootsEdit, error)
	RelocateBuildLinkedRoots(ctx context.Context, request core.BuildLinkedRootsRelocateRequest) (core.BuildLinkedRootsRelocateResult, error)
	IDEHostOpen(ctx context.Context, request core.IDEHostOpenRequest) (core.IDEHostOpenResult, error)
	IDEHostPoll(ctx context.Context, hostID string) (core.IDEHostPollResult, error)
	IDEHostRespond(ctx context.Context, hostID, requestID string, result any) (core.IDEHostRespondResult, error)
	IDEHostClose(ctx context.Context, hostID string) (core.IDEHostCloseResult, error)
	IDEHostValidate(ctx context.Context, name string, arguments any, permissions core.IDEPermissions, toolExposure []core.IDEToolExposure) (core.IDEHostValidateResult, error)
	IDEHostOutputPage(ctx context.Context, snapshot any, cursor string) (json.RawMessage, error)
	PlanBuildInvocation(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildInvocationRequest) (core.BuildInvocation, error)
	CheckBuildToolVersion(ctx context.Context, manifest json.RawMessage, buildSystemID, runtime, output string) (core.BuildToolVersion, error)
	PlanBuildModel(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error)
	ResolveBuildModelInputs(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildResolveModelInputsRequest) (json.RawMessage, error)
	PlanBuildTask(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error)
	PlanRunConfiguration(ctx context.Context, manifest json.RawMessage, buildSystemID, workspaceRoot string, request core.RunConfigurationPlanRequest) (core.BuildPlan, error)
	DecodeInlineTestResults(context.Context, json.RawMessage) (core.BuildTestResults, error)
	PlanBuildTest(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildTestRequest) (core.BuildPlan, error)
	DecodeBuildTestResults(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildTestResultsRequest) (core.BuildTestResults, error)
	PlanDeclarativeRun(ctx context.Context, manifest json.RawMessage, languageID string, request core.DeclarativeRunPlanRequest) (core.DeclarativeRunPlan, error)
	DiscoverDeclarativeTests(ctx context.Context, manifest json.RawMessage, languageID string, request core.DeclarativeTestDiscoveryRequest) ([]core.DeclarativeDiscoveredTest, error)
	PlanDeclarativeTest(ctx context.Context, manifest json.RawMessage, languageID string, request core.DeclarativeTestPlanRequest) (core.DeclarativeTestPlan, error)
	ResolveBuildTestOutcome(ctx context.Context, termination core.BuildTestTermination, project, suite, caseName string, summary *core.BuildTestSummary) (core.BuildTestVerdict, error)
	MergeBuildTestOutcomes(ctx context.Context, previous, incoming []string, scope core.BuildTestOutcomeScope) ([]core.BuildTestOutcomeMergeEntry, error)
	InstantiateToolchainLaunch(context.Context, json.RawMessage, string, string, string, string, []string, []string) (core.ToolchainLaunch, error)
	ReadPluginSettingsState(context.Context, json.RawMessage, *string, *string, *core.PluginSettingsLocalizationRequest) (core.PluginSettingsState, error)
	EditPluginSettings(context.Context, json.RawMessage, string, *string, []core.PluginSettingEdit) (core.PluginSettingsEditPlan, error)
	PlanPluginDebugAdapter(context.Context, json.RawMessage, string, core.PluginBackendDirectories) (core.PluginBackendPlan, error)
	PlanDebugExecutable(context.Context, json.RawMessage, string, string, string, map[string]json.RawMessage, map[string]json.RawMessage) (*core.DebugExecutablePlan, error)
	PlanDebugStart(context.Context, json.RawMessage, string, string, core.DebugStartFacts, map[string]any) (core.DebugStart, error)
	DebugTransportPolicy(context.Context) (core.DebugTransportPolicy, error)
	ReadDebugAnnouncement(ctx context.Context, endpoint json.RawMessage, stream, line string) (core.DebugAnnouncement, error)
	debugTransportKernel
	debugStateKernel
	processExitKernel
	processMemoryKernel
	processPortsKernel
	MatchOutputLinks(context.Context, core.OutputLinkRequest) ([]core.OutputLink, error)
	ParseTerminalLinkTargets(context.Context, core.TerminalLinkTargetRequest) ([]*core.TerminalLinkTarget, error)
	DecodeOutputStyle(ctx context.Context, chunk []byte, policy core.OutputEncodingPolicy, state json.RawMessage) (core.OutputStyleDecoding, error)
	ResolveOutputEncoding(ctx context.Context, policy core.OutputEncodingPolicy) (core.OutputEncodings, error)
	CreateDebugSession(ctx context.Context, request core.DebugCreateSessionRequest) (core.DebugUpdate, error)
	LaunchDebug(ctx context.Context, sessionID, operationID string, configuration core.DebugLaunchConfiguration) (core.DebugUpdate, error)
	NormalizeSteppingFilters(ctx context.Context, adapterID string, filters core.DebugSteppingFilters) (core.DebugSteppingFilters, error)
	InspectRunConfigurations(ctx context.Context, request core.RunConfigInspectRequest) (core.RunConfigInspection, error)
	ProjectToolchain(ctx context.Context, request core.RunProjectToolchainRequest) (core.RunProjectToolchain, error)
	GenerateRunConfigurations(ctx context.Context, root string, providerRuns json.RawMessage) (core.RunConfigGeneration, error)
	ResolveRunConfigurations(ctx context.Context, root string, plugins []core.RunInstalledPlugin) (core.RunConfigResolution, error)
	DecideTitleAction(ctx context.Context, facts core.TitleActionFacts) (string, error)
	ProviderLaunchInputs(ctx context.Context, root, configurationID, providerRoot string) (core.RunProviderLaunchInputs, error)
	UpdateRunConfigurationOptions(ctx context.Context, edit core.RunOptionsEdit) ([]core.RunConfigChange, error)
	UpdateRunToolPreferences(ctx context.Context, root string, preferences json.RawMessage) ([]core.RunConfigChange, error)
	// RunConfigurationTypes, RunEditorForm, SaveRunConfiguration, DeleteRunConfiguration and
	// CreateRunLaunchPlan create, edit and start the built-in process runs (runconfig_process.go).
	RunConfigurationTypes(ctx context.Context, plugins *core.RunTypePlugins) ([]core.RunConfigurationType, []core.RunTypeLocalization, error)
	RunEditorForm(ctx context.Context, request core.RunEditorFormRequest) (core.RunEditorForm, error)
	SaveRunConfiguration(ctx context.Context, request core.RunConfigurationSave) (core.RunConfigurationSaved, error)
	DeleteRunConfiguration(ctx context.Context, root, configurationID string, plugins []core.RunInstalledPlugin) ([]core.RunConfigChange, error)
	CreateRunLaunchPlan(ctx context.Context, root, configurationID, inlineScriptBase string) (core.RunLaunchPlan, error)
	// CopyRunConfiguration and ArrangeRunConfigurations copy any configuration and save the
	// folders and order of the list (runconfig_dialog.go).
	CopyRunConfiguration(ctx context.Context, root, configurationID, name string, plugins []core.RunInstalledPlugin) (string, []core.RunConfigChange, error)
	ArrangeRunConfigurations(ctx context.Context, request core.RunConfigArrangement) ([]core.RunConfigChange, error)
	// RunBeforeLaunch expands the steps a configuration runs before it starts, and
	// PlanBeforeLaunchTask the command of a plugin task step (runconfig_before_launch.go).
	// CheckBeforeLaunchTask and BeforeLaunchField edit the list (runconfig_steps.go).
	RunBeforeLaunch(ctx context.Context, root, configurationID string, plugins *core.RunTypePlugins) (core.RunBeforeLaunch, error)
	PlanBeforeLaunchTask(ctx context.Context, manifest json.RawMessage, buildSystemID, workspaceRoot string, request core.BeforeLaunchTaskPlanRequest) (core.BuildPlan, error)
	CheckBeforeLaunchTask(ctx context.Context, root string, runType core.RunTypeKey, values map[string]json.RawMessage, plugins *core.RunTypePlugins) (core.RunTaskCheck, error)
	BeforeLaunchField(ctx context.Context, root, configurationID string, plugins *core.RunTypePlugins) (core.RunBeforeLaunchField, error)
	RunArgumentText(ctx context.Context, lists [][]string) ([]string, error)
	// CreateWorkspaceEntry, RenameWorkspaceEntry, CopyWorkspaceEntry, PlanWorkspacePaste,
	// PlanWorkspaceDuplicate and ResolveWorkspaceEntry make local workspace changes for plugins
	// and the project tree.
	CreateWorkspaceEntry(ctx context.Context, creation core.WorkspaceEntryCreation) (core.WorkspaceEntry, error)
	RenameWorkspaceEntry(ctx context.Context, root, path, target string) (core.WorkspaceEntry, error)
	CopyWorkspaceEntry(ctx context.Context, root, path, target string) (core.WorkspaceEntry, error)
	CopyWorkspaceEntryFrom(ctx context.Context, root, sourceRoot, path, target string) (core.WorkspaceEntry, error)
	PlanWorkspacePaste(ctx context.Context, items []core.WorkspaceCopyItem, existing []string, caseInsensitive bool) ([]string, error)
	PlanWorkspaceDuplicate(ctx context.Context, name string, isDirectory bool, existing []string, caseInsensitive bool) (string, error)
	ResolveWorkspaceEntry(ctx context.Context, root, path string) (core.WorkspaceEntry, error)
	SetDebugBreakpoints(ctx context.Context, sessionID, sourcePath string, breakpoints []core.DebugSourceBreakpoint) (core.DebugUpdate, error)
	ExecuteDebug(ctx context.Context, sessionID, operationID, command string, threadID *int64, granularity string) (core.DebugUpdate, error)
	ExecuteDebugThread(ctx context.Context, sessionID, operationID, command string, threadID int64) (core.DebugUpdate, error)
	InspectDebug(ctx context.Context, request core.DebugInspectRequest) (core.DebugUpdate, error)
	ReceiveDebug(ctx context.Context, sessionID string, data []byte) (core.DebugUpdate, error)
	DisconnectDebug(ctx context.Context, sessionID string) (core.DebugUpdate, error)
	DestroyDebugSession(ctx context.Context, sessionID string) ([]string, error)
	PlanBuildRun(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error)
	// PlanBuildDebug plans the native debug program a provider owns for one target, and
	// DecodeBuildDebug validates the answer into the preparation the run's declared adapter
	// starts: the adapter's local ID and workspace-relative program, arguments and directory.
	PlanBuildDebug(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error)
	DecodeBuildDebug(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildDecodeDebugRequest) (core.BuildDebugPreparation, error)
	DecodeBuildModel(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildDecodeModelRequest) (core.BuildModel, error)
	// BuildModelTree lays out a loaded model as the Build tool window's tree (build_tree.go).
	BuildModelTree(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildModelTreeRequest) (core.BuildModelTree, error)
	DecodeBuildRun(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildDecodeRunRequest) (core.BuildLaunch, error)
	// PlanBuildRunEntrypoints, DecodeBuildRunEntrypoints, SelectRunContextConfiguration and
	// CreateRunEntrypointConfiguration run the entrypoint the current file holds (title_run_entrypoints.go).
	PlanBuildRunEntrypoints(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error)
	DecodeBuildRunEntrypoints(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildDecodeRunEntrypointsRequest) ([]core.BuildRunEntrypoint, error)
	PlanBuildConfiguration(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error)
	DecodeBuildConfiguration(ctx context.Context, manifest json.RawMessage, buildSystemID string, result json.RawMessage) (core.BuildConfigurationSnapshot, error)
	PlanBuildConfigurationEdit(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildConfigurationEditPlanRequest) (core.BuildPlan, error)
	DecodeBuildConfigurationEdit(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildConfigurationDecodeEditRequest) (core.BuildConfigurationEdit, error)
	SelectRunContextConfiguration(ctx context.Context, request core.RunContextSelectionRequest) (string, bool, error)
	CreateRunEntrypointConfiguration(ctx context.Context, request core.RunEntrypointConfigurationRequest) (string, []core.RunConfigChange, error)
	ToolchainRegistryOf(ctx context.Context, manifests []json.RawMessage) (core.ToolchainRegistry, error)
	// ToolchainSettingsViewOf lays out the Toolchains settings list
	// (settings_toolchains.go).
	ToolchainSettingsViewOf(ctx context.Context, request core.ToolchainSettingsViewRequest) (core.ToolchainSettingsView, error)
	// CommandInstallerRequirements, PlanCommandInstaller and CommandInstallerDefaultDirectory
	// read a plugin's commandInstallers[]: which systemCommand launches name which commands,
	// one installer expanded for the target the user chose, with a download's archive selected
	// for platform, and the directory a toolDefault installation lands in from its probes'
	// output (command_installers.go).
	CommandInstallerRequirements(ctx context.Context, manifest json.RawMessage, platform *core.CommandArchivePlatform) (core.CommandRequirements, error)
	PlanCommandInstaller(ctx context.Context, manifest json.RawMessage, installerID, target, installDirectory string, platform *core.CommandArchivePlatform) (core.CommandInstallPlan, error)
	CommandInstallerDefaultDirectory(ctx context.Context, manifest json.RawMessage, installerID string, outputs []*string) (string, bool, error)
	ToolchainDiscoveryPlanOf(ctx context.Context, registry json.RawMessage, platform string) (core.ToolchainDiscoveryPlan, error)
	ToolchainCandidatesOf(ctx context.Context, request core.ToolchainCandidatesRequest) (core.ToolchainCandidates, error)
	ResolveToolchain(ctx context.Context, request core.ToolchainResolveRequest) (core.ToolchainResolution, error)
	ResolveToolchainPins(ctx context.Context, document json.RawMessage, directory, tool string) (core.ToolchainPinResolution, error)
	ResolveToolchainConsumerPreferences(ctx context.Context, request core.ToolchainConsumerPreferenceRequest) (core.ToolchainConsumerPreferences, error)
	EditToolchainConsumerPreferences(ctx context.Context, request core.ToolchainConsumerPreferenceEditRequest) (core.ToolchainConsumerPreferenceEdit, error)
	EditToolchainPins(ctx context.Context, document json.RawMessage, directory string, edits []core.ToolchainPinEdit) (json.RawMessage, error)
	ToolchainPinStorage(ctx context.Context) (core.ToolchainPinStoragePlan, error)
	ReadToolchainCatalogForWorkspace(ctx context.Context, document *string, platform, workspace string) (core.ToolchainCatalogState, error)
	DecodeToolchainPinDocument(ctx context.Context, document *string) (json.RawMessage, error)
	EditToolchainPinSources(ctx context.Context, request core.ToolchainPinSourcesRequest) (core.ToolchainPinSourcesEdit, error)
	CloseGitHistoryCursor(ctx context.Context, root, cursor string) (bool, error)
	GitCommitFiles(ctx context.Context, root, commit string) ([]core.GitCommitFile, error)
	GitCommit(ctx context.Context, root, commit string) (core.GitCommitDetail, error)
	GitGraph(ctx context.Context, request core.GraphRequest) (core.Graph, error)
	GitReferenceTree(ctx context.Context, names []string, prioritized map[string]bool) ([]core.ReferenceTreeNode, error)
	GitChangedFileGroups(ctx context.Context, paths []string) ([]core.GitChangedFolder, error)
	GitChangedFolderTree(ctx context.Context, paths []string, compact bool) ([]core.GitChangedFolder, error)
	GitHistoryDates(ctx context.Context, entries []core.HistoryDateEntry, after, before *int64) ([]string, error)
	ReduceEditorLayout(ctx context.Context, state core.EditorWorkbench, layout *core.EditorLayout, action core.EditorAction) (core.EditorLayoutResult, error)
	EditorDropTargets(ctx context.Context, query core.EditorDropQuery) (core.EditorDropRules, error)
	ReduceRowSelection(ctx context.Context, rows []string, selection core.RowSelection, action core.RowAction) (core.RowSelectionResult, error)
	GitRollbackTargets(ctx context.Context, changes []core.GitChange, selection core.RowSelection) ([]core.GitChange, error)
	GitNormalizeChangeTargets(ctx context.Context, targets []core.GitChangeTarget) ([]int, error)
	ProjectTreeRows(ctx context.Context, query core.ProjectTreeQuery) (core.ProjectTreeRows, error)
	GitStage(ctx context.Context, root string, paths []string) error
	GitClone(ctx context.Context, root, source, destination string) error
	CheckProjectName(context.Context, string) (core.ProjectNameProblem, error)
	ProjectGeneratorCatalogOf(context.Context, []core.ProjectGeneratorPlugin) (core.ProjectGeneratorCatalog, error)
	ProjectGeneratorFormOf(context.Context, json.RawMessage, string, core.ProjectGeneratorFormInput) (core.ProjectGeneratorForm, error)
	ProjectGenerationPlanOf(context.Context, json.RawMessage, string, string, core.ProjectGeneratorFormInput) (core.ProjectGenerationPlan, error)
	ExtractProjectArchive(context.Context, string, string) (int, error)
	InitializeGit(context.Context, string) error
	GitUnstage(ctx context.Context, root string, paths []string) error
	GitStageAll(ctx context.Context, root string) error
	GitPrepareCommitSelection(ctx context.Context, repositories []core.GitCommitSelectionRepository) error
	WorkspaceCommitPrepare(ctx context.Context, request core.WorkspaceCommitRequest) (core.WorkspaceCommitPreparation, error)
	WorkspaceCommitStep(ctx context.Context, session core.WorkspaceCommitSession) (core.WorkspaceCommitSession, error)
	GitCheckoutPreflight(ctx context.Context, root string, reference core.GitReference) ([]string, error)
	GitCheckout(ctx context.Context, root string, reference core.GitReference, mode core.CheckoutMode) error
	GitCheckoutRevision(ctx context.Context, root, revision string) error
	GitCreateBranch(ctx context.Context, root, name string, from core.GitReference, checkout bool) error
	GitRenameBranch(ctx context.Context, root string, branch core.GitReference, name string) error
	GitFetch(ctx context.Context, root string, options *core.GitFetchOptions) error
	GitFetchPlan(ctx context.Context, options core.GitFetchOptions, root string) (core.GitFetchPlan, error)
	GitPullPreflight(ctx context.Context, root string) (core.GitPullPreflight, error)
	GitFetchSettingsOf(ctx context.Context, root string) (core.GitFetchSettings, error)
	GitPull(ctx context.Context, root string, strategy core.GitPullStrategy) error
	GitPullBranch(ctx context.Context, root string, strategy core.GitPullStrategy, expectedBranch string) error
	GitUpdatePlanRoute(ctx context.Context, branch core.GitReference, worktrees []core.GitWorktree) (core.GitUpdatePlan, error)
	GitUpdatePlanInspect(ctx context.Context, request core.GitUpdatePlanInspectRequest) (core.GitUpdatePlan, error)
	GitDeleteBranch(ctx context.Context, root string, branch core.GitReference) (core.GitBranchDeletion, error)
	GitForceDeleteBranch(ctx context.Context, root string, branch core.GitReference, expectedTarget string) (core.GitBranchDeletion, error)
	GitDeleteRemoteBranch(ctx context.Context, root string, reference core.GitReference) error
	GitAuthRespond(ctx context.Context, requestID string, answer *string) (bool, error)
	RemoteConnections(ctx context.Context, document *string) (core.RemoteConnectionsState, error)
	EditRemoteConnections(ctx context.Context, document *string, edit core.RemoteConnectionEdit) (core.RemoteConnectionsPublication, error)
	RemoteProbe(ctx context.Context, connection core.SSHConnection, preferences *string) (core.RemoteProbeResult, error)
	RemoteListWSLDistributions(ctx context.Context) (core.RemoteWSLDistributions, error)
	RemoteListContainers(ctx context.Context, engine, sessionID string) (core.RemoteContainers, error)
	RemoteContainerRuntimes(ctx context.Context) (core.ContainerRuntimes, error)
	RemoteDevcontainerPrepare(ctx context.Context, form core.DevcontainerForm) (core.PreparedDevcontainer, error)
	RemoteDevcontainerRuntimeConfigs(ctx context.Context, folder string, runtime *core.ContainerRuntimeTarget) (core.DevcontainerFolder, error)
	RemoteRuntimeContainers(ctx context.Context, runtime core.ContainerRuntimeTarget) (core.RemoteContainers, error)
	RemoteDevcontainerConfigs(ctx context.Context, folder string) ([]core.DevcontainerConfig, error)
	RemoteDevcontainerUp(ctx context.Context, request core.DevcontainerUpRequest, output func(core.DevcontainerOutput)) (core.DevcontainerUp, error)
	RemoteAuthRespond(ctx context.Context, requestID string, answer *string) (bool, error)
	RemoteConnect(ctx context.Context, request core.RemoteConnectRequest) (core.RemoteConnectResult, error)
	RemoteDisconnect(ctx context.Context, sessionID string, programs core.RemoteClosePrograms) (core.RemoteDisconnectResult, error)
	RemoteRunningPrograms(ctx context.Context, sessionID string) ([]core.RemoteProgram, error)
	RemoteEndPrograms(ctx context.Context, sessionID string, programs []core.RemoteProgram) (int, error)
	RemoteCloseAll(ctx context.Context) (int, error)
	RemoteReadDir(ctx context.Context, sessionID, path string) (core.RemoteDirectory, error)
	RemoteStat(ctx context.Context, sessionID, path string) (core.RemoteFileMetadata, error)
	RemoteReadFile(ctx context.Context, sessionID, path string) ([]byte, core.RemoteFileVersion, error)
	RemoteWriteFile(ctx context.Context, sessionID, path string, data []byte, expected *core.RemoteFileVersion, root ...string) (core.RemoteFileVersion, bool, error)
	RemoteCreateDirectory(ctx context.Context, sessionID, path string) error
	RemoteMakeDirectory(ctx context.Context, sessionID, path string) error
	RemoteRename(ctx context.Context, sessionID, from, to string, overwrite bool) error
	RemoteCopy(ctx context.Context, sessionID, from, to string, recursive, overwrite bool) error
	RemoteTrash(ctx context.Context, sessionID, path string) error
	RemoteServerState(ctx context.Context, sessionID string) error
	SearchRemoteConnections(ctx context.Context, document *string, query string) (core.RemoteConnectionsState, error)
	RemoteParseAddress(ctx context.Context, text string) (core.RemoteAddress, error)
	RemoteEffectiveSettings(ctx context.Context, connection core.SSHConnection, preferences *string) (core.RemoteEffectiveSettings, error)
	RemoteSSHConfigHosts(ctx context.Context, homeDirectory string, document, preferences *string) (core.RemoteSSHConfigHosts, error)
	RemoteMottyHosts(ctx context.Context, configDirectory string, document *string) (core.RemoteMottyHosts, error)
	RemotePreferences(ctx context.Context, document *string, homeDirectory string) (core.RemotePreferences, error)
	EditRemotePreferences(ctx context.Context, document *string, edit core.RemotePreferenceEdit) (bool, *string, error)
	RemoteWorkspaceTrust(ctx context.Context, document *string, sessionID, workspace string) (core.RemoteWorkspaceTrustState, error)
	EditRemoteWorkspaceTrust(ctx context.Context, document *string, decision core.RemoteWorkspaceTrustDecision) (core.RemoteWorkspaceTrustPublication, error)
	RevokeRemoteWorkspaceTrust(ctx context.Context, document *string, revoke core.RemoteWorkspaceTrustRevoke) (core.RemoteWorkspaceTrustPublication, error)
	RemoteRunTerminal(ctx context.Context, sessionID string, open core.RemoteTerminalOpen, events core.RemoteTerminalEvents) (core.RemoteTerminalExit, error)
	RemoteRunWatch(ctx context.Context, sessionID, root string, excludeNames []string, events core.RemoteWatchEvents) error
	RemoteTerminalWrite(ctx context.Context, sessionID string, terminalID uint64, data []byte) (bool, error)
	RemoteTerminalResize(ctx context.Context, sessionID string, terminalID uint64, columns, rows uint16) error
	RemoteRunProcess(ctx context.Context, sessionID string, open core.RemoteProcessOpen, events core.RemoteProcessEvents) (core.RemoteProcessExit, error)
	RemoteAttachProcess(ctx context.Context, sessionID string, processID uint64, events core.RemoteProcessEvents) (core.RemoteProcessExit, error)
	RemoteProcessKill(ctx context.Context, sessionID string, processID uint64, force bool) error
	RemoteTempDirectory(ctx context.Context, sessionID, prefix string) (string, error)
	RemoteRemove(ctx context.Context, sessionID, path string, recursive bool) error
	RemoteStartForward(ctx context.Context, sessionID string, target core.RemoteForwardTarget) (core.RemoteForward, bool, error)
	RemoteStartHostForward(ctx context.Context, sessionID string, rule core.RemoteHostForwardRule) (core.RemoteForward, bool, error)
	RemoteStartReverseForward(ctx context.Context, sessionID string, rule core.RemoteReverseForwardRule, preferences *string) (core.RemoteForward, bool, error)
	RemoteStopForward(ctx context.Context, sessionID string, id uint64) (bool, error)
	RemoteForwards(ctx context.Context, sessionID string) ([]core.RemoteForward, error)
	RemoteListeningPorts(ctx context.Context, sessionID string) ([]core.RemoteListeningPort, error)
	RemoteParseForwardAddress(ctx context.Context, text string) (core.RemoteForwardAddress, error)
	RemotePortRecords(ctx context.Context, document *string, sessionID, workspace string) (core.RemotePortRecordsState, error)
	EditRemotePortRecords(ctx context.Context, document *string, sessionID, workspace string, edit core.RemotePortRecordEdit) (changed bool, updated *string, records core.RemotePortRecords, err error)
	RestoreRemoteForwards(ctx context.Context, document *string, sessionID, workspace string) ([]core.RemoteRestoredForward, error)
	GitTags(ctx context.Context, root string) ([]core.GitTag, error)
	GitCreateTag(ctx context.Context, root, name, revision, message string) error
	GitRebasePreview(ctx context.Context, root, base string) (core.RebasePreview, error)
	GitRebasePlanPreview(ctx context.Context, commits []core.RebaseCommit, steps []core.RebaseStep) (core.RebasePlanPreview, error)
	GitRebaseStart(ctx context.Context, root string, preview core.RebasePreview, steps []core.RebaseStep) (*core.RebaseSession, error)
	GitRebaseSession(ctx context.Context, root string) (*core.RebaseSession, error)
	GitRebaseControl(ctx context.Context, root string, session core.RebaseSession, action, amendMessage, expectedHead string) (*core.RebaseSession, error)
	GitDeleteTag(ctx context.Context, root, name string) error
	GitBranchNamePreview(ctx context.Context, request core.BranchNameRequest) (core.BranchNamePreview, error)
	GitWorktrees(ctx context.Context, root string) ([]core.GitWorktree, error)
	GitWorktreesWithChanges(ctx context.Context, root string) ([]core.GitWorktree, error)
	GitWorktreeCreationPreview(ctx context.Context, input core.GitWorktreeCreationInput) (core.GitWorktreeCreationPreview, error)
	GitCreateWorktree(ctx context.Context, root string, creation core.GitWorktreeCreation) error
	GitRemoveWorktree(ctx context.Context, root, path string, force bool) error
	GitLockWorktree(ctx context.Context, root, path string) error
	GitUnlockWorktree(ctx context.Context, root, path string) error
	GitPruneWorktrees(ctx context.Context, root string) error
	GitRepairWorktrees(ctx context.Context, root string) error
	GitConsolePresentation(ctx context.Context, records []core.GitConsoleRecord, search string, display core.GitConsoleDisplay) (core.GitConsolePresentation, error)
	ListDirectories(ctx context.Context, root string, paths []string) ([]core.DirectoryListing, error)
	PlanDocumentSaveBatch(ctx context.Context, documents []core.SaveBatchDocument) (core.SaveBatchPlan, error)
	ReduceDocumentSaveBatch(ctx context.Context, members []string, results []core.SaveBatchResult, documents []core.SaveBatchDocument) (core.SaveBatchDecision, error)
	ReduceDocument(ctx context.Context, state core.DocumentState, event core.DocumentEvent) (core.DocumentDecision, error)
	SearchWorkspace(ctx context.Context, request core.WorkspaceSearchRequest) ([]core.WorkspaceSearchMatch, error)
	SearchWorkspacePage(ctx context.Context, request core.WorkspaceSearchRequest) (core.WorkspaceSearchPage, error)
	CountWorkspaceSearch(ctx context.Context, request core.WorkspaceSearchRequest) (core.WorkspaceSearchCounts, error)
	SearchTextBatch(ctx context.Context, request core.SearchTextBatchRequest) ([]core.SearchTextBatchFile, error)
	WarmWorkspaceSearch(ctx context.Context, request core.WorkspaceSearchIndexWarmRequest) (core.WorkspaceSearchIndexStatus, error)
	InvalidateWorkspaceSearch(ctx context.Context, root string) error
	FilterWorkspaceChanges(ctx context.Context, paths []string) ([]string, error)
	UpdateWorkspaceSearch(ctx context.Context, root string, paths []string) error
	SearchEverywherePage(ctx context.Context, request core.EverywhereSearchRequest) (core.EverywhereSearchPage, error)
	RankNames(context.Context, string, []core.RankCandidate) ([]int, error)
	ParseNavigationInput(context.Context, string) (*core.NavigationTarget, error)
	PluginDocumentURI(ctx context.Context, path, platform string) (string, error)
	ResolvePluginDocumentIdentity(ctx context.Context, root, input, platform string) (*core.PluginDocumentIdentity, error)
	ApplyPluginTextEdits(ctx context.Context, text string, edits []core.PluginTextEdit) (string, error)
	BuiltinCompletions(ctx context.Context, request core.LspBuiltinCompletionRequest) ([]core.PluginSemanticCompletionItem, error)
	BuiltinHover(ctx context.Context, request core.LspBuiltinHoverRequest) (*core.PluginSemanticHover, error)
	BuiltinNavigation(ctx context.Context, request core.LspBuiltinNavigationRequest) ([]core.PluginSemanticLocation, error)
	PlainPluginSnippet(ctx context.Context, value string) (string, error)
	PlanPluginWorkspaceEdit(ctx context.Context, workspaceRoot string, changes map[string][]core.PluginTextEdit, open []core.PluginOpenDocument) (core.PluginWorkspaceEditPlan, error)
	QueryProblems(ctx context.Context, request core.ProblemsQuery) (core.ProblemsResult, error)
	QueryReferences(ctx context.Context, request core.ReferencesQuery) (core.ReferencesResult, error)
	ReferenceLines(ctx context.Context, request core.ReferenceLinesRequest) ([]core.ReferenceLine, error)
	ResolveMarketplaceSource(context.Context, string) (core.MarketplaceSource, error)
	PinMarketplaceSource(ctx context.Context, url, commit string) (core.MarketplaceSource, error)
	ValidateMarketplaceIndex(ctx context.Context, index, unreviewed json.RawMessage, kind core.MarketplaceSourceKind, platform string, capabilities map[string][]int) (core.MarketplaceIndex, error)
	RecommendMarketplacePlugins(ctx context.Context, platform string, workspaceFiles []string, catalogs []core.MarketplaceRecommendationCatalog, hostCapabilities map[string][]int, installedPluginIDs []string, dismissedPluginIDs []string) (core.MarketplaceRecommendationResult, error)
	ResolveEngineLogSubject(ctx context.Context, request core.EngineLogSubjectRequest) (core.EngineLogSubject, error)
	ParseLogFilter(ctx context.Context, expression string) (core.LogFilter, error)
}

// Options configure a window.
type Options struct {
	Kernel Kernel
	// Store is where settings, recent projects and the layout are kept.
	Store *store.Store
	// OpenPath is a project folder the window opens when it starts; a window launched to show a
	// worktree in a new window gets it from the command line.
	OpenPath string
	// OpenFile creates an isolated document session, before any plugin service exists.
	OpenFile string
	// Link is a lithe:// link the window shows once it exists (launch_handoff.go); nil for none.
	Link *core.CLILink
	// Launches are the launches later starts hand to this process, which holds the claim;
	// nil when another copy holds it or none could be made (launch_handoff.go).
	Launches *LaunchInbox
	// NewWindow says this process shows another window beside one already open (Open in New
	// Window): it opens at the size the last window was left at, but where the system puts it
	// rather than over that window.
	NewWindow bool
	// Languages are the system's preferred languages, most preferred first; nil asks
	// the system.
	Languages []string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Logs is the client's log, which the log window reads and the window writes its own
	// events to; nil leaves the log window out.
	Logs LogSink
	// LogKernel parses filters and formats copied records for the log window; it is
	// required with Logs.
	LogKernel logwindow.Kernel
	// Version is the client's version: the start screen and the settings window show it, and
	// copied records carry it in their environment.
	Version string
	// PluginKernel runs plugin packages: it validates manifests, reviews installations and
	// starts plugin backends. It is separate from Kernel so that a window can be built
	// without the plugin stack; nil leaves plugins unavailable.
	PluginKernel pluginservice.Kernel
	// PluginRoot is the directory installed plugin packages live in. Empty asks
	// pluginpkg.DefaultRoot, which is the platform's own data directory.
	PluginRoot string
	// AIKernel runs AI generation (the ai package): commit messages and inline edits,
	// with the providers of the user's Codex and Claude
	// configuration. nil leaves AI generation unavailable instead of refusing to start.
	AIKernel ai.Kernel
	// AgentKernel runs the agents of agent plugins (API-45, the agents package): the Agent tool
	// window's sessions, the local session records and their usage. nil leaves the Agent tool
	// window empty instead of refusing to start.
	AgentKernel *agents.Client
	// PluginInitializeTimeout bounds every plugin backend's startup handshake.
	// Zero keeps Core's default. Host tests whose fixture is a copy of the large
	// instrumented test binary raise it so scheduler load cannot masquerade as
	// a provider failure.
	PluginInitializeTimeout time.Duration
	// DisablePluginRecommendations suppresses background workspace plugin detection when
	// opening a project (used by default in test harnesses unless a fetcher is supplied).
	DisablePluginRecommendations bool
	// PluginRecommendationFetcher overrides marketplace recommendation catalog fetches in tests.
	PluginRecommendationFetcher func(ctx context.Context, sources []PluginRecommendationSource) ([]core.MarketplaceRecommendationCatalog, error)
	// first is the window's first workbench when this one is another project tab of its
	// window; nil for the first (window_sessions.go).
	first *App
	// trustEveryWorkspace opens every folder trusted without asking. Only the tests' harness
	// sets it, as IDEA turns trust checks off in unit-test mode; the project tabs of the window
	// share it through the options they are made with.
	trustEveryWorkspace bool
	// networkCredentials replaces the platform credential store for proxy passwords; nil uses
	// credentials.Default(). The window's project tabs share it through windowSessions.options
	// so headless tests never touch the host keychain.
	networkCredentials *credentials.Store
}

// LogSink is the client's log as the window uses it: the log window reads it and the
// window records what the user does to a project. *logstore.Store implements it.
type LogSink interface {
	logwindow.Source
	Emit(level core.LogLevel, event, op string, fields map[string]any)
}

// pluginFileSink is the part of the client's log that gives a plugin process the directory
// it writes its own files to. *logstore.Store implements it; a sink without it gives none.
type pluginFileSink interface {
	PluginFilesDirectory(ctx context.Context, pluginID string) (string, error)
}

// diagnosticsWatchSink is the part of the client's log that tells when detailed diagnostics
// turn on and off, so the upstream trace of plugin sessions follows the same switch.
// *logstore.Store implements it; with a sink without it the trace stays off.
type diagnosticsWatchSink interface {
	WatchDiagnostics(watch func(on bool)) (stop func())
}

// panicSink is the part of the client's log that records a panic recovered on any thread,
// without taking a lock. *logstore.Store implements it; with a sink without it the panics Viva
// recovers in its callbacks are not logged.
type panicSink interface {
	RecordPanic(boundary, value string, stack []byte)
}

// logsShortcut opens the log window, as on macOS.
const logsShortcut = "⇧⌘L"

// settings are the user's choices, kept in settingsFile.
type settings struct {
	EditorPreferences core.EditorStoredPreferences `json:"editorPreferences,omitzero"`
	KeymapSchemes     core.KeymapSchemes           `json:"keymapSchemes,omitzero"`
	// Language is a stored i18n code; empty follows the system.
	Language         string           `json:"language,omitempty"`
	Theme            themeChoice      `json:"theme,omitempty"`
	ThemeConfig      core.ThemeConfig `json:"themeConfig,omitzero"`
	MarketplaceWidth float32          `json:"marketplaceWidth,omitempty"`
	// WindowWidth, WindowHeight and WindowMaximized are the size and maximized state the user
	// last gave the workbench window, which the next one opens at; zero width or height opens
	// at the default size.
	WindowWidth     int  `json:"windowWidth,omitempty"`
	WindowHeight    int  `json:"windowHeight,omitempty"`
	WindowMaximized bool `json:"windowMaximized,omitempty"`
	// WindowOrigin is where the user last left the workbench window's content area on screen,
	// which the next one opens at; nil lets the system place it.
	WindowOrigin *windowplace.Origin `json:"windowOrigin,omitempty"`
	// SettingsWindowWidth and SettingsWindowHeight are the size the user last gave the settings
	// window, which the next one opens at; zero opens it at its default size. The fields after
	// them are the rest of how it was left (settingswindow.WindowState): where it was on screen,
	// nil for where the system puts it; whether it was maximized; and the page it showed, with
	// the plugin page under it, which a window opened from no particular page opens on.
	SettingsWindowWidth      int                 `json:"settingsWindowWidth,omitempty"`
	SettingsWindowHeight     int                 `json:"settingsWindowHeight,omitempty"`
	SettingsWindowOrigin     *windowplace.Origin `json:"settingsWindowOrigin,omitempty"`
	SettingsWindowMaximized  bool                `json:"settingsWindowMaximized,omitempty"`
	SettingsWindowPage       string              `json:"settingsWindowPage,omitempty"`
	SettingsWindowPluginPage string              `json:"settingsWindowPluginPage,omitempty"`
	// MarketplaceSources are the custom plugin index URLs the user added, in the order they were added.
	MarketplaceSources []string `json:"marketplaceSources,omitempty"`
	// AutoUpdatePlugins lets approved marketplace plugins update with unchanged grants.
	AutoUpdatePlugins bool `json:"autoUpdatePlugins,omitempty"`
	// DismissedPluginRecommendations lists plugin IDs the user dismissed from workspace prompts.
	DismissedPluginRecommendations []string `json:"dismissedPluginRecommendations,omitempty"`
	// HideMinimap hides the minimap of every editor; the editors show it by default.
	HideMinimap bool `json:"hideMinimap,omitempty"`
	// HideGitGutter hides the Git change markers of the editor gutter; they show by default.
	HideGitGutter bool `json:"hideGitGutter,omitempty"`
	// HideProjectColors leaves the open project's color out of the window's chrome; it
	// shows by default (project_gradient.go).
	HideProjectColors bool `json:"hideProjectColors,omitempty"`
	CompactMode       bool `json:"compactMode,omitempty"`
	// HideToolStripes hides the left and right tool window bars of the workbench; they
	// show by default (tool_stripes.go).
	HideToolStripes bool `json:"hideToolStripes,omitempty"`
	TreeNameLimit   int  `json:"treeNameLimit,omitempty"`
	// An absent key uses the default animation; an explicit zero reveals instantly.
	TreeNameDurationMS *int `json:"treeNameDurationMS,omitempty"`
	// InlineGitBlame shows the blame of the caret line after its text; off by default.
	InlineGitBlame bool `json:"inlineGitBlame,omitempty"`
	// HideChangeLists lists the Commit window's changes flat, without the local ChangeLists; the
	// lists and their assignments are kept. They show by default (changelists_settings.go).
	HideChangeLists bool `json:"hideChangeLists,omitempty"`
	// GitChangesFolderView groups the Commit window's files under collapsible directories.
	GitChangesFolderView bool `json:"gitChangesFolderView,omitempty"`
	// DisableCompactFolders gives every folder of the project tree and of the Commit window's
	// directory view a row of its own; by default a folder that holds one folder and nothing
	// else shares that folder's row (filetree_compact.go).
	DisableCompactFolders bool `json:"disableCompactFolders,omitempty"`
	// HideParentReferences hides the option that records submodule commits in the parent
	// repositories; while it is hidden every commit updates them. The option shows by default.
	HideParentReferences bool `json:"hideParentReferences,omitempty"`
	// SkipCommitMessageChecks turns off the check of the commit message before a commit
	// (commit_checks.go); the check runs by default. CommitCheckTODO looks for the TODO comments
	// the staged changes add, and CommitAnalyzeCode counts the problems language servers
	// reported in the staged files; both are off by default, as in IDEA.
	// CommitReformatCode, CommitOptimizeImports, CommitCleanupCode, and CommitRunTests configure
	// automated pre-commit actions and run-configuration checks, while CommitBlock* enforce
	// per-check blocking instead of warning.
	SkipCommitMessageChecks    bool   `json:"skipCommitMessageChecks,omitempty"`
	CommitCheckTODO            bool   `json:"commitCheckTodo,omitempty"`
	CommitAnalyzeCode          bool   `json:"commitAnalyzeCode,omitempty"`
	CommitReformatCode         bool   `json:"commitReformatCode,omitempty"`
	CommitOptimizeImports      bool   `json:"commitOptimizeImports,omitempty"`
	CommitCleanupCode          bool   `json:"commitCleanupCode,omitempty"`
	CommitRunTests             bool   `json:"commitRunTests,omitempty"`
	CommitRunConfigID          string `json:"commitRunConfigId,omitempty"`
	CommitBlockMessage         bool   `json:"commitBlockMessage,omitempty"`
	CommitBlockTODO            bool   `json:"commitBlockTodo,omitempty"`
	CommitBlockAnalyze         bool   `json:"commitBlockAnalyze,omitempty"`
	CommitBlockReformat        bool   `json:"commitBlockReformat,omitempty"`
	CommitBlockOptimizeImports bool   `json:"commitBlockOptimizeImports,omitempty"`
	CommitBlockCleanup         bool   `json:"commitBlockCleanup,omitempty"`
	CommitBlockRunTests        bool   `json:"commitBlockRunTests,omitempty"`
	// AutoUpdateRejectedPush updates a branch whose push the remote refused for lacking its new
	// commits, and pushes it again, without asking first (gitpush_update.go). Off by default.
	AutoUpdateRejectedPush bool `json:"autoUpdateRejectedPush,omitempty"`
	// GitLogLimit and GitLogMergedLimit are the most commits the Git Log reads of one repository
	// and of several at once; zero selects Core's defaults (gitlog_limits.go).
	GitLogLimit       int `json:"gitLogLimit,omitempty"`
	GitLogMergedLimit int `json:"gitLogMergedLimit,omitempty"`
	// GitAutoFetch fetches every repository of an open project in the background, on the
	// schedule Core plans (git_auto_fetch.go). Off by default, since it goes on the network.
	// GitAutoFetchInterval is its interval in seconds; zero is Core's default.
	GitAutoFetch         bool `json:"gitAutoFetch,omitempty"`
	GitAutoFetchInterval int  `json:"gitAutoFetchInterval,omitempty"`
	// GitAutoFetchDisabledRepos lists canonical repository keys excluded from background
	// auto-fetch while GitAutoFetch is enabled (git_auto_fetch.go). Bounded to
	// gitAutoFetchMaxDisabledRepos entries (oldest evicted).
	GitAutoFetchDisabledRepos []string `json:"gitAutoFetchDisabledRepos,omitempty"`
	// GitConsole says which internal Git queries the Git console records and how it draws its
	// records; the zero value is IntelliJ IDEA's console (gitconsole_settings.go).
	GitConsole core.GitConsolePreferences `json:"gitConsole,omitzero"`
	// GitExecutable overrides the local Git binary Core runs when non-empty; empty uses PATH.
	GitExecutable string `json:"gitExecutable,omitempty"`
	// DisableSemanticHighlight keeps the syntax colors alone; semantic coloring is on by default.
	DisableSemanticHighlight bool `json:"disableSemanticHighlight,omitempty"`
	// DisableAutoCompletion suppresses completions while typing. They are on by default.
	DisableAutoCompletion bool `json:"disableAutoCompletion,omitempty"`
	// VimMode turns on the Vim keys of every editor; off by default (vim_mode.go).
	VimMode bool `json:"vimMode,omitempty"`
	// RunPerformanceCollapsed keeps the CPU/memory graph hidden while showing its summary.
	RunPerformanceCollapsed bool `json:"runPerformanceCollapsed,omitempty"`
	// DisableAutoSave stops saving changed files a moment after typing stops
	// (document_autosave.go); auto-save is on by default.
	DisableAutoSave bool `json:"disableAutoSave,omitempty"`
	// MarkdownNativePreview draws Markdown files with the native renderer instead of the web
	// page of Core's HTML (markdown_web.go); the web page is the default.
	MarkdownNativePreview   bool `json:"markdownNativePreview,omitempty"`
	HideMarkdownFloatingBar bool `json:"hideMarkdownFloatingBar,omitempty"`
	MarkdownToolbar         bool `json:"markdownToolbar,omitempty"`
	// DisableMarkdownRemoteImages stops Markdown previews from fetching external http and https
	// images (markdown_images.go); network images load by default.
	DisableMarkdownRemoteImages bool `json:"disableMarkdownRemoteImages,omitempty"`
	// EditorTabRows and EditorTabOverflow say how an editor group lays out tabs that do not
	// fit in one row, as settingswindow.Values does; see App.tabLayout.
	EditorTabRows     string `json:"editorTabRows,omitempty"`
	EditorTabOverflow string `json:"editorTabOverflow,omitempty"`
	// EditorTabLimit is the most file tabs open at once; nil is the default and 0 no limit.
	// EditorTabPolicy is which tab the limit closes (core.TabPolicyOldest, or "" for the
	// default, the least recently used). Core resolves both; see tab_limit.go.
	EditorTabLimit  *int   `json:"editorTabLimit,omitempty"`
	EditorTabPolicy string `json:"editorTabPolicy,omitempty"`
	// RecentProjectCapacity is the most unpinned projects the welcome screen
	// keeps; nil is Core's default of 20. A plugin's recentProjects.setCapacity
	// writes it, and every recent-projects reduction uses it (recent_store.go).
	RecentProjectCapacity *int `json:"recentProjectCapacity,omitempty"`
	// TerminalShell is the executable a new terminal runs, as settingswindow.Values says;
	// empty runs the user's default shell (localshell.DefaultShell).
	TerminalShell string `json:"terminalShell,omitempty"`
	// TerminalProvider is the provider new terminals run in, the one the user chose last; nil
	// leaves the choice to Core, and one that is no longer enabled is passed over.
	TerminalProvider *core.TerminalProviderPreference `json:"terminalProvider,omitempty"`
	// TerminalScrollback is the history lines a new terminal keeps; zero selects Core's default.
	TerminalScrollback int `json:"terminalScrollback,omitempty"`
	// TerminalCursorShape and TerminalCursorThickness are the terminal cursor the
	// Terminal page chose, as settingswindow.Values holds them; empty is the block of
	// normal thickness. See terminalCursor.
	TerminalCursorShape     string `json:"terminalCursorShape,omitempty"`
	TerminalCursorThickness string `json:"terminalCursorThickness,omitempty"`
	// TerminalBehavior is the Terminal page's switches; the zero value is the default of each.
	// See terminalOptions.
	TerminalBehavior settingswindow.TerminalBehavior `json:"terminalBehavior,omitzero"`
	// ProcessTermination is the user's part of Core's process termination settings, as the
	// Process Termination page edits it; the zero value keeps Core's defaults.
	ProcessTermination settingswindow.ProcessTermination `json:"processTermination,omitzero"`
	ConsoleEncoding    string                            `json:"consoleEncoding,omitempty"`
	// DebugSteppingFilters are the user's stepping policies by debug adapter ID, as Core
	// normalized them; an adapter without one uses its plugin's declared defaults.
	DebugSteppingFilters map[string]core.DebugSteppingFilters `json:"debugSteppingFilters,omitempty"`
	// AIGeneration is the provider and output choice of commit message generation and inline
	// edits (ai_generation.go). It is Lithe's own preference, not the Codex or Claude configuration.
	AIGeneration settingswindow.AIGenerationSettings `json:"aiGeneration,omitempty"`
	// Fonts are the fonts of the editor, the terminal and the run output (fonts.go); none
	// is fontprefs.Default.
	Fonts []fontprefs.Font `json:"fonts,omitempty"`
	// InterfaceWeight is the weight of interface text where the platform lets the engine
	// choose one; empty is regular.
	InterfaceWeight fontprefs.Weight `json:"interfaceWeight,omitempty"`
	// Keymap is the user's changes to the keys of the shortcut catalog (shortcuts.Catalog),
	// by action ID; none keeps every default.
	Keymap shortcuts.Overrides `json:"keymap,omitempty"`
	// ProjectOpenDestination is where a project opened while another is open goes:
	// settingswindow.ProjectOpenThisWindow, ProjectOpenNewWindow, or empty to ask
	// (project_open_destination.go).
	ProjectOpenDestination string `json:"projectOpenDestination,omitempty"`
	// UpdatesManual turns off the automatic update check, which otherwise runs shortly
	// after launch and then hourly; UpdatesCheckedAt is the last check that read the feed.
	// Both are the window's (updater.store, updates.go).
	UpdatesManual    bool      `json:"updatesManual,omitempty"`
	UpdatesCheckedAt time.Time `json:"updatesCheckedAt,omitzero"`
	// UpdateChannel is the channel the user chose to update from when it is not the one the
	// build was packaged for; empty follows the build. UpdateSources are the feeds the user set
	// in place of a channel's default, and UpdateSkipped the version the user skipped, both by
	// channel. UpdateReturnNow and UpdateRestore are what the user chose with UpdateChannel:
	// stable's latest release at once on the way back from AutoBuild rather than the first one
	// past the build, and the settings kept when Lithe last left the channel brought back once
	// its release is installed. All are the window's (updater.store, updates.go).
	UpdateChannel   string            `json:"updateChannel,omitempty"`
	UpdateReturnNow bool              `json:"updateReturnNow,omitempty"`
	UpdateRestore   bool              `json:"updateRestore,omitempty"`
	UpdateSources   map[string]string `json:"updateSources,omitempty"`
	UpdateSkipped   map[string]string `json:"updateSkipped,omitempty"`
	// DownloadSource selects which built-in distribution host Lithe uses ("", "github", or "cnb").
	DownloadSource string `json:"downloadSource,omitempty"`
	// Network is the proxy settings of the application's own HTTP traffic (network.go).
	Network settingswindow.NetworkSettings `json:"network,omitzero"`
	// LocalHistory is which files local history leaves out and how much of it a project keeps
	// (local_history_settings.go).
	LocalHistory settingswindow.LocalHistorySettings `json:"localHistory,omitzero"`
	// WorkbenchBackground is the image chosen to show behind the workbench and how much of it
	// shows; the image itself is a copy in the data folder (workbench_background.go).
	WorkbenchBackground savedBackground `json:"workbenchBackground,omitzero"`
	// UnknownSettingsNoticed names the set of settings this version could not read that the
	// first window last told about, so the same set is told once (settings_kept.go).
	UnknownSettingsNoticed string `json:"unknownSettingsNoticed,omitempty"`
	// AgentSessionConsent names, by plugin ID, the agent plugins whose local session files the
	// user lets Lithe read (agents.go). Absent is no: installing a plugin never grants it.
	AgentSessionConsent map[string]bool `json:"agentSessionConsent,omitempty"`
	// AgentSessionsMCPSearch is the user's choice to let the MCP clients of an IDE connection
	// search and read the sessions of the agents in AgentSessionConsent (ide_api_sessions.go).
	// Absent is no.
	AgentSessionsMCPSearch bool `json:"agentSessionsMcpSearch,omitempty"`
	// AgentAlertsMode chooses how background Agent conversations notify the user when they
	// wait for permission approval or an answer (settings_agents.go, agents_attention.go).
	// Absent defaults to status indicators on tabs and the Agent sidebar stripe button.
	AgentAlertsMode string `json:"agentAlertsMode,omitempty"`
	// AgentIdleMinutes is how long an Agent conversation stays unused before its CLI is closed
	// until the user goes on with it, or "off" (settings_agents.go, agents_rest.go). Absent is
	// Core's default.
	AgentIdleMinutes string `json:"agentIdleMinutes,omitempty"`
	// AgentVersionCheckOff turns off asking the agents' plugins for the newest version of each
	// CLI when the AI management window's Agents page opens (settings_agents.go,
	// ai_window_cli.go). The page then shows only what Core kept of an earlier check. Absent
	// means the check is on, so installing a plugin that knows its CLI's newest version needs
	// no setting.
	AgentVersionCheckOff bool `json:"agentVersionCheckOff,omitempty"`
	// ProviderKeyStorage selects where Lithe keeps global AI provider API keys: "file" (default,
	// owner-only file in application data) or "keychain" (system keychain).
	ProviderKeyStorage string `json:"providerKeyStorage,omitempty"`
}

const (
	settingsFile = "settings.json"
	recentFile   = "recent-projects-v2.json"
)

// project is an open project. A project is replaced, never reused: background work
// keeps the pointer it started for and its result is dropped once a.project is a
// different one (see App.background).
type project struct {
	conversation conversationPage
	// nativeConfigID is a monotonic session identifier for build native config snapshots.
	nativeConfigID uint64
	// standalone owns documents and opt-in terminals; root is a location, never a workspace.
	standalone bool
	// root is the absolute, cleaned path of the project folder.
	root string
	// pluginContext belongs to this open project, not to any background consumer.
	pluginContext pluginservice.ContextRef
	// trust says whether the project's code may run; a project opens in safe mode without it
	// (workspace_trust.go).
	trust projectTrust
	// indexing is the search exclusion policy the project installed in Core (directory_exclusions.go).
	indexing projectIndexing
	// name is the folder's name, shown in the title bar.
	name string
	// remote is set when the project's folder is on an SSH host (remote_workspace.go); root is
	// then the workspace's local placeholder, which the local file system cannot open.
	remote *remoteProject
	// chat is the project as the Agent conversations know it, made when they first ask for it
	// (agent_chat.go).
	chat *agentchat.Project
	// ctx ends when the project closes, which stops its kernel calls.
	ctx    context.Context
	cancel context.CancelFunc
	git    gitState
	// gitRead is the status read of the project that runs (readGit); one runs at a time.
	gitRead gitReadFlight
	// gitStatusGeneration orders status reads, including reads begun after background writes.
	gitStatusGeneration atomic.Uint64
	gitStatusRead       *gitStatusRead
	log                 gitLogState
	logReads            logCursorReads
	commit              commitState
	// lists are the repository's local ChangeLists and the list each change belongs to.
	lists changeListState
	// worktrees is the Git tool window's Worktrees tab: the repository's worktrees and the
	// details of the selected one.
	worktrees worktreeState
	// terms are the project's terminals and where each one is placed: in the Terminal tool
	// window or in a group of the editor area. A terminal's shell starts when it is first
	// painted, and every shell ends when the project closes.
	terms terminalSet
	// docs are the project's open files. Each is a tab in a group of the editor area, next
	// to the terminals that were moved there.
	docs   documentSet
	search projectSearch
	// replace is Replace in Files: its preview and its application (search_replace.go).
	replace       projectReplace
	history       localHistoryState
	comparePicker compareBranchPicker
	everywhere    everywhereSearch
	// everywhereSymbols is the workspace/symbol query the language servers answer (search_everywhere_lsp.go).
	everywhereSymbols everywhereSymbolState
	// everywherePlugins holds custom plugin Search Everywhere queries and decoded results (search_everywhere_plugins.go).
	everywherePlugins everywherePluginState
	// tree is the Project tool window's tree of the project folder.
	tree fileTree
	// layout is the state its trees had when the project last closed (layout_memory.go).
	layout savedProjectLayout
	// pluginViews are the plugin views the project's tool windows show, by window (plugin_view.go).
	pluginViews map[string]*pluginViewState
	// processViews are those a plugin draws in its own process (plugin_process_view.go).
	processViews map[string]*processViewState
	workflow     pluginWorkflowUI
	// build is the Run tool window's provider-backed instances and output.
	build buildState
	// lspWatch tracks the project's shared watch subscription for active language servers.
	lspWatch lspWorkspaceWatch
	// buildSessions are the build provider sessions the project started. They live beside build
	// rather than in it, so dropping the detected instances never overwrites sessions a background
	// task still holds or is closing.
	buildSessions buildRuntime
	// vcs is the state of the windows of the plugin version control providers (vcs.go).
	vcs vcsState
	// runConfigs are the run configurations Core resolved for the workspace.
	runConfigs runConfigState
	// links are the output link matchers and the answers for the lines shown.
	links outputLinkState
	// tests is the Tests tool window's run and decoded result tree.
	tests testState
	// debug is the Debug tool window's adapter session, breakpoints and stack.
	debug debugState
	// panels are the pages of the Run, Tests and Debug tool windows.
	panels runPanels
	// review holds the Git review dialogs: Push, stashes, worktrees and annotations.
	review gitReview
	// blame is the commit subjects the inline blame annotations show, kept per project.
	blame gitBlameSubjects
	// observe is the watch of the repository's Git metadata (see git_observation.go).
	observe gitObservation
	// autoFetch is the background fetch of the project's repositories (git_auto_fetch.go).
	autoFetch autoFetchState
	// ideAPI is the project's IDE API connection for plugins and MCP clients (ide_api.go).
	ideAPI ideAPIState
	// tasks is the status-bar popover listing active background tasks (background_tasks.go).
	tasks backgroundTasksState
	// pluginViewTabs are the editor tabs showing plugin tool window views (plugin_view_tab.go).
	pluginViewTabs pluginViewTabSet
	// Tool buttons outlive their bodies, including while the panel is hidden.
	toolBadges map[*pluginservice.ToolWindow]*pluginservice.ViewBadge
	// diffs are the Diff tabs of the editor area.
	diffs diffSet
	// viewers are the project's viewer tabs (viewer.go).
	viewers viewerSet
	// stash is the Commit tool window's Stash tab: the repository's stashes and the files of
	// the selected one.
	stash stashState
	// shelf is the Commit tool window's Shelf tab: the shelves Lithe keeps of the repository
	// and the files of the selected one (shelf.go).
	shelf shelfState
	// lineHistory is the editor's line history dialog (gitlinehistory.go).
	lineHistory lineHistoryState
	// nested is the repositories nested in the project folder (nested_repos.go).
	nested nestedState
	// rebase is the Rebase from Here dialog and the rebase session of the repository (git_rebase.go).
	rebase rebaseState
	// patch owns native patch exchange and the cancellable reviewed preview.
	patch gitPatchState
	// remotes is the Manage Remotes dialog (git_remotes.go).
	remotes gitRemotesState
	// tracking is the Branch Tracking & Push Targets dialog (git_tracking.go).
	tracking gitTrackingState
	// reflog is the Reflog dialog (git_reflog.go).
	reflog gitReflogState
	// gitHistory is the history actions of the log's commit menu and the merge, cherry-pick or
	// revert Git holds active (git_history.go).
	gitHistory           historyState
	fileTypeMappings     *projectFileTypeMappings
	lastEditorSession    *savedEditorSession
	hasLastEditorSession bool
}

// App is the state of the window.
type App struct {
	chooseScratchPath func(string, string) (string, error)
	// chooseBackgroundImage replaces the system's file picker for the workbench background in
	// tests; nil is the system's.
	chooseBackgroundImage func(app.OpenFileOptions) ([]string, error)
	recovery              *recoveryWriter
	recentFiles           recentFileState
	drafts                draftListState
	editorPreferences     core.EditorPreferences
	searchPreferences     core.SearchPreferences
	// clipboardImage and pasteDirectory replace, in tests, reading the clipboard's picture
	// and the cache folder a picture pasted into a terminal or a prompt is saved in
	// (terminal_paste_image.go, agents_attachments.go); nil is the system's.
	clipboardImage func() ([]byte, error)
	pasteDirectory func() (string, error)
	// debugAttach are the host and port fields of the Debug panel's attach form.
	debugAttach debugAttachFields
	// root is the window's page; dnd are its drag and drop gestures and focus the control
	// that is to have the keyboard once it is on screen (see FocusBind).
	root *ui.Page
	dnd  dragDrop
	// treeApps is the Open With submenu of a Project tree row (filetree_openin.go).
	treeApps treeApps
	// editorFocus is the document whose editor had the keyboard last frame; the file is
	// saved when the keyboard leaves it (document_autosave.go).
	editorFocus     int
	markdownEditing *markdownEditing
	// statusPath is the navigation path at the leading end of the status bar (status_path.go).
	statusPath statusPath
	// network holds the proxy settings' secret store seam and policy update generation (network.go).
	network networkState
	// savedBackground is the window background last offered to the store (window_background.go).
	savedBackground gfx.Color
	focus           focusTarget
	// Tests can supply a hosted port and trigger the initialize deadline.
	// Production leaves both nil.
	debugHostedPort        func(ctx context.Context, p *project, adapter debugAdapter) (int, error)
	debugInitializeTrigger <-chan struct{}
	// debugOperationWatch, when set by a test, replaces the monotonic deadline timer
	// for pending debug operations so timeouts fire deterministically.
	debugOperationWatch func(operationID string, timeout time.Duration, onTimeout func()) (stop func())
	kernel              Kernel
	store               *store.Store
	// startupPath is the project folder the window opens once it exists (Options.OpenPath).
	startupPath string
	startupFile string
	// startupLink is the lithe:// link the window shows once it exists (Options.Link).
	startupLink *core.CLILink
	// openingRoot tracks an in-flight local project open before openProjectWithTrust installs a.project.
	openingRoot string
	// newWindow is Options.NewWindow.
	newWindow        bool
	documentOnly     bool
	documentCommands map[string]bool
	now              func() time.Time
	// launches is the first workbench's inbox of handed launches (Options.Launches).
	launches *LaunchInbox
	// invalidator asks the window for a repaint. Every workbench of the window shares the one
	// the window was opened with (window_sessions.go).
	invalidator windowWake
	// sessions are the workbenches of the window, one for each project tab.
	sessions *windowSessions
	// window is the workbench's native window once it is open; fullscreen is whether it
	// fills its monitor, as the host last reported.
	window     *app.Window
	fullscreen bool
	// windowInactive is set while another window holds the keyboard, which greys the
	// selection of every list (theme.go applySelectionFocus).
	windowInactive bool
	// autoFetchChoices is Core's last plan of a background fetch, for the intervals and the
	// default the Git settings page offers (git_auto_fetch.go).
	autoFetchChoices core.GitAutoFetchPlan
	// autoFetchDisabled holds an immutable snapshot of settings.GitAutoFetchDisabledRepos
	// for lock-free reads by background auto-fetch goroutines.
	autoFetchDisabled atomic.Pointer[map[string]bool]
	// autoFetchReposSnap holds the active project's Git repositories for lock-free reads
	// from the settings window thread.
	autoFetchReposSnap atomic.Pointer[autoFetchRepoSnapshot]
	// memory is the memory monitor's last reading (memory_monitor.go).
	memory memoryState
	// backdrop is the window's background image, shared by its project tabs, and backdropOpen
	// is whether this workbench's stripe shows its popover (workbench_background.go).
	backdrop     *workbenchBackground
	backdropOpen bool
	// hiddenListOpen is whether the "…" button shows the list of the hidden stripe buttons
	// (chrome_view.go hiddenToolWindowsButton).
	hiddenListOpen bool
	// shownTitle is the system title last given to the window (window_title.go).
	shownTitle string
	// workspaceTitlePrefix caches the formatted Windows "Workspace N" prefix for the last
	// language and number so per-frame syncWindowTitle avoids formatting allocations.
	workspaceTitleLang   i18n.Language
	workspaceTitleNum    int
	workspaceTitlePrefix string
	// updates is the update check, download and install, which every tab of the window
	// shares (updates.go).
	updates *updater
	// updateInbox is this window's update inbox, claimed while the window runs so another
	// window installing an update can ask it to close (update_multi_window.go).
	updateInbox            *updateWindowInbox
	pluginAuto             *pluginAutoUpdater
	pluginRecommendations  *pluginRecommendationState
	disableRecommendations bool
	recommendationFetcher  func(ctx context.Context, sources []PluginRecommendationSource) ([]core.MarketplaceRecommendationCatalog, error)
	tasks                  taskQueue
	fileGitLookup          *fileGitMenuLookup
	fileVcsLookup          *fileVcsMenuLookup
	// languages are the languages the editor knows, made when the first file is opened.
	languages *syntax.Registry
	// diffGrammarResolver overrides resolvePathLanguage in loadDiffGrammar when set by tests.
	diffGrammarResolver    func(ctx context.Context, registry *syntax.Registry, path string) (string, *syntax.Syntax, bool)
	globalFileTypeMappings atomic.Pointer[[]core.FileTypeMapping]
	activeProjectMappings  atomic.Pointer[projectFileTypeMappings]
	// initialLanguageLoad lets early opens of unknown extensionless files wait for the
	// enabled language snapshot while the project restores known paths immediately.
	initialLanguageLoad atomic.Pointer[languageLoad]
	// pluginReloadGeneration numbers reloadPluginLanguages calls so stale completions are
	// dropped; pluginReloadMu serializes early language publication and visibility writes.
	pluginReloadGeneration atomic.Uint64
	pluginReloadMu         sync.Mutex

	settings        settings
	preferenceCache core.WorkbenchPreferenceCache
	// fonts is the font of each scope the settings name, worked out by applyFonts.
	fonts          appFonts
	systemLanguage i18n.Language
	// text is the catalog of the current language; theme and colors are the look
	// of the frame being painted.
	text   *i18n.Messages
	themes themeState
	theme  gfx.Theme
	colors palette

	// notice is the last message shown as a toast; notify sets it.
	notice string
	// notifications is the history of the notices, which the status bar's bell opens.
	notifications notificationCenter
	// overlay hosts the dialogs and the notice painted over the workbench.
	overlay overlayHost
	// instructions is the commit options' draft of the generation instructions
	// (ai_generation.go).
	instructions       aiInstructionsDraft
	generationRevision uint64 // Last settings-window edit applied on this App thread.
	// settingsWindow opens the settings window and keeps at most one open.
	settingsWindow *settingswindow.Controller
	// terminalPlugins are the enabled terminal providers (terminal_plugins.go).
	terminalPlugins terminalPlugins
	// pluginListings read the icons of installed plugins (plugin_listing_icons.go).
	pluginListings *pluginListings
	// pluginCommands are the ui.commands of the enabled plugins, which the command palette offers
	// (plugintools.go). Only the window thread reads or writes them.
	pluginCommands []pluginservice.ToolCommand
	// pluginCommitActions are the ui.commitActions of the enabled plugins, which the commit area
	// offers (plugin_commit_actions.go). Only the window thread reads or writes them.
	pluginCommitActions []pluginservice.CommitAction
	// startupSweep is the start-up question about processes an earlier run left behind (startup_sweep.go).
	startupSweep startupSweepState
	// stopGraceRequest numbers the requests for Core's stop time, so only the latest is applied.
	stopGraceRequest int
	// stopTime is Core's rule for the stop time once it was read (refreshStopGrace); the
	// settings window reads it from its own thread.
	stopTime atomic.Pointer[settingswindow.StopTime]
	// Console policies are read by process goroutines; the catalog by the settings window.
	consoleEncoding  atomic.Pointer[string]
	consoleEncodings atomic.Pointer[settingswindow.ConsoleEncodings]
	// agentVersionCheckOff mirrors settings.AgentVersionCheckOff for the AI management window's
	// own thread, which asks on opening the Agents page. Every tab shares the first workbench's,
	// since they share the window, so a choice made in any tab reaches it.
	agentVersionCheckOff *atomic.Bool
	// providerKeys stores global AI provider API keys in either Lithe's owner-only local file or
	// the platform keychain; every tab shares the first workbench's store with the AI window.
	providerKeys *credentials.ProviderKeyStore

	settingsSubscription     *settingsSubscription
	settingsPublication      *editorPreferencesPublication
	settingsBase             settings
	settingsAppGeneration    uint64
	settingsEditorGeneration uint64
	settingsDiskWriter       func(*store.Store, settings) (string, error)
	buildPrefs               buildprefs.LocalStore
	// plugins is the plugin stack, nil when the window was built without a plugin
	// kernel or without a writable plugin root.
	plugins *pluginservice.Service
	// searchPluginSource overrides plugins for Search Everywhere provider tests when non-nil.
	searchPluginSource pluginSearchSource
	// pluginIcons are the icons read from installed packages: read off the window thread,
	// looked up while drawing.
	pluginIcons pluginicons.Cache
	// buildOptionTexts keeps the build option translation files read per plugin package and language.
	buildOptionTexts buildOptionTextCache
	// pluginDownloads holds native temporary file leases for the open settings window.
	pluginDownloads     *marketplace.ArchiveSession
	pluginArchiveCache  marketplace.ArchiveCache
	pluginStartupCancel context.CancelFunc
	// prompts are the questions plugins ask the user, one sheet at a time.
	prompts pluginPrompts
	// pluginPages are the open pages of web tool windows by chrome identifier.
	pluginPages map[string]*pluginPage
	// previews are the web pages of the editor area: Markdown pages and file viewers.
	previews previewPages
	// checker is the checkerboard the native image viewers draw images over (viewer_image.go).
	checker checker
	// pluginState is what the settings window reads from its own thread about
	// installed plugins; it is replaced whole, never mutated in place.
	pluginState atomic.Pointer[map[string]settingswindow.PluginState]
	// pluginFacts is what the Installed tab shows about each installed plugin, in name order,
	// read from disk off the window thread.
	pluginFacts atomic.Pointer[[]settingswindow.PluginFacts]
	// The window thread orders background listings, which can finish out of order.
	pluginFactsRequest      uint64
	pluginExecutionRevision uint64
	// pluginDefaultExecution is the global default native run mode read from disk off the window
	// thread; nil means automatic.
	pluginDefaultExecution atomic.Pointer[core.NativeExecutionMode]
	// pluginNativeTrust is the set of plugins the user granted an always-trust grant for
	// native views, read from disk off the window thread so the plugin page can show a
	// revoke entry while painting.
	pluginNativeTrust atomic.Pointer[map[string]struct{}]
	// Discovery remains registered until its report is cleaned up, even after
	// this workbench closes its project or leaves the tab strip.
	pluginDiscoveryLaunches pluginLaunches
	// Provider launches can still be cleaning up after their project closes.
	buildProviderLaunches pluginLaunches
	// Providers remain owned here until native disposal succeeds.
	closingBuildProviders closingBuildProviders
	// pluginServerMu guards the language-server maps because a build provider
	// may attach to a shared session from a background model load.
	pluginServerMu sync.Mutex
	// aiKernel runs AI generation (ai_generation.go), nil when the window was built without one.
	aiKernel ai.Kernel
	// agentKernel runs agent sessions and records, nil when the window was built without one;
	// chat is the conversations with them (agent_chat.go).
	agentKernel *agents.Client
	chat        *agentchat.Chat
	// agentPlugins are the plugins the last configuration found agents in, and agentsRejected
	// the ones Core refused (agent_catalog.go).
	agentPlugins   []pluginservice.AgentPlugin
	agentsRejected []agents.Rejected
	// agentSettingsState is what the Agents settings page reads from its own thread
	// (settings_agents.go).
	agentSettingsState agentSettingsBridge
	// agentConfigureIssued numbers the agent configurations the window thread starts;
	// agentConfigureDone, guarded by agentConfigureMu, is the newest one handed to Core, so a
	// configuration started earlier never replaces a later one's catalog and consent.
	agentConfigureIssued uint64
	agentConfigureMu     sync.Mutex
	agentConfigureDone   uint64
	// agentPricesMu guards agentPricesAttempted so background models.dev price table refreshes
	// happen at most once per refresh interval even when agent configuration runs repeatedly.
	agentPricesMu        sync.Mutex
	agentPricesAttempted time.Time
	// inline is the editor's AI inline edit dialog (inlineedit.go).
	inline inlineEditState
	// ideAPIBridgeState lets the IDE Connection settings page reach the open project (settings_ide_api.go).
	ideAPIBridgeState ideAPIBridge
	// ideAPISessionsDeclared is whether a connection opened now declares the session tools; the
	// window thread sets it (refreshIDEAPISessionTools) and any goroutine opening one reads it.
	ideAPISessionsDeclared atomic.Bool
	// pluginServers are the language servers this window started, keyed by plugin.
	pluginServers map[string]*pluginServer
	// Native restart tokens prevent a late stop completion from restarting a
	// plugin that the user disabled or whose workspace has since closed.
	pluginServerRestarting map[string]*pluginServer
	pluginSettingsRestart  sync.Map
	// pluginServerLanguages maps a language to the plugin serving it, so opening a
	// second file does not resolve the provider again.
	pluginServerLanguages map[string]string
	// pluginServerStarting marks a language whose first start is in flight.
	pluginServerStarting map[string]bool
	// Preparations own cancellable starts until a real server takes over.
	pluginServerPreparations map[string]*pluginServerPreparation
	pluginServerRevision     uint64
	pluginServerChanges      map[string]uint64
	// pluginServerSuppressed marks plugins the user disabled or uninstalled while
	// a start was in flight, so the finished start is disposed instead of
	// registering a server the plugin no longer owns.
	pluginServerSuppressed map[string]bool
	// pluginServerFailed keeps the latest failed language server per language in
	// the open project so the status bar and menu show the failure and allow retry.
	pluginServerFailed map[string]*failedPluginServer
	// pluginServerNotifiedErrors tracks the last error message notified per
	// language in the current project so repeated opens do not spam duplicate toasts.
	pluginServerNotifiedErrors map[string]string
	// pluginServerActivation holds the opaque Core lsp.activationPolicy failure
	// history per language in the open project.
	pluginServerActivation map[string]*core.LSPActivationState
	pluginActivationEpoch  time.Time
	// lspActivationClock supplies a monotonic millisecond reading in tests.
	lspActivationClock func() uint64
	// pluginDiagnostics holds what each running language server published for
	// the files of the open project, keyed by plugin so stopping one server
	// withdraws only its own diagnostics.
	pluginDiagnostics    map[string]*plugindiag.Set
	rawPluginDiagnostics map[string]map[string][]core.PluginDiagnostic
	// buildDiagnostics holds decoded diagnostics per build instance ID, kept separate
	// from pluginDiagnostics so stopping a language server does not clear build results.
	buildDiagnostics map[string]*plugindiag.Set
	// semantics is the editor's pending and presented language answers.
	semantics            pluginSemantics
	preCommitAutomation  *preCommitAutomationRun
	preCommitStepTimeout time.Duration
	linkHover            linkHoverState
	contentOpen          *contentOpenRequest
	// editor holds the state of the editor features that are not part of the language
	// semantics: back/forward history, the outline, references and so on (editor_features.go).
	editor editorFeatures

	welcome welcomeState
	clone   cloneState
	// remote is the Remote Development window (remote.go).
	remote remoteState
	// remoteBundle, remoteAnchor and remoteAfter replace the server builds a connection sends,
	// the anchor of the remote workspaces' placeholders and the timers of their heartbeats and
	// reconnections (remote_workspace.go); tests set them.
	remoteBundle func() (remoteserver.Bundle, error)
	remoteAnchor func() (string, error)
	remoteAfter  func(time.Duration, func()) func() bool
	// remoteSecretStore replaces the platform secret store the kept host sessions are remembered
	// in (remote_close.go); tests set it.
	remoteSecretStore remoteconn.Secrets
	// gitAuth holds the questions of the Git operations the user started (git_auth.go).
	gitAuth    gitAuthState
	newProject newProjectState
	// generatorPlugins, projectToolLists and projectCommand replace the plugin
	// service, the toolchain discovery and the PATH lookup the New Project window
	// uses; tests set them.
	generatorPlugins func(context.Context) ([]pluginservice.GeneratorPlugin, error)
	projectToolLists func(context.Context, []string) (map[string]toolList, error)
	projectCommand   func(context.Context, string) (projectgen.Command, error)
	// pendingOpen is what a generator asked to open once its project is open.
	pendingOpen  pendingOpenFiles
	recent       []core.RecentProject
	recentWrites recentWrites
	// missing marks recent projects whose folder was gone when the list last changed.
	missing map[string]bool

	project *project
	// trustEveryWorkspace is Options.trustEveryWorkspace; tests of the trust flow clear it.
	trustEveryWorkspace bool
	// toolchainRoot is the open project's root, read by the settings window from
	// its own thread. Nil means no project is open.
	toolchainRoot          atomic.Pointer[string]
	nativeConfigProjectSeq uint64
	nativeConfigPublished  atomic.Pointer[nativeConfigPublished]
	// gitProject caches the open project's root, remote flag, and trust getter for lock-free
	// reads from the settings window thread. Nil means no project is open.
	gitProject atomic.Pointer[gitSettingsProject]
	// gitExecutable caches settings.GitExecutable for background Git requests.
	gitExecutable atomic.Pointer[string]
	// toolchainResolve is the execution-side selector; tests replace it to keep
	// workspace file reads out of the window. Production leaves it nil.
	toolchainResolve func(ctx context.Context, root, directory, tool, minimumVersion string) (core.ToolchainSelection, error)
	toolchainProbe   toolchain.ProbeFunc // nil uses the native version command.
	closingProject   bool
	documentWriter   func(string, []byte, []byte) error
	// documentLinkedWriter writes a hard-linked file the way the user chose for one save.
	documentLinkedWriter func(string, []byte, []byte, *documentio.HardLinkConsent) error
	documentCreator      func(string, []byte) error
	documentReader       func(string) ([]byte, error)
	// compareClipboardText reads the clipboard for Compare with Clipboard; nil uses app.ClipboardText.
	compareClipboardText func() (string, error)
	chrome               *chromeState
	shortcutUI           shortcutPresentation
	shortcutContexts     shortcutContextCache
	drag                 dragState
	title                titleState
	layout               layoutState
	// One pointer can reveal at most one sidebar row in this window.
	sidebarPreview sidebarPreviewState
	// layoutMemory keeps the sizes, tabs and tree states the user arranged (layout_memory.go).
	layoutMemory layoutMemory
	logView      logView
	// lineHistoryWidth is the width the user dragged the line history to, 0 while it follows the
	// editor, and lineHistoryResize the drag. Every project shares them.
	lineHistoryWidth  float32
	lineHistoryResize popoverResize
	// branch is the title bar's branch popup and the dialogs it opens.
	branch              branchState
	branchOrg           map[string]branchOrgPrefs
	branchOrgGen        map[string]branchOrgGen
	branchOrgProjectGen map[string]uint64
	// commitView is the Commit tool window's splitter and message input.
	commitView commitView
	// reviewMenu is the state of the Git tools menu in the Git tool window.
	reviewMenu reviewMenuState
	// worktreeView is the page of the Git tool window's Worktrees tab.
	worktreeView worktreeView
	// gitConsole keeps the Git commands every project of the window ran, for the Git tool
	// window's Console tab; consoleView is that tab's page.
	gitConsole     *core.GitConsole
	consoleView    consoleView
	searchView     searchView
	everywhereView everywhereView
	// problems is the Problems tool window's cached Core answer.
	problems   problemsView
	navigation navigationView
	// delays are how long the log waits before it acts on a selection or a filter.
	delays logDelays
	// locateMaxPages overrides the per-request git.historyLocate page budget in tests.
	locateMaxPages int
	// logPageLimit overrides logPageSize for paging and refresh-window tests.
	logPageLimit int
	// worktreePace is how reads of working-tree changes are paced (git_observation.go).
	worktreePace worktreePace
	// term is what the frame being painted declared for the terminals, and the gesture that
	// drags a terminal's tab (see terminal.go and tabdrag.go).
	term           terminalUI
	terminalDrains []terminalDrain
	// termZoom holds the debounced save timer for primary+wheel terminal font zoom
	// (see terminal_zoom.go).
	termZoom terminalZoomState
	// listShells finds the installed shells for the new-terminal menu and the Terminal
	// settings page. It runs off the window thread; tests replace it.
	listShells func() []localshell.Choice
	// openTerminal stands in for an installed terminal provider. Tests set it so
	// terminals start without a plugin package; nil uses the installed providers.
	openTerminal termview.OpenTerminal
	// softWrap says the open files wrap their long lines at the width of their group instead
	// of scrolling sideways. The switch at the end of each group's strip of tabs turns it on
	// and off for every file at once; it lasts until the client quits.
	softWrap bool
	// runWrap says the Run window's consoles break their long lines onto more rows instead of
	// ending them in an ellipsis. The switch in the console's toolbar turns it on and off for
	// every execution at once, as the Git console's does for that console; it lasts until the
	// client quits.
	runWrap bool

	// application is the running application the log window opens in; it is nil until
	// Run has started it.
	application *app.Application
	// logSink is the client's log and logs the controller of its window; both are nil
	// when the window was made without a log.
	logSink LogSink
	logs    *logwindow.Controller
	// unwatchDiagnostics stops the detailed-diagnostics switch reaching this workbench's plugin
	// sessions; it is nil when nothing watches it.
	unwatchDiagnostics func()
	// logWindowOpen replaces how the log window opens, for tests, which have no application.
	logWindowOpen func(op string) error
	// aiWindow is the controller of the AI management window (ai_window.go), the first
	// workbench's in every tab, nil without an agent kernel; aiAgents is the catalog it paints,
	// shared the same way. aiWindowOpen replaces how it opens, for tests.
	aiWindow     *aiwindow.Controller
	aiAgents     *aiWindowAgents
	aiWindowOpen func(page aiwindow.Page) error
	// pluginWindows opens the windows plugins draw themselves (plugin_application_window.go), the first
	// workbench's in every tab, and pluginWindowList are those the enabled plugins declare.
	// pluginWindowOpen replaces how one opens, for tests.
	pluginWindows    *pluginwindow.Controller
	pluginWindowList []pluginservice.ApplicationWindow
	pluginWindowOpen func(pluginservice.ApplicationWindow) error
	// pendingResume is a session the AI management window asked to resume in this tab's
	// project once it has opened.
	pendingResume pendingAgentResume
	// op is the user action the window thread is running (operation.go); only the window
	// thread reads or sets it.
	op operation
	// version is Options.Version.
	version string
	// shared is what the log, AI management and plugin windows read from their own threads: the
	// language and the look of the frame last painted.
	shared struct {
		text     atomic.Pointer[i18n.Messages]
		language atomic.Uint32
		dark     atomic.Bool
		// editorFont is the code editor's font as the plugins' processes are told of it (applyFonts).
		editorFont atomic.Pointer[pluginview.ProcessFont]
	}
}

// New makes the window's state and reads what the store kept.
func New(options Options) *App {
	languages := options.Languages
	if languages == nil {
		languages = app.PreferredLanguages()
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	a := &App{
		kernel:               options.Kernel,
		trustEveryWorkspace:  options.trustEveryWorkspace,
		network:              networkState{credentials: options.networkCredentials},
		documentWriter:       documentio.WriteGuarded,
		documentLinkedWriter: documentio.WriteGuardedLinked,
		documentCreator:      documentio.WriteMissing,
		documentReader:       readDocument,
		store:                options.Store,
		startupPath:          options.OpenPath,
		startupFile:          options.OpenFile,
		startupLink:          options.Link,
		launches:             options.Launches,
		newWindow:            options.NewWindow,
		documentOnly:         options.OpenFile != "",
		now:                  now,
		systemLanguage:       i18n.Detect(languages),
		chrome:               newChromeState(),
		layout:               newLayoutState(),
		missing:              map[string]bool{},
		logView:              newLogView(),
		commitView:           newCommitView(),
		delays:               defaultLogDelays,
		worktreePace:         defaultWorktreePace,
		aiKernel:             options.AIKernel,
		agentKernel:          options.AgentKernel,
		listShells:           localshell.InstalledShells,
	}
	if a.documentOnly {
		a.aiKernel = nil
		a.agentKernel = nil
		policy, err := a.kernel.CLIOpenTarget(context.Background(), "file")
		a.documentCommands = make(map[string]bool, len(policy.Commands))
		for _, id := range policy.Commands {
			a.documentCommands[id] = true
		}
		if err != nil {
			a.backgroundFailed("single_file_policy", err)
		}
	}
	a.gitConsole = core.NewGitConsole(a.gitConsoleChanged)
	// The settings are read before the log sink is in place; a failure is recorded below, once
	// it is. The first window first restores the settings an update to another channel asked
	// to bring back (update_snapshots.go).
	finishSettings := a.beginSettings(options.first)
	var restoreErr, settingsErr error
	initial, editor := a.settingsPublication.publishedSnapshot()
	seededFromPublication := initial.generation > 0
	if seededFromPublication {
		a.settings = initial.values
		a.settingsAppGeneration = initial.generation
	} else {
		_, restoreErr = restorePendingSettings(a.store, buildinfo.InstalledChannel(), options.Version)
		_, settingsErr = a.store.Load(settingsFile, &a.settings)
		if settingsErr != nil {
			a.settings = settings{}
		}
		a.settingsAppGeneration = 1
	}
	consoleEncoding := a.settings.ConsoleEncoding
	a.consoleEncoding.Store(&consoleEncoding)
	gitExecutable := strings.TrimSpace(a.settings.GitExecutable)
	a.gitExecutable.Store(&gitExecutable)
	a.settings.GitAutoFetchDisabledRepos = normalizeAutoFetchDisabledRepos(a.settings.GitAutoFetchDisabledRepos)
	a.syncAutoFetchDisabledSnapshot()
	if options.first != nil {
		a.agentVersionCheckOff = options.first.agentVersionCheckOff
	} else {
		a.agentVersionCheckOff = new(atomic.Bool)
		a.agentVersionCheckOff.Store(a.settings.AgentVersionCheckOff)
		if dir, err := a.agentDataDirectory("agent-library"); err == nil && a.providerKeys == nil {
			a.providerKeys = credentials.NewProviderKeyStore(
				filepath.Join(dir, "ai-provider-keys.json"),
				nil,
				a.settings.ProviderKeyStorage,
			)
		}
	}
	// A value of a shape this version cannot take leaves only its own setting on the default;
	// the rest loaded. It is logged below with the failures, and the notice tells it is kept.
	var settingsUnread error
	if !seededFromPublication {
		settingsUnread = a.store.Unread(settingsFile)
		a.settings.Keymap = shortcuts.Normalize(a.settings.Keymap)
	}
	a.gitConsole.RecordQueries(a.settings.GitConsole.QueryCategories())
	if editor.generation > 0 {
		a.editorPreferences = editor.resolved
		a.settingsEditorGeneration = editor.generation
	} else {
		a.loadEditorEssentials()
		a.settingsEditorGeneration = 1
	}
	a.settingsBase = a.settings.clone()
	a.network.networkQueue = &a.settingsSaveState().network
	finishSettings()
	a.initRecovery()
	applyInterfaceFont(a.settings.InterfaceWeight)
	a.applyFonts()
	a.searchView.delay = -1
	a.everywhereView.delay = -1
	a.version = options.Version
	if options.first != nil {
		a.backdrop = options.first.backdrop
	} else {
		a.backdrop = &workbenchBackground{}
	}
	a.text = i18n.For(a.language())
	a.applyLook(a.settings.Theme)
	a.publishSharedText()
	a.shared.dark.Store(a.colors.Dark)
	if first := options.first; first != nil {
		// Another project tab: the window, its log window and its process ledger are the first
		// workbench's.
		a.sessions = first.sessions
		a.invalidator = first.invalidator
		a.application, a.window, a.fullscreen = first.application, first.window, first.fullscreen
		a.logSink, a.logs = first.logSink, first.logs
		a.aiWindow, a.aiAgents = first.aiWindow, first.aiAgents
		a.pluginWindows = first.pluginWindows
		a.updates = first.updates
		a.pluginAuto = first.pluginAuto
		a.pluginRecommendations = first.pluginRecommendations
		a.pluginListings = first.pluginListings
	} else {
		a.sessions = newWindowSessions(a, options)
		a.updates = newUpdater(a.settings)
		a.pluginAuto = &pluginAutoUpdater{enabled: a.settings.AutoUpdatePlugins}
		a.pluginRecommendations = newPluginRecommendationState()
		a.invalidator = windowWake{invalidator: new(app.Invalidator)}
		a.aiAgents = new(aiWindowAgents)
		a.aiWindow = a.newAIWindow()
		a.pluginWindows = a.newPluginWindows()
	}
	a.chat = a.newAgentChat()
	a.disableRecommendations = options.DisablePluginRecommendations
	a.recommendationFetcher = options.PluginRecommendationFetcher
	if options.Logs != nil && options.first == nil {
		a.logSink = options.Logs
		version := options.Version
		a.logs = logwindow.NewController(logwindow.WindowOptions{
			Options: logwindow.Options{
				Source: options.Logs,
				Kernel: options.LogKernel,
				Store:  options.Store,
				Now:    now,
				Environment: func() core.LogEnvironment {
					return core.LogEnvironment{AppVersion: version, OsVersion: runtime.GOOS, Architecture: runtime.GOARCH}
				},
			},
			Text:       a.shared.text.Load,
			Dark:       a.shared.dark.Load,
			Appearance: a.themeSnapshot,
			Shortcut:   logsShortcut,
		})
	}
	if options.first == nil && a.sessions != nil && a.sessions.workspaceNumberErr != nil {
		a.backgroundFailed("workspace_number", a.sessions.workspaceNumberErr)
		a.sessions.workspaceNumberErr = nil
	}
	if a.store != nil && options.first == nil {
		// Processes started from now on are recorded in the preferences' ledger (startup_sweep.go).
		processledger.Activate(a.store.Dir())
		processledger.SetTrackFailed(func(err error) {
			a.backgroundFailedIn(context.Background(), "process_ledger", err)
		})
	}
	if settingsErr != nil {
		a.storedStateFailed("settings", settingsErr)
	} else if settingsUnread != nil {
		a.storedStateFailed("settings", settingsUnread)
	}
	if restoreErr != nil {
		a.backgroundFailed("update_snapshot", restoreErr)
	}
	a.applyNetwork()
	a.loadSearchPreferences()
	a.loadGlobalFileTypeMappings()
	if options.first == nil {
		a.pluginListings = a.newPluginListings()
	}
	if !a.documentOnly {
		a.openPlugins(options)
	}
	a.settingsWindow = a.newSettingsWindow()
	if options.first != nil {
		a.refreshRecent()
	} else if !a.documentOnly {
		a.loadRecent()
	}
	a.loadChrome()
	a.loadLayoutMemory()
	if options.first == nil && a.store != nil {
		a.restoreBackground()
		if !seededFromPublication {
			if settingsErr == nil {
				// After the background is restored: the notice saves the settings, which would
				// otherwise save no background.
				a.noticeUnknownSettings()
			} else {
				a.noticeUnreadableSettings()
			}
		}
	}
	if a.providerKeys != nil && !seededFromPublication {
		// The saved mode is known now: finish a key storage switch an interruption left behind.
		store := a.providerKeys
		a.background(nil, pluginStateTimeout, func(ctx context.Context) func(*App) {
			if err := store.Resume(ctx); err != nil {
				return func(a *App) { a.backgroundFailed("provider_key_storage_resume", err) }
			}
			return nil
		})
	}
	return a
}

// openPlugins assembles the plugin stack.
//
// A window without a plugin kernel, or one whose platform data directory cannot be
// resolved, runs without plugins instead of refusing to start: nothing else in the
// workbench depends on them, and a start-up failure here would take the whole client
// down over an optional feature.
func (a *App) openPlugins(options Options) {
	if options.PluginKernel == nil {
		return
	}
	root := options.PluginRoot
	if root == "" {
		resolved, err := pluginpkg.DefaultRoot()
		if err != nil {
			a.operationFailed("plugin_root", err)
			return
		}
		root = resolved
	}
	open := pluginservice.Open
	if options.first != nil {
		open = pluginservice.OpenAnother
	}
	service, err := open(options.PluginKernel, a.store, root)
	if err != nil {
		a.operationFailed("plugin_open", err)
		return
	}
	a.plugins = service
	cache, cacheErr := marketplace.UserArchiveCache()
	if cacheErr != nil {
		a.backgroundFailed("plugin_archive_cache", cacheErr)
	}
	a.pluginArchiveCache = cache
	service.Backend.SetInitializeTimeout(options.PluginInitializeTimeout)
	service.Backend.SetToolResolver(a.resolveBackendTool)
	service.Backend.SetToolEntryResolver(a.resolveBackendToolEntry)
	service.Backend.SetLogFacts(a.recordEngineFact)
	service.Backend.SetTraceFailed(a.traceFailed)
	service.Backend.SetHostAPIFailed(func(ctx context.Context, stage string, err error) {
		switch stage {
		case pluginbackend.HostAPIStageDescribe:
			a.backgroundFailedIn(ctx, "plugin_host_api_describe", err)
		default:
			a.backgroundFailedIn(ctx, "plugin_host_api_authorize", err)
		}
	})
	a.watchDiagnostics()
	service.LanguageTool = a.resolveLanguageTool
	service.LogDirectory = a.pluginLogDirectory
	service.RecordFailed = a.pluginOperationRecordFailed
	service.LedgerFailed = func(ctx context.Context, err error) {
		a.backgroundFailedIn(ctx, "process_ledger", err)
	}
	service.RunCleanupFailed = func(ctx context.Context, err error) {
		a.backgroundFailedIn(ctx, "run_temporary_cleanup", err)
	}
	service.TempCleanupFailed = func(ctx context.Context, err error) {
		a.backgroundFailedIn(ctx, "language_server_temporary_cleanup", documentLogError(err))
	}
	service.StateRetentionFailed = func(ctx context.Context, err error) {
		a.backgroundFailedIn(ctx, "language_server_state_retention", documentLogError(err))
	}
	if err := service.StartupLeftoversError(); err != nil {
		a.backgroundFailed("process_ledger_leftovers", err)
	}
	if err := service.HostSecretError(); err != nil {
		a.backgroundFailed("plugin_host_secret", documentLogError(err))
	}
	service.ToolchainIssue = func(ctx context.Context, err error) {
		a.backgroundFailedIn(ctx, "toolchain_provider_discovery", err)
	}

	service.BuildConfigurationIssue = func(ctx context.Context, err error) {
		a.backgroundFailedIn(ctx, "plugin_build_configuration_watch", documentLogError(err))
	}
	service.WorkspaceWatchIssue = func(ctx context.Context, err error) {
		a.backgroundFailedIn(ctx, "plugin_workspace_watch", documentLogError(err))
	}
	service.RuntimeIssue = a.recordPluginRuntimeIssue
	service.ContextIssue = func(ctx context.Context, err error) {
		a.backgroundFailedIn(ctx, "plugin_workspace_context_refresh", err)
	}
	service.BackendIssue = func(ctx context.Context, err error) {
		a.backgroundFailedIn(ctx, "plugin_backend_serve", err)
	}
	service.OnSearchProvidersChanged = a.everywhereRefreshPluginTabs
	service.SetRuntimeLanguage(a.language().Code())
	if service.Host != nil {
		service.Host.SetIdlePolicy(pluginservice.DefaultBackendIdleTimeout, a.canIdleStopPluginBackend)
	}
	if err := service.AttachWorkbench(pluginWorkbench{app: a}); err != nil {
		a.operationFailed("plugin_host_services", err)
	}
	a.wirePluginRuns()
}

// canIdleStopPluginBackend reports whether pluginID has no live agent sessions preventing its
// idle backend process from being stopped and restarted on demand later.
func (a *App) canIdleStopPluginBackend(pluginID string) bool {
	if a.agentKernel == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	sessions, err := a.agentKernel.Sessions(ctx)
	if err != nil {
		// log-exempt: 用户取消：退出或调用方取消会话列表探测时不记录后台失败。
		if errors.Is(err, context.Canceled) {
			return false
		}
		a.backgroundFailedIn(ctx, "plugin_backend_idle_probe", err)
		return false
	}
	for _, session := range sessions {
		if session.PluginID == pluginID {
			return false
		}
	}
	return true
}

// Run shows the window and returns when it is closed.
func (a *App) Run() error {
	app.SetNativeAppearance(nativeAppearance(a.settings.Theme))
	stop := app.WatchSystemAppearance(a.systemAppearanceChanged)
	defer stop()
	faulted := a.watchFaults()
	defer app.SetFaultHandler(nil)
	// app.Run opens a bare window that never paints; the window with the frame callbacks
	// is opened by the application.
	err := app.RunApplication(func(application *app.Application) error {
		a.application = application
		// System Quit bypasses window close requests unless it is intercepted here.
		application.OnQuitRequest(a.sessions.closeAll)
		window, err := application.OpenWindow(a.Config(), nil)
		if err != nil {
			return err
		}
		a.window = window
		a.syncWindowTitle()
		// Viva queues Finder events during startup. Register after the window is
		// ready so even the first delivered document has an owned session and wake.
		application.OnOpenFile(func(path string) {
			// The tab shown when the event arrives opens it, so its notice is seen.
			a.post(func(a *App) { a.sessions.active.openSystemDocument(path) })
		})
		// macOS opens a lithe:// link with an event, whether it started Lithe for the link or
		// Lithe was running; other systems start Lithe with the link as its argument, which the
		// start hands to a running copy. Viva queues the event like Finder's documents.
		application.OnOpenURL(func(url string) {
			a.post(func(a *App) { a.sessions.active.receiveSystemLink(url) })
		})
		// Launches queued while the window opened are applied, in order, like Finder events.
		a.attachLaunches()
		a.openStartupLink()
		a.startUpdateInbox()
		a.startUpdates()
		a.loadAutoFetchChoices()
		a.startPluginInventory()
		// Core's stop time applies to every process stopped from now on, and Core decides what an
		// earlier run left behind; both need the window, which delivers their answers.
		if !a.documentOnly {
			a.refreshStopGrace()
			a.refreshConsoleEncodings()
			a.planStartupSweep()
		}
		// Development builds mark the Dock icon without changing the product name in the UI.
		if buildinfo.Development {
			application.SetDockBadge(a.text.App.DevBadge)
		}
		return nil
	})
	// The next start opens its own window rather than one this shutdown would drop.
	a.closeLaunches()
	a.stopUpdateInbox()
	if a.pluginStartupCancel != nil {
		a.pluginStartupCancel()
	}
	a.stopPluginAutoUpdates()
	a.windowLoopEnded(err, faulted.Load())
	a.shutdownSessions()
	if err := a.sessions.releaseWorkspaceNumber(); err != nil {
		a.backgroundFailed("workspace_number_release", err)
	}
	if a.kernel != nil {
		// Every tab shares the kernel: this ends the remote sessions no closed project ended,
		// such as one the Remote Development window had open, and refuses new ones.
		ctx, cancel := context.WithTimeout(context.Background(), remoteCloseAllTimeout)
		if _, err := a.kernel.RemoteCloseAll(ctx); err != nil {
			a.backgroundFailed("remote_close_all", remoteLogError(err))
		}
		cancel()
	}
	if a.logs != nil {
		a.logs.Wait()
	}
	if a.aiWindow != nil {
		a.aiWindow.Wait()
	}
	a.pluginWindows.Wait()
	return err
}

const (
	// Give plugin shutdown calls their own deadline before abandoning the final wait.
	shutdownWait          = pluginServerStopTimeout + 5*time.Second
	shutdownWaitOperation = "workbench_shutdown_wait"
)

// shutdownSessions runs after Viva returns, when no window can deliver a save or
// confirmation callback. The normal close requests finish those steps while the
// window is alive. Any project still present here needs resource teardown and
// recovery checkpoints for its unsaved documents.
func (a *App) shutdownSessions() {
	sessions := a.sessions.everyOne()
	for _, session := range sessions {
		session.unsubscribeSettings()
		session.stopWatchingDiagnostics()
		session.stopLSPLog()
		session.closingProject = false
		if p := session.project; p != nil {
			session.disposeProject(p)
		}
		session.closePluginDownloads()
		if session.plugins != nil && session.plugins.Runs != nil {
			runs := session.plugins.Runs
			// End runs that no project owned and refuse new ones during shutdown.
			session.background(nil, 0, func(context.Context) func(*App) {
				runs.StopAll()
				return nil
			})
		}
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, session := range sessions {
			session.wait()
		}
	}()
	timer := time.NewTimer(shutdownWait)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		a.backgroundFailed(shutdownWaitOperation, context.DeadlineExceeded)
	}
}

// watchFaults has Viva hand each panic it recovers in a callback to the client's log, as
// app.runtime.panic_interrupted under the boundary viva:<where>. Viva calls the handler on the
// panicking thread, which may hold the framework's locks, so it only records and sets the
// returned flag; Run removes the handler when the window loop ends. Without a log that records
// panics the flag stays false.
func (a *App) watchFaults() *atomic.Bool {
	faulted := new(atomic.Bool)
	if record := a.faultRecorder(faulted); record != nil {
		app.SetFaultHandler(record)
	}
	return faulted
}

// faultRecorder is the fault handler watchFaults installs: it records the fault in the client's
// log and sets faulted. It is nil without a log that records panics.
func (a *App) faultRecorder(faulted *atomic.Bool) func(app.Fault) {
	sink, ok := a.logSink.(panicSink)
	if !ok {
		return nil
	}
	return func(fault app.Fault) {
		faulted.Store(true)
		sink.RecordPanic("viva:"+fault.Where, fault.Message, fault.Stack)
	}
}

// windowLoopEnded logs the error the window loop ended with, as app.window.loop_failed. When
// Viva recovered a panic during the loop the error is the one that panic caused, which is
// already logged.
func (a *App) windowLoopEnded(err error, faulted bool) {
	if err == nil {
		return
	}
	if faulted {
		// log-exempt: 同一次失败已经记录过：Viva 恢复的 panic 已经记成 app.runtime.panic_interrupted，窗口循环返回的就是它造成的错误。
		return
	}
	a.emitAs("", core.LevelError, "app.window.loop_failed", core.LogErrorFields(err))
}

// systemAppearanceChanged hands the system event to the workbench thread before
// publishing the effective palette to its other windows.
func (a *App) systemAppearanceChanged() {
	a.post(func(a *App) {
		if a.settings.Theme != themeSystem {
			return
		}
		a.applyLook(themeSystem)
		a.shared.dark.Store(a.colors.Dark)
		if a.settingsWindow != nil {
			a.settingsWindow.Invalidate()
		}
		if a.logs != nil {
			a.logs.Invalidate()
		}
		if a.aiWindow != nil {
			a.aiWindow.Invalidate()
		}
		a.pluginWindows.Invalidate()
	})
}

// closed releases auxiliary windows. Project close requests run before OnClosed,
// and shutdownSessions takes care of projects left over when the loop returns.
func (a *App) closed() {
	a.shortcutUI = shortcutPresentation{}
	a.shortcutContexts = shortcutContextCache{}
	a.stopTerminalZoomSave()
	a.unsubscribeSettings()
	a.closeClone()
	a.closeNewProject()
	a.closeSettingsWindow()
	a.stopUpdates()
}

// openLogs shows the log window.
func (a *App) openLogs() { a.showLogs("") }

// showLogs shows the log window, narrowed to the records of op when op is not empty. The
// window is opened from the queue drained in OnWake, not from the paint or the event that
// asked for it, because opening a window while this one is painting is not allowed.
func (a *App) showLogs(op string) {
	if a.logs == nil {
		// The client runs without a log writer, so there is nowhere to record this: a failure
		// of the writer itself is never written through the writer.
		a.notifyError(a.text.Title.LogsUnavailable)
		return
	}
	a.post(func(a *App) {
		if err := a.openLogWindow(op); err != nil {
			a.operationFailed("log_window_open", err)
			a.notifyError(a.text.Errors.LogsFailed(err.Error()))
		}
	})
}

// openLogWindow opens the log window in the application, on the records of op when op is not
// empty. It runs on the window thread.
func (a *App) openLogWindow(op string) error {
	if a.logWindowOpen != nil {
		return a.logWindowOpen(op)
	}
	if a.application == nil {
		return nil
	}
	if op == "" {
		return a.logs.Open(a.application)
	}
	return a.logs.OpenOperation(a.application, op)
}

// emit writes one of the window's own events to the client's log, when there is one, under the
// user action in progress. It reads the window thread's state: a goroutine records with emitIn.
func (a *App) emit(level core.LogLevel, event string, fields map[string]any) {
	a.emitAs(a.op.id, level, event, fields)
}

// emitIn writes one of the window's own events from any goroutine, under the user action ctx
// belongs to (core.OriginOf), for work that runs off the window thread.
func (a *App) emitIn(ctx context.Context, level core.LogLevel, event string, fields map[string]any) {
	a.emitAs(core.OriginOf(ctx).Operation, level, event, fields)
}

// emitAs writes one event under op; empty op means the event belongs to no action.
func (a *App) emitAs(op string, level core.LogLevel, event string, fields map[string]any) {
	if a.logSink != nil {
		a.logSink.Emit(level, event, op, fields)
	}
}

// recordEngineFact writes a catalog fact Core attached to a plugin session's runtime event:
// a language server's stderr line or logMessage, a provider's lifecycle, a session's exit.
// Core chose the event and already checked and redacted its fields against the catalog, so
// the window adds nothing; the writer checks it again on the way out. Engine facts belong to
// no user action. It is safe from any goroutine.
func (a *App) recordEngineFact(level core.LogLevel, event string, fields map[string]any) {
	a.emitAs("", level, event, fields)
}

// traceFailed records that Core refused to switch the upstream trace of a plugin session the
// way detailed diagnostics were last turned. The runner reports one refusal per choice, so a
// broken kernel cannot flood the log. It is safe from any goroutine.
func (a *App) traceFailed(err error) {
	a.emitAs("", core.LevelWarn, "app.logging.diagnostics_failed", core.LogErrorFields(err))
}

// watchDiagnostics makes the upstream trace of this workbench's plugin sessions follow the
// detailed-diagnostics switch of the client's log: the sessions running when it turns, and
// those started while it is on, as Core's logging contract asks. Without a log that tells
// the switch, or without plugins, the trace stays off.
func (a *App) watchDiagnostics() {
	a.stopWatchingDiagnostics()
	sink, ok := a.logSink.(diagnosticsWatchSink)
	if !ok || a.plugins == nil {
		return
	}
	a.unwatchDiagnostics = sink.WatchDiagnostics(a.plugins.Backend.SetDetailedDiagnostics)
}

// stopWatchingDiagnostics stops the plugin sessions of this workbench following the
// detailed-diagnostics switch; it runs once the workbench is done with them.
func (a *App) stopWatchingDiagnostics() {
	if a.unwatchDiagnostics != nil {
		a.unwatchDiagnostics()
		a.unwatchDiagnostics = nil
	}
}

// pluginLogDirectory is the ${logDir} of a process started for pluginID: this log session's
// plugins/<id>/files directory, whose files retention and Clear Logs treat like the
// session's own. It is empty when the client runs without a log store, and when the
// directory cannot be made, which is recorded; the process then starts without one. It is
// safe from any goroutine.
func (a *App) pluginLogDirectory(ctx context.Context, pluginID string) string {
	sink, ok := a.logSink.(pluginFileSink)
	if !ok {
		return ""
	}
	directory, err := sink.PluginFilesDirectory(ctx, pluginID)
	if err != nil {
		a.backgroundFailedIn(ctx, "plugin_log_directory", documentLogError(err))
		return ""
	}
	return directory
}

// pluginOperationRecordFailed records that Core refused, or could not queue, the result of a
// declarative plugin contribution the window ran. It is safe from any goroutine.
func (a *App) pluginOperationRecordFailed(ctx context.Context, err error) {
	a.backgroundFailedIn(ctx, "plugin_operation_record", err)
}

// actionSurface is the part of the window a user action was started from. The set is closed:
// it is the list the catalog gives for the surface field of app.action.performed, and the
// test that checks every logging call against the kernel rejects a value outside it.
type actionSurface string

// The surfaces, written as the catalog's tokens. Each one is typed, so performed cannot be
// handed a bare string.
const (
	// surfaceMenu is a menu bar menu, the compact menu, or a drop-down opened from a menu
	// button.
	surfaceMenu actionSurface = "menu"
	// surfaceShortcut is a key binding.
	surfaceShortcut actionSurface = "shortcut"
	// surfacePalette is a command picked in Search Everywhere.
	surfacePalette actionSurface = "palette"
	// surfaceToolbar is a control on the title bar.
	surfaceToolbar actionSurface = "toolbar"
	// surfaceButton is a control clicked in a panel, tool window, sheet or dialog: a button, a
	// link, a list row or a gutter mark.
	surfaceButton actionSurface = "button"
	// surfaceContextMenu is a menu opened with a secondary click or from a "more" button on
	// an item.
	surfaceContextMenu actionSurface = "context_menu"
	// surfaceNotification is a button on a notification.
	surfaceNotification actionSurface = "notification"
	// surfacePlugin is a plugin backend asking the host to do the action.
	surfacePlugin actionSurface = "plugin"
	// surfaceDragDrop is a drop of a dragged file, tab or tree item.
	surfaceDragDrop actionSurface = "drag_drop"
	// surfaceLaunch is a later start of Lithe, from the command line or a desktop shortcut,
	// that handed its launch to this window (launch_handoff.go).
	surfaceLaunch actionSurface = "launch"
)

// performed logs that the user started the action with the stable id from surface; the id is
// never a localized title. It starts the action's operation
// (operation.go): what the action records and the Core requests it sends share its op.
func (a *App) performed(action string, surface actionSurface) {
	a.op = operation{id: core.NewOperation(), trigger: action}
	a.emit(core.LevelInfo, "app.action.performed", map[string]any{"action": action, "surface": string(surface)})
}

// performedIn logs an action the user started in a window other than this one, such as the
// settings window, from the goroutine that runs it. It never touches the window thread's
// operation: the action's operation travels in the returned context, under which the work
// records its events (emitIn) and sends its Core requests.
func (a *App) performedIn(ctx context.Context, action string, surface actionSurface) context.Context {
	id := core.NewOperation()
	a.emitAs(id, core.LevelInfo, "app.action.performed", map[string]any{"action": action, "surface": string(surface)})
	return core.WithOrigin(ctx, core.Origin{Operation: id, Trigger: action})
}

// chromeSurface is the surface a click on the rearrangeable button of catalog item index
// comes from: the toolbar while the button sits in the title bar, a button on a stripe.
func (a *App) chromeSurface(index int) actionSurface {
	if a.chrome.zoneOf(index).surface() == surfaceTitle {
		return surfaceToolbar
	}
	return surfaceButton
}

// titleBarHeight is the native window controls' fixed reservation and the regular
// title bar height. Only the project's Viva row changes with display density.
const titleBarHeight = 40

// language is the language the window is shown in.
func (a *App) language() i18n.Language {
	if language, ok := i18n.Parse(a.settings.Language); ok {
		return language
	}
	return a.systemLanguage
}

// setLanguage switches the window to a stored i18n code; empty follows the system.
func (a *App) setLanguage(code string) {
	if a.settings.Language == code {
		return
	}
	a.settings.Language = code
	a.applyLanguage()
	a.saveSettings()
}

func (a *App) applyLanguage() {
	a.text = i18n.For(a.language())
	a.publishSharedText()
	if a.plugins != nil {
		a.plugins.SetRuntimeLanguage(a.language().Code())
	}
	if a.settingsWindow != nil {
		a.settingsWindow.Invalidate()
	}
	if a.logs != nil {
		a.logs.Invalidate()
	}
	if a.aiWindow != nil {
		a.aiWindow.Invalidate()
	}
	a.pluginWindows.Invalidate()
}

// setTheme switches the look of the window.
func (a *App) setTheme(choice themeChoice) {
	if a.settings.Theme == choice {
		return
	}
	a.settings.Theme = choice
	a.applyTheme(choice)
	a.saveSettings()
}

func (a *App) applyTheme(choice themeChoice) {
	app.SetNativeAppearance(nativeAppearance(choice))
	a.applyLook(choice)
	a.shared.dark.Store(a.colors.Dark)
	if a.settingsWindow != nil {
		a.settingsWindow.Invalidate()
	}
	if a.logs != nil {
		a.logs.Invalidate()
	}
	if a.aiWindow != nil {
		a.aiWindow.Invalidate()
	}
	a.pluginWindows.Invalidate()
}

func (a *App) reportSettingsSave(backup string, err error) {
	if backup != "" {
		a.noticeSettingsBackup(backup)
	}
	if err != nil {
		a.notifyError(a.text.Errors.SaveFailed(err.Error()))
	}
}

// resetLayout puts every rearrangeable button back where the catalog puts it.
func (a *App) resetLayout() { a.reduceChrome(core.ResetChrome()) }

// hideEntry takes the stripe button of catalog item index off its stripe. The kernel keeps its
// zone and position and closes its tool window; the background button's popover closes with
// it, because it hangs off the button.
func (a *App) hideEntry(index int) {
	id := a.chrome.catalog[index].id
	if id == itemToolWindows {
		// The "…" button is the way back to the hidden buttons (chromeState.apply).
		return
	}
	if id == itemBackground {
		a.backdropOpen = false
	}
	a.reduceChrome(core.SetChromeHidden(id, true))
}

// showEntry puts the hidden stripe button of catalog item index back where it was and, when
// open is set, opens what the button opens, as a click on it does: its tool window, or the
// background button's popover. A tool window that is already open, from a shortcut, stays
// open.
func (a *App) showEntry(index int, open bool) {
	it := a.chrome.catalog[index]
	a.reduceChrome(core.SetChromeHidden(it.id, false))
	if !open || a.chrome.isHidden(index) {
		// The kernel refused, which reduceChrome reported.
		return
	}
	switch {
	case it.id == itemBackground:
		a.backdropOpen = true
	case it.panel && !a.chrome.isOpen(index):
		a.activate(index)
	}
}

// activate is a click on the rearrangeable button of catalog item index: a tool
// button opens or closes its tool window, the settings button opens or closes its menu
// and the commands that need a provider that is not connected yet say so.
func (a *App) activate(index int) {
	it := a.chrome.catalog[index]
	switch {
	case it.panel:
		a.reduceChrome(core.ToggleChrome(it.id))
		if it.id == itemFind && a.chrome.isOpen(index) {
			a.searchView.focus = true
		}
	case it.id == itemTitleSettings:
		a.title.gearOpen = !a.title.gearOpen
		a.title.projectOpen, a.title.runConfigOpen = false, false
		a.closeBranches()
	case it.id == itemRunConfig:
		if a.title.runConfigOpen {
			a.title.runConfigOpen = false
		} else if a.project != nil {
			a.openRunConfigMenu()
		}
	case it.id == itemTitleRun:
		a.titleRun(a.project)
	case it.id == itemTitleDebug:
		a.titleDebug(a.project)
	case it.id == itemTitleSearch:
		if a.project != nil {
			a.performed("workspace.searchEverywhere.open", a.chromeSurface(index))
			a.openEverywhere(a.project)
		}
	case it.id == itemCaret:
		if a.project != nil {
			a.openNavigation(a.project)
		}
	case it.id == itemLSP:
		if a.project != nil {
			a.editor.lsp.menu = !a.editor.lsp.menu
		}
	case it.id == itemMemory:
		a.toggleMemoryDetails()
	case it.id == itemEncoding:
		if a.project != nil && a.project.selectedDocument(a.project.docs.group) != nil {
			a.editor.encoding.open = !a.editor.encoding.open
		}
	case it.id == itemIndent:
		a.toggleIndentation(a.selectedEditorDocument())
	case it.id == itemEOL:
		a.toggleLineEnding(a.selectedEditorDocument())
	case it.id == itemLock:
		a.toggleReadOnly(a.selectedEditorDocument())
	}
}

// hidePanel closes the tool window open in a slot.
func (a *App) hidePanel(s slot) {
	if index := a.chrome.open[s]; index >= 0 {
		a.reduceChrome(core.SetChromeOpen(a.chrome.catalog[index].id, false))
	}
}

// chooseProject asks for a project folder and opens it; surface is where the user asked.
// The system dialog runs off the window thread so the window keeps painting behind it.
func (a *App) chooseProject(surface actionSurface) {
	title := a.text.Welcome.OpenDialogTitle
	a.background(nil, 0, func(context.Context) func(*App) {
		path, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: title})
		return func(a *App) {
			switch {
			case errors.Is(err, app.ErrCanceled):
			case err != nil:
				a.operationFailed("project_open_dialog", err)
				a.notifyError(a.text.Errors.OpenFailed(err.Error()))
			default:
				a.performed("workspace.open", surface)
				a.openProject(path)
			}
		}
	})
}

// openProjectHere opens the folder at path as the project of the window, replacing the
// one that was open. openProject first asks where to open it.
func (a *App) openProjectHere(path string) {
	root, err := filepath.Abs(wslpath.ToNative(path))
	if err != nil {
		a.openingRoot = ""
		if a.project == nil && len(a.sessions.list) > 1 {
			a.sessions.leave(a)
		}
		if a.sessions != nil && !a.sessions.closing {
			a.sessions.saveWorkspaceSession()
			a.sessions.settleRestoredFocus()
		}
		a.operationFailed("workspace_open", documentLogError(err))
		a.notifyError(a.text.Errors.OpenFailed(err.Error()))
		return
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		if err == nil {
			err = errors.New("not a directory")
		}
		a.openingRoot = ""
		if a.project == nil && len(a.sessions.list) > 1 {
			a.sessions.leave(a)
		}
		if a.sessions != nil && !a.sessions.closing {
			a.sessions.saveWorkspaceSession()
			a.sessions.settleRestoredFocus()
		}
		a.operationFailed("workspace_open", documentLogError(err))
		a.notifyError(a.text.Errors.FolderMissing(root))
		return
	}
	a.openingRoot = root
	a.openProjectByTrust(root)
}

// openProjectWithTrust closes the open project and opens the folder at root, with its project
// code allowed to run when trusted and in safe mode otherwise (workspace_trust.go).
func (a *App) openProjectWithTrust(root string, trusted bool) {
	a.requestCloseProject(func() {
		a.changeRecent(core.RecordRecent(root, a.now()), nil)
		p := &project{root: root, name: filepath.Base(root), commit: newCommitState(), fileTypeMappings: newProjectFileTypeMappings(root)}
		p.trust.codeAllowed.Store(trusted)
		// Every Git command the project runs is kept in the Git console, and in safe mode Core
		// runs none: the repository's configuration can name programs Git runs (#2208).
		ctx := core.WithGitExecutable(core.WithProjectCodeAllowed(core.WithGitConsole(context.Background(), a.gitConsole, root), p.trust.allowed), a.gitExecutablePath)
		p.ctx, p.cancel = context.WithCancel(ctx)
		a.searchView.reset()
		a.openTerminals(p)
		a.openingRoot = ""
		wasNotificationsVisible := a.notificationsToolVisible()
		a.project = p
		if !wasNotificationsVisible && a.notificationsToolVisible() {
			a.markNotificationsRead()
		}
		if a.sessions != nil {
			a.sessions.noteProjectOpened(a)
		}
		a.activeProjectMappings.Store(p.fileTypeMappings)
		a.loadProjectFileTypeMappings(p, p.fileTypeMappings)
		a.ideAPISetProject(p)
		if a.plugins != nil && a.plugins.Contexts != nil {
			p.pluginContext = a.plugins.Contexts.OpenWithTrust(root, p.trust.allowed()).ContextRef
		}
		rootCopy := root
		a.toolchainRoot.Store(&rootCopy)
		a.gitProject.Store(&gitSettingsProject{root: rootCopy, remote: false, allowed: p.trust.allowed})
		a.notice = ""
		a.logView.reset()
		a.worktreeView.reset()
		a.commitView.focus = false
		a.restoreProjectLayout(p)
		a.installIndexing(p, false)
		a.loadGit(p)
		a.startGitObservation(p)
		a.armAutoFetch(p)
		a.publishAutoFetchRepos()
		a.loadLog(p)
		a.activatePluginWorkspace(p)
		if !p.standalone && !p.safeMode() && p.remote == nil && hasDetectableVcsWindows(a.vcsWindowsShown()) {
			a.detectVcsRoots(p)
		}
		// The title bar lists the runs the build plugins declare as soon as the project opens,
		// so its application is found without a press on Run or on the run menu first. Loading
		// a model runs the plugin's model command, such as mvn, which runs the project's build
		// extensions, so in safe mode the models stay unloaded until the user trusts the project.
		a.loadTitleRunConfigs(p)
		a.checkPluginRecommendations(p)
		a.restoreEditorSession(p)
		a.restoreCheckpoints(p)
		a.openPendingFiles(p)
		a.resumePendingAgent(p)
		if a.sessions != nil && !a.sessions.closing {
			a.sessions.saveWorkspaceSession()
			a.sessions.settleRestoredFocus()
		}
	})
}

// closeProject retains a dirty project if any save fails.
func (a *App) closeProject() { a.requestCloseProject(nil) }

// requestCloseProject waits for all document writes before destroying project resources.
func (a *App) requestCloseProject(after func()) {
	a.requestCloseProjectWithCancel(after, nil)
}

func (a *App) requestCloseProjectWithCancel(after, cancelled func()) {
	if a.closingProject {
		return
	}
	p := a.project
	if p == nil {
		if after != nil {
			after()
		}
		return
	}
	a.closingProject = true
	saved := func(ok bool) {
		a.closingProject = false
		if !ok || a.project != p {
			if cancelled != nil {
				cancelled()
			}
			return
		}
		lifecycle := exitContextCloseWorkspace
		if after != nil {
			lifecycle = exitContextQuit
		}
		a.confirmProcessExitWithCancel(p, lifecycle, func() {
			// A remote workspace then decides the programs its host runs (remote_close.go).
			a.confirmRemoteCloseWithCancel(p, func() {
				p.tree.afterWrites(func() {
					if a.project == p {
						a.finishCloseProject(p, after)
					} else if cancelled != nil {
						cancelled()
					}
				})
			}, cancelled)
		}, cancelled)
	}
	// A committed move can still have tabs at their old paths. Don't verify or
	// save them for close until the result has installed their new paths.
	p.tree.afterWrites(func() { a.saveProjectDocuments(p, saved) })
}

// finishCloseProject takes the project apart once saving and the exit
// confirmation allowed it. Closing ends every run and the debug session the
// project started: they belong to the window, so nothing is left running.
func (a *App) finishCloseProject(p *project, after func()) {
	if a.project != p {
		return
	}
	a.disposeProject(p)
	if after != nil {
		after()
	} else {
		// A project closed on its own leaves its tab when the window has others.
		a.sessions.leave(a)
		a.sessions.active.refreshRecent()
		if a.sessions != nil && !a.sessions.closing {
			a.sessions.saveWorkspaceSession()
		}
	}
}

// disposeProject releases a project after close approval or after the window
// loop has returned. It does not ask questions or switch tabs.
func (a *App) disposeProject(p *project) {
	a.clearFileGitMenu()
	a.clearFileVcsMenu()
	// A tab click can be the last event before close, with no following paint.
	a.syncShellLayout()
	a.clearProjectLayoutSplitRefs()
	a.saveProjectLayout(p)
	a.saveEditorSession(p)
	a.closePluginViews(p)
	p.closeProcessViews(nil)
	if p.conversation != nil {
		p.conversation.close()
		p.conversation = nil
	}
	a.closePluginViewTabs(p)
	for _, badge := range p.toolBadges {
		badge.Forget()
	}
	p.toolBadges = nil
	a.releaseIndexing(p)
	a.closeEverywhere(p)
	a.recentFiles.open = false
	a.recentFiles.generation++
	a.recentFiles.lastEdited = 0
	a.recentFiles.list = nil
	a.recentFiles.listState = ui.ListState{}
	a.drafts.open, a.drafts.loading = false, false
	a.drafts.generation++
	a.drafts.entries = nil
	a.drafts.list = ui.ListState{}
	if a.navigation.open && a.navigation.project == p {
		a.closeNavigation()
	}
	a.cancelPrompts()
	a.ideAPIDisable(p)
	a.chat.CloseProject()
	if p.remote == nil {
		finishLog := a.prepareLogClose(p, gitTimeout)
		if finishLog != nil {
			a.background(nil, 0, func(ctx context.Context) func(*App) {
				finishLog(ctx)
				return nil
			})
		}
	}
	a.closeRemoteWorkspace(p)
	// Remote disconnect can repaint the log after prepareLogClose.
	p.log.refIndex = nil
	a.logView.reset()
	p.cancel()
	a.closePluginPages()
	a.closePreviewPages()
	a.closeTree(p)
	a.closeGitObservation(p)
	a.stopAutoFetch(p)
	p.comparePicker.close()
	a.releaseProjectSearch(p)
	p.gitHistory.conflicts.reset(p)
	a.closePartialCherryPick(p)
	a.closeDocuments(p)
	p.closeDiffs()
	a.closeTerminals(p)
	a.resetProjectCommitChecks(p)
	// A test run owns a process or provider request, so it is stopped before
	// the build providers it borrowed close.
	a.stopTestsForProject(p)
	a.stopDebugForProject(p)
	a.stopRunsForProject(p)
	for _, output := range p.workflow.outputs {
		output.find.dispose()
	}
	// Build providers and prepared applications belong to the workspace and
	// are stopped before the project state is dropped.
	a.stopBuild(p)
	// Version control provider sessions run in the workspace too.
	a.stopVcs(p)
	// A language server is bound to the workspace it was started for, so it goes
	// with the project rather than outliving it.
	a.stopAllPluginServers()
	a.resetLSPLog()
	a.clearAllPluginDiagnostics()
	a.problems.reset()
	a.toolchainRoot.Store(nil)
	a.gitProject.Store(nil)
	a.publishWorkspaceBuildOptions(nil)
	a.activeProjectMappings.Store(nil)
	a.project = nil
	a.publishAutoFetchRepos()
	if a.sessions != nil {
		a.sessions.forgetProject(a)
	}
	a.chrome.setRemote(false)
	a.ideAPISetProject(nil)
	a.focus = focusTarget{}
	a.dnd.tool.Cancel()
	a.dnd.tab.Cancel()
	a.dnd.run.Cancel()
	a.drag, a.term.drag, a.dnd.runDrag = dragState{}, tabDrag{}, runDragState{}
	a.title = titleState{}
	a.branch.branchSession = branchSession{}
	a.branchOrg = nil
	a.branchOrgGen = nil
	a.branchOrgProjectGen = nil
	a.movePluginWindows()
}
