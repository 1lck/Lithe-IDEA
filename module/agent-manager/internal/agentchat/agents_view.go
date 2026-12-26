package agentchat

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/textview"
)

// This file draws the Agent tool window (agents.go keeps its state): the header's tabs and
// buttons, how to start a conversation, and the parts of a conversation its view
// (agents_chat_view.go) shares with it: a gap in the transcript, notices, the pending
// permission requests and the plan.

const (
	// agentPlanLines is how many plan entries the unfolded plan card shows.
	agentPlanLines = 8
	// agentPermissionPlaces is how many files of a tool call the permission card names.
	agentPermissionPlaces = 3
	// Keep room for a wrapped request header and multiple rows of answers in short windows.
	agentPermissionLineHeight float32 = 17.25
	agentPermissionMaxRows            = 7
	// agentMetaFontSize is the size of a count beside a title, such as which request of how
	// many waiting a card shows, and of a reply's time.
	agentMetaFontSize = 11
	// agentPlanHeadHeight is the height of the plan's head at the top of the prompt card.
	agentPlanHeadHeight = 30
	// agentPlanFontSize is the size of the plan's head and entries, and of an answer to a
	// permission request.
	agentPlanFontSize = 11.5
)

// HeaderShown reports whether the header shows the Agent buttons: a local project is open
// and an agent is configured.
func (a *Chat) HeaderShown(p *Project) bool {
	return p != nil && !p.Remote && a.agentKernel != nil && len(a.agentsView.catalog) > 0
}

// SwitcherShown reports whether the header shows the switcher of the conversations in place
// of the window's name: it shows its buttons, the conversation tab is on and the window has at
// least one conversation (whether in the sidebar or in editor tabs).
func (a *Chat) SwitcherShown(p *Project) bool {
	return a.HeaderShown(p) && a.agentsView.tab == agentsTabChat && len(a.agentsView.conversations) > 0
}

// chooseAgentsTab shows a tab; the History tab reads the changed session files the first time it
// shows, listing what was read before meanwhile.
func (a *Chat) chooseAgentsTab(p *Project, tab agentsTab) {
	v := &a.agentsView
	if v.tab == tab {
		return
	}
	v.tab = tab
	if tab == agentsTabHistory {
		a.wantAgentHistory(p)
	}
}

// wantAgentHistory reads the changed session files the first time History shows (in the tool
// window or in an editor tab) and triggers a throttled asynchronous sync on each subsequent open
// so sessions recorded externally while History was closed are picked up without scanning twice
// on first open.
func (a *Chat) wantAgentHistory(p *Project) {
	v := &a.agentsView
	if p == nil || p.Remote || len(v.readableAgents()) == 0 {
		return
	}
	if v.history.refreshedAt.IsZero() {
		if !v.history.refreshing {
			a.performed("agents.history.open", SurfaceButton)
			a.refreshAgentHistory(p)
		}
		return
	}
	if !v.history.refreshing {
		a.syncAgentRecords(false)
	}
}

// Actions declares the header's buttons: the history, which the conversation gives way
// to while it is on; a new conversation, a menu of the agents when there are several; moving the
// shown conversation into an editor tab; and the menu of more, which opens an agent's CLI in a
// terminal, updates it, opens the AI management window, copies the session's ID and ends the
// session.
func (a *Chat) Actions(p *Project) {
	v := &a.agentsView
	if a.agentKernel == nil || len(v.catalog) == 0 {
		return
	}
	lang := a.language()
	conversation := a.SidebarConversation()
	inHistory := v.tab == agentsTabHistory
	showLabels := a.agentShellLayout() >= agentLayoutTab
	ui.Row().Shrink(0).Items(ui.Center).Gap(3).Children(func() {
		historyLabel := i18n.Shared(lang, "desktop.agents.history")
		ui.Part("history")
		if _, hit := a.agentHeaderButton(historyLabel, icons.AgentHistory, agentHeaderLook{on: inHistory, wide: showLabels, text: historyLabel}); hit {
			ui.After(func() {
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
		ui.Part("new")
		_, hit := a.agentHeaderButton(label, icons.AgentNew, agentHeaderLook{on: v.menu == agentsMenuNew, disabled: !startable, wide: showLabels, text: i18n.Shared(lang, "desktop.agents.new")})
		if hit {
			ui.After(func() {
				if catalog := a.agentsView.catalog; len(catalog) == 1 {
					a.startConversation(p, catalog[0], "")
					return
				}
				v.menu, v.newMenuInSidebarList = agentsMenuNew, false
			})
		}
		// A menu that is not open declares nothing, so it takes no name.
		if v.menu == agentsMenuNew && !v.newMenuInSidebarList {
			ui.Part("picker-anchor")
			pickerAnchor := ui.Row().Absolute().Top(25).Right(-32).Size(1, 1)
			ui.Part("new-menu")
			a.agentsNewMenu(p, pickerAnchor, nil)
		}
		if conversation != nil && !inHistory {
			count := ""
			if n := len(conversation.transcript.Files.Session); n > 0 {
				count = strconv.Itoa(n)
			}
			ui.Part("inspector")
			if _, hit := a.agentHeaderButton(i18n.Shared(lang, "desktop.agents.inspector.title"), icons.AgentInspector,
				agentHeaderLook{on: v.inspector.open, wide: showLabels, count: count}); hit {
				ui.After(func() { v.inspector.open = !v.inspector.open })
			}
			ui.Part("open")
			if _, hit := a.agentHeaderButton(i18n.Shared(lang, "desktop.agents.openInEditor"), icons.AgentOpenTab,
				agentHeaderLook{wide: showLabels, iconSize: 13, text: i18n.Shared(lang, "desktop.agents.header.openTab")}); hit {
				ui.After(func() { a.openAgentTab(p, conversation) })
			}
		}
		if a.aiWindow != nil || conversation != nil || slices.ContainsFunc(v.catalog, func(agent agents.CatalogAgent) bool { return agent.HasForm("terminal") || agent.Update != nil }) {
			ui.Part("more")
			more, hit := a.agentHeaderButton(i18n.Shared(lang, "desktop.agents.more"), icons.AgentMore, agentHeaderLook{on: v.menu == agentsMenuMore, wide: showLabels})
			if hit {
				ui.After(func() { a.agentsView.menu = agentsMenuMore })
			}
			if v.menu == agentsMenuMore {
				ui.Part("more-menu")
				a.agentsMoreMenu(p, more, conversation, agentsMenuMore)
			}
		}
	})
}

// agentsNewMenu declares the agents a new conversation can start with under anchor, while it
// is open: the tool window header's button, which starts it in the tool window, or, for owner,
// the button of its editor tab's header, which starts it in an editor tab of its own.
func (a *Chat) agentsNewMenu(p *Project, anchor ui.Box, owner *Conversation) {
	v := &a.agentsView
	if owner == nil && v.menu != agentsMenuNew || owner != nil && (v.menu != agentsMenuTabNew || v.menuFor != owner) {
		return
	}
	a.agentShellPicker(p, anchor, owner)
}

// agentsMoreMenu declares, under anchor while menu which is open, for each agent opening its CLI
// in a terminal and updating it, then opening the AI management window, then, for the
// conversation shown, copying its session's ID and ending the session. which is the tool window header's menu, or the menu of the editor tab of
// conversation.
func (a *Chat) agentsMoreMenu(p *Project, anchor ui.Box, conversation *Conversation, which agentsMenu) {
	v := &a.agentsView
	if v.menu != which || which == agentsMenuTab && v.menuFor != conversation {
		return
	}
	lang := a.language()
	open := true
	spec := ui.PopoverSpec{Align: ui.End, AlignOffset: 32, Offset: 5, Width: 228, Padding: 5, ConsumeOutsidePress: true}
	closed := a.agentPopover(anchor, &open, spec, func() {
		t := a.agentTokens()
		ui.Column().FillWidth().Gap(2).Children(func() {
			item := func(key, label, detail string, disabled, danger bool, action func()) {
				ink := t.textPrimary
				if danger {
					ink = t.dangerText
				}
				ui.Key(key)
				button := ui.ButtonBase(label).FillWidth().Height(30.5).PadSides(0, 8, 0, 8).Gap(8).Radius(agentRadiusSM).Items(ui.Center).
					Disabled(disabled).Hover(ui.Look{}.Background(t.surfaceHover))
				button.Children(func() {
					ui.Text(label).FontSize(12).Weight(gfx.WeightMedium).Color(ink).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
					if detail != "" {
						ui.Text(detail).Mono().FontSize(10).Color(t.textMuted).Shrink(0)
					}
				})
				if button.Clicked() {
					ui.After(action)
				}
			}
			var keys rowkey.Keys
			listed := false
			for _, agent := range v.catalog {
				if !agent.HasForm("terminal") && agent.Update == nil {
					continue
				}
				if listed {
					ui.Divider()
				}
				listed = true
				if agent.HasForm("terminal") {
					item(keys.Next("terminal-"+agent.Key()), i18n.SharedFormat(lang, "desktop.agents.openTerminal", map[string]string{"agent": agent.DisplayName}), "", !agent.MayRun, false, func() { a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil; a.OpenTerminal(p, agent) })
				}
				if agent.Update != nil {
					item(keys.Next("update-"+agent.Key()), i18n.SharedFormat(lang, "desktop.agents.updateCli", map[string]string{"agent": agent.DisplayName}), "", !agent.MayRun, false, func() { a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil; a.updateAgent(p, agent) })
				}
			}
			if a.aiWindow != nil {
				listed = true
				item("manage", i18n.Shared(lang, "desktop.agents.manage"), "", false, false, func() {
					a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil
					a.performed("agents.manage", SurfaceMenu)
					a.host.OpenAIWindow(nil)
				})
			}
			if conversation != nil {
				if listed {
					ui.Row().FillWidth().Height(1).MarginTop(4).MarginBottom(4).Background(t.borderSubtle)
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
func (a *Chat) agentDisplayName(key string) string {
	for _, agent := range a.agentsView.catalog {
		if agent.Key() == key {
			return agent.DisplayName
		}
	}
	return key
}

// Panel declares the body of the Agent tool window.
func (a *Chat) Panel(p *Project) {
	v := &a.agentsView
	lang := a.language()
	switch {
	case p == nil:
		a.panelMessage(i18n.Shared(lang, "desktop.agents.noProject"), a.colors.Subtle)
	case a.agentKernel == nil:
		a.panelMessage(i18n.Shared(lang, "desktop.agents.unavailable"), a.colors.Subtle)
	case !v.configured:
		a.panelMessage(i18n.Shared(lang, "desktop.agents.loading"), a.colors.Subtle)
	case len(v.catalog) == 0:
		a.agentsEmpty()
	case v.tab == agentsTabHistory:
		ui.Column().Fill().Children(func() {
			a.agentsHistoryPanel(p)
		})
	default:
		a.agentsChat(p)
	}
}

// agentsEmpty says that no installed plugin declares an agent and leads to the marketplace,
// and to AI Management when an AI window is available.
func (a *Chat) agentsEmpty() {
	lang := a.language()
	ui.Column().Fill().Center().Gap(10).PadX(contentPad).Children(func() {
		ui.Paragraph(i18n.Shared(lang, "desktop.agents.empty"), 4).FillWidth().TextCenter().Color(a.colors.Subtle)
		ui.Key("marketplace")
		if ui.Button(i18n.Shared(lang, "desktop.agents.openMarketplace")).Outline().Clicked() {
			ui.After(func() { a.host.OpenMarketplace() })
		}
		if a.aiWindow != nil {
			ui.Key("manage")
			if ui.Button(i18n.Shared(lang, "desktop.agents.manage")).Outline().Clicked() {
				ui.After(func() {
					a.performed("agents.manage", SurfaceButton)
					a.host.OpenAIWindow(nil)
				})
			}
		}
	})
}

// agentsChat declares the Chat tab: the shown sidebar conversation, a directory of active
// editor-tab conversations when every open conversation lives in the editor area, or how to
// start a new conversation.
func (a *Chat) agentsChat(p *Project) {
	v := &a.agentsView
	lang := a.language()
	conversation := a.SidebarConversation()
	if conversation == nil {
		if editorList := a.editorConversations(); len(editorList) > 0 {
			a.agentsEditorSessionsOverview(p, editorList)
			return
		}
		ui.Column().Fill().Center().Gap(10).PadX(contentPad).Children(func() {
			message := i18n.Shared(lang, "desktop.agents.noConversation")
			if v.starting() {
				message = i18n.Shared(lang, "desktop.agents.starting")
			}
			ui.Paragraph(message, 3).FillWidth().TextCenter().Color(a.colors.Subtle)
			if v.starting() {
				return
			}
			unable := false
			for i, agent := range v.catalog {
				ui.KeyInt(i)
				start := ui.Button(i18n.SharedFormat(lang, "desktop.agents.newSession", map[string]string{"agent": agent.DisplayName})).
					Outline().Disabled(!a.canStartConversation(agent))
				if start.Clicked() {
					ui.After(func() { a.startConversation(p, agent, "") })
				}
				unable = unable || !agent.MayRun || !agent.HasMode("native") || !agent.HasForm("conversation")
			}
			if len(v.catalog) == 1 && a.canStartConversation(v.catalog[0]) {
				ui.Key("new-editor")
				if ui.Button(i18n.Shared(lang, "desktop.agents.newInEditor")).Ghost().Clicked() {
					agent := v.catalog[0]
					ui.After(func() { a.startConversationIn(p, agent, "", true) })
				}
			}
			if unable {
				ui.Paragraph(i18n.Shared(lang, "desktop.agents.noNativeMode"), 3).FillWidth().TextCenter().Color(a.colors.Subtle)
			}
		})
		return
	}
	ui.Column().Fill().Children(func() {
		a.Body(p, conversation, false)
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
func (a *Chat) agentsEditorSessionsOverview(p *Project, sessions []*Conversation) {
	v := &a.agentsView
	lang, tokens := a.language(), a.agentTokens()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	ui.Part("editor-sessions")
	ui.Scroll().Scrollbars().Fill().Items(ui.Center).
		PadSides(agentEditorListPadTop, agentEditorListPadRight, agentEditorListPadBottom, agentEditorListPadLeft).Children(func() {
		ui.Part("editor-sessions-content")
		ui.Column().FillWidth().MaxWidth(460).PadSides(20, 14, 20, 14).Gap(12).Children(func() {
			ui.Part("intro")
			ui.Column().FillWidth().Gap(6).Children(func() {
				ui.Wrap(i18n.Shared(lang, "desktop.agents.editorList.heading")).FillWidth().FontSize(13).
					Weight(gfx.WeightSemibold).Color(tokens.textPrimary).LineHeight(19.5)
				ui.Wrap(i18n.Shared(lang, "desktop.agents.editorList.hint")).FillWidth().FontSize(12).
					MaxWidth(320).Color(tokens.textSecondary).LineHeight(18)
			})
			for i, each := range sessions {
				ui.KeyInt(i)
				title := each.Title()
				card := ui.ButtonBase(title).FillWidth().Radius(agentRadiusMD).Border(1, tokens.borderSubtle).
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
					ui.Row().Grow(1).Shrink(1).MinWidth(0).Gap(9).Items(ui.Center).Children(func() {
						if working {
							ui.Spinner().Size(12, 12)
						} else {
							a.agentBadge(each.agent.Key())
						}
						ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
							ui.Text(title).FillWidth().FontSize(12.5).Weight(gfx.WeightMedium).
								Color(tokens.textPrimary).LineHeight(18.75).Ellipsis()
							ui.Text(sub).FillWidth().FontSize(11).Color(tokens.textMuted).LineHeight(16.5).Ellipsis()
						})
					})
					ui.Part("dock")
					_, dock = a.agentHeaderButton(i18n.Shared(lang, "desktop.agents.editorList.dockBack"), icons.ArrowDownLeft, agentHeaderLook{})
				})
				if dock {
					ui.After(func() { a.dockAgentTab(p, each) })
				} else if card.Clicked() {
					ui.After(func() { a.openAgentTab(p, each) })
				}
			}
			if v.starting() {
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Justify(ui.Center).PadY(4).Children(func() {
					ui.Spinner().Size(12, 12)
					ui.Text(i18n.Shared(lang, "desktop.agents.starting")).FontSize(11).Color(tokens.textMuted)
				})
				return
			}
			label := i18n.Shared(lang, "desktop.agents.editorList.newInSidebar")
			ui.Part("start")
			anchor, clicked := a.agentButtonBox(agentButtonSecondary, label, agentButtonStyle{
				fillWidth: true, marginTop: 4, disabled: !slices.ContainsFunc(v.catalog, a.canStartConversation),
			})
			if clicked {
				ui.After(func() { v.menu, v.newMenuInSidebarList = agentsMenuNew, true })
			}
			if v.menu == agentsMenuNew && v.newMenuInSidebarList {
				ui.Part("new-menu")
				a.agentsNewMenu(p, anchor, nil)
			}
		})
	})
}

// agentGapRow says that the transcript is not whole: Core lost some events, or the oldest
// rows were dropped to keep the transcript bounded.
func (a *Chat) agentGapRow(lang i18n.Language, t *agents.Transcript) {
	ui.Column().FillWidth().Gap(2).Children(func() {
		if t.Missed {
			ui.Wrap(i18n.Shared(lang, "desktop.agents.missed")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning)
		}
		if t.Dropped > 0 {
			ui.Wrap(i18n.SharedFormat(lang, "desktop.agents.dropped", map[string]string{"count": strconv.Itoa(t.Dropped)})).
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
func (a *Chat) agentPending(p *Project, conversation *Conversation) {
	t := conversation.transcript
	if len(t.Pending) == 0 {
		conversation.permissionCommand = nil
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
	ui.Part("pending")
	ui.Column().FillWidth().Shrink(0).Radius(agentRadiusLG).Border(1, tokens.warningBorder).
		Background(tokens.elevated).Clip().Shadow(gfx.ShadowSM).Children(func() {
		ui.Row().FillWidth().MinHeight(34).PadX(11).PadY(8).Gap(6).Items(ui.Center).Background(tokens.warningSoft).Children(func() {
			ui.Icon(icons.AgentShieldCheck).Size(13, 13).Color(tokens.warningText).Shrink(0)
			ui.Wrap(i18n.SharedFormat(lang, "desktop.agents.permission.ask", map[string]string{"agent": conversation.agent.DisplayName})).
				FontSize(12).Weight(gfx.WeightSemibold).Color(tokens.warningText).Grow(1).Shrink(1).MinWidth(0)
			a.agentCountPill("1/"+strconv.Itoa(len(t.Pending)), tokens.warningBorder, tokens.warningText)
		})
		ui.Divider().Background(tokens.warningBorder)
		ui.Column().FillWidth().PadX(11).PadY(9).Gap(8).Children(func() {
			ui.Wrap(title).FontSize(12).LineHeight(18).Color(tokens.textSecondary).FillWidth()
			if state := conversation.pendingCommand(request.Permission, command); state != nil {
				// Limit the preview to an eighth of the page, rounded down to whole text rows.
				rows := max(1, min(agentPermissionMaxRows, int(ui.PageBounds().Height/8/agentPermissionLineHeight)))
				ui.Part("command")
				ui.Row().FillWidth().PadX(9).PadY(7).Radius(agentRadiusSM).Background(a.colors.Editor).Border(1, tokens.border).Children(func() {
					ui.Key(request.Permission)
					state.view.Declare(textview.Spec{
						Label: title, Source: state.lines,
						Font:       gfx.TextStyle{Size: 11.5, Mono: true, Color: tokens.textPrimary},
						LineHeight: agentPermissionLineHeight, Selection: a.colors.Selection,
						// The source is immutable for the lifetime of this view.
						Scroll: true, Wrap: true, Revision: 1, Copy: a.copyAgentText,
					}).EllipsisTooltip(false).FillWidth().MaxHeight(float32(rows) * agentPermissionLineHeight)
				})
			}
			for i, place := range places {
				if i == agentPermissionPlaces {
					ui.Text(i18n.SharedFormat(lang, "desktop.agents.permission.morePlaces",
						map[string]string{"count": strconv.Itoa(len(places) - i)})).FontSize(11).Color(tokens.textSecondary)
					break
				}
				ui.Text(ShownPath(p, place.Path)).FontSize(11).Color(tokens.textSecondary).Ellipsis().FillWidth()
			}
			if changing != nil {
				a.agentPermissionDiff(p, lang, conversation, *changing)
			}
			ui.Part("options")
			ui.Flow().FillWidth().Gap(6).LineGap(6).Children(func() {
				first := agentFirstAllow(request.Options)
				for j, option := range request.Options {
					ui.KeyInt(j)
					if a.agentPermissionOption(lang, option, j == first, conversation.answering != "") {
						permission, choice := request.Permission, option.ID
						ui.After(func() { a.answerPermission(p, conversation, permission, choice) })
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
func (a *Chat) agentPermissionOption(lang i18n.Language, option agents.PermissionOption, marked, disabled bool) bool {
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
	return a.agentButton(kind, label, style)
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
func (a *Chat) agentPlanCap(conversation *Conversation) bool {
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
	ui.Column().FillWidth().Shrink(0).Background(tokens.surface).Children(func() {
		tip := i18n.Shared(lang, "desktop.agents.plan.show")
		if open {
			tip = i18n.Shared(lang, "desktop.agents.plan.hide")
		}
		title := i18n.Shared(lang, "desktop.agents.plan.title")
		var head ui.Box
		ui.Column().FillWidth().Children(func() {
			ui.Part("head")
			head = ui.ButtonBase(title).FillWidth().Height(agentPlanHeadHeight).Background(tokens.surface).
				PadX(10).Gap(6).Radius(0).Items(ui.Center).
				Hover(ui.Look{}.Background(tokens.surfaceHover)).Pressed(ui.Look{}.Background(tokens.surfaceActive)).Tooltip(tip)
			head.Children(func() {
				markColor := tokens.accentText
				if done == len(plan) {
					markColor = tokens.successText
				}
				ui.Text("◉").FontSize(11.5).Color(markColor).Shrink(0)
				ui.Text(i18n.Shared(lang, "desktop.agents.dock.planTitle")).FontSize(agentPlanFontSize).Weight(gfx.WeightSemibold).Color(tokens.textPrimary).Shrink(0)
				ui.Text(strconv.Itoa(done) + "/" + strconv.Itoa(len(plan))).FontSize(agentPlanFontSize).Color(tokens.textMuted).Shrink(0)
				if current >= 0 {
					ui.Text(plan[current].Content).FontSize(agentPlanFontSize).Color(tokens.textSecondary).Ellipsis().
						Grow(1).Shrink(1).MinWidth(0)
				} else {
					ui.Spacer()
				}
				icon := icons.ChevronUp
				if open {
					icon = icons.ChevronDown
				}
				ui.Icon(icon).Size(12, 12).Color(tokens.textMuted).Shrink(0)
			})
		})
		if head.Clicked() {
			ui.After(func() { conversation.planOpen = !open })
		}
		if open {
			ui.Divider().Background(tokens.borderSubtle)
			ui.Part("entries")
			ui.Column().FillWidth().PadSides(6, 10, 8, 10).Gap(4).Background(tokens.elevated).Children(func() {
				for i, entry := range plan {
					if i == agentPlanLines {
						ui.Text(i18n.SharedFormat(lang, "desktop.agents.plan.more",
							map[string]string{"count": strconv.Itoa(len(plan) - i)})).FontSize(agentPlanFontSize).
							Color(tokens.textSecondary).PadX(19)
						break
					}
					ui.KeyInt(i)
					ui.Row().FillWidth().Height(agentPlanFontSize * 1.5).Gap(7).Items(ui.Center).Children(func() {
						ui.Row().Size(10, agentPlanFontSize*1.5).Items(ui.Center).Shrink(0).Children(func() {
							ui.Text(agentPlanMarkText(entry.Status)).FontSize(agentPlanFontSize).Color(agentPlanMarkColor(entry.Status, tokens))
						})
						color := tokens.textPrimary
						if entry.Status == "completed" {
							color = tokens.textMuted
						}
						line := ui.Text(entry.Content).FontSize(agentPlanFontSize).Color(color).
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
func (a *Chat) canResume(pluginID, agentID string) bool {
	for _, agent := range a.agentsView.catalog {
		if agent.PluginID == pluginID && agent.AgentID == agentID {
			return a.canStartConversation(agent)
		}
	}
	return false
}
