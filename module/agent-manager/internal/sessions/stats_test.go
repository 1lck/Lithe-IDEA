package sessions

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// request is a call line with every label.
func request(key string, at int64, change func(*line)) string {
	call := line{Type: "call", Key: key, At: &at, Model: "m", Provider: "p", Purpose: "main", Input: ptr(uint64(100)), Output: ptr(uint64(10))}
	if change != nil {
		change(&call)
	}
	return call.String()
}

func (f *fixture) usage(query UsageQuery) Usage {
	f.t.Helper()
	usage, err := f.Usage(f.t.Context(), query)
	if err != nil {
		f.t.Fatal(err)
	}
	return usage
}

// nameOf is the name in a key, whatever its kind.
func nameOf(key GroupKey) string {
	name := strings.Trim(strings.Join([]string{key.Date, key.Agent, key.Model, key.Provider, key.SessionID, key.Cwd, key.Purpose}, "|"), "|")
	for strings.Contains(name, "||") {
		name = strings.ReplaceAll(name, "||", "|")
	}
	if key.StartMs != 0 {
		name = fmt.Sprint(key.StartMs)
	}
	return name
}

// counted is the calls of each group, as in "a:2 b:1".
func counted(summaries []Summary) string {
	var counts []string
	for _, summary := range summaries {
		name := nameOf(summary.Key)
		if summary.Split != nil {
			name += "/" + nameOf(*summary.Split)
		}
		counts = append(counts, fmt.Sprintf("%s:%d", name, summary.Calls))
	}
	return strings.Join(counts, " ")
}

func TestUsageAddsUpCalls(t *testing.T) {
	f := newFixture(t)
	f.sync(f.file("a.jsonl", sessionLine("s1", "/w", 1000),
		request("c1", 1000, func(l *line) { l.Output, l.First, l.Duration = ptr(uint64(200)), ptr(uint64(500)), ptr(uint64(2500)) }),
		request("c2", 2000, func(l *line) { l.Output, l.First, l.Duration = ptr(uint64(400)), ptr(uint64(1500)), ptr(uint64(2500)) }),
		// Without the time of its first token a long call is at least this fast.
		request("c3", 3000, func(l *line) { l.Output, l.Duration = ptr(uint64(1000)), ptr(uint64(10_000)) }),
		request("c4", 4000, func(l *line) { l.Error = "rate_limit"; l.First, l.Duration = ptr(uint64(1)), ptr(uint64(2)) }),
		request("c5", 5000, func(l *line) { l.Cancel = true; l.Input = nil; l.First = ptr(uint64(9)) })))
	prices := (*PriceTable)(nil).WithCustom(map[string]map[string]Rates{testAgent: {"m": {Input: 1, Output: 2}}})
	usage := f.usage(UsageQuery{Prices: prices, Group: Grouping{By: ByModel}, Detail: true, Costliest: ptr(5)})
	expect(t, "summary", usage.Summaries, []Summary{{
		Key: GroupKey{Kind: ByModel, Model: "m"}, Calls: 5, FailedCalls: 1, CancelledCalls: 1, Tokens: Totals{Input: 400, Output: 1620},
		Cost:           &CostTotal{USD: usage.Summaries[0].Cost.USD, Basis: "apiPriceEquivalent", PricedCalls: 4, UnpricedCalls: 1, NoTokenCalls: 1},
		FirstStartedAt: 1000, LastStartedAt: 5000,
		Speed:      &SpeedSummary{Calls: 3, MedianTokensPerSecond: 100, LowerBound: true},
		FirstToken: &FirstTokenSummary{Calls: 2, AverageMs: 1000},
	}})
	expect(t, "cost", fmt.Sprintf("%.6f", usage.Summaries[0].Cost.USD), "0.003620")
	expect(t, "speeds", usage.Speeds, []SpeedRank{{"m", SpeedSummary{3, 100, true}}})
	expect(t, "costliest", usage.Sessions.Costliest[0].LastEndedAt, 13_000)
	plain := f.usage(UsageQuery{Group: Grouping{By: ByModel}}).Summaries[0]
	if plain.Cost != nil || plain.Speed != nil || plain.FirstToken != nil {
		t.Errorf("without prices and detail %+v", plain)
	}
}

func TestMissingPriceCallsExcludesTokenlessPricedCalls(t *testing.T) {
	f := newFixture(t)
	f.sync(f.file("a.jsonl", sessionLine("s1", "/w", 1000),
		// Priced model: 1 priced call + 1 cancelled call with no input tokens.
		request("c1", 1000, func(l *line) { l.Model = "priced-m" }),
		request("c2", 2000, func(l *line) { l.Model = "priced-m"; l.Cancel = true; l.Input = nil }),
		// Unpriced model: 1 normal call + 1 tokenless call (neither has a price).
		request("c3", 3000, func(l *line) { l.Model = "unknown-m" }),
		request("c4", 4000, func(l *line) { l.Model = "unknown-m"; l.Input = nil }),
	))
	prices := (*PriceTable)(nil).WithCustom(map[string]map[string]Rates{testAgent: {"priced-m": {Input: 1, Output: 2}}})
	usage := f.usage(UsageQuery{Prices: prices, Group: Grouping{By: ByModel}})
	byModel := map[string]*CostTotal{}
	for _, s := range usage.Summaries {
		byModel[s.Key.Model] = s.Cost
	}
	if got := byModel["priced-m"]; got == nil || got.PricedCalls != 1 || got.UnpricedCalls != 1 || got.NoTokenCalls != 1 || got.MissingPriceCalls() != 0 {
		t.Fatalf("priced-m cost = %+v, want Priced=1 Unpriced=1 NoToken=1 MissingPrice=0", got)
	}
	if got := byModel["unknown-m"]; got == nil || got.PricedCalls != 0 || got.UnpricedCalls != 2 || got.NoTokenCalls != 0 || got.MissingPriceCalls() != 2 {
		t.Fatalf("unknown-m cost = %+v, want Priced=0 Unpriced=2 NoToken=0 MissingPrice=2", got)
	}
}

func TestCacheHitRate(t *testing.T) {
	sum := newTally()
	n := func(count uint64) *uint64 { return &count }
	for _, tokens := range []Tokens{
		{Input: n(100), Output: n(9), CacheRead: n(300)},
		{Input: n(50), Output: n(9), CacheRead: n(0), CacheWrite5m: n(30), CacheWrite1h: n(20)},
		// A provider without a cache does not lower the rate.
		{Input: n(10_000), Output: n(9)},
	} {
		sum.add(&CallEntry{Call: CallRecord{Tokens: tokens}}, nil)
	}
	expect(t, "rate", *groups{{}: sum}.summaries(nil, false)[0].CacheHitRate, 0.6)
}

func TestSpeeds(t *testing.T) {
	n := func(count uint64) *uint64 { return &count }
	for _, test := range []struct {
		call CallRecord
		want string
	}{
		{CallRecord{Tokens: Tokens{Output: n(100)}, FirstTokenMs: n(1000), DurationMs: n(3000)}, "measured 50"},
		{CallRecord{Tokens: Tokens{Output: n(1000)}, DurationMs: n(2000)}, "atLeast 500"},
		{CallRecord{Tokens: Tokens{Output: n(1000)}, FirstTokenMs: n(2000), DurationMs: n(2000)}, "atLeast 500"},
		{CallRecord{Tokens: Tokens{Output: n(999)}, DurationMs: n(2000)}, ""},
		{CallRecord{Tokens: Tokens{Output: n(1000)}, DurationMs: n(999)}, ""},
		{CallRecord{Tokens: Tokens{Output: n(100)}, FirstTokenMs: n(1), DurationMs: n(2)}, ""},
		{CallRecord{Tokens: Tokens{Output: n(100)}, FirstTokenMs: n(1)}, ""},
		{CallRecord{FirstTokenMs: n(1), DurationMs: n(2000)}, ""},
		{CallRecord{Tokens: Tokens{Output: n(100)}, FirstTokenMs: n(1), DurationMs: n(3000), ErrorCategory: "x"}, ""},
		{CallRecord{Tokens: Tokens{Output: n(100)}, FirstTokenMs: n(1), DurationMs: n(3000), Cancelled: true}, ""},
	} {
		got := ""
		if speed, ok := SpeedOf(&test.call); ok {
			got = fmt.Sprint(speed.Kind, " ", speed.TokensPerSecond)
		}
		expect(t, "speed", got, test.want)
	}
}

func labelled(f *fixture) {
	f.t.Helper()
	f.sync(f.file("a.jsonl", sessionLine("s1", "/work/a", 1000),
		request("c1", 1000, nil),
		request("c2", 3_601_000, func(l *line) { l.Model, l.Provider = "big", "q" }),
		sessionLine("s2", "/work/a-2", 1000),
		request("c3", 7_200_000, func(l *line) { l.Purpose, l.Error = "title", "x" }),
		sessionLine("s3", "", 1000),
		request("c4", 7_300_000, func(l *line) { l.Model, l.Provider, l.Purpose = "", "", "" })))
}

func TestUsageGroupsAndSplits(t *testing.T) {
	f := newFixture(t)
	labelled(f)
	for _, test := range []struct {
		group Grouping
		split string
		want  string
	}{
		{Grouping{By: ByAgent}, "", "test-agent:4"},
		{Grouping{By: ByModel}, "", ":1 big:1 m:2"},
		{Grouping{By: ByProvider}, "", ":1 p:2 q:1"},
		{Grouping{By: ByModelProvider}, "", ":1 big|q:1 m|p:2"},
		{Grouping{By: ByPurpose}, "", ":1 main:2 title:1"},
		{Grouping{By: BySession}, "", "test-agent|s1:2 test-agent|s2:1 test-agent|s3:1"},
		{Grouping{By: ByCwd}, "", ":1 /work/a:2 /work/a-2:1"},
		{Grouping{By: ByAll}, "", ":4"},
		{Grouping{By: ByModel}, ByPurpose, "/:1 big/main:1 m/main:1 m/title:1"},
		{Grouping{By: ByHour, AnchorMs: 7_201_000}, "", "1000:1 3601000:2 7201000:1"},
		{Grouping{By: ByHour, AnchorMs: -1}, "", "-1:1 3599999:1 7199999:2"},
		{Grouping{By: ByDay}, "", "1970-01-01:4"},
		{Grouping{By: ByDay, UTCOffset: -2 * 3600}, "", "1969-12-31:2 1970-01-01:2"},
	} {
		expect(t, fmt.Sprintf("%+v by %s", test.group, test.split), counted(f.usage(UsageQuery{Group: test.group, Split: test.split}).Summaries), test.want)
	}
}

func TestUsageSelectsCalls(t *testing.T) {
	f := newFixture(t)
	labelled(f)
	yes, no := true, false
	for want, selector := range map[string]CallSelector{
		"s1:2 s2:1 s3:1": {},
		"s1:1 s3:1":      {Models: []string{"big", ""}},
		"s1:1":           {Providers: []string{"q"}},
		"s2:1":           {Purposes: []string{"title"}, Models: []string{"m"}},
		"s2:1 ":          {Failed: &yes},
		"s1:2 s3:1":      {Failed: &no},
		"s1:2":           {Cwds: []string{"/work/a"}},
		"s3:1":           {Cwds: []string{""}},
		"s1:1 ":          {Search: " BIG  work/a "},
		"s2:1  ":         {Search: "s2"},
		"":               {Search: "big title"},
	} {
		got := strings.ReplaceAll(counted(f.usage(UsageQuery{Select: selector, Group: Grouping{By: BySession}}).Summaries), testAgent+"|", "")
		expect(t, fmt.Sprintf("%+v", selector), got, strings.TrimSpace(want))
	}
}

func TestSortSummaries(t *testing.T) {
	summary := func(name string, cached, input uint64, usd float64, last int64) Summary {
		summary := Summary{Key: GroupKey{Kind: ByModel, Model: name}, Tokens: Totals{Input: input, CacheRead: cached}, LastStartedAt: last}
		if usd >= 0 {
			summary.Cost = &CostTotal{USD: usd, PricedCalls: 1}
		}
		return summary
	}
	for order, want := range map[string]string{
		OrderTokens: "a c d b", OrderUncachedTokens: "d c b a", OrderCost: "b c a d", OrderCostUncached: "b c d a", OrderLastStarted: "d a b c",
	} {
		summaries := []Summary{summary("a", 100, 1, -1, 5), summary("b", 0, 2, 3, 5), summary("c", 10, 3, 0, 4), summary("d", 0, 4, -1, 6)}
		if !SortSummaries(summaries, order) {
			t.Fatal(order)
		}
		var names []string
		for _, summary := range summaries {
			names = append(names, summary.Key.Model)
		}
		expect(t, order, strings.Join(names, " "), want)
	}
	if SortSummaries(nil, "size") {
		t.Error("an unknown order is taken")
	}
}

func TestSessionFigures(t *testing.T) {
	prices := (*PriceTable)(nil).WithCustom(map[string]map[string]Rates{"a": {"m": {Input: 1e6}}})
	sessions := sessionTallies{}
	zero := uint64(0)
	for i := range 10 {
		for at := range i + 1 {
			input := uint64(1)
			sessions.add(&CallEntry{Agent: "a", Call: CallRecord{SessionID: fmt.Sprintf("s%d", i), Model: "m", StartedAtMs: int64(at * 100), DurationMs: ptr(uint64(50)), Tokens: Tokens{Input: &input, Output: &zero}}}, prices)
		}
	}
	sessions.add(&CallEntry{Agent: "a", Call: CallRecord{SessionID: "unpriced", StartedAtMs: 1}}, prices)
	figures := sessions.figures(prices, 2)
	expect(t, "count", figures.Count, 11)
	expect(t, "cost", *figures.CostUSD, Quantiles{10, 5.5, 5, 9, 10, 10})
	expect(t, "calls", *figures.Calls, Quantiles{11, 56.0 / 11, 5, 9, 10, 10})
	expect(t, "duration", figures.DurationMs.Max, 950)
	expect(t, "costliest", []string{figures.Costliest[0].SessionID, figures.Costliest[1].SessionID}, []string{"s9", "s8"})
	expect(t, "listed", len(figures.Costliest), 2)
	expect(t, "none", sessionTallies{}.figures(nil, 5), SessionFigures{Costliest: []SessionTotals{}})
}

func TestMessagesAreCountedByTime(t *testing.T) {
	f := newFixture(t)
	f.sync(f.file("a.jsonl", sessionLine("s1", "/w", 1), textLine(1, "one"), textLine(2, "two"), textLine(dayMs, "three")),
		f.file("b.jsonl", useLine("s1"), textLine(3, "of a subagent")))
	for _, test := range []struct {
		by   Grouping
		want string
	}{
		{Grouping{By: ByDay}, "1970-01-01:2 1970-01-02:1"},
		{Grouping{By: ByDay, Calendar: &Calendar{InitialOffset: -3600}}, "1969-12-31:2 1970-01-01:1"},
		{Grouping{By: ByHour, AnchorMs: hourMs - 1}, "-1:2 86399999:1"},
	} {
		messages, err := f.Messages(t.Context(), CallFilter{}, test.by)
		if err != nil {
			t.Fatal(err)
		}
		var counts []string
		for _, message := range messages {
			counts = append(counts, fmt.Sprintf("%s:%d", nameOf(message.Key), message.Messages))
		}
		expect(t, test.by.By, strings.Join(counts, " "), test.want)
	}
}

func TestCalendarDays(t *testing.T) {
	at := func(text string) int64 {
		t.Helper()
		parsed, err := time.Parse("2006-01-02 15:04", text)
		if err != nil {
			t.Fatal(err)
		}
		return parsed.UnixMilli()
	}
	// New York in 2024, and an island that skips a whole day.
	newYork := &Calendar{InitialOffset: -5 * 3600, Offsets: []CalendarOffset{{at("2024-03-10 07:00"), -4 * 3600}, {at("2024-11-03 06:00"), -5 * 3600}}}
	island := &Calendar{InitialOffset: -10 * 3600, Offsets: []CalendarOffset{{at("2011-12-30 10:00"), 14 * 3600}}}
	midnightChange := &Calendar{InitialOffset: 0, Offsets: []CalendarOffset{{at("2024-05-02 00:00"), 3600}}}
	for _, test := range []struct {
		calendar         *Calendar
		at               string
		start, end, date string
	}{
		{newYork, "2024-02-29 12:00", "2024-02-29 05:00", "2024-03-01 05:00", "2024-02-29"},
		{newYork, "2024-03-10 05:00", "2024-03-10 05:00", "2024-03-11 04:00", "2024-03-10"},
		{newYork, "2024-03-10 23:00", "2024-03-10 05:00", "2024-03-11 04:00", "2024-03-10"},
		{newYork, "2024-11-03 12:00", "2024-11-03 04:00", "2024-11-04 05:00", "2024-11-03"},
		{island, "2011-12-30 09:59", "2011-12-29 10:00", "2011-12-30 10:00", "2011-12-29"},
		{island, "2011-12-30 10:00", "2011-12-30 10:00", "2011-12-31 10:00", "2011-12-31"},
		{midnightChange, "2024-05-01 23:59", "2024-05-01 00:00", "2024-05-02 00:00", "2024-05-01"},
		{midnightChange, "2024-05-02 00:00", "2024-05-02 00:00", "2024-05-02 23:00", "2024-05-02"},
	} {
		start, end, date := test.calendar.day(at(test.at))
		if start != at(test.start) || end != at(test.end) || date != test.date {
			t.Errorf("%s is of %s from %s to %s", test.at, date, time.UnixMilli(start).UTC(), time.UnixMilli(end).UTC())
		}
	}
	for _, invalid := range []*Calendar{{InitialOffset: 86400}, {Offsets: []CalendarOffset{{1, -86400}}}, {Offsets: []CalendarOffset{{2, 0}, {1, 0}}}, {Offsets: []CalendarOffset{{1, 0}, {1, 0}}}, {Offsets: make([]CalendarOffset, 4097)}} {
		if invalid.Valid() {
			t.Errorf("%+v is valid", invalid)
		}
	}
	if !newYork.Valid() {
		t.Error("the calendar is not valid")
	}
}
