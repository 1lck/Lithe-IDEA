package workbench

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	backgroundTasksPanelWidth = 360
	backgroundTasksMaxHeight  = 280
	backgroundTasksBarWidth   = 72
)

// backgroundTasksStatus declares the IDEA-style status-bar indicator for active background tasks.
// While collapsed it shows the primary task's title (plus an overflow count when multiple tasks
// run concurrently) and measured progress; clicking toggles the "Background Tasks" popover
// above the status bar, where the status-bar entry switches to "Hide Processes (N)".
func (a *App) backgroundTasksStatus() {
	p := a.project
	if p == nil {
		return
	}
	tasks := a.activeBackgroundTasks(p)
	if len(tasks) == 0 {
		p.tasks.open = false
		return
	}
	lang := a.language()
	ui.Part("backgroundTasks")
	var label string
	if p.tasks.open {
		label = i18n.SharedFormat(lang, "desktop.tasks.hide", map[string]string{
			"count": strconv.Itoa(len(tasks)),
		})
	} else if len(tasks) > 1 {
		label = i18n.SharedFormat(lang, "desktop.tasks.more", map[string]string{
			"title": tasks[0].title,
			"more":  strconv.Itoa(len(tasks) - 1),
		})
	} else {
		label = tasks[0].title
	}

	trigger := ui.Row().Height(chromeStatusItem).Shrink(0).Items(ui.Center).Gap(6).PadX(chromeStatusPad).
		Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand}).
		Hover(ui.Look{}.Background(a.colors.Hover))
	trigger.Children(func() {
		ui.Text(label).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().MaxWidth(200)
		if !p.tasks.open {
			if tasks[0].percent != nil {
				ui.Part("bar")
				ui.Progress(*tasks[0].percent).Width(backgroundTasksBarWidth)
			} else {
				// Project preparation can last minutes. Animate indeterminate
				// progress only while the user is looking at the details.
				ui.Icon(icons.ChevronUp).Size(chromeIconSize, chromeIconSize).Shrink(0).Color(a.colors.Subtle)
			}
		}
	})
	if trigger.Clicked() {
		p.tasks.open = !p.tasks.open
	}
	a.backgroundTasksPanel(p, trigger, tasks)
}

// backgroundTasksPanel declares the popover anchored above the status bar showing every running
// background task, its progress bar, stage detail, and individual cancel button.
func (a *App) backgroundTasksPanel(p *project, anchor ui.Box, tasks []backgroundTask) {
	lang := a.language()
	spec := ui.PopoverSpec{
		Side:                components.PopoverTop,
		Align:               ui.End,
		Offset:              chromeMenuOffset,
		Width:               backgroundTasksPanelWidth,
		ConsumeOutsidePress: true,
	}
	ui.Popover(anchor, &p.tasks.open, spec, func() {
		ui.Column().FillWidth().Gap(4).Children(func() {
			// Header: centered title ("进程" / "Background Tasks") with right-aligned minimize button.
			ui.Part("header")
			ui.Row().FillWidth().Height(28).Items(ui.Center).Children(func() {
				ui.Row().Width(24).Shrink(0)
				ui.Spacer()
				ui.Text(i18n.Shared(lang, "desktop.tasks.title")).Weight(gfx.WeightSemibold)
				ui.Spacer()
				minLabel := i18n.Shared(lang, "desktop.tasks.minimize")
				ui.Part("minimize")
				if ui.Button(minLabel).Icon(icons.Minus).IconOnly().Ghost().Size(24, 24).Tooltip(minLabel).Clicked() {
					ui.After(func() { p.tasks.open = false })
				}
			})
			ui.Divider()
			ui.Part("list")
			ui.Scroll().FillWidth().MaxHeight(backgroundTasksMaxHeight).Scrollbars().Children(func() {
				ui.Column().FillWidth().Gap(10).PadY(6).Children(func() {
					for i, task := range tasks {
						if i > 0 {
							ui.Divider()
						}
						ui.Key(task.id)
						a.drawBackgroundTaskRow(task)
					}
				})
			})
		})
	})
}

// drawBackgroundTaskRow declares one task entry inside the Background Tasks popover:
// title, full-width progress bar with optional cancel button, and secondary stage detail.
func (a *App) drawBackgroundTaskRow(task backgroundTask) {
	ui.Column().FillWidth().Gap(6).PadX(4).Children(func() {
		ui.Text(task.title).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis()
		ui.Part("progress")
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			if task.percent != nil {
				ui.Part("bar")
				ui.Progress(*task.percent).FillWidth().Grow(1)
			} else {
				ui.Part("bar")
				ui.Progress(0).Indeterminate().FillWidth().Grow(1)
			}
			if task.cancel != nil {
				cancelFn := task.cancel
				cancelLabel := a.text.Sync.Cancel
				ui.Part("cancel")
				if ui.Button(cancelLabel).Icon(icons.X).IconOnly().Ghost().Size(20, 20).Tooltip(cancelLabel).Clicked() {
					ui.After(cancelFn)
				}
			}
		})
		if task.detail != "" {
			ui.Text(task.detail).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis()
		}
	})
}
