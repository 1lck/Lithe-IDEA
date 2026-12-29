package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

// testsPanelManifest is a declarative build system whose only purpose is a
// workspace test command. Core validates it, plans the command and decodes the
// JUnit report; the host only runs the plan and presents the decoded tree.
const testsPanelManifest = `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.tests-panel",
  "displayName": "Tests Panel Fixture",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"buildSystems": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["process.build"],
  "activationEvents": ["onBuildSystem:fixture-tests"],
  "languages": [],
  "buildSystems": [{
    "id": "fixture-tests",
    "displayName": "Fixture Tests",
    "detection": {"markers": ["fixture.test"]},
    "invocation": {"executables": [{"kind": "projectFile", "path": "run-tests.exe"}]},
    "test": {
      "scopes": ["workspace"],
      "arguments": ["-test.run=^TestFixtureTestRunner$"],
      "results": {"decoder": "junitXml", "reports": ["reports/*.xml"]}
    }
  }]
}`

// TestFixtureTestRunner is the test process the fixture build system starts.
// The workbench copies the test binary into the fixture workspace and Core plans
// this test as the process arguments, so the whole run is a real process. Under
// an ordinary suite run the marker file is absent and the test skips.
func TestFixtureTestRunner(t *testing.T) {
	if _, err := os.Stat("fixture.test"); err != nil {
		t.Skip("not the fixture test workspace")
	}
	if _, err := os.Stat("block.marker"); err == nil {
		// This process exists so the host can stop it. The parent test waits on
		// the observable run state, never on this sleep.
		time.Sleep(10 * time.Minute)
		return
	}
	if err := os.MkdirAll("reports", 0o700); err != nil {
		t.Fatal(err)
	}
	report := `<?xml version="1.0" encoding="UTF-8"?>
<testsuite name="FixtureSuite">
  <testcase classname="FixtureSuite" name="passes" time="0.010"/>
  <testcase classname="FixtureSuite" name="fails" time="0.020" file="tests/fixture_test.go" line="3">
    <failure message="expected 2, got 3">trace</failure>
  </testcase>
</testsuite>`
	if err := os.WriteFile(filepath.Join("reports", "fixture.xml"), []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}
}

// testsHarness installs the fixture plugin into an isolated plugin root and
// marks it enabled without the user installation or trust flow.
func testsHarness(t *testing.T) *harness {
	t.Helper()
	return testsHarnessWithManifest(t, testsPanelManifest)
}

func testsHarnessWithManifest(t *testing.T, manifest string) *harness {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	preferences := store.At(dir)
	pluginRoot := t.TempDir()
	installTestsPanelManifest(t, pluginRoot, manifest)
	if err := pluginstate.New(preferences).SetEnabled("dev.lithe.test.tests-panel", true); err != nil {
		t.Fatal(err)
	}
	return newHarnessWithOptions(t, Options{
		Kernel:       &testKernel{Client: core.NewClient()},
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        preferences,
		Languages:    []string{"zh-Hans"},
	})
}

func installTestsPanelPlugin(t *testing.T, pluginRoot string) {
	t.Helper()
	installTestsPanelManifest(t, pluginRoot, testsPanelManifest)
}
func installTestsPanelManifest(t *testing.T, pluginRoot, manifest string) {
	t.Helper()
	installed := filepath.Join(pluginRoot, "dev.lithe.test.tests-panel", "1.0.0")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
}

// installTestRunner links the running test binary into the fixture workspace.
// Invoking it with Core's planned -test.run argument starts the helper above.
func installTestRunner(t *testing.T, root string) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "run-tests.exe")
	if err := os.Symlink(executable, link); err != nil {
		// Windows without symlink permission: copy the binary and keep it
		// executable enough for the platform's process launcher.
		data, readErr := os.ReadFile(executable)
		if readErr != nil {
			t.Fatalf("symlink runner: %v; read runner: %v", err, readErr)
		}
		if writeErr := os.WriteFile(link, data, 0o755); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
}

// openTestsPanel opens the project and the Tests tool window, then lets the
// detection and model steps chain until the panel has an instance.
func openTestsPanel(t *testing.T, h *harness, root string) *project {
	t.Helper()
	h.open(root)
	h.app.reduceChrome(core.ToggleChrome(itemTests))
	for range 4 {
		h.settle()
	}
	p := h.app.project
	if p == nil {
		t.Fatal("the project did not open")
	}
	return p
}

// clickRun starts the fixture run through the real button. It does not wait
// for every task, because the blocking fixture stays running by design.
func clickRun(t *testing.T, h *harness) {
	t.Helper()
	at := center(h.pageHit(h.app.text.Tests.Run).Bounds)
	if err := h.driver.Click(at.X, at.Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

// awaitTestRun pumps frames until the run finished, bounded by the deadline.
func awaitTestRun(t *testing.T, h *harness, p *project) {
	t.Helper()
	awaitStateWithin(t, h, 30*time.Second, "the test run to finish", func() bool {
		return !p.tests.running && (p.tests.hasResults || p.tests.failed != "")
	})
}

func TestTestsPanelRunsFixtureAndOpensFailureLocation(t *testing.T) {
	h := testsHarness(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "fixture.test"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "tests"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tests", "fixture_test.go"), []byte("package fixture\n\nfunc TestFails() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	installTestRunner(t, root)
	p := openTestsPanel(t, h, root)
	if p.testInstance() == nil {
		t.Fatalf("the Tests panel did not detect the fixture instance: %+v", p.build.instances)
	}

	clickRun(t, h)
	awaitTestRun(t, h, p)
	if p.tests.failed != "" {
		t.Fatalf("the run failed: %s", p.tests.failed)
	}
	if !p.tests.hasResults || p.tests.verdict.Outcome != "testsFailed" {
		t.Fatalf("verdict = %+v, results = %+v, want testsFailed", p.tests.verdict, p.tests.results)
	}
	summary := p.tests.results.Summary
	if summary.Total != 2 || summary.Passed != 1 || summary.Failed != 1 {
		t.Fatalf("summary = %+v, want 2 total, 1 passed, 1 failed", summary)
	}
	if !h.shows("FixtureSuite") || !h.shows("fails") || !h.shows("expected 2, got 3") {
		t.Fatal("the result tree does not show the suite, case and failure message")
	}

	// The run ended on its first failure, with the reason in the detail pane. A click only
	// selects a case, and Enter opens its decoded source location, as a double click does,
	// through the action left for after the frame.
	row := testCaseRow(p, "fails")
	if row < 0 {
		t.Fatal("the failing case has no row")
	}
	if p.tests.selectedRow != row || p.tests.pick.user {
		t.Fatalf("selected row = %d (user %v), want the failing row %d the window selected itself", p.tests.selectedRow, p.tests.pick.user, row)
	}
	h.clickNamed("fails")
	opened := filepath.Join(root, "tests", "fixture_test.go")
	if !p.tests.pick.user || p.tests.selectedRow != row {
		t.Fatalf("pick = %+v, selected row = %d, want the click to make the failing case the user's choice", p.tests.pick, p.tests.selectedRow)
	}
	if p.docs.byPath(opened) != nil {
		t.Fatalf("a single click opened %s", opened)
	}
	h.key(gfx.KeyEnter)
	h.settle()
	if p.docs.byPath(opened) == nil {
		t.Fatalf("Enter on the failing case did not open %s", opened)
	}
}

// testCaseRow is the row of the case called name in the result list, or -1.
func testCaseRow(p *project, name string) int {
	for index, spec := range p.tests.rows {
		if !spec.header() && p.tests.results.Tests[spec.index].Case == name {
			return index
		}
	}
	return -1
}

// doubleClickNamed double clicks the control named name.
func (h *harness) doubleClickNamed(name string) {
	h.t.Helper()
	at := center(h.pageHit(name).Bounds)
	if err := h.driver.DoubleClick(at.X, at.Y); err != nil {
		h.t.Fatal(err)
	}
	h.settleChain()
}

func TestTestsPanelUsesExitCodeWhenNoReportIsDeclared(t *testing.T) {
	manifest := strings.Replace(testsPanelManifest,
		",\n      \"results\": {\"decoder\": \"junitXml\", \"reports\": [\"reports/*.xml\"]}", "", 1)
	h := testsHarnessWithManifest(t, manifest)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "fixture.test"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	installTestRunner(t, root)
	p := openTestsPanel(t, h, root)

	clickRun(t, h)
	awaitStateWithin(t, h, 30*time.Second, "the test command to finish", func() bool {
		return p.tests.last != nil && !p.tests.running
	})
	if p.tests.failed != "" || !p.tests.verdict.Success || p.tests.hasResults {
		t.Fatalf("expected a successful test command without a report: verdict=%+v failure=%q hasResults=%v",
			p.tests.verdict, p.tests.failed, p.tests.hasResults)
	}
	if !strings.Contains(p.tests.output.all(), "PASS") {
		t.Fatalf("test console lost the command output: %q", p.tests.output.all())
	}
}

func TestTestsPanelStopCancelsAndPublishesNoOutcome(t *testing.T) {
	h := testsHarness(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "fixture.test"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "block.marker"), []byte("block\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	installTestRunner(t, root)
	p := openTestsPanel(t, h, root)
	clickRun(t, h)
	awaitStateWithin(t, h, 20*time.Second, "the fixture run to start", func() bool {
		return p.tests.running && p.tests.operation != nil
	})
	stop := center(h.pageHit(h.app.text.Tests.Stop).Bounds)
	if err := h.driver.Click(stop.X, stop.Y); err != nil {
		t.Fatal(err)
	}
	awaitStateWithin(t, h, 20*time.Second, "the stopped run to publish", func() bool {
		return !p.tests.running
	})
	if p.tests.verdict.Outcome != "cancelled" {
		t.Fatalf("verdict = %+v, want cancelled", p.tests.verdict)
	}
	if p.tests.hasResults {
		t.Fatal("a cancelled run claimed test results")
	}
	if !h.shows(h.app.text.Tests.Cancelled) {
		t.Fatal("the panel does not show the cancelled status")
	}
}

func TestTestsPanelCloseProjectStopsRun(t *testing.T) {
	h := testsHarness(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "fixture.test"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "block.marker"), []byte("block\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	installTestRunner(t, root)
	p := openTestsPanel(t, h, root)
	clickRun(t, h)
	awaitStateWithin(t, h, 20*time.Second, "the fixture run to start", func() bool {
		return p.tests.running
	})
	h.app.closeProject()
	awaitStateWithin(t, h, 20*time.Second, "the project to close", func() bool {
		return h.app.project == nil
	})
	h.settle()
	if p.tests.running {
		t.Fatal("closing the project left the test run marked running")
	}
}

func TestTestsPanelWithoutTestPluginSaysSo(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	h.app.reduceChrome(core.ToggleChrome(itemTests))
	h.settle()
	if !h.shows("此工作区没有声明测试的构建系统。") {
		t.Fatal("the Tests panel did not explain that no build system declares tests")
	}
}

func TestTestsPanelDropsStaleResultAndBoundsOutput(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project
	p.tests.generation = 2
	p.tests.running = true

	// A result from generation 1 belongs to a replaced run and must not replace
	// the current state.
	h.app.finishTestRun(p, 1, testSelection{}, core.BuildTestResults{Summary: core.BuildTestSummary{Total: 1, Passed: 1}}, core.BuildTestTermination{Kind: "exited"})
	if p.tests.hasResults || !p.tests.running {
		t.Fatalf("a stale result changed the run state: %+v", p.tests)
	}

	p.tests.generation = 3
	p.tests.output = newOutputBuffer(testOutputMaxLines, testOutputBytes)
	decoder := newOutputDecoder(h.app.kernel, h.app.outputEncodingPolicy())
	h.app.streamTestOutput(p, 2, decoder, "stale\n")
	h.app.streamTestOutput(p, 3, decoder, strings.Repeat("line\n", testOutputMaxLines+50))
	h.settle()
	output := &p.tests.output
	if len(output.lines) > testOutputMaxLines || output.lines[0].text != "line" {
		t.Fatalf("output has %d lines starting %q, want at most %d of this run's", len(output.lines), output.lines[0].text, testOutputMaxLines)
	}
	if output.bytes > testOutputBytes {
		t.Fatalf("output has %d bytes, want at most %d", output.bytes, testOutputBytes)
	}
}

func TestStopTestsForProjectAdvancesGeneration(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project

	// Run 1 occupies generation 1.
	p.tests.generation++
	staleGen := p.tests.generation
	if staleGen != 1 {
		t.Fatalf("initial test generation = %d, want 1", staleGen)
	}
	p.tests.running = true

	// Stopping for project close/invalidate must advance generation rather than reset to 0,
	// so the next run never reuses generation 1 and late callbacks from run 1 are dropped.
	h.app.stopTestsForProject(p)
	if p.tests.generation <= staleGen {
		t.Fatalf("after stopTestsForProject, generation = %d, want > %d", p.tests.generation, staleGen)
	}

	p.tests.generation++
	nextGen := p.tests.generation
	p.tests.running = true
	p.tests.output = newOutputBuffer(testOutputMaxLines, testOutputBytes)
	decoder := newOutputDecoder(h.app.kernel, h.app.outputEncodingPolicy())
	h.app.streamTestOutput(p, staleGen, decoder, "stale-output\n")
	h.settle()
	h.app.finishTestRun(p, staleGen, testSelection{}, core.BuildTestResults{Summary: core.BuildTestSummary{Total: 1, Passed: 1}}, core.BuildTestTermination{Kind: "exited"})
	if p.tests.hasResults || !p.tests.running || p.tests.generation != nextGen || len(p.tests.output.lines) != 0 {
		t.Fatalf("stale generation %d mutated run at generation %d: hasResults=%v running=%v lines=%d", staleGen, nextGen, p.tests.hasResults, p.tests.running, len(p.tests.output.lines))
	}
}

func TestGroupTestResultsIsBounded(t *testing.T) {
	results := core.BuildTestResults{Tests: make([]core.BuildTestCase, testMaxRows+50)}
	for index := range results.Tests {
		results.Tests[index] = core.BuildTestCase{Suite: "Suite", Case: "case", Status: "passed"}
	}
	groups := groupTestResults(results)
	if len(groups) != 1 || len(groups[0].cases) != testMaxRows || groups[0].suite != "Suite" {
		t.Fatalf("groups = %d (first holds %d cases), want one suite of %d cases", len(groups), len(groups[0].cases), testMaxRows)
	}
	state := testState{results: results, groups: groups}
	state.rebuildRows()
	if len(state.rows) != testMaxRows+1 || !state.rows[0].header() {
		t.Fatalf("rows = %d, want the suite row and the %d cases, the suite row first", len(state.rows), testMaxRows)
	}
}

func TestResolveTestCasePath(t *testing.T) {
	root := t.TempDir()
	rootFile := filepath.Join(root, "tests", "root_test.go")
	if err := os.MkdirAll(filepath.Dir(rootFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rootFile, []byte("package tests\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	subFile := filepath.Join(root, "submod", "src", "sub_test.go")
	if err := os.MkdirAll(filepath.Dir(subFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(subFile, []byte("package submod\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := resolveTestCasePath(root, "submod", ""); got != "" {
		t.Fatalf("empty testPath resolved to %q, want empty", got)
	}
	if got := resolveTestCasePath(root, "submod", "tests/root_test.go"); got != rootFile {
		t.Fatalf("workspace-relative resolved to %q, want %q", got, rootFile)
	}
	if got := resolveTestCasePath(root, "submod", "src/sub_test.go"); got != subFile {
		t.Fatalf("module-relative fallback resolved to %q, want %q", got, subFile)
	}
	abs := filepath.Join(root, "abs_test.go")
	if got := resolveTestCasePath(root, "submod", abs); got != abs {
		t.Fatalf("absolute path resolved to %q, want %q", got, abs)
	}
}

func TestTestsPanelOpenPassingCaseOpensSearchEverywhere(t *testing.T) {
	h := testsHarness(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "fixture.test"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	installTestRunner(t, root)
	p := openTestsPanel(t, h, root)
	defer h.app.post(func(a *App) { a.closeEverywhere(p) })

	clickRun(t, h)
	awaitTestRun(t, h, p)
	if p.tests.failed != "" {
		t.Fatalf("the run failed: %s", p.tests.failed)
	}

	// A click only selects the case; its detail says the report carried no message for it.
	h.clickNamed("passes")
	if h.app.everywhereView.open {
		t.Fatal("a single click on a test case opened Search Everywhere")
	}
	if !h.shows(h.app.text.Tests.PassedNoMessage) {
		t.Fatalf("the detail of the passed case does not show %q", h.app.text.Tests.PassedNoMessage)
	}
	h.doubleClickNamed("passes")
	if !h.app.everywhereView.open {
		t.Fatal("opening a test case without a file path did not open Search Everywhere")
	}
	if got := h.app.everywhereView.query.Text(); got != "passes" {
		t.Fatalf("Search Everywhere query = %q, want %q", got, "passes")
	}
}

// testPaneWide reports whether the detail pane stands beside the result list: its message starts
// right of the case's name, where a stacked pane starts left of it. It reads the labels the
// frame declared, so a layout change cannot pass by accident.
func testPaneWide(t *testing.T, h *harness, name, message string) bool {
	t.Helper()
	caseName, detail := h.labelBounds(name), h.labelBounds(message)
	if caseName == (gfx.Rect{}) || detail == (gfx.Rect{}) {
		t.Fatalf("the window does not show %q and %q: %v, %v", name, message, caseName, detail)
	}
	return detail.X > caseName.X+caseName.Width
}

func TestTestsPanelLayoutFollowsTheWidth(t *testing.T) {
	h := testsHarness(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "fixture.test"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	installTestRunner(t, root)
	p := openTestsPanel(t, h, root)
	clickRun(t, h)
	awaitTestRun(t, h, p)

	if err := h.driver.Resize(1600, 900); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if !testPaneWide(t, h, "fails", "expected 2, got 3") {
		t.Fatal("the detail does not stand beside the result list in a wide window")
	}
	if p.panels.testSide.Ratio <= 0 {
		t.Fatalf("side ratio = %v, want the divider's default set", p.panels.testSide.Ratio)
	}

	// The headless window can be narrower than a real one's minimum, which stands in for a Tests
	// window docked in a narrow area.
	if err := h.driver.Resize(testSideWidth-80, 900); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if testPaneWide(t, h, "fails", "expected 2, got 3") {
		t.Fatal("the detail does not stack under the result list in a narrow window")
	}
	if p.panels.testStack.Ratio <= 0 {
		t.Fatalf("stack ratio = %v, want the divider's default set", p.panels.testStack.Ratio)
	}
}

func TestTestsPanelFiltersFoldsAndSorts(t *testing.T) {
	h := testsHarness(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "fixture.test"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	installTestRunner(t, root)
	p := openTestsPanel(t, h, root)
	if err := h.driver.Resize(1600, 900); err != nil {
		t.Fatal(err)
	}
	clickRun(t, h)
	awaitTestRun(t, h, p)
	text := h.app.text.Tests

	// The passed filter hides the passing case and keeps the failure and its suite.
	h.clickNamed(text.ShowPassed)
	if !p.tests.hidePassed || h.shows("passes") || !h.shows("fails") {
		t.Fatalf("hidePassed = %v, shows passes = %v, shows fails = %v, want only the failure listed", p.tests.hidePassed, h.shows("passes"), h.shows("fails"))
	}
	h.clickNamed(text.ShowPassed)
	if p.tests.hidePassed || !h.shows("passes") {
		t.Fatal("showing passed tests again did not list the passing case")
	}

	// Collapsing every suite leaves the suite row; the failure's detail stays on the right.
	h.clickNamed(text.CollapseAll)
	if h.shows("passes") || !h.shows("expected 2, got 3") || !h.shows("FixtureSuite") {
		t.Fatalf("shows passes = %v, want the suite alone with the failure's detail kept", h.shows("passes"))
	}
	if p.tests.selectedRow != rowOf(&p.tests, "FixtureSuite") {
		t.Fatalf("selected row = %d, want the suite row standing for the failing case", p.tests.selectedRow)
	}
	h.clickNamed(text.ExpandAll)
	if !h.shows("passes") || !h.shows("fails") {
		t.Fatal("expanding every suite did not list the cases again")
	}

	// Enter on the suite's row folds and unfolds it, as a double click does. The suite's name also
	// names its fold button, so the keys reach the row from a case.
	h.clickNamed("fails")
	suite := rowOf(&p.tests, "FixtureSuite")
	for i := 0; i < 4 && p.tests.selectedRow != suite; i++ {
		h.key(gfx.KeyUp)
	}
	if p.tests.selectedRow != suite {
		t.Fatalf("selected row = %d, want the suite row %d", p.tests.selectedRow, suite)
	}
	h.key(gfx.KeyEnter)
	h.settle()
	if h.shows("passes") {
		t.Fatal("Enter on the open suite did not fold it")
	}
	h.key(gfx.KeyEnter)
	h.settle()
	if !h.shows("passes") {
		t.Fatal("Enter on the folded suite did not unfold it")
	}

	// The sort menu orders the cases by name.
	h.clickNamed(text.SortBy(text.SortDefault))
	h.clickNamed(text.SortName)
	if p.tests.order != testSortName {
		t.Fatalf("order = %v, want the sort by name", p.tests.order)
	}
	if names := rowNames(&p.tests); !slices.Equal(names, []string{"FixtureSuite", "fails", "passes"}) {
		t.Fatalf("rows = %q, want the cases by name", names)
	}
}
