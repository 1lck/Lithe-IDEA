package ai

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProviderProbeFetchModelsAndDetect(t *testing.T) {
	ctx := testContext(t)
	client := testClient()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models" && r.Header.Get("x-api-key") == "ant-key":
			if r.URL.Query().Get("after_id") == "" {
				fmt.Fprint(w, `{"data":[{"type":"model","id":"claude-sonnet-4-5","display_name":"Claude Sonnet 4.5"}],"has_more":true,"last_id":"claude-sonnet-4-5"}`)
			} else {
				fmt.Fprint(w, `{"data":[{"type":"model","id":"claude-opus-4-1","display_name":"Claude Opus 4.1"}],"has_more":false}`)
			}
		case r.Method == http.MethodPost && r.URL.Path == "/v1/responses":
			if r.Header.Get("Authorization") != "Bearer resp-key" {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"error":{"code":"invalid_api_key","message":"bad key resp-key"}}`)
				return
			}
			fmt.Fprint(w, `{"output":[{"type":"message","content":[{"type":"output_text","text":"OK"}]}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":{"code":"not_found"}}`)
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/models/"):
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"error":{"status":"PERMISSION_DENIED"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Paginated Anthropic model fetch joins both pages. Core reads Anthropic's list only
	// when its entries carry Anthropic's "type":"model", as the real API answers.
	listed, err := FetchProviderModels(ctx, client, "anthropicMessages", srv.URL, "ant-key", false)
	if err != nil {
		t.Fatal(err)
	}
	if listed.Result.Category != "ok" || len(listed.Models) != 2 {
		t.Fatalf("listed = %+v", listed)
	}

	// Single model test succeeds for Responses.
	outcome, err := TestProviderModel(ctx, client, "responses", srv.URL+"/v1", "gpt-5", "resp-key", false)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Category != "ok" {
		t.Fatalf("outcome = %+v", outcome)
	}

	// Protocol detection reports ok for Responses, noKey for Anthropic (no key provided),
	// notFound for ChatCompletions and unauthorized for Gemini.
	rows, err := DetectProtocols(ctx, client, srv.URL+"/v1", nil, "gpt-5", func(protocol string) string {
		switch protocol {
		case "responses":
			return "resp-key"
		case "chatCompletions", "geminiGenerateContent":
			return "other-key"
		default:
			return ""
		}
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("len(rows) = %d, want 4", len(rows))
	}
	byProto := map[string]ProtocolDetectionRow{}
	for _, row := range rows {
		byProto[row.Protocol] = row
	}
	if byProto["responses"].Result.Category != "ok" {
		t.Fatalf("responses = %+v", byProto["responses"])
	}
	if byProto["anthropicMessages"].Result.Category != "noKey" {
		t.Fatalf("anthropic = %+v", byProto["anthropicMessages"])
	}
	if byProto["chatCompletions"].Result.Category != "notFound" {
		t.Fatalf("chat = %+v", byProto["chatCompletions"])
	}
	if byProto["geminiGenerateContent"].Result.Category != "unauthorized" {
		t.Fatalf("gemini = %+v", byProto["geminiGenerateContent"])
	}

	// Families grouping delegates to Core.
	families, err := client.ProviderModelFamilies(ctx, []string{"gpt-4.1", "gpt-5", "claude-sonnet-4-20250514", "claude-sonnet-4-5-20250929"})
	if err != nil {
		t.Fatal(err)
	}
	if len(families) != 2 || families[0].Models[0] != "gpt-5" || families[1].Models[0] != "claude-sonnet-4-5-20250929" {
		t.Fatalf("families = %+v", families)
	}
}

func TestProviderProbeTLSAndIconFetch(t *testing.T) {
	ctx := testContext(t)
	client := testClient()

	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apple-touch-icon.png":
			// SVG must be rejected and skipped in favor of favicon.ico.
			w.Write([]byte("<svg></svg>"))
		case "/favicon.ico":
			w.Write(pngBytes)
		case "/v1/responses":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"output":[]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer tlsSrv.Close()

	// Self-signed cert fails TLS when skipTLSVerify is false, succeeds when true.
	strict, err := TestProviderModel(ctx, client, "responses", tlsSrv.URL+"/v1", "gpt-5", "k", false)
	if err != nil {
		t.Fatal(err)
	}
	if strict.Category != "tlsFailed" {
		t.Fatalf("strict TLS category = %q, want tlsFailed", strict.Category)
	}
	relaxed, err := TestProviderModel(ctx, client, "responses", tlsSrv.URL+"/v1", "gpt-5", "k", true)
	if err != nil {
		t.Fatal(err)
	}
	if relaxed.Category != "ok" {
		t.Fatalf("relaxed TLS category = %q, want ok", relaxed.Category)
	}

	// Icon fetch skips SVG on /apple-touch-icon.png and returns PNG from /favicon.ico.
	icon, err := FetchProviderIcon(ctx, client, tlsSrv.URL+"/v1", true)
	if err != nil {
		t.Fatal(err)
	}
	if string(icon) != string(pngBytes) {
		t.Fatalf("icon bytes mismatch: %x", icon)
	}
}
