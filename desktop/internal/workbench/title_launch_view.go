package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (a *App) configurationIcon(p *project, config *core.RunConfiguration) gfx.Icon {
	if config.Unavailable() {
		return icons.CircleAlert
	}
	if kind, ok := runConfigKindOf(*config); ok {
		return p.runConfigs.kindIcon(kind, &a.pluginIcons, a.colors.Dark)
	}
	fallback := runExecutionIcon(config.Execution)
	if icon, ok := a.buildConfigPluginIcon(p, config); ok {
		fallback = icon
	}
	return a.providerIcon(p, config, fallback)
}

// The rotate arrow describes the replace-on-run action only. Configurations
// that permit simultaneous instances keep their ordinary run triangle.
func (a *App) titleReruns() bool {
	c := a.project.titleConfiguration()
	return c != nil && !c.AllowMultipleInstances && a.project.build.runOf(configurationRunKey(c.ID)) != nil
}

// Run and Debug paint on every frame, including editor input. Format the
// target labels only when the selection, language or singleton action changes.
type titleLaunchHints struct {
	name       string
	language   i18n.Language
	rerun      bool
	run, debug string
}

func (a *App) titleLaunchHint(id, fallback string) string {
	var name string
	if p := a.project; p != nil && p.runConfigs.temporary != nil {
		name = p.runConfigs.temporary.name
	} else if c := a.project.titleConfiguration(); c != nil {
		name = c.Name
	} else if d := a.selectedEditorDocument(); d != nil {
		name = d.name
	}
	if name == "" {
		return fallback
	}
	language, rerun := a.language(), a.titleReruns()
	hints := &a.title.launchHints
	if hints.name != name || hints.language != language || hints.rerun != rerun {
		hints.name, hints.language, hints.rerun = name, language, rerun
		hints.debug = i18n.SharedFormat(language, "desktop.contextMenu.debugFile", map[string]string{"name": name})
		if rerun {
			hints.run = i18n.SharedFormat(language, "desktop.launch.rerun", map[string]string{"name": name})
		} else {
			hints.run = i18n.SharedFormat(language, "desktop.contextMenu.runFile", map[string]string{"name": name})
		}
	}
	if id == itemTitleDebug {
		return hints.debug
	}
	return hints.run
}

// titleStopTarget binds the control to the exact object that painted it.
// A session ending while the menu is open must never terminate its successor.
type titleStopTarget struct {
	run   *runEntry
	debug *debugSession
}

func (a *App) titleStopLabel(target titleStopTarget) string {
	if run := target.run; run != nil {
		if run.stopping || run.operation != nil && run.operation.cancelled {
			return i18n.SharedFormat(a.language(), "desktop.launch.stopping", map[string]string{"name": run.label})
		}
		return i18n.SharedFormat(a.language(), "desktop.launch.stop", map[string]string{"name": run.label})
	}
	return i18n.SharedFormat(a.language(), "desktop.launch.stop", map[string]string{"name": a.debugSessionLabel(target.debug)})
}

func (a *App) stopTitleTarget(p *project, target titleStopTarget) {
	if a.project != p || p == nil {
		return
	}
	if run := target.run; run != nil {
		if p.runEntry(run.id) == run && run.running && !run.stopping && (run.operation == nil || !run.operation.cancelled) {
			a.stopRun(p, run)
		}
		return
	}
	if target.debug != nil && p.debug.activeSession() == target.debug {
		a.stopDebugByUser(p)
	}
}

func (a *App) titleStopButton() {
	p := a.project
	if p == nil {
		return
	}
	debug := p.debug.activeSession()
	if debug == nil && len(p.build.runs) == 0 {
		a.title.stopMenu = false
		return
	}
	var storage [maxRunEntries + 1]titleStopTarget
	targets := storage[:0]
	for _, run := range p.build.runs {
		if !run.running || run.sync != nil {
			continue
		}
		targets = append(targets, titleStopTarget{run: run})
		if run.operation != nil && run.operation.debugSession == debug {
			debug = nil
		}
	}
	if debug != nil {
		targets = append(targets, titleStopTarget{debug: debug})
	}
	if len(targets) == 0 {
		a.title.stopMenu = false
		return
	}
	label := i18n.Shared(a.language(), "desktop.launch.stopMenu")
	disabled := func(t titleStopTarget) bool {
		return t.run != nil && (t.run.stopping || t.run.operation != nil && t.run.operation.cancelled)
	}
	single := len(targets) == 1 && !a.title.stopMenu
	if single {
		label = a.titleStopLabel(targets[0])
	}
	side := a.chromeMetrics().titleButton
	ui.Part("stop-launch")
	button := a.chromeHover(ui.ButtonBase(label).Size(side, side).Shrink(0).Radius(a.theme.Metrics.RadiusItem()).Disabled(single && disabled(targets[0])).Tooltip(label).TooltipOn(ui.TooltipBottom))
	button.Center().Children(func() { ui.Row().Size(12, 12).Radius(2).Background(a.theme.Danger) })
	if a.title.stopMenu {
		ui.Menu(button, &a.title.stopMenu, func(menu *ui.MenuItems) {
			menu.WidthRange(runConfigMenuMin, runConfigMenuMax)
			for _, target := range targets {
				icon := icons.Square
				if target.debug != nil {
					icon = icons.Bug
				}
				if menu.Item(a.titleStopLabel(target)).Icon(icon).Disabled(disabled(target)).Clicked() {
					ui.After(func() { a.stopTitleTarget(p, target) })
				}
			}
		})
	} else if button.Clicked() {
		if single {
			target := targets[0]
			ui.After(func() { a.stopTitleTarget(p, target) })
		} else {
			a.title.stopMenu = true
		}
	}
}
