package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// Conversations that a usage limit broke off: how long until they go on, in the
// list and over the message box, and what the user can do about it. As in Alma's
// hds_snooze.go and hdc_health.go.

// resumer is a backend that goes on with a conversation once its limit is lifted.
type resumer interface {
	ScheduleResume(id string, at time.Time) error
	CancelResume(id string) error
	ResumeNow(ctx context.Context, id string) error
	SetAutoResume(on bool)
}

// countdown is the time left until a conversation goes on: "2h 15m", "45m", "32s".
func countdown(until, now time.Time) string {
	left := until.Sub(now)
	if left <= 0 {
		return i18n.T("sidebar.snooze.soon", "soon")
	}
	if left < time.Minute {
		return fmt.Sprintf("%ds", max(1, int(left.Round(time.Second)/time.Second)))
	}
	minutes := int((left + 30*time.Second) / time.Minute)
	switch hours := minutes / 60; {
	case hours == 0:
		return fmt.Sprintf("%dm", minutes)
	case hours < 24 && minutes%60 == 0:
		return fmt.Sprintf("%dh", hours)
	case hours < 24:
		return fmt.Sprintf("%dh %dm", hours, minutes%60)
	case hours%24 == 0:
		return fmt.Sprintf("%dd", hours/24)
	default:
		return fmt.Sprintf("%dd %dh", hours/24, hours%24)
	}
}

// countdownStep is how soon a countdown shown at now reads differently.
func countdownStep(until, now time.Time) time.Duration {
	if until.Sub(now) < 2*time.Minute {
		return time.Second
	}
	return 15 * time.Second
}

// targetTime is a time ahead, or that a limit is lifted: the clock today, and the
// day with it otherwise.
func targetTime(at, now time.Time) string {
	at = at.In(now.Location())
	clock, day := "3:04 PM", "Jan 2, 3:04 PM"
	if i18n.Current() == i18n.Chinese {
		clock, day = "15:04", "01-02 15:04"
	}
	if startOfDay(at).Equal(startOfDay(now)) {
		return at.Format(clock)
	}
	return at.Format(day)
}

func windowName(window string) string {
	switch window {
	case core.WindowFiveHours:
		return i18n.T("herdr.health.window5h", "5-hour limit")
	case core.WindowSession:
		return i18n.T("herdr.health.windowSession", "Session limit")
	case core.WindowDaily:
		return i18n.T("herdr.health.windowDaily", "Daily limit")
	case core.WindowWeekly:
		return i18n.T("herdr.health.windowWeekly", "Weekly limit")
	case core.WindowMonthly:
		return i18n.T("herdr.health.windowMonthly", "Monthly limit")
	}
	return ""
}

func limitTitle(l core.UsageLimit, now time.Time) string {
	kind, at := windowName(l.Window), l.ResetText
	if !l.ResetAt.IsZero() {
		at = targetTime(l.ResetAt, now)
	}
	switch {
	case kind != "" && at != "":
		return i18n.T("herdr.health.windowLimitResets", "{{kind}} · resets {{time}}", "kind", kind, "time", at)
	case kind != "":
		return kind
	case at != "":
		return i18n.T("herdr.health.usageLimitResets", "Usage limit reached · Resets at {{time}}", "time", at)
	}
	return i18n.T("herdr.health.usageLimitTitle", "Usage limit reached")
}

// snoozedLine says when a conversation goes on.
func snoozedLine(r core.ScheduledResume, now time.Time) string {
	return i18n.T("herdr.snooze.resumesIn", "Snoozed · resumes in {{in}}", "in", countdown(r.At, now))
}

// resumer is the way to go on with s, if there is one from here.
func (a *App) resumer(s core.Session) resumer {
	if s.External || s.Archived {
		return nil
	}
	r, _ := a.backend.(resumer)
	return r
}

// limitOf is the limit s stands at now; nil for none.
func limitOf(s core.Session, now time.Time) *core.UsageLimit {
	if l := s.UsageLimit; l != nil && (s.Resume != nil || !l.Over(now)) {
		return l
	}
	return nil
}

// resumeAt is when to go on with a conversation that stands at l.
func resumeAt(l core.UsageLimit, now time.Time) time.Time {
	if l.ResetAt.After(now) {
		return l.ResetAt.Add(30 * time.Second)
	}
	switch l.Window {
	case core.WindowMonthly:
		return now.Add(6 * time.Hour)
	case core.WindowWeekly:
		return now.Add(2 * time.Hour)
	case core.WindowDaily:
		return now.Add(30 * time.Minute)
	}
	return now.Add(15 * time.Minute)
}

// resumeNow goes on with a conversation, which can take as long as its CLI needs
// to start.
func (a *App) resumeNow(s core.Session) {
	r := a.resumer(s)
	if r == nil || a.switching[s.ID] {
		return
	}
	a.switching[s.ID] = true
	a.background(func(ctx context.Context) error { return r.ResumeNow(ctx, s.ID) }, func(err error) {
		delete(a.switching, s.ID)
		a.report(err)
	})
}

// renderSnoozed draws the conversations that go on by themselves, the next one
// first.
func (a *App) renderSnoozed(p theme.Palette, list []core.Session, now time.Time) {
	for _, s := range list {
		ui.Canvas().RequestFrameIn(countdownStep(s.Resume.At, now))
	}
	a.renderSection(p, "snoozed", i18n.T("sidebar.snooze.shelf", "Snoozed"), len(list), false, false, func() {
		for _, s := range list {
			a.renderSnoozedRow(p, s, now)
		}
	})
}

func (a *App) renderSnoozedRow(p theme.Palette, s core.Session, now time.Time) {
	active, hovered := s.ID == a.activeSessionID, a.hoveredRow == s.ID
	line := snoozedLine(*s.Resume, now)
	window := s.Resume.Window
	if window == "" && s.UsageLimit != nil {
		window = s.UsageLimit.Window
	}
	ui.Key("row-" + s.ID)
	row := ui.ButtonBase(s.DisplayTitle()).FillWidth().MinHeight(36).PadSides(5, 8, 5, 8).Gap(9).Radius(theme.RadiusRow).Items(ui.Start)
	a.tipOn(row, tipLine(windowName(window), line, core.ShortCwd(s.Cwd), targetTime(s.Resume.At, now)))
	ink := p.ControlForeground
	if active {
		row.Background(p.Foreground.WithAlpha(rowOn))
	}
	if active || hovered {
		ink = p.Foreground
	}
	const lineHeight = 18.57
	taken := false
	row.Children(func() {
		ui.Column().Height(lineHeight).Center().Shrink(0).Children(func() { renderAgentMark(p, s.Agent, rowMark, !active) })
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(s.DisplayTitle()).FontSize(theme.FontControl).LineHeight(lineHeight).Color(ink).Ellipsis()
			ui.Text(line).FontSize(theme.FontMeta).LineHeight(15).Color(p.MutedForeground).Ellipsis()
		})
		ui.Row().Height(lineHeight).Items(ui.Center).Gap(2).Shrink(0).Children(func() {
			if !hovered || a.resumer(s) == nil {
				renderRowClock(p, countdown(s.Resume.At, now))
				return
			}
			if a.rowAction(p, s, i18n.T("herdr.snooze.resumeNow", "Resume now"), iconRotateCw) {
				taken = true
				a.resumeNow(s)
			}
			if a.rowAction(p, s, i18n.T("herdr.snooze.cancel", "Cancel snooze"), iconX) {
				taken = true
				a.report(a.resumer(s).CancelResume(s.ID))
			}
		})
	})
	a.finishRow(p, row, s, hovered, row.Clicked() && !taken)
}

// renderRowClock is the end of a row that comes back or goes on at a time.
func renderRowClock(p theme.Palette, text string) {
	ui.Row().Items(ui.Center).Gap(3.5).Shrink(0).Children(func() {
		ui.Icon(iconClock).Size(rowClock, rowClock).Color(p.MutedForeground.WithAlpha(.65)).Shrink(0)
		ui.Text(text).FontSize(rowTimeInk).Color(p.MutedForeground)
	})
}

// rowAction is a button at the end of a row, and reports a click on it.
func (a *App) rowAction(p theme.Palette, s core.Session, label string, icon gfx.Icon) bool {
	b := ui.ButtonBase(label+" "+s.DisplayTitle()).Size(22, 22).Radius(theme.RadiusControl).Center().Shrink(0).
		Hover(ui.Look{}.Background(p.Foreground.WithAlpha(.08)))
	a.tipOn(b, label)
	return b.Children(func() {
		ui.Icon(icon).Size(12, 12).Color(p.MutedForeground.WithAlpha(.65)).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
	}).Clicked()
}

// renderHealth draws what holds a conversation up that no dialog asks about, and
// reports whether there is something.
func (a *App) renderHealth(p theme.Palette, sess core.Session, ps *paneState) bool {
	r, now := a.resumer(sess), a.clock()
	if r == nil {
		return false
	}
	if l := limitOf(sess, now); l != nil && ps.dismissedLimit != l.Incident() {
		a.renderLimit(p, sess, ps, *l, r, now)
		return true
	}
	if sess.Snoozed() {
		a.renderSnoozedBar(p, sess, r, now)
		return true
	}
	return false
}

func healthCard(p theme.Palette, box ui.Box) ui.Box {
	return box.FillWidth().Radius(theme.RadiusComposer).Background(p.ComposerBg).Border(1, p.Border).Shadow(gfx.ShadowXS)
}

// renderLimit draws the limit over the message box: what the CLI said, when it
// goes on, and the ways to go on before.
func (a *App) renderLimit(p theme.Palette, sess core.Session, ps *paneState, l core.UsageLimit, r resumer, now time.Time) {
	plan := sess.Resume
	if plan != nil {
		ui.Canvas().RequestFrameIn(countdownStep(plan.At, now))
	}
	busy := a.switching[sess.ID]
	ui.Key("usage-limit")
	healthCard(p, ui.Column()).PadSides(9.75, 11.375, 9.75, 11.375).Gap(8.125).Children(func() {
		ui.Row().FillWidth().Items(ui.Start).Gap(6.5).Children(func() {
			ui.Icon(iconAlertTriangle).Size(12, 12).Color(p.MutedForeground).Shrink(0).MarginTop(2.5)
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Wrap(limitTitle(l, now)).FontSize(theme.FontBody).LineHeight(17.55).Weight(gfx.WeightMedium).Color(p.Foreground)
				if text := strings.TrimSpace(l.Message); text != "" {
					ui.Wrap(text).FontSize(12).LineHeight(16.8).MaxLines(6).Color(p.MutedForeground)
				}
				if plan != nil {
					ui.Wrap(i18n.T("herdr.health.snoozedResumesIn", "Snoozed · resumes in {{in}} ({{time}})",
						"in", countdown(plan.At, now), "time", targetTime(plan.At, now))).FontSize(theme.FontSub).LineHeight(15.5).Color(p.MutedForeground)
				}
			})
			label := i18n.T("herdr.health.dismiss", "Handle manually")
			ui.Key("dismiss")
			if iconButton(p, label, iconX, 19.5, 11.375).Tooltip(label).Clicked() {
				ps.dismissedLimit = l.Incident()
			}
		})
		ui.Flow().FillWidth().Gap(6.5).LineGap(6.5).Children(func() {
			if plan == nil {
				at := resumeAt(l, now)
				if healthButton(p, "schedule", iconClock, i18n.T("herdr.health.resumeAt", "Resume at {{time}}", "time", targetTime(at, now)), busy) &&
					a.report(r.ScheduleResume(sess.ID, at)) {
					a.showNotice(i18n.T("herdr.health.resumeScheduled", "Will resume at {{time}}", "time", targetTime(at, now)))
				}
			}
			if healthButton(p, "resume", iconRotateCw, i18n.T("herdr.snooze.resumeNow", "Resume now"), busy) {
				a.resumeNow(sess)
			}
			if plan != nil && healthButton(p, "cancel", iconX, i18n.T("herdr.snooze.cancel", "Cancel snooze"), busy) {
				a.report(r.CancelResume(sess.ID))
			}
			if run, ok := a.running(sess); ok && len(run.Launch.Models) > 0 && !atWork(sess) &&
				healthButton(p, "switch", iconSparkles, i18n.T("herdr.health.switchModel", "Switch model"), busy) {
				a.picker = modelPicker{modelOpen: true, at: -1, reveal: true, focus: true, goOn: true}
			}
		})
	})
}

// renderSnoozedBar is what is left of the card once the user put it away.
func (a *App) renderSnoozedBar(p theme.Palette, sess core.Session, r resumer, now time.Time) {
	at := sess.Resume.At
	ui.Canvas().RequestFrameIn(countdownStep(at, now))
	busy := a.switching[sess.ID]
	ui.Key("snoozed")
	healthCard(p, ui.Row()).PadSides(5, 6.5, 5, 11.375).Gap(8.125).Items(ui.Center).Children(func() {
		ui.Icon(iconClock).Size(12, 12).Color(p.MutedForeground).Shrink(0)
		ui.Text(snoozedLine(*sess.Resume, now) + " (" + targetTime(at, now) + ")").FontSize(12).Weight(gfx.WeightMedium).
			Color(p.Foreground).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		if healthButton(p, "resume", iconRotateCw, i18n.T("herdr.snooze.resumeNow", "Resume now"), busy) {
			a.resumeNow(sess)
		}
		if healthButton(p, "cancel", iconX, i18n.T("herdr.snooze.cancel", "Cancel snooze"), busy) {
			a.report(r.CancelResume(sess.ID))
		}
	})
}

func healthButton(p theme.Palette, key string, icon gfx.Icon, label string, busy bool) bool {
	ui.Key("health-" + key)
	b := ui.ButtonBase(label).Height(26).PadX(9.75).Gap(5).Radius(theme.RadiusControl).Items(ui.Center).Shrink(0).
		Border(1, p.Border).Hover(ui.Look{}.Background(p.Hover)).Disabled(busy)
	if busy {
		b.Opacity(.5)
	}
	return b.Children(func() {
		ui.Icon(icon).Size(12, 12).Color(p.MutedForeground).Shrink(0)
		ui.Text(label).FontSize(theme.FontControl).Weight(gfx.WeightMedium).Color(p.Foreground)
	}).Clicked()
}

// soonest sorts conversations by the time at gives them.
func soonest(list []core.Session, at func(core.Session) time.Time) {
	slices.SortStableFunc(list, func(x, y core.Session) int { return at(x).Compare(at(y)) })
}
