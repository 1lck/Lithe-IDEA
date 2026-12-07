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
// run concurrently) and a compact progress bar; clicking toggles the "Background Tasks" popover
// above the status bar, where the status-bar entry switches to "Hide Processes (N)".
func (a *App) backgroundTasksStatus(c ui.C) {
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
	k := c.Part("backgroundTasks")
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

	trigger := ui.Row(k).Height(chromeStatusItem).Shrink(0).Items(ui.Center).Gap(6).PadX(chromeStatusPad).
		Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(k), label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand}).
		Hover(ui.Look{}.Background(a.colors.Hover))
	trigger.Children(func() {
		ui.Text(c, label).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().MaxWidth(200)
		if !p.tasks.open {
			if tasks[0].percent != nil {
				ui.Progress(c.Part("bar"), *tasks[0].percent).Width(backgroundTasksBarWidth)
			} else {
				ui.Progress(c.Part("bar"), 0).Indeterminate().Width(backgroundTasksBarWidth)
			}
		}
	})
	if trigger.Clicked() {
		p.tasks.open = !p.tasks.open
	}
	a.backgroundTasksPanel(c, p, trigger, tasks)
}

// backgroundTasksPanel declares the popover anchored above the status bar showing every running
// background task, its progress bar, stage detail, and individual cancel button.
func (a *App) backgroundTasksPanel(c ui.C, p *project, anchor ui.Box, tasks []backgroundTask) {
	lang := a.language()
	spec := ui.PopoverSpec{
		Side:                components.PopoverTop,
		Align:               ui.End,
		Offset:              chromeMenuOffset,
		Width:               backgroundTasksPanelWidth,
		ConsumeOutsidePress: true,
	}
	ui.Popover(c, anchor, &p.tasks.open, spec, func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			// Header: centered title ("进程" / "Background Tasks") with right-aligned minimize button.
			ui.Row(c.Part("header")).FillWidth().Height(28).Items(ui.Center).Children(func() {
				ui.Row(c).Width(24).Shrink(0)
				ui.Spacer(c)
				ui.Text(c, i18n.Shared(lang, "desktop.tasks.title")).Weight(gfx.WeightSemibold)
				ui.Spacer(c)
				minLabel := i18n.Shared(lang, "desktop.tasks.minimize")
				if ui.Button(c.Part("minimize"), minLabel).Icon(icons.Minus).IconOnly().Ghost().Size(24, 24).Tooltip(minLabel).Clicked() {
					c.After(func() { p.tasks.open = false })
				}
			})
			ui.Divider(c)
			ui.Scroll(c.Part("list")).FillWidth().MaxHeight(backgroundTasksMaxHeight).Scrollbars().Children(func() {
				ui.Column(c).FillWidth().Gap(10).PadY(6).Children(func() {
					for i, task := range tasks {
						if i > 0 {
							ui.Divider(c)
						}
						a.drawBackgroundTaskRow(c.Key(task.id), task)
					}
				})
			})
		})
	})
}

// drawBackgroundTaskRow declares one task entry inside the Background Tasks popover:
// title, full-width progress bar with optional cancel button, and secondary stage detail.
func (a *App) drawBackgroundTaskRow(c ui.C, task backgroundTask) {
	ui.Column(c).FillWidth().Gap(6).PadX(4).Children(func() {
		ui.Text(c, task.title).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis()
		ui.Row(c.Part("progress")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
			if task.percent != nil {
				ui.Progress(c.Part("bar"), *task.percent).FillWidth().Grow(1)
			} else {
				ui.Progress(c.Part("bar"), 0).Indeterminate().FillWidth().Grow(1)
			}
			if task.cancel != nil {
				cancelFn := task.cancel
				cancelLabel := a.text.Sync.Cancel
				if ui.Button(c.Part("cancel"), cancelLabel).Icon(icons.X).IconOnly().Ghost().Size(20, 20).Tooltip(cancelLabel).Clicked() {
					c.After(cancelFn)
				}
			}
		})
		if task.detail != "" {
			ui.Text(c, task.detail).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis()
		}
	})
}
