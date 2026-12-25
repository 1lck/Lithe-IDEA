package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

const (
	mcpDefaultProtocolVersion = "2025-03-26"
	mcpStdioMaxLineBytes      = 1 << 20
)

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// runMCPStdio serves a newline-delimited JSON-RPC 2.0 MCP server on r/w that forwards session
// tool calls to the running Agent Manager instance described by ${state}/mcp-sessions.json.
func runMCPStdio(state string, r io.Reader, w io.Writer) error {
	if strings.TrimSpace(state) == "" {
		return errors.New("-state is required")
	}
	client := &http.Client{Timeout: mcpCallTimeout}
	descriptorPath := mcpDescriptorPath(state)
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), mcpStdioMaxLineBytes)
	enc := json.NewEncoder(w)

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var req jsonRPCRequest
		if err := json.Unmarshal(line, &req); err != nil {
			if err := enc.Encode(jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &jsonRPCError{Code: -32700, Message: "Parse error"},
			}); err != nil {
				return err
			}
			continue
		}
		// Notifications carry no id and expect no reply.
		if len(req.ID) == 0 || bytes.Equal(bytes.TrimSpace(req.ID), []byte("null")) {
			continue
		}
		resp := handleMCPStdioRequest(descriptorPath, client, req)
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func handleMCPStdioRequest(descriptorPath string, client *http.Client, req jsonRPCRequest) jsonRPCResponse {
	switch req.Method {
	case "initialize":
		version := mcpDefaultProtocolVersion
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if json.Unmarshal(req.Params, &params) == nil && strings.TrimSpace(params.ProtocolVersion) != "" {
			version = params.ProtocolVersion
		}
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": version,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]any{
					"name":    "lithe-agent-manager",
					"version": "0.1.0",
				},
				"instructions": "Search and read local coding agent session records indexed by Lithe Agent Manager.",
			},
		}
	case "ping":
		return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": mcpSessionTools()},
		}
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
			return jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &jsonRPCError{Code: -32602, Message: "Invalid params"},
			}
		}
		result := invokeMCPSessionTool(descriptorPath, client, params.Name, params.Arguments)
		raw, _ := json.Marshal(result)
		_, hasError := result["error"]
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content":           []map[string]any{{"type": "text", "text": string(raw)}},
				"structuredContent": result,
				"isError":           hasError && result["error"] != nil,
			},
		}
	default:
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &jsonRPCError{Code: -32601, Message: fmt.Sprintf("Method not found: %s", req.Method)},
		}
	}
}

func invokeMCPSessionTool(descriptorPath string, client *http.Client, name string, args json.RawMessage) map[string]any {
	data, err := os.ReadFile(descriptorPath)
	if err != nil {
		return mcpFailure("NOT_AVAILABLE", "Lithe Agent Manager is not currently running")
	}
	var desc mcpDescriptor
	if err := json.Unmarshal(data, &desc); err != nil || desc.URL == "" || desc.Token == "" {
		return mcpFailure("NOT_AVAILABLE", "Lithe Agent Manager MCP descriptor is invalid")
	}
	if len(bytes.TrimSpace(args)) == 0 {
		args = []byte("{}")
	}
	payload, err := json.Marshal(mcpCallRequest{Name: name, Arguments: args})
	if err != nil {
		return mcpFailure("INVALID_ARGUMENTS", "Could not encode tool arguments")
	}
	ctx, cancel := context.WithTimeout(context.Background(), mcpCallTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, desc.URL, bytes.NewReader(payload))
	if err != nil {
		return mcpFailure("NOT_AVAILABLE", "Lithe Agent Manager MCP endpoint is invalid")
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+desc.Token)
	resp, err := client.Do(httpReq)
	if err != nil {
		return mcpFailure("NOT_AVAILABLE", "Lithe Agent Manager is not currently running")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return mcpFailure("OPERATION_FAILED", "Could not read response from Lithe Agent Manager")
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return mcpFailure("OPERATION_FAILED", "Lithe Agent Manager returned an invalid response")
	}
	return parsed
}
