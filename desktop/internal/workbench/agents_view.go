package workbench

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file draws the Agent tool window (agents.go keeps its state): the header's tabs and
// buttons, how to start a conversation, and the parts of a conversation its view
// (agents_chat_view.go) shares with it: a gap in the transcript, notices, the pending
// permission requests and the plan.

const (
	// agentToolOutputLines is how many lines of a tool call's output a row shows.
	agentToolOutputLines = 6
	// agentPlanLines is how many plan entries the unfolded plan card shows.
	agentPlanLines = 8
	// agentPermissionPlaces is how many files of a tool call the permission card names.
	agentPermissionPlaces = 3
	// agentPermissionRadius rounds the permission card, less than the prompt card it sits over.
	agentPermissionRadius = 12
	// agentPermissionFontSize is the size of the permission card's question.
	agentPermissionFontSize = 12.5
	// agentPermissionButtonHeight is the height of an answer to a permission request.
	agentPermissionButtonHeight = 27
	// agentMetaFontSize is the size of a count beside a title, such as which request of how
	// many waiting a card shows, and of a reply's time.
	agentMetaFontSize = 11
	// agentPlanHeadHeight is the height of the plan's head at the top of the prompt card.
	agentPlanHeadHeight = 30
	// agentPlanHeadInset is how far the hover of the plan's head stands in from the band's edges.
	agentPlanHeadInset = 3
	// agentPlanFontSize is the size of the plan's head and entries, and of an answer to a
	// permission request.
	agentPlanFontSize = 12
)

// agentsHeaderShown reports whether the header shows the Agent buttons: a local project is open
// and an agent is configured.
func (a *App) agentsHeaderShown(p *project) bool {
	return p != nil && p.remote == nil && a.agentKernel != nil && len(a.agentsView.catalog) > 0
}

// agentsSwitcherShown reports whether the header shows the switcher of the conversations in place
// of the window's name: it shows its buttons, the conversation tab is on and the window has at
// least one conversation (whether in the sidebar or in editor tabs).
func (a *App) agentsSwitcherShown(p *project) bool {
	return a.agentsHeaderShown(p) && a.agentsView.tab == agentsTabChat && len(a.agentsView.conversations) > 0
}

// chooseAgentsTab shows a tab; the History tab reads the changed session files the first time it
// shows, listing what was read before meanwhile.
func (a *App) chooseAgentsTab(p *project, tab agentsTab) {
	v := &a.agentsView
	if v.tab == tab {
		return
	}
	v.tab = tab
	if tab == agentsTabHistory && v.history.refreshedAt.IsZero() && !v.history.refreshing && len(v.readableAgents()) > 0 {
		a.performed("agents.history.open", surfaceButton)
		a.refreshAgentHistory(p)
	}
}

// agentsToolActions declares the header's buttons: the history, which the conversation gives way
// to while it is on; a new conversation, a menu of the agents when there are several; moving the
// shown conversation into an editor tab; and the menu of more, which opens an agent's CLI in a
// terminal, updates it, opens the AI management window, copies the session's ID and ends the
// session.
func (a *App) agentsToolActions(c ui.C, p *project) {
	v := &a.agentsView
	if a.agentKernel == nil || len(v.catalog) == 0 {
		return
	}
	lang := a.language()
	conversation := a.sidebarConversation()
	inHistory := v.tab == agentsTabHistory
	showLabels := a.agentShellLayout() >= agentLayoutTab
	ui.Row(c).Shrink(0).Items(ui.Center).Gap(3).Children(func() {
		historyLabel := i18n.Shared(lang, "desktop.agents.history")
		if _, hit := a.agentHeaderButton(c.Part("history"), historyLabel, icons.AgentHistory, agentHeaderLook{on: inHistory, wide: showLabels, text: historyLabel}); hit {
			c.After(func() {
				if inHistory {
					a.chooseAgentsTab(p, agentsTabChat)
				} else {
					a.chooseAgentsTab(p, agentsTabHistory)
				}
			})
		}
		label := i18n.Shared(lang, "desktop.agents.new")
		if len(v.catalog) == 1 {
			label = i18n.SharedFormat(lang, "desktop.agents.newSession", map[string]string{"agent": v.catalog[0].DisplayName})
		}
		startable := slices.ContainsFunc(v.catalog, a.canStartConversation)
		newButton, hit := a.agentHeaderButton(c.Part("new"), label, icons.AgentNew, agentHeaderLook{on: v.menu == agentsMenuNew, disabled: !startable, wide: showLabels, text: i18n.Shared(lang, "desktop.agents.new")})
		if hit {
			c.After(func() {
				if catalog := a.agentsView.catalog; len(catalog) == 1 {
					a.startConversation(p, catalog[0], "")
					return
				}
				v.menu, v.newMenuInSidebarList = agentsMenuNew, false
			})
		}
		// A menu that is not open declares nothing, so it takes no name.
		if v.menu == agentsMenuNew && !v.newMenuInSidebarList {
			a.agentsNewMenu(c.Part("new-menu"), p, newButton, nil)
		}
		if conversation != nil && !inHistory {
			count := ""
			if n := len(conversation.transcript.Files.Session); n > 0 {
				count = strconv.Itoa(n)
			}
			if _, hit := a.agentHeaderButton(c.Part("inspector"), i18n.Shared(lang, "desktop.agents.inspector.title"), icons.AgentInspector,
				agentHeaderLook{on: v.inspectorOpen, wide: showLabels, count: count}); hit {
				c.After(func() { v.inspectorOpen = !v.inspectorOpen })
			}
			if _, hit := a.agentHeaderButton(c.Part("open"), i18n.Shared(lang, "desktop.agents.openInEditor"), icons.AgentOpenTab,
				agentHeaderLook{wide: showLabels, iconSize: 13, text: i18n.Shared(lang, "desktop.agents.header.openTab")}); hit {
				c.After(func() { a.openAgentTab(p, conversation) })
			}
		}
		if a.aiWindow != nil || conversation != nil || slices.ContainsFunc(v.catalog, func(agent agents.CatalogAgent) bool { return agent.HasForm("terminal") || agent.Update != nil }) {
			more, hit := a.agentHeaderButton(c.Part("more"), i18n.Shared(lang, "desktop.agents.more"), icons.AgentMore, agentHeaderLook{on: v.menu == agentsMenuMore, wide: showLabels})
			if hit {
				c.After(func() { a.agentsView.menu = agentsMenuMore })
			}
			if v.menu == agentsMenuMore {
				a.agentsMoreMenu(c.Part("more-menu"), p, more, conversation, agentsMenuMore)
			}
		}
	})
}

// agentsNewMenu declares the agents a new conversation can start with under anchor, while it
// is open: the header's button, which starts it in the tool window, or, for owner, the button
// of its editor tab's rail, which starts it in an editor tab of its own.
func (a *App) agentsNewMenu(c ui.C, p *project, anchor ui.Box, owner *agentConversation) {
	v := &a.agentsView
	if owner == nil && v.menu != agentsMenuNew || owner != nil && (v.menu != agentsMenuTabNew || v.menuFor != owner) {
		return
	}
	open := true
	ui.Menu(c, anchor, &open, func(menu *ui.MenuItems) {
		for _, agent := range v.catalog {
			if menu.Item(agent.DisplayName).Disabled(!a.canStartConversation(agent)).Clicked() {
				c.After(func() {
					a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil
					a.startConversationIn(p, agent, "", owner != nil)
				})
			}
		}
	})
	if !open {
		v.menu, v.menuFor = agentsMenuNone, nil
	}
}

// agentsMoreMenu declares, under anchor while menu which is open, for each agent opening its CLI
// in a terminal and updating it, then opening the AI management window, then, for the
// conversation shown, copying its session's ID and ending the session. which is the tool window header's menu, or the menu of the editor tab of
// conversation.
func (a *App) agentsMoreMenu(c ui.C, p *project, anchor ui.Box, conversation *agentConversation, which agentsMenu) {
	v := &a.agentsView
	if v.menu != which || which == agentsMenuTab && v.menuFor != conversation {
		return
	}
	lang := a.language()
	open := true
	spec := ui.PopoverSpec{Align: ui.End, AlignOffset: 32, Offset: 5, Width: 228, Padding: 5, ConsumeOutsidePress: true}
	closed := a.agentPopover(c, anchor, &open, spec, func() {
		t := a.agentTokens()
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			item := func(key, label, detail string, disabled, danger bool, action func()) {
				ink := t.textPrimary
				if danger {
					ink = t.dangerText
				}
				button := ui.ButtonBase(c.Key(key), label).FillWidth().Height(30.5).PadSides(0, 8, 0, 8).Gap(8).Radius(agentRadiusSM).Items(ui.Center).
					Disabled(disabled).Hover(ui.Look{}.Background(t.surfaceHover))
				button.Children(func() {
					ui.Text(c, label).FontSize(12).Weight(gfx.WeightMedium).Color(ink).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
					if detail != "" {
						ui.Text(c, detail).Mono().FontSize(10).Color(t.textMuted).Shrink(0)
					}
				})
				if button.Clicked() {
					c.After(action)
				}
			}
			listed := false
			for _, agent := range v.catalog {
				if !agent.HasForm("terminal") && agent.Update == nil {
					continue
				}
				if listed {
					ui.Divider(c)
				}
				listed = true
				if agent.HasForm("terminal") {
					item("terminal-"+agent.Key(), i18n.SharedFormat(lang, "desktop.agents.openTerminal", map[string]string{"agent": agent.DisplayName}), "", !agent.MayRun, false, func() { a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil; a.openAgentTerminal(p, agent) })
				}
				if agent.Update != nil {
					item("update-"+agent.Key(), i18n.SharedFormat(lang, "desktop.agents.updateCli", map[string]string{"agent": agent.DisplayName}), "", !agent.MayRun, false, func() { a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil; a.updateAgent(p, agent) })
				}
			}
			if a.aiWindow != nil {
				listed = true
				item("manage", i18n.Shared(lang, "desktop.agents.manage"), "", false, false, func() {
					a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil
					a.performed("agents.manage", surfaceMenu)
					a.openAIWindow(aiwindow.PageLast)
				})
			}
			if conversation != nil {
				if listed {
					ui.Row(c).FillWidth().Height(1).MarginTop(4).MarginBottom(4).Background(t.borderSubtle)
				}
				if session := conversation.transcript.AgentSessionID; session != "" {
					item("copy-session", i18n.Shared(lang, "desktop.agents.history.copySessionID"), session[:min(len(session), 8)], false, false, func() { a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil; a.copyAgentText(session) })
				}
				item("close-session", i18n.Shared(lang, "desktop.agents.closeSession"), "", conversation.busy, true, func() {
					a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil
					a.closeConversation(p, conversation)
				})
			}
		})
	})
	if closed {
		v.menu, v.menuFor = agentsMenuNone, nil
	}
}

// agentDisplayName is the name of a configured agent by key, the key when it is gone.
func (a *App) agentDisplayName(key string) string {
	for _, agent := range a.agentsView.catalog {
		if agent.Key() == key {
			return agent.DisplayName
		}
	}
	return key
}

// agentsPanel declares the body of the Agent tool window.
func (a *App) agentsPanel(c ui.C, p *project) {
	v := &a.agentsView
	lang := a.language()
	switch {
	case p == nil:
		a.panelMessage(c, i18n.Shared(lang, "desktop.agents.noProject"), a.colors.Subtle)
	case a.agentKernel == nil:
		a.panelMessage(c, i18n.Shared(lang, "desktop.agents.unavailable"), a.colors.Subtle)
	case !v.configured:
		a.panelMessage(c, i18n.Shared(lang, "desktop.agents.loading"), a.colors.Subtle)
	case len(v.catalog) == 0:
		a.agentsEmpty(c)
	case v.tab == agentsTabHistory:
		ui.Column(c).Fill().Children(func() {
			a.agentsHistoryPanel(c, p, false)
		})
	default:
		a.agentsChat(c, p)
	}
}

// agentsEmpty says that no installed plugin declares an agent and leads to the marketplace.
func (a *App) agentsEmpty(c ui.C) {
	lang := a.language()
	ui.Column(c).Fill().Center().Gap(10).PadX(shellContentPad).Children(func() {
		ui.Paragraph(c, i18n.Shared(lang, "desktop.agents.empty"), 4).FillWidth().TextCenter().Color(a.colors.Subtle)
		if ui.Button(c.Key("marketplace"), i18n.Shared(lang, "desktop.agents.openMarketplace")).Outline().Clicked() {
			c.After(func() { a.openSettingsPage(surfaceButton, settingsMarketplace) })
		}
	})
}

// agentsChat declares the Chat tab: the shown sidebar conversation, a directory of active
// editor-tab conversations when every open conversation lives in the editor area, or how to
// start a new conversation.
func (a *App) agentsChat(c ui.C, p *project) {
	v := &a.agentsView
	lang := a.language()
	conversation := a.sidebarConversation()
	if conversation == nil {
		if editorList := a.editorConversations(); len(editorList) > 0 {
			a.agentsEditorSessionsOverview(c, p, editorList)
			return
		}
		ui.Column(c).Fill().Center().Gap(10).PadX(shellContentPad).Children(func() {
			message := i18n.Shared(lang, "desktop.agents.noConversation")
			if v.starting() {
				message = i18n.Shared(lang, "desktop.agents.starting")
			}
			ui.Paragraph(c, message, 3).FillWidth().TextCenter().Color(a.colors.Subtle)
			if v.starting() {
				return
			}
			unable := false
			for i, agent := range v.catalog {
				start := ui.Button(c.KeyInt(i), i18n.SharedFormat(lang, "desktop.agents.newSession", map[string]string{"agent": agent.DisplayName})).
					Outline().Disabled(!a.canStartConversation(agent))
				if start.Clicked() {
					c.After(func() { a.startConversation(p, agent, "") })
				}
				unable = unable || !agent.MayRun || !agent.HasMode("native") || !agent.HasForm("conversation")
			}
			if len(v.catalog) == 1 && a.canStartConversation(v.catalog[0]) {
				if ui.Button(c.Key("new-editor"), i18n.Shared(lang, "desktop.agents.newInEditor")).Ghost().Clicked() {
					agent := v.catalog[0]
					c.After(func() { a.startConversationIn(p, agent, "", true) })
				}
			}
			if unable {
				ui.Paragraph(c, i18n.Shared(lang, "desktop.agents.noNativeMode"), 3).FillWidth().TextCenter().Color(a.colors.Subtle)
			}
		})
		return
	}
	ui.Column(c).Fill().Children(func() {
		a.agentChatBody(c, p, conversation, false)
	})
}

// The sidebar .agent-stream padding, probe 31.
const (
	agentEditorListPadTop    = 14
	agentEditorListPadRight  = 14
	agentEditorListPadBottom = 26
	agentEditorListPadLeft   = 22
)

// agentsEditorSessionsOverview lists editor conversations with jump and dock-back controls
// when the sidebar has no conversation of its own.
func (a *App) agentsEditorSessionsOverview(c ui.C, p *project, sessions []*agentConversation) {
	v := &a.agentsView
	lang, tokens := a.language(), a.agentTokens()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	ui.Scroll(c.Part("editor-sessions")).Scrollbars().Fill().Items(ui.Center).
		PadSides(agentEditorListPadTop, agentEditorListPadRight, agentEditorListPadBottom, agentEditorListPadLeft).Children(func() {
		ui.Column(c.Part("editor-sessions-content")).FillWidth().MaxWidth(460).PadSides(20, 14, 20, 14).Gap(12).Children(func() {
			ui.Column(c.Part("intro")).FillWidth().Gap(6).Children(func() {
				ui.Wrap(c, i18n.Shared(lang, "desktop.agents.editorList.heading")).FillWidth().FontSize(13).
					Weight(gfx.WeightSemibold).Color(tokens.textPrimary).LineHeight(19.5)
				ui.Wrap(c, i18n.Shared(lang, "desktop.agents.editorList.hint")).FillWidth().FontSize(12).
					Color(tokens.textSecondary).LineHeight(18).Width(320).MaxLines(2)
			})
			for i, each := range sessions {
				key := c.KeyInt(i)
				title := agentConversationTitle(each)
				card := ui.ButtonBase(key, title).FillWidth().Radius(agentRadiusMD).Border(1, tokens.borderSubtle).
					Background(tokens.elevated).PadSides(10, 11, 10, 11).Gap(10).Items(ui.Center).Justify(ui.Between).
					Tooltip(i18n.Shared(lang, "desktop.agents.focusTab")).Hover(ui.Look{}.Background(tokens.surface).Border(tokens.accentBorder)).
					Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
				dock := false
				card.Children(func() {
					working := each.transcript.ActiveTurn != 0 || each.continuing
					attention := conversationAttention(each)
					var sub string
					switch {
					case attention == agentAttentionNeedsUser:
						sub = i18n.SharedFormat(lang, "desktop.agents.editorList.subNeedsUser", map[string]string{"agent": each.agent.DisplayName})
					case working:
						sub = i18n.SharedFormat(lang, "desktop.agents.editorList.subWorking", map[string]string{"agent": each.agent.DisplayName})
					case attention == agentAttentionPaused:
						sub = i18n.SharedFormat(lang, "desktop.agents.editorList.subPaused", map[string]string{"agent": each.agent.DisplayName})
					default:
						sub = i18n.SharedFormat(lang, "desktop.agents.editorList.subTab", map[string]string{"agent": each.agent.DisplayName})
					}
					ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(9).Items(ui.Center).Children(func() {
						if working {
							ui.Spinner(c).Size(12, 12)
						} else {
							a.agentBadge(c, each.agent.Key())
						}
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
							ui.Text(c, title).FillWidth().FontSize(12.5).Weight(gfx.WeightMedium).
								Color(tokens.textPrimary).LineHeight(18.75).Ellipsis()
							ui.Text(c, sub).FillWidth().FontSize(11).Color(tokens.textMuted).LineHeight(16.5).Ellipsis()
						})
					})
					_, dock = a.agentHeaderButton(key.Part("dock"), i18n.Shared(lang, "desktop.agents.editorList.dockBack"), icons.ArrowDownLeft, agentHeaderLook{})
				})
				if dock {
					c.After(func() { a.dockAgentTab(p, each) })
				} else if card.Clicked() {
					c.After(func() { a.openAgentTab(p, each) })
				}
			}
			if v.starting() {
				ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Justify(ui.Center).PadY(4).Children(func() {
					ui.Spinner(c).Size(12, 12)
					ui.Text(c, i18n.Shared(lang, "desktop.agents.starting")).FontSize(11).Color(tokens.textMuted)
				})
				return
			}
			label := i18n.Shared(lang, "desktop.agents.editorList.newInSidebar")
			anchor, clicked := a.agentButtonBox(c.Part("start"), agentButtonSecondary, label, agentButtonStyle{
				fillWidth: true, marginTop: 4, disabled: !slices.ContainsFunc(v.catalog, a.canStartConversation),
			})
			if clicked {
				c.After(func() { v.menu, v.newMenuInSidebarList = agentsMenuNew, true })
			}
			if v.menu == agentsMenuNew && v.newMenuInSidebarList {
				a.agentsNewMenu(c.Part("new-menu"), p, anchor, nil)
			}
		})
	})
}

// agentGapRow says that the transcript is not whole: Core lost some events, or the oldest
// rows were dropped to keep the transcript bounded.
func (a *App) agentGapRow(c ui.C, lang i18n.Language, t *agents.Transcript) {
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		if t.Missed {
			ui.Wrap(c, i18n.Shared(lang, "desktop.agents.missed")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning)
		}
		if t.Dropped > 0 {
			ui.Wrap(c, i18n.SharedFormat(lang, "desktop.agents.dropped", map[string]string{"count": strconv.Itoa(t.Dropped)})).
				FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		}
	})
}

// agentNoticeText is what a notice without text says: why a turn did not complete, or the
// backend's code as it is.
func agentNoticeText(lang i18n.Language, code string) string {
	switch code {
	case "cancelled":
		return i18n.Shared(lang, "desktop.agents.turnEnded.cancelled")
	case "maxTokens":
		return i18n.Shared(lang, "desktop.agents.turnEnded.maxTokens")
	case "maxTurns":
		return i18n.Shared(lang, "desktop.agents.turnEnded.maxTurns")
	case "refused":
		return i18n.Shared(lang, "desktop.agents.turnEnded.refused")
	case "failed":
		return i18n.Shared(lang, "desktop.agents.turnEnded.failed")
	}
	return code
}

// agentToolStatus is the words of a tool call's state.
func agentToolStatus(lang i18n.Language, status string) string {
	switch status {
	case "pending":
		return i18n.Shared(lang, "desktop.agents.toolStatus.pending")
	case "inProgress":
		return i18n.Shared(lang, "desktop.agents.toolStatus.inProgress")
	case "completed":
		return i18n.Shared(lang, "desktop.agents.toolStatus.completed")
	case "failed":
		return i18n.Shared(lang, "desktop.agents.toolStatus.failed")
	}
	return status
}

// lastLines keeps the last n lines of text; a line break that ends the text starts no line.
func lastLines(text string, n int) string {
	text = strings.TrimRight(text, "\n")
	end := len(text)
	for i := len(text) - 1; i >= 0; i-- {
		if text[i] == '\n' {
			n--
			if n == 0 {
				return text[i+1 : end]
			}
		}
	}
	return text
}

// agentPending declares the permission request waiting first for the user as a card over the
// prompt card, as Claude Desktop asks: who asks, the tool call with the files it touches, and a
// row for each answer the agent offers, the first one marked as the one to take. Requests that
// wait behind it are counted in its corner and come up as it is answered.
func (a *App) agentPending(c ui.C, p *project, conversation *agentConversation) {
	t := conversation.transcript
	if len(t.Pending) == 0 {
		return
	}
	request := t.Pending[0]
	lang := a.language()
	small := a.theme.Metrics.FontSizeS
	kind, title := "", request.Title
	var places []agents.ToolLocation
	var changing *agents.Entry
	if call := t.ToolCall(request.Turn, request.ToolCallID); call != nil {
		kind, places = call.ToolKind, call.Locations
		if title == "" {
			title = call.Title
		}
		if call.Diff != nil {
			copied := *call
			changing = &copied
		}
	}
	tones := a.agentTones()
	ui.Column(c).FillWidth().Shrink(0).PadSides(4, 12, 6, 12).Children(func() {
		ui.Column(c).FillWidth().Radius(agentPermissionRadius).Border(1, tones.lineStrong).Background(tones.surface1).
			Shadow(gfx.ShadowSM).PadX(12).PadY(10).Gap(8).Children(func() {
			ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Icon(c, icons.ShieldCheck).Size(14, 14).Color(tones.accentText).Shrink(0)
				ui.Wrap(c, i18n.SharedFormat(lang, "desktop.agents.permission.ask", map[string]string{"agent": conversation.agent.DisplayName})).
					FontSize(agentPermissionFontSize).Weight(gfx.WeightSemibold).Color(a.colors.Text).Grow(1).Shrink(1).MinWidth(0)
				ui.Text(c, "1/"+strconv.Itoa(len(t.Pending))).FontSize(agentMetaFontSize).Color(a.colors.Subtle).Shrink(0)
			})
			ui.Row(c.Part("call")).FillWidth().Gap(7).Items(ui.Start).PadX(9).PadY(6).Radius(8).
				Background(a.colors.Editor).Border(1, tones.line).Children(func() {
				ui.Icon(c, agentToolIcon(kind)).Size(13, 13).Color(a.colors.Subtle).Shrink(0).MarginTop(2)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
					ui.Wrap(c, title).FontSize(agentCommandFontSize).Mono().Color(a.colors.Text).FillWidth()
					for i, place := range places {
						if i == agentPermissionPlaces {
							ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.permission.morePlaces",
								map[string]string{"count": strconv.Itoa(len(places) - i)})).FontSize(small).Color(a.colors.Subtle)
							break
						}
						ui.Text(c, agentShownPath(p, place.Path)).FontSize(small).Color(a.colors.Subtle).Ellipsis().FillWidth()
					}
				})
			})
			if changing != nil {
				// The change the call would make, before the user answers.
				a.agentPermissionDiff(c.Part("change"), p, lang, conversation, *changing)
			}
			ui.Flow(c.Part("options")).FillWidth().Gap(6).LineGap(6).Children(func() {
				first := agentFirstAllow(request.Options)
				for j, option := range request.Options {
					if a.agentPermissionOption(c.KeyInt(j), lang, option, j == first, conversation.answering != "") {
						permission, choice := request.Permission, option.ID
						c.After(func() { a.answerPermission(p, conversation, permission, choice) })
					}
				}
			})
		})
	})
}

// agentFirstAllow is the index of the first option that allows the call, the answer the card
// marks; -1 when the agent offers none.
func agentFirstAllow(options []agents.PermissionOption) int {
	for i, option := range options {
		if strings.HasPrefix(option.OptionKind, "allow") {
			return i
		}
	}
	return -1
}

// agentPermissionOption declares one answer to a permission request as a button in the card's
// row of answers: a mark of what it does and its words, the agent's own wording in its tooltip
// when they differ. The marked answer is the theme's primary button; an answer that rejects is
// quiet and turns to the danger color under the pointer; any other is outlined. It reports a
// click.
func (a *App) agentPermissionOption(c ui.C, lang i18n.Language, option agents.PermissionOption, marked, disabled bool) bool {
	tones := a.agentTones()
	label := permissionOptionLabel(lang, option)
	var icon gfx.Icon
	shown := true
	switch option.OptionKind {
	case "allowOnce":
		icon = icons.Check
	case "allowAlways":
		icon = icons.CircleCheck
	case "rejectOnce", "rejectAlways":
		icon = icons.X
	default:
		shown = false
	}
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	button := ui.ButtonBase(c, label).Height(agentPermissionButtonHeight).PadX(11).Gap(5).Radius(7).Items(ui.Center).
		Shrink(1).MinWidth(0).Disabled(disabled).Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	ink, rejecting := a.colors.Text, false
	switch {
	case marked:
		// The theme's primary button, as the answer to take.
		rest := components.ButtonRecipe(a.theme, components.ButtonDefault, gfx.State{})
		hover := components.ButtonRecipe(a.theme, components.ButtonDefault, gfx.State{Hovered: true})
		pressed := components.ButtonRecipe(a.theme, components.ButtonDefault, gfx.State{Pressed: true})
		ink = rest.Foreground
		button = button.Background(rest.Background).Border(1, rest.Background).
			Hover(ui.Look{}.Background(hover.Background).Border(hover.Background)).
			Pressed(ui.Look{}.Background(pressed.Background).Border(pressed.Background))
	case strings.HasPrefix(option.OptionKind, "reject"):
		ink, rejecting = a.colors.Subtle, true
		button = button.Hover(ui.Look{}.Background(tones.dangerSoft)).Pressed(ui.Look{}.Background(tones.dangerSoft))
	default:
		button = button.Background(a.colors.Editor).Border(1, tones.lineStrong).
			Hover(ui.Look{}.Background(tones.surface2)).Pressed(ui.Look{}.Background(tones.active))
	}
	if label != option.Label {
		// The agent's own wording says what the choice covers, such as remembering it only for
		// this session.
		button = button.Tooltip(option.Label)
	}
	button.Children(func() {
		var mark ui.Box
		if shown {
			mark = ui.Icon(c, icon).Size(13, 13).Color(ink).Shrink(0)
		}
		words := ui.Text(c, label).FontSize(agentPlanFontSize).Weight(gfx.WeightMedium).Color(ink).Ellipsis().Shrink(1).MinWidth(0)
		if rejecting {
			// A rejection turns to the danger color with its button.
			if shown {
				mark.StateFrom(button).Hover(ui.Look{}.Color(tones.danger))
			}
			words.StateFrom(button).Hover(ui.Look{}.Color(tones.danger))
		}
	})
	return button.Clicked()
}

// permissionOptionLabel is the button text of a permission option: the translation of its
// kind (the contract allows these four), or the agent's own label for any other kind.
func permissionOptionLabel(lang i18n.Language, option agents.PermissionOption) string {
	switch option.OptionKind {
	case "allowOnce":
		return i18n.Shared(lang, "desktop.agents.option.allowOnce")
	case "allowAlways":
		return i18n.Shared(lang, "desktop.agents.option.allowAlways")
	case "rejectOnce":
		return i18n.Shared(lang, "desktop.agents.option.rejectOnce")
	case "rejectAlways":
		return i18n.Shared(lang, "desktop.agents.option.rejectAlways")
	}
	return option.Label
}

// agentPlanCap declares the agent's latest plan at the top of the prompt card: a head with how
// many entries are done and the entry in progress; unfolded, below a rule, the first entries,
// each marked done, in progress or waiting, the done ones struck through. The head folds and
// unfolds it. It reports whether there is a plan, which the card rules off from the prompt.
func (a *App) agentPlanCap(c ui.C, conversation *agentConversation) bool {
	plan := conversation.transcript.Plan
	if len(plan) == 0 {
		return false
	}
	lang := a.language()
	tones := a.agentTones()
	done, current := 0, -1
	for i, entry := range plan {
		switch entry.Status {
		case "completed":
			done++
		case "inProgress":
			if current < 0 {
				current = i
			}
		}
	}
	open := conversation.planOpen
	// The cap has no fill of its own and its head's hover is a rounded inset: the card rounds
	// only its own corners and clips to its rectangle, so a fill reaching its edge would square
	// them off.
	ui.Column(c).FillWidth().Shrink(0).Children(func() {
		tip := i18n.Shared(lang, "desktop.agents.plan.show")
		if open {
			tip = i18n.Shared(lang, "desktop.agents.plan.hide")
		}
		title := i18n.Shared(lang, "desktop.agents.plan.title")
		var head ui.Box
		ui.Column(c).FillWidth().Pad(agentPlanHeadInset).Children(func() {
			head = ui.ButtonBase(c.Part("head"), title).FillWidth().Height(agentPlanHeadHeight - 2*agentPlanHeadInset).
				PadX(12 - agentPlanHeadInset).Gap(6).Radius(agentComposerRadius - 1 - agentPlanHeadInset).Items(ui.Center).
				Hover(ui.Look{}.Background(tones.hover)).Pressed(ui.Look{}.Background(tones.active)).Tooltip(tip)
			head.Children(func() {
				ui.Icon(c, icons.CircleCheck).Size(13, 13).Color(a.colors.Success).Shrink(0)
				ui.Text(c, title).FontSize(agentPlanFontSize).Weight(gfx.WeightSemibold).Color(a.colors.Text).Shrink(0)
				ui.Text(c, strconv.Itoa(done)+"/"+strconv.Itoa(len(plan))).FontSize(agentPlanFontSize).Color(a.colors.Subtle).Shrink(0)
				if current >= 0 {
					ui.Text(c, plan[current].Content).FontSize(agentPlanFontSize).Color(a.colors.Subtle).Ellipsis().
						Grow(1).Shrink(1).MinWidth(0)
				} else {
					ui.Spacer(c)
				}
				icon := icons.ChevronUp
				if open {
					icon = icons.ChevronDown
				}
				ui.Icon(c, icon).Size(12, 12).Color(a.colors.Subtle).Shrink(0)
			})
		})
		if head.Clicked() {
			c.After(func() { conversation.planOpen = !open })
		}
		if open {
			ui.Divider(c).Background(tones.line)
			ui.Column(c.Part("entries")).FillWidth().PadSides(4, 12, 9, 12).Gap(4).Children(func() {
				for i, entry := range plan {
					if i == agentPlanLines {
						ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.plan.more",
							map[string]string{"count": strconv.Itoa(len(plan) - i)})).FontSize(agentPlanFontSize).
							Color(a.colors.Subtle).PadX(19)
						break
					}
					ui.Row(c.KeyInt(i)).FillWidth().Gap(7).Items(ui.Start).Children(func() {
						ui.Row(c).Height(agentPlanFontSize * 1.4).Items(ui.Center).Shrink(0).Children(func() {
							a.agentPlanMark(c, entry.Status)
						})
						color := a.colors.Text
						if entry.Status == "completed" {
							color = a.colors.Subtle
						}
						line := ui.Paragraph(c, entry.Content, 2).FontSize(agentPlanFontSize).LineHeight(1.4).Color(color).
							Grow(1).Shrink(1).MinWidth(0)
						if entry.Status == "completed" {
							line.Strike()
						}
					})
				}
			})
		}
	})
	return true
}

// agentPlanMark declares the mark of a plan entry: a check for one done, a spinning circle for
// the one in progress and an empty ring for one waiting.
func (a *App) agentPlanMark(c ui.C, status string) {
	switch status {
	case "completed":
		ui.Icon(c, icons.CircleCheck).Size(12, 12).Color(a.colors.Success).Shrink(0)
	case "inProgress":
		ui.Icon(c, icons.LoaderCircle).Size(12, 12).Color(a.colors.Accent).Shrink(0)
	default:
		ui.Row(c).Size(12, 12).Radius(6).Border(1.5, a.colors.Subtle).Shrink(0)
	}
}

// compactCount writes a count as 1234, 12.3K or 1.2M.
func compactCount(count uint64) string {
	switch {
	case count >= 1_000_000:
		return strconv.FormatFloat(float64(count)/1_000_000, 'f', 1, 64) + "M"
	case count >= 10_000:
		return strconv.FormatFloat(float64(count)/1_000, 'f', 1, 64) + "K"
	}
	return strconv.FormatUint(count, 10)
}

// canResume reports whether a recorded session's agent can start a conversation now.
func (a *App) canResume(pluginID, agentID string) bool {
	for _, agent := range a.agentsView.catalog {
		if agent.PluginID == pluginID && agent.AgentID == agentID {
			return a.canStartConversation(agent)
		}
	}
	return false
}
