package aiwindow

import (
	"context"
	"reflect"
	"testing"
	"time"
	// The zone database goes into the test binary, so the tests of a place with daylight saving
	// run the same on a machine that has none.
	_ "time/tzdata"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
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

// piece is one read of days, as the source saw it.
type piece struct {
	since, until int64
	offset       int
}

// piecesOf are the reads by day among the queries the source answered after the first n.
func piecesOf(source *fakeSource, after int) []piece {
	var out []piece
	for _, query := range dayQueries(source, after) {
		out = append(out, piece{query.SinceMs, query.UntilMs, query.UTCOffsetSeconds})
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

func TestUsageDaysOfAPeriodWithAClockChangeAreWholeLocalDays(t *testing.T) {
	ny := newYork(t)
	source := dstSource(springRows(ny)...)
	m := clockedModel(t, source, springClock(ny), &usageCache{})

	wantDays(t, m.usage.overview.slots, map[string]uint64{"03-03": 100, "03-08": 120, "03-09": 30})
	// The seven days begin at midnight of the 3rd, in winter time, and today begins an hour after
	// 23 hours of the 8th in summer time: each is read with its own offset.
	est, edt := -5*3600, -4*3600
	want := []piece{
		{time.Date(2026, 3, 3, 0, 0, 0, 0, ny).UnixMilli(), time.Date(2026, 3, 9, 0, 0, 0, 0, ny).UnixMilli(), est},
		{time.Date(2026, 3, 9, 0, 0, 0, 0, ny).UnixMilli(), 0, edt},
	}
	if got := piecesOf(source, 0); !reflect.DeepEqual(got, want) {
		t.Fatalf("the days were read in %+v, want %+v", got, want)
	}
}

func TestUsageDaysStayWholeWhenThePeriodGrowsAcrossAClockChange(t *testing.T) {
	ny := newYork(t)
	source := dstSource(springRows(ny)...)
	m := clockedModel(t, source, springClock(ny), &usageCache{})

	// Seven days to thirty: the days before the 3rd are read, the kept ones are not.
	read := len(source.statsQueries)
	m.setPeriod(period30d)
	settle(t, m)
	want := map[string]uint64{"02-20": 5, "03-02": 900, "03-03": 100, "03-08": 120, "03-09": 30}
	wantDays(t, m.usage.overview.slots, want)
	est, edt := -5*3600, -4*3600
	pieces := []piece{
		{time.Date(2026, 3, 9, 0, 0, 0, 0, ny).UnixMilli(), 0, edt},
		{time.Date(2026, 2, 8, 0, 0, 0, 0, ny).UnixMilli(), time.Date(2026, 3, 3, 0, 0, 0, 0, ny).UnixMilli(), est},
	}
	if got := piecesOf(source, read); !reflect.DeepEqual(got, pieces) {
		t.Fatalf("the days were read in %+v, want %+v", got, pieces)
	}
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

	// Thirty days to seven reads today only, and the kept days of the 3rd count what is the 3rd's:
	// the request at 23:30 on the 2nd is not in them. The seven days answered a minute ago would be
	// shown as they were, so the clock moves past that.
	clock.advance(2 * usageFreshFor)
	read := len(source.statsQueries)
	m.setPeriod(period7d)
	settle(t, m)
	wantDays(t, m.usage.overview.slots, map[string]uint64{"03-03": 100, "03-08": 120, "03-09": 30})
	if got, want := piecesOf(source, read), []piece{{time.Date(2026, 3, 9, 0, 0, 0, 0, ny).UnixMilli(), 0, -4 * 3600}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the days were read in %+v, want %+v", got, want)
	}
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

	read := len(source.statsQueries)
	m.setCustomRange(time.Date(2026, 7, 1, 0, 0, 0, 0, ny), time.Date(2026, 7, 3, 0, 0, 0, 0, ny))
	settle(t, m)
	wantDays(t, m.usage.overview.slots, map[string]uint64{"07-01": 100, "07-02": 200, "07-03": 300})
	if o := m.usage.overview; o.calls != 3 || o.totals.input != 600 {
		t.Fatalf("the total is %d requests and %d input, want 3 and 600", o.calls, o.totals.input)
	}
	want := []piece{{time.Date(2026, 7, 1, 0, 0, 0, 0, ny).UnixMilli(), time.Date(2026, 7, 4, 0, 0, 0, 0, ny).UnixMilli(), -4 * 3600}}
	if got := piecesOf(source, read); !reflect.DeepEqual(got, want) {
		t.Fatalf("the days were read in %+v, want %+v", got, want)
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

	read := len(source.statsQueries)
	m.setCustomRange(time.Date(2026, 10, 30, 0, 0, 0, 0, ny), time.Date(2026, 11, 2, 0, 0, 0, 0, ny))
	settle(t, m)
	// 1 November is the 25-hour day: the hour that Core's summer offset counts for the 2nd is its.
	wantDays(t, m.usage.overview.slots, map[string]uint64{"10-30": 10, "11-01": 140, "11-02": 130})
	if o := m.usage.overview; o.calls != 7 || o.totals.input != 280 {
		t.Fatalf("the total is %d requests and %d input, want 7 and 280", o.calls, o.totals.input)
	}
	want := []piece{
		{time.Date(2026, 10, 30, 0, 0, 0, 0, ny).UnixMilli(), time.Date(2026, 11, 2, 0, 0, 0, 0, ny).UnixMilli(), -4 * 3600},
		{time.Date(2026, 11, 2, 0, 0, 0, 0, ny).UnixMilli(), time.Date(2026, 11, 3, 0, 0, 0, 0, ny).UnixMilli(), -5 * 3600},
	}
	if got := piecesOf(source, read); !reflect.DeepEqual(got, want) {
		t.Fatalf("the days were read in %+v, want %+v", got, want)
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

func TestDaySegmentsChangeWhereTheClockChanges(t *testing.T) {
	ny := newYork(t)
	at := func(month time.Month, day int) int64 { return time.Date(2026, month, day, 0, 0, 0, 0, ny).UnixMilli() }
	est, edt := -5*3600, -4*3600

	t.Run("forward", func(t *testing.T) {
		now := time.Date(2026, 3, 9, 12, 0, 0, 0, ny)
		// The 23-hour day, 8 March, is the last of the winter piece.
		want := []daySegment{
			{since: at(3, 3), until: at(3, 9), offset: est, first: "2026-03-03", last: "2026-03-08"},
			{since: at(3, 9), until: 0, offset: edt, first: "2026-03-09", last: "2026-03-09"},
		}
		if got := daySegments(at(3, 3), 0, now); !reflect.DeepEqual(got, want) {
			t.Fatalf("pieces %+v, want %+v", got, want)
		}
	})
	t.Run("back", func(t *testing.T) {
		now := time.Date(2026, 12, 1, 12, 0, 0, 0, ny)
		// The 25-hour day, 1 November, is the last of the summer piece.
		want := []daySegment{
			{since: at(10, 30), until: at(11, 2), offset: edt, first: "2026-10-30", last: "2026-11-01"},
			{since: at(11, 2), until: at(11, 4), offset: est, first: "2026-11-02", last: "2026-11-03"},
		}
		if got := daySegments(at(10, 30), at(11, 4), now); !reflect.DeepEqual(got, want) {
			t.Fatalf("pieces %+v, want %+v", got, want)
		}
	})
	t.Run("no change", func(t *testing.T) {
		now := time.Date(2026, 1, 20, 12, 0, 0, 0, ny)
		want := []daySegment{{since: at(1, 10), until: 0, offset: est, first: "2026-01-10", last: "2026-01-20"}}
		if got := daySegments(at(1, 10), 0, now); !reflect.DeepEqual(got, want) {
			t.Fatalf("pieces %+v, want %+v", got, want)
		}
	})
	t.Run("a range that reaches past now ends today", func(t *testing.T) {
		now := time.Date(2026, 1, 20, 12, 0, 0, 0, ny)
		got := daySegments(at(1, 18), at(2, 1), now)
		if len(got) != 1 || got[0].last != "2026-01-20" || got[0].until != at(2, 1) {
			t.Fatalf("pieces %+v", got)
		}
	})
}

func TestFoldDaysPutsAnOverflowingHourOnTheLastDayOfThePiece(t *testing.T) {
	day := func(date string, calls, input uint64, split string) agents.Summary {
		row := agents.Summary{Key: agents.GroupKey{Kind: "day", Date: date}, Calls: calls, Tokens: agents.Tokens{Input: input}}
		row.Cost = &agents.CostTotal{Basis: "api", USD: float64(input)}
		rate := 0.5
		row.CacheHitRate = &rate
		if split != "" {
			row.Split = &agents.GroupKey{Kind: "model", Model: split}
		}
		return row
	}
	segment := daySegment{first: "2026-10-30", last: "2026-11-01"}
	rows := []agents.Summary{
		day("2026-10-29", 1, 1, "a"),
		day("2026-11-01", 2, 20, "a"),
		// The hour after the piece's last midnight belongs to its last day.
		day("2026-11-02", 3, 50, "a"),
		day("2026-11-02", 4, 60, "b"),
	}
	got := foldDays(rows, segment)
	if len(got) != 3 {
		t.Fatalf("%d rows, want 3: %+v", len(got), got)
	}
	byKey := map[string]agents.Summary{}
	for _, row := range got {
		byKey[row.Key.Date+"/"+row.Split.Model] = row
	}
	if row := byKey["2026-10-30/a"]; row.Calls != 1 || row.Tokens.Input != 1 {
		t.Fatalf("the row before the piece was not put on its first day: %+v", got)
	}
	folded := byKey["2026-11-01/a"]
	if folded.Calls != 5 || folded.Tokens.Input != 70 || folded.Cost.USD != 70 {
		t.Fatalf("the overflow was not added to its day: %+v", folded)
	}
	if folded.CacheHitRate != nil {
		t.Fatal("a hit rate that was added up is a rate of nothing")
	}
	if other := byKey["2026-11-01/b"]; other.Calls != 4 || other.CacheHitRate == nil {
		t.Fatalf("a group of its own was changed: %+v", other)
	}
	// The rows that came in are the caller's: the fold added into copies.
	if rows[1].Cost.USD != 20 || rows[1].Calls != 2 || rows[1].CacheHitRate == nil {
		t.Fatalf("the input of the fold was changed: %+v", rows[1])
	}
}

func TestReadDaysOfAllTimeBeginAtTheFirstRequest(t *testing.T) {
	ny := newYork(t)
	source := dstSource(springRows(ny)...)
	now := time.Date(2026, 3, 9, 12, 0, 0, 0, ny)
	query := agents.StatsQuery{GroupBy: "day", SplitBy: "model"}

	// Core says where the records begin: the days before it are not asked for.
	firstAt := time.Date(2026, 3, 2, 23, 30, 0, 0, ny).UnixMilli()
	rows, err := readDays(context.Background(), source, query, 0, 0, firstAt, now)
	if err != nil {
		t.Fatal(err)
	}
	want := []piece{
		{time.Date(2026, 3, 2, 0, 0, 0, 0, ny).UnixMilli(), time.Date(2026, 3, 9, 0, 0, 0, 0, ny).UnixMilli(), -5 * 3600},
		{time.Date(2026, 3, 9, 0, 0, 0, 0, ny).UnixMilli(), 0, -4 * 3600},
	}
	if got := piecesOf(source, 0); !reflect.DeepEqual(got, want) {
		t.Fatalf("the days were read in %+v, want %+v", got, want)
	}
	byDate := map[string]uint64{}
	for _, row := range rows {
		byDate[row.Key.Date] += row.Tokens.Input
	}
	if wantByDate := map[string]uint64{"2026-03-02": 900, "2026-03-03": 100, "2026-03-08": 120, "2026-03-09": 30}; !reflect.DeepEqual(byDate, wantByDate) {
		t.Fatalf("the days hold %v, want %v", byDate, wantByDate)
	}

	// When Core did not say, the whole span is one read with the offset of now.
	source = dstSource(springRows(ny)...)
	if _, err := readDays(context.Background(), source, query, 0, 0, 0, now); err != nil {
		t.Fatal(err)
	}
	if got, want := piecesOf(source, 0), []piece{{0, 0, -4 * 3600}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("with no first request the days were read in %+v, want %+v", got, want)
	}
}
