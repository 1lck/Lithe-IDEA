package pluginservice

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
)

// codeLensKernel is a backend that answers each call at once with the value set for its function,
// and keeps the argument of every call. Decoding goes through the real Core.
type codeLensKernel struct {
	realActionDecoder
	backend *BackendSession
	answers map[string]json.RawMessage

	mu    sync.Mutex
	calls map[string]json.RawMessage
}

func (k *codeLensKernel) InvokePluginFunctionInContext(_ context.Context, _, operation, _, function string, argument, _ json.RawMessage, _ int) (string, error) {
	k.mu.Lock()
	k.calls[function] = argument
	k.mu.Unlock()
	// The call registered its waiter before invoking, so the answer can be delivered right here.
	k.backend.observe(core.BackendEvent{Type: "requestCompleted", OperationID: operation, Result: mustMarshal(map[string]json.RawMessage{"value": k.answers[function]})})
	return operation, nil
}

func (k *codeLensKernel) argument(function string) json.RawMessage {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.calls[function]
}

// A code lens provider answers LSP CodeLens[] and Core normalises them to {range, command}. Every lens
// must show its command's title at its line and a click must call the command's function with its
// argument; the host once read {title, invoke} instead and dropped every lens without an error.
func TestCodeLensesShowTheCommandAndAClickCallsIt(t *testing.T) {
	kernel := &codeLensKernel{realActionDecoder: realActionDecoder{notifyKernel: &notifyKernel{}}, calls: map[string]json.RawMessage{}}
	kernel.answers = map[string]json.RawMessage{
		"lenses.provide": json.RawMessage(`[` +
			`{"range":{"start":{"line":2,"character":4},"end":{"line":2,"character":9}},"command":{"title":"Run Main","command":"lenses.run","arguments":[{"source":"lens"}]}},` +
			`{"range":{"start":{"line":5,"character":0},"end":{"line":5,"character":3}},"command":{"title":"2 usages","command":"lenses.usages"}}]`),
		"lenses.run": json.RawMessage(`{}`),
	}
	service, workspace := openEditorServiceWith(t, kernel, &fakeWorkbench{})
	kernel.backend = &BackendSession{
		host: service.Host, PluginID: "a", Session: pluginbackend.Session{ID: "session-a"},
		functions: map[string]bool{"lenses.provide": true, "lenses.run": true, "lenses.usages": true},
		waiters:   map[string]chan core.BackendEvent{}, progress: map[string]func(json.RawMessage){},
		done: make(chan struct{}), changed: make(chan struct{}), ready: true,
	}
	service.Host.mu.Lock()
	service.Host.sessions["a"] = kernel.backend
	service.Host.mu.Unlock()
	body := `{` + contextJSONOf(workspace) + `,"id":"lenses","selector":{"fileExtensions":["java"]},"providers":{"codeLens":{"function":"lenses.provide"}}}`
	if _, refusal := respond(t, service, "a", "editor/registerProviders", body); refusal != nil {
		t.Fatalf("register: %+v", refusal)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	actions, err := service.PluginCodeLenses(ctx, workspace.Path, filepath.Join(workspace.Path, "Main.java"), "java", "doc-1", 7)
	if err != nil {
		t.Fatalf("PluginCodeLenses: %v", err)
	}
	if len(actions) != 2 {
		t.Fatalf("lenses = %+v, want both of the provider's lenses", actions)
	}
	if got, want := actions[0].Range, (EditorActionRange{StartLine: 3, StartColumn: 5, EndLine: 3, EndColumn: 10}); actions[0].Title != "Run Main" || got != want {
		t.Fatalf("first lens = %q at %+v, want %q at %+v", actions[0].Title, got, "Run Main", want)
	}
	if actions[1].Title != "2 usages" || actions[1].Range.StartLine != 6 {
		t.Fatalf("second lens = %q at %+v", actions[1].Title, actions[1].Range)
	}

	if _, err := service.InvokeEditorAction(ctx, actions[0], -1); err != nil {
		t.Fatalf("click: %v", err)
	}
	var click struct {
		DocumentID      string          `json:"documentID"`
		ExpectedVersion int             `json:"expectedVersion"`
		Data            json.RawMessage `json:"data"`
	}
	sent := kernel.argument("lenses.run")
	if sent == nil {
		t.Fatal("the click did not call the lens command's function")
	}
	if err := json.Unmarshal(sent, &click); err != nil {
		t.Fatal(err)
	}
	if click.DocumentID != "doc-1" || click.ExpectedVersion != 7 || string(click.Data) != `{"source":"lens"}` {
		t.Fatalf("click argument = %s", sent)
	}
}
