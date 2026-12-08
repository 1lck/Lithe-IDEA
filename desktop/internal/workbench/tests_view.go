package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// testRowHeight is the height of a suite row and of a case row; testRowIcon is the side
	// of the status icon in either, and testRowIndent how far a case stands in from its suite.
	testRowHeight = 24
	testRowIcon   = 14
	testRowIndent = 22
	// testSideWidth is the width of the window's body from which the detail stands beside the
	// result list; a narrower one stacks the detail under it, as a docked window is narrow.
	testSideWidth = 600
	// testSideRatio and testStackRatio are the share of the body the result list takes, beside the
	// detail and over it, until the divider is dragged. The minimums keep both panes usable.
	testSideRatio       = 0.4
	testStackRatio      = 0.4
	testTreeMinWidth    = 180
	testDetailMinWidth  = 220
	testTreeMinHeight   = 96
	testDetailMinHeight = 72
	// testBarHeight is the height of the stacked bar of the run's outcome under the summary.
	testBarHeight = 3
)

// testsView declares the Tests tool window: one test run (the workspace, or the project, target
// or test the Build window chose) and its outcome. A column of actions stands left of the body,
// as the Run window's does; the body holds the summary, the bar of the outcome, the bounded
// result tree of suites and cases, and the detail of the one selected.
func (a *App) testsView(c ui.C, p *project) {
	s := &p.tests
	if !p.build.loaded && !p.build.loading {
		a.loadBuildSystems(p)
	}
	instance := p.testInstance()
	// A run the Build window started can be repeated even when no instance offers the
	// workspace scope.
	available := instance != nil || s.last != nil
	runnerEnded := s.last != nil && s.last.source != nil && s.last.source.Runner != "" && !s.last.source.Live()
	waitingForCallback := s.feedback && s.last != nil && s.last.source != nil && s.last.source.Live()
	ui.Row(c).Fill().Clip().Background(a.colors.Editor).Children(func() {
		a.testToolbar(c, p, s, instance, available && !runnerEnded && !waitingForCallback)
		ui.Divider(c)
		ui.Column(c.Part("body")).FillHeight().Grow(1).Shrink(1).MinWidth(0).Children(func() {
			if runnerEnded {
				ui.Text(c, a.text.Tests.SessionEnded).FillWidth().Shrink(0).PadX(10).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().EllipsisTooltip(true)
			}
			a.testBody(c, p, s, available)
		})
	})
}

// testToolbar declares the column of the window's actions: run, or rerun once a run ended, in
// green, and stop, in red, while one runs; and, when the last run was a narrower selection than
// the workspace, a button that runs every test.
func (a *App) testToolbar(c ui.C, p *project, s *testState, instance *buildInstance, available bool) {
	t := a.text.Tests
	ui.Column(c).FillHeight().Shrink(0).Gap(2).Pad(4).Children(func() {
		label, icon := t.Run, icons.Play
		if s.hasResults || s.failed != "" {
			label, icon = t.Rerun, icons.RotateCcw
		}
		if a.runToolButton(c.Part("rerun"), label, icon, a.colors.Success, s.running || !available) {
			c.After(func() { a.rerunTests(p) })
		}
		if a.runToolButton(c.Part("stop"), t.Stop, icons.Square, a.theme.Danger, !s.running || s.stopping) {
			c.After(func() { a.stopTests(p) })
		}
		// A plugin rerun returns to its session even when it used the default instance.
		if last := s.last; instance != nil && last != nil && (last.source != nil || last.instanceID != instance.ID || last.scope() != "workspace") {
			if a.runToolButton(c.Part("all"), t.RunAll, icons.ListChecks, a.colors.Text, s.running) {
				c.After(func() { a.runTests(p) })
			}
		}
	})
}

// testBody declares what the window shows beside its toolbar for the state of the run.
func (a *App) testBody(c ui.C, p *project, s *testState, available bool) {
	t := a.text.Tests
	switch {
	case !available:
		a.panelMessage(c, t.NoSystems, a.colors.Subtle)
	case s.failed != "":
		ui.Column(c).FillWidth().Shrink(0).PadX(shellContentPad).PadY(6).Children(func() {
			ui.Paragraph(c, s.failed, 3).Color(a.theme.Danger)
		})
		a.testOutput(c, p)
	case s.hasResults:
		a.testSummary(c, p, s)
		a.testBar(c, s)
		if len(s.groups) == 0 {
			a.panelMessage(c, s.status, a.colors.Subtle)
			return
		}
		a.testPanes(c, p, s)
	case s.running:
		a.testRunningSummary(c, s)
		ui.Progress(c, 0).Indeterminate().FillWidth().Height(testBarHeight).Shrink(0)
		if !s.output.empty() {
			a.testLiveOutput(c, p)
		} else {
			a.panelMessage(c, t.ResultsAfterRun, a.colors.Subtle)
		}
	default:
		if s.status != "" {
			a.testRunningSummary(c, s)
		}
		a.panelMessage(c, t.Empty, a.colors.Subtle)
	}
}

// testRunningSummary is the line of a run in progress, or of one that ended without results: its
// status, with a spinner while it runs.
func (a *App) testRunningSummary(c ui.C, s *testState) {
	ui.Row(c).FillWidth().Height(panelHeaderHeight - 2).Shrink(0).Items(ui.Center).Gap(8).PadX(10).Children(func() {
		if s.running {
			ui.Spinner(c).Size(testRowIcon, testRowIcon).Shrink(0)
		}
		ui.Text(c, s.status).Shrink(1).MinWidth(0).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis()
	})
}

// testVerdictMark is the icon and tint of the run's outcome as Core derived it.
func (a *App) testVerdictMark(verdict core.BuildTestVerdict) (gfx.Icon, gfx.Color) {
	switch verdict.Outcome {
	case "passed":
		return icons.CircleCheck, a.colors.Success
	case "testsFailed", "exitedWithError":
		return icons.CircleX, a.theme.Danger
	}
	return icons.Info, a.colors.Subtle
}

// testSummary is the line of the outcome Core derived, with the counts the decoded report
// reported, and the switches that filter and order the tree under it. It never invents a
// duration or a total.
func (a *App) testSummary(c ui.C, p *project, s *testState) {
	t := a.text.Tests
	summary := s.results.Summary
	icon, tint := a.testVerdictMark(s.verdict)
	ui.Row(c).FillWidth().Height(panelHeaderHeight - 2).Shrink(0).Items(ui.Center).Gap(8).PadX(10).Children(func() {
		ui.Icon(c, icon).Size(16, 16).Shrink(0).Color(tint)
		// The verdict is a short phrase and keeps its width. The counts give way before it does:
		// in a narrow window they are cut off while the verdict stays whole. The spacer pushes
		// the switches to the right edge.
		ui.Text(c, s.status).Shrink(0).FontSize(a.theme.Metrics.FontSizeS + 0.5).Weight(gfx.WeightSemibold).Color(tint)
		ui.Row(c.Part("counts")).Shrink(1).MinWidth(0).Items(ui.Center).Gap(8).Clip().Children(func() {
			small := a.theme.Metrics.FontSizeS
			if failed := summary.Failed + summary.Errors; failed > 0 {
				ui.Text(c, t.CountFailed(failed)).Shrink(0).FontSize(small).Weight(gfx.WeightSemibold).Color(a.theme.Danger)
			}
			ui.Text(c, t.CountPassed(summary.Passed)).Shrink(0).FontSize(small).Color(a.colors.Subtle)
			if summary.Skipped > 0 {
				ui.Text(c, t.CountSkipped(summary.Skipped)).Shrink(0).FontSize(small).Color(a.colors.Subtle)
			}
			ui.Text(c, t.CountTotal(summary.Total)).Shrink(0).FontSize(small).Color(a.colors.Subtle)
		})
		ui.Spacer(c)
		a.testOptions(c, p, s)
	})
}

// testOptions declares the switches of the summary line: whether passed and skipped tests are
// shown, the sort order, and expanding or collapsing every suite. A filter or a fold keeps
// across runs; a click changes the rows after the frame that took it.
func (a *App) testOptions(c ui.C, p *project, s *testState) {
	t := a.text.Tests
	ui.Row(c.Part("options")).Shrink(0).Items(ui.Center).Gap(1).Children(func() {
		showPassed := !s.hidePassed
		if a.runToolIcon(c.Part("passed"), t.ShowPassed, icons.CircleCheck, a.colors.Success, showPassed, false, gfx.HitOptions{Role: gfx.RoleSwitch, Checked: showPassed}) {
			c.After(func() {
				a.performed("tests.filter.passed", surfaceButton)
				s.hidePassed = !s.hidePassed
				s.rebuildRows()
				s.revealSelection(testRevealNear)
			})
		}
		showSkipped := !s.hideSkipped
		if a.runToolIcon(c.Part("skipped"), t.ShowSkipped, icons.CircleSlash, a.colors.Subtle, showSkipped, false, gfx.HitOptions{Role: gfx.RoleSwitch, Checked: showSkipped}) {
			c.After(func() {
				a.performed("tests.filter.skipped", surfaceButton)
				s.hideSkipped = !s.hideSkipped
				s.rebuildRows()
				s.revealSelection(testRevealNear)
			})
		}
		ui.Column(c.Part("separator")).Width(1).Height(14).Background(a.colors.Line).Shrink(0).Margin(4)
		sortButton, clicked := a.toolIconButton(c.Part("sort"), t.SortBy(a.testSortLabel(s.order)), icons.ArrowUpDown, s.sortOpen || s.order != testSortReport, false)
		if clicked {
			c.After(func() { s.sortOpen = !s.sortOpen })
		}
		if s.sortOpen {
			a.testSortMenu(c, p, s, sortButton)
		}
		if _, clicked := a.toolIconButton(c.Part("expand"), t.ExpandAll, icons.ChevronsUpDown, false, false); clicked {
			c.After(func() {
				a.performed("tests.expandAll", surfaceButton)
				s.setAllCollapsed(false)
			})
		}
		if _, clicked := a.toolIconButton(c.Part("collapse"), t.CollapseAll, icons.ChevronsDownUp, false, false); clicked {
			c.After(func() {
				a.performed("tests.collapseAll", surfaceButton)
				s.setAllCollapsed(true)
			})
		}
	})
}

// testSortLabel names a sort order.
func (a *App) testSortLabel(order testSort) string {
	switch order {
	case testSortName:
		return a.text.Tests.SortName
	case testSortDuration:
		return a.text.Tests.SortDuration
	}
	return a.text.Tests.SortDefault
}

// testSortMenu declares the sort menu under its button.
func (a *App) testSortMenu(c ui.C, p *project, s *testState, anchor ui.Box) {
	open := true
	ui.Menu(c, anchor, &open, func(menu *ui.MenuItems) {
		for _, order := range []testSort{testSortReport, testSortName, testSortDuration} {
			if menu.Item(a.testSortLabel(order)).Chosen(s.order == order).Clicked() {
				c.After(func() {
					a.performed("tests.sort", surfaceMenu)
					s.order = order
					s.sortOpen = false
					s.rebuildRows()
					s.revealSelection(testRevealNear)
				})
			}
		}
	})
	if !open {
		s.sortOpen = false
	}
}

// testBar declares the bar under the summary: the share of passed, failed and skipped tests the
// report counted, in the order of the summary's counts.
func (a *App) testBar(c ui.C, s *testState) {
	summary := s.results.Summary
	passed, failed, skipped := float32(summary.Passed), float32(summary.Failed+summary.Errors), float32(summary.Skipped)
	total := passed + failed + skipped
	ui.Row(c).FillWidth().Height(testBarHeight).Shrink(0).Background(a.colors.Line).Draw(func(dc *ui.DrawContext) {
		if total <= 0 {
			return
		}
		x := dc.Rect.X
		for _, segment := range []struct {
			share float32
			color gfx.Color
		}{
			{passed, a.colors.Success},
			{failed, a.theme.Danger},
			{skipped, a.colors.Subtle.WithAlpha(0.5)},
		} {
			if segment.share <= 0 {
				continue
			}
			bar := dc.Rect
			bar.X, bar.Width = x, dc.Rect.Width*segment.share/total
			dc.Canvas.Rounded(bar, 0, dc.Fade(segment.color))
			x += bar.Width
		}
	})
}

// testPanes declares the result list and the detail of the selection: side by side while the
// body is wide, and the detail under the list while it is narrow. The divider between them is
// the user's, one per arrangement.
func (a *App) testPanes(c ui.C, p *project, s *testState) {
	ui.Container(c.Part("frame")).FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
		var list, detail ui.Box
		if c.AtLeast(ui.Width(testSideWidth)) {
			split := &p.panels.testSide
			if split.Ratio <= 0 {
				split.Ratio = testSideRatio
			}
			ui.Row(c).Fill().Clip().Children(func() {
				list = ui.Column(c.Part("list")).Children(func() { a.testTree(c, p, s) })
				ui.Splitter(c, split).Mins(testTreeMinWidth, testDetailMinWidth).Label(a.text.Panel.Resize)
				detail = ui.Column(c.Part("detail")).Children(func() { a.testDetail(c, p, s) })
			})
			list.FillHeight().MinWidth(testTreeMinWidth).Shrink(1)
			detail.Fill().MinWidth(testDetailMinWidth)
			return
		}
		split := &p.panels.testStack
		if split.Ratio <= 0 {
			split.Ratio = testStackRatio
		}
		ui.Column(c).Fill().Clip().Children(func() {
			list = ui.Column(c.Part("list")).Children(func() { a.testTree(c, p, s) })
			ui.Splitter(c, split).Mins(testTreeMinHeight, testDetailMinHeight).Label(a.text.Panel.Resize)
			detail = ui.Column(c.Part("detail")).Children(func() { a.testDetail(c, p, s) })
		})
		list.FillWidth().MinHeight(testTreeMinHeight).Shrink(1)
		detail.Fill().MinHeight(testDetailMinHeight)
	})
}

// testTree declares the grouped result rows as a list that holds only the rows on screen. A
// click selects a row, a double click or Enter opens a case's source or folds a suite, and the
// list scrolls to the selection a finished run or a change of the filters asked for.
func (a *App) testTree(c ui.C, p *project, s *testState) {
	if len(s.rows) == 0 {
		a.gitEmpty(c, a.text.Tests.NoneShown)
		return
	}
	list := &p.panels.testResults
	list.Key = s.rowKey
	list.Label = func(i int) string {
		if i < 0 || i >= len(s.rows) {
			return ""
		}
		row := s.rows[i]
		if row.header() {
			return testGroupTitle(s.groups[row.group].project, s.groups[row.group].suite)
		}
		return s.results.Tests[row.index].Case
	}
	if reveal := s.reveal; reveal != testRevealNone {
		s.reveal = testRevealNone
		if s.selectedRow >= 0 && s.selectedRow < len(s.rows) {
			if reveal == testRevealCenter {
				list.ScrollTo(s.selectedRow, ui.ListCenter)
			} else {
				list.ScrollIntoView(s.selectedRow)
			}
		}
	}
	ui.List(c, list, len(s.rows), func(row ui.ListRow) {
		a.testRow(row, p, s)
	}).Scrollbars().Label(a.text.Tests.Summary(s.results.Summary.Passed, s.results.Summary.Failed, s.results.Summary.Skipped)).
		FillWidth().Grow(1).Shrink(1).MinHeight(0)
	// The list owns the choice a click or a key made; the selection the window made (a failure
	// a run ended on, a row a filter moved) is handed to the list after it declared its rows.
	if list.Changed() {
		if i := list.Selected(); i >= 0 && i < len(s.rows) {
			s.selectRow(i, true, testRevealNone)
		}
	} else if list.Selected() != s.selectedRow {
		list.Select(s.selectedRow)
	}
	if i, ok := list.Submitted(); ok && i >= 0 && i < len(s.rows) {
		s.selectRow(i, true, testRevealNone)
		a.submitTestRow(p, s, s.rows[i])
	}
}

// submitTestRow is the double click or Enter on a row: a case opens its source, a suite folds or
// unfolds. The list reports Enter in the paint after the key, where c.After keeps nothing, so the
// change waits for the next wake.
func (a *App) submitTestRow(p *project, s *testState, row testRow) {
	if row.header() {
		group := row.group
		a.afterKey(func() {
			a.performed("tests.fold", surfaceButton)
			key := testGroupKey(s.groups[group].project, s.groups[group].suite)
			s.setCollapsed(group, !s.collapsed[key])
		})
		return
	}
	a.openTestCase(p, s.results.Tests[row.index], surfaceButton)
}

// testGroupMark is the icon and tint of a suite: failed when any case failed, else passed when
// any case passed, else skipped.
func (a *App) testGroupMark(group *testGroup) (gfx.Icon, gfx.Color) {
	switch {
	case group.failed > 0:
		return icons.CircleX, a.theme.Danger
	case group.passed > 0:
		return icons.CircleCheck, a.colors.Success
	}
	return icons.Minus, a.colors.Subtle
}

// testRow declares one suite row or one case row. Both offer Jump to Source and Rerun in their
// context menus when the report or the build instance allows them.
func (a *App) testRow(row ui.ListRow, p *project, s *testState) {
	c := row.C
	if row.Index < 0 || row.Index >= len(s.rows) {
		return
	}
	spec := s.rows[row.Index]
	element := row.Element.Height(testRowHeight).PadX(8).Items(ui.Center).Gap(6)
	if row.Index == s.selectedRow {
		element = element.Background(a.colors.Selection)
	} else {
		element = element.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	// A click on the row the window selected itself changes nothing for the list, so the row
	// reports it: the choice is the user's from then on, and a rerun keeps it.
	if element.Clicked() {
		index := row.Index
		c.After(func() { s.selectRow(index, true, testRevealNone) })
	}
	small := a.theme.Metrics.FontSizeS
	if spec.header() {
		a.testSuiteRow(c, p, s, spec, element, small)
		return
	}
	test := s.results.Tests[spec.index]
	icon, tint := a.testStatusMark(test.Status)
	element = element.PadLeft(8 + testRowIndent)
	if test.Path != "" && (test.Status == "failed" || test.Status == "error") {
		element.Tooltip(a.text.Tests.OpenLocation)
	} else if canOpenTestCase(test) {
		element.Tooltip(i18n.Shared(a.language(), "git.jumpToSource"))
	}
	name := ui.Text(c, test.Case).Grow(1).Shrink(1).MinWidth(0).FontSize(12.5).Ellipsis()
	ui.Icon(c, icon).Size(testRowIcon, testRowIcon).Shrink(0).Color(tint)
	if _, _, skipped := testStatusClass(test.Status); skipped {
		name.Color(a.colors.Subtle)
	} else {
		name.Color(a.colors.Text)
	}
	if test.DurationMillis != nil {
		ui.Text(c, formatTestDuration(int(*test.DurationMillis))).Shrink(0).FontSize(small).Color(a.colors.Subtle)
	}
	a.testRowMenu(c, p, s, element, test.Project, test.Suite, test.Case, func(surface actionSurface) {
		a.openTestCase(p, test, surface)
	}, canOpenTestCase(test))
}

// testSuiteRow declares a suite's row: its fold, its mark, its name and the failures or skips it
// holds. The fold is a button of its own, so a click on it does not move the selection.
func (a *App) testSuiteRow(c ui.C, p *project, s *testState, spec testRow, element ui.Box, small float32) {
	group := &s.groups[spec.group]
	key := testGroupKey(group.project, group.suite)
	collapsed := s.collapsed[key]
	title := testGroupTitle(group.project, group.suite)
	fold := c.Part("fold")
	chevron := icons.ChevronDown
	if collapsed {
		chevron = icons.ChevronRight
	}
	button := ui.Row(fold).Size(16, 16).Shrink(0).Center().Radius(3).
		HitWith(ui.ID(fold), title, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipFocus: true}).
		Hover(ui.Look{}.Background(a.colors.Active))
	button.Children(func() {
		ui.Icon(fold, chevron).Size(12, 12).Color(a.colors.Subtle)
	})
	if button.Clicked() {
		index := spec.group
		c.After(func() {
			a.performed("tests.fold", surfaceButton)
			s.setCollapsed(index, !collapsed)
		})
	}
	icon, tint := a.testGroupMark(group)
	ui.Icon(c, icon).Size(testRowIcon, testRowIcon).Shrink(0).Color(tint)
	ui.Text(c, title).Grow(1).Shrink(1).MinWidth(0).FontSize(12.5).Weight(gfx.WeightSemibold).Color(a.colors.Text).Ellipsis()
	switch {
	case group.failed > 0:
		ui.Text(c, a.text.Tests.CountFailed(group.failed)).Shrink(0).FontSize(small).Color(a.theme.Danger)
	case group.skipped > 0:
		ui.Text(c, a.text.Tests.CountSkipped(group.skipped)).Shrink(0).FontSize(small).Color(a.colors.Subtle)
	}
	a.testRowMenu(c, p, s, element, group.project, group.suite, "", func(actionSurface) {
		suite := group.suite
		c.After(func() { a.openTestSource(p, suite, "") })
	}, group.suite != "")
}

// testRowMenu gives a row its context menu: Jump to Source, which open runs, and Rerun for the
// suite or the case, when the build instance declares a filter for it.
func (a *App) testRowMenu(c ui.C, p *project, s *testState, element ui.Box, projectName, suite, caseName string, open func(actionSurface), canJump bool) {
	filter := "suite"
	if caseName != "" {
		filter = "case"
	}
	canRerun := (caseName != "" || suite != "") && p.canRerunTestFilter(filter)
	if !canJump && !canRerun {
		return
	}
	ui.ContextMenu(c, element, func(menu *ui.MenuItems) {
		menu.WidthRange(180, 280)
		if canJump && menu.Item(i18n.Shared(a.language(), "git.jumpToSource")).Clicked() {
			open(surfaceContextMenu)
		}
		if canRerun && menu.Item(i18n.Shared(a.language(), "native.rerun")).Disabled(s.running).Clicked() {
			c.After(func() {
				a.rerunTestRow(p, projectName, suite, caseName)
			})
		}
	})
}

// canOpenTestCase reports whether a case has somewhere to jump to: the file and line its report
// decoded, or a name Search Everywhere can look for.
func canOpenTestCase(test core.BuildTestCase) bool {
	return test.Path != "" || test.Case != "" || test.Suite != ""
}

// openTestCase opens a case's decoded location, or, when its report carried none, Search
// Everywhere with its name. It runs the open at the next wake, as it moves the editor: Enter on a
// row reaches here in the paint after the key, where c.After keeps nothing.
func (a *App) openTestCase(p *project, test core.BuildTestCase, surface actionSurface) {
	if test.Path != "" {
		a.performed("workspace.tests.open", surface)
		line := 0
		if test.Line != nil && *test.Line > 0 {
			line = *test.Line - 1
		}
		path := resolveTestCasePath(p.root, test.Project, test.Path)
		if last := p.tests.last; last != nil && last.source != nil {
			a.afterKey(func() {
				// The shared opener resolves links before opening a plugin-supplied location.
				opener := pluginPageHost{a: a, project: p}
				if err := opener.OpenFile(path, line+1, 1); err != nil {
					a.operationRejected("tests.openSource", "location_unavailable")
					a.openTestSource(p, test.Suite, test.Case)
				}
			})
		} else {
			a.afterKey(func() { a.openFileAtPosition(p, path, line, 0) })
		}
		return
	}
	if test.Case != "" || test.Suite != "" {
		a.performed("workspace.tests.openSource", surface)
		suite, caseName := test.Suite, test.Case
		a.afterKey(func() { a.openTestSource(p, suite, caseName) })
	}
}

// resolveTestCasePath resolves a test report's file path against the workspace root, falling
// back to the case's subproject directory when the report reported a module-relative path.
func resolveTestCasePath(root, projectPath, testPath string) string {
	if testPath == "" {
		return ""
	}
	rel := filepath.FromSlash(testPath)
	if filepath.IsAbs(rel) {
		return filepath.Clean(rel)
	}
	candidate := filepath.Join(root, rel)
	if projectPath != "" {
		if _, err := os.Stat(candidate); err != nil {
			proj := filepath.FromSlash(projectPath)
			var sub string
			if filepath.IsAbs(proj) {
				sub = filepath.Join(proj, rel)
			} else {
				sub = filepath.Join(root, proj, rel)
			}
			if _, err := os.Stat(sub); err == nil {
				return sub
			}
		}
	}
	return candidate
}

// openTestSource opens Search Everywhere prefilled with the test case or suite name so the
// user can jump to its source even when the test report carries no file path.
func (a *App) openTestSource(p *project, suite, caseName string) {
	if p == nil {
		return
	}
	query := strings.TrimSpace(caseName)
	if query == "" {
		query = strings.TrimSpace(suite)
	}
	if query == "" {
		return
	}
	a.openEverywhereWithQuery(p, query)
}

// testRerunInstance returns the build instance that produced the current test results, or the
// project's default test instance.
func (p *project) testRerunInstance() *buildInstance {
	if p == nil {
		return nil
	}
	if p.tests.last != nil {
		instance := p.buildInstanceByID(p.tests.last.instanceID)
		if instance != nil || p.tests.last.source != nil {
			return instance
		}
	}
	return p.testInstance()
}

func (p *project) canRerunTestFilter(filter string) bool {
	if last := p.tests.last; last != nil && last.source != nil {
		if last.source.Runner != "" {
			return !p.tests.feedback && last.source.Live() && slices.Contains(last.source.Filters, filter)
		}
		if p.tests.feedback && last.source.Live() {
			return false
		}
	}
	return buildTestDeclaresFilter(p.testRerunInstance(), filter)
}

// rerunTestRow runs the selected suite or test case from the Tests result tree when the build
// instance declares support for that filter.
func (a *App) rerunTestRow(p *project, projectName, suite, caseName string) {
	if p == nil || p.tests.running {
		return
	}
	if last := p.tests.last; last != nil && last.source != nil && last.source.Runner != "" {
		filter := "suite"
		if caseName != "" {
			filter = "case"
		}
		if !p.canRerunTestFilter(filter) {
			return
		}
		selection := *last
		selection.suite, selection.caseName = suite, caseName
		if projectName != "" {
			selection.runnerProject = projectName
		}
		a.startTests(p, selection)
		return
	}
	instance := p.testRerunInstance()
	if instance == nil {
		return
	}
	if caseName != "" {
		if !buildTestDeclaresFilter(instance, "case") {
			return
		}
	} else if suite == "" || !buildTestDeclaresFilter(instance, "suite") {
		return
	}
	var projectSel *core.BuildSelection
	var targetSel *core.BuildSelection
	if projectName != "" {
		for _, proj := range instance.Model.Projects {
			if proj.Path == projectName || proj.Name == projectName || proj.DisplayName == projectName || proj.ID == projectName {
				projectSel = buildProjectSelection(proj)
				break
			}
		}
	}
	if projectSel == nil && p.tests.last != nil && p.tests.last.instanceID == instance.ID {
		projectSel = p.tests.last.project
		targetSel = p.tests.last.target
	}
	var selection testSelection
	if p.tests.last != nil && p.tests.last.instanceID == instance.ID {
		selection = *p.tests.last
	}
	if selection.target != nil && selection.project != nil && projectSel != nil && selection.project.Path == projectSel.Path {
		targetSel = selection.target
	}
	selection.instanceID = instance.ID
	selection.project = projectSel
	selection.target = targetSel
	selection.suite = suite
	selection.caseName = caseName
	selection.projects = buildModelProjectPaths(instance.Model)
	a.rerunTestSelection(p, selection)
}

// testStatusMark is the icon and tint of a normalized case status.
func (a *App) testStatusMark(status string) (gfx.Icon, gfx.Color) {
	switch status {
	case "passed":
		return icons.CircleCheck, a.colors.Success
	case "failed":
		return icons.CircleX, a.theme.Danger
	case "error":
		return icons.CircleAlert, a.theme.Danger
	default:
		return icons.Minus, a.colors.Subtle
	}
}

// testOutput shows the tail of a run that failed before reporting results,
// bounded to the same console budget the run kept.
func (a *App) testOutput(c ui.C, p *project) {
	output := &p.tests.output
	if output.empty() {
		return
	}
	ui.Divider(c)
	menu := &outputMenu{key: "testoutput", all: output.all}
	a.outputList(c, p, &p.panels.testOutput, outputScopeTest, a.text.Build.Output, output, output.count()-12, false, menu).Height(140).Shrink(0)
}

// testLiveOutput fills the running Tests body with the live output stream for both
// build-system tests and standalone plugin test runners.
func (a *App) testLiveOutput(c ui.C, p *project) {
	output := &p.tests.output
	if output.empty() {
		return
	}
	menu := &outputMenu{key: "testoutput", all: output.all}
	a.outputList(c, p, &p.panels.testOutput, outputScopeTest, a.text.Build.Output, output, output.count()-12, false, menu).FillWidth().Grow(1).Shrink(1).MinHeight(0)
}
