package ui

import (
	"context"
	"strconv"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

const (
	rowOn      = 0.065 // of the ink, under the open row
	rowQuiet   = 0.55  // the opacity of a row in a quiet section
	rowMark    = 11
	rowClock   = 10.5
	rowTimeInk = theme.FontMeta
)

// renderRows draws a section. A quiet one holds what there is nothing to be done
// about yet.
func (a *App) renderRows(p theme.Palette, list []core.Session, quiet bool, now time.Time) {
	// The marks before it line up when the last column is as wide in every row.
	trailing := float32(0)
	for _, s := range list {
		switch back := a.prefs.putOffUntil(prefsKey(s), now); {
		case !back.IsZero():
			trailing = max(trailing, rowClock+3.5+ui.Canvas().TextWidth(laterTime(back, now), rowTimeInk)+1)
		case s.NeedsAttention():
		case s.Status == core.StatusWorking, s.Status == core.StatusDone && s.Unread:
			trailing = max(trailing, 12)
		default:
			trailing = max(trailing, ui.Canvas().TextWidth(rowTime(s.LastActive, now), rowTimeInk)+1)
		}
	}
	for _, s := range list {
		a.renderRow(p, s, quiet, trailing, now)
	}
}

// renderRow draws one conversation: its CLI and title, what became of its work,
// how much it may do, and at the end what it is up to or when it last moved.
func (a *App) renderRow(p theme.Palette, s core.Session, quiet bool, trailing float32, now time.Time) {
	active := s.ID == a.activeSessionID
	hovered := a.hoveredRow == s.ID
	ui.Key("row-" + s.ID)
	row := ui.ButtonBase(s.DisplayTitle()).FillWidth().Height(theme.RowHeight).PadX(8).Gap(9).Radius(theme.RadiusRow).
		Items(ui.Center)
	a.tipOn(row, a.rowTip(s, now))
	if active {
		row.Background(p.Foreground.WithAlpha(rowOn))
	}
	if quiet && !active && !hovered {
		row.Opacity(rowQuiet)
	}
	opened, taken := false, false // a click on a button in the row does not open it
	row.Children(func() {
		renderAgentMark(p, s.Agent, rowMark, !active)
		ink, weight := p.ControlForeground, gfx.WeightRegular
		switch {
		case s.Unread:
			ink, weight = p.Foreground, gfx.WeightSemibold // only news is bold
		case active || hovered:
			ink = p.Foreground
		}
		a.renderRowTitle(s, ink, weight, hovered).Grow(1).Shrink(1).MinWidth(0)

		if l := s.Landed; l != nil && (s.PullRequest == nil || l.State == core.LandedDirty) {
			// Beside a pull request, only what that does not say.
			opened = a.rowPart(s, "landed", landedTip(*l), func() { renderLandedMark(p, *l) }) || opened
		}
		if s.PullRequest != nil {
			opened = a.renderPullRequest(p, s) || opened
		}
		if !active && a.hasDraft(s) {
			ui.Icon(iconPencil).Size(12, 12).Color(p.MutedForeground.WithAlpha(.7)).Shrink(0)
		}
		if canSwitchPermission(s) {
			taken = a.renderRowPermission(p, s) || taken
		}
		ui.Row().MinWidth(trailing).Items(ui.Center).Justify(ui.End).Gap(5).Shrink(0).Children(func() {
			taken = a.renderRowEnd(p, s, hovered, now) || taken
		})
	})
	a.finishRow(p, row, s, hovered, (opened || row.Clicked()) && !taken)
}

// finishRow does what every row of the list does: it notes that the pointer is on
// it, opens its conversation for a click and its menu for a right click.
func (a *App) finishRow(p theme.Palette, row ui.Box, s core.Session, hovered, clicked bool) {
	if over := row.StateWithin().Hovered; over != hovered {
		if over {
			a.hoveredRow = s.ID
		} else {
			a.hoveredRow = ""
		}
		ui.Canvas().RequestFrame()
	}
	if clicked {
		a.confirmDeleteID = ""
		a.openSession(s.ID)
	}
	ui.ContextMenu(row, func(m *ui.MenuItems) { a.rowMenu(m, s) })
	if a.confirmDeleteID == s.ID {
		a.renderDeleteQuestion(p, s)
	}
}

// renderRowEnd draws the end of a row and reports a click in it.
func (a *App) renderRowEnd(p theme.Palette, s core.Session, hovered bool, now time.Time) (clicked bool) {
	switch back := a.prefs.putOffUntil(prefsKey(s), now); {
	case !back.IsZero() && hovered:
		if clicked = a.rowAction(p, s, i18n.T("herdr.later.backToList", "Back to list"), iconUndo); clicked {
			a.putOff(s, time.Time{})
		}
		return clicked
	case !back.IsZero():
		renderRowClock(p, laterTime(back, now))
	case s.NeedsAttention():
		label := i18n.T("herdr.sidebar.needsInput", "Needs input")
		switch s.BlockedKind {
		case core.BlockedUsageLimit:
			label = i18n.T("herdr.status.usageLimit", "Usage limit")
		case core.BlockedDisconnected:
			label = i18n.T("herdr.status.disconnected", "Disconnected")
		}
		renderStatusDot(p.StatusBlocked, 7)
		ui.Text(label).FontSize(theme.FontMeta).Color(p.ControlForeground)
	case s.Status == core.StatusWorking:
		renderWorkingDots(p.MutedForeground, 12)
	case hovered && a.canPutAway():
		return a.renderRowActions(p, s)
	case s.Status == core.StatusDone && s.Unread:
		renderStatusDot(p.StatusDone, 7)
	default:
		ui.Text(rowTime(s.LastActive, now)).FontSize(rowTimeInk).Color(p.MutedForeground)
	}
	return false
}

func (a *App) canPutAway() bool {
	_, ok := a.backend.(historyStore)
	return ok
}

func (a *App) renderRowActions(p theme.Palette, s core.Session) (clicked bool) {
	action := func(label string, icon gfx.Icon, size float32, over gfx.Color) bool {
		b := ui.ButtonBase(label+" "+s.DisplayTitle()).Size(18, 22).Radius(theme.RadiusControl).Center().Shrink(0)
		a.tipOn(b, label)
		return b.Children(func() {
			ui.Icon(icon).Size(size, size).Color(p.MutedForeground.WithAlpha(.55)).StateFrom(b).Hover(ui.Look{}.Color(over))
		}).Clicked()
	}
	ui.Row().Items(ui.Center).Gap(2).Shrink(0).Children(func() {
		if action(i18n.T("herdr.menu.archive", "Archive"), iconArchive, 13, p.Foreground) {
			clicked = true
			a.archiveSession(s.ID, true)
		}
		if action(i18n.T("common.delete", "Delete"), iconCircleX, 14, p.Destructive) {
			clicked = true
			a.askDelete(s.ID)
		}
	})
	return clicked
}

func (a *App) askDelete(id string) {
	if a.confirmDeleteID == id {
		id = ""
	}
	a.confirmDeleteID = id
}

// renderRowPermission draws the shield that shows the permission tier and
// switches it, and reports a click.
func (a *App) renderRowPermission(p theme.Palette, s core.Session) bool {
	mode := s.EffectivePermissionMode()
	open := a.rowPermOpen && a.rowPermID == s.ID
	ui.Key("perm-row-" + s.ID)
	b := ui.ButtonBase(s.DisplayTitle()+": "+permLabel(mode)).Size(18, 18).Radius(theme.RadiusCode).Center().Shrink(0).
		Hover(ui.Look{}.Background(p.Foreground.WithAlpha(.06)))
	a.tipOn(b, permTip(mode))
	if open {
		b.Background(p.Foreground.WithAlpha(.06))
	}
	b.Children(func() {
		shield := ui.Icon(permIcon(mode)).Size(11.5, 11.5).Color(permInk(p, mode, !open)).StateFrom(b)
		if mode != core.PermissionAuto && mode != core.PermissionBypass {
			shield.Hover(ui.Look{}.Color(p.Foreground.WithAlpha(.8)))
		}
	})
	clicked := b.Clicked()
	if clicked {
		a.rowPermOpen, a.rowPermID = !open, s.ID
	}
	if a.rowPermID == s.ID {
		a.permissionPopover(p, b, &a.rowPermOpen, style.PopoverRight, s)
	}
	return clicked
}

func landedTip(l core.Landed) string {
	switch l.State {
	case core.LandedDirty:
		return i18n.N("herdr.landed.dirty", l.Changes, "Uncommitted changes in {{count}} file, not in {{base}} yet",
			"Uncommitted changes in {{count}} files, not in {{base}} yet", "base", l.Base)
	case core.LandedAhead:
		return i18n.N("herdr.landed.ahead", l.Ahead, "Not merged into {{base}}: {{count}} commit ahead",
			"Not merged into {{base}}: {{count}} commits ahead", "base", l.Base)
	}
	return i18n.T("herdr.landed.landed", "Merged into {{base}}", "base", l.Base)
}

// rowPart is a part of the row of s with a tip of its own. It is no control: a
// click on it, which it reports, is one on the row, and so is a right click.
func (a *App) rowPart(s core.Session, name, tip string, draw func()) (clicked bool) {
	ui.Key(name + "-" + s.ID)
	part := ui.Row().Shrink(0).HitWith(ui.ID(), "", gfx.HitOptions{Presentational: true})
	a.tipOn(part, tip)
	part.Children(draw)
	if !s.Archived {
		ui.ContextMenu(part, func(m *ui.MenuItems) { a.rowMenu(m, s) })
	}
	return part.Clicked()
}

func (a *App) renderPullRequest(p theme.Palette, s core.Session) (clicked bool) {
	pr := *s.PullRequest
	number := "#" + strconv.Itoa(pr.Number)
	return a.rowPart(s, "pull-request", tipLine(number+" "+pr.Title), func() {
		ui.Text(number).FontSize(theme.FontMeta).Color(prInk(p, pr).WithAlpha(.85)).Shrink(0)
	})
}

// renderLandedMark is a warm branch while work is out of the default branch, and
// a faint merge once it is in.
func renderLandedMark(p theme.Palette, l core.Landed) {
	icon, ink := iconGitBranch, p.StatusBlocked
	if l.State == core.LandedIn {
		icon, ink = iconGitMerge, prMerged(p).WithAlpha(.6)
	}
	ui.Icon(icon).Size(12, 12).Color(ink).Shrink(0)
}

// prMerged is lavender, and quiet: merged is done.
func prMerged(p theme.Palette) gfx.Color {
	if p.Dark {
		return theme.Hex("#9e94c2")
	}
	return theme.Hex("#7b7494")
}

// prInk tells how a pull request stands.
func prInk(p theme.Palette, pr core.PullRequest) gfx.Color {
	switch {
	case pr.State == core.PRMerged:
		return prMerged(p)
	case pr.State != core.PROpen || pr.Draft:
		return p.Foreground.WithAlpha(.45)
	case pr.Checks == core.ChecksFailed:
		return p.StatusDisconnected
	case pr.Checks == core.ChecksPending:
		return p.StatusBlocked
	}
	return p.StatusDone
}

// rowTip says what a row has no room for: its title when that is cut, what it is
// at now, and its folder. The marks of a row have tips of their own.
func (a *App) rowTip(s core.Session, now time.Time) string {
	title, turn := "", s.TurnTitle
	if back := a.prefs.putOffUntil(prefsKey(s), now); !back.IsZero() {
		return tipLine(i18n.T("herdr.sidebar.later", "Later"), laterTime(back, now), s.DisplayTitle(), core.ShortCwd(s.Cwd))
	}
	if a.cutRow == s.ID {
		title = s.DisplayTitle()
	}
	if cleanSingleLine(turn) == cleanSingleLine(s.DisplayTitle()) {
		turn = ""
	}
	if s.External {
		return tipLine(i18n.T("lithe.row.external", "Running in another program"), title, turn, core.ShortCwd(s.Cwd))
	}
	return tipLine(title, turn, core.ShortCwd(s.Cwd))
}

// renderRowTitle draws the title of a row, and notes of the one the pointer is on
// whether it is cut.
func (a *App) renderRowTitle(s core.Session, ink gfx.Color, weight float32, hovered bool) ui.Box {
	title := s.DisplayTitle()
	text := ui.Text(title).FontSize(theme.FontControl).Weight(weight).Color(ink).Ellipsis()
	if hovered {
		text.Draw(func(d *ui.DrawContext) {
			cut := ""
			if d.Canvas.TextWidthWeight(title, theme.FontControl, weight) > d.Rect.Width+.5 {
				cut = s.ID
			}
			if a.cutRow != cut {
				a.cutRow = cut
				d.Canvas.RequestFrame()
			}
		})
	}
	return text
}

// rowMenu is what a right click on a row offers.
func (a *App) rowMenu(m *ui.MenuItems, s core.Session) {
	if key := prefsKey(s); key != "" {
		label := i18n.T("herdr.menu.pin", "Pin")
		on := a.prefs.pinned(key)
		if on {
			label = i18n.T("herdr.menu.unpin", "Unpin")
		}
		if m.Item(label).Icon(iconPin).Clicked() {
			a.prefs.pin(key, !on)
		}
	}
	if canSwitchPermission(s) {
		mode := s.EffectivePermissionMode()
		m.Sub(i18n.T("herdr.permission.title", "Permission mode"), func(m *ui.MenuItems) {
			for _, to := range s.Agent.PermissionModes() {
				if m.Item(permLabel(to)).Icon(permIcon(to)).Checked(to == mode).Clicked() && to != mode {
					a.setPermission(s.ID, to)
				}
			}
		}).Icon(permIcon(mode))
	}
	a.snoozeMenu(m, s)
	if pr := s.PullRequest; pr != nil {
		m.Separator()
		if m.Item(i18n.T("herdr.pr.open", "Open PR #{{number}}", "number", strconv.Itoa(pr.Number))).Icon(iconPullRequest).Clicked() {
			a.report(app.OpenURL(pr.URL))
		}
		if pr.State == core.PROpen && pr.Checks == core.ChecksFailed && !s.External {
			if m.Item(i18n.T("herdr.pr.fixCI", "Fix CI")).Icon(iconWrench).Clicked() {
				a.fixCI(s.ID, pr.Number)
			}
		}
	}
	if a.canPutAway() {
		m.Separator()
		if m.Item(i18n.T("herdr.menu.archive", "Archive")).Icon(iconArchive).Clicked() {
			a.archiveSession(s.ID, true)
		}
		if m.Item(i18n.T("herdr.menu.delete", "Delete…")).Icon(iconTrash).Destructive().Clicked() {
			a.confirmDeleteID = s.ID
		}
	}
}

// fixCI asks the agent of a conversation to repair its pull request.
func (a *App) fixCI(sessionID string, number int) {
	n := strconv.Itoa(number)
	text := "The CI checks are failing on PR #" + n + ". Find the failed run with `gh pr checks " + n +
		"` and read its log with `gh run view <run-id> --log-failed`, fix what broke, then commit and push to this branch."
	a.background(func(ctx context.Context) error { return a.backend.SendMessage(ctx, sessionID, text) },
		func(err error) { a.report(err) })
}

func (a *App) renderDeleteQuestion(p theme.Palette, s core.Session) {
	ui.Key("delete-" + s.ID)
	ui.Column().FillWidth().PadSides(8, 8, 8, 10).Gap(7).MarginY(2).Radius(theme.RadiusRow).
		Background(p.Destructive.WithAlpha(0.07)).Children(func() {
		ui.Wrap(i18n.T("lithe.delete.ask", "Remove this conversation from the list? What the CLI saved stays on disk.")).
			FontSize(theme.FontSub).LineHeight(16).Color(p.Foreground)
		ui.Row().FillWidth().Gap(6).Justify(ui.End).Children(func() {
			if textButton(p, i18n.T("common.cancel", "Cancel"), false).Clicked() {
				a.confirmDeleteID = ""
			}
			if textButton(p, i18n.T("common.remove", "Remove"), true).Clicked() {
				a.deleteSession(s.ID)
			}
		})
	})
}

// textButton is a small button with a word on it.
func textButton(p theme.Palette, label string, danger bool) ui.Box {
	b := ui.ButtonBase(label).Height(22).PadX(9).Radius(theme.RadiusControl).Center().Shrink(0)
	ink := p.Foreground
	if danger {
		ink = p.PrimaryForeground
		b.Background(p.Destructive).Hover(ui.Look{}.Background(p.Destructive.WithAlpha(.86)))
	} else {
		b.Border(1, p.Border).Hover(ui.Look{}.Background(p.Hover))
	}
	return b.Children(func() { ui.Text(label).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(ink) })
}
