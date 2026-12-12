package workbench

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/hovercard"
)

// The conversation view, the same in the Agent tool window and in an editor tab (agents_tab.go,
// whose frame is in agents_tab_view.go): the transcript with a navigator of the user's prompts
// beside it, the permission requests and plan, the prompt card with the session's settings and
// usage, and a footer naming where the agent works.
//
// The transcript shows rows made from the entries each paint: a prompt is a bubble, a reply its
// Markdown, a run of tool calls one line that opens into the calls, and a completed turn heads
// the work before its last reply with a line saying how long it worked, the work shown until the
// user folds it under that line, with the files it changed and a copy button after the reply.

const (
	// agentSwitcherWidth bounds the tool window bar's switcher of conversations.
	agentSwitcherWidth = 260
	// agentPillHeight is the height of the bar's switcher, the prompt card's settings pills and
	// its + button.
	agentPillHeight = 26
	// agentNavWidth is the width of the navigator in a narrow recorded session.
	agentNavWidth = 14
	// agentNavDots bounds the navigator's dots; more prompts share them.
	agentNavDots = 40
	// agentSendSize is the size of the round Send and Stop buttons.
	agentSendSize = 28
	// agentRingSize is the size of the context and usage rings.
	agentRingSize = 14
	// agentPopupWidth is the width of the settings menu and the usage card.
	agentPopupWidth = 280
	// agentModelPopupMaxWidth matches the model picker in the dock prototype.
	agentModelPopupMaxWidth = 286
	// agentPermissionPopupWidth matches the permission-mode popup in the dock prototype.
	agentPermissionPopupWidth = 270
	// Permission option geometry from CSS 1512–1536 and
	// runs/dock/probe/14-perm-mode-popup-dark-dock.json.
	agentSettingRowPadY   = 7
	agentSettingTitleLine = 16.5
	agentSettingDescLine  = 15
	agentSettingRowGap    = 2
	// Model rows and list geometry follow the probe and prototype markup.
	agentModelTitleLine = 14.5 // runs/dock/probe/15-model-popup-dark-dock.json
	agentModelListMax   = 170  // prototype.html 4838
	// Probe 15: row right 354, list right 366, with 5px ordinary padding.
	agentPopupScrollGutter = 7
	// Effort popup geometry from CSS 1539–1542 and runs/dock2/probe/16-model-effort-dark.json.
	agentEffortPadTop    = 9
	agentEffortPadBottom = 10
	agentEffortPadX      = 11
	agentEffortHeadGap   = 6
	agentEffortRangeRow  = 23
	agentEffortTicksGap  = 2
	// agentNavCardWidth is the width of a prompt's card in the navigator.
	agentNavCardWidth = 260
	// agentBubbleShare bounds the bubble of a prompt the user sent to a share of its row, in
	// percent, and agentBubbleShareWide in an editor tab.
	agentBubbleShare     = 88
	agentBubbleShareWide = 72 // prototype.html:1573
	// prototype.html:742 rounds the bottom-right corner to 4 pt. Viva supports one radius per box.
	agentUserBubbleRadius = 12
	// agentComposerRadius rounds the prompt card, and agentChangedRadius the changed-files card.
	agentComposerRadius = 16
	// agentPromptCardRadius is the composer-card radius in the dock prototype, CSS section 1180.
	agentPromptCardRadius = 13
	agentChangedRadius    = 11
	// agentChangedShown bounds the changed files a turn lists.
	agentChangedShown = 10
	// agentLocationsShown bounds the files a step lists.
	agentLocationsShown = 5
	// agentRowHeadHeight is the height of the head of a turn's work, of a labeled action button
	// and of the settings' chip.
	agentRowHeadHeight = 24
	// agentStepHeight is the height of a step's line on a turn's rail, and agentStepFontSize
	// the size of its words.
	agentStepHeight   = 22
	agentStepFontSize = 12
	// agentCommandFontSize is the size of a command card's words, and of the words of the
	// prompt card's pills and usage.
	agentCommandFontSize = 11.5
	// agentActionFontSize is the size of the words of the buttons under a reply.
	agentActionFontSize = 11.5
	// agentPromptTextX is how far the prompt's text stands in from the prompt card's border,
	// and agentPromptTextXWide in an editor tab.
	agentPromptTextX     = 12
	agentPromptTextXWide = 14
	// agentStopMarkSize is the prototype's stop-round-btn::after square, CSS line 1326.
	agentStopMarkSize = 8
	// agentPromptFolderWidth bounds the prompt before a command, so a long folder name leaves
	// the command room.
	agentPromptFolderWidth = 180
	// agentCommandPadY is how far below a code block's top its first line is (Viva's
	// markdownCodePadY), where the prompt beside a command starts.
	agentCommandPadY = 8
	// agentWorkedTitleLine is CSS 795's button line-height, 12px × 1.375.
	agentWorkedTitleLine = 16.5
	// agentWorkedSubLine is the 15px line box measured for CSS 799 in probe 01.
	agentWorkedSubLine = 15
	// agentThoughtLine is CSS 820's paragraph line-height, 12px × 1.55.
	agentThoughtLine = 18.6
	// agentRailGap is CSS 788's worked-block gap and CSS 801's rail-item gap.
	agentRailGap = 6
	// agentReplyGap is CSS 785's gap between the worked block and reply.
	agentReplyGap = 9
	// agentSectionGap is the gap measured between the user wrap and assistant turn in probe 01.
	agentSectionGap = 12
	// agentWorkedHeadNudge offsets the heading for the measured 1.06 pt excess in the user-wrap-to-assistant gap.
	agentWorkedHeadNudge = -1
)

// agentRowKind says what a transcript row shows.
type agentRowKind uint8

const (
	// agentRowGap says the transcript is not whole.
	agentRowGap agentRowKind = iota
	agentRowUser
	agentRowReply
	agentRowThought
	agentRowNotice
	agentRowTool
	// agentRowWorked is the line that heads a turn's work: a completed turn's shows under it
	// until the user folds it there, and the turn in progress shows it working.
	agentRowWorked
	// agentRowActions follows a completed turn's last reply: its changed files and copy button.
	agentRowActions
	// agentRowWorking says the agent is working.
	agentRowWorking
	// agentRowRecordBefore heads a transcript that shows a recorded session: why the record
	// stops there, or the way to read earlier pages.
	agentRowRecordBefore
	// agentRowRecordAfter ends the History tab's session viewer: the way to read later pages.
	agentRowRecordAfter
)

// agentRow is one transcript row. entry is the index of its entry. The worked line and the
// actions of a turn cover its count entries from from; for a completed turn their entry is its
// last reply, and the worked line of the turn in progress has none.
type agentRow struct {
	kind         agentRowKind
	entry, count int
	from         int
	turn         uint64
}

// layRows makes the rows the transcript shows from its entries, and notes the rows of the
// user's prompts for the navigator.
func (conversation *agentConversation) layRows() {
	t := conversation.transcript
	rows, prompts := conversation.rows[:0], conversation.prompts[:0]
	if conversation.history != nil {
		rows = append(rows, agentRow{kind: agentRowRecordBefore})
	}
	if t.Missed || t.Dropped > 0 {
		rows = append(rows, agentRow{kind: agentRowGap})
	}
	entries := t.Entries
	live := false
	for i := 0; i < len(entries); {
		entry := entries[i]
		if entry.Kind == agents.EntryUser {
			prompts = append(prompts, len(rows))
			rows = append(rows, agentRow{kind: agentRowUser, entry: i, turn: entry.Turn})
			i++
			continue
		}
		if entry.Turn == 0 {
			rows = conversation.spanRows(rows, i, i+1)
			i++
			continue
		}
		turn, j := entry.Turn, i+1
		for j < len(entries) && entries[j].Turn == turn && entries[j].Kind != agents.EntryUser {
			j++
		}
		done, final := turn != t.ActiveTurn, -1
		for k := j - 1; k >= i; k-- {
			if entries[k].Kind == agents.EntryAssistant {
				final = k
				break
			}
		}
		if done && final > i {
			rows = append(rows, agentRow{kind: agentRowWorked, entry: final, from: i, count: j - i, turn: turn})
			if !conversation.folded[turn] {
				rows = conversation.spanRows(rows, i, final)
			}
			rows = append(rows, agentRow{kind: agentRowReply, entry: final, turn: turn})
			rows = conversation.spanRows(rows, final+1, j)
		} else {
			if !done {
				live = true
				rows = append(rows, agentRow{kind: agentRowWorked, entry: -1, from: i, count: j - i, turn: turn})
			}
			rows = conversation.spanRows(rows, i, j)
		}
		if done && final >= 0 {
			rows = append(rows, agentRow{kind: agentRowActions, entry: final, from: i, count: j - i, turn: turn})
		}
		i = j
	}
	// The worked line of the turn in progress says it works once the turn has steps.
	if !live && (t.ActiveTurn != 0 || conversation.busy) {
		rows = append(rows, agentRow{kind: agentRowWorking})
	}
	if history := conversation.history; history != nil && history.viewer {
		rows = append(rows, agentRow{kind: agentRowRecordAfter})
	}
	conversation.rows, conversation.prompts = rows, prompts
}

// spanRows appends the rows of the entries from from to to, none of them a prompt, one row each.
func (conversation *agentConversation) spanRows(rows []agentRow, from, to int) []agentRow {
	entries := conversation.transcript.Entries
	for i := from; i < to; i++ {
		entry := entries[i]
		switch entry.Kind {
		case agents.EntryTool:
			rows = append(rows, agentRow{kind: agentRowTool, entry: i, turn: entry.Turn})
		case agents.EntryAssistant:
			rows = append(rows, agentRow{kind: agentRowReply, entry: i, turn: entry.Turn})
		case agents.EntryThought:
			rows = append(rows, agentRow{kind: agentRowThought, entry: i, turn: entry.Turn})
		case agents.EntryNotice:
			rows = append(rows, agentRow{kind: agentRowNotice, entry: i, turn: entry.Turn})
		}
	}
	return rows
}

// rowKey is the list key of row i: what it shows and the serial of its entry or span's first
// entry, so a row keeps its place and state while rows are added around it.
func (conversation *agentConversation) rowKey(i int) int {
	if i < 0 || i >= len(conversation.rows) {
		return (i&(1<<26-1))<<5 | 31
	}
	row := conversation.rows[i]
	var id uint64
	switch row.kind {
	case agentRowRecordBefore:
		return 3
	case agentRowRecordAfter:
		return 5
	case agentRowGap, agentRowWorking:
	case agentRowWorked, agentRowActions:
		id = conversation.transcript.Entries[row.from].Serial
	default:
		id = conversation.transcript.Entries[row.entry].Serial
	}
	return int(id%(1<<26))<<5 | int(row.kind)<<1
}

// agentSwitcher declares the tool window bar's switcher: the shown conversation's agent icon, or
// a spinner while it works, its title, and how many conversations the window has when it has
// more than one. When every conversation is in an editor tab, conversation is nil and the pill
// summarizes how many are open there. A click lists them all, each saying whether it is in the
// tool window or in an editor tab; picking one shows it where it is.
func (a *App) agentSwitcher(c ui.C, p *project, conversation *agentConversation) {
	v := &a.agentsView
	lang := a.language()
	title := ""
	if conversation != nil {
		title = agentConversationTitle(conversation)
	} else {
		title = i18n.SharedFormat(lang, "desktop.agents.allInEditorPill", map[string]string{"count": strconv.Itoa(len(v.conversations))})
	}
	open := v.menu == agentsMenuSwitch
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	t := a.agentTokens()
	switcher := ui.ButtonBase(c, title).Height(28).Shrink(1).MinWidth(60).MaxWidth(agentSwitcherWidth).
		PadSides(0, 8, 0, 8).Gap(6).Radius(agentRadiusSM).Items(ui.Center).Tooltip(title).
		Hover(ui.Look{}.Background(t.surfaceHover)).Pressed(ui.Look{}.Background(t.surfaceHover)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	if open {
		switcher = switcher.Background(t.surfaceHover)
	}
	switcher.Children(func() {
		switch {
		case conversation != nil && (conversation.transcript.ActiveTurn != 0 || conversation.continuing):
			ui.Spinner(c).Size(13, 13)
		case conversation != nil:
			a.agentBadge(c, conversation.agent.Key())
		default:
			ui.Icon(c, icons.Bot).Size(17, 17).Color(a.colors.Subtle).Shrink(0)
		}
		ui.Text(c, title).FontSize(12.5).Weight(gfx.WeightSemibold).Color(t.textPrimary).Ellipsis().Shrink(1).MinWidth(0)
		if a.agentsHasBackgroundAttention(conversation) {
			ui.Row(c).Size(7, 7).Radius(3.5).Background(t.warning).Shrink(0)
		}
		if n := len(v.conversations); n > 0 && conversation != nil {
			a.agentCountPill(c, strconv.Itoa(n), gfx.Color{}, gfx.Color{})
		}
		ui.Icon(c, icons.AgentChevronDown).Size(11, 11).Color(t.textMuted).Shrink(0)
	})
	if switcher.Clicked() {
		c.After(func() { v.menu, v.switcherQuery = agentsMenuSwitch, "" })
	}
	if !open {
		return
	}
	stays := true
	query := &v.switcherQuery
	spec := ui.PopoverSpec{Align: ui.Start, AlignOffset: -4, Offset: 4, Width: 352, Padding: 1, ConsumeOutsidePress: true}
	closed := a.agentPopover(c.Part("menu"), switcher, &stays, spec, func() {
		t := a.agentTokens()
		ui.Column(c).FillWidth().Gap(0).Hit(ui.ID(c.Part("menu-content")), i18n.Shared(lang, "desktop.agents.sessions")).Children(func() {
			ui.Row(c).FillWidth().Height(33).Gap(6).PadX(10).Items(ui.Center).Children(func() {
				ui.Icon(c, icons.Search).Size(13, 13).Color(t.textMuted)
				searchPlaceholder := i18n.Shared(lang, "desktop.agents.switcher.searchPlaceholderOne")
				if len(v.conversations) != 1 {
					searchPlaceholder = i18n.SharedFormat(lang, "desktop.agents.switcher.searchPlaceholder", map[string]string{"count": strconv.Itoa(len(v.conversations))})
				}
				ui.TextField(c.Key("query"), query, i18n.Shared(lang, "desktop.agents.switcher.search"),
					searchPlaceholder).FillWidth().Shrink(1).MinWidth(0).Height(24).Border(0, gfx.Color{}).Background(gfx.Color{})
			})
			ui.Row(c.Part("search-divider")).FillWidth().Height(1).Background(t.borderSubtle)
			ui.Scroll(c.Part("list")).Scrollbars().FillWidth().Gap(2).PadSides(4, 4, 4, 4).MaxHeight(278).Children(func() {
				needle := strings.ToLower(strings.TrimSpace(*query))
				for i, each := range v.conversations {
					title, name := agentConversationTitle(each), a.agentDisplayName(each.agent.Key())
					if !strings.Contains(strings.ToLower(title), needle) && !strings.Contains(strings.ToLower(name), needle) {
						continue
					}
					where := i18n.Shared(lang, "desktop.agents.inSidebar")
					if each.tab != 0 {
						where = i18n.Shared(lang, "desktop.agents.inEditor")
					}
					row := ui.ButtonBase(c.KeyInt(i), title).FillWidth().Height(45.5).PadSides(0, 8, 0, 8).Gap(8).Radius(agentRadiusSM).Items(ui.Center).
						Hover(ui.Look{}.Background(t.surfaceHover))
					ink := t.textPrimary
					if each == conversation {
						row = row.Background(t.accentSoft).Hover(ui.Look{}.Background(t.accentSoft))
						ink = t.accentText
					}
					row.Children(func() {
						a.agentBadge(c, each.agent.Key())
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(0).Children(func() {
							ui.Text(c, title).FontSize(12).Weight(gfx.WeightMedium).LineHeight(16.5).Color(ink).Ellipsis()
							ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.switcher.location", map[string]string{"agent": name, "location": where})).FontSize(11).LineHeight(15).Color(t.textMuted).Ellipsis()
						})
						if attention := conversationAttention(each); attention != agentAttentionNone {
							label, fill, border, ink := "", t.surface2, t.border, t.textMuted
							switch attention {
							case agentAttentionNeedsUser:
								label, fill, border, ink = i18n.Shared(lang, "desktop.agents.attention.needsUser"), t.warningSoft, t.warningBorder, t.warningText
							case agentAttentionPaused:
								label, fill, border, ink = i18n.Shared(lang, "desktop.agents.attention.paused"), t.surface2, t.border, t.textMuted
							case agentAttentionWorking:
								label, fill, border, ink = i18n.Shared(lang, "desktop.agents.working"), t.accentSoft, t.accentBorder, t.accentText
							}
							ui.Row(c).Shrink(0).PadX(6).Height(20).Radius(agentRadiusSM).Border(1, border).Background(fill).Items(ui.Center).Children(func() {
								ui.Text(c, label).FontSize(10).Color(ink)
							})
						}
					})
					if row.Clicked() {
						c.After(func() {
							a.agentsView.menu = agentsMenuNone
							if each.tab != 0 {
								a.openAgentTab(p, each)
							} else {
								a.selectConversation(each)
							}
						})
					}
				}
			})
			ui.Row(c.Part("footer-divider")).FillWidth().Height(1).Background(t.borderSubtle)
			ui.Row(c).FillWidth().Height(40).Gap(6).PadX(6).Items(ui.Center).Children(func() {
				newLabel := i18n.Shared(lang, "desktop.agents.new")
				newButton := ui.ButtonBase(c.Key("new"), newLabel).Grow(1).Height(28).PadX(8).Gap(5).Radius(agentRadiusSM).Background(t.accentSoft).Border(1, t.accentBorder).Color(t.accentText).Items(ui.Center).Justify(ui.Center).
					Hover(ui.Look{}.Background(t.accentSoft).Border(t.accentBorder).Color(t.accentText))
				newButton.Children(func() {
					ui.Icon(c, icons.Plus).Size(12, 12).Color(t.accentText)
					ui.Text(c, newLabel).FontSize(11.5).Weight(gfx.WeightMedium).Color(t.accentText)
				})
				if newButton.Clicked() {
					c.After(func() {
						v.menu, v.newMenuInSidebarList = agentsMenuNew, false
						if conversation != nil && conversation.tab != 0 {
							v.menu, v.menuFor = agentsMenuTabNew, conversation
						}
					})
				}
				historyLabel := i18n.Shared(lang, "desktop.agents.history")
				historyButton := ui.ButtonBase(c.Key("history"), historyLabel).Height(28).PadX(8).Gap(5).Radius(agentRadiusSM).Background(t.surface).Border(1, t.border).Color(t.textPrimary).Items(ui.Center).Justify(ui.Center).
					Hover(ui.Look{}.Background(t.surfaceHover).Color(t.textPrimary))
				historyButton.Children(func() {
					ui.Icon(c, icons.History).Size(12, 12).Color(t.textSecondary)
					ui.Text(c, historyLabel).FontSize(11.5).Weight(gfx.WeightMedium).Color(t.textPrimary)
				})
				if historyButton.Clicked() {
					c.After(func() { a.chooseAgentsTab(p, agentsTabHistory) })
				}
			})
		})
	})
	if closed {
		v.menu = agentsMenuNone
	}
}

// agentTranscriptView declares the transcript's rows, newest at the bottom, centered at the
// layout's width. It opens at the end and follows new rows while it shows the last one; scrolled
// up, a button takes it back down.
func (a *App) agentTranscriptView(c ui.C, p *project, conversation *agentConversation, layout agentLayout) {
	lang := a.language()
	list := &conversation.list
	// The list follows its end while it shows it, and a list not laid out yet opens there. The
	// navigator's jump to a prompt leaves the end, as a scroll by the user does.
	first, last := list.Visible()
	follow := list.AtEnd() || last < first
	if history := conversation.history; history != nil && (history.keepPending || history.viewer && history.start < history.size) {
		// Reading earlier pages keeps the row that was first in place, and a viewer opened at a
		// search hit stays there.
		follow = false
	}
	conversation.shownRows = conversation.shownRows[:0]
	width, _, _ := agentStreamBounds(layout)
	top, rightPad, bottom, leftPad, rowGap := agentStreamSpacing(layout)
	n := len(conversation.rows)
	conversation.keepRecordRow(list)
	streamGutter := float32(0)
	if conversation.streamGutter {
		streamGutter = 7
	}
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).FillHeight().Children(func() {
		area := ui.List(c, list, n, func(row ui.ListRow) {
			shown := conversation.rows[row.Index]
			gapBefore, gapAfter := float32(0), float32(0)
			if row.Index > 0 {
				gapBefore = agentTranscriptRowGap(conversation.rows[row.Index-1], shown, rowGap)
			}
			if row.Index < n-1 {
				gapAfter = agentTranscriptRowGap(shown, conversation.rows[row.Index+1], rowGap)
			}
			var left, right float32
			padTop, padBottom := gapBefore/2, gapAfter/2
			if row.Index == 0 {
				padTop = top
			}
			if row.Index == n-1 {
				padBottom = bottom
			}
			outerTop, outerBottom := padTop, padBottom
			switch shown.kind {
			case agentRowWorked:
				left = -7
			case agentRowTool, agentRowThought:
				if row.Index > 0 && conversation.rows[row.Index-1].turn == shown.turn && (conversation.rows[row.Index-1].kind == agentRowTool || conversation.rows[row.Index-1].kind == agentRowThought) {
					outerTop = 0
				}
				if row.Index+1 < n && conversation.rows[row.Index+1].turn == shown.turn && (conversation.rows[row.Index+1].kind == agentRowTool || conversation.rows[row.Index+1].kind == agentRowThought) {
					outerBottom = 0
				}
			}
			conversation.shownRows = append(conversation.shownRows, agentShownRow{index: row.Index, box: row.Element})
			// The seven-point gutter appears only while the stream scrolls, as in the prototype.
			row.Element.Column().FillWidth().PadSides(outerTop, rightPad+streamGutter, outerBottom, leftPad).Items(ui.Center)
			if shown.kind == agentRowTool || shown.kind == agentRowThought {
				innerTop, innerBottom := padTop-outerTop, padBottom-outerBottom
				rail := ui.Row(row.C.Part("rail")).FillWidth().MaxWidth(width).Items(ui.Stretch)
				rail.Children(func() {
					ui.Column(row.C.Part("rail-rule")).Width(1.5).FillHeight().Background(a.agentTokens().borderSubtle).Shrink(0)
					ui.Column(row.C.Part("rail-content-box")).FillWidth().MinWidth(0).PadSides(innerTop, 0, innerBottom, 10).Children(func() {
						a.agentRowView(row.C.Part("rail-content"), p, conversation, shown)
					})
				})
			} else {
				content := ui.Column(row.C).FillWidth().MinWidth(0)
				if width != 0 {
					content = content.MaxWidth(width)
				}
				content.MarginSides(0, right, 0, left)
				content.Children(func() { a.agentRowView(row.C, p, conversation, shown) })
			}
		}).Label(i18n.Shared(lang, "desktop.agents.transcript")).Scrollbars().Grow(1).Shrink(1).MinHeight(0).FillWidth().Follow(follow)
		conversation.transcriptBox = area
		scroll := area.ScrollState()
		overflow := scroll.Content > scroll.Viewport
		if conversation.streamGutter != overflow {
			conversation.streamGutter = overflow
			a.invalidator.Invalidate()
		}
		// Where this paint puts the list, not where the last one left it: a list on its way to
		// the end shows no button.
		if scroll := area.ScrollState(); scroll.Max() > 0 && !scroll.Pinned() {
			a.agentScrollDown(c.Part("down"), conversation)
		}
	})
}

// agentTranscriptRowGap returns the gap between adjacent transcript rows using the prototype's flex gaps.
func agentTranscriptRowGap(previous, next agentRow, turnGap float32) float32 {
	if previous.turn != next.turn {
		return turnGap
	}
	if next.kind == agentRowTool || next.kind == agentRowThought {
		if previous.kind == agentRowWorked || previous.kind == agentRowTool || previous.kind == agentRowThought {
			return agentRailGap
		}
	}
	if next.kind == agentRowReply && previous.kind != agentRowUser {
		return agentReplyGap
	}
	return agentSectionGap
}

// agentStreamSpacing returns the stream padding and turn gap for its container query width.
func agentStreamSpacing(layout agentLayout) (top, right, bottom, left, turnGap float32) {
	switch layout {
	case agentLayoutNarrow:
		return 14, 14, 26, 22, 18
	case agentLayoutMedium:
		return 16, 20, 26, 28, 18
	default:
		return 22, 32, 30, 36, 20
	}
}

// agentScrollDown declares the round button over the transcript that scrolls it to the end.
func (a *App) agentScrollDown(c ui.C, conversation *agentConversation) {
	label := i18n.Shared(a.language(), "desktop.agents.scrollToEnd")
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	tokens := a.agentTokens()
	button := ui.ButtonBase(c, label).Absolute().Right(16).Bottom(12).Size(28, 28).Radius(14).
		Background(tokens.popover).Border(1, tokens.borderStrong).Items(ui.Center).Justify(ui.Center).
		Hover(ui.Look{}.Border(tokens.accent)).Draw(agentStreamShadow(tokens.shadowFloat, 14)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring)).Tooltip(label)
	button.Children(func() {
		ui.Icon(c, icons.AgentArrowDown).Size(14, 14).Color(tokens.textSecondary).
			StateFrom(button).Hover(ui.Look{}.Color(tokens.textPrimary))
	})
	if button.Clicked() {
		c.After(func() { conversation.list.ScrollToEnd() })
	}
}

// agentRowView declares one transcript row.
func (a *App) agentRowView(c ui.C, p *project, conversation *agentConversation, row agentRow) {
	t := conversation.transcript
	lang := a.language()
	switch row.kind {
	case agentRowRecordBefore:
		a.agentRecordEdge(c, p, conversation.history, true)
	case agentRowRecordAfter:
		a.agentRecordEdge(c, p, conversation.history, false)
	case agentRowGap:
		a.agentGapRow(c, lang, t)
	case agentRowWorking:
		ui.Row(c).FillWidth().Height(agentStepHeight).Gap(8).Items(ui.Center).Children(func() {
			ui.Spinner(c).Size(12, 12)
			ui.Text(c, i18n.Shared(lang, "desktop.agents.working")).FontSize(agentStepFontSize).Color(a.colors.Subtle)
		})
	case agentRowWorked:
		a.agentWorkedRow(c, lang, conversation, row)
	case agentRowActions:
		a.agentActionsRow(c, p, lang, conversation, row)
	default:
		entry := t.Entries[row.entry]
		switch row.kind {
		case agentRowUser:
			a.agentUserRow(c, p, conversation, entry)
		case agentRowReply:
			complete := entry.Turn == 0 || entry.Turn != t.ActiveTurn
			a.agentMarkdownBlock(c, a.agentMarkdownOf(conversation, entry.Serial, entry.Text), complete)
		case agentRowThought:
			a.agentThoughtRow(c, lang, conversation, entry)
		case agentRowNotice:
			a.agentNoticeRow(c, p, lang, conversation, entry)
		case agentRowTool:
			a.agentToolView(c, p, lang, conversation, entry)
		}
	}
}

// agentUserRow draws the selectable prompt and any attachments on the right. The
// footer takes up space even when hidden, so hovering does not shift the stream.
func (a *App) agentUserRow(c ui.C, p *project, conversation *agentConversation, entry agents.Entry) {
	lang, tokens := a.language(), a.agentTokens()
	share := float32(agentBubbleShare)
	if conversation.tab != 0 {
		share = agentBubbleShareWide
	}
	row := ui.Column(c).FillWidth().Gap(4).Items(ui.End).
		HitWith(ui.ID(c.Part("card")), i18n.Shared(lang, "desktop.agents.you"), gfx.HitOptions{Role: gfx.RoleGroup, SkipTab: true})
	row.Children(func() {
		bubble := ui.Column(c).MaxWidthPercent(share).Shrink(1).MinWidth(0).Radius(agentUserBubbleRadius).Background(tokens.surface2).
			Border(1, tokens.borderSubtle).PadX(12).PadY(9).Gap(7).StateFrom(row).
			Hover(ui.Look{}.Border(tokens.border))
		bubble.Children(func() {
			if len(entry.Attachments) > 0 {
				a.agentAttachments(c, p, entry.Attachments, nil)
				a.agentUserText(c, p, conversation, entry)
			} else if entry.Text != "" {
				ui.TextSelectionArea(c, conversation.selection(entry.Serial)).Children(func() {
					ui.Wrap(c, entry.Text).FontSize(13).LineHeight(20.28).Color(tokens.textPrimary)
				})
			}
		})
		shown := ui.Look{}.Opacity(1)
		foot := ui.Row(c.Part("foot")).Height(22).Gap(8).PadSides(0, 2, 0, 0).Items(ui.Center).Shrink(0).
			Opacity(0).StateFrom(row).Hover(shown).Pressed(shown).Focus(shown)
		foot.Children(func() {
			if entry.Text != "" && a.agentCopyButton(c.Part("copy"), i18n.Shared(lang, "desktop.agents.copyPrompt")) {
				text := entry.Text
				c.After(func() { a.copyAgentText(text) })
			}
			if started := conversation.turnTimes[entry.Turn].started; !started.IsZero() {
				ui.Text(c, agentClockTime(a.now(), started)).FontSize(10.5).LineHeight(15.75).Color(tokens.textMuted).Shrink(0)
			}
		})
	})
}

// agentCopyButton draws the text-only action in the prompt footer and reports a click.
func (a *App) agentCopyButton(c ui.C, label string) bool {
	tokens := a.agentTokens()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	button := ui.ButtonBase(c, label).Height(22).PadX(6).Radius(agentRadiusXS).Shrink(0).Items(ui.Center).Tooltip(label).
		Hover(ui.Look{}.Background(tokens.surfaceHover)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	button.Children(func() {
		ui.Text(c, label).FontSize(11).Color(tokens.textMuted).StateFrom(button).Hover(ui.Look{}.Color(tokens.textPrimary))
	})
	return button.Clicked()
}

// agentActionButton declares a small ghost button of icon, with label beside it when withLabel
// is set, and reports a click on it. Its tooltip is help, or the label of an icon alone.
func (a *App) agentActionButton(c ui.C, label string, icon gfx.Icon, withLabel bool, help string, disabled bool) bool {
	tones := a.agentTones()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	button := ui.ButtonBase(c, label).Shrink(0).Gap(4).Radius(6).Items(ui.Center).Justify(ui.Center).Disabled(disabled).
		Hover(ui.Look{}.Background(tones.hover)).Pressed(ui.Look{}.Background(tones.active)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	if withLabel {
		button = button.Height(agentRowHeadHeight).PadX(7)
	} else {
		button = button.Size(20, 20)
		if help == "" {
			help = label
		}
	}
	if help != "" {
		button = button.Tooltip(help)
	}
	if disabled {
		button = button.Opacity(0.5)
	}
	// Under the pointer the icon and the label take the text color, as the row's background does
	// the hover's.
	hover := ui.Look{}.Color(a.colors.Text)
	button.Children(func() {
		ui.Icon(c, icon).Size(12, 12).Color(a.colors.Subtle).Shrink(0).StateFrom(button).Hover(hover)
		if withLabel {
			ui.Text(c, label).FontSize(agentActionFontSize).Color(a.colors.Subtle).StateFrom(button).Hover(hover)
		}
	})
	return !disabled && button.Clicked()
}

// agentRowHead is the quiet button that heads a row which opens and folds: a turn's work, a
// thought or a step's output. Its children follow.
func (a *App) agentRowHead(c ui.C, label string) ui.Box {
	tones := a.agentTones()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	return ui.ButtonBase(c, label).Height(agentRowHeadHeight).Shrink(1).MinWidth(0).PadX(7).Gap(6).Radius(6).Items(ui.Center).
		Hover(ui.Look{}.Background(tones.hover)).Pressed(ui.Look{}.Background(tones.active)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
}

// agentChevron declares the chevron of a head that opens, size across, pointing down while open.
func (a *App) agentChevron(c ui.C, open bool, size float32) {
	chevron := icons.ChevronRight
	if open {
		chevron = icons.ChevronDown
	}
	ui.Icon(c, chevron).Size(size, size).Color(a.agentTokens().textMuted).Shrink(0)
}

// agentStepCard is the card a step shows in: a command run, a thought opened or a step's output.
// Its children follow.
func (a *App) agentStepCard(c ui.C) ui.Box {
	tokens := a.agentTokens()
	return ui.Column(c).FillWidth().Radius(agentRadiusMD).Border(1, tokens.border).Background(tokens.elevated).Clip()
}

// agentThoughtRow declares the agent's reasoning on its turn's rail: a quiet toggle that opens
// into the text, in a card.
func (a *App) agentThoughtRow(c ui.C, lang i18n.Language, conversation *agentConversation, entry agents.Entry) {
	tokens := a.agentTokens()
	open := conversation.expanded[entry.Serial]
	label := i18n.Shared(lang, "desktop.agents.thinking")
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Row(c).FillWidth().Children(func() {
			focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
			head := ui.ButtonBase(c.Part("head"), label).Shrink(1).MinWidth(0).PadSides(3, 6, 3, 6).
				MarginLeft(-6).Radius(agentRadiusXS).Gap(5).Items(ui.Center).
				Hover(ui.Look{}.Background(tokens.surfaceHover)).
				Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
			head.Children(func() {
				ui.Icon(c, icons.Sparkles).Size(9.5, 14.5).Color(tokens.purpleText).Shrink(0)
				ui.Text(c, label).FontSize(agentStepFontSize).LineHeight(agentWorkedTitleLine).Color(tokens.textSecondary).
					StateFrom(head).Hover(ui.Look{}.Color(tokens.textPrimary)).Ellipsis().Shrink(1).MinWidth(0)
				chevron := icons.ChevronRight
				if open {
					chevron = icons.ChevronDown
				}
				ui.Icon(c, chevron).Size(10, 10).Color(tokens.textSecondary).StateFrom(head).Hover(ui.Look{}.Color(tokens.textPrimary)).Shrink(0)
			})
			if head.Clicked() {
				serial := entry.Serial
				c.After(func() { conversation.toggleExpanded(serial) })
			}
		})
		if open {
			ui.Column(c.Part("body")).FillWidth().Radius(agentRadiusMD).Border(1, tokens.borderSubtle).Background(tokens.elevated).Children(func() {
				ui.TextSelectionArea(c.Part("body-text"), conversation.selection(entry.Serial)).FillWidth().PadX(10).PadY(8).Children(func() {
					ui.Paragraph(c, entry.Text, 0).FontSize(agentStepFontSize).LineHeight(agentThoughtLine).Color(tokens.textSecondary)
				})
			})
		}
	})
}

// agentNoticeRow declares a notice: the backend's text, or why a turn did not complete.
func (a *App) agentNoticeRow(c ui.C, p *project, lang i18n.Language, conversation *agentConversation, entry agents.Entry) {
	color := a.colors.Subtle
	if entry.Level == "warning" || entry.Level == "error" {
		color = a.colors.Warning
	}
	text := entry.Text
	recovery, update := a.conversationCLIRecovery(p, conversation, entry)
	if update {
		text = i18n.SharedFormat(lang, "desktop.agents.cliRecovery.description", map[string]string{"version": recovery.Version, "model": recovery.Model})
	}
	if text == "" {
		text = agentNoticeText(lang, entry.Code)
	}
	ui.Row(c).FillWidth().Gap(6).Items(ui.Start).Children(func() {
		ui.Icon(c, icons.CircleAlert).Size(13, 13).Color(color).Shrink(0)
		if !update {
			ui.Wrap(c, text).FontSize(a.theme.Metrics.FontSizeS).Color(color).Grow(1).Shrink(1)
			return
		}
		ui.Column(c.Part("cli-recovery")).Items(ui.Start).Gap(5).Grow(1).Shrink(1).Children(func() {
			ui.Wrap(c, text).FontSize(a.theme.Metrics.FontSizeS).Color(color).FillWidth()
			if ui.Button(c.Part("update-cli"), i18n.SharedFormat(lang, "desktop.agents.cliRecovery.action", map[string]string{"agent": conversation.agent.DisplayName})).Outline().Small().Clicked() {
				a.openCLIRecovery(recovery)
			}
		})
	})
}

// agentToolIcon is the icon of a tool call of kind, as the Agent Client Protocol names kinds.
func agentToolIcon(kind string) gfx.Icon {
	switch kind {
	case "read":
		return icons.FileText
	case "edit":
		return icons.Pencil
	case "delete":
		return icons.Trash2
	case "move":
		return icons.ArrowUpRight
	case "search":
		return icons.Search
	case "execute":
		return icons.SquareTerminal
	case "think":
		return icons.Sparkles
	case "fetch":
		return icons.ExternalLink
	}
	return icons.Wrench
}

// agentToolState declares the state of a tool call: a spinner while it runs, a mark when it
// failed, nothing once it completed. The state's words are its tooltip.
func (a *App) agentToolState(c ui.C, lang i18n.Language, status string) {
	running := status == "pending" || status == "inProgress"
	if !running && status != "failed" {
		return
	}
	// Tooltip needs an element with an identity: the mark is a status the pointer can rest on.
	label := agentToolStatus(lang, status)
	sk := c.Part("state")
	ui.Row(sk).Shrink(0).Items(ui.Center).
		HitWith(ui.ID(sk), label, gfx.HitOptions{Role: gfx.RoleStatus, SkipFocus: true}).
		Tooltip(label).Children(func() {
		if running {
			ui.Spinner(c).Size(11, 11)
		} else {
			ui.Icon(c, icons.CircleX).Size(12, 12).Color(a.colors.Warning).Shrink(0)
		}
	})
}

// agentStepVerb says what a tool call of kind did, leading its step on the rail: "Analyzed" for a
// read, "Ran" for a command. A kind the Agent Client Protocol does not name has none.
func agentStepVerb(lang i18n.Language, kind string) string {
	switch kind {
	case "read":
		return i18n.Shared(lang, "desktop.agents.step.read")
	case "edit":
		return i18n.Shared(lang, "desktop.agents.step.edited")
	case "delete":
		return i18n.Shared(lang, "desktop.agents.step.deleted")
	case "move":
		return i18n.Shared(lang, "desktop.agents.step.moved")
	case "search":
		return i18n.Shared(lang, "desktop.agents.step.searched")
	case "execute":
		return i18n.Shared(lang, "desktop.agents.step.ran")
	case "fetch":
		return i18n.Shared(lang, "desktop.agents.step.fetched")
	}
	return ""
}

// agentToolTitle is how a tool call is named: the title its backend gave, else "Tool call".
func agentToolTitle(lang i18n.Language, entry agents.Entry) string {
	if entry.Title != "" {
		return entry.Title
	}
	return i18n.Shared(lang, "desktop.agents.step.tool")
}

// agentToolView declares a tool call on its turn's rail. A command shows in a card of its own. A
// call that reads or changes files says what it did beside a pill for each file, which opens it;
// another says what it did and its title. Output a call has opens under it in a card.
func (a *App) agentToolView(c ui.C, p *project, lang i18n.Language, conversation *agentConversation, entry agents.Entry) {
	if entry.ToolKind == "execute" {
		a.agentCommandCard(c, p, lang, conversation, entry)
		return
	}
	tokens := a.agentTokens()
	output := strings.TrimRight(entry.Output, "\n")
	// A call that changed a file opens into the change even without output.
	hasBody := output != "" || entry.Diff != nil
	open := hasBody && conversation.expanded[entry.Serial]
	diff := a.ensureAgentEntryDiff(p, conversation, entry)
	counts := func() {
		if diff != nil && diff.ready {
			a.agentDiffCounts(c, diff.file.Additions, diff.file.Deletions)
		}
	}
	verb := agentStepVerb(lang, entry.ToolKind)
	files := entry.Locations
	if verb == "" || entry.ToolKind == "search" || entry.ToolKind == "fetch" {
		files = nil
	}
	if len(files) > agentLocationsShown {
		files = files[:agentLocationsShown]
	}
	title := agentToolTitle(lang, entry)
	toggle := func() {
		serial := entry.Serial
		c.After(func() { conversation.toggleExpanded(serial) })
	}
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		if len(files) > 0 {
			home, _ := os.UserHomeDir()
			dir := agentFileDir(p, conversation)
			ui.Flow(c).FillWidth().MinHeight(24).Gap(6).LineGap(6).Items(ui.Center).Children(func() {
				ui.Row(c).Height(24).Items(ui.Center).Shrink(0).Children(func() {
					ui.Text(c, verb).FontSize(agentStepFontSize).Color(tokens.textMuted)
				})
				for i, location := range files {
					a.agentFilePill(c.KeyInt(i), p, dir, home, location)
				}
				counts()
				a.agentToolState(c, lang, entry.Status)
				if hasBody {
					button := a.agentRowHead(c.Part("output"), i18n.Shared(lang, "desktop.agents.step.output")).
						Size(agentStepHeight, agentStepHeight).PadX(0).Justify(ui.Center).Tooltip(i18n.Shared(lang, "desktop.agents.step.output"))
					button.Children(func() { a.agentChevron(c, open, 11) })
					if button.Clicked() {
						toggle()
					}
				}
			})
		} else {
			ui.Row(c).FillWidth().Children(func() {
				line := ui.Row(c).Height(24).Shrink(1).MinWidth(0).Gap(6).Items(ui.Center)
				if hasBody {
					line = a.agentRowHead(c.Part("head"), title).Height(24).Gap(6).PadSides(0, 6, 0, 0)
				}
				line.Children(func() {
					if verb != "" {
						ui.Text(c, verb).FontSize(agentStepFontSize).Color(tokens.textMuted).Shrink(0)
					} else {
						ui.Icon(c, agentToolIcon(entry.ToolKind)).Size(12, 12).Color(tokens.textMuted).Shrink(0)
					}
					ui.Text(c, title).FontSize(agentStepFontSize).Color(tokens.textSecondary).Ellipsis().Shrink(1).MinWidth(0)
					counts()
					a.agentToolState(c, lang, entry.Status)
					if hasBody {
						a.agentChevron(c, open, 11)
					}
				})
				if hasBody && line.Clicked() {
					toggle()
				}
			})
		}
		if open && diff != nil {
			a.agentToolDiffPreview(c, p, lang, conversation, entry, diff, agentDiffPreviewHeight)
		}
		if open && output != "" {
			a.agentStepCard(c).Children(func() {
				ui.TextSelectionArea(c, conversation.selection(entry.Serial)).FillWidth().PadX(10).PadY(7).Children(func() {
					a.agentToolOutput(c, lang, conversation, entry, output)
				})
			})
		}
	})
}

// agentToolOutput declares a tool call's output in the quiet monospaced text of a step's card:
// its last lines, or all of it in a bounded scroll once the user shows it, and under it a toggle
// between the two for output longer than its last lines, and a button that copies all of it.
func (a *App) agentToolOutput(c ui.C, lang i18n.Language, conversation *agentConversation, entry agents.Entry, output string) {
	lines := strings.Count(output, "\n") + 1
	long := lines > agentToolOutputLines
	expanded := long && conversation.expandedOutput[entry.Serial]
	text := func(c ui.C, value string, maxLines int) {
		ui.Paragraph(c, strings.ReplaceAll(value, "\t", "    "), maxLines).
			FontSize(agentCommandFontSize).LineHeight(agentCommandFontSize * 1.5).Mono().Color(a.colors.Subtle).FillWidth()
	}
	if expanded {
		// Zero lines is no limit: the scroll bounds the whole output.
		ui.Scroll(c.Part("output-scroll")).Scrollbars().FillWidth().MaxHeight(agentOutputScrollHeight).Children(func() {
			text(c, output, 0)
		})
	} else {
		text(c, lastLines(output, agentToolOutputLines), agentToolOutputLines)
	}
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).PadSides(4, 0, 0, 0).Children(func() {
		if long {
			label, action := i18n.SharedFormat(lang, "desktop.agents.output.showAll", map[string]string{"lines": strconv.Itoa(lines)}), "agents.output.expand"
			if expanded {
				label, action = i18n.Shared(lang, "desktop.agents.output.collapse"), "agents.output.collapse"
			}
			if a.agentActionButton(c.Part("output-toggle"), label, agentOutputToggleIcon(expanded), true, "", false) {
				serial, next := entry.Serial, !expanded
				c.After(func() {
					a.performed(action, surfaceButton)
					if conversation.expandedOutput == nil {
						conversation.expandedOutput = map[uint64]bool{}
					}
					if next {
						conversation.expandedOutput[serial] = true
					} else {
						delete(conversation.expandedOutput, serial)
					}
				})
			}
		}
		ui.Spacer(c)
		if a.agentActionButton(c.Part("output-copy"), i18n.Shared(lang, "desktop.agents.output.copy"), icons.Copy, false, "", false) {
			c.After(func() { a.copyAgentText(output) })
		}
	})
}

// agentOutputToggleIcon is the icon of the toggle that shows a tool call's whole output, or its
// last lines again.
func agentOutputToggleIcon(expanded bool) gfx.Icon {
	if expanded {
		return icons.ChevronUp
	}
	return icons.ChevronDown
}

// agentCommandCard declares a command the agent ran on its turn's rail: a step that says it ran
// the command, folded until the user opens it into a card holding the folder's prompt, the
// command colored as a shell script and, under a rule, the end of its output. When the backend
// sent the command apart from the title, the head says what the command was for in the title's
// words and only the card shows the command; otherwise the head shows the title as the command.
func (a *App) agentCommandCard(c ui.C, p *project, lang i18n.Language, conversation *agentConversation, entry agents.Entry) {
	tones := a.agentTones()
	title := agentToolTitle(lang, entry)
	command, described := agentCommandOf(entry), entry.Command != ""
	output := strings.TrimRight(entry.Output, "\n")
	open := conversation.expanded[entry.Serial]
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Children(func() {
			head := a.agentRowHead(c.Part("head"), title).Height(agentStepHeight).PadSides(0, 6, 0, 0)
			head.Children(func() {
				ui.Text(c, agentStepVerb(lang, entry.ToolKind)).FontSize(agentStepFontSize).Color(a.colors.Subtle).Shrink(0)
				if described {
					ui.Text(c, agentOneLine(title)).FontSize(agentStepFontSize).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
				} else {
					ui.Text(c, agentOneLine(title)).FontSize(agentCommandFontSize).Mono().Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
				}
				a.agentToolState(c, lang, entry.Status)
				a.agentChevron(c, open, 11)
			})
			if head.Clicked() {
				serial := entry.Serial
				c.After(func() { conversation.toggleExpanded(serial) })
			}
		})
		if !open {
			return
		}
		prompt := "$"
		if p != nil && p.root != "" {
			home, _ := os.UserHomeDir()
			prompt = agentPromptFolder(p.root, home) + " $"
		}
		// A tool call has no reply of its own, so its serial keys the view of its command.
		md := a.agentMarkdownOf(conversation, entry.Serial, agentShellBlock(command))
		md.bare = true
		a.agentStepCard(c).Children(func() {
			// The prompt leads the command's first line, at the size of the block's code and as
			// far down as the block puts its first line; the command's next lines hang under its
			// first.
			ui.Row(c).FillWidth().Items(ui.Start).Children(func() {
				ui.Text(c, prompt).FontSize(max(a.theme.Metrics.FontSizeM-1, 9)).Mono().Color(a.colors.Subtle).
					PadSides(agentCommandPadY, 0, 0, 10).Ellipsis().MaxWidth(agentPromptFolderWidth).Shrink(0)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					a.agentMarkdownBlock(c.Part("command"), md, true)
				})
			})
			if output != "" {
				ui.Column(c).FillWidth().Height(1).Background(tones.line)
				ui.TextSelectionArea(c, conversation.selection(entry.Serial)).FillWidth().PadSides(7, 10, 9, 10).Children(func() {
					a.agentToolOutput(c, lang, conversation, entry, output)
				})
			}
		})
	})
}

// agentCommandOf is the command line an execute call ran: the one the backend sent apart from
// the title, or else the title, which then is the command.
func agentCommandOf(entry agents.Entry) string {
	if entry.Command != "" {
		return entry.Command
	}
	return entry.Title
}

// agentOneLine is text on one line, its runs of spaces, tabs and line breaks each one space, for
// the head of a step.
func agentOneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// agentShellBlock is command as a fenced Markdown block of shell script, fenced with more
// backticks than any run inside it, so the block holds the command as written.
func agentShellBlock(command string) string {
	longest, run := 0, 0
	for _, r := range command {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", max(3, longest+1))
	return fence + "bash\n" + command + "\n" + fence + "\n"
}

// agentPromptFolder names the folder a command ran in as a shell's prompt does, short beside the
// command: the home folder as ~, a folder in it as ~/name, one deeper in it as ~/…/name and any
// other by its name alone.
func agentPromptFolder(root, home string) string {
	root = filepath.Clean(root)
	if home != "" {
		home = filepath.Clean(home)
		switch relative, err := filepath.Rel(home, root); {
		case root == home:
			return "~"
		case filepath.Dir(root) == home:
			return "~/" + filepath.Base(root)
		case err == nil && !strings.HasPrefix(relative, ".."):
			return "~/…/" + filepath.Base(root)
		}
	}
	return filepath.Base(root)
}

// agentFilePill declares the pill of a file a step touched: the badge of its kind, its name and
// the line, opening the file there. Its tooltip is where the file is, home written as ~.
func (a *App) agentFilePill(c ui.C, p *project, dir, home string, location agents.ToolLocation) {
	tokens := a.agentTokens()
	location.Path = agentFilePath(dir, location.Path)
	name := filepath.Base(location.Path)
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	pill := ui.ButtonBase(c, name).Height(22).PadX(7).Gap(5).Radius(agentRadiusXS).Shrink(1).MinWidth(0).Items(ui.Center).
		Border(1, tokens.borderSubtle).Background(tokens.surface).
		Hover(ui.Look{}.Border(tokens.accentBorder).Background(tokens.accentSoft)).
		Pressed(ui.Look{}.Border(tokens.accentBorder).Background(tokens.accentSoft)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring)).Tooltip(agentHomePath(agentShownPath(p, location.Path), home))
	pill.Children(func() {
		if tag, fill, ink, ok := a.agentFileBadge(name); ok {
			ui.Row(c).Shrink(0).PadX(4).PadY(1).Radius(agentRadiusXS).Background(fill).Children(func() {
				ui.Text(c, tag).FontSize(9.5).Weight(gfx.WeightBold).Mono().Color(ink)
			})
		}
		ui.Text(c, name).FontSize(11).Mono().Color(tokens.textPrimary).StateFrom(pill).Hover(ui.Look{}.Color(tokens.accentText)).
			Pressed(ui.Look{}.Color(tokens.accentText)).Ellipsis().Shrink(1).MinWidth(0)
		if location.Line > 0 {
			// i18n-exempt: identifier: source line number anchor prefix
			ui.Text(c, "#L"+strconv.FormatUint(location.Line, 10)).FontSize(10.5).Mono().Color(tokens.textMuted).Shrink(0)
		}
	})
	if pill.Clicked() {
		path, line := location.Path, int(location.Line)
		c.After(func() { a.openAgentFile(p, path, line) })
	}
}

// agentFileDir is the directory the relative paths of conversation's tool calls are relative to:
// the recorded session's directory for a session read from its record, else the project's root,
// where a conversation's CLI starts. Codex names the files a command reads relative to the
// command's directory, and its record keeps them so.
func agentFileDir(p *project, conversation *agentConversation) string {
	if conversation != nil && conversation.history != nil && conversation.history.cwd != "" {
		return conversation.history.cwd
	}
	if p != nil {
		return p.root
	}
	return ""
}

// agentFilePath is path as an absolute path: a relative one is joined to dir, the directory
// agentFileDir gives. A relative path with no dir to join stays as it is.
func agentFilePath(dir, path string) string {
	if path == "" || filepath.IsAbs(path) || dir == "" {
		return path
	}
	return filepath.Join(dir, path)
}

// agentShownPath is how a file a tool call touches is named: relative to the folder when it is
// below it.
func agentShownPath(p *project, path string) string {
	if p != nil && p.root != "" {
		if relative, err := filepath.Rel(p.root, path); err == nil && relative != "." && !strings.HasPrefix(relative, "..") {
			return relative
		}
	}
	return path
}

// agentStepCount counts the steps among entries: the tool calls and the thoughts.
func agentStepCount(entries []agents.Entry) int {
	n := 0
	for _, entry := range entries {
		if entry.Kind == agents.EntryTool || entry.Kind == agents.EntryThought {
			n++
		}
	}
	return n
}

// agentWorkedRow declares the lines that head a turn's work. A completed turn that was timed says
// how long it worked on a line of its own and what kinds of steps it took on a quiet line below;
// one not timed says only the kinds. Its steps before its last reply show under these lines, and
// a click on the head folds them there or shows them again. While the turn runs a spinner leads the kinds and its steps show.
func (a *App) agentWorkedRow(c ui.C, lang i18n.Language, conversation *agentConversation, row agentRow) {
	tokens := a.agentTokens()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	entries := conversation.transcript.Entries
	turn := entries[row.from : row.from+row.count]
	live := row.entry < 0
	steps := turn
	if !live {
		steps = entries[row.from:row.entry]
	}
	took, timed := conversation.worked(row.turn)
	kinds := agentActivityKinds(lang, steps)
	ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
		if live {
			if agentStepCount(steps) == 0 {
				kinds = i18n.Shared(lang, "desktop.agents.working")
			}
			ui.Row(c).Height(agentRowHeadHeight).Shrink(1).MinWidth(0).PadX(7).Gap(6).Items(ui.Center).Children(func() {
				ui.Spinner(c).Size(12, 12)
				ui.Text(c, kinds).FontSize(agentStepFontSize).Color(tokens.textMuted).Ellipsis().Shrink(1).MinWidth(0)
			})
			return
		}
		open := !conversation.folded[row.turn]
		rowBox := ui.Row(c).FillWidth().Items(ui.Start).MarginTop(agentWorkedHeadNudge)
		rowBox.Children(func() {
			head := ui.Column(c.Part("head")).FillWidth().MinWidth(0).PadSides(4, 7, 4, 7).Gap(1).Radius(agentRadiusSM).
				Hit(ui.ID(c.Part("head")), agentActivityLabel(lang, steps, took, timed)).
				Hover(ui.Look{}.Background(tokens.surfaceHover)).Pressed(ui.Look{}.Background(tokens.surfaceActive)).
				Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
			head.Children(func() {
				ui.Row(c).Gap(6).Items(ui.Center).Children(func() {
					if timed {
						ui.Text(c, agentWorkedFor(lang, took)).FontSize(agentStepFontSize).LineHeight(agentWorkedTitleLine).Weight(gfx.WeightMedium).
							Color(tokens.textSecondary).Ellipsis().Shrink(1).MinWidth(0)
					} else {
						ui.Text(c, kinds).FontSize(agentStepFontSize).LineHeight(agentWorkedTitleLine).Color(tokens.textMuted).Ellipsis().Shrink(1).MinWidth(0)
					}
					a.agentChevron(c, open, 11)
				})
				if timed {
					ui.Text(c, kinds).FontSize(agentStepFontSize - 1).LineHeight(agentWorkedSubLine).Color(tokens.textMuted).Ellipsis().Shrink(1).MinWidth(0)
				}
			})
			if head.Clicked() {
				turn := row.turn
				c.After(func() { conversation.toggleFolded(turn) })
			}
		})
	})
}

// agentWorkedFor says how long a completed turn worked: "Worked for 1m 12s".
func agentWorkedFor(lang i18n.Language, took time.Duration) string {
	return i18n.SharedFormat(lang, "desktop.agents.activity.workedFor", map[string]string{"duration": agentDuration(lang, took)})
}

// agentActivityLabel says what a turn's steps did and how long it worked: "Explored files, ran
// commands, edited files · 42s", without the time when it was not timed.
func agentActivityLabel(lang i18n.Language, steps []agents.Entry, took time.Duration, timed bool) string {
	label := agentActivityKinds(lang, steps)
	if timed {
		label += " · " + agentDuration(lang, took)
	}
	return label
}

// agentActivityKinds says what a turn's steps did, by kind in the order each kind first came:
// "Explored files, ran commands, edited files". Steps of no kind it names say it worked.
func agentActivityKinds(lang i18n.Language, steps []agents.Entry) string {
	var kinds []string
	for _, step := range steps {
		kind := agentActivityKind(lang, step)
		if kind != "" && !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
	}
	label := i18n.Shared(lang, "desktop.agents.activity.worked")
	if len(kinds) > 0 {
		label = agentCapitalized(i18n.SharedFormat(lang, "desktop.agents.activity.did", map[string]string{
			"list": strings.Join(kinds, i18n.Shared(lang, "desktop.agents.activity.separator")),
		}))
	}
	return label
}

// agentActivityKind is the words for what a step did, by the kind the Agent Client
// Protocol gives its tool call: reading and searching explore files, editing, deleting and
// moving them edit them. A reply step has none.
func agentActivityKind(lang i18n.Language, step agents.Entry) string {
	switch step.Kind {
	case agents.EntryThought:
		return i18n.Shared(lang, "desktop.agents.activity.thought")
	case agents.EntryTool:
	default:
		return ""
	}
	switch step.ToolKind {
	case "read", "search":
		return i18n.Shared(lang, "desktop.agents.activity.explored")
	case "execute":
		return i18n.Shared(lang, "desktop.agents.activity.ran")
	case "edit", "delete", "move":
		return i18n.Shared(lang, "desktop.agents.activity.edited")
	case "fetch":
		return i18n.Shared(lang, "desktop.agents.activity.fetched")
	case "think":
		return i18n.Shared(lang, "desktop.agents.activity.thought")
	}
	return i18n.Shared(lang, "desktop.agents.activity.used")
}

// agentCapitalized is text with its first letter in upper case, as a list of what a turn did
// starts a line in English; a script without case is left as it is.
func agentCapitalized(text string) string {
	r, size := utf8.DecodeRuneInString(text)
	if r == utf8.RuneError {
		return text
	}
	return string(unicode.ToUpper(r)) + text[size:]
}

// agentDuration writes how long a turn took: "42s", "17m 7s" or "1h 5m".
func agentDuration(lang i18n.Language, took time.Duration) string {
	seconds := int(took.Round(time.Second) / time.Second)
	switch {
	case seconds < 60:
		return i18n.SharedFormat(lang, "desktop.agents.duration.seconds", map[string]string{"seconds": strconv.Itoa(seconds)})
	case seconds < 3600:
		return i18n.SharedFormat(lang, "desktop.agents.duration.minutes", map[string]string{
			"minutes": strconv.Itoa(seconds / 60), "seconds": strconv.Itoa(seconds % 60),
		})
	}
	return i18n.SharedFormat(lang, "desktop.agents.duration.hours", map[string]string{
		"hours": strconv.Itoa(seconds / 3600), "minutes": strconv.Itoa(seconds % 3600 / 60),
	})
}

// agentActionsRow declares what follows a completed turn's last reply: the card of the files the
// turn changed, each opening the file, then the buttons that copy the reply and, after the last
// prompt, send that prompt again, and when the turn ended.
func (a *App) agentActionsRow(c ui.C, p *project, lang i18n.Language, conversation *agentConversation, row agentRow) {
	t := conversation.transcript
	turnEntries := t.Entries[row.from : row.from+row.count]
	files := t.Files.Spans[t.Entries[row.from].Serial]
	reply := t.Entries[row.entry].Text
	tokens := a.agentTokens()
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		if len(files) > 0 {
			ui.Column(c.Part("changed")).FillWidth().Radius(agentRadiusMD).Border(1, tokens.borderSubtle).Background(tokens.elevated).
				Clip().Children(func() {
				ui.Row(c).FillWidth().Height(35).PadSides(6, 10, 6, 10).Items(ui.Center).Background(tokens.surface).DrawOver(func(dc *ui.DrawContext) {
					dc.Canvas.Fill(gfx.Rect{X: dc.Rect.X, Y: dc.Rect.Y + dc.Rect.Height - 1, Width: dc.Rect.Width, Height: 1}, tokens.borderSubtle)
				}).Children(func() {
					ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.changedFiles", map[string]string{"count": strconv.Itoa(len(files))})).
						FontSize(11.5).Weight(gfx.WeightMedium).Color(tokens.textSecondary).Ellipsis().Shrink(1).MinWidth(0)
				})
				for i, path := range files {
					if i == agentChangedShown {
						break
					}
					shown := agentShownPath(p, path)
					added, deleted, counted := a.agentFileDiffStats(p, conversation, turnEntries, path)
					help := i18n.SharedFormat(lang, "desktop.agents.stream2.openDiffOf", map[string]string{"path": path})
					ui.Column(c.KeyInt(i)).FillWidth().Children(func() {
						file := ui.ButtonBase(c.Part("diff"), shown).FillWidth().Height(29.25).PadSides(6, 10, 6, 10).
							Gap(8).Items(ui.Center).Justify(ui.Between).Hover(ui.Look{}.Background(tokens.surfaceHover)).Tooltip(help)
						file.Children(func() {
							ui.Row(c).Gap(6).Items(ui.Center).Shrink(1).MinWidth(0).Children(func() {
								a.agentFileBadgeBox(c, path)
								ui.Text(c, shown).FontSize(11.5).Weight(gfx.WeightMedium).Mono().Color(tokens.textPrimary).Ellipsis().Shrink(1).MinWidth(0)
							})
							ui.Row(c).Gap(4).Items(ui.Center).Shrink(0).Children(func() {
								label := i18n.Shared(lang, "desktop.agents.diff.openFile")
								visible := ui.Look{}.Opacity(1)
								open := ui.ButtonBase(c.Part("open-file"), label).Size(17, 17).Radius(agentRadiusXS).
									Items(ui.Center).Justify(ui.Center).Opacity(0).StateFrom(file).Hover(visible).Focused(visible).Tooltip(label)
								open.Children(func() { ui.Icon(c, icons.ArrowUpRight).Size(12, 12).Color(tokens.textSecondary) })
								if open.Clicked() {
									c.After(func() { a.openAgentFile(p, path, 0) })
								}
								if counted {
									a.agentDiffCounts(c, added, deleted)
								}
							})
						})
						if file.Clicked() {
							c.After(func() { a.openAgentChangedFileDiff(p, conversation, path, files) })
						}
					})
				}
			})
		}
		ui.Row(c).FillWidth().PadSides(2, 0, 0, 0).Gap(8).Items(ui.Center).Children(func() {
			ui.Row(c).Gap(4).Items(ui.Center).Children(func() {
				if a.agentFootAction(c.Part("copy"), i18n.Shared(lang, "desktop.agents.copyReply"), "", reply == "") {
					c.After(func() { a.copyAgentText(reply) })
				}
				if prompt := conversation.lastPrompt(); prompt >= 0 && t.Entries[prompt].Turn == row.turn {
					if a.agentFootAction(c.Part("regenerate"), i18n.Shared(lang, "desktop.agents.stream2.regenerateAction"),
						i18n.Shared(lang, "desktop.agents.regenerateHelp"), !conversation.canRegenerate(prompt)) {
						serial := t.Entries[prompt].Serial
						c.After(func() { a.regenerate(p, conversation, serial) })
					}
				}
			})
			ui.Spacer(c)
			if ended := conversation.turnTimes[row.turn].ended; !ended.IsZero() {
				ui.Text(c, agentClockTime(a.now(), ended)).FontSize(11).Color(tokens.textMuted).Shrink(0)
			}
		})
	})
}

// agentFootAction draws a text-only turn action (prototype CSS 1063–1069).
func (a *App) agentFootAction(c ui.C, label, help string, disabled bool) bool {
	tokens := a.agentTokens()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	button := ui.ButtonBase(c, label).Height(22).PadX(6).Radius(agentRadiusXS).Items(ui.Center).Shrink(0).
		Hover(ui.Look{}.Background(tokens.surfaceHover)).Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring)).Disabled(disabled)
	if help != "" {
		button.Tooltip(help)
	}
	if disabled {
		button.Opacity(0.5)
	}
	button.Children(func() {
		ui.Text(c, label).FontSize(11).Color(tokens.textMuted).StateFrom(button).Hover(ui.Look{}.Color(tokens.textPrimary))
	})
	return !disabled && button.Clicked()
}

// agentClockTime writes when something happened: the time of day on the day of now, else the
// date as well.
func agentClockTime(now, at time.Time) string {
	now, at = now.Local(), at.Local()
	if y, m, d := at.Date(); now.Year() == y && now.Month() == m && now.Day() == d {
		return at.Format("15:04")
	}
	return at.Format("01-02 15:04")
}

// agentSendChord sends the prompt: ⌘↩ on macOS, Ctrl+Enter elsewhere.
var agentSendChord = keymap.Chord{Modifiers: keymap.Primary, Key: gfx.KeyEnter}

// agentPromptCard declares the prompt card: the agent's plan at its top, the files attached to
// the next prompt, the prompt field, and under them the button that attaches files, the
// session's settings, its usage and the Send or Stop button. ⌘↩ sends; a paste of files or of a
// picture attaches them. The card is outlined in the accent color while the field has the
// keyboard and while files are dragged over the conversation, then also ringed in its tint. Any
// layout wider than narrow gives each setting its own pill, as a wider root has the room for. An
// ended session keeps its plan and unsent draft accessible without offering to send. planDocked
// leaves the plan to the inspector beside the conversation (agents_tab_view.go).
func (a *App) agentPromptCard(c ui.C, p *project, conversation *agentConversation, layout agentLayout, planDocked bool) {
	wide := layout != agentLayoutNarrow
	a.prepareAgentAttachments(conversation)
	t := conversation.transcript
	lang := a.language()
	tones := a.agentTones()
	if !t.Live() {
		ui.Column(c).FillWidth().Shrink(0).Children(func() {
			exit := t.Exit
			if diagnostic := strings.TrimSpace(exit.StderrTail); diagnostic != "" && (exit.Reason == "failed" || (exit.ExitCode != nil && *exit.ExitCode != 0)) {
				part := c.Part("exit-diagnostic")
				ui.Row(part).FillWidth().Shrink(0).Hit(ui.ID(part), diagnostic).Tooltip(diagnostic).Children(func() {
					ui.Text(c, lastLines(diagnostic, 1)).Ellipsis().FillWidth().Color(a.colors.Warning)
				})
			}
			if a.canContinueDormant(conversation) {
				a.agentDormantPromptCard(c, p, conversation, wide, planDocked)
				return
			}
			if len(t.Plan) > 0 && !planDocked {
				ui.Column(c).FillWidth().Shrink(0).PadSides(4, 12, 0, 12).Children(func() {
					ui.Column(c).FillWidth().Radius(agentComposerRadius).Border(1, tones.lineStrong).Background(tones.surface1).
						Clip().Children(func() {
						a.agentPlanCap(c.Part("plan"), conversation)
					})
				})
			}
			ui.Text(c, i18n.Shared(lang, "desktop.agents.ended")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).
				FillWidth().TextCenter().PadY(10).Shrink(0)
			if conversation.prompt != "" || len(conversation.attachments) > 0 {
				ui.Column(c.Part("draft")).FillWidth().Shrink(0).Children(func() {
					ui.Column(c).FillWidth().Radius(agentComposerRadius).Border(1, tones.lineStrong).Background(tones.surface1).Pad(10).Gap(6).Children(func() {
						ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
							ui.Text(c, i18n.Shared(lang, "desktop.agents.unsentDraft")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
							ui.Spacer(c)
							if ui.Button(c.Part("copy"), i18n.Shared(lang, "desktop.agents.copyDraft")).Ghost().Tooltip(i18n.Shared(lang, "desktop.agents.copyDraftHelp")).Clicked() {
								parts := []string{}
								if conversation.prompt != "" {
									parts = append(parts, conversation.prompt)
								}
								parts = append(parts, conversation.attachments...)
								text := strings.Join(parts, "\n\n")
								c.After(func() { a.copyAgentText(text) })
							}
						})
						a.agentAttachments(c, p, conversation.attachments, nil)
						if conversation.prompt != "" {
							a.agentUserText(c, p, conversation, agents.Entry{Serial: ^uint64(0) - 1, Text: conversation.prompt, Attachments: conversation.attachments})
						}
					})
				})
			}
		})
		return
	}
	ui.Column(c).FillWidth().Shrink(0).Children(func() {
		// Keep the contents inside the rounded border when a plan or image fills the top.
		tokens := a.agentTokens()
		shell := ui.Column(c).FillWidth().Radius(agentPromptCardRadius).Border(1, tokens.borderStrong).
			Background(tokens.elevated).Pad(0).Clip()
		if conversation.drop.Over() {
			shell = shell.Border(1, tokens.accent).Ring(2, tokens.accentSoft)
		}
		var field ui.Box
		shell.Children(func() {
			// An empty plan declares nothing, so it takes no name: the name would go to the next
			// element declared.
			if len(t.Plan) > 0 && !planDocked && a.agentPlanCap(c.Part("plan"), conversation) {
				ui.Divider(c).Background(tones.line)
			}
			if a.agentHasImages(conversation.attachments) {
				ui.Column(c).FillWidth().PadSides(8, 10, 2, 10).Children(func() {
					a.agentAttachments(c, p, conversation.attachments, conversation.detach)
				})
			}
			field = ui.TextArea(c.Key("prompt"), &conversation.prompt, i18n.Shared(lang, "desktop.agents.promptLabel"),
				i18n.SharedFormat(lang, "desktop.agents.dock.promptPlaceholder", map[string]string{
					"agent": conversation.agent.DisplayName, "send": shortcuts.Keycaps(agentSendChord),
				})).
				FillWidth().AutoGrow(7).MaxHeight(156).PadSides(9, 11, 6, 11).FontSize(13).Color(tokens.textPrimary).
				Border(0, gfx.Color{}).Background(gfx.Color{}).Shadow(gfx.ShadowNone).
				OnPaste(func(text string) bool { return a.pasteIntoPrompt(conversation, text) })
			// During a turn the prompt joins the queue, where its row can still send it into the
			// turn; an agent that only takes steering gets it in the turn at once.
			if field.Shortcut(ui.Primary, "enter") {
				switch {
				case conversation.canSendPrompt():
					c.After(func() { a.sendPrompt(p, conversation, surfaceShortcut) })
				case conversation.canInput("queue"):
					c.After(func() { a.sendAgentInput(p, conversation, "queue", surfaceShortcut) })
				case conversation.canInput("steer"):
					c.After(func() { a.sendAgentInput(p, conversation, "steer", surfaceShortcut) })
				}
			}
			state := t.Interaction
			hasMidTurnStatus := state != nil && (state.Stopping || conversation.stopping || state.Steering != nil)
			if hasMidTurnStatus {
				ui.Row(c.Part("status")).FillWidth().PadSides(2, 11, 4, 11).Gap(6).Items(ui.Center).Children(func() {
					ui.Spinner(c).Size(10, 10)
					statusText := i18n.Shared(lang, "desktop.agents.input.waiting")
					if state.Stopping || conversation.stopping {
						statusText = i18n.Shared(lang, "desktop.agents.stopping")
					}
					ui.Text(c, statusText).FontSize(agentMetaFontSize).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
				})
			}
			ui.Row(c).FillWidth().PadSides(4, 8, 7, 8).Gap(6).Items(ui.Center).Children(func() {
				// In a narrow window the pills give way, so the usage and the Send button stay in
				// the card.
				ui.Row(c).Shrink(1).MinWidth(0).Gap(4).Items(ui.Center).Children(func() {
					a.agentAttachButton(c.Part("attach"), conversation)
					width := ui.State[float32](c, "composer-width")
					shell.Draw(func(draw *ui.DrawContext) { *width = draw.Rect.Width })
					a.agentSettingsPills(c, p, conversation, wide, *width)
				})
				ui.Spacer(c)
				ui.Row(c).Shrink(0).Gap(4).Items(ui.Center).Children(func() {
					if agentShowsMeters(t, wide) {
						a.agentMeters(c.Part("meters"), conversation, wide)
					}
					a.agentSendButton(c, p, conversation)
				})
			})
		})
		a.agentInlinePrompt(field, conversation, tokens.textPrimary)
		shell.StateFrom(field).Focused(ui.Look{}.Border(tokens.accent).Ring(2, tokens.accentSoft))
		a.agentComposerPopover(c, p, conversation, shell, field, wide)
	})
}

// agentDormantPromptCard declares the unified composer of a stopped or recorded conversation
// that can resume in place: it preserves plan, attachments, drag-drop and paste, and sending
// starts a resumed CLI session seamlessly in the same sidebar or editor tab slot.
func (a *App) agentDormantPromptCard(c ui.C, p *project, conversation *agentConversation, wide, planDocked bool) {
	a.prepareAgentAttachments(conversation)
	t := conversation.transcript
	lang := a.language()
	tones := a.agentTones()
	tokens := a.agentTokens()
	resuming := conversation.continuing || (conversation.history != nil && conversation.history.continuing)
	ready := (strings.TrimSpace(conversation.prompt) != "" || len(conversation.attachments) > 0) && !resuming && conversation.pasting == 0 && len(conversation.composer.pendingFiles) == 0
	ui.Column(c).FillWidth().Shrink(0).Children(func() {
		shell := ui.Column(c).FillWidth().Radius(agentPromptCardRadius).Border(1, tokens.borderStrong).
			Background(tokens.elevated).Pad(0).Clip()
		if conversation.drop.Over() {
			shell = shell.Border(1, tokens.accent).Ring(2, tokens.accentSoft)
		}
		var field ui.Box
		shell.Children(func() {
			if len(t.Plan) > 0 && !planDocked && a.agentPlanCap(c.Part("plan"), conversation) {
				ui.Divider(c).Background(tones.line)
			}
			if a.agentHasImages(conversation.attachments) {
				ui.Column(c).FillWidth().PadSides(8, 10, 2, 10).Children(func() {
					var remove func(string)
					if !resuming {
						remove = conversation.detach
					}
					a.agentAttachments(c, p, conversation.attachments, remove)
				})
			}
			field = ui.TextArea(c.Key("prompt"), &conversation.prompt, i18n.Shared(lang, "desktop.agents.promptLabel"),
				i18n.SharedFormat(lang, "desktop.agents.dock2.dormantPlaceholder", map[string]string{
					"send": shortcuts.Keycaps(agentSendChord),
				})).
				ReadOnly(resuming).FillWidth().AutoGrow(7).MaxHeight(156).PadSides(9, 11, 6, 11).FontSize(13).Color(tokens.textPrimary).
				Border(0, gfx.Color{}).Background(gfx.Color{}).Shadow(gfx.ShadowNone).
				OnPaste(func(text string) bool {
					if resuming {
						return false
					}
					return a.pasteIntoPrompt(conversation, text)
				})
			if field.Shortcut(ui.Primary, "enter") && ready {
				c.After(func() { a.continueConversation(p, conversation, surfaceShortcut) })
			}
			if resuming {
				ui.Row(c.Part("status")).FillWidth().PadSides(0, 11, 4, 11).Gap(6).Items(ui.Center).Children(func() {
					ui.Spinner(c).Size(10, 10)
					ui.Text(c, i18n.Shared(lang, "desktop.agents.record.continuing")).FontSize(agentMetaFontSize).Color(tokens.textMuted).
						Ellipsis().Shrink(1).MinWidth(0)
				})
			}
			ui.Row(c).FillWidth().PadSides(4, 8, 7, 8).Gap(6).Items(ui.Center).Children(func() {
				ui.Row(c).Shrink(1).MinWidth(0).Gap(4).Items(ui.Center).Children(func() {
					if !resuming {
						a.agentAttachButton(c.Part("attach"), conversation)
					}
					if agentDockHasSettings(t) {
						width := ui.State[float32](c, "composer-width")
						shell.Draw(func(draw *ui.DrawContext) { *width = draw.Rect.Width })
						a.agentSettingsPills(c, p, conversation, wide, *width)
					} else if !resuming {
						ui.Text(c, i18n.Shared(lang, "desktop.agents.continueHint")).FontSize(agentMetaFontSize).Color(tokens.textMuted).
							Ellipsis().Shrink(1).MinWidth(0)
					}
				})
				ui.Spacer(c)
				ui.Row(c).Shrink(0).Gap(4).Items(ui.Center).Children(func() {
					if !conversation.isDormantHistory() && (conversation.prompt != "" || len(conversation.attachments) > 0) {
						if a.agentActionButton(c.Part("copy-draft"), i18n.Shared(lang, "desktop.agents.copyDraft"), icons.Copy, false, i18n.Shared(lang, "desktop.agents.copyDraftHelp"), false) {
							parts := []string{}
							if conversation.prompt != "" {
								parts = append(parts, conversation.prompt)
							}
							parts = append(parts, conversation.attachments...)
							text := strings.Join(parts, "\n\n")
							c.After(func() { a.copyAgentText(text) })
						}
					}
					if agentShowsMeters(t, wide) {
						a.agentMeters(c.Part("meters"), conversation, wide)
					}
					if a.agentRoundButton(c.Key("send"), i18n.Shared(lang, "desktop.agents.send"), icons.AgentSend, !ready) {
						c.After(func() { a.continueConversation(p, conversation, surfaceButton) })
					}
				})
			})
		})
		a.agentInlinePrompt(field, conversation, tokens.textPrimary)
		shell.StateFrom(field).Focused(ui.Look{}.Border(tokens.accent).Ring(2, tokens.accentSoft))
		a.agentComposerPopover(c, p, conversation, shell, field, wide)
	})
}

// agentSettingsPills keeps permission modes behind one shield icon. Model and
// effort share a pill so both settings stay together in narrow and wide hosts.
// A backend without settings shows only the model and effort it reported.
func (a *App) agentSettingsPills(c ui.C, p *project, conversation *agentConversation, wide bool, composerWidth float32) {
	t := conversation.transcript
	if len(t.ConfigOptions) == 0 {
		model := t.Model
		if t.Usage != nil && t.Usage.Model != "" {
			model = t.Usage.Model
		}
		if label := strings.TrimSpace(model + " " + t.Effort); label != "" {
			a.agentChip(c.Part("model"), label, conversation.agent.Key(), wide)
		}
		return
	}
	tokens := a.agentTokens()
	help := i18n.Shared(a.language(), "desktop.agents.session.menu")
	var anchor ui.Box
	if mode := t.Setting("mode"); mode != nil {
		label := agentSettingHeading(a.language(), mode)
		open := conversation.settingsOpen && conversation.settingsFrom == "mode"
		button := ui.ButtonBase(c.Part("mode"), label).Size(agentPillHeight, agentPillHeight).Radius(agentPillHeight/2).
			Border(1, tokens.border).Background(tokens.surface).Shrink(0).Items(ui.Center).Justify(ui.Center).Tooltip(agentShownName(conversation, mode)).
			Hover(ui.Look{}.Background(tokens.surfaceHover).Border(tokens.borderStrong)).
			Pressed(ui.Look{}.Background(tokens.surfaceHover).Border(tokens.borderStrong))
		if open {
			openLook := ui.Look{}.Background(tokens.accentSoft).Border(tokens.accentBorder)
			button = button.Background(tokens.accentSoft).Border(1, tokens.accentBorder).Hover(openLook).Pressed(openLook)
		}
		ink, hoverInk := tokens.textSecondary, tokens.textPrimary
		if open {
			ink, hoverInk = tokens.accentText, tokens.accentText
		}
		button.Children(func() {
			ui.Icon(c, icons.AgentShield).Size(13, 13).Color(ink).StateFrom(button).Hover(ui.Look{}.Color(hoverInk))
		})
		if button.Clicked() {
			c.After(func() {
				conversation.settingsOpen, conversation.settingsFrom, conversation.settingsPage = true, "mode", mode.ID
				conversation.settingListFor = ""
			})
		}
		if open {
			anchor = button
		}
	}
	// One pill names the model, with the reasoning effort after it in small type: the menu it
	// opens sets both, so a second pill for the effort would only repeat it.
	name, main, suffix := agentSettingsLabel(conversation), "", ""
	if model := t.Setting("model"); model != nil {
		main = agentShownName(conversation, model)
		if effort := t.Setting("thoughtLevel"); effort != nil {
			suffix = agentShownName(conversation, effort)
		}
	} else {
		main = name
	}
	open := conversation.settingsOpen && conversation.settingsFrom == "settings"
	box := a.agentPill(c.Part("settings"), name, main, suffix, conversation.agent.Key(), open, wide).Tooltip(help)
	if box.Clicked() {
		c.After(func() {
			conversation.settingsOpen, conversation.settingsFrom, conversation.settingsPage = true, "settings", ""
			conversation.settingListFor = ""
			conversation.models.query, conversation.models.initialized = "", false
		})
	}
	if !anchor.Valid() || open {
		anchor = box
	}
	// A closed menu declares nothing, so it takes its name only while open: a name nothing takes
	// would go to the next element declared, the Spacer that follows the pills.
	if conversation.settingsOpen {
		a.agentSettingsMenu(c.Part("menu"), p, conversation, anchor, composerWidth)
	}
}

// agentPill declares a round pill of the prompt card named name, showing main after icon and
// suffix, when set, after it in smaller, quieter type, with a chevron that says it opens a
// menu, open while it does.
func (a *App) agentPill(c ui.C, name, main, suffix, key string, open, wide bool) ui.Box {
	tokens := a.agentTokens()
	maxWidth := float32(170)
	if wide {
		maxWidth = 215
	}
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	pill := ui.ButtonBase(c, name).Height(agentPillHeight).Shrink(1).MinWidth(0).MaxWidth(maxWidth).PadX(8).Gap(5).Radius(agentPillHeight/2).
		Items(ui.Center).Border(1, tokens.border).Background(tokens.surface).
		Hover(ui.Look{}.Background(tokens.surfaceHover).Border(tokens.borderStrong)).
		Pressed(ui.Look{}.Background(tokens.surfaceHover).Border(tokens.borderStrong)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	ink, chevronInk := tokens.textPrimary, tokens.textMuted
	if open {
		openLook := ui.Look{}.Background(tokens.accentSoft).Border(tokens.accentBorder)
		pill = pill.Background(tokens.accentSoft).Border(1, tokens.accentBorder).Hover(openLook).Pressed(openLook)
		ink, chevronInk = tokens.accentText, tokens.accentText
	}
	pill.Children(func() {
		a.agentBadge(c.Part("badge"), key)
		ui.Text(c, main).FontSize(agentCommandFontSize).Weight(gfx.WeightMedium).Color(ink).Ellipsis().Shrink(1).MinWidth(0)
		if suffix != "" {
			ui.Text(c, suffix).FontSize(10.5).Weight(gfx.WeightMedium).Color(tokens.textMuted).Shrink(0)
		}
		ui.Icon(c, icons.AgentChevronDownBold).Size(10, 10).Color(chevronInk).Shrink(0)
	})
	return pill
}

// agentChip declares a pill of the prompt card that only names label after icon: the model and
// effort of a backend that reports no settings, which cannot be changed here.
func (a *App) agentChip(c ui.C, label, key string, wide bool) {
	tokens := a.agentTokens()
	maxWidth := float32(170)
	if wide {
		maxWidth = 215
	}
	ui.Row(c).Height(agentPillHeight).Shrink(1).MinWidth(0).MaxWidth(maxWidth).PadX(8).Gap(5).Radius(agentPillHeight/2).Items(ui.Center).
		Border(1, tokens.border).Background(tokens.surface).Children(func() {
		a.agentBadge(c.Part("badge"), key)
		ui.Text(c, label).FontSize(agentCommandFontSize).Weight(gfx.WeightMedium).Color(tokens.textPrimary).Ellipsis().Shrink(1).MinWidth(0)
	})
}

// agentSettingsLabel names the model and effort of the prompt card's settings pill, its name for
// assistive technology. The permission mode always has its own icon-sized entry.
func agentSettingsLabel(conversation *agentConversation) string {
	t := conversation.transcript
	var parts []string
	if setting := t.Setting("model"); setting != nil {
		parts = append(parts, agentShownName(conversation, setting))
	}
	second := t.Setting("thoughtLevel")
	if second != nil {
		parts = append(parts, agentShownName(conversation, second))
	}
	if len(parts) == 0 {
		for i := range t.ConfigOptions {
			if t.ConfigOptions[i].Category != "mode" {
				parts = append(parts, agentShownName(conversation, &t.ConfigOptions[i]))
			}
		}
	}
	return strings.Join(parts, " · ")
}

// agentShownName is the name of the value shown for setting.
func agentShownName(conversation *agentConversation, setting *agents.ConfigOption) string {
	if at := conversation.shownIndex(setting); at >= 0 {
		return agentValueName(setting.Options[at])
	}
	return conversation.shownValue(setting)
}

// agentValueName is the name of a setting's value, the value itself when it has none.
func agentValueName(value agents.ConfigValue) string {
	if value.Name != "" {
		return value.Name
	}
	return value.Value
}

// agentSettingHeading is the heading of a setting in the menu. The model and the reasoning effort
// are the roles the host draws its picker for; every other setting, the permission mode among
// them, is named as its agent names it, since each agent has its own modes and words for them.
func agentSettingHeading(lang i18n.Language, setting *agents.ConfigOption) string {
	switch setting.Category {
	case "model":
		return i18n.Shared(lang, "desktop.agents.session.model")
	case "thoughtLevel":
		return i18n.Shared(lang, "desktop.agents.session.effort")
	}
	if setting.Name != "" {
		return setting.Name
	}
	return setting.ID
}

// agentSettingsMenu places searchable models above effort and other session
// controls. The permission icon opens its values directly, without a second page.
func (a *App) agentSettingsMenu(c ui.C, p *project, conversation *agentConversation, anchor ui.Box, composerWidth float32) {
	if !conversation.settingsOpen {
		return
	}
	t := conversation.transcript
	lang := a.language()
	open := true
	width := float32(agentPopupWidth)
	if conversation.settingsFrom == "settings" {
		width = agentPopupWidthForComposer(agentModelPopupMaxWidth, composerWidth)
	}
	if conversation.settingsFrom == "mode" {
		width = agentPopupWidthForComposer(agentPermissionPopupWidth, composerWidth)
	}
	spec := ui.PopoverSpec{
		Side: components.PopoverTop, Align: ui.Start, Offset: 6, Width: width,
		ConsumeOutsidePress: true, Instant: true,
	}
	// Viva treats zero popover padding as its theme default. Keep the content flush to the 1pt
	// border with a negligible positive inset, as the prototype's .popover has no extra padding.
	spec.Padding = 0.01
	var page *agents.ConfigOption
	if conversation.settingsPage != "" {
		for i := range t.ConfigOptions {
			if t.ConfigOptions[i].ID == conversation.settingsPage {
				page = &t.ConfigOptions[i]
			}
		}
	}
	if page == nil {
		conversation.settingListFor = ""
	}
	if conversation.settingsFrom == "mode" && page != nil {
		a.agentPopover(c, anchor, &open, spec, func() {
			ui.Column(c).FillWidth().Children(func() {
				a.agentDockPopupHeading(c.Part("heading"), i18n.Shared(lang, "desktop.agents.dock2.permissionHeading"), "")
				a.agentSettingValues(c.Part("page"), p, conversation, page, true, func() { conversation.settingsOpen = false })
			})
		})
	} else {
		show := func() {
			if page != nil {
				a.agentSettingPage(c.Part("page"), p, lang, conversation, page)
				return
			}
			model, effort := t.Setting("model"), t.Setting("thoughtLevel")
			ui.Column(c).FillWidth().Children(func() {
				if model != nil {
					a.agentModelList(c.Part("model"), p, conversation, model)
				}
				if effort != nil && len(effort.Options) >= 2 {
					a.agentEffortSlider(c.Part("effort"), p, lang, conversation, effort)
				}
				ui.Flow(c.Part("options")).FillWidth().Gap(6).Children(func() {
					for i := range t.ConfigOptions {
						setting := &t.ConfigOptions[i]
						if setting == model || setting == effort && len(setting.Options) >= 2 || setting.Category == "mode" {
							continue
						}
						a.agentSessionOptionPill(c.KeyInt(i), lang, conversation, setting)
					}
				})
			})
		}
		if conversation.settingsFrom == "settings" {
			a.agentPopover(c, anchor, &open, spec, show)
		} else {
			ui.Popover(c, anchor, &open, spec, show)
		}
	}
	if !open {
		conversation.settingsOpen = false
		conversation.settingsFrom, conversation.settingsPage, conversation.settingListFor = "", "", ""
		if conversation.models.cancel != nil {
			conversation.models.cancel()
			conversation.models.cancel = nil
		}
	}
}

// agentSettingValues declares a setting's values, the one shown checked; a click picks one, and
// so does Enter on the row the arrow keys moved to. The list takes the keyboard on the value in
// effect when it shows a setting. With described set each value's description is written under
// its name, otherwise it is the row's tooltip. A pick sets the value, then runs then when it is
// not nil.
func (a *App) agentSettingValues(c ui.C, p *project, conversation *agentConversation, setting *agents.ConfigOption, described bool, then func()) {
	list := &conversation.settingList
	shown := conversation.shownValue(setting)
	start := max(conversation.shownIndex(setting), 0)
	first := conversation.settingListFor != setting.ID
	list.Label = func(i int) string { return agentValueName(setting.Options[i]) }
	picked := false
	pick := func(i int) {
		if picked || i < 0 || i >= len(setting.Options) {
			return
		}
		picked = true
		id, value := setting.ID, setting.Options[i].Value
		c.After(func() {
			a.setAgentOption(p, conversation, id, value)
			if then != nil {
				then()
			}
		})
	}
	height := agentOptionListHeight(setting.Options, described)
	keyed := list.HasFocus()
	ui.List(c, list, len(setting.Options), func(row ui.ListRow) {
		value := setting.Options[row.Index]
		c := row.C
		chosen := value.Value == shown
		tokens := a.agentTokens()
		item := row.Element.FillWidth().PadX(8).PadY(agentSettingRowPadY).Gap(8).Radius(agentRadiusSM).Items(ui.Center).
			Hover(ui.Look{}.Background(tokens.surfaceHover)).Pressed(ui.Look{}.Background(tokens.surfaceActive))
		if row.Index < len(setting.Options)-1 {
			item = item.MarginBottom(agentSettingRowGap)
		}
		// The check marks the value in effect and the highlight marks the row the keys are on, as
		// in the model list, so the highlight is the one thing that moves with the arrows.
		if keyed && row.Current() && !chosen {
			item.Background(tokens.surfaceHover)
		}
		if chosen {
			item.Background(tokens.accentSoft)
		}
		if value.Description != "" {
			item.Tooltip(value.Description)
		}
		// The row of the value in effect takes the keyboard each time the menu shows it, so the
		// arrow keys move from there at once.
		if row.Index == start {
			item.AutoFocus()
		}
		item.Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(0).Children(func() {
				ink := tokens.textPrimary
				if chosen {
					ink = tokens.accentText
				}
				ui.Text(c, agentValueName(value)).FontSize(12).LineHeight(agentSettingTitleLine).Weight(gfx.WeightMedium).Color(ink).Ellipsis().FillWidth()
				if described && value.Description != "" {
					ui.Text(c, value.Description).FontSize(11).LineHeight(agentSettingDescLine).Color(tokens.textMuted).Ellipsis().FillWidth()
				}
			})
			if chosen {
				ui.Icon(c, icons.Check).Size(14, 14).Color(tokens.accentText).Shrink(0)
			}
		})
		if item.Clicked() {
			pick(row.Index)
		}
	}).Scrollbars().Pad(5).FillWidth().Height(min(height+10, 248)).Label(agentSettingHeading(a.language(), setting))
	// The keys start on the value in effect once per showing of the page. Select clamps to the
	// rows the list has, so it follows the declaration that tells the list how many.
	if first {
		conversation.settingListFor = setting.ID
		list.Select(start)
		list.ScrollIntoView(start)
	}
	if i, ok := list.Submitted(); ok {
		pick(i)
	}
}

func agentOptionListHeight(options []agents.ConfigValue, described bool) float32 {
	height := float32(0)
	for i, option := range options {
		if i > 0 {
			height += agentSettingRowGap
		}
		height += 2*agentSettingRowPadY + agentSettingTitleLine
		if described && option.Description != "" {
			height += agentSettingDescLine
		}
	}
	return height
}

// agentSettingPage declares the page of one setting: a row back to the menu's first page under
// the setting's heading, then its values with what each does. Picking one goes back.
func (a *App) agentSettingPage(c ui.C, p *project, lang i18n.Language, conversation *agentConversation, setting *agents.ConfigOption) {
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		back := ui.ButtonBase(c.Part("back"), i18n.Shared(lang, "desktop.agents.session.back")).FillWidth().Height(28).PadX(4).Gap(4).
			Radius(6).Items(ui.Center).Hover(ui.Look{}.Background(a.colors.Hover)).Pressed(ui.Look{}.Background(a.colors.Active)).
			Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
		back.Children(func() {
			ui.Icon(c, icons.ChevronLeft).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
			ui.Text(c, agentSettingHeading(lang, setting)).FontSize(a.theme.Metrics.FontSizeM).Weight(gfx.WeightSemibold).
				Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
		})
		if back.Clicked() {
			c.After(func() { conversation.settingsPage = "" })
		}
		ui.Divider(c)
		ui.Column(c.Part("values")).FillWidth().Gap(1).Children(func() {
			a.agentSettingValues(c.Part("values"), p, conversation, setting, true, func() { conversation.settingsPage = "" })
		})
	})
}

// agentEffortSlider declares the reasoning effort as a slider over its values, least to most.
// The value under the thumb shows while it is dragged; letting go picks it.
func (a *App) agentEffortSlider(c ui.C, p *project, lang i18n.Language, conversation *agentConversation, setting *agents.ConfigOption) {
	n := len(setting.Options)
	state := &conversation.effort
	shown := conversation.shownIndex(setting)
	values := setting.ID
	for _, value := range setting.Options {
		values += "\x00" + value.Value
	}
	if conversation.effortFor != values {
		conversation.effortFor = values
		conversation.effortMarks = make([]ui.SliderMark, n)
		for i := range conversation.effortMarks {
			conversation.effortMarks[i] = ui.SliderMark{Value: float32(i)}
		}
		conversation.effortMoved = false
		state.Value = float32(max(shown, 0))
	}
	under := func() int { return min(max(int(math.Round(float64(state.Value))), 0), n-1) }
	ui.Column(c).FillWidth().Shrink(0).Children(func() {
		tokens := a.agentTokens()
		ui.Divider(c).FillWidth().Height(1).Background(tokens.borderSubtle)
		ui.Column(c.Part("effort-body")).FillWidth().Shrink(0).PadSides(agentEffortPadTop, agentEffortPadX, agentEffortPadBottom, agentEffortPadX).Background(tokens.elevated).Children(func() {
			ui.Row(c.Part("heading")).FillWidth().MarginBottom(agentEffortHeadGap).Items(ui.Center).Children(func() {
				ui.Text(c, i18n.Shared(lang, "desktop.agents.dock2.reasoningEffort")).FontSize(11).LineHeight(16.5).Color(tokens.textSecondary)
				ui.Spacer(c)
				ui.Text(c, agentValueName(setting.Options[under()])).FontSize(11).LineHeight(16.5).Weight(gfx.WeightBold).Color(tokens.accentText)
			})
			ui.Row(c.Part("range")).FillWidth().Height(agentEffortRangeRow).PadSides(2, 0, 0, 2).Items(ui.Start).Children(func() {
				if ui.Slider(c.Key("effort"), state).Range(0, float32(n-1)).Step(1).FillWidth().Height(16).
					Label(agentSettingHeading(lang, setting)).Tooltip(agentSettingHeading(lang, setting)).Changed() {
					conversation.effortMoved = true
				}
			})
			ui.Row(c.Part("ticks")).FillWidth().Justify(ui.Between).MarginTop(agentEffortTicksGap).Children(func() {
				for i := range setting.Options {
					ui.Text(c, agentValueName(setting.Options[i])).FontSize(10).LineHeight(15).Color(tokens.textMuted)
				}
			})
		})
	})
	if !state.Dragging() {
		if conversation.effortMoved {
			conversation.effortMoved = false
			at := under()
			state.Value = float32(at)
			if at != shown {
				id, picked := setting.ID, setting.Options[at].Value
				c.After(func() { a.setAgentOption(p, conversation, id, picked) })
			}
		} else {
			state.Value = float32(max(shown, 0))
		}
	}
}

// agentContextFraction is how much of the context window the session uses, false when it
// reported no window.
func agentContextFraction(usage *agents.Usage) (float32, bool) {
	if usage == nil || usage.ContextWindow == 0 {
		return 0, false
	}
	return float32(min(float64(usage.ContextUsed)/float64(usage.ContextWindow), 1)), true
}

// agentRateFraction is how much of a usage window is used.
func agentRateFraction(window agents.RateWindow) float32 {
	return float32(min(max(window.UsedPercent/100, 0), 1))
}

// agentPercent writes a fraction as a whole percentage.
func agentPercent(fraction float32) string {
	return strconv.Itoa(int(math.Round(float64(fraction) * 100)))
}

// agentRateWarning is the share of a usage window from which its ring warns.
const agentRateWarning = 0.8

// agentShowsRate reports whether the prompt card shows the ring of the first usage window: wide,
// whenever the agent reports one; narrow, only when it reports no context.
func agentShowsRate(t *agents.Transcript, wide, hasContext bool) bool {
	return len(t.RateLimits) > 0 && (wide || !hasContext)
}

// agentShowsMeters reports whether the prompt card shows any ring of usage.
func agentShowsMeters(t *agents.Transcript, wide bool) bool {
	_, hasContext := agentContextFraction(t.Usage)
	return hasContext || agentShowsRate(t, wide, hasContext)
}

// agentMeters declares the rings of the context the session uses and of its first usage
// window, green until it is mostly used, each with the share used beside it, and the card that
// details them on hover. A narrow card shows the context alone, leaving the room to the
// settings, and the usage window only when the agent reports no context.
func (a *App) agentMeters(c ui.C, conversation *agentConversation, wide bool) {
	t := conversation.transcript
	context, hasContext := agentContextFraction(t.Usage)
	rated := agentShowsRate(t, wide, hasContext)
	if !hasContext && !rated {
		return
	}
	lang := a.language()
	tokens := a.agentTokens()
	// Each meter is its own pointer target so it lights alone; the card opens over either, since
	// it watches the pointer anywhere within the anchor.
	meter := func(c ui.C, label string, fraction float32, status ui.Status) {
		row := ui.Row(c).Height(24).PadX(5).Gap(4).Radius(agentRadiusXS).Items(ui.Center).
			Hit(ui.ID(c.Part("hit")), label).Hover(ui.Look{}.Background(tokens.surfaceHover))
		if conversation.contextOpen {
			row = row.Background(tokens.surfaceHover)
		}
		row.Children(func() {
			ui.Progress(c.Part("ring"), fraction).Circle().Size(agentRingSize, agentRingSize).Status(status)
			percentColor := tokens.textMuted
			if conversation.contextOpen {
				percentColor = tokens.textPrimary
			}
			ui.Text(c, agentPercent(fraction)+"%").FontSize(10.5).Mono().Color(percentColor).Shrink(0).
				StateFrom(row).Hover(ui.Look{}.Color(tokens.textPrimary))
		})
	}
	anchor := ui.Row(c).Shrink(0).Height(24).Gap(4).Items(ui.Center)
	anchor.Children(func() {
		if hasContext {
			meter(c.Part("context"), i18n.Shared(lang, "desktop.agents.context.title"), context, ui.StatusDefault)
		}
		if rated {
			rate := agentRateFraction(t.RateLimits[0])
			status := ui.StatusSuccess
			if rate >= agentRateWarning {
				status = ui.StatusWarning
			}
			meter(c.Part("rate"), i18n.Shared(lang, "desktop.agents.rate.title"), rate, status)
		}
	})
	card := c.Part("card")
	hovercard.View(card, i18n.Shared(lang, "desktop.agents.context.title"), (&hovercard.Card{
		Anchor: anchor, Open: &conversation.contextOpen,
		Body: func() { a.agentUsageCard(card, lang, t) },
	}).Side(hovercard.Top).Align(hovercard.End).Width(288).Delays(250*time.Millisecond, 200*time.Millisecond))
}

// agentUsageCard declares the usage card: the context window used and left, its tokens and the
// model, then each usage window with when it resets.
func (a *App) agentUsageCard(c ui.C, lang i18n.Language, t *agents.Transcript) {
	tokens := a.agentTokens()
	small := float32(11)
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		context, hasContext := agentContextFraction(t.Usage)
		if hasContext {
			usage := t.Usage
			used := agentPercent(context)
			ui.Row(c.Part("context-head")).FillWidth().Items(ui.Center).Children(func() {
				ui.Text(c, i18n.Shared(lang, "desktop.agents.context.title")).FontSize(12).Weight(gfx.WeightBold).Color(tokens.textPrimary)
				ui.Spacer(c)
				ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.dock2.contextUsage", map[string]string{
					"percent": used, "used": compactCount(usage.ContextUsed), "window": compactCount(usage.ContextWindow),
				})).Mono().FontSize(small).Color(tokens.accentText)
			})
			ui.Row(c.Part("context")).FillWidth().Items(ui.Center).Children(func() {
				ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.usedPercent", map[string]string{"percent": used})).FontSize(small).Color(tokens.textSecondary)
				ui.Spacer(c)
				ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.leftPercent", map[string]string{"percent": strconv.Itoa(100 - int(math.Round(float64(context)*100)))})).FontSize(small).Color(tokens.textMuted)
			})
			agentUsageContextBar(c.Part("context-bar"), context, tokens)
			ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.context.tokens", map[string]string{
				"used": compactCount(usage.ContextUsed), "window": compactCount(usage.ContextWindow),
			})).FontSize(small).Color(tokens.textMuted)
			model := t.Model
			if usage.Model != "" {
				model = usage.Model
			}
			if model != "" {
				ui.Row(c.Part("model")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Icon(c, icons.Sparkles).Size(12, 12).Color(tokens.textSecondary).Shrink(0)
					ui.Text(c, model).FontSize(small).Color(tokens.textSecondary).Ellipsis().Shrink(1).MinWidth(0)
				})
			}
		}
		if len(t.RateLimits) == 0 {
			return
		}
		if hasContext {
			ui.Divider(c)
		}
		ui.Row(c.Part("rate-head")).FillWidth().Items(ui.Center).Children(func() {
			ui.Text(c, i18n.Shared(lang, "desktop.agents.rate.title")).FontSize(small).Weight(gfx.WeightSemibold).Color(tokens.textPrimary)
		})
		for i, window := range t.RateLimits {
			k := c.KeyInt(i)
			rate := agentRateFraction(window)
			ui.Column(k).FillWidth().Gap(4).Children(func() {
				ui.Row(k).FillWidth().Children(func() {
					label := agentRateLabel(lang, window)
					if window.WindowMinutes == 5*60 {
						label = i18n.Shared(lang, "desktop.agents.dock2.fiveHourWindow")
					}
					ui.Text(k, label).FontSize(small).Color(tokens.textSecondary)
					ui.Spacer(k)
					ui.Text(k, i18n.SharedFormat(lang, "desktop.agents.usedPercent", map[string]string{"percent": agentPercent(rate)})).
						Mono().FontSize(small).Color(tokens.successText)
				})
				agentUsageRateBar(k.Part("bar"), rate, tokens)
				if window.ResetsAtMs > 0 {
					ui.Text(k, i18n.SharedFormat(lang, "desktop.agents.rate.resets", map[string]string{
						"time": agentResetTime(time.Now(), time.UnixMilli(window.ResetsAtMs)),
					})).FontSize(small).Color(tokens.textMuted)
				}
			})
		}
	})
}

// agentRateLabel names a usage window by its length: "5h", "Weekly", or the backend's label.
func agentRateLabel(lang i18n.Language, window agents.RateWindow) string {
	minutes := window.WindowMinutes
	switch {
	case minutes == 7*24*60:
		return i18n.Shared(lang, "desktop.agents.rate.weekly")
	case minutes >= 24*60 && minutes%(24*60) == 0:
		return i18n.SharedFormat(lang, "desktop.agents.rate.days", map[string]string{"count": strconv.FormatUint(minutes/(24*60), 10)})
	case minutes >= 60 && minutes%60 == 0:
		return i18n.SharedFormat(lang, "desktop.agents.rate.hours", map[string]string{"count": strconv.FormatUint(minutes/60, 10)})
	}
	if window.Label != "" {
		return window.Label
	}
	return window.ID
}

// agentResetTime writes when a usage window resets: the time of day within a day of now, else
// the date as well.
func agentResetTime(now, at time.Time) string {
	at = at.Local()
	if at.Sub(now) < 24*time.Hour {
		return at.Format("15:04")
	}
	return at.Format("01-02 15:04")
}

// agentSendButton declares the round Send button, or Stop while a turn runs.
func (a *App) agentSendButton(c ui.C, p *project, conversation *agentConversation) {
	lang := a.language()
	if conversation.transcript.ActiveTurn != 0 {
		label, disabled := i18n.Shared(lang, "desktop.agents.stop"), conversation.stopping
		if state := conversation.transcript.Interaction; state != nil {
			disabled = disabled || !state.CanStop
			if state.Stopping {
				label = i18n.Shared(lang, "desktop.agents.stopping")
			}
		}
		// A draft written during the turn goes into the queue above the prompt card, or into the
		// turn when the agent takes input only that way.
		if strings.TrimSpace(conversation.prompt) != "" || len(conversation.attachments) > 0 {
			mode, name, tip := "queue", i18n.Shared(lang, "desktop.agents.input.queue"), i18n.Shared(lang, "desktop.agents.input.queueHelp")
			if !conversation.canInput("queue") && conversation.canInput("steer") {
				mode, name, tip = "steer", i18n.Shared(lang, "desktop.agents.input.steer"), i18n.Shared(lang, "desktop.agents.input.steerHelp")
			}
			if a.agentRoundButtonTip(c.Key("queue"), name, tip, icons.AgentSend, !conversation.canInput(mode)) {
				c.After(func() { a.sendAgentInput(p, conversation, mode, surfaceButton) })
			}
		}
		if a.agentStopButton(c.Key("stop"), label, disabled) {
			c.After(func() { a.cancelTurn(p, conversation) })
		}
		return
	}
	if a.agentRoundButton(c.Key("send"), i18n.Shared(lang, "desktop.agents.send"), icons.AgentSend, !conversation.canSendPrompt()) {
		c.After(func() { a.sendPrompt(p, conversation, surfaceButton) })
	}
}

// agentStopButton declares the round Stop button, ringed in the accent color around a filled
// square, and reports a click on it.
func (a *App) agentStopButton(c ui.C, label string, disabled bool) bool {
	t := a.agentTokens()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	button := ui.ButtonBase(c, label).Size(agentSendSize, agentSendSize).Radius(agentSendSize/2).Shrink(0).
		Items(ui.Center).Justify(ui.Center).Background(t.accentSoft).Border(2, t.accent).Tooltip(label).
		Disabled(disabled).Hover(ui.Look{}.Background(t.dangerSoft).Border(t.danger)).Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	if disabled {
		button = button.Opacity(0.35)
	}
	button.Children(func() {
		ui.Column(c).Size(agentStopMarkSize, agentStopMarkSize).Radius(2).Background(t.accentText).
			StateFrom(button).Hover(ui.Look{}.Background(t.dangerText))
	})
	return !disabled && button.Clicked()
}

// agentAttachButton declares the round + button that picks files to attach to the next prompt.
func (a *App) agentAttachButton(c ui.C, conversation *agentConversation) {
	label := i18n.Shared(a.language(), "desktop.agents.attach")
	tip := i18n.Shared(a.language(), "desktop.agents.dock.attachTip")
	tones := a.agentTones()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	button := ui.ButtonBase(c, label).Size(26, 26).Radius(13).Shrink(0).
		Items(ui.Center).Justify(ui.Center).Border(1, tones.line).Background(tones.surface1).Tooltip(tip).
		Hover(ui.Look{}.Background(tones.hover).Border(tones.lineStrong)).
		Pressed(ui.Look{}.Background(tones.active).Border(tones.lineStrong)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	t := a.agentTokens()
	button.Children(func() {
		ui.Icon(c, icons.AgentAttach).Size(13, 13).Color(t.textSecondary).StateFrom(button).Hover(ui.Look{}.Color(t.textPrimary))
	})
	if button.Clicked() {
		c.After(func() { a.chooseAttachments(conversation) })
	}
}

// agentRoundButton declares the accent send circle, dimmed while disabled, and reports a click on it.
func (a *App) agentRoundButton(c ui.C, label string, icon gfx.Icon, disabled bool) bool {
	return a.agentRoundButtonTip(c, label, label, icon, disabled)
}

// agentRoundButtonTip is agentRoundButton with a tooltip that says more than its name.
func (a *App) agentRoundButtonTip(c ui.C, label, tip string, icon gfx.Icon, disabled bool) bool {
	t := a.agentTokens()
	background, color := t.accent, agentOnAccent
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	button := ui.ButtonBase(c, label).Size(agentSendSize, agentSendSize).Radius(agentSendSize / 2).Shrink(0).
		Items(ui.Center).Justify(ui.Center).Background(background).Tooltip(tip).Disabled(disabled).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring)).Hover(ui.Look{}.Background(t.accentHover))
	if disabled {
		button = button.Opacity(0.35)
	}
	button.Children(func() {
		ui.Icon(c, icon).Size(14, 14).Color(color)
	})
	return !disabled && button.Clicked()
}

// agentChatFooter declares the footer naming where the agent works, this computer, the folder
// and its branch, and at its end the agent.
func (a *App) agentChatFooter(c ui.C, p *project, conversation *agentConversation) {
	if p == nil {
		return
	}
	tokens := a.agentTokens()
	lang := a.language()
	grounding := i18n.SharedFormat(lang, "desktop.agents.dock.grounding", map[string]string{
		"host": agentHostLabel(lang), "workspace": filepath.Base(p.root),
	})
	ui.Row(c.Part("footer")).FillWidth().Shrink(0).PadSides(2, 4, 0, 4).Gap(10).Items(ui.Center).Clip().Children(func() {
		ui.Text(c, grounding).FontSize(11).Color(tokens.textMuted).Ellipsis().Shrink(1).MinWidth(0)
		ui.Spacer(c)
		ui.Text(c, conversation.agent.DisplayName).FontSize(11).Color(tokens.textMuted).Ellipsis().Shrink(1).MinWidth(0)
	})
}

// agentHostLabel names the computer the conversation runs on.
func agentHostLabel(lang i18n.Language) string {
	switch runtime.GOOS {
	case "darwin":
		return i18n.Shared(lang, "desktop.agents.history.hostMac")
	case "windows":
		return i18n.Shared(lang, "desktop.agents.history.hostWindows")
	}
	return i18n.Shared(lang, "desktop.agents.history.hostLinux")
}

// Prototype CSS 675 and 1574 set the inset of the floating prompt navigator.
const (
	agentPromptNavLeft    = 5
	agentPromptNavLeftTab = 12
)

// agentPromptNavigator centers the prompt dots beside the transcript.
func (a *App) agentPromptNavigator(c ui.C, conversation *agentConversation, floating bool) {
	n := len(conversation.prompts)
	if n < 2 {
		return
	}
	dots := min(n, agentNavDots)
	column := ui.Column(c).Width(agentNavWidth).Shrink(0).Self(ui.Center)
	if floating {
		left := float32(agentPromptNavLeft)
		if conversation.tab != 0 {
			left = agentPromptNavLeftTab
		}
		column = column.Absolute().Left(left).Self(ui.Center)
	}
	current := conversation.currentPrompt()
	column.Gap(8).PadSides(6, 3, 6, 3).Items(ui.Center).Justify(ui.Center).
		Draw(func(dc *ui.DrawContext) {
			// The list has now been laid out. When the current prompt changes,
			// lay out the rail again to give the active dot its taller box.
			conversation.readRow = conversation.transcriptRead()
			if current != conversation.currentPrompt() {
				dc.Canvas.RequestFrame()
			}
		}).Children(func() {
		for d := range dots {
			i, next := agentDotPrompt(d, dots, n), agentDotPrompt(d+1, dots, n)
			a.agentNavDot(c.KeyInt(d), conversation, i, current >= i && current < next)
		}
	})
}

// agentDotPrompt is the first of the n prompts that dot d of the navigator's dots stands for,
// n past the last dot.
func agentDotPrompt(d, dots, n int) int {
	switch {
	case d >= dots:
		return n
	case n <= agentNavDots:
		return d
	}
	return d * (n - 1) / (agentNavDots - 1)
}

// transcriptRead is one more than the row being read as this paint laid the transcript out: the
// last declared row that starts at or above a quarter of the way down the list, so the end of a
// turn scrolled almost out of sight does not count. It is zero when the list shows no row.
func (conversation *agentConversation) transcriptRead() int {
	if len(conversation.shownRows) == 0 {
		return 0
	}
	area := conversation.transcriptBox.Rect()
	line := area.Y + area.Height/4
	at := conversation.shownRows[0].index
	for _, row := range conversation.shownRows {
		if row.box.Rect().Y > line {
			break
		}
		at = row.index
	}
	return at + 1
}

// currentPrompt is the prompt at the top of the transcript as the last paint laid it out: the
// last one sent at or above its top row, -1 when none is.
func (conversation *agentConversation) currentPrompt() int {
	current := -1
	if conversation.readRow == 0 {
		return current
	}
	for i, row := range conversation.prompts {
		if row >= conversation.readRow {
			break
		}
		current = i
	}
	return current
}

// agentNavDot declares the shared prompt dot and its pointer preview.
func (a *App) agentNavDot(c ui.C, conversation *agentConversation, i int, current bool) {
	row := conversation.prompts[i]
	entry := conversation.transcript.Entries[conversation.rows[row].entry]
	tokens := a.agentTokens()
	height, color := float32(6), tokens.borderStrong
	if current {
		height, color = 14, tokens.accent
	}
	// The exact dot bounds anchor the preview. The scaled mark stays centered
	// over the same hit target and leaves the neighboring dots in place.
	dot := ui.ButtonBase(c, agentFirstLine(entry.Text)).Size(6, height).Shrink(0).Draw(func(dc *ui.DrawContext) {
		mark, ink := dc.Rect, color
		if dc.State.Hovered && !current {
			const inset = (8.1 - 6) / 2
			mark = mark.Inset(gfx.All(-inset))
			ink = tokens.accentText
		}
		dc.Canvas.Rounded(mark, mark.Width/2, dc.Fade(ink))
	})
	if dot.Clicked() {
		c.After(func() { conversation.list.ScrollTo(row, ui.ListStart) })
	}
	if dot.State().Hovered || conversation.navCard == i+1 {
		a.agentPromptPreview(c, a.language(), conversation, i, entry, dot)
	}
}

// agentPromptPreviewWidth is the outer width of .prompt-dot-preview (prototype CSS 692).
const agentPromptPreviewWidth = 240

// agentPromptPreview opens a pointer-transparent card next to the dot.
func (a *App) agentPromptPreview(c ui.C, lang i18n.Language, conversation *agentConversation, i int, entry agents.Entry, dot ui.Box) {
	tokens := a.agentTokens()
	c.GetF().Popup().BesideBox(dot, 10, ui.Center).Width(agentPromptPreviewWidth).
		PadSides(8, 10, 8, 10).Radius(agentRadiusMD).Border(1, tokens.borderStrong).Background(tokens.popover).
		Draw(agentStreamShadow(tokens.shadowPopover, agentRadiusMD)).Children(func() {
		ui.Paragraph(c, strings.Join(strings.Fields(entry.Text), " "), 3).FontSize(11.5).LineHeight(11.5 * 1.45).Color(tokens.textPrimary).FillWidth()
		ui.Row(c).FillWidth().MarginSides(5, 0, 0, 0).Justify(ui.Between).Children(func() {
			ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.stream2.promptPosition", map[string]string{
				"number": strconv.Itoa(i + 1), "total": strconv.Itoa(len(conversation.prompts)),
			})).FontSize(10).Mono().Color(tokens.textMuted)
			sent := conversation.sentAt
			if entry.Turn != 0 {
				sent = conversation.turnTimes[entry.Turn].started
			}
			if !sent.IsZero() {
				ui.Text(c, agentClockTime(a.now(), sent)).FontSize(10).Mono().Color(tokens.textMuted)
			}
		})
	})
}
