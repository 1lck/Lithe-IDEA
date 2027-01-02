package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/cli"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileassociations"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/keymapimport"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/app"
)

// newSettingsWindow makes the controller of the settings window. The settings are a window
// of their own, like the log window, so the controller is handed what it may read from its
// own thread (the language and the look of the frame last painted) and two ways back into
// the workbench, both of which only queue the work for the workbench's window thread.
func (a *App) newSettingsWindow() *settingswindow.Controller {
	return settingswindow.NewController(a.settingsWindowOptions())
}

func (a *App) settingsWindowOptions() settingswindow.Options {
	service := a.pluginListings.service
	checkBranchProtection := a.branchProtectionChecker()
	var navigation func(context.Context, []core.SettingsNavigationItem, string) ([]core.SettingsNavigationRow, error)
	if kernel, ok := a.kernel.(interface {
		SettingsNavigation(context.Context, []core.SettingsNavigationItem, string) ([]core.SettingsNavigationRow, error)
	}); ok {
		navigation = kernel.SettingsNavigation
	}
	var bundled []core.MarketplacePlugin
	if a.plugins != nil {
		bundled = a.plugins.BundledCatalog()
	}
	return settingswindow.Options{
		CLI:              cli.New(),
		CLIAction:        func(action string) { a.post(func(a *App) { a.performed("settings.cli."+action, surfaceButton) }) },
		FileAssociations: fileassociations.New(),
		AssociationAction: func(ctx context.Context, action string) context.Context {
			return a.performedIn(ctx, "settings.fileAssociations."+action, surfaceButton)
		},
		AssociationError: func(ctx context.Context, err error) {
			a.operationFailedIn(ctx, "file_associations", err)
		},
		SearchPreferences: appSearchPreferences{app: a},
		DirectoryMarks:    appDirectoryMarks{app: a},
		FileTypeMappings:  appFileTypeMappings{app: a},
		PluginInstallsClosed: func() {
			a.post(func(a *App) { a.closePluginDownloads() })
		},
		GitIdentity:  appGitIdentity{app: a},
		GitExecution: appGitExecution{app: a},
		// The settings window reports from its own jobs, which run no action of this window.
		SettingsError: func(operation string, err error) {
			(settingsToolchains{app: a}).recordFailure(pluginview.NativeFailureContext(context.Background(), err), operation, err)
		},
		SettingsNavigation: navigation,
		SettingsPages: func(ctx context.Context, language i18n.Language) ([]core.SettingsPage, error) {
			if a.plugins == nil {
				return nil, nil
			}
			return a.plugins.SettingsPages(ctx, language.Code())
		},
		MarketplaceRank: a.kernel.RankNames,
		PluginRuntime:   a.pluginSettingsRuntime,
		RestartPlugin: func(id, version, scope, workspace string) {
			a.post(func(a *App) { a.restartSettingsPlugin(id, version, scope, workspace) })
		},
		MarketplaceInstalled: func(ctx context.Context) (marketplace.Snapshot, error) {
			if a.plugins == nil {
				return marketplace.Snapshot{}, nil
			}
			plugins, err := a.plugins.SettingsCatalog(ctx)
			if err != nil {
				if plugins == nil {
					return marketplace.Snapshot{}, err
				}
				a.operationFailedIn(ctx, "plugin_settings_catalog", err)
			}
			return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: plugins}}, nil
		},
		Marketplace:     a.pluginListings.index,
		MarketplaceURL:  marketplace.CommunityRepositoryURL,
		MarketplaceIcon: a.pluginListings.icon,
		MarketplaceIconError: func(err error) {
			a.backgroundFailedIn(context.Background(), "plugin_marketplace_icon", err)
		},
		MarketplaceBundled:     bundled,
		OfficialMarketplaceURL: marketplace.OfficialIndexURL,
		MarketplaceOfficial: func(ctx context.Context) (marketplace.Snapshot, error) {
			arch := runtime.GOARCH
			if arch == "amd64" {
				arch = "x64"
			}
			return service.Fetch(ctx, marketplace.OfficialIndexURL, core.MarketplaceOfficial, runtime.GOOS+"-"+arch, pluginhost.Declared().Clone())
		},
		// The plugin page reports from the settings window's own jobs. They run no action of
		// this window, so the events are written straight from that goroutine, under no
		// operation, rather than posted to the window thread under whatever it was doing.
		MarketplaceError: func(err error) {
			a.operationFailedIn(context.Background(), "plugin_marketplace", err)
		},
		MarketplaceReady: func() {
			a.emitIn(context.Background(), core.LevelInfo, "plugins.marketplace.load.finished", nil)
		},
		MarketplaceRejected: func(_ int) {
			a.operationRejectedIn(context.Background(), "plugin_marketplace", "invalid_index_entries")
		},
		MarketplaceResized: func(width float32) {
			a.post(func(a *App) { a.setMarketplaceWidth(width) })
		},
		WindowLeft: func(state settingswindow.WindowState) {
			a.post(func(a *App) { a.setSettingsWindowState(state) })
		},
		// The plugin page paints from memory and hands every action back, so the
		// window never installs, enables or removes anything on its own thread.
		PluginState: func(id string) settingswindow.PluginState {
			states := a.pluginState.Load()
			if states == nil {
				return settingswindow.PluginState{}
			}
			return (*states)[id]
		},
		InstallPlugin: func(plugin core.MarketplacePlugin, feedback settingswindow.PluginInstallFeedback) {
			a.post(func(a *App) { a.installPlugin(plugin, feedback) })
		},
		InstalledPlugins: func() []settingswindow.PluginFacts {
			if facts := a.pluginFacts.Load(); facts != nil {
				return *facts
			}
			return nil
		},
		LanguageServerState: func(pluginID string) string {
			for _, server := range a.lspServers() {
				if server.session.PluginID == pluginID {
					return server.sharedStateName()
				}
			}
			return ""
		},
		MarketplaceSources: append([]string(nil), a.settings.MarketplaceSources...),
		SetAutoUpdatePlugins: func(on bool) {
			a.post(func(a *App) { a.setPluginAutoUpdates(on) })
		},
		FetchMarketplaceSource: func(ctx context.Context, url string) (marketplace.Snapshot, error) {
			arch := runtime.GOARCH
			if arch == "amd64" {
				arch = "x64"
			}
			return service.Fetch(ctx, url, core.MarketplaceThirdParty, runtime.GOOS+"-"+arch, pluginhost.Declared().Clone())
		},
		SetMarketplaceSources: func(urls []string) {
			a.post(func(a *App) { a.setMarketplaceSources(urls) })
		},
		InstallPluginFromFile: func(path string, feedback settingswindow.PluginInstallFeedback) {
			a.post(func(a *App) { a.installPluginFromFile(path, feedback) })
		},
		SetPluginEnabled: func(id string, enabled bool) {
			a.post(func(a *App) { a.setPluginEnabled(id, enabled) })
		},
		UninstallPlugin: func(id string) {
			a.post(func(a *App) { a.uninstallPlugin(id) })
		},
		NativeTrusted: a.nativeTrusted,
		RevokeNativeTrust: func(id string) {
			a.post(func(a *App) { a.revokeNativeTrust(id) })
		},
		SetNativeExecution: func(id string, mode core.NativeExecutionMode) {
			a.post(func(a *App) { a.setNativeExecution(id, mode) })
		},
		DefaultNativeExecution: a.defaultNativeExecution,
		SetDefaultNativeExecution: func(mode core.NativeExecutionMode) {
			a.post(func(a *App) { a.setDefaultNativeExecution(mode) })
		},
		NativeExecutionIsolable: len(nativeplugin.IsolableSurfaces()) > 0,
		ResumeNative: func(id string) {
			a.post(func(a *App) { a.resumeNative(id) })
		},
		PluginReleases:  a.pluginReleases,
		CommandInstalls: settingsCommandInstalls{app: a},
		LanguageServerInstalled: func(languageID string) {
			a.post(func(a *App) {
				for _, tab := range a.openTabs() {
					if tab.project != nil && tab.project.hasDocumentOf(languageID) {
						tab.startPluginServerExplicit(languageID)
					}
				}
			})
		},
		Language: func() i18n.Language {
			if a.shared.text.Load() == i18n.For(i18n.Chinese) {
				return i18n.Chinese
			}
			return i18n.English
		},
		Text:      a.shared.text.Load,
		Dark:      a.shared.dark.Load,
		Themes:    a.themes.published.Load,
		EditTheme: func(edit appearance.Edit) { a.post(func(a *App) { a.editTheme(edit, "") }) },
		// The look "follow the system" resolves to is the system's own, which Dark cannot
		// tell once the user has picked a look: then it reports that pick.
		SystemDark:     func() bool { return app.SystemAppearance() == app.AppearanceDark },
		SystemLanguage: a.systemLanguage,
		Version:        a.version,
		Stable:         buildinfo.Stable,
		SetLanguage: func(language string) {
			a.post(func(a *App) { a.setLanguage(language) })
		},
		SetTheme: func(theme string) {
			a.post(func(a *App) { a.setTheme(themeChoice(theme)) })
		},
		SetTabRows: func(value string) {
			a.post(func(a *App) { a.setTabRows(value) })
		},
		SetTabOverflow: func(value string) {
			a.post(func(a *App) { a.setTabOverflow(value) })
		},
		SetTabLimit: func(limit int, policy string) {
			a.post(func(a *App) { a.setTabLimit(limit, policy) })
		},
		SetHideGitGutter: func(value bool) {
			a.post(func(a *App) { a.setHideGitGutter(value) })
		},
		SetInlineGitBlame: func(value bool) {
			a.post(func(a *App) { a.setInlineGitBlame(value) })
		},
		SetHideChangeLists: func(value bool) {
			a.post(func(a *App) { a.setHideChangeLists(value) })
		},
		SetHideParentReferences: func(value bool) {
			a.post(func(a *App) { a.setHideParentReferences(value) })
		},
		SetAutoUpdateRejectedPush: func(value bool) {
			a.post(func(a *App) { a.setAutoUpdateRejectedPush(value) })
		},
		SetGitLogLimits: func(single, merged int) {
			a.post(func(a *App) { a.setGitLogLimits(single, merged) })
		},
		SetGitAutoFetch: func(on bool, interval int) {
			a.post(func(a *App) { a.setGitAutoFetch(on, interval) })
		},
		GitAutoFetchRepos: a.autoFetchReposSnapshot,
		SetGitAutoFetchRepo: func(key string, enabled bool) {
			a.post(func(a *App) { a.setGitAutoFetchRepoEnabled(key, enabled) })
		},
		ResetGitAutoFetchRepos: func() {
			a.post(func(a *App) { a.resetGitAutoFetchRepos() })
		},
		BranchProtectionRepos: a.branchProtectionReposSnapshot,
		CheckBranchProtection: checkBranchProtection,
		SetGitBranchProtectionRules: func(rules []core.BranchProtectionRule) {
			a.post(func(a *App) { a.setGitBranchProtectionRules(rules) })
		},
		SetGitBranchProtectionRepo: func(key string, rules []core.BranchProtectionRule) {
			a.post(func(a *App) { a.setGitBranchProtectionRepoOverride(key, rules) })
		},
		ClearGitBranchProtectionRepo: func(key string) {
			a.post(func(a *App) { a.clearGitBranchProtectionRepoOverride(key) })
		},
		ResetGitGlobalBranchProtection: func() {
			a.post(func(a *App) { a.resetGitGlobalBranchProtection() })
		},
		ResetGitBranchProtection: func() {
			a.post(func(a *App) { a.resetGitBranchProtection() })
		},
		SetGitConsole: func(value core.GitConsolePreferences) {
			a.post(func(a *App) { a.setGitConsolePreferences(value) })
		},
		SetGitExecutable: func(value string) {
			a.storeGitExecutable(value)
			a.post(func(a *App) { a.setGitExecutable(value) })
		},
		ProbeGitExecutable: func(ctx context.Context, candidate string) (core.GitExecutableInfo, error) {
			return (appGitIdentity{app: a}).ProbeExecutable(ctx, candidate)
		},
		SetDisableSemanticHighlight: func(value bool) {
			a.post(func(a *App) { a.setDisableSemanticHighlight(value) })
		},
		SetDisableAutoCompletion: func(value bool) {
			a.post(func(a *App) { a.setDisableAutoCompletion(value) })
		},
		SetVimMode: func(value bool) {
			a.post(func(a *App) { a.setVimMode(value) })
		},
		SetMarkdownBars: func(hideFloating, top bool) {
			a.post(func(a *App) {
				if a.settings.HideMarkdownFloatingBar == hideFloating && a.settings.MarkdownToolbar == top {
					return
				}
				a.performed("markdown.configureBars", surfaceButton)
				a.settings.HideMarkdownFloatingBar, a.settings.MarkdownToolbar = hideFloating, top
				a.markdownEditing = nil
				a.saveSettings()
				a.invalidator.Invalidate()
			})
		},
		SetMarkdownWritingModes: func(focus, typewriter bool) {
			a.post(func(a *App) {
				if a.settings.MarkdownFocusMode == focus && a.settings.MarkdownTypewriterMode == typewriter {
					return
				}
				a.performed("markdown.configureWritingModes", surfaceButton)
				a.settings.MarkdownFocusMode, a.settings.MarkdownTypewriterMode = focus, typewriter
				a.saveSettings()
				a.invalidator.Invalidate()
			})
		},
		SetMarkdownNativePreview: func(value bool) {
			a.post(func(a *App) { a.setMarkdownNativePreview(value) })
		},
		SetMarkdownHeadingNumbers: func(value bool) {
			a.post(func(a *App) { a.setMarkdownHeadingNumbers(value) })
		},
		SetDisableMarkdownRemoteImages: func(value bool) {
			a.post(func(a *App) { a.setDisableMarkdownRemoteImages(value) })
		},
		SetDisableAutoSave: func(value bool) {
			a.post(func(a *App) {
				if a.settings.DisableAutoSave != value {
					a.settings.DisableAutoSave = value
					a.saveSettings()
				}
			})
		},
		SetProcessTermination: func(value settingswindow.ProcessTermination) {
			a.post(func(a *App) { a.setProcessTermination(value) })
		},
		StopTime: a.stopTimeOption(),
		SetConsoleEncoding: func(value string) {
			a.post(func(a *App) { a.setConsoleEncoding(value) })
		},
		ConsoleEncodings:         a.consoleEncodingsOption,
		SteppingAdapters:         a.steppingAdapters,
		NormalizeSteppingFilters: a.kernel.NormalizeSteppingFilters,
		SetSteppingFilters: func(adapter string, filters *core.DebugSteppingFilters) {
			a.post(func(a *App) { a.setSteppingFilters(adapter, filters) })
		},
		SetFonts: func(fonts []fontprefs.Font) {
			a.post(func(a *App) { a.setFonts(fonts) })
		},
		SetInterfaceWeight: func(weight fontprefs.Weight) {
			a.post(func(a *App) { a.setInterfaceWeight(weight) })
		},
		InterfaceWeightSupported: interfaceWeightSupported,
		// The Fonts page lists the installed fixed-pitch families; reading them is slow, so
		// the page asks for them off its window thread.
		MonospaceFamilies:       app.MonospaceFamilies,
		AutomaticTerminalFamily: automaticTerminalFamily,
		// The Terminal page hosts the enabled terminal provider plugin's native settings
		// view and lists the shells the new-terminal menu offers, found the same way.
		TerminalProviders: a.plugins.EnabledTerminalProviders,
		KeymapImportProviders: func(ctx context.Context) []settingswindow.KeymapImportProvider {
			if a.plugins == nil {
				return nil
			}
			providers, err := a.plugins.KeymapImportProviders(ctx)
			// log-exempt: 用户取消：关闭导入对话框会取消提供者枚举。
			if err != nil && !errors.Is(err, context.Canceled) {
				a.backgroundFailedIn(ctx, "keymap_import_providers", err)
			}
			out := make([]settingswindow.KeymapImportProvider, len(providers))
			for i, p := range providers {
				out[i] = settingswindow.KeymapImportProvider{
					PluginID:    p.PluginID,
					ProviderID:  p.ProviderID,
					DisplayName: p.DisplayName,
				}
			}
			return out
		},
		ImportKeymapFromProvider: func(ctx context.Context, pluginID, providerID, sourceDir string, commandIDs []string) (settingswindow.PluginKeymapImportResult, error) {
			if a.plugins == nil {
				return settingswindow.PluginKeymapImportResult{}, settingswindow.ErrKeymapImportProviderUnavailable
			}
			outcome, err := a.plugins.ImportKeymapFromProvider(ctx, pluginID, providerID, sourceDir, commandIDs)
			if err != nil {
				if errors.Is(err, pluginservice.ErrKeymapImportSourceChanged) {
					return settingswindow.PluginKeymapImportResult{}, keymapimport.ErrChanged
				}
				return settingswindow.PluginKeymapImportResult{}, err
			}
			revalidate := outcome.Revalidate
			if revalidate != nil {
				wrapped := revalidate
				revalidate = func(rctx context.Context) error {
					if rerr := wrapped(rctx); rerr != nil {
						if errors.Is(rerr, pluginservice.ErrKeymapImportSourceChanged) {
							return keymapimport.ErrChanged
						}
						return rerr
					}
					return nil
				}
			}
			return settingswindow.PluginKeymapImportResult{
				Path:       outcome.Path,
				Incoming:   outcome.Incoming,
				Revalidate: revalidate,
			}, nil
		},
		OpenTerminalSettings: func(ctx context.Context, pluginID, providerID string, onUpdate func(json.RawMessage) error, wake func()) (settingswindow.TerminalSettingsSession, error) {
			if a.plugins == nil {
				return nil, errors.New("plugin service unavailable")
			}
			session, err := a.plugins.OpenTerminalSettings(ctx, pluginID, providerID, func(patch json.RawMessage) nativeplugin.TerminalStatus {
				if err := onUpdate(patch); errors.Is(err, context.Canceled) {
					return nativeplugin.TerminalGone
				} else if err != nil {
					return nativeplugin.TerminalInvalid
				}
				return nativeplugin.TerminalOK
			}, wake)
			if err != nil {
				return nil, err
			}
			return session, nil
		},
		TerminalShells: func() ([]localshell.Choice, string) {
			return a.listShells(), localshell.DefaultShell()
		},
		SetTerminalShell: func(value string) {
			a.post(func(a *App) { a.setTerminalShell(value) })
		},
		SetTerminalScrollback: func(lines int) {
			a.post(func(a *App) { a.setTerminalScrollback(lines) })
		},
		SetTerminalCursor: func(shape, thickness string) {
			a.post(func(a *App) { a.setTerminalCursor(shape, thickness) })
		},
		SetTerminalBehavior: func(behavior settingswindow.TerminalBehavior) {
			a.post(func(a *App) { a.setTerminalBehavior(behavior) })
		},
		ResetLayout: func() {
			a.post(func(a *App) { a.resetLayout() })
		},
		SetTreeNameLimit: func(limit int) {
			a.post(func(a *App) {
				if a.settings.TreeNameLimit != limit {
					a.settings.TreeNameLimit = limit
					a.saveSettings()
				}
			})
		},
		SetTreeNameDurationMS: func(ms int) {
			a.post(func(a *App) {
				if settingswindow.TreeNameDurationMS(a.settings.TreeNameDurationMS) != ms {
					a.settings.TreeNameDurationMS = &ms
					a.saveSettings()
				}
			})
		},
		SetHideProjectColors: func(hide bool) {
			a.post(func(a *App) {
				if a.settings.HideProjectColors != hide {
					a.settings.HideProjectColors = hide
					a.saveSettings()
				}
			})
		},
		SetCompactMode: func(compact bool) {
			a.post(func(a *App) { a.setCompactMode(compact) })
		},
		SetHideToolStripes: func(hide bool) {
			a.post(func(a *App) { a.setHideToolStripes(hide) })
		},
		// The image is the window's and its snapshot is read under its lock, so the settings
		// window reads it from its own thread; the changes run on the workbench's.
		WorkbenchBackground:       a.backgroundSnapshot,
		ChooseWorkbenchBackground: func() { a.post(func(a *App) { a.chooseBackground() }) },
		RemoveWorkbenchBackground: func() { a.post(func(a *App) { a.removeBackground() }) },
		SetWorkbenchBackgroundStrength: func(value string) {
			a.post(func(a *App) { a.setBackgroundStrength(backgroundStrengthFromString(value)) })
		},
		SetProjectOpenDestination: func(destination string) {
			a.post(func(a *App) {
				if a.settings.ProjectOpenDestination != destination {
					a.settings.ProjectOpenDestination = destination
					a.saveSettings()
				}
			})
		},
		UpdateStatus:        a.updateStatus,
		CheckForUpdates:     func() { a.post(func(a *App) { a.checkForUpdates(true) }) },
		UpdateNow:           func() { a.post(func(a *App) { a.updateNow() }) },
		CancelUpdate:        func() { a.post(func(a *App) { a.cancelUpdate() }) },
		SetAutoCheckUpdates: func(on bool) { a.post(func(a *App) { a.setAutoCheckUpdates(on) }) },
		SetUpdateChannel: func(channel string, now, restore bool) {
			a.post(func(a *App) { a.setUpdateChannel(channel, now, restore) })
		},
		SetUpdateSource:   func(channel, url string) { a.post(func(a *App) { a.setUpdateSource(channel, url) }) },
		SetDownloadSource: func(source string) { a.post(func(a *App) { a.setDownloadSource(source) }) },
		ShowUpdate:        func() { a.post(func(a *App) { a.showUpdateDialog(surfaceButton) }) },
		OpenURL:           func(address string) { a.post(func(a *App) { a.openSettingsLink(address) }) },
		SetNetwork: func(next settingswindow.NetworkSettings, password *string) {
			a.post(func(a *App) {
				a.performed("settings.network.save", surfaceButton)
				a.setNetwork(next, password)
			})
		},
		CheckNetwork: a.networkChecker(),
		SetLocalHistory: func(next settingswindow.LocalHistorySettings) {
			a.post(func(a *App) {
				a.settings.LocalHistory = next
				a.saveSettings()
			})
		},
		LocalHistory: a.localHistorySettingsSource(),
		SetEditorPreferences: func(stored core.EditorStoredPreferences, resolved core.EditorPreferences) {
			a.post(func(a *App) {
				a.setEditorPreferences(stored, resolved)
			})
		},
		SetKeymapSchemes: func(value core.KeymapSchemeResult) {
			bindings := shortcuts.Normalize(shortcuts.Overrides(value.Bindings))
			a.post(func(a *App) {
				a.settings.KeymapSchemes = value.State
				a.settings.Keymap = bindings
				a.saveSettings()
				a.invalidator.Invalidate()
			})
		},
		SetKeymap: func(value shortcuts.Overrides) {
			value = shortcuts.Normalize(value)
			a.post(func(a *App) {
				a.settings.Keymap = value
				a.saveSettings()
				a.invalidator.Invalidate()
			})
		},
		Toolchains:      settingsToolchains{app: a},
		LanguageServers: settingsLanguageServers{app: a, languages: a.syntaxRegistry()},
		ServerReleases: func(ctx context.Context) (marketplace.ServerCatalog, error) {
			catalog, err := service.LanguageServers(ctx, marketplaceHostPlatform())
			if err != nil {
				return nil, err
			}
			settingsLanguageServers{app: a}.matchToolchains(ctx, catalog)
			return catalog, ctx.Err()
		},
		DownloadServer:   settingsLanguageServers{app: a}.download,
		PluginSettings:   pluginSettingsSources{app: a},
		AIGeneration:     func() settingswindow.AIGenerationSettings { return a.inlineChoiceSnapshot().settings },
		InlineGenerators: func() []string { return a.inlineChoiceSnapshot().ids },
		SetAIGeneration: func(value settingswindow.AIGenerationSettings) {
			a.post(func(a *App) { a.setAIGenerationSettings(value) })
		},

		BuildNativeConfig: buildNativeConfigHost{app: a},
	}
}

// setMarketplaceSources stores the custom index URLs and saves the settings.
func (a *App) setMarketplaceSources(urls []string) {
	a.settings.MarketplaceSources = append([]string(nil), urls...)
	a.saveSettings()
}

func (a *App) setMarketplaceWidth(width float32) {
	if a.settings.MarketplaceWidth != width {
		a.settings.MarketplaceWidth = width
		a.saveSettings()
	}
}

// settingsWindowState is how the user last left the settings window, which the next one opens
// with.
func (s *settings) settingsWindowState() settingswindow.WindowState {
	return settingswindow.WindowState{
		Width: s.SettingsWindowWidth, Height: s.SettingsWindowHeight, Origin: s.SettingsWindowOrigin,
		Maximized: s.SettingsWindowMaximized, Page: s.SettingsWindowPage, PluginPage: s.SettingsWindowPluginPage,
	}
}

// setSettingsWindowState keeps state in s.
func (s *settings) setSettingsWindowState(state settingswindow.WindowState) {
	s.SettingsWindowWidth, s.SettingsWindowHeight, s.SettingsWindowOrigin = state.Width, state.Height, state.Origin
	s.SettingsWindowMaximized, s.SettingsWindowPage, s.SettingsWindowPluginPage = state.Maximized, state.Page, state.PluginPage
}

// setSettingsWindowState keeps how the user left the settings window, which the next one opens
// with. Mirror it to every tab so whichever tab later opens the window or saves settings
// uses it.
func (a *App) setSettingsWindowState(state settingswindow.WindowState) {
	if a.settings.settingsWindowState().Same(state) {
		return
	}
	for _, tab := range a.sessions.everyOne() {
		tab.settings.setSettingsWindowState(state)
	}
	a.settings.setSettingsWindowState(state)
	a.enqueueSettingsSave(true, &state)
}

// closeSettingsWindow closes the open settings window as this workbench closes. It keeps how
// the user left the window first, because the window reports it only once it has closed, to a
// queue this workbench no longer drains.
func (a *App) closeSettingsWindow() {
	if state, ok := a.settingsWindow.LeftWindow(); ok {
		a.setSettingsWindowState(state)
	}
	a.settingsWindow.Close()
}

// invalidateSettingsWindow repaints the open settings window after state one of its pages
// reads changed off that window's thread.
func (a *App) invalidateSettingsWindow() {
	if a.settingsWindow != nil {
		a.settingsWindow.Invalidate()
	}
}

// openSettings shows the settings window, or raises it when it is already open. surface is
// where the user started the action from, written as the catalog's token.
//
// The window is opened from a queued task because the toolkit only opens a window from a
// window thread, which the task runs on. The settings in force are read there, at the
// moment the window opens, so a window that has to be made starts from the latest ones.
func (a *App) openSettings(surface actionSurface) {
	a.openSettingsPage(surface, settingsHome)
}

// openPluginSettings shows the settings window on its plugin page.
func (a *App) openPluginSettings(surface actionSurface) {
	a.openSettingsPage(surface, settingsPlugins)
}

// openPluginSettingsSearch shows the plugin page with the marketplace search set to query.
func (a *App) openPluginSettingsSearch(surface actionSurface, query string) {
	a.openSettingsPageWith(surface, settingsMarketplace, query)
}

// openMarketplacePlugin shows the Marketplace on the community store's listing of pluginID, which
// a lithe://plugins/ link asks for. It only shows the listing; installing stays the user's click.
func (a *App) openMarketplacePlugin(surface actionSurface, pluginID string) {
	a.openSettingsPageWith(surface, settingsMarketplacePlugin, pluginID)
}

// openTerminalSettings shows the settings window on its Terminal page, where the shell new
// terminals run is picked.
func (a *App) openTerminalSettings(surface actionSurface) {
	if len(a.terminalPlugins.list) > 0 {
		a.openSettingsPage(surface, settingsTerminal)
	}
}

// openKeymapSettings shows the settings window on its Keymap page.
func (a *App) openKeymapSettings(surface actionSurface) {
	a.openSettingsPage(surface, settingsKeymap)
}

// settingsPage is the page of the settings window an action opens it on.
type settingsPage uint8

const (
	// settingsHome opens the window where it was left, or on its first page.
	settingsHome settingsPage = iota
	settingsPlugins
	settingsMarketplace
	settingsTerminal
	// settingsKeymap is the Keymap page, which the gear menu's Keymap item opens.
	settingsKeymap
	// settingsGit is the Git page under Version Control, which the settings buttons of the Git
	// console and the Git Log open.
	settingsGit
	settingsBuild
	settingsDebuggers
	settingsLanguages
	settingsLanguageServersPage
	// settingsToolchainsPage is the Toolchains page, where a build's options dialog leads to the
	// runtime its builds and launches use.
	settingsToolchainsPage
	settingsProjectStructure
	// settingsDirectoryMarks is the Directory Marks & Colors page under Appearance & Behavior.
	settingsDirectoryMarks
	// settingsInstalledPlugin is the Installed tab of the Plugins page on one plugin, whose ID is
	// the query.
	settingsInstalledPlugin
	// settingsMarketplacePlugin is the Marketplace tab on one plugin of the community store, whose
	// ID is the query; a lithe://plugins/ link leads there.
	settingsMarketplacePlugin
)

func (a *App) hasProjectStructure() bool {
	p := a.project
	return p != nil && !p.standalone && p.remote == nil
}

func (a *App) openProjectStructure(surface actionSurface) {
	if a.hasProjectStructure() {
		a.openSettingsPage(surface, settingsProjectStructure)
	}
}

func (a *App) openSettingsPage(surface actionSurface, page settingsPage) {
	a.openSettingsPageWith(surface, page, "")
}

// openInstalledPluginSettings opens the Plugins page on the installed plugin pluginID, where its
// missing commands and their installers are listed.
func (a *App) openInstalledPluginSettings(surface actionSurface, pluginID string) {
	a.openSettingsPageWith(surface, settingsInstalledPlugin, pluginID)
}

// publishWorkspaceBuildOptions refreshes settings links after detection or a project change.
func (a *App) publishWorkspaceBuildOptions(p *project) {
	a.publishBuildNativeConfigs(p)
	if a.settingsWindow == nil {
		return
	}
	a.settingsWindow.SetWorkspaceBuildOptions(a.workspaceBuildOptions(p))
}

func (a *App) workspaceBuildOptions(p *project) map[string][]settingswindow.WorkspaceBuildOptions {
	if p == nil {
		return nil
	}
	options := make(map[string][]settingswindow.WorkspaceBuildOptions)
	for i := range p.build.instances {
		instance := &p.build.instances[i]
		if !instance.hasDeclaredOptions() {
			continue
		}
		id, system, plugin := instance.ID, instance.BuildSystemID, instance.PluginID
		options[system] = append(options[system], settingswindow.WorkspaceBuildOptions{
			InstanceID: id, PluginID: plugin, Name: buildSystemName(instance), Root: buildRootDetail(instance),
			Open: func() {
				a.post(func(a *App) {
					if a.project != p {
						return
					}
					current := p.buildInstanceByID(id)
					if current == nil || current.BuildSystemID != system || current.PluginID != plugin || !current.hasDeclaredOptions() {
						return
					}
					// An open editor can contain unsaved changes. Bring it forward intact.
					if !p.build.options.open {
						a.performed("build.options.open", surfaceButton)
						a.openBuildOptions(p, current)
					}
					if a.window != nil {
						a.window.Show()
					}
				})
			},
		})
	}
	return options
}

func (a *App) settingsWindowValues() settingswindow.Values {
	marketplaceSources := []string{}
	if len(a.settings.MarketplaceSources) > 0 {
		marketplaceSources = slices.Clone(a.settings.MarketplaceSources)
	}
	// A failed resolution is logged and leaves the zero values, as editor preferences do.
	tabLimit, _ := a.resolveTabLimit(a.storedTabLimit())
	scrollback, cursorShape, cursorThickness := a.settings.TerminalScrollback, a.settings.TerminalCursorShape, a.settings.TerminalCursorThickness
	gitLogLimit, gitLogMergedLimit := a.settings.GitLogLimit, a.settings.GitLogMergedLimit
	if prefs, ok := a.resolveWorkbenchPreferences(a.storedWorkbenchPreferences()); ok {
		scrollback, cursorShape, cursorThickness = prefs.TerminalScrollback.Value, prefs.TerminalCursorShape.Value, prefs.TerminalCursorThickness.Value
		gitLogLimit, gitLogMergedLimit = prefs.GitLogLimit.Value, prefs.GitLogMergedLimit.Value
	}
	return settingswindow.Values{
		Language: a.settings.Language, Theme: string(a.settings.Theme), MarketplaceWidth: a.settings.MarketplaceWidth,
		Window:             a.settings.settingsWindowState(),
		MarketplaceSources: marketplaceSources,
		EditorTabRows:      a.settings.EditorTabRows, EditorTabOverflow: a.settings.EditorTabOverflow,
		EditorTabLimit: tabLimit.Limit, EditorTabPolicy: tabLimit.Policy,
		TerminalShell: a.settings.TerminalShell, TerminalScrollback: scrollback,
		TerminalCursorShape: cursorShape, TerminalCursorThickness: cursorThickness,
		TerminalBehavior:   a.settings.TerminalBehavior,
		TreeNameLimit:      a.settings.TreeNameLimit,
		TreeNameDurationMS: a.settings.TreeNameDurationMS,
		HideProjectColors:  a.settings.HideProjectColors, ProjectOpenDestination: a.settings.ProjectOpenDestination,
		CompactMode:     a.settings.CompactMode,
		HideToolStripes: a.settings.HideToolStripes,
		HideGitGutter:   a.settings.HideGitGutter, InlineGitBlame: a.settings.InlineGitBlame,
		HideChangeLists: a.settings.HideChangeLists, HideParentReferences: a.settings.HideParentReferences,
		GitLogLimit: gitLogLimit, GitLogMergedLimit: gitLogMergedLimit,
		GitAutoFetch: a.settings.GitAutoFetch, GitAutoFetchInterval: a.settings.GitAutoFetchInterval,
		GitAutoFetchDefault:           a.autoFetchChoices.DefaultIntervalSeconds,
		GitAutoFetchChoices:           slices.Clone(a.autoFetchChoices.Choices),
		GitAutoFetchDisabledRepos:     slices.Clone(a.settings.GitAutoFetchDisabledRepos),
		BranchProtectionDefaults:      slices.Clone(a.branchProtectionDefaults),
		BranchProtectionRules:         cloneBranchProtectionRuleSlicePtr(a.settings.BranchProtectionRules),
		BranchProtectionRepoOverrides: cloneBranchProtectionRepoOverridesMap(a.settings.BranchProtectionRepoOverrides),
		AutoUpdateRejectedPush:        a.settings.AutoUpdateRejectedPush,
		GitConsole:                    a.settings.GitConsole,
		GitExecutable:                 a.settings.GitExecutable,
		DisableSemanticHighlight:      a.settings.DisableSemanticHighlight,
		DisableAutoCompletion:         a.settings.DisableAutoCompletion,
		VimMode:                       a.settings.VimMode,
		DisableAutoSave:               a.settings.DisableAutoSave,
		MarkdownNativePreview:         a.settings.MarkdownNativePreview,
		HideMarkdownFloatingBar:       a.settings.HideMarkdownFloatingBar,
		MarkdownToolbar:               a.settings.MarkdownToolbar,
		MarkdownHeadingNumbers:        a.settings.MarkdownHeadingNumbers,
		MarkdownFocusMode:             a.settings.MarkdownFocusMode,
		MarkdownTypewriterMode:        a.settings.MarkdownTypewriterMode,
		DisableMarkdownRemoteImages:   a.settings.DisableMarkdownRemoteImages,
		ProcessTermination:            a.settings.ProcessTermination,
		ConsoleEncoding:               a.settings.ConsoleEncoding,
		SteppingFilters:               maps.Clone(a.settings.DebugSteppingFilters),
		Fonts:                         fontprefs.Normalize(a.settings.Fonts),
		InterfaceWeight:               fontprefs.ClampWeight(a.settings.InterfaceWeight),
		Keymap:                        maps.Clone(a.settings.Keymap),
		EditorPreferences:             a.editorPreferences, EditorStoredPreferences: a.settings.EditorPreferences, KeymapSchemes: a.settings.KeymapSchemes,
		Network:           a.settings.Network,
		LocalHistory:      a.settings.LocalHistory,
		AutoCheckUpdates:  a.autoCheckUpdates(),
		AutoUpdatePlugins: a.pluginAuto != nil && a.pluginAuto.enabled,
	}
}

// openSettingsPageWith is openSettingsPage with the marketplace search text the plugin page starts with.
func (a *App) openSettingsPageWith(surface actionSurface, page settingsPage, query string) {
	projectAtOpen := a.project
	if page == settingsProjectStructure {
		a.performed("project.structure", surface)
	} else {
		a.performed("settings.open", surface)
	}
	// Users can enter Plugins from any settings page. Publish native installed
	// state when the window opens, including its general-settings entry point.
	a.refreshPluginState()
	if a.application == nil {
		return
	}
	if page == settingsPlugins || page == settingsMarketplace || page == settingsInstalledPlugin || page == settingsMarketplacePlugin {
		a.reloadPluginLanguages()
	}
	a.post(func(a *App) {
		if page == settingsProjectStructure && (projectAtOpen != a.project || !a.hasProjectStructure()) {
			return
		}
		if a.application == nil || (page == settingsTerminal && len(a.terminalPlugins.list) == 0) {
			return
		}
		a.loadAutoFetchChoices()
		a.loadBranchProtectionDefaults()
		current := a.settingsWindowValues()
		var err error
		switch page {
		case settingsPlugins:
			err = a.settingsWindow.OpenPlugins(a.application, current)
		case settingsMarketplace:
			err = a.settingsWindow.OpenPluginsWithQuery(a.application, current, query)
		case settingsTerminal:
			err = a.settingsWindow.OpenTerminal(a.application, current)
		case settingsKeymap:
			err = a.settingsWindow.OpenKeymap(a.application, current)
		case settingsGit:
			err = a.settingsWindow.OpenGit(a.application, current)
		case settingsBuild:
			err = a.settingsWindow.OpenBuild(a.application, current)
		case settingsDebuggers:
			err = a.settingsWindow.OpenDebuggers(a.application, current)
		case settingsLanguages:
			err = a.settingsWindow.OpenLanguages(a.application, current)
		case settingsLanguageServersPage:
			err = a.settingsWindow.OpenLanguageServers(a.application, current)
		case settingsProjectStructure:
			err = a.settingsWindow.OpenProjectStructure(a.application, current)
		case settingsToolchainsPage:
			err = a.settingsWindow.OpenToolchains(a.application, current)
		case settingsDirectoryMarks:
			err = a.settingsWindow.OpenDirectoryMarks(a.application, current)
		case settingsInstalledPlugin:
			err = a.settingsWindow.OpenInstalledPlugin(a.application, current, query)
		case settingsMarketplacePlugin:
			err = a.settingsWindow.OpenMarketplacePlugin(a.application, current, query)
		default:
			err = a.settingsWindow.Open(a.application, current)
		}
		if err != nil {
			a.operationFailed("settings_open", err)
			a.notifyError(a.text.Errors.SettingsFailed(err.Error()))
		}
	})
}

// openSettingsLink opens a link of the settings window, such as the About page's, in the
// browser. When the system cannot, the window says so and the log records why.
func (a *App) openSettingsLink(address string) {
	a.performed("settings.openLink", surfaceButton)
	if err := openURL(address); err != nil {
		a.operationFailed("settings_open_link", err)
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.settings.openLinkFailed", map[string]string{"reason": err.Error()}))
	}
}

func (a *App) gitExecutablePath() string {
	if a == nil {
		return ""
	}
	if p := a.gitExecutable.Load(); p != nil {
		return *p
	}
	return ""
}

type gitSettingsProject struct {
	root    string
	remote  bool
	allowed func() bool
}

func (a *App) storeGitExecutable(path string) string {
	trimmed := strings.TrimSpace(path)
	if a != nil {
		a.gitExecutable.Store(&trimmed)
	}
	return trimmed
}

func (a *App) setGitExecutable(path string) {
	trimmed := a.storeGitExecutable(path)
	if a.settings.GitExecutable == trimmed {
		return
	}
	a.settings.GitExecutable = trimmed
	a.saveSettings()
}

type gitSetupKernel interface {
	GitExecutable(ctx context.Context, candidate string) (core.GitExecutableInfo, error)
	GitRepositorySetup(ctx context.Context, root string, scope core.GitIdentityScope, includeSigningKeys bool) (core.GitSetupState, error)
	GitConfigureIdentity(ctx context.Context, req core.GitConfigureIdentityRequest) (core.GitSetupState, error)
}

type appGitIdentity struct {
	app *App
}

func (g appGitIdentity) requestContext(ctx context.Context) (string, context.Context, error) {
	if g.app != nil {
		ctx = core.WithGitExecutable(ctx, g.app.gitExecutablePath)
		if snap := g.app.gitProject.Load(); snap != nil && !snap.remote && snap.root != "" {
			if snap.allowed != nil {
				ctx = core.WithProjectCodeAllowed(ctx, snap.allowed)
			}
			return snap.root, ctx, nil
		}
	}
	root, err := os.UserHomeDir()
	return root, ctx, err
}

func (g appGitIdentity) ProbeExecutable(ctx context.Context, candidate string) (core.GitExecutableInfo, error) {
	kernel, ok := g.app.kernel.(gitSetupKernel)
	if !ok {
		return core.GitExecutableInfo{}, errors.New("git executable probe is unavailable")
	}
	return kernel.GitExecutable(ctx, candidate)
}

func (g appGitIdentity) Inspect(ctx context.Context, scope core.GitIdentityScope) (core.GitSetupState, error) {
	kernel, ok := g.app.kernel.(gitSetupKernel)
	if !ok {
		return core.GitSetupState{}, errors.New("git setup is unavailable")
	}
	root, reqCtx, err := g.requestContext(ctx)
	if err != nil {
		return core.GitSetupState{}, err
	}
	return kernel.GitRepositorySetup(reqCtx, root, scope, true)
}

func (g appGitIdentity) Configure(ctx context.Context, req core.GitConfigureIdentityRequest) (core.GitSetupState, error) {
	kernel, ok := g.app.kernel.(gitSetupKernel)
	if !ok {
		return core.GitSetupState{}, errors.New("git setup is unavailable")
	}
	root, reqCtx, err := g.requestContext(ctx)
	if err != nil {
		return core.GitSetupState{}, err
	}
	req.Root = root
	req.IncludeSigningKeys = true
	return kernel.GitConfigureIdentity(reqCtx, req)
}

type gitExecutionKernel interface {
	GitRepositorySetup(context.Context, string, core.GitIdentityScope, bool) (core.GitSetupState, error)
	GitExecutionInspect(context.Context, string, core.GitIdentityScope) (core.GitExecutionState, error)
	GitExecutionConfigure(context.Context, core.GitExecutionConfigureRequest) (core.GitExecutionState, error)
}

type appGitExecution struct {
	app *App
}

func (g appGitExecution) target(ctx context.Context, kernel gitExecutionKernel, scope core.GitIdentityScope) (settingswindow.GitExecutionTarget, core.GitIdentityScope, context.Context, error) {
	root, reqCtx, err := (appGitIdentity{app: g.app}).requestContext(ctx)
	if err != nil {
		return settingswindow.GitExecutionTarget{}, scope, reqCtx, err
	}
	setup, err := kernel.GitRepositorySetup(reqCtx, root, scope, false)
	if err != nil {
		return settingswindow.GitExecutionTarget{}, scope, reqCtx, err
	}
	if !setup.IsRepository && scope == core.GitIdentityLocal {
		scope = core.GitIdentityGlobal
		setup, err = kernel.GitRepositorySetup(reqCtx, root, scope, false)
		if err != nil {
			return settingswindow.GitExecutionTarget{}, scope, reqCtx, err
		}
	}
	target := settingswindow.GitExecutionTarget{Root: root, IsRepository: setup.IsRepository}
	if setup.TargetFile != nil {
		target.File = *setup.TargetFile
	}
	return target, scope, reqCtx, nil
}

func (g appGitExecution) Inspect(ctx context.Context, scope core.GitIdentityScope) (settingswindow.GitExecutionSnapshot, error) {
	kernel, ok := g.app.kernel.(gitExecutionKernel)
	if !ok {
		return settingswindow.GitExecutionSnapshot{}, errors.New("git execution settings unavailable")
	}
	target, scope, reqCtx, err := g.target(ctx, kernel, scope)
	if err != nil {
		return settingswindow.GitExecutionSnapshot{}, err
	}
	policy, err := kernel.GitExecutionInspect(reqCtx, target.Root, scope)
	return settingswindow.GitExecutionSnapshot{Target: target, Policy: policy}, err
}

func (g appGitExecution) Configure(ctx context.Context, expected settingswindow.GitExecutionTarget, req core.GitExecutionConfigureRequest) (settingswindow.GitExecutionSnapshot, error) {
	ctx = g.app.performedIn(ctx, "git.execution.configure", surfaceButton)
	kernel, ok := g.app.kernel.(gitExecutionKernel)
	if !ok {
		return settingswindow.GitExecutionSnapshot{}, errors.New("git execution settings unavailable")
	}
	target, scope, reqCtx, err := g.target(ctx, kernel, req.Scope)
	if err != nil {
		return settingswindow.GitExecutionSnapshot{}, err
	}
	if target != expected || scope != req.Scope {
		return settingswindow.GitExecutionSnapshot{}, settingswindow.ErrGitExecutionTargetChanged
	}
	req.Root = target.Root
	policy, err := kernel.GitExecutionConfigure(reqCtx, req)
	return settingswindow.GitExecutionSnapshot{Target: target, Policy: policy}, err
}
