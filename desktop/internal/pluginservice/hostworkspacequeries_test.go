package pluginservice

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

type workspaceActionWindow struct {
	fakeWorkbench
	received []string
	onCall   func()
}

func (w *workspaceActionWindow) WorkspaceAction(_ context.Context, workspace WorkspaceContext, method string, _ json.RawMessage) any {
	w.received = append(w.received, method)
	if w.onCall != nil {
		w.onCall()
	}
	return map[string]any{"contextID": workspace.ContextID}
}

func TestWorkspaceActionRejectsExpiredOwnerOrContext(t *testing.T) {
	w := &workspaceActionWindow{}
	s, ws := openDecodedEditorService(t, w)
	s.Contexts.SetTrusted(ws.Path, true)
	runningActionSession(s, "fixture", "current")
	call := func(session string, ref ContextRef) (json.RawMessage, *pluginhost.Failure) {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"context": ref})
		if err != nil {
			t.Fatal(err)
		}
		ctx := pluginhost.WithCaller(t.Context(), pluginhost.Caller{PluginID: "fixture", SessionID: session})
		return s.HostServices.Respond(ctx, pluginhost.MethodPrefix+"diagnostics/read", raw)
	}
	if _, rejected := call("ended", ws.ContextRef); rejected == nil {
		t.Fatal("accepted expired session")
	}
	next := ws.ContextRef
	next.Generation++
	if _, rejected := call("current", next); rejected == nil {
		t.Fatal("accepted foreign generation")
	}
	if len(w.received) != 0 {
		t.Fatal("stale request entered the window")
	}
	value, rejected := call("current", ws.ContextRef)
	if rejected != nil || len(value) == 0 || len(w.received) != 1 || w.received[0] != "diagnostics/read" {
		t.Fatalf("valid request %s %+v, received %v", value, rejected, w.received)
	}
	w.onCall = func() { s.Contexts.Close(ws.Path); s.Contexts.Open(ws.Path) }
	if value, rejected := call("current", ws.ContextRef); rejected == nil || len(value) != 0 {
		t.Fatal("returned a reply after the project reopened")
	}
	s.Contexts.Close(ws.Path)
	ws = s.Contexts.OpenWithTrust(ws.Path, false)
	if _, rejected := call("current", ws.ContextRef); rejected == nil || rejected.Code != pluginhost.CodePermissionDenied || len(w.received) != 2 {
		t.Fatalf("untrusted project reached host: %v", rejected)
	}
}
