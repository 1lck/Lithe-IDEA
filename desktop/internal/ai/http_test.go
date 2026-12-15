package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHeadersFollowTheProviderAuthentication(t *testing.T) {
	h := headers("anthropicMessages", "apiKey", "secret")
	if h["x-api-key"] != "secret" || h["anthropic-version"] == "" || h["Authorization"] != "" {
		t.Fatalf("headers = %v", h)
	}
	h = headers("responses", "bearer", "secret")
	if h["Authorization"] != "Bearer secret" {
		t.Fatalf("headers = %v", h)
	}
}

func TestPostBoundsTheAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big":
			_, _ = io.WriteString(w, strings.Repeat("x", responseLimit+1))
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/error":
			http.Error(w, "echoed secret body", http.StatusUnauthorized)
		default:
			if r.Header.Get("Authorization") != "Bearer k" {
				http.Error(w, "no", http.StatusForbidden)
				return
			}
			_, _ = io.WriteString(w, `{"ok":true}`)
		}
	}))
	defer server.Close()
	ctx := testContext(t)
	auth := map[string]string{"Authorization": "Bearer k"}
	if data, err := post(ctx, Provider{}, server.URL+"/ok", auth, []byte(`{}`)); err != nil || string(data) != `{"ok":true}` {
		t.Fatalf("ok = %q %v", data, err)
	}
	if _, err := post(ctx, Provider{}, server.URL+"/big", auth, nil); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("big = %v", err)
	}
	var status *HTTPError
	if _, err := post(ctx, Provider{}, server.URL+"/redirect", auth, nil); !errors.As(err, &status) || status.Status != http.StatusFound {
		t.Fatalf("redirect was followed or hidden: %v", err)
	}
	if _, err := post(ctx, Provider{}, server.URL+"/error", auth, nil); !errors.As(err, &status) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error = %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := post(cancelled, Provider{}, server.URL+"/ok", auth, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled = %v", err)
	}
}

// The plan Core makes for a staged diff is sent to the provider with the credential attached
// by this package only, and the answer decodes to the message.
func TestCommitRoundTripThroughCore(t *testing.T) {
	var gotAuth, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"feat: add thing"}}]}`)
	}))
	defer server.Close()
	client := testClient()
	ctx := testContext(t)
	n := len("+x")
	plan, err := client.PlanCommit(ctx, PlanProvider{
		ID: "codex", Name: "t", Endpoint: server.URL, Model: "m", APIProtocol: "chatCompletions",
		Authentication: "bearer", Source: "codex", RequiresAPIKey: true, AllowsInsecureHTTP: true,
	}, NewCommitOptions("english", false, ""), []EvidenceFile{{Path: "a.go", ChangeKind: "added", Diff: "+x", OriginalCharacters: &n}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plan.Body), "Bearer") {
		t.Fatal("the plan carries a credential")
	}
	answer, err := post(ctx, Provider{}, plan.URL, headers("chatCompletions", "bearer", "k"), plan.Body)
	if err != nil {
		t.Fatal(err)
	}
	message, err := client.DecodeCommitMessage(ctx, "chatCompletions", json.RawMessage(answer), false)
	if err != nil || message != "feat: add thing" || gotAuth != "Bearer k" || !strings.Contains(gotBody, "a.go") {
		t.Fatalf("message=%q err=%v auth=%q", message, err, gotAuth)
	}
}

// A provider configured with an http:// endpoint in the user's own Codex or Claude files
// must work through discovery, planning, and HTTP delivery for commit messages, pull request
// descriptions, and inline edits, while non-HTTP schemes remain rejected by Core.
func TestDiscoveredHTTPProviderWorksForGeneration(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("Authorization") != "Bearer fixture-http-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/v1/responses" {
			http.Error(w, "unexpected path: "+r.URL.Path, http.StatusNotFound)
			return
		}
		switch requests {
		case 1:
			_, _ = io.WriteString(w, `{"output_text":"feat: allow http provider"}`)
		case 2:
			_, _ = io.WriteString(w, `{"output_text":"{\"title\":\"Allow HTTP provider\",\"description\":\"Summary\"}"}`)
		default:
			_, _ = io.WriteString(w, `{"output_text":"x := 2"}`)
		}
	}))
	defer server.Close()

	home := t.TempDir()
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexDir, 0o700); err != nil {
		t.Fatal(err)
	}
	codexConfig := "model = 'fixture-model'\nmodel_provider = 'local'\n[model_providers.local]\nbase_url = '" + server.URL + "/v1'\nrequires_openai_auth = true\n"
	if err := os.WriteFile(filepath.Join(codexDir, "config.toml"), []byte(codexConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexDir, "auth.json"), []byte(`{"OPENAI_API_KEY":"fixture-http-secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	client := testClient()
	ctx := testContext(t)
	providers := discoverProviders(ctx, client, home, map[string]string{})
	provider, ok := Pick(providers, Sources())
	if !ok {
		t.Fatal("expected discovered http provider to be usable")
	}

	n := len("+x")
	plan, err := client.PlanCommit(ctx, provider.plan(), NewCommitOptions("english", false, ""), []EvidenceFile{
		{Path: "a.go", ChangeKind: "added", Diff: "+x", OriginalCharacters: &n},
	})
	if err != nil {
		t.Fatalf("PlanCommit with discovered http provider failed: %v", err)
	}
	answer, err := post(ctx, Provider{}, plan.URL, headers(provider.Protocol, provider.Authentication, provider.APIKey), plan.Body)
	if err != nil {
		t.Fatalf("post commit request failed: %v", err)
	}
	message, err := client.DecodeCommitMessage(ctx, provider.Protocol, json.RawMessage(answer), false)
	if err != nil || message != "feat: allow http provider" {
		t.Fatalf("DecodeCommitMessage = %q, %v", message, err)
	}

	title, description, err := DraftPullRequest(ctx, client, provider, PullRequestOptionsFor(NewCommitOptions("english", false, "")), PullRequestComparison{
		Repository:     "owner/repo",
		Base:           "main",
		Head:           "feat/http",
		CommitMessages: []string{"feat: allow http provider"},
		Files:          []PullRequestFile{{Path: "a.go", ChangeKind: "added", Diff: "+x"}},
	})
	if err != nil || title != "Allow HTTP provider" || description != "Summary" {
		t.Fatalf("DraftPullRequest = %q, %q, %v", title, description, err)
	}

	inlinePlan, err := client.PlanInlineEdit(ctx, provider.inlineEdit(), InlineEditModel{ID: provider.Model, Listing: "unlisted"}, InlineEdit{
		SelectedText: "x := 1",
		Instruction:  "set x to 2",
		FilePath:     "a.go",
		LanguageID:   "go",
	})
	if err != nil {
		t.Fatalf("PlanInlineEdit with discovered http provider failed: %v", err)
	}
	inlineHeaders := map[string]string{"Content-Type": "application/json", "Authorization": "Bearer " + provider.APIKey}
	inlineAnswer, err := post(ctx, Provider{}, inlinePlan.URL, inlineHeaders, inlinePlan.Body)
	if err != nil {
		t.Fatalf("post inline edit request failed: %v", err)
	}
	edited, err := client.DecodeInlineEdit(ctx, provider.Protocol, json.RawMessage(inlineAnswer))
	if err != nil || edited != "x := 2" {
		t.Fatalf("DecodeInlineEdit = %q, %v", edited, err)
	}

	// Non-HTTP schemes must still be rejected by Core.
	ftpProvider := provider
	ftpProvider.Endpoint = "ftp://example.test/v1"
	if _, err := client.PlanCommit(ctx, ftpProvider.plan(), NewCommitOptions("english", false, ""), []EvidenceFile{
		{Path: "a.go", ChangeKind: "added", Diff: "+x", OriginalCharacters: &n},
	}); err == nil {
		t.Fatal("expected non-HTTP scheme to be rejected by Core for commit")
	}
	if _, err := client.PlanInlineEdit(ctx, ftpProvider.inlineEdit(), InlineEditModel{ID: ftpProvider.Model, Listing: "unlisted"}, InlineEdit{
		SelectedText: "x := 1",
		Instruction:  "set x to 2",
		FilePath:     "a.go",
		LanguageID:   "go",
	}); err == nil {
		t.Fatal("expected non-HTTP scheme to be rejected by Core for inline edit")
	}
}
