package ai

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var testProvider = Provider{
	Source: "codex", Name: "Fixture", Endpoint: "https://api.example.com/v1", Model: "fixture-model",
	Protocol: protocolChat, Authentication: "bearer", APIKey: "fixture-secret",
}

// answering is testProvider at a server that gives answer to a request with its key, and the
// body of the last such request.
func answering(t *testing.T, answer string) (Provider, func() string) {
	t.Helper()
	bodies := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer fixture-secret" || r.URL.Path != "/v1/chat/completions" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		bodies <- string(data)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(server.Close)
	provider := testProvider
	provider.Endpoint = server.URL + "/v1"
	return provider, func() string {
		select {
		case body := <-bodies:
			return body
		default:
			t.Fatal("the provider got no request")
			return ""
		}
	}
}

func TestPlanCompletion(t *testing.T) {
	request, err := PlanCompletion(testProvider, "default", "  \n ", " Summarize. ")
	if err != nil {
		t.Fatal(err)
	}
	if request.URL != "https://api.example.com/v1/chat/completions" {
		t.Fatalf("URL = %s", request.URL)
	}
	// A blank instruction becomes the default one; the prompt is sent as it is.
	requireJSON(t, request.Body, `{"model":"fixture-model","max_completion_tokens":4096,"messages":[
		{"role":"system","content":"You answer the user's request directly. Return only the requested text, without commentary, labels or Markdown fences."},
		{"role":"user","content":" Summarize. "}]}`)
	for _, effort := range efforts {
		if _, err := PlanCompletion(testProvider, effort, "", "p"); err != nil {
			t.Errorf("effort %s: %v", effort, err)
		}
	}
}

func TestPlanCompletionRefusals(t *testing.T) {
	with := func(change func(*Provider)) Provider {
		provider := testProvider
		change(&provider)
		return provider
	}
	for _, test := range []struct {
		name                   string
		provider               Provider
		effort, system, prompt string
		want                   Refusal
	}{
		{"blank prompt", testProvider, "default", "", " \n ", refusedEmptyPrompt},
		{"long prompt", testProvider, "default", "", strings.Repeat("a", promptLimit+1), refusedLongPrompt},
		{"long system", testProvider, "default", strings.Repeat("a", systemLimit+1), "p", refusedLongSystem},
		{"unknown effort", testProvider, "extreme", "", "p", refusedOptions},
		{"protocol", with(func(p *Provider) { p.Protocol = protocolGemini }), "default", "", "p", refusedProvider},
		{"blank model", with(func(p *Provider) { p.Model = " " }), "default", "", "p", refusedProvider},
		{"authentication", with(func(p *Provider) { p.Authentication = "basic" }), "default", "", "p", refusedProvider},
		{"endpoint", with(func(p *Provider) { p.Endpoint = "ftp://example.com" }), "default", "", "p", refusedEndpoint},
	} {
		if _, err := PlanCompletion(test.provider, test.effort, test.system, test.prompt); !errors.Is(err, test.want) {
			t.Errorf("%s = %v, want %v", test.name, err, test.want)
		}
	}
	if _, err := PlanCompletion(testProvider, "default", strings.Repeat("a", systemLimit), strings.Repeat("a", promptLimit)); err != nil {
		t.Errorf("a prompt at the limit = %v", err)
	}
}

func TestDraftCompletion(t *testing.T) {
	provider, sent := answering(t, "{\"choices\":[{\"message\":{\"content\":\"```text\\n  The answer.  \\n```\"}}]}")
	answer, err := DraftCompletion(testContext(t), provider, "default", "", "Explain the selection.")
	if err != nil || answer != "The answer." {
		t.Fatalf("DraftCompletion = %q, %v", answer, err)
	}
	if body := sent(); !strings.Contains(body, "Explain the selection.") || strings.Contains(body, "fixture-secret") {
		t.Fatalf("body = %s", body)
	}
	empty, _ := answering(t, "{\"choices\":[{\"message\":{\"content\":\"```text\\n   \\n```\"}}]}")
	if _, err := DraftCompletion(testContext(t), empty, "default", "", "p"); !errors.Is(err, refusedEmptyAnswer) {
		t.Fatalf("blank answer = %v", err)
	}
}
