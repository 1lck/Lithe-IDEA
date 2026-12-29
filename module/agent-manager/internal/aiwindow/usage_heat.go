package aiwindow

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// heatWeeks is how many weeks the activity calendar shows: the week of today and the 52 before it.
const heatWeeks = 53

// heatDay is what one day of the calendar used, every agent's part added together.
type heatDay struct {
	tokens tokenSums
	calls  uint64
	cost   float64
	priced bool
	// messages is how many messages the sessions hold that day, when Core counted them.
	messages uint64
}

// value is what the calendar colors the day by: its tokens, counted as the page counts them.
func (d heatDay) value(excludeCache bool) uint64 {
	if excludeCache {
		return d.tokens.uncached()
	}
	return d.tokens.total()
}

// heatAsk is what an answer of the calendar is for: the requests the filter keeps, and the day the
// calendar ends at. The period and the narrowing to a bar are not in it: the calendar shows the same
// 53 weeks whichever stretch the rest of the page sums.
type heatAsk struct {
	filter usageFilter
	today  string
}

// equal says two asks are for the same answer.
func (a heatAsk) equal(o heatAsk) bool { return a.today == o.today && a.filter.equal(o.filter) }

// heatModel is the activity calendar of the Overview: the tokens of each day of the last 53
// weeks, over the requests the Usage filters keep.
type heatModel struct {
	loadState
	// ask is what the shown answer, or the read still running, is for.
	ask  heatAsk
	days map[string]heatDay
	// messages says the answer counts the messages of each day: the filter narrows by agent alone.
	messages bool
	// version changes with the answer, so the grid is laid out again.
	version uint32
}

// equal says two filters keep the same requests. A search that differs only by the space around it
// is the same search.
func (f usageFilter) equal(o usageFilter) bool {
	return f.outcome == o.outcome && f.cwd == o.cwd && strings.TrimSpace(f.search) == strings.TrimSpace(o.search) &&
		slices.Equal(f.agents, o.agents) && slices.Equal(f.models, o.models) && slices.Equal(f.providers, o.providers)
}

// heatStart is the Monday the calendar starts on: the first day of the week 52 weeks before the one
// now is in. Dates are civil dates, kept as UTC midnights.
func heatStart(now time.Time) time.Time {
	today := civilDate(now)
	monday := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
	return monday.AddDate(0, 0, -7*(heatWeeks-1))
}

// heatQuery is the one read of the calendar: the days of the 53 weeks, each split by agent as an
// overview read asks, over the requests the filter keeps. The days follow the local calendar, offset
// changes included, as the chart's do.
func heatQuery(now time.Time, filter usageFilter) agents.StatsQuery {
	from := localDayStart(heatStart(now), now.Location()).UnixMilli()
	query := agents.StatsQuery{
		GroupBy: "day", SplitBy: splitAgent.name(), SinceMs: from, UTCOffsetSeconds: utcOffset(now),
		Detail: true, Overview: usageCalendar(from, 0, now), Messages: filter.byAgentOnly(),
	}
	filter.applyStats(&query)
	return query
}

// heatDays adds the series of a read up by day, each day of the series having a row for each agent,
// with the messages of each day.
func heatDays(series []agents.Summary, messages []agents.MessageCount) map[string]heatDay {
	days := make(map[string]heatDay, len(series))
	for _, count := range messages {
		if count.Key.Date == "" {
			continue
		}
		day := days[count.Key.Date]
		day.messages += count.Messages
		days[count.Key.Date] = day
	}
	for _, row := range series {
		if row.Key.Date == "" {
			continue
		}
		day := days[row.Key.Date]
		day.tokens.add(sums(row.Tokens))
		day.calls += row.Calls
		if row.Cost != nil && row.Cost.PricedCalls > 0 {
			day.cost += row.Cost.USD
			day.priced = true
		}
		days[row.Key.Date] = day
	}
	return days
}

// heatAsked is what the calendar has to show now.
func (m *Model) heatAsked() heatAsk {
	return heatAsk{filter: m.usage.filter, today: civilDate(m.now()).Format(time.DateOnly)}
}

// ensureHeat reads the calendar when it has no fresh answer for the filter and the day. An answer for
// another filter is dropped at once: the days of other requests are never shown under this filter.
func (m *Model) ensureHeat() {
	h := &m.usage.heat
	if ask := m.heatAsked(); !h.ask.equal(ask) {
		h.forget()
		h.days = nil
		h.version++
		h.ask = ask
	}
	if m.needsRead(&h.loadState) {
		m.loadHeat()
	}
}

// loadHeat reads the calendar again.
func (m *Model) loadHeat() {
	h := &m.usage.heat
	ask := m.heatAsked()
	if !h.ask.equal(ask) {
		h.forget()
		h.days = nil
		h.version++
		h.ask = ask
	}
	now := m.now()
	query := heatQuery(now, ask.filter)
	source := m.opts.Source
	h.begin()
	load(m, &h.seq, "agentSessions.stats", func(ctx context.Context) (agents.Stats, error) {
		return source.Stats(ctx, query)
	}, func(answer agents.Stats, err error) {
		h.finish(err)
		h.at = now
		if err != nil {
			return
		}
		h.days = heatDays(answer.Series, answer.Messages)
		h.messages = query.Messages
		h.version++
	})
}

// heatGrader is how the days of the calendar are graded: from 0, a day with nothing, to 4, as
// dark as the busiest. By the quartiles of the days that have something, as a calendar of
// contributions does; under eight such days a quartile is one day or none, so two days that are
// close could be shades apart, and a few days are graded by their share of the busiest instead.
func heatGrader(values []uint64) func(uint64) uint8 {
	var some []uint64
	for _, v := range values {
		if v > 0 {
			some = append(some, v)
		}
	}
	if len(some) == 0 {
		return func(uint64) uint8 { return 0 }
	}
	slices.Sort(some)
	top := some[len(some)-1]
	if len(some) < 8 {
		return func(v uint64) uint8 {
			if v == 0 {
				return 0
			}
			// ceil(4v/top), in integers so no rounding tips a day into another shade.
			return uint8(min(4, max(1, (4*v+top-1)/top)))
		}
	}
	quartile := func(p int) uint64 { return some[min(len(some)-1, p*len(some)/4)] }
	a, b, c := quartile(1), quartile(2), quartile(3)
	return func(v uint64) uint8 {
		switch {
		case v == 0:
			return 0
		case v >= top:
			return 4
		case v <= a:
			return 1
		case v <= b:
			return 2
		case v <= c:
			return 3
		}
		return 4
	}
}

// heatCell is a day of the calendar: its date, the stretch of it in Unix milliseconds for the click
// that narrows the page to it, what it used and its shade.
type heatCell struct {
	date        time.Time
	key         string
	from, until int64
	day         heatDay
	level       uint8
}

// heatWeek is a column of the calendar: the days of a week from Monday, those after today left out.
type heatWeek struct {
	monday time.Time
	cells  []heatCell
}

// heatGrid lays the days out in the weeks the calendar shows, graded together.
func heatGrid(days map[string]heatDay, now time.Time, excludeCache bool) []heatWeek {
	location := now.Location()
	today := civilDate(now)
	start := heatStart(now)
	values := make([]uint64, 0, len(days))
	for date, day := range days {
		if at, err := time.Parse(time.DateOnly, date); err == nil && !at.Before(start) && !at.After(today) {
			values = append(values, day.value(excludeCache))
		}
	}
	grade := heatGrader(values)
	weeks := make([]heatWeek, 0, heatWeeks)
	for monday := start; !monday.After(today); monday = monday.AddDate(0, 0, 7) {
		week := heatWeek{monday: monday, cells: make([]heatCell, 0, 7)}
		for i := range 7 {
			date := monday.AddDate(0, 0, i)
			if date.After(today) {
				break
			}
			key := date.Format(time.DateOnly)
			day := days[key]
			week.cells = append(week.cells, heatCell{
				date: date, key: key, day: day, level: grade(day.value(excludeCache)),
				from: localDayStart(date, location).UnixMilli(), until: localDayStart(date.AddDate(0, 0, 1), location).UnixMilli(),
			})
		}
		weeks = append(weeks, week)
	}
	return weeks
}

// heatMonth is a month label of the calendar: the column it starts at and how many columns it
// spans, until the next label.
type heatMonth struct {
	month       time.Month
	first, span int
}

// minMonthSpan is the fewest columns a month label needs: a month's name does not fit in less.
const minMonthSpan = 3

// heatMonths are the labels over the calendar: a month is named over the first column that starts
// in it. A month cut short at the start or the end of the calendar has too few columns for its name
// and is left unnamed.
func heatMonths(weeks []heatWeek) []heatMonth {
	var months []heatMonth
	for i, week := range weeks {
		if i == 0 || week.monday.Month() != weeks[i-1].monday.Month() {
			months = append(months, heatMonth{month: week.monday.Month(), first: i})
		}
	}
	for i := range months {
		end := len(weeks)
		if i+1 < len(months) {
			end = months[i+1].first
		}
		months[i].span = end - months[i].first
	}
	return slices.DeleteFunc(months, func(m heatMonth) bool { return m.span < minMonthSpan })
}

// heatBusy says some day of the calendar has a request, which decides whether it is shown at all.
func heatBusy(days map[string]heatDay) bool {
	for _, day := range days {
		if day.calls > 0 {
			return true
		}
	}
	return false
}

// dayBar is the stretch of a civil date on the local calendar, as a bar of the chart holds it.
func dayBar(date time.Time, location *time.Location) slot {
	return slot{from: localDayStart(date, location).UnixMilli(), until: localDayStart(date.AddDate(0, 0, 1), location).UnixMilli()}
}

// heatFocused says the page is narrowed to the day of bar: a click on it narrows to just what it
// is narrowed to.
func (m *Model) heatFocused(bar slot) bool {
	focus, ok := m.focusFor(bar)
	current := m.usage.focus
	return ok && current != nil && *current == *focus
}

// pickHeatDay narrows the page to a day of the calendar, as a click on the bar of the chart does:
// the same click again takes the narrowing off. A day outside the shown period cannot be a stretch of
// it, so the page sums that day as a custom period.
func (m *Model) pickHeatDay(date time.Time) {
	bar := dayBar(date, m.now().Location())
	if m.heatFocused(bar) {
		m.setFocus(nil)
		return
	}
	if focus, ok := m.focusFor(bar); ok {
		m.setFocus(focus)
		return
	}
	m.setCustomWindow(date, date, 0, lastMinute)
}
