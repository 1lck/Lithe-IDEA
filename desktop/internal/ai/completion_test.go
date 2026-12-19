package ai

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestCompletionFixture plans and decodes one generated text with the fixture of the linked
// Core: every protocol the generation supports, the fixed output budget, the default system
// instruction of a blank one, and each refusal the contract's bounds name.
func TestCompletionFixture(t *testing.T) {
	var fixture struct {
		Provider PlanProvider      `json:"provider"`
		Options  CompletionOptions `json:"options"`
		System   string            `json:"system"`
		Prompt   string            `json:"prompt"`
		Expected struct {
			OutputTokens  int    `json:"outputTokens"`
			System        string `json:"system"`
			User          string `json:"user"`
			DefaultSystem string `json:"defaultSystem"`
		} `json:"expectedPrompt"`
		Responses []struct {
			Protocol     string          `json:"protocol"`
			Body         json.RawMessage `json:"body"`
			ExpectedText string          `json:"expectedText"`
		} `json:"responses"`
		PlanRejections []struct {
			Case        string             `json:"case"`
			Prompt      string             `json:"prompt"`
			PromptBytes int                `json:"promptBytes"`
			SystemBytes int                `json:"systemBytes"`
			Options     *CompletionOptions `json:"options"`
			Provider    *struct {
				APIProtocol string `json:"apiProtocol"`
				Endpoint    string `json:"endpoint"`
				Model       string `json:"model"`
			} `json:"provider"`
			Code string `json:"code"`
		} `json:"planRejections"`
		DecodeRejections []struct {
			Case     string          `json:"case"`
			Protocol string          `json:"protocol"`
			Body     json.RawMessage `json:"body"`
			Code     string          `json:"code"`
		} `json:"decodeRejections"`
	}
	readCoreFixtureJSON(t, "ai/completion-v1.json", &fixture)
	client, ctx := testClient(), testContext(t)
	request, err := client.PlanCompletion(ctx, fixture.Provider, fixture.Options, fixture.System, fixture.Prompt)
	if err != nil {
		t.Fatal(err)
	}
	body := string(request.Body)
	if !strings.HasPrefix(request.URL, fixture.Provider.Endpoint+"/") ||
		!strings.Contains(body, fixture.Expected.System) || !strings.Contains(body, fixture.Expected.User) ||
		!strings.Contains(body, "4096") || strings.Contains(body, "fixture-secret") {
		t.Fatalf("request = %s %s", request.URL, body)
	}
	// A blank system instruction becomes Core's fixed default, so every protocol carries one.
	blank, err := client.PlanCompletion(ctx, fixture.Provider, fixture.Options, "  \n ", fixture.Prompt)
	if err != nil || !strings.Contains(string(blank.Body), fixture.Expected.DefaultSystem) {
		t.Fatalf("blank system = %s %v", blank.Body, err)
	}
	for _, response := range fixture.Responses {
		text, err := client.DecodeCompletion(ctx, response.Protocol, response.Body)
		if err != nil || text != response.ExpectedText {
			t.Fatalf("%s decoded %q %v", response.Protocol, text, err)
		}
	}
	for _, rejection := range fixture.PlanRejections {
		provider, options, system, prompt := fixture.Provider, fixture.Options, fixture.System, fixture.Prompt
		if rejection.Options != nil {
			options = *rejection.Options
		}
		if rejection.Provider != nil {
			if rejection.Provider.APIProtocol != "" {
				provider.APIProtocol = rejection.Provider.APIProtocol
			}
			if rejection.Provider.Endpoint != "" {
				provider.Endpoint = rejection.Provider.Endpoint
			}
			if rejection.Provider.Model != "" {
				provider.Model = rejection.Provider.Model
			}
		}
		if rejection.Prompt != "" {
			prompt = rejection.Prompt
		}
		if rejection.PromptBytes > 0 {
			prompt = strings.Repeat("a", rejection.PromptBytes)
		}
		if rejection.SystemBytes > 0 {
			system = strings.Repeat("b", rejection.SystemBytes)
		}
		_, err := client.PlanCompletion(ctx, provider, options, system, prompt)
		requireAICode(t, err, rejection.Code)
	}
	for _, rejection := range fixture.DecodeRejections {
		_, err := client.DecodeCompletion(ctx, rejection.Protocol, rejection.Body)
		requireAICode(t, err, rejection.Code)
	}
}

// requireAICode fails the test unless err is a Core refusal that names want: Core reports its
// AI refusals as an invalid request whose message carries the AI code.
func requireAICode(t *testing.T, err error, want string) {
	t.Helper()
	var coreErr *core.Error
	if !errors.As(err, &coreErr) || !strings.Contains(coreErr.Message, want) {
		t.Fatalf("error = %v, want a Core error naming %s", err, want)
	}
}

// TestDraftCompletionSendsThePlannedRequestWithTheCredential runs one generation from the plan
// to the decoded answer: the provider's credential goes in the request's header, never in the
// body the host sends to Core, and the answer is the text Core decoded.
func TestDraftCompletionSendsThePlannedRequestWithTheCredential(t *testing.T) {
	var auth, body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		body = string(data)
		_, _ = io.WriteString(w, "{\"choices\":[{\"message\":{\"content\":\"```text\\n  The answer.  \\n```\"}}]}")
	}))
	defer server.Close()
	provider := Provider{
		Source: "codex", Name: "Fixture", Endpoint: server.URL, Model: "fixture-model",
		Protocol: "chatCompletions", Authentication: "bearer", APIKey: "fixture-secret",
	}
	text, err := DraftCompletion(testContext(t), testClient(), provider, CompletionOptions{ReasoningEffort: "default"}, "", "Explain the selection.")
	if err != nil || text != "The answer." {
		t.Fatalf("DraftCompletion = %q, %v", text, err)
	}
	if auth != "Bearer fixture-secret" || !strings.Contains(body, "Explain the selection.") || strings.Contains(body, "fixture-secret") {
		t.Fatalf("auth=%q body=%s", auth, body)
	}
}
