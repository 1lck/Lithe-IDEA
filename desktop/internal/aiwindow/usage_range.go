package aiwindow

import "time"

const (
	// minutesPerDay is the minutes of a civil day.
	minutesPerDay = 24 * 60
	// lastMinute is the minute of the day a custom range ends at unless the user picks another: the
	// last one, so a range of whole days still reaches the end of its last day.
	lastMinute = minutesPerDay - 1
)

// dateRange is the stretch the custom period sums: inclusive civil dates as UTC midnights, as the
// date pickers hold them, and the minute of the day it starts at on the first date and the minute
// it ends in on the last. The defaults, midnight and the last minute, make it whole days.
type dateRange struct {
	from, to       time.Time
	fromMin, toMin int
}

// defaultRange is the last seven days, whole: where the custom period starts when it is first
// chosen.
func defaultRange(now time.Time) dateRange {
	today := civilDate(now)
	return dateRange{from: today.AddDate(0, 0, -6), to: today, toMin: lastMinute}
}

// equal says two ranges cover the same stretch.
func (r dateRange) equal(o dateRange) bool {
	return r.from.Equal(o.from) && r.to.Equal(o.to) && r.fromMin == o.fromMin && r.toMin == o.toMin
}

// clampMinute is a minute of the day brought into the day.
func clampMinute(minute int) int { return min(max(minute, 0), lastMinute) }

// wallInstant is the first instant at which the clock of location shows minutes after midnight on
// the civil date. A time the clock skips is the instant the clock jumps over it, and one it shows
// twice is the earlier of them. Minutes may reach a whole day, which is the next midnight.
func wallInstant(date time.Time, minutes int, location *time.Location) time.Time {
	return localDayStart(date.Add(time.Duration(minutes)*time.Minute), location)
}

// usageFocus is the stretch of the shown period a click on a bar narrowed the page to, in Unix
// milliseconds; until is 0 when it reaches now.
type usageFocus struct{ from, until int64 }

// periodBounds are where the shown period starts and ends in Unix milliseconds, without the focus.
// The end is exclusive; it is 0 for a period that reaches now, which keeps counting what is
// recorded from now on.
func (m *Model) periodBounds(now time.Time) (from, until int64) {
	u := &m.usage
	switch u.period {
	case periodHours:
		return now.Add(-time.Duration(u.hours) * time.Hour).UnixMilli(), 0
	case periodCustom:
		location := now.Location()
		first := wallInstant(u.custom.from, u.custom.fromMin, location)
		end := wallInstant(u.custom.to, u.custom.toMin+1, location)
		if !end.After(first) {
			end = first.Add(time.Minute)
		}
		if !end.After(now) {
			return first.UnixMilli(), end.UnixMilli()
		}
		return first.UnixMilli(), 0
	}
	return since(u.period, now), 0
}

// bounds are where the page's stretch starts and ends: the focus when a bar narrowed the page to
// it, the shown period otherwise.
func (m *Model) bounds(now time.Time) (from, until int64) {
	if f := m.usage.focus; f != nil {
		return f.from, f.until
	}
	return m.periodBounds(now)
}

// hourly says the chart of the page's stretch has a bar for each hour: the last day, today, and a
// stretch of at most two days.
func (m *Model) hourly(now time.Time) bool {
	u := &m.usage
	if u.focus == nil {
		switch u.period {
		case periodToday, period24h:
			return true
		case period7d, period30d, periodAll:
			return false
		}
	}
	from, until := m.bounds(now)
	if until == 0 {
		until = now.UnixMilli()
	}
	return until-from <= 2*24*hourMillis+hourMillis
}

// setPeriod sums another period: it shows what the cache kept for it at once, and reads again
// when that is not fresh.
func (m *Model) setPeriod(period usagePeriod) {
	u := &m.usage
	if u.period == period {
		return
	}
	if period == periodCustom && u.custom.from.IsZero() {
		// The minutes of the day the user left it with are kept; the days start again.
		kept := u.custom
		u.custom = defaultRange(m.now())
		u.custom.fromMin, u.custom.toMin = kept.fromMin, kept.toMin
	}
	m.applyPeriod(period)
	m.ensureUsage()
}

// setCustomRange sums the days from first to last, both included, at the minutes of the day the
// range has. A range that runs backwards is turned around, and one that reaches past today ends
// today: nothing is recorded in the future.
func (m *Model) setCustomRange(first, last time.Time) {
	u := &m.usage
	m.setCustomWindow(first, last, u.custom.fromMin, u.custom.toMin)
}

// setCustomTimes sums the custom period from the minute fromMin of its first day to the minute toMin
// of its last, both included, which are minutes after midnight.
func (m *Model) setCustomTimes(fromMin, toMin int) {
	u := &m.usage
	first, last := u.custom.from, u.custom.to
	if first.IsZero() {
		today := civilDate(m.now())
		first, last = today, today
	}
	m.setCustomWindow(first, last, fromMin, toMin)
}

// setCustomWindow sums the custom period from the minute fromMin of the day first to the minute
// toMin of the day last, both included. Days that run backwards are turned around with the minutes
// kept where they are; on one day, minutes that run backwards are turned around. A start the clock
// has not reached is today's now, and no day is later than today.
func (m *Model) setCustomWindow(first, last time.Time, fromMin, toMin int) {
	now := m.now()
	first, last = civilDate(first), civilDate(last)
	fromMin, toMin = clampMinute(fromMin), clampMinute(toMin)
	if last.Before(first) {
		first, last = last, first
	}
	today := civilDate(now)
	if first.After(today) {
		first = today
	}
	if last.After(today) {
		last = today
	}
	if first.Equal(today) {
		fromMin = min(fromMin, now.Hour()*60+now.Minute())
	}
	if first.Equal(last) && toMin < fromMin {
		fromMin, toMin = toMin, fromMin
	}
	u := &m.usage
	next := dateRange{from: first, to: last, fromMin: fromMin, toMin: toMin}
	if u.period == periodCustom && u.custom.equal(next) {
		return
	}
	u.custom = next
	m.applyPeriod(periodCustom)
	m.ensureUsage()
}

// setHours sums the last hours, as many as hours, between minHours and maxHours.
func (m *Model) setHours(hours int) {
	u := &m.usage
	hours = min(max(hours, minHours), maxHours)
	if u.period == periodHours && u.hours == hours {
		return
	}
	u.hours = hours
	m.applyPeriod(periodHours)
	m.ensureUsage()
}

// toggleFocus narrows the page to the stretch of a bar of a chart, or takes the narrowing off when
// there is one: a second click on the chart, on the bar or any other of it, is the click that
// cancels. The stretch is cut to the shown period, which a week's bar may reach past (focusFor).
func (m *Model) toggleFocus(bar slot) {
	if m.usage.focus != nil {
		m.setFocus(nil)
		return
	}
	if focus, ok := m.focusFor(bar); ok {
		m.setFocus(focus)
	}
}

// focusFor is the stretch a click on bar narrows the page to: the bar cut to the shown period. It
// says false for a bar with nothing in the period.
func (m *Model) focusFor(bar slot) (*usageFocus, bool) {
	from, until := m.periodBounds(m.now())
	if bar.from > from {
		from = bar.from
	}
	if bar.until > 0 && (until == 0 || bar.until < until) {
		until = bar.until
	}
	if until > 0 && until <= from {
		return nil, false
	}
	// A stretch that reaches the end of the period reaches now, like the period itself.
	if until >= m.now().UnixMilli() {
		until = 0
	}
	return &usageFocus{from: from, until: until}, true
}

// setFocus narrows the page to focus, or shows the whole period again for nil. What the tabs show
// is for another stretch, so it is dropped and read again.
func (m *Model) setFocus(focus *usageFocus) {
	u := &m.usage
	if focus == nil && u.focus == nil {
		return
	}
	u.focus = focus
	m.queryChanged()
}
