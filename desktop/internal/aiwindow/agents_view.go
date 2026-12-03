package aiwindow

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// agentRowHeight is the least height of an agent's row on the Agents page.
const agentRowHeight = 76

// agentsPage lists the agents of the catalog: what their plugins declare, what the user granted,
// how many of the library's items each holds and where its files are, and its requests of the
// last 30 days, with the CLI version, model, provider and account its plugin reports.
func (w *window) agentsPage(c ui.C) {
	m := w.model
	s := &m.agentsPage
	w.intro(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.intro"))
	if s.err != "" {
		w.errorBanner(c.Part("error"), s.err, func() { m.loadAgentsPage(true) })
	}
	if p := &m.providers; p.notice != "" {
		// A restore started here that Core refused.
		w.noticeBanner(c.Part("notice"), p.notice, func() { p.notice = "" })
	}
	list := m.agents()
	if len(list) == 0 {
		w.empty(c.Part("empty"), i18n.Shared(w.lang, "desktop.aiWindow.agents.empty"),
			i18n.Shared(w.lang, "desktop.aiWindow.agents.emptyText"), nil)
		return
	}
	if !s.answered && s.loading {
		w.skeleton(c, len(list), agentRowHeight)
		return
	}
	stats := map[string]agents.Summary{}
	for _, summary := range s.summaries {
		stats[summary.Key.Agent] = summary
	}
	w.sectionHead(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.installed"),
		i18n.Shared(w.lang, "desktop.aiWindow.agents.period"), nil)
	w.card(c.Part("list")).Children(func() {
		for i, agent := range list {
			if i > 0 {
				w.rule(c.KeyInt(i))
			}
			summary, used := stats[agent.Key]
			w.agentRow(c.Key(agent.Key), agent, summary, used)
		}
	})
}

// agentRow is one agent of the Agents page.
func (w *window) agentRow(c ui.C, agent Agent, summary agents.Summary, used bool) {
	p := &w.pal
	ui.Row(c).FillWidth().MinHeight(agentRowHeight).PadSides(14, 16, 14, 16).Gap(12).Items(ui.Start).Children(func() {
		ui.Row(c).Size(40, 40).Shrink(0).Radius(10).Background(p.pill).Items(ui.Center).Justify(ui.Center).Children(func() {
			w.agentIcon(c, agent.Key, 22)
		})
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(5).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				name := agent.Name
				if name == "" {
					name = w.agentName(agent.Key)
				}
				ui.Text(c, name).FontSize(14).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
				w.agentTags(c, agent)
			})
			origin := agent.PluginID
			if agent.Tool != "" {
				origin = agent.Tool + " · " + agent.PluginID
			}
			ui.Text(c, origin).Mono().FontSize(11.5).Color(p.muted).Ellipsis().FillWidth()
			w.agentRuntime(c.Part("runtime"), agent.Key)
			// Core keeps a backup for any agent whose files Lithe changed, with or without providers,
			// and whether or not its files read now: a restore is what puts a broken file back.
			w.backupLine(c.Part("backup"), agent.Key, w.model.backupOf(agent.Key), 0)
			w.agentConfiguration(c, agent.Key)
		})
		ui.Column(c).Shrink(0).Gap(4).Items(ui.End).Children(func() {
			if !used || summary.Calls == 0 {
				ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.neverUsed")).FontSize(12).Color(p.faint)
				return
			}
			ui.Text(c, w.requestsText(summary.Calls)).FontSize(13).
				Weight(gfx.WeightSemibold).Color(p.fg)
			ui.Text(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.lastUsed",
				map[string]string{"time": w.relativeTime(summary.LastStartedAt)})).FontSize(11.5).Color(p.muted)
		})
	})
}

// agentTags are the states of an agent its plugin declares and the user granted.
func (w *window) agentTags(c ui.C, agent Agent) {
	ui.Row(c).Shrink(0).Gap(5).Items(ui.Center).Children(func() {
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
		if agent.Updatable {
			w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.updatable"), tagPlain)
		}
	})
}

// agentRuntime is the line that says which CLI version, model, provider and account the agent of
// key uses, of the parts its plugin reports; it shows nothing when it reports none.
func (w *window) agentRuntime(c ui.C, key string) {
	agent, ok := w.model.providers.providersAgent(key)
	if !ok || agent.ReadError != "" {
		return
	}
	var parts []string
	if agent.CLIVersion != "" {
		parts = append(parts, i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.cli", map[string]string{"value": agent.CLIVersion}))
	}
	if agent.Model != nil && agent.Model.ID != "" {
		parts = append(parts, i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.model", map[string]string{"value": agent.Model.ID}))
	}
	if agent.Provider != nil {
		if name := providerName(*agent.Provider); name != "" {
			parts = append(parts, i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.provider", map[string]string{"value": name}))
		}
	}
	if agent.Account != nil && agent.Account.Label != "" {
		parts = append(parts, i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.account", map[string]string{"value": agent.Account.Label}))
	}
	if len(parts) == 0 {
		return
	}
	text := strings.Join(parts, " · ")
	ui.Text(c, text).FontSize(12).Color(w.pal.fg2).Ellipsis().FillWidth().Hit(ui.ID(c), text).Tooltip(text)
}

// agentConfiguration is the line that says how many of the library's items the agent of key
// holds, and where its files are, from the library Core read.
func (w *window) agentConfiguration(c ui.C, key string) {
	p := &w.pal
	l := &w.model.library
	if !l.answered {
		return
	}
	var agent *agents.LibraryAgent
	for i := range l.view.Agents {
		if l.view.Agents[i].Agent == key {
			agent = &l.view.Agents[i]
		}
	}
	text, tone := "", p.muted
	switch {
	case agent == nil:
		return
	case !agent.MayConfigure:
		text, tone = i18n.Shared(w.lang, "desktop.aiWindow.agents.notConfigurable"), p.faint
	case agent.ReadError != "":
		text, tone = i18n.Shared(w.lang, "desktop.aiWindow.agents.unread"), p.amber
	default:
		servers, skills, hooks := libraryCounts(l.view, key)
		text = i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.inLibrary", map[string]string{
			"servers": strconv.Itoa(servers), "skills": strconv.Itoa(skills), "hooks": strconv.Itoa(hooks),
		})
	}
	ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(12).Color(tone).Shrink(0)
		if agent.MayConfigure {
			if path := agentPath(*agent); path != "" {
				path = w.homePath(path)
				ui.Text(c, path).Mono().FontSize(11).Color(p.faint).Ellipsis().Shrink(1).MinWidth(0).
					Hit(ui.ID(c), path).Tooltip(path)
			}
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

// agentPath is a file of the agent's own configuration: its instruction file, else its skills
// directory; empty when Core named neither.
func agentPath(agent agents.LibraryAgent) string {
	if agent.Instructions != nil && agent.Instructions.Path != "" {
		return agent.Instructions.Path
	}
	if agent.Skills != nil {
		return agent.Skills.Path
	}
	return ""
}
