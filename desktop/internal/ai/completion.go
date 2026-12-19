package ai

import (
	"context"
	"encoding/json"
	"errors"
)

// One-shot text generation: a plugin backend asks for one answer to one prompt through
// lithe/host/ai/generate (API-34). Core plans the request (ai.completion.plan) and decodes the
// answer (ai.completion.decode), sharing provider validation, the endpoint rules and the fixed
// output-token budget with commit and pull request generation; this package sends the planned
// request with the provider's credential, which never crosses the Core boundary.

// CompletionOptions are the user preferences of one generated text. ReasoningEffort is one of
// the commit contract's efforts, where "default" omits the field from the request.
type CompletionOptions struct {
	ReasoningEffort string `json:"reasoningEffort"`
}

// PlanCompletion builds the provider request for one generated text (ai.completion.plan). A
// blank system instruction becomes Core's fixed default, so every protocol receives one.
func (c *Client) PlanCompletion(ctx context.Context, provider PlanProvider, options CompletionOptions, system, prompt string) (HTTPRequest, error) {
	var result HTTPRequest
	err := c.core.Execute(ctx, "ai.completion.plan", struct {
		Provider PlanProvider      `json:"provider"`
		Options  CompletionOptions `json:"options"`
		System   string            `json:"system,omitempty"`
		Prompt   string            `json:"prompt"`
	}{provider, options, system, prompt}, &result)
	return result, err
}

// DecodeCompletion extracts the generated text from a provider answer
// (ai.completion.decode). Core trims the text and removes one Markdown fence around it, and
// refuses a truncated or blank answer.
func (c *Client) DecodeCompletion(ctx context.Context, protocol string, response json.RawMessage) (string, error) {
	var result struct {
		Text string `json:"text"`
	}
	err := c.core.Execute(ctx, "ai.completion.decode", struct {
		Protocol string          `json:"protocol"`
		Response json.RawMessage `json:"response"`
	}{protocol, response}, &result)
	return result.Text, err
}

// DraftCompletion plans, sends and decodes one generated text with provider, which the caller
// chose before it asked. Answers over 2 MiB are refused before decoding, as for the other
// generations.
func DraftCompletion(ctx context.Context, k Kernel, provider Provider, options CompletionOptions, system, prompt string) (string, error) {
	plan, err := k.PlanCompletion(ctx, provider.plan(), options, system, prompt)
	if err != nil {
		return "", err
	}
	answer, err := post(ctx, provider, plan.URL, headers(provider.Protocol, provider.Authentication, provider.APIKey), plan.Body)
	if err != nil {
		return "", err
	}
	if !json.Valid(answer) {
		return "", errors.New("AI_COMPLETION_INVALID_RESPONSE")
	}
	return k.DecodeCompletion(ctx, provider.Protocol, answer)
}
