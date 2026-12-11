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
	agentPlanFontSize = 11.5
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
	ui.Row(c).Shrink(0).Items(ui.Center).Gap(2).Children(func() {
		if _, hit := a.toolIconButton(c.Part("history"), i18n.Shared(lang, "desktop.agents.history"), icons.History, inHistory, false); hit {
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
		newButton, hit := a.toolIconButton(c.Part("new"), label, icons.Plus, v.menu == agentsMenuNew, !startable)
		if hit {
			c.After(func() {
				if catalog := a.agentsView.catalog; len(catalog) == 1 {
					a.startConversation(p, catalog[0], "")
					return
				}
				a.agentsView.menu = agentsMenuNew
			})
		}
		// A menu that is not open declares nothing, so it takes no name.
		if v.menu == agentsMenuNew {
			a.agentsNewMenu(c.Part("new-menu"), p, newButton, nil)
		}
		if conversation != nil && !inHistory {
			if _, hit := a.toolIconButton(c.Part("open"), i18n.Shared(lang, "desktop.agents.openInEditor"), icons.ArrowUpRight, false, false); hit {
				c.After(func() { a.openAgentTab(p, conversation) })
			}
		}
		if a.aiWindow != nil || conversation != nil || slices.ContainsFunc(v.catalog, func(agent agents.CatalogAgent) bool { return agent.HasForm("terminal") || agent.Update != nil }) {
			more, hit := a.toolIconButton(c.Part("more"), i18n.Shared(lang, "desktop.agents.more"), icons.Ellipsis, v.menu == agentsMenuMore, false)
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
	if owner == nil && v.menu != agentsMenuNew || owner != nil && (v.menu != agentsMenuRailNew || v.menuFor != owner) {
		return
	}
	open := true
	ui.Menu(c, anchor, &open, func(menu *ui.MenuItems) {
		for _, agent := range v.catalog {
			if menu.Item(agent.DisplayName).Disabled(!a.canStartConversation(agent)).Clicked() {
				c.After(func() {
					a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil
					if owner != nil {
						owner.drawer = agentDrawerNone
					}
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
	ui.Menu(c, anchor, &open, func(menu *ui.MenuItems) {
		listed := false
		for _, agent := range v.catalog {
			if !agent.HasForm("terminal") && agent.Update == nil {
				continue
			}
			if listed {
				menu.Separator()
			}
			listed = true
			if agent.HasForm("terminal") {
				if menu.Item(i18n.SharedFormat(lang, "desktop.agents.openTerminal", map[string]string{"agent": agent.DisplayName})).Disabled(!agent.MayRun).Clicked() {
					c.After(func() {
						a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil
						a.openAgentTerminal(p, agent)
					})
				}
			}
			if agent.Update != nil {
				if menu.Item(i18n.SharedFormat(lang, "desktop.agents.updateCli", map[string]string{"agent": agent.DisplayName})).Disabled(!agent.MayRun).Clicked() {
					c.After(func() {
						a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil
						a.updateAgent(p, agent)
					})
				}
			}
		}
		if a.aiWindow != nil {
			if listed {
				menu.Separator()
			}
			listed = true
			if menu.Item(i18n.Shared(lang, "desktop.agents.manage")).Icon(icons.Bot).Clicked() {
				c.After(func() {
					a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil
					a.performed("agents.manage", surfaceMenu)
					a.openAIWindow(aiwindow.PageLast)
				})
			}
		}
		if conversation == nil {
			return
		}
		if listed {
			menu.Separator()
		}
		if session := conversation.transcript.AgentSessionID; session != "" {
			if menu.Item(i18n.Shared(lang, "desktop.agents.history.copySessionID")).Icon(icons.Copy).Clicked() {
				c.After(func() {
					a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil
					a.copyAgentText(session)
				})
			}
		}
		if menu.Item(i18n.Shared(lang, "desktop.agents.closeSession")).Icon(icons.Trash2).Destructive().Disabled(conversation.busy).Clicked() {
			c.After(func() {
				a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil
				a.closeConversation(p, conversation)
			})
		}
	})
	if !open {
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
		a.agentsHistoryPanel(c, p, false)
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
	a.agentChatBody(c, p, conversation, false)
}

// agentsEditorSessionsOverview lists the open editor-tab conversations in the sidebar when
// every conversation has been moved into the editor area, with one-click jump and dock-back
// controls plus quick buttons to start a new conversation.
func (a *App) agentsEditorSessionsOverview(c ui.C, p *project, sessions []*agentConversation) {
	v := &a.agentsView
	lang := a.language()
	tones := a.agentTones()
	small := a.theme.Metrics.FontSizeS
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	ui.Scroll(c.Part("editor-sessions")).Scrollbars().Fill().Pad(12).Gap(10).Children(func() {
		ui.Wrap(c, i18n.Shared(lang, "desktop.agents.allInEditor")).FontSize(small).Color(a.colors.Subtle).FillWidth()
		ui.Column(c.Part("list")).FillWidth().Gap(4).Children(func() {
			for i, each := range sessions {
				title := agentConversationTitle(each)
				ui.Row(c.KeyInt(i)).FillWidth().Radius(8).Border(1, tones.line).Background(tones.surface1).
					PadSides(6, 6, 6, 9).Gap(6).Items(ui.Center).Children(func() {
					jump := ui.ButtonBase(c.Part("jump"), title).Grow(1).Shrink(1).MinWidth(0).Radius(6).
						PadSides(2, 4, 2, 0).Gap(6).Items(ui.Center).Tooltip(i18n.Shared(lang, "desktop.agents.focusTab")).
						Hover(ui.Look{}.Background(tones.hover)).Pressed(ui.Look{}.Background(tones.active)).
						Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
					jump.Children(func() {
						att := conversationAttention(each)
						switch {
						case att == agentAttentionNeedsUser:
							ui.Row(c).Size(8, 8).Radius(4).Background(a.colors.Warning).Shrink(0)
						case each.transcript.ActiveTurn != 0 || each.continuing:
							ui.Spinner(c).Size(12, 12)
						default:
							ui.Icon(c, a.agentIcon(each.agent.Key())).Size(13, 13).Color(a.colors.Text).Shrink(0)
						}
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
							ui.Text(c, title).FontSize(12.5).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().FillWidth()
							sub := each.agent.DisplayName
							switch att {
							case agentAttentionNeedsUser:
								sub += " · " + i18n.Shared(lang, "desktop.agents.attention.needsUser")
							case agentAttentionPaused:
								sub += " · " + i18n.Shared(lang, "desktop.agents.attention.paused")
							}
							ui.Text(c, sub).FontSize(small - 0.5).Color(a.colors.Subtle).Ellipsis().FillWidth()
						})
					})
					if jump.Clicked() {
						target := each
						c.After(func() { a.openAgentTab(p, target) })
					}
					if _, hit := a.toolIconButton(c.Part("dock"), i18n.Shared(lang, "desktop.agents.moveToSidebar"), icons.ArrowDownLeft, false, false); hit {
						target := each
						c.After(func() { a.dockAgentTab(p, target) })
					}
				})
			}
		})
		if v.starting() {
			ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Justify(ui.Center).PadY(4).Children(func() {
				ui.Spinner(c).Size(12, 12)
				ui.Text(c, i18n.Shared(lang, "desktop.agents.starting")).FontSize(small).Color(a.colors.Subtle)
			})
			return
		}
		ui.Flow(c.Part("start")).FillWidth().Gap(6).LineGap(6).Children(func() {
			for i, agent := range v.catalog {
				if !a.canStartConversation(agent) {
					continue
				}
				if ui.Button(c.KeyInt(i), i18n.SharedFormat(lang, "desktop.agents.newSession", map[string]string{"agent": agent.DisplayName})).Outline().Clicked() {
					chosen := agent
					c.After(func() { a.startConversation(p, chosen, "") })
				}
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
	command, title := "", request.Title
	var places []agents.ToolLocation
	var changing *agents.Entry
	if call := t.ToolCall(request.Turn, request.ToolCallID); call != nil {
		command, places = call.Command, call.Locations
		if title == "" {
			title = call.Title
		}
		if call.Diff != nil {
			copied := *call
			changing = &copied
		}
	}
	tokens := a.agentTokens()
	ui.Column(c).FillWidth().Shrink(0).Radius(agentRadiusLG).Border(1, tokens.warningBorder).
		Background(tokens.elevated).Clip().Shadow(gfx.ShadowSM).Children(func() {
		ui.Row(c).FillWidth().MinHeight(34).PadX(11).PadY(8).Gap(6).Items(ui.Center).Background(tokens.warningSoft).Children(func() {
			ui.Icon(c, icons.AgentShieldCheck).Size(13, 13).Color(tokens.warningText).Shrink(0)
			ui.Wrap(c, i18n.SharedFormat(lang, "desktop.agents.permission.ask", map[string]string{"agent": conversation.agent.DisplayName})).
				FontSize(12).Weight(gfx.WeightSemibold).Color(tokens.warningText).Grow(1).Shrink(1).MinWidth(0)
			a.agentCountPill(c, "1/"+strconv.Itoa(len(t.Pending)), tokens.warningBorder, tokens.warningText)
		})
		ui.Divider(c).Background(tokens.warningBorder)
		ui.Column(c).FillWidth().PadX(11).PadY(9).Gap(8).Children(func() {
			ui.Wrap(c, title).FontSize(12).LineHeight(18).Color(tokens.textSecondary).FillWidth()
			if command != "" {
				ui.Row(c.Part("command")).FillWidth().PadX(9).PadY(7).Radius(agentRadiusSM).Background(a.colors.Editor).Border(1, tokens.border).Children(func() {
					ui.Wrap(c, "$ "+command).FontSize(11.5).LineHeight(17.25).Mono().Color(tokens.textPrimary).FillWidth()
				})
			}
			for i, place := range places {
				if i == agentPermissionPlaces {
					ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.permission.morePlaces",
						map[string]string{"count": strconv.Itoa(len(places) - i)})).FontSize(11).Color(tokens.textSecondary)
					break
				}
				ui.Text(c, agentShownPath(p, place.Path)).FontSize(11).Color(tokens.textSecondary).Ellipsis().FillWidth()
			}
			if changing != nil {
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
	label := permissionOptionLabel(lang, option)
	kind := agentButtonSecondary
	if marked {
		kind = agentButtonPrimary
	} else if strings.HasPrefix(option.OptionKind, "reject") {
		kind = agentButtonDangerGhost
	}
	style := agentButtonStyle{disabled: disabled}
	if label != option.Label {
		style.tooltip = option.Label
	}
	return a.agentButton(c, kind, label, style)
}

// permissionOptionLabel is the button text of a permission option: the translation of its
// kind (the contract allows these four), or the agent's own label for any other kind.
func permissionOptionLabel(lang i18n.Language, option agents.PermissionOption) string {
	switch option.OptionKind {
	case "allowOnce":
		return i18n.Shared(lang, "desktop.agents.dock.allowOnce")
	case "allowAlways":
		return i18n.Shared(lang, "desktop.agents.dock.allowAlways")
	case "rejectOnce":
		return i18n.Shared(lang, "desktop.agents.dock.rejectOnce")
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
	tokens := a.agentTokens()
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
	ui.Column(c).FillWidth().Shrink(0).Background(tokens.surface).Children(func() {
		tip := i18n.Shared(lang, "desktop.agents.plan.show")
		if open {
			tip = i18n.Shared(lang, "desktop.agents.plan.hide")
		}
		title := i18n.Shared(lang, "desktop.agents.plan.title")
		var head ui.Box
		ui.Column(c).FillWidth().Children(func() {
			head = ui.ButtonBase(c.Part("head"), title).FillWidth().Height(agentPlanHeadHeight).Background(tokens.surface).
				PadX(10).Gap(6).Radius(0).Items(ui.Center).
				Hover(ui.Look{}.Background(tokens.surfaceHover)).Pressed(ui.Look{}.Background(tokens.surfaceActive)).Tooltip(tip)
			head.Children(func() {
				markColor := tokens.accentText
				if done == len(plan) {
					markColor = tokens.successText
				}
				ui.Text(c, "◉").FontSize(11.5).Color(markColor).Shrink(0)
				ui.Text(c, i18n.Shared(lang, "desktop.agents.dock.planTitle")).FontSize(agentPlanFontSize).Weight(gfx.WeightSemibold).Color(tokens.textPrimary).Shrink(0)
				ui.Text(c, strconv.Itoa(done)+"/"+strconv.Itoa(len(plan))).FontSize(agentPlanFontSize).Color(tokens.textMuted).Shrink(0)
				if current >= 0 {
					ui.Text(c, plan[current].Content).FontSize(agentPlanFontSize).Color(tokens.textSecondary).Ellipsis().
						Grow(1).Shrink(1).MinWidth(0)
				} else {
					ui.Spacer(c)
				}
				icon := icons.ChevronUp
				if open {
					icon = icons.ChevronDown
				}
				ui.Icon(c, icon).Size(12, 12).Color(tokens.textMuted).Shrink(0)
			})
		})
		if head.Clicked() {
			c.After(func() { conversation.planOpen = !open })
		}
		if open {
			ui.Divider(c).Background(tokens.borderSubtle)
			ui.Column(c.Part("entries")).FillWidth().PadSides(6, 10, 8, 10).Gap(4).Background(tokens.elevated).Children(func() {
				for i, entry := range plan {
					if i == agentPlanLines {
						ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.plan.more",
							map[string]string{"count": strconv.Itoa(len(plan) - i)})).FontSize(agentPlanFontSize).
							Color(tokens.textSecondary).PadX(19)
						break
					}
					ui.Row(c.KeyInt(i)).FillWidth().Height(agentPlanFontSize * 1.5).Gap(7).Items(ui.Center).Children(func() {
						ui.Row(c).Size(10, agentPlanFontSize*1.5).Items(ui.Center).Shrink(0).Children(func() {
							ui.Text(c, agentPlanMarkText(entry.Status)).FontSize(agentPlanFontSize).Color(agentPlanMarkColor(entry.Status, tokens))
						})
						color := tokens.textPrimary
						if entry.Status == "completed" {
							color = tokens.textMuted
						}
						line := ui.Text(c, entry.Content).FontSize(agentPlanFontSize).Color(color).
							LineHeight(agentPlanFontSize * 1.5).Grow(1).Shrink(1).MinWidth(0)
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

func agentPlanMarkText(status string) string {
	switch status {
	case "completed":
		return "✓"
	case "inProgress":
		return "●"
	default:
		return "○"
	}
}

func agentPlanMarkColor(status string, tokens agentTokens) gfx.Color {
	if status == "completed" {
		return tokens.successText
	}
	if status == "inProgress" {
		return tokens.accentText
	}
	return tokens.textMuted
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
