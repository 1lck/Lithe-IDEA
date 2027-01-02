package workbench

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
)

const (
	// pluginPrepareTimeout bounds checking and unpacking one downloaded package.
	// Downloading it has no time limit: the download ends when nothing arrives for
	// a minute, or when the review window is closed.
	pluginPrepareTimeout = 5 * time.Minute
	// pluginInstallTimeout bounds the context-aware work after confirmation and during removal.
	pluginInstallTimeout = 2 * time.Minute
	// pluginStateTimeout bounds a listing of the installed packages.
	pluginStateTimeout = 30 * time.Second
)

// refreshPluginState reloads what the marketplace page shows about installed
// plugins. It is called when the page opens and after every change, and it answers
// from memory while painting.
func (a *App) refreshPluginState() {
	if a.plugins == nil {
		return
	}
	state := a.settingsSaveState()
	a.pluginFactsRequest++
	request := a.pluginFactsRequest
	a.pluginExecutionRevision = state.pluginExecutionRevision.Load()
	a.background(nil, pluginStateTimeout, func(ctx context.Context) func(*App) {
		entries, err := a.plugins.CurrentInstalled(ctx)
		facts, factsErr := installedPluginFacts(ctx, a.plugins, entries, a.plugins.Manager)
		executions, executionErr := a.plugins.NativeExecutions(ctx, entries)
		for i := range facts {
			facts[i].Execution = executions[facts[i].ID]
		}
		defaultExecution, defaultExecutionErr := a.plugins.DefaultNativeExecution()
		trusted, trustErr := a.plugins.NativeTrustedPlugins()
		err = errors.Join(err, factsErr, executionErr, defaultExecutionErr, trustErr)
		return func(a *App) {
			if request != a.pluginFactsRequest || a.pluginExecutionRevision != state.pluginExecutionRevision.Load() {
				return
			}
			a.pluginFacts.Store(&facts)
			if defaultExecutionErr == nil {
				a.pluginDefaultExecution.Store(&defaultExecution)
			}
			a.storeNativeTrust(trusted)
			if err != nil {
				a.backgroundFailed("plugin_list", err)
				if entries == nil {
					return
				}
			}
			states := make(map[string]settingswindow.PluginState, len(entries))
			for _, entry := range entries {
				states[entry.Installed.ID] = settingswindow.PluginState{
					Installed: true,
					Version:   entry.Installed.Version,
					Enabled:   entry.Enabled,
				}
			}
			previous := a.pluginState.Load()
			changed := previous == nil || !maps.Equal(*previous, states)
			if changed {
				// An open New Project window lists the generators again, and the open project
				// reads the debug adapters the changed plugins declare.
				a.newProject.revision++
				if previous != nil {
					a.refreshTerminalPlugins()
				}
				a.invalidateDebugAdapters(a.project)
			}
			a.pluginState.Store(&states)
			if a.settingsWindow != nil {
				if changed {
					a.settingsWindow.PluginRegistryChanged()
				} else {
					a.settingsWindow.Invalidate() // the facts may have changed
				}
			}
		}
	})
}

// storeNativeTrust replaces the remembered native-trust set the plugin page reads.
func (a *App) storeNativeTrust(ids []string) {
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		set[id] = struct{}{}
	}
	a.pluginNativeTrust.Store(&set)
}

// nativeTrusted reports from memory whether the user granted id an always-trust
// grant for its native views. It is read while the settings window paints.
func (a *App) nativeTrusted(id string) bool {
	set := a.pluginNativeTrust.Load()
	if set == nil {
		return false
	}
	_, ok := (*set)[id]
	return ok
}

// nativeTrustPersisted refreshes the remembered native-trust set after an always-trust
// grant was written, so an open plugin page shows the revoke entry. It runs on a worker.
func (a *App) nativeTrustPersisted() {
	if a.plugins == nil {
		return
	}
	trusted, err := a.plugins.NativeTrustedPlugins()
	a.post(func(a *App) {
		if err != nil {
			a.backgroundFailed("plugin_native_trust", err)
			return
		}
		a.storeNativeTrust(trusted)
		if a.settingsWindow != nil {
			a.settingsWindow.Invalidate()
		}
	})
}

// revokeNativeTrust forgets the user's always-trust grant for id's native views,
// so the plugin's next native view asks again, and repaints the plugin page.
func (a *App) revokeNativeTrust(id string) {
	if a.plugins == nil {
		return
	}
	a.background(nil, pluginStateTimeout, func(ctx context.Context) func(*App) {
		err := a.plugins.RevokeNativeTrust(id)
		return func(a *App) {
			if err != nil {
				a.operationFailed("plugin_native_trust", err)
				return
			}
			set := make(map[string]struct{})
			if current := a.pluginNativeTrust.Load(); current != nil {
				for trusted := range *current {
					if trusted != id {
						set[trusted] = struct{}{}
					}
				}
			}
			a.pluginNativeTrust.Store(&set)
			if a.settingsWindow != nil {
				a.settingsWindow.Invalidate()
			}
		}
	})
}

// defaultNativeExecution reports from memory the global default run mode for native plugins.
// It is read while the settings window paints.
func (a *App) defaultNativeExecution() core.NativeExecutionMode {
	if mode := a.pluginDefaultExecution.Load(); mode != nil && *mode != "" {
		return *mode
	}
	return core.NativeExecutionAuto
}

// The plugin service owns these preferences in separate files. Each open
// list asks Core for the effective modes again after a write, even if the
// window that made the choice closed while saving it.
func (state *editorPreferencesPublication) publishPluginExecutionChange() {
	state.pluginExecutionRevision.Add(1)
	state.invalidate()
}

func (a *App) setDefaultNativeExecution(mode core.NativeExecutionMode) {
	a.saveNativeExecution(func() error { return a.plugins.SetDefaultNativeExecution(mode) })
}

func (a *App) setNativeExecution(id string, mode core.NativeExecutionMode) {
	a.saveNativeExecution(func() error { return a.plugins.SetNativeExecution(id, mode) })
}

func (a *App) saveNativeExecution(save func() error) {
	if a.plugins == nil {
		return
	}
	state := a.settingsSaveState()
	// Reserve the write in submission order across windows. Only background
	// workers wait for a previous write, including after a failed save.
	done := make(chan struct{})
	state.Lock()
	previous := state.pluginExecutionTail
	state.pluginExecutionTail = done
	state.Unlock()
	a.background(nil, pluginStateTimeout, func(context.Context) func(*App) {
		defer close(done)
		if previous != nil {
			<-previous
		}
		err := save()
		// Choosing in-process can persist the mode before clearing crash
		// history fails. Reload the persisted choice on either outcome.
		state.publishPluginExecutionChange()
		if err != nil {
			return func(a *App) { a.operationFailed("plugin_native_execution", err) }
		}
		return nil
	})
}

// resumeNative lets a plugin's native code run again that was paused because it crashed Lithe
// repeatedly.
func (a *App) resumeNative(id string) {
	if a.plugins == nil {
		return
	}
	a.performed(actionResumeNative, surfaceButton)
	a.background(nil, pluginStateTimeout, func(context.Context) func(*App) {
		err := a.plugins.ResumeNative(id)
		return func(a *App) { a.nativeResumed(err) }
	})
}

const actionResumeNative = "plugin.native.resume"

func (a *App) nativeResumed(err error) {
	if err != nil {
		a.operationFailed("plugin_native_resume", err)
		return
	}
	a.settingsSaveState().publishPluginExecutionChange()
}

// installPlugin queues download, preparation and review for the settings window.
func (a *App) installPlugin(plugin core.MarketplacePlugin, feedback settingswindow.PluginInstallFeedback) {
	availability := plugin.Availability
	if plugin.Bundled {
		a.performed("plugin.install.marketplace", surfaceButton)
		a.preparePluginInstall(feedback, func(ctx context.Context) (plugininstall.Plan, error) {
			ctx, cancel := context.WithTimeout(ctx, pluginPrepareTimeout)
			defer cancel()
			if feedback.Preparing != nil {
				feedback.Preparing()
			}
			return a.plugins.PrepareBundledRestore(ctx, plugin.ID, availability.Version)
		})
		return
	}
	if a.pluginDownloads == nil {
		a.pluginDownloads = marketplace.NewArchiveSession(nil)
	}
	downloads := a.pluginDownloads
	if feedback.Batch {
		a.performed("plugin.update.all", surfaceButton)
	} else {
		a.performed("plugin.install.marketplace", surfaceButton)
	}
	a.preparePluginInstall(feedback, func(ctx context.Context) (plugininstall.Plan, error) {
		downloader := marketplace.NewArchiveDownloader(nil)
		var previous plugintrust.Record
		if plugin.MarketplaceDeltasURL != "" {
			var err error
			previous, _, err = a.installedMarketplaceApproval(ctx, plugin.ID)
			if err != nil && ctx.Err() == nil {
				a.backgroundFailedIn(ctx, "plugin_delta_base", err)
			}
		}
		archive, err := a.downloadMarketplacePlugin(ctx, downloader, plugin, previous, func() (*marketplace.DownloadedArchive, error) {
			mode, resolved := a.downloadSourcePolicy()
			urls := marketplace.CandidateArchiveURLs(plugin, mode, resolved)
			return downloads.DownloadMirrors(ctx, availability, urls, feedback.Progress, func(err error) {
				a.backgroundFailedIn(ctx, "plugin_marketplace_mirror", err)
			})
		}, feedback.Progress)
		if err != nil {
			return plugininstall.Plan{}, err
		}
		defer func() {
			a.recordPluginInstallCleanup(ctx, archive.Discard())
		}()
		if feedback.Preparing != nil {
			feedback.Preparing()
		}
		plan, err := a.preparePlugin(ctx, plugininstall.Request{
			ArchivePath:         archive.Path(),
			Root:                a.plugins.Root,
			Source:              plugintrust.Marketplace,
			ArchiveSHA256:       availability.SHA256,
			MarketplaceIndexURL: plugin.MarketplaceIndexURL,
			ExpectedID:          plugin.ID,
			ExpectedVersion:     availability.Version,
		})
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			a.recordPluginInstallCleanup(ctx, downloads.Forget(archive))
		}
		if err == nil && feedback.ReuseInstalledApproval {
			// An approval for a previously installed target version cannot grant
			// permissions absent from the currently installed version.
			plan.Decision = plugintrust.Decision{Reason: "the installed approval does not cover this update"}
			currentPrev, currentFound, prevErr := a.installedMarketplaceApproval(ctx, plugin.ID)
			if prevErr != nil && ctx.Err() == nil {
				a.backgroundFailedIn(ctx, "plugin_update_approval", prevErr)
			} else if prevErr == nil && plugintrust.MayAutoUpdate(currentPrev, currentFound, plugin.MarketplaceIndexURL, plan.Review) {
				plan.Decision.Reuse = true
				plan.Decision.Reason = ""
			}
		}
		return plan, err
	})
}

func (a *App) closePluginDownloads() {
	downloads := a.pluginDownloads
	a.pluginDownloads = nil
	if downloads != nil {
		a.background(nil, 0, func(ctx context.Context) func(*App) {
			a.recordPluginInstallCleanup(ctx, downloads.Close())
			return nil
		})
	}
}

// installPluginFromFile submits a local package to the same review.
func (a *App) installPluginFromFile(path string, feedback settingswindow.PluginInstallFeedback) {
	a.performed("plugin.install.disk", surfaceButton)
	a.preparePluginInstall(feedback, func(ctx context.Context) (plugininstall.Plan, error) {
		return a.preparePlugin(ctx, plugininstall.Request{
			ArchivePath: path,
			Root:        a.plugins.Root,
			Source:      plugintrust.Disk,
		})
	})
}

func (a *App) preparePluginInstall(feedback settingswindow.PluginInstallFeedback, prepare func(context.Context) (plugininstall.Plan, error)) {
	if a.plugins == nil {
		a.operationFailed("plugin_install", errors.New("plugin service unavailable"))
		if feedback.Failure != nil {
			feedback.Failure(errors.New("plugin service unavailable"))
		}
		feedback.Finish(true)
		return
	}
	// Register the worker on the workbench thread so application shutdown waits
	// for cancelled downloads and unapproved packages to be cleaned up.
	a.background(nil, 0, func(work context.Context) func(*App) {
		// The review window's context ends the install; the install still belongs to the
		// action that started it, so its records and Core requests carry its op.
		origin := core.OriginOf(work)
		ctx := core.WithOrigin(feedback.Context, origin)
		finishStaging, err := pluginpkg.ProtectStaging(ctx, a.plugins.Root)
		var plan plugininstall.Plan
		if err == nil {
			defer func() { a.recordPluginInstallCleanup(work, finishStaging()) }()
			plan, err = prepare(ctx)
		}
		if err != nil {
			// log-exempt: 用户取消：关闭审查窗口取消未完成的安装。
			cancelled := feedback.Context.Err() != nil
			if cancelled && errors.Is(err, context.Canceled) {
				return nil
			}
			a.operationFailedIn(work, "plugin_install", err)
			if !cancelled {
				if feedback.Failure != nil {
					feedback.Failure(err)
				}
				feedback.Finish(true)
			}
			return nil
		}
		// The worker holds staging until the originating window accepts the
		// verified package; a cancelled window discards it before installation.
		if !feedback.Review(plan.Version, plan.Review, plan.Decision.Reuse) {
			a.recordPluginInstallCleanup(work, a.plugins.Installer.Discard(plan))
			return nil
		}
		commitCtx, cancelCommit := context.WithTimeout(core.WithOrigin(context.Background(), origin), pluginInstallTimeout)
		defer cancelCommit()
		stop := context.AfterFunc(work, cancelCommit)
		defer stop()
		return a.commitPluginInstall(commitCtx, plan, feedback)
	})
}

// preparePlugin checks and unpacks a package for review, within pluginPrepareTimeout.
func (a *App) preparePlugin(ctx context.Context, request plugininstall.Request) (plugininstall.Plan, error) {
	ctx, cancel := context.WithTimeout(ctx, pluginPrepareTimeout)
	defer cancel()
	return a.plugins.Installer.Prepare(ctx, request)
}

// recordPluginInstallCleanup records a download or staging package the install could not
// remove, under the action ctx belongs to. It is safe from any goroutine.
func (a *App) recordPluginInstallCleanup(ctx context.Context, err error) {
	if err != nil {
		fields := core.LogErrorFields(err)
		fields["stage"] = "plugin_install_cleanup"
		a.emitIn(ctx, core.LevelWarn, "app.storage.maintenance_failed", fields)
	}
}

func (a *App) commitPluginInstall(ctx context.Context, plan plugininstall.Plan, feedback settingswindow.PluginInstallFeedback) func(*App) {
	ticket := a.plugins.ReserveLifecycle(plan.ID)
	result := a.plugins.CommitInstall(ctx, ticket, plan, feedback.Preparing)
	if result.CleanupErr != nil {
		a.recordPluginInstallCleanup(ctx, result.CleanupErr)
	}
	var displaced displacement
	if result.Installed {
		displaced = a.describeDisplacement(ctx, plan.ID, result.Displaced)
	} else {
		a.recordPluginInstallCleanup(ctx, a.plugins.Installer.Discard(plan))
	}
	return func(a *App) {
		if result.EnableErr != nil {
			a.operationFailed("plugin_enable", result.EnableErr)
		}
		if result.ApprovalErr != nil {
			// The package is on disk; only its approval record failed, so the
			// user is not told the installation failed. The next installation
			// of the same version asks again.
			a.operationFailed("plugin_approval", result.ApprovalErr)
		} else if result.CommitErr != nil {
			if !errors.Is(result.CommitErr, context.Canceled) {
				a.operationFailed("plugin_commit", result.CommitErr)
			}
			// log-exempt: the user may cancel runtime preparation before publication.
		}
		// Always stop displaced plugins' programs even if a later transaction
		// for plan.ID superseded this install callback; stopDisplaced checks
		// displacement observations before acting and startPluginServerExplicit picks
		// whichever plugin currently owns each shared language.
		a.stopDisplaced(displaced)
		a.publishPluginLifecycleChange(plan.ID, ticket)
		if !result.Installed && feedback.Failure != nil {
			feedback.Failure(result.CommitErr)
		}
		feedback.Finish(!result.Installed)
	}
}

// applyPluginLifecycleChange updates plugin state across every tab and, when reload is
// true, reloads languages and refreshes build and language services in open projects.
func (a *App) applyPluginLifecycleChange(reload bool) {
	for _, tab := range a.everyTab() {
		if reload {
			tab.invalidateBuild(tab.project)
			tab.reloadPluginLanguages()
		}
		tab.refreshTerminalPlugins()
		if tab.settingsWindow != nil {
			tab.settingsWindow.PluginRegistryChanged()
		}
		tab.refreshPluginState()
	}
	if reload {
		for _, tab := range a.openTabs() {
			if p := tab.project; p != nil {
				tab.loadBuildSystems(p)
				// Opening a file normally requests its server. A plugin installed
				// later must also get the files that were already open.
				languages := make(map[string]bool)
				for _, d := range p.docs.list {
					if !d.virtual && !d.scratch && d.languageID != "" && !languages[d.languageID] {
						languages[d.languageID] = true
						tab.requestPluginServer(d.languageID, true, false)
					}
				}
			}
		}
	}
}

// recordPluginRuntimeIssue records automatic repair and cleanup at the native I/O boundary.
func (a *App) recordPluginRuntimeIssue(ctx context.Context, err error) {
	fields := core.LogErrorFields(err)
	fields["stage"] = "plugin_runtime_repair"
	a.emitIn(ctx, core.LevelWarn, "app.storage.maintenance_failed", fields)
}

// setPluginEnabled turns an installed plugin on or off.
func (a *App) setPluginEnabled(id string, enabled bool) {
	if a.plugins == nil {
		return
	}
	ticket := a.plugins.ReserveLifecycle(id)
	var server *pluginservice.LanguageSession
	var stop func(context.Context) error
	if !enabled {
		ticket.Suppress()
		server, stop = a.detachPluginPrograms(id)
	}
	a.background(nil, pluginStateTimeout+pluginServerStopTimeout, func(ctx context.Context) func(*App) {
		var err error
		var displaced displacement
		if enabled {
			// Enabling a plugin turns off the plugins that served one of its
			// languages; their programs stop once the window has detached them.
			var list []pluginservice.DisplacedPlugin
			list, err = a.plugins.EnableWithTicket(ctx, ticket, id)
			displaced = a.describeDisplacement(ctx, id, list)
		} else {
			err = a.plugins.DisableWithTicket(ctx, ticket, id, server, stop)
		}
		return func(a *App) {
			if err != nil {
				a.operationFailed("plugin_enable", err)
			}
			a.stopDisplaced(displaced)
			a.publishPluginLifecycleChange(id, ticket)
		}
	})
}

// uninstallPlugin removes every installed version of a plugin.
func (a *App) uninstallPlugin(id string) {
	if a.plugins == nil {
		return
	}
	states := a.pluginState.Load()
	installed := states != nil && (*states)[id].Installed
	if !installed && !a.plugins.HasActiveLifecycle(id) {
		return
	}
	// Reserve the transaction and detach native owners on the window thread before
	// asking Core to remove anything. The stopPrograms step waits for every tab
	// and peer window, including late starts.
	ticket := a.plugins.ReserveLifecycle(id)
	ticket.Suppress()
	server, stop := a.detachPluginPrograms(id)
	a.background(nil, pluginInstallTimeout, func(ctx context.Context) func(*App) {
		err := a.plugins.UninstallWithTicket(ctx, ticket, id, server, stop)
		duplicate := errors.Is(err, pluginmanager.ErrUnknownPlugin)
		return func(a *App) {
			if err != nil {
				if duplicate {
					// log-exempt: 预期的缺失：重复触发卸载时前序事务已完成删除。
				} else {
					a.operationFailed("plugin_uninstall", err)
				}
			}
			a.publishPluginLifecycleChange(id, ticket)
		}
	})
}

// reloadPluginLanguages registers the languages and tool windows of the enabled plugins, and
// hands Core the folders they hide.
//
// The registry replaces its plugin languages whole, the catalog its plugin tool windows and
// Core its plugin-declared folders, so a plugin that was disabled or removed loses its
// highlighting, its windows and its hidden folders in the same pass that registers a new one.
func (a *App) reloadPluginLanguages() {
	if a.plugins == nil || a.plugins.Manager == nil {
		return
	}
	registry := a.syntaxRegistry()
	generation := a.pluginReloadGeneration.Add(1)
	if a.initialLanguageLoad.Load() == nil {
		a.initialLanguageLoad.CompareAndSwap(nil, &languageLoad{done: make(chan struct{})})
	}
	finishInitial := func() {
		if l := a.initialLanguageLoad.Load(); l != nil {
			l.finish()
		}
	}
	terminalTicket := a.terminalPlugins.ticket()
	a.background(nil, pluginStateTimeout, func(ctx context.Context) func(*App) {
		if a.pluginReloadGeneration.Load() != generation {
			return nil
		}
		entries, err := a.plugins.Manager.Installed()
		if err != nil {
			if a.pluginReloadGeneration.Load() == generation {
				finishInitial()
			}
			return func(a *App) {
				if a.pluginReloadGeneration.Load() == generation {
					a.backgroundFailed("plugin_languages", err)
				}
			}
		}
		abortOnCancel := func(err error) (func(*App), bool) {
			cancelErr := ctx.Err()
			if cancelErr == nil {
				return nil, false
			}
			if !errors.Is(err, cancelErr) {
				err = errors.Join(err, cancelErr)
			}
			if a.pluginReloadGeneration.Load() == generation {
				finishInitial()
			}
			return func(a *App) {
				if a.pluginReloadGeneration.Load() != generation {
					return
				}
				// log-exempt: 用户取消：插件重读任务已取消。
				if !errors.Is(cancelErr, context.Canceled) {
					a.backgroundFailed("plugin_languages", err)
				}
			}, true
		}
		snapshot, snapshotErr := a.plugins.ReadInstalled(ctx, entries)
		if apply, cancelled := abortOnCancel(snapshotErr); cancelled {
			return apply
		}
		// Before the backends: an updated one lists the plugins it connects to when it starts.
		a.pluginReloadMu.Lock()
		if a.pluginReloadGeneration.Load() != generation {
			a.pluginReloadMu.Unlock()
			return nil
		}
		relayErr := a.plugins.RefreshFunctionRelay(ctx, snapshot)
		a.pluginReloadMu.Unlock()
		if apply, cancelled := abortOnCancel(relayErr); cancelled {
			return apply
		}
		backendErr := a.plugins.RefreshBackends(ctx, snapshot)
		if apply, cancelled := abortOnCancel(backendErr); cancelled {
			return apply
		}
		languages, loadErr := a.plugins.LoadLanguagesFromSnapshot(ctx, snapshot)
		loadErr = errors.Join(snapshotErr, loadErr)
		if apply, cancelled := abortOnCancel(loadErr); cancelled {
			return apply
		}
		failedCount := 0
		publishedEarly := false
		if initial := a.initialLanguageLoad.Load(); initial != nil && !initial.closed.Load() {
			a.pluginReloadMu.Lock()
			if a.pluginReloadGeneration.Load() != generation {
				a.pluginReloadMu.Unlock()
				return nil
			}
			if !initial.closed.Load() {
				// Publish the first language snapshot on the worker before allowing restored
				// documents to resolve. They need no tool window or visibility results.
				failed, _ := registry.SetPluginLanguages(languages)
				failedCount = len(failed)
				publishedEarly = true
				initial.finish()
			}
			a.pluginReloadMu.Unlock()
		}
		if a.pluginReloadGeneration.Load() != generation {
			return nil
		}
		windows, windowsErr := snapshot.ToolWindows()
		applicationWindows := snapshot.ApplicationWindows()
		commitActions := snapshot.CommitActions()
		newItems := snapshot.NewItems()
		editors, fileMenus := snapshot.CustomEditors(), snapshot.FileMenus()
		projectFiles := snapshot.ProjectFileNames()
		inlineGenerators := snapshot.WorkspaceExporters("ai.generate", 1)
		readIcon := func(pluginID, directory string, icon pluginicons.Declaration) {
			if icon.Path == "" {
				return
			}
			if err := a.pluginIcons.Read(pluginID, directory, icon); err != nil {
				a.backgroundFailedIn(ctx, "plugin_icon", fmt.Errorf("%s: %w", pluginID, err))
			}
		}
		for _, window := range windows {
			if ctx.Err() != nil || a.pluginReloadGeneration.Load() != generation {
				return nil
			}
			readIcon(window.PluginID, window.Package, window.Icon)
		}
		for _, item := range newItems {
			if ctx.Err() != nil || a.pluginReloadGeneration.Load() != generation {
				return nil
			}
			readIcon(item.PluginID, item.Package, item.Asset)
		}
		for _, action := range commitActions {
			if ctx.Err() != nil || a.pluginReloadGeneration.Load() != generation {
				return nil
			}
			readIcon(action.PluginID, action.Package, action.Icon)
		}
		for _, menu := range fileMenus {
			for _, icon := range menu.Icons() {
				if ctx.Err() != nil || a.pluginReloadGeneration.Load() != generation {
					return nil
				}
				readIcon(menu.PluginID, menu.Package, icon)
			}
		}
		snippets, snippetsErr := snapshot.Snippets()
		commands, commandsErr := snapshot.ToolCommands()
		terminalPlugins := snapshot.TerminalProviders()
		vcsPlugins, vcsErr := snapshot.VcsPlugins()
		a.pluginReloadMu.Lock()
		stale := a.pluginReloadGeneration.Load() != generation
		var hidden hiddenDirectories
		if !stale {
			hidden = a.configureVisibility(ctx, snapshot, vcsPlugins)
		}
		a.pluginReloadMu.Unlock()
		if stale {
			return nil
		}
		return func(a *App) {
			if a.pluginReloadGeneration.Load() != generation {
				return
			}
			if sub := a.settingsSubscription; sub != nil {
				sub.themes.SetPlugins(snapshot.Themes())
			}
			a.applyHiddenDirectories(hidden)
			if p := a.project; p != nil && !p.everywhereSymbols.discovering {
				p.everywhereSymbols.discoveryStarted = false
				if a.everywhereView.open && everywhereShowsSymbols(p.everywhere.scope) {
					a.discoverEverywhereLanguages(p)
				}
			}
			if commandsErr != nil {
				a.backgroundFailed("plugin_tool_commands", commandsErr)
			}
			a.pluginCommands = commands
			a.plugins.SetSnippets(snippets)
			a.pluginCommitActions = commitActions
			a.pluginNewItems = newItems
			a.setPluginFiles(editors, fileMenus)
			a.projectFileNames = projectFiles
			if p := a.project; p != nil && entries != nil {
				p.runConfigs.pruneLaunches(entries)
			}
			a.inlineGenerators = inlineGenerators
			a.publishInlineChoices()
			a.invalidateSettingsWindow()
			if snapshotErr == nil || len(terminalPlugins) > 0 {
				a.showTerminalPlugins(terminalTicket, terminalPlugins)
			}
			shortcuts.SetPluginActions(pluginCommandActions(commands))
			if loadErr != nil {
				a.backgroundFailed("plugin_languages", loadErr)
			}
			if relayErr != nil {
				a.backgroundFailed("plugin_relay_refresh", relayErr)
			}
			if backendErr != nil {
				a.backgroundFailed("plugin_backend_refresh", backendErr)
			}
			if snippetsErr != nil {
				a.backgroundFailed("plugin_snippets", snippetsErr)
			}
			if windowsErr != nil {
				a.backgroundFailed("plugin_tool_windows", windowsErr)
			}
			if vcsErr != nil {
				a.backgroundFailed("plugin_vcs_providers", vcsErr)
			}
			a.setPluginTools(windows, vcsWindows(vcsPlugins))
			a.setPluginWindows(applicationWindows)
			if !publishedEarly {
				failed, _ := registry.SetPluginLanguages(languages)
				failedCount = len(failed)
				finishInitial()
			}
			if failedCount > 0 {
				a.backgroundFailed("plugin_languages", fmt.Errorf("%d plugin languages were rejected", failedCount))
			}
		}
	})
}

// pluginApprovals looks up a version in the all-or-nothing approval store.
type pluginApprovals interface {
	Approval(id, version string) (plugintrust.Record, bool, error)
}

// installedPluginFacts lists what each installed package's manifest declares, as Core
// summarised it, and what its approval recorded, in the order the Installed tab lists them: by
// name, then by ID. It reads files, so it runs off the window thread. A package whose manifest
// cannot be read still gets an entry with its ID, version and path, so the Installed tab lists
// every package on disk; approvals may be nil, which leaves every source unknown. The caller
// reports metadata failures once alongside the partial results.
func installedPluginFacts(ctx context.Context, service *pluginservice.Service, entries []pluginmanager.Entry, approvals pluginApprovals) ([]settingswindow.PluginFacts, error) {
	rows, err := service.InstalledSummaries(ctx, entries)
	failures := []error{err}
	facts := make([]settingswindow.PluginFacts, 0, len(rows))
	for _, row := range rows {
		summary := row.Summary
		item := settingswindow.PluginFacts{
			ID:          row.Entry.Installed.ID,
			Name:        summary.Name,
			Vendor:      summary.Vendor,
			Version:     row.Entry.Installed.Version,
			Permissions: summary.Permissions,
			Settings:    summary.Settings,
			Interfaces:  summary.Interfaces,
			Path:        row.Entry.Installed.Path,
			Unmet:       row.Entry.Unmet,
		}
		// A manifest that cannot be read is among the failures of the summaries already.
		if declared, err := row.Entry.Contributions(); err == nil {
			dependencies, err := declared.Dependencies()
			if err != nil {
				failures = append(failures, fmt.Errorf("dependencies of plugin %s: %w", item.ID, err))
			}
			item.Dependencies = dependencies
		}
		for _, capability := range summary.Capabilities {
			item.Capabilities = append(item.Capabilities, settingswindow.PluginCapability(capability))
		}
		if approvals != nil {
			record, ok, err := approvals.Approval(item.ID, item.Version)
			if err != nil {
				failures = append(failures, err)
				// Each lookup reads the same store. Try it again on the next refresh.
				approvals = nil
			} else if ok {
				item.Source = string(record.Source)
				if record.Source == plugintrust.Disk && service.MatchesBundledArchive(item.ID, item.Version, record.ArchiveSHA256) {
					item.Source = settingswindow.PluginSourceBundled
				}
				item.Unreviewed = record.Source == plugintrust.Marketplace && record.MarketplaceIndexURL == marketplace.CommunityUnreviewedURL
				item.ArchiveSHA256 = record.ArchiveSHA256
				item.ContentDigest = record.ContentDigest
				for _, program := range record.ApprovedPrograms {
					item.Programs = append(item.Programs, plugintrust.CompactProgram(program))
				}
			}
		}
		facts = append(facts, item)
	}
	return facts, errors.Join(failures...)
}

// pluginFactsName is the name a plugin is shown by: the manifest's, or the ID when the manifest
// could not be read.
func pluginFactsName(facts settingswindow.PluginFacts) string {
	if facts.Name != "" {
		return facts.Name
	}
	return facts.ID
}
