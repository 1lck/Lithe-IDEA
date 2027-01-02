package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// servicesView combines the filtered configuration tree and its process
// output. It never moves the user's selection in a separate Run window.
func (a *App) servicesView(p *project) {
	panel := &p.panels.services
	if p.serviceConfiguration() == nil {
		a.panelMessage(i18n.Shared(a.language(), "native.noConfigurationsInThisScope"), a.colors.Subtle)
		return
	}
	b := &panel.browser
	b.scope = "service"
	a.splitRatio("services.tree", &b.split, runTreeRatio)
	var tree, detail ui.Box
	ui.Row().Fill().Clip().Children(func() {
		ui.Part("servicesTree")
		tree = ui.Column().Clip().Children(func() {
			a.serviceTreeToolbar(p, b)
			a.drawRunConfigRows(p, b, &panel.selected, a.text.Tools.Services)
		})
		ui.Splitter(&b.split).Mins(runTreeMinWidth, runConsoleMinWidth).Label(a.text.Panel.Resize)
		ui.Part("serviceDetail")
		detail = ui.Column().Clip().Background(a.colors.Editor).Children(func() {
			cfg := p.serviceConfiguration()
			if cfg == nil {
				return
			}
			ui.Key(cfg.ID)
			run := p.serviceRun(cfg.ID)
			a.serviceToolbar(p, cfg, run)
			ui.Divider()
			if run == nil {
				panel.showLog("")
				a.idleService(p, cfg)
				return
			}
			ui.Key(run.id)
			panel.showLog(run.id)
			if run.running && len(run.ports) > 0 {
				a.runPortsRow(run, 10)
			}
			console := ui.Row().Fill().Clip().Children(func() {
				a.runConsoleView(p, run, &panel.log, "serviceconsole/", &panel.focusConsole)
			})
			if a.elementShortcut(console, "editor.find") {
				focused := ui.Canvas().Focused()
				ui.After(func() {
					if a.project == p && panel.logID == run.id {
						a.openOutputFind(&panel.log.find, &panel.log.console, focused, surfaceShortcut)
					}
				})
			}
		})
	})
	tree.FillHeight().MinWidth(runTreeMinWidth).Shrink(1)
	detail.Fill().MinWidth(runConsoleMinWidth)
}

func (a *App) idleService(p *project, cfg *core.RunConfiguration) {
	lang, id := a.language(), cfg.ID
	ui.Column().Fill().Items(ui.Center).Justify(ui.Center).Gap(8).Pad(10).Children(func() {
		if cfg.Unavailable() {
			ui.Text(a.runConfigUnavailableText(*cfg)).Color(a.colors.Subtle).Ellipsis()
			return
		}
		ui.Text(i18n.Shared(lang, "desktop.services.notRunning")).Color(a.colors.Subtle).Ellipsis()
		if ui.Button(i18n.SharedFormat(lang, "desktop.contextMenu.runFile", map[string]string{"name": cfg.Name})).Icon(icons.Play).Small().Disabled(!p.runConfigurationReady(*cfg)).Clicked() {
			ui.After(func() { a.launchService(p, id, titleActionRun) })
		}
	})
}

func (a *App) serviceTreeToolbar(p *project, b *runConfigBrowser) {
	lang := a.language()
	ui.Part("treeToolbar")
	ui.Row().Height(panelHeaderHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(3).PadX(6).Children(func() {
		a.newRunConfigButton(p)
		ui.Spacer()
		ui.Part("expand")
		if _, clicked := a.toolIconButton(i18n.Shared(lang, "outline.expandAll"), icons.ChevronsUpDown, false, false); clicked {
			ui.After(func() {
				if a.project != p {
					return
				}
				b.group = ""
				for _, g := range b.groups {
					b.setRunConfigGroupOpen("", g.key, true)
				}
			})
		}
		ui.Part("collapse")
		if _, clicked := a.toolIconButton(i18n.Shared(lang, "outline.collapseAll"), icons.ChevronsDownUp, false, false); clicked {
			ui.After(func() {
				if a.project != p {
					return
				}
				selected := p.runConfigs.treeGroup(p.serviceConfiguration())
				for _, g := range b.groups {
					b.setRunConfigGroupOpen(selected, g.key, false)
				}
			})
		}
	})
}

func (a *App) serviceToolbar(p *project, cfg *core.RunConfiguration, run *runEntry) {
	id, lang := cfg.ID, a.language()
	op := p.build.runOf(configurationRunKey(id))
	ready := p.runConfigurationReady(*cfg)
	ui.Row().FillWidth().Height(buildRowHeight + 6).Shrink(0).Items(ui.Center).Gap(3).PadX(6).Children(func() {
		ui.Part("run")
		icon, label := icons.Play, a.text.Title.Run
		if op != nil && !cfg.AllowMultipleInstances {
			icon, label = icons.RotateCcw, a.text.Run.Rerun
		}
		if a.runToolButton(label, icon, a.colors.Success, !ready) {
			ui.After(func() { a.launchService(p, id, titleActionRun) })
		}
		ui.Part("debug")
		attached := op != nil && op.debugSession != nil
		if a.runToolButton(a.text.Title.Debug, icons.Bug, a.colors.Success, !attached && (!ready || !p.debuggableRun(cfg) || p.debug.preparing)) {
			ui.After(func() { a.debugService(p, id, op) })
		}
		ui.Part("stop")
		if a.runToolButton(runStopLabel(lang, op), icons.Square, a.theme.Danger, op == nil) {
			ui.After(func() {
				if a.project == p && op != nil && p.build.runOf(configurationRunKey(id)) == op {
					a.stopOperation(p, op)
				}
			})
		}
		ui.Part("edit")
		if a.runToolButton(i18n.Shared(lang, "native.editConfiguration"), icons.Pencil, a.colors.Text, !runConfigEditable(*cfg)) {
			ui.After(func() {
				if a.project == p {
					if live := p.runConfigs.configuration(id); live != nil && runConfigEditable(*live) {
						a.editRunConfiguration(p, id)
					}
				}
			})
		}
		ui.Divider().Height(16)
		ui.Icon(a.configurationIcon(p, cfg)).Size(15, 15).Shrink(0).Color(a.colors.Text)
		ui.Text(cfg.Name).Weight(gfx.WeightSemibold).Ellipsis().MinWidth(0).Shrink(1)
		if run != nil {
			ui.Spacer()
			a.runStatusMark(run, 14)
			ui.Text(a.runStatusText(run)).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
		}
	})
}
