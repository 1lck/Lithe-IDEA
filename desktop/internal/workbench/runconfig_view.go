package workbench

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/treelist"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// runConfigList declares the run configurations over the build systems: a header with the
// scope picker and the button that creates a built-in run, the configurations of the scope
// under the build system that provides them, and the splitter that sizes the list against the
// panes under it. Without a configuration the header stays, over a line that says why: the
// load failed, or there is none yet.
func (a *App) runConfigList(p *project) {
	s := &p.runConfigs
	b := &s.browser
	b.hiddenSystems = p.panels.buildHiddenSystems
	language, small := a.language(), a.theme.Metrics.FontSizeS
	title := i18n.Shared(language, "native.runConfigurations")
	// The list shares the Build window with the build tree, so its rows are keyed under a part
	// of their own.
	ui.Part("run-configs")
	if b.collapsed {
		ui.Column().FillWidth().Shrink(0).Children(func() { a.drawRunConfigHeader(p, title, nil) })
		ui.Divider()
		return
	}
	if len(s.list) == 0 {
		ui.Column().FillWidth().Shrink(0).Children(func() {
			a.drawRunConfigHeader(p, title, nil)
			ui.Part("empty")
			ui.Row().Height(panelHeaderHeight).FillWidth().Items(ui.Center).PadX(8).Children(func() {
				switch {
				case s.failure != "":
					ui.Text(i18n.SharedFormat(language, "desktop.runConfig.loadFailed", map[string]string{"reason": s.failure})).
						FontSize(small).Color(a.colors.Warning).Ellipsis().Grow(1).MinWidth(0)
				case s.loading:
					ui.Text(i18n.Shared(language, "native.loading")).FontSize(small).Color(a.colors.Subtle).Ellipsis().Grow(1).MinWidth(0)
				default:
					ui.Text(i18n.Shared(language, "desktop.runConfig.emptyHint")).FontSize(small).Color(a.colors.Subtle).Ellipsis().Grow(1).MinWidth(0)
				}
			})
		})
		ui.Divider()
		return
	}
	a.split("run.configs.list", &b.split, runConfigListHeight)
	scopes := s.scopes()
	if !slices.Contains(scopes, b.scope) {
		b.scope = ""
	}
	ui.Column().FillWidth().Height(b.split.Pos).Shrink(0).Clip().Children(func() {
		a.drawRunConfigHeader(p, title, scopes)
		a.drawRunConfigRows(p, &p.runConfigs.browser, &p.runConfigs.selected, title)
	})
	ui.Splitter(&b.split).Mins(runConfigListMin, runConfigRestMin).Label(a.text.Panel.Resize)
}

// drawRunConfigHeader declares the list's header: its title, the scope picker when there are
// scopes to pick, and the button that opens the Run/Debug Configurations dialog to create one.
func (a *App) drawRunConfigHeader(p *project, title string, scopes []string) {
	s := &p.runConfigs
	b := &s.browser
	ui.Part("header")
	ui.Row().Height(panelHeaderHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadX(8).Children(func() {
		arrow := icons.ChevronDown
		if b.collapsed {
			arrow = icons.ChevronRight
		}
		ui.Part("toggle")
		if ui.Button(title).Icon(arrow).Small().Ghost().Clicked() {
			ui.After(func() { b.collapsed = !b.collapsed })
		}
		if scopes != nil {
			ui.Part("scope")
			ui.Select(&b.scope, scopes, func(scope string) string { return a.runScopeLabel(s, scope) }).
				Label(title).Shrink(1).MinWidth(0).MaxWidth(240)
		}
		ui.Spacer()
		a.newRunConfigButton(p)
	})
}

func (a *App) newRunConfigButton(p *project) {
	language := a.language()
	label := i18n.Shared(language, "desktop.runConfig.newConfigurationEllipsis")
	ui.Part("new")
	if _, clicked := a.toolIconButton(label, icons.Plus, false, false); clicked {
		ui.After(func() {
			if a.project != p {
				return
			}
			a.performed("run.configuration.dialog", surfaceButton)
			a.openRunConfigDialog(p, "")
		})
	}
}

// editRunConfiguration opens the Run/Debug Configurations dialog with configuration id selected.
func (a *App) editRunConfiguration(p *project, id string) {
	a.openRunConfigDialog(p, id)
}

// runConfigEditable says whether the list offers an editor for configuration: every built-in
// run, a run of a kind a plugin declares while that plugin is installed, as it needs, since
// the plugin declares the editor, and a build provider run its plugin can still resolve.
func runConfigEditable(configuration core.RunConfiguration) bool {
	if configuration.IsProcess() {
		return true
	}
	if _, declared := configuration.RunTypeReference(); declared {
		return configuration.Availability == nil || !runConfigPluginUnavailable(configuration.Availability.Code)
	}
	return !configuration.Unavailable()
}

// runConfigPluginUnavailable says availability code is about the plugin a configuration
// needs: missing, from another repository, or of a version it does not accept.
func runConfigPluginUnavailable(code string) bool {
	return code == "pluginMissing" || code == "pluginRepositoryMismatch" || code == "pluginVersionUnsupported"
}

// drawRunConfigRows declares the rows of the scope. Selecting a row keeps it selected; Enter
// or a double click runs a configuration, when nothing runs and its build model has loaded,
// and on a group opens or closes it.
func (a *App) drawRunConfigRows(p *project, b *runConfigBrowser, target *string, title string) {
	s := &p.runConfigs
	b.collectRunConfigRows(p, a.language())
	if len(b.rows) == 0 {
		a.gitEmpty(i18n.Shared(a.language(), "native.noConfigurationsInThisScope"))
		return
	}
	if b.view.Key == nil {
		// A configuration keeps its row's state by its index in the resolved list, and a
		// group by its place among the groups.
		b.view.Key = func(i int) int {
			if row := b.rows[i]; row.configuration >= 0 {
				return 2 * row.configuration
			}
			return 2*b.rows[i].group + 1
		}
		b.view.Label = func(i int) string {
			if row := b.rows[i]; row.configuration >= 0 {
				return s.list[row.configuration].Name
			}
			return b.groups[b.rows[i].group].title
		}
	}
	selected := b.selectedRunConfigRow(*target)
	if !b.view.Changed() && b.view.Selected() != selected {
		b.view.Select(selected)
	}
	ui.List(&b.view, len(b.rows), func(row ui.ListRow) { a.drawRunConfigRow(p, b, target, row, row.Index == selected) }).Scrollbars().Label(title).Grow(1).FillWidth()
	if b.view.Changed() {
		if i := b.view.Selected(); i >= 0 && i < len(b.rows) {
			if row := b.rows[i]; row.configuration >= 0 {
				*target, b.group = s.list[row.configuration].ID, ""
			} else {
				b.group = b.groups[row.group].key
			}
		}
	}
	if i, ok := b.view.Submitted(); ok && i >= 0 && i < len(b.rows) {
		row := b.rows[i]
		if row.configuration < 0 {
			key := b.groups[row.group].key
			ui.After(func() {
				if a.project != p {
					return
				}
				b.toggleRunConfigGroup(p.runConfigs.treeGroup(p.runConfigs.configuration(*target)), key)
			})
		} else if configuration := s.list[row.configuration]; p.runConfigurationReady(configuration) {
			id := configuration.ID
			ui.After(func() {
				if a.project != p {
					return
				}
				live := s.configuration(id)
				if live == nil || !p.runConfigurationReady(*live) {
					return
				}
				a.performed("run.configuration.run", surfaceButton)
				a.runConfiguration(p, id)
			})
		}
	}
}

// drawRunConfigRow declares one row: a group's arrow, title and count, or a configuration's
// kind, name and pin with the button that runs it or stops its run, and the context menu of
// its actions.
func (a *App) drawRunConfigRow(p *project, b *runConfigBrowser, target *string, row ui.ListRow, selected bool) {
	s := &p.runConfigs
	r, small := b.rows[row.Index], a.theme.Metrics.FontSizeS
	box := row.Element.Height(buildRowHeight).Items(ui.Center).Gap(6).PadX(6).Radius(a.theme.Metrics.RadiusItem())
	if selected {
		box = box.Background(a.colors.Selection)
	} else {
		box = box.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	if r.configuration < 0 {
		group := b.groups[r.group]
		box.Children(func() {
			a.drawRunConfigGroupArrow(p, b, target, group)
			if icon, ok := a.buildGroupPluginIconByKey(p, group.key); ok {
				ui.Icon(icon).Size(14, 14).Shrink(0).Color(treelist.Text(a.colors.Dark))
			}
			ui.Text(group.title).FontSize(small).Weight(gfx.WeightSemibold).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
			ui.Text(strconv.Itoa(len(group.configurations))).FontSize(small).Color(a.colors.Subtle).Shrink(0)
		})
		return
	}
	configuration := s.list[r.configuration]
	running := p.build.runOf(configurationRunKey(configuration.ID))
	a.runConfigMenu(box, p, configuration, running)
	unavailable := configuration.Unavailable()
	if unavailable {
		box = box.Tooltip(a.runConfigUnavailableText(configuration))
	}
	box.Children(func() {
		ui.Part("arrow")
		ui.Row().Size(treelist.Disclosure, treelist.Icon).Shrink(0)
		icon, name := a.configurationIcon(p, &configuration), a.colors.Text
		if unavailable {
			icon, name = icons.CircleAlert, a.colors.Subtle
		}
		ui.Icon(icon).Size(14, 14).Shrink(0).Color(a.colors.Subtle)
		ui.Text(configuration.Name).Color(name).Ellipsis().Shrink(1).MinWidth(0)
		if s.browser.pins[configuration.ID] {
			ui.Icon(icons.Pin).Size(12, 12).Shrink(0).Color(a.colors.Subtle)
		}
		ui.Spacer()
		language := a.language()
		if running != nil {
			ui.Text(i18n.Shared(language, "native.running")).FontSize(small).Color(a.colors.Subtle).Shrink(0)
			ui.Part("stop")
			if a.gitIconButton(runStopLabel(language, running), icons.Square, false, false) {
				runKey := configurationRunKey(configuration.ID)
				ui.After(func() {
					if a.project != p || p.build.runOf(runKey) != running {
						return
					}
					a.stopOperation(p, running)
				})
			}
			return
		}
		disabled := !p.runConfigurationReady(configuration)
		ui.Part("run")
		if a.gitIconButton(i18n.Shared(language, "desktop.runConfig.run"), icons.Play, false, disabled) {
			id := configuration.ID
			ui.After(func() {
				if a.project != p {
					return
				}
				live := s.configuration(id)
				if live == nil || !p.runConfigurationReady(*live) {
					return
				}
				a.performed("run.configuration.run", surfaceButton)
				a.runConfiguration(p, id)
			})
		}
	})
}

// runStopLabel names the stop of an execution: stopping one that is already stopping kills it
// at once.
func runStopLabel(language i18n.Language, op *buildOperation) string {
	if op != nil && op.cancelled {
		return i18n.Shared(language, "desktop.process.forceStop")
	}
	return i18n.Shared(language, "native.stopRun.variant2")
}

// drawRunConfigGroupArrow declares the arrow that opens or closes a group of the list.
func (a *App) drawRunConfigGroupArrow(p *project, b *runConfigBrowser, target *string, group runConfigGroup) {
	open := !b.groupClosed(group)
	name, chevron := i18n.Shared(a.language(), "native.collapseSection"), icons.ChevronDown
	if !open {
		name, chevron = i18n.Shared(a.language(), "native.expandSection"), icons.ChevronRight
	}
	ui.Part("arrow")
	expanded := open
	slot := ui.DisclosureBase(&expanded, name+" "+group.title).
		Size(treelist.Disclosure, treelist.Icon).Shrink(0).Radius(3).
		Hover(ui.Look{}.Background(a.colors.Active)).
		Focus(ui.Look{}.Ring(2, a.theme.Ring))
	slot.Children(func() {
		ui.Icon(chevron).Size(12, 12).Color(a.colors.Subtle)
	})
	if slot.Changed() {
		key := group.key
		ui.After(func() {
			if a.project != p {
				return
			}
			b.toggleRunConfigGroup(p.runConfigs.treeGroup(p.runConfigs.configuration(*target)), key)
		})
	}
}

// runConfigMenu declares the context menu of a configuration's row: run it or stop its run,
// edit it, delete one the user created, and pin or unpin it. running is the configuration's run,
// nil when it runs none.
func (a *App) runConfigMenu(row ui.Box, p *project, configuration core.RunConfiguration, running *buildOperation) {
	ui.ContextMenu(row, func(menu *ui.MenuItems) {
		language, id := a.language(), configuration.ID
		menu.WidthRange(180, 280)
		if running != nil {
			if menu.Item(runStopLabel(language, running)).Clicked() {
				runKey := configurationRunKey(id)
				ui.After(func() {
					if a.project != p || p.build.runOf(runKey) != running {
						return
					}
					a.stopOperation(p, running)
				})
			}
		} else if menu.Item(i18n.Shared(language, "desktop.runConfig.run")).Disabled(!p.runConfigurationReady(configuration)).Clicked() {
			ui.After(func() {
				if a.project != p {
					return
				}
				live := p.runConfigs.configuration(id)
				if live == nil || !p.runConfigurationReady(*live) {
					return
				}
				a.performed("run.configuration.run", surfaceContextMenu)
				a.runConfiguration(p, id)
			})
		}
		if p.debuggableRun(&configuration) {
			attached := running != nil && running.debugSession != nil
			disabled := !attached && (!p.runConfigurationReady(configuration) || p.debug.preparing)
			if menu.Item(a.text.Title.Debug).Disabled(disabled).Clicked() {
				ui.After(func() { a.debugService(p, id, running) })
			}
		}
		menu.Separator()
		if menu.Item(i18n.Shared(language, "native.editConfiguration")).Disabled(!runConfigEditable(configuration)).Clicked() {
			ui.After(func() {
				if a.project != p {
					return
				}
				live := p.runConfigs.configuration(id)
				if live == nil || !runConfigEditable(*live) {
					return
				}
				a.performed("run.configuration.edit", surfaceContextMenu)
				a.editRunConfiguration(p, id)
			})
		}
		if configuration.UserDefined() {
			if menu.Item(i18n.Shared(language, "desktop.runConfig.delete")).Destructive().Disabled(running != nil).Clicked() {
				name := configuration.Name
				runKey := configurationRunKey(id)
				ui.After(func() {
					if a.project != p || p.build.runOf(runKey) != nil {
						return
					}
					a.performed("run.configuration.delete", surfaceContextMenu)
					p.runConfigs.deleting = &runConfigDeletion{id: id, name: name}
				})
			}
		}
		pin, action := i18n.Shared(language, "native.pinConfiguration"), "run.configuration.pin"
		if p.runConfigs.browser.pins[id] {
			pin, action = i18n.Shared(language, "native.unpinConfiguration"), "run.configuration.unpin"
		}
		if menu.Item(pin).Clicked() {
			ui.After(func() {
				if a.project != p {
					return
				}
				a.performed(action, surfaceContextMenu)
				a.toggleRunConfigPin(p, id)
			})
		}
	})
}

// drawRunConfigEditorPane declares the editor of a build provider run in the dialog:
// arguments, working directory, environment, the provider's choices, the layer file the edit
// is saved into and, last, the Before Launch section.
func (a *App) drawRunConfigEditorPane(p *project, e *runConfigEditor, ready bool) {
	language := a.language()
	selected := p.runConfigs.dialog.selected
	canEdit := func() bool {
		if a.project != p || !p.runConfigs.dialog.open || p.runConfigs.dialog.saving || !e.ready() {
			return false
		}
		draft := p.runConfigs.dialog.drafts[selected]
		return draft != nil && draft.editor == e
	}
	ui.Part("run-config-editor")
	ui.Column().FillWidth().Gap(10).Children(func() {
		info := e.presentation
		separateOptions := info != nil && info.OptionsTab != "" && len(e.optionFields) > 0
		if separateOptions {
			first := info.ConfigurationTab
			if first == "" {
				first = i18n.Shared(language, "desktop.launch.configuration")
			}
			ui.Part("launch-pages")
			a.toolTabsWith(e.page, []string{first, info.OptionsTab}, func(page int) { e.page = page })
			ui.Divider()
		}
		// Both tabs share the same draft. A hidden control keeps its value
		// and is still saved through the provider's ordinary options.
		drawOptions := func(primary bool) {
			if !e.provider {
				return
			}
			for index := range e.optionFields {
				option := &e.optionFields[index]
				if (separateOptions && slices.Contains(info.ConfigurationOptions, option.id)) != primary {
					continue
				}
				ui.Part("option-" + strconv.Itoa(index))
				a.drawRunOptionField(p, language, option, ready, canEdit)
			}
		}
		if !separateOptions || e.page == 0 {
			if separateOptions {
				drawOptions(true)
			}
			e.drawLaunchFields(language, ready)
			if e.provider {
				if len(e.installs) > 0 {
					labels := []string{i18n.Shared(language, "desktop.runConfig.toolPickNone")}
					for _, install := range e.installs {
						labels = append(labels, install.toolName+": "+install.path+" "+install.version)
					}
					toolPickLabel := i18n.Shared(language, "desktop.runConfig.toolPick")
					if !ready {
						// Separate identity bound to a local copy closes an open popup immediately when busy.
						shown := e.pick
						ui.Part("tool-pick-disabled")
						ui.Select(&shown, indexRange(len(labels)), func(index int) string { return labels[index] }).
							Label(toolPickLabel).FillWidth().Disabled(true)
					} else {
						ui.Part("tool-pick")
						ui.Select(&e.pick, indexRange(len(labels)), func(index int) string { return labels[index] }).
							Label(toolPickLabel).FillWidth()
						if e.pick > 0 && e.pick <= len(e.installs) {
							e.pickRunConfigInstall(e.installs[e.pick-1])
						}
						e.pick = 0
					}
				}
				for index := range e.tools {
					tool := &e.tools[index]
					label := i18n.SharedFormat(language, "desktop.runConfig.toolPath", map[string]string{"arg1": tool.id, "arg2": tool.kind})
					ui.Part("tool-" + strconv.Itoa(index))
					ui.TextField(&tool.path, label, i18n.Shared(language, "desktop.runConfig.toolPathPlaceholder")).
						FillWidth().Disabled(!ready)
				}
			}
		}
		if !separateOptions || e.page == 1 {
			drawOptions(false)
		}
		labels := map[string]string{"local": i18n.Shared(language, "desktop.runConfig.scopeLocal"), "project": i18n.Shared(language, "desktop.runConfig.scopeProject")}
		scopeLabel := i18n.Shared(language, "desktop.runConfig.scope")
		draft := p.runConfigs.dialog.drafts[selected]
		if !ready || draft != nil && draft.copyOf != "" {
			// Separate identity bound to a local copy closes an open popup immediately when busy.
			shown := e.scope
			ui.Part("scope-disabled")
			ui.Select(&shown, []string{"local", "project"}, func(scope string) string { return labels[scope] }).
				Label(scopeLabel).FillWidth().Disabled(true)
		} else {
			ui.Part("scope")
			sel := ui.Select(&e.scope, []string{"local", "project"}, func(scope string) string { return labels[scope] }).
				Label(scopeLabel).FillWidth()
			if _, picked := sel.Picked(); picked && e.generated {
				e.explicitSave = true
			}
		}
		if e.beforeLaunch != nil {
			ui.Part("before-launch-field")
			a.drawRunConfigBeforeLaunch(p, e.beforeLaunch, i18n.Shared(language, "desktop.runConfig.fieldBeforeLaunch"),
				i18n.Shared(language, "desktop.runConfig.beforeLaunchHelp"), e.beforeLaunchCandidates, e.beforeLaunchTasks, ready, canEdit, nil)
		}
		a.drawRunConfigLaunchOptionsRow(language, &e.showSettingsBeforeLaunch, &e.activateToolWindow, &e.focusToolWindow, ready, nil)
		if e.failure != "" {
			ui.Paragraph(e.failure, 4).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
		}
	})
}

// indexRange is the list 0..n-1, the options of an index picker.
func indexRange(n int) []int {
	values := make([]int, n)
	for i := range values {
		values[i] = i
	}
	return values
}

// drawRunOptionField declares one declared option: a checkbox, a picker, a text field or a list of
// checkboxes by its kind. A kind the editor cannot edit shows its stored JSON read-only.
func (a *App) drawRunOptionField(p *project, language i18n.Language, field *runOptionField, ready bool, canEdit func() bool) {
	switch field.kind {
	case "boolean":
		ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
			ui.Checkbox(&field.flag, field.title).Disabled(!ready)
			a.drawRunOptionHelp(field.description)
		})
	case "singleSelect":
		values, labels := runOptionChoiceIDs(*field)
		labelOf := func(value string) string {
			if value == "" {
				return i18n.Shared(language, "desktop.runConfig.optionDefault")
			}
			return labels[value]
		}
		ui.Row().FillWidth().Items(ui.End).Gap(4).Children(func() {
			if !ready {
				// Separate identity bound to a local copy closes an open popup immediately when busy.
				shown := field.text
				ui.Part("single-select-disabled")
				ui.Select(&shown, values, labelOf).Label(field.title).Grow(1).Disabled(true)
			} else {
				ui.Part("single-select")
				ui.Select(&field.text, values, labelOf).Label(field.title).Grow(1)
			}
			a.drawRunOptionHelp(field.description)
		})
	case "text", "file", "directory":
		// A text field's label only names it to accessibility, so the option's name is a text above it.
		ui.Column().FillWidth().Gap(6).Children(func() {
			a.drawRunOptionTitle(field.title, field.description)
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				if field.implicit != "" {
					// The effective value shows greyed until Override is checked, as in IDEA's Maven settings.
					field.syncOverride()
					ui.Part("override")
					ui.Checkbox(&field.override, i18n.Shared(language, "desktop.build.optionOverride")).Shrink(0).Disabled(!ready)
					if !field.override {
						shown := field.implicit
						ui.Part("implicit")
						ui.TextField(&shown, field.title, "").Grow(1).Disabled(true)
						return
					}
				}
				ui.Part("value")
				box := ui.TextField(&field.text, field.title, "").Grow(1).Disabled(!ready)
				if field.kind == "text" {
					return
				}
				// A file or directory is chosen with the system's dialog too, as in IDEA's path fields.
				box.Action(icons.FolderOpen, i18n.Shared(language, "desktop.runConfig.browse"))
				if ready && box.ActionClicked() {
					ui.After(func() {
						if canEdit != nil && !canEdit() {
							return
						}
						a.browseRunOptionField(p, field, canEdit)
					})
				}
			})
		})
	case "multiSelect":
		// The choices are keyed inside the field's own column: c names only the next element, so
		// keyed as siblings of the other fields the first choice took the first field's key.
		ui.Column().FillWidth().Gap(6).Children(func() {
			a.drawRunOptionTitle(field.title, field.description)
			for index := range field.choices {
				title := field.choices[index].title
				if field.choices[index].defaultActive {
					title = i18n.SharedFormat(language, "desktop.build.optionChoiceDefaultLabel", map[string]string{"title": title})
				}
				ui.KeyInt(index)
				ui.Checkbox(&field.picks[index], title).Disabled(!ready)
			}
		})
	default:
		text := field.title + ": " + i18n.Shared(language, "desktop.runConfig.optionReadOnly")
		if field.raw != nil {
			text = field.title + ": " + string(field.raw)
		}
		ui.Column().FillWidth().Children(func() {
			ui.Wrap(text).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		})
	}
}

// drawRunOptionTitle declares the name shown above an option's text field or choices, with the ⓘ of its
// description.
func (a *App) drawRunOptionTitle(title, description string) {
	ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
		ui.Text(title).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
		a.drawRunOptionHelp(description)
	})
}

// drawRunOptionHelp declares the ⓘ that shows what an option does, when the plugin describes it.
func (a *App) drawRunOptionHelp(description string) {
	if description == "" {
		return
	}
	ui.Part("help")
	ui.Button(i18n.Shared(a.language(), "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().
		Size(18, 18).Shrink(0).Tooltip(description).TooltipOn(ui.TooltipRight)
}

// runConfigDeletion is the user configuration the delete confirmation asks about.
type runConfigDeletion struct {
	id, name string
}

// drawRunConfigDelete declares the confirmation of deleting a user configuration: deleted, it
// leaves the project or local file it was saved in.
func (a *App) drawRunConfigDelete(p *project) {
	d := p.runConfigs.deleting
	if d == nil {
		return
	}
	language := a.language()
	open := true
	title := i18n.Shared(language, "desktop.runConfig.deleteTitle")
	closed := ui.Modal(&open, title, ui.ModalSpec{Width: 420}, func() {
		ui.Paragraph(i18n.SharedFormat(language, "desktop.runConfig.deleteBody", map[string]string{"name": d.name}), 4).Color(a.colors.Text)
	}, func() {
		ui.Part("run-config-delete-footer")
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Spacer()
			if ui.Button(i18n.Shared(language, "desktop.git.cancel")).Outline().Clicked() {
				ui.After(func() {
					if a.project == p && p.runConfigs.deleting == d {
						p.runConfigs.deleting = nil
					}
				})
			}
			if ui.Button(i18n.Shared(language, "desktop.runConfig.delete")).Danger().Clicked() {
				id := d.id
				ui.After(func() {
					if a.project != p || p.runConfigs.deleting != d {
						return
					}
					p.runConfigs.deleting = nil
					a.performed("run.configuration.delete.confirm", surfaceButton)
					a.deleteRunConfiguration(p, id)
				})
			}
		})
	})
	if closed {
		ui.After(func() {
			if a.project == p && p.runConfigs.deleting == d {
				p.runConfigs.deleting = nil
			}
		})
	}
}

// browseRunOptionField asks for the file or directory of a file or directory option and puts its
// absolute path in the field: the build tool runs at the instance root, not the project root, so
// a path relative to either would be read wrong by one of them. A cancelled dialog changes nothing.
func (a *App) browseRunOptionField(p *project, field *runOptionField, canEdit func() bool) {
	directory, title := field.kind == "directory", field.title
	a.background(nil, 0, func(context.Context) func(*App) {
		var path string
		var err error
		if directory {
			path, err = app.OpenDirectory(app.OpenDirectoryOptions{Title: title})
		} else {
			var paths []string
			paths, err = app.OpenFiles(app.OpenFileOptions{Title: title})
			if err == nil && len(paths) == 0 {
				err = app.ErrCanceled
			}
			if err == nil {
				path = paths[0]
			}
		}
		return func(a *App) {
			if errors.Is(err, app.ErrCanceled) {
				// log-exempt: 用户取消：未选择文件或目录，字段保持不变。
				return
			}
			if err != nil {
				a.operationFailed("build_option_browse", documentLogError(err))
				if a.project == p {
					a.notifyError(i18n.Shared(a.language(), "desktop.runConfig.chooseFailed"))
				}
				return
			}
			if canEdit != nil && !canEdit() {
				return
			}
			field.text = path
		}
	})
}
