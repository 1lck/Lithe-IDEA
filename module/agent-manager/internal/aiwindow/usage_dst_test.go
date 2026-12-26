package aiwindow

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"
	// The zone database goes into the test binary, so the tests of a place with daylight saving
	// run the same on a machine that has none.
	_ "time/tzdata"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// newYork is a place whose clock changes twice a year: the offset is -5 hours in winter and -4 in
// summer, so a read of days that counts them with one offset cuts some of them an hour off.
func newYork(t *testing.T) *time.Location {
	t.Helper()
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	return location
}

// dstRow is a request at at that put in input tokens.
func dstRow(key string, at time.Time, input uint64) agents.CallRow {
	return agents.CallRow{
		Agent: alphaKey, PluginID: testPlugin, AgentID: "alpha", Cwd: testHome + "/work/beacon",
		Call: agents.CallRecord{
			Key: key, SessionID: "dst", StartedAtMs: at.UnixMilli(), Model: "dst-model", Provider: "dst-provider",
			Tokens: agents.CallTokens{Input: tokens(input)},
		},
	}
}

// dstSource is a Core whose only requests are rows.
func dstSource(rows ...agents.CallRow) *fakeSource {
	source := newFakeSource()
	source.calls = rows
	return source
}

// inputByDate is the input tokens of each bar of the chart that holds a request, by month-day.
func inputByDate(slots []slot) map[string]uint64 {
	out := map[string]uint64{}
	for _, s := range slots {
		for _, group := range s.groups {
			if group.Tokens.Input > 0 {
				out[slotDate(s)] += group.Tokens.Input
			}
		}
	}
	return out
}

func wantDays(t *testing.T, slots []slot, want map[string]uint64) {
	t.Helper()
	if got := inputByDate(slots); !reflect.DeepEqual(got, want) {
		t.Fatalf("the chart holds %v, want %v", got, want)
	}
}

// springRows are requests around the night the clock of New York went forward, 8 March 2026: one
// just before the first midnight of the last seven days, on the day before it, and the others on
// both sides of the change and today.
func springRows(ny *time.Location) []agents.CallRow {
	return []agents.CallRow{
		dstRow("early", time.Date(2026, 2, 20, 12, 0, 0, 0, ny), 5),
		// 23:30 on 2 March is 04:30 UTC on the 3rd: it belongs to the 2nd, though the offset of the
		// following week would call it 00:30 on the 3rd.
		dstRow("eve", time.Date(2026, 3, 2, 23, 30, 0, 0, ny), 900),
		dstRow("first", time.Date(2026, 3, 3, 0, 30, 0, 0, ny), 100),
		dstRow("before", time.Date(2026, 3, 8, 1, 30, 0, 0, ny), 50),
		dstRow("after", time.Date(2026, 3, 8, 3, 30, 0, 0, ny), 70),
		dstRow("today", time.Date(2026, 3, 9, 0, 30, 0, 0, ny), 30),
	}
}

func springClock(ny *time.Location) *testClock {
	return &testClock{at: time.Date(2026, 3, 9, 12, 0, 0, 0, ny)}
}

func TestUsageChartIncludesTheDayWhoseMidnightWasSkipped(t *testing.T) {
	zone, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 6, 12, 0, 0, 0, zone)
	first := time.Date(2026, 8, 31, 0, 0, 0, 0, zone)
	startToday := time.Date(2026, 9, 6, 4, 0, 0, 0, time.UTC)
	source := dstSource(dstRow("before", first.Add(-time.Minute), 99), dstRow("first", first, 2), dstRow("today", now, 3))
	m := clockedModel(t, source, &testClock{at: now}, &usageCache{})
	o := m.usage.overview
	if len(o.slots) != 7 || slotDate(o.slots[0]) != "08-31" || slotDate(o.slots[6]) != "09-06" {
		t.Fatalf("seven-day chart should cover Aug 31 through Sep 6: %v", o.slots)
	}
	wantDays(t, o.slots, map[string]uint64{"08-31": 2, "09-06": 3})
	if o.calls != 2 || o.totals.input != 5 || chartInput(o.slots) != o.totals.input {
		t.Fatalf("chart input = %d, total input = %d, calls = %d", chartInput(o.slots), o.totals.input, o.calls)
	}
	query := source.statsQueries[0]
	if query.SinceMs != first.UnixMilli() || query.Overview.TodayMs != startToday.UnixMilli() {
		t.Fatalf("unexpected overview bounds: since=%d today=%d", query.SinceMs, query.Overview.TodayMs)
	}
	m.setCustomRange(now, now)
	tomorrow := time.Date(2026, 9, 7, 0, 0, 0, 0, zone)
	if from, until := m.bounds(tomorrow); from != startToday.UnixMilli() || until != tomorrow.UnixMilli() {
		t.Fatalf("custom day bounds = [%d,%d), want the 23-hour local day", from, until)
	}
}

func TestUsageTodayStartsAtTheFirstOfTwoMidnights(t *testing.T) {
	zone, err := time.LoadLocation("America/Havana")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, zone)
	want := time.Date(2026, 11, 1, 4, 0, 0, 0, time.UTC)
	if got := time.UnixMilli(since(periodToday, now)); !got.Equal(want) {
		t.Fatalf("start of the 25-hour day = %v, want %v", got, want)
	}
}

func TestUsageDaysOfAPeriodWithAClockChangeAreWholeLocalDays(t *testing.T) {
	ny := newYork(t)
	source := dstSource(springRows(ny)...)
	m := clockedModel(t, source, springClock(ny), &usageCache{})

	wantDays(t, m.usage.overview.slots, map[string]uint64{"03-03": 100, "03-08": 120, "03-09": 30})
	if len(source.overviewReads()) != 1 {
		t.Fatalf("overview queries: %d", len(source.overviewReads()))
	}
	calendar := source.overviewReads()[0].Overview
	want := agents.CalendarOffset{AtMs: time.Date(2026, 3, 8, 7, 0, 0, 0, time.UTC).UnixMilli(), Seconds: -4 * 3600}
	if calendar == nil || calendar.InitialOffset != -5*3600 || !reflect.DeepEqual(calendar.Offsets, []agents.CalendarOffset{want}) {
		t.Fatalf("spring calendar: %+v", calendar)
	}
}

func TestUsageDaysStayWholeWhenThePeriodGrowsAcrossAClockChange(t *testing.T) {
	ny := newYork(t)
	source := dstSource(springRows(ny)...)
	m := clockedModel(t, source, springClock(ny), &usageCache{})

	// A wider range includes the older requests on their local dates.
	m.setPeriod(period30d)
	settle(t, m)
	want := map[string]uint64{"02-20": 5, "03-02": 900, "03-03": 100, "03-08": 120, "03-09": 30}
	wantDays(t, m.usage.overview.slots, want)
	// The chart is what a read with nothing kept gives.
	fresh := freshDays(t, source, springClock(ny), period30d)
	if got, want := inputByDate(m.usage.overview.slots), inputByDate(fresh); !reflect.DeepEqual(got, want) {
		t.Fatalf("the grown chart %v is not the fresh one %v", got, want)
	}
}

func TestUsageDaysStayWholeWhenThePeriodShrinksAcrossAClockChange(t *testing.T) {
	ny := newYork(t)
	source := dstSource(springRows(ny)...)
	clock := springClock(ny)
	m := clockedModel(t, source, clock, &usageCache{})
	m.setPeriod(period30d)
	settle(t, m)

	// After shrinking to seven days, the first day starts at its own midnight:
	// the request at 23:30 on the 2nd is not in them. The seven days answered a minute ago would be
	// shown as they were, so the clock moves past that.
	clock.advance(2 * usageFreshFor)
	m.setPeriod(period7d)
	settle(t, m)
	wantDays(t, m.usage.overview.slots, map[string]uint64{"03-03": 100, "03-08": 120, "03-09": 30})
	fresh := freshDays(t, source, springClock(ny), period7d)
	if got, want := inputByDate(m.usage.overview.slots), inputByDate(fresh); !reflect.DeepEqual(got, want) {
		t.Fatalf("the shrunk chart %v is not the fresh one %v", got, want)
	}
}

func TestUsageCustomSummerRangeSeenInWinterKeepsItsFirstMinutes(t *testing.T) {
	ny := newYork(t)
	source := dstSource(
		dstRow("before", time.Date(2026, 6, 30, 23, 30, 0, 0, ny), 7),
		// The first half hour of 1 July is 04:30 UTC. With the winter offset of the clock now, Core
		// would call it 23:30 on 30 June and the chart would miss it.
		dstRow("first", time.Date(2026, 7, 1, 0, 30, 0, 0, ny), 100),
		dstRow("middle", time.Date(2026, 7, 2, 12, 0, 0, 0, ny), 200),
		dstRow("last", time.Date(2026, 7, 3, 23, 30, 0, 0, ny), 300),
		dstRow("after", time.Date(2026, 7, 4, 0, 30, 0, 0, ny), 9),
	)
	clock := &testClock{at: time.Date(2026, 12, 1, 12, 0, 0, 0, ny)}
	m := clockedModel(t, source, clock, &usageCache{})

	m.setCustomRange(time.Date(2026, 7, 1, 0, 0, 0, 0, ny), time.Date(2026, 7, 3, 0, 0, 0, 0, ny))
	settle(t, m)
	wantDays(t, m.usage.overview.slots, map[string]uint64{"07-01": 100, "07-02": 200, "07-03": 300})
	if o := m.usage.overview; o.calls != 3 || o.totals.input != 600 {
		t.Fatalf("the total is %d requests and %d input, want 3 and 600", o.calls, o.totals.input)
	}
}

func TestUsageCustomRangeAcrossAClockChangeCountsEveryRequestOnItsOwnDate(t *testing.T) {
	ny := newYork(t)
	utc := func(month time.Month, day, hour, minute int) time.Time {
		return time.Date(2026, month, day, hour, minute, 0, 0, time.UTC)
	}
	source := dstSource(
		dstRow("outside before", time.Date(2026, 10, 29, 23, 30, 0, 0, ny), 1),
		dstRow("friday", time.Date(2026, 10, 30, 12, 0, 0, 0, ny), 10),
		// The clock of 1 November goes from 01:59 back to 01:00 at 2 o'clock: the day has 25 hours,
		// 01:30 comes twice, and its last hour, 23:00, is 04:00 UTC on the 2nd.
		dstRow("night", utc(time.November, 1, 4, 30), 20),
		dstRow("first one", utc(time.November, 1, 5, 30), 30),
		dstRow("second one", utc(time.November, 1, 6, 30), 40),
		dstRow("last hour", utc(time.November, 2, 4, 30), 50),
		dstRow("monday", utc(time.November, 2, 5, 30), 60),
		dstRow("monday night", time.Date(2026, 11, 2, 23, 30, 0, 0, ny), 70),
		dstRow("outside after", time.Date(2026, 11, 3, 0, 30, 0, 0, ny), 2),
	)
	clock := &testClock{at: time.Date(2026, 12, 1, 12, 0, 0, 0, ny)}
	m := clockedModel(t, source, clock, &usageCache{})

	m.setCustomRange(time.Date(2026, 10, 30, 0, 0, 0, 0, ny), time.Date(2026, 11, 2, 0, 0, 0, 0, ny))
	settle(t, m)
	// 1 November is the 25-hour day: the hour that Core's summer offset counts for the 2nd is its.
	wantDays(t, m.usage.overview.slots, map[string]uint64{"10-30": 10, "11-01": 140, "11-02": 130})
	if o := m.usage.overview; o.calls != 7 || o.totals.input != 280 {
		t.Fatalf("the total is %d requests and %d input, want 7 and 280", o.calls, o.totals.input)
	}
	data, err := os.ReadFile(contractfixture.CoreFixture("ai/agent-usage-overview-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct{ Query agents.StatsQuery }
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	// The shared fixture pins the calendar; the Overview also asks the same snapshot for the models'
	// speeds and, with no filter of requests, the messages, which the fixture leaves out.
	got := source.overviewReads()[len(source.overviewReads())-1]
	calendar := *got.Overview
	if !calendar.Speeds || !got.Messages {
		t.Fatalf("the overview did not ask for the speeds and the messages: %+v, messages %v", calendar, got.Messages)
	}
	calendar.Speeds = false
	got.Overview, got.Messages = &calendar, false
	if !reflect.DeepEqual(got, fixture.Query) {
		t.Fatalf("overview request = %+v, want shared fixture %+v", got, fixture.Query)
	}

}

func TestUsageHourlySummerRangeSeenInWinterIsLabelledWithTheClockItHad(t *testing.T) {
	ny := newYork(t)
	source := dstSource(
		dstRow("first", time.Date(2026, 7, 1, 0, 30, 0, 0, ny), 100),
		dstRow("last", time.Date(2026, 7, 2, 23, 30, 0, 0, ny), 40),
	)
	clock := &testClock{at: time.Date(2026, 12, 1, 12, 0, 0, 0, ny)}
	m := clockedModel(t, source, clock, &usageCache{})

	read := len(source.statsQueries)
	m.setCustomRange(time.Date(2026, 7, 1, 0, 0, 0, 0, ny), time.Date(2026, 7, 2, 0, 0, 0, 0, ny))
	settle(t, m)
	slots := m.usage.overview.slots
	if len(slots) != 48 {
		t.Fatalf("%d bars for two days of hours", len(slots))
	}
	// The first bar is midnight of 1 July on the wall clock of that day, not 23:00 on the 30th of
	// the winter clock.
	if first, last := slots[0].x, slots[47].x; first != dayNumber(2026, time.July, 1)*24 || last != dayNumber(2026, time.July, 2)*24+23 {
		t.Fatalf("the bars begin at hour %v and end at %v, want %v and %v", first, last, dayNumber(2026, time.July, 1)*24, dayNumber(2026, time.July, 2)*24+23)
	}
	if got := slots[0].groups; len(got) != 1 {
		t.Fatalf("the first bar holds %d groups", len(got))
	}
	for _, group := range slots[0].groups {
		if group.Tokens.Input != 100 {
			t.Fatalf("the first bar holds %d input, want 100", group.Tokens.Input)
		}
	}
	for _, group := range slots[47].groups {
		if group.Tokens.Input != 40 {
			t.Fatalf("the last bar holds %d input, want 40", group.Tokens.Input)
		}
	}
	for _, query := range source.statsQueries[read:] {
		if query.UTCOffsetSeconds != -4*3600 {
			t.Fatalf("a read of %s used offset %d, want the summer one", query.GroupBy, query.UTCOffsetSeconds)
		}
	}
}
