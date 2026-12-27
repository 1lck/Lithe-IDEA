package ai

import (
	"context"
	"slices"
	"strings"
)

// One text for one prompt: what ai.generate offers other plugins.

const (
	promptLimit = 32_000
	systemLimit = 16_000
	// defaultSystem is sent when the caller gives no instruction, so every protocol gets one.
	defaultSystem = "You answer the user's request directly. " +
		"Return only the requested text, without commentary, labels or Markdown fences."
)

// efforts a caller may ask for; "default" leaves the choice to the server.
var efforts = []string{"default", "none", "minimal", "low", "medium", "high", "xhigh", "max"}

// PlanCompletion is the request that has provider answer prompt.
func PlanCompletion(provider Provider, effort, system, prompt string) (HTTPRequest, error) {
	system = strings.TrimSpace(system)
	switch {
	case !slices.Contains(efforts, effort):
		return HTTPRequest{}, refusedOptions
	case strings.TrimSpace(prompt) == "":
		return HTTPRequest{}, refusedEmptyPrompt
	case len(prompt) > promptLimit:
		return HTTPRequest{}, refusedLongPrompt
	case len(system) > systemLimit:
		return HTTPRequest{}, refusedLongSystem
	case system == "":
		system = defaultSystem
	}
	if effort == "default" {
		effort = ""
	}
	return provider.request(system, prompt, effort)
}

// DraftCompletion has provider answer prompt. The text comes without a Markdown fence around it.
func DraftCompletion(ctx context.Context, provider Provider, effort, system, prompt string) (string, error) {
	request, err := PlanCompletion(provider, effort, system, prompt)
	if err != nil {
		return "", err
	}
	answer, err := provider.ask(ctx, request)
	if err != nil {
		return "", err
	}
	answer = strings.TrimSpace(withoutFence(answer))
	if answer == "" {
		return "", refusedEmptyAnswer
	}
	return answer, nil
}
