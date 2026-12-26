package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/ai"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

type fakeGlobalProviders struct {
	providers []agents.GlobalProvider
}

func (f fakeGlobalProviders) ListGlobalProviders(context.Context) ([]agents.GlobalProvider, error) {
	return f.providers, nil
}

type fakeProviderKeys struct {
	keys map[string]string
}

func (f fakeProviderKeys) Get(_ context.Context, providerID, accountID string) (string, bool, error) {
	key, ok := f.keys[providerID+"/"+accountID]
	return key, ok, nil
}

func TestResolveModuleProviderAndDraftCompletion(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"hello from provider"},"finish_reason":"stop"}]}`))
	}))
	defer server.Close()

	client := ai.NewClient(core.NewClient())
	lister := fakeGlobalProviders{providers: []agents.GlobalProvider{{
		ID:            "p1",
		Name:          "Local Mock",
		BaseURL:       server.URL,
		Protocol:      "chatCompletions",
		ActiveAccount: "default",
		Accounts:      []agents.GlobalAccount{{ID: "default", Label: "Default"}},
		Models:        []agents.GlobalModel{{ID: "gpt-test", Selected: true}},
	}}}
	keys := fakeProviderKeys{keys: map[string]string{"p1/default": "sk-test-key"}}

	provider, err := resolveModuleProvider(t.Context(), client, lister, keys, "", "", false)
	if err != nil {
		t.Fatalf("resolveModuleProvider: %v", err)
	}
	text, err := ai.DraftCompletion(t.Context(), client, provider, ai.CompletionOptions{ReasoningEffort: "default"}, "Be concise.", "Say hello.")
	if err != nil {
		t.Fatalf("DraftCompletion: %v", err)
	}
	if text != "hello from provider" {
		t.Fatalf("text = %q, want %q", text, "hello from provider")
	}
	if gotAuth != "Bearer sk-test-key" {
		t.Fatalf("Authorization = %q, want Bearer sk-test-key", gotAuth)
	}
}

func TestGenerateTextValidation(t *testing.T) {
	m := &module{aiClient: ai.NewClient(core.NewClient())}
	cases := []struct {
		name   string
		params string
	}{
		{"blank prompt", `{"prompt":"   "}`},
		{"oversized prompt", `{"prompt":"` + strings.Repeat("a", maxGeneratePromptBytes+1) + `"}`},
		{"oversized system", `{"prompt":"ok","system":"` + strings.Repeat("b", maxGenerateSystemBytes+1) + `"}`},
		{"invalid json", `{not-json`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := m.generateText(json.RawMessage(tc.params), nil)
			var pluginErr *lithe.PluginError
			if !errors.As(err, &pluginErr) || pluginErr.Code() != "ai.invalidRequest" {
				t.Fatalf("got err=%v, want PluginError ai.invalidRequest", err)
			}
		})
	}
}

func TestCommitEvidenceFromStaged(t *testing.T) {
	t.Run("rejects sensitive file", func(t *testing.T) {
		_, err := commitEvidenceFromStaged(&lithe.StagedChanges{
			Token: "tok",
			Repositories: []lithe.StagedRepository{{
				Root: "/repo",
				Files: []lithe.StagedFile{{
					Path:       ".env",
					ChangeKind: "added",
					Omitted:    "sensitive",
				}},
			}},
		})
		var pluginErr *lithe.PluginError
		if !errors.As(err, &pluginErr) || pluginErr.Code() != "commit.sensitiveFile" {
			t.Fatalf("got err=%v, want PluginError commit.sensitiveFile", err)
		}
	})

	t.Run("rejects binary-only staged changes", func(t *testing.T) {
		_, err := commitEvidenceFromStaged(&lithe.StagedChanges{
			Token: "tok",
			Repositories: []lithe.StagedRepository{{
				Root: "/repo",
				Files: []lithe.StagedFile{{
					Path:       "icon.png",
					ChangeKind: "added",
					Omitted:    "binary",
				}},
			}},
		})
		var pluginErr *lithe.PluginError
		if !errors.As(err, &pluginErr) || pluginErr.Code() != "commit.empty" {
			t.Fatalf("got err=%v, want PluginError commit.empty", err)
		}
	})

	t.Run("collects text diff and drafts commit message", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"feat(core): add greeting helper"},"finish_reason":"stop"}]}`))
		}))
		defer server.Close()

		staged := &lithe.StagedChanges{
			Token: strings.Repeat("a", 64),
			Repositories: []lithe.StagedRepository{{
				Root: "/repo",
				Files: []lithe.StagedFile{
					{Path: "icon.png", ChangeKind: "added", Omitted: "binary"},
					{Path: "hello.go", ChangeKind: "added", Diff: "+func Hello() string { return \"hi\" }", OriginalCharacters: 36},
				},
			}},
		}
		files, err := commitEvidenceFromStaged(staged)
		if err != nil {
			t.Fatalf("commitEvidenceFromStaged: %v", err)
		}
		if len(files) != 1 || files[0].Path != "hello.go" {
			t.Fatalf("unexpected evidence files: %+v", files)
		}
		client := ai.NewClient(core.NewClient())
		provider := ai.Provider{
			Source:         "global",
			Name:           "Mock",
			Endpoint:       server.URL,
			Model:          "gpt-test",
			Protocol:       "chatCompletions",
			Authentication: "bearer",
			APIKey:         "sk-test",
		}
		msg, err := ai.DraftCommitMessage(t.Context(), client, provider, ai.NewCommitOptions(commitLanguage("en-US"), false, ""), files)
		if err != nil {
			t.Fatalf("DraftCommitMessage: %v", err)
		}
		if msg != "feat(core): add greeting helper" {
			t.Fatalf("msg = %q, want %q", msg, "feat(core): add greeting helper")
		}
	})
}
