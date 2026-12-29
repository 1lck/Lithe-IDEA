package agents

import (
	"testing"
)

// EndpointForProtocol answers only the protocol the provider has an endpoint of its own for, and
// nothing for any other, while EndpointFor keeps the base-URL fallback the callers of the Providers
// page rely on.
func TestEndpointForProtocolNeverFallsBackToTheBaseURL(t *testing.T) {
	p := GlobalProvider{
		ID:        "relay",
		BaseURL:   "https://api.example.com/v1",
		Protocol:  WireProtocolResponses,
		Endpoints: []GlobalEndpoint{{Protocol: WireProtocolChatCompletions, BaseURL: "https://chat.example.com/v1"}},
	}
	cases := []struct{ protocol, strict, fallback string }{
		{WireProtocolResponses, "https://api.example.com/v1", "https://api.example.com/v1"},
		{WireProtocolChatCompletions, "https://chat.example.com/v1", "https://chat.example.com/v1"},
		{WireProtocolAnthropicMessages, "", "https://api.example.com/v1"},
		{WireProtocolGeminiGenerateContent, "", "https://api.example.com/v1"},
		{"", "", "https://api.example.com/v1"},
	}
	for _, c := range cases {
		if got := p.EndpointForProtocol(c.protocol); got != c.strict {
			t.Errorf("EndpointForProtocol(%q) = %q, want %q", c.protocol, got, c.strict)
		}
		if got := p.EndpointFor(c.protocol); got != c.fallback {
			t.Errorf("EndpointFor(%q) = %q, want %q", c.protocol, got, c.fallback)
		}
	}
}
