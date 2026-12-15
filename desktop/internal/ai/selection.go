package ai

import (
	"context"
	"errors"
)

// Selection is the provider one generation calls. Without Resolve it is the first usable
// provider of the CLI Sources, in order. With Resolve it is the one provider Resolve returns, a
// global provider of AI management; a resolved provider never falls back to a CLI, so a request
// never goes to an address the user did not pick.
type Selection struct {
	Sources []string
	Resolve func(context.Context) (Provider, error)
}

// Provider returns the provider the selection names, or why there is none.
func (s Selection) Provider(ctx context.Context, k Kernel) (Provider, error) {
	if s.Resolve != nil {
		return s.Resolve(ctx)
	}
	return Choose(ctx, k, s.Sources)
}

// Reasons a global provider picked for generation cannot be used.
const (
	// UnavailableMissing: AI management no longer lists the provider, or it is disabled.
	UnavailableMissing = "missing"
	// UnavailableProtocol: the provider speaks a protocol generation does not call.
	UnavailableProtocol = "protocol"
	// UnavailableModel: the provider lists no model and none was chosen.
	UnavailableModel = "model"
	// UnavailableKey: the provider's active key is not stored or cannot be read.
	UnavailableKey = "key"
)

// ErrProviderUnavailable reports that the global provider picked for generation cannot be used.
var ErrProviderUnavailable = errors.New("selected AI provider unavailable")

// UnavailableError says why the picked global provider cannot be used. It wraps
// ErrProviderUnavailable and never carries a key.
type UnavailableError struct{ Reason string }

func (e *UnavailableError) Error() string { return "AI_PROVIDER_UNAVAILABLE_" + e.Reason }

func (e *UnavailableError) Unwrap() error { return ErrProviderUnavailable }

// GenerationProtocol reports whether generation can call a provider of this wire protocol:
// Core plans commit messages, pull request drafts and inline edits for these three.
func GenerationProtocol(protocol string) bool {
	switch protocol {
	case "chatCompletions", "responses", "anthropicMessages":
		return true
	}
	return false
}

// ProtocolAuthentication is the header a provider of this protocol takes its key in.
func ProtocolAuthentication(protocol string) string {
	if protocol == "anthropicMessages" {
		return "apiKey"
	}
	return "bearer"
}
