package core

import "context"

// LSPActivationEvent names the lifecycle event sent to Core's lsp.activationPolicy command.
type LSPActivationEvent string

const (
	LSPActivationAutomaticStart LSPActivationEvent = "automaticStart"
	LSPActivationExplicitStart  LSPActivationEvent = "explicitStart"
	LSPActivationStartFailed    LSPActivationEvent = "startFailed"
	LSPActivationReady          LSPActivationEvent = "ready"
)

// LSPActivationDecision is Core's decision for a language server activation event.
type LSPActivationDecision string

const (
	LSPActivationAllow                 LSPActivationDecision = "allow"
	LSPActivationWait                  LSPActivationDecision = "wait"
	LSPActivationExplicitRetryRequired LSPActivationDecision = "explicitRetryRequired"
)

// LSPActivationState is the opaque failure history returned by Core lsp.activationPolicy
// and stored per language server identity between evaluations.
type LSPActivationState struct {
	ConsecutiveFailures uint32 `json:"consecutiveFailures"`
	LastFailureAtMs     uint64 `json:"lastFailureAtMs"`
}

// LSPActivationResult is the response of Core lsp.activationPolicy.
type LSPActivationResult struct {
	State        *LSPActivationState   `json:"state"`
	Decision     LSPActivationDecision `json:"decision"`
	RetryAfterMs *uint64               `json:"retryAfterMs"`
}

// EvaluateLSPActivation asks Core whether a language server may start automatically after
// failures using a caller-supplied monotonic millisecond clock. The command computes purely
// over its payload and performs no process or filesystem I/O.
func (c *Client) EvaluateLSPActivation(ctx context.Context, state *LSPActivationState, event LSPActivationEvent, nowMs uint64) (LSPActivationResult, error) {
	request := struct {
		State *LSPActivationState `json:"state"`
		Event LSPActivationEvent  `json:"event"`
		NowMs uint64              `json:"nowMs"`
	}{
		State: state,
		Event: event,
		NowMs: nowMs,
	}
	var result LSPActivationResult
	if err := c.Execute(ctx, "lsp.activationPolicy", request, &result); err != nil {
		return LSPActivationResult{}, err
	}
	return result, nil
}
