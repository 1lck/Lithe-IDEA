package ai

import "errors"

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
// commit messages and texts are encoded for these three.
func GenerationProtocol(protocol string) bool {
	switch protocol {
	case protocolChat, protocolResponses, protocolAnthropic:
		return true
	}
	return false
}

// ProtocolAuthentication is the header a provider of this protocol takes its key in.
func ProtocolAuthentication(protocol string) string {
	if protocol == protocolAnthropic {
		return "apiKey"
	}
	return "bearer"
}
