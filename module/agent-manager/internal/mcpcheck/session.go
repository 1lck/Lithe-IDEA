package mcpcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	protocolVersion = "2025-06-18"
	clientVersion   = "1"
	methodNotFound  = -32601
	maxMessage      = 16 << 20
	maxTools        = 500
	maxPages        = 10
	maxToolName     = 128
	maxDescription  = 500
	maxInfo         = 128
	maxVersion      = 64
)

// message is one of JSON-RPC: a request, a notification or an answer.
type message struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

// channel carries messages to a server and back.
type channel interface {
	send(ctx context.Context, sent message) error
	receive(ctx context.Context) (message, error)
}

// readMessages reads a message or a batch of them.
func readMessages(data []byte) ([]message, error) {
	var batch []message
	if data = bytes.TrimSpace(data); len(data) > 0 && data[0] == '[' {
		if json.Unmarshal(data, &batch) != nil {
			return nil, errInvalid
		}
		return batch, nil
	}
	var one message
	if json.Unmarshal(data, &one) != nil {
		return nil, errInvalid
	}
	return []message{one}, nil
}

func request(id int, method string, params any) message {
	return message{ID: json.RawMessage(strconv.Itoa(id)), Method: method, Params: params}
}

// answers says whether m is the answer to sent.
func (m *message) answers(sent *message) bool {
	return m.Method == "" && len(sent.ID) > 0 && bytes.Equal(m.ID, sent.ID)
}

// refusal is the code the answer refuses with.
func (m *message) refusal() (int64, bool) {
	if len(m.Error) == 0 {
		return 0, false
	}
	var refused struct{ Code int64 }
	_ = json.Unmarshal(m.Error, &refused)
	return refused.Code, true
}

func post(ctx context.Context, to channel, sent message) error {
	sent.Version = "2.0"
	return to.send(ctx, sent)
}

// exchange sends a request and waits for its answer. It answers what the server asks meanwhile.
func exchange(ctx context.Context, with channel, sent message) (message, error) {
	if err := post(ctx, with, sent); err != nil {
		return message{}, err
	}
	for {
		received, err := with.receive(ctx)
		switch {
		case err != nil:
			return message{}, err
		case received.answers(&sent):
			if len(received.Result) == 0 && len(received.Error) == 0 {
				return message{}, errInvalid
			}
			return received, nil
		case received.Method == "" || len(received.ID) == 0:
			continue
		}
		reply := message{ID: received.ID, Error: json.RawMessage(`{"code":-32601,"message":"Method not found"}`)}
		if received.Method == "ping" {
			reply = message{ID: received.ID, Result: json.RawMessage("{}")}
		}
		if err := post(ctx, with, reply); err != nil {
			return message{}, err
		}
	}
}

// open initializes the session and says whether it is open. opened is told the version of the
// protocol before the session is used.
func (r *Report) open(ctx context.Context, with channel, opened func(version string)) bool {
	answer, err := exchange(ctx, with, request(1, "initialize", map[string]any{
		"protocolVersion": protocolVersion,
		"capabilities":    struct{}{},
		"clientInfo":      map[string]string{"name": "lithe", "version": clientVersion},
	}))
	if err != nil {
		r.stopped(stepInitialize, err)
		return false
	}
	if code, refused := answer.refusal(); refused {
		r.fail(agents.ServerCheckHandshakeFailed, stepInitialize, "")
		r.RPCCode = &code
		return false
	}
	var result struct {
		ProtocolVersion string             `json:"protocolVersion"`
		ServerInfo      *agents.ServerInfo `json:"serverInfo"`
	}
	if json.Unmarshal(answer.Result, &result) != nil || result.ProtocolVersion == "" {
		r.stopped(stepInitialize, errInvalid)
		return false
	}
	r.ProtocolVersion = oneLine(result.ProtocolVersion, maxVersion)
	if info := result.ServerInfo; info != nil {
		r.ServerInfo = &agents.ServerInfo{Name: oneLine(info.Name, maxInfo), Version: oneLine(info.Version, maxInfo)}
	}
	opened(r.ProtocolVersion)
	if err := post(ctx, with, message{Method: "notifications/initialized"}); err != nil {
		r.stopped(stepInitialize, err)
		return false
	}
	return true
}

type listedTool struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Annotations struct {
		Title string `json:"title"`
	} `json:"annotations"`
}

// list lists the tools. A server without any may not know the method.
func (r *Report) list(ctx context.Context, with channel) {
	cursor := ""
	for page := range maxPages {
		params := map[string]string{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		answer, err := exchange(ctx, with, request(2+page, "tools/list", params))
		if err != nil {
			r.stopped(stepToolsList, err)
			return
		}
		if code, refused := answer.refusal(); refused {
			switch {
			case page > 0:
				r.ToolsTruncated = true
			case code != methodNotFound:
				r.fail(agents.ServerCheckProtocolError, stepToolsList, "")
				r.RPCCode = &code
			}
			return
		}
		var result struct {
			Tools      []json.RawMessage `json:"tools"`
			NextCursor string            `json:"nextCursor"`
		}
		if json.Unmarshal(answer.Result, &result) != nil || result.Tools == nil {
			r.stopped(stepToolsList, errInvalid)
			return
		}
		for _, data := range result.Tools {
			r.ToolCount++
			var tool listedTool
			if json.Unmarshal(data, &tool) != nil || !validToolName(tool.Name) || len(r.Tools) == maxTools {
				r.ToolsTruncated = true
				continue
			}
			r.Tools = append(r.Tools, agents.ServerTool{Name: tool.Name, Description: tool.summary()})
		}
		if result.NextCursor == "" || result.NextCursor == cursor {
			return
		}
		cursor = result.NextCursor
	}
	r.ToolsTruncated = true
}

func validToolName(name string) bool {
	return name != "" && utf8.RuneCountInString(name) <= maxToolName && strings.TrimSpace(name) == name && !strings.ContainsFunc(name, unicode.IsControl)
}

// summary is the first paragraph of the tool's description, else its title.
func (t *listedTool) summary() string {
	paragraph, _, _ := strings.Cut(strings.TrimSpace(strings.ReplaceAll(t.Description, "\r\n", "\n")), "\n\n")
	return oneLine(firstOf(paragraph, t.Title, t.Annotations.Title), maxDescription)
}
