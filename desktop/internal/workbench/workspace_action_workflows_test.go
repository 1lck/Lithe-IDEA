package workbench

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestIDEOutputFilters(t *testing.T) {
	lines := []string{"progress", "a: Warning: x", "b: ERROR: x", "c: 错误: y", "d: 警告: z"}
	for _, tc := range []struct {
		q         workspaceOutputQuery
		want      string
		truncated bool
	}{
		{workspaceOutputQuery{TailLines: 2}, "c: 错误: y\nd: 警告: z\n", true},
		{workspaceOutputQuery{Level: "warning"}, "a: Warning: x\nd: 警告: z\n", false},
		{workspaceOutputQuery{Level: "error", Contains: "X"}, "b: ERROR: x\n", false},
		{workspaceOutputQuery{Level: "errorOrWarning", TailLines: 1}, "d: 警告: z\n", true},
		{workspaceOutputQuery{Contains: "absent"}, "", false},
	} {
		text, cut := tc.q.filter(lines)
		if text != tc.want || cut != tc.truncated {
			t.Fatalf("%+v gave %q %v", tc.q, text, cut)
		}
	}
	text, cut := (workspaceOutputQuery{TailLines: 1}).filter([]string{strings.Repeat("界", 40000) + "end"})
	if !cut || !utf8.ValidString(text) || !strings.HasSuffix(text, "end\n") || len(text) > 32768 {
		t.Fatal("tail did not keep a valid bounded suffix")
	}
}

func TestIDEOperationWaitOutcome(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p, conn := workspaceActionProject(t, h)
	op := p.recordWorkspaceOperation("build", "Compile", "")
	wait := func(ms int) map[string]any {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		answer := make(chan any, 1)
		go func() { answer <- h.app.workspaceWaitForCompletion(ctx, conn, op, ms) }()
		return workspaceActionObject(t, awaitValueWithin(t, h, 4*time.Second, answer, "workspace operation wait"))
	}
	short := wait(0)
	if short["operationID"] != op.ID || short["finished"] != false || op.State != "preparing" {
		t.Fatalf("timeout changed operation: %+v", short)
	}
	set, err := buildDiagnosticsSet(p.root, "builder", []core.BuildDiagnostic{{Path: "src/a.c", Line: 4, Severity: "error", Message: "unknown"}})
	if err != nil {
		t.Fatal(err)
	}
	op.diagnostics = set
	exit := 1
	op.settle("failed", &exit, 0, "")
	op.settle("cancelled", nil, 0, "")
	done := wait(100)
	n, ok := workspaceActionIntValue(t, done["errorCount"])
	if !ok || n != 1 || done["finished"] != true || done["failureKind"] != "diagnostics" {
		t.Fatalf("outcome: %+v", done)
	}
	rows, ok := done["diagnostics"].([]map[string]any)
	if !ok || len(rows) != 1 || rows[0]["path"] != "src/a.c" || rows[0]["line"] != 4 || rows[0]["severity"] != "error" {
		t.Fatalf("inconsistent diagnostic position or severity: %+v", done)
	}
	p.recordWorkspaceOperation("run", "New", "")
	if expired := wait(0); workspaceActionFailureCode(expired) != "OPERATION_EXPIRED" {
		t.Fatalf("older operation: %+v", expired)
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
