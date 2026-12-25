package ui

import (
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// The list of conversations, as in Alma's sidebar: what waits for the user, what
// is at work, what goes on by itself, then the rest by the day it last moved, the
// ones put off, and a way to the ones put away. Its title is the tool window's, so it begins with what can be done.

// daySection is when a conversation last moved.
type daySection int

const (
	sectionToday daySection = iota
	sectionYesterday
	sectionWeek
	sectionEarlier
	daySections
)

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func daySectionOf(at, now time.Time) daySection {
	if at.IsZero() {
		return sectionEarlier
	}
	today := startOfDay(now)
	switch at = at.In(now.Location()); {
	case !at.Before(today):
		return sectionToday
	case !at.Before(today.AddDate(0, 0, -1)):
		return sectionYesterday
	case !at.Before(today.AddDate(0, 0, -6)):
		return sectionWeek
	}
	return sectionEarlier
}

func (s daySection) title() string {
	switch s {
	case sectionToday:
		return i18n.T("herdr.sidebar.today", "Today")
	case sectionYesterday:
		return i18n.T("herdr.sidebar.yesterday", "Yesterday")
	case sectionWeek:
		return i18n.T("phone.drawer.previous7Days", "Previous 7 days")
	}
	return i18n.T("herdr.sidebar.earlier", "Earlier")
}

func (s daySection) key() string {
	return [...]string{"today", "yesterday", "week", "earlier"}[s]
}

// rowTime is the time on a row: the clock today, then the day, then the date.
func rowTime(at, now time.Time) string {
	if at.IsZero() {
		return ""
	}
	at = at.In(now.Location())
	zh := i18n.Current() == i18n.Chinese
	switch daySectionOf(at, now) {
	case sectionToday:
		if zh {
			return at.Format("15:04")
		}
		return at.Format("3:04 PM")
	case sectionYesterday:
		return i18n.T("herdr.sidebar.yesterday", "Yesterday")
	case sectionWeek:
		if zh {
			return "周" + string([]rune("日一二三四五六")[at.Weekday()])
		}
		return at.Format("Mon")
	}
	if at.Year() == now.Year() {
		return at.Format("1/2")
	}
	return at.Format("2006/1/2")
}

// listing is the conversations of the chosen workspace, sorted into sections.
type listing struct {
	pinned, needs, working []core.Session
	snoozed, later         []core.Session // the first to come back first
	days                   [daySections][]core.Session
	total, unread          int
}

func (a *App) listing(now time.Time) listing {
	var l listing
	sessions := a.listedSessions()
	moved := func(s core.Session) time.Time {
		if s.Status == core.StatusWorking && !s.TurnStartedAt.IsZero() {
			return s.TurnStartedAt // or rows at work would keep changing places
		}
		return s.LastActive
	}
	slices.SortStableFunc(sessions, func(x, y core.Session) int { return moved(y).Compare(moved(x)) })

	open := ""
	if s, ok := a.activeSession(); ok {
		open = s.ID
	}
	if a.held.session != open {
		a.held = heldSection{session: open}
	}
	l.total = len(sessions)
	for _, s := range sessions {
		if s.Snoozed() {
			l.snoozed = append(l.snoozed, s)
			continue
		}
		if !a.prefs.putOffUntil(prefsKey(s), now).IsZero() {
			l.later = append(l.later, s)
			continue
		}
		if s.Unread {
			l.unread++
		} else if a.unreadOnly && s.ID != open && !s.NeedsAttention() {
			continue
		}
		pinned := a.prefs.pinned(prefsKey(s))
		if s.NeedsAttention() {
			l.needs = append(l.needs, s)
			if s.ID == open {
				a.held.working = false // where it goes next is where it stays
			}
			continue
		}
		if pinned {
			l.pinned = append(l.pinned, s)
			continue
		}
		working := s.Status == core.StatusWorking
		if s.ID == open {
			// The open one moves up when it starts to work, and down only once
			// another is opened, so it does not jump from under the pointer.
			if working {
				a.held.working = true
			}
			working = a.held.working
		}
		if working {
			l.working = append(l.working, s)
		} else {
			day := daySectionOf(s.LastActive, now)
			l.days[day] = append(l.days[day], s)
		}
	}
	soonest(l.snoozed, func(s core.Session) time.Time { return s.Resume.At })
	soonest(l.later, func(s core.Session) time.Time { return a.prefs.putOffUntil(prefsKey(s), now) })
	return l
}

// heldSection is the section the open conversation stays in.
type heldSection struct {
	session string
	working bool
}

// historyView declares the list, or the page of the past conversations.
func (a *App) historyView() {
	a.settle()
	p := a.palette
	ui.Column().FillWidth().Grow(1).MinHeight(0).Background(p.Sidebar).Clip().EllipsisTooltip(false).Children(func() {
		if a.past.open {
			a.renderPast(p)
			return
		}
		now := a.clock()
		l := a.listing(now)
		a.renderListHeader(p, l)
		ui.Key("history")
		ui.Scroll().Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column().FillWidth().PadSides(0, 8, 10, 8).Children(func() { a.renderList(p, l, now) })
		})
		if a.launchErr != nil {
			a.renderLaunchError(p, a.launchErr)
		}
		a.renderQuota(p, now)
		a.renderUndo(p)
		// The times change with the minute.
		ui.Canvas().RequestFrameIn(time.Minute - time.Duration(time.Now().UnixNano())%time.Minute)
	})
	a.renderTip(p)
}

func (a *App) renderList(p theme.Palette, l listing, now time.Time) {
	workspaces := a.backend.Workspaces()
	if a.opts.Workspace != "" {
		// A project lists its own conversations; the others come with their folders.
		used := map[string]bool{}
		for _, s := range a.backend.Sessions() {
			used[s.WorkspaceID] = true
		}
		workspaces = slices.DeleteFunc(workspaces, func(w core.Workspace) bool { return !used[w.ID] && w.ID != a.selectedWorkspace })
	}
	if len(workspaces) > 1 {
		ui.Text(i18n.T("herdr.sidebar.workspaces", "Workspaces")).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).
			Color(p.MutedForeground).PadSides(6, 8, 2, 8)
		a.renderWorkspaceChips(p, workspaces)
	}

	rows := func(list []core.Session, quiet bool) func() {
		return func() { a.renderRows(p, list, quiet, now) }
	}
	if len(l.pinned) > 0 {
		a.renderSection(p, "pinned", i18n.T("herdr.sidebar.pinned", "Pinned"), len(l.pinned), false, false, rows(l.pinned, false))
	}
	if len(l.needs) > 0 {
		a.renderSection(p, "needs", i18n.T("herdr.sidebar.needsYou", "Needs you"), len(l.needs), true, false, rows(l.needs, false))
	}
	if len(l.working) > 0 {
		a.renderSection(p, "working", i18n.T("herdr.sidebar.workingSection", "Working"), len(l.working), false, false, rows(l.working, true))
	}
	if len(l.snoozed) > 0 {
		a.renderSnoozed(p, l.snoozed, now)
	}
	shown := len(l.pinned) + len(l.needs) + len(l.working) + len(l.snoozed)
	for day, list := range l.days {
		if len(list) == 0 {
			continue
		}
		// What is long past starts folded, unless there is nothing else.
		folded := daySection(day) == sectionEarlier && shown > 0
		a.renderSection(p, daySection(day).key(), daySection(day).title(), len(list), false, folded, rows(list, false))
		shown += len(list)
	}
	if len(l.later) > 0 {
		a.renderLater(p, l.later, now)
	}
	if shown+len(l.later) == 0 {
		a.renderEmptyList(p, l)
	}
	a.renderPastRow(p)
}

func (a *App) renderEmptyList(p theme.Palette, l listing) {
	ui.Column().FillWidth().PadSides(28, 12, 16, 12).Center().Gap(6).Children(func() {
		text := i18n.T("herdr.sidebar.nothingHere", "No conversations here yet")
		if l.total > 0 {
			text = i18n.T("herdr.sidebar.allRead", "All caught up")
		}
		ui.Text(text).FontSize(theme.FontControl).Color(p.MutedForeground)
		if l.total > 0 {
			label := i18n.T("herdr.sidebar.showAll", "Show all")
			if ui.ButtonBase(label).Height(24).PadX(8).Radius(theme.RadiusControl).Hover(ui.Look{}.Background(p.Hover)).Children(func() {
				ui.Text(label).FontSize(theme.FontControl).Color(p.ControlForeground)
			}).Clicked() {
				a.unreadOnly = false
			}
		}
	})
}

// renderListHeader draws what goes for the whole list: a new conversation, the
// unread ones, and the rest in a menu.
func (a *App) renderListHeader(p theme.Palette, l listing) {
	ui.Row().FillWidth().Height(theme.HeaderHeight).PadSides(0, 8, 0, 8).Gap(2).Items(ui.Center).Shrink(0).Children(func() {
		a.renderNewButton(p)
		ui.Spacer()
		if l.unread > 0 || a.unreadOnly {
			a.renderUnreadButton(p, l.unread)
		}
		ui.Key("list-more")
		more := a.listButton(p, i18n.T("herdr.sidebar.more", "More"), iconMore, 26, 15)
		if more.Clicked() {
			a.listMenuOpen = !a.listMenuOpen
		}
		ui.Menu(more, &a.listMenuOpen, func(m *ui.MenuItems) {
			only := i18n.T("herdr.sidebar.showUnread", "Show only unread")
			if m.Item(only).Checked(a.unreadOnly).Clicked() {
				a.unreadOnly = !a.unreadOnly
			}
			if marker, ok := a.backend.(interface{ MarkRead(string) }); ok {
				if m.Item(i18n.T("sidebar.contextMenu.markAllRead", "Mark all as read")).Disabled(l.unread == 0).Clicked() {
					for _, s := range a.listedSessions() {
						if s.Unread {
							marker.MarkRead(s.ID)
						}
					}
				}
			}
			if r, ok := a.backend.(resumer); ok {
				manual := a.prefs.manualResume()
				if m.Item(i18n.T("settings.general.autoResumeUsageLimit", "Resume after usage limits")).Checked(!manual).Clicked() {
					a.prefs.setManualResume(!manual)
					r.SetAutoResume(manual)
				}
			}
			if _, ok := a.backend.(quoter); ok {
				hidden := a.prefs.quotaHidden()
				if m.Item(i18n.T("sidebar.quota.title", "Quota left")).Checked(!hidden).Clicked() {
					a.prefs.hideQuota(!hidden)
				}
			}
			m.Separator()
			if m.Item(i18n.T("herdr.archive.menu", "Past chats…")).Icon(iconArchive).Clicked() {
				a.openPast()
			}
		})
	})
}

func (a *App) renderUnreadButton(p theme.Palette, unread int) {
	tip := i18n.T("herdr.sidebar.showUnread", "Show only unread")
	ink := p.MutedForeground
	if a.unreadOnly {
		tip, ink = i18n.T("herdr.sidebar.showAll", "Show all"), p.Foreground
	}
	ui.Key("list-unread")
	b := ui.ButtonBase(i18n.T("herdr.sidebar.unread", "Unread")).Height(22).PadX(6).Gap(4).Radius(theme.RadiusControl).
		Items(ui.Center).Shrink(0).Hover(ui.Look{}.Background(p.Hover))
	a.tipOn(b, tip)
	if a.unreadOnly {
		b.Background(p.Hover)
	}
	if b.Children(func() {
		ui.Icon(iconBell).Size(10, 10).Color(ink)
		if unread > 0 {
			ui.Text(strconv.Itoa(unread)).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(ink)
		}
	}).Clicked() {
		a.unreadOnly = !a.unreadOnly
	}
}

// iconButton is a quiet square button with an icon of size.
func iconButton(p theme.Palette, label string, icon gfx.Icon, box, size float32) ui.Box {
	b := ui.ButtonBase(label).Size(box, box).Radius(theme.RadiusRow).Center().Shrink(0).
		Hover(ui.Look{}.Background(p.Hover))
	return b.Children(func() {
		ui.Icon(icon).Size(size, size).Color(p.MutedForeground).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
	})
}

// listButton is iconButton with a tip of the list.
func (a *App) listButton(p theme.Palette, label string, icon gfx.Icon, box, size float32) ui.Box {
	b := iconButton(p, label, icon, box, size)
	a.tipOn(b, label)
	return b
}

func (a *App) renderWorkspaceChip(p theme.Palette, id, label, folder string, waiting bool) {
	on := a.selectedWorkspace == id
	ui.Key("ws-chip-" + id)
	chip := ui.ButtonBase(label).Height(26).PadX(9).Gap(5).Radius(theme.RadiusRow).Items(ui.Center).MaxWidth(theme.SidebarWidth - 24)
	if folder != "" {
		a.tipOn(chip, folder)
	}
	ink := p.ControlForeground
	if on {
		ink = p.Foreground
		chip.Background(p.Foreground.WithAlpha(rowOn))
	} else {
		chip.Hover(ui.Look{}.Background(p.Hover))
	}
	chip.Children(func() {
		if waiting {
			renderStatusDot(p.StatusBlocked, 7)
		}
		ui.Text(label).FontSize(theme.FontControl).Weight(gfx.WeightMedium).Color(ink).Ellipsis().Shrink(1).MinWidth(0).
			StateFrom(chip).Hover(ui.Look{}.Color(p.Foreground))
	})
	if chip.Clicked() {
		a.selectedWorkspace = id
	}
}

// foldMotion is how a section opens and closes.
var foldMotion = gfx.SpringMotion(280*time.Millisecond, 0)

// renderSection draws a header that folds what is below it. What the user
// folded is remembered; folded is how a section starts.
func (a *App) renderSection(p theme.Palette, key, title string, count int, waiting, folded bool, body func()) {
	folded = a.prefs.folded(key, folded)
	ui.Key("section-" + key)
	ui.Column().FillWidth().PadTop(10).MarginBottom(2).Children(func() {
		ui.Key("head-" + key)
		head := ui.ButtonBase(title).FillWidth().PadSides(4, 8, 4, 8).Gap(6).Radius(theme.RadiusControl).Items(ui.Center)
		over := ui.Look{}.Color(p.ControlForeground)
		head.Children(func() {
			ui.Text(title).FontSize(theme.FontMeta).LineHeight(15.75).Weight(gfx.WeightMedium).Color(p.MutedForeground).StateFrom(head).Hover(over)
			if folded {
				if waiting {
					renderStatusDot(p.StatusBlocked, 7)
				}
				ui.Text(strconv.Itoa(count)).FontSize(theme.FontMeta).Color(p.MutedForeground).StateFrom(head).Hover(over)
			}
			ui.Spacer()
			chevron := ui.Icon(iconChevronDown).Size(11, 11).Shrink(0).Color(p.MutedForeground).StateFrom(head)
			if folded {
				chevron.IconTransform(gfx.IconTransform{Rotate: -math.Pi / 2}).Hover(over)
			} else {
				chevron.Opacity(0).Hover(over.Opacity(1)) // there when it is of use
			}
		})
		if head.Clicked() {
			a.prefs.fold(key, !folded)
		}
		share := float32(1)
		if folded {
			share = 0
		}
		ui.Key("fold-" + key)
		if share = ui.Canvas().Animate(ui.ID(), 0, share, foldMotion); share > 0 {
			ui.Column().FillWidth().Clip().PadTop(2).Reveal(share).Children(body)
		}
	})
}
