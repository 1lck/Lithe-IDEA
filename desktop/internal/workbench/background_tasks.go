package workbench

import (
	"sort"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// This file collects active asynchronous background tasks of a project so the status bar
// (background_tasks_view.go) can show a compact progress bar and expand an IDEA-style
// "Background Tasks" popover listing every running task with its own progress and cancel control.

// backgroundTasksState holds the open state of the status-bar popover.
type backgroundTasksState struct {
	open bool
}

// backgroundTask is one asynchronous task currently running for a project.
type backgroundTask struct {
	id      string
	title   string
	detail  string
	percent *float32 // nil renders an indeterminate progress bar
	cancel  func()   // nil means the task cannot be cancelled from the popover
}

// activeBackgroundTasks returns all currently running background tasks of p in a stable order.
func (a *App) activeBackgroundTasks(p *project) []backgroundTask {
	if p == nil {
		return nil
	}
	lang := a.language()
	var tasks []backgroundTask

	for _, run := range p.log.sync.runs {
		var pct *float32
		if run.hasProgress && run.progress.Percent != nil {
			v := float32(*run.progress.Percent) / 100
			if v < 0 {
				v = 0
			} else if v > 1 {
				v = 1
			}
			pct = &v
		}
		var cancelFn func()
		if run.cancel != nil {
			cancelFn = func() { a.cancelSync(p, run) }
		}
		tasks = append(tasks, backgroundTask{
			id:      "git:sync:" + strconv.Itoa(run.id),
			title:   run.label,
			detail:  a.syncProgressWords(run),
			percent: pct,
			cancel:  cancelFn,
		})
	}
	if p.review.rollback.busy {
		tasks = append(tasks, backgroundTask{
			id:    "git:rollback",
			title: i18n.Shared(lang, "desktop.git.rollingBack"),
		})
	}
	if p.rebase.busy {
		tasks = append(tasks, backgroundTask{
			id:    "git:rebase",
			title: i18n.Shared(lang, "desktop.git.rebasing"),
		})
	}
	if p.stash.busy {
		tasks = append(tasks, backgroundTask{
			id:    "git:stash",
			title: i18n.Shared(lang, "desktop.git.stashing"),
		})
	}
	if p.shelf.busy {
		tasks = append(tasks, backgroundTask{
			id:    "git:shelf",
			title: i18n.Shared(lang, "desktop.git.shelving"),
		})
	}
	for _, entry := range p.build.runs {
		if !entry.running || entry.sync == nil {
			continue
		}
		task := backgroundTask{
			id: "build:" + entry.id, title: entry.label, detail: entry.sync.latest,
		}
		if !entry.sync.cancelled {
			task.cancel = func() { a.stopRun(p, entry) }
		}
		tasks = append(tasks, task)
	}

	// Read the live registry so a stopped or replaced server leaves no task
	// behind. No server list or sorting is needed in the steady state.
	start := len(tasks)
	a.pluginServerMu.Lock()
	for id, server := range a.pluginServers {
		if server == nil || server.project != p || !server.preparingProject {
			continue
		}
		name := id
		if server.session != nil && server.session.PluginName != "" {
			name = server.session.PluginName
		}
		tasks = append(tasks, backgroundTask{
			id: "lsp:" + id, title: i18n.Shared(lang, "desktop.status.preparingProject"), detail: name,
		})
	}
	a.pluginServerMu.Unlock()
	if pending := tasks[start:]; len(pending) > 1 {
		sort.Slice(pending, func(i, j int) bool { return pending[i].id < pending[j].id })
	}

	for _, progress := range p.workflow.progress {
		var pct *float32
		if progress.Percentage != nil {
			v := float32(*progress.Percentage) / 100
			if v < 0 {
				v = 0
			} else if v > 1 {
				v = 1
			}
			pct = &v
		}
		tasks = append(tasks, backgroundTask{
			id:      "plugin:" + progress.ID,
			title:   progress.Title,
			detail:  progress.Message,
			percent: pct,
			cancel:  progress.Cancel,
		})
	}
	return tasks
}
