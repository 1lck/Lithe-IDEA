package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/agentstest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// cliFixtureKernel points AI CLI discovery at test files only; the parser, Git evidence,
// planner, HTTP client and decoder are the real ones.
type cliFixtureKernel struct {
	*ai.Client
	dir   string
	reads atomic.Int32
}

func (k *cliFixtureKernel) ConfigurationSources(_ context.Context, source, _ string, _ map[string]string) ([]ai.ConfigurationFile, error) {
	k.reads.Add(1)
	if source != "codex" {
		return nil, nil
	}
	return []ai.ConfigurationFile{{File: "config", Path: filepath.Join(k.dir, "config.toml")}, {File: "auth", Path: filepath.Join(k.dir, "auth.json")}}, nil
}

func (k *cliFixtureKernel) ParseConfiguration(ctx context.Context, req ai.ConfigurationParseRequest) (*ai.Configuration, error) {
	req.Environment = nil
	return k.Client.ParseConfiguration(ctx, req)
}

// globalListCore answers aiProviders.list with the providers it holds.
type globalListCore struct {
	agentstest.Core
	providers []agents.GlobalProvider
}

func (f *globalListCore) Execute(ctx context.Context, command string, args, result any) error {
	if command == "aiProviders.list" {
		encoded, err := json.Marshal(map[string]any{"providers": f.providers})
		if err != nil {
			return err
		}
		return json.Unmarshal(encoded, result)
	}
	return f.Core.Execute(ctx, command, args, result)
}

func TestGenerateButtonUsesAIManagementProvider(t *testing.T) {
	dir := newTestRepository(t)
	client := core.NewClient()
	k := &cliFixtureKernel{Client: ai.NewClient(client), dir: t.TempDir()}
	h := newHarnessWithOptions(t, Options{Kernel: &gitKernel{Client: client}, AIKernel: k, Store: newTestDarkStore(t), Languages: []string{"en-US"}})
	list := &globalListCore{}
	h.app.agentKernel = agents.NewClient(list)
	keys := credentials.NewProviderKeyStore(filepath.Join(t.TempDir(), "keys.json"), &memoryCredentialBackend{}, credentials.ProviderKeyStorageFile)
	h.app.providerKeys = keys
	p := h.openCommit(dir)
	h.stageAll(p)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Contains(body, []byte("changed.txt")) || bytes.Contains(body, []byte("fixture-key")) {
			t.Error("missing staged evidence, or a credential appeared in the body")
		}
		key := "fixture-key"
		if strings.HasPrefix(r.URL.Path, "/cli/") {
			key = "cli-fixture-key"
		} else if !bytes.Contains(body, []byte("picked-model")) {
			t.Errorf("%s: the chosen model is missing", r.URL.Path)
		}
		if r.URL.Path == "/v1/messages" {
			if r.Header.Get("x-api-key") != key || r.Header.Get("anthropic-version") == "" || r.Header.Get("Authorization") != "" {
				t.Error("incorrect Anthropic headers")
			}
		} else if r.Header.Get("Authorization") != "Bearer "+key || r.Header.Get("x-api-key") != "" {
			t.Error("incorrect bearer authentication")
		}
		switch r.URL.Path {
		case "/v1/chat/completions":
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"feat: chat"}}]}`)
		case "/v1/responses":
			_, _ = io.WriteString(w, `{"output_text":"feat: responses"}`)
		case "/v1/messages":
			_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"feat: messages"}]}`)
		case "/cli/responses":
			_, _ = io.WriteString(w, `{"output_text":"feat: local"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	config := "model = 'cli-model'\nmodel_provider = 'test'\n[model_providers.test]\nbase_url = '" + server.URL + "/cli'\nrequires_openai_auth = true\n"
	for name, value := range map[string]string{"config.toml": config, "auth.json": `{"OPENAI_API_KEY":"cli-fixture-key"}`} {
		if err := os.WriteFile(filepath.Join(k.dir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	generate := func(want string) {
		t.Helper()
		h.clickNamed(h.app.text.AI.Commit.Generate)
		h.settleChain()
		if got := p.commit.message(); got != want {
			t.Fatalf("generated %q, want %q", got, want)
		}
		p.commit.setMessage("")
	}
	choose := func(id, model string) {
		t.Helper()
		value := h.app.settings.AIGeneration
		value.Provider, value.Model = settingswindow.GlobalProviderPrefix+id, model
		h.app.setAIGenerationSettings(value)
	}
	generate("feat: local")
	reads := k.reads.Load()

	ctx := context.Background()
	for _, tc := range []struct{ protocol, want string }{
		{agents.WireProtocolChatCompletions, "feat: chat"},
		{agents.WireProtocolResponses, "feat: responses"},
		{agents.WireProtocolAnthropicMessages, "feat: messages"},
	} {
		id := "relay-" + tc.protocol
		list.providers = append(list.providers, agents.GlobalProvider{
			ID: id, Name: "Relay", BaseURL: server.URL + "/v1", Protocol: tc.protocol,
			Accounts: []agents.GlobalAccount{{ID: "main"}}, ActiveAccount: "main",
			TrialModel: "trial-model", Models: []agents.GlobalModel{{ID: "trial-model"}, {ID: "picked-model"}},
		})
		if err := keys.Set(ctx, id, "main", "fixture-key"); err != nil {
			t.Fatal(err)
		}
		choose(id, "picked-model")
		generate(tc.want)
	}
	if calls.Load() != 4 || k.reads.Load() != reads {
		t.Fatalf("calls = %d, CLI reads %d -> %d: a global provider fell back to or read the AI CLI", calls.Load(), reads, k.reads.Load())
	}
	data, err := os.ReadFile(filepath.Join(h.store.Dir(), settingsFile))
	if err != nil || bytes.Contains(data, []byte("fixture-key")) || bytes.Contains(data, []byte(server.URL)) {
		t.Fatal("the settings copied the provider's key or address")
	}

	// A provider that cannot be used reports why and never falls back to the AI CLI.
	disabled := false
	list.providers[0].Enabled = &disabled
	choose(list.providers[0].ID, "")
	generate("")
	choose("gone", "")
	generate("")
	if calls.Load() != 4 || k.reads.Load() != reads {
		t.Fatal("an unavailable global provider sent a request or fell back to the AI CLI")
	}

	value := h.app.settings.AIGeneration
	value.Provider, value.Model = "", ""
	h.app.setAIGenerationSettings(value)
	generate("feat: local")
	if gitRun(t, dir, "diff", "--cached", "--name-only") != "changed.txt" || gitRun(t, dir, "log", "-1", "--format=%s") != "initial" {
		t.Fatal("generation modified Git state")
	}
}

type fakeKeys map[string]string

func (f fakeKeys) Get(_ context.Context, providerID, accountID string) (string, bool, error) {
	key, ok := f[providerID+"/"+accountID]
	return key, ok, nil
}

type fakeList []agents.GlobalProvider

func (f fakeList) ListGlobalProviders(context.Context) ([]agents.GlobalProvider, error) {
	return f, nil
}

func TestResolveGlobalProvider(t *testing.T) {
	ctx := context.Background()
	off := false
	list := fakeList{
		{ID: "chat", Name: "Chat", BaseURL: "https://chat.example/v1", Protocol: "chatCompletions", SkipTLSVerify: true,
			Accounts: []agents.GlobalAccount{{ID: "a"}, {ID: "b"}}, ActiveAccount: "b", TrialModel: "t",
			Models: []agents.GlobalModel{{ID: "m"}, {ID: "t"}}},
		// A Gemini provider with an Anthropic endpoint and a key scoped to it.
		{ID: "multi", BaseURL: "https://g.example", Protocol: "geminiGenerateContent",
			Endpoints: []agents.GlobalEndpoint{{Protocol: "anthropicMessages", BaseURL: "https://a.example"}},
			Accounts:  []agents.GlobalAccount{{ID: "g", Protocol: "geminiGenerateContent"}, {ID: "x", Protocol: "anthropicMessages"}},
			Models:    []agents.GlobalModel{{ID: "gemini", Protocol: "geminiGenerateContent"}, {ID: "claude", Protocol: "anthropicMessages"}}},
		{ID: "gemini", BaseURL: "https://g.example", Protocol: "geminiGenerateContent", Models: []agents.GlobalModel{{ID: "g"}}},
		{ID: "off", BaseURL: "https://o.example", Protocol: "responses", Enabled: &off, Models: []agents.GlobalModel{{ID: "o"}}},
		{ID: "nomodel", BaseURL: "https://n.example", Protocol: "responses", Accounts: []agents.GlobalAccount{{ID: "k"}}},
		{ID: "nokey", BaseURL: "https://k.example", Protocol: "responses", Models: []agents.GlobalModel{{ID: "k"}}},
	}
	keys := fakeKeys{"chat/b": "kb", "multi/x": "kx", "multi/g": "kg"}

	got, err := resolveGlobalProvider(ctx, list, keys, "chat", "")
	if err != nil || got.Model != "t" || got.APIKey != "kb" || got.Endpoint != "https://chat.example/v1" ||
		got.Authentication != "bearer" || !got.SkipTLSVerify || got.Protocol != "chatCompletions" {
		t.Fatalf("chat default = %+v, %v", got, err)
	}
	got, err = resolveGlobalProvider(ctx, list, keys, "multi", "")
	if err != nil || got.Model != "claude" || got.Protocol != "anthropicMessages" || got.Endpoint != "https://a.example" ||
		got.APIKey != "kx" || got.Authentication != "apiKey" {
		t.Fatalf("multi default = %+v, %v", got, err)
	}
	for _, tc := range []struct{ id, model, reason string }{
		{"gone", "", ai.UnavailableMissing},
		{"off", "", ai.UnavailableMissing},
		{"gemini", "", ai.UnavailableProtocol},
		{"multi", "gemini", ai.UnavailableProtocol},
		{"nomodel", "", ai.UnavailableModel},
		{"nokey", "", ai.UnavailableKey},
	} {
		_, err := resolveGlobalProvider(ctx, list, keys, tc.id, tc.model)
		var unavailable *ai.UnavailableError
		if !errors.As(err, &unavailable) || unavailable.Reason != tc.reason || !errors.Is(err, ai.ErrProviderUnavailable) {
			t.Errorf("%s/%s: err = %v, want %s", tc.id, tc.model, err, tc.reason)
		}
		if strings.Contains(err.Error(), "kx") || strings.Contains(err.Error(), "kb") {
			t.Errorf("%s: error carries a key", tc.id)
		}
	}

	offers, err := globalGenerationOffers(list)(ctx)
	if err != nil || len(offers) != len(list) {
		t.Fatalf("offers = %v, %v", offers, err)
	}
	usable := map[string]bool{}
	for _, o := range offers {
		usable[o.ID] = o.Usable
	}
	want := map[string]bool{"chat": true, "multi": true, "gemini": false, "off": false, "nomodel": false, "nokey": true}
	for id, w := range want {
		if usable[id] != w {
			t.Errorf("%s usable = %t, want %t", id, usable[id], w)
		}
	}
	if offers[1].DefaultModel != "claude" || len(offers[1].Models) != 1 {
		t.Errorf("multi offer = %+v, want only the Anthropic model", offers[1])
	}
}
