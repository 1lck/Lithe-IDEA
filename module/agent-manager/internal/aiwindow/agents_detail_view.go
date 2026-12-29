package aiwindow

import (
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// agentDetailLabelWidth is the width of the names in an agent's details, so that the values line
// up; agentDetailFieldWidth is that of the control of a field the row has no room for.
const (
	agentDetailLabelWidth = 96
	agentDetailFieldWidth = 200
)

// agentDetail is the panel under an agent's row that its click opens: what Core and the plugin
// report of it beyond the row. The agent's ID, plugin and command, the CLI version and the account,
// what the CLI uses with where each value comes from, what the user allowed, what it holds of the
// library, the requests of the last 30 days, and its configuration files, each with a button that
// shows it in the file manager; and, when Lithe changed the configuration, the line that restores the
// original. Nothing in it is read again: it is what the page already holds. folded are the fields a
// narrow page moved here from the row.
func (w *window) agentDetail(agent Agent, owner agents.ProvidersAgent, reported bool, actions agentActions, summary agents.Summary, used bool, folded []string) {
	p := &w.pal
	m := w.model
	ok := reported && owner.ReadError == ""
	ui.Column().FillWidth().Background(p.card2).PadSides(10, 16, 12, 56).Gap(7).Children(func() {
		ui.Part("id")
		w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.id"), func() { w.detailMono(agent.Key) })
		ui.Part("plugin")
		w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.plugin"), func() { w.detailMono(agent.PluginID) })
		if agent.Tool != "" {
			ui.Part("command")
			w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.command"), func() { w.detailMono(agent.Tool) })
		}
		// The version the host read from the CLI it resolved, which the row and the newest-version
		// check compare; the plugin's report only when the host read none.
		cliVersion := ""
		if probe, probed := m.cli.probe(agent.Key); probed {
			cliVersion = probe.Version
		}
		if cliVersion == "" && ok {
			cliVersion = owner.CLIVersion
		}
		if cliVersion != "" {
			ui.Part("cli")
			w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.cli"), func() { w.detailMono(cliVersion) })
		}
		w.cliDetails(agent)
		if ok && owner.Account != nil && owner.Account.Label != "" {
			ui.Part("account")
			w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.account"), func() { w.detailText(w.model.accountText(owner.Account.Label)) })
		}
		if ok {
			ui.Part("values")
			w.detailValues(agent, owner, folded)
			if gp, drifted := globalProviderDrift(owner, m.globalProviders.providers); drifted {
				ui.Part("globalDrift")
				w.detailGlobalDrift(agent, owner, gp)
			}
		}
		if ok && len(owner.Settings) > 0 {
			ui.Part("agentSettings")
			w.detailAgentSettings(agent, owner)
		}
		if ok && (modelListed(owner) || hasCompatibleGlobalModels(owner, m.globalProviders.providers)) {
			ui.Part("models")
			w.detailModels(agent, owner)
		}
		ui.Part("allowed")
		w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.permissions"), func() { w.agentTags(agent) })
		if lib := m.libraryAgentOf(agent.Key); lib != nil && lib.MayConfigure && lib.ReadError == "" {
			servers, skills, hooks := libraryCounts(m.library.view, agent.Key)
			text := i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.inLibrary", map[string]string{
				"servers": strconv.Itoa(servers), "skills": strconv.Itoa(skills), "hooks": strconv.Itoa(hooks),
			})
			ui.Part("library")
			w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.library"), func() { w.detailText(text) })
		}
		usage := i18n.Shared(w.lang, "desktop.aiWindow.agents.neverUsed")
		if used && summary.Calls > 0 {
			usage = w.usageLine(summary)
		}
		ui.Part("usage")
		w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.usage"), func() { w.detailText(usage) })
		if files := m.agentFiles(agent.Key); len(files) > 0 {
			ui.Part("files")
			w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.files"), func() {
				ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
					for i, file := range files {
						ui.KeyInt(i)
						w.detailFile(file)
					}
				})
			})
		}
		if owner.Model != nil {
			if recovery, ok := m.modelCLIRecovery(agent.Key, owner.Model.ID); ok {
				ui.Part("cli-update")
				w.modelCLIUpdateRow(recovery)
			}
		}
		// The line that says Lithe changed the agent's files and restores the original, as it is on
		// the Providers page. Core keeps a backup for any agent whose files Lithe changed, with or
		// without providers, and whether or not its files read now: a restore is what puts a broken
		// file back.
		w.backupLine(agent.Key, m.backupOf(agent.Key), 0)
	})
}

// detailLine is a line of the details: its name, and the value the body declares.
func (w *window) detailLine(label string, value func()) {
	ui.Row().FillWidth().Gap(12).Items(ui.Start).Children(func() {
		ui.Text(label).FontSize(11.5).Color(w.pal.muted).Width(agentDetailLabelWidth).Shrink(0).PadTop(1)
		value()
	})
}

// detailMono is a value typed as code: an ID, a command, a version or a path.
func (w *window) detailMono(value string) {
	ui.Text(value).Mono().FontSize(12).Color(w.pal.fg).Ellipsis().Grow(1).Shrink(1).MinWidth(0).Hit(ui.ID(), value).Tooltip(value)
}

// detailText is a value in words.
func (w *window) detailText(value string) {
	w.detailColoredText(value, w.pal.fg)
}

func (w *window) detailColoredText(value string, color gfx.Color) {
	ui.Wrap(value).FontSize(12).Color(color).LineHeight(17).Grow(1).Shrink(1).MinWidth(0)
}

// detailValues are the model, its effort and speed, the provider and the profile the CLI uses, each
// with where it comes from: the file, the profile, the CLI's default or the environment variable. A
// field of folded that the row would change is changed here, by the same control: a narrow page
// takes it from the row, not from the user.
func (w *window) detailValues(agent Agent, owner agents.ProvidersAgent, folded []string) {
	p := &w.pal
	for _, spec := range agentFieldSpecs(owner) {
		control := spec.kind == fieldMenu && slices.Contains(folded, spec.op)
		if spec.value == "" && !control {
			continue
		}
		label := w.fieldLabel(spec.op)
		ui.Key(spec.op)
		w.detailLine(label, func() {
			ui.Row().Grow(1).Shrink(1).MinWidth(0).Gap(8).Items(ui.Center).Children(func() {
				if control {
					ui.Part("field")
					ui.Row().Width(agentDetailFieldWidth).Shrink(1).MinWidth(fieldMin(spec.op)).Children(func() {
						ui.Part("menu")
						w.menuField(agent, spec, label)
					})
					if text := w.sourceText(spec.source); text != "" {
						ui.Part("source")
						w.sourceNote(text, spec.source)
					}
					return
				}
				ui.Text(spec.value).Mono().FontSize(12).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0).Hit(ui.ID(), spec.value).Tooltip(spec.value)
				if text := w.sourceText(spec.source); text != "" {
					ui.Part("source")
					w.sourceNote(text, spec.source)
				}
			})
		})
	}
}

// agentFile is one of an agent's configuration files, with whether it can be shown in the file
// manager: Core says it exists.
type agentFile struct {
	path string
	// exists says Core reports the file exists, and missing that it reports it does not; neither is
	// set for a path Core says nothing of.
	exists, missing bool
}

// agentFiles are the files of the agent of key's configuration Core named: the declared files its
// plugin reported, then its instruction file and its skills directory, without one named twice.
// The skills directory is listed as a path only, since Core does not say it exists.
func (m *Model) agentFiles(key string) []agentFile {
	var files []agentFile
	add := func(file agentFile) {
		if file.path == "" {
			return
		}
		for _, have := range files {
			if have.path == file.path {
				return
			}
		}
		files = append(files, file)
	}
	if owner, ok := m.providers.providersAgent(key); ok && owner.ReadError == "" {
		for _, file := range owner.Files {
			add(agentFile{path: file.Path, exists: file.Exists, missing: !file.Exists})
		}
	}
	if lib := m.libraryAgentOf(key); lib != nil && lib.MayConfigure && lib.ReadError == "" {
		if lib.Instructions != nil {
			absent := lib.Instructions.State == "absent"
			add(agentFile{path: lib.Instructions.Path, exists: !absent, missing: absent})
		}
		if lib.Skills != nil {
			add(agentFile{path: lib.Skills.Path})
		}
	}
	return files
}

// detailFile is a configuration file: its path, a tag when it does not exist yet, and the button
// that shows it in the file manager.
func (w *window) detailFile(file agentFile) {
	p := &w.pal
	path := w.homePath(file.path)
	ui.Row().FillWidth().Height(22).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(path).Mono().FontSize(11.5).Color(p.fg2).Ellipsis().Shrink(1).MinWidth(0).Hit(ui.ID(), path).Tooltip(path)
		if file.missing {
			ui.Part("missing")
			w.tag(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.fileMissing"), tagFaint)
		}
		if w.model.opts.Reveal == nil || !file.exists {
			return
		}
		label := i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.revealFile")
		ui.Part("reveal")
		if w.iconButton(icons.FolderOpen, label, false) {
			full := file.path
			ui.After(func() { w.model.revealAgentFile(full) })
		}
	})
}

// agentManageRow is an agent's row in the mode that hides and orders several agents at once: a box
// to tick, the icon, the name, a tag when the agent is hidden, where it comes from, and the buttons
// that move it up or down among the shown agents. A click on the box or the name ticks it.
func (w *window) agentManageRow(agent Agent, list []Agent) {
	m := w.model
	p := &w.pal
	hidden := m.agentsUI.arranged.hidden[agent.Key]
	name := w.agentTitle(agent)
	on := m.agentsUI.selected[agent.Key]
	ui.Row().FillWidth().Height(agentManageRowHeight).Shrink(0).PadSides(0, 10, 0, 0).Gap(4).Items(ui.Center).Children(func() {
		ui.Part("tick")
		row := ui.CheckboxBase(&on, i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.select", map[string]string{"name": name})).
			Basis(0).Grow(1).Shrink(1).MinWidth(0).Height(agentManageRowHeight).PadX(14).Gap(12).Items(ui.Center).
			HitOutset(0, 0, 0, 0).Hover(ui.Look{}.Background(p.card2)).Focus(w.focusRing())
		row.Children(func() {
			ui.Part("box")
			box := ui.Row().Size(16, 16).Shrink(0).Radius(4).Items(ui.Center).Justify(ui.Center)
			if on {
				box = box.Background(p.accent)
			} else {
				box = box.Background(p.card).Border(1, p.line)
			}
			box.Children(func() {
				if on {
					ui.Icon(icons.Check).Size(12, 12).Color(p.accentFg)
				}
			})
			ink := p.fg
			if hidden {
				ink = p.muted
			}
			ui.Part("tile")
			ui.Row().Size(28, 28).Shrink(0).Items(ui.Center).Justify(ui.Center).Children(func() {
				w.agentIcon(agent.Key, 22)
			})
			ui.Text(name).FontSize(14).Weight(gfx.WeightMedium).Color(ink).Ellipsis().Shrink(1).MinWidth(0)
			if hidden {
				ui.Part("hidden")
				w.tag(i18n.Shared(w.lang, "desktop.aiWindow.agents.hidden"), tagFaint)
			}
			origin := agent.PluginID
			if agent.Tool != "" {
				origin = agent.Tool + " · " + agent.PluginID
			}
			ui.Text(origin).Mono().FontSize(11.5).Color(p.muted).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		})
		if row.Changed() {
			key, ticked := agent.Key, on
			ui.After(func() { m.tickAgent(key, ticked) })
		}
		key := agent.Key
		ui.Part("up")
		if w.iconButton(icons.ArrowUp, i18n.Shared(w.lang, "desktop.aiWindow.agents.menu.moveUp"), !m.agentsUI.arranged.canMove(list, key, -1)) {
			ui.After(func() { m.moveAgent(key, -1) })
		}
		ui.Part("down")
		if w.iconButton(icons.ArrowDown, i18n.Shared(w.lang, "desktop.aiWindow.agents.menu.moveDown"), !m.agentsUI.arranged.canMove(list, key, +1)) {
			ui.After(func() { m.moveAgent(key, +1) })
		}
	})
}

// hiddenAgents are the hidden agents, as rows at the foot of the list when the fold under it is open;
// each has a button that shows it in the list again. When every agent is hidden they are all the list
// shows, and the fold is open.
func (w *window) hiddenAgents(hidden []Agent, only bool) {
	if len(hidden) == 0 || !(only || w.model.agentsUI.unrolled) {
		return
	}
	ui.Part("hidden")
	ui.Column().FillWidth().Children(func() {
		for i, agent := range hidden {
			if i > 0 || !only {
				ui.KeyInt(i)
				w.rule()
			}
			ui.Key(agent.Key)
			w.hiddenRow(agent)
		}
	})
}

// hiddenToggle is the fold of the hidden agents in the middle of the card's foot: how many there
// are, and an arrow that points down while they are folded.
func (w *window) hiddenToggle(count int) {
	p := &w.pal
	u := &w.model.agentsUI
	label := i18n.Shared(w.lang, "desktop.aiWindow.agents.hiddenCountOne")
	if count != 1 {
		label = i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.hiddenCount", map[string]string{"count": strconv.Itoa(count)})
	}
	chevron := icons.ChevronDown
	if u.unrolled {
		chevron = icons.ChevronUp
	}
	toggle := ui.ButtonBase(label).Height(26).PadX(8).Gap(5).Radius(6).Shrink(0).Items(ui.Center).
		Hover(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
	toggle.Children(func() {
		ui.Text(label).FontSize(12).Color(p.muted)
		ui.Icon(chevron).Size(12, 12).Color(p.faint).Shrink(0)
	})
	if toggle.Clicked() {
		ui.After(func() { u.unrolled = !u.unrolled })
	}
}

// hiddenRow is a hidden agent in the unrolled list: its icon and name, where it comes from, and the
// button that shows it in the list again.
func (w *window) hiddenRow(agent Agent) {
	p := &w.pal
	ui.Row().FillWidth().Height(agentManageRowHeight).Shrink(0).PadSides(0, 12, 0, 14).Gap(12).Items(ui.Center).Children(func() {
		ui.Part("tile")
		ui.Row().Size(28, 28).Shrink(0).Items(ui.Center).Justify(ui.Center).Children(func() {
			w.agentIcon(agent.Key, 22)
		})
		ui.Text(w.agentTitle(agent)).FontSize(14).Weight(gfx.WeightMedium).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
		origin := agent.PluginID
		if agent.Tool != "" {
			origin = agent.Tool + " · " + agent.PluginID
		}
		ui.Text(origin).Mono().FontSize(11.5).Color(p.muted).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		ui.Part("show")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.agents.manageShow"), icons.Eye, buttonSoft, false) {
			key := agent.Key
			ui.After(func() { w.model.hideAgents([]string{key}, false) })
		}
	})
}
