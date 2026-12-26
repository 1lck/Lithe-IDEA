package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func runMCPBatch(t *testing.T, state string, requests ...string) []jsonRPCResponse {
	t.Helper()
	var in bytes.Buffer
	for _, req := range requests {
		in.WriteString(req)
		in.WriteByte('\n')
	}
	var out bytes.Buffer
	if err := runMCPStdio(state, &in, &out); err != nil {
		t.Fatalf("runMCPStdio: %v", err)
	}
	var responses []jsonRPCResponse
	scanner := bufio.NewScanner(&out)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var resp jsonRPCResponse
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("decode stdio response %q: %v", line, err)
		}
		responses = append(responses, resp)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan stdio output: %v", err)
	}
	return responses
}

func structuredToolResult(t *testing.T, resp jsonRPCResponse) (map[string]any, bool) {
	t.Helper()
	if resp.Error != nil {
		t.Fatalf("unexpected JSON-RPC error: %+v", resp.Error)
	}
	result, ok := resp.Result.(map[string]any)
	if !ok {
		t.Fatalf("result is %T, want object", resp.Result)
	}
	structured, ok := result["structuredContent"].(map[string]any)
	if !ok {
		t.Fatalf("structuredContent is %T, want object", result["structuredContent"])
	}
	isErr, _ := result["isError"].(bool)
	return structured, isErr
}

func TestMCPSessionsEndToEndOverStdio(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "sessions", "one.jsonl"), []byte(`"`+sessionTitle+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(agentHome, home)

	lithe := startLithe(t)
	writeImportFixture(t, lithe.stateDir(), managerSettings, `{"agentSessionsMcpSearch":true}`)
	window := lithe.open(openFunction, pluginservice.ProcessViewSurface{WindowID: managementWindow}, "", 1180, 760)
	window.until("the session's title", func() bool { return window.shows(sessionTitle) })

	stateDir := lithe.stateDir()
	descPath := mcpDescriptorPath(stateDir)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(descPath); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", descPath)
		}
		time.Sleep(25 * time.Millisecond)
	}

	responses := runMCPBatch(t, stateDir,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"lithe_sessions_search","arguments":{"query":"sample build"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"lithe_sessions_read","arguments":{"sessionID":"session-0"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"lithe_sessions_read","arguments":{"sessionID":"session-0","cursor":"0.badmac"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"lithe_sessions_search","arguments":{"query":"   "}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"unknown_tool","arguments":{}}}`,
	)
	if len(responses) != 8 {
		t.Fatalf("got %d responses, want 8 (notification produces none)", len(responses))
	}

	// tools/list exposes both read-only session tools.
	listResult := responses[2].Result.(map[string]any)
	tools := listResult["tools"].([]any)
	if len(tools) != 2 {
		t.Fatalf("tools/list returned %d tools, want 2", len(tools))
	}

	// lithe_sessions_search finds the session and never leaks file paths.
	searchResult, isErr := structuredToolResult(t, responses[3])
	if isErr {
		t.Fatalf("lithe_sessions_search failed: %+v", searchResult)
	}
	rawSearch, _ := json.Marshal(searchResult)
	if strings.Contains(string(rawSearch), home) || strings.Contains(string(rawSearch), "one.jsonl") {
		t.Fatalf("search output leaked file path: %s", rawSearch)
	}
	hits := searchResult["hits"].([]any)
	if len(hits) != 1 {
		t.Fatalf("search hits = %d, want 1 (%s)", len(hits), rawSearch)
	}
	hit := hits[0].(map[string]any)
	excerpt, _ := hit["excerpt"].(string)
	if hit["sessionID"] != "session-0" || !strings.Contains(excerpt, sessionTitle) {
		t.Fatalf("unexpected hit: %+v", hit)
	}

	// lithe_sessions_read returns the recorded message.
	readResult, isErr := structuredToolResult(t, responses[4])
	if isErr {
		t.Fatalf("lithe_sessions_read failed: %+v", readResult)
	}
	messages := readResult["messages"].([]any)
	if len(messages) != 1 || messages[0].(map[string]any)["text"] != sessionTitle {
		t.Fatalf("unexpected messages: %+v", messages)
	}
	if hasMore, _ := readResult["hasMore"].(bool); hasMore {
		t.Fatalf("expected hasMore=false, got true")
	}

	// Invalid cursor, blank query, and unknown tool are rejected cleanly.
	for i, wantCode := range []string{"INVALID_ARGUMENTS", "INVALID_ARGUMENTS", "UNKNOWN_TOOL"} {
		body, failed := structuredToolResult(t, responses[5+i])
		if !failed {
			t.Fatalf("case %d: expected isError=true, got %+v", i, body)
		}
		errObj := body["error"].(map[string]any)
		if errObj["code"] != wantCode {
			t.Fatalf("case %d: error code = %v, want %s", i, errObj["code"], wantCode)
		}
	}

	// Direct HTTP call without a valid bearer token is refused with 401.
	descBytes, err := os.ReadFile(descPath)
	if err != nil {
		t.Fatal(err)
	}
	var desc mcpDescriptor
	if err := json.Unmarshal(descBytes, &desc); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, desc.URL, strings.NewReader(`{"name":"lithe_sessions_search","arguments":{"query":"sample"}}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer wrong-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d, want 401", resp.StatusCode)
	}
}

func TestMCPStdioOfflineAndCursorSigning(t *testing.T) {
	emptyState := t.TempDir()
	responses := runMCPBatch(t, emptyState,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lithe_sessions_search","arguments":{"query":"hello"}}}`,
	)
	if len(responses) != 1 {
		t.Fatalf("got %d responses, want 1", len(responses))
	}
	body, isErr := structuredToolResult(t, responses[0])
	if !isErr {
		t.Fatalf("expected offline error, got %+v", body)
	}
	if body["error"].(map[string]any)["code"] != "NOT_AVAILABLE" {
		t.Fatalf("error = %+v, want NOT_AVAILABLE", body["error"])
	}
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), emptyState) {
		t.Fatalf("offline error leaked state path: %s", raw)
	}

	srv := &mcpSessionServer{}
	srv.cursorKey[0] = 42
	cursor := srv.sessionCursor("agent/a", "s-1", 128)
	if offset, ok := srv.sessionOffset("agent/a", "s-1", cursor); !ok || offset != 128 {
		t.Fatalf("sessionOffset(valid) = (%d, %v), want (128, true)", offset, ok)
	}
	if _, ok := srv.sessionOffset("agent/a", "s-2", cursor); ok {
		t.Fatal("accepted cursor for another session")
	}
	if _, ok := srv.sessionOffset("agent/b", "s-1", cursor); ok {
		t.Fatal("accepted cursor for another agent")
	}
	if _, ok := srv.sessionOffset("agent/a", "s-1", "128.000000000000000000000000"); ok {
		t.Fatal("accepted cursor with forged MAC")
	}
}
