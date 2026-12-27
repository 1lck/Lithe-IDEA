package sessions

import (
	"fmt"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

func (f *fixture) overview(query OverviewQuery) Overview {
	f.t.Helper()
	if query.Group.By == "" {
		query.Group.By = ByDay
	}
	if query.Split == "" {
		query.Split = ByModel
	}
	if query.Calendar == nil {
		query.Calendar = &Calendar{TodayMs: 3 * dayMs}
	}
	overview, err := f.Overview(f.t.Context(), query)
	if err != nil || overview.CacheError != nil {
		f.t.Fatal(err, overview.CacheError)
	}
	return overview
}

// days are the starts of the days in the cache.
func (f *fixture) days() []int64 {
	f.t.Helper()
	var days []int64
	rows, err := f.db.QueryContext(f.t.Context(), "SELECT start_ms / 86400000 FROM usage_days ORDER BY start_ms")
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var day int64
		if err := rows.Scan(&day); err != nil {
			f.t.Fatal(err)
		}
		days = append(days, day)
	}
	return days
}

// fourDays has two calls on each of four days, of which day 3 is today.
func fourDays(f *fixture) string {
	f.t.Helper()
	lines := []string{sessionLine("s1", "/w", 1)}
	for day := range int64(4) {
		for at, model := range []string{"m", "n"} {
			lines = append(lines, request(fmt.Sprintf("c%d%s", day, model), day*dayMs+1+int64(at)*hourMs, func(l *line) {
				l.Model, l.Output, l.First, l.Duration = model, ptr(uint64(200+100*day)), ptr(uint64(100)), ptr(uint64(1100))
				if model == "n" {
					l.Purpose, l.Error = "title", "x"
				}
			}))
		}
	}
	path := f.file("a.jsonl", lines...)
	f.sync(path)
	return path
}

func TestOverviewIsTheSameFromTheCache(t *testing.T) {
	f := newFixture(t)
	fourDays(f)
	yes := true
	since, until := int64(dayMs+hourMs/2), int64(3*dayMs)
	prices := (*PriceTable)(nil).WithCustom(map[string]map[string]Rates{testAgent: {"m": {Input: 1, Output: 2}}})
	queries := []OverviewQuery{{}, {Split: ByPurpose}, {Select: CallSelector{Models: []string{"m"}}}, {Select: CallSelector{Failed: &yes}},
		{Filter: CallFilter{SinceMs: &since, UntilMs: &until}}, {Group: Grouping{By: ByHour}}, {Select: CallSelector{Cwds: []string{"/w"}}}, {Select: CallSelector{Search: "title"}}}
	var fresh []Overview
	for _, query := range queries {
		query.Prices = prices
		if _, err := f.db.ExecContext(t.Context(), "DELETE FROM usage_days"); err != nil {
			t.Fatal(err)
		}
		fresh = append(fresh, f.overview(query))
	}
	f.overview(OverviewQuery{Prices: prices})
	expect(t, "finished days", f.days(), []int64{0, 1, 2})
	for at, query := range queries {
		query.Prices = prices
		expect(t, fmt.Sprintf("query %d", at), f.overview(query), fresh[at])
	}
	// It is what the calls add up to.
	usage := f.usage(UsageQuery{Prices: prices, Group: Grouping{By: ByDay}, Split: ByModel, Detail: true})
	expect(t, "series", fresh[0].Series, usage.Summaries)
	expect(t, "speeds", fresh[0].Speeds, usage.Speeds)
	expect(t, "of the range", counted(fresh[4].Series), "1970-01-02/n:1 1970-01-03/m:1 1970-01-03/n:1")
	expect(t, "of hours", len(fresh[5].Series), 8)
}

func TestTheCacheFollowsCallsAndPrices(t *testing.T) {
	f := newFixture(t)
	path := fourDays(f)
	prices := func(m, n float64) *PriceTable {
		return (*PriceTable)(nil).WithCustom(map[string]map[string]Rates{testAgent: {"m": {Input: m * 10000}, "n": {Input: n * 10000}, "unused": {Input: m * n}}})
	}
	cost := func(prices *PriceTable) float64 { return f.overview(OverviewQuery{Prices: prices}).Totals[0].Cost.USD }
	expect(t, "cost", cost(prices(1, 2)), 12)
	// Kept days are used: this one now says something else.
	if _, err := f.db.ExecContext(t.Context(), `UPDATE usage_days SET counts = CAST(replace(CAST(counts AS TEXT), '"calls":1', '"calls":5') AS BLOB) WHERE start_ms = 0`); err != nil {
		t.Fatal(err)
	}
	expect(t, "from the cache", f.overview(OverviewQuery{Prices: prices(1, 2)}).Totals[0].Calls, 16)
	expect(t, "new prices", cost(prices(2, 2)), 16)
	expect(t, "without prices", f.overview(OverviewQuery{}).Totals[0].Cost, nil)
	expect(t, "counted again", f.overview(OverviewQuery{}).Totals[0].Calls, 8)
	f.SetGateways([]string{"p"})
	if f.overview(OverviewQuery{}); !slices.Equal(f.days(), []int64{0, 1, 2}) {
		t.Fatal(f.days())
	}
	f.append(path, request("late", dayMs+5, nil))
	f.sync(path)
	expect(t, "days without a late call", f.days(), []int64{0, 2})
	expect(t, "with it", f.overview(OverviewQuery{}).Totals[0].Calls, 9)
	// Another calendar has other days.
	f.overview(OverviewQuery{Calendar: &Calendar{TodayMs: 3*dayMs - hourMs, InitialOffset: 3600}})
	expect(t, "shifted", len(f.days()), 3)
	for _, damage := range []string{"counts = x'7b'", "samples = x'00'", "counts = CAST('[{}]' AS BLOB)"} {
		if _, err := f.db.ExecContext(t.Context(), "UPDATE usage_days SET "+damage); err != nil {
			t.Fatal(err)
		}
		expect(t, damage, f.overview(OverviewQuery{Calendar: &Calendar{TodayMs: 3*dayMs - hourMs, InitialOffset: 3600}}).Totals[0].Calls, 9)
	}
	if _, err := f.RemoveAgent(t.Context(), testAgent); err != nil {
		t.Fatal(err)
	}
	empty := f.overview(OverviewQuery{})
	if len(empty.Totals)+len(empty.Groups)+len(empty.Series)+len(empty.Speeds)+len(f.days()) != 0 {
		t.Errorf("without calls %+v", empty)
	}
}

func TestDaysOfAGatewayAreNotKept(t *testing.T) {
	f := newFixture(t)
	const gateway, native = "dev.lithe.test.bridge/history", "dev.lithe.test.client/client"
	f.syncAs(gateway, &testParser{}, f.file("a.jsonl", sessionLine("gateway:client:abc", "/w", 1), callLine("copy", 1, "m", 1, 2)))
	expect(t, "alone", counted(f.overview(OverviewQuery{Split: ByAgent}).Groups), gateway+":1")
	f.syncAs(native, &testParser{}, f.file("b.jsonl", sessionLine("abc", "/w", 1), callLine("own", 1, "m", 1, 2)))
	expect(t, "with the agent's own", counted(f.overview(OverviewQuery{Split: ByAgent}).Groups), native+":1")
	expect(t, "of the gateway", counted(f.overview(OverviewQuery{Split: ByAgent, Filter: CallFilter{Agents: []string{gateway}}}).Groups), gateway+":1")
	expect(t, "days", len(f.days()), 1)
}

func TestAnOverviewDoesNotWaitForASync(t *testing.T) {
	f := newFixture(t)
	fourDays(f)
	writer, err := f.db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback()
	overview, err := f.Overview(t.Context(), OverviewQuery{Group: Grouping{By: ByDay}, Split: ByModel, Calendar: &Calendar{TodayMs: 3 * dayMs}})
	if err != nil || overview.Totals[0].Calls != 8 {
		t.Fatalf("%+v, %v", overview.Totals, err)
	}
	if overview.CacheError == nil || len(f.days()) != 0 {
		t.Errorf("kept %v during a sync, %v", f.days(), overview.CacheError)
	}
}

func TestInvalidOverviews(t *testing.T) {
	f := newFixture(t)
	calendar := &Calendar{}
	for _, query := range []OverviewQuery{
		{Group: Grouping{By: ByDay}, Split: ByModel},
		{Group: Grouping{By: ByModel}, Split: ByModel, Calendar: calendar},
		{Group: Grouping{By: ByDay}, Split: ByCwd, Calendar: calendar},
		{Group: Grouping{By: ByDay}, Calendar: calendar},
		{Group: Grouping{By: ByDay}, Split: ByModel, Calendar: &Calendar{InitialOffset: 90000}},
	} {
		if _, err := f.Overview(t.Context(), query); !hasCode(err, coreapi.CodeInvalidRequest) {
			t.Errorf("%+v: %v", query, err)
		}
	}
}
