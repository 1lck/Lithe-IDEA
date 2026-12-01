package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// testRowHeight is the height of a suite header and of a case row.
const testRowHeight = 24

// testsView declares the Tests tool window: one test run (the workspace, or the
// project, target or test the Build window chose), its bounded result tree and the
// failure location each decoded case carries.
func (a *App) testsView(c ui.C, p *project) {
	t := a.text.Tests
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
	ui.Column(c).Fill().Background(a.colors.Editor).Children(func() {
		ui.Row(c).FillWidth().Height(panelHeaderHeight).Shrink(0).Items(ui.Center).Gap(6).PadX(8).Children(func() {
			label := t.Run
			if s.hasResults || s.failed != "" {
				label = t.Rerun
			}
			if ui.Button(c, label).Disabled(s.running || waitingForCallback || !available || runnerEnded).Clicked() {
				a.rerunTests(p)
			}
			// A plugin rerun returns results to its owner, even when it selected the default instance.
			if last := s.last; instance != nil && last != nil && (last.source != nil || last.instanceID != instance.ID || last.scope() != "workspace") {
				if ui.Button(c, t.RunAll).Ghost().Disabled(s.running).Clicked() {
					a.runTests(p)
				}
			}
			if s.running {
				if ui.Button(c, t.Stop).Outline().Disabled(s.stopping).Clicked() {
					a.stopTests(p)
				}
			}
			ui.Spacer(c)
			if runnerEnded {
				ui.Text(c, t.SessionEnded).Shrink(1).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().EllipsisTooltip(true)
			} else if !s.hasResults && s.status != "" {
				ui.Text(c, s.status).Shrink(1).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis()
			}
		})
		ui.Divider(c)
		if !available {
			a.panelMessage(c, t.NoSystems, a.colors.Subtle)
			return
		}
		if s.failed != "" {
			ui.Column(c).FillWidth().Shrink(0).PadX(shellContentPad).PadY(6).Children(func() {
				ui.Paragraph(c, s.failed, 3).Color(a.theme.Danger)
			})
			a.testOutput(c, p)
			return
		}
		if s.hasResults {
			a.testSummary(c, s)
		} else if s.running {
			if s.last != nil && s.last.source != nil && s.last.source.Runner != "" {
				a.testOutput(c, p)
			}
			a.panelMessage(c, t.Running, a.colors.Subtle)
			return
		} else {
			a.panelMessage(c, t.Empty, a.colors.Subtle)
			return
		}
		a.testTree(c, p, s)
	})
}

// testSummary is the one-line outcome Core derived, with the counts the decoded
// report reported. It never invents a duration or a total.
func (a *App) testSummary(c ui.C, s *testState) {
	color := a.colors.Subtle
	switch s.verdict.Outcome {
	case "passed":
		color = a.colors.Success
	case "testsFailed", "exitedWithError":
		color = a.theme.Danger
	}
	ui.Row(c).FillWidth().Height(28).Shrink(0).Items(ui.Center).Gap(8).PadX(8).Children(func() {
		ui.Text(c, s.status).Grow(1).Shrink(1).FontSize(a.theme.Metrics.FontSizeS).Color(color).Ellipsis()
		summary := s.results.Summary
		ui.Text(c, a.text.Tests.Summary(summary.Passed, summary.Failed, summary.Skipped)).
			Shrink(0).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
	})
	ui.Divider(c)
}

// testRowName is the heading of a suite row: its suite, under its project.
func testRowName(spec testRow) string {
	name := spec.suite
	if name == "" {
		name = spec.project
	} else if spec.project != "" {
		name = spec.project + " / " + name
	}
	return name
}

// testTree declares the grouped result rows as a list that holds only the rows
// on screen. A suite heading stays at the top while its cases scroll under it.
func (a *App) testTree(c ui.C, p *project, s *testState) {
	list := &p.panels.testResults
	list.Header = func(i int) bool { return s.rows[i].header }
	list.Label = func(i int) string {
		spec := s.rows[i]
		if spec.header {
			return testRowName(spec)
		}
		if spec.index < 0 || spec.index >= len(s.results.Tests) {
			return ""
		}
		return s.results.Tests[spec.index].Case
	}
	ui.List(c, list, len(s.rows), func(row ui.ListRow) {
		a.testRow(row, p, s)
	}).Scrollbars().Label(a.text.Tests.Summary(s.results.Summary.Passed, s.results.Summary.Failed, s.results.Summary.Skipped)).
		FillWidth().Grow(1).Shrink(1).MinHeight(0)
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
		selection.runnerProject = projectName
		if projectName == "" {
			selection.runnerProject = last.source.Project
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

// testRow declares one suite header or case. A case with a decoded location opens that file and
// line when clicked; one without a decoded location opens Search Everywhere for its case/suite,
// and both offer Jump to Source and Rerun in their context menus.
func (a *App) testRow(row ui.ListRow, p *project, s *testState) {
	c := row.C
	spec := s.rows[row.Index]
	if spec.header {
		name := testRowName(spec)
		element := row.Element.Height(testRowHeight).PadX(10).Items(ui.Center).Gap(6).Background(a.colors.Editor)
		canJump := spec.suite != ""
		canRerun := spec.suite != "" && p.canRerunTestFilter("suite")
		if canJump || canRerun {
			element = element.HitWith(ui.ID(c.Part("header")), name, gfx.HitOptions{SkipFocus: true})
		}
		ui.Text(c, name).Grow(1).Shrink(1).FontSize(12.5).Bold().Color(a.colors.Text).Ellipsis()
		if canJump || canRerun {
			ui.ContextMenu(c, element, func(menu *ui.MenuItems) {
				menu.WidthRange(180, 280)
				if canJump && menu.Item(i18n.Shared(a.language(), "git.jumpToSource")).Clicked() {
					suite := spec.suite
					c.After(func() {
						a.performed("workspace.tests.openSource", surfaceContextMenu)
						a.openTestSource(p, suite, "")
					})
				}
				if canRerun && menu.Item(i18n.Shared(a.language(), "native.rerun")).Disabled(s.running).Clicked() {
					projectName, suite := spec.project, spec.suite
					c.After(func() {
						a.rerunTestRow(p, projectName, suite, "")
					})
				}
			})
		}
		return
	}
	if spec.index < 0 || spec.index >= len(s.results.Tests) {
		return
	}
	test := s.results.Tests[spec.index]
	icon, tint := a.testStatusMark(test.Status)
	position := ""
	if test.Path != "" {
		position = test.Path
		if test.Line != nil {
			position += ":" + strconv.Itoa(*test.Line)
		}
	}
	element := row.Element.Height(testRowHeight).PadX(10).Items(ui.Center).Gap(6).Hover(ui.Look{}.Background(a.colors.Hover))
	hasLocation := test.Path != ""
	hasSymbol := test.Case != "" || test.Suite != ""
	switch {
	case hasLocation && (test.Status == "failed" || test.Status == "error"):
		element.Tooltip(a.text.Tests.OpenLocation)
	case hasLocation || hasSymbol:
		element.Tooltip(i18n.Shared(a.language(), "git.jumpToSource"))
	}
	ui.Icon(c, icon).Size(14, 14).Shrink(0).Color(tint)
	ui.Text(c, test.Case).Grow(1).Shrink(1).FontSize(12.5).Color(a.colors.Text).Ellipsis()
	if test.Message != "" {
		ui.Text(c, test.Message).Shrink(1).FontSize(11.5).Color(a.theme.Danger).Ellipsis().MaxWidth(320)
	}
	if test.DurationMillis != nil {
		ui.Text(c, formatTestDuration(int(*test.DurationMillis))).Shrink(0).FontSize(11.5).Color(a.colors.Subtle)
	}
	if position != "" {
		ui.Text(c, position).Shrink(1).FontSize(11.5).Color(a.colors.Subtle).Ellipsis().MaxWidth(220)
	}
	openCase := func(surface actionSurface) {
		if hasLocation {
			a.performed("workspace.tests.open", surface)
			line := 0
			if test.Line != nil && *test.Line > 0 {
				line = *test.Line - 1
			}
			path := resolveTestCasePath(p.root, test.Project, test.Path)
			if s.last != nil && s.last.source != nil {
				c.After(func() {
					// The shared opener resolves links on disk before opening a plugin-supplied location.
					opener := pluginPageHost{a: a, project: p}
					if err := opener.OpenFile(path, line+1, 1); err != nil {
						a.operationRejected("tests.openSource", "location_unavailable")
						a.openTestSource(p, test.Suite, test.Case)
					}
				})
			} else {
				c.After(func() { a.openFileAtPosition(p, path, line, 0) })
			}
			return
		}
		if hasSymbol {
			a.performed("workspace.tests.openSource", surface)
			suite, caseName := test.Suite, test.Case
			c.After(func() { a.openTestSource(p, suite, caseName) })
		}
	}
	if (hasLocation || hasSymbol) && element.Clicked() {
		openCase(surfaceButton)
	}
	canJump := hasLocation || hasSymbol
	canRerun := test.Case != "" && p.canRerunTestFilter("case")
	if canJump || canRerun {
		ui.ContextMenu(c, element, func(menu *ui.MenuItems) {
			menu.WidthRange(180, 280)
			if canJump && menu.Item(i18n.Shared(a.language(), "git.jumpToSource")).Clicked() {
				openCase(surfaceContextMenu)
			}
			if canRerun && menu.Item(i18n.Shared(a.language(), "native.rerun")).Disabled(s.running).Clicked() {
				projectName, suite, caseName := test.Project, test.Suite, test.Case
				c.After(func() {
					a.rerunTestRow(p, projectName, suite, caseName)
				})
			}
		})
	}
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
