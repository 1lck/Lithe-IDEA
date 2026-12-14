package workbench

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
)

// Redirect discovery to test files only. Use the real parser, Git evidence,
// planner, HTTP client and decoder for both the local and custom routes.
type commitFixtureKernel struct {
	*ai.Client
	dir   string
	reads atomic.Int32
}

func (k *commitFixtureKernel) ConfigurationSources(_ context.Context, source, _ string, _ map[string]string) ([]ai.ConfigurationFile, error) {
	k.reads.Add(1)
	if source != "codex" {
		return nil, nil
	}
	return []ai.ConfigurationFile{{File: "config", Path: filepath.Join(k.dir, "config.toml")}, {File: "auth", Path: filepath.Join(k.dir, "auth.json")}}, nil
}

func (k *commitFixtureKernel) ParseConfiguration(ctx context.Context, req ai.ConfigurationParseRequest) (*ai.Configuration, error) {
	req.Environment = nil
	return k.Client.ParseConfiguration(ctx, req)
}

func TestCommitAPIThroughGenerateButton(t *testing.T) {
	dir := newTestRepository(t)
	client := core.NewClient()
	k := &commitFixtureKernel{Client: ai.NewClient(client), dir: t.TempDir()}
	h := newHarnessWithOptions(t, Options{Kernel: &gitKernel{Client: client}, AIKernel: k, Store: newTestDarkStore(t), Languages: []string{"en-US"}})
	secrets := &memoryCredentialBackend{}
	h.app.commitCredentials = credentials.New(secrets, nil)
	p := h.openCommit(dir)
	h.stageAll(p)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Contains(body, []byte("changed.txt")) || !bytes.Contains(body, []byte("fixture-model")) || bytes.Contains(body, []byte("fixture-key")) {
			t.Error("missing staged evidence or model, or a credential appeared in the body")
		}
		key := "fixture-key"
		if strings.HasPrefix(r.URL.Path, "/cli/") {
			key = "cli-fixture-key"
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
	config := "model = 'fixture-model'\nmodel_provider = 'test'\n[model_providers.test]\nbase_url = '" + server.URL + "/cli'\nrequires_openai_auth = true\n"
	for name, value := range map[string]string{"config.toml": config, "auth.json": `{"OPENAI_API_KEY":"cli-fixture-key"}`} {
		if err := os.WriteFile(filepath.Join(k.dir, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	opts := h.app.settingsWindowOptions()
	save := func(next ai.CommitAPI, key string, want error) {
		t.Helper()
		done := false
		var got error
		opts.SaveCommitAPI(opts.CommitAPI(), next, key, func(err error) { done, got = true, err })
		h.settleChain()
		if !done || !errors.Is(got, want) {
			t.Fatalf("save completed=%t error=%v, want %v", done, got, want)
		}
		data, err := os.ReadFile(filepath.Join(h.store.Dir(), settingsFile))
		if err != nil || bytes.Contains(data, []byte("fixture-key")) {
			t.Fatal("could not read clean settings")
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
	generate("feat: local")
	reads := k.reads.Load()
	api := ai.CommitAPI{Endpoint: server.URL + "/v1", Model: "fixture-model"}
	for _, tc := range []struct{ protocol, want string }{{"chatCompletions", "feat: chat"}, {"responses", "feat: responses"}, {"anthropicMessages", "feat: messages"}} {
		api.Protocol = tc.protocol
		save(api, "fixture-key", nil)
		generate(tc.want)
	}
	secrets.setErr = errors.New("backend failure")
	bad := api
	bad.Endpoint = server.URL + "/other"
	save(bad, "fixture-key", ai.ErrCommitKey)
	if opts.CommitAPI() != api {
		t.Fatal("failed save changed the active API")
	}
	h.app.settings.CommitAPI = bad
	generate("")
	h.app.settings.CommitAPI = api
	if calls.Load() != 4 || k.reads.Load() != reads {
		t.Fatal("custom generation redirected the key or read CLI providers")
	}
	save(ai.CommitAPI{}, "", nil)
	if len(secrets.items) != 0 {
		t.Fatal("key remains after removal")
	}
	generate("feat: local")
	if gitRun(t, dir, "diff", "--cached", "--name-only") != "changed.txt" || gitRun(t, dir, "log", "-1", "--format=%s") != "initial" {
		t.Fatal("generation modified Git state")
	}
}
