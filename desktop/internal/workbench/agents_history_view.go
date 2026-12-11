package workbench

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file draws the History tab (agents_history.go keeps its state): the heading with the
// filter and refresh buttons, the search field, a line while a refresh runs or after it failed,
// and the sessions grouped by directory, each with a title and one secondary line: the agent and age
// or, while searching, the matching text. The filter holds the scope, the agents, the time and the
// order, so the list starts right under the search.

const (
	// agentHistoryPadX is the left and right inset of the tab's rows.
	agentHistoryPadX = 12
	// agentHistoryEndSpace is the blank space after the list's last row.
	agentHistoryEndSpace = 16
	// agentHistoryBadgeSize is the size of the filter button's count badge.
	agentHistoryBadgeSize = 14
	// agentPreviewLineFactor is a preview line's height over its font size.
	agentPreviewLineFactor = 1.45
	// agentPreviewPrefixGap is the gap after a preview's speaker.
	agentPreviewPrefixGap = 4
	// agentPreviewTextAlpha dims a preview below the title.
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
		a.agentHistoryStatus(c, lang)
		ui.Divider(c)
		a.agentHistoryBody(c.Part("body"), p, lang, list, inRail)
	})
}

// agentHistoryHeading declares the tab's title, which names what the list holds (the open
// folder's sessions, its repository's or every directory's), with the filter and refresh buttons;
// the title's tooltip names the agents read.
func (a *App) agentHistoryHeading(c ui.C, p *project, lang i18n.Language) {
	h := &a.agentsView.history
	ui.Row(c).FillWidth().Shrink(0).Height(42).PadSides(10, 12, 6, 12).Gap(8).Items(ui.Center).Children(func() {
		title := ui.Text(c, agentScopeTitle(lang, h.scope)).FontSize(12.5).Weight(gfx.WeightSemibold).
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
	a.agentHistoryFilter(c, p, filter, lang)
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
	small := float32(11)
	open := true
	spec := ui.PopoverSpec{
		Align: ui.End, AlignOffset: 26, Offset: 1, Width: 256, Padding: 10, ConsumeOutsidePress: true,
	}
	closed := a.agentPopover(c.Part("filter-popover"), anchor, &open, spec, func() {
		t := a.agentTokens()
		ui.Column(c).FillWidth().Gap(10).Hit(ui.ID(c.Part("filter-body")), i18n.Shared(lang, "desktop.agents.history.filter.title")).Children(func() {
			ui.Text(c, i18n.Shared(lang, "desktop.agents.history.filter.title")).FontSize(12).Weight(gfx.WeightSemibold).LineHeight(18).Color(t.textPrimary)
			ui.Column(c.Part("scope")).FillWidth().Gap(5).Children(func() {
				ui.Text(c, i18n.Shared(lang, "desktop.agents.history.filterScopeShort")).FontSize(small).LineHeight(16.5).Color(t.textMuted)
				ui.Row(c.Part("scope-choices")).FillWidth().Gap(4).Items(ui.Center).Children(func() {
					for _, option := range []struct {
						scope agentHistoryScope
						label string
					}{
						{agentScopeWorkspace, i18n.Shared(lang, "desktop.agents.history.scopeWorkspace")},
						{agentScopeProject, i18n.Shared(lang, "desktop.agents.history.filter.scopeProject")},
						{agentScopeAll, i18n.Shared(lang, "desktop.agents.history.scopeAll")},
					} {
						buttonWidth := c.Canvas().TextWidth(option.label, 11) + 18
						button := ui.ButtonBase(c.KeyInt(int(option.scope)), option.label).Width(buttonWidth).Height(24).PadX(8).Radius(agentRadiusLG).Border(1, t.border).FontSize(11).Color(t.textSecondary).Items(ui.Center).Justify(ui.Center)
						if h.scope == option.scope {
							button = button.Background(t.accentSoft).Border(1, t.accentBorder).Color(t.accentText)
						}
						button = button.Hover(ui.Look{}.Background(t.surfaceHover).Color(t.textPrimary))
						button.Children(func() {
							ink := t.textSecondary
							if h.scope == option.scope {
								ink = t.accentText
							}
							ui.Text(c, option.label).FontSize(11).Color(ink)
						})
						if button.Clicked() {
							chosen := option.scope
							c.After(func() {
								a.agentsView.history.scope = chosen
								a.loadAgentHistory(p)
							})
						}
					}
				})
			})
			ui.Column(c.Part("agent-filter")).FillWidth().Gap(5).Children(func() {
				ui.Text(c, i18n.Shared(lang, "desktop.agents.history.filter.agentHeading")).FontSize(small).LineHeight(16.5).Color(t.textMuted)
				if len(v.readableAgents()) == 0 {
					return
				}
				selected := 0
				keys := v.readableAgents()
				labels := make([]string, len(keys)+1)
				labels[0] = i18n.SharedFormat(lang, "desktop.agents.history.filterAllAgents", map[string]string{"count": strconv.Itoa(len(keys))})
				for index, key := range keys {
					labels[index+1] = a.agentDisplayName(key)
					if len(h.hidden) == len(keys)-1 && !h.hidden[key] {
						selected = index + 1
					}
				}
				if ui.Select(c.Part("agent-select"), &selected, indexRange(len(labels)), func(index int) string {
					return labels[index]
				}).FillWidth().Height(28).Changed() {
					chosen := selected
					c.After(func() {
						h := &a.agentsView.history
						h.hidden = nil
						if chosen > 0 {
							h.hidden = make(map[string]bool, len(keys)-1)
							for index, key := range keys {
								if index != chosen-1 {
									h.hidden[key] = true
								}
							}
						}
						a.loadAgentHistory(p)
					})
				}
			})
			ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
				resetLabel := i18n.Shared(lang, "desktop.agents.history.filter.reset")
				reset := ui.ButtonBase(c.Key("reset"), resetLabel).Width(c.Canvas().TextWidth(resetLabel, 11) + 16).Height(22).PadX(8).Radius(agentRadiusXS).FontSize(11).Color(t.textSecondary).Disabled(h.filtersActive() == 0).
					Hover(ui.Look{}.Color(t.textPrimary))
				reset.Children(func() {
					ui.Text(c, resetLabel).FontSize(11).Color(t.textSecondary)
				})
				if reset.Clicked() {
					c.After(func() { a.resetAgentHistoryFilter(p) })
				}
			})
		})
	})
	if closed || !open {
		h.popup = agentPopupNone
	}
}

// agentHistoryScopeChoices is retained for the richer history settings surface outside the
// prototype popover.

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
	tokens := a.agentTokens()
	ui.Row(c).FillWidth().Shrink(0).Height(38).Gap(7).Items(ui.Center).PadSides(0, 12, 8, 12).Children(func() {
		field := ui.TextField(c.Key("query"), &h.query, i18n.Shared(lang, "desktop.agents.history.search"),
			i18n.Shared(lang, "desktop.agents.history.searchPlaceholder")).Icon(icons.Search).FillWidth().Shrink(1).MinWidth(0).
			Height(30).PadX(9).Radius(agentRadiusMD).Border(1, tokens.border).Background(tokens.elevated)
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
			a.loadAgentHistory(p)
			if canvas := c.Canvas(); canvas != nil {
				canvas.RequestFrame()
			}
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
	ui.Column(c.Part("status")).FillWidth().Shrink(0).PadSides(0, agentHistoryPadX, 6, agentHistoryPadX).Gap(3).Children(func() {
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
	}).Label(i18n.Shared(lang, "desktop.agents.history")).Scrollbars().Grow(1).Shrink(1).MinHeight(0).FillWidth().PadSides(0, 8, 16, 8).Gap(0)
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
	row.Element.FillWidth().Height(25).PadSides(4, 6, 4, 6).Gap(4).Items(ui.Center).Tooltip(tooltip).Children(func() {
		ui.Icon(row.C, chevron).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
		ui.Text(row.C, agentGroupLabel(lang, item.cwd, home)).FontSize(11).Weight(gfx.WeightSemibold).
			Color(a.agentTokens().textMuted).Ellipsis().Shrink(1).MinWidth(0)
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

// agentHistorySessionRow shows a title and one secondary line. Search uses that line for the match.
func (a *App) agentHistorySessionRow(row ui.ListRow, p *project, session agents.RecordedSession, lang i18n.Language, inRail bool) {
	h := &a.agentsView.history
	key := agentSessionKey(session.Agent, session.SessionID)
	title := session.Title
	if title == "" {
		title = session.SessionID
	}
	tokens := a.agentTokens()
	row.Element.FillWidth().PadSides(8, 9, 8, 9).Gap(3).Radius(agentRadiusMD).
		Hover(ui.Look{}.Background(tokens.surfaceHover)).Children(func() {
		ui.Column(row.C).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(row.C).FillWidth().Height(18.75).Gap(2).Items(ui.Center).Children(func() {
				ui.Text(row.C, title).FontSize(12.5).Weight(gfx.WeightMedium).Color(tokens.textPrimary).
					Ellipsis().Grow(1).Shrink(1).MinWidth(0)
				more := ui.Button(row.C.Key("more"), i18n.Shared(lang, "desktop.agents.history.moreActions")).Icon(icons.Ellipsis).IconOnly().Ghost().
					Size(20, 20).Tooltip(i18n.Shared(lang, "desktop.agents.history.moreActions"))
				if h.menu == key {
					more = more.Background(a.colors.Active)
				}
				if more.Clicked() {
					row.C.After(func() { a.agentsView.history.menu = key })
				}
				a.agentHistorySessionMenu(row.C, p, more, session, lang, inRail)
			})
			if h.searching() {
				a.agentHistoryPreview(row.C, session, lang)
			} else {
				ui.Row(row.C.Part("meta")).FillWidth().Gap(6).Items(ui.Center).Height(18).Children(func() {
					ui.Icon(row.C, a.agentIcon(session.Agent)).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
					ui.Text(row.C, a.agentDisplayName(session.Agent)).FontSize(11).Weight(gfx.WeightRegular).
						Color(tokens.textMuted).Ellipsis().Shrink(1).MinWidth(0)
					ui.Text(row.C, agentCount(lang, agentCountMessages, session.MessageCount)).
						FontSize(11).Color(tokens.textMuted).Shrink(0)
					if session.SubagentCount > 0 {
						ui.Row(row.C.Key("subagents")).Shrink(0).Height(18).PadX(5).Gap(3).Radius(agentRadiusXS).Background(tokens.surface2).Items(ui.Center).Children(func() {
							ui.Text(row.C, agentCount(lang, agentCountSubagents, session.SubagentCount)).
								FontSize(10.5).Weight(gfx.WeightMedium).Color(tokens.accentText)
						})
					}
					if session.UpdatedAtMs > 0 {
						age := agentRelativeTime(lang, time.Now(), time.UnixMilli(session.UpdatedAtMs))
						ui.Text(row.C, i18n.SharedFormat(lang, "desktop.agents.history.metaAge", map[string]string{"age": age})).
							FontSize(11).Color(tokens.textMuted).Shrink(0)
					}
				})
			}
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
	ui.Menu(c.Part("menu"), anchor, &open, func(menu *ui.MenuItems) {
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

// agentHistoryPreview keeps the speaker and highlighted match on one line.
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
	query := h.searched
	text, strong, plain, mark := preview.text, a.colors.Text, a.colors.Text.WithAlpha(agentPreviewTextAlpha), a.colors.Selection
	ui.Row(c.Part("preview")).FillWidth().Height(lineHeight).Label(strings.TrimSpace(prefix + " " + preview.text)).Draw(func(ctx *ui.DrawContext) {
		if text == "" {
			return
		}
		canvas, r := ctx.Canvas, ctx.Rect
		bold := gfx.TextStyle{Size: size, Weight: gfx.WeightSemibold, Color: strong}
		regular := gfx.TextStyle{Size: size, Weight: gfx.WeightRegular, Color: plain}
		prefixWidth := canvas.TextWidthWeight(prefix, size, bold.Weight) + agentPreviewPrefixGap
		top := gfx.Rect{X: r.X, Y: r.Y, Width: r.Width, Height: lineHeight}
		canvas.LabelEllipsis(prefix, top, bold)
		top.X, top.Width = top.X+prefixWidth, max(0, top.Width-prefixWidth)
		if top.Width > 0 {
			canvas.LabelHighlighted(canvas.FitLine(text, size, regular.Weight, top.Width), top, regular, gfx.AlignLeft, query, mark)
		}
	})
}

// agentPreviewLineHeight is the height of a preview line in a font size.
func agentPreviewLineHeight(size float32) float32 {
	return float32(int(size*agentPreviewLineFactor + 0.99))
}

// agentCounted is what a count in the history counts.
type agentCounted uint8

const (
	agentCountMinutesAgo agentCounted = iota
	agentCountHoursAgo
	agentCountDaysAgo
	agentCountMessages
	agentCountSubagents
)

// agentCount says a count of what, in the singular for exactly one.
func agentCount(lang i18n.Language, what agentCounted, count uint64) string {
	n, one := strconv.FormatUint(count, 10), count == 1
	switch what {
	case agentCountMinutesAgo:
		if one {
			return i18n.SharedFormat(lang, "desktop.agents.history.minutesAgoOne", map[string]string{"count": n})
		}
		return i18n.SharedFormat(lang, "desktop.agents.history.minutesAgo", map[string]string{"count": n})
	case agentCountHoursAgo:
		if one {
			return i18n.SharedFormat(lang, "desktop.agents.history.hoursAgoOne", map[string]string{"count": n})
		}
		return i18n.SharedFormat(lang, "desktop.agents.history.hoursAgo", map[string]string{"count": n})
	case agentCountMessages:
		if one {
			return i18n.Shared(lang, "desktop.agents.history.messageCountOne")
		}
		return i18n.SharedFormat(lang, "desktop.agents.history.messageCount", map[string]string{"count": n})
	case agentCountSubagents:
		if one {
			return i18n.Shared(lang, "desktop.agents.history.subagentCountOne")
		}
		return i18n.SharedFormat(lang, "desktop.agents.history.subagentCount", map[string]string{"count": n})
	default:
		if one {
			return i18n.SharedFormat(lang, "desktop.agents.history.daysAgoOne", map[string]string{"count": n})
		}
		return i18n.SharedFormat(lang, "desktop.agents.history.daysAgo", map[string]string{"count": n})
	}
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
