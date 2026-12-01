package workbench

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// testMessageMaxBytes bounds the failure text the detail pane lays out. Core bounds a decoded
// message already; the pane keeps its own ceiling so a future change there cannot make one frame
// shape an unbounded paragraph.
const testMessageMaxBytes = 16 << 10

// testDetail declares the pane beside the result tree: the case or suite selected, what Core
// decoded for it, and the actions that act on it. It shows nothing the report did not carry: no
// output, stack or diff of its own.
func (a *App) testDetail(c ui.C, p *project, s *testState) {
	if s.selectedGroup < 0 || s.selectedGroup >= len(s.groups) {
		a.gitEmpty(c, a.text.Tests.SelectToSee)
		return
	}
	group := &s.groups[s.selectedGroup]
	if s.selectedCase >= 0 && s.selectedCase < len(s.results.Tests) {
		a.testCaseDetail(c, p, s, s.results.Tests[s.selectedCase])
		return
	}
	a.testSuiteDetail(c, p, s, group)
}

// testStatusLabel names a normalized case status.
func (a *App) testStatusLabel(status string) string {
	t := a.text.Tests
	switch status {
	case "passed":
		return t.CasePassed
	case "failed":
		return t.CaseFailed
	case "error":
		return t.CaseError
	}
	return t.CaseSkipped
}

// testLocation is the file and line a case's report decoded, as the link shows them; empty when
// the report carried no file.
func testLocation(test core.BuildTestCase) string {
	if test.Path == "" {
		return ""
	}
	if test.Line != nil && *test.Line > 0 {
		return test.Path + ":" + strconv.Itoa(*test.Line)
	}
	return test.Path
}

// boundTestMessage cuts a failure text to the ceiling at a rune boundary and trims the blank
// lines around it.
func boundTestMessage(message string) string {
	message = strings.TrimSpace(message)
	if len(message) <= testMessageMaxBytes {
		return message
	}
	cut := testMessageMaxBytes
	for cut > 0 && !utf8.RuneStart(message[cut]) {
		cut--
	}
	return message[:cut] + "…"
}

// testCaseDetail declares one case: its status, name and suite, the location the report named,
// the failure message, and the actions to open its source or rerun it.
func (a *App) testCaseDetail(c ui.C, p *project, s *testState, test core.BuildTestCase) {
	t := a.text.Tests
	icon, tint := a.testStatusMark(test.Status)
	ui.Column(c).Fill().Clip().Children(func() {
		ui.Column(c.Part("head")).FillWidth().Shrink(0).Gap(2).PadX(12).PadY(8).Children(func() {
			ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
				ui.Icon(c, icon).Size(16, 16).Shrink(0).Color(tint)
				ui.Text(c, test.Case).Grow(1).Shrink(1).MinWidth(0).FontSize(a.theme.Metrics.FontSizeS + 1).Weight(gfx.WeightSemibold).Color(a.colors.Text).Ellipsis()
				ui.Text(c, a.testStatusLabel(test.Status)).Shrink(0).FontSize(a.theme.Metrics.FontSizeS).Color(tint)
				if test.DurationMillis != nil {
					ui.Text(c, formatTestDuration(int(*test.DurationMillis))).Shrink(0).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
				}
			})
			if title := testGroupTitle(test.Project, test.Suite); title != "" {
				ui.Text(c, title).FillWidth().FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis()
			}
			if location := testLocation(test); location != "" {
				if ui.Button(c.Part("location"), location).Link().Small().Clicked() {
					a.openTestCase(c, p, test, surfaceButton)
				}
			}
		})
		ui.Divider(c)
		ui.Scroll(c.Part("message")).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).Pad(12).Children(func() {
			if message := boundTestMessage(test.Message); message != "" {
				ui.Paragraph(c, message, 0).FillWidth().Mono().FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text)
				return
			}
			empty := t.NoMessage
			if test.Status == "passed" {
				empty = t.PassedNoMessage
			}
			ui.Paragraph(c, empty, 0).FillWidth().FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		})
		ui.Divider(c)
		a.testDetailActions(c, p, s, test.Project, test.Suite, test.Case, test.Status != "passed" && canOpenTestCase(test), func() {
			a.openTestCase(c, p, test, surfaceButton)
		})
	})
}

// testSuiteDetail declares one suite: its counts and the sum of its durations, with the actions
// to look for its source or rerun it.
func (a *App) testSuiteDetail(c ui.C, p *project, s *testState, group *testGroup) {
	t := a.text.Tests
	icon, tint := a.testGroupMark(group)
	small := a.theme.Metrics.FontSizeS
	ui.Column(c).Fill().Clip().Children(func() {
		ui.Column(c.Part("head")).FillWidth().Shrink(0).Gap(4).PadX(12).PadY(8).Children(func() {
			ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
				ui.Icon(c, icon).Size(16, 16).Shrink(0).Color(tint)
				ui.Text(c, testGroupTitle(group.project, group.suite)).Grow(1).Shrink(1).MinWidth(0).FontSize(small + 1).Weight(gfx.WeightSemibold).Color(a.colors.Text).Ellipsis()
			})
			ui.Row(c.Part("counts")).FillWidth().Gap(10).Clip().Children(func() {
				if group.failed > 0 {
					ui.Text(c, t.CountFailed(group.failed)).Shrink(0).FontSize(small).Color(a.theme.Danger)
				}
				ui.Text(c, t.CountPassed(group.passed)).Shrink(0).FontSize(small).Color(a.colors.Subtle)
				if group.skipped > 0 {
					ui.Text(c, t.CountSkipped(group.skipped)).Shrink(0).FontSize(small).Color(a.colors.Subtle)
				}
				if group.millis > 0 {
					ui.Text(c, formatTestDuration(int(group.millis))).Shrink(0).FontSize(small).Color(a.colors.Subtle)
				}
			})
		})
		ui.Divider(c)
		ui.Column(c).Grow(1).Shrink(1).MinHeight(0)
		ui.Divider(c)
		a.testDetailActions(c, p, s, group.project, group.suite, "", group.suite != "", func() {
			suite := group.suite
			c.After(func() { a.openTestSource(p, suite, "") })
		})
	})
}

// testDetailActions declares the pane's footer: Jump to Source, and Rerun for the case or the
// suite when the build instance declares a filter for it and no run is under way.
func (a *App) testDetailActions(c ui.C, p *project, s *testState, projectName, suite, caseName string, canJump bool, jump func()) {
	t := a.text.Tests
	filter, label := "suite", t.RerunSuite
	if caseName != "" {
		filter, label = "case", t.RerunCase
	}
	canRerun := (caseName != "" || suite != "") && p.canRerunTestFilter(filter)
	if !canJump && !canRerun {
		return
	}
	ui.Row(c.Part("actions")).FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadX(12).PadY(6).Children(func() {
		if canJump && ui.Button(c.Part("jump"), i18n.Shared(a.language(), "git.jumpToSource")).Small().Clicked() {
			jump()
		}
		if canRerun && ui.Button(c.Part("rerun"), label).Small().Disabled(s.running).Clicked() {
			c.After(func() { a.rerunTestRow(p, projectName, suite, caseName) })
		}
	})
}
