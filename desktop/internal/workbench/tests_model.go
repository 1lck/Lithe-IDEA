package workbench

import (
	"cmp"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// testSort is the order the Tests window lists a suite's cases in, and the suites among
// themselves. The report order is the order Core decoded the cases in.
type testSort uint8

const (
	testSortReport testSort = iota
	testSortName
	testSortDuration
)

// testReveal asks the result list to bring the selected row into view at its next declaration:
// as little as shows it, or to the middle when a run just ended and the row is the one to read.
type testReveal uint8

const (
	testRevealNone testReveal = iota
	testRevealNear
	testRevealCenter
)

// testGroup is one suite of the result tree: the cases the report decoded under one project
// and suite name, with the counts the suite row shows. It holds indexes into results.Tests, so
// the model never copies a case.
type testGroup struct {
	project, suite string
	// cases are the suite's cases in the order of the report.
	cases []int
	// passed, failed (failed and errored) and skipped count every case of the suite, whatever
	// the filters show.
	passed, failed, skipped int
	// millis is the sum of the durations the report decoded; a case without one adds nothing.
	millis int64
}

// testRow is one row of the result list: a suite row (index is -1) or one case of results.Tests.
type testRow struct {
	group int
	index int
}

// header reports whether the row is a suite row.
func (r testRow) header() bool { return r.index < 0 }

// testPick names the row the user, or the end of a run, selected. It names a case by what the
// report calls it rather than by position, so a rerun finds it again; caseName is empty for a
// suite row.
type testPick struct {
	project, suite, caseName string
	set                      bool
	// user is set when the user chose it. A run that ends keeps such a choice where it can find
	// it again, and moves the choice the window made itself to the first failure.
	user bool
}

// testGroupKey identifies a suite among the project's: the key of the folds and of the pick.
func testGroupKey(project, suite string) string { return project + "\x00" + suite }

// testStatusClass folds a normalized case status into the three counts the window shows. An
// unknown status counts as skipped, as testStatusMark draws it.
func testStatusClass(status string) (passed, failed, skipped bool) {
	switch status {
	case "passed":
		return true, false, false
	case "failed", "error":
		return false, true, false
	}
	return false, false, true
}

// groupTestResults gathers Core's ordered cases into suites, in the order each suite first
// appears. It reads at most testMaxRows cases, the ceiling Core applies as well.
func groupTestResults(results core.BuildTestResults) []testGroup {
	limit := min(len(results.Tests), testMaxRows)
	groups := make([]testGroup, 0, 8)
	at := make(map[string]int, 8)
	for index := range limit {
		test := &results.Tests[index]
		key := testGroupKey(test.Project, test.Suite)
		g, found := at[key]
		if !found {
			g = len(groups)
			at[key] = g
			groups = append(groups, testGroup{project: test.Project, suite: test.Suite})
		}
		group := &groups[g]
		group.cases = append(group.cases, index)
		passed, failed, _ := testStatusClass(test.Status)
		switch {
		case passed:
			group.passed++
		case failed:
			group.failed++
		default:
			group.skipped++
		}
		if test.DurationMillis != nil {
			group.millis += *test.DurationMillis
		}
	}
	return groups
}

// testGroupTitle is the heading of a suite row: its suite, under its project.
func testGroupTitle(project, suite string) string {
	name := suite
	if name == "" {
		name = project
	} else if project != "" {
		name = project + " / " + name
	}
	return name
}

// testVisible reports whether the filters show a case.
func (s *testState) testVisible(test *core.BuildTestCase) bool {
	passed, _, skipped := testStatusClass(test.Status)
	return !(passed && s.hidePassed) && !(skipped && s.hideSkipped)
}

// compareTestNames orders two names the way a person sorts them: without regard to case, then
// by the exact text so the order is total.
func compareTestNames(a, b string) int {
	if order := cmp.Compare(strings.ToLower(a), strings.ToLower(b)); order != 0 {
		return order
	}
	return cmp.Compare(a, b)
}

// compareTestDurations puts the slower first and a case without a duration last.
func compareTestDurations(a, b *int64) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return cmp.Compare(*b, *a)
}

// rebuildRows lays the groups out as the list's rows under the filters, the sort and the folds:
// a suite row, then its visible cases unless the suite is folded. A suite none of whose cases is
// visible has no row. It then finds the selection's row again.
func (s *testState) rebuildRows() {
	s.rows = s.rows[:0]
	order := make([]int, len(s.groups))
	for i := range order {
		order[i] = i
	}
	switch s.order {
	case testSortName:
		slices.SortStableFunc(order, func(a, b int) int {
			return compareTestNames(testGroupTitle(s.groups[a].project, s.groups[a].suite), testGroupTitle(s.groups[b].project, s.groups[b].suite))
		})
	case testSortDuration:
		slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(s.groups[b].millis, s.groups[a].millis) })
	}
	var shown []int
	for _, g := range order {
		group := &s.groups[g]
		shown = shown[:0]
		for _, index := range group.cases {
			if s.testVisible(&s.results.Tests[index]) {
				shown = append(shown, index)
			}
		}
		if len(shown) == 0 {
			continue
		}
		s.rows = append(s.rows, testRow{group: g, index: -1})
		if s.collapsed[testGroupKey(group.project, group.suite)] {
			continue
		}
		switch s.order {
		case testSortName:
			slices.SortStableFunc(shown, func(a, b int) int {
				return compareTestNames(s.results.Tests[a].Case, s.results.Tests[b].Case)
			})
		case testSortDuration:
			slices.SortStableFunc(shown, func(a, b int) int {
				return compareTestDurations(s.results.Tests[a].DurationMillis, s.results.Tests[b].DurationMillis)
			})
		}
		for _, index := range shown {
			s.rows = append(s.rows, testRow{group: g, index: index})
		}
	}
	s.locate()
}

// rowPick is the pick of a row.
func (s *testState) rowPick(row testRow, user bool) testPick {
	group := &s.groups[row.group]
	pick := testPick{project: group.project, suite: group.suite, set: true, user: user}
	if !row.header() {
		pick.caseName = s.results.Tests[row.index].Case
	}
	return pick
}

// locate finds the pick again among the groups and the rows, and caches where. The detail shows
// the picked suite or case whether or not a filter or a fold hides its row; selectedRow is the
// row that stands for it in the list, the case's own, else its suite's, else -1.
func (s *testState) locate() {
	s.selectedRow, s.selectedGroup, s.selectedCase = -1, -1, -1
	if !s.pick.set {
		return
	}
	for g := range s.groups {
		group := &s.groups[g]
		if group.project != s.pick.project || group.suite != s.pick.suite {
			continue
		}
		s.selectedGroup = g
		if s.pick.caseName == "" {
			break
		}
		for _, index := range group.cases {
			if s.results.Tests[index].Case == s.pick.caseName {
				s.selectedCase = index
				break
			}
		}
		break
	}
	if s.selectedGroup < 0 || (s.pick.caseName != "" && s.selectedCase < 0) {
		s.selectedGroup, s.selectedCase = -1, -1
		return
	}
	for i, row := range s.rows {
		if row.group != s.selectedGroup {
			continue
		}
		if row.header() {
			s.selectedRow = i
			if s.selectedCase < 0 {
				return
			}
			continue
		}
		if row.index == s.selectedCase {
			s.selectedRow = i
			return
		}
	}
}

// selectRow makes row i the pick, as the user's choice or the window's own, and asks the list to
// show it. A negative row clears the pick.
func (s *testState) selectRow(i int, user bool, reveal testReveal) {
	if i < 0 || i >= len(s.rows) {
		s.pick = testPick{}
		s.locate()
		return
	}
	s.pick = s.rowPick(s.rows[i], user)
	s.locate()
	if reveal != testRevealNone {
		s.reveal = reveal
	}
}

// setCollapsed folds or unfolds one suite.
func (s *testState) setCollapsed(group int, collapsed bool) {
	if group < 0 || group >= len(s.groups) {
		return
	}
	key := testGroupKey(s.groups[group].project, s.groups[group].suite)
	if collapsed {
		if s.collapsed == nil {
			s.collapsed = make(map[string]bool)
		}
		s.collapsed[key] = true
	} else {
		delete(s.collapsed, key)
	}
	s.rebuildRows()
	s.revealSelection(testRevealNear)
}

// setAllCollapsed folds every suite, or unfolds every one.
func (s *testState) setAllCollapsed(collapsed bool) {
	clear(s.collapsed)
	if collapsed {
		if s.collapsed == nil {
			s.collapsed = make(map[string]bool, len(s.groups))
		}
		for _, group := range s.groups {
			s.collapsed[testGroupKey(group.project, group.suite)] = true
		}
	}
	s.rebuildRows()
	s.revealSelection(testRevealNear)
}

// revealSelection asks the list to show the selected row, when there is one.
func (s *testState) revealSelection(reveal testReveal) {
	if s.selectedRow >= 0 {
		s.reveal = reveal
	}
}

// firstFailure is the first row, in the order shown, of a case that failed or errored, or -1.
func (s *testState) firstFailure() int {
	for i, row := range s.rows {
		if row.header() {
			continue
		}
		if _, failed, _ := testStatusClass(s.results.Tests[row.index].Status); failed {
			return i
		}
	}
	return -1
}

// settleSelection chooses what the window selects once a run published its results. A choice the
// user made stays, as long as the report still has its suite or case, which keeps a rerun where
// it was. Otherwise the first failure is selected and centered, so the reason is on screen when
// the run ends; a run without failures selects nothing the user did not choose.
func (s *testState) settleSelection() {
	s.locate()
	if s.pick.set && s.pick.user && s.selectedGroup >= 0 {
		s.revealSelection(testRevealCenter)
		return
	}
	if first := s.firstFailure(); first >= 0 {
		s.selectRow(first, false, testRevealCenter)
		return
	}
	s.selectRow(-1, false, testRevealNone)
}

// rowKey is the identity of list row i: the case's index in the report, or a suite's index past
// them, so a row keeps its focus as the filters and folds move it.
func (s *testState) rowKey(i int) int {
	if i < 0 || i >= len(s.rows) {
		return i
	}
	row := s.rows[i]
	if row.header() {
		return testMaxRows + row.group
	}
	return row.index
}
