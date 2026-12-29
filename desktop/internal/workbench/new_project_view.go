package workbench

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// sidebarRow is one row of the generator list: a section heading or an entry.
type sidebarRow struct {
	header bool
	title  string
	key    string
	id     int
}

// sidebarRows lists the entries the search shows, under their section headings.
func (n *newProjectState) sidebarRows(language i18n.Language) []sidebarRow {
	var rows []sidebarRow
	for sectionIndex, section := range []string{"project", "generator"} {
		start := len(rows)
		for index, choice := range n.choices {
			if choice.section != section || (n.visible != nil && !n.visible[choice.key]) {
				continue
			}
			key := choice.key
			if group := choice.builds; group != nil && n.visible == nil {
				if choice.key != group.keys[0] {
					continue
				}
				if slices.Contains(group.keys, n.choice) {
					key = n.choice
				}
			}
			rows = append(rows, sidebarRow{title: choice.name, key: key, id: index + 2})
		}
		if len(rows) > start {
			title := i18n.Shared(language, "desktop.newProject.section")
			if section == "generator" {
				title = i18n.Shared(language, "desktop.newProject.generators")
			}
			// The two headings keep identities 0 and 1 even when filtering hides a group.
			rows = slices.Insert(rows, start, sidebarRow{header: true, title: title, id: sectionIndex})
		}
	}
	return rows
}

// collectNewProjectCatalog loads the installed project generators once and refreshes
// when the plugin revision changes.
func (a *App) collectNewProjectCatalog() {
	n := &a.newProject
	if !n.open || n.busy || n.created != "" {
		return
	}
	language := a.language().Code()
	revision := strconv.Itoa(n.revision) + "\x00" + language
	n.catalogFx.declare(revision, language)
	if result, err, ok := n.catalogFx.take(); ok {
		if err != nil {
			a.operationFailed("new_project_catalog", documentLogError(err))
		}
		if result.plugins != nil {
			n.applyCatalog(a, result)
		} else {
			n.catalogFailed = true
		}
	}
}

// collectNewProjectSearch ranks the entries by the search text in Core after the
// search input has synced its current edit.
func (a *App) collectNewProjectSearch() {
	n := &a.newProject
	if !n.open || n.busy || n.created != "" {
		return
	}
	query := strings.TrimSpace(n.search)
	if query == "" {
		n.visible = nil
		return
	}
	if len(query) > 4096 {
		n.visible = map[string]bool{}
		return
	}
	candidates := make([]core.RankCandidate, len(n.choices))
	keys := make([]string, len(n.choices))
	for index, choice := range n.choices {
		candidates[index] = core.RankCandidate{Name: choice.name}
		keys[index] = choice.key
	}
	key := query + "\x00" + strings.Join(keys, "\x01")
	n.searchFx.declare(key, searchRequest{query: query, candidates: candidates})
	if indices, err, ok := n.searchFx.take(); ok {
		if err != nil {
			a.operationFailed("new_project_search", documentLogError(err))
			n.visible = nil
			return
		}
		n.visible = make(map[string]bool, len(indices))
		for _, index := range indices {
			if index >= 0 && index < len(keys) {
				n.visible[keys[index]] = true
			}
		}
	}
}

// collectNewProjectCheck validates the project name and location after the Name and
// Location fields have synced the frame's edits.
func (a *App) collectNewProjectCheck() {
	n := &a.newProject
	if !n.open || n.busy || n.created != "" {
		return
	}
	key := n.parent + "\x00" + n.name
	n.checkFx.declare(key, checkRequest{key: key, parent: n.parent, name: n.name})
	if result, err, ok := n.checkFx.take(); ok && err == nil {
		n.check, n.checked = result, true
	}
}

// collectNewProjectTools discovers tool installations needed by the selected generator.
func (a *App) collectNewProjectTools(form *generatorForm) {
	n := &a.newProject
	if !n.open || n.busy || n.created != "" || form == nil {
		return
	}
	ids := form.toolIDs()
	if len(ids) == 0 {
		if !form.toolsLoaded {
			form.setTools(nil, false)
		}
		return
	}
	revision := strconv.Itoa(n.revision)
	n.toolsFx.declare(form.key+"#"+revision, ids)
	if tools, err, ok := n.toolsFx.take(); ok {
		if err != nil {
			a.operationFailed("new_project_tools", documentLogError(err))
		}
		form.setTools(tools, err != nil)
	}
}

// applyNewProjectForm consumes the latest form evaluation from Core before generator
// fields paint so derived defaults and validation problems appear in the same frame.
func (a *App) applyNewProjectForm(form *generatorForm) {
	n := &a.newProject
	if !n.open || n.busy || n.created != "" || form == nil || !form.toolsLoaded {
		return
	}
	result, err, ok := n.formFx.take()
	if !ok || result.generatorKey != form.key {
		return
	}
	if err != nil {
		a.operationFailed("new_project_form", documentLogError(err))
		return
	}
	form.apply(result.form)
	form.formKey = result.requestKey
}

// declareNewProjectForm declares formFx after generator fields have synced user edits
// so form changes and Name edits trigger evaluation in the same frame before the footer.
func (a *App) declareNewProjectForm(form *generatorForm) {
	n := &a.newProject
	if !n.open || n.busy || n.created != "" || form == nil || !form.toolsLoaded {
		return
	}
	input := form.input(n.name)
	key := requestKey(form.options.formKey(form.key+"\x00"+form.plugin.Version+"\x00"+strconv.Itoa(n.revision)), input)
	form.currentKey = key
	n.formFx.declare(key, formRequest{
		generatorKey: form.key,
		requestKey:   key,
		manifest:     form.plugin.Manifest,
		generatorID:  form.entry.Generator.ID,
		input:        input,
	})
}

// newProjectModal declares the New Project dialog while it is open: the generator list on
// the left, the selected entry's form on the right and the actions below.
func (a *App) newProjectModal() {
	n := &a.newProject
	if !n.open {
		return
	}
	a.collectNewProjectCatalog()
	language := a.language()
	divider, sidebar := gfx.RGB24(0xD9DADF), gfx.RGB24(0xECECEE)
	if a.colors.Dark {
		divider, sidebar = gfx.RGB24(0x333438), gfx.RGB24(0x232427)
	}
	open := true
	ui.Modal(&open, i18n.Shared(language, "desktop.newProject.title"), ui.ModalSpec{Width: 880, Height: 660, NoClose: n.cancelling}, func() {
		ui.Row().Fill().Children(func() {
			if g := n.form(); g != nil && g.nextPage && g.hasOptionPage() && !n.busy && n.created == "" {
				a.newProjectOptionPage(language, g)
				return
			}
			a.newProjectSidebar(language, sidebar, divider)
			ui.Column().Width(1).FillHeight().Shrink(0).Background(divider)
			a.newProjectContent(language)
		})
	}, func() {
		a.newProjectFooter(language)
	})
	if !open && !n.cancelling {
		// Escape, the scrim and the close button end the dialog like Cancel: a running
		// creation is asked to stop first.
		ui.After(a.cancelNewProject)
	}
}

func (a *App) newProjectSidebar(language i18n.Language, background, divider gfx.Color) {
	n := &a.newProject
	locked := n.busy || n.created != ""
	ui.Column().Width(240).FillHeight().Shrink(0).
		Background(background).Children(func() {
		ui.Column().FillWidth().Grow(1).PadSides(10, 12, 0, 12).Gap(12).Children(func() {
			search := i18n.Shared(language, "search.search")
			field := ui.TextField(&n.search, search, search).Icon(icons.Search).Action(icons.X, i18n.Shared(language, "native.clearSearch")).Disabled(locked).AutoFocus()
			if !locked && field.ActionClicked() {
				n.search = ""
				a.performed("workspace.search.clear", surfaceButton)
			}
			a.collectNewProjectSearch()
			rows := n.sidebarRows(language)
			n.list.Key = func(i int) int { return rows[i].id }
			n.list.Label = func(i int) string { return rows[i].title }
			n.list.Header = func(i int) bool { return rows[i].header }
			ui.List(&n.list, len(rows), func(row ui.ListRow) {
				entry := rows[row.Index]
				if entry.header {
					row.Element.FillWidth().Height(24).Items(ui.Center).PadX(10).Children(func() {
						ui.Text(entry.title).FontSize(12).Muted()
					})
					return
				}
				selected := entry.key == n.choice
				element := row.Element.FillWidth().Height(26).Items(ui.Center).Gap(8).PadX(10).Radius(4).Disabled(locked)
				if selected {
					background := gfx.RGB24(0xE4E6EA)
					if a.colors.Dark {
						background = gfx.RGB24(0x303137)
					}
					element.Background(background)
				}
				element.Children(func() {
					icon := &icons.Folder
					if source := n.choices[entry.id-2].entry; source != nil && source.Generator.Icon != nil {
						if asset := a.pluginPackageIcon(source.PluginID, pluginicons.Declaration(*source.Generator.Icon)); asset != nil {
							icon = asset
						}
					}
					ui.Icon(*icon).Size(16, 16).Color(a.colors.Subtle)
					text := ui.Text(entry.title)
					if locked && !selected {
						text.Color(a.colors.Subtle)
					}
				})
			}).Scrollbars().Label(i18n.Shared(language, "desktop.newProject.title")).Grow(1).FillWidth()
			if !locked && n.list.Changed() {
				if i := n.list.Selected(); i >= 0 && i < len(rows) && !rows[i].header && rows[i].key != n.choice {
					n.choice, n.err = rows[i].key, ""
				}
			} else if i := slices.IndexFunc(rows, func(row sidebarRow) bool { return !row.header && row.key == n.choice }); i >= 0 && n.list.Selected() != i {
				n.list.Select(i)
			}
		})
		ui.Row().FillWidth().Height(1).Shrink(0).Background(divider)
		// A plain button measures its full English label beyond the 240px sidebar.
		// Keep the complete localized label in a wrapping, keyboard-accessible link.
		label := i18n.Shared(language, "native.getMoreLanguagesAndFrameworksFromPlugins")
		ui.Part("more-plugins")
		cursor := gfx.PointerCursorHand
		linkColor := a.colors.Accent
		if locked {
			cursor = gfx.PointerCursorDefault
			linkColor = a.colors.Subtle
		}
		link := ui.Row().FillWidth().Height(40).Shrink(0).Items(ui.Center).PadX(14).
			HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: cursor, Disabled: locked}).
			Disabled(locked).
			Tooltip(label)
		if !locked {
			link = link.
				Hover(ui.Look{}.Background(a.colors.Hover)).
				Pressed(ui.Look{}.Background(a.colors.Active)).
				Focus(ui.Look{}.Ring(2, a.theme.Ring))
		}
		link.Children(func() {
			ui.Paragraph(label, 2).FontSize(12).Color(linkColor).Grow(1).Shrink(1)
		})
		if !locked && link.Clicked() {
			a.openPluginSettings(surfaceButton)
		}
	})
}

func (a *App) newProjectContent(language i18n.Language) {
	n := &a.newProject
	choice := n.current()
	ui.Column().Grow(1).FillHeight().PadSides(16, 24, 0, 24).Gap(8).Children(func() {
		description := i18n.Shared(language, "desktop.newProject.description")
		if choice != nil && choice.entry != nil {
			// The generator's own words, as its plugin declared them.
			description = choice.entry.Generator.Description
		}
		if description != "" {
			ui.Paragraph(description, 2).FillWidth().FontSize(12.5).Muted()
		}
		if n.busy {
			a.newProjectProgress(language)
			return
		}
		ui.Scroll().Scrollbars().FillWidth().Grow(1).Gap(8).Children(func() {
			a.newProjectFields(language, choice)
		})
	})
}

func (a *App) newProjectFields(language i18n.Language, choice *projectChoice) {
	n := &a.newProject
	locked := n.created != ""
	labelled := func(label string, control func()) {
		ui.Row().FillWidth().Items(ui.Center).Gap(12).Children(func() {
			ui.Text(label).Width(120).Shrink(0)
			control()
		})
	}
	nameLabel := i18n.Shared(language, "desktop.newProject.name")
	locationLabel := i18n.Shared(language, "desktop.newProject.location")
	labelled(nameLabel, func() {
		if locked {
			shown := n.name
			ui.Part("name-disabled")
			ui.TextField(&shown, nameLabel, "").Grow(1).MaxWidth(360).Disabled(true)
			return
		}
		ui.Part("name")
		name := ui.TextField(&n.name, nameLabel, "").Grow(1).MaxWidth(360)
		if name.Submitted() {
			a.submitNewProject()
		}
	})
	labelled(locationLabel, func() {
		if locked {
			shown := n.parent
			ui.Part("location-disabled")
			ui.TextField(&shown, locationLabel, "").Grow(1).Disabled(true)
		} else {
			ui.Part("location")
			ui.TextField(&n.parent, locationLabel, "").Grow(1)
		}
		if ui.Button(i18n.Shared(language, "desktop.newProject.choose")).Icon(icons.Folder).IconOnly().Ghost().Disabled(locked).
			Tooltip(i18n.Shared(language, "desktop.newProject.choose")).Clicked() && !locked {
			a.chooseNewProjectParent()
		}
	})
	a.collectNewProjectCheck()
	ui.Row().FillWidth().PadSides(0, 0, 0, 132).Children(func() {
		ui.Text(i18n.SharedFormat(language, "desktop.newProject.pathPreview", map[string]string{"path": filepath.Join(n.parent, n.name)})).Muted()
	})
	if n.checked && n.check.key == n.parent+"\x00"+n.name && n.check.problem != "" && !locked {
		ui.Row().FillWidth().PadSides(0, 0, 0, 132).Children(func() {
			ui.Paragraph(a.checkProblemMessage(language, n.check.problem), 3).Color(a.theme.Danger)
		})
	}
	ui.Row().FillWidth().Items(ui.Center).PadSides(0, 0, 0, 132).Children(func() {
		if locked {
			shown := n.git
			ui.Part("git-disabled")
			ui.Checkbox(&shown, i18n.Shared(language, "desktop.newProject.git")).Disabled(true)
			return
		}
		ui.Part("git")
		ui.Checkbox(&n.git, i18n.Shared(language, "desktop.newProject.git"))
	})
	if choice != nil && choice.builds != nil {
		group := choice.builds
		labelled(i18n.Shared(language, "native.buildSystem"), func() {
			selected := choice.key
			title := func(key string) string {
				if key == group.keys[0] {
					return i18n.Shared(language, "desktop.newProject.builtIn")
				}
				return group.titles[key]
			}
			ui.Part("build-system")
			if len(group.keys) <= 3 && group.compact {
				ui.Choice(&selected, group.keys, title).Disabled(locked)
			} else {
				ui.Select(&selected, group.keys, title).Label(i18n.Shared(language, "native.buildSystem")).Width(220).Disabled(locked)
			}
			if !locked && selected != choice.key {
				n.choice, n.err = selected, ""
				ui.Canvas().RequestFrame()
			}
		})
	}
	if choice != nil && choice.entry != nil {
		if form := n.form(); form != nil {
			a.collectNewProjectTools(form)
			a.applyNewProjectForm(form)
			ui.Key(form.key)
			ui.Column().FillWidth().Gap(8).Children(func() { a.generatorFields(language, form, locked) })
			a.declareNewProjectForm(form)
		}
	}
	if n.err != "" {
		ui.Paragraph(n.err, 6).FillWidth().Color(a.theme.Danger)
	}
	if n.progress != nil {
		if _, _, lines := n.progress.snapshot(); len(lines) > 0 {
			a.projectOutput(language, lines)
		}
	}
}

// generatorFields draws the fields a generator declared, in order. Core decides
// which are visible and what is wrong with each value; the window only draws.
func (a *App) generatorFields(language i18n.Language, form *generatorForm, locked bool) {
	n := &a.newProject
	if form.form == nil {
		ui.Text(i18n.Shared(language, "native.loading")).Muted()
		return
	}
	if form.toolsFailed {
		ui.Paragraph(i18n.Shared(language, "desktop.newProject.toolsFailed"), 3).Color(a.theme.Danger)
	}
	a.requirementNotices(language, form, locked)
	advanced, problem := 0, false
	for _, field := range form.fields {
		if field.state.Visible && field.decl.Advanced {
			advanced++
			problem = problem || field.state.Problem != ""
		}
	}
	for _, field := range form.fields {
		if field.state.Visible && !field.decl.Advanced && (locked || !form.onOptionPage(field)) {
			a.generatorField(language, form, field, locked)
		}
	}
	// A problem in a closed group would leave Create disabled with nothing
	// saying why, so the group opens when one appears; it can be closed again.
	if problem && !form.advancedProblem {
		n.advancedOpen = true
	}
	form.advancedProblem = problem
	if advanced > 0 {
		title := i18n.Shared(language, "desktop.newProject.advanced")
		chevron := icons.ChevronRight
		if n.advancedOpen {
			chevron = icons.ChevronDown
		}
		if ui.Button(title).Ghost().Icon(chevron).Clicked() {
			n.advancedOpen = !n.advancedOpen
		}
		if n.advancedOpen {
			for _, field := range form.fields {
				if field.state.Visible && field.decl.Advanced {
					a.generatorField(language, form, field, locked)
				}
			}
		}
	}
	if form.entry.UsesNetwork {
		ui.Text(i18n.Shared(language, "desktop.newProject.usesNetwork")).FontSize(12).Muted()
	}
}

// generatorField draws one field by its declared type. A field's description is
// the tip of an ⓘ beside its title, or beside its checkbox: a tip needs an element
// with an identity, which a plain text is not.
func (a *App) generatorField(language i18n.Language, form *generatorForm, field *formField, locked bool) {
	decl := field.decl
	help := func() {
		if decl.Description != "" {
			ui.Part("help")
			ui.Button(i18n.Shared(language, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().
				Size(18, 18).Shrink(0).Tooltip(decl.Description).TooltipOn(ui.TooltipRight)
		}
	}
	// Core rejects a generator that declares a field ID twice, so the ID names the field
	// among its siblings and keeps each field's ⓘ apart from the others'.
	ui.Key("field:" + decl.ID)
	ui.Column().FillWidth().Gap(4).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(12).Children(func() {
			ui.Row().Width(120).Shrink(0).Items(ui.Center).Gap(4).Children(func() {
				// A checkbox carries its own label; keep it in the controls' column.
				if decl.Type != fieldBoolean {
					ui.Text(decl.Title).Ellipsis()
					help()
				}
			})
			switch decl.Type {
			case fieldText:
				if locked {
					// Render disabled controls under a separate identity bound to a local copy so
					// Viva closes any open popup and rejects transition-frame mutations.
					shown := field.text
					ui.Part("text-disabled")
					ui.TextField(&shown, decl.Title, decl.Placeholder).Grow(1).MaxWidth(360).Disabled(true)
				} else {
					ui.Part("text")
					ui.TextField(&field.text, decl.Title, decl.Placeholder).Grow(1).MaxWidth(360)
				}
			case fieldEnum:
				titleOf := func(value string) string { return field.titles[value] }
				if decl.Presentation == "segmented" {
					if locked {
						shown := field.text
						ui.Part("choice-disabled")
						ui.Choice(&shown, field.values, titleOf).Disabled(true)
					} else {
						ui.Part("choice")
						ui.Choice(&field.text, field.values, titleOf)
					}
				} else if locked {
					shown := field.text
					ui.Part("select-disabled")
					ui.Select(&shown, field.values, titleOf).Label(decl.Title).Width(240).Disabled(true)
				} else {
					ui.Part("select")
					ui.Select(&field.text, field.values, titleOf).Label(decl.Title).Width(240)
				}
			case fieldBoolean:
				// The ⓘ sits as close to the checkbox's label as it does to a title.
				ui.Row().Items(ui.Center).Gap(4).Children(func() {
					if locked {
						shown := field.flag
						ui.Part("boolean-disabled")
						ui.Checkbox(&shown, decl.Title).Disabled(true)
					} else {
						ui.Part("boolean")
						ui.Checkbox(&field.flag, decl.Title)
					}
					help()
				})
			case fieldMultiSelect:
				a.multiSelectField(field, locked)
			case fieldTool:
				a.installationField(language, form, field, locked)
			}
		})
		if problem := field.state.Problem; problem != "" && field.state.Visible {
			ui.Row().FillWidth().PadSides(0, 0, 0, 132).Children(func() {
				ui.Paragraph(fieldProblemMessage(language, problem), 3).Color(a.theme.Danger).FontSize(12)
			})
		}
	})
}

// multiSelectField lists the options as checkboxes under their group headings.
func (a *App) multiSelectField(field *formField, locked bool) {
	ui.Column().Grow(1).Gap(4).Children(func() {
		group := ""
		for _, option := range field.decl.Options {
			if option.Group != "" && option.Group != group {
				group = option.Group
				ui.Text(group).FontSize(12).Muted()
			}
			key := option.Value
			if locked {
				key += ":disabled"
				ui.Key(key)
				shown := field.chosen[option.Value] != nil && *field.chosen[option.Value]
				ui.Checkbox(&shown, option.Title).Disabled(true)
			} else {
				ui.Key(key)
				ui.Checkbox(field.chosen[option.Value], option.Title)
			}
		}
	})
}

// installationField is the picker of a tool or runtime field. A tool field's
// choices and their version verdicts come from Core; a runtime field lists what
// discovery found.
func (a *App) installationField(language i18n.Language, form *generatorForm, field *formField, locked bool) {
	type choice struct{ home, label string }
	var choices []choice
	switch field.decl.Type {
	case fieldTool:
		for _, installation := range field.state.Installations {
			label := installation.Version + "  " + installation.Home
			if !installation.MeetsMinimum {
				label += "  (" + i18n.Shared(language, "desktop.newProject.tooOld") + ")"
			}
			choices = append(choices, choice{installation.Home, label})
		}
	default:
		for _, installation := range form.tools[field.toolID()].Installations {
			choices = append(choices, choice{installation.Home, installation.Version + "  " + installation.Home})
		}
	}
	if len(choices) == 0 {
		ui.Text(i18n.Shared(language, "desktop.newProject.noInstallation")).Muted()
		return
	}
	homes := make([]string, 0, len(choices)+1)
	labels := make(map[string]string, len(choices)+1)
	if field.decl.Optional {
		homes = append(homes, "")
		labels[""] = i18n.Shared(language, "desktop.newProject.none")
	}
	for _, option := range choices {
		homes = append(homes, option.home)
		labels[option.home] = option.label
	}
	labelOf := func(home string) string { return labels[home] }
	if locked {
		shown := field.text
		ui.Part("tool-disabled")
		ui.Select(&shown, homes, labelOf).Label(field.decl.Title).Grow(1).MaxWidth(360).Disabled(true)
		return
	}
	ui.Part("tool")
	ui.Select(&field.text, homes, labelOf).Label(field.decl.Title).Grow(1).MaxWidth(360)
}

// requirementNotices says which plugins the generator needs and offers to turn
// one on or look for it. A requirement never blocks creating the project.
func (a *App) requirementNotices(language i18n.Language, form *generatorForm, locked bool) {
	var missing []core.ProjectGeneratorRequirement
	for _, index := range form.form.ActiveRequirements {
		if index < 0 || index >= len(form.entry.Requirements) {
			continue
		}
		requirement := form.entry.Requirements[index]
		if !slices.ContainsFunc(requirement.Providers, func(p core.ProjectGeneratorProvider) bool { return p.Enabled }) {
			missing = append(missing, requirement)
		}
	}
	for index, requirement := range missing {
		name := requirement.LanguageID + requirement.BuildSystemID
		var disabled *core.ProjectGeneratorProvider
		for index := range requirement.Providers {
			if !requirement.Providers[index].Enabled {
				disabled = &requirement.Providers[index]
				break
			}
		}
		ui.Key("requirement:" + strconv.Itoa(index) + ":" + name)
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			if disabled != nil {
				ui.Text(i18n.SharedFormat(language, "desktop.newProject.requiresPlugin", map[string]string{"name": disabled.PluginName})).Grow(1)
				if ui.Button(i18n.Shared(language, "desktop.marketplace.enable")).Outline().Disabled(locked).Clicked() && !locked {
					a.setPluginEnabled(disabled.PluginID, true)
					a.newProject.revision++
				}
				return
			}
			ui.Text(i18n.SharedFormat(language, "desktop.newProject.requiresPlugin", map[string]string{"name": name})).Grow(1)
			if ui.Button(i18n.Shared(language, "desktop.newProject.findPlugin")).Outline().Disabled(locked).Clicked() && !locked {
				a.openPluginSettingsSearch(surfaceButton, marketplaceQueryOf(requirement.LanguageID, requirement.BuildSystemID))
			}
		})
	}
}

// newProjectProgress shows a running generation: its step, its output, and a way to stop it.
func (a *App) newProjectProgress(language i18n.Language) {
	n := &a.newProject
	step, steps, lines := 0, 0, []string(nil)
	if n.progress != nil {
		step, steps, lines = n.progress.snapshot()
	}
	fraction := float32(0)
	if steps > 0 {
		fraction = float32(step-1) / float32(steps)
	}
	ui.Text(i18n.Shared(language, "desktop.newProject.creating")).Bold()
	if steps > 0 {
		ui.Text(i18n.SharedFormat(language, "desktop.newProject.stepProgress", map[string]string{"step": strconv.Itoa(step), "total": strconv.Itoa(steps)})).Muted()
	}
	ui.Progress(fraction).FillWidth()
	a.projectOutput(language, lines)
}

// projectOutput shows the last lines a command wrote.
func (a *App) projectOutput(language i18n.Language, lines []string) {
	const shown = 12
	if len(lines) > shown {
		lines = lines[len(lines)-shown:]
	}
	ui.Text(i18n.Shared(language, "desktop.newProject.output")).FontSize(12).Muted()
	ui.Column().FillWidth().Gap(2).Children(func() {
		for _, line := range lines {
			ui.Text(line).Mono().FontSize(11).Color(a.colors.Subtle)
		}
	})
}

func (a *App) newProjectFooter(language i18n.Language) {
	n := &a.newProject
	form := n.form()
	if form != nil && form.nextPage && !n.busy && n.created == "" {
		if ui.Button(i18n.Shared(language, "desktop.newProject.back")).Outline().Clicked() {
			form.nextPage = false
			ui.Canvas().RequestFrame()
		}
	}
	if ui.Button(i18n.Shared(language, "desktop.newProject.cancel")).Outline().Disabled(n.cancelling).Clicked() {
		a.cancelNewProject()
	}
	label := i18n.Shared(language, "desktop.newProject.create")
	disabled := n.busy
	switch {
	case n.busy:
		label = i18n.Shared(language, "desktop.newProject.creating")
	case n.created != "":
		label = i18n.Shared(language, "desktop.newProject.openCreated")
	default:
		if form != nil && form.hasOptionPage() && !form.nextPage {
			label = i18n.Shared(language, "desktop.newProject.next")
			disabled = !form.canAdvance()
		} else if form != nil && !form.ready() {
			disabled = true
		}
		if n.checked && n.check.key == n.parent+"\x00"+n.name && n.check.problem != "" {
			disabled = true
		}
	}
	if ui.Button(label).Primary().Disabled(disabled).Clicked() {
		a.submitNewProject()
	}
}

// checkProblemMessage is the sentence for a name or location problem.
func (a *App) checkProblemMessage(language i18n.Language, problem string) string {
	switch problem {
	case "invalidName":
		return i18n.Shared(language, "desktop.newProject.invalidName")
	case "exists":
		return i18n.Shared(language, "desktop.newProject.exists")
	}
	return i18n.Shared(language, "desktop.newProject.invalidLocation")
}

// fieldProblemMessage is the sentence for a problem code Core reported for a
// field; hosts localize by code.
func fieldProblemMessage(language i18n.Language, problem string) string {
	switch problem {
	case "required":
		return i18n.Shared(language, "desktop.newProject.problem.required")
	case "tooLong":
		return i18n.Shared(language, "desktop.newProject.problem.tooLong")
	case "invalidFormat":
		return i18n.Shared(language, "desktop.newProject.problem.invalidFormat")
	case "toolTooOld":
		return i18n.Shared(language, "desktop.newProject.problem.toolTooOld")
	case "versionTooHigh":
		return i18n.Shared(language, "desktop.newProject.problem.versionTooHigh")
	}
	return i18n.Shared(language, "desktop.newProject.problem.unsupportedValue")
}

// marketplaceQueryOf is the text "Find in Marketplace" starts the search with: the language the
// generator needs, or else its build system.
func marketplaceQueryOf(languageID, buildSystemID string) string {
	if languageID != "" {
		return languageID
	}
	return buildSystemID
}
