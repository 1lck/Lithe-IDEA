package workbench

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// The migration must preserve all eleven application workflows and their grants.
// Missing targets let us probe independently enabled grants without launching code.
func TestIDEAPIClientPermissions(t *testing.T) {
	const denied = "PERMISSION_DENIED"
	for _, grants := range []core.IDEPermissions{{}, {Execute: true}, {Configure: true}} {
		t.Run(fmt.Sprintf("configure=%t/execute=%t", grants.Configure, grants.Execute), func(t *testing.T) {
			_, request := startIDEAPIClient(t, grants)
			var list struct{ Tools []struct{ Name string } }
			if err := json.Unmarshal(request("tools/list", map[string]any{}), &list); err != nil {
				t.Fatal(err)
			}
			type check struct {
				args  map[string]any
				grant string
				code  string
			}
			cases := map[string]check{
				"lithe_project_inspect":  {map[string]any{}, "read", ""},
				"lithe_build_inspect":    {map[string]any{}, "read", ""},
				"lithe_build_reload":     {map[string]any{"instanceID": "missing"}, "execute", "NOT_FOUND"},
				"lithe_build_configure":  {map[string]any{"instanceID": "missing", "optionID": "option", "value": nil}, "configure", "NOT_FOUND"},
				"lithe_build_execute":    {map[string]any{"instanceID": "missing", "taskID": "task"}, "execute", "NOT_FOUND"},
				"lithe_run_list":         {map[string]any{}, "read", ""},
				"lithe_run_start":        {map[string]any{"configurationID": "missing"}, "execute", "NOT_FOUND"},
				"lithe_run_restart":      {map[string]any{"operationID": "missing"}, "execute", "NOT_FOUND"},
				"lithe_operations_list":  {map[string]any{}, "read", ""},
				"lithe_operation_output": {map[string]any{"operationID": "missing"}, "read", "NOT_FOUND"},
				"lithe_operation_stop":   {map[string]any{"operationID": "missing"}, "execute", "NOT_FOUND"},
			}
			if ideQueryFixture(t) {
				cases[ideDiagnostics] = check{map[string]any{}, "read", ""}
				for _, name := range []string{ideDefinition, ideReferences} {
					cases[name] = check{map[string]any{"path": "missing", "line": 1, "column": 1}, "read", "NOT_AVAILABLE"}
				}
			}
			for _, tool := range list.Tools {
				tc, ok := cases[tool.Name]
				if !ok {
					t.Fatalf("unexpected or duplicate tool %q", tool.Name)
				}
				delete(cases, tool.Name)
				want := tc.code
				if tc.grant == "execute" && !grants.Execute || tc.grant == "configure" && !grants.Configure {
					want = denied
				}
				raw := request("tools/call", map[string]any{"name": tool.Name, "arguments": tc.args})
				var reply struct {
					IsError           bool
					StructuredContent struct{ Error core.IDEFailure }
				}
				if err := json.Unmarshal(raw, &reply); err != nil {
					t.Fatal(err)
				}
				if reply.IsError != (want != "") || reply.StructuredContent.Error.Code != want {
					t.Errorf("%s: error=%v code=%q, want %q", tool.Name, reply.IsError, reply.StructuredContent.Error.Code, want)
				}
			}
			if len(cases) != 0 {
				t.Errorf("missing tools: %v", cases)
			}
		})
	}
}

// Compare bytes of JSON-RPC result objects, including escaping and both MCP
// content forms. No machine-specific paths, real user output or token estimates.
func TestIDEAPIClientPayload(t *testing.T) {
	p, request := startIDEAPIClient(t, core.IDEPermissions{})
	var calls, bytes int
	call := func(name string, args map[string]any, dst any) {
		t.Helper()
		raw := request("tools/call", map[string]any{"name": name, "arguments": args})
		var reply struct {
			IsError           bool
			StructuredContent json.RawMessage
		}
		if err := json.Unmarshal(raw, &reply); err != nil {
			t.Fatal(err)
		}
		if reply.IsError {
			t.Fatalf("%s failed: %s", name, reply.StructuredContent)
		}
		if err := json.Unmarshal(reply.StructuredContent, dst); err != nil {
			t.Fatal(err)
		}
		calls++
		bytes += len(raw)
	}
	const count = 256
	instance := buildInstance{BuildInstance: core.BuildInstance{ID: "fixture", DisplayName: "Fixture", Root: "."}, modelLoaded: true}
	for i := range count {
		id := fmt.Sprintf("unit-%03d", i)
		instance.Model.Projects = append(instance.Model.Projects, core.BuildProject{ID: id, Name: id, Path: id})
		instance.Model.Targets = append(instance.Model.Targets, core.BuildTarget{ID: "test-" + id, ProjectID: id, Name: "test"})
	}
	p.build.instances = []buildInstance{instance}
	p.build.selected = 0
	var model struct {
		Instances []struct {
			Projects []json.RawMessage
			Targets  []struct{ TargetID string }
		}
	}
	call("lithe_build_inspect", map[string]any{}, &model)
	if len(model.Instances) != 1 || len(model.Instances[0].Projects) != count || len(model.Instances[0].Targets) != count || model.Instances[0].Targets[count-1].TargetID != "test-unit-255" {
		t.Fatal("incomplete model")
	}
	t.Logf("build-inspect projects=%d targets=%d calls=%d resultBytes=%d", count, count, calls, bytes)
	for _, tc := range []struct {
		scenario string
		lines    int
		failure  string
	}{
		{"compile-error", 800, "src/main.example:17:3: error: 缺少参数"},
		{"build-failure", 3200, "error: packaging failed"},
	} {
		calls, bytes = 0, 0
		buffer := newOutputBuffer(4000, 4<<20)
		var want strings.Builder
		for i := range tc.lines {
			line := fmt.Sprintf("progress %04d %s", i, strings.Repeat("x", 61))
			if i == tc.lines-1 {
				line = tc.failure
			}
			want.WriteString(line + "\n")
			buffer.apply(outputChunk{lines: []styledLine{{text: line}}})
		}
		op := p.recordIDEOperation("build", "Fixture", "")
		op.output = &buffer
		exit := 1
		op.settle("failed", &exit, buffer.sequence, "")
		args := map[string]any{"operationID": op.ID}
		var got strings.Builder
		for {
			var page struct {
				Output, NextCursor, State, OperationID string
				HasMore, Reset                         bool
				ExitCode                               *int
			}
			call("lithe_operation_output", args, &page)
			if page.OperationID != op.ID || page.State != "failed" || page.ExitCode == nil || *page.ExitCode != 1 || page.Reset || page.Output == "" || len(page.Output) > 32768 {
				t.Fatalf("invalid output page %d", calls)
			}
			got.WriteString(page.Output)
			if !page.HasMore {
				break
			}
			if calls >= 16 || page.NextCursor == "" || page.NextCursor == args["cursor"] {
				t.Fatal("pagination failed to advance within the fixture bound")
			}
			args["cursor"] = page.NextCursor
		}
		if got.String() != want.String() {
			t.Fatalf("%s: pages did not reconstruct the console", tc.scenario)
		}
		t.Logf("%s lines=%d sourceBytes=%d calls=%d resultBytes=%d", tc.scenario, tc.lines, got.Len(), calls, bytes)
	}
}
