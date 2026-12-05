package aiwindow

import (
	"math"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// heatMinPitch and heatMaxPitch bound the distance from one square of the calendar to the next,
	// in points: the squares follow the width of the page between them.
	heatMinPitch, heatMaxPitch = 7, 18
	// heatLabelWidth is the width of the column of weekday names, which a calendar of small squares
	// leaves out: a name does not fit beside them.
	heatLabelWidth = 22
	// heatLabelPitch is the pitch from which the weekday names are shown.
	heatLabelPitch = 11
	// heatMonthHeight is the height of the line of month names over the squares.
	heatMonthHeight = 14
	// heatSkeletonHeight is the height of the placeholder of the card while its first read runs.
	heatSkeletonHeight = 168
)

// heatMix is how much of the accent each shade of the calendar has over the empty one, from
// the lightest day to the busiest.
var heatMix = [4]float32{0.22, 0.45, 0.70, 1}

// heatView is what the calendar keeps between two paints: its weeks laid out for the answer shown,
// the language and how tokens are counted, with the tooltip of each day, so a paint formats none.
type heatView struct {
	key    heatKey
	built  bool
	weeks  []heatWeek
	months []heatMonth
	// tips is the tooltip of each day, a week after a week.
	tips []string
}

// heatKey is what the laid-out calendar depends on.
type heatKey struct {
	answer       uint32
	lang         i18n.Language
	excludeCache bool
	today        string
}

// build lays the days of the answer out in weeks, with the tooltip of each.
func (v *heatView) build(w *window, h *heatModel, now time.Time, excludeCache bool) {
	v.weeks = heatGrid(h.days, now, excludeCache)
	v.months = heatMonths(v.weeks)
	v.tips = v.tips[:0]
	for _, week := range v.weeks {
		for _, cell := range week.cells {
			v.tips = append(v.tips, w.heatTip(cell, h.messages, excludeCache))
		}
	}
	v.built = true
}

// heatTip is the tooltip of a day: its date, its tokens and requests, and its messages when the
// answer counts them.
func (w *window) heatTip(cell heatCell, messages, excludeCache bool) string {
	date := cell.key
	var tip string
	switch tokens := cell.day.value(excludeCache); {
	case cell.day.calls == 0:
		tip = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.heatTipNone", map[string]string{"date": date})
	case tokens == 1:
		tip = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.heatTipDayOne", map[string]string{
			"date": date, "requests": w.requestsText(cell.day.calls),
		})
	default:
		tip = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.heatTipDay", map[string]string{
			"date": date, "tokens": compact(tokens), "requests": w.requestsText(cell.day.calls),
		})
	}
	if messages && cell.day.messages > 0 {
		tip += " · " + w.messagesText(cell.day.messages)
	}
	return tip
}

// messagesText is how many messages n is.
func (w *window) messagesText(n uint64) string {
	if n == 1 {
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.messagesOne")
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.messagesCount", map[string]string{"count": count(n)})
}

// heatPitch is the distance from one square to the next that fits the 53 weeks in the width of the
// card: the page's width less the sidebar, the page's padding and the card's own, and the column of
// weekday names. It is a whole number of points, so the squares fall on the pixels.
func (w *window) heatPitch(c ui.C) float32 {
	room := w.pageWidth(c) - 2*14 - 2 - 8 - heatLabelWidth
	pitch := float32(math.Floor(float64(room) / heatWeeks))
	return min(max(pitch, heatMinPitch), heatMaxPitch)
}

// heatShade is the color of a shade of the calendar: from the color of an empty day, the accent in
// more of it for each shade up to the busiest, which is the accent itself.
func (w *window) heatShade(level uint8) gfx.Color {
	p := &w.pal
	if level == 0 || int(level) > len(heatMix) {
		return p.pillHover
	}
	return p.pillHover.Mix(p.accent, heatMix[level-1])
}

// heatCard is the calendar of the last 53 weeks: a square for each day, shaded by its tokens as the
// page counts them. A click on a day that has requests narrows the page to it, as a click on the
// bar of the chart does; a second click on it shows the whole period again.
func (w *window) heatCard(c ui.C, h *heatModel) {
	if !h.answered {
		if h.err == "" {
			w.skeleton(c, 1, heatSkeletonHeight)
		}
		return
	}
	if !heatBusy(h.days) {
		return
	}
	p := &w.pal
	u := &w.model.usage
	now := w.model.now()
	v := &w.overview.heat
	key := heatKey{answer: h.version, lang: w.lang, excludeCache: u.excludeCache, today: civilDate(now).Format(time.DateOnly)}
	if !v.built || v.key != key {
		v.key = key
		v.build(w, h, now, u.excludeCache)
	}
	pitch := w.heatPitch(c)
	gap := float32(2)
	if pitch >= heatLabelPitch {
		gap = 3
	}
	size := pitch - gap
	labels := pitch >= heatLabelPitch
	ui.Column(c).FillWidth().PadSides(12, 14, 12, 14).Gap(10).Background(p.card).Border(1, p.line).Radius(12).Clip().Children(func() {
		ui.Row(c.Part("head")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.heatTitle")).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).Shrink(0)
			ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.heatNote")).FontSize(11.5).Color(p.faint).Ellipsis().Shrink(1).MinWidth(0)
			w.infoButton(c.Part("tip"), i18n.Shared(w.lang, "desktop.aiWindow.usage.heatTip"))
			ui.Spacer(c)
			w.heatLegend(c.Part("legend"), size)
		})
		ui.Row(c.Part("grid")).Gap(6).Items(ui.Start).Children(func() {
			if labels {
				w.heatWeekdays(c.Part("weekdays"), size, gap)
			}
			ui.Column(c.Part("body")).Shrink(0).Gap(4).Children(func() {
				w.heatMonthLabels(c.Part("months"), v.months, pitch)
				w.heatSquares(c.Part("squares"), v, size, gap)
			})
		})
	})
}

// heatLegend is the scale of the shades, from the least to the most.
func (w *window) heatLegend(c ui.C, size float32) {
	p := &w.pal
	size = min(size, 12)
	ui.Row(c).Shrink(0).Gap(4).Items(ui.Center).Children(func() {
		ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.heatLess")).FontSize(11).Color(p.muted)
		for level := range uint8(len(heatMix) + 1) {
			ui.Row(c.KeyInt(int(level))).Size(size, size).Shrink(0).Radius(2).Background(w.heatShade(level))
		}
		ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.heatMore")).FontSize(11).Color(p.muted)
	})
}

// heatWeekdays are the names of Monday, Wednesday and Friday beside the first, third and fifth
// rows of squares.
func (w *window) heatWeekdays(c ui.C, size, gap float32) {
	p := &w.pal
	names := [7]string{
		i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.weekday1"), "",
		i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.weekday3"), "",
		i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.weekday5"), "", "",
	}
	ui.Column(c).Width(heatLabelWidth).Shrink(0).Gap(gap).PadTop(heatMonthHeight + 4).Children(func() {
		for i, name := range names {
			ui.Row(c.KeyInt(i)).FillWidth().Height(size).Items(ui.Center).Children(func() {
				if name != "" {
					ui.Text(c, name).FontSize(10).Color(p.muted)
				}
			})
		}
	})
}

// heatMonthLabels are the names of the months over the columns they start in.
func (w *window) heatMonthLabels(c ui.C, months []heatMonth, pitch float32) {
	p := &w.pal
	ui.Row(c).Height(heatMonthHeight).Shrink(0).Items(ui.Center).Children(func() {
		column := 0
		for i, month := range months {
			if month.first > column {
				ui.Row(c.KeyInt(i * 2)).Width(float32(month.first-column) * pitch).Shrink(0)
			}
			name := w.shortMonth(month.month)
			ui.Row(c.KeyInt(i*2 + 1)).Width(float32(month.span) * pitch).Shrink(0).Children(func() {
				ui.Text(c, name).FontSize(10.5).Color(p.muted).Ellipsis()
			})
			column = month.first + month.span
		}
	})
}

// heatSquares are the weeks as columns of squares, the days of a week from Monday to Sunday. The
// squares that have requests are buttons that are one stop of Tab, which the arrow keys move
// through, a day after a day; the others only tell their date.
func (w *window) heatSquares(c ui.C, v *heatView, size, gap float32) {
	p := &w.pal
	m := w.model
	radius := float32(2)
	if size < 9 {
		radius = 1.5
	}
	focus := m.usage.focus != nil
	ui.Row(c).Shrink(0).Gap(gap).FocusGroup(ui.FocusBoth).Children(func() {
		tip := 0
		for _, week := range v.weeks {
			// A week and a day are named by their dates, which the calendar never repeats.
			ui.Column(c.Key(week.monday.Format(time.DateOnly))).Shrink(0).Gap(gap).Children(func() {
				for _, cell := range week.cells {
					text := v.tips[tip]
					tip++
					shade := w.heatShade(cell.level)
					at := c.Key(cell.key)
					if cell.day.calls == 0 {
						ui.Row(at).Size(size, size).Shrink(0).Radius(radius).Background(shade).Hit(ui.ID(at), text).Tooltip(text)
						continue
					}
					button := ui.ButtonBase(at, text).Size(size, size).Shrink(0).Radius(radius).Background(shade).
						Hover(ui.Look{}.Ring(1.5, p.fg2)).Focus(w.focusRing()).Tooltip(text)
					if focus && m.heatFocused(slot{from: cell.from, until: cell.until}) {
						button = button.Border(1.5, p.fg)
					}
					button.Children(func() {})
					if button.Clicked() {
						date := cell.date
						c.After(func() { m.pickHeatDay(date) })
					}
				}
			})
		}
	})
}

// shortMonth is the short name of a month: Jan, or 1月.
func (w *window) shortMonth(month time.Month) string {
	switch month {
	case time.January:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.heatMonth1")
	case time.February:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.heatMonth2")
	case time.March:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.heatMonth3")
	case time.April:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.heatMonth4")
	case time.May:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.heatMonth5")
	case time.June:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.heatMonth6")
	case time.July:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.heatMonth7")
	case time.August:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.heatMonth8")
	case time.September:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.heatMonth9")
	case time.October:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.heatMonth10")
	case time.November:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.heatMonth11")
	default:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.heatMonth12")
	}
}
