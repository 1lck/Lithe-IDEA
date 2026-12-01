package workbench

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file draws the History tab (agents_history.go keeps its state): the heading with the
// filter and refresh buttons, the search field, a line while a refresh runs or after it failed,
// and the sessions grouped by directory, each with its title and its agent, size and age; a search
// result also shows the line it matched. The filter holds the scope, the agents, the time and the
// order, so the list starts right under the search.

const (
	// agentHistoryPadX is the left and right inset of the tab's rows.
	agentHistoryPadX = 12
	// agentHistoryMetaIcon is the size of the agent's icon in a session row.
	agentHistoryMetaIcon = 14
	// agentHistoryEndSpace is the blank space after the list's last row.
	agentHistoryEndSpace = 16
	// agentHistoryBadgeSize is the size of the filter button's count badge.
	agentHistoryBadgeSize = 14
	// agentPreviewLineFactor is a preview line's height over its font size.
	agentPreviewLineFactor = 1.45
	// agentPreviewPrefixGap is the gap after a preview's speaker.
	agentPreviewPrefixGap = 4
	// agentHistoryNameMin keeps the first letters of an agent's name in a narrow meta line.
	agentHistoryNameMin = 34
	// agentHistoryModelMin is the least of a session's model the meta line shows; with less room
	// the model drops out of the line, which the session's details still show.
	agentHistoryModelMin = 56
	// agentHistoryMetaGap separates the parts of the meta line.
	agentHistoryMetaGap = 5
	// agentPreviewTextAlpha dims a preview's words below a title's, above the meta line's.
	agentPreviewTextAlpha = 0.78
)

// agentsHistoryPanel declares the History tab: why there is nothing to list, a recorded
// session read in place of the list, or the list itself. In the rail of an editor tab it lists
// the sessions alone under the search and the scope: a record opens in the History tab.
func (a *App) agentsHistoryPanel(c ui.C, p *project, inRail bool) {
	v := &a.agentsView
	h := &v.history
	lang := a.language()
	if len(v.readableAgents()) == 0 {
		ui.Column(c).Fill().Center().Gap(10).PadX(shellContentPad).Children(func() {
			message := i18n.Shared(lang, "desktop.agents.history.unsupported")
			if v.sessionReadingOffered() {
				message = i18n.Shared(lang, "desktop.agents.history.noConsent")
			}
			ui.Paragraph(c, message, 4).FillWidth().TextCenter().Color(a.colors.Subtle)
			if v.sessionReadingOffered() && ui.Button(c.Key("settings"), i18n.Shared(lang, "desktop.agents.history.openSettings")).Outline().Clicked() {
				c.After(func() { a.openSettingsPage(surfaceButton, settingsAgents) })
			}
		})
		return
	}
	if record := h.record; record != nil && !inRail {
		if v.recordReadable(record) {
			a.agentRecordPanel(c.Part("record"), p, record)
			return
		}
		c.After(a.closeRecord)
	}
	if !h.loaded {
		h.wantsList = true
	}
	ui.Column(c).Fill().Children(func() {
		list := &h.list
		if inRail {
			// The rail is too narrow for the tab's heading: the filter sits beside the search.
			list = &h.railList
			ui.Column(c).FillWidth().Shrink(0).PadSides(8, 0, 0, 0).Children(func() {
				a.agentHistorySearch(c.Part("search"), p, lang, func() { a.agentHistoryFilterButton(c, p, lang) })
			})
		} else {
			a.agentHistoryHeading(c.Part("heading"), p, lang)
			a.agentHistorySearch(c.Part("search"), p, lang, nil)
		}
		a.agentHistoryStatus(c.Part("status"), lang)
		ui.Divider(c)
		a.agentHistoryBody(c.Part("body"), p, lang, list, inRail)
	})
}

// agentHistoryHeading declares the tab's title, which names what the list holds (the open
// folder's sessions, its repository's or every directory's), with the filter and refresh buttons;
// the title's tooltip names the agents read.
func (a *App) agentHistoryHeading(c ui.C, p *project, lang i18n.Language) {
	h := &a.agentsView.history
	metrics := a.theme.Metrics
	ui.Row(c).FillWidth().Shrink(0).PadSides(8, 8, 6, agentHistoryPadX).Gap(4).Items(ui.Center).Children(func() {
		title := ui.Text(c, agentScopeTitle(lang, h.scope)).FontSize(metrics.FontSizeM + 1).Weight(gfx.WeightSemibold).
			Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
		if names := a.agentHistoryAgentNames(lang); names != "" {
			title.Hit(ui.ID(c.Part("title")), names).Tooltip(names)
		}
		ui.Spacer(c)
		a.agentHistoryHeadingButtons(c, p, lang)
	})
}

// agentHistoryHeadingButtons declares the heading's filter and refresh buttons.
func (a *App) agentHistoryHeadingButtons(c ui.C, p *project, lang i18n.Language) {
	h := &a.agentsView.history
	ui.Row(c).Shrink(0).Gap(2).Items(ui.Center).Children(func() {
		a.agentHistoryFilterButton(c, p, lang)
		if _, hit := a.toolIconButton(c.Part("refresh"), i18n.Shared(lang, "desktop.agents.history.refresh"), icons.RefreshCw, false, h.refreshing); hit {
			c.After(func() {
				a.performed("agents.history.refresh", surfaceButton)
				a.refreshAgentHistory(p)
			})
		}
	})
}

// agentHistoryFilterButton declares the filter button, with the count of the filter's choices
// that narrow the list, and the filter it opens.
func (a *App) agentHistoryFilterButton(c ui.C, p *project, lang i18n.Language) {
	h := &a.agentsView.history
	metrics := a.theme.Metrics
	var filter ui.Box
	var filterHit bool
	ui.Row(c).Shrink(0).Children(func() {
		filter, filterHit = a.toolIconButton(c.Part("filter"), i18n.Shared(lang, "desktop.agents.history.filter"), icons.ListFilter,
			h.popup == agentPopupFilter, false)
		if n := h.filtersActive(); n > 0 {
			ui.Row(c).Absolute().Top(-3).Right(-3).Size(agentHistoryBadgeSize, agentHistoryBadgeSize).Radius(agentHistoryBadgeSize / 2).
				Background(a.colors.Text).Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, strconv.Itoa(n)).FontSize(metrics.FontSizeS - 3).Weight(gfx.WeightBold).Color(a.colors.Editor)
			})
		}
	})
	if filterHit {
		c.After(func() { a.agentsView.history.popup = agentPopupFilter })
	}
	a.agentHistoryFilter(c.Part("filter-popover"), p, filter, lang)
}

// agentHistoryAgentNames names the agents whose sessions the tab reads, for the subtitle's tooltip.
func (a *App) agentHistoryAgentNames(lang i18n.Language) string {
	var names []string
	for _, key := range a.agentsView.readableAgents() {
		names = append(names, a.agentDisplayName(key))
	}
	return strings.Join(names, i18n.Shared(lang, "desktop.agents.history.listSeparator"))
}

// agentHistoryFilter declares the filter's popover under its button: the agents listed and how
// recent their sessions are.
func (a *App) agentHistoryFilter(c ui.C, p *project, anchor ui.Box, lang i18n.Language) {
	v := &a.agentsView
	h := &v.history
	if h.popup != agentPopupFilter {
		return
	}
	small := a.theme.Metrics.FontSizeS
	open := true
	spec := ui.PopoverSpec{
		Align: ui.End, Offset: chromeMenuOffset, Width: 248, ConsumeOutsidePress: true,
		Title: i18n.Shared(lang, "desktop.agents.history.filterTitle"),
	}
	ui.Popover(c, anchor, &open, spec, func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			a.agentHistoryScopeChoices(c.Part("scope"), p, lang)
			ui.Divider(c)
			ui.Text(c, i18n.Shared(lang, "desktop.agents.history.filterAgents")).FontSize(small).Color(a.colors.Subtle)
			for i, key := range v.readableAgents() {
				shown := !h.hidden[key]
				if ui.Checkbox(c.KeyInt(i), &shown, a.agentDisplayName(key)).Changed() {
					c.After(func() {
						h := &a.agentsView.history
						if h.hidden == nil {
							h.hidden = map[string]bool{}
						}
						if shown {
							delete(h.hidden, key)
						} else {
							h.hidden[key] = true
						}
						a.loadAgentHistory(p)
					})
				}
			}
			ui.Divider(c)
			ui.Text(c, i18n.Shared(lang, "desktop.agents.history.filterTime")).FontSize(small).Color(a.colors.Subtle)
			since := h.since
			ui.RadioGroup(c.Part("since")).FillWidth().Gap(2).Items(ui.Start).Children(func() {
				for _, option := range []agentHistorySince{agentSinceAny, agentSinceToday, agentSinceWeek, agentSinceMonth} {
					if ui.Radio(c.KeyInt(int(option)), &since, option, agentSinceLabel(lang, option)).Changed() {
						c.After(func() {
							a.agentsView.history.since = since
							a.loadAgentHistory(p)
						})
					}
				}
			})
			ui.Divider(c)
			a.agentHistoryOrderChoices(c.Part("order"), p, lang)
			ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
				if ui.Button(c.Key("reset"), i18n.Shared(lang, "desktop.agents.history.filterReset")).Outline().Disabled(h.filtersActive() == 0).Clicked() {
					c.After(func() { a.resetAgentHistoryFilter(p) })
				}
			})
		})
	})
	if !open {
		h.popup = agentPopupNone
	}
}

// agentSinceLabel names a choice of how recent the sessions listed are.
func agentSinceLabel(lang i18n.Language, since agentHistorySince) string {
	switch since {
	case agentSinceToday:
		return i18n.Shared(lang, "desktop.agents.history.sinceToday")
	case agentSinceWeek:
		return i18n.Shared(lang, "desktop.agents.history.sinceWeek")
	case agentSinceMonth:
		return i18n.Shared(lang, "desktop.agents.history.sinceMonth")
	}
	return i18n.Shared(lang, "desktop.agents.history.sinceAny")
}

// agentScopeTitle names what a scope lists, as the tab's title.
func agentScopeTitle(lang i18n.Language, scope agentHistoryScope) string {
	switch scope {
	case agentScopeProject:
		return i18n.Shared(lang, "desktop.agents.history.titleProject")
	case agentScopeAll:
		return i18n.Shared(lang, "desktop.agents.history.titleAll")
	}
	return i18n.Shared(lang, "desktop.agents.history.titleWorkspace")
}

// agentHistoryScopeChoices declares the filter's choice of the directories listed: the open
// folder, its repository with every worktree, or all of them, each explained under the pointer.
func (a *App) agentHistoryScopeChoices(c ui.C, p *project, lang i18n.Language) {
	h := &a.agentsView.history
	scopes := []struct {
		scope       agentHistoryScope
		label, help string
	}{
		{agentScopeWorkspace, i18n.Shared(lang, "desktop.agents.history.scopeWorkspace"), i18n.Shared(lang, "desktop.agents.history.scopeWorkspaceHelp")},
		{agentScopeProject, i18n.Shared(lang, "desktop.agents.history.scopeProject"), i18n.Shared(lang, "desktop.agents.history.scopeProjectHelp")},
		{agentScopeAll, i18n.Shared(lang, "desktop.agents.history.scopeAll"), i18n.Shared(lang, "desktop.agents.history.scopeAllHelp")},
	}
	ui.Text(c, i18n.Shared(lang, "desktop.agents.history.filterScope")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
	scope := h.scope
	ui.RadioGroup(c.Part("choices")).FillWidth().Gap(2).Items(ui.Start).Children(func() {
		for _, option := range scopes {
			if ui.Radio(c.Key("scope-"+strconv.Itoa(int(option.scope))), &scope, option.scope, option.label).Tooltip(option.help).Changed() {
				c.After(func() {
					a.performed("agents.history.scope", surfaceButton)
					a.agentsView.history.scope = scope
					a.loadAgentHistory(p)
				})
			}
		}
	})
}

// agentHistoryOrderChoices declares the filter's choice of order: search results add their
// newest match.
func (a *App) agentHistoryOrderChoices(c ui.C, p *project, lang i18n.Language) {
	h := &a.agentsView.history
	orders := []agentHistoryOrder{agentOrderLatest, agentOrderStarted}
	if h.searching() {
		orders = []agentHistoryOrder{agentOrderLatest, agentOrderUpdated, agentOrderStarted}
	}
	ui.Text(c, i18n.Shared(lang, "desktop.agents.history.filterOrder")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
	shown := h.shownOrder()
	ui.RadioGroup(c.Part("choices")).FillWidth().Gap(2).Items(ui.Start).Children(func() {
		for _, order := range orders {
			if ui.Radio(c.Key("order-"+strconv.Itoa(int(order))), &shown, order, agentOrderLabel(lang, order, h.searching())).Changed() {
				chosen := shown
				c.After(func() { a.chooseAgentHistoryOrder(p, chosen) })
			}
		}
	})
}

// agentHistorySearch declares the search field, and beside it what beside declares when it is
// not nil: Return searches, clearing it lists the sessions again.
func (a *App) agentHistorySearch(c ui.C, p *project, lang i18n.Language, beside func()) {
	h := &a.agentsView.history
	ui.Row(c).FillWidth().Shrink(0).Gap(4).Items(ui.Center).PadSides(0, agentHistoryPadX, 6, agentHistoryPadX).Children(func() {
		field := ui.TextField(c.Key("query"), &h.query, i18n.Shared(lang, "desktop.agents.history.search"),
			i18n.Shared(lang, "desktop.agents.history.searchPlaceholder")).Icon(icons.Search).FillWidth().Shrink(1).MinWidth(0)
		if h.query != "" {
			field = field.Action(icons.X, i18n.Shared(lang, "native.clearSearch"))
		}
		switch {
		case field.ActionClicked():
			c.After(func() {
				a.agentsView.history.query = ""
				a.loadAgentHistory(p)
			})
		case field.Submitted():
			c.After(func() {
				a.performed("agents.history.search", surfaceShortcut)
				a.loadAgentHistory(p)
			})
		case field.Changed() && strings.TrimSpace(h.query) == "" && h.searching():
			c.After(func() { a.loadAgentHistory(p) })
		}
		if beside != nil {
			beside()
		}
	})
}

// agentHistoryStatus declares a line while a refresh runs, and after one that failed for an
// agent, which agents it could not read and why; a refresh that read everything shows nothing.
func (a *App) agentHistoryStatus(c ui.C, lang i18n.Language) {
	h := &a.agentsView.history
	if !h.refreshing && !h.refreshFailed() {
		return
	}
	small := a.theme.Metrics.FontSizeS
	ui.Column(c).FillWidth().Shrink(0).PadSides(0, agentHistoryPadX, 6, agentHistoryPadX).Gap(3).Children(func() {
		if h.refreshing {
			ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Spinner(c).Size(12, 12)
				ui.Text(c, i18n.Shared(lang, "desktop.agents.history.refreshing")).FontSize(small).Color(a.colors.Subtle).Ellipsis().Shrink(1)
			})
			return
		}
		for _, result := range h.syncs {
			if result.failure == "" {
				continue
			}
			line := i18n.SharedFormat(lang, "desktop.agents.history.refreshAgentFailed", map[string]string{"agent": result.agent, "reason": result.failure})
			ui.Row(c).FillWidth().Gap(6).Items(ui.Start).Children(func() {
				ui.Icon(c, icons.CircleAlert).Size(14, 14).Color(a.colors.Warning).Shrink(0)
				ui.Wrap(c, line).FontSize(small).Color(a.colors.Warning).Grow(1).Shrink(1).MinWidth(0)
			})
		}
	})
}

// agentOrderLabel names an order: the latest is the latest activity in the list and the newest
// match in search results.
func agentOrderLabel(lang i18n.Language, order agentHistoryOrder, searching bool) string {
	switch {
	case order == agentOrderStarted:
		return i18n.Shared(lang, "desktop.agents.history.orderStarted")
	case order == agentOrderLatest && searching:
		return i18n.Shared(lang, "desktop.agents.history.orderMatched")
	}
	return i18n.Shared(lang, "desktop.agents.history.orderUpdated")
}

// agentHistoryBody declares the list, scrolled by list, or why it shows nothing.
func (a *App) agentHistoryBody(c ui.C, p *project, lang i18n.Language, list *ui.ListState, inRail bool) {
	h := &a.agentsView.history
	switch {
	case h.failure != "":
		a.panelMessage(c.Part("failure"), i18n.SharedFormat(lang, "desktop.agents.history.failed", map[string]string{"reason": h.failure}), a.colors.Warning)
	case !h.loaded:
		a.panelMessage(c.Part("loading"), i18n.Shared(lang, "desktop.agents.history.loading"), a.colors.Subtle)
	case len(h.sessions) == 0 && len(h.hidden) > 0 && len(h.hidden) >= len(a.agentsView.readableAgents()):
		a.panelMessage(c.Part("none"), i18n.Shared(lang, "desktop.agents.history.allHidden"), a.colors.Subtle)
	case len(h.sessions) == 0:
		a.panelMessage(c.Part("none"), i18n.Shared(lang, "desktop.agents.history.none"), a.colors.Subtle)
	default:
		a.agentHistoryList(c.Part("list"), p, lang, list, inRail)
	}
}

// agentHistoryList declares the rows: each directory's heading, which collapses it, and its
// sessions, which open their record on a click or Return.
func (a *App) agentHistoryList(c ui.C, p *project, lang i18n.Language, list *ui.ListState, inRail bool) {
	h := &a.agentsView.history
	rows := h.rows
	home, _ := os.UserHomeDir()
	if list.Header == nil {
		list.Header = h.isEndSpace
	}
	ui.List(c, list, len(rows)+1, func(row ui.ListRow) {
		if row.Index >= len(rows) {
			row.Element.FillWidth().Height(agentHistoryEndSpace)
			return
		}
		switch item := rows[row.Index]; item.kind {
		case agentRowGroup:
			a.agentHistoryGroupRow(row, item, home, lang)
		case agentRowSession:
			a.agentHistorySessionRow(row, p, h.sessions[item.session], lang, inRail)
		default:
			a.agentHistoryMoreRow(row, p, lang)
		}
	}).Label(i18n.Shared(lang, "desktop.agents.history")).Scrollbars().Grow(1).Shrink(1).MinHeight(0).FillWidth()
	if index, ok := list.Submitted(); ok && index < len(rows) {
		switch item := rows[index]; item.kind {
		case agentRowGroup:
			cwd := item.cwd
			c.After(func() { a.agentsView.history.toggleGroup(cwd) })
		case agentRowSession:
			session := h.sessions[item.session]
			c.After(func() { a.openHistorySession(p, session, inRail) })
		}
	}
}

// agentHistoryGroupRow declares a directory's heading: a chevron, its last two path components and
// how many sessions it has; a click collapses or expands it.
func (a *App) agentHistoryGroupRow(row ui.ListRow, item agentHistoryRow, home string, lang i18n.Language) {
	h := &a.agentsView.history
	metrics := a.theme.Metrics
	collapsed := h.collapsed[item.cwd]
	chevron := icons.ChevronDown
	if collapsed {
		chevron = icons.ChevronRight
	}
	tooltip := agentHomePath(item.cwd, home)
	if tooltip == "" {
		tooltip = i18n.Shared(lang, "desktop.agents.history.noDirectory")
	}
	row.Element.FillWidth().PadSides(10, agentHistoryPadX, 6, agentHistoryPadX-4).Gap(4).Items(ui.Center).Tooltip(tooltip).Children(func() {
		ui.Icon(row.C, chevron).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
		ui.Text(row.C, agentGroupLabel(lang, item.cwd, home)).FontSize(metrics.FontSizeM).Weight(gfx.WeightSemibold).
			Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
		ui.Spacer(row.C)
		ui.Row(row.C).Shrink(0).Height(18).PadX(7).Radius(9).Border(1, a.colors.Line).Background(a.colors.Editor).Items(ui.Center).Children(func() {
			ui.Text(row.C, strconv.FormatUint(h.groupCount(item), 10)).FontSize(metrics.FontSizeS - 1).Color(a.colors.Subtle)
		})
	})
	if row.Element.Clicked() {
		cwd := item.cwd
		row.C.After(func() { a.agentsView.history.toggleGroup(cwd) })
	}
}

// agentHistorySessionRow declares a session: its title with the menu button, the line a search
// found in it, and its agent, size, age and model; a click opens it to read and go on with.
func (a *App) agentHistorySessionRow(row ui.ListRow, p *project, session agents.RecordedSession, lang i18n.Language, inRail bool) {
	h := &a.agentsView.history
	metrics := a.theme.Metrics
	key := agentSessionKey(session.Agent, session.SessionID)
	title := session.Title
	if title == "" {
		title = session.SessionID
	}
	line := a.colors.Line
	row.Element.FillWidth().PadSides(9, agentHistoryPadX-4, 10, agentHistoryPadX).DrawOver(func(ctx *ui.DrawContext) {
		r := ctx.Rect
		ctx.Canvas.Fill(gfx.Rect{X: r.X, Y: r.Y + r.Height - 1, Width: r.Width, Height: 1}, line)
	}).Children(func() {
		ui.Column(row.C).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
			ui.Row(row.C).FillWidth().Gap(2).Items(ui.Center).Children(func() {
				ui.Text(row.C, title).FontSize(metrics.FontSizeM).Weight(gfx.WeightSemibold).Color(a.colors.Text).
					Ellipsis().Grow(1).Shrink(1).MinWidth(0)
				more := ui.Button(row.C.Key("more"), i18n.Shared(lang, "desktop.agents.history.moreActions")).Icon(icons.Ellipsis).IconOnly().Ghost().
					Size(20, 20).Tooltip(i18n.Shared(lang, "desktop.agents.history.moreActions"))
				if h.menu == key {
					more = more.Background(a.colors.Active)
				}
				if more.Clicked() {
					row.C.After(func() { a.agentsView.history.menu = key })
				}
				a.agentHistorySessionMenu(row.C.Part("menu"), p, more, session, lang, inRail)
			})
			if h.searching() {
				a.agentHistoryPreview(row.C.Part("preview"), session, lang)
			}
			a.agentHistoryMeta(row.C.Part("meta"), session, lang)
		})
	})
	if row.Element.Clicked() {
		row.C.After(func() { a.openHistorySession(p, session, inRail) })
	}
}

// openHistorySession opens a row's record: at the match a search found in it, else from its end.
// When opened from an editor tab's rail, the record opens in its own editor tab instead of
// switching focus back to the sidebar.
func (a *App) openHistorySession(p *project, session agents.RecordedSession, inEditor bool) {
	h := &a.agentsView.history
	if inEditor {
		for _, conv := range a.agentsView.conversations {
			conv.drawer = agentDrawerNone
		}
		if hit, ok := h.hits[agentSessionKey(session.Agent, session.SessionID)]; ok && h.searching() {
			a.openHistoryHitInEditor(p, hit)
			return
		}
		a.openHistoryInEditor(p, session)
		return
	}
	if hit, ok := h.hits[agentSessionKey(session.Agent, session.SessionID)]; ok && h.searching() {
		a.openRecordedHit(p, hit)
		return
	}
	a.openRecordedSession(p, session)
}

// agentHistorySessionMenu declares a session's menu under its ⋯ button, while it is open.
func (a *App) agentHistorySessionMenu(c ui.C, p *project, anchor ui.Box, session agents.RecordedSession, lang i18n.Language, inRail bool) {
	h := &a.agentsView.history
	if h.menu != agentSessionKey(session.Agent, session.SessionID) {
		return
	}
	open := true
	ui.Menu(c, anchor, &open, func(menu *ui.MenuItems) {
		if menu.Item(i18n.Shared(lang, "desktop.agents.history.openRecord")).Icon(icons.Eye).Clicked() {
			c.After(func() {
				a.agentsView.history.menu = ""
				a.openHistorySession(p, session, inRail)
			})
		}
		if !inRail {
			if menu.Item(i18n.Shared(lang, "desktop.agents.history.openInEditor")).Icon(icons.ArrowUpRight).Clicked() {
				c.After(func() {
					a.agentsView.history.menu = ""
					a.openHistorySession(p, session, true)
				})
			}
		}
		if menu.Item(i18n.Shared(lang, "desktop.agents.history.resume")).Icon(icons.Play).Disabled(!a.canResume(session.PluginID, session.AgentID)).Clicked() {
			c.After(func() {
				a.agentsView.history.menu = ""
				a.resumeSessionRecordIn(p, session, inRail)
			})
		}
		menu.Separator()
		if menu.Item(i18n.Shared(lang, "desktop.agents.history.copySessionID")).Icon(icons.Copy).Clicked() {
			c.After(func() {
				a.agentsView.history.menu = ""
				a.copyAgentHistoryText(session.SessionID)
			})
		}
		if menu.Item(i18n.Shared(lang, "desktop.agents.history.copyDirectory")).Icon(icons.Folder).Disabled(session.Cwd == "").Clicked() {
			c.After(func() {
				a.agentsView.history.menu = ""
				a.copyAgentHistoryText(session.Cwd)
			})
		}
	})
	if !open {
		h.menu = ""
	}
}

// copyAgentHistoryText puts a session's ID or directory on the clipboard.
func (a *App) copyAgentHistoryText(text string) {
	if err := app.SetClipboardText(text); err != nil {
		a.operationFailed("clipboard_copy", err)
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.history.copyFailed", map[string]string{"reason": err.Error()}))
		return
	}
	a.performed("agents.history.copy", surfaceButton)
}

// agentHistoryPreview declares two lines of a session's preview, its speaker in bold first, the
// search's query marked in it; the lines stay empty while the preview is read.
func (a *App) agentHistoryPreview(c ui.C, session agents.RecordedSession, lang i18n.Language) {
	h := &a.agentsView.history
	key, ok := h.previewKeyOf(session)
	if !ok {
		return
	}
	preview, done := h.previews.lookup(key)
	if !done {
		h.previews.want(key)
	} else if preview.text == "" {
		return
	}
	size := a.theme.Metrics.FontSizeS + 1
	lineHeight := agentPreviewLineHeight(size)
	prefix := ""
	if done {
		prefix = i18n.SharedFormat(lang, "desktop.agents.history.previewPrefix", map[string]string{
			"role": agentRecordRole(lang, agents.RecordedMessage{Role: preview.role, ToolName: preview.toolName}),
		})
	}
	query := ""
	if h.searching() {
		query = h.searched
	}
	text, strong, plain, mark := preview.text, a.colors.Text, a.colors.Text.WithAlpha(agentPreviewTextAlpha), a.colors.Selection
	ui.Row(c).FillWidth().Height(2 * lineHeight).Label(strings.TrimSpace(prefix + " " + preview.text)).Draw(func(ctx *ui.DrawContext) {
		if text == "" {
			return
		}
		canvas, r := ctx.Canvas, ctx.Rect
		bold := gfx.TextStyle{Size: size, Weight: gfx.WeightSemibold, Color: strong}
		regular := gfx.TextStyle{Size: size, Weight: gfx.WeightRegular, Color: plain}
		prefixWidth := canvas.TextWidthWeight(prefix, size, bold.Weight) + agentPreviewPrefixGap
		first, rest := agentPreviewLines(canvas, prefixWidth, r.Width, text, size)
		top := gfx.Rect{X: r.X, Y: r.Y, Width: r.Width, Height: lineHeight}
		canvas.Label(prefix, top, bold)
		top.X, top.Width = top.X+prefixWidth, max(0, top.Width-prefixWidth)
		if query != "" {
			canvas.LabelHighlighted(first, top, regular, gfx.AlignLeft, query, mark)
		} else {
			canvas.Label(first, top, regular)
		}
		if rest != "" {
			canvas.LabelEllipsis(rest, gfx.Rect{X: r.X, Y: r.Y + lineHeight, Width: r.Width, Height: lineHeight}, regular)
		}
	})
}

// agentPreviewLineHeight is the height of a preview line in a font size.
func agentPreviewLineHeight(size float32) float32 {
	return float32(int(size*agentPreviewLineFactor + 0.99))
}

// agentTextMeasure measures a line of text, as gfx.Canvas does.
type agentTextMeasure interface {
	TextWidthWeight(value string, size, weight float32) float32
	TextOffsetAt(value string, size, weight, x float32) int
}

// agentPreviewLines splits a preview into its first line, after a speaker prefixWidth wide, and
// the rest, which the second line shows cut with an ellipsis. The first line breaks after the
// last space that fits when the cut would split a word of a script that spaces its words, and
// anywhere in one that does not (Chinese, Japanese).
func agentPreviewLines(measure agentTextMeasure, prefixWidth, width float32, text string, size float32) (string, string) {
	room := width - prefixWidth
	if room <= 0 {
		return "", text
	}
	if measure.TextWidthWeight(text, size, gfx.WeightRegular) <= room {
		return text, ""
	}
	cut := measure.TextOffsetAt(text, size, gfx.WeightRegular, room)
	for cut > 0 && measure.TextWidthWeight(text[:cut], size, gfx.WeightRegular) > room {
		_, n := utf8.DecodeLastRuneInString(text[:cut])
		cut -= n
	}
	if cut <= 0 {
		return "", text
	}
	before, _ := utf8.DecodeLastRuneInString(text[:cut])
	after, _ := utf8.DecodeRuneInString(text[cut:])
	if agentWordRune(before) && agentWordRune(after) {
		if space := strings.LastIndexByte(text[:cut], ' '); space > 0 {
			cut = space
		}
	}
	return strings.TrimRight(text[:cut], " "), strings.TrimLeft(text[cut:], " ")
}

// agentWordRune reports whether r belongs to a word that spaces separate: a letter or digit of
// a script other than Han, Hiragana, Katakana and Hangul, which break between any characters.
func agentWordRune(r rune) bool {
	if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
		return false
	}
	return !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// agentHistoryMeta declares a session's agent with its icon, and how many messages and subagent
// threads it holds, how long ago it was last active and its model. The line draws its words
// itself so a narrow panel takes their room in a fixed order (agentMetaWidths); a part it cuts
// shows in full under the pointer.
func (a *App) agentHistoryMeta(c ui.C, session agents.RecordedSession, lang i18n.Language) {
	small := a.theme.Metrics.FontSizeS
	name, stats, model := a.agentDisplayName(session.Agent), agentSessionStats(lang, session, time.Now()), ""
	if session.Model != "" {
		model = "· " + session.Model
	}
	label := strings.Join(slices.DeleteFunc([]string{name, stats, session.Model}, func(s string) bool { return s == "" }), " · ")
	strong, plain := a.colors.Text, a.colors.Subtle
	ui.Row(c).FillWidth().Gap(agentHistoryMetaGap).Items(ui.Center).Children(func() {
		ui.Icon(c, a.agentIcon(session.Agent)).Size(agentHistoryMetaIcon, agentHistoryMetaIcon).Color(a.colors.Subtle).Shrink(0)
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Height(agentPreviewLineHeight(small)).Label(label).Draw(func(ctx *ui.DrawContext) {
			canvas, r := ctx.Canvas, ctx.Rect
			styles := [3]gfx.TextStyle{
				{Size: small, Weight: gfx.WeightMedium, Color: strong},
				{Size: small, Weight: gfx.WeightRegular, Color: plain},
				{Size: small, Weight: gfx.WeightRegular, Color: plain},
			}
			parts := [3]string{name, stats, model}
			var natural [3]float32
			for i, part := range parts {
				if part != "" {
					natural[i] = canvas.TextWidthWeight(part, small, styles[i].Weight)
				}
			}
			widths := agentMetaWidths(r.Width, agentHistoryMetaGap, agentHistoryNameMin, agentHistoryModelMin, natural)
			// A part drawn cut ends at its ellipsis: the next starts a gap after it, and may use
			// the room the cut left.
			x, slack := r.X, float32(0)
			for i, part := range parts {
				if widths[i] <= 0 {
					continue
				}
				width := min(natural[i], widths[i]+slack)
				canvas.LabelEllipsis(part, gfx.Rect{X: x, Y: r.Y, Width: width, Height: r.Height}, styles[i])
				used := canvas.TextWidthWeight(canvas.FitLine(part, small, styles[i].Weight, width), small, styles[i].Weight)
				x, slack = x+used+agentHistoryMetaGap, max(0, width-used)
			}
		})
	})
}

// agentMetaWidths shares room among a meta line's agent name, counts and age, and model, given
// their natural widths and gap apart (a part with no width is left out). A line too narrow for
// all of them takes the name down to nameMin first, then the model, which drops out rather
// than show less than modelMin, then the counts and age, and last the rest of the name.
func agentMetaWidths(room, gap, nameMin, modelMin float32, natural [3]float32) [3]float32 {
	w := natural
	var used, parts float32
	for _, width := range w {
		if width > 0 {
			used += width
			parts++
		}
	}
	if parts > 1 {
		used += gap * (parts - 1)
	}
	over := used - room
	if over <= 0 {
		return w
	}
	cut := min(over, max(0, w[0]-nameMin))
	w[0], over = w[0]-cut, over-cut
	if over > 0 && w[2] > 0 {
		if w[2]-over >= modelMin {
			w[2], over = w[2]-over, 0
		} else {
			w[2], over = 0, over-w[2]-gap
		}
	}
	if over > 0 {
		cut = min(over, w[1])
		w[1], over = w[1]-cut, over-cut
	}
	if over > 0 {
		w[0] = max(0, w[0]-over)
	}
	return w
}

// agentSessionStats is a session's message and subagent counts and how long ago it was active.
func agentSessionStats(lang i18n.Language, session agents.RecordedSession, now time.Time) string {
	var parts []string
	if session.MessageCount > 0 {
		parts = append(parts, agentCount(lang, agentCountMessages, session.MessageCount))
	}
	if session.SubagentCount > 0 {
		parts = append(parts, agentCount(lang, agentCountSubagents, session.SubagentCount))
	}
	if session.UpdatedAtMs > 0 {
		parts = append(parts, agentRelativeTime(lang, now, time.UnixMilli(session.UpdatedAtMs)))
	}
	return strings.Join(parts, " · ")
}

// agentCounted is what a count in the history counts.
type agentCounted uint8

const (
	agentCountMessages agentCounted = iota
	agentCountSubagents
	agentCountMinutesAgo
	agentCountHoursAgo
	agentCountDaysAgo
)

// agentCount says a count of what, in the singular for exactly one.
func agentCount(lang i18n.Language, what agentCounted, count uint64) string {
	n, one := strconv.FormatUint(count, 10), count == 1
	switch {
	case what == agentCountMessages && one:
		return i18n.SharedFormat(lang, "desktop.agents.history.messagesOne", map[string]string{"count": n})
	case what == agentCountMessages:
		return i18n.SharedFormat(lang, "desktop.agents.history.messages", map[string]string{"count": n})
	case what == agentCountSubagents && one:
		return i18n.SharedFormat(lang, "desktop.agents.history.subagentsOne", map[string]string{"count": n})
	case what == agentCountSubagents:
		return i18n.SharedFormat(lang, "desktop.agents.history.subagents", map[string]string{"count": n})
	case what == agentCountMinutesAgo && one:
		return i18n.SharedFormat(lang, "desktop.agents.history.minutesAgoOne", map[string]string{"count": n})
	case what == agentCountMinutesAgo:
		return i18n.SharedFormat(lang, "desktop.agents.history.minutesAgo", map[string]string{"count": n})
	case what == agentCountHoursAgo && one:
		return i18n.SharedFormat(lang, "desktop.agents.history.hoursAgoOne", map[string]string{"count": n})
	case what == agentCountHoursAgo:
		return i18n.SharedFormat(lang, "desktop.agents.history.hoursAgo", map[string]string{"count": n})
	case one:
		return i18n.SharedFormat(lang, "desktop.agents.history.daysAgoOne", map[string]string{"count": n})
	}
	return i18n.SharedFormat(lang, "desktop.agents.history.daysAgo", map[string]string{"count": n})
}

// agentHistoryMoreRow declares the row after the loaded sessions: it reads the next page as it
// comes into view, and offers to try again when that failed.
func (a *App) agentHistoryMoreRow(row ui.ListRow, p *project, lang i18n.Language) {
	h := &a.agentsView.history
	small := a.theme.Metrics.FontSizeS
	row.Element.FillWidth().PadY(10).Gap(6).Items(ui.Center).Justify(ui.Center).Children(func() {
		if h.moreFailed {
			ui.Text(row.C, i18n.Shared(lang, "desktop.agents.history.moreFailed")).FontSize(small).Color(a.colors.Warning)
			if ui.Button(row.C.Key("retry"), i18n.Shared(lang, "desktop.agents.history.retry")).Outline().Clicked() {
				row.C.After(func() {
					a.agentsView.history.moreFailed = false
					a.loadMoreAgentHistory(p)
				})
			}
			return
		}
		ui.Spinner(row.C).Size(12, 12)
		ui.Text(row.C, i18n.Shared(lang, "desktop.agents.history.loadingMore")).FontSize(small).Color(a.colors.Subtle)
	})
	h.wantsMore = true
}

// agentIcon is an agent's icon: the package icon its manifest declares, read when its plugin was
// configured, else the host icon it names, else the generic agent icon. A package icon's own
// colors stay; the tint paints only what has none.
func (a *App) agentIcon(key string) gfx.Icon {
	light, dark := a.agentIcons(key)
	if a.colors.Dark {
		return dark
	}
	return light
}

// agentIcons is an agent's icon on the light and on the dark palette, found as agentIcon finds
// it.
func (a *App) agentIcons(key string) (light, dark gfx.Icon) {
	v := &a.agentsView
	for _, agent := range v.catalog {
		if agent.Key() != key {
			continue
		}
		for _, plugin := range v.plugins {
			if plugin.PluginID != agent.PluginID {
				continue
			}
			if declaration, ok := plugin.Icons[agent.AgentID]; ok {
				if found, ok := a.pluginIcons.Lookup(plugin.PluginID, declaration); ok {
					return found.For(false), found.For(true)
				}
			}
		}
		if agent.Icon != nil && agent.Icon.Host != "" {
			icon := *pluginToolIcon(agent.Icon.Host)
			return icon, icon
		}
		break
	}
	return icons.Bot, icons.Bot
}

// agentRelativeTime says how long before now at was: just now, minutes, hours or days ago, or
// its date when that is a month or more.
func agentRelativeTime(lang i18n.Language, now, at time.Time) string {
	elapsed := now.Sub(at)
	switch {
	case elapsed < time.Minute:
		return i18n.Shared(lang, "desktop.agents.history.justNow")
	case elapsed < time.Hour:
		return agentCount(lang, agentCountMinutesAgo, uint64(elapsed/time.Minute))
	case elapsed < 24*time.Hour:
		return agentCount(lang, agentCountHoursAgo, uint64(elapsed/time.Hour))
	case elapsed < 30*24*time.Hour:
		return agentCount(lang, agentCountDaysAgo, uint64(elapsed/(24*time.Hour)))
	}
	return at.Local().Format("2006-01-02")
}

// agentGroupLabel names a directory heading by its last two path components, ~ for the home
// directory itself.
func agentGroupLabel(lang i18n.Language, cwd, home string) string {
	if cwd == "" {
		return i18n.Shared(lang, "desktop.agents.history.noDirectory")
	}
	if home != "" && strings.TrimRight(cwd, `/\`) == strings.TrimRight(home, `/\`) {
		return "~"
	}
	parts := strings.FieldsFunc(cwd, func(r rune) bool { return r == '/' || r == '\\' })
	switch len(parts) {
	case 0:
		return cwd
	case 1:
		return parts[0]
	}
	return parts[len(parts)-2] + "/" + parts[len(parts)-1]
}

// agentHomePath writes a directory under the home directory from ~, so a tooltip does not show
// the user's name.
func agentHomePath(cwd, home string) string {
	home = strings.TrimRight(home, `/\`)
	if home == "" || cwd == "" {
		return cwd
	}
	if cwd == home {
		return "~"
	}
	if strings.HasPrefix(cwd, home) && strings.ContainsRune(`/\`, rune(cwd[len(home)])) {
		return "~" + cwd[len(home):]
	}
	return cwd
}
