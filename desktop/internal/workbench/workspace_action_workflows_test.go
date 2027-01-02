package workbench

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func TestIDEOperationWaitOutcomeAndDiagnostics(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p, conn := workspaceActionProject(t, h)
	await := func(op *workspaceOperation, ms int) map[string]any {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		wait := ms
		answer := make(chan any, 1)
		go func() {
			answer <- h.app.awaitWorkspaceLaunch(ctx, conn, "build", &wait, func(*project) (*workspaceOperation, any) {
				return op, nil
			})
		}()
		return workspaceActionObject(t, awaitValueWithin(t, h, 4*time.Second, answer, "workspace operation wait"))
	}

	op := p.recordWorkspaceOperation("build", "Compile", "")
	short := await(op, 0)
	if short["operationID"] != op.ID || short["finished"] != false || op.State != "preparing" {
		t.Fatalf("timeout changed operation: %+v", short)
	}
	set, err := buildDiagnosticsSet(p.root, "builder", []core.BuildDiagnostic{
		{Path: "src/a.c", Line: 4, Severity: "error", Message: "unknown"},
	})
	if err != nil {
		t.Fatal(err)
	}
	op.diagnostics = set
	exit := 1
	op.settle("failed", &exit, 0, "")
	op.settle("cancelled", nil, 0, "")
	done := await(op, 100)
	n, ok := workspaceActionIntValue(t, done["errorCount"])
	if !ok || n != 1 || done["finished"] != true || done["failureKind"] != "diagnostics" {
		t.Fatalf("outcome: %+v", done)
	}
	rows, ok := done["diagnostics"].([]map[string]any)
	if !ok || len(rows) != 1 || rows[0]["path"] != "src/a.c" || rows[0]["severity"] != "error" {
		t.Fatalf("inconsistent diagnostic position or severity: %+v", done)
	}
	line, ok := workspaceActionIntValue(t, rows[0]["line"])
	if !ok || line != 4 {
		t.Fatalf("line = %#v, want 4", rows[0]["line"])
	}

	// Launch failure without structured diagnostics reports LAUNCH_FAILED with the failure reason.
	noDiag := p.recordWorkspaceOperation("run", "Broken", "cfg")
	noDiag.settle("failed", nil, 0, "executable not found")
	launchErr := await(noDiag, 100)
	if workspaceActionFailureCode(launchErr) != "LAUNCH_FAILED" {
		t.Fatalf("launch failure without diagnostics = %+v, want LAUNCH_FAILED", launchErr)
	}
	if errObj, _ := launchErr["error"].(map[string]string); errObj["message"] != "executable not found" {
		t.Fatalf("launch failure message = %+v", launchErr)
	}

	// Launch failure with decoded compile diagnostics preserves diagnostics, failureKind and message.
	withDiag := p.recordWorkspaceOperation("run", "CompileFail", "cfg")
	diagSet, err := buildDiagnosticsSet(p.root, "builder", []core.BuildDiagnostic{
		{Path: "src/App.java", Line: 12, Severity: "error", Message: "cannot find symbol"},
	})
	if err != nil {
		t.Fatal(err)
	}
	withDiag.diagnostics = diagSet
	withDiag.settle("failed", nil, 0, "Compilation failed during run preparation")
	diagRes := await(withDiag, 100)
	if diagRes["failureKind"] != "diagnostics" || diagRes["message"] != "Compilation failed during run preparation" || diagRes["finished"] != true {
		t.Fatalf("launch failure with diagnostics = %+v", diagRes)
	}
	if errCount, ok := workspaceActionIntValue(t, diagRes["errorCount"]); !ok || errCount != 1 {
		t.Fatalf("errorCount = %+v", diagRes)
	}
}

func TestFinishBuildErrorMapsPluginFunctionCancelled(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p, _ := workspaceActionProject(t, h)
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"function cancelled", &pluginservice.FunctionError{Code: "plugin.function.cancelled", Message: "build cancelled"}},
		{"provider cancelled", &buildprovider.ProviderError{Code: "cancelled", Message: "cancelled"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			op := h.app.beginBuildOperation(p, "run", "App", "cfg", nil)
			h.app.post(func(a *App) { a.finishBuildError(p, op, tc.err) })
			h.settle()
			if op.ide.State != "cancelled" {
				t.Fatalf("state = %q, want cancelled", op.ide.State)
			}
		})
	}
}

func TestWorkspaceActionRunWaitingThroughWorkspace(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeWorkspaceActionRunConfigs(t, root, "local.yaml", workspaceActionRunExecutableConfig("user:quick", "Quick", "project", executable, []string{"-test.run=^TestWorkspaceActionRunHelperProcess$"}, map[string]string{"LITHE_TEST_WORKSPACE_RUN_MODE": "quick"}, false))
	h, p, _ := openWorkspaceActionRunProject(t, root)
	cleanupWorkspaceActionRunProcess(t, h, p)
	request := connectWorkspaceActionClient(t, h, p)
	raw := request("run/startConfiguration", map[string]any{"configurationID": "user:quick", "waitMilliseconds": 5000})
	var got struct {
		OperationID, State string
		Finished           bool
		ExitCode           *int
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if !got.Finished || got.OperationID == "" || got.State != "completed" || got.ExitCode == nil || *got.ExitCode != 0 {
		t.Fatalf("wait: %s", raw)
	}
}

type stubBuildDiagnosticsKernel struct {
	*testKernel
	decode func(ctx context.Context, req core.BuildDecodeDiagnosticsRequest) ([]core.BuildDiagnostic, error)
}

func (k *stubBuildDiagnosticsKernel) DecodeBuildDiagnostics(ctx context.Context, _ json.RawMessage, _ string, req core.BuildDecodeDiagnosticsRequest) ([]core.BuildDiagnostic, error) {
	if k.decode == nil {
		return nil, nil
	}
	return k.decode(ctx, req)
}

func TestRunDeclaredProcessWithDiagnosticsPreservesProblemsAndStopsRaceFree(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var nextDiagnostics []core.BuildDiagnostic
	var decodeOutputs []string
	kernel := &stubBuildDiagnosticsKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		decode: func(_ context.Context, req core.BuildDecodeDiagnosticsRequest) ([]core.BuildDiagnostic, error) {
			decodeOutputs = append(decodeOutputs, req.Output)
			out := make([]core.BuildDiagnostic, len(nextDiagnostics))
			copy(out, nextDiagnostics)
			return out, nil
		},
	}
	h := newHarness(t, kernel)
	p, _ := workspaceActionProject(t, h)
	inst := buildInstance{
		BuildInstance: core.BuildInstance{
			ID:            "inst-synth",
			BuildSystemID: "synth",
		},
		PluginID: "dev.lithe.test.synth",
		Version:  "1.0.0",
		System:   pluginservice.BuildSystemDeclaration{DisplayName: "Synth"},
	}
	p.build.instances = []buildInstance{inst}
	seedSet, err := buildDiagnosticsSet(p.root, "Synth", []core.BuildDiagnostic{
		{Path: "src/Broken.java", Line: 10, Severity: "error", Message: "existing problems diagnostic"},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.app.buildDiagnostics = map[string]*plugindiag.Set{inst.ID: seedSet}
	spec := buildprocess.Spec{
		Executable:       executable,
		Arguments:        []string{"-test.run=^TestWorkspaceActionRunHelperProcess$"},
		WorkingDirectory: p.root,
		Environment:      map[string]string{"LITHE_TEST_WORKSPACE_RUN_MODE": "exit-fail"},
	}

	runOnce := func(stopConcurrently bool) *buildOperation {
		t.Helper()
		op := h.app.beginBuildOperation(p, "run", "App", "cfg", nil)
		startGen := p.build.generation
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		done := make(chan func(*App), 1)
		go func() {
			done <- h.app.runDeclaredProcessWithDiagnostics(ctx, p, op, spec, &declaredRunDiagnostics{
				kernel:   kernel,
				instance: inst,
				startGen: startGen,
			})
		}()
		if stopConcurrently {
			h.app.post(func(a *App) { op.stop() })
		}
		apply := awaitValueWithin(t, h, 5*time.Second, done, "runDeclaredProcessWithDiagnostics")
		h.app.post(apply)
		h.settle()
		return op
	}

	// 1. Failed run that decodes 0 diagnostics must preserve existing Problems diagnostics
	// while still marking op.ide.diagnostics as an empty set (errorCount: 0).
	nextDiagnostics = nil
	opEmpty := runOnce(false)
	if len(decodeOutputs) != 1 || !strings.Contains(decodeOutputs[0], "failing-run") {
		t.Fatalf("DecodeBuildDiagnostics outputs = %q, want failing-run", decodeOutputs)
	}
	if opEmpty.ide == nil || opEmpty.ide.State != "failed" {
		t.Fatalf("failed run ide state = %+v, want failed", opEmpty.ide)
	}
	if opEmpty.ide.diagnostics == nil || len(opEmpty.ide.diagnostics.All()) != 0 {
		t.Fatalf("op.ide.diagnostics = %v, want non-nil empty set", opEmpty.ide.diagnostics)
	}
	kept := h.app.buildDiagnostics[inst.ID]
	if kept == nil || len(kept.All()) != 1 || kept.All()[0].Message != "existing problems diagnostic" {
		t.Fatalf("existing Problems diagnostics were wiped: %+v", kept)
	}

	// 2. Failed run that decodes compiler diagnostics updates both Problems and op.ide.diagnostics.
	nextDiagnostics = []core.BuildDiagnostic{
		{Path: "src/App.java", Line: 4, Severity: "error", Message: "cannot find symbol"},
	}
	opWithDiag := runOnce(false)
	updated := h.app.buildDiagnostics[inst.ID]
	if updated == nil || len(updated.All()) != 1 || updated.All()[0].Message != "cannot find symbol" {
		t.Fatalf("Problems diagnostics not updated: %+v", updated)
	}
	if opWithDiag.ide.diagnostics == nil || len(opWithDiag.ide.diagnostics.All()) != 1 || opWithDiag.ide.diagnostics.All()[0].Message != "cannot find symbol" {
		t.Fatalf("op.ide.diagnostics not updated: %+v", opWithDiag.ide.diagnostics)
	}

	// 3. Concurrent stop on the window thread while the background goroutine finishes
	// process.Wait() must be race-free (-race) and must not wipe Problems diagnostics.
	h.app.buildDiagnostics[inst.ID] = seedSet
	nextDiagnostics = nil
	for range 3 {
		runOnce(true)
	}
	afterStop := h.app.buildDiagnostics[inst.ID]
	if afterStop == nil || len(afterStop.All()) != 1 || afterStop.All()[0].Message != "existing problems diagnostic" {
		t.Fatalf("concurrent stop wiped Problems diagnostics: %+v", afterStop)
	}
}
