package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	protocol       = "2026-07-28"
	stableProtocol = "2025-11-25"
	instructions   = "Use only the connected project. Inspect tools and grants first. Inspect build models and run configurations before executing them. Never repeat a timed-out mutation without inspecting operations."
)

type rpcRequest struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}
type bridge struct {
	client   *http.Client
	endpoint string
	key      string
}

// Open once. A long-lived client cannot follow a descriptor into another
// session after the user disables and later re-enables the project.
func newBridge(filename string) (*bridge, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, errors.New("connection not available")
	}
	defer f.Close()
	var d descriptor
	if err = json.NewDecoder(io.LimitReader(f, 1024)).Decode(&d); err != nil || d.Port < 1 || d.Port > 65535 || len(d.Token) != 64 {
		return nil, errors.New("invalid connection descriptor")
	}
	return &bridge{
		endpoint: fmt.Sprintf("http://127.0.0.1:%d/call", d.Port),
		key:      d.Token,
		client:   &http.Client{Timeout: callTimeout + time.Second, Transport: &http.Transport{MaxConnsPerHost: 1, IdleConnTimeout: 10 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

// Only the command entry point owns stdin. Exiting on revocation releases the
// installed executable even when an external client keeps its pipe open.
func (b *bridge) runClient(format string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	watch, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(b.endpoint, "/call")+"/lifetime", nil)
	if err != nil {
		return err
	}
	watch.Header.Set("Authorization", "Bearer "+b.key)
	transport := &http.Transport{DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext, ResponseHeaderTimeout: 5 * time.Second, DisableKeepAlives: true}
	response, err := transport.RoundTrip(watch)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New("connection not available")
	}
	revoked := make(chan error, 1)
	go func() {
		// Either EOF or a broken socket expires this client permanently.
		// The lifetime response carries no application data.
		var end [1]byte
		if n, err := response.Body.Read(end[:]); n != 0 || err == nil {
			revoked <- errors.New("unexpected lifetime response")
			return
		}
		revoked <- nil
	}()
	done := make(chan error, 1)
	go func() { done <- serveStdio(ctx, b, format, os.Stdin, os.Stdout) }()
	select {
	case err := <-done:
		return err
	case err := <-revoked:
		return err
	}
}

func (b *bridge) send(ctx context.Context, req call) json.RawMessage {
	raw, err := json.Marshal(req)
	if err != nil || len(raw) > maxRequest {
		return nil
	}
	post, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	post.Header.Set("Content-Type", "application/json")
	post.Header.Set("Authorization", "Bearer "+b.key)
	resp, err := b.client.Do(post)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10+1))
	if err != nil || len(answer) > 256<<10 || !json.Valid(answer) {
		return nil
	}
	return answer
}

func serverInfo() object {
	return object{"serverInfo": object{"name": "lithe", "version": moduleVersion}, "instructions": instructions, "capabilities": object{"tools": object{}}}
}

// Return one copy of the full result. A text-only client can opt into JSON
// text with -format text. Tool errors are distinct from transport errors.
func response(raw json.RawMessage, format string) object {
	if raw == nil {
		raw, _ = json.Marshal(failure("CONNECTION_FAILED"))
	}
	var result struct {
		Error *struct {
			Code    string
			Message string
		}
	}
	if json.Unmarshal(raw, &result) != nil {
		raw, _ = json.Marshal(failure("INVALID_RESPONSE"))
		return response(raw, format)
	}
	out := object{"isError": result.Error != nil}
	if format == "text" {
		out["content"] = []object{{"type": "text", "text": string(raw)}}
	} else {
		out["structuredContent"] = raw
		out["content"] = []object{}
		if result.Error != nil {
			message := result.Error.Code
			if result.Error.Message != "" {
				message += ": " + result.Error.Message
			}
			out["content"] = []object{{"type": "text", "text": message}}
		}
	}
	return out
}

func serveStdio(ctx context.Context, b *bridge, format string, input io.Reader, output io.Writer) error {
	defer b.client.CloseIdleConnections()
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 8192), maxRequest)
	enc := json.NewEncoder(output)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var req rpcRequest
		reply := object{"jsonrpc": "2.0", "id": nil}
		fail := func(code int, message string) { reply["error"] = object{"code": code, "message": message} }
		switch {
		case !json.Valid(scanner.Bytes()):
			fail(-32700, "Parse error")
		case json.Unmarshal(scanner.Bytes(), &req) != nil || req.Version != "2.0" || req.Method == "":
			fail(-32600, "Invalid request")
		case len(req.ID) == 0:
			continue
		default:
			reply["id"] = req.ID
			switch req.Method {
			case "initialize":
				var args struct{ ProtocolVersion string }
				if json.Unmarshal(req.Params, &args) != nil {
					fail(-32602, "Invalid params")
					break
				}
				version := args.ProtocolVersion
				switch version {
				case protocol, stableProtocol, "2025-06-18", "2025-03-26", "2024-11-05":
				default:
					version = stableProtocol
				}
				if format == "auto" && version < "2025-06-18" {
					format = "text"
				}
				info := serverInfo()
				info["protocolVersion"] = version
				reply["result"] = info
			case "server/discover":
				info := serverInfo()
				info["supportedVersions"] = []string{protocol, stableProtocol, "2025-06-18", "2025-03-26", "2024-11-05"}
				reply["result"] = info
			case "ping":
				reply["result"] = object{}
			case "tools/list":
				list := b.send(ctx, call{Name: "tools/list"})
				if list == nil {
					fail(-32000, "Connection unavailable")
					break
				}
				reply["result"] = list
			case "tools/call":
				// Allow MCP 2025-11-25 optional extension fields (such as task or _meta)
				// on params while still validating name and arguments strictly.
				var rawParams map[string]json.RawMessage
				dec := json.NewDecoder(bytes.NewReader(req.Params))
				if dec.Decode(&rawParams) != nil || dec.Decode(&struct{}{}) != io.EOF || rawParams == nil {
					fail(-32602, "Invalid params")
					break
				}
				var name string
				if rawName, ok := rawParams["name"]; !ok || json.Unmarshal(rawName, &name) != nil || name == "" || name == "tools/list" {
					fail(-32602, "Invalid params")
					break
				}
				var arguments object
				if rawArgs, ok := rawParams["arguments"]; ok && string(bytes.TrimSpace(rawArgs)) != "null" {
					argDec := json.NewDecoder(bytes.NewReader(rawArgs))
					argDec.UseNumber()
					if argDec.Decode(&arguments) != nil || argDec.Decode(&struct{}{}) != io.EOF || arguments == nil {
						fail(-32602, "Invalid params")
						break
					}
				}
				reply["result"] = response(b.send(ctx, call{Name: name, Arguments: arguments}), format)
			default:
				fail(-32601, "Method not found")
			}
		}
		if err := enc.Encode(reply); err != nil {
			return err
		}
	}
	return scanner.Err()
}
