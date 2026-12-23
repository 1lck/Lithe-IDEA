package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

type failingMergeKernel struct {
	*core.Client
	calls atomic.Int64
	err   error
}

func (k *failingMergeKernel) MergeBuildTestOutcomes(_ context.Context, _, _ []string, _ core.BuildTestOutcomeScope) ([]core.BuildTestOutcomeMergeEntry, error) {
	k.calls.Add(1)
	return nil, k.err
}

func TestBuildTestOutcomesMergeWithExplicitCoverageAndPreserveOutOfScope(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	h.open(root)
	p := h.app.project
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	instance := buildInstance{BuildInstance: core.BuildInstance{ID: "inst-1"}, PluginID: "dev.lithe.test.outcomes"}
	libA := core.BuildDiscoveredTest{Suite: "LibSuite", Case: "a", Project: &core.BuildSelection{Name: "library", Path: "lib"}}
	libB := core.BuildDiscoveredTest{Suite: "LibSuite", Case: "b", Project: &core.BuildSelection{Name: "library", Path: "lib"}}
	rootR := core.BuildDiscoveredTest{Suite: "RootSuite", Case: "r", Project: &core.BuildSelection{Name: "root", Path: "."}}

	// Run 1: full coverage across two suites.
	run1 := core.BuildTestResults{
		Tests: []core.BuildTestCase{
			{Project: "lib", Suite: "LibSuite", Case: "a", Status: "passed"},
			{Project: "lib", Suite: "LibSuite", Case: "b", Status: "failed"},
			{Project: ".", Suite: "RootSuite", Case: "r", Status: "passed"},
		},
		Coverage: []core.BuildTestCoverage{
			{Project: "lib", Suite: "LibSuite"},
			{Project: ".", Suite: "RootSuite"},
		},
	}
	merged, err := h.app.mergeBuildTestOutcomes(ctx, instance.PluginID, nil, run1)
	if err != nil {
		t.Fatalf("run 1 merge: %v", err)
	}
	p.setBuildTestOutcomes(instance.ID, merged)

	// Run 2: partial rerun covers only lib/LibSuite#b; out-of-scope RootSuite#r must be dropped.
	prev, _ := p.snapshotBuildTestOutcomes(instance.ID)
	run2 := core.BuildTestResults{
		Tests: []core.BuildTestCase{
			{Project: "lib", Suite: "LibSuite", Case: "b", Status: "passed"},
			{Project: ".", Suite: "RootSuite", Case: "r", Status: "failed"},
		},
		Coverage: []core.BuildTestCoverage{
			{Project: "lib", Suite: "LibSuite", Case: "b"},
		},
	}
	merged, err = h.app.mergeBuildTestOutcomes(ctx, instance.PluginID, prev, run2)
	if err != nil {
		t.Fatalf("run 2 merge: %v", err)
	}
	p.setBuildTestOutcomes(instance.ID, merged)

	assertStatus := func(test core.BuildDiscoveredTest, wantStatus string, wantOK bool) {
		t.Helper()
		got, ok := p.discoveredTestOutcome(&instance, test)
		if ok != wantOK || got != wantStatus {
			t.Fatalf("%s#%s = (%q, %v), want (%q, %v)", test.Suite, test.Case, got, ok, wantStatus, wantOK)
		}
	}
	assertStatus(libA, "passed", true)
	assertStatus(libB, "passed", true)
	assertStatus(rootR, "passed", true)

	// Run 3: suite-level coverage drops LibSuite#b when no longer reported.
	prev, _ = p.snapshotBuildTestOutcomes(instance.ID)
	run3 := core.BuildTestResults{
		Tests: []core.BuildTestCase{
			{Project: "lib", Suite: "LibSuite", Case: "a", Status: "passed"},
		},
		Coverage: []core.BuildTestCoverage{
			{Project: "lib", Suite: "LibSuite"},
		},
	}
	merged, err = h.app.mergeBuildTestOutcomes(ctx, instance.PluginID, prev, run3)
	if err != nil {
		t.Fatalf("run 3 merge: %v", err)
	}
	p.setBuildTestOutcomes(instance.ID, merged)
	assertStatus(libA, "passed", true)
	assertStatus(libB, "", false)
	assertStatus(rootR, "passed", true)

	// Malformed coverage with Case set but Suite empty must not widen to a project prefix.
	malformedScope := buildTestOutcomeScope(core.BuildTestResults{
		Coverage: []core.BuildTestCoverage{{Project: "lib", Case: "orphan"}},
	})
	if len(malformedScope.IDs) != 0 || len(malformedScope.Prefixes) != 0 {
		t.Fatalf("malformed coverage widened scope to %+v, want empty", malformedScope)
	}

	// Run 4: project-level coverage with zero tests clears only lib.
	prev, _ = p.snapshotBuildTestOutcomes(instance.ID)
	run4 := core.BuildTestResults{
		Coverage: []core.BuildTestCoverage{{Project: "lib"}},
	}
	merged, err = h.app.mergeBuildTestOutcomes(ctx, instance.PluginID, prev, run4)
	if err != nil {
		t.Fatalf("run 4 merge: %v", err)
	}
	p.setBuildTestOutcomes(instance.ID, merged)
	assertStatus(libA, "", false)
	assertStatus(rootR, "passed", true)
}

func TestBuildTestOutcomesWithoutCoverageReplacesExactReportedCasesOnly(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	instance := buildInstance{BuildInstance: core.BuildInstance{ID: "inst-1"}, PluginID: "dev.lithe.test.outcomes"}
	caseA := core.BuildDiscoveredTest{Suite: "Suite", Case: "a"}
	caseB := core.BuildDiscoveredTest{Suite: "Suite", Case: "b"}
	caseC := core.BuildDiscoveredTest{Suite: "OtherSuite", Case: "c"}

	run1 := core.BuildTestResults{
		Tests: []core.BuildTestCase{
			{Suite: "Suite", Case: "a", Status: "passed"},
			{Suite: "Suite", Case: "b", Status: "failed"},
			{Suite: "OtherSuite", Case: "c", Status: "skipped"},
		},
	}
	merged, err := h.app.mergeBuildTestOutcomes(ctx, instance.PluginID, nil, run1)
	if err != nil {
		t.Fatalf("run 1 merge: %v", err)
	}
	p.setBuildTestOutcomes(instance.ID, merged)

	// No Coverage: only reported Suite#b is replaced; sibling a and OtherSuite#c stay untouched.
	prev, _ := p.snapshotBuildTestOutcomes(instance.ID)
	run2 := core.BuildTestResults{
		Tests: []core.BuildTestCase{
			{Suite: "Suite", Case: "b", Status: "passed"},
		},
	}
	merged, err = h.app.mergeBuildTestOutcomes(ctx, instance.PluginID, prev, run2)
	if err != nil {
		t.Fatalf("run 2 merge: %v", err)
	}
	p.setBuildTestOutcomes(instance.ID, merged)

	for _, tc := range []struct {
		test core.BuildDiscoveredTest
		want string
	}{
		{caseA, "passed"},
		{caseB, "passed"},
		{caseC, "skipped"},
	} {
		got, ok := p.discoveredTestOutcome(&instance, tc.test)
		if !ok || got != tc.want {
			t.Fatalf("%s#%s = (%q, %v), want (%q, true)", tc.test.Suite, tc.test.Case, got, ok, tc.want)
		}
	}
}

func TestBuildTestOutcomesIsolatesSameNamedTestsAcrossProjectsAndAmbiguousReports(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	instance := buildInstance{BuildInstance: core.BuildInstance{ID: "inst-1"}, PluginID: "dev.lithe.test.outcomes"}
	sharedA := core.BuildDiscoveredTest{Suite: "SharedSuite", Case: "check", Project: &core.BuildSelection{Name: "a", Path: "a"}}
	sharedB := core.BuildDiscoveredTest{Suite: "SharedSuite", Case: "check", Project: &core.BuildSelection{Name: "b", Path: "b"}}
	uniqueA := core.BuildDiscoveredTest{Suite: "UniqueSuite", Case: "onlyInA", Project: &core.BuildSelection{Name: "a", Path: "a"}}
	unqualified := core.BuildDiscoveredTest{Suite: "SharedSuite", Case: "check"}

	discovered := p.discoveredTestsOf(&instance)
	setDiscoveredTests(discovered, []core.BuildDiscoveredTest{sharedA, sharedB, uniqueA})

	// Unqualified report must not paint ambiguous SharedSuite#check in either project,
	// while unique UniqueSuite#onlyInA may fall back to the unqualified outcome.
	run1 := core.BuildTestResults{
		Tests: []core.BuildTestCase{
			{Project: "", Suite: "SharedSuite", Case: "check", Status: "failed"},
			{Project: "", Suite: "UniqueSuite", Case: "onlyInA", Status: "passed"},
		},
	}
	merged, err := h.app.mergeBuildTestOutcomes(ctx, instance.PluginID, nil, run1)
	if err != nil {
		t.Fatalf("run 1 merge: %v", err)
	}
	p.setBuildTestOutcomes(instance.ID, merged)

	if got, ok := p.discoveredTestOutcome(&instance, sharedA); ok {
		t.Fatalf("ambiguous unqualified result painted project a: %q", got)
	}
	if got, ok := p.discoveredTestOutcome(&instance, sharedB); ok {
		t.Fatalf("ambiguous unqualified result painted project b: %q", got)
	}
	if got, ok := p.discoveredTestOutcome(&instance, uniqueA); !ok || got != "passed" {
		t.Fatalf("unique fallback = (%q, %v), want (passed, true)", got, ok)
	}
	if got, ok := p.discoveredTestOutcome(&instance, unqualified); !ok || got != "failed" {
		t.Fatalf("exact unqualified lookup = (%q, %v), want (failed, true)", got, ok)
	}

	// Qualified report for project a updates project a only; project b stays empty.
	prev, _ := p.snapshotBuildTestOutcomes(instance.ID)
	run2 := core.BuildTestResults{
		Tests: []core.BuildTestCase{
			{Project: "a", Suite: "SharedSuite", Case: "check", Status: "passed"},
		},
	}
	merged, err = h.app.mergeBuildTestOutcomes(ctx, instance.PluginID, prev, run2)
	if err != nil {
		t.Fatalf("run 2 merge: %v", err)
	}
	p.setBuildTestOutcomes(instance.ID, merged)
	if got, ok := p.discoveredTestOutcome(&instance, sharedA); !ok || got != "passed" {
		t.Fatalf("qualified project a = (%q, %v), want (passed, true)", got, ok)
	}
	if got, ok := p.discoveredTestOutcome(&instance, sharedB); ok {
		t.Fatalf("qualified project a leaked to project b: %q", got)
	}
}

func TestBuildTestOutcomesSuiteAggregationSpecialCharactersAndCap(t *testing.T) {
	records := []testOutcomeRecord{
		{id: testOutcomeID("lib", "Suite#1/a:b$c", "ok(1)"), project: "lib", suite: "Suite#1/a:b$c", caseName: "ok(1)", status: "skipped"},
		{id: testOutcomeID("lib", "Suite#1/a:b$c", "ok(2)"), project: "lib", suite: "Suite#1/a:b$c", caseName: "ok(2)", status: "passed"},
		{id: testOutcomeID("lib", "Suite#1/a:b$c", "bad"), project: "lib", suite: "Suite#1/a:b$c", caseName: "bad", status: "failed"},
		{id: testOutcomeID("lib", "Suite#1/a:b$c", "boom"), project: "lib", suite: "Suite#1/a:b$c", caseName: "boom", status: "error"},
		{id: testOutcomeID("lib", "Suite#1/a:b$c2", "ok"), project: "lib", suite: "Suite#1/a:b$c2", caseName: "ok", status: "passed"},
	}
	outcomes := newBuildTestOutcomes("dev.lithe.test.outcomes", records)
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project
	instance := buildInstance{BuildInstance: core.BuildInstance{ID: "inst-1"}, PluginID: "dev.lithe.test.outcomes"}
	p.setBuildTestOutcomes(instance.ID, outcomes)

	suiteOne := core.BuildDiscoveredTest{Suite: "Suite#1/a:b$c", Project: &core.BuildSelection{Path: "lib"}}
	suiteTwo := core.BuildDiscoveredTest{Suite: "Suite#1/a:b$c2", Project: &core.BuildSelection{Path: "lib"}}
	if got, ok := p.discoveredTestOutcome(&instance, suiteOne); !ok || got != "error" {
		t.Fatalf("suiteOne severity = (%q, %v), want (error, true)", got, ok)
	}
	if got, ok := p.discoveredTestOutcome(&instance, suiteTwo); !ok || got != "passed" {
		t.Fatalf("suiteTwo severity = (%q, %v), want (passed, true)", got, ok)
	}

	// Verify tail cap at testMaxRows keeps the newest outcomes.
	huge := make([]testOutcomeRecord, testMaxRows+5)
	for i := range huge {
		name := fmt.Sprintf("case-%d", i)
		huge[i] = testOutcomeRecord{id: testOutcomeID(".", "BigSuite", name), project: ".", suite: "BigSuite", caseName: name, status: "passed"}
	}
	capped := newBuildTestOutcomes("dev.lithe.test.outcomes", huge)
	if len(capped.records) != testMaxRows {
		t.Fatalf("len(capped.records) = %d, want %d", len(capped.records), testMaxRows)
	}
	if capped.records[0].caseName != "case-5" || capped.records[testMaxRows-1].caseName != fmt.Sprintf("case-%d", testMaxRows+4) {
		t.Fatalf("capped range = [%s .. %s], want newest tail", capped.records[0].caseName, capped.records[testMaxRows-1].caseName)
	}
}

func TestBuildTestOutcomesEndToEndProviderRerunAndRevocation(t *testing.T) {
	h := providerTestsHarnessWith(t, providerDiscoveryManifest(t))
	root := t.TempDir()
	for _, marker := range []string{"fixture.marker", "discovery.marker"} {
		if err := os.WriteFile(filepath.Join(root, marker), []byte("fixture\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "lib"), 0o700); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	tool := filepath.Join(bin, "fixture-tool")
	if runtime.GOOS == "windows" {
		tool += ".exe"
		t.Setenv("PATHEXT", ".EXE")
	}
	if err := writeFakeExecutable(tool); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
	h.open(root)
	p := h.app.project
	if p == nil {
		t.Fatal("the project did not open")
	}
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	if !h.app.chrome.isOpen(catalogIndex[itemBuild]) {
		h.app.reduceChrome(core.ToggleChrome(itemBuild))
	}
	h.app.invalidator.Invalidate()
	h.settle()
	awaitStateWithin(t, h, 60*time.Second, "provider model", func() bool {
		instance := p.selectedBuildInstance()
		return instance != nil && instance.modelLoaded && len(instance.Model.Targets) == 2
	})
	instance := p.selectedBuildInstance()
	setBuildNodeOpen(t, p, laidOutBuildRows(t, h, p), true, i18n.Shared(h.app.language(), "native.discoveredTests"))
	h.app.invalidator.Invalidate()
	h.settle()
	h.clickNamed(i18n.Shared(h.app.language(), "native.discoverTests"))
	awaitStateWithin(t, h, 60*time.Second, "discovered tests", func() bool {
		tests := p.build.discovered[instance.ID]
		return tests != nil && !tests.loading && tests.loaded
	})

	// Run the discovered test through the real provider + Core build.mergeTestOutcomes.
	libPass := core.BuildDiscoveredTest{Suite: "LibSuite", Case: "libPasses", Project: &core.BuildSelection{Name: "library", Path: "lib"}}
	h.app.runDiscoveredTest(p, instance, libPass)
	awaitStateWithin(t, h, 60*time.Second, "provider test finish", func() bool {
		return !p.tests.running && (p.tests.hasResults || p.tests.failed != "")
	})
	if p.tests.failed != "" {
		t.Fatalf("provider test failed: %s", p.tests.failed)
	}
	if got, ok := p.discoveredTestOutcome(instance, libPass); !ok || got != "passed" {
		t.Fatalf("after provider run, libPasses outcome = (%q, %v), want (passed, true)", got, ok)
	}
	reqBytes, err := os.ReadFile(filepath.Join(root, "test-request.json"))
	if err != nil || !json.Valid(reqBytes) {
		t.Fatalf("provider request json invalid or missing: err=%v bytes=%q", err, reqBytes)
	}

	// Interrupted and errored runs leave merged history intact.
	p.tests.generation++
	p.tests.running = true
	h.app.finishTestInterrupted(p, p.tests.generation, testSelection{instanceID: instance.ID}, core.BuildTestTermination{Kind: "cancelled"})
	if got, ok := p.discoveredTestOutcome(instance, libPass); !ok || got != "passed" {
		t.Fatalf("after interrupted run, libPasses outcome = (%q, %v), want (passed, true)", got, ok)
	}
	p.tests.generation++
	p.tests.running = true
	h.app.finishTestError(p, p.tests.generation, errors.New("boom"))
	if got, ok := p.discoveredTestOutcome(instance, libPass); !ok || got != "passed" {
		t.Fatalf("after errored run, libPasses outcome = (%q, %v), want (passed, true)", got, ok)
	}

	// Saving/revoking one instance's discovery drops discovered tests but preserves outcomes.
	p.revokeBuildTests(instance.ID)
	if p.build.discovered[instance.ID] != nil {
		t.Fatal("expected discovery cleared after revokeBuildTests")
	}
	if got, ok := p.discoveredTestOutcome(instance, libPass); !ok || got != "passed" {
		t.Fatalf("after revokeBuildTests, libPasses outcome = (%q, %v), want (passed, true)", got, ok)
	}

	// Plugin unload clears outcomes and bumps revision so stale updates are discarded.
	staleRev := p.build.testOutcomesRev
	p.revokePluginBuildTests(instance.PluginID)
	if p.build.testOutcomes[instance.ID] != nil {
		t.Fatal("expected plugin outcomes cleared after revokePluginBuildTests")
	}
	if p.build.testOutcomesRev == staleRev {
		t.Fatal("expected testOutcomesRev bumped after revokePluginBuildTests")
	}
	staleOutcomes := newBuildTestOutcomes(instance.PluginID, []testOutcomeRecord{{id: testOutcomeID("lib", "LibSuite", "libPasses"), project: "lib", suite: "LibSuite", caseName: "libPasses", status: "failed"}})
	p.tests.generation++
	p.tests.running = true
	h.app.finishTestRunWithOutcomes(p, p.tests.generation, testSelection{instanceID: instance.ID}, core.BuildTestResults{Summary: core.BuildTestSummary{Total: 1, Passed: 1}}, core.BuildTestTermination{Kind: "exited", ExitCode: new(int)}, &buildTestOutcomeUpdate{
		instanceID: instance.ID,
		rev:        staleRev,
		outcomes:   staleOutcomes,
	})
	if got, ok := p.discoveredTestOutcome(instance, libPass); ok {
		t.Fatalf("stale outcome update overwrote revoked history: %q", got)
	}

	// Full detection replacement clears all outcomes.
	p.setBuildTestOutcomes(instance.ID, staleOutcomes)
	p.revokeAllBuildTests()
	if len(p.build.testOutcomes) != 0 {
		t.Fatalf("expected all outcomes cleared after revokeAllBuildTests, got %d", len(p.build.testOutcomes))
	}

	// invalidateBuild clears outcomes and keeps testOutcomesRev strictly advancing
	// so a stale pre-invalidation update cannot land after rebuild with generation 1.
	savedInstance := *instance
	p.setBuildTestOutcomes(savedInstance.ID, staleOutcomes)
	preInvalidateRev := p.build.testOutcomesRev
	h.app.invalidateBuild(p)
	if len(p.build.testOutcomes) != 0 {
		t.Fatalf("expected outcomes cleared after invalidateBuild, got %d", len(p.build.testOutcomes))
	}
	if p.build.testOutcomesRev <= preInvalidateRev {
		t.Fatalf("testOutcomesRev after invalidateBuild = %d, want > %d", p.build.testOutcomesRev, preInvalidateRev)
	}
	p.build.instances = []buildInstance{savedInstance}
	p.tests.generation++
	p.tests.running = true
	h.app.finishTestRunWithOutcomes(p, p.tests.generation, testSelection{instanceID: savedInstance.ID}, core.BuildTestResults{Summary: core.BuildTestSummary{Total: 1, Passed: 1}}, core.BuildTestTermination{Kind: "exited", ExitCode: new(int)}, &buildTestOutcomeUpdate{
		instanceID: savedInstance.ID,
		rev:        preInvalidateRev,
		outcomes:   staleOutcomes,
	})
	if got, ok := p.discoveredTestOutcome(&savedInstance, libPass); ok {
		t.Fatalf("stale update landed after invalidateBuild: %q", got)
	}

	// Merge failure still publishes Tests window results and records backgroundFailed.
	recorder := newBuildOptionLogRecorder()
	prevLog := h.app.logSink
	h.app.logSink = recorder
	t.Cleanup(func() { h.app.logSink = prevLog })
	fm := &failingMergeKernel{Client: core.NewClient(), err: errors.New("synthetic merge failure")}
	h.app.kernel = fm
	p.tests.generation++
	p.tests.running = true
	p.tests.failed = ""
	res := core.BuildTestResults{Tests: []core.BuildTestCase{{Suite: "S", Case: "c", Status: "passed"}}, Summary: core.BuildTestSummary{Total: 1, Passed: 1}}
	h.app.finishTestRunWithOutcomes(p, p.tests.generation, testSelection{instanceID: savedInstance.ID}, res, core.BuildTestTermination{Kind: "exited", ExitCode: new(int)}, &buildTestOutcomeUpdate{
		instanceID: savedInstance.ID,
		rev:        p.build.testOutcomesRev,
		err:        fm.err,
	})
	if !p.tests.hasResults || p.tests.verdict.Outcome != "passed" {
		t.Fatalf("merge failure blocked Tests publication: hasResults=%v verdict=%+v", p.tests.hasResults, p.tests.verdict)
	}
	if got, ok := p.discoveredTestOutcome(&savedInstance, core.BuildDiscoveredTest{Suite: "S", Case: "c"}); ok {
		t.Fatalf("failed merge unexpectedly mutated outcomes: %q", got)
	}
	loggedMergeFailure := false
	for _, ev := range loggedEvents(recorder.treeRecordingLog, backgroundFailedEvent) {
		if ev.Fields["operation"] == "build_test_outcome_merge" {
			loggedMergeFailure = true
			break
		}
	}
	if !loggedMergeFailure {
		t.Fatalf("expected %s event for build_test_outcome_merge, got %+v", backgroundFailedEvent, loggedEvents(recorder.treeRecordingLog, backgroundFailedEvent))
	}
	// Verify the failing merge kernel itself propagates the error cleanly from mergeBuildTestOutcomes.
	if _, err := h.app.mergeBuildTestOutcomes(context.Background(), savedInstance.PluginID, nil, res); err == nil || !strings.Contains(err.Error(), "synthetic merge failure") || fm.calls.Load() != 1 {
		t.Fatalf("mergeBuildTestOutcomes error = %v, calls = %d", err, fm.calls.Load())
	}
}
