package workbench

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginlsp"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func tokensResult(t *testing.T, start, length int) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(core.SemanticTokens{
		TokenTypes: []string{"class"},
		Tokens:     []core.SemanticToken{{Line: 0, StartChar: start, Length: length, TokenType: 0}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSemanticTokensAreRequestedAfterEditAndLaidOverTheText(t *testing.T) {
	f := newSemanticFixture(t)
	f.server.features = map[string]bool{featureSemanticTokens: true}
	f.h.app.semanticTokensRefresh(f.server)
	f.d.sync.pluginID = "test"
	f.h.settle()
	f.waitForRequests(t, 1)
	if got := f.kernel.request(0).Operation; got != pluginSemanticTokens {
		t.Fatalf("operation = %q", got)
	}
	f.deliver(t, "op-1", pluginMethodSemanticTokens, tokensResult(t, 0, 3))
	f.h.settle()
	var tokens []syntax.Token
	tokens = f.d.view.SyntaxLine(tokens, 0)
	found := false
	for _, token := range tokens {
		if token.Name.String() == "class" {
			found = true
		}
	}
	if !found {
		t.Fatalf("line 0 tokens = %v", tokens)
	}
	// The same text asks for nothing more.
	f.h.app.semanticTokensResume()
	f.h.settle()
	if got := f.kernel.requestCount(); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
}

func TestSemanticTokensDroppedWithTheServer(t *testing.T) {
	f := newSemanticFixture(t)
	f.server.features = map[string]bool{featureSemanticTokens: true}
	f.d.sync.pluginID = "test"
	f.h.app.semanticTokensRefresh(f.server)
	f.h.settle()
	f.waitForRequests(t, 1)
	f.deliver(t, "op-1", pluginMethodSemanticTokens, tokensResult(t, 0, 3))
	f.h.settle()
	f.h.app.semanticTokensReleased("test")
	for _, token := range f.d.view.SyntaxLine(nil, 0) {
		if token.Name.String() == "class" {
			t.Fatal("semantic colors survived the server")
		}
	}
}

// Disabling semantic highlighting clears the colors already shown, stops asking the server,
// and asks again when it is turned back on.
func TestSemanticHighlightSwitchStopsRequestsAndClearsColors(t *testing.T) {
	f := newSemanticFixture(t)
	f.server.features = map[string]bool{featureSemanticTokens: true}
	f.d.sync.pluginID = "test"
	f.h.app.semanticTokensRefresh(f.server)
	f.h.settle()
	f.waitForRequests(t, 1)
	f.deliver(t, "op-1", pluginMethodSemanticTokens, tokensResult(t, 0, 3))
	f.h.settle()
	hasClassToken := func() bool {
		tokens := f.d.view.SyntaxLine(nil, 0)
		for _, token := range tokens {
			if token.Name.String() == "class" {
				return true
			}
		}
		return false
	}
	if !hasClassToken() {
		t.Fatal("the semantic overlay did not reach the editor")
	}

	f.h.app.setDisableSemanticHighlight(true)
	f.h.settle()
	if hasClassToken() {
		t.Fatal("turning semantic colors off kept the overlay")
	}
	f.h.app.semanticTokensRefresh(f.server)
	f.h.settle()
	if got := f.kernel.requestCount(); got != 1 {
		t.Fatalf("requests with the colors off = %d, want 1", got)
	}

	f.h.app.setDisableSemanticHighlight(false)
	f.h.settle()
	f.waitForRequests(t, 2)
}

func TestSemanticTokensDiscardPreparedResultWhenServerExits(t *testing.T) {
	exercisePreparedTokensServerExit(t, newSemanticFixture(t), nil)
}

// exercisePreparedTokensServerExit shares the server lifecycle and render checks
// with the headless screenshot. The fake server only supplies the wire replies.
func exercisePreparedTokensServerExit(t *testing.T, f *semanticFixture, capture func()) {
	t.Helper()
	a := f.h.app
	old := f.server
	pluginID := old.session.PluginID
	revision := f.d.view.Revision()
	old.features = map[string]bool{featureSemanticTokens: true}
	a.requestSemanticTokens(f.p, f.d)
	f.awaitSemanticTokenOperation(t, "op-1")
	f.deliver(t, "op-1", pluginMethodSemanticTokens, tokensResult(t, 1, 2))
	f.h.settle()
	if !providerClassAt(f.d, 1) {
		t.Fatal("the active server's first answer did not paint")
	}

	// Handle the next reply on the window, then wait for its worker to queue the
	// paint without letting the window drain it. Handle the exit before that paint.
	a.semanticTokensRefresh(old)
	f.awaitSemanticTokenOperation(t, "op-2")
	a.post(func(a *App) {
		a.applyPluginSemanticEvent(old, core.BackendEvent{
			Type:        pluginSemanticCompleted,
			OperationID: "op-2",
			Method:      pluginMethodSemanticTokens,
			Result:      tokensResult(t, 0, 3),
		})
	})
	a.drain()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := a.tasks.running.WaitContext(ctx); err != nil {
		t.Fatalf("preparing the last LSP result: %v", err)
	}

	a.pluginServerExited(pluginID, old, nil)
	if a.isCurrentPluginServer(pluginID, old) || providerClassAt(f.d, 1) {
		t.Fatal("the exit did not remove the server and its displayed color")
	}
	f.h.settle()
	if capture != nil {
		capture()
	}
	if f.d.view.Revision() != revision || providerClassAt(f.d, 0) {
		t.Fatalf("the queued result restored color at document revision %d (started at %d)", f.d.view.Revision(), revision)
	}

	// A replacement with the same plugin ID synchronizes this same document
	// and publishes its own results. A repeated exit from the old session is stale.
	sessionID := "fake-restarted"
	restarted := &pluginServer{
		session: &pluginservice.LanguageSession{
			PluginID:  pluginID,
			Session:   pluginbackend.Session{ID: sessionID},
			Documents: pluginlsp.New(&closeRecordKernel{}, sessionID),
		},
		project:    f.p,
		cancel:     func() {},
		done:       make(chan struct{}),
		buildReady: true,
		features:   old.features,
	}
	a.pluginServerMu.Lock()
	a.pluginServers[pluginID] = restarted
	a.pluginServerLanguages[f.d.languageID] = pluginID
	a.pluginServerMu.Unlock()
	a.openDocumentsForPlugin(f.p, restarted, f.d.languageID)
	f.awaitSemanticTokenOperation(t, "op-3")
	f.server = restarted
	f.deliver(t, "op-3", pluginMethodSemanticTokens, tokensResult(t, 1, 2))
	f.h.settle()

	a.pluginServerExited(pluginID, old, nil)
	f.h.settle()
	if f.d.view.Revision() != revision || providerClassAt(f.d, 0) || !providerClassAt(f.d, 1) {
		t.Fatal("the restarted server did not retain its colors on the same document version")
	}
}

func (f *semanticFixture) awaitSemanticTokenOperation(t *testing.T, operation string) {
	t.Helper()
	awaitStateWithin(t, f.h, 3*time.Second, "the bound semantic tokens operation "+operation, func() bool {
		state := f.h.app.editor.tokens.docs[f.d.id]
		return state != nil && state.pending != nil && state.pending.operation == operation
	})
}
