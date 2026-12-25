package workbench

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/crashorigin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/ui"
)

// pluginCrashSink is the part of the client's log that tells which plugins crashed earlier
// sessions. *logstore.Store implements it; with a sink without it nobody is told.
type pluginCrashSink interface {
	PluginCrashes() []crashorigin.Crash
}

// pluginCrash is a crash with what the user knows its plugin by.
type pluginCrash struct {
	crashorigin.Crash
	name     string // "" when the plugin is not installed any more
	isolable bool   // runs in Lithe's process and could run in one of its own
}

// pluginCrashes looks up the plugins that crashed earlier sessions. It reads files, so it runs
// off the window thread. A plugin whose facts cannot be read is still named, by its ID.
func (a *App) pluginCrashes(ctx context.Context, service *pluginservice.Service) []pluginCrash {
	sink, ok := a.logSink.(pluginCrashSink)
	if !ok {
		return nil
	}
	var crashes []pluginCrash
	for _, crash := range sink.PluginCrashes() {
		crashes = append(crashes, pluginCrash{Crash: crash})
	}
	if len(crashes) == 0 || service == nil {
		return crashes
	}
	entries, err := service.CurrentInstalled(ctx)
	var rows []pluginservice.InstalledSummary
	var executions map[string]pluginservice.NativeExecution
	if err == nil {
		rows, err = service.InstalledSummaries(ctx, entries)
	}
	if err != nil {
		a.backgroundFailedIn(ctx, "plugin_crash_facts", err)
	}
	if executions, err = service.NativeExecutions(ctx, entries); err != nil {
		a.backgroundFailedIn(ctx, "plugin_crash_facts", err)
	}
	for i := range crashes {
		crash := &crashes[i]
		for _, row := range rows {
			if row.Entry.Installed.ID == crash.Plugin {
				crash.name = row.Summary.Name
				if crash.name == "" {
					crash.name = crash.Plugin
				}
			}
		}
		execution := executions[crash.Plugin]
		mode := execution.Choice
		if mode == core.NativeExecutionAuto {
			mode = execution.Automatic
		}
		crash.isolable = mode != core.NativeExecutionIsolated && slices.Contains(execution.Modes, core.NativeExecutionIsolated)
	}
	return crashes
}

// notifyPluginCrashes tells the user which plugin crashed Lithe, so that nobody looks for the
// mistake in Lithe, and leads to the plugin's page, where it can be updated, disabled or, if it
// supports that, moved to a process of its own.
func (a *App) notifyPluginCrashes(crashes []pluginCrash) {
	language := a.language()
	viewLogs := func(a *App) {
		a.performed("logs.open", surfaceNotification)
		a.showLogs("")
	}
	logsLabel := i18n.Shared(language, "desktop.notifications.viewLogs")
	for _, crash := range crashes {
		library, cause := strings.TrimSpace(path.Base(crash.File)+" "+crash.Version), crash.CauseName()
		text := i18n.SharedFormat(language, "desktop.nativeCrash.detail", map[string]string{"library": library, "cause": cause})
		if crash.isolable {
			text = i18n.SharedFormat(language, "desktop.nativeCrash.detailIsolable", map[string]string{"library": library, "cause": cause})
		}
		id := crash.Plugin
		if crash.name == "" {
			a.notifyActions(i18n.SharedFormat(language, "desktop.nativeCrash.title", map[string]string{"plugin": id}), text, ui.ToastError, logsLabel, viewLogs, "", nil)
			continue
		}
		a.notifyActions(i18n.SharedFormat(language, "desktop.nativeCrash.title", map[string]string{"plugin": crash.name}), text, ui.ToastError,
			i18n.Shared(language, "desktop.nativeCrash.openPlugin"), func(a *App) { a.openInstalledPluginSettings(surfaceNotification, id) },
			logsLabel, viewLogs)
	}
}
