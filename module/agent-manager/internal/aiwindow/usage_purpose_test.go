package aiwindow

import (
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// The purposes the plugins report narrow the Overview and the Requests tab like the models do: the
// menu offers the purposes of the period, most used first, from the read the other menus use, and
// a chosen purpose goes on every read of the page.
func TestUsagePurposeFilterNarrowsTheOverviewAndTheRequests(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	from := since(period7d, testNow)

	m.loadOptions()
	settle(t, m)
	options := source.statsQueries[len(source.statsQueries)-1]
	if options.GroupBy != "modelProvider" || options.SplitBy != "purpose" {
		t.Fatalf("options query = %+v", options)
	}
	// The session without a purpose is older than the week, so the menu has the two of the week.
	if got := m.usage.options.purposes; !reflect.DeepEqual(got, []string{"main", "subagent"}) {
		t.Fatalf("purposes offered = %v", got)
	}

	m.setFilter(usageFilter{purposes: []string{"subagent"}})
	settle(t, m)
	read := source.overviewReads()[len(source.overviewReads())-1]
	if !reflect.DeepEqual(read.Purposes, []string{"subagent"}) || len(read.Models) != 0 || len(read.Providers) != 0 {
		t.Fatalf("overview query = %+v", read)
	}
	want, _ := countCalls(from, 0, func(row agents.CallRow) bool { return row.Call.Purpose == "subagent" })
	if o := m.usage.overview; o.calls != want || want == 0 {
		t.Fatalf("overview = %d calls, want %d", o.calls, want)
	}
	if f := m.usage.filter; f.none() || f.count() != 1 || f.byAgentOnly() {
		t.Fatalf("a purpose filter: none %v, count %d, by agent only %v", f.none(), f.count(), f.byAgentOnly())
	}

	m.showUsageTab(usageRequests)
	settle(t, m)
	calls := source.callsQueries[len(source.callsQueries)-1]
	if !reflect.DeepEqual(calls.Purposes, []string{"subagent"}) {
		t.Fatalf("calls query = %+v", calls)
	}

	// The empty purpose stands for the requests whose plugin names none.
	var query agents.StatsQuery
	usageFilter{purposes: []string{"", "main"}}.applyStats(&query)
	if !reflect.DeepEqual(query.Purposes, []string{"", "main"}) {
		t.Fatalf("stats purposes = %q", query.Purposes)
	}
}

// Split by purpose, the chart and the list have a group for each purpose, and a click on one keeps
// that purpose alone.
func TestUsageSplitByPurpose(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)

	m.setSplit(splitPurpose)
	settle(t, m)
	read := source.overviewReads()[len(source.overviewReads())-1]
	if read.SplitBy != "purpose" {
		t.Fatalf("overview query = %+v", read)
	}
	o := m.usage.overview
	if len(o.groups) != 2 || o.groups[0].key.Purpose != "main" || o.groups[1].key.Purpose != "subagent" {
		t.Fatalf("groups = %+v", o.groups)
	}
	m.toggleGroup(o.groups[1].key, splitPurpose)
	settle(t, m)
	if got := m.usage.filter; !reflect.DeepEqual(got, usageFilter{purposes: []string{"subagent"}}) {
		t.Fatalf("filter = %+v", got)
	}
	m.toggleGroup(o.groups[1].key, splitPurpose)
	settle(t, m)
	if !m.usage.filter.none() {
		t.Fatalf("a second click left %+v", m.usage.filter)
	}
}
