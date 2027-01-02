package core

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
)

// InstalledPluginManifest is one installed package sent to plugins.installed.contributions:
// the identity the host keys it by, its plugin.json (nil when the host could not read it), and
// optional packaged translation files keyed by package-relative path (l10n/<language>.json).
type InstalledPluginManifest struct {
	PluginID      string            `json:"pluginID"`
	Manifest      json.RawMessage   `json:"manifest"`
	Localizations map[string]string `json:"localizations,omitempty"`
}

// PluginUILocalization is Core's report of the packaged translation chosen for one plugin's UI
// contributions in plugins.installed.contributions.
type PluginUILocalization struct {
	PluginIndex int    `json:"pluginIndex"`
	PluginID    string `json:"pluginID"`
	PluginSettingsLocalization
}

// InstalledContributions is the contribution catalog Core projects from installed manifests.
// Plugins answers the request entries in request order; the other lists are already ordered by
// Core and name their plugin by PluginIndex.
type InstalledContributions struct {
	Plugins       []PluginContributions     `json:"plugins"`
	ToolWindows   []ContributedToolWindow   `json:"toolWindows"`
	Windows       []ContributedWindow       `json:"windows"`
	ToolCommands  []ContributedCommand      `json:"toolCommands"`
	NewItems      []ContributedNewItem      `json:"newItems"`
	CommitActions []ContributedCommitAction `json:"commitActions"`
	CustomEditors []ContributedCustomEditor `json:"customEditors"`
	FileMenus     []ContributedFileMenu     `json:"fileMenus"`
	AgentPlugins  []ContributedAgents       `json:"agentPlugins"`
	Summaries     []PluginSummary           `json:"summaries"`
	Localizations []PluginUILocalization    `json:"localizations,omitempty"`
	Rejected      []ManifestRejection       `json:"rejected"`
}

// PluginContributions is what one plugin's validated manifest contributes. Every section is empty
// for a rejected or unreadable manifest.
type PluginContributions struct {
	Contributes json.RawMessage `json:"contributes,omitempty"`
	// Snippets is the declared contributes.snippets list, as Core takes it back to offer them.
	Snippets             json.RawMessage             `json:"snippets,omitempty"`
	Identity             PluginIdentity              `json:"identity"`
	HasBackend           bool                        `json:"hasBackend"`
	HasManagedRuntimes   bool                        `json:"hasManagedRuntimes"`
	ActivationEvents     []string                    `json:"activationEvents"`
	LanguageServers      []ContributedLanguageServer `json:"languageServers"`
	RequiresTools        []string                    `json:"requiresTools"`
	ToolchainProviderIDs []string                    `json:"toolchainProviderIDs"`
	AgentTools           map[string]string           `json:"agentTools"`

	PluginID           string                        `json:"pluginID"`
	Languages          []ContributedLanguage         `json:"languages"`
	SearchLanguages    []SearchLanguageSource        `json:"searchLanguages"`
	BuildSystems       []ContributedBuildSystem      `json:"buildSystems"`
	DebugAdapters      []ContributedDebugAdapter     `json:"debugAdapters"`
	VcsProviders       []ContributedVcsProvider      `json:"vcsProviders"`
	OutputLinkMatchers []OutputLinkMatcher           `json:"outputLinkMatchers"`
	Functions          *ContributedFunctions         `json:"functions"`
	TerminalProviders  []ContributedTerminalProvider `json:"terminalProviders"`
	// PluginExtensions is the declared section, which SelectInstalledPluginVersions reads.
	PluginExtensions json.RawMessage `json:"pluginExtensions"`
}

// PluginDependency names a plugin another one extends, by its ID and the name to show.
type PluginDependency struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Dependencies are the plugins this one extends, each once in the order it names them, whether or
// not they are installed. Which of them are missing is Core's answer: InstalledPluginSelection.Unmet.
func (c PluginContributions) Dependencies() ([]PluginDependency, error) {
	if len(c.PluginExtensions) == 0 {
		return nil, nil
	}
	var section struct {
		Extensions []struct {
			Provider PluginDependency `json:"provider"`
		} `json:"extensions"`
	}
	if err := json.Unmarshal(c.PluginExtensions, &section); err != nil {
		return nil, err
	}
	var dependencies []PluginDependency
	for _, extension := range section.Extensions {
		if !slices.ContainsFunc(dependencies, func(known PluginDependency) bool { return known.ID == extension.Provider.ID }) {
			dependencies = append(dependencies, extension.Provider)
		}
	}
	return dependencies, nil
}

// PluginIdentity comes from the validated manifest, not its installation path.
type PluginIdentity struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Version     string `json:"version"`
}

// ContributedLanguageServer is the dispatch decision for a validated server.
type ContributedLanguageServer struct {
	LanguageID    string `json:"languageID"`
	BackendLaunch bool   `json:"backendLaunch"`
}

// ContributedLanguage is one declared language and the package file the host reads for it.
type ContributedLanguage struct {
	ID             string   `json:"id"`
	FileExtensions []string `json:"fileExtensions"`
	FileNames      []string `json:"fileNames"`
	// Configuration is the validated comment and bracket configuration, nil when undeclared.
	Configuration *LanguageConfiguration `json:"configuration"`
	Grammar       LanguageGrammarFile    `json:"grammar"`
	// RequiresFirstLineMatch marks a language without file extensions or file names: it matches
	// nothing unless its grammar file yields a first-line pattern.
	RequiresFirstLineMatch bool `json:"requiresFirstLineMatch"`
}

// LanguageConfiguration is a language's editor delimiters, each pair as [open, close].
type LanguageConfiguration struct {
	LineComment      string      `json:"lineComment"`
	BlockComment     *[2]string  `json:"blockComment"`
	Brackets         [][2]string `json:"brackets"`
	AutoClosingPairs [][2]string `json:"autoClosingPairs"`
}

// LanguageGrammarFile names the package file the host reads for a language and passes to
// plugins.declarative.decodeGrammar. A missing file is an error only when Required.
type LanguageGrammarFile struct {
	Path     string `json:"path"`
	MaxBytes int64  `json:"maxBytes"`
	Required bool   `json:"required"`
}

// ContributedBuildSystem is the Build window's catalog part of one build system.
type ContributedBuildSystem struct {
	Options          []ContributedBuildOption `json:"options"`
	Markers          []string                 `json:"markers"`
	PackagedProvider bool                     `json:"packagedProvider"`

	ID             string                   `json:"id"`
	DisplayName    string                   `json:"displayName"`
	Outermost      bool                     `json:"outermost"`
	Provider       bool                     `json:"provider"`
	Tasks          []ContributedBuildTask   `json:"tasks"`
	Runs           []ContributedBuildRun    `json:"runs"`
	EntrypointRuns []ContributedBuildRun    `json:"entrypointRuns"`
	Test           *ContributedBuildTest    `json:"test"`
	Dependencies   *ContributedDependencies `json:"dependencies"`
}

// ContributedBuildOption is an editor field and, for toolbar toggles, its package icon.
type ContributedBuildOption struct {
	ID          string                   `json:"id"`
	DisplayName string                   `json:"displayName"`
	Description string                   `json:"description"`
	Kind        string                   `json:"kind"`
	Choices     []ContributedBuildChoice `json:"choices"`
	ToolbarIcon *ContributedIcon         `json:"toolbarIcon"`
}

// ContributedBuildChoice carries Core's effective title.
type ContributedBuildChoice struct {
	Value string `json:"value"`
	Title string `json:"title"`
}

// ContributedBuildTask is one declared task; Source is empty for a command task.
type ContributedBuildTask struct {
	ID                    string   `json:"id"`
	DisplayName           string   `json:"displayName"`
	Description           string   `json:"description"`
	Group                 string   `json:"group"`
	Category              []string `json:"category"`
	Scopes                []string `json:"scopes"`
	TargetTags            []string `json:"targetTags"`
	RequiresUserArguments bool     `json:"requiresUserArguments"`
	FromModel             bool     `json:"fromModel"`
	Source                string   `json:"source"`
}

// ProviderRunEditor labels existing launch options. Core validates all labels,
// icon paths and unique variable names before returning this catalog.
type ProviderRunEditor struct {
	DisplayName           string                        `json:"displayName"`
	Icon                  *RunTypeIcon                  `json:"icon"`
	EntrypointTitle       string                        `json:"entrypointTitle"`
	RuntimeArgumentsTitle string                        `json:"runtimeArgumentsTitle"`
	OptionsTab            string                        `json:"optionsTab"`
	ConfigurationTab      string                        `json:"configurationTab"`
	ConfigurationOptions  []string                      `json:"configurationOptions"`
	HideProgramArguments  bool                          `json:"hideProgramArguments"`
	EnvironmentFields     []ProviderRunEnvironmentField `json:"environmentFields"`
}

type ProviderRunEnvironmentField struct {
	Variable    string `json:"variable"`
	DisplayName string `json:"displayName"`
}

// ContributedBuildRun is one provider run: a target run with Tags, or an entrypoint run.
type ContributedBuildRun struct {
	Editor                 *ProviderRunEditor `json:"editor"`
	ID                     string             `json:"id"`
	Name                   string             `json:"name"`
	Execution              string             `json:"execution"`
	Tags                   []string           `json:"tags"`
	DebugAdapter           string             `json:"debugAdapter"`
	DebugConfigurationType string             `json:"debugConfigurationType"`
}

// ContributedBuildTest is a build system's declared test entry; Source is empty for commands.
type ContributedBuildTest struct {
	Scopes           []string `json:"scopes"`
	Filters          []string `json:"filters"`
	TargetTags       []string `json:"targetTags"`
	Source           string   `json:"source"`
	Discovery        bool     `json:"discovery"`
	DiscoveryCommand bool     `json:"discoveryCommand"`
}

// ContributedDependencies is a build system's declared dependency scopes and where the tree
// comes from: "command" or "provider".
type ContributedDependencies struct {
	Scopes []string `json:"scopes"`
	Source string   `json:"source"`
}

// ContributedDebugAdapter is one debug adapter with the contract defaults applied.
type ContributedDebugAdapter struct {
	ID                 string                    `json:"id"`
	DisplayName        string                    `json:"displayName"`
	AdapterID          string                    `json:"adapterID"`
	Transport          string                    `json:"transport"`
	Requests           []string                  `json:"requests"`
	LaunchKind         string                    `json:"launchKind"`
	ConfigurationTypes []string                  `json:"configurationTypes"`
	Endpoint           *ContributedDebugEndpoint `json:"endpoint"`
	AcceptsConnection  bool                      `json:"acceptsConnection"`
	Features           json.RawMessage           `json:"features"`
	Defaults           json.RawMessage           `json:"defaults"`
}

// ContributedDebugEndpoint is the language server and command of a tcpLanguageServer adapter.
type ContributedDebugEndpoint struct {
	LanguageID string `json:"languageID"`
	Command    string `json:"command"`
}

// ContributedVcsProvider is one declared VCS provider.
type ContributedVcsProvider struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

// ContributedFunctions is a plugin's pluginFunctions declaration, as the function relay takes it.
type ContributedFunctions struct {
	Exports []json.RawMessage `json:"exports"`
	Calls   []json.RawMessage `json:"calls"`
}

// ContributedIcon is a declared icon: a host icon name, or package files.
type ContributedIcon struct {
	Host     string `json:"host"`
	Path     string `json:"path"`
	DarkPath string `json:"darkPath"`
	Mode     string `json:"mode"`
}

// ContributedToolWindow is one tool window, in the order Core sorted them.
type ContributedToolWindow struct {
	NativeView  *PluginNativeView  `json:"nativeView,omitempty"`
	ProcessView *PluginProcessView `json:"processView,omitempty"`
	Header      string             `json:"header,omitempty"`
	PluginIndex int                `json:"pluginIndex"`
	PluginID    string             `json:"pluginID"`
	PluginName  string             `json:"pluginName"`
	ID          string             `json:"id"`
	Title       string             `json:"title"`
	Placement   string             `json:"placement"`
	LanguageID  string             `json:"languageID,omitempty"`
	Order       int                `json:"order"`
	Text        string             `json:"text"`
	Web         string             `json:"web"`
	View        string             `json:"view"`
	Icon        *ContributedIcon   `json:"icon"`
}

// PluginProcessView is a window body the plugin's own backend draws (plan API-13): the function
// the host calls with the address of a local socket when the window opens, and the version of
// the picture protocol the backend speaks on it.
type PluginProcessView struct {
	Function string `json:"function"`
	Protocol uint32 `json:"protocol"`
}

// ContributedWindow is one ui.windows entry: a window of the application rather than of a
// workspace, in the order Core sorted them. Core leaves the list out when no plugin declares one.
type ContributedWindow struct {
	PluginIndex int               `json:"pluginIndex"`
	PluginID    string            `json:"pluginID"`
	PluginName  string            `json:"pluginName"`
	ID          string            `json:"id"`
	Title       string            `json:"title"`
	ProcessView PluginProcessView `json:"processView"`
	// Size and MinimumSize measure the body in points, nil when the plugin leaves them open.
	Size        *ContributedWindowSize `json:"size"`
	MinimumSize *ContributedWindowSize `json:"minimumSize"`
}

// ContributedWindowSize is the size of a window body in points.
type ContributedWindowSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// ContributedCommand is one ui.commands entry, in the order Core sorted them.
type ContributedCommand struct {
	PluginIndex  int    `json:"pluginIndex"`
	PluginID     string `json:"pluginID"`
	ID           string `json:"id"`
	Title        string `json:"title"`
	ToolWindowID string `json:"toolWindowID"`
	// WindowID is the ui.windows entry the command opens, instead of a tool window.
	WindowID   string   `json:"windowID"`
	Order      int      `json:"order"`
	Placements []string `json:"placements"`
}

// ContributedCommitAction is one ui.commitActions entry (plan API-42): a button beside the commit
// message, in the order Core sorted them. Core leaves the list out when no plugin declares one.
type ContributedCommitAction struct {
	PluginIndex int    `json:"pluginIndex"`
	PluginID    string `json:"pluginID"`
	PluginName  string `json:"pluginName"`
	ID          string `json:"id"`
	Title       string `json:"title"`
	// Function is the backend function the button calls; it may answer with a message.
	Function string           `json:"function"`
	Order    int              `json:"order"`
	Icon     *ContributedIcon `json:"icon"`
	// NeedsStagedChanges disables the button while nothing is staged.
	NeedsStagedChanges bool `json:"needsStagedChanges"`
}

// ContributedAgents is a plugin that takes part in API-45, ordered by plugin ID.
type ContributedAgents struct {
	PluginIndex int      `json:"pluginIndex"`
	PluginID    string   `json:"pluginID"`
	DisplayName string   `json:"displayName"`
	Agents      []string `json:"agents"`
	// AgentDisplayNames maps agent IDs to localized display names when a translation file applies;
	// omitted when no agent name is translated.
	AgentDisplayNames map[string]string          `json:"agentDisplayNames,omitempty"`
	Permissions       []string                   `json:"permissions"`
	SessionRoots      []string                   `json:"sessionRoots"`
	Icons             map[string]ContributedIcon `json:"icons"`
}

// PluginSummary is one Installed tab row, in the order Core sorted them.
type PluginSummary struct {
	PluginIndex  int                `json:"pluginIndex"`
	PluginID     string             `json:"pluginID"`
	Name         string             `json:"name"`
	Vendor       string             `json:"vendor"`
	Permissions  []string           `json:"permissions"`
	Settings     int                `json:"settings"`
	Capabilities []PluginCapability `json:"capabilities"`
	// Interfaces are the ways the plugin draws its own interface, each once: "nativeView",
	// "processView", "web" and "view", in the words the manifest uses for the bodies.
	Interfaces []string `json:"interfaces"`
}

// PluginCapability is one thing a plugin contributes, as the Installed tab detail lists it.
type PluginCapability struct {
	Kind        string   `json:"kind"`
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Extensions  []string `json:"extensions"`
	Commands    []string `json:"commands"`
	Packaged    bool     `json:"packaged"`
	Tasks       int      `json:"tasks"`
	Description string   `json:"description"`
}

// ManifestRejection is a manifest Core refused, by its request index.
type ManifestRejection struct {
	Index int `json:"index"`
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Field   string `json:"field,omitempty"`
	} `json:"error"`
}

// InstalledContributionsOf asks Core for the contribution catalog of the installed plugins. A
// manifest Core refuses is listed in Rejected and contributes nothing; the others are unaffected.
func (c *Client) InstalledContributionsOf(ctx context.Context, plugins []InstalledPluginManifest) (InstalledContributions, error) {
	return c.InstalledContributionsLocalized(ctx, plugins, "")
}

// InstalledContributionsLocalized asks Core for the contribution catalog of the installed plugins
// with UI contribution titles localized for language when language is non-empty.
func (c *Client) InstalledContributionsLocalized(ctx context.Context, plugins []InstalledPluginManifest, language string) (InstalledContributions, error) {
	const command = "plugins.installed.contributions"
	if plugins == nil {
		plugins = []InstalledPluginManifest{}
	}
	if err := ctx.Err(); err != nil {
		return InstalledContributions{}, err
	}
	key := catalogKey(plugins, language)
	data := c.catalogs.get(key)
	if data == nil {
		if err := c.Execute(ctx, command, struct {
			Language string                    `json:"language,omitempty"`
			Plugins  []InstalledPluginManifest `json:"plugins"`
		}{language, plugins}, &data); err != nil {
			return InstalledContributions{}, err
		}
		c.catalogs.keep(key, data)
	}
	var result InstalledContributions
	if err := json.Unmarshal(data, &result); err != nil {
		return InstalledContributions{}, newParseError(command, "core response data does not match the expected shape", err.Error())
	}
	if len(result.Plugins) != len(plugins) {
		return InstalledContributions{}, newParseError(command, "plugin count does not match the request", "")
	}
	valid := func(index int) bool { return index >= 0 && index < len(plugins) }
	for _, window := range result.ToolWindows {
		if !valid(window.PluginIndex) {
			return InstalledContributions{}, newParseError(command, "invalid tool window plugin index", "")
		}
	}
	for _, window := range result.Windows {
		if !valid(window.PluginIndex) {
			return InstalledContributions{}, newParseError(command, "invalid window plugin index", "")
		}
	}
	for _, item := range result.ToolCommands {
		if !valid(item.PluginIndex) {
			return InstalledContributions{}, newParseError(command, "invalid command plugin index", "")
		}
	}
	for _, item := range result.NewItems {
		if !valid(item.PluginIndex) || item.PluginID != plugins[item.PluginIndex].PluginID {
			return InstalledContributions{}, newParseError(command, "invalid new item plugin index", "")
		}
	}
	for _, action := range result.CommitActions {
		if !valid(action.PluginIndex) {
			return InstalledContributions{}, newParseError(command, "invalid commit action plugin index", "")
		}
	}
	for _, editor := range result.CustomEditors {
		if !valid(editor.PluginIndex) || (editor.NativeView == nil) == (editor.ProcessView == nil) {
			return InstalledContributions{}, newParseError(command, "invalid custom editor", "")
		}
	}
	for _, menu := range result.FileMenus {
		if !valid(menu.PluginIndex) {
			return InstalledContributions{}, newParseError(command, "invalid file menu plugin index", "")
		}
	}
	for _, item := range result.AgentPlugins {
		if !valid(item.PluginIndex) {
			return InstalledContributions{}, newParseError(command, "invalid agent plugin index", "")
		}
	}
	for _, item := range result.Summaries {
		if !valid(item.PluginIndex) {
			return InstalledContributions{}, newParseError(command, "invalid summary plugin index", "")
		}
	}
	for _, item := range result.Localizations {
		if !valid(item.PluginIndex) {
			return InstalledContributions{}, newParseError(command, "invalid localization plugin index", "")
		}
	}
	for _, rejected := range result.Rejected {
		if !valid(rejected.Index) || rejected.Error.Code == "" {
			return InstalledContributions{}, newParseError(command, "invalid rejected manifest index", "")
		}
	}
	return result, nil
}

// Err describes the rejection for the plugin it names.
func (r ManifestRejection) Err(pluginID string) error {
	if r.Error.Field != "" {
		return fmt.Errorf("plugin %s manifest rejected: %s at %s: %s", pluginID, r.Error.Code, r.Error.Field, r.Error.Message)
	}
	return fmt.Errorf("plugin %s manifest rejected: %s: %s", pluginID, r.Error.Code, r.Error.Message)
}
