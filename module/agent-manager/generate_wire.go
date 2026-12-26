package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/ai"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const generationLimit = 2 << 20

var errInvalidAnswer = errors.New("invalid generation response")
var modelSegment = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

func (m *module) generationPlan(ctx context.Context, p ai.Provider, q generateRequest, stream bool) (ai.HTTPRequest, error) {
	if p.Protocol != agents.WireProtocolGeminiGenerateContent {
		plan, err := m.aiClient.PlanCompletion(ctx, ai.PlanProvider{ID: p.Source, Source: p.Source, Name: p.Name, Endpoint: p.Endpoint, Model: p.Model, APIProtocol: p.Protocol, Authentication: p.Authentication, RequiresAPIKey: true, AllowsInsecureHTTP: true}, ai.CompletionOptions{ReasoningEffort: q.ReasoningEffort}, q.System, q.Prompt)
		if err != nil {
			return plan, err
		}
		var body map[string]json.RawMessage
		if err = json.Unmarshal(plan.Body, &body); err != nil || body == nil {
			return plan, errInvalidAnswer
		}
		body["stream"] = json.RawMessage("true")
		plan.Body, err = json.Marshal(body)
		return plan, err
	}
	u, err := url.Parse(p.Endpoint)
	model := strings.TrimPrefix(p.Model, "models/")
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !modelSegment.MatchString(model) || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
		return ai.HTTPRequest{}, errInvalidAnswer
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/models/" + model
	if stream {
		u.Path += ":streamGenerateContent"
		u.RawQuery = "alt=sse"
	} else {
		u.Path += ":generateContent"
	}
	parts := func(text string) any { return []map[string]string{{"text": text}} }
	body := map[string]any{"contents": []any{map[string]any{"role": "user", "parts": parts(q.Prompt)}}, "generationConfig": map[string]int{"maxOutputTokens": 4096}}
	if q.System != "" {
		body["systemInstruction"] = map[string]any{"parts": parts(q.System)}
	}
	data, err := json.Marshal(body)
	return ai.HTTPRequest{URL: u.String(), Body: data}, err
}
func (m *module) providerResponse(ctx context.Context, p ai.Provider, q generateRequest, stream bool) (*http.Response, error) {
	plan, err := m.generationPlan(ctx, p, q, stream)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, plan.URL, bytes.NewReader(plan.Body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	switch {
	case p.Protocol == agents.WireProtocolGeminiGenerateContent:
		req.Header.Set("x-goog-api-key", p.APIKey)
	case p.Authentication == "apiKey":
		req.Header.Set("x-api-key", p.APIKey)
	default:
		req.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	if p.Protocol == "anthropicMessages" {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if p.SkipTLSVerify {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.DisableKeepAlives = true
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
		client.Transport = tr
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode/100 != 2 {
		res.Body.Close()
		return nil, &ai.HTTPError{Status: res.StatusCode}
	}
	return res, nil
}
func (m *module) complete(ctx context.Context, p ai.Provider, q generateRequest) (string, error) {
	if p.Protocol != agents.WireProtocolGeminiGenerateContent {
		return ai.DraftCompletion(ctx, m.aiClient, p, ai.CompletionOptions{ReasoningEffort: q.ReasoningEffort}, q.System, q.Prompt)
	}
	res, err := m.providerResponse(ctx, p, q, false)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, generationLimit+1))
	if err != nil {
		return "", err
	}
	if len(data) > generationLimit {
		return "", ai.ErrResponseTooLarge
	}
	text, done, err := generationEvent(p.Protocol, string(data))
	if err != nil || !done || strings.TrimSpace(text) == "" {
		return "", errInvalidAnswer
	}
	return text, nil
}

func generationEvent(protocol, data string) (string, bool, error) {
	if protocol == "chatCompletions" && data == "[DONE]" {
		return "", true, nil
	}
	var event struct {
		Error   any
		Type    string
		Delta   json.RawMessage
		Choices []struct {
			Delta  struct{ Content string }
			Finish string `json:"finish_reason"`
		}
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text    string
					Thought bool
				}
			}
			FinishReason string
		}
		UsageMetadata json.RawMessage
	}
	if json.Unmarshal([]byte(data), &event) != nil || event.Error != nil || event.Type == "error" {
		return "", false, errInvalidAnswer
	}
	switch protocol {
	case "chatCompletions":
		if len(event.Choices) > 0 {
			c := event.Choices[0]
			if c.Finish != "" && c.Finish != "stop" {
				return "", false, errInvalidAnswer
			}
			return c.Delta.Content, false, nil
		}
	case "responses":
		switch event.Type {
		case "response.output_text.delta":
			var text string
			err := json.Unmarshal(event.Delta, &text)
			return text, false, err
		case "response.completed":
			return "", true, nil
		case "response.failed", "response.incomplete":
			return "", false, errInvalidAnswer
		}
	case "anthropicMessages":
		switch event.Type {
		case "content_block_delta", "message_delta":
			var d struct {
				Type, Text string
				Stop       string `json:"stop_reason"`
			}
			if json.Unmarshal(event.Delta, &d) != nil || d.Stop == "max_tokens" || d.Stop == "refusal" {
				return "", false, errInvalidAnswer
			}
			if d.Type == "text_delta" {
				return d.Text, false, nil
			}
		case "message_stop":
			return "", true, nil
		}
	case agents.WireProtocolGeminiGenerateContent:
		if len(event.Candidates) > 0 {
			c := event.Candidates[0]
			if c.FinishReason != "" && c.FinishReason != "STOP" {
				return "", false, errInvalidAnswer
			}
			var text strings.Builder
			for _, part := range c.Content.Parts {
				if !part.Thought {
					text.WriteString(part.Text)
				}
			}
			return text.String(), c.FinishReason == "STOP", nil
		}
	}
	return "", false, nil
}
func (m *module) streamProvider(ctx context.Context, p ai.Provider, q generateRequest, emit func(string) error) error {
	res, err := m.providerResponse(ctx, p, q, true)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if typ, _, err := mime.ParseMediaType(res.Header.Get("Content-Type")); err != nil || typ != "text/event-stream" {
		return errInvalidAnswer
	}
	reader := &io.LimitedReader{R: res.Body, N: generationLimit + 1}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(nil, generationLimit)
	send := guardedOutput(p.APIKey, emit)
	var data strings.Builder
	seen := false
	for scanner.Scan() {
		line := scanner.Text()
		if line != "" {
			if value, ok := strings.CutPrefix(line, "data:"); ok {
				if data.Len() > 0 {
					data.WriteByte('\n')
				}
				data.WriteString(strings.TrimPrefix(value, " "))
			}
			continue
		}
		if data.Len() == 0 {
			continue
		}
		delta, done, err := generationEvent(p.Protocol, data.String())
		data.Reset()
		if err != nil {
			return err
		}
		if len(delta) > 32000 {
			return ai.ErrResponseTooLarge
		}
		seen = seen || strings.TrimSpace(delta) != ""
		if err := send(delta, done); err != nil {
			return err
		}
		if done && seen {
			return nil
		}
		if done {
			return errInvalidAnswer
		}
	}
	if reader.N == 0 {
		return ai.ErrResponseTooLarge
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return errInvalidAnswer
}
