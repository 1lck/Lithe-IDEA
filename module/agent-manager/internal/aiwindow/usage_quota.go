package aiwindow

import (
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// quotaGroup is what the allowance cards of the Overview are made of.
type quotaGroup uint8

const (
	// quotaByAgent is a card for each agent, with each of its windows in it.
	quotaByAgent quotaGroup = iota
	// quotaByWindow is a card for each window of each agent, side by side.
	quotaByWindow
)

// quotaSort is the order the allowance cards, and the windows in them, are in.
type quotaSort uint8

const (
	// quotaSortReported keeps the order the agents report: the agents as they are listed and their
	// windows as each reports them.
	quotaSortReported quotaSort = iota
	// quotaSortUsed puts the window that has used the most of its allowance first.
	quotaSortUsed
	// quotaSortReset puts the window that resets soonest first.
	quotaSortReset
)

// quotaOptions are the choices of how the allowance cards are laid out.
type quotaOptions struct {
	group quotaGroup
	sort  quotaSort
}

// breakdownMode is how the list of groups beside the chart is shown.
type breakdownMode uint8

const (
	// breakdownCards is a narrow list of rows beside the chart.
	breakdownCards breakdownMode = iota
	// breakdownTable is a table of the figures of each group under the chart.
	breakdownTable
)

// windowUsed is how much of its allowance a window has used as the cards show it, 0 to 100: a window
// that has reset since the agent reported it has none used, as its card says.
func windowUsed(window agents.RateWindow, now time.Time) float64 {
	if windowHasReset(window, now) {
		return 0
	}
	return min(max(window.UsedPercent, 0), 100)
}

// windowResetsAt is when a window resets, and false for one with no reset still to come: one that
// does not say, or has reset already.
func windowResetsAt(window agents.RateWindow, now time.Time) (int64, bool) {
	return window.ResetsAtMs, window.ResetsAtMs > now.UnixMilli()
}

// windowBefore says window a goes before window b in the order by: the one that has used more, or
// the one whose reset comes first, with the windows that have no reset to come after the others.
// The reported order has no windows before others.
func windowBefore(a, b agents.RateWindow, by quotaSort, now time.Time) bool {
	switch by {
	case quotaSortUsed:
		return windowUsed(a, now) > windowUsed(b, now)
	case quotaSortReset:
		at, ok := windowResetsAt(a, now)
		bt, other := windowResetsAt(b, now)
		if ok != other {
			return ok
		}
		return ok && at < bt
	}
	return false
}

// sortedWindows are the windows in the order by, the ones that tie as they were reported.
func sortedWindows(windows []agents.RateWindow, by quotaSort, now time.Time) []agents.RateWindow {
	out := slices.Clone(windows)
	slices.SortStableFunc(out, func(a, b agents.RateWindow) int {
		switch {
		case windowBefore(a, b, by, now):
			return -1
		case windowBefore(b, a, by, now):
			return 1
		}
		return 0
	})
	return out
}

// quotaWindow is a window of an allowance with the agent that reports it.
type quotaWindow struct {
	snapshot agents.RateSnapshot
	window   agents.RateWindow
}

// quotaCards are the agents' allowance as the cards lay it out: the snapshots of the agents that
// report a window, each with its windows in the order by, and the cards in the order of their first
// window. Agents that tie stay as they are listed.
func quotaCards(limits []agents.RateSnapshot, by quotaSort, now time.Time) []agents.RateSnapshot {
	var out []agents.RateSnapshot
	for _, snapshot := range limits {
		if len(snapshot.Windows) == 0 {
			continue
		}
		snapshot.Windows = sortedWindows(snapshot.Windows, by, now)
		out = append(out, snapshot)
	}
	slices.SortStableFunc(out, func(a, b agents.RateSnapshot) int {
		switch {
		case windowBefore(a.Windows[0], b.Windows[0], by, now):
			return -1
		case windowBefore(b.Windows[0], a.Windows[0], by, now):
			return 1
		}
		return 0
	})
	return out
}

// quotaWindows are the windows of every agent that reports one, one after the other, in the order by.
func quotaWindows(limits []agents.RateSnapshot, by quotaSort, now time.Time) []quotaWindow {
	var out []quotaWindow
	for _, snapshot := range limits {
		for _, window := range snapshot.Windows {
			out = append(out, quotaWindow{snapshot: snapshot, window: window})
		}
	}
	slices.SortStableFunc(out, func(a, b quotaWindow) int {
		switch {
		case windowBefore(a.window, b.window, by, now):
			return -1
		case windowBefore(b.window, a.window, by, now):
			return 1
		}
		return 0
	})
	return out
}

// setQuotaGroup lays the allowance cards out by agent or by window.
func (m *Model) setQuotaGroup(group quotaGroup) { m.usage.quota.group = group }

// setQuotaSort puts the allowance cards in another order.
func (m *Model) setQuotaSort(by quotaSort) { m.usage.quota.sort = by }

// setBreakdownMode shows the list of groups as rows beside the chart, or as a table under it.
func (m *Model) setBreakdownMode(mode breakdownMode) { m.usage.breakdown = mode }
