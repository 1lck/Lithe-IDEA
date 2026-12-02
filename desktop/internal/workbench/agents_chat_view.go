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
	// agentNavWidth is the width of the prompt navigator, and agentNavLeft how far the
	// navigator floating over a centered transcript stands in from its left edge.
	agentNavWidth = 14
	agentNavLeft  = 10
	// agentNavDots bounds the navigator's dots; more prompts share them.
	agentNavDots = 40
	// agentSendSize is the size of the round Send and Stop buttons.
	agentSendSize = 28
	// agentRingSize is the size of the context and usage rings.
	agentRingSize = 14
	// agentPopupWidth is the width of the settings menu and the usage card.
	agentPopupWidth = 280
	// agentNavCardWidth is the width of a prompt's card in the navigator.
	agentNavCardWidth = 260
	// agentBubbleShare bounds the bubble of a prompt the user sent to a share of its row, in
	// percent, and agentBubbleShareWide in an editor tab.
	agentBubbleShare     = 85
	agentBubbleShareWide = 75
	// agentCardRadius rounds the bubble of a prompt the user sent; agentComposerRadius the prompt
	// card, and agentChangedRadius the card of a turn's changed files.
	agentCardRadius     = 14
	agentComposerRadius = 16
	agentChangedRadius  = 11
	// agentSegmentRunes bounds the name of each value of a setting the settings menu shows as
	// segments.
	agentSegmentRunes = 8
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
	// agentStopMarkSize is the side of the square in the Stop button.
	agentStopMarkSize = 5
	// agentPromptFolderWidth bounds the prompt before a command, so a long folder name leaves
	// the command room.
	agentPromptFolderWidth = 180
	// agentCommandPadY is how far below a code block's top its first line is (Viva's
	// markdownCodePadY), where the prompt beside a command starts.
	agentCommandPadY = 8
	// agentRailInset is how far a turn's steps stand in from its replies.
	agentRailInset = 8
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
	small := a.theme.Metrics.FontSizeS
	title := ""
	if conversation != nil {
		title = agentConversationTitle(conversation)
	} else {
		title = i18n.SharedFormat(lang, "desktop.agents.allInEditorPill", map[string]string{"count": strconv.Itoa(len(v.conversations))})
	}
	open := v.menu == agentsMenuSwitch
	tones := a.agentTones()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	switcher := ui.ButtonBase(c, title).Height(agentPillHeight).Shrink(1).MinWidth(60).MaxWidth(agentSwitcherWidth).
		PadSides(0, 6, 0, 8).Gap(6).Radius(7).Items(ui.Center).Border(1, tones.line).Background(tones.surface1).Tooltip(title).
		Hover(ui.Look{}.Background(tones.surface2)).Pressed(ui.Look{}.Background(tones.surface2)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	if open {
		switcher = switcher.Background(tones.surface2)
	}
	switcher.Children(func() {
		switch {
		case conversation != nil && (conversation.transcript.ActiveTurn != 0 || conversation.continuing):
			ui.Spinner(c).Size(13, 13)
		case conversation != nil:
			ui.Icon(c, a.agentIcon(conversation.agent.Key())).Size(13, 13).Color(a.colors.Text).Shrink(0)
		default:
			ui.Icon(c, icons.Bot).Size(13, 13).Color(a.colors.Subtle).Shrink(0)
		}
		ui.Text(c, title).FontSize(small + 0.5).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
		if a.agentsHasBackgroundAttention(conversation) {
			ui.Row(c).Size(6, 6).Radius(3).Background(a.colors.Warning).Shrink(0)
		}
		if n := len(v.conversations); n > 1 && conversation != nil {
			ui.Row(c).Height(16).MinWidth(16).PadX(5).Radius(8).Background(tones.surface2).Items(ui.Center).Justify(ui.Center).
				Shrink(0).Children(func() {
				ui.Text(c, strconv.Itoa(n)).FontSize(small - 1.5).Weight(gfx.WeightSemibold).Color(a.colors.Subtle)
			})
		}
		ui.Icon(c, icons.ChevronDown).Size(12, 12).Color(a.colors.Subtle).Shrink(0)
	})
	if switcher.Clicked() {
		c.After(func() { a.agentsView.menu = agentsMenuSwitch })
	}
	if !open {
		return
	}
	stays := true
	ui.Menu(c.Part("menu"), switcher, &stays, func(menu *ui.MenuItems) {
		menu.Label(i18n.Shared(lang, "desktop.agents.sessions"))
		for _, each := range v.conversations {
			where := i18n.Shared(lang, "desktop.agents.inSidebar")
			if each.tab != 0 {
				where = i18n.Shared(lang, "desktop.agents.inEditor")
			}
			switch conversationAttention(each) {
			case agentAttentionNeedsUser:
				where += " · " + i18n.Shared(lang, "desktop.agents.attention.needsUser")
			case agentAttentionPaused:
				where += " · " + i18n.Shared(lang, "desktop.agents.attention.paused")
			}
			if menu.Item(agentConversationTitle(each)).Icon(a.agentIcon(each.agent.Key())).Description(where).
				Chosen(each == conversation).Clicked() {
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
		menu.Separator()
		for _, agent := range v.catalog {
			label := i18n.SharedFormat(lang, "desktop.agents.newSession", map[string]string{"agent": agent.DisplayName})
			if menu.Item(label).Icon(icons.Plus).Disabled(!a.canStartConversation(agent)).Clicked() {
				chosen := agent
				c.After(func() {
					a.agentsView.menu = agentsMenuNone
					a.startConversation(p, chosen, "")
				})
			}
		}
		for _, agent := range v.catalog {
			label := i18n.Shared(lang, "desktop.agents.newInEditor")
			if len(v.catalog) > 1 {
				label = i18n.SharedFormat(lang, "desktop.agents.newSessionInEditor", map[string]string{"agent": agent.DisplayName})
			}
			if menu.Item(label).Icon(icons.ArrowUpRight).Disabled(!a.canStartConversation(agent)).Clicked() {
				chosen := agent
				c.After(func() {
					a.agentsView.menu = agentsMenuNone
					a.startConversationIn(p, chosen, "", true)
				})
			}
		}
		if menu.Item(i18n.Shared(lang, "desktop.agents.openHistory")).Icon(icons.History).Clicked() {
			c.After(func() {
				a.agentsView.menu = agentsMenuNone
				a.chooseAgentsTab(p, agentsTabHistory)
			})
		}
	})
	if !stays {
		v.menu = agentsMenuNone
	}
}

// agentTranscriptView declares the transcript's rows, newest at the bottom, centered at the
// tier's width. It opens at the end and follows new rows while it shows the last one; scrolled
// up, a button takes it back down.
func (a *App) agentTranscriptView(c ui.C, p *project, conversation *agentConversation, tier agentTier) {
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
	width, extraLeft, extraRight := agentStreamBounds(tier)
	// The first row stands clear of the top and the last of the prompt card.
	top, bottom := float32(18), float32(36)
	if tier == agentTierCompact {
		top, bottom = 12, 26
	}
	n := len(conversation.rows)
	conversation.keepRecordRow(list)
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).FillHeight().Children(func() {
		area := ui.List(c, list, n, func(row ui.ListRow) {
			shown := conversation.rows[row.Index]
			left, right := float32(12), float32(12)
			switch shown.kind {
			case agentRowWorked:
				// Its head pads its own text, which lines up with the replies'.
				left, right = 6, 6
			case agentRowTool, agentRowThought:
				// A turn's steps stand in from its replies, as on a rail under its worked line.
				left = 12 + agentRailInset
			}
			padTop, padBottom := float32(3), float32(3)
			if row.Index == 0 {
				padTop = top
			}
			if row.Index == n-1 {
				padBottom = bottom
			}
			conversation.shownRows = append(conversation.shownRows, agentShownRow{index: row.Index, box: row.Element})
			if width == 0 {
				row.Element.FillWidth().PadSides(padTop, right, padBottom, left)
				a.agentRowView(row.C, p, conversation, shown)
				return
			}
			row.Element.FillWidth().PadSides(padTop, 0, padBottom, 0).Justify(ui.Center)
			ui.Column(row.C).FillWidth().MaxWidth(width).PadSides(0, right+extraRight, 0, left+extraLeft).Children(func() {
				a.agentRowView(row.C, p, conversation, shown)
			})
		}).Label(i18n.Shared(lang, "desktop.agents.transcript")).Scrollbars().Grow(1).Shrink(1).MinHeight(0).FillWidth().Follow(follow)
		conversation.transcriptBox = area
		// Where this paint puts the list, not where the last one left it: a list on its way to
		// the end shows no button.
		if !area.ScrollState().Pinned() {
			a.agentScrollDown(c.Part("down"), conversation)
		}
	})
}

// agentScrollDown declares the round button over the transcript that scrolls it to the end.
func (a *App) agentScrollDown(c ui.C, conversation *agentConversation) {
	label := i18n.Shared(a.language(), "desktop.agents.scrollToEnd")
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	tones := a.agentTones()
	button := ui.ButtonBase(c, label).Absolute().Right(18).Bottom(18).Size(agentSendSize, agentSendSize).Radius(agentSendSize/2).
		Background(a.colors.Editor).Border(1, tones.lineStrong).Shadow(gfx.ShadowSM).Items(ui.Center).Justify(ui.Center).
		Hover(ui.Look{}.Background(a.colors.Hover)).Pressed(ui.Look{}.Background(a.colors.Active)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring)).Tooltip(label)
	button.Children(func() {
		ui.Icon(c, icons.ArrowDown).Size(14, 14).Color(a.colors.Text)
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
			a.agentNoticeRow(c, lang, entry)
		case agentRowTool:
			a.agentToolView(c, p, lang, conversation, entry)
		}
	}
}

// agentUserRow declares a prompt the user sent as a bubble at the right of the transcript, as
// wide as its words up to a share of the row: the files it attached, then its words, which can
// be selected. A button that copies the prompt shows at the bubble's lower left while the
// pointer is on the row. In an editor tab the bubble is roomier and its words larger.
func (a *App) agentUserRow(c ui.C, p *project, conversation *agentConversation, entry agents.Entry) {
	lang := a.language()
	tones := a.agentTones()
	wide := conversation.tab != 0
	radius, padX, padY, size, share := float32(12), float32(11), float32(7), float32(13), float32(agentBubbleShare)
	if wide {
		radius, padX, padY, size, share = agentCardRadius, 14, 9, 13.5, agentBubbleShareWide
	}
	// The row names its region so the copy button can show while the pointer is anywhere on it,
	// the bubble's text included, which is a hit of its own. A group region leaves that text
	// selectable, and names the prompt's speaker to assistive technology.
	rowID := ui.ID(c.Part("card"))
	pointed := agentPointerWithin(c, rowID)
	ui.Row(c).FillWidth().PadSides(10, 0, 4, 0).Gap(4).Justify(ui.End).Items(ui.End).
		HitWith(rowID, i18n.Shared(lang, "desktop.agents.you"), gfx.HitOptions{Role: gfx.RoleGroup, SkipTab: true}).Children(func() {
		if entry.Text != "" && a.agentCopyButton(c.Part("copy"), i18n.Shared(lang, "desktop.agents.copy"), i18n.Shared(lang, "desktop.agents.copyPrompt"), pointed) {
			text := entry.Text
			c.After(func() { a.copyAgentText(text) })
		}
		ui.Column(c).MaxWidthPercent(share).Shrink(1).MinWidth(0).Radius(radius).Background(tones.surface2).
			PadX(padX).PadY(padY).Gap(6).Children(func() {
			if len(entry.Attachments) > 0 {
				a.agentAttachments(c.Part("attachments"), p, entry.Attachments, nil)
			}
			if entry.Text != "" {
				ui.TextSelectionArea(c, conversation.selection(entry.Serial)).Children(func() {
					ui.Wrap(c, entry.Text).FontSize(size).LineHeight(size * 1.55).Color(a.colors.Text)
				})
			}
		})
	})
}

// agentCopyButton declares the quiet button of a card's head that copies it: a copy icon and
// label, with help as its tooltip. It shows while shown is set, as while the pointer is on its
// card, or while it is pressed or the keyboard has it; otherwise it stays in place, invisible.
// It reports a click.
func (a *App) agentCopyButton(c ui.C, label, help string, shown bool) bool {
	tones := a.agentTones()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	button := ui.ButtonBase(c, help).Height(20).PadX(5).Gap(4).Radius(5).Shrink(0).Items(ui.Center).Tooltip(help).
		Hover(ui.Look{}.Background(tones.hover)).Pressed(ui.Look{}.Background(tones.active)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	if state := button.State(); !shown && !state.Pressed && !state.FocusVisible {
		button = button.Opacity(0)
	}
	hover := ui.Look{}.Color(a.colors.Text)
	button.Children(func() {
		ui.Icon(c, icons.Copy).Size(11, 11).Color(a.colors.Subtle).Shrink(0).StateFrom(button).Hover(hover)
		ui.Text(c, label).FontSize(11).Color(a.colors.Subtle).StateFrom(button).Hover(hover)
	})
	return button.Clicked()
}

// agentPointerWithin reports whether the pointer is over the region the last paint declared
// for id, even where something inside it, which is hit on its own, is what it hovers.
func agentPointerWithin(c ui.C, id gfx.ID) bool {
	canvas, page := c.Canvas(), c.GetPage()
	if canvas == nil || page == nil || !page.GetPointerIn() {
		return false
	}
	bounds, ok := canvas.HitBounds(id)
	if !ok {
		return false
	}
	point := page.GetPointer()
	return point.X >= bounds.X && point.Y >= bounds.Y && point.X < bounds.X+bounds.Width && point.Y < bounds.Y+bounds.Height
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
	ui.Icon(c, chevron).Size(size, size).Color(a.colors.Subtle).Shrink(0)
}

// agentStepCard is the card a step shows in: a command run, a thought opened or a step's output.
// Its children follow.
func (a *App) agentStepCard(c ui.C) ui.Box {
	tones := a.agentTones()
	return ui.Column(c).FillWidth().Radius(agentChangedRadius).Border(1, tones.line).Background(tones.surface1).Pad(1).Clip()
}

// agentThoughtRow declares the agent's reasoning on its turn's rail: a quiet toggle that opens
// into the text, in a card.
func (a *App) agentThoughtRow(c ui.C, lang i18n.Language, conversation *agentConversation, entry agents.Entry) {
	open := conversation.expanded[entry.Serial]
	label := i18n.Shared(lang, "desktop.agents.thinking")
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Children(func() {
			head := a.agentRowHead(c.Part("head"), label).Height(agentStepHeight).PadSides(0, 6, 0, 0)
			head.Children(func() {
				ui.Icon(c, icons.Sparkles).Size(12, 12).Color(a.colors.Subtle).Shrink(0)
				ui.Text(c, label).FontSize(agentStepFontSize).Color(a.colors.Subtle).Shrink(0)
				a.agentChevron(c, open, 11)
			})
			if head.Clicked() {
				serial := entry.Serial
				c.After(func() { conversation.toggleExpanded(serial) })
			}
		})
		if open {
			a.agentStepCard(c).Children(func() {
				ui.TextSelectionArea(c, conversation.selection(entry.Serial)).FillWidth().PadX(10).PadY(7).Children(func() {
					ui.Wrap(c, entry.Text).FontSize(agentStepFontSize).LineHeight(agentStepFontSize * 1.5).Color(a.colors.Subtle)
				})
			})
		}
	})
}

// agentNoticeRow declares a notice: the backend's text, or why a turn did not complete.
func (a *App) agentNoticeRow(c ui.C, lang i18n.Language, entry agents.Entry) {
	color := a.colors.Subtle
	if entry.Level == "warning" || entry.Level == "error" {
		color = a.colors.Warning
	}
	text := entry.Text
	if text == "" {
		text = agentNoticeText(lang, entry.Code)
	}
	ui.Row(c).FillWidth().Gap(6).Items(ui.Start).Children(func() {
		ui.Icon(c, icons.CircleAlert).Size(13, 13).Color(color).Shrink(0)
		ui.Wrap(c, text).FontSize(a.theme.Metrics.FontSizeS).Color(color).Grow(1).Shrink(1)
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
			ui.Flow(c).FillWidth().Gap(7).LineGap(6).Items(ui.Center).Children(func() {
				ui.Text(c, verb).FontSize(agentStepFontSize).Color(a.colors.Subtle).Shrink(0)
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
				line := ui.Row(c).Height(agentStepHeight).Shrink(1).MinWidth(0).Gap(7).Items(ui.Center)
				if hasBody {
					line = a.agentRowHead(c.Part("head"), title).Height(agentStepHeight).PadSides(0, 6, 0, 0)
				}
				line.Children(func() {
					if verb != "" {
						ui.Text(c, verb).FontSize(agentStepFontSize).Color(a.colors.Subtle).Shrink(0)
					} else {
						ui.Icon(c, agentToolIcon(entry.ToolKind)).Size(12, 12).Color(a.colors.Subtle).Shrink(0)
					}
					ui.Text(c, title).FontSize(agentStepFontSize).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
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
			a.agentToolDiffPreview(c.Part("diff"), p, lang, conversation, entry, diff, agentDiffPreviewHeight)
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
	tones := a.agentTones()
	location.Path = agentFilePath(dir, location.Path)
	name := filepath.Base(location.Path)
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	pill := ui.ButtonBase(c, name).Height(24).PadX(8).Gap(6).Radius(6).Shrink(1).MinWidth(0).Items(ui.Center).
		Background(tones.surface2).Hover(ui.Look{}.Background(tones.active)).Pressed(ui.Look{}.Background(tones.active)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring)).Tooltip(agentHomePath(agentShownPath(p, location.Path), home))
	pill.Children(func() {
		if tag, fill, ink, ok := a.agentFileBadge(name); ok {
			ui.Row(c).Shrink(0).PadX(4).PadY(1).Radius(4).Background(fill).Children(func() {
				ui.Text(c, tag).FontSize(9.5).Weight(gfx.WeightBold).Mono().Color(ink)
			})
		}
		ui.Text(c, name).FontSize(agentStepFontSize).Weight(gfx.WeightMedium).Mono().Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
		if location.Line > 0 {
			ui.Text(c, "#L"+strconv.FormatUint(location.Line, 10)).FontSize(11).Mono().Color(a.colors.Subtle).Shrink(0)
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

// agentChangesFiles reports whether a tool call of kind changes the files it touches.
func agentChangesFiles(kind string) bool {
	return kind == "edit" || kind == "delete" || kind == "move"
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
				ui.Text(c, kinds).FontSize(agentStepFontSize).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
			})
			return
		}
		open := !conversation.folded[row.turn]
		ui.Column(c).FillWidth().Items(ui.Center).Children(func() {
			head := a.agentRowHead(c.Part("head"), agentActivityLabel(lang, steps, took, timed))
			head.Children(func() {
				if timed {
					ui.Text(c, agentWorkedFor(lang, took)).FontSize(agentStepFontSize).Weight(gfx.WeightMedium).
						Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
				} else {
					ui.Text(c, kinds).FontSize(agentStepFontSize).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
				}
				a.agentChevron(c, open, 12)
			})
			if head.Clicked() {
				turn := row.turn
				c.After(func() { conversation.toggleFolded(turn) })
			}
			if timed {
				// The kinds stand quietly under the time, centered as it is.
				ui.Text(c, kinds).FontSize(agentStepFontSize-1).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0).PadSides(0, 7, 2, 7)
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

// agentChangedFiles lists the files the tool calls among entries changed, each once, in the
// order they were first changed; a relative path is joined to dir (agentFileDir). A call that
// carries a file change changed its file, whatever its kind.
func agentChangedFiles(dir string, entries []agents.Entry) []string {
	var files []string
	seen := map[string]bool{}
	add := func(path string) {
		if path = agentFilePath(dir, path); path != "" {
			path = filepath.Clean(path)
			if !seen[path] {
				seen[path] = true
				files = append(files, path)
			}
		}
	}
	for _, entry := range entries {
		if entry.Kind != agents.EntryTool {
			continue
		}
		if entry.Diff != nil && entry.Diff.Path != "" {
			add(entry.Diff.Path)
		}
		if !agentChangesFiles(entry.ToolKind) {
			continue
		}
		for _, location := range entry.Locations {
			add(location.Path)
		}
	}
	return files
}

// agentActionsRow declares what follows a completed turn's last reply: the card of the files the
// turn changed, each opening the file, then the buttons that copy the reply and, after the last
// prompt, send that prompt again, and when the turn ended.
func (a *App) agentActionsRow(c ui.C, p *project, lang i18n.Language, conversation *agentConversation, row agentRow) {
	t := conversation.transcript
	turnEntries := t.Entries[row.from : row.from+row.count]
	files := agentChangedFiles(agentFileDir(p, conversation), turnEntries)
	reply := t.Entries[row.entry].Text
	tones := a.agentTones()
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		if len(files) > 0 {
			ui.Column(c.Part("changed")).FillWidth().Radius(agentChangedRadius).Border(1, tones.line).Background(tones.surface1).
				Pad(1).Clip().Children(func() {
				ui.Row(c).FillWidth().Height(29).PadX(10).Gap(6).Items(ui.Center).Children(func() {
					ui.Icon(c, icons.Pencil).Size(12, 12).Color(a.colors.Subtle).Shrink(0)
					ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.changedFiles", map[string]string{"count": strconv.Itoa(len(files))})).
						FontSize(agentPlanFontSize).Weight(gfx.WeightSemibold).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
				})
				ui.Divider(c).Background(tones.line)
				for i, path := range files {
					if i == agentChangedShown {
						break
					}
					shown := agentShownPath(p, path)
					added, deleted, counted := a.agentFileDiffStats(p, conversation, turnEntries, path)
					fc := c.KeyInt(i)
					ui.Row(fc).FillWidth().Height(29).PadSides(0, 6, 0, 0).Gap(4).Items(ui.Center).Children(func() {
						file := ui.ButtonBase(fc.Part("diff"), shown).Grow(1).Shrink(1).MinWidth(0).Height(29).PadX(10).Gap(8).
							Items(ui.Center).Justify(ui.Start).Hover(ui.Look{}.Background(tones.hover)).Pressed(ui.Look{}.Background(tones.active)).
							Tooltip(i18n.Shared(lang, "desktop.agents.diff.open") + " · " + path)
						file.Children(func() {
							ui.Icon(fc, icons.FileCode).Size(13, 13).Color(a.colors.Subtle).Shrink(0)
							ui.Text(fc, shown).FontSize(agentCommandFontSize).Mono().Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
							if counted {
								a.agentDiffCounts(fc, added, deleted)
							}
						})
						if file.Clicked() {
							fc.After(func() { a.openAgentChangedFileDiff(p, conversation, path, files) })
						}
						if a.agentActionButton(fc.Part("open-file"), i18n.Shared(lang, "desktop.agents.diff.openFile"), icons.ArrowUpRight, false, "", false) {
							fc.After(func() { a.openAgentFile(p, path, 0) })
						}
					})
				}
			})
		}
		ui.Row(c).FillWidth().Gap(2).Items(ui.Center).Children(func() {
			if a.agentActionButton(c.Part("copy"), i18n.Shared(lang, "desktop.agents.copyReply"), icons.Copy, true, "", reply == "") {
				c.After(func() { a.copyAgentText(reply) })
			}
			if prompt := conversation.lastPrompt(); prompt >= 0 && t.Entries[prompt].Turn == row.turn {
				if a.agentActionButton(c.Part("regenerate"), i18n.Shared(lang, "desktop.agents.regenerate"), icons.RotateCcw, true,
					i18n.Shared(lang, "desktop.agents.regenerateHelp"), !conversation.canRegenerate(prompt)) {
					c.After(func() { a.regenerate(p, conversation, row.turn) })
				}
			}
			ui.Spacer(c)
			if ended := conversation.turnTimes[row.turn].ended; !ended.IsZero() {
				ui.Text(c, agentClockTime(a.now(), ended)).FontSize(agentMetaFontSize).Color(tones.muted).Shrink(0).PadX(4)
			}
		})
	})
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
// keyboard and while files are dragged over the conversation, then also ringed in its tint. wide
// gives each setting its own pill, as a wider frame has the room for. An ended session keeps its
// plan and unsent draft accessible without offering to send. planDocked leaves the plan
// to the inspector beside the conversation (agents_tab_view.go).
func (a *App) agentPromptCard(c ui.C, p *project, conversation *agentConversation, wide, planDocked bool) {
	t := conversation.transcript
	lang := a.language()
	tones := a.agentTones()
	if !t.Live() {
		if a.canContinueDormant(conversation) {
			a.agentDormantPromptCard(c, p, conversation, wide, planDocked)
			return
		}
		if len(t.Plan) > 0 && !planDocked {
			ui.Column(c).FillWidth().Shrink(0).PadSides(4, 12, 0, 12).Children(func() {
				ui.Column(c).FillWidth().Radius(agentComposerRadius).Border(1, tones.lineStrong).Background(tones.surface1).
					Pad(1).Clip().Children(func() {
					a.agentPlanCap(c.Part("plan"), conversation)
				})
			})
		}
		ui.Text(c, i18n.Shared(lang, "desktop.agents.ended")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).
			FillWidth().TextCenter().PadY(10).Shrink(0)
		if conversation.prompt != "" || len(conversation.attachments) > 0 {
			ui.Column(c.Part("draft")).FillWidth().Shrink(0).PadSides(0, 12, 8, 12).Children(func() {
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
					a.agentAttachments(c.Part("attachments"), p, conversation.attachments, nil)
					if conversation.prompt != "" {
						ui.TextArea(c.Part("text"), &conversation.prompt, i18n.Shared(lang, "desktop.agents.unsentDraft"), "").
							ReadOnly(true).FillWidth().AutoGrow(8).Border(0, gfx.Color{}).Background(gfx.Color{}).Shadow(gfx.ShadowNone)
					}
				})
			})
		}
		return
	}
	ui.Column(c).FillWidth().Shrink(0).PadSides(4, 12, 4, 12).Children(func() {
		// The card's children are inset by its border's width, so they leave the border showing
		// where they have a fill of their own, and are clipped to its corners.
		shell := ui.Column(c).FillWidth().Radius(agentComposerRadius).Border(1, tones.lineStrong).Background(a.colors.Editor).
			Shadow(gfx.ShadowSM).Pad(1).Clip()
		if conversation.drop.Over() {
			shell = shell.Border(1, a.colors.Accent).Ring(3, tones.accentSoft)
		}
		var field ui.Box
		shell.Children(func() {
			// An empty plan declares nothing, so it takes no name: the name would go to the next
			// element declared.
			if len(t.Plan) > 0 && !planDocked && a.agentPlanCap(c.Part("plan"), conversation) {
				ui.Divider(c).Background(tones.line)
			}
			if len(conversation.attachments) > 0 {
				ui.Column(c).FillWidth().PadSides(8, 11, 0, 11).Children(func() {
					a.agentAttachments(c.Part("attachments"), p, conversation.attachments, conversation.detach)
				})
			}
			// The field insets its text by the theme's control padding; the rest of the way in is
			// around it.
			inset := float32(agentPromptTextX)
			if wide {
				inset = agentPromptTextXWide
			}
			ui.Column(c).FillWidth().PadX(max(inset-a.theme.Metrics.TextInsetX(), 0)).Children(func() {
				field = ui.TextArea(c.Key("prompt"), &conversation.prompt, i18n.Shared(lang, "desktop.agents.promptLabel"),
					i18n.SharedFormat(lang, "desktop.agents.promptPlaceholder", map[string]string{
						"agent": conversation.agent.DisplayName, "send": shortcuts.Keycaps(agentSendChord),
					})).
					FillWidth().AutoGrow(8).Border(0, gfx.Color{}).Background(gfx.Color{}).Shadow(gfx.ShadowNone).
					OnPaste(func(text string) bool { return a.pasteIntoPrompt(conversation, text) })
			})
			if field.Shortcut(ui.Primary, "enter") {
				switch {
				case conversation.canSendPrompt():
					c.After(func() { a.sendPrompt(p, conversation, surfaceShortcut) })
				case conversation.canInput("steer"):
					c.After(func() { a.sendAgentInput(p, conversation, "steer", surfaceShortcut) })
				case conversation.canInput("queue"):
					c.After(func() { a.sendAgentInput(p, conversation, "queue", surfaceShortcut) })
				}
			}
			state := t.Interaction
			hasMidTurnActions := state != nil && (state.ActiveTurn != 0 || state.Paused)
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
			ui.Row(c).FillWidth().PadSides(5, 9, 7, 9).Gap(6).Items(ui.Center).Children(func() {
				// In a narrow window the pills give way, so the usage and the Send button stay in
				// the card.
				ui.Row(c).Shrink(1).MinWidth(0).Gap(5).Items(ui.Center).Children(func() {
					a.agentAttachButton(c.Part("attach"), conversation)
					a.agentContextControl(c, p, conversation)
					a.agentSettingsPills(c, p, conversation, wide)
				})
				ui.Spacer(c)
				ui.Row(c).Shrink(0).Gap(6).Items(ui.Center).Children(func() {
					if wide && hasMidTurnActions {
						a.agentMidTurnPills(c.Part("interaction"), p, conversation, state)
					}
					if agentShowsMeters(t, wide) {
						a.agentMeters(c.Part("meters"), conversation, wide)
					}
					a.agentSendButton(c.Part("send"), p, conversation)
				})
			})
			if !wide && hasMidTurnActions {
				ui.Divider(c).Background(tones.line)
				ui.Row(c.Part("interaction")).FillWidth().Background(tones.surface1).PadSides(5, 9, 6, 9).Gap(6).Items(ui.Center).Children(func() {
					ui.Spacer(c)
					a.agentMidTurnPills(c, p, conversation, state)
				})
			}
		})
		shell.StateFrom(field).Focused(ui.Look{}.Border(a.colors.Accent))
	})
}

// agentMidTurnPills declares the compact Send now (steer) and Queue next pills inside the prompt
// card while a turn runs or the queue is paused, highlighting whichever action ⌘↩ triggers.
func (a *App) agentMidTurnPills(c ui.C, p *project, conversation *agentConversation, state *agents.InteractionState) {
	lang := a.language()
	steerPrimary := state.ActiveTurn != 0 && state.CanSteer
	queueReady := conversation.canInput("queue")
	if a.agentInteractionPill(c.Key("queue"), i18n.Shared(lang, "desktop.agents.input.queue"),
		i18n.Shared(lang, "desktop.agents.input.queueHelp"), !steerPrimary && queueReady, !queueReady) {
		c.After(func() { a.sendAgentInput(p, conversation, "queue", surfaceButton) })
	}
	if state.ActiveTurn != 0 {
		steerReady := conversation.canInput("steer")
		if a.agentInteractionPill(c.Key("steer"), i18n.Shared(lang, "desktop.agents.input.steer"),
			i18n.Shared(lang, "desktop.agents.input.steerHelp"), steerPrimary && steerReady, !steerReady) {
			c.After(func() { a.sendAgentInput(p, conversation, "steer", surfaceButton) })
		}
	}
}

// agentInteractionPill declares one compact mid-turn action pill matching the prompt card's
// tones; primary marks the action that ⌘↩ triggers when the draft is non-empty.
func (a *App) agentInteractionPill(c ui.C, label, tip string, primary, disabled bool) bool {
	tones := a.agentTones()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	button := ui.ButtonBase(c, label).Height(agentPillHeight).PadX(9).Radius(7).Shrink(0).
		Items(ui.Center).Justify(ui.Center).Tooltip(tip).Disabled(disabled).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	ink := a.colors.Text
	switch {
	case disabled:
		ink = tones.muted
		button = button.Border(1, tones.line).Background(tones.surface1)
	case primary:
		ink = tones.accentText
		button = button.Border(1, tones.accentHover).Background(tones.accentSoft).
			Hover(ui.Look{}.Background(tones.accentHover)).Pressed(ui.Look{}.Background(tones.accentHover))
	default:
		button = button.Border(1, tones.lineStrong).Background(tones.surface1).
			Hover(ui.Look{}.Background(tones.hover)).Pressed(ui.Look{}.Background(tones.active))
	}
	button.Children(func() {
		ui.Text(c, label).FontSize(agentCommandFontSize).Weight(gfx.WeightMedium).Color(ink)
	})
	return !disabled && button.Clicked()
}

// agentDormantPromptCard declares the unified composer of a stopped or recorded conversation
// that can resume in place: it preserves plan, attachments, drag-drop and paste, and sending
// starts a resumed CLI session seamlessly in the same sidebar or editor tab slot.
func (a *App) agentDormantPromptCard(c ui.C, p *project, conversation *agentConversation, wide, planDocked bool) {
	t := conversation.transcript
	lang := a.language()
	tones := a.agentTones()
	resuming := conversation.continuing || (conversation.history != nil && conversation.history.continuing)
	ready := (strings.TrimSpace(conversation.prompt) != "" || len(conversation.attachments) > 0) && !resuming && conversation.pasting == 0
	ui.Column(c).FillWidth().Shrink(0).PadSides(4, 12, 4, 12).Children(func() {
		shell := ui.Column(c).FillWidth().Radius(agentComposerRadius).Border(1, tones.lineStrong).Background(a.colors.Editor).
			Shadow(gfx.ShadowSM).Pad(1).Clip()
		if conversation.drop.Over() {
			shell = shell.Border(1, a.colors.Accent).Ring(3, tones.accentSoft)
		}
		var field ui.Box
		shell.Children(func() {
			if len(t.Plan) > 0 && !planDocked && a.agentPlanCap(c.Part("plan"), conversation) {
				ui.Divider(c).Background(tones.line)
			}
			if len(conversation.attachments) > 0 {
				ui.Column(c).FillWidth().PadSides(8, 11, 0, 11).Children(func() {
					var remove func(string)
					if !resuming {
						remove = conversation.detach
					}
					a.agentAttachments(c.Part("attachments"), p, conversation.attachments, remove)
				})
			}
			inset := float32(agentPromptTextX)
			if wide {
				inset = agentPromptTextXWide
			}
			ui.Column(c).FillWidth().PadX(max(inset-a.theme.Metrics.TextInsetX(), 0)).Children(func() {
				field = ui.TextArea(c.Key("prompt"), &conversation.prompt, i18n.Shared(lang, "desktop.agents.promptLabel"),
					i18n.SharedFormat(lang, "desktop.agents.record.continuePlaceholder", map[string]string{
						"send": shortcuts.Keycaps(agentSendChord),
					})).
					ReadOnly(resuming).FillWidth().AutoGrow(8).Border(0, gfx.Color{}).Background(gfx.Color{}).Shadow(gfx.ShadowNone).
					OnPaste(func(text string) bool {
						if resuming {
							return false
						}
						return a.pasteIntoPrompt(conversation, text)
					})
			})
			if field.Shortcut(ui.Primary, "enter") && ready {
				c.After(func() { a.continueConversation(p, conversation, surfaceShortcut) })
			}
			ui.Row(c).FillWidth().PadSides(5, 9, 7, 9).Gap(6).Items(ui.Center).Children(func() {
				if !resuming {
					a.agentAttachButton(c.Part("attach"), conversation)
					a.agentContextControl(c, p, conversation)
				}
				if resuming {
					ui.Spinner(c).Size(12, 12)
					ui.Text(c, i18n.Shared(lang, "desktop.agents.record.continuing")).FontSize(agentMetaFontSize).Color(a.colors.Subtle).
						Ellipsis().Shrink(1).MinWidth(0)
				} else {
					ui.Text(c, i18n.Shared(lang, "desktop.agents.continueHint")).FontSize(agentMetaFontSize).Color(a.colors.Subtle).
						Ellipsis().Shrink(1).MinWidth(0)
				}
				ui.Spacer(c)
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
				if a.agentRoundButton(c.Key("send"), i18n.Shared(lang, "desktop.agents.send"), icons.ArrowUp, !ready) {
					c.After(func() { a.continueConversation(p, conversation, surfaceButton) })
				}
			})
		})
		shell.StateFrom(field).Focused(ui.Look{}.Border(a.colors.Accent))
	})
}

// agentSettingsPills declares the pills of the session's settings, each opening the menu that
// changes them. Wide, the model, the reasoning effort and the permission mode each have a pill,
// the mode's opening its own page of the menu; narrow, one pill names the model and the mode, or
// the effort when the agent reports no mode. A backend that reports no settings shows the model
// and effort it started with, which cannot be changed here.
func (a *App) agentSettingsPills(c ui.C, p *project, conversation *agentConversation, wide bool) {
	t := conversation.transcript
	if len(t.ConfigOptions) == 0 {
		model := t.Model
		if t.Usage != nil && t.Usage.Model != "" {
			model = t.Usage.Model
		}
		if label := strings.TrimSpace(model + " " + t.Effort); label != "" {
			a.agentChip(c.Part("model"), label, a.agentIcon(conversation.agent.Key()))
		}
		return
	}
	help := i18n.Shared(a.language(), "desktop.agents.session.menu")
	type pill struct {
		from, label, page string
		icon              gfx.Icon
	}
	var pills []pill
	if wide {
		for _, role := range [...]struct {
			category string
			icon     gfx.Icon
		}{{"model", a.agentIcon(conversation.agent.Key())}, {"thoughtLevel", icons.Zap}, {"mode", icons.Shield}} {
			if setting := t.Setting(role.category); setting != nil {
				page := ""
				if role.category == "mode" {
					page = setting.ID
				}
				pills = append(pills, pill{from: role.category, label: agentShownName(conversation, setting), page: page, icon: role.icon})
			}
		}
	}
	if len(pills) == 0 {
		pills = append(pills, pill{from: "settings", label: agentSettingsLabel(conversation), icon: a.agentIcon(conversation.agent.Key())})
	}
	// The menu opens over the pill clicked, or over the first once the pills changed under it.
	var anchor ui.Box
	for i, each := range pills {
		open := conversation.settingsOpen && conversation.settingsFrom == each.from
		// In a narrow window the pills give way, so the usage and the Send button stay in the card.
		box := a.agentPill(c.Part(each.from), each.label, each.icon, open).Tooltip(help)
		if box.Clicked() {
			from, page := each.from, each.page
			c.After(func() {
				conversation.settingsOpen, conversation.settingsFrom, conversation.settingsPage = true, from, page
			})
		}
		if i == 0 || open {
			anchor = box
		}
	}
	// A closed menu declares nothing, so it takes its name only while open: a name nothing takes
	// would go to the next element declared, the Spacer that follows the pills.
	if conversation.settingsOpen {
		a.agentSettingsMenu(c.Part("menu"), p, conversation, anchor)
	}
}

// agentPill declares a round pill of the prompt card naming label after icon, with a chevron
// that says it opens a menu, open while it does.
func (a *App) agentPill(c ui.C, label string, icon gfx.Icon, open bool) ui.Box {
	tones := a.agentTones()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	pill := ui.ButtonBase(c, label).Height(agentPillHeight).Shrink(1).MinWidth(0).PadX(9).Gap(5).Radius(agentPillHeight/2).
		Items(ui.Center).Border(1, tones.line).Background(tones.surface1).
		Hover(ui.Look{}.Background(tones.hover).Border(tones.lineStrong)).
		Pressed(ui.Look{}.Background(tones.active).Border(tones.lineStrong)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	if open {
		pill = pill.Background(tones.active).Border(1, tones.lineStrong)
	}
	pill.Children(func() {
		ui.Icon(c, icon).Size(12, 12).Color(a.colors.Subtle).Shrink(0)
		ui.Text(c, label).FontSize(agentCommandFontSize).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
		ui.Icon(c, icons.ChevronDown).Size(11, 11).Color(a.colors.Subtle).Shrink(0)
	})
	return pill
}

// agentChip declares a pill of the prompt card that only names label after icon: the model and
// effort of a backend that reports no settings, which cannot be changed here.
func (a *App) agentChip(c ui.C, label string, icon gfx.Icon) {
	tones := a.agentTones()
	ui.Row(c).Height(agentPillHeight).Shrink(1).MinWidth(0).PadX(9).Gap(5).Radius(agentPillHeight/2).Items(ui.Center).
		Border(1, tones.line).Background(tones.surface1).Children(func() {
		ui.Icon(c, icon).Size(12, 12).Color(a.colors.Subtle).Shrink(0)
		ui.Text(c, label).FontSize(agentCommandFontSize).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
	})
}

// agentSettingsLabel names the session's settings on the one pill of a narrow prompt card: the
// model, then the permission mode or, without one, the reasoning effort; all its settings when it
// reports none of them.
func agentSettingsLabel(conversation *agentConversation) string {
	t := conversation.transcript
	var parts []string
	if setting := t.Setting("model"); setting != nil {
		parts = append(parts, agentShownName(conversation, setting))
	}
	second := t.Setting("mode")
	if second == nil {
		second = t.Setting("thoughtLevel")
	}
	if second != nil {
		parts = append(parts, agentShownName(conversation, second))
	}
	if len(parts) == 0 {
		for i := range t.ConfigOptions {
			parts = append(parts, agentShownName(conversation, &t.ConfigOptions[i]))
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

// agentSettingsMenu declares the menu over the settings chip. Its first page lists the models,
// then the reasoning effort on a slider, a setting of two or three short values as segments,
// and every other setting, such as the permission mode, as a row naming the value shown that
// opens a page of its own: there each value is listed with what it does, under a row that
// goes back. A narrow tool window keeps every setting this way, one level deep.
func (a *App) agentSettingsMenu(c ui.C, p *project, conversation *agentConversation, anchor ui.Box) {
	if !conversation.settingsOpen {
		return
	}
	t := conversation.transcript
	lang := a.language()
	open := true
	spec := ui.PopoverSpec{
		Side: components.PopoverTop, Align: ui.Start, Offset: chromeMenuOffset, Width: agentPopupWidth, ConsumeOutsidePress: true,
	}
	var page *agents.ConfigOption
	if conversation.settingsPage != "" {
		for i := range t.ConfigOptions {
			if t.ConfigOptions[i].ID == conversation.settingsPage {
				page = &t.ConfigOptions[i]
			}
		}
	}
	ui.Popover(c, anchor, &open, spec, func() {
		if page != nil {
			a.agentSettingPage(c.Part("page"), p, lang, conversation, page)
			return
		}
		model, effort := t.Setting("model"), t.Setting("thoughtLevel")
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			// A rule parts each block from the one before it. A Divider takes no name, so it is
			// declared before the block's Key is set.
			first := true
			rule := func() {
				if !first {
					ui.Divider(c)
				}
				first = false
			}
			if model != nil {
				first = false
				ui.Column(c.Part("model")).FillWidth().Gap(1).Children(func() {
					a.agentSettingValues(c.Part("model"), p, conversation, model, false)
				})
			}
			for i := range t.ConfigOptions {
				setting := &t.ConfigOptions[i]
				if setting == model {
					continue
				}
				rule()
				k := c.KeyInt(i)
				switch {
				case setting == effort && len(setting.Options) >= 2:
					ui.Column(k).FillWidth().Gap(2).Children(func() {
						a.agentEffortSlider(k, p, lang, conversation, setting)
					})
				case agentSegmented(setting):
					a.agentSettingSegments(k, p, lang, conversation, setting)
				default:
					a.agentSettingRow(k, lang, conversation, setting)
				}
			}
		})
	})
	if !open {
		conversation.settingsOpen = false
		conversation.settingsFrom, conversation.settingsPage = "", ""
	}
}

// agentSegmented reports whether a setting shows as segments on the menu's first page: two or
// three values, each named in a word or two, and none the permission mode, whose values want
// the words of what they do.
func agentSegmented(setting *agents.ConfigOption) bool {
	if setting.Category == "mode" || len(setting.Options) < 2 || len(setting.Options) > 3 {
		return false
	}
	for _, value := range setting.Options {
		if utf8.RuneCountInString(agentValueName(value)) > agentSegmentRunes {
			return false
		}
	}
	return true
}

// agentSettingValues declares a setting's values, the one shown checked; a click picks one.
// With described set each value's description is written under its name, otherwise it is the
// row's tooltip. It reports whether a value was picked.
func (a *App) agentSettingValues(c ui.C, p *project, conversation *agentConversation, setting *agents.ConfigOption, described bool) bool {
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	shown := conversation.shownValue(setting)
	picked := false
	for j, value := range setting.Options {
		name := agentValueName(value)
		chosen := value.Value == shown
		choice := ui.ButtonBase(c.KeyInt(j), name).FillWidth().MinHeight(28).PadX(8).PadY(4).Gap(8).Radius(6).Items(ui.Center).
			Hover(ui.Look{}.Background(a.colors.Hover)).Pressed(ui.Look{}.Background(a.colors.Active)).
			Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
		if chosen {
			choice = choice.Background(a.colors.Active)
		}
		if value.Description != "" && !described {
			choice = choice.Tooltip(value.Description)
		}
		choice.Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, name).FontSize(a.theme.Metrics.FontSizeM).Color(a.colors.Text).Ellipsis().FillWidth()
				if described && value.Description != "" {
					ui.Wrap(c, value.Description).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).FillWidth()
				}
			})
			if chosen {
				ui.Icon(c, icons.Check).Size(14, 14).Color(a.colors.Text).Shrink(0)
			}
		})
		if choice.Clicked() && !chosen {
			id, value := setting.ID, value.Value
			picked = true
			c.After(func() { a.setAgentOption(p, conversation, id, value) })
		}
	}
	return picked
}

// agentSettingSegments declares a setting of a few short values as its heading over a row of
// segments, the one shown raised; a click picks one.
func (a *App) agentSettingSegments(c ui.C, p *project, lang i18n.Language, conversation *agentConversation, setting *agents.ConfigOption) {
	small := a.theme.Metrics.FontSizeS
	shown := conversation.shownValue(setting)
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).PadX(8).PadY(2).Children(func() {
		ui.Text(c, agentSettingHeading(lang, setting)).FontSize(a.theme.Metrics.FontSizeM).Color(a.colors.Text).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		ui.Row(c.Part("segments")).Shrink(0).Gap(2).Pad(2).Radius(8).Background(a.colors.Hover).Children(func() {
			for j, value := range setting.Options {
				name := agentValueName(value)
				chosen := value.Value == shown
				segment := ui.ButtonBase(c.KeyInt(j), name).Height(22).PadX(10).Radius(6).Items(ui.Center).
					Hover(ui.Look{}.Background(a.colors.Active))
				if chosen {
					segment = segment.Background(a.colors.Editor).Border(1, a.colors.Line)
				}
				if value.Description != "" {
					segment = segment.Tooltip(value.Description)
				}
				segment.Children(func() {
					ui.Text(c, name).FontSize(small).Color(a.colors.Text)
				})
				if segment.Clicked() && !chosen {
					id, value := setting.ID, value.Value
					c.After(func() { a.setAgentOption(p, conversation, id, value) })
				}
			}
		})
	})
}

// agentSettingRow declares a setting as a row with its heading and the name of the value shown,
// opening the page that lists its values.
func (a *App) agentSettingRow(c ui.C, lang i18n.Language, conversation *agentConversation, setting *agents.ConfigOption) {
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	heading := agentSettingHeading(lang, setting)
	row := ui.ButtonBase(c, heading).FillWidth().Height(28).PadX(8).Gap(6).Radius(6).Items(ui.Center).
		Hover(ui.Look{}.Background(a.colors.Hover)).Pressed(ui.Look{}.Background(a.colors.Active)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	row.Children(func() {
		ui.Text(c, heading).FontSize(a.theme.Metrics.FontSizeM).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
		ui.Spacer(c)
		ui.Text(c, agentShownName(conversation, setting)).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
		ui.Icon(c, icons.ChevronRight).Size(12, 12).Color(a.colors.Subtle).Shrink(0)
	})
	if row.Clicked() {
		id := setting.ID
		c.After(func() { conversation.settingsPage = id })
	}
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
			if a.agentSettingValues(c.Part("values"), p, conversation, setting, true) {
				c.After(func() { conversation.settingsPage = "" })
			}
		})
	})
}

// agentEffortSlider declares the reasoning effort as a slider over its values, least to most.
// The value under the thumb shows while it is dragged; letting go picks it.
func (a *App) agentEffortSlider(c ui.C, p *project, lang i18n.Language, conversation *agentConversation, setting *agents.ConfigOption) {
	small := a.theme.Metrics.FontSizeS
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
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).PadX(6).PadY(2).Children(func() {
		ui.Text(c, agentSettingHeading(lang, setting)).FontSize(small).Color(a.colors.Subtle)
		ui.Spacer(c)
		ui.Text(c, agentValueName(setting.Options[under()])).FontSize(small).Weight(gfx.WeightMedium).Color(a.colors.Text)
	})
	ui.Row(c).FillWidth().PadX(6).Children(func() {
		if ui.Slider(c.Key("effort"), state).Range(0, float32(n-1)).Step(1).Marks(conversation.effortMarks).FillWidth().
			Label(agentSettingHeading(lang, setting)).Changed() {
			conversation.effortMoved = true
		}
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
	ui.Row(c).FillWidth().PadX(6).Children(func() {
		ui.Text(c, agentValueName(setting.Options[0])).FontSize(small).Color(a.colors.Subtle)
		ui.Spacer(c)
		ui.Text(c, agentValueName(setting.Options[n-1])).FontSize(small).Color(a.colors.Subtle)
	})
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
	tones := a.agentTones()
	// Each meter is its own pointer target so it lights alone; the card opens over either, since
	// it watches the pointer anywhere within the anchor.
	meter := func(c ui.C, label string, fraction float32, status ui.Status) {
		row := ui.Row(c).Height(agentRowHeadHeight).PadX(6).Gap(5).Radius(agentRowHeadHeight/2).Items(ui.Center).
			Hit(ui.ID(c.Part("hit")), label).Hover(ui.Look{}.Background(tones.hover))
		row.Children(func() {
			ui.Progress(c.Part("ring"), fraction).Circle().Size(agentRingSize, agentRingSize).Status(status)
			ui.Text(c, agentPercent(fraction)+"%").FontSize(agentCommandFontSize).Color(a.colors.Subtle).Shrink(0).
				StateFrom(row).Hover(ui.Look{}.Color(a.colors.Text))
		})
	}
	anchor := ui.Row(c).Shrink(0).Height(agentRowHeadHeight).Items(ui.Center)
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
	}).Side(hovercard.Top).Align(hovercard.End).Width(agentPopupWidth).Delays(250*time.Millisecond, 200*time.Millisecond))
}

// agentUsageCard declares the usage card: the context window used and left, its tokens and the
// model, then each usage window with when it resets.
func (a *App) agentUsageCard(c ui.C, lang i18n.Language, t *agents.Transcript) {
	small := a.theme.Metrics.FontSizeS
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		context, hasContext := agentContextFraction(t.Usage)
		if hasContext {
			usage := t.Usage
			used := agentPercent(context)
			left := strconv.Itoa(100 - int(math.Round(float64(context)*100)))
			ui.Text(c, i18n.Shared(lang, "desktop.agents.context.title")).FontSize(small).Weight(gfx.WeightSemibold).Color(a.colors.Text)
			ui.Row(c.Part("context")).FillWidth().Children(func() {
				ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.usedPercent", map[string]string{"percent": used})).FontSize(small).Color(a.colors.Text)
				ui.Spacer(c)
				ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.leftPercent", map[string]string{"percent": left})).FontSize(small).Color(a.colors.Subtle)
			})
			ui.Progress(c.Part("context-bar"), context).FillWidth()
			ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.context.tokens", map[string]string{
				"used": compactCount(usage.ContextUsed), "window": compactCount(usage.ContextWindow),
			})).FontSize(small).Color(a.colors.Subtle)
			model := t.Model
			if usage.Model != "" {
				model = usage.Model
			}
			if model != "" {
				ui.Row(c.Part("model")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Icon(c, icons.Sparkles).Size(12, 12).Color(a.colors.Subtle).Shrink(0)
					ui.Text(c, model).FontSize(small).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
				})
			}
		}
		if len(t.RateLimits) == 0 {
			return
		}
		if hasContext {
			ui.Divider(c)
		}
		ui.Text(c, i18n.Shared(lang, "desktop.agents.rate.title")).FontSize(small).Weight(gfx.WeightSemibold).Color(a.colors.Text)
		now := time.Now()
		for i, window := range t.RateLimits {
			k := c.KeyInt(i)
			rate := agentRateFraction(window)
			ui.Column(k).FillWidth().Gap(3).Children(func() {
				ui.Row(k).FillWidth().Children(func() {
					ui.Text(k, agentRateLabel(lang, window)).FontSize(small).Color(a.colors.Text)
					ui.Spacer(k)
					ui.Text(k, i18n.SharedFormat(lang, "desktop.agents.usedPercent", map[string]string{"percent": agentPercent(rate)})).
						FontSize(small).Color(a.colors.Subtle)
				})
				ui.Progress(k.Part("bar"), rate).FillWidth()
				if window.ResetsAtMs > 0 {
					ui.Text(k, i18n.SharedFormat(lang, "desktop.agents.rate.resets", map[string]string{
						"time": agentResetTime(now, time.UnixMilli(window.ResetsAtMs)),
					})).FontSize(small).Color(a.colors.Subtle)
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
		if a.agentStopButton(c.Key("stop"), label, disabled) {
			c.After(func() { a.cancelTurn(p, conversation) })
		}
		return
	}
	if a.agentRoundButton(c.Key("send"), i18n.Shared(lang, "desktop.agents.send"), icons.ArrowUp, !conversation.canSendPrompt()) {
		c.After(func() { a.sendPrompt(p, conversation, surfaceButton) })
	}
}

// agentStopButton declares the round Stop button, ringed in the accent color around a filled
// square, and reports a click on it.
func (a *App) agentStopButton(c ui.C, label string, disabled bool) bool {
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	button := ui.ButtonBase(c, label).Size(agentSendSize, agentSendSize).Radius(agentSendSize/2).Shrink(0).
		Items(ui.Center).Justify(ui.Center).Background(a.colors.Editor).Border(2, a.colors.Accent).Tooltip(label).
		Disabled(disabled).Hover(ui.Look{}.Background(a.colors.Hover)).Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	if disabled {
		button = button.Opacity(0.5)
	}
	button.Children(func() {
		ui.Column(c).Size(agentStopMarkSize, agentStopMarkSize).Radius(1).Background(a.colors.Text)
	})
	return !disabled && button.Clicked()
}

// agentAttachButton declares the round + button that picks files to attach to the next prompt.
func (a *App) agentAttachButton(c ui.C, conversation *agentConversation) {
	label := i18n.Shared(a.language(), "desktop.agents.attach")
	tones := a.agentTones()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	button := ui.ButtonBase(c, label).Size(agentPillHeight, agentPillHeight).Radius(agentPillHeight/2).Shrink(0).
		Items(ui.Center).Justify(ui.Center).Border(1, tones.line).Background(tones.surface1).Tooltip(label).
		Hover(ui.Look{}.Background(tones.hover).Border(tones.lineStrong)).
		Pressed(ui.Look{}.Background(tones.active).Border(tones.lineStrong)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	button.Children(func() {
		ui.Icon(c, icons.Plus).Size(13, 13).Color(a.colors.Subtle).StateFrom(button).Hover(ui.Look{}.Color(a.colors.Text))
	})
	if button.Clicked() {
		c.After(func() { a.chooseAttachments(conversation) })
	}
}

// agentRoundButton declares a round button filled with the text color, greyed while disabled,
// and reports a click on it.
func (a *App) agentRoundButton(c ui.C, label string, icon gfx.Icon, disabled bool) bool {
	background, color := a.colors.Text, a.colors.Editor
	if disabled {
		tones := a.agentTones()
		background, color = tones.surface2, tones.muted
	}
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	button := ui.ButtonBase(c, label).Size(agentSendSize, agentSendSize).Radius(agentSendSize / 2).Shrink(0).
		Items(ui.Center).Justify(ui.Center).Background(background).Tooltip(label).Disabled(disabled).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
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
	small := a.theme.Metrics.FontSizeS
	item := func(c ui.C, icon gfx.Icon, text string) {
		ui.Row(c).Shrink(1).MinWidth(0).Gap(4).Items(ui.Center).Children(func() {
			ui.Icon(c, icon).Size(11, 11).Color(a.colors.Subtle).Shrink(0)
			ui.Text(c, text).FontSize(small).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
		})
	}
	ui.Row(c.Part("footer")).FillWidth().Height(22).Shrink(0).PadSides(0, 14, 3, 14).Gap(10).Items(ui.Center).Clip().Children(func() {
		item(c.Part("host"), icons.Monitor, agentHostLabel(a.language()))
		item(c.Part("folder"), icons.Folder, filepath.Base(p.root))
		if branch := p.git.branch(); branch != "" {
			item(c.Part("branch"), icons.GitBranch, branch)
		}
		ui.Spacer(c)
		ui.Text(c, conversation.agent.DisplayName).FontSize(small).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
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

// agentPromptNavigator declares the column of dots beside the transcript, one for each prompt
// the user sent (prompts share them past agentNavDots). The dot of the prompt at the top of the
// transcript is dark; hovering a dot shows its prompt, and a click scrolls to it. floating puts
// the column over the left edge of a centered transcript, with smaller, spaced dots, the
// current one in the accent color.
func (a *App) agentPromptNavigator(c ui.C, conversation *agentConversation, floating bool) {
	n := len(conversation.prompts)
	if n < 2 {
		return
	}
	dots := min(n, agentNavDots)
	column := ui.Column(c).Width(agentNavWidth).FillHeight().Shrink(0)
	if floating {
		column = ui.Column(c).Absolute().Left(agentNavLeft).Top(0).Bottom(0).Width(agentNavWidth).Gap(7)
	}
	// Which row is at the top is known once the transcript has been laid out: the column finds
	// it as it paints, before the dots paint themselves.
	column.Justify(ui.Center).Items(ui.Center).
		Draw(func(*ui.DrawContext) { conversation.readRow = conversation.transcriptRead() }).
		Children(func() {
			for d := range dots {
				a.agentNavDot(c.KeyInt(d), conversation, agentDotPrompt(d, dots, n), agentDotPrompt(d+1, dots, n), floating)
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

// agentNavDot declares the navigator's dot of prompts [i, next) and the card of prompt i. The
// dot is marked while one of them is the current prompt, which is known as it paints: dark
// beside the transcript, in the accent color floating over it.
func (a *App) agentNavDot(c ui.C, conversation *agentConversation, i, next int, floating bool) {
	lang := a.language()
	row := conversation.prompts[i]
	entry := conversation.transcript.Entries[conversation.rows[row].entry]
	title := agentFirstLine(entry.Text)
	current := func() bool {
		at := conversation.currentPrompt()
		return at >= i && at < next
	}
	var dot ui.Box
	if floating {
		muted := a.agentTones().muted
		// The dot grows and darkens under the pointer; the current one is larger, in the
		// accent color.
		dot = ui.ButtonBase(c, title).Size(agentNavWidth, agentNavWidth).Draw(func(dc *ui.DrawContext) {
			side, color := float32(4), muted
			color.Alpha *= 0.45
			switch {
			case current():
				side, color = 5, a.colors.Accent
			case dc.State.Hovered:
				side = 5.4
				color.Alpha = muted.Alpha * 0.9
			}
			r := dc.Rect
			mark := gfx.Rect{X: r.X + (r.Width-side)/2, Y: r.Y + (r.Height-side)/2, Width: side, Height: side}
			dc.Canvas.Rounded(mark, side/2, dc.Fade(color))
		})
	} else {
		dot = ui.ButtonBase(c, title).Size(agentNavWidth, 10).Items(ui.Center).Justify(ui.Center)
		dot.Children(func() {
			ui.Column(c).Size(6, 6).Draw(func(dc *ui.DrawContext) {
				color := a.colors.Line
				if current() {
					color = a.colors.Text
				}
				dc.Canvas.Rounded(dc.Rect, 3, dc.Fade(color))
			})
		})
	}
	if dot.Clicked() {
		c.After(func() { conversation.list.ScrollTo(row, ui.ListStart) })
	}
	open := conversation.navCard == i+1
	card := c.Part("card")
	hovercard.View(card, title, (&hovercard.Card{
		Anchor: dot, Open: &open,
		Body: func() { a.agentPromptPreview(card, lang, conversation, i, entry) },
	}).Side(hovercard.Right).Align(hovercard.Center).Width(agentNavCardWidth).Delays(150*time.Millisecond, 100*time.Millisecond))
	if open {
		conversation.navCard = i + 1
	} else if conversation.navCard == i+1 {
		conversation.navCard = 0
	}
}

// agentPromptPreview declares the card of prompt i: its first line, the start of the rest,
// which prompt it is and when it was sent.
func (a *App) agentPromptPreview(c ui.C, lang i18n.Language, conversation *agentConversation, i int, entry agents.Entry) {
	small := a.theme.Metrics.FontSizeS
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Paragraph(c, agentFirstLine(entry.Text), 2).FontSize(a.theme.Metrics.FontSizeM).Weight(gfx.WeightSemibold).Color(a.colors.Text).FillWidth()
		if rest := agentPromptRest(entry.Text); rest != "" {
			ui.Paragraph(c, rest, 3).FontSize(small).Color(a.colors.Subtle).FillWidth()
		}
		ui.Row(c).FillWidth().Gap(6).Children(func() {
			ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.prompts.position", map[string]string{
				"number": strconv.Itoa(i + 1), "total": strconv.Itoa(len(conversation.prompts)),
			})).FontSize(small).Color(a.colors.Subtle)
			ui.Spacer(c)
			sent := conversation.sentAt
			if entry.Turn != 0 {
				sent = conversation.turnTimes[entry.Turn].started
			}
			if !sent.IsZero() {
				ui.Text(c, sent.Local().Format("01-02 15:04")).FontSize(small).Color(a.colors.Subtle)
			}
		})
	})
}

// agentPromptRest is a prompt after its first line with text, its spaces collapsed.
func agentPromptRest(text string) string {
	text = strings.TrimLeft(text, " \t\r\n")
	_, rest, _ := strings.Cut(text, "\n")
	return strings.Join(strings.Fields(rest), " ")
}
