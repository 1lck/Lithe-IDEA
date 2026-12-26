package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

const completionFixtureID = "dev.lithe.test.completion"

type providerFixtureCall struct {
	operation string
	caller    pluginhost.Caller
	params    json.RawMessage
	workspace json.RawMessage
}

// completionProviderKernel supplies backend events without starting a process.
// The real host registers the provider, calls its function and decodes its reply.
type completionProviderKernel struct {
	*semanticTestKernel
	initialize     sync.Once
	ready          chan struct{}
	readyOnce      sync.Once
	subscriptionID string
	requests       chan providerFixtureCall
	replies        chan core.BackendEvent
	languageEvents chan core.BackendEvent
	canceled       chan string
	mu             sync.Mutex
	invokeErr      error
}

func (k *completionProviderKernel) StartPluginBackend(context.Context, core.PluginBackendStart) (core.PluginBackendStarted, error) {
	return core.PluginBackendStarted{SessionID: "completion-fixture"}, nil
}

func (k *completionProviderKernel) WaitBackendEvents(ctx context.Context, session string, _ int) ([]core.BackendEvent, error) {
	if session == "fake" {
		select {
		case event := <-k.languageEvents:
			return []core.BackendEvent{event}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	var initial []core.BackendEvent
	k.initialize.Do(func() {
		initial = []core.BackendEvent{
			{Type: "stateChanged", State: "ready"},
			{Type: "functionsChanged", Result: json.RawMessage(`{"functions":["fixture.complete"]}`)},
		}
	})
	if initial != nil {
		return initial, nil
	}
	k.readyOnce.Do(func() { close(k.ready) })
	select {
	case reply := <-k.replies:
		return []core.BackendEvent{reply}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (k *completionProviderKernel) InvokePluginFunctionInContext(ctx context.Context, session, operation, plugin, _ string, params, workspace json.RawMessage, _ int) (string, error) {
	k.mu.Lock()
	invokeErr := k.invokeErr
	k.mu.Unlock()
	if invokeErr != nil && plugin == completionFixtureID {
		return "", invokeErr
	}
	call := providerFixtureCall{
		operation: operation, caller: pluginhost.Caller{PluginID: plugin, SessionID: session},
		params: params, workspace: workspace,
	}
	select {
	case k.requests <- call:
		return operation, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (*completionProviderKernel) StopPluginBackend(context.Context, string, int) (core.PluginBackendStopReceipt, error) {
	return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
}
func (*completionProviderKernel) DestroyPluginBackend(context.Context, string) (core.PluginBackendDestroyReceipt, error) {
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
}
func (k *completionProviderKernel) CancelPluginOperation(_ context.Context, session, operation string) error {
	if k.canceled != nil && session == "completion-fixture" {
		select {
		case k.canceled <- operation:
		default:
		}
	}
	return nil
}

func (k *completionProviderKernel) reply(call providerFixtureCall) {
	k.replyValue(call, json.RawMessage(`[{"label":"fixtureCandidate"}]`))
}

func (k *completionProviderKernel) replyValue(call providerFixtureCall, value json.RawMessage) {
	k.replies <- core.BackendEvent{Type: "requestCompleted", OperationID: call.operation,
		Result: json.RawMessage(`{"value":` + string(value) + `}`)}
}

func newCompletionProviderFixture(t *testing.T) (*semanticFixture, *completionProviderKernel) {
	t.Helper()
	return newRegisteredProviderFixture(t, json.RawMessage(`{"completion":{"function":"fixture.complete"}}`))
}

func newRegisteredProviderFixture(t *testing.T, providers json.RawMessage) (*semanticFixture, *completionProviderKernel) {
	t.Helper()
	return newRegisteredProviderFixtureWithHarness(t, providers, func(kernel *semanticTestKernel) *harness {
		return newHarness(t, kernel)
	})
}

func newRegisteredProviderFixtureWithHarness(t *testing.T, providers json.RawMessage, makeHarness func(*semanticTestKernel) *harness) (*semanticFixture, *completionProviderKernel) {
	t.Helper()
	root := t.TempDir()
	kernel := &completionProviderKernel{
		semanticTestKernel: &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}},
		ready:              make(chan struct{}),
		requests:           make(chan providerFixtureCall, 2),
		replies:            make(chan core.BackendEvent, 2),
		languageEvents:     make(chan core.BackendEvent, 1),
	}
	directory := filepath.Join(root, completionFixtureID, "1.0.0")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
		"schemaVersion":0,"id":"dev.lithe.test.completion","displayName":"Completion fixture",
		"version":"1.0.0","pluginAPIVersion":0,"requires":{"backend":0},
		"vendor":{"id":"dev.lithe.test","displayName":"Test","signatureRequirement":"publisherPackage"},
		"permissions":["backend.launch","editor.providers","documents.read"],
		"activationEvents":["onWorkspaceOpen"],
		"backend":{"launch":{"kind":"packaged","path":"fixture.exe"}}
	}`
	if err := os.WriteFile(filepath.Join(directory, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	// The fake kernel owns execution, but the package still passes native executable validation.
	copyTestBinary(t, filepath.Join(directory, "fixture.exe"))
	h := makeHarness(kernel.semanticTestKernel)
	service, err := pluginservice.Open(kernel, h.store, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.AttachWorkbench(pluginWorkbench{app: h.app}); err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	f := openSemanticFixture(t, h, kernel.semanticTestKernel)
	if err := service.Manager.SetEnabled(completionFixtureID, true); err != nil {
		t.Fatal(err)
	}
	workspace := service.Contexts.Open(f.p.root)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	backend, err := service.Host.EnsureBackend(ctx, completionFixtureID)
	if err != nil {
		t.Fatal(err)
	}
	// The next event wait starts after the host has processed function registration.
	select {
	case <-kernel.ready:
	case <-ctx.Done():
		t.Fatal("completion fixture backend did not register its function")
	}
	caller := pluginhost.WithCaller(ctx, pluginhost.Caller{PluginID: completionFixtureID, SessionID: backend.Session.ID})
	registration, err := json.Marshal(struct {
		Context   pluginservice.ContextRef `json:"context"`
		ID        string                   `json:"id"`
		Selector  json.RawMessage          `json:"selector"`
		Providers json.RawMessage          `json:"providers"`
	}{workspace.ContextRef, "fixture", json.RawMessage(`{"fileNames":["A.java"]}`),
		providers})
	if err != nil {
		t.Fatal(err)
	}
	registered, failure := service.HostServices.Respond(caller, pluginhost.MethodPrefix+"editor/registerProviders", registration)
	if failure != nil {
		t.Fatalf("registering the fixture provider: %+v", failure)
	}
	var result struct{ SubscriptionID string }
	if err := json.Unmarshal(registered, &result); err != nil || result.SubscriptionID == "" {
		t.Fatalf("registration receipt %s: %v", registered, err)
	}
	kernel.subscriptionID = result.SubscriptionID
	return f, kernel
}

func TestManualProviderCompletionDropsResultAfterCaretMove(t *testing.T) {
	f, kernel := newCompletionProviderFixture(t)
	delete(f.h.app.pluginServerLanguages, f.d.languageID)
	f.d.sync.reset()
	f.h.app.setDisableAutoCompletion(true)
	f.d.view.GoToNavigation(0, 3, false)
	f.h.settle()
	if err := f.h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
		t.Fatal(err)
	}
	call := awaitValueWithin(t, f.h, 3*time.Second, kernel.requests, "the completion provider request")
	if err := f.h.driver.Key(gfx.KeyLeft, 0); err != nil {
		t.Fatal(err)
	}
	kernel.reply(call)
	f.h.settle()
	if err := f.h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	f.h.settle()
	text, _ := f.d.view.Text()
	if strings.Contains(string(text), "fixtureCandidate") {
		t.Fatalf("Enter applied a completion from the old caret: %q", text)
	}
}

func TestManualCompletionWaitsForStartingLanguageServer(t *testing.T) {
	f, kernel := newCompletionProviderFixture(t)
	app, language := f.h.app, f.d.languageID
	preparation := beginCompletionLanguageDiscovery(f)
	if err := f.h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
		t.Fatal(err)
	}
	// Register the synthetic session through the same path that resets document synchronization.
	session := f.server.session
	app.finishPluginServerPreparation(preparation, language, "", "", session, nil)
	f.server = app.pluginServers[session.PluginID]
	kernel.languageEvents <- core.BackendEvent{Type: "stateChanged", State: "ready"}
	awaitStateWithin(t, f.h, 3*time.Second, "the language server completion request", func() bool {
		return f.kernel.requestCount() == 1
	})
	call := awaitValueWithin(t, f.h, 3*time.Second, kernel.requests, "the joined completion provider request")
	kernel.reply(call)
	f.deliver(t, "op-1", pluginMethodCompletion, completionResult(t, core.PluginSemanticCompletionItem{Label: "serverCandidate"}))
	awaitStateWithin(t, f.h, 3*time.Second, "the merged completion popup", func() bool {
		return f.h.shows("serverCandidate") && f.h.shows("fixtureCandidate")
	})
}

func TestManualCompletionUsesProviderWhenDiscoveryFindsNoServer(t *testing.T) {
	f, kernel := newCompletionProviderFixture(t)
	app, language := f.h.app, f.d.languageID
	preparation := beginCompletionLanguageDiscovery(f)
	if err := f.h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
		t.Fatal(err)
	}
	app.finishPluginServerPreparation(preparation, language, "", "", nil, nil)
	call := awaitValueWithin(t, f.h, 3*time.Second, kernel.requests, "the standalone completion provider request")
	kernel.reply(call)
	f.h.settle()
	if !f.h.shows("fixtureCandidate") {
		t.Fatal("the provider candidate did not appear after discovery found no server")
	}
}

func beginCompletionLanguageDiscovery(f *semanticFixture) *pluginServerPreparation {
	app, language := f.h.app, f.d.languageID
	preparation := &pluginServerPreparation{project: f.p, cancel: func() {}}
	app.pluginServerMu.Lock()
	delete(app.pluginServerLanguages, language)
	delete(app.pluginServers, f.server.session.PluginID)
	app.pluginServerStarting = map[string]bool{language: true}
	app.pluginServerPreparations = map[string]*pluginServerPreparation{language: preparation}
	app.pluginServerMu.Unlock()
	f.d.sync.reset()
	return preparation
}

func TestRegisteredProvidersCanReadCallbackDocument(t *testing.T) {
	const edited = "unsaved\n"
	for _, test := range []struct {
		name      string
		providers json.RawMessage
		server    bool
		request   func(*testing.T, *semanticFixture)
	}{
		{
			name: "semanticTokens", server: true,
			providers: json.RawMessage(`{"semanticTokens":{"function":"fixture.complete","legend":{"tokenTypes":["property"],"tokenModifiers":[]}}}`),
		},
		{
			name: "hover", providers: json.RawMessage(`{"hover":{"function":"fixture.complete"}}`),
			request: func(_ *testing.T, f *semanticFixture) {
				f.h.app.startPluginHover(f.p, f.d, 0, 0, gfx.Rect{}, false, true)
			},
		},
		{
			name: "completion", providers: json.RawMessage(`{"completion":{"function":"fixture.complete"}}`),
			request: func(_ *testing.T, f *semanticFixture) { f.h.app.startPluginCompletion(f.p, f.d, 0, 0) },
		},
		{
			name: "standaloneDefinition", providers: json.RawMessage(`{"definition":{"function":"fixture.complete"}}`),
			request: func(_ *testing.T, f *semanticFixture) { f.h.app.startPluginDefinition(f.p, f.d, 0, 0, true) },
		},
		{
			name: "mergedDefinition", server: true,
			providers: json.RawMessage(`{"definition":{"function":"fixture.complete"}}`),
			request: func(t *testing.T, f *semanticFixture) {
				f.h.app.startPluginDefinition(f.p, f.d, 0, 0, true)
				f.waitForRequests(t, 1)
				f.deliver(t, "op-1", pluginMethodDefinition, locationsResult(t, locationAt(f.d.path, 0, 2)))
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f, kernel := newRegisteredProviderFixture(t, test.providers)
			app := f.h.app
			app.setDisableAutoCompletion(true)
			if !f.d.view.ApplyTextChange(editorview.PrepareTextChange(f.d.view.TextSnapshot(), edited, 0)) {
				t.Fatal("could not edit the fixture document")
			}
			awaitStateWithin(t, f.h, 3*time.Second, "the edited document to synchronize", func() bool {
				return app.semanticDocumentReady(f.d)
			})
			if !test.server {
				app.pluginServerMu.Lock()
				delete(app.pluginServerLanguages, f.d.languageID)
				app.pluginServerMu.Unlock()
			}
			if test.request != nil {
				test.request(t, f)
			}
			call := awaitValueWithin(t, f.h, 3*time.Second, kernel.requests, "the registered provider request")
			checkProviderSnapshot(t, f, call, edited, true)
			kernel.replyValue(call, json.RawMessage(`null`))
			f.h.settle()
		})
	}
}

func checkProviderSnapshot(t *testing.T, f *semanticFixture, call providerFixtureCall, text string, dirty bool) {
	t.Helper()
	revision := f.d.view.Revision()
	var payload struct {
		Document struct {
			ID      string `json:"documentID"`
			Version int    `json:"version"`
		} `json:"document"`
	}
	if err := json.Unmarshal(call.params, &payload); err != nil {
		t.Fatal(err)
	}
	// Only send the document handle supplied by the invocation, in its original workspace.
	request, err := json.Marshal(struct {
		Context    json.RawMessage `json:"context"`
		DocumentID string          `json:"documentID"`
	}{call.workspace, payload.Document.ID})
	if err != nil {
		t.Fatal(err)
	}
	rawSnapshot, err := callOnWindow(f.h, "documents/getSnapshot", func(ctx context.Context) (json.RawMessage, error) {
		caller := pluginhost.WithCaller(ctx, call.caller)
		result, failure := f.h.app.plugins.HostServices.Respond(caller, pluginhost.MethodPrefix+"documents/getSnapshot", request)
		if failure != nil {
			return nil, fmt.Errorf("%s: %s", failure.Code, failure.Message)
		}
		return result, nil
	})
	if err != nil {
		t.Fatalf("snapshot of callback document %q at revision %d: %v", payload.Document.ID, payload.Document.Version, err)
	}
	var snapshot struct {
		Document pluginservice.DocumentSummary `json:"document"`
		Text     string                        `json:"text"`
	}
	if err := json.Unmarshal(rawSnapshot, &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Document.DocumentID != payload.Document.ID || snapshot.Document.Version != payload.Document.Version ||
		payload.Document.Version != revision || snapshot.Document.IsDirty != dirty || snapshot.Text != text {
		t.Fatalf("callback document %+v returned snapshot %+v with text %q, want text %q at revision %d (dirty=%v)",
			payload.Document, snapshot.Document, snapshot.Text, text, revision, dirty)
	}
}

func TestHoverAfterDiscoveryWithoutServer(t *testing.T) {
	f, k := newRegisteredProviderFixture(t, json.RawMessage(`{"hover":{"function":"fixture.complete"}}`))
	exerciseStandaloneHover(t, f, k)
}

func exerciseStandaloneHover(t *testing.T, f *semanticFixture, k *completionProviderKernel) {
	t.Helper()
	prep := beginCompletionLanguageDiscovery(f)
	if !f.d.view.ApplyTextChange(editorview.PrepareTextChange(f.d.view.TextSnapshot(), "hoverTarget\n", 0)) {
		t.Fatal("edit failed")
	}
	f.h.app.runEditorSemanticShortcut(shortcuts.QuickDocumentation, f.p, f.d)
	f.h.app.finishPluginServerPreparation(prep, f.d.languageID, "", "", nil, nil)
	call := awaitValueWithin(t, f.h, 3*time.Second, k.requests, "hover after discovery")
	checkProviderSnapshot(t, f, call, "hoverTarget\n", true)
	k.replyValue(call, json.RawMessage(`{"contents":"fixture hover"}`))
	awaitStateWithin(t, f.h, 3*time.Second, "the provider hover", func() bool { return f.h.shows("fixture hover") })
}

func TestFoldingProviderShowsNonIndentedRange(t *testing.T) {
	f, k := newRegisteredProviderFixture(t, json.RawMessage(`{"foldingRange":{"function":"fixture.complete"}}`))
	exerciseStandaloneFold(t, f, k)
}

func exerciseStandaloneFold(t *testing.T, f *semanticFixture, k *completionProviderKernel) {
	t.Helper()
	prep := beginCompletionLanguageDiscovery(f)
	if !f.d.view.ApplyTextChange(editorview.PrepareTextChange(f.d.view.TextSnapshot(), "one\ntwo\nthree", 0)) {
		t.Fatal("edit failed")
	}
	f.h.app.finishPluginServerPreparation(prep, f.d.languageID, "", "", nil, nil)
	call := awaitValueWithin(t, f.h, 3*time.Second, k.requests, "folding provider")
	checkProviderSnapshot(t, f, call, "one\ntwo\nthree", true)
	k.replyValue(call, json.RawMessage(`[{"startLine":0,"endLine":2}]`))
	awaitStateWithin(t, f.h, 3*time.Second, "provider fold", func() bool { r := f.d.view.FoldRanges(); return len(r) == 1 && r[0].EndLine == 2 })
	f.h.app.foldCommand(f.d, (*editorview.View).FoldAll)
	if !f.d.view.Folded(0) {
		t.Fatal("provider range did not fold")
	}
}

func TestEditorProvidersYieldToServer(t *testing.T) {
	f, k := newRegisteredProviderFixture(t, json.RawMessage(`{"hover":{"function":"fixture.complete"},"foldingRange":{"function":"fixture.complete"},"semanticTokens":{"function":"fixture.complete","legend":{"tokenTypes":["class"],"tokenModifiers":[]}}}`))
	f.server.features = map[string]bool{featureFoldingRanges: true, featureSemanticTokens: true}
	line, column := f.d.view.CaretUTF16()
	f.h.app.startPluginHover(f.p, f.d, line, column, gfx.Rect{}, false, true)
	f.h.app.requestSemanticTokens(f.p, f.d)
	f.h.app.invalidator.Invalidate()
	f.waitForRequests(t, 3)
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		op := f.kernel.request(i).Operation
		seen[op] = true
		id := fmt.Sprintf("op-%d", i+1)
		switch op {
		case pluginSemanticHover:
			f.deliver(t, id, pluginMethodHover, hoverResult(t, "server hover"))
		case pluginSemanticTokens:
			f.deliver(t, id, pluginMethodSemanticTokens, tokensResult(t, 0, 3))
		case pluginSemanticFoldingRanges:
			f.deliver(t, id, "textDocument/foldingRange", json.RawMessage(`{"ranges":[]}`))
		default:
			t.Fatalf("unexpected request %s", op)
		}
	}
	awaitStateWithin(t, f.h, 3*time.Second, "server hover and colors", func() bool { return f.h.shows("server hover") && providerClassAt(f.d, 0) })
	if len(seen) != 3 || len(k.requests) != 0 || len(f.d.view.FoldRanges()) != 0 {
		t.Fatalf("server operations %v, provider calls %d, folds %v", seen, len(k.requests), f.d.view.FoldRanges())
	}
}

func TestProviderFoldEmptyAndInvalidResults(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		wantFolds   int
	}{
		{"valid empty", "[]", 0}, {"invalid range", `[{"startLine":2,"endLine":0}]`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, k := newRegisteredProviderFixture(t, json.RawMessage(`{"foldingRange":{"function":"fixture.complete"}}`))
			// Session is synchronized and lacks folding support. Indentation offers one fallback range.
			if !f.d.view.ApplyTextChange(editorview.PrepareTextChange(f.d.view.TextSnapshot(), "head\n    child\ntail", 0)) {
				t.Fatal("edit failed")
			}
			call := awaitValueWithin(t, f.h, 3*time.Second, k.requests, "folding fallback request")
			k.replyValue(call, json.RawMessage(tc.reply))
			awaitStateWithin(t, f.h, 3*time.Second, "fold result", func() bool {
				return f.d.folds.cancel == nil && len(f.d.view.FoldRanges()) == tc.wantFolds
			})
		})
	}
}

func TestLeavingHoverDuringDiscoveryDropsGesture(t *testing.T) {
	f, k := newRegisteredProviderFixture(t, json.RawMessage(`{"hover":{"function":"fixture.complete"}}`))
	prep := beginCompletionLanguageDiscovery(f)
	f.h.app.startPluginHover(f.p, f.d, 0, 0, gfx.Rect{}, true, false)
	f.h.app.leaveSemanticHover()
	f.h.app.finishPluginServerPreparation(prep, f.d.languageID, "", "", nil, nil)
	f.h.settle()
	if len(k.requests) != 0 || f.h.app.semantics.hover.open {
		t.Fatal("hover survived pointer leave")
	}
}

func TestWithdrawnFoldingProviderDropsReply(t *testing.T) {
	f, k := newRegisteredProviderFixture(t, json.RawMessage(`{"foldingRange":{"function":"fixture.complete"}}`))
	prep := beginCompletionLanguageDiscovery(f)
	if !f.d.view.ApplyTextChange(editorview.PrepareTextChange(f.d.view.TextSnapshot(), "head\n    child\ntail", 0)) {
		t.Fatal("edit failed")
	}
	f.h.app.finishPluginServerPreparation(prep, f.d.languageID, "", "", nil, nil)
	call := awaitValueWithin(t, f.h, 3*time.Second, k.requests, "fold request before withdrawal")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	params, _ := json.Marshal(map[string]string{"subscriptionID": k.subscriptionID})
	if _, failure := f.h.app.plugins.HostServices.Respond(pluginhost.WithCaller(ctx, call.caller), pluginhost.MethodPrefix+"subscriptions/dispose", params); failure != nil {
		t.Fatal(failure)
	}
	k.replyValue(call, json.RawMessage(`[{"startLine":0,"endLine":2}]`))
	awaitStateWithin(t, f.h, 3*time.Second, "indentation fold after withdrawal", func() bool {
		r := f.d.view.FoldRanges()
		return len(r) == 1 && r[0].EndLine == 1 && f.d.folds.cancel == nil
	})
	f.h.settle()
	r := f.d.view.FoldRanges()
	if len(r) != 1 || r[0].EndLine != 1 {
		t.Fatalf("withdrawn provider range survived: %v", r)
	}
}

func TestStandaloneDefinitionProviderOpensLocalFileTarget(t *testing.T) {
	f, kernel := newRegisteredProviderFixture(t, json.RawMessage(`{"definition":{"function":"fixture.complete"}}`))
	app := f.h.app

	var lines strings.Builder
	for i := 0; i < 20; i++ {
		if i == 17 {
			lines.WriteString("<mapper namespace=\"demo.UserMapper\"><select id=\"findUser\"/></mapper>\n")
		} else {
			lines.WriteString("<!-- line -->\n")
		}
	}
	targetPath := filepath.Join(f.p.root, "UserMapper.xml")
	if err := os.WriteFile(targetPath, []byte(lines.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	app.pluginServerMu.Lock()
	delete(app.pluginServerLanguages, f.d.languageID)
	app.pluginServerMu.Unlock()

	app.startPluginDefinition(f.p, f.d, 0, 0, true)
	call := awaitValueWithin(t, f.h, 3*time.Second, kernel.requests, "the standalone definition provider request")

	slashed := filepath.ToSlash(targetPath)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	targetURI := (&url.URL{Scheme: "file", Path: slashed}).String()
	reply, err := json.Marshal([]map[string]any{{
		"uri": targetURI,
		"range": map[string]any{
			"start": map[string]int{"line": 17, "character": 16},
			"end":   map[string]int{"line": 17, "character": 40},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	kernel.replyValue(call, reply)

	awaitStateWithin(t, f.h, 3*time.Second, "the definition target document to open", func() bool {
		return f.p.docs.byPath(targetPath) != nil
	})
	opened := f.p.docs.byPath(targetPath)
	awaitStateWithin(t, f.h, 3*time.Second, "the definition target caret to reach line 17", func() bool {
		line, col := opened.caretView().CaretUTF16()
		return line == 17 && col == 16
	})
	unavailable := f.h.shared("desktop.semantics.targetUnavailable")
	for _, entry := range app.notifications.list {
		if entry.text == unavailable {
			t.Fatalf("unexpected targetUnavailable notification: %q", entry.text)
		}
	}
}

func countPerformedAction(recorder *buildOptionLogRecorder, action string) int {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	count := 0
	for _, r := range recorder.records {
		if r.event == "app.action.performed" && r.fields["action"] == action {
			count++
		}
	}
	return count
}

func newCompletionProviderFixtureWithLogs(t *testing.T) (*semanticFixture, *completionProviderKernel, *buildOptionLogRecorder) {
	t.Helper()
	recorder := newBuildOptionLogRecorder()
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, map[string]string{"theme": "dark"}); err != nil {
		t.Fatal(err)
	}
	f, kernel := newRegisteredProviderFixtureWithHarness(
		t,
		json.RawMessage(`{"completion":{"function":"fixture.complete"}}`),
		func(semanticKernel *semanticTestKernel) *harness {
			return newHarnessWithOptions(t, Options{Kernel: semanticKernel, Logs: recorder, Store: prefs})
		},
	)
	return f, kernel, recorder
}

func TestManualStandaloneProviderCompletionSkipsReadOnlyAndLogsAction(t *testing.T) {
	t.Run("readOnly skips provider and action", func(t *testing.T) {
		f, kernel, recorder := newCompletionProviderFixtureWithLogs(t)
		f.h.app.pluginServerMu.Lock()
		delete(f.h.app.pluginServerLanguages, f.d.languageID)
		f.h.app.pluginServerMu.Unlock()
		f.h.app.setDisableAutoCompletion(true)
		f.d.view.SetReadOnly(true)
		if err := f.h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
			t.Fatal(err)
		}
		f.h.settle()
		if len(kernel.requests) != 0 || f.h.app.semantics.completion.open {
			t.Fatalf("read-only manual provider completion ran: requests=%d open=%v", len(kernel.requests), f.h.app.semantics.completion.open)
		}
		if got := countPerformedAction(recorder, "editor.semantics.completion"); got != 0 {
			t.Fatalf("performed count for read-only standalone completion = %d, want 0", got)
		}
	})

	t.Run("writable logs action once and drops result if locked in flight", func(t *testing.T) {
		f, kernel, recorder := newCompletionProviderFixtureWithLogs(t)
		f.h.app.pluginServerMu.Lock()
		delete(f.h.app.pluginServerLanguages, f.d.languageID)
		f.h.app.pluginServerMu.Unlock()
		f.h.app.setDisableAutoCompletion(true)
		if err := f.h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
			t.Fatal(err)
		}
		call := awaitValueWithin(t, f.h, 3*time.Second, kernel.requests, "standalone completion provider request")
		if got := countPerformedAction(recorder, "editor.semantics.completion"); got != 1 {
			t.Fatalf("performed count for standalone completion = %d, want 1", got)
		}
		f.d.view.SetReadOnly(true)
		kernel.reply(call)
		awaitStateWithin(t, f.h, 3*time.Second, "standalone provider completion settled", func() bool {
			return len(f.h.app.semantics.pending) == 0
		})
		if f.h.app.semantics.completion.open {
			t.Fatal("standalone completion popup opened after document became read-only")
		}
	})

	t.Run("merged completion logs action once", func(t *testing.T) {
		f, kernel, recorder := newCompletionProviderFixtureWithLogs(t)
		f.h.app.setDisableAutoCompletion(true)
		if err := f.h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
			t.Fatal(err)
		}
		f.waitForRequests(t, 1)
		call := awaitValueWithin(t, f.h, 3*time.Second, kernel.requests, "merged completion provider request")
		if got := countPerformedAction(recorder, "editor.semantics.completion"); got != 1 {
			t.Fatalf("performed count for merged completion = %d, want 1", got)
		}
		kernel.reply(call)
		f.deliver(t, "op-1", pluginMethodCompletion, completionResult(t, core.PluginSemanticCompletionItem{Label: "serverCandidate"}))
		awaitStateWithin(t, f.h, 3*time.Second, "merged completion popup", func() bool {
			return f.h.shows("serverCandidate") && f.h.shows("fixtureCandidate")
		})
	})
}

func TestMergedProviderCompletionCancelsOnReplaceOrClose(t *testing.T) {
	for _, mode := range []string{"replace", "close", "cancelSemanticKind"} {
		t.Run(mode, func(t *testing.T) {
			f, kernel, recorder := newCompletionProviderFixtureWithLogs(t)
			canceled := make(chan string, 4)
			kernel.canceled = canceled

			f.h.app.setDisableAutoCompletion(true)
			if err := f.h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
				t.Fatal(err)
			}
			f.waitForRequests(t, 1)
			firstCall := awaitValueWithin(t, f.h, 3*time.Second, kernel.requests, "first merged provider request")

			switch mode {
			case "replace":
				if err := f.h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
					t.Fatal(err)
				}
				f.waitForRequests(t, 2)
			case "close":
				f.h.app.closeSemanticCompletion()
			case "cancelSemanticKind":
				f.h.app.cancelSemanticKind(pluginSemanticCompletion)
			}

			gotOp := awaitValueWithin(t, f.h, 3*time.Second, canceled, "canceled merged provider operation")
			if gotOp != firstCall.operation {
				t.Fatalf("canceled operation = %q, want %q", gotOp, firstCall.operation)
			}
			if mode == "replace" {
				secondCall := awaitValueWithin(t, f.h, 3*time.Second, kernel.requests, "second merged provider request")
				kernel.replyValue(secondCall, json.RawMessage(`[{"label":"secondFixture"}]`))
				f.deliver(t, "op-2", pluginMethodCompletion, completionResult(t, core.PluginSemanticCompletionItem{Label: "secondServer"}))
				awaitStateWithin(t, f.h, 3*time.Second, "second merged completion popup", func() bool {
					return f.h.shows("secondServer") && f.h.shows("secondFixture")
				})
			} else {
				f.h.settle()
				if f.h.app.semantics.completion.open {
					t.Fatal("canceled merged completion left popup open")
				}
			}
			if logs := recorder.matching("app.background.operation_failed", "plugin_provider"); len(logs) != 0 {
				t.Fatalf("unexpected plugin_provider failure logs for canceled merged completion: %+v", logs)
			}
		})
	}
}

func TestProviderHoverLogsActionAndExemptsCancel(t *testing.T) {
	for _, tc := range []struct {
		name          string
		fromPointer   bool
		invokeErr     error
		wantPerformed int
		wantFailures  int
	}{
		{"manual canceled is exempt", false, context.Canceled, 1, 0},
		{"manual deadline exceeded logs warning", false, context.DeadlineExceeded, 1, 1},
		{"manual error logs warning", false, errors.New("boom"), 1, 1},
		{"pointer hover skips performed action", true, nil, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := newBuildOptionLogRecorder()
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, map[string]string{"theme": "dark"}); err != nil {
				t.Fatal(err)
			}
			f, kernel := newRegisteredProviderFixtureWithHarness(
				t,
				json.RawMessage(`{"hover":{"function":"fixture.complete"}}`),
				func(semanticKernel *semanticTestKernel) *harness {
					return newHarnessWithOptions(t, Options{Kernel: semanticKernel, Logs: recorder, Store: prefs})
				},
			)
			f.h.app.pluginServerMu.Lock()
			delete(f.h.app.pluginServerLanguages, f.d.languageID)
			f.h.app.pluginServerMu.Unlock()
			kernel.mu.Lock()
			kernel.invokeErr = tc.invokeErr
			kernel.mu.Unlock()
			f.d.view.GoToNavigation(0, 1, false)
			f.h.redraw()
			if tc.fromPointer {
				f.h.app.startPluginHover(f.p, f.d, 0, 1, gfx.Rect{}, true, false)
				call := awaitValueWithin(t, f.h, 3*time.Second, kernel.requests, "pointer hover provider request")
				kernel.replyValue(call, json.RawMessage(`{"contents":"pointer fixture hover"}`))
				awaitStateWithin(t, f.h, 3*time.Second, "pointer hover popup", func() bool {
					return f.h.app.semantics.hover.open
				})
			} else {
				if err := f.h.driver.Key(gfx.KeyF1, 0); err != nil {
					t.Fatal(err)
				}
				awaitStateWithin(t, f.h, 3*time.Second, "manual hover provider error settled", func() bool {
					return len(f.h.app.semantics.pending) == 0
				})
			}
			if got := countPerformedAction(recorder, "editor.semantics.hover"); got != tc.wantPerformed {
				t.Fatalf("performed count for editor.semantics.hover = %d, want %d", got, tc.wantPerformed)
			}
			got := recorder.matching("app.background.operation_failed", "plugin_provider")
			if len(got) != tc.wantFailures {
				t.Fatalf("plugin_provider logs for %v = %+v (len=%d), want %d", tc.invokeErr, got, len(got), tc.wantFailures)
			}
		})
	}
}

func TestDiscoveryChangedResumesStartingHover(t *testing.T) {
	f, k := newRegisteredProviderFixture(t, json.RawMessage(`{"hover":{"function":"fixture.complete"}}`))
	prep := beginCompletionLanguageDiscovery(f)
	if !f.d.view.ApplyTextChange(editorview.PrepareTextChange(f.d.view.TextSnapshot(), "hoverTarget\n", 0)) {
		t.Fatal("edit failed")
	}
	f.h.app.runEditorSemanticShortcut(shortcuts.QuickDocumentation, f.p, f.d)
	if f.h.app.semantics.startingHover == nil || len(k.requests) != 0 {
		t.Fatalf("expected hover to wait for discovery: waiting=%v requests=%d", f.h.app.semantics.startingHover != nil, len(k.requests))
	}
	f.h.app.pluginServerMu.Lock()
	if f.h.app.pluginServerChanges == nil {
		f.h.app.pluginServerChanges = make(map[string]uint64)
	}
	f.h.app.pluginServerChanges["dev.lithe.test.lsp"] = prep.revision + 1
	f.h.app.pluginServerMu.Unlock()
	f.h.app.finishPluginServerPreparation(prep, f.d.languageID, "dev.lithe.test.lsp", "1.0.0", nil, nil)
	call := awaitValueWithin(t, f.h, 3*time.Second, k.requests, "hover resumed after changed discovery")
	if f.h.app.semantics.startingHover != nil {
		t.Fatal("startingHover remained set after changed discovery finished")
	}
	k.replyValue(call, json.RawMessage(`{"contents":"resumed hover"}`))
	awaitStateWithin(t, f.h, 3*time.Second, "the resumed provider hover", func() bool {
		return f.h.shows("resumed hover")
	})
}

func TestDefinitionAndCompletionCancelInFlightHover(t *testing.T) {
	for _, tc := range []struct {
		name    string
		trigger func(*semanticFixture, *document)
	}{
		{
			name: "definition",
			trigger: func(f *semanticFixture, d2 *document) {
				f.h.app.startPluginDefinition(f.p, d2, 0, 0, true)
			},
		},
		{
			name: "completion",
			trigger: func(f *semanticFixture, d2 *document) {
				f.h.app.startPluginCompletion(f.p, d2, 0, 0)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSemanticFixture(t)
			_, d2 := openSyncDocumentText(t, f.h, f.p.root, "B.java", "two\n")
			d2.languageID = "java"
			d2.sync.opened, d2.sync.pluginID, d2.sync.uri = true, "test", "file://"+filepath.ToSlash(d2.path)
			d2.sync.running, d2.sync.full, d2.sync.pending = false, false, nil
			f.h.settle()

			f.h.app.startPluginHover(f.p, f.d, 0, 0, gfx.Rect{}, true, false)
			f.waitForRequests(t, 1)
			if got := f.kernel.request(0).Operation; got != pluginSemanticHover {
				t.Fatalf("first operation = %s, want %s", got, pluginSemanticHover)
			}

			tc.trigger(f, d2)
			f.waitForRequests(t, 2)
			for _, pending := range f.h.app.semantics.pending {
				if pending.kind == pluginSemanticHover {
					t.Fatalf("%s left in-flight hover pending for document %d", tc.name, pending.documentID)
				}
			}
			f.h.app.pluginSemanticsDocumentClosed(f.d)
			f.deliver(t, "op-1", pluginMethodHover, hoverResult(t, "stale hover"))
			f.h.settle()
			if f.h.app.semantics.hover.open {
				t.Fatalf("stale hover reopened after %s and closing original document", tc.name)
			}
		})
	}
}
