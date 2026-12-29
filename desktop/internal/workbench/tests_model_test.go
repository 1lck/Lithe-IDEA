package workbench

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// millis is a duration the report decoded.
func millis(value int64) *int64 { return &value }

// modelResults is a report of three suites: A holds a pass, a failure and a pass without a
// duration, B a skip and a slow pass, and the suite C of the project "p" an error.
func modelResults() core.BuildTestResults {
	return core.BuildTestResults{Tests: []core.BuildTestCase{
		{Suite: "A", Case: "alpha", Status: "passed", DurationMillis: millis(30)},
		{Suite: "A", Case: "beta", Status: "failed", DurationMillis: millis(5), Message: "boom"},
		{Suite: "B", Case: "gamma", Status: "skipped"},
		{Suite: "B", Case: "Delta", Status: "passed", DurationMillis: millis(200)},
		{Project: "p", Suite: "C", Case: "eps", Status: "error", DurationMillis: millis(10)},
		{Suite: "A", Case: "zeta", Status: "passed"},
	}}
}

// newModel is the state a finished run leaves before the window settles its selection.
func newModel(results core.BuildTestResults) *testState {
	s := &testState{results: results, hasResults: true, selectedRow: -1, selectedGroup: -1, selectedCase: -1}
	s.groups = groupTestResults(results)
	s.rebuildRows()
	return s
}

// rowNames names the rows of the list in order: a suite by its title, a case by its name.
func rowNames(s *testState) []string {
	names := make([]string, 0, len(s.rows))
	for _, row := range s.rows {
		if row.header() {
			names = append(names, testGroupTitle(s.groups[row.group].project, s.groups[row.group].suite))
		} else {
			names = append(names, s.results.Tests[row.index].Case)
		}
	}
	return names
}

func wantRows(t *testing.T, s *testState, want ...string) {
	t.Helper()
	if got := rowNames(s); !slices.Equal(got, want) {
		t.Fatalf("rows = %q, want %q", got, want)
	}
}

// rowOf is the index of the row named name, or -1.
func rowOf(s *testState, name string) int { return slices.Index(rowNames(s), name) }

func TestGroupTestResultsCountsSuites(t *testing.T) {
	groups := groupTestResults(modelResults())
	if len(groups) != 3 {
		t.Fatalf("groups = %d, want the suites A, B and p / C in the order they first appear", len(groups))
	}
	a, b, c := groups[0], groups[1], groups[2]
	if a.suite != "A" || a.passed != 2 || a.failed != 1 || a.skipped != 0 || a.millis != 35 || !slices.Equal(a.cases, []int{0, 1, 5}) {
		t.Fatalf("suite A = %+v", a)
	}
	if b.suite != "B" || b.passed != 1 || b.skipped != 1 || b.millis != 200 {
		t.Fatalf("suite B = %+v", b)
	}
	if c.project != "p" || c.failed != 1 || testGroupTitle(c.project, c.suite) != "p / C" {
		t.Fatalf("suite C = %+v", c)
	}
}

func TestUnknownStatusCountsAsSkipped(t *testing.T) {
	groups := groupTestResults(core.BuildTestResults{Tests: []core.BuildTestCase{{Suite: "A", Case: "x", Status: "weird"}}})
	if groups[0].skipped != 1 || groups[0].passed != 0 || groups[0].failed != 0 {
		t.Fatalf("suite = %+v, want the unknown status counted as skipped", groups[0])
	}
}

func TestRebuildRowsFiltersAndFolds(t *testing.T) {
	s := newModel(modelResults())
	wantRows(t, s, "A", "alpha", "beta", "zeta", "B", "gamma", "Delta", "p / C", "eps")

	s.hidePassed = true
	s.rebuildRows()
	wantRows(t, s, "A", "beta", "B", "gamma", "p / C", "eps")

	s.hideSkipped = true
	s.rebuildRows()
	wantRows(t, s, "A", "beta", "p / C", "eps")

	s.hidePassed, s.hideSkipped = false, false
	s.setCollapsed(0, true)
	wantRows(t, s, "A", "B", "gamma", "Delta", "p / C", "eps")
	s.setCollapsed(0, false)
	wantRows(t, s, "A", "alpha", "beta", "zeta", "B", "gamma", "Delta", "p / C", "eps")

	s.setAllCollapsed(true)
	wantRows(t, s, "A", "B", "p / C")
	s.setAllCollapsed(false)
	if len(s.rows) != 9 || len(s.collapsed) != 0 {
		t.Fatalf("rows = %q, folds = %v, want every suite open", rowNames(s), s.collapsed)
	}
}

func TestRebuildRowsSorts(t *testing.T) {
	s := newModel(modelResults())

	s.order = testSortName
	s.rebuildRows()
	wantRows(t, s, "A", "alpha", "beta", "zeta", "B", "Delta", "gamma", "p / C", "eps")

	// The slowest suite comes first, and within a suite the slowest case; a case without a
	// duration is last.
	s.order = testSortDuration
	s.rebuildRows()
	wantRows(t, s, "B", "Delta", "gamma", "A", "alpha", "beta", "zeta", "p / C", "eps")

	s.order = testSortReport
	s.rebuildRows()
	wantRows(t, s, "A", "alpha", "beta", "zeta", "B", "gamma", "Delta", "p / C", "eps")
}

func TestSettleSelectionPicksFirstFailure(t *testing.T) {
	s := newModel(modelResults())
	s.settleSelection()
	if want := rowOf(s, "beta"); s.selectedRow != want || s.pick.user || s.pick.caseName != "beta" {
		t.Fatalf("selected row = %d, pick = %+v, want the first failure %d as the window's own pick", s.selectedRow, s.pick, want)
	}
	if s.reveal != testRevealCenter {
		t.Fatalf("reveal = %v, want the failure centered", s.reveal)
	}
	if s.selectedCase < 0 || s.results.Tests[s.selectedCase].Message != "boom" {
		t.Fatalf("selected case = %d, want the failing case's report entry", s.selectedCase)
	}
}

func TestSettleSelectionWithoutFailureSelectsNothing(t *testing.T) {
	s := newModel(core.BuildTestResults{Tests: []core.BuildTestCase{{Suite: "A", Case: "alpha", Status: "passed"}}})
	s.settleSelection()
	if s.selectedRow != -1 || s.selectedGroup != -1 || s.pick.set || s.reveal != testRevealNone {
		t.Fatalf("selected row = %d, group = %d, pick = %+v, want nothing selected", s.selectedRow, s.selectedGroup, s.pick)
	}
}

func TestSettleSelectionKeepsTheUsersPickAcrossReruns(t *testing.T) {
	s := newModel(modelResults())
	s.selectRow(rowOf(s, "Delta"), true, testRevealNone)

	// A rerun clears the results and publishes a new report with the same suites.
	s.clearResults()
	if s.selectedRow != -1 || s.selectedGroup != -1 || !s.pick.set {
		t.Fatalf("selected row = %d, group = %d, pick = %+v, want the pick kept while the selection waits for results", s.selectedRow, s.selectedGroup, s.pick)
	}
	s.results, s.hasResults = modelResults(), true
	s.groups = groupTestResults(s.results)
	s.rebuildRows()
	s.settleSelection()
	if want := rowOf(s, "Delta"); s.selectedRow != want || !s.pick.user || s.reveal != testRevealCenter {
		t.Fatalf("selected row = %d (pick %+v), want the user's case %d again, centered", s.selectedRow, s.pick, want)
	}

	// A report without that case hands the selection back to the first failure.
	s.results = core.BuildTestResults{Tests: []core.BuildTestCase{{Suite: "A", Case: "beta", Status: "failed"}}}
	s.groups = groupTestResults(s.results)
	s.rebuildRows()
	s.settleSelection()
	if s.selectedRow != rowOf(s, "beta") || s.pick.user {
		t.Fatalf("selected row = %d (pick %+v), want the first failure as the window's pick", s.selectedRow, s.pick)
	}
}

func TestSelectionFollowsFoldsAndFilters(t *testing.T) {
	s := newModel(modelResults())
	s.selectRow(rowOf(s, "alpha"), true, testRevealNone)
	alpha := s.selectedCase

	// A folded suite stands for its selected case, whose detail stays.
	s.setCollapsed(0, true)
	if s.selectedRow != rowOf(s, "A") || s.selectedCase != alpha || s.selectedGroup != 0 {
		t.Fatalf("selected row = %d, case = %d, group = %d, want the suite row standing for case %d", s.selectedRow, s.selectedCase, s.selectedGroup, alpha)
	}
	s.setCollapsed(0, false)
	if s.selectedRow != rowOf(s, "alpha") {
		t.Fatalf("selected row = %d, want the case row back", s.selectedRow)
	}

	// A filter that hides the case does the same.
	s.hidePassed = true
	s.rebuildRows()
	if s.selectedRow != rowOf(s, "A") || s.selectedCase != alpha {
		t.Fatalf("selected row = %d, case = %d, want the suite row standing for the hidden case", s.selectedRow, s.selectedCase)
	}

	// Choosing no row clears the selection, and the detail with it.
	s.selectRow(-1, true, testRevealNone)
	if s.selectedRow != -1 || s.selectedGroup != -1 || s.pick.set {
		t.Fatalf("selected row = %d, group = %d, pick = %+v, want the selection cleared", s.selectedRow, s.selectedGroup, s.pick)
	}
}

func TestSelectedSuiteRow(t *testing.T) {
	s := newModel(modelResults())
	s.selectRow(rowOf(s, "B"), true, testRevealNone)
	if s.selectedGroup != 1 || s.selectedCase != -1 || s.selectedRow != rowOf(s, "B") {
		t.Fatalf("selected row = %d, group = %d, case = %d, want suite B", s.selectedRow, s.selectedGroup, s.selectedCase)
	}
	s.selectRow(len(s.rows), true, testRevealNone)
	if s.pick.set {
		t.Fatalf("pick = %+v, want a row past the end to clear the selection", s.pick)
	}
}

func TestRowKeysAreStableAcrossFilters(t *testing.T) {
	s := newModel(modelResults())
	before := s.rowKey(rowOf(s, "beta"))
	s.hidePassed = true
	s.rebuildRows()
	if after := s.rowKey(rowOf(s, "beta")); after != before {
		t.Fatalf("key of beta = %d after the filter, %d before", after, before)
	}
	if key := s.rowKey(rowOf(s, "B")); key != testMaxRows+1 {
		t.Fatalf("key of suite B = %d, want %d, past every case", key, testMaxRows+1)
	}
}

func TestClearResultsKeepsTheUsersChoices(t *testing.T) {
	s := newModel(modelResults())
	s.hidePassed, s.order = true, testSortName
	s.setCollapsed(1, true)
	s.selectRow(rowOf(s, "beta"), true, testRevealNone)
	s.clearResults()
	if s.hasResults || len(s.groups) != 0 || len(s.rows) != 0 {
		t.Fatalf("hasResults = %v, groups = %d, rows = %d, want the report gone", s.hasResults, len(s.groups), len(s.rows))
	}
	if !s.hidePassed || s.order != testSortName || len(s.collapsed) != 1 || !s.pick.set {
		t.Fatalf("hidePassed = %v, order = %v, folds = %v, pick = %+v, want the user's choices kept", s.hidePassed, s.order, s.collapsed, s.pick)
	}
}

func TestBoundTestMessage(t *testing.T) {
	if got := boundTestMessage("  boom\n\n"); got != "boom" {
		t.Fatalf("message = %q, want it trimmed", got)
	}
	long := make([]rune, testMessageMaxBytes)
	for i := range long {
		long[i] = '界'
	}
	bounded := boundTestMessage(string(long))
	if len(bounded) > testMessageMaxBytes+len("…") {
		t.Fatalf("bounded message has %d bytes, want at most %d", len(bounded), testMessageMaxBytes+len("…"))
	}
	for _, r := range bounded {
		if r == '�' {
			t.Fatal("the bound cut a rune in half")
		}
	}
}
