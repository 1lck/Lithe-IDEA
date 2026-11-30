package pluginservice

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type nativeTestWindow struct {
	*fakeWorkbench
	source *NativeTestSource
}

func (w *nativeTestWindow) StartPluginTests(_ context.Context, _ string, source *NativeTestSource) (string, error) {
	w.source = source
	return "test-1", nil
}

func TestNativeTestsKeepResultPagesInTheCallingSession(t *testing.T) {
	w := &nativeTestWindow{fakeWorkbench: &fakeWorkbench{}}
	service, workspace := openDecodedEditorService(t, w)
	session := runningActionSession(service, "a", "session-a")
	session.functions["tests.finished"] = true
	params := `{` + contextJSONOf(workspace) + `,"buildSystemID":"sample","root":".","suite":"group","case":"two / child","onFinish":"tests.finished"}`
	if _, refusal := respond(t, service, "a", "tests/start", params); refusal != nil {
		t.Fatal(refusal)
	}
	if w.source == nil || w.source.PluginID() != "a" || w.source.Case != "two / child" {
		t.Fatalf("selection = %+v", w.source)
	}
	rows := make([]core.BuildTestCase, 17)
	rows[16] = core.BuildTestCase{Suite: "group", Case: "two / child", Status: "failed"}
	service.testPages.Store("test-1", testPageSource{w.source, rows})
	defer service.testPages.Delete("test-1")
	query := `{` + contextJSONOf(workspace) + `,"runID":"test-1","offset":16}`
	answer, refusal := respond(t, service, "a", "tests/results", query)
	if refusal != nil {
		t.Fatal(refusal)
	}
	var result struct {
		Tests      []core.BuildTestCase
		NextOffset *int
	}
	if err := json.Unmarshal(answer, &result); err != nil || len(result.Tests) != 1 || result.Tests[0].Case != "two / child" || result.NextOffset != nil {
		t.Fatalf("last page = %s: %v", answer, err)
	}
	if _, refusal := respond(t, service, "b", "tests/results", query); refusal == nil || refusal.Code != CodeNotFound {
		t.Fatalf("foreign results refusal = %+v", refusal)
	}
}
