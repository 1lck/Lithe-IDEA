package aiwindow

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

func TestHeatTooltipUsesTheSingularTokenCount(t *testing.T) {
	var view heatView
	heat := heatModel{days: map[string]heatDay{
		"2026-11-23": {calls: 1, tokens: tokenSums{input: 1}},
		"2026-11-24": {calls: 1, tokens: tokenSums{input: 2}},
	}}
	view.build(&window{lang: i18n.English}, &heat, testNow, false)
	for _, want := range []string{"2026-11-23 · 1 token · 1 request", "2026-11-24 · 2 tokens · 1 request"} {
		if !slices.Contains(view.tips, want) {
			t.Errorf("missing heat tooltip %q", want)
		}
	}
}

// The days of the calendar are graded by the quartiles of the days that have something, and a few
// days by their share of the busiest.
func TestHeatGraderGradesByQuartilesOrByShareOfTheBusiest(t *testing.T) {
	empty := heatGrader([]uint64{0, 0, 0})
	if empty(0) != 0 || empty(5) != 0 {
		t.Fatal("with no busy day every day is shade 0")
	}

	// Three busy days: by their share of the busiest, never shade 0 for a day with something.
	few := heatGrader([]uint64{0, 10, 20, 40})
	for _, test := range []struct {
		value uint64
		want  uint8
	}{{0, 0}, {1, 1}, {10, 1}, {20, 2}, {30, 3}, {39, 4}, {40, 4}} {
		if got := few(test.value); got != test.want {
			t.Errorf("few busy days: grade(%d) = %d, want %d", test.value, got, test.want)
		}
	}

	// Eight busy days: the quartiles are 30, 50 and 70.
	var many []uint64
	for v := uint64(10); v <= 80; v += 10 {
		many = append(many, v)
	}
	grade := heatGrader(append(many, 0, 0, 0))
	for _, test := range []struct {
		value uint64
		want  uint8
	}{{0, 0}, {10, 1}, {30, 1}, {31, 2}, {50, 2}, {60, 3}, {70, 3}, {75, 4}, {80, 4}, {500, 4}} {
		if got := grade(test.value); got != test.want {
			t.Errorf("many busy days: grade(%d) = %d, want %d", test.value, got, test.want)
		}
	}
}

// The calendar is 53 whole weeks from Monday, the last of them cut at today; each day carries the
// stretch of its own local day, so a day with a clock change is 23 or 25 hours long.
func TestHeatGridIsFiftyThreeMondayFirstWeeksCutAtToday(t *testing.T) {
	saturday := testNow.AddDate(0, 0, -1)
	weeks := heatGrid(nil, saturday, false)
	if len(weeks) != heatWeeks {
		t.Fatalf("%d weeks, want %d", len(weeks), heatWeeks)
	}
	if got := weeks[0].monday.Format(time.DateOnly); got != "2025-11-24" {
		t.Fatalf("the calendar starts on %s, want the Monday 52 weeks before this week's", got)
	}
	for i, week := range weeks {
		if week.monday.Weekday() != time.Monday {
			t.Fatalf("week %d starts on a %v", i, week.monday.Weekday())
		}
		if i > 0 && !week.monday.Equal(weeks[i-1].monday.AddDate(0, 0, 7)) {
			t.Fatalf("week %d does not follow the one before", i)
		}
		want := 7
		if i == len(weeks)-1 {
			want = 6
		}
		if len(week.cells) != want {
			t.Fatalf("week %d has %d days, want %d", i, len(week.cells), want)
		}
	}
	last := weeks[len(weeks)-1].cells
	if got := last[len(last)-1].key; got != "2026-11-28" {
		t.Fatalf("the last day is %s, want today", got)
	}
	// A day is the stretch of its local day: from one local midnight to the next.
	day := weeks[10].cells[3]
	if day.until-day.from != int64(24*time.Hour/time.Millisecond) || day.from != localDayStart(day.date, saturday.Location()).UnixMilli() {
		t.Fatalf("day %s covers [%d, %d)", day.key, day.from, day.until)
	}
}

func TestHeatGridDaysOfAClockChangeAreWholeLocalDays(t *testing.T) {
	ny := newYork(t)
	now := time.Date(2026, 3, 12, 12, 0, 0, 0, ny)
	var spring heatCell
	for _, week := range heatGrid(nil, now, false) {
		for _, cell := range week.cells {
			if cell.key == "2026-03-08" {
				spring = cell
			}
		}
	}
	if got := time.Duration(spring.until-spring.from) * time.Millisecond; got != 23*time.Hour {
		t.Fatalf("the day the clock goes forward is %v long", got)
	}
}

// A day is shaded by the tokens the page counts: without the cache's, a day of cache reads is a
// light one.
func TestHeatGridShadesByTheTokensThePageCounts(t *testing.T) {
	days := map[string]heatDay{}
	add := func(date string, input, cacheRead uint64) {
		day := heatDay{calls: 1}
		day.tokens.input, day.tokens.cacheRead = input, cacheRead
		days[date] = day
	}
	add("2026-11-23", 100, 0)
	add("2026-11-24", 100, 900)
	add("2026-11-25", 400, 0)
	level := func(excludeCache bool) map[string]uint8 {
		levels := map[string]uint8{}
		for _, week := range heatGrid(days, testNow, excludeCache) {
			for _, cell := range week.cells {
				if cell.day.calls > 0 {
					levels[cell.key] = cell.level
				}
			}
		}
		return levels
	}
	with, without := level(false), level(true)
	if with["2026-11-24"] != 4 || with["2026-11-23"] >= with["2026-11-24"] {
		t.Fatalf("with the cache the busiest day is the one of cache reads: %v", with)
	}
	if without["2026-11-25"] != 4 || without["2026-11-24"] != without["2026-11-23"] {
		t.Fatalf("without the cache the days of the same input are alike and 25th is the busiest: %v", without)
	}
}

// A month is named over the first column that starts in it; one cut short at an end of the calendar
// has too few columns for its name and is left unnamed.
func TestHeatMonthsAreNamedOverTheirFirstColumn(t *testing.T) {
	weeks := heatGrid(nil, testNow, false)
	months := heatMonths(weeks)
	if len(months) == 0 {
		t.Fatal("no month is named")
	}
	for i, month := range months {
		if month.span < minMonthSpan {
			t.Fatalf("month %v spans %d columns", month.month, month.span)
		}
		if weeks[month.first].monday.Month() != month.month || (month.first > 0 && weeks[month.first-1].monday.Month() == month.month) {
			t.Fatalf("month %v is not named over the column it starts at (%d)", month.month, month.first)
		}
		if i > 0 && month.first < months[i-1].first+months[i-1].span {
			t.Fatalf("month %v overlaps the one before", month.month)
		}
	}
	// The calendar starts on 24 November, which has a single column before December's.
	if months[0].month != time.December || months[0].first != 1 {
		t.Fatalf("the first named month is %v at column %d, want December at 1", months[0].month, months[0].first)
	}
	if got := months[len(months)-1]; got.month != time.November || got.span != 4 {
		t.Fatalf("the last named month is %v over %d columns, want November over 4", got.month, got.span)
	}
}

// daysOfCalls sums the requests that keep holds by the local day they started on, as an independent
// count of what the calendar should read.
func daysOfCalls(rows []agents.CallRow, location *time.Location, keep func(agents.CallRow) bool) map[string]heatDay {
	days := map[string]heatDay{}
	for _, row := range rows {
		if !keep(row) {
			continue
		}
		date := time.UnixMilli(row.Call.StartedAtMs).In(location).Format(time.DateOnly)
		day := days[date]
		day.calls++
		if row.Cost != nil {
			day.cost += row.Cost.USD
			day.priced = true
		}
		day.tokens.add(tokenSums{
			input: value(row.Call.Tokens.Input), output: value(row.Call.Tokens.Output), cacheRead: value(row.Call.Tokens.CacheRead),
			cacheWrite: value(row.Call.Tokens.CacheWrite5m) + value(row.Call.Tokens.CacheWrite1h), reasoning: value(row.Call.Tokens.Reasoning),
		})
		days[date] = day
	}
	return days
}

// sameDays reports the first difference between the days the calendar read and the days counted
// from the requests: the requests and the tokens exactly, the cost to a millionth of a dollar.
func sameDays(t *testing.T, got, want map[string]heatDay) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("the calendar has %d days, want %d", len(got), len(want))
	}
	for date, w := range want {
		g, ok := got[date]
		if !ok || g.calls != w.calls || g.tokens != w.tokens || g.priced != w.priced || math.Abs(g.cost-w.cost) > 1e-6 {
			t.Fatalf("day %s = %+v, want %+v", date, g, w)
		}
	}
}

// The calendar is one read of the last year, over the days of a year of requests, and it is not read
// again when the period or the narrowing changes: it does not follow them.
func TestHeatReadsTheLastYearOnceAndSumsEachDay(t *testing.T) {
	source := newFakeSource()
	yearOfUsage(source)
	m, _ := startedModel(t, source, PageUsage)
	h := &m.usage.heat

	if len(source.heatQueries) != 1 {
		t.Fatalf("%d reads of the calendar, want one", len(source.heatQueries))
	}
	query := source.heatQueries[0]
	wantFrom := localDayStart(heatStart(testNow), testNow.Location()).UnixMilli()
	if query.GroupBy != "day" || query.SplitBy != "agent" || query.SinceMs != wantFrom || query.UntilMs != 0 ||
		!query.Detail || query.Overview == nil || query.UTCOffsetSeconds != 8*3600 ||
		len(query.Models)+len(query.Providers)+len(query.Agents) != 0 || query.Search != "" || query.Failed != nil {
		t.Fatalf("calendar query = %+v", query)
	}
	if !h.answered || h.err != "" {
		t.Fatalf("calendar answered %v, error %q", h.answered, h.err)
	}
	want := daysOfCalls(source.calls, testNow.Location(), func(row agents.CallRow) bool { return row.Call.StartedAtMs >= wantFrom })
	if len(h.days) < 100 {
		t.Fatalf("the calendar has %d days", len(h.days))
	}
	sameDays(t, h.days, want)

	// Another period, and a narrowing to a bar of the chart, read what the tabs show and not the year.
	m.setPeriod(period30d)
	settle(t, m)
	slots := m.usage.overview.slots
	m.toggleFocus(slots[len(slots)-1])
	settle(t, m)
	if len(source.heatQueries) != 1 {
		t.Fatalf("a period and a narrowing read the calendar %d times", len(source.heatQueries))
	}
}

// The days of other requests are never shown under a filter: a filter drops the calendar at once and
// reads it again over the requests the filter keeps.
func TestHeatFollowsTheFilterOfThePage(t *testing.T) {
	source := newFakeSource()
	yearOfUsage(source)
	m, _ := startedModel(t, source, PageUsage)
	h := &m.usage.heat
	all := len(h.days)

	m.setFilter(usageFilter{providers: []string{"second-provider"}})
	if h.answered || h.days != nil {
		t.Fatal("the days of the other requests stayed on screen under the filter")
	}
	settle(t, m)
	if len(source.heatQueries) != 2 {
		t.Fatalf("%d reads of the calendar after a filter, want 2", len(source.heatQueries))
	}
	if got := source.heatQueries[1].Providers; !reflect.DeepEqual(got, []string{"second-provider"}) {
		t.Fatalf("the filter reached the calendar's read as %v", got)
	}
	from := localDayStart(heatStart(testNow), testNow.Location()).UnixMilli()
	want := daysOfCalls(source.calls, testNow.Location(), func(row agents.CallRow) bool {
		return row.Call.StartedAtMs >= from && row.Call.Provider == "second-provider"
	})
	if len(h.days) == 0 || len(h.days) >= all {
		t.Fatalf("calendar under the filter has %d days (%d before)", len(h.days), all)
	}
	sameDays(t, h.days, want)

	// The same filter written with space around its search is the same filter, and reads nothing.
	m.setFilter(usageFilter{providers: []string{"second-provider"}, search: "  "})
	settle(t, m)
	if len(source.heatQueries) != 2 {
		t.Fatalf("a search of spaces read the calendar again: %d reads", len(source.heatQueries))
	}

	// Clearing the filter reads the whole year again.
	m.clearFilters()
	settle(t, m)
	if len(source.heatQueries) != 3 || len(h.days) != all {
		t.Fatalf("after clearing: %d reads, %d days (want %d)", len(source.heatQueries), len(h.days), all)
	}
}

// Records that were removed take the calendar with them, and an answer read before they went is
// dropped when it comes.
func TestHeatIsForgottenWithTheRecords(t *testing.T) {
	source := newFakeSource()
	yearOfUsage(source)
	m, _ := startedModel(t, source, PageUsage)
	h := &m.usage.heat
	version := h.version

	m.recordsForgotten()
	if h.answered || h.days != nil || h.version == version {
		t.Fatalf("forgotten records left the calendar: answered %v, %d days, version %d (was %d)", h.answered, len(h.days), h.version, version)
	}
	settle(t, m)
	if !h.answered || len(h.days) == 0 {
		t.Fatalf("the calendar was not read again: answered %v, %d days", h.answered, len(h.days))
	}
}

// A click on a day narrows the page to that day as a click on the bar of the chart does, and the same
// click again shows the whole period.
func TestHeatClickNarrowsToTheDayLikeABarOfTheChart(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	u := &m.usage

	// The latest day with requests, which the chart has a bar for.
	var bar slot
	for _, s := range u.overview.slots {
		if len(s.groups) > 0 {
			bar = s
		}
	}
	date := time.UnixMilli(bar.from).In(testNow.Location())
	date = civilDate(date)
	m.pickHeatDay(date)
	settle(t, m)
	want, ok := m.focusFor(bar)
	if !ok || u.focus == nil || *u.focus != *want {
		t.Fatalf("a click on the day focused %+v, the bar's focus is %+v", u.focus, want)
	}
	if !m.heatFocused(bar) {
		t.Fatal("the day the page is narrowed to is not the focused one")
	}
	// What the page reads is that day by the hour, as for the bar.
	reads := source.overviewReads()
	if last := reads[len(reads)-1]; last.SinceMs != want.from || last.UntilMs != want.until || last.GroupBy != "hour" {
		t.Fatalf("the narrowed read = %+v", last)
	}
	// The calendar itself is not read again for it.
	if len(source.heatQueries) != 1 {
		t.Fatalf("the calendar was read %d times", len(source.heatQueries))
	}

	m.pickHeatDay(date)
	settle(t, m)
	if u.focus != nil {
		t.Fatalf("a second click kept the focus %+v", u.focus)
	}
}

// A day outside the shown period cannot be a stretch of it, so the page sums that day as a custom
// period, whole.
func TestHeatClickOnADayOutsideThePeriodSumsThatDay(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	u := &m.usage

	// Nine days ago, a day of the plain set's last session and not of the 7-day period.
	day := civilDate(testNow.AddDate(0, 0, -9))
	m.pickHeatDay(day)
	settle(t, m)
	if u.period != periodCustom || !u.custom.from.Equal(day) || !u.custom.to.Equal(day) || u.focus != nil {
		t.Fatalf("period %v, custom %v..%v, focus %+v", u.period, u.custom.from, u.custom.to, u.focus)
	}
	from, until := m.bounds(testNow)
	if want := localDayStart(day, testNow.Location()).UnixMilli(); from != want || until != localDayStart(day.AddDate(0, 0, 1), testNow.Location()).UnixMilli() {
		t.Fatalf("the page sums [%d, %d)", from, until)
	}
	calls, _ := countCalls(from, until, anyCall)
	if calls == 0 || u.overview.calls != calls {
		t.Fatalf("the page counts %d requests, want %d", u.overview.calls, calls)
	}
}

// Each month has its own short name, in both languages, and a heading for each column of the table of
// groups is found.
func TestShortMonthsAndColumnHeadingsAreAllNamed(t *testing.T) {
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		w := &window{}
		w.lang = language
		seen := map[string]time.Month{}
		for month := time.January; month <= time.December; month++ {
			name := w.shortMonth(month)
			if name == "" || strings.HasPrefix(name, "desktop.") {
				t.Fatalf("%v has no short name in %v: %q", month, language, name)
			}
			if other, ok := seen[name]; ok {
				t.Fatalf("%v and %v are both named %q in %v", other, month, name, language)
			}
			seen[name] = month
		}
		headings := map[string]groupColumn{}
		for column := groupTokens; column <= groupShare; column++ {
			name := w.groupColumnName(column)
			if name == "" || strings.HasPrefix(name, "desktop.") {
				t.Fatalf("column %d has no heading in %v: %q", column, language, name)
			}
			if other, ok := headings[name]; ok {
				t.Fatalf("columns %d and %d are both headed %q in %v", other, column, name, language)
			}
			headings[name] = column
		}
	}
}
