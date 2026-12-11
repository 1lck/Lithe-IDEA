package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

type noDecoderInvokeKernel struct {
	*notifyKernel
	service *Service
}

func (k *noDecoderInvokeKernel) InvokePluginFunctionInContext(_ context.Context, session, operation, plugin, _ string, _, _ json.RawMessage, _ int) (string, error) {
	backend := k.service.Host.Running(plugin)
	if backend == nil || backend.Session.ID != session {
		return "", ErrBackendUnavailable
	}
	backend.observe(core.BackendEvent{
		Type:        "requestCompleted",
		OperationID: operation,
		Result:      mustMarshal(map[string]any{"value": json.RawMessage(`{}`)}),
	})
	return operation, nil
}

type countingDecoderKernel struct {
	*realActionDecoder
	actionDecodeCalls   int
	providerDecodeCalls int
	contentDecodeCalls  int
}

func (k *countingDecoderKernel) DecodeEditorActions(ctx context.Context, payload any) (json.RawMessage, error) {
	k.actionDecodeCalls++
	return k.realActionDecoder.DecodeEditorActions(ctx, payload)
}

func (k *countingDecoderKernel) DecodeEditorProviders(ctx context.Context, payload any) (json.RawMessage, error) {
	k.providerDecodeCalls++
	return k.realActionDecoder.DecodeEditorProviders(ctx, payload)
}

func (k *countingDecoderKernel) DecodePluginContent(ctx context.Context, result json.RawMessage) (string, error) {
	k.contentDecodeCalls++
	return core.NewClient().DecodePluginContent(ctx, result)
}

func startDecoderTestSession(service *Service, plugin, sessionID string, fnNames ...string) {
	functions := make(map[string]bool, len(fnNames))
	for _, name := range fnNames {
		functions[name] = true
	}
	session := &BackendSession{
		host:      service.Host,
		PluginID:  plugin,
		Session:   pluginbackend.Session{ID: sessionID},
		functions: functions,
		waiters:   map[string]chan core.BackendEvent{},
		done:      make(chan struct{}),
		changed:   make(chan struct{}),
		ready:     true,
	}
	service.Host.mu.Lock()
	service.Host.sessions[plugin] = session
	service.Host.mu.Unlock()
}

func TestEditorRegistrationsAndContentDecodeRequireCoreDecoders(t *testing.T) {
	const pluginID = "dev.lithe.test.decoders"

	t.Run("registerActions refuses missing Core decoder", func(t *testing.T) {
		service, workspace := openEditorServiceWith(t, &notifyKernel{}, &fakeWorkbench{})
		startDecoderTestSession(service, pluginID, "session-"+pluginID, "actions.collect")
		body := `{` + contextJSONOf(workspace) + `,"id":"actions","function":"actions.collect","selector":{"fileExtensions":["java"]}}`
		_, refusal := respond(t, service, pluginID, "editor/registerActions", body)
		if refusal == nil || refusal.Code != pluginhost.CodeHostFailure {
			t.Fatalf("expected %s when editorActionDecoder is absent, got %+v", pluginhost.CodeHostFailure, refusal)
		}
	})

	t.Run("registerProviders refuses missing Core decoder", func(t *testing.T) {
		service, workspace := openEditorServiceWith(t, &notifyKernel{}, &fakeWorkbench{})
		startDecoderTestSession(service, pluginID, "session-"+pluginID, "keys.lens")
		body := `{` + contextJSONOf(workspace) + `,"id":"keys","selector":{"fileExtensions":["properties"]},"providers":{"codeLens":{"function":"keys.lens"}}}`
		_, refusal := respond(t, service, pluginID, "editor/registerProviders", body)
		if refusal == nil || refusal.Code != pluginhost.CodeHostFailure {
			t.Fatalf("expected %s when editorProviderDecoder is absent, got %+v", pluginhost.CodeHostFailure, refusal)
		}
	})

	t.Run("decodeContent refuses missing Core decoder", func(t *testing.T) {
		service, _ := openEditorServiceWith(t, &notifyKernel{}, &fakeWorkbench{})
		if _, err := service.decodeContent(t.Context(), json.RawMessage(`"class A {}"`)); err == nil {
			t.Fatal("expected error when contentDecoder is absent, got nil")
		}
	})

	t.Run("InvokeEditorAction refuses missing Core decoder", func(t *testing.T) {
		kernel := &noDecoderInvokeKernel{notifyKernel: &notifyKernel{}}
		service, workspace := openEditorServiceWith(t, kernel, &fakeWorkbench{})
		kernel.service = service
		startDecoderTestSession(service, pluginID, "session-"+pluginID, "actions.run")

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		action := EditorAction{
			ID:         "run-1",
			Title:      "Run",
			pluginID:   pluginID,
			sessionID:  "session-" + pluginID,
			reference:  mustMarshal(workspace.ContextRef),
			invoke:     editorActionInvoke{function: "actions.run", params: json.RawMessage(`{}`)},
			documentID: "doc-1",
			version:    1,
		}
		if _, err := service.InvokeEditorAction(ctx, action, -1); err == nil {
			t.Fatal("expected error when editorActionDecoder is absent during InvokeEditorAction, got nil")
		}
	})
}

func TestEditorRegistrationRulesDelegatedToCore(t *testing.T) {
	const pluginID = "dev.lithe.test.decoders"

	kernel := &countingDecoderKernel{realActionDecoder: &realActionDecoder{notifyKernel: &notifyKernel{}}}
	service, workspace := openEditorServiceWith(t, kernel, &fakeWorkbench{})
	startDecoderTestSession(service, pluginID, "session-"+pluginID, "actions.collect", "keys.lens", "keys.tokens", "keys.sig")

	manyExtensions := make([]string, 33)
	for i := range manyExtensions {
		manyExtensions[i] = fmt.Sprintf("ext%d", i)
	}
	tooManyJSON, err := json.Marshal(manyExtensions)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("registerActions selector validation runs in Core", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			selector string
		}{
			{name: "empty selector", selector: `{"fileExtensions":[]}`},
			{name: "too many entries", selector: `{"fileExtensions":` + string(tooManyJSON) + `}`},
		} {
			before := kernel.actionDecodeCalls
			body := `{` + contextJSONOf(workspace) + `,"id":"actions","function":"actions.collect","selector":` + tc.selector + `}`
			_, refusal := respond(t, service, pluginID, "editor/registerActions", body)
			if refusal == nil || refusal.Code != codeInvalidParams {
				t.Fatalf("%s: refusal = %+v, want %s", tc.name, refusal, codeInvalidParams)
			}
			if kernel.actionDecodeCalls != before+1 {
				t.Fatalf("%s: expected Core DecodeEditorActions to be called (calls %d -> %d)", tc.name, before, kernel.actionDecodeCalls)
			}
		}
	})

	t.Run("registerProviders maps Core not_supported to unsupportedOption with option detail", func(t *testing.T) {
		for _, kind := range []string{"signatureHelp", "diagnostics"} {
			before := kernel.providerDecodeCalls
			body := `{` + contextJSONOf(workspace) + `,"id":"p-` + kind + `","selector":{"fileExtensions":["txt"]},"providers":{"` + kind + `":{"function":"keys.sig"}}}`
			_, refusal := respond(t, service, pluginID, "editor/registerProviders", body)
			if refusal == nil || refusal.Code != CodeUnsupportedOption {
				t.Fatalf("%s: refusal = %+v, want %s", kind, refusal, CodeUnsupportedOption)
			}
			var details struct {
				Option string `json:"option"`
			}
			if err := json.Unmarshal(refusal.Details, &details); err != nil || details.Option != "providers."+kind {
				t.Fatalf("%s: details = %s (err=%v), want option providers.%s", kind, refusal.Details, err, kind)
			}
			if kernel.providerDecodeCalls != before+1 {
				t.Fatalf("%s: expected Core DecodeEditorProviders call", kind)
			}
		}
	})

	t.Run("registerProviders selector, empty providers, and legend limits run in Core", func(t *testing.T) {
		manyTokens := make([]string, 65)
		for i := range manyTokens {
			manyTokens[i] = fmt.Sprintf("t%d", i)
		}
		manyTokensJSON, err := json.Marshal(manyTokens)
		if err != nil {
			t.Fatal(err)
		}

		for _, tc := range []struct {
			name string
			body string
		}{
			{
				name: "empty selector",
				body: `{` + contextJSONOf(workspace) + `,"id":"p1","selector":{},"providers":{"codeLens":{"function":"keys.lens"}}}`,
			},
			{
				name: "too many selector entries",
				body: `{` + contextJSONOf(workspace) + `,"id":"p2","selector":{"fileExtensions":` + string(tooManyJSON) + `},"providers":{"codeLens":{"function":"keys.lens"}}}`,
			},
			{
				name: "empty providers map",
				body: `{` + contextJSONOf(workspace) + `,"id":"p3","selector":{"fileExtensions":["txt"]},"providers":{}}`,
			},
			{
				name: "semanticTokens empty tokenTypes",
				body: `{` + contextJSONOf(workspace) + `,"id":"p4","selector":{"fileExtensions":["txt"]},"providers":{"semanticTokens":{"function":"keys.tokens","legend":{"tokenTypes":[],"tokenModifiers":[]}}}}`,
			},
			{
				name: "semanticTokens 65 tokenTypes",
				body: `{` + contextJSONOf(workspace) + `,"id":"p5","selector":{"fileExtensions":["txt"]},"providers":{"semanticTokens":{"function":"keys.tokens","legend":{"tokenTypes":` + string(manyTokensJSON) + `,"tokenModifiers":[]}}}}`,
			},
			{
				name: "semanticTokens 65 tokenModifiers",
				body: `{` + contextJSONOf(workspace) + `,"id":"p6","selector":{"fileExtensions":["txt"]},"providers":{"semanticTokens":{"function":"keys.tokens","legend":{"tokenTypes":["type"],"tokenModifiers":` + string(manyTokensJSON) + `}}}}`,
			},
			{
				name: "semanticTokens duplicate tokenTypes",
				body: `{` + contextJSONOf(workspace) + `,"id":"p7","selector":{"fileExtensions":["txt"]},"providers":{"semanticTokens":{"function":"keys.tokens","legend":{"tokenTypes":["type","type"],"tokenModifiers":[]}}}}`,
			},
		} {
			before := kernel.providerDecodeCalls
			_, refusal := respond(t, service, pluginID, "editor/registerProviders", tc.body)
			if refusal == nil || refusal.Code != codeInvalidParams {
				t.Fatalf("%s: refusal = %+v, want %s", tc.name, refusal, codeInvalidParams)
			}
			if kernel.providerDecodeCalls != before+1 {
				t.Fatalf("%s: expected Core DecodeEditorProviders call (calls %d -> %d)", tc.name, before, kernel.providerDecodeCalls)
			}
		}
	})

	t.Run("decodeContent delegates to Core on standard decoded test service", func(t *testing.T) {
		decodedService, _ := openDecodedEditorService(t, &fakeWorkbench{})
		got, err := decodedService.decodeContent(t.Context(), json.RawMessage(`"class A {}"`))
		if err != nil || got != "class A {}" {
			t.Fatalf("valid string = %q, %v", got, err)
		}
		got, err = decodedService.decodeContent(t.Context(), json.RawMessage(`{"content":"x"}`))
		if err != nil || got != "x" {
			t.Fatalf("valid object = %q, %v", got, err)
		}
		for _, bad := range []string{
			`{"content":"x","mime":"t"}`,
			`"` + strings.Repeat("a", 1024*1024+1) + `"`,
		} {
			_, err := decodedService.decodeContent(t.Context(), json.RawMessage(bad))
			var coreErr *core.Error
			if !errors.As(err, &coreErr) {
				t.Fatalf("expected *core.Error from Core DecodePluginContent, got %T: %v", err, err)
			}
		}
	})
}
