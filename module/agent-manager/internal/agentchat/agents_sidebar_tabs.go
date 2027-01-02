package agentchat

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	agentSidebarTabHeight    float32 = 28
	agentSidebarTabGap       float32 = 4
	agentSidebarTabMinWidth  float32 = 104
	agentSidebarTabMaxWidth  float32 = 176
	agentSidebarTabSoloMax   float32 = 220
	agentSidebarTabCloseSize float32 = 16
	agentSidebarTabWheelStep float32 = 64
	agentMiddleButton                = "mouse_middle"
)

// agentSidebarTabStrip keeps layout and horizontal scroll state for the Agent tool window's
// inline conversation tabs without allocating per paint.
type agentSidebarTabStrip struct {
	view       gfx.Rect
	outerWidth float32
	offset     float32
	content    float32
	revealedID int
	widths     []float32
	outerHook  func(*ui.DrawContext)
	viewHook   func(*ui.DrawContext)
}

func (s *agentSidebarTabStrip) scrollBy(dx float32, avail float32) bool {
	before := s.offset
	maxOffset := max(s.content-avail, 0)
	s.offset = min(max(s.offset+dx, 0), maxOffset)
	return s.offset != before
}

func (s *agentSidebarTabStrip) reveal(activeID int, tabs []*Conversation, avail float32) {
	if activeID == 0 || activeID == s.revealedID || avail <= 0 {
		return
	}
	x := float32(0)
	for i, each := range tabs {
		if i >= len(s.widths) {
			break
		}
		w := s.widths[i]
		if each.id == activeID {
			left, right := x, x+w
			switch {
			case left < s.offset:
				s.offset = left
			case right > s.offset+avail:
				s.offset = right - avail
			}
			s.scrollBy(0, avail)
			break
		}
		x += w + agentSidebarTabGap
	}
	s.revealedID = activeID
}

// squeezeAgentTabs narrows the widest tabs down to agentSidebarTabMinWidth until they fit in avail.
func squeezeAgentTabs(widths []float32, avail, gap float32) {
	total := float32(0)
	for _, w := range widths {
		total += w
	}
	total += gap * float32(max(len(widths)-1, 0))
	for total > avail {
		widest, most := -1, agentSidebarTabMinWidth
		for i, w := range widths {
			if w > most {
				widest, most = i, w
			}
		}
		if widest < 0 {
			return
		}
		cut := min(widths[widest]-agentSidebarTabMinWidth, total-avail)
		next := agentSidebarTabMinWidth
		for i, w := range widths {
			if i != widest && w > next && w < widths[widest] {
				next = w
			}
		}
		cut = min(cut, widths[widest]-next)
		if cut <= 0 {
			cut = min(widths[widest]-agentSidebarTabMinWidth, total-avail)
		}
		widths[widest] -= cut
		total -= cut
	}
}

// sidebarTabStripWheel scrolls the inline sidebar tab strip horizontally when the pointer is over it.
func (a *Chat) sidebarTabStripWheel(event gfx.ScrollEvent) gfx.EventResult {
	s := &a.agentsView.tabStrip
	r := s.view
	if r.Width <= 0 || s.content <= r.Width ||
		event.X < r.X || event.X >= r.Right() || event.Y < r.Y || event.Y >= r.Bottom() {
		return gfx.EventResult{}
	}
	dx := event.DeltaX
	if dx == 0 {
		dx = event.DeltaY
	}
	if !event.Precise && dx != 0 && dx > -agentSidebarTabWheelStep && dx < agentSidebarTabWheelStep {
		dx = agentSidebarTabWheelStep * dx / max(dx, -dx)
	}
	if s.scrollBy(dx, r.Width) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

// Switcher declares the conversation navigation control in the header:
//   - in the sidebar tool window with one or more sidebar conversations: an inline tab strip
//     with per-tab close buttons and a compact all-sessions popover button;
//   - in an editor tab header or when every conversation lives in editor tabs: a compact dropdown
//     switcher pill anchored to the searchable all-sessions popover.
func (a *Chat) Switcher(p *Project, conversation *Conversation) {
	a.agentsView.ensureConversationIDs()
	if conversation != nil && conversation.tab == 0 {
		a.agentSidebarTabBar(p, conversation)
		return
	}
	if conversation == nil {
		ui.Row().Grow(1).Shrink(1).MinWidth(0).Items(ui.Center).Children(func() {
			a.agentSwitcherPill(p, nil)
			ui.Spacer()
		})
		return
	}
	a.agentSwitcherPill(p, conversation)
}

func (a *Chat) agentSidebarTabWidth(canvas *gfx.Canvas, conversation *Conversation, selected, closable bool, solo bool) float32 {
	title := conversation.Title()
	weight := gfx.WeightRegular
	if selected {
		weight = gfx.WeightMedium
	}
	width := float32(6) + agentBadgeSize + 4 + canvas.TextWidthWeight(title, 12, weight)
	if !selected && conversationAttention(conversation) == agentAttentionNeedsUser {
		width += 4 + 6
	}
	if closable {
		width += 4 + agentSidebarTabCloseSize + 4
	} else {
		width += 6
	}
	limit := agentSidebarTabMaxWidth
	if solo {
		limit = agentSidebarTabSoloMax
	}
	return min(max(width, agentSidebarTabMinWidth), limit)
}

// agentSidebarTabBar declares the sidebar header's inline tabs followed by a compact sessions
// dropdown button that lists all open conversations across both sidebar and editor tabs.
func (a *Chat) agentSidebarTabBar(p *Project, active *Conversation) {
	v := &a.agentsView
	s := &v.tabStrip
	tabs := a.sidebarConversations()
	if len(tabs) == 0 {
		return
	}
	canvas := ui.Canvas()
	lang := a.language()
	t := a.agentTokens()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	solo := len(tabs) == 1

	// Reserve space for the compact all-sessions trigger button beside the tabs.
	total := len(v.conversations)
	triggerWidth := float32(22)
	if total > 1 {
		countText := strconv.Itoa(total)
		pillW := max(agentCountPillHeight, canvas.TextWidthWeight(countText, agentCountPillFontSize, gfx.WeightSemibold)+2*agentCountPillPadX)
		triggerWidth = 8 + pillW + 3 + 11
	}

	s.widths = s.widths[:0]
	for _, each := range tabs {
		s.widths = append(s.widths, a.agentSidebarTabWidth(canvas, each, each == active, a.canCloseConversation(each), solo))
	}
	avail := float32(0)
	if s.outerWidth > 0 {
		avail = max(s.outerWidth-triggerWidth-agentSidebarTabGap, 0)
		if avail > 0 {
			squeezeAgentTabs(s.widths, avail, agentSidebarTabGap)
			if avail < agentSidebarTabMinWidth {
				for i := range s.widths {
					s.widths[i] = min(s.widths[i], avail)
				}
			}
		}
	}
	s.content = 0
	for i, w := range s.widths {
		if i > 0 {
			s.content += agentSidebarTabGap
		}
		s.content += w
	}
	if avail > 0 {
		s.scrollBy(0, avail)
		s.reveal(active.id, tabs, avail)
	} else {
		s.offset = 0
	}

	// Only show the attention dot on the overflow trigger when an attention-needing conversation
	// is not already visible in the inline tab strip (e.g. clipped offscreen or in an editor tab).
	hasHiddenAttention := false
	for _, each := range v.conversations {
		if each == active || conversationAttention(each) != agentAttentionNeedsUser {
			continue
		}
		if each.tab != 0 {
			hasHiddenAttention = true
			break
		}
		visible := false
		x := float32(0)
		for i, tab := range tabs {
			w := s.widths[i]
			if tab == each {
				// The inactive tab's close slot is hidden at rest, so its attention dot sits
				// inside the visible portion before the trailing close slot.
				dotRight := x + w - agentSidebarTabCloseSize
				visible = avail <= 0 || (x >= s.offset-1 && dotRight <= s.offset+avail+1)
				break
			}
			x += w + agentSidebarTabGap
		}
		if !visible {
			hasHiddenAttention = true
			break
		}
	}
	hasBgAttention := hasHiddenAttention
	if hasBgAttention && s.outerWidth > 0 {
		avail = max(s.outerWidth-(triggerWidth+9)-agentSidebarTabGap, 0)
		if avail > 0 && avail < agentSidebarTabMinWidth {
			for i := range s.widths {
				s.widths[i] = min(s.widths[i], avail)
			}
			s.content = 0
			for i, w := range s.widths {
				if i > 0 {
					s.content += agentSidebarTabGap
				}
				s.content += w
			}
			s.scrollBy(0, avail)
			s.reveal(active.id, tabs, avail)
		}
	}

	if s.outerHook == nil {
		s.outerHook = func(d *ui.DrawContext) {
			if d.Rect.Width != s.outerWidth {
				s.outerWidth = d.Rect.Width
				a.host.Invalidate()
			}
		}
	}
	if s.viewHook == nil {
		s.viewHook = func(d *ui.DrawContext) {
			s.view = d.Rect
		}
	}

	overflow := avail > 0 && s.content > avail
	ui.Row().Grow(1).Shrink(1).MinWidth(0).Height(agentSidebarTabHeight).Items(ui.Center).Gap(agentSidebarTabGap).
		Draw(s.outerHook).Children(func() {
		view := ui.Row().Height(agentSidebarTabHeight).Items(ui.Center).Shrink(1).MinWidth(0).Clip()
		if overflow {
			view = view.Grow(1)
		} else {
			view = view.Width(max(s.content, 1))
		}
		view.Draw(s.viewHook).Children(func() {
			ui.Row().Height(agentSidebarTabHeight).Items(ui.Center).Gap(agentSidebarTabGap).Shrink(0).
				MarginSides(0, 0, 0, -s.offset).Children(func() {
				for i, each := range tabs {
					a.agentSidebarTab(p, each, each == active, i, len(tabs), s.widths[i], focused.RingWidth, focused.Ring)
				}
			})
		})

		open := v.menu == agentsMenuSwitch && v.menuFor == nil
		sessionsLabel := i18n.Shared(lang, "desktop.agents.sessions")
		ui.Part("sessions-trigger")
		trigger := ui.ButtonBase(sessionsLabel).Height(24).MinWidth(22).PadX(4).Gap(3).
			Radius(agentRadiusSM).Items(ui.Center).Justify(ui.Center).Shrink(0).Tooltip(sessionsLabel).
			Hover(ui.Look{}.Background(t.surfaceHover)).Pressed(ui.Look{}.Background(t.surfaceActive)).
			Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
		if open {
			trigger = trigger.Background(t.surfaceHover)
		}
		trigger.Children(func() {
			if hasBgAttention {
				ui.Row().Size(6, 6).Radius(3).Background(t.warning).Shrink(0)
			}
			if total > 1 {
				a.agentCountPill(strconv.Itoa(total), gfx.Color{}, gfx.Color{})
			}
			ui.Icon(icons.AgentChevronDown).Size(11, 11).Color(t.textMuted).Shrink(0).
				StateFrom(trigger).Hover(ui.Look{}.Color(t.textPrimary))
		})
		if trigger.Clicked() {
			ui.After(func() { v.menu, v.menuFor, v.switcherQuery = agentsMenuSwitch, nil, "" })
		}
		if open {
			a.agentSwitcherPopover(p, trigger, active)
		}
		if !overflow {
			ui.Spacer()
		}
	})
}

func (a *Chat) agentSidebarTab(p *Project, each *Conversation, selected bool, index, total int, width float32, ringWidth float32, ringColor gfx.Color) {
	lang := a.language()
	t := a.agentTokens()
	title := each.Title()
	closable := a.canCloseConversation(each)
	padRight := float32(6)
	if closable {
		padRight = 4
	}

	ui.KeyInt(each.id)
	chip := ui.Row().Width(width).Height(agentSidebarTabHeight).Shrink(0).Items(ui.Center).Gap(4).
		PadSides(0, padRight, 0, 6).Radius(agentRadiusSM)
	id := ui.ID()
	options := gfx.HitOptions{
		Role: gfx.RoleTab, Cursor: gfx.PointerCursorHand, Selected: selected,
		PosInSet: int32(index + 1), SetSize: int32(total),
	}
	chip = chip.HitWith(id, title, options).Tooltip(title).Focus(ui.Look{}.Ring(ringWidth, ringColor))
	if selected {
		chip = chip.Background(t.surface).Border(1, t.border)
	} else {
		chip = chip.Hover(ui.Look{}.Background(t.surfaceHover)).Pressed(ui.Look{}.Background(t.surfaceActive))
	}

	closeClicked := false
	chip.Children(func() {
		if each.transcript.ActiveTurn != 0 || each.continuing {
			ui.Spinner().Size(12, 12)
		} else {
			a.agentBadge(each.agent.Key())
		}
		text := ui.Text(title).FontSize(12).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		if selected {
			text.Weight(gfx.WeightMedium).Color(t.textPrimary)
		} else {
			text.Weight(gfx.WeightRegular).Color(t.textSecondary).StateFrom(chip).Hover(ui.Look{}.Color(t.textPrimary))
		}
		if !selected && conversationAttention(each) == agentAttentionNeedsUser {
			ui.Row().Size(6, 6).Radius(3).Background(t.warning).Shrink(0)
		}
		if closable {
			closeLabel := i18n.Shared(lang, "desktop.agents.closeTab")
			drawClose := func() {
				ui.Part("close")
				closeBtn := ui.ButtonBase(closeLabel).Size(agentSidebarTabCloseSize, agentSidebarTabCloseSize).
					Radius(agentRadiusXS).Shrink(0).Items(ui.Center).Justify(ui.Center).Tooltip(closeLabel).
					Hover(ui.Look{}.Background(t.surfaceActive)).Pressed(ui.Look{}.Background(t.surfaceActive)).
					Focus(ui.Look{}.Ring(ringWidth, ringColor))
				closeBtn.Children(func() {
					ui.Icon(icons.X).Size(10, 10).Color(t.textMuted).StateFrom(closeBtn).Hover(ui.Look{}.Color(t.textPrimary))
				})
				closeClicked = closeBtn.Clicked()
			}
			if selected {
				drawClose()
			} else {
				shown := ui.Look{}.Opacity(1)
				ui.Row().Size(agentSidebarTabCloseSize, agentSidebarTabCloseSize).Shrink(0).
					Opacity(0).StateFrom(chip).Hover(shown).Pressed(shown).Focus(shown).Children(drawClose)
			}
		}
	})

	ui.ContextMenu(chip, func(menu *ui.MenuItems) {
		if closable {
			if menu.Item(i18n.Shared(lang, "desktop.agents.closeTab")).Icon(icons.X).Clicked() {
				ui.After(func() { a.closeSidebarConversation(p, each) })
			}
		}
		if total > 1 {
			if menu.Item(i18n.Shared(lang, "desktop.agents.closeOtherTabs")).Clicked() {
				ui.After(func() { a.closeOtherSidebarConversations(p, each) })
			}
		}
		if closable || total > 1 {
			menu.Separator()
		}
		if menu.Item(i18n.Shared(lang, "desktop.agents.openInEditor")).Icon(icons.AgentOpenTab).Clicked() {
			ui.After(func() { a.openAgentTab(p, each) })
		}
		if session := each.transcript.AgentSessionID; session != "" {
			if menu.Item(i18n.Shared(lang, "desktop.agents.history.copySessionID")).Icon(icons.Copy).Clicked() {
				ui.After(func() { a.copyAgentText(session) })
			}
		}
	})

	middle := closable && chip.Shortcut(0, agentMiddleButton)
	switch {
	case closeClicked || middle:
		ui.After(func() { a.closeSidebarConversation(p, each) })
	case chip.Clicked():
		ui.After(func() {
			a.agentsView.menu = agentsMenuNone
			a.selectConversation(each)
			a.agentsView.tab = agentsTabChat
		})
	}
}

// agentSwitcherPill declares the compact dropdown switcher pill used in editor tab headers
// and in the sidebar when every open conversation lives in editor tabs.
func (a *Chat) agentSwitcherPill(p *Project, conversation *Conversation) {
	v := &a.agentsView
	lang := a.language()
	title := ""
	if conversation != nil {
		title = conversation.Title()
	} else {
		title = i18n.SharedFormat(lang, "desktop.agents.allInEditorPill", map[string]string{"count": strconv.Itoa(len(v.conversations))})
	}
	var owner *Conversation
	if conversation != nil && conversation.tab != 0 {
		owner = conversation
	}
	open := v.menu == agentsMenuSwitch && v.menuFor == owner
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	t := a.agentTokens()
	switcher := ui.ButtonBase(title).Height(28).Shrink(1).MinWidth(60).MaxWidth(agentSwitcherWidth).
		PadSides(0, 8, 0, 8).Gap(6).Radius(agentRadiusSM).Items(ui.Center).Tooltip(title).
		Hover(ui.Look{}.Background(t.surfaceHover)).Pressed(ui.Look{}.Background(t.surfaceHover)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	if open {
		switcher = switcher.Background(t.surfaceHover)
	}
	switcher.Children(func() {
		switch {
		case conversation != nil && (conversation.transcript.ActiveTurn != 0 || conversation.continuing):
			ui.Spinner().Size(13, 13)
		case conversation != nil:
			a.agentBadge(conversation.agent.Key())
		default:
			ui.Icon(icons.Bot).Size(17, 17).Color(a.colors.Subtle).Shrink(0)
		}
		ui.Text(title).FontSize(12.5).Weight(gfx.WeightSemibold).Color(t.textPrimary).Ellipsis().Shrink(1).MinWidth(0)
		if a.agentsHasBackgroundAttention(conversation) {
			ui.Row().Size(7, 7).Radius(3.5).Background(t.warning).Shrink(0)
		}
		if n := len(v.conversations); n > 0 && conversation != nil {
			a.agentCountPill(strconv.Itoa(n), gfx.Color{}, gfx.Color{})
		}
		ui.Icon(icons.AgentChevronDown).Size(11, 11).Color(t.textMuted).Shrink(0)
	})
	if switcher.Clicked() {
		ui.After(func() { v.menu, v.menuFor, v.switcherQuery = agentsMenuSwitch, owner, "" })
	}
	if open {
		a.agentSwitcherPopover(p, switcher, conversation)
	}
}

// agentSwitcherPopover declares the searchable list of all open conversations across the sidebar
// and editor tabs, with inline per-row close buttons and quick New / History actions.
func (a *Chat) agentSwitcherPopover(p *Project, anchor ui.Box, conversation *Conversation) {
	v := &a.agentsView
	lang := a.language()
	stays := true
	query := &v.switcherQuery
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	spec := ui.PopoverSpec{Align: ui.Start, AlignOffset: -4, Offset: 4, Width: 352, Padding: 1, ConsumeOutsidePress: true}
	ui.Part("menu")
	closed := a.agentPopover(anchor, &stays, spec, func() {
		t := a.agentTokens()
		ui.Column().FillWidth().Gap(0).Hit(func() gfx.ID {
			ui.Part("menu-content")
			return ui.ID()
		}(), i18n.Shared(lang, "desktop.agents.sessions")).Children(func() {
			ui.Row().FillWidth().Height(33).Gap(6).PadX(10).Items(ui.Center).Children(func() {
				ui.Icon(icons.Search).Size(13, 13).Color(t.textMuted)
				searchPlaceholder := i18n.Shared(lang, "desktop.agents.switcher.searchPlaceholderOne")
				if len(v.conversations) != 1 {
					searchPlaceholder = i18n.SharedFormat(lang, "desktop.agents.switcher.searchPlaceholder", map[string]string{"count": strconv.Itoa(len(v.conversations))})
				}
				ui.Key("query")
				ui.TextField(query, i18n.Shared(lang, "desktop.agents.switcher.search"),
					searchPlaceholder).FillWidth().Shrink(1).MinWidth(0).Height(24).Border(0, gfx.Color{}).Background(gfx.Color{})
			})
			ui.Part("search-divider")
			ui.Row().FillWidth().Height(1).Background(t.borderSubtle)
			ui.Part("list")
			ui.Scroll().Scrollbars().FillWidth().Gap(2).PadSides(4, 4, 4, 4).MaxHeight(278).Children(func() {
				needle := strings.ToLower(strings.TrimSpace(*query))
				for _, each := range v.conversations {
					title, name := each.Title(), a.agentDisplayName(each.agent.Key())
					if !strings.Contains(strings.ToLower(title), needle) && !strings.Contains(strings.ToLower(name), needle) {
						continue
					}
					where := i18n.Shared(lang, "desktop.agents.inSidebar")
					if each.tab != 0 {
						where = i18n.Shared(lang, "desktop.agents.inEditor")
					}
					ui.KeyInt(each.id)
					row := ui.Row().FillWidth().Height(45.5).PadSides(0, 6, 0, 8).Gap(8).Radius(agentRadiusSM).Items(ui.Center).
						HitWith(ui.ID(), title, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand}).
						Hover(ui.Look{}.Background(t.surfaceHover)).Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
					ink := t.textPrimary
					if each == conversation {
						row = row.Background(t.accentSoft).Hover(ui.Look{}.Background(t.accentSoft))
						ink = t.accentText
					}
					closeClicked := false
					closable := a.canCloseConversation(each)
					row.Children(func() {
						a.agentBadge(each.agent.Key())
						ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(0).Children(func() {
							ui.Text(title).FontSize(12).Weight(gfx.WeightMedium).LineHeight(16.5).Color(ink).Ellipsis()
							ui.Text(i18n.SharedFormat(lang, "desktop.agents.switcher.location", map[string]string{"agent": name, "location": where})).FontSize(11).LineHeight(15).Color(t.textMuted).Ellipsis()
						})
						if attention := conversationAttention(each); attention != agentAttentionNone {
							label, fill, border, badgeInk := "", t.surface2, t.border, t.textMuted
							switch attention {
							case agentAttentionNeedsUser:
								label, fill, border, badgeInk = i18n.Shared(lang, "desktop.agents.attention.needsUser"), t.warningSoft, t.warningBorder, t.warningText
							case agentAttentionPaused:
								label, fill, border, badgeInk = i18n.Shared(lang, "desktop.agents.attention.paused"), t.surface2, t.border, t.textMuted
							case agentAttentionWorking:
								label, fill, border, badgeInk = i18n.Shared(lang, "desktop.agents.working"), t.accentSoft, t.accentBorder, t.accentText
							}
							ui.Row().Shrink(0).PadX(6).Height(20).Radius(agentRadiusSM).Border(1, border).Background(fill).Items(ui.Center).Children(func() {
								ui.Text(label).FontSize(10).Color(badgeInk)
							})
						}
						if closable {
							closeLabel := i18n.Shared(lang, "desktop.agents.closeTab")
							ui.Part("close")
							closeBtn := ui.ButtonBase(closeLabel).Size(20, 20).Radius(agentRadiusXS).Shrink(0).
								Items(ui.Center).Justify(ui.Center).Tooltip(closeLabel).
								Hover(ui.Look{}.Background(t.surfaceActive)).Pressed(ui.Look{}.Background(t.surfaceActive)).
								Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
							closeBtn.Children(func() {
								ui.Icon(icons.X).Size(11, 11).Color(t.textMuted).StateFrom(closeBtn).Hover(ui.Look{}.Color(t.textPrimary))
							})
							closeClicked = closeBtn.Clicked()
						}
					})
					switch {
					case closeClicked:
						target := each
						ui.After(func() { a.closeConversationFromUI(p, target) })
					case row.Clicked():
						target := each
						ui.After(func() {
							a.agentsView.menu, a.agentsView.menuFor = agentsMenuNone, nil
							if target.tab != 0 {
								a.openAgentTab(p, target)
							} else {
								a.selectConversation(target)
								a.agentsView.tab = agentsTabChat
							}
						})
					}
				}
			})
			ui.Part("footer-divider")
			ui.Row().FillWidth().Height(1).Background(t.borderSubtle)
			ui.Row().FillWidth().Height(40).Gap(6).PadX(6).Items(ui.Center).Children(func() {
				newLabel := i18n.Shared(lang, "desktop.agents.new")
				ui.Key("new")
				newButton := ui.ButtonBase(newLabel).Grow(1).Height(28).PadX(8).Gap(5).Radius(agentRadiusSM).Background(t.accentSoft).Border(1, t.accentBorder).Color(t.accentText).Items(ui.Center).Justify(ui.Center).
					Hover(ui.Look{}.Background(t.accentSoft).Border(t.accentBorder).Color(t.accentText))
				newButton.Children(func() {
					ui.Icon(icons.Plus).Size(12, 12).Color(t.accentText)
					ui.Text(newLabel).FontSize(11.5).Weight(gfx.WeightMedium).Color(t.accentText)
				})
				if newButton.Clicked() {
					ui.After(func() {
						v.menu, v.menuFor, v.newMenuInSidebarList = agentsMenuNone, nil, false
						targetEditor := conversation != nil && conversation.tab != 0
						a.newDraftConversation(p, targetEditor)
					})
				}
				historyLabel := i18n.Shared(lang, "desktop.agents.history")
				ui.Key("history")
				historyButton := ui.ButtonBase(historyLabel).Height(28).PadX(8).Gap(5).Radius(agentRadiusSM).Background(t.surface).Border(1, t.border).Color(t.textPrimary).Items(ui.Center).Justify(ui.Center).
					Hover(ui.Look{}.Background(t.surfaceHover).Color(t.textPrimary))
				historyButton.Children(func() {
					ui.Icon(icons.History).Size(12, 12).Color(t.textSecondary)
					ui.Text(historyLabel).FontSize(11.5).Weight(gfx.WeightMedium).Color(t.textPrimary)
				})
				if historyButton.Clicked() {
					ui.After(func() {
						v.menu, v.menuFor = agentsMenuNone, nil
						if conversation != nil && conversation.tab != 0 {
							conversation.historyOpen = true
							a.wantAgentHistory(p)
							return
						}
						a.chooseAgentsTab(p, agentsTabHistory)
					})
				}
			})
		})
	})
	if closed {
		v.menu, v.menuFor = agentsMenuNone, nil
	}
}
