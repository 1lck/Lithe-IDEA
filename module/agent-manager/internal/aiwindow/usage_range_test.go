package aiwindow

import (
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// wallInstant is the instant the clock of a zone shows a minute of a civil date, over the zones'
// whole days, the days a clock change skips and repeats, and a time that is on neither.
func TestUsageWallInstantIsTheFirstTimeTheClockShowsTheMinute(t *testing.T) {
	ny := newYork(t)
	utc8 := time.FixedZone("UTC+8", 8*3600)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	for name, test := range map[string]struct {
		date     time.Time
		minutes  int
		location *time.Location
		want     time.Time
	}{
		"a morning time in summer time":             {day(2026, 7, 1), 9*60 + 30, ny, time.Date(2026, 7, 1, 13, 30, 0, 0, time.UTC)},
		"a late time in a fixed offset":             {day(2026, 11, 27), 18*60 + 45, utc8, time.Date(2026, 11, 27, 10, 45, 0, 0, time.UTC)},
		"midnight":                                  {day(2026, 11, 27), 0, utc8, time.Date(2026, 11, 26, 16, 0, 0, 0, time.UTC)},
		"the end of a day is the next midnight":     {day(2026, 11, 27), minutesPerDay, utc8, time.Date(2026, 11, 27, 16, 0, 0, 0, time.UTC)},
		"a time the clock skips is the jump":        {day(2026, 3, 8), 2*60 + 30, ny, time.Date(2026, 3, 8, 7, 0, 0, 0, time.UTC)},
		"a time the clock shows twice is the first": {day(2026, 11, 1), 1*60 + 30, ny, time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)},
		"a time after the jump":                     {day(2026, 3, 8), 4 * 60, ny, time.Date(2026, 3, 8, 8, 0, 0, 0, time.UTC)},
	} {
		if got := wallInstant(test.date, test.minutes, test.location); !got.Equal(test.want) {
			t.Errorf("%s: wallInstant = %v, want %v", name, got.UTC(), test.want)
		}
	}
}

// clockModel is a started model over the synthetic data with its clock at now.
func clockModel(t *testing.T, source *fakeSource, now time.Time) *Model {
	t.Helper()
	return clockedModel(t, source, &testClock{at: now}, &usageCache{})
}

// A custom range reaches from its first minute to the end of its last: the days it names and the
// minutes of the day the user picked, on the clock of the zone.
func TestUsageCustomRangeFollowsTheTimesOfTheDay(t *testing.T) {
	m := clockModel(t, newFakeSource(), testNow)
	m.setCustomWindow(novDay(27), novDay(28), 9*60+30, 18*60+45)
	settle(t, m)
	from, until := m.bounds(testNow)
	if want := time.Date(2026, 11, 27, 9, 30, 0, 0, testNow.Location()).UnixMilli(); from != want {
		t.Fatalf("from = %d, want %d", from, want)
	}
	// The minute 18:45 is included: the range ends where the next minute starts.
	if want := time.Date(2026, 11, 28, 18, 46, 0, 0, testNow.Location()).UnixMilli(); until != want {
		t.Fatalf("until = %d, want %d", until, want)
	}
	source := m.opts.Source.(*fakeSource)
	query := source.overviewReads()[len(source.overviewReads())-1]
	if query.SinceMs != from || query.UntilMs != until || !query.Detail || query.Overview == nil {
		t.Fatalf("overview query = %+v, want the range [%d, %d)", query, from, until)
	}
	// 33 hours: a bar for each hour.
	if !m.usage.overview.hourly {
		t.Fatalf("a range of 33 hours has bars of days")
	}

	// Whole days, the defaults of the times, still end at the end of their last day.
	m.setCustomWindow(novDay(24), novDay(26), 0, lastMinute)
	settle(t, m)
	from, until = m.bounds(testNow)
	if from != novDay(24).UnixMilli() || until != novDay(27).UnixMilli() {
		t.Fatalf("whole days = [%d, %d), want [%d, %d)", from, until, novDay(24).UnixMilli(), novDay(27).UnixMilli())
	}
	if m.usage.overview.hourly {
		t.Fatalf("a range of three days has bars of hours")
	}
}

// A range that crosses midnight counts the requests of both days, to the minute.
func TestUsageCustomRangeAcrossMidnightCountsRequestsToTheMinute(t *testing.T) {
	zone := testNow.Location()
	at := func(day, hour, minute, second int) time.Time {
		return time.Date(2026, 11, day, hour, minute, second, 0, zone)
	}
	source := dstSource(
		dstRow("before", at(27, 21, 59, 59), 1),
		dstRow("first", at(27, 22, 0, 0), 2),
		dstRow("late", at(27, 23, 30, 0), 4),
		dstRow("after-midnight", at(28, 0, 30, 0), 8),
		dstRow("last-minute", at(28, 2, 0, 59), 16),
		dstRow("past", at(28, 2, 1, 0), 32),
	)
	m := clockModel(t, source, testNow)
	m.setCustomWindow(novDay(27), novDay(28), 22*60, 2*60)
	settle(t, m)
	o := m.usage.overview
	if o.calls != 4 || o.totals.input != 2+4+8+16 {
		t.Fatalf("range 22:00 to 02:00 sums %d requests, %d input; want 4 and 30", o.calls, o.totals.input)
	}
	if !o.hourly || len(o.slots) != 5 {
		t.Fatalf("hourly %v with %d bars, want the five hours 22 to 02", o.hourly, len(o.slots))
	}
	// The range is the same on the Requests tab.
	m.showUsageTab(usageRequests)
	settle(t, m)
	if r := m.usage.requests; r.list.Total != 4 || r.calls != 4 {
		t.Fatalf("requests = %d listed, %d summed", r.list.Total, r.calls)
	}
}

// The times are kept in order and cannot reach past the clock: the minutes of one day that run
// backwards are turned around, days turned around keep their minutes, and a start the clock has not
// reached is now.
func TestUsageCustomRangeNormalizesItsTimes(t *testing.T) {
	m := clockModel(t, newFakeSource(), testNow)
	u := &m.usage

	m.setCustomWindow(novDay(26), novDay(26), 18*60, 9*60)
	if u.custom.fromMin != 9*60 || u.custom.toMin != 18*60 {
		t.Fatalf("one day, backwards: %d..%d", u.custom.fromMin, u.custom.toMin)
	}
	m.setCustomWindow(novDay(27), novDay(24), 9*60, 18*60)
	if !u.custom.from.Equal(civilDate(novDay(24))) || !u.custom.to.Equal(civilDate(novDay(27))) || u.custom.fromMin != 9*60 || u.custom.toMin != 18*60 {
		t.Fatalf("days backwards: %v %d .. %v %d", u.custom.from, u.custom.fromMin, u.custom.to, u.custom.toMin)
	}
	// Today at 23:00 is after the clock's 15:00.
	m.setCustomWindow(novDay(29), novDay(29), 23*60, lastMinute)
	if u.custom.fromMin != 15*60 {
		t.Fatalf("a start after now = minute %d, want 900", u.custom.fromMin)
	}
	m.setCustomWindow(novDay(20), novDay(25), -5, 5000)
	if u.custom.fromMin != 0 || u.custom.toMin != lastMinute {
		t.Fatalf("minutes outside the day = %d..%d", u.custom.fromMin, u.custom.toMin)
	}

	// Setting the days keeps the times; setting the times keeps the days.
	m.setCustomWindow(novDay(20), novDay(25), 7*60, 20*60)
	m.setCustomRange(novDay(21), novDay(23))
	if u.custom.fromMin != 7*60 || u.custom.toMin != 20*60 {
		t.Fatalf("days set, times = %d..%d", u.custom.fromMin, u.custom.toMin)
	}
	m.setCustomTimes(8*60, 9*60)
	if !u.custom.from.Equal(civilDate(novDay(21))) || !u.custom.to.Equal(civilDate(novDay(23))) || u.custom.fromMin != 8*60 || u.custom.toMin != 9*60 {
		t.Fatalf("times set: %+v", u.custom)
	}
}

// Choosing the custom period again after another keeps the minutes of the day the user left it with.
func TestUsageCustomPeriodKeepsItsTimesWhenItIsChosenAgain(t *testing.T) {
	m := clockModel(t, newFakeSource(), testNow)
	m.usage.custom.fromMin, m.usage.custom.toMin = 6*60, 20*60
	m.setPeriod(periodCustom)
	if u := m.usage; u.custom.fromMin != 6*60 || u.custom.toMin != 20*60 || !u.custom.from.Equal(defaultRange(testNow).from) {
		t.Fatalf("custom = %+v", u.custom)
	}
}

// The last hours reach back from now by as many hours as chosen, between one and a month, and
// are never kept by the cache.
func TestUsageLastHoursReachBackFromNow(t *testing.T) {
	cache := &usageCache{}
	source := newFakeSource()
	m := clockedModel(t, source, &testClock{at: testNow}, cache)
	m.setHours(6)
	settle(t, m)
	from, until := m.bounds(testNow)
	if want := testNow.Add(-6 * time.Hour).UnixMilli(); from != want || until != 0 {
		t.Fatalf("last 6 hours = [%d, %d), want [%d, 0)", from, until, want)
	}
	query := source.overviewReads()[len(source.overviewReads())-1]
	if query.SinceMs != from || query.UntilMs != 0 || query.GroupBy != "hour" {
		t.Fatalf("overview query = %+v", query)
	}
	// 09:00 to 15:00, the hour of now included.
	if o := m.usage.overview; !o.hourly || len(o.slots) != 7 {
		t.Fatalf("hourly %v with %d bars, want 7", o.hourly, len(o.slots))
	}
	if _, ok := cache.overview.get(periodHours, testNow); ok {
		t.Fatal("the cache kept the last hours")
	}

	for hours, want := range map[int]int{-3: minHours, 0: minHours, 1: 1, 720: 720, 721: maxHours, 99999: maxHours} {
		m.setHours(hours)
		if m.usage.hours != want || m.usage.period != periodHours {
			t.Errorf("setHours(%d) = %d over %v, want %d", hours, m.usage.hours, m.usage.period, want)
		}
	}
}

// A stretch of up to two days and an hour has a bar for each hour, a longer one a bar for each day.
func TestUsageLastHoursChooseTheirBars(t *testing.T) {
	m := clockModel(t, newFakeSource(), testNow)
	for hours, hourly := range map[int]bool{1: true, 24: true, 49: true, 50: false, 720: false} {
		m.setHours(hours)
		settle(t, m)
		if got := m.usage.overview.hourly; got != hourly {
			t.Errorf("last %d hours: hourly = %v, want %v", hours, got, hourly)
		}
	}
}

// The hours are counted as elapsed time, not as the clock: across the hour a clock change skips,
// 30 hours are 30 hours.
func TestUsageLastHoursAreElapsedTimeAcrossAClockChange(t *testing.T) {
	ny := newYork(t)
	now := time.Date(2026, 3, 8, 12, 0, 0, 0, ny)
	m := clockModel(t, newFakeSource(), now)
	m.setHours(30)
	settle(t, m)
	if from, _ := m.bounds(now); from != now.Add(-30*time.Hour).UnixMilli() {
		t.Fatalf("from = %v, want %v", time.UnixMilli(from).In(ny), now.Add(-30*time.Hour))
	}
}

// A click on a bar narrows the page to the bar's stretch and a second click takes it off.
func TestUsageFocusNarrowsToABarAndCancels(t *testing.T) {
	source := newFakeSource()
	m := clockModel(t, source, testNow)
	m.setPeriod(period30d)
	settle(t, m)
	days := m.usage.overview.slots
	day := days[len(days)-3]
	if day.until-day.from != 24*hourMillis {
		t.Fatalf("a day's bar spans %d ms", day.until-day.from)
	}
	m.toggleFocus(day)
	settle(t, m)
	u := &m.usage
	if u.focus == nil || u.focus.from != day.from || u.focus.until != day.until {
		t.Fatalf("focus = %+v, want [%d, %d)", u.focus, day.from, day.until)
	}
	query := source.overviewReads()[len(source.overviewReads())-1]
	if query.SinceMs != day.from || query.UntilMs != day.until || query.GroupBy != "hour" {
		t.Fatalf("overview query = %+v, want the day by hour", query)
	}
	if o := u.overview; !o.hourly || len(o.slots) != 24 {
		t.Fatalf("a focused day has %d bars (hourly %v)", len(o.slots), o.hourly)
	}
	// The Requests tab keeps the same stretch.
	m.showUsageTab(usageRequests)
	settle(t, m)
	calls := source.callsQueries[len(source.callsQueries)-1]
	if calls.SinceMs != day.from || calls.UntilMs != day.until {
		t.Fatalf("calls query = %+v, want the day", calls)
	}
	m.toggleFocus(u.requests.slots[0])
	settle(t, m)
	if u.focus != nil {
		t.Fatalf("a second click kept the focus %+v", u.focus)
	}
	calls = source.callsQueries[len(source.callsQueries)-1]
	if calls.SinceMs != since(period30d, testNow) || calls.UntilMs != 0 {
		t.Fatalf("calls query after cancelling = %+v, want the period", calls)
	}
}

// A bar that reaches to now, or past the period, keeps reaching to now; a week's bar is cut to the
// period.
func TestUsageFocusOnTheCurrentDayReachesNow(t *testing.T) {
	m := clockModel(t, newFakeSource(), testNow)
	m.setPeriod(period7d)
	settle(t, m)
	slots := m.usage.overview.slots
	m.toggleFocus(slots[len(slots)-1])
	if f := m.usage.focus; f == nil || f.until != 0 || f.from != slots[len(slots)-1].from {
		t.Fatalf("focus on today = %+v", f)
	}
	m.setFocus(nil)

	m.setPeriod(periodAll)
	settle(t, m)
	m.toggleFocus(slot{from: 0, until: m.usage.overview.slots[0].until})
	if f := m.usage.focus; f == nil || f.from != 0 || f.until == 0 {
		t.Fatalf("focus on the first bar of all time = %+v", f)
	}
}

// A change of period drops the focus, and a focus never reaches the cache.
func TestUsageFocusDoesNotOutliveThePeriodOrReachTheCache(t *testing.T) {
	cache := &usageCache{}
	m := clockedModel(t, newFakeSource(), &testClock{at: testNow}, cache)
	m.setPeriod(period30d)
	settle(t, m)
	days := m.usage.overview.slots
	kept, _ := cache.overview.get(period30d, testNow)
	m.toggleFocus(days[len(days)-2])
	settle(t, m)
	if after, _ := cache.overview.get(period30d, testNow); len(after.content.slots) != len(kept.content.slots) || after.content.hourly {
		t.Fatalf("the cache holds the focused answer: %d bars, hourly %v", len(after.content.slots), after.content.hourly)
	}
	m.setPeriod(period7d)
	if m.usage.focus != nil {
		t.Fatal("a period kept the focus of another")
	}
}

// Every bar of the chart knows its own stretch, which is what a click narrows the page to.
func TestUsageBarsKnowTheirStretch(t *testing.T) {
	m := clockModel(t, newFakeSource(), testNow)
	m.setPeriod(period7d)
	settle(t, m)
	slots := m.usage.overview.slots
	for i, s := range slots {
		if s.until <= s.from || (i > 0 && s.from != slots[i-1].until) {
			t.Fatalf("bar %d spans [%d, %d) after [%d, %d)", i, s.from, s.until, slots[max(i-1, 0)].from, slots[max(i-1, 0)].until)
		}
	}
	m.setPeriod(periodToday)
	settle(t, m)
	for _, s := range m.usage.overview.slots {
		if s.until-s.from != hourMillis {
			t.Fatalf("an hour's bar spans %d ms", s.until-s.from)
		}
	}
}

// Stepping the hours InputNumber with the keyboard updates the model's hours range.
func TestUsageHoursInputNumberKeyboardStepUpdatesRange(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageUsage)
	w.model.setHours(6)
	settle(t, w.model)
	paint(t, driver)

	clickNamed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.usage.hoursBack"))
	if err := driver.Key(gfx.KeyUp, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	settle(t, w.model)
	paint(t, driver)

	if w.model.usage.hours != 7 {
		t.Fatalf("hours after KeyUp = %d, want 7", w.model.usage.hours)
	}
}
