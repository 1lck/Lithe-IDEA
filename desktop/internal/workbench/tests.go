package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

const (
	// testRequestTimeout bounds one test run, like a build task. The provider or
	// process may take as long as a full build; the limit still makes the run
	// finite when a tool hangs.
	testRequestTimeout = 30 * time.Minute
	// testStopTimeout bounds asking a provider to cancel its request.
	testStopTimeout = 15 * time.Second
	// The result console and the failure detail are bounded like build output so
	// a chatty test tool cannot grow the window without limit.
	testOutputMaxLines = 2000
	testOutputBytes    = 2 << 20
	// testMaxRows bounds the cases the result tree groups. Core already caps decoded
	// cases at 10 000; the tree keeps the same ceiling so a future Core change
	// cannot make the window unbounded. A suite adds one row to its cases, so the list
	// never holds more rows than that ceiling plus one per suite.
	testMaxRows = 10_000
)

// testState is the Tests tool window's state for one project. Fields are read
// and written on the window thread; the operation may be used from the
// background goroutine but its own methods are synchronized.
type testState struct {
	// feedback holds the previous run's immutable snapshot until its backend finishes consuming it.
	feedback        bool
	runID           string
	instanceID      string
	modelInputSlots []core.BuildModelInputSlot
	cancel          context.CancelFunc
	release         func()
	running         bool
	stopping        bool
	// failed is a run or decode failure shown in place of the summary.
	failed string
	// status is the last progress line under the toolbar.
	status string
	// output is the bounded console, decoded from the run's ANSI escapes.
	output outputBuffer

	results    core.BuildTestResults
	verdict    core.BuildTestVerdict
	hasResults bool
	// groups are the suites of the results and rows the list's rows under the filters, the
	// sort and the folds (see rebuildRows). Both are rebuilt when the results arrive and
	// when the user changes a filter, the sort or a fold.
	groups []testGroup
	rows   []testRow
	// collapsed holds the suites the user folded, by testGroupKey. hidePassed and hideSkipped
	// are the filters and order the sort. They belong to the user, not to a run, so a rerun
	// keeps them.
	collapsed               map[string]bool
	hidePassed, hideSkipped bool
	order                   testSort
	// pick is the suite or case selected, found again after a rerun by what the report calls
	// it. selectedRow is its row in rows, or -1; selectedGroup and selectedCase are its suite
	// and its case in results.Tests (-1 for a suite), whether or not the filters show them.
	// reveal asks the list to scroll to the selected row at its next declaration.
	pick                                     testPick
	selectedRow, selectedGroup, selectedCase int
	reveal                                   testReveal
	// sortOpen shows the sort menu.
	sortOpen  bool
	operation *testOperation
	// last is the selection of the latest run, which Rerun repeats; nil until a
	// run started.
	last *testSelection
	// generation rejects a result a newer run or selection replaced.
	generation uint64

	// Declarative executionProviders[].test discovery state (execution_providers.go).
	declarativeItems   []declarativeTestItem
	declarativeLoading bool
	declarativeLoaded  bool
	declarativeGen     uint64
	declarativeCancel  context.CancelFunc
}

// testSelection is what one run asked for: the build instance and, narrowing
// the workspace, a project, a target, a suite or one case. Core checks the
// scope against the declaration when it plans the run.
type testSelection struct {
	runnerProject string
	source        *pluginservice.NativeTestSource
	declarative   *declarativeTestSelection
	instanceID    string
	project       *core.BuildSelection
	target        *core.BuildSelection
	suite         string
	caseName      string
	// projects are the model's project directories, so Core also reads the
	// reports a workspace run wrote under each of them.
	projects []string
}

// scopeProject is the project argument of the outcome scope: any project or
// target selection is project breadth, which Core distinguishes only from a
// suite or case that matched nothing.
func (s testSelection) scopeProject() string {
	if s.runnerProject != "" {
		return s.runnerProject
	}
	switch {
	case s.project != nil:
		return s.project.Name
	case s.target != nil:
		return s.target.Name
	}
	return ""
}

// scope names the selection for the action log without carrying a path.
func (s testSelection) scope() string {
	if s.declarative != nil {
		switch s.declarative.scope.Kind {
		case "testCase":
			return "case"
		case "file":
			return "suite"
		default:
			return "workspace"
		}
	}
	switch {
	case s.caseName != "":
		return "case"
	case s.suite != "":
		return "suite"
	case s.target != nil:
		return "target"
	case s.project != nil || s.runnerProject != "":
		return "project"
	}
	return "workspace"
}

// buildModelProjectPaths lists the project directories of a loaded model.
func buildModelProjectPaths(model core.BuildModel) []string {
	paths := make([]string, 0, len(model.Projects))
	for _, project := range model.Projects {
		if project.Path != "" {
			paths = append(paths, project.Path)
		}
	}
	return paths
}

func (s *testState) reset() {
	if s.declarativeCancel != nil {
		s.declarativeCancel()
	}
	*s = testState{
		generation:     s.generation + 1,
		declarativeGen: s.declarativeGen + 1,
		selectedRow:    -1,
		selectedGroup:  -1,
		selectedCase:   -1,
	}
}

// clearResults drops what a finished run showed, ahead of a new run or after an interrupted
// one. The pick, the folds, the filters and the sort stay: a rerun finds them again.
func (s *testState) clearResults() {
	s.hasResults = false
	s.results = core.BuildTestResults{}
	s.groups = nil
	s.rows = nil
	s.selectedRow, s.selectedGroup, s.selectedCase = -1, -1, -1
	s.reveal = testRevealNone
	s.sortOpen = false
}

// testOperation is the one provider request or host process a test run owns.
// stopped is set on the window thread and read by the run goroutine.
type testOperation struct {
	process buildProcess
	stopped atomic.Bool
}

// stop terminates the run's host process. A provider request is cancelled separately.
func (o *testOperation) stop() {
	if o != nil && o.process != nil {
		o.process.Stop()
	}
}

// testInstance returns the first build instance whose declaration offers
// workspace-scope tests. Core decides whether the declaration is valid; this
// is only which instance the window can offer without a model selection.
func (p *project) testInstance() *buildInstance {
	if p == nil {
		return nil
	}
	for index := range p.build.instances {
		instance := &p.build.instances[index]
		if instance.System.Test == nil {
			continue
		}
		for _, scope := range instance.System.Test.Scopes {
			if scope == "workspace" {
				return instance
			}
		}
	}
	return nil
}

// runTests runs the workspace-scope tests of the first test-capable build
// system.
func (a *App) runTests(p *project) {
	if p == nil {
		return
	}
	instance := p.testInstance()
	if instance == nil {
		if item, ok := p.firstDeclarativeWorkspaceTest(); ok {
			a.startDeclarativeTest(p, item)
			return
		}
		a.notifyInfo(a.text.Tests.NoSystems)
		return
	}
	a.startTests(p, testSelection{instanceID: instance.ID, projects: buildModelProjectPaths(instance.Model)})
}

// rerunTests repeats a standalone runner's original request, even after a row rerun.
// Build tests repeat the latest selection, or run the workspace when nothing ran yet.
func (a *App) rerunTests(p *project) {
	if p == nil {
		return
	}
	if p.tests.last == nil {
		a.runTests(p)
		return
	}
	selection := *p.tests.last
	if source := selection.source; source != nil && source.Runner != "" {
		selection.runnerProject, selection.suite, selection.caseName = source.Project, source.Suite, source.Case
	}
	a.rerunTestSelection(p, selection)
}

// The build instance can outlive the session that requested the original run.
// Only a panel rerun can fall back to the build without delivering a callback.
func (a *App) rerunTestSelection(p *project, selection testSelection) {
	if source := selection.source; source != nil && source.Runner == "" && !source.Live() {
		selection.source = nil
	}
	a.startTests(p, selection)
}

// startTests plans and runs one test selection. Core owns the selection rules
// and the result decoding; this function owns only the process, cancellation
// and publication.
func (a *App) startTests(p *project, selection testSelection) {
	if p == nil || p.tests.running || (selection.source != nil && p.tests.feedback) {
		return
	}
	connection, ok := captureWorkspaceConnection(p)
	if !ok {
		return
	}
	if p.safeMode() {
		a.askToTrustProject(p, func() { a.startTests(p, selection) })
		return
	}
	if selection.source != nil && !selection.source.Live() {
		a.notifyInfo(a.text.Tests.SessionEnded)
		return
	}
	var captured buildInstance
	var inputCapture buildModelInputCapture
	var prevOutcomes []testOutcomeRecord
	var outcomesRev uint64
	independent := selection.source != nil && selection.source.Runner != ""
	declarative := selection.declarative != nil
	if declarative {
		current, ok := p.declarativeTestProviderByID(selection.declarative.pluginID, selection.declarative.languageID)
		if !ok {
			a.notifyInfo(a.text.Tests.NoSystems)
			return
		}
		refreshed := *selection.declarative
		refreshed.languageID = current.LanguageID
		refreshed.manifest = current.Manifest
		refreshed.frameworkID = current.FrameworkID
		selection.declarative = &refreshed
	} else if !independent {
		instance := p.buildInstanceByID(selection.instanceID)
		if instance == nil || instance.System.Test == nil {
			a.notifyInfo(a.text.Tests.NoSystems)
			return
		}
		captured = *instance
		inputCapture = p.captureBuildModelInputs(captured)
		prevOutcomes, outcomesRev = p.snapshotBuildTestOutcomes(selection.instanceID)
	}
	p.tests.generation++
	generation := p.tests.generation
	p.tests.running = true
	p.tests.stopping = false
	p.tests.instanceID = selection.instanceID
	p.tests.modelInputSlots = inputCapture.slots
	p.tests.failed = ""
	p.tests.clearResults()
	p.tests.verdict = core.BuildTestVerdict{}
	p.tests.output = newOutputBuffer(testOutputMaxLines, testOutputBytes)
	p.tests.status = a.text.Tests.Preparing
	last := selection
	p.tests.last = &last
	startedMillis := time.Now().UnixMilli()
	a.performed("tests.run."+selection.scope(), surfaceButton)
	runCtx, stop := context.WithCancel(p.ctx)
	p.tests.cancel = stop
	if selection.source != nil {
		p.tests.runID, p.tests.release = selection.source.Retain(stop)
		a.recordNativeTest(p.tests.runID, "accepted", "")
	}
	runID := p.tests.runID
	if independent {
		p.tests.status = a.text.Tests.Running
	}
	kernel := a.kernel
	messages := a.text.Build
	a.background(p, testRequestTimeout, func(ctx context.Context) func(*App) {
		ctx, cancel := context.WithCancel(ctx)
		unlink := context.AfterFunc(runCtx, cancel)
		defer unlink()
		defer cancel()
		if runCtx.Err() != nil {
			cancel()
		}
		var publish func(*App)
		if independent {
			publish = a.executePluginRunner(ctx, p, selection, generation, runID)
		} else if declarative {
			publish = a.executeDeclarativeTestRun(ctx, kernel, p, selection, generation)
		} else {
			boundCtx, releaseInputs, _, bindErr := bindBuildModelInputs(ctx, inputCapture)
			if bindErr != nil {
				// log-exempt: 用户取消：共享构建模型输入已变更，放弃过期测试运行。
				return func(a *App) { a.finishTestInterrupted(p, generation, selection, testContextTermination(ctx)) }
			}
			defer releaseInputs()
			publish = a.executeTestRun(attachedWorkspaceContext(boundCtx, connection), kernel, p, captured, selection, messages, generation, startedMillis, prevOutcomes, outcomesRev, inputCapture)
		}
		if ctx.Err() != nil {
			reason := testContextTermination(ctx)
			return func(a *App) { a.finishTestInterrupted(p, generation, selection, reason) }
		}
		return publish
	})
}

// executeTestRun runs on a background goroutine. It posts progress and returns
// the publication callback; Core calls happen here, never on the window thread.
func (a *App) executeTestRun(ctx context.Context, kernel Kernel, p *project, instance buildInstance, selection testSelection, messages i18n.BuildMessages, generation uint64, startedMillis int64, prevOutcomes []testOutcomeRecord, outcomesRev uint64, inputCapture buildModelInputCapture) func(*App) {
	modelInputs, err := resolveBuildModelInputs(ctx, kernel, inputCapture)
	if err != nil {
		if errors.Is(err, errBuildModelInputsRevoked) {
			// log-exempt: 用户取消：共享构建模型输入已变更，放弃过期测试运行。
			return func(a *App) { a.finishTestInterrupted(p, generation, selection, testContextTermination(ctx)) }
		}
		return func(a *App) { a.finishTestError(p, generation, err) }
	}
	request := core.BuildTestRequest{
		Root:               instance.Root,
		Options:            instance.Options,
		WorkspaceRoot:      p.root,
		Project:            selection.project,
		Target:             selection.target,
		Suite:              selection.suite,
		Case:               selection.caseName,
		Projects:           selection.projects,
		ModelInputs:        modelInputs,
		ProjectCodeAllowed: p.trust.allowed(),
	}
	plan, err := kernel.PlanBuildTest(ctx, instance.Manifest, instance.BuildSystemID, request)
	if err != nil {
		if !inputCapture.isCurrent() {
			return func(a *App) { a.finishTestInterrupted(p, generation, selection, testContextTermination(ctx)) }
		}
		return func(a *App) { a.finishTestError(p, generation, err) }
	}
	if plan.Provider == nil {
		return a.executeTestCommand(ctx, kernel, p, instance, selection, messages, plan, generation, startedMillis, prevOutcomes, outcomesRev)
	}
	return a.executeTestProvider(ctx, kernel, p, instance, selection, plan, generation, startedMillis, prevOutcomes, outcomesRev, inputCapture)
}

// executeTestCommand resolves the executable through Core's candidate order,
// runs it, and normalizes its declared reports.
func (a *App) executeTestCommand(ctx context.Context, kernel Kernel, p *project, instance buildInstance, selection testSelection, messages i18n.BuildMessages, plan core.BuildPlan, generation uint64, startedMillis int64, prevOutcomes []testOutcomeRecord, outcomesRev uint64) func(*App) {
	executable, err := a.resolveBuildExecutableWithTools(ctx, kernel, p, instance, messages, nil)
	if err != nil {
		return func(a *App) { a.finishTestError(p, generation, err) }
	}
	output := &testOutput{}
	decoder := newOutputDecoder(kernel, a.outputEncodingPolicy())
	operation := &testOperation{}
	workingDirectory := filepath.Join(p.root, filepath.FromSlash(plan.WorkingDirectory))
	process, err := a.startBuildExecution(ctx, p, executable, plan.Arguments, workingDirectory, plan.Environment, func(_ buildprocess.Stream, text string) {
		output.append(text)
		a.streamTestOutput(p, generation, decoder, text)
	})
	if err != nil {
		return func(a *App) { a.finishTestError(p, generation, err) }
	}
	operation.process = process
	a.post(func(a *App) {
		if a.project != p || p.tests.generation != generation {
			process.Stop()
			return
		}
		p.tests.operation = operation
		p.tests.status = a.text.Tests.Running
	})
	waitErr := process.Wait()
	termination, interrupted := testTermination(ctx, operation, waitErr)
	if interrupted {
		return func(a *App) { a.finishTestInterrupted(p, generation, selection, termination) }
	}
	var exit interface{ ExitCode() int }
	if waitErr != nil && !errors.As(waitErr, &exit) {
		return func(a *App) { a.finishTestError(p, generation, waitErr) }
	}
	request := testResultsRequest(p, instance, selection, output.text(), nil, startedMillis)
	return a.completeTestRun(ctx, p, instance, selection, plan, generation, request, termination, prevOutcomes, outcomesRev, buildModelInputCapture{})
}

// executeTestProvider runs the provider's lithe/build/test request. The reply's
// canonical report, when negotiated, is passed back to Core without parsing.
func (a *App) executeTestProvider(ctx context.Context, kernel Kernel, p *project, instance buildInstance, selection testSelection, plan core.BuildPlan, generation uint64, startedMillis int64, prevOutcomes []testOutcomeRecord, outcomesRev uint64, inputCapture buildModelInputCapture) func(*App) {
	client, err := a.buildProvider(ctx, kernel, p, instance)
	if err != nil {
		if !inputCapture.isCurrent() {
			return func(a *App) { a.finishTestInterrupted(p, generation, selection, testContextTermination(ctx)) }
		}
		return func(a *App) { a.finishTestError(p, generation, err) }
	}
	operation, err := client.Execute(ctx, plan.Provider.Method, plan.Provider.Params, int(testRequestTimeout/time.Millisecond))
	if err != nil {
		if !inputCapture.isCurrent() {
			return func(a *App) { a.finishTestInterrupted(p, generation, selection, testContextTermination(ctx)) }
		}
		return func(a *App) { a.finishTestError(p, generation, err) }
	}
	testOp := &testOperation{}
	a.post(func(a *App) {
		if a.project != p || p.tests.generation != generation {
			return
		}
		p.tests.operation = testOp
		p.tests.status = a.text.Tests.Running
	})
	output := &testOutput{}
	decoder := newOutputDecoder(kernel, a.outputEncodingPolicy())
	for {
		select {
		case progress, ok := <-operation.Progress():
			if !ok {
				goto completed
			}
			if progress.Output != "" {
				output.append(progress.Output)
				a.streamTestOutput(p, generation, decoder, progress.Output)
			}
			if progress.Message != "" {
				message := progress.Message
				a.post(func(a *App) {
					if a.project == p && p.tests.generation == generation {
						p.tests.status = message
					}
				})
			}
		case <-ctx.Done():
			// The worker already owns the request, including the interval before the window
			// has published the operation. Stop, context revocation and timeout all reach it here.
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), testStopTimeout)
			defer cancel()
			if err := client.Cancel(cleanup, operation); err != nil && !errors.Is(err, buildprovider.ErrClosed) {
				a.backgroundFailedIn(cleanup, "tests.cancel", err)
			}
			select {
			case <-operation.Done():
			case <-cleanup.Done():
				a.backgroundFailedIn(cleanup, "tests.cancel_wait", cleanup.Err())
			}
			return func(a *App) { a.finishTestInterrupted(p, generation, selection, testContextTermination(ctx)) }
		}
	}
completed:
	raw, waitErr := operation.Wait(ctx)
	if !inputCapture.isCurrent() {
		// log-exempt: 用户取消：共享构建模型输入已变更，放弃过期测试结果。
		return func(a *App) { a.finishTestInterrupted(p, generation, selection, testContextTermination(ctx)) }
	}
	termination, interrupted := testTermination(ctx, testOp, waitErr)
	if interrupted {
		return func(a *App) { a.finishTestInterrupted(p, generation, selection, termination) }
	}
	if waitErr != nil {
		return func(a *App) { a.finishTestError(p, generation, waitErr) }
	}
	var execution struct {
		ExitCode    *int            `json:"exitCode"`
		Output      string          `json:"output"`
		TestResults json.RawMessage `json:"testResults"`
	}
	if err := json.Unmarshal(raw, &execution); err != nil {
		return func(a *App) { a.finishTestError(p, generation, err) }
	}
	if execution.ExitCode != nil {
		termination = core.BuildTestTermination{Kind: "exited", ExitCode: execution.ExitCode}
	}
	if execution.Output != "" && output.len() == 0 {
		output.append(execution.Output)
		a.streamTestOutput(p, generation, decoder, execution.Output)
	}
	request := testResultsRequest(p, instance, selection, output.text(), execution.TestResults, startedMillis)
	return a.completeTestRun(ctx, p, instance, selection, plan, generation, request, termination, prevOutcomes, outcomesRev, inputCapture)
}

// testResultsRequest builds the decode request. notBeforeMillis is the host's
// wall clock because Core compares it with report file times, which are not the
// window's injected clock.
func testResultsRequest(p *project, instance buildInstance, selection testSelection, output string, result json.RawMessage, startedMillis int64) core.BuildTestResultsRequest {
	request := core.BuildTestResultsRequest{
		WorkspaceRoot:   p.root,
		Root:            instance.Root,
		Projects:        selection.projects,
		Output:          output,
		NotBeforeMillis: &startedMillis,
	}
	if selection.project != nil {
		request.Project = selection.project.Path
	}
	if len(result) != 0 && string(result) != "null" {
		request.Result = result
	}
	return request
}

// completeTestRun decodes a report only when Core's plan says the plugin produces one.
func (a *App) completeTestRun(ctx context.Context, p *project, instance buildInstance, selection testSelection, plan core.BuildPlan, generation uint64, request core.BuildTestResultsRequest, termination core.BuildTestTermination, prevOutcomes []testOutcomeRecord, outcomesRev uint64, inputCapture buildModelInputCapture) func(*App) {
	var results *core.BuildTestResults
	var update *buildTestOutcomeUpdate
	if plan.Results != nil {
		report, err := a.kernel.DecodeBuildTestResults(ctx, instance.Manifest, instance.BuildSystemID, request)
		if err != nil {
			return func(a *App) { a.finishTestError(p, generation, err) }
		}
		if !inputCapture.isCurrent() {
			return func(a *App) { a.finishTestInterrupted(p, generation, selection, testContextTermination(ctx)) }
		}
		results = &report
		merged, mergeErr := a.mergeBuildTestOutcomes(ctx, instance.PluginID, prevOutcomes, report)
		update = &buildTestOutcomeUpdate{instanceID: instance.ID, rev: outcomesRev, outcomes: merged, err: mergeErr}
	}
	return func(a *App) {
		if !inputCapture.isCurrent() {
			a.finishTestInterrupted(p, generation, selection, testContextTermination(ctx))
			return
		}
		a.publishTestRun(p, generation, selection, results, termination, update)
	}
}

// testTermination classifies how the test process or provider ended. A run the
// user stopped or the host's deadline ended never claims a test outcome.
func testTermination(ctx context.Context, operation *testOperation, waitErr error) (core.BuildTestTermination, bool) {
	if operation != nil && operation.stopped.Load() {
		return core.BuildTestTermination{Kind: "cancelled"}, true
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return core.BuildTestTermination{Kind: "timedOut"}, true
	}
	if ctx.Err() != nil {
		return testContextTermination(ctx), true
	}
	termination := core.BuildTestTermination{Kind: "exited"}
	var exitErr interface{ ExitCode() int }
	if errors.As(waitErr, &exitErr) {
		code := exitErr.ExitCode()
		termination.ExitCode = &code
	} else if waitErr != nil {
		code := 1
		termination.ExitCode = &code
	} else {
		code := 0
		termination.ExitCode = &code
	}
	return termination, false
}

func testContextTermination(ctx context.Context) core.BuildTestTermination {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return core.BuildTestTermination{Kind: "timedOut"}
	}
	return core.BuildTestTermination{Kind: "cancelled"}
}

// finishTestRun reduces the run through Core and publishes the result tree.
func (a *App) finishTestRun(p *project, generation uint64, selection testSelection, results core.BuildTestResults, termination core.BuildTestTermination) {
	a.finishTestRunWithOutcomes(p, generation, selection, results, termination, nil)
}

func (a *App) finishTestRunWithOutcomes(p *project, generation uint64, selection testSelection, results core.BuildTestResults, termination core.BuildTestTermination, update *buildTestOutcomeUpdate) {
	a.publishTestRun(p, generation, selection, &results, termination, update)
}

func (a *App) publishTestRun(p *project, generation uint64, selection testSelection, results *core.BuildTestResults, termination core.BuildTestTermination, update *buildTestOutcomeUpdate) {
	if a.project != p || p.tests.generation != generation {
		return
	}
	var summary *core.BuildTestSummary
	if results != nil {
		summary = &results.Summary
	}
	verdict, err := a.kernel.ResolveBuildTestOutcome(a.operationContext(context.Background()), termination, selection.scopeProject(), selection.suite, selection.caseName, summary)
	if err != nil {
		a.finishTestError(p, generation, err)
		return
	}
	p.tests.output.seal()
	p.tests.operation = nil
	p.tests.running = false
	p.tests.stopping = false
	p.tests.verdict = verdict
	p.tests.clearResults()
	if results != nil {
		p.tests.results = *results
		p.tests.hasResults = true
		p.tests.groups = groupTestResults(*results)
		p.tests.rebuildRows()
		p.tests.settleSelection()
	}
	p.tests.status = a.testVerdictStatus(verdict, p.tests.results.Summary)
	if update != nil {
		if update.err != nil {
			if !errors.Is(update.err, context.Canceled) {
				a.backgroundFailed("build_test_outcome_merge", update.err)
			}
		} else if update.outcomes != nil && p.build.testOutcomesRev == update.rev && p.buildInstanceByID(update.instanceID) != nil {
			p.setBuildTestOutcomes(update.instanceID, update.outcomes)
		}
	}
	a.completePluginTest(p, verdict.Outcome)
}

// finishTestInterrupted publishes a cancelled or timed-out run without
// pretending it produced a test outcome.
func (a *App) finishTestInterrupted(p *project, generation uint64, selection testSelection, termination core.BuildTestTermination) {
	if a.project != p || p.tests.generation != generation {
		return
	}
	verdict, err := a.kernel.ResolveBuildTestOutcome(a.operationContext(context.Background()), termination, selection.scopeProject(), selection.suite, selection.caseName, nil)
	if err != nil {
		a.finishTestError(p, generation, err)
		return
	}
	p.tests.output.seal()
	p.tests.operation = nil
	p.tests.running = false
	p.tests.stopping = false
	p.tests.verdict = verdict
	p.tests.clearResults()
	a.completePluginTest(p, verdict.Outcome)
	if verdict.Outcome == "cancelled" {
		p.tests.status = a.text.Tests.Cancelled
	} else {
		p.tests.status = a.text.Tests.TimedOut
	}
}

// finishTestError reports a planning, launch or decode failure without claiming
// a test result.
func (a *App) finishTestError(p *project, generation uint64, err error) {
	if a.project != p || p.tests.generation != generation {
		return
	}
	p.tests.output.seal()
	p.tests.operation = nil
	p.tests.running = false
	p.tests.stopping = false
	if errors.Is(err, context.Canceled) {
		a.completePluginTest(p, "cancelled")
		p.tests.status = a.text.Tests.Cancelled
		return
	}
	a.completePluginTest(p, "error")
	display := err.Error()
	if errors.Is(err, errDeclarativeOutsideWorkspace) {
		display = i18n.Shared(a.language(), "desktop.build.outsideWorkspace")
	}
	p.tests.failed = a.text.Tests.ResultsUnavailable(display)
	p.tests.status = a.text.Tests.ResultsUnavailable(display)
	a.operationFailed("tests", err)
}

// stopTests stops the process and asks the provider to cancel. The terminal
// event still clears the operation, so a replacement run cannot start until the
// current one really ended.
func (a *App) stopTests(p *project) {
	if p == nil || a.project != p || !p.tests.running || p.tests.stopping {
		return
	}
	a.recordNativeTest(p.tests.runID, "stop_requested", "")
	if p.tests.cancel != nil {
		p.tests.cancel()
	}
	p.tests.stopping = true
	p.tests.status = a.text.Tests.Stopping
	if p.tests.operation == nil {
		return
	}
	operation := p.tests.operation
	operation.stopped.Store(true)
	operation.stop()
}

// stopTestsForProject ends a run and drops its state when the project closes.
func (a *App) stopTestsForProject(p *project) {
	if p == nil {
		return
	}
	if operation := p.tests.operation; operation != nil {
		operation.stopped.Store(true)
		operation.stop()
	}
	if p.tests.cancel != nil {
		p.tests.cancel()
	}
	if p.tests.declarativeCancel != nil {
		p.tests.declarativeCancel()
	}
	if p.tests.release != nil {
		p.tests.release()
	}
	a.recordNativeTest(p.tests.runID, "finished", "cancelled")
	p.tests.reset()
}

// testVerdictStatus is the summary line under the toolbar.
func (a *App) testVerdictStatus(verdict core.BuildTestVerdict, summary core.BuildTestSummary) string {
	switch verdict.Outcome {
	case "passed":
		return a.text.Tests.Passed
	case "testsFailed":
		return a.text.Tests.Failed
	case "exitedWithError":
		return a.text.Tests.ExitedWithError
	case "noTestsMatched":
		return a.text.Tests.NoTestsMatched
	case "noTestsFound":
		return a.text.Tests.NoTestsFound
	case "timedOut":
		return a.text.Tests.TimedOut
	case "cancelled":
		return a.text.Tests.Cancelled
	}
	return a.text.Tests.Summary(summary.Passed, summary.Failed, summary.Skipped)
}

// streamTestOutput decodes text the test run of generation wrote, on the goroutine that read
// it, and posts the decoded lines to the window thread. It never runs on the window thread.
func (a *App) streamTestOutput(p *project, generation uint64, decoder *outputDecoder, text string) {
	if text == "" {
		return
	}
	decoder.deliver(text, func(chunk outputChunk, failure error) {
		a.post(func(a *App) {
			a.reportOutputStyleFailure(failure)
			if p != nil && a.project == p && p.tests.generation == generation {
				p.tests.output.apply(chunk)
			}
		})
	})
}

// formatTestDuration renders a decoded duration without inventing precision.
func formatTestDuration(millis int) string {
	return strconv.Itoa(millis) + " ms"
}

// testOutput collects the full run text for Core's decode request while the
// window receives the same text in bounded chunks.
type testOutput struct {
	mu      sync.Mutex
	builder strings.Builder
}

func (o *testOutput) append(text string) {
	o.mu.Lock()
	if o.builder.Len() < testOutputBytes*2 {
		o.builder.WriteString(text)
	}
	o.mu.Unlock()
}

func (o *testOutput) text() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.builder.String()
}

func (o *testOutput) len() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.builder.Len()
}
