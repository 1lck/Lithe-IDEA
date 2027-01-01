package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

type locationKernel struct {
	*fakeKernel
	onRequest func(core.PluginSemanticRequest)
	cancelled string
}

func (k *locationKernel) RequestPluginSemantics(_ context.Context, r core.PluginSemanticRequest) (string, error) {
	k.onRequest(r)
	return r.OperationID, nil
}

func (k *locationKernel) CancelPluginOperation(_ context.Context, session, op string) error {
	k.cancelled = session + "/" + op
	return nil
}

// Complete the operation during submission, before Request has returned its ID.
// The editor must neither consume the answer nor receive a synthetic gesture.
func TestLanguageLocationWaiter(t *testing.T) {
	k := &locationKernel{fakeKernel: &fakeKernel{}}
	s, err := Open(k, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	session := &LanguageSession{Session: pluginbackend.Session{ID: "ls"}}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	pos := core.PluginDocumentPosition{Line: 4, UTF16Column: 8}
	k.onRequest = func(r core.PluginSemanticRequest) {
		if r.SessionID != "ls" || r.Operation != "definition" || r.URI != "file:///file" || r.Position == nil || *r.Position != pos || r.OperationID == "" || len(r.Command) != 0 {
			t.Fatalf("unexpected request %+v", r)
		}
		if session.deliver(core.BackendEvent{OperationID: "editor"}) {
			t.Fatal("another operation matched")
		}
		if !session.deliver(core.BackendEvent{Type: "requestCompleted", OperationID: r.OperationID, Result: json.RawMessage(`{"locations":[{"filePath":"target","range":{"start":{"line":2,"utf16Column":3}}}]}`)}) {
			t.Fatal("missed early response")
		}
	}
	got, err := s.QueryLanguageLocations(ctx, session, "definition", "file:///file", pos)
	if err != nil || len(got) != 1 || got[0].FilePath != "target" || got[0].Range.Start.UTF16Column != 3 || len(session.waiters) != 0 {
		t.Fatalf("query=%v err=%v waiters=%d", got, err, len(session.waiters))
	}
	if _, err := s.QueryLanguageLocations(ctx, session, "executeCommand", "file:///file", pos); err == nil {
		t.Fatal("admitted a command through navigation")
	}
	k.onRequest = func(r core.PluginSemanticRequest) {
		if r.Operation != "executeCommand" || len(r.Command) == 0 {
			t.Fatalf("command=%+v", r)
		}
		session.deliver(core.BackendEvent{Type: "requestCompleted", OperationID: r.OperationID, Result: json.RawMessage(`{"value":42}`)})
	}
	value, err := s.ExecuteLanguageCommand(ctx, session, "fixture", nil, time.Second)
	if err != nil || string(value) != "42" {
		t.Fatalf("command value=%s err=%v", value, err)
	}
	child, stop := context.WithCancel(ctx)
	defer stop()
	var id string
	k.onRequest = func(r core.PluginSemanticRequest) { id = r.OperationID; stop() }
	_, err = s.QueryLanguageLocations(child, session, "references", "file:///file", pos)
	if !errors.Is(err, context.Canceled) || id == "" || k.cancelled != "ls/"+id || session.deliver(core.BackendEvent{OperationID: id}) {
		t.Fatalf("late answer or cancellation mismatch: %q %q %v", id, k.cancelled, err)
	}
	k.onRequest = func(core.PluginSemanticRequest) { session.end() }
	if _, err = s.QueryLanguageLocations(ctx, session, "definition", "file:///file", pos); !errors.Is(err, ErrBackendUnavailable) || len(session.waiters) != 0 {
		t.Fatalf("session shutdown=%v waiters=%d", err, len(session.waiters))
	}
}

func TestLanguageSymbolWaiter(t *testing.T) {
	k := &locationKernel{fakeKernel: &fakeKernel{}}
	s, err := Open(k, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	session := &LanguageSession{Session: pluginbackend.Session{ID: "ls"}}
	k.onRequest = func(r core.PluginSemanticRequest) {
		if r.Operation != "documentSymbols" || r.URI != "file:///example" || r.Query != "" || len(r.Command) > 0 {
			t.Fatalf("outline=%+v", r)
		}
		session.deliver(core.BackendEvent{Type: "requestCompleted", OperationID: r.OperationID, Result: json.RawMessage(`{"symbols":[{"name":"first","kind":12,"selectionRange":{"start":{"line":1,"utf16Column":2}}}]}`)})
	}
	tree, err := s.QueryDocumentSymbols(ctx, session, "file:///example")
	if err != nil || len(tree) != 1 || tree[0].Name != "first" || tree[0].SelectionRange.Start.UTF16Column != 2 {
		t.Fatalf("tree=%+v err=%v", tree, err)
	}
	k.onRequest = func(r core.PluginSemanticRequest) {
		if r.Operation != "workspaceSymbols" || r.Query != "first" || r.URI != "" || len(r.Command) > 0 {
			t.Fatalf("query=%+v", r)
		}
		session.deliver(core.BackendEvent{Type: "requestCompleted", OperationID: r.OperationID, Result: json.RawMessage(`{"symbols":[{"name":"first","kind":12,"uri":"file:///example"}]}`)})
	}
	items, err := s.QueryWorkspaceSymbols(ctx, session, "first")
	if err != nil || len(items) != 1 || items[0].URI != "file:///example" || len(session.waiters) != 0 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
}
