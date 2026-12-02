package aiwindow

import (
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

// chartInput is the input tokens the bars of the chart add up to.
func chartInput(slots []slot) uint64 {
	var sum uint64
	for _, count := range inputByDate(slots) {
		sum += count
	}
	return sum
}

// A filter on the requests that name no provider is not "no filter": the days kept for the one
// must never be shown for the other, in either order.
func TestUsageFilterOnNoProviderNeverReusesTheDaysOfNoFilter(t *testing.T) {
	source := newFakeSource()
	nameless := source.calls[0]
	nameless.Call.Key, nameless.Call.Provider = "nameless", ""
	nameless.Call.StartedAtMs = testNow.Add(-90 * time.Minute).UnixMilli()
	nameless.Call.Tokens = agents.CallTokens{Input: tokens(777)}
	source.calls = append(source.calls, nameless)
	allCalls, _ := countCalls(since(period7d, testNow), 0, func(agents.CallRow) bool { return true })
	allCalls++

	clock := &testClock{at: testNow}
	m := clockedModel(t, source, clock, &usageCache{})
	if m.usage.overview.calls != allCalls {
		t.Fatalf("with no filter the overview has %d requests, want %d", m.usage.overview.calls, allCalls)
	}
	unfiltered := chartInput(m.usage.overview.slots)
	if unfiltered != m.usage.overview.totals.input {
		t.Fatalf("with no filter the chart adds up to %d input, the total is %d", unfiltered, m.usage.overview.totals.input)
	}

	// The days of every request were kept; those of the nameless one are another read.
	read := len(source.statsQueries)
	m.setFilter(usageFilter{providers: []string{""}})
	settle(t, m)
	if o := m.usage.overview; o.calls != 1 || o.totals.input != 777 || chartInput(o.slots) != 777 {
		t.Fatalf("on no provider: %d requests, %d input in total, %d in the chart; want 1, 777, 777", o.calls, o.totals.input, chartInput(o.slots))
	}
	if len(dayQueries(source, read)) == 0 {
		t.Fatal("the days of the filter were taken from the days kept for no filter")
	}

	// And back: the days of the nameless one are not the days of every request either.
	m.setFilter(usageFilter{})
	settle(t, m)
	if o := m.usage.overview; o.calls != allCalls || chartInput(o.slots) != unfiltered || chartInput(o.slots) != o.totals.input {
		t.Fatalf("with no filter again: %d requests, %d input in total, %d in the chart; want %d, %d", o.calls, o.totals.input, chartInput(o.slots), allCalls, unfiltered)
	}

	// A model and a provider with the same empty name are different filters too.
	m.setFilter(usageFilter{models: []string{""}})
	settle(t, m)
	if o := m.usage.overview; o.calls != 0 || chartInput(o.slots) != 0 {
		t.Fatalf("on no model: %d requests, %d in the chart; want none", o.calls, chartInput(o.slots))
	}
}
