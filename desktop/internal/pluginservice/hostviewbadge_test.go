package pluginservice

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

type badgeWindow struct {
	*workflowWindow
	root              string
	current, released *ViewBadge
}

func (w *badgeWindow) SetViewBadge(_ context.Context, root string, badge *ViewBadge) error {
	if w.answerErr != nil {
		return w.answerErr
	}
	w.root = root
	w.current.Forget()
	w.current = nil
	if badge.Visible {
		w.current = badge
	}
	return nil
}

func (w *badgeWindow) ReleaseViewBadge(_ string, badge *ViewBadge) {
	w.released = badge
	if w.current == badge {
		w.current = nil
	}
}

func TestWorkflowViewBadgeDispatchAndDisposal(t *testing.T) {
	window := &badgeWindow{workflowWindow: &workflowWindow{fakeWorkbench: &fakeWorkbench{}}}
	s, workspace := openEditorServiceWith(t, &realActionDecoder{notifyKernel: &notifyKernel{}}, window)
	const plugin = "dev.lithe.test.badges"
	const view = plugin + ".palette"
	const method = "window/setViewBadge"
	session := runningActionSession(s, plugin, "session-"+plugin)
	session.manifest = []byte(`{"ui":{"toolWindows":[{"id":"dev.lithe.test.badges.palette","processView":{"function":"palette.open","protocol":1}}]}}`)
	if granted := pluginhost.GrantServices([]string{pluginhost.MethodPrefix + method}, hostAPICatalog(t), s.HostServices); len(granted) != 1 {
		t.Fatalf("granted = %v", granted)
	}
	set := func(id, target, key string, visible bool, wantCode string) {
		t.Helper()
		params := map[string]any{"context": workspace.ContextRef, "viewID": id, "target": target, "visible": visible}
		if key != "" {
			params["key"] = key
		}
		result, refusal := respond(t, s, plugin, method, string(mustMarshal(params)))
		if wantCode != "" {
			if refusal == nil || refusal.Code != wantCode {
				t.Fatalf("%v: refusal = %+v, want %s", params, refusal, wantCode)
			}
		} else if refusal != nil || string(result) != "null" {
			t.Fatalf("%v: result = %s, refusal = %+v", params, result, refusal)
		}
	}
	set(view, "toolWindow", "tab", true, CodeInvalidParams)
	set("dev.lithe.test.other.panel", "toolWindow", "", true, CodeInvalidParams)
	if window.current != nil {
		t.Fatal("invalid request reached the workbench")
	}
	window.answerErr = &HostError{Code: CodeNotFound, Message: "No such tab."}
	set(view, "editorTab", "gone", true, CodeNotFound)
	window.answerErr = nil
	set(view, "editorTab", "a:1", true, "")
	badge := window.current
	if badge == nil || window.root != workspace.Path || badge.PluginID != plugin || badge.ViewID != view || badge.Target != "editorTab" || badge.Key != "a:1" {
		t.Fatalf("wrong badge or workspace: %p %q", badge, window.root)
	}
	if s.resources.hasSession(session.Session.ID) {
		t.Fatal("a dot alone must not keep the backend running")
	}
	set(view, "editorTab", "a:1", false, "")
	s.resources.releaseSession(session.Session.ID)
	if window.current != nil || window.released != nil {
		t.Fatal("a refused or cleared update left a lease behind")
	}
	set(view, "toolWindow", "", true, "")
	badge = window.current
	s.resources.releaseSession(session.Session.ID)
	if badge == nil || !badge.Expired() || window.released != badge || window.current != nil {
		t.Fatal("session release did not remove its dot")
	}
	set(view, "editorTab", "", true, "")
	badge = window.current
	s.Contexts.Close(workspace.Path)
	if badge == nil || !badge.Expired() || window.released != badge || window.current != nil {
		t.Fatal("workspace closure did not remove its dot")
	}
	set(view, "toolWindow", "", true, CodeContextExpired)
}
