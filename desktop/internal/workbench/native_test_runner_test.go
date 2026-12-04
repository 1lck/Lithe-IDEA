package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
)

// exerciseRunnerMarkers drives the gutter, the backend host methods and the Tests tree.
// The fixture backend returns failing then passing reports for the same selection.
func exerciseRunnerMarkers(t *testing.T, build func(Options) *harness, capture func(string)) {
	t.Helper()
	var h *harness
	var ref pluginservice.ContextRef
	var marker atomic.Value
	marker.Store("test")
	var runs atomic.Int32
	var docID string
	call := func(method string, params map[string]any) json.RawMessage {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		caller := pluginhost.WithCaller(ctx, pluginhost.Caller{PluginID: navFixturePluginID, SessionID: "nav-fixture"})
		params["context"] = ref
		raw, err := json.Marshal(params)
		if err != nil {
			t.Error(err)
			return nil
		}
		result, refused := h.app.plugins.HostServices.Respond(caller, pluginhost.MethodPrefix+method, raw)
		if refused != nil {
			t.Errorf("%s refused: %+v", method, refused)
			return nil
		}
		return result
	}
	options, kernel := editorActionFixture(t, nil, func(raw json.RawMessage) json.RawMessage {
		var request struct{ ActionID, RunID, Outcome, Suite, Case string }
		if err := json.Unmarshal(raw, &request); err != nil {
			t.Error(err)
			return nil
		}
		switch {
		case request.ActionID != "":
			call("tests/start", map[string]any{"runner": "nav.invoke", "filters": []string{"case"}, "suite": "Checkout", "onFinish": "nav.invoke"})
		case request.Outcome != "":
			var page struct{ Tests []struct{ Status string } }
			if err := json.Unmarshal(call("tests/results", map[string]any{"runID": request.RunID}), &page); err != nil || len(page.Tests) != 1 {
				t.Errorf("result page: %+v, %v", page, err)
				return nil
			}
			marker.Store("test-" + page.Tests[0].Status)
			reply, _ := json.Marshal(map[string]any{"documents": []string{docID}})
			return reply
		case request.RunID != "":
			run := runs.Add(1)
			var suite, testCase string
			if run <= 3 {
				suite = "Checkout"
			}
			if run == 2 {
				testCase = "adds item"
			}
			if request.Suite != suite || request.Case != testCase {
				t.Errorf("runner received the wrong selection: %s", raw)
			}
			status, message := "passed", ""
			if run == 1 {
				status, message = "failed", "expected 500, got 550"
			}
			return json.RawMessage(fmt.Sprintf(`{"exitCode":0,"testResults":{"format":"litheTestResults","version":0,"tests":[{"suite":"Checkout","case":"adds item","status":%q,"message":%q,"durationMillis":19,"path":"Checkout.java","line":2}]}}`, status, message))
		}
		return json.RawMessage(`{}`)
	})
	kernel.collectFn = func(json.RawMessage) json.RawMessage {
		return json.RawMessage(fmt.Sprintf(`{"actions":[{"id":"case","range":{"start":{"line":2,"column":1},"end":{"line":2,"column":9}},"title":"Run adds item","icon":%q,"invoke":{"functionID":"nav.invoke","params":{}}},{"id":"neighbor","range":{"start":{"line":3,"column":1},"end":{"line":3,"column":9}},"title":"Run empty cart","icon":"test-skipped","invoke":{"functionID":"nav.invoke","params":{}}}]}`, marker.Load().(string)))
	}
	kernel.invokeProgress = json.RawMessage(`{"message":"检查 café"}`)
	installTestsPanelPlugin(t, options.PluginRoot)
	h = build(options)
	h.app.setConsoleEncoding("gbk")
	if err := h.app.plugins.Manager.SetEnabled("dev.lithe.test.tests-panel", true); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeFixture(t, root, map[string]string{"fixture.test": "", "Checkout.java": "class Checkout {\n  void addsItem() {}\n  void emptyCart() {}\n}\n"})
	installTestRunner(t, root)
	h.open(root)
	p := h.app.project
	h.app.openFile(p, filepath.Join(root, "Checkout.java"))
	h.settle()
	d := documentNamed(p, "Checkout.java")
	if d == nil {
		t.Fatal("source was not opened")
	}
	docID = strconv.Itoa(d.id)
	ref = h.app.plugins.Contexts.Open(root).ContextRef
	installCollectedNavActions(t, h, kernel, p, d)
	cell := findGutterIconCell(t, d, 1, 0)
	h.sendClick(center(cell))
	awaitMarker := func(status, wantTip string) {
		t.Helper()
		h.await("native Tests "+status+" and updated gutter", func() bool {
			return p.tests.hasResults && len(p.tests.results.Tests) == 1 && p.tests.results.Tests[0].Status == status && len(d.actions) == 2 && d.actions[0].Icon == "test-"+status && d.actions[1].Icon == "test-skipped" && !p.tests.feedback
		})
		// Re-enter the result row after clicking it dismissed the previous tooltip.
		if err := h.driver.Move(0, 0); err != nil {
			t.Fatal(err)
		}
		tip, _ := h.restForTip(h.pageHit("adds item").Bounds)
		if tip != wantTip {
			t.Errorf("%s case tooltip = %q, want %q", status, tip, wantTip)
		}
		count := 0
		for _, label := range h.driver.Snapshot().Labels {
			if label.Value == p.tests.status {
				count++
			}
		}
		if count != 1 {
			t.Errorf("%s verdict appears %d times, want one result summary", status, count)
		}
	}
	awaitMarker("failed", h.app.text.Tests.OpenLocation)
	if !h.shows("expected 500, got 550") {
		t.Fatal("the selected failure's report message is missing from the detail pane")
	}
	h.await("default workspace test instance", func() bool { return p.testInstance() != nil })
	if got := p.tests.output.all(); got != "检查 café\n" {
		t.Errorf("plugin JSON progress with GBK console = %q", got)
	}
	if !p.canRerunTestFilter("case") || p.canRerunTestFilter("suite") {
		t.Fatal("row actions ignore runner filters")
	}
	if capture != nil {
		capture("failed")
	}
	h.sendNamed("adds item")
	h.sendNamed(h.app.text.Tests.RerunCase)
	awaitMarker("passed", i18n.Shared(h.app.language(), "git.jumpToSource"))
	if _, ok := h.findPageHit(i18n.Shared(h.app.language(), "git.jumpToSource")); ok {
		t.Fatal("passed case still offers the detail footer's source action")
	}
	h.pageHit("Checkout.java:2") // the decoded location remains a link
	if capture != nil {
		capture("passed")
	}
	instances := p.build.instances
	p.build.instances = nil
	h.redraw()
	h.clickNamed(h.app.text.Tests.Rerun)
	h.await("original suite after row rerun", func() bool { return runs.Load() == 3 && p.tests.hasResults && !p.tests.feedback })
	p.build.instances = instances
	_, err := callOnWindow(h, "whole-run-only test runner", func(context.Context) (json.RawMessage, error) {
		return call("tests/start", map[string]any{"runner": "nav.invoke", "onFinish": "nav.invoke"}), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	h.await("whole-run-only result", func() bool { return runs.Load() == 4 && p.tests.hasResults && !p.tests.feedback })
	h.redraw()
	if p.canRerunTestFilter("case") || p.canRerunTestFilter("suite") {
		t.Fatal("unsupported row reruns are visible")
	}
	if _, ok := h.findPageHit(h.app.text.Tests.RerunCase); ok {
		t.Fatal("whole-run-only runner exposes a case rerun in the detail pane")
	}
	if _, ok := h.findPageHit(h.app.text.Tests.RunAll); !ok {
		t.Fatal("independent workspace run hid the default build's Run All action")
	}
	if capture != nil {
		capture("workspace")
	}
	h.app.plugins.Host.Stop(navFixturePluginID)
	h.redraw()
	if !h.pageHit(h.app.text.Tests.Rerun).Disabled {
		t.Fatal("rerun remained enabled for an expired standalone runner")
	}
	ended := i18n.Shared(h.app.language(), "desktop.tests.runnerSessionEnded")
	if !slices.ContainsFunc(h.driver.Snapshot().Labels, func(label app.Label) bool { return label.Value == ended }) {
		t.Fatal("expired runner left no explanation alongside its results")
	}
	if capture != nil {
		capture("expired")
	}
	h.clickNamed(h.app.text.Tests.RunAll)
	awaitTestRun(t, h, p)
	if instance := p.testInstance(); !p.tests.hasResults || instance == nil || p.tests.last.source != nil || p.tests.last.instanceID != instance.ID {
		t.Fatalf("Run All did not run the default build: %s", p.tests.failed)
	}
	h.redraw()
	if _, ok := h.findPageHit(h.app.text.Tests.RunAll); ok {
		t.Fatal("ordinary default workspace run has duplicate toolbar actions")
	}
}

// Start through the backend service, using the ordinary command planner and a real JUnit
// file. A second request naming another contribution must not fall back to the default.
func TestNativeTestsStartOwnBuildInstance(t *testing.T) {
	options, kernel := editorActionFixture(t, nil, nil)
	file := filepath.Join(options.PluginRoot, navFixturePluginID, "1.0.0", "plugin.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var manifest, build map[string]json.RawMessage
	if err = json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal([]byte(testsPanelManifest), &build); err != nil {
		t.Fatal(err)
	}
	manifest["requires"] = json.RawMessage(`{"backend":0,"buildSystems":0}`)
	manifest["permissions"] = json.RawMessage(`["backend.launch","tests.start","process.build","editor.actions","documents.read"]`)
	manifest["activationEvents"] = json.RawMessage(`["onWorkspaceOpen","onBuildSystem:fixture-tests"]`)
	manifest["buildSystems"] = build["buildSystems"]
	raw, err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, options)
	if err = h.app.plugins.Manager.SetEnabled(navFixturePluginID, true); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeFixture(t, root, map[string]string{"fixture.test": "fixture", "tests/fixture_test.go": "package fixture\n\n// failure\n"})
	installTestRunner(t, root)
	p := openTestsPanel(t, h, root)
	if p.testInstance() == nil {
		t.Fatal("fixture build system was not detected")
	}
	// A different contributor owns the first workspace instance in this window.
	defaultBuild := *p.testInstance()
	defaultBuild.ID += "-default"
	defaultBuild.PluginID = "dev.lithe.test.default"
	p.build.instances = append([]buildInstance{defaultBuild}, p.build.instances...)
	start := func(system string) error {
		return startNativeFixtureTests(h, kernel, map[string]any{"root": ".", "buildSystemID": system})
	}
	if err = start("foreign"); err == nil || err.Error() != pluginservice.CodeNotFound {
		t.Fatalf("foreign instance = %v", err)
	}
	if err = start("fixture-tests"); err != nil {
		t.Fatal(err)
	}
	awaitTestRun(t, h, p)
	if !p.tests.hasResults || p.tests.results.Summary.Failed != 1 || p.tests.results.Summary.Passed != 1 || p.tests.last.source.PluginID() != navFixturePluginID {
		t.Fatalf("native test source or JUnit result was lost: %s, %+v", p.tests.failed, p.tests.results.Summary)
	}
	h.redraw()
	if _, ok := h.findPageHit(h.app.text.Tests.RunAll); !ok || p.tests.last.instanceID == defaultBuild.ID {
		t.Fatal("plugin workspace run did not keep the separate default build action")
	}
	h.await("test completion callback", func() bool { return !p.tests.feedback })
	originalID := p.tests.last.instanceID
	h.app.plugins.Host.Stop(navFixturePluginID)
	h.app.rerunTests(p)
	if !p.tests.running || p.tests.last.source != nil || p.tests.last.instanceID != originalID {
		t.Fatal("expired callback prevented an ordinary rerun on the original build instance")
	}
	awaitTestRun(t, h, p)
}

func TestNativeTestRunnerGutterAndRowRerun(t *testing.T) {
	exerciseRunnerMarkers(t, func(options Options) *harness { return newHarnessWithOptions(t, options) }, nil)
}

func TestNativeTestRunnerKeepsProjectAcrossRowReruns(t *testing.T) {
	options, kernel := editorActionFixture(t, nil, func(raw json.RawMessage) json.RawMessage {
		var request struct{ Project, Suite, Case, Outcome string }
		if err := json.Unmarshal(raw, &request); err != nil {
			t.Error(err)
			return nil
		}
		if request.Outcome != "" {
			return json.RawMessage(`{}`)
		}
		if request.Case != "" && (request.Project != "web" || request.Suite != "Checkout" || request.Case != "adds item") {
			t.Errorf("case rerun received the wrong selection: %s", raw)
		}
		if request.Project == "" {
			return json.RawMessage(`{"exitCode":0,"testResults":{"format":"litheTestResults","version":0,"tests":[{"project":"web","suite":"Checkout","case":"adds item","status":"passed"},{"project":"worker","suite":"Checkout","case":"adds item","status":"passed"}]}}`)
		}
		return json.RawMessage(`{"exitCode":0,"testResults":{"format":"litheTestResults","version":0,"tests":[{"suite":"Checkout","case":"adds item","status":"passed"}]}}`)
	})
	h := newHarnessWithOptions(t, options)
	if err := h.app.plugins.Manager.SetEnabled(navFixturePluginID, true); err != nil {
		t.Fatal(err)
	}
	h.open(t.TempDir())
	p := h.app.project
	generation := p.tests.generation
	if err := startNativeFixtureTests(h, kernel, map[string]any{"runner": "nav.invoke", "filters": []string{"suite", "case"}}); err != nil {
		t.Fatal(err)
	}
	awaitCases := func(count int) {
		t.Helper()
		generation++
		h.await("standalone report and callback", func() bool { return p.tests.generation == generation && p.tests.hasResults && !p.tests.feedback })
		if got := len(p.tests.results.Tests); got != count {
			t.Fatalf("run %d reported %d cases, want %d", generation, got, count)
		}
	}
	awaitCases(2)
	h.app.rerunTestRow(p, "web", "Checkout", "")
	awaitCases(1)
	test := p.tests.results.Tests[0]
	h.app.rerunTestRow(p, test.Project, test.Suite, test.Case)
	awaitCases(1)
	h.app.rerunTests(p)
	awaitCases(2)
}

// startNativeFixtureTests sends the same scoped host request for build and standalone fixtures.
func startNativeFixtureTests(h *harness, kernel *navActionKernel, params map[string]any) error {
	params["context"] = h.app.plugins.Contexts.Open(h.app.project.root).ContextRef
	params["onFinish"] = "nav.invoke"
	_, err := callOnWindow(h, "start plugin tests", func(ctx context.Context) (json.RawMessage, error) {
		session, err := h.app.plugins.Host.EnsureBackend(ctx, navFixturePluginID)
		if err != nil {
			return nil, err
		}
		select {
		case <-kernel.ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		raw, err := json.Marshal(params)
		if err != nil {
			return nil, err
		}
		caller := pluginhost.WithCaller(ctx, pluginhost.Caller{PluginID: navFixturePluginID, SessionID: session.Session.ID})
		reply, failure := h.app.plugins.HostServices.Respond(caller, pluginhost.MethodPrefix+"tests/start", raw)
		if failure != nil {
			return nil, fmt.Errorf("%s", failure.Code)
		}
		return reply, nil
	})
	return err
}
