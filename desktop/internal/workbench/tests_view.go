package workbench

import (
	"context"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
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
func (a *App) testsView(p *project) {
	s := &p.tests
	if !p.build.loaded && !p.build.loading {
		a.loadBuildSystems(p)
	}
	if p.build.loaded && p.remote == nil && !s.declarativeLoaded && !s.declarativeLoading && len(p.declarativeTestProviders()) > 0 {
		a.discoverDeclarativeTests(p)
	}
	instance := p.testInstance()
	hasDeclarativeWorkspace := p.hasDeclarativeWorkspaceTest()
	hasDeclarative := len(s.declarativeItems) > 0 || s.declarativeLoading || (!s.declarativeLoaded && p.remote == nil && len(p.declarativeTestProviders()) > 0)
	// A run the Build window started can be repeated even when no instance offers the
	// workspace scope.
	available := instance != nil || s.last != nil || hasDeclarative
	canRun := instance != nil || s.last != nil || hasDeclarativeWorkspace
	runnerEnded := s.last != nil && s.last.source != nil && s.last.source.Runner != "" && !s.last.source.Live()
	waitingForCallback := s.feedback && s.last != nil && s.last.source != nil && s.last.source.Live()
	ui.Row().Fill().Clip().Background(a.colors.Editor).Children(func() {
		a.testToolbar(p, s, instance, canRun && !runnerEnded && !waitingForCallback, hasDeclarativeWorkspace)
		ui.Divider()
		ui.Part("body")
		ui.Column().FillHeight().Grow(1).Shrink(1).MinWidth(0).Children(func() {
			if runnerEnded {
				ui.Text(a.text.Tests.SessionEnded).FillWidth().Shrink(0).PadX(10).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().EllipsisTooltip(true)
			}
			a.testBody(p, s, available)
		})
	})
}

// testToolbar declares the column of the window's actions: run, or rerun once a run ended, in
// green, and stop, in red, while one runs; and, when the last run was a narrower selection than
// the workspace, a button that runs every test.
func (a *App) testToolbar(p *project, s *testState, instance *buildInstance, available, hasDeclarativeWorkspace bool) {
	t := a.text.Tests
	ui.Column().FillHeight().Shrink(0).Gap(2).Pad(4).Children(func() {
		label, icon := t.Run, icons.Play
		if s.hasResults || s.verdict.ExitCode != nil || s.failed != "" {
			label, icon = t.Rerun, icons.RotateCcw
		}
		ui.Part("rerun")
		if a.runToolButton(label, icon, a.colors.Success, s.running || !available) {
			ui.After(func() {
				if a.project != p || s.running {
					return
				}
				liveAvailable := p.testInstance() != nil || s.last != nil || p.hasDeclarativeWorkspaceTest()
				runnerEnded := s.last != nil && s.last.source != nil && s.last.source.Runner != "" && !s.last.source.Live()
				waitingForCallback := s.feedback && s.last != nil && s.last.source != nil && s.last.source.Live()
				if !liveAvailable || runnerEnded || waitingForCallback {
					return
				}
				a.rerunTests(p)
			})
		}
		ui.Part("stop")
		if a.runToolButton(t.Stop, icons.Square, a.theme.Danger, !s.running || s.stopping) {
			ui.After(func() {
				if a.project == p && s.running && !s.stopping {
					a.stopTests(p)
				}
			})
		}
		// A plugin rerun returns to its session even when it used the default instance.
		showRunAll := false
		if last := s.last; last != nil {
			if instance != nil && (last.source != nil || last.instanceID != instance.ID || last.scope() != "workspace") {
				showRunAll = true
			} else if instance == nil && last.declarative != nil && last.declarative.scope.Kind != "workspace" && hasDeclarativeWorkspace {
				showRunAll = true
			}
		}
		if showRunAll {
			ui.Part("all")
			if a.runToolButton(t.RunAll, icons.ListChecks, a.colors.Text, s.running) {
				ui.After(func() {
					if a.project == p && !s.running {
						a.runTests(p)
					}
				})
			}
		}
	})
}

// testBody declares what the window shows beside its toolbar for the state of the run.
func (a *App) testBody(p *project, s *testState, available bool) {
	t := a.text.Tests
	switch {
	case !available:
		a.panelMessage(t.NoSystems, a.colors.Subtle)
	case s.failed != "":
		ui.Column().FillWidth().Shrink(0).PadX(shellContentPad).PadY(6).Children(func() {
			ui.Paragraph(s.failed, 3).Color(a.theme.Danger)
		})
		a.testOutput(p)
	case s.hasResults:
		a.testSummary(p, s)
		a.testBar(s)
		if len(s.groups) == 0 {
			if !s.output.empty() {
				a.testLiveOutput(p)
			}
			return
		}
		a.testPanes(p, s)
	case s.running:
		a.testRunningSummary(s)
		ui.Progress(0).Indeterminate().FillWidth().Height(testBarHeight).Shrink(0)
		if !s.output.empty() {
			a.testLiveOutput(p)
		} else if s.verdict.ExitCode != nil {
			a.testOutput(p)
			return
		} else {
			a.panelMessage(t.ResultsAfterRun, a.colors.Subtle)
		}
	default:
		if s.declarativeLoading {
			a.testDeclarativeLoading(s)
			return
		}
		if s.status != "" {
			a.testRunningSummary(s)
		}
		if len(s.declarativeItems) > 0 {
			a.testDeclarativeList(p, s)
			return
		}
		a.panelMessage(t.Empty, a.colors.Subtle)
	}
}

// testRunningSummary is the line of a run in progress, or of one that ended without results: its
// status, with a spinner while it runs.
func (a *App) testRunningSummary(s *testState) {
	ui.Row().FillWidth().Height(panelHeaderHeight - 2).Shrink(0).Items(ui.Center).Gap(8).PadX(10).Children(func() {
		if s.running {
			ui.Spinner().Size(testRowIcon, testRowIcon).Shrink(0)
		}
		ui.Text(s.status).Shrink(1).MinWidth(0).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis()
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
func (a *App) testSummary(p *project, s *testState) {
	t := a.text.Tests
	summary := s.results.Summary
	icon, tint := a.testVerdictMark(s.verdict)
	ui.Row().FillWidth().Height(panelHeaderHeight - 2).Shrink(0).Items(ui.Center).Gap(8).PadX(10).Children(func() {
		ui.Icon(icon).Size(16, 16).Shrink(0).Color(tint)
		// The verdict is a short phrase and keeps its width. The counts give way before it does:
		// in a narrow window they are cut off while the verdict stays whole. The spacer pushes
		// the switches to the right edge.
		ui.Text(s.status).Shrink(0).FontSize(a.theme.Metrics.FontSizeS + 0.5).Weight(gfx.WeightSemibold).Color(tint)
		if len(s.groups) == 0 && summary.Total == 0 {
			return
		}
		ui.Part("counts")
		ui.Row().Shrink(1).MinWidth(0).Items(ui.Center).Gap(8).Clip().Children(func() {
			small := a.theme.Metrics.FontSizeS
			if failed := summary.Failed + summary.Errors; failed > 0 {
				ui.Text(t.CountFailed(failed)).Shrink(0).FontSize(small).Weight(gfx.WeightSemibold).Color(a.theme.Danger)
			}
			ui.Text(t.CountPassed(summary.Passed)).Shrink(0).FontSize(small).Color(a.colors.Subtle)
			if summary.Skipped > 0 {
				ui.Text(t.CountSkipped(summary.Skipped)).Shrink(0).FontSize(small).Color(a.colors.Subtle)
			}
			ui.Text(t.CountTotal(summary.Total)).Shrink(0).FontSize(small).Color(a.colors.Subtle)
		})
		ui.Spacer()
		a.testOptions(p, s)
	})
}

// testOptions declares the switches of the summary line: whether passed and skipped tests are
// shown, the sort order, and expanding or collapsing every suite. A filter or a fold keeps
// across runs; a click changes the rows after the frame that took it.
func (a *App) testOptions(p *project, s *testState) {
	t := a.text.Tests
	ui.Part("options")
	ui.Row().Shrink(0).Items(ui.Center).Gap(4).Children(func() {
		showPassed := !s.hidePassed
		ui.Part("passed")
		if a.runToolSwitch(t.ShowPassed, icons.CircleCheck, a.colors.Success, showPassed) {
			ui.After(func() {
				if a.project != p {
					return
				}
				a.performed("tests.filter.passed", surfaceButton)
				s.hidePassed = !s.hidePassed
				s.rebuildRows()
				s.revealSelection(testRevealNear)
			})
		}
		showSkipped := !s.hideSkipped
		ui.Part("skipped")
		if a.runToolSwitch(t.ShowSkipped, icons.CircleSlash, a.colors.Subtle, showSkipped) {
			ui.After(func() {
				if a.project != p {
					return
				}
				a.performed("tests.filter.skipped", surfaceButton)
				s.hideSkipped = !s.hideSkipped
				s.rebuildRows()
				s.revealSelection(testRevealNear)
			})
		}
		ui.Part("separator")
		ui.Column().Width(1).Height(14).Background(a.colors.Line).Shrink(0).Margin(4)
		ui.Part("sort")
		sortButton, clicked := a.toolIconButton(t.SortBy(a.testSortLabel(s.order)), icons.ArrowUpDown, s.sortOpen || s.order != testSortReport, false)
		if clicked {
			ui.After(func() {
				if a.project == p {
					s.sortOpen = !s.sortOpen
				}
			})
		}
		if s.sortOpen {
			a.testSortMenu(p, s, sortButton)
		}
		ui.Part("expand")
		if _, clicked := a.toolIconButton(t.ExpandAll, icons.ChevronsUpDown, false, false); clicked {
			ui.After(func() {
				if a.project != p {
					return
				}
				a.performed("tests.expandAll", surfaceButton)
				s.setAllCollapsed(false)
			})
		}
		ui.Part("collapse")
		if _, clicked := a.toolIconButton(t.CollapseAll, icons.ChevronsDownUp, false, false); clicked {
			ui.After(func() {
				if a.project != p {
					return
				}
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
func (a *App) testSortMenu(p *project, s *testState, anchor ui.Box) {
	open := true
	ui.Menu(anchor, &open, func(menu *ui.MenuItems) {
		for _, order := range []testSort{testSortReport, testSortName, testSortDuration} {
			if menu.Item(a.testSortLabel(order)).Chosen(s.order == order).Clicked() {
				ui.After(func() {
					if a.project != p {
						return
					}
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
func (a *App) testBar(s *testState) {
	summary := s.results.Summary
	passed, failed, skipped := float32(summary.Passed), float32(summary.Failed+summary.Errors), float32(summary.Skipped)
	total := passed + failed + skipped
	ui.Row().FillWidth().Height(testBarHeight).Shrink(0).Background(a.colors.Line).Draw(func(dc *ui.DrawContext) {
		if total <= 0 {
			switch {
			case s.verdict.Success:
				dc.Canvas.Rounded(dc.Rect, 0, dc.Fade(a.colors.Success))
			case s.verdict.Outcome == "exitedWithError", s.verdict.Outcome == "testsFailed":
				dc.Canvas.Rounded(dc.Rect, 0, dc.Fade(a.theme.Danger))
			}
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
func (a *App) testPanes(p *project, s *testState) {
	ui.Part("frame")
	ui.Container().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
		var list, detail ui.Box
		if ui.AtLeast(ui.Width(testSideWidth)) {
			split := &p.panels.testSide
			a.splitRatio("tests.side", split, testSideRatio)
			ui.Row().Fill().Clip().Children(func() {
				ui.Part("list")
				list = ui.Column().Children(func() { a.testTree(p, s) })
				ui.Splitter(split).Mins(testTreeMinWidth, testDetailMinWidth).Label(a.text.Panel.Resize)
				ui.Part("detail")
				detail = ui.Column().Children(func() { a.testDetail(p, s) })
			})
			list.FillHeight().MinWidth(testTreeMinWidth).Shrink(1)
			detail.Fill().MinWidth(testDetailMinWidth)
			return
		}
		split := &p.panels.testStack
		a.splitRatio("tests.stack", split, testStackRatio)
		ui.Column().Fill().Clip().Children(func() {
			ui.Part("list")
			list = ui.Column().Children(func() { a.testTree(p, s) })
			ui.Splitter(split).Mins(testTreeMinHeight, testDetailMinHeight).Label(a.text.Panel.Resize)
			ui.Part("detail")
			detail = ui.Column().Children(func() { a.testDetail(p, s) })
		})
		list.FillWidth().MinHeight(testTreeMinHeight).Shrink(1)
		detail.Fill().MinHeight(testDetailMinHeight)
	})
}

// testTree declares the grouped result rows as a list that holds only the rows on screen. A
// click selects a row, a double click or Enter opens a case's source or folds a suite, and the
// list scrolls to the selection a finished run or a change of the filters asked for.
func (a *App) testTree(p *project, s *testState) {
	if len(s.rows) == 0 {
		a.gitEmpty(a.text.Tests.NoneShown)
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
	ui.List(list, len(s.rows), func(row ui.ListRow) {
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
// unfolds.
func (a *App) submitTestRow(p *project, s *testState, row testRow) {
	if row.header() {
		group := row.group
		ui.After(func() {
			if a.project != p || group < 0 || group >= len(s.groups) {
				return
			}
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
		ui.After(func() {
			if a.project == p {
				s.selectRow(index, true, testRevealNone)
			}
		})
	}
	small := a.theme.Metrics.FontSizeS
	if spec.header() {
		a.testSuiteRow(p, s, row, element, small)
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
	name := a.sidebarName(row.ID, row.Index == s.selectedRow)
	name.Height, name.Style.Size = testRowHeight, 12.5
	if _, _, skipped := testStatusClass(test.Status); skipped {
		name.Style.Color = a.colors.Subtle
	}
	sidebarNameSlot().Grow(1).Children(func() { name.Label(test.Case) })
	ui.Icon(icon).Size(testRowIcon, testRowIcon).Shrink(0).Color(tint)
	if test.DurationMillis != nil {
		ui.Text(formatTestDuration(int(*test.DurationMillis))).Shrink(0).FontSize(small).Color(a.colors.Subtle)
	}
	a.testRowMenu(p, s, element, test.Project, test.Suite, test.Case, func(surface actionSurface) {
		a.openTestCase(p, test, surface)
	}, canOpenTestCase(test))
}

// testSuiteRow declares a suite's row: its fold, its mark, its name and the failures or skips it
// holds. The fold is a button of its own, so a click on it does not move the selection.
func (a *App) testSuiteRow(p *project, s *testState, row ui.ListRow, element ui.Box, small float32) {
	spec := s.rows[row.Index]
	group := &s.groups[spec.group]
	key := testGroupKey(group.project, group.suite)
	collapsed := s.collapsed[key]
	title := testGroupTitle(group.project, group.suite)
	ui.Part("fold")
	chevron := icons.ChevronDown
	if collapsed {
		chevron = icons.ChevronRight
	}
	expanded := !collapsed
	button := ui.DisclosureBase(&expanded, title).
		Size(16, 16).Shrink(0).Radius(3).
		Hover(ui.Look{}.Background(a.colors.Active)).
		Focus(ui.Look{}.Ring(2, a.theme.Ring))
	button.Children(func() {
		ui.Icon(chevron).Size(12, 12).Color(a.colors.Subtle)
	})
	if button.Changed() {
		index := spec.group
		wantCollapsed := !expanded
		ui.After(func() {
			if a.project != p {
				return
			}
			a.performed("tests.fold", surfaceButton)
			s.setCollapsed(index, wantCollapsed)
		})
	}
	icon, tint := a.testGroupMark(group)
	ui.Icon(icon).Size(testRowIcon, testRowIcon).Shrink(0).Color(tint)
	name := a.sidebarName(row.ID, row.Index == s.selectedRow)
	name.Height, name.Style.Size, name.Style.Weight = testRowHeight, 12.5, gfx.WeightSemibold
	sidebarNameSlot().Grow(1).Children(func() { name.Label(title) })
	switch {
	case group.failed > 0:
		ui.Text(a.text.Tests.CountFailed(group.failed)).Shrink(0).FontSize(small).Color(a.theme.Danger)
	case group.skipped > 0:
		ui.Text(a.text.Tests.CountSkipped(group.skipped)).Shrink(0).FontSize(small).Color(a.colors.Subtle)
	}
	a.testRowMenu(p, s, element, group.project, group.suite, "", func(actionSurface) {
		suite := group.suite
		ui.After(func() {
			if a.project == p {
				a.openTestSource(p, suite, "")
			}
		})
	}, group.suite != "")
}

// testRowMenu gives a row its context menu: Jump to Source, which open runs, and Rerun for the
// suite or the case, when the build instance declares a filter for it.
func (a *App) testRowMenu(p *project, s *testState, element ui.Box, projectName, suite, caseName string, open func(actionSurface), canJump bool) {
	filter := "suite"
	if caseName != "" {
		filter = "case"
	}
	canRerun := (caseName != "" || suite != "") && p.canRerunTestFilter(filter)
	if !canJump && !canRerun {
		return
	}
	ui.ContextMenu(element, func(menu *ui.MenuItems) {
		menu.WidthRange(180, 280)
		if canJump && menu.Item(i18n.Shared(a.language(), "git.jumpToSource")).Clicked() {
			open(surfaceContextMenu)
		}
		if canRerun && menu.Item(i18n.Shared(a.language(), "native.rerun")).Disabled(s.running).Clicked() {
			ui.After(func() {
				if a.project == p {
					a.rerunTestRow(p, projectName, suite, caseName)
				}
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
// Everywhere with its name. It runs the open after the frame, as it moves the editor.
func (a *App) openTestCase(p *project, test core.BuildTestCase, surface actionSurface) {
	if test.Path != "" {
		a.performed("workspace.tests.open", surface)
		line := 0
		if test.Line != nil && *test.Line > 0 {
			line = *test.Line - 1
		}
		path := resolveTestCasePath(p.root, test.Project, test.Path)
		if last := p.tests.last; last != nil && last.source != nil {
			// The scoped opener waits for the UI to accept the navigation.
			// Resolve the plugin's path on a worker, never on that UI thread.
			opener := pluginPageHost{a: a, project: p, plugins: a.plugins, workspace: p.pluginContext, tool: pluginservice.ToolWindow{PluginID: last.source.PluginID()}, maximumFileBytes: int64(a.searchPreferences.MaxFileBytes)}
			a.background(p, remoteReadTimeout, func(ctx context.Context) func(*App) {
				if err := opener.OpenFile(ctx, path, line+1, 1); err != nil {
					return func(a *App) {
						if a.project == p && p.pluginContext == opener.workspace {
							a.operationRejected("tests.openSource", "location_unavailable")
							a.openTestSource(p, test.Suite, test.Case)
						}
					}
				}
				return nil
			})
		} else {
			ui.After(func() { a.openFileAtPosition(p, path, line, 0) })
		}
		return
	}
	if test.Case != "" || test.Suite != "" {
		a.performed("workspace.tests.openSource", surface)
		suite, caseName := test.Suite, test.Case
		ui.After(func() { a.openTestSource(p, suite, caseName) })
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
	if p == nil || a.project != p || p.tests.running {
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

// testOutput shows the tail of a run without structured results,
// bounded to the same console budget the run kept.
func (a *App) testOutput(p *project) {
	output := &p.tests.output
	if output.empty() {
		return
	}
	ui.Divider()
	menu := &outputMenu{key: "testoutput", all: output.all}
	a.outputList(p, &p.panels.testOutput, outputScopeTest, a.text.Build.Output, output, output.count()-12, false, menu).Height(140).Shrink(0)
}

// testLiveOutput fills the running Tests body with the live output stream for both
// build-system tests and standalone plugin test runners.
func (a *App) testLiveOutput(p *project) {
	output := &p.tests.output
	if output.empty() {
		return
	}
	menu := &outputMenu{key: "testoutput", all: output.all}
	a.outputList(p, &p.panels.testOutput, outputScopeTest, a.text.Build.Output, output, output.count()-12, false, menu).FillWidth().Grow(1).Shrink(1).MinHeight(0)
}
