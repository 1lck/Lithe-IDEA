package ui

import (
	"slices"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// A conversation can be put off: it leaves the list for a section at its end and
// is back by itself when its time has come. As in Alma's hds_later.go.

type laterChoice struct {
	id, label string
	at        time.Time
}

// laterChoices are the times a conversation can be put off to at now.
func laterChoices(now time.Time) []laterChoice {
	day := func(days, hour int) time.Time {
		y, m, d := now.Date()
		return time.Date(y, m, d+days, hour, 0, 0, 0, now.Location())
	}
	monday := (int(time.Monday) - int(now.Weekday()) + 7) % 7
	if monday == 0 {
		monday = 7
	}
	all := []laterChoice{
		{"1h", i18n.T("sidebar.snooze.in1h", "In 1 hour"), now.Add(time.Hour)},
		{"3h", i18n.T("sidebar.snooze.in3h", "In 3 hours"), now.Add(3 * time.Hour)},
		{"evening", i18n.T("sidebar.snooze.evening", "This evening"), day(0, 20)},
		{"tomorrow", i18n.T("sidebar.snooze.tomorrow", "Tomorrow"), day(1, 9)},
		{"week", i18n.T("sidebar.snooze.nextWeek", "Next week"), day(monday, 9)},
	}
	seen := map[int64]bool{}
	all = slices.DeleteFunc(all, func(c laterChoice) bool {
		minute := c.at.Unix() / 60
		// An evening that is less than two hours off is what "In 1 hour" is for.
		if c.id == "evening" && c.at.Sub(now) <= 2*time.Hour || seen[minute] {
			return true
		}
		seen[minute] = true
		return false
	})
	slices.SortStableFunc(all, func(x, y laterChoice) int { return x.at.Compare(y.at) })
	return all
}

// laterTime is when a conversation is back: "20:00", "Tomorrow 09:00" or
// "12/28 09:00".
func laterTime(at, now time.Time) string {
	at = at.In(now.Location())
	switch clock := at.Format("15:04"); {
	case startOfDay(at).Equal(startOfDay(now)):
		return clock
	case startOfDay(at).Equal(startOfDay(now.AddDate(0, 0, 1))):
		return i18n.T("sidebar.snooze.tomorrow", "Tomorrow") + " " + clock
	default:
		return at.Format("1/2") + " " + clock
	}
}

// putOff takes s out of the list until a time, or back into it for a zero one.
func (a *App) putOff(s core.Session, until time.Time) {
	key, now := prefsKey(s), a.clock()
	before := a.prefs.putOffUntil(key, now)
	a.prefs.putOff(key, until)
	a.undone = undoneNotice{}
	if !until.IsZero() {
		a.undone = undoneNotice{
			text: i18n.T("herdr.later.moved", "Moved to Later · {{when}}", "when", laterTime(until, now)),
			undo: func() { a.prefs.putOff(key, before) },
			at:   time.Now(),
		}
	}
	a.wake()
}

// snoozeMenu is what a right click offers about when a conversation goes on or
// is back.
func (a *App) snoozeMenu(m *ui.MenuItems, s core.Session) {
	if r := a.resumer(s); r != nil && s.Resume != nil {
		if m.Item(i18n.T("herdr.snooze.resumeNow", "Resume now")).Icon(iconRotateCw).Clicked() {
			a.resumeNow(s)
		}
		if m.Item(i18n.T("herdr.snooze.cancel", "Cancel snooze")).Icon(iconX).Clicked() {
			a.report(r.CancelResume(s.ID))
		}
		return
	}
	key, now := prefsKey(s), a.clock()
	if key == "" {
		return
	}
	if !a.prefs.putOffUntil(key, now).IsZero() && m.Item(i18n.T("herdr.later.backToList", "Back to list")).Icon(iconUndo).Clicked() {
		a.putOff(s, time.Time{})
	}
	m.Sub(i18n.T("herdr.later.menu", "Later"), func(m *ui.MenuItems) {
		m.WidthRange(200, 260)
		for _, c := range laterChoices(now) {
			when := laterTime(c.at, now)
			if c.id == "tomorrow" {
				when = c.at.Format("15:04") // the day is said already
			}
			width := ui.Canvas().TextWidth(when, theme.FontControl) + 1
			if m.Item(c.label).Trailing(width, func(canvas *gfx.Canvas, bounds gfx.Rect, look gfx.Theme) {
				canvas.LabelAligned(when, bounds, gfx.TextStyle{Size: theme.FontControl, Color: look.MutedForeground}, gfx.AlignRight)
			}).Clicked() {
				a.putOff(s, c.at)
			}
		}
	}).Icon(iconClock)
}

// renderLater draws the conversations put off, the first one back first.
func (a *App) renderLater(p theme.Palette, list []core.Session, now time.Time) {
	back := a.prefs.putOffUntil(prefsKey(list[0]), now)
	ui.Canvas().RequestFrameIn(min(back.Sub(now)+25*time.Millisecond, time.Hour))
	a.renderSection(p, "later", i18n.T("herdr.sidebar.later", "Later"), len(list), false, false, func() {
		a.renderRows(p, list, true, now)
	})
}

// undoneNotice tells what was just done to the list and takes it back.
type undoneNotice struct {
	text string
	undo func()
	at   time.Time
}

// renderUndo draws that notice at the end of the list, which is where the user
// looks: the chat may not be open.
func (a *App) renderUndo(p theme.Palette) {
	n := a.undone
	left := toastFor - time.Since(n.at)
	if n.undo == nil || left <= 0 {
		return
	}
	ui.Canvas().RequestFrameIn(left)
	ui.Key("undo")
	ui.Row().Absolute().Left(8).Right(8).Bottom(8 + a.quota.height).Justify(ui.Center).Children(func() {
		ui.Row().MinWidth(0).Height(30).PadSides(0, 4, 0, 10).Gap(4).Items(ui.Center).Radius(theme.RadiusRow).Background(p.Popover).
			Border(1, p.Border).Shadow(gfx.ShadowMD).Children(func() {
			ui.Text(n.text).FontSize(theme.FontMeta).Color(p.Foreground).Ellipsis().Shrink(1).MinWidth(0)
			label := i18n.T("common.undo", "Undo")
			if ui.ButtonBase(label).Height(22).PadX(7).Radius(theme.RadiusControl).Center().Shrink(0).Hover(ui.Look{}.Background(p.Hover)).Children(func() {
				ui.Text(label).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(p.Foreground)
			}).Clicked() {
				a.undone = undoneNotice{}
				n.undo()
			}
		})
	})
}

// putOffUntil is when the conversation of key is back in the list; zero for one
// that is in it.
func (p *prefs) putOffUntil(key string, now time.Time) time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	if ms, ok := p.data.Later[key]; ok {
		if at := time.UnixMilli(ms); at.After(now) {
			return at
		}
	}
	return time.Time{}
}

func (p *prefs) putOff(key string, until time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, was := p.data.Later[key]; key == "" || until.IsZero() && !was {
		return
	}
	if until.IsZero() {
		delete(p.data.Later, key)
	} else {
		p.data.Later[key] = until.UnixMilli()
	}
	p.changed("later " + key)
}

// manualResume reports whether conversations wait for the user after a limit.
func (p *prefs) manualResume() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data.ManualResume
}

func (p *prefs) setManualResume(manual bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.data.ManualResume = manual
	p.changed("manual-resume")
}
