package workbench

import (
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
