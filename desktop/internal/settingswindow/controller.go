// Package settingswindow is the desktop client's settings window: an operating system
// window of its own, laid out like the settings dialog of an IDE and like the macOS
// client's, with a sidebar of pages that can be searched and the page itself beside it.
//
// Appearance and language apply when selected; closing the window does not undo them.
// The package knows nothing of the workbench: the workbench gives it the settings in force
// and callbacks for individual changes.
package settingswindow

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/cli"
	"github.com/1lck/Lithe-IDEA/desktop/internal/commandinstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileassociations"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginsettings"
	"github.com/1lck/Lithe-IDEA/desktop/internal/searchprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// PluginState is what the plugin page shows about one plugin.
type PluginState struct {
	// Installed says a version of the plugin is on disk.
	Installed bool
	// Version is the installed version, empty when nothing is installed.
	Version string
	// Enabled says the user turned the plugin on.
	Enabled bool
}

// PluginRuntimeState is a memory-only view of the current native session.
type PluginRuntimeState struct {
	Running         bool
	Failed          bool
	RestartRequired bool
	Restarting      bool
	Version         string
	Workspace       string
}

// Values are the settings the window edits. A field is the value that is stored, so the
// empty string is the one that follows the system.
type Values struct {
	EditorPreferences       core.EditorPreferences
	EditorStoredPreferences core.EditorStoredPreferences
	KeymapSchemes           core.KeymapSchemes
	// MarketplaceQuery opens the Marketplace with that search. A nil query leaves the tab alone.
	MarketplaceQuery *string
	// InstalledPlugin opens the Installed tab on the Features of the plugin with that ID, where
	// its missing commands and their installers show. A nil ID leaves the tab alone.
	InstalledPlugin *string
	// MarketplacePlugin opens the Marketplace on the community store's listing of the plugin with
	// that ID, which is what a lithe://plugins/ link shows. A nil ID leaves the tab alone.
	MarketplacePlugin *string
	// Language is a stored i18n language code ("en", "zh-Hans"); empty follows the system.
	Language string
	// Theme is "light" or "dark"; empty follows the system's look.
	Theme string
	// MarketplaceWidth is a layout preference, applied on completed resize, not a draft setting.
	MarketplaceWidth   float32
	MarketplaceSources []string
	// Window is how the user left the last window (Options.WindowLeft), which a new one opens
	// with: its size, its place, and the page Open shows; the zero value opens it at its
	// default size where the system puts it, on its first page. Like MarketplaceWidth it is a
	// layout preference, not a draft setting.
	Window WindowState
	// EditorTabRows is TabRowsMultiple when an editor group's tabs wrap onto more rows; empty
	// keeps them in one row. EditorTabOverflow says what one row does with tabs that do not
	// fit: TabOverflowSqueeze makes them narrower, and empty scrolls them sideways.
	EditorTabRows     string
	EditorTabOverflow string
	// EditorTabLimit is the most file tabs open at once, 0 for no limit, and EditorTabPolicy
	// which tab closes past it (core.TabPolicyRecent or core.TabPolicyOldest), both as Core
	// resolved them (editor.tabLimit.resolve).
	EditorTabLimit  int
	EditorTabPolicy string
	// TerminalShell is the executable path of the shell a new terminal runs; empty is
	// automatic, the system's default shell. A path no installed shell has is kept as stored
	// and shown as not found, not replaced by one that exists.
	TerminalShell string
	// TerminalScrollback is the history lines a new terminal keeps, within Core's bounds.
	TerminalScrollback int
	// TerminalCursorShape is the shape the terminal cursor takes until a program asks for
	// its own (CursorShapeBlock, CursorShapeBar or CursorShapeUnderline), and
	// TerminalCursorThickness how thick a bar or an underline draws (CursorThicknessThin,
	// CursorThicknessNormal or CursorThicknessThick).
	TerminalCursorShape     string
	TerminalCursorThickness string
	// TerminalBehavior is the Terminal page's switches; the zero value is the default of each.
	TerminalBehavior TerminalBehavior
	// Fonts are the fonts of the editor, the terminal and the run output, as
	// fontprefs.Normalize returns them. Nil is fontprefs.Default, the system's fixed-pitch
	// font for every place.
	Fonts []fontprefs.Font
	// InterfaceWeight is the weight of interface text; empty is regular. Platforms whose
	// engine cannot choose interface weights state that they keep their system weight.
	InterfaceWeight fontprefs.Weight
	// HideGitGutter hides the Git change markers of the editor gutter, which show by default.
	// InlineGitBlame shows the blame of the caret line after its text, and is off by default.
	HideGitGutter  bool
	InlineGitBlame bool
	// HideChangeLists and HideParentReferences hide the local ChangeLists and the option that
	// updates the parent repositories' references in the Commit window; both show by default.
	HideChangeLists      bool
	HideParentReferences bool
	// AutoUpdateRejectedPush updates a branch whose push the remote refused for lacking its new
	// commits, and pushes it again, without asking first; it is off by default.
	AutoUpdateRejectedPush bool
	// GitLogLimit and GitLogMergedLimit are the most commits the Git Log reads of one repository
	// and of several at once, within Core's bounds.
	GitLogLimit       int
	GitLogMergedLimit int
	// GitAutoFetch fetches the repositories of open projects in the background; it is off by
	// default. GitAutoFetchInterval is its interval in seconds, 0 for Core's default, which is
	// GitAutoFetchDefault; GitAutoFetchChoices are the intervals Core offers. Both are empty
	// until Core answered.
	GitAutoFetch              bool
	GitAutoFetchInterval      int
	GitAutoFetchDefault       int
	GitAutoFetchChoices       []int
	GitAutoFetchDisabledRepos []string
	// BranchProtectionDefaults carries Core's default global rules when known.
	// BranchProtectionRules is nil to use Core defaults, or a non-nil pointer (including to an
	// empty slice) to store the user's configured global rules.
	BranchProtectionDefaults      []core.BranchProtectionRule
	BranchProtectionRules         *[]core.BranchProtectionRule
	BranchProtectionRepoOverrides map[string][]core.BranchProtectionRule
	// GitConsole says which internal Git queries the Git console records and how it draws its
	// records; the zero value is IntelliJ IDEA's console.
	GitConsole core.GitConsolePreferences
	// GitExecutable overrides the local Git binary Core runs when non-empty; empty uses PATH.
	GitExecutable string
	CompactMode   bool
	// HideProjectColors leaves the open project's color out of the workbench's chrome,
	// which shows it by default.
	HideProjectColors bool
	// HideToolStripes hides both tool window bars beside the editor; they show by default.
	HideToolStripes    bool
	TreeNameLimit      int
	TreeNameDurationMS *int
	// ProjectOpenDestination is where a project opened while another is open goes:
	// ProjectOpenThisWindow, ProjectOpenNewWindow, or empty to ask each time.
	ProjectOpenDestination string
	// DisableSemanticHighlight keeps the syntax colors alone; semantic coloring is on by default.
	DisableSemanticHighlight bool
	// DisableAutoCompletion suppresses suggestions triggered by typing.
	DisableAutoCompletion bool
	// VimMode turns on the Vim keys of the editor (Normal, Insert and Visual modes); off by default.
	VimMode bool
	// DisableAutoSave stops saving changed files a moment after typing stops; auto-save is
	// on by default.
	DisableAutoSave bool
	// MarkdownNativePreview draws Markdown files natively rather than in the web page; the
	// web page is the default.
	MarkdownNativePreview   bool
	MarkdownHeadingNumbers  bool
	HideMarkdownFloatingBar bool
	MarkdownToolbar         bool
	MarkdownFocusMode       bool
	MarkdownTypewriterMode  bool
	// DisableMarkdownRemoteImages stops Markdown previews from fetching external http and https
	// images; network images load by default.
	DisableMarkdownRemoteImages bool
	// ProcessTermination is the Process Termination page's part of Core's termination
	// settings; the zero value keeps Core's defaults.
	ProcessTermination ProcessTermination
	// ConsoleEncoding is the output encoding override; empty asks Core to decide per line.
	ConsoleEncoding string
	// SteppingFilters are the user's stepping policies by debug adapter ID. An adapter
	// without an entry uses the defaults its plugin declares.
	SteppingFilters map[string]core.DebugSteppingFilters
	// Keymap is the user's changes to the keys of the shortcut catalog; nil keeps every
	// default.
	Keymap shortcuts.Overrides
	// AutoCheckUpdates has Lithe check for a newer version 5 seconds after it starts and
	// then every hour, pausing while its window is in the background.
	AutoCheckUpdates bool
	// AutoUpdatePlugins opts in to background updates with unchanged grants.
	AutoUpdatePlugins bool
	// Network is the proxy settings of the application's own HTTP traffic.
	Network NetworkSettings
	// LocalHistory is the user's local history settings: what is not recorded and how much
	// one project's history may keep.
	LocalHistory LocalHistorySettings
}

// SteppingAdapter is an installed debug adapter that takes stepping filters: its ID, the
// name the page shows and the defaults its plugin declares.
type SteppingAdapter struct {
	ID   string
	Name string
	// PluginID and PluginName name the plugin that declares the adapter;
	// PluginName is empty when the manifest has no display name.
	PluginID   string
	PluginName string
	Defaults   core.DebugSteppingFilters
}

// ProcessTermination is the part of Core's process termination settings this client
// applies. Its JSON is a subset of Core's TerminationSettings, so the owner passes it to
// processLifecycle.resolve as it is; an empty or nil field is left out and Core's default
// applies. Agent tasks and background services are not here because this client starts
// neither.
type ProcessTermination struct {
	// RunServicesOnExit is RunServicesTerminate to stop Run sessions without asking when
	// their project closes or Lithe quits; empty asks.
	RunServicesOnExit string `json:"runServicesOnExit,omitempty"`
	// TerminalOnQuit is TerminalsTerminate to end busy terminals without asking when Lithe
	// quits; empty asks.
	TerminalOnQuit string `json:"terminalOnQuit,omitempty"`
	// ConfirmTerminalTabClose false closes a busy terminal tab, and the terminals of a
	// closing project, without asking; nil asks.
	ConfirmTerminalTabClose *bool `json:"confirmTerminalTabClose,omitempty"`
	// StartupSweep is StartupSweepTerminate to end, at the next start, the terminals an
	// earlier run that crashed or was killed left running, without asking; empty asks. The
	// other processes it left are ended without asking either way.
	StartupSweep string `json:"startupSweep,omitempty"`
	// GracefulStopSeconds is how long a stopped program gets to exit before it is killed;
	// nil is Core's default. Core keeps it within its limits (StopTime).
	GracefulStopSeconds *uint32 `json:"gracefulStopSeconds,omitempty"`
}

// The stored values of ProcessTermination besides the empty ones, which ask. They are
// Core's own names.
const (
	RunServicesTerminate  = "terminate"
	TerminalsTerminate    = "terminate"
	StartupSweepTerminate = "terminate"
)

// StopTime is Core's rule for ProcessTermination.GracefulStopSeconds, in seconds: the time a
// stopped program gets when none is stored, and the limits a stored time is kept within.
type StopTime struct {
	Default, Min, Max int
}

// ConsoleEncoding is one encoding Core supports, with its display name.
type ConsoleEncoding struct {
	ID, Label string
}

// ConsoleEncodings is Core's automatic candidates and selectable encodings, in order.
// Error is a failed read; no choices are offered until the read succeeds.
type ConsoleEncodings struct {
	Automatic, Choices []ConsoleEncoding
	Error              string
}

// Seconds is the stop time value gives, as Core applies it.
func (t StopTime) Seconds(value ProcessTermination) int {
	if value.GracefulStopSeconds == nil {
		return t.Default
	}
	return int(min(max(int64(*value.GracefulStopSeconds), int64(t.Min)), int64(t.Max)))
}

// The stored values of Values.EditorTabRows and Values.EditorTabOverflow besides the empty
// ones, which are the defaults: one row that scrolls.
const (
	TabRowsMultiple    = "multiple"
	TabOverflowSqueeze = "squeeze"
)

// ToolchainLoader reads and writes the toolchain facts the Build settings page
// shows. Both calls run off the window thread.
type ToolchainLoader interface {
	Load(context.Context) (toolchain.Snapshot, error)
	Save(context.Context, toolchain.Snapshot, []toolchain.Edit) (toolchain.Snapshot, error)
}

// ToolchainInspector validates an explicit installation with the runtime's
// resolver. Inspection reads facts and probes a version without saving a pin.
// ToolchainScopedLoader supplies machine registrations and optional project overrides.
type ToolchainScopedLoader interface {
	LoadScope(context.Context, string) (toolchain.Snapshot, error)
}

type ToolchainInspector interface {
	Inspect(context.Context, toolchain.Snapshot, string, string) (core.ToolchainSelection, error)
}

// ToolchainViewer asks Core for the Toolchains list projection: which rows show
// under the query, how they group and fold, the first problems and the counts.
// A loader without it shows the list unfiltered and ungrouped.
type ToolchainViewer interface {
	SettingsView(context.Context, core.ToolchainSettingsViewRequest) (core.ToolchainSettingsView, error)
}

// ToolchainTrustLoader updates machine-local permission to probe and run tool
// environments or wrappers inside the open project, then reloads its snapshot.
type ToolchainTrustLoader interface {
	SetWorkspaceTrust(context.Context, toolchain.Snapshot, bool) (toolchain.Snapshot, error)
}

// ToolchainConsumerPreferencesLoader reads and updates per-build-system
// toolchain overrides stored in .lithe/run/local.yaml (or legacy local.json).
type ToolchainConsumerPreferencesLoader interface {
	LoadConsumerPreferences(context.Context) (toolchain.ConsumerPreferencesSnapshot, error)
	SaveConsumerPreferences(context.Context, toolchain.ConsumerPreferencesSnapshot, []toolchain.ConsumerPreferenceEdit) (toolchain.ConsumerPreferencesSnapshot, error)
}

// TrustedLocationsLoader reads and writes the folders whose every workspace this machine
// trusts. Preview asks Core what draft changes lead to without writing; Save writes them
// against the bytes the list was read from and re-reads it. All calls run off the window thread.
type TrustedLocationsLoader interface {
	LoadTrustedLocations(context.Context) (toolchain.TrustedLocations, error)
	PreviewTrustedLocations(context.Context, toolchain.TrustedLocations, []toolchain.LocationChange) ([]string, error)
	SaveTrustedLocations(context.Context, toolchain.TrustedLocations, []toolchain.LocationChange) (toolchain.TrustedLocations, error)
}

// ToolchainRuntimePreparer prepares a single confirmed version, or a plugin's
// server dependencies when no download is selected, then reloads the scope.
type ToolchainRuntimePreparer interface {
	PrepareRuntime(context.Context, string, toolchain.Snapshot, toolchain.Tool, *toolchain.Download, func(pluginruntime.Progress)) (toolchain.Snapshot, error)
}

// PluginSettingsLoader reads and publishes captured native sources off the UI thread.
// Load translates the plugin's own text for the language; a save's readback keeps the
// language its editor was loaded in.
type PluginSettingsLoader interface {
	Load(context.Context, string, i18n.Language) (pluginservice.SettingsEditor, error)
	Save(context.Context, pluginservice.SettingsEditor, string, []core.PluginSettingEdit) (pluginsettings.SaveResult, error)
}

// PluginSettingsActionLoader executes explicit declared actions without saving drafts.
type PluginSettingsActionLoader interface {
	Action(context.Context, pluginservice.SettingsEditor, string, bool) (pluginservice.SettingsActionResult, error)
}

// PluginViewLoader sends one event of a settings region's view (API-13, API-19) to the
// plugin's backend, off the window thread, and returns the whole view Core checked and
// whether it differs from view, the view drawn last. event carries the page's settings,
// the saved values with the draft. ctx ends when the region closes; a close event (closing)
// returns nothing.
type PluginViewLoader interface {
	View(ctx context.Context, editor pluginservice.SettingsEditor, region, function string, event, view json.RawMessage, closing bool) (json.RawMessage, bool, error)
}

// PluginViewWatcher connects backend invalidations to a visible settings region.
type PluginViewWatcher interface {
	WatchView(pluginID, instance string, refresh func()) func()
}

// PluginSourceSettingsLoader publishes only explicitly saved native-source drafts.
type PluginSourceSettingsLoader interface {
	SaveSources(context.Context, pluginservice.SettingsEditor, string, pluginsettings.SourceEditor, []core.SourceSettingsEdits) (pluginsettings.SourceEditor, error)
}

// CommandInstaller finds the commands installed plugins run from the user's system and
// installs a missing one through the installer its plugin declares (commandInstallers[],
// API-23). Every call runs off the window thread and returns once ctx ends.
type CommandInstaller interface {
	// Missing lists the plugin's launches none of whose commands the host finds, looked up as
	// the launches look them up. A plugin whose commands are all found has none.
	Missing(ctx context.Context, pluginID string) ([]MissingCommand, error)
	// Offer prepares what the install dialog shows for one installer: the tool that runs, and
	// each target's command line and directory, or the archive a download installer fetches.
	// It installs nothing; it may run the tool's directory probes, which only print where the
	// tool installs.
	Offer(ctx context.Context, pluginID, installerID string) (CommandInstallOffer, error)
	// Install runs the installer for the target the user chose and returns the directory its
	// commands are in once they are found there. A tool hands each line it prints to output as
	// it arrives; a download reports its phases to progress, from any goroutine. Cancelling
	// ctx stops the tool or the transfer. A failed installation is a
	// *pluginhost.CommandInstallError when the tool ran or the download failed, and a
	// *toolchain.UnavailableError from Offer or Install when the tool is not found.
	Install(ctx context.Context, pluginID, installerID, target string, output func(string), progress func(pluginruntime.Progress)) (string, error)
}

// MissingCommand is one launch of a plugin none of whose commands the host finds.
type MissingCommand struct {
	// Kind and ID name the capability the launch belongs to: one of the Capability constants
	// and the capability's ID. Kind is empty for the plugin's backend, which has no card.
	Kind, ID string
	// Commands are the commands the launch looks for, in its order.
	Commands []string
	// Installer is the ID of the installer that provides them, or "" when the plugin declares
	// none and the user has to install them another way.
	Installer string
	// Tool is the display name of the tool the installer runs; empty without an installer and
	// for a download installer, which runs no tool.
	Tool string
}

// CommandInstallOffer is what the install dialog shows before the user confirms; it is shared
// with the other windows that install a missing command.
type CommandInstallOffer = commandinstall.Offer

// CommandInstallDownload is the archive a download installer fetches for this host.
type CommandInstallDownload = commandinstall.Download

// CommandInstallTarget is one place an installation can put its commands.
type CommandInstallTarget = commandinstall.Target

// SearchPreferencesSource owns a read-only opening and explicit guarded Save with read-back.
type SearchPreferencesSource interface {
	Load(context.Context) (searchprefs.Snapshot, error)
	Save(context.Context, searchprefs.Snapshot, core.StoredSearchPreferences) (searchprefs.Snapshot, error)
}

// TerminalProviderInfo identifies an enabled terminal provider plugin whose
// native settings view can be hosted under Tools > Terminal.
type TerminalProviderInfo = pluginservice.TerminalProviderInfo

// KeymapImportProvider identifies an enabled shortcut import provider validated by Core.
type KeymapImportProvider struct {
	PluginID    string
	ProviderID  string
	DisplayName string
}

// PluginKeymapImportResult holds decoded bindings from a plugin shortcut import
// and the revalidation callback required before writing user settings.
type PluginKeymapImportResult struct {
	Path       string
	Incoming   core.KeymapImportIncoming
	Revalidate func(context.Context) error
}

var (
	// ErrKeymapImportUnrecognized reports that the chosen folder did not match
	// any recognition probe declared by the selected provider.
	ErrKeymapImportUnrecognized = pluginservice.ErrKeymapImportUnrecognized
	// ErrKeymapImportProviderUnavailable reports that the plugin backend did not
	// negotiate the requested shortcut import provider.
	ErrKeymapImportProviderUnavailable = pluginservice.ErrKeymapImportProviderUnavailable
)

// TerminalSettingsSession is an opened native terminal settings view hosted by
// the Settings window. After OpenTerminalSettings returns it off the UI thread,
// Mount, Configure, View and Close run on the UI thread (closing an unmounted
// session is safe from any thread).
type TerminalSettingsSession interface {
	Mount() error
	Configure(json.RawMessage) error
	View() error
	Close() error
}

// Options configure the settings window.
type Options struct {
	Themes           func() *appearance.Publication
	EditTheme        func(appearance.Edit)
	CLI              *cli.Manager
	CLIAction        func(string)
	FileAssociations *fileassociations.Manager
	// AssociationAction and AssociationError retain the originating settings operation.
	AssociationAction func(context.Context, string) context.Context
	AssociationError  func(context.Context, error)
	SearchPreferences SearchPreferencesSource
	// DirectoryMarks loads and saves workspace directory marks, custom types and config file paths.
	DirectoryMarks DirectoryMarksSource
	// FileTypeMappings loads and saves global and workspace file type mappings.
	FileTypeMappings FileTypeMappingsSource
	// PluginInstallsClosed releases downloads retained by the settings session.
	PluginInstallsClosed func()
	// GitIdentity inspects and writes source-backed Git user.name/user.email config; nil hides the card.
	GitIdentity GitIdentitySource
	// GitExecution inspects and explicitly edits allowlisted Git execution policy settings.
	GitExecution GitExecutionSource
	// SettingsError logs a failure of the window, with the operation that failed as the log
	// names it (plugin_settings_surface, keymap_schemes, settings_about_copy, ...).
	SettingsError      func(operation string, err error)
	SettingsPages      func(context.Context, i18n.Language) ([]core.SettingsPage, error)
	SettingsNavigation func(context.Context, []core.SettingsNavigationItem, string) ([]core.SettingsNavigationRow, error)
	// Marketplace fetches the community catalog for plugins and language support.
	Marketplace func(context.Context) (marketplace.Snapshot, error)
	// MarketplaceIcon reads and compiles a validated entry's SVG off the UI
	// thread. MarketplaceIconError records a failed read before initials are used.
	MarketplaceIcon      func(context.Context, string) (gfx.Icon, error)
	MarketplaceIconError func(error)
	// MarketplaceURL and OfficialMarketplaceURL are the addresses Marketplace and
	// MarketplaceOfficial read, which the repositories dialog shows.
	MarketplaceURL         string
	OfficialMarketplaceURL string
	// MarketplaceBundled is the current distribution's offline official catalog.
	MarketplaceBundled []core.MarketplacePlugin
	// MarketplaceOfficial fetches the separately validated official source.
	MarketplaceOfficial func(context.Context) (marketplace.Snapshot, error)
	// MarketplaceInstalled reads only local installed metadata, without a network request.
	MarketplaceInstalled func(context.Context) (marketplace.Snapshot, error)
	// MarketplaceSources are the custom index URLs read when the page opens; FetchMarketplaceSource reads one
	// of them, and SetMarketplaceSources stores the list after the user adds or removes one.
	MarketplaceSources     []string
	FetchMarketplaceSource func(context.Context, string) (marketplace.Snapshot, error)
	SetMarketplaceSources  func([]string)
	// SetAutoUpdatePlugins changes the window-wide update preference.
	SetAutoUpdatePlugins func(bool)
	MarketplaceRank      func(context.Context, string, []core.RankCandidate) ([]int, error)
	// MarketplaceError must be safe from a worker: a cancelled request may fail
	// after the window has discarded its result.
	MarketplaceError    func(error)
	MarketplaceRejected func(int)
	MarketplaceReady    func()
	// MarketplaceResized persists a completed splitter gesture or keyboard step.
	MarketplaceResized func(float32)
	// WindowLeft keeps how the user left the window, for Values.Window of the next one. It
	// runs once, on the settings window's thread, when the window closes in a state other than
	// the one it opened with, so it must hand the state to its owner. An owner that closes the
	// window as it closes itself takes the state from Controller.LeftWindow first, because
	// this report comes after the close.
	WindowLeft func(WindowState)
	// PluginState reports what the plugin page shows about one plugin. It is read
	// while painting, so it must answer from memory rather than from disk. Nil
	// treats every plugin as not installed and hides the plugin actions.
	PluginState func(id string) PluginState
	// InstallPlugin starts an installation for the selected plugin. It runs on the
	// settings window's thread and must hand the work to its owner.
	InstallPlugin func(plugin core.MarketplacePlugin, feedback PluginInstallFeedback)
	// SetPluginEnabled turns an installed plugin on or off.
	SetPluginEnabled func(id string, enabled bool)
	// InstalledPlugins reports every installed plugin in name order: what its manifest declares
	// and what the user approved when it was installed. It is read while painting, so it answers
	// from memory. Nil shows the Installed tab empty.
	InstalledPlugins func() []PluginFacts
	// LanguageServerState reports the state of a plugin's running language server: its state
	// name, or "" when none runs. It is read while painting on the window's thread.
	LanguageServerState func(pluginID string) string
	// CommandInstalls finds the commands the Installed tab's plugins are missing and installs
	// them; nil shows no command status.
	CommandInstalls CommandInstaller
	// LanguageServerInstalled retries open documents after installing a missing server.
	LanguageServerInstalled func(languageID string)
	// UninstallPlugin removes the installed version of a plugin.
	UninstallPlugin func(id string)
	// NativeTrusted reports whether the user granted this plugin an always-trust grant
	// for its native views, so the Permissions tab shows a revoke entry. It is read while
	// painting, so it answers from memory. Nil hides the entry.
	NativeTrusted func(id string) bool
	// RevokeNativeTrust forgets that grant, so the plugin's next native view asks again.
	// It runs on the window's thread and hands the work to its owner.
	RevokeNativeTrust func(id string)
	// SetNativeExecution records where the user wants the plugin's native code to run. It runs
	// on the window's thread and hands the work to its owner. Nil hides the choice.
	SetNativeExecution func(id string, mode core.NativeExecutionMode)
	// DefaultNativeExecution reports from memory the global default run mode for native plugins.
	// Nil defaults to core.NativeExecutionAuto.
	DefaultNativeExecution func() core.NativeExecutionMode
	// SetDefaultNativeExecution records the global default run mode for native plugins without a
	// per-plugin choice. It runs on the window's thread and hands the work to its owner. Nil
	// hides the global default choice.
	SetDefaultNativeExecution func(mode core.NativeExecutionMode)
	// NativeExecutionIsolable reports whether this build can run native plugins in helper
	// processes, which determines whether the global default dialog is offered.
	NativeExecutionIsolable bool
	// ResumeNative lets a plugin's native code run again that was paused because it crashed
	// Lithe repeatedly. It runs on the window's thread and hands the work to its owner. Nil
	// hides the button.
	ResumeNative func(id string)
	// PluginReleases lists the published releases source names, newest first, for the
	// Installed tab's changelog. supported is false, with no error, when the repository is not
	// one it can read releases from. It runs on a worker and must return when ctx is done; nil
	// shows no changelog tab.
	PluginReleases func(ctx context.Context, source PluginReleaseSource) (releases []PluginRelease, supported bool, err error)
	// InstallPluginFromFile installs a plugin package the user picked on disk. The
	// package is reviewed like a marketplace one before anything is written.
	InstallPluginFromFile func(path string, feedback PluginInstallFeedback)
	Language              func() i18n.Language
	// Text is the interface language the window paints; nil is English. It is read at
	// every paint, so the window changes language when the language does.
	Text func() *i18n.Messages
	// Dark says whether the client is painted dark now; nil is light. The window uses it
	// for the look "follow the system" resolves to when SystemDark is nil.
	Dark func() bool
	// SystemDark says whether the system is set to a dark look, which is what the choice
	// "follow the system" shows and how the window following the system is painted.
	// Dark cannot stand in for it once the user has picked a look of their own, because
	// then Dark reports that pick and not the system. Nil falls back to Dark.
	SystemDark func() bool
	// SystemLanguage is the language the system asks for, which the choice "follow the
	// system" resolves to and names.
	SystemLanguage i18n.Language
	// Version is the application's version, shown on the About page.
	Version string
	// Stable says the build is a stable release, packaged from its release tag
	// (buildinfo.Stable). The pages show any other build's version as a preview.
	Stable bool
	// SetLanguage and SetTheme run on the settings window's thread and must hand their
	// individual changes to the settings owner without waiting for its window thread.
	SetLanguage func(string)
	SetTheme    func(string)
	// SetTabRows and SetTabOverflow hand a change of Values.EditorTabRows and
	// Values.EditorTabOverflow to the settings owner in the same way.
	SetTabRows     func(string)
	SetTabOverflow func(string)
	// SetTabLimit hands a change of Values.EditorTabLimit or EditorTabPolicy to the
	// settings owner.
	SetTabLimit func(limit int, policy string)
	// TerminalProviders lists the enabled terminal provider plugins whose native settings
	// view the Terminal page can host. It runs off the window thread. Both callbacks and an enabled provider
	// are required to offer Tools > Terminal.
	TerminalProviders func(context.Context) ([]TerminalProviderInfo, error)
	// KeymapImportProviders lists enabled shortcut import providers validated by Core.
	// It runs off the window thread when the shortcut import dialog opens; the callback
	// owns logging any background enumeration degradation.
	KeymapImportProviders func(context.Context) []KeymapImportProvider
	// ImportKeymapFromProvider imports shortcuts from sourceDir through the selected plugin
	// provider and returns a revalidation callback required before applying.
	ImportKeymapFromProvider func(ctx context.Context, pluginID, providerID, sourceDir string, commandIDs []string) (PluginKeymapImportResult, error)
	// OpenTerminalSettings verifies admission and maps the native settings library for an
	// enabled terminal provider off the window thread.
	OpenTerminalSettings func(ctx context.Context, pluginID, providerID string, onUpdate func(json.RawMessage) error, wake func()) (TerminalSettingsSession, error)
	// TerminalShells lists the installed shells for the Terminal page and names the
	// program automatic runs (localshell.InstalledShells and localshell.DefaultShell).
	// It runs off the window thread.
	TerminalShells func() (shells []localshell.Choice, automatic string)
	// SetTerminalShell hands a change of Values.TerminalShell to the settings owner,
	// like SetTabRows.
	SetTerminalShell func(string)
	// SetTerminalScrollback hands a change of Values.TerminalScrollback to the settings
	// owner, like SetTabRows.
	SetTerminalScrollback func(int)
	// SetTerminalCursor hands a change of Values.TerminalCursorShape and
	// Values.TerminalCursorThickness to the settings owner, like SetTabRows.
	SetTerminalCursor func(shape, thickness string)
	// SetTerminalBehavior hands a change of Values.TerminalBehavior to the settings owner, like
	// SetTabRows.
	SetTerminalBehavior func(TerminalBehavior)
	// SetFonts hands a change of Values.Fonts to the settings owner, like SetTabRows. The
	// list it receives is normalized.
	SetFonts func([]fontprefs.Font)
	// SetInterfaceWeight hands a change of Values.InterfaceWeight to the settings owner,
	// like SetTabRows.
	SetInterfaceWeight func(fontprefs.Weight)
	// InterfaceWeightSupported reports whether the platform's interface font engine can
	// choose an installed weight. Nil means it can.
	InterfaceWeightSupported func() bool
	// MonospaceFamilies lists the installed fixed-pitch font families for the Fonts page,
	// sorted as the page should show them. It runs off the window thread. Nil shows only
	// the system's default font and the families already stored.
	MonospaceFamilies func() []string
	// AutomaticTerminalFamily resolves the runtime fallback off the UI thread alongside the list.
	AutomaticTerminalFamily func() string
	// SetHideGitGutter and SetInlineGitBlame hand a change of Values.HideGitGutter and
	// Values.InlineGitBlame to the settings owner, like SetTabRows.
	SetHideGitGutter  func(bool)
	SetInlineGitBlame func(bool)
	// SetHideChangeLists and SetHideParentReferences hand a change of Values.HideChangeLists and
	// Values.HideParentReferences to the settings owner, like SetHideGitGutter.
	SetHideChangeLists      func(bool)
	SetHideParentReferences func(bool)
	// SetAutoUpdateRejectedPush hands a change of Values.AutoUpdateRejectedPush to the settings
	// owner, like SetHideGitGutter.
	SetAutoUpdateRejectedPush func(bool)
	// SetGitLogLimits hands a change of Values.GitLogLimit or Values.GitLogMergedLimit to the
	// settings owner, like SetHideGitGutter.
	SetGitLogLimits func(single, merged int)
	// SetGitAutoFetch hands a change of Values.GitAutoFetch or Values.GitAutoFetchInterval to the
	// settings owner, like SetHideGitGutter.
	SetGitAutoFetch func(on bool, interval int)
	// GitAutoFetchRepos reads the active project's Git repositories safely from the settings
	// window thread. SetGitAutoFetchRepo toggles one repository key, and ResetGitAutoFetchRepos
	// clears every per-repository exclusion.
	GitAutoFetchRepos      func() []GitAutoFetchRepo
	SetGitAutoFetchRepo    func(key string, enabled bool)
	ResetGitAutoFetchRepos func()
	// BranchProtectionRepos reads the active project's Git repositories safely from the
	// settings window thread. CheckBranchProtection validates candidate patterns and queries
	// Core's effective rules (nil falls back to core.NewClient().GitBranchProtectionCheck).
	BranchProtectionRepos          func() []GitBranchProtectionRepo
	CheckBranchProtection          func(context.Context, core.BranchProtectionCheckRequest) (core.BranchProtectionCheckResponse, error)
	SetGitBranchProtectionRules    func([]core.BranchProtectionRule)
	SetGitBranchProtectionRepo     func(key string, rules []core.BranchProtectionRule)
	ClearGitBranchProtectionRepo   func(key string)
	ResetGitGlobalBranchProtection func()
	ResetGitBranchProtection       func()
	// SetGitConsole hands a change of Values.GitConsole to the settings owner, like
	// SetHideGitGutter.
	SetGitConsole func(core.GitConsolePreferences)
	// SetGitExecutable stores the application-scoped Git executable override (empty for PATH
	// auto-detection). ProbeGitExecutable tests a candidate path off the window thread.
	SetGitExecutable   func(string)
	ProbeGitExecutable func(ctx context.Context, candidate string) (core.GitExecutableInfo, error)
	// SetProcessTermination hands a change of Values.ProcessTermination to the settings
	// owner, like SetTabRows.
	SetProcessTermination func(ProcessTermination)
	// SetConsoleEncoding stores the application preference for newly started consoles.
	SetConsoleEncoding func(string)
	// ConsoleEncodings reads the resolved encoding catalog safely from the window thread.
	// ok is false until Core answers.
	ConsoleEncodings func() (encodings ConsoleEncodings, ok bool)
	// StopTime reads Core's rule for the stop time; it is safe from the window thread, and ok
	// is false until Core has answered. Nil hides the stop time, for a platform where a
	// stopped program is ended at once.
	StopTime func() (rule StopTime, ok bool)
	// SetKeymap hands a change of Values.Keymap to the settings owner, like SetTabRows.
	SetKeymap            func(shortcuts.Overrides)
	SetEditorPreferences func(core.EditorStoredPreferences, core.EditorPreferences)
	SetKeymapSchemes     func(core.KeymapSchemeResult)
	// SetNetwork hands the Network page's applied settings to the settings owner, with the
	// password to store: nil keeps the stored one and an empty string removes it. Nil
	// leaves the page unavailable.
	SetNetwork func(NetworkSettings, *string)
	// CheckNetwork sends one request through the Network page's unsaved draft, with the
	// password as SetNetwork takes it, the way the application's requests would go under it.
	// It runs off the window thread and returns once ctx ends. Nil hides the check.
	CheckNetwork func(ctx context.Context, draft NetworkSettings, password *string) NetworkCheck
	// SetLocalHistory hands the General page's applied local history settings to the settings
	// owner. LocalHistory measures, clears and checks rules against the open project's history
	// off the window thread; nil leaves the local history card out.
	SetLocalHistory func(LocalHistorySettings)
	LocalHistory    LocalHistorySource
	// UpdateStatus reads what the updater is doing; it is safe from the window thread.
	// CheckForUpdates reads the feed, UpdateNow downloads and verifies the available
	// version and then installs it and restarts (it installs at once a download that is
	// already verified), and CancelUpdate stops a download; none of them waits.
	// SetAutoCheckUpdates hands a change of Values.AutoCheckUpdates to the owner. A nil
	// UpdateStatus leaves the About page without its update card.
	UpdateStatus        func() UpdateStatus
	CheckForUpdates     func()
	UpdateNow           func()
	CancelUpdate        func()
	SetAutoCheckUpdates func(bool)
	// SetUpdateChannel switches the channel updates come from, as setUpdateChannel takes it:
	// now picks stable's latest release at once on the way back from AutoBuild, and restore
	// brings back the settings saved when Lithe last left the channel. SetUpdateSource sets a
	// channel's feed, an empty address putting it back on the default. ShowUpdate opens the
	// update dialog on the workbench window and brings that window forward, where the user
	// downloads or skips the version. None of them waits.
	SetUpdateChannel  func(channel string, now, restore bool)
	SetUpdateSource   func(channel, url string)
	SetDownloadSource func(source string)
	ShowUpdate        func()
	// OpenURL opens an HTTPS page in the system browser.
	OpenURL        func(string)
	SetCompactMode func(bool)
	// SetHideProjectColors hands a change of Values.HideProjectColors to the settings
	// owner, like SetHideGitGutter.
	SetHideProjectColors func(bool)
	// SetHideToolStripes hands a change of Values.HideToolStripes to the settings owner,
	// like SetHideGitGutter.
	SetHideToolStripes    func(bool)
	SetTreeNameLimit      func(int)
	SetTreeNameDurationMS func(int)
	// WorkbenchBackground reads the workbench's background image for the Appearance card, in
	// the window's language, from the window's thread; nil leaves the rows out.
	// ChooseWorkbenchBackground has the workbench ask for an image, RemoveWorkbenchBackground
	// clears it, and SetWorkbenchBackgroundStrength hands a WorkbenchBackground.Strength value
	// to the workbench. The workbench invalidates the window when the image changes.
	WorkbenchBackground            func(i18n.Language) WorkbenchBackground
	ChooseWorkbenchBackground      func()
	RemoveWorkbenchBackground      func()
	SetWorkbenchBackgroundStrength func(string)
	// SetProjectOpenDestination hands a change of Values.ProjectOpenDestination to the
	// settings owner.
	SetProjectOpenDestination func(string)
	// SteppingAdapters lists the installed debug adapters that take stepping filters, for
	// the Build page; NormalizeSteppingFilters has Core check and tidy a policy before it
	// is stored. Both run off the window thread. SetSteppingFilters hands a change to the
	// settings owner: nil removes the adapter's entry, so its declared defaults apply.
	SteppingAdapters         func(context.Context) ([]SteppingAdapter, error)
	NormalizeSteppingFilters func(context.Context, string, core.DebugSteppingFilters) (core.DebugSteppingFilters, error)
	SetSteppingFilters       func(string, *core.DebugSteppingFilters)
	// SetDisableSemanticHighlight hands a change of Values.DisableSemanticHighlight to the
	// settings owner, like SetHideGitGutter.
	SetDisableSemanticHighlight func(bool)
	// SetDisableAutoCompletion hands a change of Values.DisableAutoCompletion to the settings owner.
	SetDisableAutoCompletion func(bool)
	// SetVimMode hands a change of Values.VimMode to the settings owner, like
	// SetDisableSemanticHighlight.
	SetVimMode func(bool)
	// SetDisableAutoSave hands a change of Values.DisableAutoSave to the settings owner.
	SetDisableAutoSave func(bool)
	// SetMarkdownNativePreview hands a change of Values.MarkdownNativePreview to the settings owner.
	SetMarkdownNativePreview func(bool)
	// SetMarkdownHeadingNumbers hands a change of Values.MarkdownHeadingNumbers to the settings owner.
	SetMarkdownHeadingNumbers func(bool)
	SetMarkdownBars           func(hideFloating, top bool)
	SetMarkdownWritingModes   func(focus, typewriter bool)
	// SetDisableMarkdownRemoteImages hands a change of Values.DisableMarkdownRemoteImages to the
	// settings owner.
	SetDisableMarkdownRemoteImages func(bool)
	// ResetLayout puts the workbench's buttons back where the catalog puts them. It runs
	// at once, on the settings window's thread, when the user presses the button, because
	// pressing it is its own confirmation.
	ResetLayout func()
	// Toolchains is the Build settings page's loader. Nil leaves the page unavailable.
	Toolchains     ToolchainLoader
	PluginSettings PluginSettingsLoader
	// LanguageServers reads and writes the configuration of the Language Servers page.
	LanguageServers LanguageServerSource
	// ServerReleases and DownloadServer read the upstream catalog and prepare a confirmed release.
	ServerReleases func(context.Context) (marketplace.ServerCatalog, error)
	DownloadServer func(context.Context, marketplace.ServerRelease, func(commandinstall.Progress)) (string, error)
	// InlineGenerators lists enabled workspace ai.generate v1 exports, sorted by ID.
	InlineGenerators  func() []string
	AIGeneration      func() AIGenerationSettings
	SetAIGeneration   func(AIGenerationSettings)
	BuildNativeConfig BuildNativeConfigHost
	PluginRuntime     func(string) PluginRuntimeState
	RestartPlugin     func(id, version, scope, workspace string)
}

// Controller opens the settings window and keeps at most one open: opening it again brings
// the open one to the front and keeps its current page and values.
type Controller struct {
	opts                  Options
	workspaceOptions      map[string][]WorkspaceBuildOptions // immutable after publication, guarded by mu
	workspaceNativeConfig []WorkspaceBuildNativeConfig       // immutable after publication, guarded by mu

	// mu guards current: Open runs on the window thread of the window that asks, and
	// OnClosed on the settings window's.
	mu        sync.Mutex
	current   *window
	structure *window
	// Only immutable artwork survives a settings window, never its effects or catalog.
	installedIcons map[string]*installedIconPreview // guarded by mu
}

// GitAutoFetchRepo describes one repository of the open project in the Background Fetch card.
type GitAutoFetchRepo struct {
	Key        string
	Name       string
	Path       string
	AuthPaused bool
}

// GitBranchProtectionRepo describes one repository of the open project in the Branch Protection card.
type GitBranchProtectionRepo struct {
	Key  string
	Name string
	Path string
}

// WorkspaceBuildOptions identifies the editor for one detected instance of a build system.
type WorkspaceBuildOptions struct {
	InstanceID, PluginID, Name, Root string
	Open                             func()
}

// SetWorkspaceBuildOptions publishes a new snapshot from the workbench window thread.
func (c *Controller) SetWorkspaceBuildOptions(options map[string][]WorkspaceBuildOptions) {
	c.mu.Lock()
	c.workspaceOptions = options
	c.mu.Unlock()
	c.Invalidate()
}

func (c *Controller) buildOptionsFor(system string) []WorkspaceBuildOptions {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.workspaceOptions[system]
}

// SetWorkspaceBuildNativeConfigs publishes the detected build instances whose
// build systems expose provider-owned native configuration.
func (c *Controller) SetWorkspaceBuildNativeConfigs(configs []WorkspaceBuildNativeConfig) {
	c.mu.Lock()
	c.workspaceNativeConfig = append([]WorkspaceBuildNativeConfig(nil), configs...)
	c.mu.Unlock()
	c.Invalidate()
}

func (c *Controller) buildNativeConfigsForSystem(buildSystemID, pluginID string) []WorkspaceBuildNativeConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []WorkspaceBuildNativeConfig
	for _, cfg := range c.workspaceNativeConfig {
		if cfg.BuildSystemID == buildSystemID && cfg.PluginID == pluginID {
			out = append(out, cfg)
		}
	}
	return out
}

func (c *Controller) buildNativeConfigsForPlugin(pluginID string) []WorkspaceBuildNativeConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []WorkspaceBuildNativeConfig
	for _, cfg := range c.workspaceNativeConfig {
		if cfg.PluginID == pluginID {
			out = append(out, cfg)
		}
	}
	return out
}

// NewController returns a controller with no window open.
func NewController(opts Options) *Controller {
	return &Controller{opts: opts}
}

// text is the language the window paints now.
func (c *Controller) text() *i18n.Messages {
	if c.opts.Text != nil {
		if text := c.opts.Text(); text != nil {
			return text
		}
	}
	return i18n.For(i18n.English)
}

// dark says whether the client is painted dark now.
func (c *Controller) dark() bool {
	return c.opts.Dark != nil && c.opts.Dark()
}

// systemDark says whether the system is set to a dark look.
func (c *Controller) systemDark() bool {
	if c.opts.SystemDark != nil {
		return c.opts.SystemDark()
	}
	return c.dark()
}

// Open shows the settings window, opening it when none is open. A new window starts its
// values from current, the settings in force, and opens on the page the last one was left on; one that is already open is raised with its
// values and page untouched, and current is ignored. It must run on a window thread of
// application, as app.Application.OpenWindow requires.
func (c *Controller) Open(application *app.Application, current Values) error {
	return c.open(application, current, noPage)
}

// OpenPlugins opens the plugin page, including when a settings window is already open.
func (c *Controller) OpenPlugins(application *app.Application, current Values) error {
	return c.open(application, current, pagePlugins)
}

// OpenPluginsWithQuery shows the plugin page with the marketplace search set to query, which
// is what "Find in Marketplace" asks for; an open window takes the query too.
func (c *Controller) OpenPluginsWithQuery(application *app.Application, current Values, query string) error {
	current.MarketplaceQuery = &query
	return c.open(application, current, pagePlugins)
}

// OpenInstalledPlugin shows the plugin page's Installed tab on the Features of the plugin
// pluginID, switching an already open window too.
func (c *Controller) OpenInstalledPlugin(application *app.Application, current Values, pluginID string) error {
	current.InstalledPlugin = &pluginID
	return c.open(application, current, pagePlugins)
}

// OpenMarketplacePlugin shows the plugin page's Marketplace on the community store's listing of
// pluginID, where a lithe://plugins/ link leads; an open window switches to it too. It only shows
// the listing: installing stays the user's choice on the page.
func (c *Controller) OpenMarketplacePlugin(application *app.Application, current Values, pluginID string) error {
	current.MarketplacePlugin = &pluginID
	return c.open(application, current, pagePlugins)
}

// OpenTerminal opens the Terminal page under Tools, including when a settings window is
// already open: that window switches to the page and is raised, keeping its other values.
func (c *Controller) OpenTerminal(application *app.Application, current Values) error {
	return c.open(application, current, pageTerminal)
}

// OpenKeymap shows the window on the Keymap page, where the gear menu's Keymap item leads.
func (c *Controller) OpenKeymap(application *app.Application, current Values) error {
	return c.open(application, current, pageKeymap)
}

// OpenGit shows the window on the Git page under Version Control, where the settings buttons
// of the Git console and the Git Log lead.
func (c *Controller) OpenGit(application *app.Application, current Values) error {
	return c.open(application, current, pageGit)
}

// OpenBuild opens the Build page from the workbench.
func (c *Controller) OpenBuild(application *app.Application, current Values) error {
	return c.open(application, current, pageBuild)
}

// OpenDebuggers opens the Debuggers page from the workbench.
func (c *Controller) OpenDebuggers(application *app.Application, current Values) error {
	return c.open(application, current, pageDebuggers)
}

// OpenLanguages opens the Languages page from the workbench.
func (c *Controller) OpenLanguages(application *app.Application, current Values) error {
	return c.open(application, current, pageLanguages)
}

// OpenLanguageServers shows the language server settings from the LSP status menu.
func (c *Controller) OpenLanguageServers(application *app.Application, current Values) error {
	return c.open(application, current, pageLanguageServers)
}

// OpenToolchains shows the window on the Toolchains page under Build, Execution, Deployment,
// where a build's options dialog leads to choose the project's runtime.
func (c *Controller) OpenToolchains(application *app.Application, current Values) error {
	return c.open(application, current, pageToolchains)
}

// OpenDirectoryMarks shows the window on the Directory Marks & Colors page under Appearance & Behavior.
func (c *Controller) OpenDirectoryMarks(application *app.Application, current Values) error {
	return c.open(application, current, pageDirectoryMarks)
}

// open shows the window on page, or, with noPage, on the page it already has or starts on.
func (c *Controller) open(application *app.Application, current Values, page pageID) error {
	c.mu.Lock()
	if open := c.current; open != nil && open.win != nil && !open.win.Closed() && !open.sess.finished.Load() {
		win := open.win
		if current.MarketplaceQuery != nil {
			open.requestQuery(*current.MarketplaceQuery)
		}
		if current.InstalledPlugin != nil {
			open.requestInstalled(*current.InstalledPlugin)
		}
		if current.MarketplacePlugin != nil {
			open.requestMarketplacePlugin(*current.MarketplacePlugin)
		}
		if page != noPage {
			open.requestPage(page)
		}
		// A raised window may have shown the plugin page for a while: it reads the store again
		// when what it shows is stale.
		open.raised.Store(true)
		open.inv.Invalidate()
		c.mu.Unlock()
		win.Show()
		return nil
	}
	c.mu.Unlock()

	w := newWindow(c, current)
	if page != noPage {
		// An entry point that names a page opens on it rather than on the one the last window
		// was left on.
		w.sess.show(page)
		w.dynamicPage, w.restoredPluginPage = "", false
	}
	win, err := application.OpenWindow(w.config(), nil)
	if err != nil {
		return err
	}
	c.mu.Lock()
	w.win = win
	c.current = w
	c.mu.Unlock()
	// A window that follows the system is painted in the system's look, so it
	// repaints when the system switches.
	w.watchSystem()
	return nil
}

// Close closes the open window, if any, without undoing settings. It is safe from any
// goroutine.
func (c *Controller) Close() {
	c.CloseProjectStructure()
	c.mu.Lock()
	current := c.current
	c.mu.Unlock()
	if current != nil && current.win != nil {
		current.win.Close()
	}
}

// LeftWindow is how the user has left the open window since it opened, with ok false when no
// window is open or it is still in the state it opened with. It is for an owner that closes
// the window as it closes itself: Options.WindowLeft reports the state only after the close.
// It is safe from any goroutine.
func (c *Controller) LeftWindow() (WindowState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current == nil {
		return WindowState{}, false
	}
	return c.current.changedState()
}

// Invalidate repaints the open settings window after shared application state changes.
func (c *Controller) Invalidate() {
	c.mu.Lock()
	current := c.current
	if c.structure != nil {
		c.structure.inv.Invalidate()
	}
	c.mu.Unlock()
	if current != nil {
		current.inv.Invalidate()
	}
}

// PluginRegistryChanged wakes the page after an atomic installed-state update.
// Native discovery remains on the page's bounded worker, never this caller.
func (c *Controller) PluginRegistryChanged() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.structure != nil {
		c.structure.pluginRegistryChanged.Store(true)
		c.structure.inv.Invalidate()
	}
	if c.current != nil {
		c.current.pluginRegistryChanged.Store(true)
		c.current.inv.Invalidate()
	}
}

// PluginSettingsChanged refreshes only clean forms; dirty drafts retain their
// captured baseline and display a conflict until explicitly reloaded.
func (c *Controller) PluginSettingsChanged(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.structure != nil {
		c.structure.settingsChanged.Store(true)
		c.structure.inv.Invalidate()
	}
	if c.current != nil {
		select {
		case c.current.settingsNotices <- id:
		default:
			c.current.settingsChanged.Store(true)
		}
		c.current.inv.Invalidate()
	}
}

// PluginFacts is what the Installed tab shows about one installed plugin: what its manifest
// declares and what the user approved when the package was installed.
type PluginFacts struct {
	// ID and Version name the installed package. Name and Vendor are the manifest's display
	// names; a manifest that cannot be read leaves them empty and the page shows the ID.
	ID, Name, Vendor, Version string
	// Permissions are the permission names the manifest lists, as the contract spells them.
	Permissions []string
	// Capabilities are what the plugin provides, in the order the detail lists them.
	Capabilities []PluginCapability
	// Settings counts the settings and setting actions the manifest declares.
	Settings int
	// Interfaces are the ways the plugin draws its own interface, each one of the
	// PluginInterface constants.
	Interfaces []string
	// Source is where the package came from, one of the PluginSource constants, and
	// empty when no approval is recorded for this version.
	Source string
	// Unreviewed says the package was approved from the community store's unreviewed list.
	Unreviewed bool
	// ArchiveSHA256 and ContentDigest are the digests the approval recorded.
	ArchiveSHA256, ContentDigest string
	// Programs are the program declarations the user approved, each compacted onto one line.
	Programs []string
	// Path is the installed package's directory.
	Path string
	// Dependencies are the plugins it depends on, installed or not.
	Dependencies []core.PluginDependency
	// Unmet are the plugins it depends on that are missing; an enabled plugin does not run until
	// there are none.
	Unmet []core.UnmetDependency
	// Execution is where its native code can run, which is nowhere when it has none.
	Execution pluginservice.NativeExecution
}

// mayHaveSettings says whether the plugin's own Settings tab may show something: a declared
// setting, or a settings region the plugin draws, which Settings leaves out. Only the loaded
// form knows whether what the plugin draws is a region.
func (f *PluginFacts) mayHaveSettings() bool {
	return f.Settings > 0 || slices.Contains(f.Interfaces, PluginInterfaceView) || slices.Contains(f.Interfaces, PluginInterfaceNative)
}

// PluginReleaseSource names the releases a plugin's changelog lists: those of Repository, and,
// when Filtered, only the ones tagged TagPrefix followed by MAJOR.MINOR.PATCH. A repository
// that publishes several plugins gives each its own prefix (the marketplace listing's
// releaseTagPrefix), so a plugin lists its own releases only; an empty TagPrefix that is
// Filtered keeps the bare MAJOR.MINOR.PATCH tags. It is comparable, so it keys the reads.
type PluginReleaseSource struct {
	Repository string
	TagPrefix  string
	Filtered   bool
}

// PluginRelease is one published release of a plugin's source repository, as the changelog
// of the Installed tab shows it.
type PluginRelease struct {
	// Tag is the release's tag and Name its title; an untitled release leaves Name empty.
	Tag, Name string
	// Version is the MAJOR.MINOR.PATCH the tag ends with, as Core reads it; empty when the
	// tag names no version.
	Version string
	// Notes are the release's notes in Markdown; empty when the release has none.
	Notes string
	// Published is when the release was published; zero when the host does not say.
	Published time.Time
	// Prerelease says the release is marked as a pre-release.
	Prerelease bool
	// URL is the release's page on the web.
	URL string
}

// Where an installed package came from, as its approval records it.
const (
	PluginSourceBundled     = "bundled"
	PluginSourceDisk        = "disk"
	PluginSourceMarketplace = "marketplace"
)

// The ways a plugin draws its own interface, in the words Core's summary uses.
const (
	// PluginInterfaceNative is a native library the host loads from the package.
	PluginInterfaceNative = "nativeView"
	// PluginInterfaceProcess is drawn by the plugin's own backend process.
	PluginInterfaceProcess = "processView"
	// PluginInterfaceWeb is a page shown in a web view.
	PluginInterfaceWeb = "web"
	// PluginInterfaceView is a tree of JSON nodes the backend returns and the host draws.
	PluginInterfaceView = "view"
)

// PluginCapability is one thing an installed plugin provides, as its manifest declares it.
type PluginCapability struct {
	// Kind is one of the Capability constants.
	Kind string
	// ID is the language or build system the capability is for; it is the ID of the settings
	// page Core makes for it, so the detail can link there.
	ID string
	// Title is the declared display name.
	Title string
	// Extensions are a language's file extensions.
	Extensions []string
	// Commands are the programs a language server runs from the user's system; Packaged says
	// the server ships inside the plugin instead.
	Commands []string
	Packaged bool
	// Tasks counts a build system's declared tasks.
	Tasks int
	// Description is a project template's own description.
	Description string
}

// The kinds of PluginCapability, in the words the contract uses for its sections.
const (
	CapabilityLanguage        = "language"
	CapabilityLanguageServer  = "languageServer"
	CapabilityRun             = "run"
	CapabilityTest            = "test"
	CapabilityDebugger        = "debugger"
	CapabilityBuildSystem     = "buildSystem"
	CapabilityProjectTemplate = "projectTemplate"
	CapabilityToolWindow      = "toolWindow"
	CapabilityWindow          = "window"
	CapabilityCommand         = "command"
	CapabilityCommitAction    = "commitAction"
	CapabilityCustomEditor    = "customEditor"
	CapabilityFileMenuItem    = "fileMenuItem"
	CapabilityVersionControl  = "versionControl"
	CapabilityTerminal        = "terminalProvider"
)

// The values of Values.ProjectOpenDestination besides asking.
const (
	ProjectOpenThisWindow = "thisWindow"
	ProjectOpenNewWindow  = "newWindow"
)

// projectOpenDestinations are the choices of the setting, asking first.
var projectOpenDestinations = []string{"", ProjectOpenThisWindow, ProjectOpenNewWindow}
