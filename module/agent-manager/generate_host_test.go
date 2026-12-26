package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

// Start the installed backend without a view, using the same service as inline edit.
func TestWorkspaceGenerationFromHost(t *testing.T) {
	r := startLithe(t)
	root := t.TempDir()
	r.service.Contexts.OpenWithTrust(root, true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer "+fixtureKey || req.URL.Path != "/v1/chat/completions" {
			t.Error("wrong provider request")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"replacement"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()
	ctx := core.WithOrigin(r.ctx, core.Origin{Operation: "generation-test", Trigger: "test.aiProviders"})
	m, err := newModule(lithe.NewBackend("setup"), nil, r.stateDir())
	if err != nil {
		t.Fatal(err)
	}
	m.home = t.TempDir()
	if err := m.ensureGenerationLibrary(ctx); err != nil {
		t.Fatal(err)
	}
	_, err = m.kernel.SaveGlobalProvider(ctx, agents.GlobalProvider{ID: "mock", Name: "Mock", BaseURL: server.URL + "/v1", Protocol: "chatCompletions", ActiveAccount: "default", Accounts: []agents.GlobalAccount{{ID: "default", Label: "Default"}}, Models: []agents.GlobalModel{{ID: "example", Selected: true}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.providerKeys.Set(ctx, "mock", "default", fixtureKey); err != nil {
		t.Fatal(err)
	}
	invoke := func(name string) (json.RawMessage, error) {
		return r.service.CallWorkspaceExport(ctx, root, r.module["id"].(string), name, 1, json.RawMessage(`{"prompt":"change selection","system":"return code"}`), 8*time.Second)
	}
	raw, err := invoke("ai.generate")
	if err != nil {
		t.Fatal(err)
	}
	var result struct{ Text string }
	if json.Unmarshal(raw, &result) != nil || result.Text != "replacement" {
		t.Fatal("missing replacement from installed plugin")
	}
	if _, err := invoke("ai.generate.start"); err == nil {
		t.Fatal("a host without plugin identity started a stream")
	}
}
