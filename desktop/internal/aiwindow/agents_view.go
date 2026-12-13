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
func (w *window) agentsPage() {
	m := w.model
	s := &m.agentsPage
	u := &m.agentsUI
	w.intro(i18n.Shared(w.lang, "desktop.aiWindow.agents.intro"))
	if s.err != "" {
		ui.Part("error")
		w.errorBanner(s.err, func() { m.loadAgentsPage(true) })
	}
	if p := &m.providers; p.notice != "" {
		// A change of a field, or a restore, that Core refused.
		ui.Part("notice")
		w.noticeBanner(p.notice, func() { p.notice = "" })
	}
	list := m.agents()
	if len(list) == 0 {
		ui.Part("empty")
		w.agentsGuide()
		return
	}
	if !s.answered && s.loading {
		w.skeleton(len(list), agentRowHeight)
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
		ui.Part("allHidden")
		w.empty(i18n.Shared(w.lang, "desktop.aiWindow.agents.allHidden"),
			i18n.Shared(w.lang, "desktop.aiWindow.agents.allHiddenText"), nil)
	}
	if u.managing {
		ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.agents.manageHint")).FontSize(11.5).Color(w.pal.muted).
			LineHeight(17).FillWidth().PadSides(0, 2, 2, 2)
	}
	stats := map[string]agents.Summary{}
	for _, summary := range s.summaries {
		stats[summary.Key.Agent] = summary
	}
	// A page too narrow for every field moves the profile, the speed and the effort into the details.
	cols := m.agentColumns(listed).fit(w.pageWidth())
	if !u.managing && m.cliToolbarShown(shown) {
		ui.Part("versions")
		w.cliToolbar()
	}
	ui.Part("list")
	w.card().Children(func() {
		for i, agent := range listed {
			if i > 0 {
				ui.KeyInt(i)
				w.rule()
			}
			if u.managing {
				ui.Key(agent.Key)
				w.agentManageRow(agent, list)
				continue
			}
			summary, used := stats[agent.Key]
			ui.Key(agent.Key)
			w.agentRow(agent, cols, summary, used)
		}
		if !u.managing {
			ui.Part("hidden")
			w.hiddenAgents(hidden, only)
		}
		ui.Part("footer-rule")
		w.rule()
		ui.Part("footer")
		w.agentsFooter(list, hidden, only)
	})
	if !u.managing {
		ui.Part("plans")
		w.plansSection()
	}
}

// agentsGuide is what the page shows when the catalog has no agent: agents come from plugins, and
// a button opens the plugin marketplace.
func (w *window) agentsGuide() {
	var action func()
	if w.model.opts.OpenMarketplace != nil {
		action = func() {
			ui.Part("marketplace")
			if w.textButton(i18n.Shared(w.lang, "desktop.agents.openMarketplace"), icons.ExternalLink, buttonPrimary, false) {
				ui.After(w.model.openMarketplace)
			}
		}
	}
	w.empty(i18n.Shared(w.lang, "desktop.aiWindow.agents.empty"), i18n.Shared(w.lang, "desktop.aiWindow.agents.emptyText"), action)
}

// agentsFooter is the line at the card's foot. Outside the mode it has the fold of the hidden agents
// in the middle, when there are any, and the button that turns the mode on at its end. In the mode it
// has the buttons that act on the ticked agents.
func (w *window) agentsFooter(list, hidden []Agent, only bool) {
	m := w.model
	u := &m.agentsUI
	ui.Row().FillWidth().Height(agentFooterHeight).Shrink(0).PadX(10).Gap(8).Items(ui.Center).Children(func() {
		if u.managing {
			ui.Part("tools")
			w.agentsTools(list)
			return
		}
		ui.Part("lead")
		ui.Row().Basis(0).Grow(1).Shrink(1)
		if len(hidden) > 0 && !only {
			ui.Part("toggle")
			w.hiddenToggle(len(hidden))
		}
		ui.Part("trail")
		ui.Row().Basis(0).Grow(1).Shrink(1).Justify(ui.End).Children(func() {
			ui.Part("manage")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.agents.manage"), icons.ListChecks, buttonGhost, false) {
				ui.After(func() { m.manageAgents(true) })
			}
		})
	})
}

// agentsTools are the buttons of the mode that hides and orders several agents at once: how many are
// ticked, the one that ticks them all, the ones that hide and show the ticked ones, and the one that
// ends the mode.
func (w *window) agentsTools(list []Agent) {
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
	ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.manageSelected", map[string]string{"count": strconv.Itoa(len(ticked))})).
		FontSize(11.5).Color(w.pal.muted).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
	all := len(ticked) < len(list)
	label := i18n.Shared(w.lang, "desktop.aiWindow.agents.manageSelectAll")
	ui.Part("all")
	if w.textButton(label, gfx.Icon{}, buttonGhost, !all) {
		ui.After(func() { m.tickAll(true) })
	}
	ui.Part("hide")
	if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.agents.manageHide"), icons.EyeOff, buttonAction, !canHide) {
		ui.After(func() { m.hideAgents(ticked, true) })
	}
	ui.Part("show")
	if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.agents.manageShow"), icons.Eye, buttonAction, !canShow) {
		ui.After(func() { m.hideAgents(ticked, false) })
	}
	ui.Part("done")
	if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.agents.manageDone"), gfx.Icon{}, buttonPrimary, false) {
		ui.After(func() { m.manageAgents(false) })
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
// The details come under the row, and hold the fields a narrow page has no room for in the row.
func (w *window) agentRow(agent Agent, cols agentColumns, summary agents.Summary, used bool) {
	m := w.model
	u := &m.agentsUI
	owner, reported := m.providers.providersAgent(agent.Key)
	actions := m.agentActions(agent)
	name := w.agentTitle(agent)
	opened := u.detail == agent.Key
	ui.Column().FillWidth().Children(func() {
		ui.Part("row")
		row := hoverRow(ui.Row().FillWidth().MinHeight(agentRowHeight).Shrink(0).PadSides(7, 12, 7, 10).Gap(8).Items(ui.Center))
		row.Children(func() {
			ui.Part("open")
			open := ui.ButtonBase(i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.open", map[string]string{"name": name})).
				Basis(0).Grow(1).Shrink(1).MinWidth(agentNameMin).Height(agentRowHeight - 14).PadX(6).Gap(12).Items(ui.Center).Radius(8).
				Hover(ui.Look{}.Background(w.pal.card2)).Focus(w.focusRing())
			open.Children(func() { w.agentSummary(agent, name, owner, reported) })
			if open.Clicked() {
				key := agent.Key
				ui.After(func() { m.toggleAgentDetail(key) })
			}
			// The button takes the pointer over most of the row, so it carries the menu too.
			ui.Part("menu-open")
			w.agentMenu(open, agent, actions)
			ui.Part("details")
			w.agentDetailsButton(agent, opened)
			ui.Part("fields")
			w.agentFields(agent, owner, reported, cols)
			if cols.update || cols.notes {
				ui.Part("update")
				w.agentCLIButton(agent, actions, cols)
			}
		})
		ui.Part("menu")
		w.agentMenu(row, agent, actions)
		if opened {
			ui.Part("detail")
			w.agentDetail(agent, owner, reported, actions, summary, used, cols.folded)
		}
	})
}

// agentSummary is the part of a row that opens its details: the icon and, beside it, the name over
// the line that says whether the agent may run.
func (w *window) agentSummary(agent Agent, name string, owner agents.ProvidersAgent, reported bool) {
	p := &w.pal
	ui.Part("icon")
	ui.Row().Size(28, 28).Shrink(0).Items(ui.Center).Justify(ui.Center).Children(func() {
		w.agentIcon(agent.Key, 22)
	})
	ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
		ui.Text(name).FontSize(14).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().FillWidth()
		ui.Part("status")
		w.agentStatus(agent, owner, reported)
	})
}

// agentStatus is the line under an agent's name: a dot and whether it may run, then what is worth
// knowing at a glance: that its configuration cannot be read, or that it was not allowed to be, and
// its CLI, with the newest version when Core compared them. The model has its own field beside.
func (w *window) agentStatus(agent Agent, owner agents.ProvidersAgent, reported bool) {
	p := &w.pal
	dot, state := p.green, i18n.Shared(w.lang, "desktop.aiWindow.agents.mayRun")
	if !agent.MayRun {
		dot, state = p.amber, i18n.Shared(w.lang, "desktop.aiWindow.agents.mayNotRun")
	}
	text, tone := state, p.muted
	if info, loud := joinFacts(w.agentFacts(agent, owner, reported)); info != "" {
		text = state + " · " + info
		switch loud {
		case factWarn:
			tone = p.amber
		case factNews:
			tone = p.accent
		}
	}
	ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
		ui.Part("dot")
		ui.Row().Size(6, 6).Shrink(0).Radius(3).Background(dot)
		ui.Text(text).FontSize(11.5).Color(tone).Ellipsis().Grow(1).Shrink(1).MinWidth(0).Hit(ui.ID(), text).Tooltip(text)
	})
}

// agentFacts are what the line under an agent's name says after whether it may run: that its
// configuration cannot be read or was not allowed to be, then what is known of its CLI.
func (w *window) agentFacts(agent Agent, owner agents.ProvidersAgent, reported bool) []cliFact {
	var facts []cliFact
	switch {
	case reported && owner.ReadError != "":
		facts = append(facts, cliFact{i18n.Shared(w.lang, "desktop.aiWindow.agents.unread"), factWarn})
	case reported && !owner.MayConfigure:
		facts = append(facts, cliFact{i18n.Shared(w.lang, "desktop.aiWindow.providers.notGranted"), factPlain})
	}
	return append(facts, w.cliFacts(agent)...)
}

// agentDetailsButton is the words "Details" with an arrow at the row's end. It opens the details
// under the row, or closes them, as a click on the row does.
func (w *window) agentDetailsButton(agent Agent, opened bool) {
	p := &w.pal
	label := i18n.Shared(w.lang, "desktop.aiWindow.agents.details")
	chevron := icons.ChevronRight
	if opened {
		chevron = icons.ChevronDown
	}
	button := ui.ButtonBase(label).Height(26).PadX(7).Gap(3).Radius(6).Shrink(0).Items(ui.Center).
		Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover)).Focus(w.focusRing())
	button.Children(func() {
		ui.Text(label).FontSize(12).Color(p.muted)
		ui.Icon(chevron).Size(12, 12).Color(p.faint).Shrink(0)
	})
	if button.Clicked() {
		key := agent.Key
		ui.After(func() { w.model.toggleAgentDetail(key) })
	}
}

// agentTags are the states of an agent its plugin declares and the user granted: whether it may
// run, the forms it runs in, and whether it may read sessions. A tag that does not fit is cut.
func (w *window) agentTags(agent Agent) {
	ui.Row().FillWidth().Gap(5).Items(ui.Center).Clip().Children(func() {
		if agent.MayRun {
			w.tag(i18n.Shared(w.lang, "desktop.aiWindow.agents.mayRun"), tagGreen)
		} else {
			w.tag(i18n.Shared(w.lang, "desktop.aiWindow.agents.mayNotRun"), tagWarn)
		}
		for i, form := range agent.Forms {
			// A form the window has no words for shows no tag.
			switch form {
			case "conversation":
				ui.KeyInt(i)
				w.tag(i18n.Shared(w.lang, "desktop.aiWindow.agents.form.conversation"), tagPlain)
			case "terminal":
				ui.KeyInt(i)
				w.tag(i18n.Shared(w.lang, "desktop.aiWindow.agents.form.terminal"), tagPlain)
			}
		}
		if agent.MayReadSessions {
			w.tag(i18n.Shared(w.lang, "desktop.aiWindow.agents.readsSessions"), tagPlain)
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
