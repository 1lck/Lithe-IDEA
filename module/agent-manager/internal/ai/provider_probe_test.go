package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestProbeRequests(t *testing.T) {
	const chatMessage = `"messages":[{"role":"user","content":"Reply with OK."}]`
	for _, test := range []struct {
		// model is empty for a list, and token is the page of the list.
		protocol, address, model, token string
		url, body                       string
	}{
		{protocolChat, "https://e.test/v1/chat/completions", "", "", "https://e.test/v1/models", ""},
		{protocolResponses, "https://e.test/v1/responses/", "", "", "https://e.test/v1/models", ""},
		{protocolAnthropic, "https://e.test", "", "a +b", "https://e.test/v1/models?limit=1000&after_id=a+%2Bb", ""},
		{protocolGemini, "https://e.test/v1beta/models/old:generateContent", "", "t", "https://e.test/v1beta/models?pageSize=1000&pageToken=t", ""},
		{protocolResponses, "https://e.test/v1", "m", "", "https://e.test/v1/responses", `{"model":"m","input":"Reply with OK.","max_output_tokens":16,"store":false}`},
		{protocolChat, "https://e.test/v1", "m", "", "https://e.test/v1/chat/completions", `{"model":"m",` + chatMessage + `,"max_tokens":16}`},
		{protocolAnthropic, "https://e.test/v1/messages", "m", "", "https://e.test/v1/messages", `{"model":"m",` + chatMessage + `,"max_tokens":16}`},
		// A slash in a model ID must not name another resource.
		{protocolGemini, "https://e.test/v1beta", "../x", "", "https://e.test/v1beta/models/..%2Fx:generateContent",
			`{"contents":[{"role":"user","parts":[{"text":"Reply with OK."}]}],"generationConfig":{"maxOutputTokens":16}}`},
	} {
		base, err := probeBase(test.address)
		if err != nil {
			t.Fatal(err)
		}
		var got probe
		if test.model == "" {
			got, err = listProbe(test.protocol, base, test.token)
		} else {
			got, err = testProbe(test.protocol, base, test.model)
		}
		if err != nil || got.url != test.url {
			t.Errorf("%s %s = %s %v, want %s", test.protocol, test.address, got.url, err, test.url)
			continue
		}
		if test.body != "" {
			requireJSON(t, got.body, test.body)
		}
	}
	base, err := probeBase("https://e.test/v1")
	if err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"", "a b", "a\nb", strings.Repeat("m", maxModelText+1)} {
		if _, err := testProbe(protocolChat, base, model); !errors.Is(err, refusedModel) {
			t.Errorf("model %q = %v", model, err)
		}
	}
	if _, err := listProbe("other", base, ""); !errors.Is(err, refusedProbeProtocol) {
		t.Errorf("unknown protocol = %v", err)
	}
}

func TestListedModels(t *testing.T) {
	for _, test := range []struct {
		name, protocol, answer string
		want                   []ProbedProviderModel
		next                   string
		refused                bool
	}{
		{name: "OpenAI", protocol: protocolChat,
			answer: `{"data":[{"id":"a","context_length":128000},{"id":"b","name":"Model B"},{"id":"a"},{"id":"bad id"},{"id":""},5]}`,
			want:   []ProbedProviderModel{{ID: "a", ContextWindow: 128000}, {ID: "b", Name: "Model B"}}},
		{name: "Anthropic page", protocol: protocolAnthropic,
			answer: `{"data":[{"id":"a"},{"id":"b","display_name":"B","type":"model"}],"has_more":true,"last_id":"b"}`,
			want:   []ProbedProviderModel{{ID: "b", Name: "B"}}, next: "b"},
		{name: "Anthropic without models", protocol: protocolAnthropic, answer: `{"data":[],"has_more":false}`},
		{name: "an OpenAI list is not Anthropic's", protocol: protocolAnthropic, answer: `{"object":"list","data":[{"id":"a"}]}`, refused: true},
		{name: "Anthropic entries without a type", protocol: protocolAnthropic, answer: `{"data":[{"id":"a"}],"has_more":false}`, refused: true},
		{name: "Gemini", protocol: protocolGemini,
			answer: `{"models":[{"name":"models/a","displayName":"A","inputTokenLimit":1048576,"supportedGenerationMethods":["generateContent"]},{"name":"models/embedder","supportedGenerationMethods":["embedContent"]}],"nextPageToken":"t"}`,
			want:   []ProbedProviderModel{{ID: "a", Name: "A", ContextWindow: 1048576}}, next: "t"},
		{name: "implausible window", protocol: protocolResponses, answer: `{"data":[{"id":"a","context_window":-1,"context_length":1.5}]}`,
			want: []ProbedProviderModel{{ID: "a"}}},
		{name: "no list", protocol: protocolChat, answer: `{"models":[]}`, refused: true},
	} {
		var body any
		if err := json.Unmarshal([]byte(test.answer), &body); err != nil {
			t.Fatal(err)
		}
		got, next, ok := listedModels(test.protocol, body)
		if ok == test.refused || !slices.Equal(got, test.want) || next != test.next {
			t.Errorf("%s = %+v %q %v", test.name, got, next, ok)
		}
	}
}

// The outcome of an answer: its category and the server's own code, never the server's text.
func TestProbeOutcomes(t *testing.T) {
	var status int
	var answer string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	defer server.Close()
	for _, test := range []struct {
		status         int
		answer         string
		category, code string
	}{
		{200, `{"choices":[]}`, "ok", ""},
		{200, `{"output":[]}`, "invalidResponse", ""},
		{200, `<html></html>`, "invalidResponse", ""},
		{200, `"` + strings.Repeat("x", testAnswerLimit) + `"`, "responseTooLarge", ""},
		{302, "", "redirected", ""},
		{400, `{"error":{"code":400,"message":"key sk-SECRET","status":"INVALID_ARGUMENT"}}`, "requestRejected", "INVALID_ARGUMENT"},
		{401, `{"error":{"type":"invalid_request_error","code":"invalid_api_key"}}`, "unauthorized", "invalid_api_key"},
		{403, `{"error":{"code":"the key sk-SECRET is wrong"}}`, "unauthorized", ""},
		{404, "", "notFound", ""},
		{429, `[]`, "rateLimited", ""},
		{503, `{"error":"busy"}`, "serverError", ""},
	} {
		status, answer = test.status, test.answer
		got, err := TestProviderModel(testContext(t), protocolChat, server.URL, "m", "k", false)
		if err != nil || got.Category != test.category || got.Code != test.code || got.Status != test.status {
			t.Errorf("%d %.60s = %+v %v, want %s %q", test.status, test.answer, got, err, test.category, test.code)
		}
	}
	if got, err := TestProviderModel(testContext(t), protocolChat, server.URL, "m", " ", false); err != nil || got.Category != "noKey" {
		t.Errorf("without a key = %+v %v", got, err)
	}
	cancelled, cancel := context.WithCancel(testContext(t))
	cancel()
	if _, err := TestProviderModel(cancelled, protocolChat, server.URL, "m", "k", false); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled = %v", err)
	}
}

func TestFetchProviderModelsJoinsThePages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != "/v1/models" || r.Header.Get("x-api-key") != "k" || r.Header.Get("anthropic-version") == "":
			w.WriteHeader(http.StatusBadRequest)
		case r.URL.Query().Get("after_id") == "":
			fmt.Fprint(w, `{"data":[{"type":"model","id":"a"}],"has_more":true,"last_id":"a"}`)
		default:
			fmt.Fprint(w, `{"data":[{"type":"model","id":"a"},{"type":"model","id":"b"}],"has_more":false}`)
		}
	}))
	defer server.Close()
	got, err := FetchProviderModels(testContext(t), protocolAnthropic, server.URL, "k", false)
	if err != nil || got.Result.Category != "ok" || !slices.Equal(got.Models, []ProbedProviderModel{{ID: "a"}, {ID: "b"}}) {
		t.Fatalf("models = %+v %v", got, err)
	}
}

func TestDetectProtocols(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/responses":
			fmt.Fprint(w, `{"output":[]}`)
		case "GET /v1/models":
			fmt.Fprint(w, `{"data":[{"id":"m"}]}`)
		case "POST /gemini/models/m:generateContent":
			if r.Header.Get("x-goog-api-key") == "gemini-key" {
				fmt.Fprint(w, `{"candidates":[]}`)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	keys := map[string]string{protocolResponses: "k", protocolChat: "k", protocolGemini: "gemini-key"}
	detect := func(model string) []string {
		t.Helper()
		rows, err := DetectProtocols(testContext(t), server.URL+"/v1",
			[]DetectEndpoint{{Protocol: protocolGemini, BaseURL: server.URL + "/gemini/"}}, model,
			func(protocol string) string { return keys[protocol] }, false)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, row := range rows {
			outcome := row.Result.Category
			if row.NeedsModel {
				outcome = "needsModel"
			}
			out = append(out, strings.TrimPrefix(row.BaseURL, server.URL)+" "+row.Protocol+" "+outcome)
		}
		return out
	}
	want := []string{"/v1 responses ok", "/v1 chatCompletions notFound", "/v1 anthropicMessages noKey", "/gemini geminiGenerateContent ok"}
	if got := detect("m"); !slices.Equal(got, want) {
		t.Errorf("with a model = %q", got)
	}
	want = []string{"/v1 responses needsModel", "/v1 chatCompletions ok", "/v1 anthropicMessages noKey", "/gemini geminiGenerateContent notFound"}
	if got := detect(" "); !slices.Equal(got, want) {
		t.Errorf("without a model = %q", got)
	}
}

func TestProviderCertificateAndIcon(t *testing.T) {
	const png = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apple-touch-icon.png":
			// An SVG is not accepted, so the next address is tried.
			fmt.Fprint(w, "<svg></svg>")
		case "/favicon.ico":
			fmt.Fprint(w, png)
		default:
			fmt.Fprint(w, `{"output":[]}`)
		}
	}))
	defer server.Close()
	for skip, want := range map[bool]string{false: "tlsFailed", true: "ok"} {
		got, err := TestProviderModel(testContext(t), protocolResponses, server.URL+"/v1", "m", "k", skip)
		if err != nil || got.Category != want {
			t.Errorf("skip=%v: %+v %v, want %s", skip, got, err, want)
		}
	}
	if icon, err := FetchProviderIcon(testContext(t), server.URL+"/v1", true); err != nil || string(icon) != png {
		t.Errorf("icon = %q %v", icon, err)
	}
	if _, err := FetchProviderIcon(testContext(t), server.URL+"/v1", false); !errors.Is(err, ErrNoIconFound) {
		t.Errorf("icon without the certificate = %v", err)
	}
}

func TestProbeServedModelJSONAndSSEFallback(t *testing.T) {
	t.Run("json response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"id":"resp_1","model":"gpt-6.3-astra","output":[]}`)
		}))
		defer server.Close()
		got, err := ProbeServedModel(testContext(t), protocolResponses, server.URL+"/v1", "group/astra", "k", false)
		if err != nil || got.Category != "ok" || got.ServedModel != "gpt-6.3-astra" {
			t.Fatalf("got = %+v, err = %v", got, err)
		}
	})

	t.Run("stream required fallback reads first SSE model event", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["stream"] != true {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error":{"code":"stream_required"}}`)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"r1\",\"model\":\"GPT-6.3 Astra\"}}\n\n")
		}))
		defer server.Close()
		got, err := ProbeServedModel(testContext(t), protocolResponses, server.URL+"/v1", "group/astra", "k", false)
		if err != nil || got.Category != "ok" || got.ServedModel != "GPT-6.3 Astra" {
			t.Fatalf("got = %+v, err = %v", got, err)
		}
	})

	t.Run("listed models preserve canonical_slug", func(t *testing.T) {
		var body any
		if err := json.Unmarshal([]byte(`{"data":[{"id":"group/astra","name":"GPT-6.3 Astra","canonical_slug":"openai/gpt-6.3-astra"}]}`), &body); err != nil {
			t.Fatal(err)
		}
		got, _, ok := listedModels(protocolChat, body)
		if !ok || len(got) != 1 || got[0].CanonicalID != "openai/gpt-6.3-astra" || got[0].Name != "GPT-6.3 Astra" {
			t.Fatalf("listedModels = %+v %v", got, ok)
		}
	})
}

func TestIconCandidates(t *testing.T) {
	for address, hosts := range map[string][]string{
		"https://api.example.com/v1":   {"https://example.com", "https://api.example.com"},
		"https://api.example.co.uk":    {"https://example.co.uk", "https://api.example.co.uk"},
		"https://example.com:8443/v1":  {"https://example.com:8443"},
		"http://192.168.1.10:11434/v1": {"http://192.168.1.10:11434"},
		"http://localhost:11434":       {"http://localhost:11434"},
	} {
		var want []string
		for _, host := range hosts {
			want = append(want, host+"/apple-touch-icon.png", host+"/favicon.ico")
		}
		if got, err := iconCandidates(address); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s = %q %v", address, got, err)
		}
	}
}
