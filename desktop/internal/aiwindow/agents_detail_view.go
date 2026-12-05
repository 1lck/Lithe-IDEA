package aiwindow

import (
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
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
func (w *window) agentDetail(c ui.C, agent Agent, owner agents.ProvidersAgent, reported bool, actions agentActions, summary agents.Summary, used bool, folded []string) {
	p := &w.pal
	m := w.model
	ok := reported && owner.ReadError == ""
	ui.Column(c).FillWidth().Background(p.card2).PadSides(10, 16, 12, 56).Gap(7).Children(func() {
		w.detailLine(c.Part("id"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.id"), func() { w.detailMono(c, agent.Key) })
		w.detailLine(c.Part("plugin"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.plugin"), func() { w.detailMono(c, agent.PluginID) })
		if agent.Tool != "" {
			w.detailLine(c.Part("command"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.command"), func() { w.detailMono(c, agent.Tool) })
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
			w.detailLine(c.Part("cli"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.cli"), func() { w.detailMono(c, cliVersion) })
		}
		w.cliDetails(c, agent)
		if ok && owner.Account != nil && owner.Account.Label != "" {
			w.detailLine(c.Part("account"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.account"), func() { w.detailText(c, w.model.accountText(owner.Account.Label)) })
		}
		if ok {
			w.detailValues(c.Part("values"), agent, owner, folded)
		}
		if ok && modelListed(owner) {
			w.detailModels(c.Part("models"), agent, owner)
		}
		w.detailLine(c.Part("allowed"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.permissions"), func() { w.agentTags(c, agent) })
		if lib := m.libraryAgentOf(agent.Key); lib != nil && lib.MayConfigure && lib.ReadError == "" {
			servers, skills, hooks := libraryCounts(m.library.view, agent.Key)
			text := i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.inLibrary", map[string]string{
				"servers": strconv.Itoa(servers), "skills": strconv.Itoa(skills), "hooks": strconv.Itoa(hooks),
			})
			w.detailLine(c.Part("library"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.library"), func() { w.detailText(c, text) })
		}
		usage := i18n.Shared(w.lang, "desktop.aiWindow.agents.neverUsed")
		if used && summary.Calls > 0 {
			usage = w.usageLine(summary)
		}
		w.detailLine(c.Part("usage"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.usage"), func() { w.detailText(c, usage) })
		if files := m.agentFiles(agent.Key); len(files) > 0 {
			w.detailLine(c.Part("files"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.files"), func() {
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
					for i, file := range files {
						w.detailFile(c.KeyInt(i), file)
					}
				})
			})
		}
		// The line that says Lithe changed the agent's files and restores the original, as it is on
		// the Providers page. Core keeps a backup for any agent whose files Lithe changed, with or
		// without providers, and whether or not its files read now: a restore is what puts a broken
		// file back.
		w.backupLine(c.Part("backup"), agent.Key, m.backupOf(agent.Key), 0)
	})
}

// detailLine is a line of the details: its name, and the value the body declares.
func (w *window) detailLine(c ui.C, label string, value func()) {
	ui.Row(c).FillWidth().Gap(12).Items(ui.Start).Children(func() {
		ui.Text(c, label).FontSize(11.5).Color(w.pal.muted).Width(agentDetailLabelWidth).Shrink(0).PadTop(1)
		value()
	})
}

// detailMono is a value typed as code: an ID, a command, a version or a path.
func (w *window) detailMono(c ui.C, value string) {
	ui.Text(c, value).Mono().FontSize(12).Color(w.pal.fg).Ellipsis().Grow(1).Shrink(1).MinWidth(0).Hit(ui.ID(c), value).Tooltip(value)
}

// detailText is a value in words.
func (w *window) detailText(c ui.C, value string) {
	ui.Wrap(c, value).FontSize(12).Color(w.pal.fg).LineHeight(17).Grow(1).Shrink(1).MinWidth(0)
}

// detailValues are the model, its effort and speed, the provider and the profile the CLI uses, each
// with where it comes from: the file, the profile, the CLI's default or the environment variable. A
// field of folded that the row would change is changed here, by the same control: a narrow page
// takes it from the row, not from the user.
func (w *window) detailValues(c ui.C, agent Agent, owner agents.ProvidersAgent, folded []string) {
	p := &w.pal
	for _, spec := range agentFieldSpecs(owner) {
		control := spec.kind == fieldMenu && slices.Contains(folded, spec.op)
		if spec.value == "" && !control {
			continue
		}
		label := w.fieldLabel(spec.op)
		w.detailLine(c.Key(spec.op), label, func() {
			ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).Items(ui.Center).Children(func() {
				if control {
					ui.Row(c.Part("field")).Width(agentDetailFieldWidth).Shrink(1).MinWidth(fieldMin(spec.op)).Children(func() {
						w.menuField(c.Part("menu"), agent, spec, label)
					})
					if text := w.sourceText(spec.source); text != "" {
						w.sourceNote(c.Part("source"), text, spec.source)
					}
					return
				}
				ui.Text(c, spec.value).Mono().FontSize(12).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0).Hit(ui.ID(c), spec.value).Tooltip(spec.value)
				if text := w.sourceText(spec.source); text != "" {
					w.sourceNote(c.Part("source"), text, spec.source)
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
func (w *window) detailFile(c ui.C, file agentFile) {
	p := &w.pal
	path := w.homePath(file.path)
	ui.Row(c).FillWidth().Height(22).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, path).Mono().FontSize(11.5).Color(p.fg2).Ellipsis().Shrink(1).MinWidth(0).Hit(ui.ID(c), path).Tooltip(path)
		if file.missing {
			w.tag(c.Part("missing"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.fileMissing"), tagFaint)
		}
		if w.model.opts.Reveal == nil || !file.exists {
			return
		}
		label := i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.revealFile")
		if w.iconButton(c.Part("reveal"), icons.FolderOpen, label, false) {
			full := file.path
			c.After(func() { w.model.revealAgentFile(full) })
		}
	})
}

// agentManageRow is an agent's row in the mode that hides and orders several agents at once: a box
// to tick, the icon, the name, a tag when the agent is hidden, where it comes from, and the buttons
// that move it up or down among the shown agents. A click on the box or the name ticks it.
func (w *window) agentManageRow(c ui.C, agent Agent, list []Agent) {
	m := w.model
	p := &w.pal
	hidden := m.agentsUI.arranged.hidden[agent.Key]
	name := w.agentTitle(agent)
	on := m.agentsUI.selected[agent.Key]
	ui.Row(c).FillWidth().Height(agentManageRowHeight).Shrink(0).PadSides(0, 10, 0, 0).Gap(4).Items(ui.Center).Children(func() {
		row := ui.CheckboxBase(c.Part("tick"), &on, i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.select", map[string]string{"name": name})).
			Basis(0).Grow(1).Shrink(1).MinWidth(0).Height(agentManageRowHeight).PadX(14).Gap(12).Items(ui.Center).
			Hover(ui.Look{}.Background(p.card2)).Focus(w.focusRing())
		row.Children(func() {
			box := ui.Row(c.Part("box")).Size(16, 16).Shrink(0).Radius(4).Items(ui.Center).Justify(ui.Center)
			if on {
				box = box.Background(p.accent)
			} else {
				box = box.Background(p.card).Border(1, p.line)
			}
			box.Children(func() {
				if on {
					ui.Icon(c, icons.Check).Size(12, 12).Color(p.accentFg)
				}
			})
			ink := p.fg
			if hidden {
				ink = p.muted
			}
			ui.Row(c.Part("tile")).Size(28, 28).Shrink(0).Items(ui.Center).Justify(ui.Center).Children(func() {
				w.agentIcon(c, agent.Key, 22)
			})
			ui.Text(c, name).FontSize(14).Weight(gfx.WeightMedium).Color(ink).Ellipsis().Shrink(1).MinWidth(0)
			if hidden {
				w.tag(c.Part("hidden"), i18n.Shared(w.lang, "desktop.aiWindow.agents.hidden"), tagFaint)
			}
			origin := agent.PluginID
			if agent.Tool != "" {
				origin = agent.Tool + " · " + agent.PluginID
			}
			ui.Text(c, origin).Mono().FontSize(11.5).Color(p.muted).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		})
		if row.Changed() {
			key, ticked := agent.Key, on
			c.After(func() { m.tickAgent(key, ticked) })
		}
		key := agent.Key
		if w.iconButton(c.Part("up"), icons.ArrowUp, i18n.Shared(w.lang, "desktop.aiWindow.agents.menu.moveUp"), !m.agentsUI.arranged.canMove(list, key, -1)) {
			c.After(func() { m.moveAgent(key, -1) })
		}
		if w.iconButton(c.Part("down"), icons.ArrowDown, i18n.Shared(w.lang, "desktop.aiWindow.agents.menu.moveDown"), !m.agentsUI.arranged.canMove(list, key, +1)) {
			c.After(func() { m.moveAgent(key, +1) })
		}
	})
}

// hiddenAgents are the hidden agents, as rows at the foot of the list when the fold under it is open;
// each has a button that shows it in the list again. When every agent is hidden they are all the list
// shows, and the fold is open.
func (w *window) hiddenAgents(c ui.C, hidden []Agent, only bool) {
	if len(hidden) == 0 || !(only || w.model.agentsUI.unrolled) {
		return
	}
	ui.Column(c).FillWidth().Children(func() {
		for i, agent := range hidden {
			if i > 0 || !only {
				w.rule(c.KeyInt(i))
			}
			w.hiddenRow(c.Key(agent.Key), agent)
		}
	})
}

// hiddenToggle is the fold of the hidden agents in the middle of the card's foot: how many there
// are, and an arrow that points down while they are folded.
func (w *window) hiddenToggle(c ui.C, count int) {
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
	toggle := ui.ButtonBase(c, label).Height(26).PadX(8).Gap(5).Radius(6).Shrink(0).Items(ui.Center).
		Hover(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
	toggle.Children(func() {
		ui.Text(c, label).FontSize(12).Color(p.muted)
		ui.Icon(c, chevron).Size(12, 12).Color(p.faint).Shrink(0)
	})
	if toggle.Clicked() {
		c.After(func() { u.unrolled = !u.unrolled })
	}
}

// hiddenRow is a hidden agent in the unrolled list: its icon and name, where it comes from, and the
// button that shows it in the list again.
func (w *window) hiddenRow(c ui.C, agent Agent) {
	p := &w.pal
	ui.Row(c).FillWidth().Height(agentManageRowHeight).Shrink(0).PadSides(0, 12, 0, 14).Gap(12).Items(ui.Center).Children(func() {
		ui.Row(c.Part("tile")).Size(28, 28).Shrink(0).Items(ui.Center).Justify(ui.Center).Children(func() {
			w.agentIcon(c, agent.Key, 22)
		})
		ui.Text(c, w.agentTitle(agent)).FontSize(14).Weight(gfx.WeightMedium).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
		origin := agent.PluginID
		if agent.Tool != "" {
			origin = agent.Tool + " · " + agent.PluginID
		}
		ui.Text(c, origin).Mono().FontSize(11.5).Color(p.muted).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		if w.textButton(c.Part("show"), i18n.Shared(w.lang, "desktop.aiWindow.agents.manageShow"), icons.Eye, buttonSoft, false) {
			key := agent.Key
			c.After(func() { w.model.hideAgents([]string{key}, false) })
		}
	})
}
