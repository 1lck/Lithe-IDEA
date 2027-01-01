package workbench

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// Bound responses for large models and reconstruct the original console across pages.
func TestWorkspaceActionClientPayload(t *testing.T) {
	p, request := startWorkspaceActionClient(t)
	var calls, bytes int
	call := func(name string, args map[string]any, dst any) {
		t.Helper()
		raw := request(name, args)
		if err := json.Unmarshal(raw, dst); err != nil {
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
	var summary struct {
		Instances []struct {
			ProjectCount, TargetCount int
			Projects, Targets         json.RawMessage
		}
	}
	call("build/inspect", map[string]any{}, &summary)
	if len(summary.Instances) != 1 || summary.Instances[0].ProjectCount != count || summary.Instances[0].TargetCount != count || summary.Instances[0].Projects != nil || summary.Instances[0].Targets != nil {
		t.Fatalf("unexpected summary %+v", summary)
	}
	t.Logf("build-summary projects=%d targets=%d calls=%d resultBytes=%d", count, count, calls, bytes)
	var page struct {
		Items      []struct{ TargetID string }
		HasMore    bool
		NextOffset int
	}
	call("build/inspect", map[string]any{"instanceID": "fixture", "section": "targets", "offset": 254, "limit": 1}, &page)
	if len(page.Items) != 1 || page.Items[0].TargetID != "test-unit-254" || !page.HasMore || page.NextOffset != 255 {
		t.Fatalf("page %+v", page)
	}
	page.Items = nil
	call("build/inspect", map[string]any{"instanceID": "fixture", "section": "targets", "projectID": "unit-255"}, &page)
	if len(page.Items) != 1 || page.Items[0].TargetID != "test-unit-255" || page.HasMore {
		t.Fatalf("filtered page %+v", page)
	}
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
		op := p.recordWorkspaceOperation("build", "Fixture", "")
		op.output = &buffer
		exit := 1
		op.settle("failed", &exit, buffer.sequence, "")
		args := map[string]any{"operationID": op.ID}
		{
			var filtered struct {
				Output    string
				ExitCode  *int
				Truncated bool
			}
			call("operations/readOutput", map[string]any{"operationID": op.ID, "tailLines": 3, "level": "error", "contains": "ERROR"}, &filtered)
			if filtered.Output != tc.failure+"\n" || filtered.ExitCode == nil || *filtered.ExitCode != 1 || filtered.Truncated {
				t.Fatalf("filtered %+v", filtered)
			}
			t.Logf("%s-filtered lines=%d calls=%d resultBytes=%d", tc.scenario, tc.lines, calls, bytes)
			calls, bytes = 0, 0
		}
		var got strings.Builder
		for {
			var page struct {
				Output, NextCursor, State, OperationID string
				HasMore, Reset                         bool
				ExitCode                               *int
			}
			call("operations/readOutput", args, &page)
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
