package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/library"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

const fixtureKey = "sk-generation-fixture"

// Drive the real SDK dispatcher. In particular, caller and context must come from
// the relay envelope, not from fields the caller can put in params.
type generationRelay struct {
	t                 *testing.T
	conn              net.Conn
	reader            *bufio.Reader
	id                int
	caller, workspace string
	generation        int
}

func testGenerationRelay(t *testing.T, protocol, endpoint string) *generationRelay {
	t.Helper()
	state := t.TempDir()
	backend := lithe.NewBackend("generation-test")
	m, err := newModule(backend, nil, state)
	if err != nil {
		t.Fatal(err)
	}
	m.home = t.TempDir()
	ctx := core.WithOrigin(t.Context(), core.Origin{Operation: "generation-test", Trigger: "test.aiProviders"})
	// Seed the state directory with a library of its own, as on a cold start without a window.
	setup := agents.NewClient(library.New(nil, adapter.New(nil), m.failed))
	if err := setup.ConfigureLibrary(ctx, agents.LibraryConfig{Directory: filepath.Join(state, "agent-library"), UserHome: m.home}); err != nil {
		t.Fatal(err)
	}
	_, err = setup.SaveGlobalProvider(ctx, agents.GlobalProvider{
		ID: "mock", Name: "Mock", BaseURL: endpoint, Protocol: protocol,
		ActiveAccount: "default", Accounts: []agents.GlobalAccount{{ID: "default", Label: "Default", Protocol: protocol}},
		Models: []agents.GlobalModel{{ID: "example", Selected: true}},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.providerKeys.Set(ctx, "mock", "default", fixtureKey); err != nil {
		t.Fatal(err)
	}
	if err := m.registerGeneration(); err != nil {
		t.Fatal(err)
	}
	host, plugin := net.Pipe()
	if err := host.SetDeadline(time.Now().Add(8 * time.Second)); err != nil {
		t.Fatal(err)
	}
	exit := make(chan int, 1)
	go func() { defer plugin.Close(); exit <- backend.Serve(plugin, plugin) }()
	t.Cleanup(func() {
		host.Close()
		select {
		case <-exit:
		case <-time.After(2 * time.Second):
			t.Error("SDK backend did not exit")
		}
	})
	r := &generationRelay{t: t, conn: host, reader: bufio.NewReader(host), caller: "dev.fixture.caller", workspace: "w1", generation: 1}
	r.request("initialize", map[string]any{"capabilities": map[string]any{"experimental": map[string]any{"litheLogging": map[string]any{"versions": []int{0}}, "litheFunctions": map[string]any{"versions": []int{0}}}}}, "")
	return r
}

func (r *generationRelay) request(method string, params any, wantError string) map[string]any {
	r.t.Helper()
	r.id++
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": r.id, "method": method, "params": params})
	if err != nil {
		r.t.Fatal(err)
	}
	if _, err := fmt.Fprintf(r.conn, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
		r.t.Fatal(err)
	}
	for {
		var n int
		if _, err := fmt.Fscanf(r.reader, "Content-Length: %d\r\n\r\n", &n); err != nil {
			r.t.Fatal(err)
		}
		frame := make([]byte, n)
		if _, err := io.ReadFull(r.reader, frame); err != nil {
			r.t.Fatal(err)
		}
		if strings.Contains(string(frame), fixtureKey) {
			r.t.Fatal("credential in SDK response")
		}
		var reply struct {
			ID     any
			Method string
			Result map[string]any
			Error  *struct{ Data struct{ Code string } }
		}
		if err := json.Unmarshal(frame, &reply); err != nil {
			r.t.Fatal(err)
		}
		if reply.Method != "" {
			continue
		}
		if reply.ID != float64(r.id) || (wantError == "") != (reply.Error == nil) || (reply.Error != nil && reply.Error.Data.Code != wantError) {
			r.t.Fatalf("unexpected SDK reply: %s", frame)
		}
		return reply.Result
	}
}

func (r *generationRelay) invoke(id string, params any, wantError string) map[string]any {
	r.t.Helper()
	return r.request("lithe/function/invoke", map[string]any{
		"operationID": fmt.Sprintf("op-%d", r.id), "functionID": id, "params": params,
		"caller": map[string]string{"pluginID": r.caller}, "context": map[string]any{"contextID": r.workspace, "generation": r.generation},
	}, wantError)
}

func TestGenerationExports(t *testing.T) {
	data, err := os.ReadFile("plugin.json.in")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		PluginFunctions struct {
			Exports []struct {
				ID, Context string
				Version     int
			}
		}
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	want := []string{"agent.run.agents", "agent.run.cancel", "agent.run.show", "agent.run.start", "agent.run.wait", "ai.generate", "ai.generate.cancel", "ai.generate.next", "ai.generate.start"}
	exports := manifest.PluginFunctions.Exports
	if len(exports) != len(want) {
		t.Fatalf("exports: %+v", exports)
	}
	for i, f := range exports {
		if f.ID != want[i] || f.Version != 1 || f.Context != "workspace" {
			t.Fatalf("unexpected export: %+v", f)
		}
	}
}

func TestGenerationCancellation(t *testing.T) {
	stopped := make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(stopped)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"one\"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-ctx.Done():
			t.Error("upstream was not cancelled")
		}
	}))
	defer server.Close()
	defer cancel()
	relay := testGenerationRelay(t, "chatCompletions", server.URL+"/v1")
	stream := relay.invoke("ai.generate.start", map[string]string{"prompt": "test", "providerId": "mock"}, "")
	relay.caller = "dev.fixture.other"
	relay.invoke("ai.generate.next", stream, "ai.streamNotFound")
	relay.caller = "dev.fixture.caller"
	relay.workspace = "w2"
	relay.invoke("ai.generate.cancel", stream, "ai.streamNotFound")
	relay.workspace = "w1"
	relay.generation++
	relay.invoke("ai.generate.next", stream, "ai.streamNotFound")
	relay.generation--
	if relay.invoke("ai.generate.next", stream, "")["delta"] != "one" {
		t.Fatal("missing delta")
	}
	if relay.invoke("ai.generate.cancel", stream, "")["cancelled"] != true {
		t.Fatal("not cancelled")
	}
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("upstream still active")
	}
	relay.invoke("ai.generate.next", stream, "ai.streamNotFound")
}

func TestGenerationProtocols(t *testing.T) {
	for _, tc := range []struct{ protocol, path, header, key, answer, first, last string }{
		{"chatCompletions", "/v1/chat/completions", "Authorization", "Bearer " + fixtureKey,
			`{"choices":[{"message":{"content":"hello"},"finish_reason":"stop"}]}`,
			`data: {"choices":[{"delta":{"content":"hello "}}]}`,
			`data: {"choices":[{"delta":{"content":"world"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]"},
		{"responses", "/v1/responses", "Authorization", "Bearer " + fixtureKey,
			`{"output":[{"content":[{"type":"output_text","text":"hello"}]}]}`,
			`event: response.output_text.delta` + "\n" + `data: {"type":"response.output_text.delta","delta":"hello "}`,
			`data: {"type":"response.output_text.delta","delta":"world"}` + "\n\n" + `data: {"type":"response.completed"}`},
		{"anthropicMessages", "/v1/messages", "X-Api-Key", fixtureKey,
			`{"content":[{"type":"text","text":"hello"}],"stop_reason":"end_turn"}`,
			`data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"hello "}}`,
			`data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"world"}}` + "\n\n" + `data: {"type":"message_stop"}`},
		{"geminiGenerateContent", "/v1/models/example:generateContent", "X-Goog-Api-Key", fixtureKey,
			`{"candidates":[{"content":{"parts":[{"text":"private","thought":true},{"text":"hello"}]},"finishReason":"STOP"}]}`,
			`data: {"candidates":[{"content":{"parts":[{"text":"private","thought":true},{"text":"hello "}]}}]}`,
			`data: {"candidates":[{"content":{"parts":[{"text":"world"}]},"finishReason":"STOP"}]}`},
	} {
		t.Run(tc.protocol, func(t *testing.T) {
			release, ended := make(chan struct{}), make(chan struct{})
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				var fields map[string]any
				if json.Unmarshal(body, &fields) != nil || !strings.Contains(string(body), "my prompt") || !strings.Contains(string(body), "my instruction") || strings.Contains(string(body), fixtureKey) {
					t.Error("invalid body")
				}
				if r.Method != "POST" || r.Header.Get(tc.header) != tc.key || (tc.protocol == "anthropicMessages" && r.Header.Get("anthropic-version") == "") {
					t.Error("invalid method or authentication")
				}
				stream := r.Header.Get("Accept") == "text/event-stream"
				path := tc.path
				if stream && tc.protocol == "geminiGenerateContent" {
					path = strings.TrimSuffix(path, ":generateContent") + ":streamGenerateContent?alt=sse"
				} else if stream && fields["stream"] != true {
					t.Error("stream flag missing")
				}
				if r.URL.RequestURI() != path {
					t.Errorf("expected path %s", path)
				}
				if !stream {
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, tc.answer)
					return
				}
				defer close(ended)
				w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
				fmt.Fprintf(w, ": ready\r\n\r\n%s\r\n\r\n", tc.first)
				w.(http.Flusher).Flush()
				select {
				case <-release:
					fmt.Fprintf(w, "%s\n\n", tc.last)
				case <-r.Context().Done():
				case <-ctx.Done():
					t.Error("first delta did not arrive before upstream deadline")
				}
			}))
			defer server.Close()
			defer cancel()
			relay := testGenerationRelay(t, tc.protocol, server.URL+"/v1")
			params := map[string]string{"prompt": "my prompt", "system": "my instruction", "providerId": "mock", "model": "example"}
			if reply := relay.invoke("ai.generate", params, ""); reply["text"] != "hello" {
				t.Fatalf("completion: %v", reply)
			}
			stream := relay.invoke("ai.generate.start", params, "")
			if id, ok := stream["streamId"].(string); !ok || id == "" {
				t.Fatal("missing handle")
			}
			first := relay.invoke("ai.generate.next", stream, "")
			if first["done"] != false || first["delta"] != "hello " {
				t.Fatalf("first delta: %v", first)
			}
			select {
			case <-ended:
				t.Fatal("upstream ended before first delta")
			default:
				t.Log("first SDK delta received while upstream is gated")
			}
			close(release)
			if second := relay.invoke("ai.generate.next", stream, ""); second["delta"] != "world" || second["done"] != false {
				t.Fatalf("second delta: %v", second)
			}
			if final := relay.invoke("ai.generate.next", stream, ""); final["done"] != true {
				t.Fatalf("terminal: %v", final)
			}
			relay.invoke("ai.generate.next", stream, "ai.streamNotFound")
		})
	}
}
