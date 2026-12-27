// Package ai talks to AI providers for Lithe Agent Manager: it finds the provider the user's
// own Codex or Claude configuration names, generates texts and commit messages, and checks the
// providers of the global provider list.
//
// The package draws nothing and knows no window, plugin or project. A key stays in memory: it
// goes into the header of a request and nowhere else, neither a log nor an error.
package ai

// Wire protocols of the providers, as the provider list and the CLI configurations name them.
const (
	protocolResponses   = "responses"
	protocolChat        = "chatCompletions"
	protocolAnthropic   = "anthropicMessages"
	protocolGemini      = "geminiGenerateContent"
	anthropicAPIVersion = "2023-06-01"
)

// Refusal is a stable code for input or a provider answer that cannot be used. It never quotes
// what was refused, which can hold a key or the user's code.
type Refusal string

func (r Refusal) Error() string { return string(r) }

// Refusals of a provider, a prompt or an answer.
const (
	refusedProvider       Refusal = "AI_INVALID_PROVIDER"
	refusedOptions        Refusal = "AI_INVALID_OPTIONS"
	refusedOutputLimit    Refusal = "AI_OUTPUT_LIMIT"
	refusedEmptyAnswer    Refusal = "AI_EMPTY_RESPONSE"
	refusedEmptyPrompt    Refusal = "AI_EMPTY_PROMPT"
	refusedLongPrompt     Refusal = "AI_PROMPT_TOO_LONG"
	refusedLongSystem     Refusal = "AI_SYSTEM_TOO_LONG"
	refusedEmptyDiff      Refusal = "AI_EMPTY_DIFF"
	refusedSensitiveFile  Refusal = "AI_SENSITIVE_FILE"
	refusedEndpoint       Refusal = "AI_INVALID_ENDPOINT"
	refusedModel          Refusal = "AI_INVALID_MODEL"
	refusedProbeProtocol  Refusal = "AI_UNKNOWN_PROTOCOL"
	refusedAnswerEncoding Refusal = "AI_INVALID_RESPONSE"
)
