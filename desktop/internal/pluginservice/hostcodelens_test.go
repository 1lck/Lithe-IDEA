package pluginservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

type codeLensProviderKernel struct {
	*realActionDecoder
	service      *Service
	lensFn       func(json.RawMessage) json.RawMessage
	invokeResult json.RawMessage
	invoked      []recordedCodeLensInvoke
}

type recordedCodeLensInvoke struct {
	function string
	params   json.RawMessage
}

func (k *codeLensProviderKernel) InvokePluginFunctionInContext(_ context.Context, session, operation, plugin, function string, params, _ json.RawMessage, _ int) (string, error) {
	backend := k.service.Host.Running(plugin)
	if backend == nil || backend.Session.ID != session {
		return "", ErrBackendUnavailable
	}
	var value json.RawMessage
	switch function {
	case "keys.lens":
		var argument struct {
			Document struct {
				ID      string `json:"documentID"`
				Version int    `json:"version"`
			} `json:"document"`
		}
		if err := json.Unmarshal(params, &argument); err != nil || argument.Document.ID == "" {
			return "", errors.New("codeLens provider did not receive the versioned document envelope")
		}
		value = k.lensFn(params)
	default:
		k.invoked = append(k.invoked, recordedCodeLensInvoke{
			function: function,
			params:   slices.Clone(params),
		})
		if len(k.invokeResult) > 0 {
			value = k.invokeResult
		} else {
			value = json.RawMessage(`{}`)
		}
	}
	backend.observe(core.BackendEvent{
		Type:        "requestCompleted",
		OperationID: operation,
		Result:      mustMarshal(map[string]any{"value": value}),
	})
	return operation, nil
}

func openCodeLensTestService(t *testing.T, answer func(json.RawMessage) json.RawMessage, invokeResult json.RawMessage) (*Service, WorkspaceContext, *codeLensProviderKernel) {
	t.Helper()
	kernel := &codeLensProviderKernel{
		realActionDecoder: &realActionDecoder{notifyKernel: &notifyKernel{}},
		lensFn:            answer,
		invokeResult:      invokeResult,
	}
	s, workspace := openEditorServiceWith(t, kernel, &fakeWorkbench{})
	kernel.service = s

	const pluginID = "dev.lithe.test.codelens"
	const sessionID = "session-codelens"
	s.Host.mu.Lock()
	s.Host.sessions[pluginID] = &BackendSession{
		host:     s.Host,
		PluginID: pluginID,
		Session:  pluginbackend.Session{ID: sessionID},
		functions: map[string]bool{
			"keys.lens":          true,
			"keys.invoke":        true,
			"keys.usages.reveal": true,
		},
		waiters: map[string]chan core.BackendEvent{},
		done:    make(chan struct{}),
		changed: make(chan struct{}),
		ready:   true,
	}
	s.Host.mu.Unlock()

	callCtx := pluginhost.WithCaller(t.Context(), pluginhost.Caller{PluginID: pluginID, SessionID: sessionID})
	_, failure := s.HostServices.Respond(callCtx, methodRegisterEditorProviders, json.RawMessage(`{`+contextJSONOf(workspace)+`,"id":"lenses","selector":{"fileExtensions":["properties","java"]},"providers":{"codeLens":{"function":"keys.lens"}}}`))
	if failure != nil {
		t.Fatalf("register codeLens provider: %+v", failure)
	}
	return s, workspace, kernel
}

func TestPluginCodeLensesDecodesCoreNormalizedCommandAndInvokes(t *testing.T) {
	t.Run("with_arguments", func(t *testing.T) {
		reveal := json.RawMessage(`{"reveal":{"locations":[{"uri":"file:///workspace/messages.properties","range":{"start":{"line":3,"character":2},"end":{"line":3,"character":9}}}]}}`)
		s, workspace, kernel := openCodeLensTestService(t, func(json.RawMessage) json.RawMessage {
			return json.RawMessage(`[{"range":{"start":{"line":3,"character":2},"end":{"line":3,"character":9}},"command":{"title":"Run Main","command":"keys.invoke","arguments":[{"source":"lens"}]}}]`)
		}, reveal)

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		actions, err := s.PluginCodeLenses(ctx, workspace.Path, "Main.java", "java", "doc-1", 7)
		if err != nil {
			t.Fatalf("PluginCodeLenses returned error: %v", err)
		}
		if len(actions) != 1 {
			t.Fatalf("len(actions) = %d, want 1 (%+v)", len(actions), actions)
		}
		action := actions[0]
		if action.ID != "lens-0" || action.Title != "Run Main" || action.Icon != "" || action.Version() != 7 {
			t.Fatalf("unexpected code lens action: %+v", action)
		}
		wantRange := EditorActionRange{StartLine: 4, StartColumn: 3, EndLine: 4, EndColumn: 10}
		if action.Range != wantRange {
			t.Fatalf("Range = %+v, want %+v", action.Range, wantRange)
		}

		locations, err := s.InvokeEditorAction(ctx, action, -1)
		if err != nil {
			t.Fatalf("InvokeEditorAction failed: %v", err)
		}
		if len(locations) != 1 || locations[0].URI != "file:///workspace/messages.properties" || locations[0].StartLine != 3 || locations[0].StartCharacter != 2 {
			t.Fatalf("locations = %+v", locations)
		}
		if len(kernel.invoked) != 1 || kernel.invoked[0].function != "keys.invoke" {
			t.Fatalf("invoked = %+v", kernel.invoked)
		}
		var payload struct {
			DocumentID      string         `json:"documentID"`
			ExpectedVersion int            `json:"expectedVersion"`
			ActionID        string         `json:"actionID"`
			Data            map[string]any `json:"data"`
		}
		if err := json.Unmarshal(kernel.invoked[0].params, &payload); err != nil {
			t.Fatalf("unmarshal invoke payload: %v", err)
		}
		if payload.DocumentID != "doc-1" || payload.ExpectedVersion != 7 || payload.ActionID != "lens-0" || payload.Data["source"] != "lens" {
			t.Fatalf("unexpected invoke payload: %+v", payload)
		}
	})

	t.Run("omitted_and_empty_arguments", func(t *testing.T) {
		s, workspace, kernel := openCodeLensTestService(t, func(json.RawMessage) json.RawMessage {
			return json.RawMessage(`[
				{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":4}},"command":{"title":"No Args","command":"keys.invoke"}},
				{"range":{"start":{"line":2,"character":1},"end":{"line":2,"character":6}},"command":{"title":"Empty Args","command":"keys.invoke","arguments":[]}}
			]`)
		}, nil)

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		actions, err := s.PluginCodeLenses(ctx, workspace.Path, "messages.properties", "properties", "doc-2", 3)
		if err != nil {
			t.Fatalf("PluginCodeLenses returned error: %v", err)
		}
		if len(actions) != 2 {
			t.Fatalf("len(actions) = %d, want 2 (%+v)", len(actions), actions)
		}
		if actions[0].ID != "lens-0" || actions[0].Title != "No Args" || actions[1].ID != "lens-1" || actions[1].Title != "Empty Args" {
			t.Fatalf("unexpected actions: %+v", actions)
		}
		for i, action := range actions {
			if _, err := s.InvokeEditorAction(ctx, action, -1); err != nil {
				t.Fatalf("InvokeEditorAction(%d) failed: %v", i, err)
			}
		}
		if len(kernel.invoked) != 2 {
			t.Fatalf("len(invoked) = %d, want 2", len(kernel.invoked))
		}
		for i, call := range kernel.invoked {
			var payload struct {
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(call.params, &payload); err != nil {
				t.Fatalf("call %d unmarshal: %v", i, err)
			}
			if string(payload.Data) != "{}" {
				t.Fatalf("call %d data = %s, want {}", i, payload.Data)
			}
		}
	})

	t.Run("null_and_empty_results", func(t *testing.T) {
		for _, raw := range []string{`null`, `[]`} {
			s, workspace, _ := openCodeLensTestService(t, func(json.RawMessage) json.RawMessage {
				return json.RawMessage(raw)
			}, nil)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			actions, err := s.PluginCodeLenses(ctx, workspace.Path, "messages.properties", "properties", "doc-3", 1)
			cancel()
			if err != nil {
				t.Fatalf("%s returned error: %v", raw, err)
			}
			if len(actions) != 0 {
				t.Fatalf("%s returned %+v, want empty", raw, actions)
			}
		}
	})

	t.Run("malformed_result_rejected_by_core", func(t *testing.T) {
		s, workspace, _ := openCodeLensTestService(t, func(json.RawMessage) json.RawMessage {
			return json.RawMessage(`[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}}}]`)
		}, nil)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		actions, err := s.PluginCodeLenses(ctx, workspace.Path, "messages.properties", "properties", "doc-4", 1)
		if err == nil {
			t.Fatalf("expected Core rejection for malformed codeLens, got actions=%+v", actions)
		}
		if len(actions) != 0 {
			t.Fatalf("expected empty actions on error, got %+v", actions)
		}
	})
}

func TestPluginCodeLensesMatchesCoreContractFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.Path("fixtures/editor/editor-providers.json"))
	if err != nil {
		t.Fatalf("read editor-providers fixture: %v", err)
	}
	var fixture struct {
		Results []struct {
			Name     string          `json:"name"`
			Type     string          `json:"type"`
			Value    json.RawMessage `json:"value"`
			Expected struct {
				Status string `json:"status"`
				Value  struct {
					Lenses []struct {
						Range struct {
							Start struct{ Line, Character int } `json:"start"`
							End   struct{ Line, Character int } `json:"end"`
						} `json:"range"`
						Command struct {
							Title     string            `json:"title"`
							Command   string            `json:"command"`
							Arguments []json.RawMessage `json:"arguments"`
						} `json:"command"`
					} `json:"lenses"`
				} `json:"value"`
			} `json:"expected"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("unmarshal editor-providers fixture: %v", err)
	}

	matched := 0
	for _, tc := range fixture.Results {
		if tc.Type != "codeLens" {
			continue
		}
		matched++
		t.Run(tc.Name, func(t *testing.T) {
			s, workspace, kernel := openCodeLensTestService(t, func(json.RawMessage) json.RawMessage {
				return tc.Value
			}, nil)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			actions, err := s.PluginCodeLenses(ctx, workspace.Path, "messages.properties", "properties", "doc-fixture", 2)
			if tc.Expected.Status == "rejected" {
				if err == nil {
					t.Fatalf("expected error for rejected fixture case, got actions=%+v", actions)
				}
				if len(actions) != 0 {
					t.Fatalf("expected empty actions for rejected case, got %+v", actions)
				}
				return
			}
			if err != nil {
				t.Fatalf("PluginCodeLenses failed: %v", err)
			}
			wantLenses := tc.Expected.Value.Lenses
			if len(actions) != len(wantLenses) {
				t.Fatalf("len(actions) = %d, want %d", len(actions), len(wantLenses))
			}
			for i, want := range wantLenses {
				got := actions[i]
				wantRange := EditorActionRange{
					StartLine:   want.Range.Start.Line + 1,
					StartColumn: want.Range.Start.Character + 1,
					EndLine:     want.Range.End.Line + 1,
					EndColumn:   want.Range.End.Character + 1,
				}
				if got.Title != want.Command.Title || got.Range != wantRange {
					t.Fatalf("action[%d] = %+v, want title=%q range=%+v", i, got, want.Command.Title, wantRange)
				}
				if _, err := s.InvokeEditorAction(ctx, got, -1); err != nil {
					t.Fatalf("InvokeEditorAction(%d) failed: %v", i, err)
				}
				inv := kernel.invoked[i]
				if inv.function != want.Command.Command {
					t.Fatalf("invoke[%d] function = %q, want %q", i, inv.function, want.Command.Command)
				}
				var payload struct {
					Data json.RawMessage `json:"data"`
				}
				if err := json.Unmarshal(inv.params, &payload); err != nil {
					t.Fatalf("unmarshal invoke[%d] payload: %v", i, err)
				}
				wantData := json.RawMessage(`{}`)
				if len(want.Command.Arguments) > 0 {
					wantData = want.Command.Arguments[0]
				}
				var gotVal, wantVal any
				if err := json.Unmarshal(payload.Data, &gotVal); err != nil {
					t.Fatalf("unmarshal got invoke[%d] data %s: %v", i, payload.Data, err)
				}
				if err := json.Unmarshal(wantData, &wantVal); err != nil {
					t.Fatalf("unmarshal want invoke[%d] data %s: %v", i, wantData, err)
				}
				if !reflect.DeepEqual(gotVal, wantVal) && !bytes.Equal(bytes.TrimSpace(payload.Data), bytes.TrimSpace(wantData)) {
					t.Fatalf("invoke[%d] data = %s, want %s", i, payload.Data, wantData)
				}
			}
		})
	}
	if matched == 0 {
		t.Fatal("editor-providers.json had no codeLens cases")
	}
}
