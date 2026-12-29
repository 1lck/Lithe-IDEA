package pluginservice

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

func (w *workflowWindow) OpenSettings(_ context.Context, root, target, pluginID string) error {
	return w.show(root, target, pluginID)
}

func (w *workflowWindow) RequestTrust(_ context.Context, root, caller string) (bool, error) {
	return w.answer == "yes", w.show(root, caller, "trust")
}

func (w *workflowWindow) OpenFolder(_ context.Context, root, caller, path string) (bool, error) {
	return w.answer == "yes", w.show(root, caller, path)
}

func (w *workflowWindow) ShowWorkspaceChanges(_ context.Context, root string) error {
	return w.show(root, "changes", "")
}

func TestWorkflowWorkspaceActions(t *testing.T) {
	window := &workflowWindow{}
	s, workspace, _ := workflowService(t, window)
	folder := t.TempDir()
	methods := []string{"lithe/host/window/openSettings", "lithe/host/workspace/requestTrust", "lithe/host/workspace/openFolder", "lithe/host/editor/showWorkspaceChanges"}
	if granted := pluginhost.GrantServices(methods, hostAPICatalog(t), s.HostServices); len(granted) != len(methods) {
		t.Fatalf("granted = %v", granted)
	}
	for _, tc := range []struct {
		method             string
		params             map[string]any
		answer, want, call string
	}{
		{"window/openSettings", map[string]any{"target": "settings"}, "", `{"opened":true}`, "settings|"},
		{"window/openSettings", map[string]any{"target": "plugin"}, "", `{"opened":true}`, "plugin|a"},
		{"window/openSettings", map[string]any{"target": "plugin", "pluginID": "dev.lithe.test.other"}, "", `{"opened":true}`, "plugin|dev.lithe.test.other"},
		{"window/openSettings", map[string]any{"target": "marketplace"}, "", `{"opened":true}`, "marketplace|"},
		{"workspace/requestTrust", map[string]any{}, "no", `{"trusted":false}`, "a|trust"},
		{"workspace/requestTrust", map[string]any{}, "yes", `{"trusted":true}`, "a|trust"},
		{"workspace/openFolder", map[string]any{}, "no", `{"opened":false}`, "a|"},
		{"workspace/openFolder", map[string]any{"path": folder}, "yes", `{"opened":true}`, "a|" + folder},
		{"editor/showWorkspaceChanges", map[string]any{}, "", `{"opened":true}`, "changes|"},
	} {
		tc.params["context"] = workspace.ContextRef
		window.answer, window.shown = tc.answer, nil
		result, refusal := respond(t, s, "a", tc.method, string(mustMarshal(tc.params)))
		if refusal != nil || string(result) != tc.want || strings.Join(window.shown, ",") != workspace.Path+"|"+tc.call {
			t.Fatalf("%s: result=%s refusal=%+v calls=%v", tc.method, result, refusal, window.shown)
		}
	}
	if current, err := s.Contexts.Lookup(workspace.ContextRef); err != nil || current.Trusted != workspace.Trusted {
		t.Fatalf("dispatch changed trust by itself: %+v %v", current, err)
	}
}

func TestWorkflowWorkspaceActionsRejectForgedChoicesAndShareInputBudget(t *testing.T) {
	window := &workflowWindow{}
	s, workspace, _ := workflowService(t, window)
	for _, tc := range []struct {
		method, extra, want string
	}{
		{"workspace/requestTrust", `,"trusted":true`, CodeUnsupportedOption},
		{"workspace/openFolder", `,"path":"../relative"`, CodeInvalidParams},
		{"window/openSettings", `,"target":"settings","pluginID":"dev.lithe.test.other"`, CodeInvalidParams},
		{"editor/showWorkspaceChanges", `,"path":"a.txt"`, CodeUnsupportedOption},
	} {
		if _, refusal := respond(t, s, "a", tc.method, `{`+contextJSONOf(workspace)+tc.extra+`}`); refusal == nil || refusal.Code != tc.want {
			t.Fatalf("%s accepted invalid params: got %+v, want %s", tc.method, refusal, tc.want)
		}
	}
	if len(window.shown) != 0 {
		t.Fatalf("invalid requests reached the window: %v", window.shown)
	}
	s.messages.now = func() time.Time { return time.Unix(123, 0) }
	params := `{` + contextJSONOf(workspace) + `}`
	for range messageBurst {
		if _, refusal := respond(t, s, "a", "workspace/requestTrust", params); refusal != nil {
			t.Fatal(refusal)
		}
	}
	if _, refusal := respond(t, s, "a", "workspace/openFolder", params); refusal == nil || refusal.Code != CodeRateLimited || len(window.shown) != messageBurst {
		t.Fatalf("input budget: %+v, calls=%v", refusal, window.shown)
	}
	s.Contexts.Close(workspace.Path)
	if _, refusal := respond(t, s, "a", "editor/showWorkspaceChanges", params); refusal == nil || refusal.Code != CodeContextExpired {
		t.Fatalf("closed context: %+v", refusal)
	}
}
