package aiwindow

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// sessionRowHeight is the height of a folder's and a session's row.
	sessionRowHeight = 44
	// sessionIndent is how far a session's row sits in from its folder's.
	sessionIndent = 32
	// searchWidth is the width of the search field.
	searchWidth = 220
	// sessionTokensWidth is the width of the column of a session's tokens, wide enough for the
	// line of what they are made of in either language.
	sessionTokensWidth = 210
	// sessionCostWidth is the width of the column of a session's cost.
	sessionCostWidth = 60
)

// sessionsPage is the Sessions page: the agents to show and the search over the folders the
// sessions ran in, or over the sessions a search found.
func (w *window) sessionsPage(c ui.C) {
	s := &w.model.sessions
	w.sessionsHead(c)
	w.model.typedQuery()
	if s.searched != "" {
		w.foundSessions(c)
		return
	}
	if s.err != "" {
		w.errorBanner(c.Part("error"), s.err, w.model.reloadSessions)
	}
	switch {
	case !s.answered && s.loading:
		w.skeleton(c, 4, sessionRowHeight)
	case s.answered && len(s.folders) == 0:
		w.empty(c, i18n.Shared(w.lang, "desktop.aiWindow.sessions.emptyTitle"),
			i18n.Shared(w.lang, "desktop.aiWindow.sessions.emptyText"), nil)
	case len(s.folders) > 0:
		w.card(c).Children(func() {
			for i, folder := range s.folders {
				ui.Column(c.Key(folder.cwd)).FillWidth().Children(func() {
					if i > 0 {
						w.rule(c)
					}
					w.folder(c, folder, true)
				})
			}
		})
	}
}

// sessionsHead is the row over the list: the agents with their session counts, and the search.
func (w *window) sessionsHead(c ui.C) {
	s := &w.model.sessions
	options := []segment{{label: i18n.Shared(w.lang, "desktop.aiWindow.sessions.all"), count: w.sessionCount("")}}
	keys := []string{""}
	for _, agent := range w.model.agents() {
		options = append(options, segment{label: w.agentName(agent.Key), icon: w.agentGlyph(agent.Key), count: w.sessionCount(agent.Key)})
		keys = append(keys, agent.Key)
	}
	chosen := 0
	for i, key := range keys {
		if key == s.agent {
			chosen = i
		}
	}
	ui.Row(c).FillWidth().Height(34).Shrink(0).Gap(10).Items(ui.Center).Children(func() {
		if len(options) > 2 {
			if picked, changed := w.segmented(c.Part("agents"), options, chosen); changed {
				key := keys[picked]
				c.After(func() { w.model.showAgent(key) })
			}
		}
		ui.Spacer(c)
		w.searchField(c)
	})
}

// sessionCount is the count of an agent's sessions for its segment, "" before it is known.
func (w *window) sessionCount(key string) string {
	n, ok := w.model.sessions.counts[key]
	if !ok {
		return ""
	}
	return compact(n)
}

// agentGlyph is the icon of the agent of key, or the generic agent icon.
func (w *window) agentGlyph(key string) gfx.Icon {
	if agent, ok := w.model.agent(key); ok {
		switch {
		case w.pal.dark && hasIcon(agent.DarkIcon):
			return agent.DarkIcon
		case hasIcon(agent.Icon):
			return agent.Icon
		}
	}
	return icons.Bot
}

// searchField is the field that searches the sessions' messages, with a button that clears it.
func (w *window) searchField(c ui.C) {
	p := &w.pal
	s := &w.model.sessions
	label := i18n.Shared(w.lang, "desktop.aiWindow.sessions.search")
	ui.Row(c).Width(searchWidth).Height(28).Shrink(0).PadX(8).Gap(6).Radius(7).Background(p.card).Border(1, p.line).
		Items(ui.Center).Children(func() {
		ui.Icon(c, icons.Search).Size(13, 13).Color(p.faint).Shrink(0)
		ui.TextFieldBase(c.Part("search"), &s.query, label, label).Grow(1).Shrink(1).MinWidth(0).FontSize(12)
		if s.query != "" && w.iconButton(c.Part("clear"), icons.X, i18n.Shared(w.lang, "desktop.aiWindow.sessions.clearSearch"), false) {
			c.After(w.model.clearSearch)
		}
	})
}

// foundSessions are the sessions a search found, under the folders they ran in.
func (w *window) foundSessions(c ui.C) {
	s := &w.model.sessions
	if s.search.err != "" {
		query := s.searched
		w.errorBanner(c.Part("error"), s.search.err, func() { w.model.searchSessions(query) })
	}
	switch {
	case s.search.loading && !s.search.answered:
		w.skeleton(c, 4, sessionRowHeight)
	case s.search.answered && len(s.found) == 0:
		w.empty(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.sessions.noMatchTitle", map[string]string{"query": s.searched}),
			i18n.Shared(w.lang, "desktop.aiWindow.sessions.noMatchText"), nil)
	case len(s.found) > 0:
		note := i18n.SharedFormat(w.lang, "desktop.aiWindow.sessions.found", map[string]string{"count": strconv.Itoa(len(s.found))})
		if len(s.found) == 1 {
			note = i18n.Shared(w.lang, "desktop.aiWindow.sessions.foundOne")
		}
		w.sectionHead(c, i18n.Shared(w.lang, "desktop.aiWindow.sessions.results"), note, nil)
		w.card(c).Children(func() {
			for i, folder := range foundFolders(s.found) {
				ui.Column(c.Key(folder.cwd)).FillWidth().Children(func() {
					if i > 0 {
						w.rule(c)
					}
					w.folder(c, folder, false)
				})
			}
		})
	}
}

// folder is a folder's row and, when it is open or shows a search's results, its sessions under
// it. With foldable, a click on the row opens or folds it.
func (w *window) folder(c ui.C, folder folderRow, foldable bool) {
	p := &w.pal
	s := &w.model.sessions
	state, open := s.open[folder.cwd]
	if !foldable {
		open = true
	}
	name := w.folderName(folder.cwd)
	if folder.cwd == "" {
		name = i18n.Shared(w.lang, "desktop.aiWindow.sessions.noFolder")
	}
	sessionsLabel := i18n.SharedFormat(w.lang, "desktop.aiWindow.sessions.count", map[string]string{"count": count(folder.count)})
	if folder.count == 1 {
		sessionsLabel = i18n.Shared(w.lang, "desktop.aiWindow.sessions.countOne")
	}
	row := ui.ButtonBase(c.Part("folder"), name).FillWidth().Height(sessionRowHeight).Shrink(0).PadX(12).Gap(10).Items(ui.Center).
		Focus(w.focusRing())
	if foldable {
		row = row.Hover(ui.Look{}.Background(p.card2))
	} else {
		row = row.Disabled(true)
	}
	row.Children(func() {
		chevron := icons.ChevronRight
		if open {
			chevron = icons.ChevronDown
		}
		ui.Icon(c, chevron).Size(13, 13).Color(p.faint).Shrink(0)
		ui.Icon(c, icons.Folder).Size(15, 15).Color(p.muted).Shrink(0)
		ui.Column(c).Width(260).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, name).FontSize(13).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis()
			if folder.cwd != "" {
				ui.Text(c, w.homePath(folder.cwd)).FontSize(11.5).Color(p.faint).Ellipsis()
			}
		})
		latest := folder.latest
		if latest == "" {
			latest = i18n.Shared(w.lang, "desktop.aiWindow.usage.noPrompt")
		}
		ui.Text(c, latest).FontSize(12).Color(p.muted).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		ui.Column(c).Shrink(0).Gap(1).Items(ui.End).Children(func() {
			ui.Text(c, w.relativeTime(folder.updatedAtMs)).FontSize(11.5).Color(p.muted)
			ui.Text(c, sessionsLabel).FontSize(11).Color(p.faint)
		})
	})
	if foldable && row.Clicked() {
		cwd := folder.cwd
		c.After(func() { w.model.toggleFolder(cwd) })
	}
	if !open {
		return
	}
	var sessions []agents.RecordedSession
	if foldable {
		sessions = s.folderSessions(folder.cwd)
	} else {
		for _, session := range s.found {
			if session.Cwd == folder.cwd {
				sessions = append(sessions, session)
			}
		}
	}
	ui.Column(c.Part("sessions")).FillWidth().Children(func() {
		if state != nil && state.err != "" {
			cwd := folder.cwd
			ui.Row(c).FillWidth().PadSides(0, 12, 8, sessionIndent).Children(func() {
				w.errorBanner(c.Part("error"), state.err, func() { w.model.loadFolder(cwd, false) })
			})
		}
		for _, session := range sessions {
			ui.Column(c.Key(session.Agent + "/" + session.SessionID)).FillWidth().Children(func() {
				w.rule(c)
				w.sessionRow(c, session)
			})
		}
		if foldable && state != nil && state.answered && uint64(len(state.sessions)) < state.total {
			cwd := folder.cwd
			ui.Row(c).FillWidth().Height(36).PadLeft(sessionIndent).Items(ui.Center).Children(func() {
				if w.textButton(c.Part("more"), i18n.Shared(w.lang, "desktop.aiWindow.showMore"), icons.ChevronDown, buttonGhost, state.loading) {
					c.After(func() { w.model.loadFolder(cwd, true) })
				}
			})
		}
	})
}

// sessionRow is a session's row under its folder: its title, when it last ran, its model and
// size, the tokens and cost it used, and a button that resumes it in the main window. A click on
// it opens its details.
func (w *window) sessionRow(c ui.C, session agents.RecordedSession) {
	p := &w.pal
	s := &w.model.sessions
	ref := sessionRef{session.Agent, session.SessionID}
	open := s.detail != nil && *s.detail == ref
	title := session.Title
	if title == "" {
		title = i18n.Shared(w.lang, "desktop.aiWindow.usage.noPrompt")
	}
	usage, hasUsage := s.usage[ref]
	ui.Row(c).FillWidth().Height(sessionRowHeight).Shrink(0).PadRight(12).Gap(8).Items(ui.Center).Children(func() {
		row := ui.ButtonBase(c.Part("session"), title).Grow(1).Shrink(1).MinWidth(0).FillHeight().PadSides(0, 8, 0, sessionIndent).
			Gap(10).Items(ui.Center).Radius(7).Hover(ui.Look{}.Background(p.card2)).Focus(w.focusRing())
		row.Children(func() {
			w.agentIcon(c, session.Agent, 14)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				color := p.fg
				if session.Title == "" {
					color = p.faint
				}
				ui.Text(c, title).FontSize(13).Color(color).Ellipsis()
				ui.Text(c, w.sessionLine(session)).FontSize(11.5).Color(p.faint).Ellipsis()
			})
			w.sessionFigures(c, usage, hasUsage)
		})
		if row.Clicked() {
			c.After(func() { w.model.toggleDetail(session) })
		}
		agent, known := w.model.agent(session.Agent)
		if w.model.opts.Resume != nil && known && agent.MayResume {
			if w.textButton(c.Part("resume"), i18n.Shared(w.lang, "desktop.aiWindow.sessions.resume"), icons.ArrowRight, buttonSoft, false) {
				c.After(func() { w.model.resume(session) })
			}
		}
	})
	if open {
		w.sessionDetail(c.Part("detail"), session, usage, hasUsage)
	}
}

// sessionFigures is the right side of a session's row: the tokens it used with what they are made
// of, and the cost of its priced requests in green. Both columns keep their width when a session
// has no figures, or before the sums come, so the rows stay in line.
func (w *window) sessionFigures(c ui.C, usage agents.Summary, known bool) {
	p := &w.pal
	t := sums(usage.Tokens)
	ui.Column(c).Width(sessionTokensWidth).Shrink(0).Gap(2).Items(ui.End).Children(func() {
		if !known || t.total() == 0 {
			return
		}
		ui.Text(c, compact(t.total())).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg)
		ui.Text(c, w.tokensBreakdown(t)).FontSize(10.5).Color(p.muted).Ellipsis().TextEnd()
	})
	ui.Row(c).Width(sessionCostWidth).Shrink(0).Justify(ui.End).Children(func() {
		if cost, ok := sessionCost(usage, known); ok {
			ui.Text(c, cost).FontSize(12).Weight(gfx.WeightMedium).Color(p.green)
		}
	})
}

// sessionCost is the cost of a session's priced requests, false when it made none or has no sums.
func sessionCost(usage agents.Summary, known bool) (string, bool) {
	if !known || usage.Cost == nil || usage.Cost.PricedCalls == 0 {
		return "", false
	}
	return usd(usage.Cost.USD), true
}

// sessionLine is the line under a session's title: when it last ran, the agent, the model, its
// messages and subagents, and the start of its ID.
func (w *window) sessionLine(session agents.RecordedSession) string {
	parts := []string{w.relativeTime(session.UpdatedAtMs), w.agentName(session.Agent)}
	if session.Model != "" {
		parts = append(parts, session.Model)
	}
	if session.MessageCount > 0 {
		parts = append(parts, w.messagesLabel(session.MessageCount))
	}
	if session.SubagentCount > 0 {
		parts = append(parts, w.subagentsLabel(session.SubagentCount))
	}
	parts = append(parts, shortID(session.SessionID))
	line := ""
	for _, part := range parts {
		if part == "" {
			continue
		}
		if line != "" {
			line += " · "
		}
		line += part
	}
	return line
}

// messagesLabel is a count of messages in words.
func (w *window) messagesLabel(n uint64) string {
	if n == 1 {
		return i18n.Shared(w.lang, "desktop.aiWindow.sessions.messagesOne")
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.sessions.messages", map[string]string{"count": count(n)})
}

// subagentsLabel is a count of subagents in words.
func (w *window) subagentsLabel(n uint64) string {
	if n == 1 {
		return i18n.Shared(w.lang, "desktop.aiWindow.sessions.subagentsOne")
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.sessions.subagents", map[string]string{"count": count(n)})
}

// sessionDetail is what the list records of a session, in a panel under its row: when it ran,
// where, the agent and its version, the model and its size, what it used, its ID, and a button to
// its requests.
func (w *window) sessionDetail(c ui.C, session agents.RecordedSession, usage agents.Summary, known bool) {
	p := &w.pal
	ui.Column(c).FillWidth().PadSides(2, 12, 12, sessionIndent).Children(func() {
		ui.Column(c).FillWidth().Background(p.card2).Radius(8).PadSides(12, 14, 12, 14).Gap(7).Children(func() {
			w.sessionDetailLines(c, session, usage, known)
		})
	})
}

// sessionDetailLines are the lines of a session's panel.
func (w *window) sessionDetailLines(c ui.C, session agents.RecordedSession, usage agents.Summary, known bool) {
	p := &w.pal
	lineIn := func(label, value string, color gfx.Color) {
		ui.Row(c).FillWidth().Gap(16).Items(ui.Center).Children(func() {
			ui.Text(c, label).Width(120).Shrink(0).FontSize(12).Color(p.muted).Ellipsis()
			ui.Text(c, value).FontSize(12).Color(color).Ellipsis().Shrink(1).MinWidth(0)
		})
	}
	line := func(label, value string) { lineIn(label, value, p.fg) }
	if session.StartedAtMs > 0 || session.UpdatedAtMs > 0 {
		when := w.clock(session.UpdatedAtMs)
		if session.StartedAtMs > 0 && session.StartedAtMs != session.UpdatedAtMs {
			when = w.clock(session.StartedAtMs) + " – " + when
		}
		line(i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailTime"), when)
	}
	if session.Cwd != "" {
		line(i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailFolder"), w.homePath(session.Cwd))
	}
	agent := w.agentName(session.Agent)
	if session.AgentVersion != "" {
		agent += " " + session.AgentVersion
	}
	line(i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailAgent"), agent)
	if session.Model != "" {
		line(i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailModel"), session.Model)
	}
	if session.MessageCount > 0 {
		line(i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailMessages"), count(session.MessageCount))
	}
	if session.SubagentCount > 0 {
		line(i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailSubagents"), count(session.SubagentCount))
	}
	if t := sums(usage.Tokens); known && t.total() > 0 {
		line(i18n.Shared(w.lang, "desktop.aiWindow.usage.tokens"), compact(t.total())+" · "+w.tokensLine(t))
		line(i18n.Shared(w.lang, "desktop.aiWindow.usage.calls"), w.callsLine(usage.Calls, usage.FailedCalls, ""))
		if cost, ok := sessionCost(usage, known); ok {
			lineIn(i18n.Shared(w.lang, "desktop.aiWindow.usage.cost"), cost, p.green)
		}
	}
	ui.Row(c).FillWidth().Gap(16).Items(ui.Center).Children(func() {
		ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailID")).Width(120).Shrink(0).FontSize(12).Color(p.muted).Ellipsis()
		ui.Row(c).Shrink(1).MinWidth(0).Background(p.card).Radius(5).PadSides(2, 8, 2, 8).Children(func() {
			ui.Text(c, session.SessionID).FontSize(12).Mono().Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
		})
		id := session.SessionID
		if w.iconButton(c.Part("copy"), icons.Copy, i18n.Shared(w.lang, "desktop.aiWindow.copy"), false) {
			w.model.copy(id)
		}
	})
	ui.Row(c).PadTop(2).Children(func() {
		label := i18n.Shared(w.lang, "desktop.aiWindow.sessions.showRequests")
		if w.textButton(c.Part("requests"), label, icons.ListFilter, buttonAction, false) {
			c.After(func() { w.model.sessionRequests(session) })
		}
	})
}
