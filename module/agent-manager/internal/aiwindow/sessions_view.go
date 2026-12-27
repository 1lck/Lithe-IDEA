package aiwindow

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// sessionRowHeight is the height of a folder's and a session's row.
	sessionRowHeight = 44
	// sessionIndent is how far a session's row sits in from its folder's.
	sessionIndent = 32
	// subagentToggleWidth is the size of the chevron that unfolds a session's subagents.
	subagentToggleWidth = 20
	// subagentIndent is how far a subagent's row sits in: its mark is under its session's title.
	// Each further level, of subagentLevels at most, adds subagentLevelIndent.
	subagentIndent, subagentLevelIndent, subagentLevels = sessionIndent + 24, 21, 3
	// subagentRowHeight is the height of a subagent's row.
	subagentRowHeight = 30
	// searchWidth is the width of the search field while the head has room for it, searchMinWidth
	// the narrowest it shrinks to, and searchHeight its height.
	searchWidth, searchMinWidth, searchHeight = 200, 110, 26
	// sessionTokensWidth is the width of the column of a session's tokens, wide enough for the
	// line of what they are made of in either language.
	sessionTokensWidth = 210
	// sessionCostWidth is the width of the column of a session's cost.
	sessionCostWidth = 60
	// sessionTokensFrom is how wide the list has to be, in points, for its rows to keep their column
	// of tokens; under it they give it up so the title keeps the room.
	sessionTokensFrom = 701
	// sessionInlineFrom is how wide the list has to be for a row to hold its title, figures and
	// buttons on one line; under it the title has the line to itself and the rest sits under it.
	sessionInlineFrom = 601
)

// sessionLayout is how a row of the list sets itself out, by the width of the list.
type sessionLayout struct {
	// tokens says the list is wide enough for each row's column of tokens.
	tokens bool
	// inline says a row holds its figures and buttons on the title's line.
	inline bool
}

// listLayout is the layout for the list in the container the call is made inside.
func listLayout() sessionLayout {
	return sessionLayout{tokens: ui.AtLeast(ui.Width(sessionTokensFrom)), inline: ui.AtLeast(ui.Width(sessionInlineFrom))}
}

// sessionsPage is the Sessions page: the agents to show and the search over the folders the
// sessions ran in, or over the sessions a search found.
func (w *window) sessionsPage() {
	s := &w.model.sessions
	w.sessionsHead()
	w.model.typedQuery()
	// The list is a container, so its rows lay themselves out by its own width, which the sidebar and
	// the window's padding leave less of than the window.
	ui.Part("tree")
	ui.Container().FillWidth().Gap(10).Children(func() {
		layout := listLayout()
		if s.searched != "" {
			w.foundSessions(layout)
			return
		}
		if s.err != "" {
			ui.Part("error")
			w.errorBanner(s.err, w.model.reloadSessions)
		}
		switch {
		case !s.answered && s.loading:
			w.skeleton(4, sessionRowHeight)
		case s.answered && len(s.folders) == 0:
			w.empty(i18n.Shared(w.lang, "desktop.aiWindow.sessions.emptyTitle"),
				i18n.Shared(w.lang, "desktop.aiWindow.sessions.emptyText"), nil)
		case len(s.folders) > 0:
			if len(s.projects) > 0 {
				w.card().Children(func() {
					w.folderRows(s.shownFolders(), len(s.projects), w.model.showMoreFolders, layout)
				})
			}
			if len(s.others) > 0 {
				ui.Part("others")
				w.otherFolders(layout)
			}
		}
	})
}

// folderRows are the rows of shown, the first of total folders, and the button that shows more of
// them, which calls more.
func (w *window) folderRows(shown []folderRow, total int, more func(), layout sessionLayout) {
	// The folders come from the plugins' records: a folder reported twice is a second row, not two
	// rows of one name.
	var keys rowkey.Keys
	for i, folder := range shown {
		ui.Key(keys.Next(folder.cwd))
		ui.Column().FillWidth().Children(func() {
			if i > 0 {
				w.rule()
			}
			w.folder(folder, true, layout)
		})
	}
	if rest := total - len(shown); rest > 0 {
		w.rule()
		ui.Part("more")
		ui.Row().FillWidth().Height(36).PadLeft(12).Items(ui.Center).Children(func() {
			label := i18n.SharedFormat(w.lang, "desktop.aiWindow.sessions.showMoreFolders", map[string]string{"count": count(uint64(min(rest, foldersPage)))})
			if rest == 1 {
				label = i18n.Shared(w.lang, "desktop.aiWindow.sessions.showMoreFoldersOne")
			}
			ui.Part("button")
			if w.textButton(label, icons.ChevronDown, buttonGhost, false) {
				ui.After(more)
			}
		})
	}
}

// otherFolders is the card of the folders that are not projects, under the projects: the roots,
// temporary and hidden folders Core tells by their paths, where an agent ran for a moment or a tool
// ran it. Its head folds and unfolds them, folded until the user opens it, and each row says which
// kind of folder it is.
func (w *window) otherFolders(layout sessionLayout) {
	p := &w.pal
	s := &w.model.sessions
	title := i18n.Shared(w.lang, "desktop.aiWindow.sessions.otherFolders")
	w.card().Children(func() {
		ui.Part("head")
		ui.Row().FillWidth().Height(36).Shrink(0).Items(ui.Center).PadRight(8).Children(func() {
			ui.Part("fold")
			fold := ui.ButtonBase(title).Grow(1).Shrink(1).MinWidth(0).FillHeight().PadX(12).Gap(8).Items(ui.Center).
				Justify(ui.Start).Hover(ui.Look{}.Background(p.card2)).Focus(w.focusRing())
			fold.Children(func() {
				chevron := icons.ChevronRight
				if s.othersOpen {
					chevron = icons.ChevronDown
				}
				ui.Icon(chevron).Size(13, 13).Color(p.faint).Shrink(0)
				ui.Text(title).FontSize(12.5).Weight(gfx.WeightMedium).Color(p.fg2).Ellipsis().Shrink(1).MinWidth(0)
				ui.Text(count(uint64(len(s.others)))).FontSize(11.5).Color(p.faint).Shrink(0)
			})
			if fold.Clicked() {
				ui.After(w.model.toggleOthers)
			}
			ui.Part("tip")
			w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.sessions.otherFoldersTip"))
		})
		if !s.othersOpen {
			return
		}
		w.rule()
		ui.Part("rows")
		ui.Column().FillWidth().Children(func() {
			w.folderRows(s.shownOthers(), len(s.others), w.model.showMoreOthers, layout)
		})
	})
}

// folderCategoryName is the tag of a folder Core puts in category: "" for a project, and for a
// category this window does not know, whose folder still goes with the other folders.
func (w *window) folderCategoryName(category string) string {
	switch category {
	case agents.FolderRoot:
		return i18n.Shared(w.lang, "desktop.aiWindow.folderCategory.root")
	case agents.FolderTemporary:
		return i18n.Shared(w.lang, "desktop.aiWindow.folderCategory.temporary")
	case agents.FolderHidden:
		return i18n.Shared(w.lang, "desktop.aiWindow.folderCategory.hidden")
	}
	return ""
}

// sessionsHead is the row over the list: the agents with their session counts, and the search.
func (w *window) sessionsHead() {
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
	ui.Row().FillWidth().Height(34).Shrink(0).Gap(10).Items(ui.Center).Children(func() {
		if len(options) > 2 {
			ui.Part("agents")
			if picked, changed := w.segmented(options, chosen); changed {
				key := keys[picked]
				ui.After(func() { w.model.showAgent(key) })
			}
		}
		ui.Spacer()
		w.searchField()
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
// Enter searches at once and Escape clears the words, and only claims the key while there are some,
// so it still reaches whatever it closed otherwise.
func (w *window) searchField() {
	s := &w.model.sessions
	w.searchBox(&s.query, searchBoxSpec{
		label: i18n.Shared(w.lang, "desktop.aiWindow.sessions.search"),
		width: searchWidth, minWidth: searchMinWidth, height: searchHeight,
		onKey: func(event gfx.KeyEvent) gfx.EventResult {
			switch {
			case event.Key == gfx.KeyEnter:
				w.model.searchNow()
				return gfx.EventResult{Handled: true, Repaint: true}
			case event.Key == gfx.KeyEscape && s.query != "":
				w.model.clearSearch()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			return gfx.EventResult{}
		},
		clear: w.model.clearSearch,
	})
}

// foundSessions are the sessions a search found, under the folders they ran in, and under them the
// sessions of the other agents that hold the words.
func (w *window) foundSessions(layout sessionLayout) {
	s := &w.model.sessions
	if s.search.err != "" {
		query := s.searched
		ui.Part("error")
		w.errorBanner(s.search.err, func() { w.model.searchSessions(query) })
	}
	switch {
	case s.search.loading && !s.search.answered:
		w.skeleton(4, sessionRowHeight)
	case s.search.answered && len(s.found) == 0:
		w.empty(i18n.SharedFormat(w.lang, "desktop.aiWindow.sessions.noMatchTitle", map[string]string{"query": s.searched}),
			i18n.Shared(w.lang, "desktop.aiWindow.sessions.noMatchText"), nil)
	case len(s.found) > 0:
		note := i18n.SharedFormat(w.lang, "desktop.aiWindow.sessions.found", map[string]string{"count": strconv.Itoa(len(s.found))})
		if len(s.found) == 1 {
			note = i18n.Shared(w.lang, "desktop.aiWindow.sessions.foundOne")
		}
		w.sectionHead(i18n.Shared(w.lang, "desktop.aiWindow.sessions.results"), note, nil)
		w.card().Children(func() {
			for i, folder := range foundFolders(s.found, s.folderCategory) {
				ui.Key(folder.cwd)
				ui.Column().FillWidth().Children(func() {
					if i > 0 {
						w.rule()
					}
					w.folder(folder, false, layout)
				})
			}
		})
	}
	w.otherAgents()
}

// otherAgents are the sessions of the other agents that hold the searched words, under the results
// of the agent shown: a click on one shows its conversation at the words, so the user who looked in
// the wrong agent still finds them.
func (w *window) otherAgents() {
	s := &w.model.sessions
	if len(s.elsewhere) == 0 {
		return
	}
	p := &w.pal
	ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.sessions.otherAgents")).FontSize(12.5).Weight(gfx.WeightSemibold).
		Color(p.fg).Shrink(0).PadTop(8)
	ui.Part("elsewhere-card")
	w.card().Children(func() {
		// Core may find one session more than once: each hit is its own row.
		var keys rowkey.Keys
		for i, one := range s.elsewhere {
			ui.Key(keys.Next(one.session.Agent + "\x00" + one.session.SessionID))
			ui.Column().FillWidth().Children(func() {
				if i > 0 {
					w.rule()
				}
				w.otherAgentRow(one)
			})
		}
	})
}

// otherAgentRow is a session of another agent: its title, which agent, when and where. A click
// shows its conversation at where the search found the words.
func (w *window) otherAgentRow(one foundSession) {
	p := &w.pal
	session := one.session
	title := session.Title
	if title == "" {
		title = i18n.Shared(w.lang, "desktop.aiWindow.usage.noPrompt")
	}
	ui.Part("session")
	row := ui.ButtonBase(title).FillWidth().MinHeight(sessionRowHeight).Shrink(0).PadSides(7, 12, 7, 12).Gap(10).
		Items(ui.Center).Focus(w.focusRing())
	open := w.model.opts.View != nil
	if open {
		row = row.Hover(ui.Look{}.Background(p.card2))
	} else {
		row = row.Disabled(true)
	}
	row.Children(func() {
		w.agentIcon(session.Agent, 16)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			color := p.fg
			if session.Title == "" {
				color = p.faint
			}
			w.sessionTitle(session, title, color)
			var parts []string
			parts = append(parts, w.agentName(session.Agent))
			if session.UpdatedAtMs > 0 {
				parts = append(parts, w.relativeTime(session.UpdatedAtMs))
			}
			if session.Cwd != "" {
				parts = append(parts, w.homePath(session.Cwd))
			}
			ui.Text(strings.Join(parts, " · ")).FontSize(11.5).Color(p.faint).Ellipsis()
			if one.hit.Snippet != "" {
				ui.Part("snippet")
				w.snippetLine(one.hit)
			}
		})
	})
	if open && row.Clicked() {
		hit := one.hit
		ui.After(func() { w.model.view(session, &hit) })
	}
}

// sessionTitle is the title in a session's row. A fork of another session has a tag before it,
// which the session's data does not hold.
func (w *window) sessionTitle(session agents.RecordedSession, title string, color gfx.Color) {
	ui.Row().FillWidth().Gap(4).Items(ui.Center).Children(func() {
		if session.ParentSessionID != "" {
			ui.Text(i18n.Shared(w.lang, "desktop.agents.history.forkTag")).FontSize(13).Color(w.pal.accent).Shrink(0)
		}
		ui.Text(title).FontSize(13).Color(color).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
	})
}

// folder is a folder's row and, when it is open or shows a search's results, its sessions under
// it. With foldable, a click on the row opens or folds it, and its ⋯ button offers what can be done
// with the folder.
func (w *window) folder(folder folderRow, foldable bool, layout sessionLayout) {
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
	ui.Part("head")
	head := hoverRow(ui.Row().FillWidth().Height(sessionRowHeight).Shrink(0).Items(ui.Center))
	head.Children(func() {
		ui.Part("folder")
		fold := ui.ButtonBase(name).Grow(1).Shrink(1).MinWidth(0).FillHeight().PadX(12).Gap(10).Items(ui.Center).
			Focus(w.focusRing())
		if foldable {
			fold = fold.Hover(ui.Look{}.Background(p.card2))
		} else {
			fold = fold.Disabled(true)
		}
		fold.Children(func() {
			chevron := icons.ChevronRight
			if open {
				chevron = icons.ChevronDown
			}
			ui.Icon(chevron).Size(13, 13).Color(p.faint).Shrink(0)
			ui.Icon(icons.Folder).Size(15, 15).Color(p.muted).Shrink(0)
			ui.Column().Width(260).Shrink(1).MinWidth(0).Gap(1).Children(func() {
				ui.Part("name")
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Text(name).FontSize(13).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
					if tag := w.folderCategoryName(folder.category); tag != "" {
						ui.Part("category")
						w.tag(tag, tagFaint)
					}
				})
				if folder.cwd != "" && layout.inline {
					ui.Text(w.homePath(folder.cwd)).FontSize(11.5).Color(p.faint).Ellipsis()
				}
			})
			latest := folder.latest
			if latest == "" {
				latest = i18n.Shared(w.lang, "desktop.aiWindow.usage.noPrompt")
			}
			ui.Text(latest).FontSize(12).Color(p.muted).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			ui.Column().Shrink(0).Gap(1).Items(ui.End).Children(func() {
				ui.Text(w.relativeTime(folder.updatedAtMs)).FontSize(11.5).Color(p.muted)
				ui.Text(sessionsLabel).FontSize(11).Color(p.faint)
			})
		})
		if foldable && fold.Clicked() {
			cwd := folder.cwd
			ui.After(func() { w.model.toggleFolder(cwd) })
		}
		if foldable && folder.cwd != "" {
			w.folderMenu(head, folder.cwd)
		} else if foldable {
			// A folder with no path has no menu but keeps the button's room, so the times of all
			// the folders line up.
			ui.Part("actions")
			ui.Row().Size(folderMenuButton, folderMenuButton).Shrink(0)
		}
	})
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
	ui.Part("sessions")
	ui.Column().FillWidth().Children(func() {
		if state != nil && state.err != "" {
			cwd := folder.cwd
			ui.Row().FillWidth().PadSides(0, 12, 8, sessionIndent).Children(func() {
				ui.Part("error")
				w.errorBanner(state.err, func() { w.model.loadFolder(cwd, false) })
			})
		}
		for _, session := range sessions {
			ui.Key(session.Agent + "/" + session.SessionID)
			ui.Column().FillWidth().Children(func() {
				w.rule()
				w.sessionRow(session, layout)
			})
		}
		if foldable && state != nil && state.answered && uint64(len(state.sessions)) < state.total {
			cwd := folder.cwd
			rest := state.total - uint64(len(state.sessions))
			ui.Row().FillWidth().Height(36).PadLeft(sessionIndent).Items(ui.Center).Children(func() {
				label := i18n.SharedFormat(w.lang, "desktop.aiWindow.sessions.showMoreCount", map[string]string{"count": count(min(rest, folderPage))})
				ui.Part("more")
				if w.textButton(label, icons.ChevronDown, buttonGhost, state.loading) {
					ui.After(func() { w.model.loadFolder(cwd, true) })
				}
			})
		}
	})
}

// sessionRow is a session's row under its folder: its title, when it last ran, its models, messages
// and size, the tokens and cost it used, and a button that resumes it in the main window. A click on
// it opens its details. Under sessionTokensFrom the tokens go, and under sessionInlineFrom the
// figures and the button sit under the title.
func (w *window) sessionRow(session agents.RecordedSession, layout sessionLayout) {
	p := &w.pal
	s := &w.model.sessions
	ref := sessionRef{session.Agent, session.SessionID}
	open := s.detail != nil && *s.detail == ref
	title := session.Title
	if title == "" {
		title = i18n.Shared(w.lang, "desktop.aiWindow.usage.noPrompt")
	}
	usage, hasUsage := s.usage[ref]
	agent, known := w.model.agent(session.Agent)
	resumable := w.model.opts.Resume != nil && known && agent.MayResume
	// A session a search found shows the piece of its message that holds the words.
	var snippet agents.SearchHit
	if s.searched != "" {
		snippet = s.hits[ref]
	}
	height := float32(sessionRowHeight)
	if snippet.Snippet != "" {
		height += snippetHeight
	}
	figures := func() {
		w.sessionFigures(usage.total, hasUsage, layout)
	}
	resume := func() {
		if !resumable {
			return
		}
		ui.Part("resume")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.sessions.resume"), icons.ArrowRight, buttonSoft, false) {
			ui.After(func() { w.model.resume(session) })
		}
	}
	const rowGap, toggleStart = 2, 8
	// The chevron of a session with subagents takes its room from the indent, under its folder's
	// chevron, so every session starts at the same place.
	subagents := s.subagents[ref]
	start, indent := float32(0), float32(sessionIndent)
	if session.SubagentCount > 0 {
		start, indent = toggleStart, sessionIndent-toggleStart-subagentToggleWidth-rowGap
	}
	ui.Row().FillWidth().Height(height).Shrink(0).PadSides(0, 12, 0, start).Gap(rowGap).Items(ui.Center).Children(func() {
		if session.SubagentCount > 0 {
			w.subagentToggle(session, subagents != nil)
		}
		ui.Part("session")
		row := ui.ButtonBase(title).Grow(1).Shrink(1).MinWidth(0).FillHeight().PadSides(0, 14, 0, indent).
			Gap(10).Items(ui.Center).Radius(7).Hover(ui.Look{}.Background(p.card2)).Focus(w.focusRing())
		row.Children(func() {
			w.agentIcon(session.Agent, 14)
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				color := p.fg
				if session.Title == "" {
					color = p.faint
				}
				w.sessionTitle(session, title, color)
				ui.Text(w.sessionLine(session, usage, hasUsage)).FontSize(11.5).Color(p.faint).Ellipsis()
				if snippet.Snippet != "" {
					ui.Part("snippet")
					w.snippetLine(snippet)
				}
			})
			if layout.inline {
				figures()
			}
		})
		if row.Clicked() {
			ui.After(func() { w.model.toggleDetail(session) })
		}
		if layout.inline {
			resume()
		}
	})
	if !layout.inline && (hasUsage || resumable) {
		ui.Part("actions")
		ui.Row().FillWidth().Height(30).Shrink(0).PadSides(0, 12, 4, sessionIndent).Gap(8).Items(ui.Center).Justify(ui.End).Children(func() {
			figures()
			resume()
		})
	}
	if subagents != nil {
		w.subagentLines(session, subagents, layout)
	}
	if open {
		ui.Part("detail")
		w.sessionDetail(session, usage, hasUsage)
	}
}

// sessionFigures is the right side of a session's row: the tokens it used with what they are made
// of while the list is wide enough, and the cost of its priced requests in green. The columns keep
// their width when a session has no figures, or before the sums come, so the rows stay in line;
// the cost column is only as wide as its words in a row that has no tokens beside it.
func (w *window) sessionFigures(usage agents.Summary, known bool, layout sessionLayout) {
	p := &w.pal
	t := sums(usage.Tokens)
	if layout.tokens {
		ui.Column().Width(sessionTokensWidth).Shrink(0).Gap(2).Items(ui.End).Children(func() {
			if !known || t.total() == 0 {
				return
			}
			ui.Text(compact(t.total())).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg)
			ui.Text(w.tokensBreakdown(t)).FontSize(10.5).Color(p.muted).Ellipsis().TextEnd()
		})
	}
	cost := ui.Row().Shrink(0).Justify(ui.End)
	if layout.tokens || !layout.inline {
		cost = cost.Width(sessionCostWidth)
	}
	cost.Children(func() {
		if text, ok := sessionCost(usage, known, w.model.pricing.money()); ok {
			ui.Text(text).FontSize(12).Weight(gfx.WeightMedium).Color(p.green)
		}
	})
}

// sessionCost is the cost of a session's priced requests, false when it made none or has no sums.
func sessionCost(usage agents.Summary, known bool, currency money) (string, bool) {
	if !known || usage.Cost == nil || usage.Cost.PricedCalls == 0 {
		return "", false
	}
	return currency.text(usage.Cost.USD), true
}

// sessionLine is the line under a session's title: when it last ran, the agent, its models, its
// messages and subagents, the size of its record and the start of its ID.
func (w *window) sessionLine(session agents.RecordedSession, usage sessionUsage, known bool) string {
	parts := []string{w.relativeTime(session.UpdatedAtMs), w.agentName(session.Agent), modelsText(session, usage, known)}
	if session.MessageCount > 0 {
		parts = append(parts, w.messagesLabel(session.MessageCount))
	}
	if session.SubagentCount > 0 {
		parts = append(parts, w.subagentsLabel(session.SubagentCount))
	}
	if session.ReadBytes > 0 {
		parts = append(parts, byteSize(session.ReadBytes))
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
// where, the agent and its version, the models and what each used, its ID and the file of its
// record, and buttons to its conversation and its requests.
func (w *window) sessionDetail(session agents.RecordedSession, usage sessionUsage, known bool) {
	p := &w.pal
	ui.Column().FillWidth().PadSides(2, 12, 12, sessionIndent).Children(func() {
		ui.Column().FillWidth().Background(p.card2).Radius(8).PadSides(12, 14, 12, 14).Gap(7).Children(func() {
			w.sessionDetailLines(session, usage, known)
		})
	})
}

// sessionDetailLines are the lines of a session's panel.
func (w *window) sessionDetailLines(session agents.RecordedSession, usage sessionUsage, known bool) {
	p := &w.pal
	lineIn := func(label, value string, color gfx.Color) {
		ui.Row().FillWidth().Gap(16).Items(ui.Center).Children(func() {
			ui.Text(label).Width(120).Shrink(0).FontSize(12).Color(p.muted).Ellipsis()
			ui.Text(value).FontSize(12).Color(color).Ellipsis().Shrink(1).MinWidth(0)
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
	models := known && len(usage.models) > 0
	if session.Model != "" && !models {
		line(i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailModel"), session.Model)
	}
	if session.MessageCount > 0 {
		line(i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailMessages"), count(session.MessageCount))
	}
	total := usage.total
	if t := sums(total.Tokens); known && t.total() > 0 {
		tokens := compact(t.total()) + " · " + w.tokensBreakdown(t)
		// The hit rate is Core's, which leaves out what Core cannot count, as the Usage page shows.
		if rate := total.CacheHitRate; rate != nil {
			tokens += " · " + i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.hitRateInline", map[string]string{"rate": percent(*rate)})
		}
		line(i18n.Shared(w.lang, "desktop.aiWindow.usage.tokens"), tokens)
		line(i18n.Shared(w.lang, "desktop.aiWindow.usage.calls"), w.callsLine(total.Calls, total.FailedCalls, ""))
		if total.ToolUses > 0 {
			line(i18n.Shared(w.lang, "desktop.aiWindow.usage.toolUses"), count(total.ToolUses))
		}
		if cost, ok := sessionCost(total, known, w.model.pricing.money()); ok {
			lineIn(i18n.Shared(w.lang, "desktop.aiWindow.usage.cost"), cost, p.green)
		}
	}
	if models {
		ui.Part("models")
		ui.Row().FillWidth().Gap(16).Items(ui.Start).Children(func() {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailModels")).Width(120).Shrink(0).FontSize(12).Color(p.muted).Ellipsis()
			w.modelsTable(usage.models)
		})
	}
	ui.Row().FillWidth().Gap(16).Items(ui.Center).Children(func() {
		ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailID")).Width(120).Shrink(0).FontSize(12).Color(p.muted).Ellipsis()
		ui.Row().Shrink(1).MinWidth(0).Background(p.card).Radius(5).PadSides(2, 8, 2, 8).Children(func() {
			ui.Text(session.SessionID).FontSize(12).Mono().Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
		})
		id := session.SessionID
		ui.Part("copy")
		if w.iconButton(icons.Copy, i18n.Shared(w.lang, "desktop.aiWindow.copy"), false) {
			w.model.copy(id)
		}
	})
	if session.Path != "" {
		ui.Part("file")
		ui.Row().FillWidth().Gap(16).Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailFile")).Width(120).Shrink(0).FontSize(12).Color(p.muted).Ellipsis()
			w.fileLine(session.Path)
		})
	}
	if session.ReadBytes > 0 {
		line(i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailSize"), byteSize(session.ReadBytes))
	}
	if command := w.model.sessions.command; command.ref == (sessionRef{session.Agent, session.SessionID}) && command.line != "" {
		ui.Part("command")
		w.commandLine(command.line)
	}
	// A session a search found shows its conversation at where the search found the words.
	var hit *agents.SearchHit
	if found, ok := w.model.sessions.hits[sessionRef{session.Agent, session.SessionID}]; ok && w.model.sessions.searched != "" {
		hit = &found
	}
	ui.Row().PadTop(2).Gap(8).Children(func() {
		if w.model.opts.View != nil {
			ui.Part("view")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.sessions.view"), icons.MessageSquare, buttonAction, false) {
				ui.After(func() { w.model.view(session, hit) })
			}
		}
		label := i18n.Shared(w.lang, "desktop.aiWindow.sessions.showRequests")
		ui.Part("requests")
		if w.textButton(label, icons.ListFilter, buttonAction, false) {
			ui.After(func() { w.model.sessionRequests(session) })
		}
		if w.model.opts.SaveFile != nil {
			running := w.model.sessions.export.running
			ui.Part("export")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.sessions.export"), icons.Download, buttonAction, running) {
				ui.After(func() { w.model.exportSession(session) })
			}
		}
	})
}

// snippetHeight is what a session row of a search's results grows by for its snippet line.
const snippetHeight = 18

// snippetLine is the piece of a hit's message Core gave, on one line, with the searched words
// marked. A line too long for the row is cut at its end.
func (w *window) snippetLine(hit agents.SearchHit) {
	p := &w.pal
	ui.Row().FillWidth().Height(16).Items(ui.Center).Clip().Children(func() {
		for _, part := range snippetParts(hit.Snippet, hit.SnippetMatches) {
			text := ui.Text(part.text).FontSize(11.5).Shrink(0)
			if part.match {
				text.Color(p.fg).Weight(gfx.WeightSemibold).Background(p.amberSoft).Radius(3)
				continue
			}
			text.Color(p.muted)
		}
	})
}

// commandLine is the line of a session's panel with the command that continues it in the agent's
// own terminal interface, and a button that copies it.
func (w *window) commandLine(command string) {
	p := &w.pal
	ui.Row().FillWidth().Gap(16).Items(ui.Center).Children(func() {
		ui.Row().Width(120).Shrink(0).Gap(4).Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailCommand")).FontSize(12).Color(p.muted).Ellipsis().Shrink(1)
			ui.Part("why")
			w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.sessions.detailCommandHelp"))
		})
		ui.Row().Shrink(1).MinWidth(0).Background(p.card).Radius(5).PadSides(2, 8, 2, 8).Children(func() {
			ui.Text(command).FontSize(12).Mono().Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
		})
		ui.Part("copy")
		if w.iconButton(icons.Copy, i18n.Shared(w.lang, "desktop.aiWindow.copy"), false) {
			w.model.copy(command)
		}
	})
}

// subagentToggle is the chevron before a session's row, in the room its indent leaves, which
// unfolds its subagents.
func (w *window) subagentToggle(session agents.RecordedSession, open bool) {
	p := &w.pal
	chevron, tip := icons.ChevronRight, i18n.Shared(w.lang, "desktop.agents.history.subagentsShow")
	if open {
		chevron, tip = icons.ChevronDown, i18n.Shared(w.lang, "desktop.agents.history.subagentsHide")
	}
	ui.Part("fold")
	button := ui.ButtonBase(tip).Size(subagentToggleWidth, subagentToggleWidth).Shrink(0).Items(ui.Center).Justify(ui.Center).
		Radius(5).Hover(ui.Look{}.Background(p.card2)).Focus(w.focusRing()).Tooltip(tip)
	button.Children(func() { ui.Icon(chevron).Size(13, 13).Color(p.faint).Shrink(0) })
	if button.Clicked() {
		ui.After(func() { w.model.toggleSubagents(session) })
	}
}

// subagentLines are the unfolded subagents of a session under its row, one row each and those a
// subagent started under it, or why there are none to show.
func (w *window) subagentLines(session agents.RecordedSession, sub *sessionSubagents, layout sessionLayout) {
	p := &w.pal
	ui.Part("subagents")
	ui.Column().FillWidth().PadSides(0, 12, 8, 0).Children(func() {
		note := func(text string, color gfx.Color) {
			ui.Row().FillWidth().Height(subagentRowHeight).PadLeft(subagentIndent).Items(ui.Center).Children(func() {
				ui.Text(text).FontSize(11.5).Color(color).Ellipsis().Shrink(1).MinWidth(0)
			})
		}
		for i, subagent := range sub.rows {
			ui.Key(strconv.Itoa(i) + "\x00" + subagent.ThreadID)
			w.subagentRow(subagent, layout)
		}
		switch {
		case sub.err != "":
			ui.Row().FillWidth().PadLeft(subagentIndent).Children(func() {
				ui.Part("error")
				ref := sessionRef{session.Agent, session.SessionID}
				w.errorBanner(sub.err, func() {
					if w.model.sessions.subagents[ref] != nil {
						w.model.loadSubagents(ref)
					}
				})
			})
		case !sub.answered:
			note(i18n.Shared(w.lang, "desktop.aiWindow.usage.menuLoading"), p.faint)
		case len(sub.rows) == 0:
			note(i18n.Shared(w.lang, "desktop.agents.history.subagentsNone"), p.faint)
		case sub.truncated:
			note(i18n.Shared(w.lang, "desktop.aiWindow.sessions.subagentsTruncated"), p.faint)
		}
	})
}

// subagentRow is one subagent under its session: its title, its kind, when it started and what it
// used. The mark and the title start at the same place in every row of a level, so what differs
// between the rows comes after the title. A click opens its conversation at its first call.
func (w *window) subagentRow(subagent agents.NestedSubagent, layout sessionLayout) {
	p := &w.pal
	title, color := subagent.Title, p.fg
	if title == "" {
		title, color = i18n.Shared(w.lang, "desktop.aiWindow.sessions.subagentUntitled"), p.faint
	}
	var parts []string
	if subagent.StartedAtMs > 0 && layout.inline {
		parts = append(parts, w.clock(subagent.StartedAtMs))
	}
	if usage := subagent.Usage; usage != nil {
		parts = append(parts, w.callsLine(usage.Calls, usage.FailedCalls, ""))
		if t := sums(usage.Tokens).total(); t > 0 {
			parts = append(parts, compact(t)+" "+i18n.Shared(w.lang, "desktop.aiWindow.usage.tokens"))
		}
	}
	open := w.model.opts.View != nil && len(subagent.Calls) > 0 && callLocatable(subagent.Calls[0])
	inset := float32(subagentIndent + subagentLevelIndent*min(subagent.Level, subagentLevels))
	ui.Part("open")
	row := ui.ButtonBase(title).FillWidth().Height(subagentRowHeight).Shrink(0).PadSides(0, 8, 0, inset).Gap(8).
		Items(ui.Center).Radius(6).Focus(w.focusRing())
	if open {
		row = row.Hover(ui.Look{}.Background(p.card2))
	} else {
		row = row.Disabled(true)
	}
	row.Children(func() {
		ui.Icon(icons.CornerDownRight).Size(13, 13).Color(p.faint).Shrink(0)
		ui.Text(title).FontSize(12).Color(color).Ellipsis().Shrink(1).MinWidth(0)
		if subagent.Kind != "" {
			ui.Part("kind")
			ui.Row().Shrink(0).Background(p.accentSoft).Radius(4).PadSides(1, 6, 1, 6).Children(func() {
				ui.Text(subagent.Kind).FontSize(11).Color(p.accent)
			})
		}
		ui.Row().Grow(1).MinWidth(0)
		ui.Text(strings.Join(parts, " · ")).FontSize(11.5).Color(p.muted).Shrink(0)
	})
	if open && row.Clicked() {
		ui.After(func() { w.model.viewSubagent(subagent.Subagent) })
	}
}
