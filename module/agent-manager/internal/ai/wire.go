package ai

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

// The wire protocols: where a request goes, what its body holds and where an answer keeps its
// text. Everything here is free of credentials; http.go adds them when it sends.

// outputTokens bounds one generated text. Providers count reasoning against the same limit as
// the answer, so a small limit leaves a reasoning model no room to answer.
const outputTokens = 4096

// HTTPRequest is a provider request without its credential.
type HTTPRequest struct {
	URL  string
	Body json.RawMessage
}

// parseEndpoint reads the address of a provider: an absolute http or https URL without user
// info, query or fragment, so that no credential can travel in it. The result has a lower-case
// host, no default port and no slash at its end.
func parseEndpoint(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") {
		return nil, refusedEndpoint
	}
	u.Host = strings.ToLower(u.Host)
	if port := u.Port(); port != "" {
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return nil, refusedEndpoint
		}
		if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
			u.Host = strings.TrimSuffix(u.Host, ":"+port)
		}
	} else {
		u.Host = strings.TrimSuffix(u.Host, ":")
	}
	return withPath(u, strings.TrimRight(u.EscapedPath(), "/"))
}

// withPath is u with an escaped path.
func withPath(u *url.URL, escaped string) (*url.URL, error) {
	path, err := url.PathUnescape(escaped)
	if err != nil {
		return nil, refusedEndpoint
	}
	out := *u
	out.Path, out.RawPath = path, escaped
	return &out, nil
}

// requestURL is where a generation request to endpoint goes. The user may have entered the
// address of the API or of the protocol itself: the protocol's path is added exactly once.
func requestURL(endpoint *url.URL, protocol string) (*url.URL, error) {
	path := endpoint.EscapedPath()
	switch protocol {
	case protocolResponses:
		path = strings.TrimSuffix(path, "/responses") + "/responses"
	case protocolChat:
		path = strings.TrimSuffix(path, "/chat/completions") + "/chat/completions"
	case protocolAnthropic:
		switch {
		case strings.HasSuffix(path, "/messages"):
		case strings.HasSuffix(path, "/v1"):
			path += "/messages"
		default:
			path += "/v1/messages"
		}
	default:
		return nil, refusedProvider
	}
	return withPath(endpoint, path)
}

// encodePrompt is the request that asks for one text, not streamed. An empty effort leaves the
// choice to the server; Anthropic takes no effort.
func encodePrompt(protocol, model, system, prompt, effort string) (json.RawMessage, error) {
	type message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	user := message{"user", prompt}
	body := map[string]any{"model": model}
	switch protocol {
	case protocolResponses:
		body["input"] = []message{{"system", system}, user}
		body["max_output_tokens"] = outputTokens
		body["store"] = false
		if effort != "" {
			body["reasoning"] = map[string]string{"effort": effort}
		}
	case protocolChat:
		body["messages"] = []message{{"system", system}, user}
		body["max_completion_tokens"] = outputTokens
		if effort != "" {
			body["reasoning_effort"] = effort
		}
	case protocolAnthropic:
		body["system"] = system
		body["messages"] = []message{user}
		body["max_tokens"] = outputTokens
	default:
		return nil, refusedProvider
	}
	return json.Marshal(body)
}

// answerText is the text of a complete answer, empty when it has none. An answer the output
// limit cut short is refused: a partial text is never shown as the answer.
func answerText(protocol string, answer []byte) (string, error) {
	var body any
	if json.Unmarshal(answer, &body) != nil {
		return "", refusedAnswerEncoding
	}
	var stopped, limit string
	switch protocol {
	case protocolResponses:
		stopped, limit = text(at(body, "incomplete_details", "reason")), "max_output_tokens"
	case protocolChat:
		stopped, limit = text(at(body, "choices", 0, "finish_reason")), "length"
	case protocolAnthropic:
		stopped, limit = text(at(body, "stop_reason")), "max_tokens"
	default:
		return "", refusedProvider
	}
	if stopped == limit {
		return "", refusedOutputLimit
	}
	switch protocol {
	case protocolChat:
		return text(at(body, "choices", 0, "message", "content")), nil
	case protocolAnthropic:
		return joinedTexts(list(at(body, "content")), "text"), nil
	}
	if whole, ok := at(body, "output_text").(string); ok {
		return whole, nil
	}
	var parts []any
	for _, item := range list(at(body, "output")) {
		parts = append(parts, list(at(item, "content"))...)
	}
	return joinedTexts(parts, "output_text"), nil
}

func joinedTexts(parts []any, kind string) string {
	var texts []string
	for _, part := range parts {
		if value, ok := at(part, "text").(string); ok && at(part, "type") == kind {
			texts = append(texts, value)
		}
	}
	return strings.Join(texts, "\n")
}

// at follows keys and indexes into a decoded JSON value and is nil where they lead nowhere.
// Servers that only resemble a protocol leave fields out or give them another type.
func at(value any, path ...any) any {
	for _, step := range path {
		switch step := step.(type) {
		case string:
			object, _ := value.(map[string]any)
			value = object[step]
		case int:
			items, _ := value.([]any)
			if step >= len(items) {
				return nil
			}
			value = items[step]
		}
	}
	return value
}

func text(value any) string {
	s, _ := value.(string)
	return s
}

func list(value any) []any {
	items, _ := value.([]any)
	return items
}

// withoutFence removes one Markdown fence around the whole text. Only a fence whose opening
// line is a single language name counts, so prose that starts and ends with backticks stays.
func withoutFence(value string) string {
	value = strings.TrimSpace(value)
	inner, opened := strings.CutPrefix(value, "```")
	inner, closed := strings.CutSuffix(inner, "```")
	info, body, lines := strings.Cut(inner, "\n")
	if !opened || !closed || !lines || !strings.HasSuffix(body, "\n") {
		return value
	}
	for _, c := range strings.TrimSuffix(info, "\r") {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return value
		}
	}
	return body
}
