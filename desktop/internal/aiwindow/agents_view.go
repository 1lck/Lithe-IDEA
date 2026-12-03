package aiwindow

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The metrics of the Agents page's rows.
const (
	// agentRowHeight is the least height of an agent's row, which the skeleton stands in for: two
	// lines of text, or a name over a field of 25.
	agentRowHeight = 56
	// agentNameMin is the least width the icon and name of a row keep in a narrow window: the fields
	// shrink to their least width before the name does, so that a row with five fields still shows
	// which agent it is.
	agentNameMin = 120
	// agentUpdateWidth is the width of the column that holds the button updating the CLI.
	agentUpdateWidth = 108
	// agentManageRowHeight is the height of a row in the mode that hides and orders several agents at
	// once.
	agentManageRowHeight = 46
	// agentFooterHeight is the height of the line at the card's foot.
	agentFooterHeight = 38
)

// agentsPage lists the agents of the catalog, in the order the user left them, in one card of narrow
// rows: the icon, the name and, under it, whether the agent may run with the CLI version its plugin
// reports, then the button that opens the details, the fields that change the model, the provider
// and the profile, and the button that updates the CLI. A click on a row opens its details, a right
// click its menu. Agents the user hid are folded under the list, and a mode at the card's foot hides
// or orders several at once.
func (w *window) agentsPage(c ui.C) {
	m := w.model
	s := &m.agentsPage
	u := &m.agentsUI
	w.intro(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.intro"))
	if s.err != "" {
		w.errorBanner(c.Part("error"), s.err, func() { m.loadAgentsPage(true) })
	}
	if p := &m.providers; p.notice != "" {
		// A change of a field, or a restore, that Core refused.
		w.noticeBanner(c.Part("notice"), p.notice, func() { p.notice = "" })
	}
	list := m.agents()
	if len(list) == 0 {
		w.agentsGuide(c.Part("empty"))
		return
	}
	if !s.answered && s.loading {
		w.skeleton(c, len(list), agentRowHeight)
		return
	}
	shown, hidden := m.arrangedAgents()
	listed := shown
	if u.managing {
		// The mode lists every agent, the hidden ones where the user left them.
		listed = u.arranged.arranged(list)
	}
	only := !u.managing && len(shown) == 0
	if only {
		w.empty(c.Part("allHidden"), i18n.Shared(w.lang, "desktop.aiWindow.agents.allHidden"),
			i18n.Shared(w.lang, "desktop.aiWindow.agents.allHiddenText"), nil)
	}
	if u.managing {
		ui.Wrap(c.Part("hint"), i18n.Shared(w.lang, "desktop.aiWindow.agents.manageHint")).FontSize(11.5).Color(w.pal.muted).
			LineHeight(17).FillWidth().PadSides(0, 2, 2, 2)
	}
	stats := map[string]agents.Summary{}
	for _, summary := range s.summaries {
		stats[summary.Key.Agent] = summary
	}
	cols := m.agentColumns(listed)
	w.card(c.Part("list")).Children(func() {
		for i, agent := range listed {
			if i > 0 {
				w.rule(c.KeyInt(i))
			}
			if u.managing {
				w.agentManageRow(c.Key(agent.Key), agent, list)
				continue
			}
			summary, used := stats[agent.Key]
			w.agentRow(c.Key(agent.Key), agent, cols, summary, used)
		}
		if !u.managing {
			w.hiddenAgents(c.Part("hidden"), hidden, only)
		}
		w.rule(c.Part("footer-rule"))
		w.agentsFooter(c.Part("footer"), list, hidden, only)
	})
}

// agentsGuide is what the page shows when the catalog has no agent: agents come from plugins, and
// a button opens the plugin marketplace.
func (w *window) agentsGuide(c ui.C) {
	var action func()
	if w.model.opts.OpenMarketplace != nil {
		action = func() {
			if w.textButton(c.Part("marketplace"), i18n.Shared(w.lang, "desktop.agents.openMarketplace"), icons.ExternalLink, buttonPrimary, false) {
				c.After(w.model.openMarketplace)
			}
		}
	}
	w.empty(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.empty"), i18n.Shared(w.lang, "desktop.aiWindow.agents.emptyText"), action)
}

// agentsFooter is the line at the card's foot. Outside the mode it has the fold of the hidden agents
// in the middle, when there are any, and the button that turns the mode on at its end. In the mode it
// has the buttons that act on the ticked agents.
func (w *window) agentsFooter(c ui.C, list, hidden []Agent, only bool) {
	m := w.model
	u := &m.agentsUI
	ui.Row(c).FillWidth().Height(agentFooterHeight).Shrink(0).PadX(10).Gap(8).Items(ui.Center).Children(func() {
		if u.managing {
			w.agentsTools(c.Part("tools"), list)
			return
		}
		ui.Row(c.Part("lead")).Basis(0).Grow(1).Shrink(1)
		if len(hidden) > 0 && !only {
			w.hiddenToggle(c.Part("toggle"), len(hidden))
		}
		ui.Row(c.Part("trail")).Basis(0).Grow(1).Shrink(1).Justify(ui.End).Children(func() {
			if w.textButton(c.Part("manage"), i18n.Shared(w.lang, "desktop.aiWindow.agents.manage"), icons.ListChecks, buttonGhost, false) {
				c.After(func() { m.manageAgents(true) })
			}
		})
	})
}

// agentsTools are the buttons of the mode that hides and orders several agents at once: how many are
// ticked, the one that ticks them all, the ones that hide and show the ticked ones, and the one that
// ends the mode.
func (w *window) agentsTools(c ui.C, list []Agent) {
	m := w.model
	u := &m.agentsUI
	ticked := m.tickedAgents()
	canHide, canShow := false, false
	for _, key := range ticked {
		if u.arranged.hidden[key] {
			canShow = true
		} else {
			canHide = true
		}
	}
	ui.Text(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.manageSelected", map[string]string{"count": strconv.Itoa(len(ticked))})).
		FontSize(11.5).Color(w.pal.muted).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
	all := len(ticked) < len(list)
	label := i18n.Shared(w.lang, "desktop.aiWindow.agents.manageSelectAll")
	if w.textButton(c.Part("all"), label, gfx.Icon{}, buttonGhost, !all) {
		c.After(func() { m.tickAll(true) })
	}
	if w.textButton(c.Part("hide"), i18n.Shared(w.lang, "desktop.aiWindow.agents.manageHide"), icons.EyeOff, buttonAction, !canHide) {
		c.After(func() { m.hideAgents(ticked, true) })
	}
	if w.textButton(c.Part("show"), i18n.Shared(w.lang, "desktop.aiWindow.agents.manageShow"), icons.Eye, buttonAction, !canShow) {
		c.After(func() { m.hideAgents(ticked, false) })
	}
	if w.textButton(c.Part("done"), i18n.Shared(w.lang, "desktop.aiWindow.agents.manageDone"), gfx.Icon{}, buttonPrimary, false) {
		c.After(func() { m.manageAgents(false) })
	}
}

// agentTitle is the name an agent's row shows: its plugin's, else the agent's ID.
func (w *window) agentTitle(agent Agent) string {
	if agent.Name != "" {
		return agent.Name
	}
	return w.agentName(agent.Key)
}

// agentRow is one agent of the Agents page, about two lines high. Its left part is one button that
// opens the details: the icon, the name, and under it whether the agent may run and the CLI version.
// Beside it are the button that opens the details too, the fields that set the model, the provider
// and the profile, and the button that updates the CLI; each starts at the same place in every row.
// The details come under the row.
func (w *window) agentRow(c ui.C, agent Agent, cols agentColumns, summary agents.Summary, used bool) {
	m := w.model
	u := &m.agentsUI
	owner, reported := m.providers.providersAgent(agent.Key)
	actions := m.agentActions(agent)
	name := w.agentTitle(agent)
	opened := u.detail == agent.Key
	ui.Column(c).FillWidth().Children(func() {
		rowC := c.Part("row")
		row := hoverRow(rowC, ui.Row(rowC).FillWidth().MinHeight(agentRowHeight).Shrink(0).PadSides(7, 12, 7, 10).Gap(8).Items(ui.Center))
		row.Children(func() {
			open := ui.ButtonBase(c.Part("open"), i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.open", map[string]string{"name": name})).
				Basis(0).Grow(1).Shrink(1).MinWidth(agentNameMin).Height(agentRowHeight - 14).PadX(6).Gap(12).Items(ui.Center).Radius(8).
				Hover(ui.Look{}.Background(w.pal.card2)).Focus(w.focusRing())
			open.Children(func() { w.agentSummary(c, agent, name, owner, reported) })
			if open.Clicked() {
				key := agent.Key
				c.After(func() { m.toggleAgentDetail(key) })
			}
			// The button takes the pointer over most of the row, so it carries the menu too.
			w.agentMenu(c.Part("menu-open"), open, agent, actions)
			w.agentDetailsButton(c.Part("details"), agent, opened)
			w.agentFields(c.Part("fields"), agent, owner, reported, cols)
			if cols.update {
				w.agentUpdate(c.Part("update"), agent, actions)
			}
		})
		w.agentMenu(c.Part("menu"), row, agent, actions)
		if opened {
			w.agentDetail(c.Part("detail"), agent, owner, reported, actions, summary, used)
		}
	})
}

// agentSummary is the part of a row that opens its details: the icon and, beside it, the name over
// the line that says whether the agent may run.
func (w *window) agentSummary(c ui.C, agent Agent, name string, owner agents.ProvidersAgent, reported bool) {
	p := &w.pal
	ui.Row(c.Part("icon")).Size(28, 28).Shrink(0).Items(ui.Center).Justify(ui.Center).Children(func() {
		w.agentIcon(c, agent.Key, 22)
	})
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
		ui.Text(c, name).FontSize(14).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().FillWidth()
		w.agentStatus(c.Part("status"), agent, owner, reported)
	})
}

// agentStatus is the line under an agent's name: a dot and whether it may run, then the one thing
// worth knowing at a glance. That is that its configuration cannot be read, or that it was not
// allowed to be, else the CLI version its plugin reports. The model has its own field beside.
func (w *window) agentStatus(c ui.C, agent Agent, owner agents.ProvidersAgent, reported bool) {
	p := &w.pal
	dot, state := p.green, i18n.Shared(w.lang, "desktop.aiWindow.agents.mayRun")
	if !agent.MayRun {
		dot, state = p.amber, i18n.Shared(w.lang, "desktop.aiWindow.agents.mayNotRun")
	}
	text, tone := state, p.muted
	if info, warn := w.agentFact(owner, reported); info != "" {
		text = state + " · " + info
		if warn {
			tone = p.amber
		}
	}
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		ui.Row(c.Part("dot")).Size(6, 6).Shrink(0).Radius(3).Background(dot)
		ui.Text(c, text).FontSize(11.5).Color(tone).Ellipsis().Grow(1).Shrink(1).MinWidth(0).Hit(ui.ID(c), text).Tooltip(text)
	})
}

// agentFact is what the line under an agent's name says after whether it may run, and whether it is
// a warning.
func (w *window) agentFact(owner agents.ProvidersAgent, reported bool) (string, bool) {
	switch {
	case !reported:
		return "", false
	case owner.ReadError != "":
		return i18n.Shared(w.lang, "desktop.aiWindow.agents.unread"), true
	case !owner.MayConfigure:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.notGranted"), false
	case owner.CLIVersion != "":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.cli", map[string]string{"value": owner.CLIVersion}), false
	}
	return "", false
}

// agentDetailsButton is the words "Details" with an arrow at the row's end. It opens the details
// under the row, or closes them, as a click on the row does.
func (w *window) agentDetailsButton(c ui.C, agent Agent, opened bool) {
	p := &w.pal
	label := i18n.Shared(w.lang, "desktop.aiWindow.agents.details")
	chevron := icons.ChevronRight
	if opened {
		chevron = icons.ChevronDown
	}
	button := ui.ButtonBase(c, label).Height(26).PadX(7).Gap(3).Radius(6).Shrink(0).Items(ui.Center).
		Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover)).Focus(w.focusRing())
	button.Children(func() {
		ui.Text(c, label).FontSize(12).Color(p.muted)
		ui.Icon(c, chevron).Size(12, 12).Color(p.faint).Shrink(0)
	})
	if button.Clicked() {
		key := agent.Key
		c.After(func() { w.model.toggleAgentDetail(key) })
	}
}

// agentUpdate is the column at a row's end that holds the button that updates the agent's CLI. The
// column keeps its width in a row whose agent has no such button, so the rows stay in line.
func (w *window) agentUpdate(c ui.C, agent Agent, actions agentActions) {
	ui.Row(c).Width(agentUpdateWidth).Shrink(0).Justify(ui.End).Items(ui.Center).Children(func() {
		if actions.update == actionAbsent {
			return
		}
		if w.textButton(c.Part("button"), i18n.Shared(w.lang, "desktop.aiWindow.agents.updateCli"), icons.Download, buttonAction, actions.update == actionDisabled) {
			key := agent.Key
			c.After(func() { w.model.updateAgentCLI(key) })
		}
	})
}

// agentTags are the states of an agent its plugin declares and the user granted: whether it may
// run, the forms it runs in, and whether it may read sessions. A tag that does not fit is cut.
func (w *window) agentTags(c ui.C, agent Agent) {
	ui.Row(c).FillWidth().Gap(5).Items(ui.Center).Clip().Children(func() {
		if agent.MayRun {
			w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.mayRun"), tagGreen)
		} else {
			w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.mayNotRun"), tagWarn)
		}
		for i, form := range agent.Forms {
			// A form the window has no words for shows no tag.
			switch form {
			case "conversation":
				w.tag(c.KeyInt(i), i18n.Shared(w.lang, "desktop.aiWindow.agents.form.conversation"), tagPlain)
			case "terminal":
				w.tag(c.KeyInt(i), i18n.Shared(w.lang, "desktop.aiWindow.agents.form.terminal"), tagPlain)
			}
		}
		if agent.MayReadSessions {
			w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.readsSessions"), tagPlain)
		}
	})
}

// libraryCounts counts the library's servers, skills and hooks the agent of key holds as they
// are in the library.
func libraryCounts(view agents.LibraryView, key string) (servers, skills, hooks int) {
	for _, states := range view.States.MCPServers {
		if states[key] == agents.ItemOn {
			servers++
		}
	}
	for _, skill := range view.Skills {
		if skill.Agents[key] == agents.ItemOn {
			skills++
		}
	}
	for _, states := range view.States.Hooks {
		if states[key] == agents.ItemOn {
			hooks++
		}
	}
	return servers, skills, hooks
}
