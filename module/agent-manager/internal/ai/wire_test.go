package ai

import (
	"errors"
	"testing"
)

func TestRequestURLAddsTheProtocolPathOnce(t *testing.T) {
	for _, test := range []struct{ endpoint, protocol, want string }{
		{"https://api.example.com/v1", protocolResponses, "https://api.example.com/v1/responses"},
		{" https://API.example.com:443/v1/ ", protocolChat, "https://api.example.com/v1/chat/completions"},
		{"https://api.example.com/v1/chat/completions", protocolChat, "https://api.example.com/v1/chat/completions"},
		{"https://api.example.com", protocolAnthropic, "https://api.example.com/v1/messages"},
		{"https://api.example.com/v1", protocolAnthropic, "https://api.example.com/v1/messages"},
		{"https://api.example.com/v1/messages", protocolAnthropic, "https://api.example.com/v1/messages"},
		{"http://[::1]:8080/a%2Fb", protocolResponses, "http://[::1]:8080/a%2Fb/responses"},
	} {
		endpoint, err := parseEndpoint(test.endpoint)
		if err != nil {
			t.Errorf("%s: %v", test.endpoint, err)
			continue
		}
		if got, err := requestURL(endpoint, test.protocol); err != nil || got.String() != test.want {
			t.Errorf("%s for %s = %v %v, want %s", test.endpoint, test.protocol, got, err, test.want)
		}
	}
}

// An address that could carry a credential, or that no request can go to, is refused.
func TestParseEndpointRefusesOtherAddresses(t *testing.T) {
	for _, address := range []string{
		"", "api.example.com/v1", "ftp://api.example.com", "https://", "https://user:pass@api.example.com",
		"https://api.example.com/v1?key=secret", "https://api.example.com/v1?", "https://api.example.com/v1#x",
		"https://api.example.com/v1#", "https://api.example.com:99999", "https://api.example.com/%zz",
	} {
		if got, err := parseEndpoint(address); !errors.Is(err, refusedEndpoint) {
			t.Errorf("%q = %v %v, want a refusal", address, got, err)
		}
	}
}

func TestEncodePrompt(t *testing.T) {
	for protocol, want := range map[string]string{
		protocolResponses: `{"model":"m","input":[{"role":"system","content":"s"},{"role":"user","content":"p"}],
			"max_output_tokens":4096,"store":false,"reasoning":{"effort":"low"}}`,
		protocolChat: `{"model":"m","messages":[{"role":"system","content":"s"},{"role":"user","content":"p"}],
			"max_completion_tokens":4096,"reasoning_effort":"low"}`,
		protocolAnthropic: `{"model":"m","system":"s","messages":[{"role":"user","content":"p"}],"max_tokens":4096}`,
	} {
		t.Run(protocol, func(t *testing.T) {
			body, err := encodePrompt(protocol, "m", "s", "p", "low")
			if err != nil {
				t.Fatal(err)
			}
			requireJSON(t, body, want)
		})
	}
	// Without an effort the field is absent, so the server decides.
	body, err := encodePrompt(protocolChat, "m", "s", "p", "")
	if err != nil {
		t.Fatal(err)
	}
	requireJSON(t, body, `{"model":"m","messages":[{"role":"system","content":"s"},{"role":"user","content":"p"}],"max_completion_tokens":4096}`)
}

func TestAnswerText(t *testing.T) {
	for _, test := range []struct {
		name, protocol, answer, want string
		err                          error
	}{
		{"responses whole text", protocolResponses, `{"output_text":"a"}`, "a", nil},
		{"responses parts", protocolResponses, `{"output":[{"type":"reasoning"},{"content":[{"type":"output_text","text":"a"},{"type":"refusal","text":"no"},{"type":"output_text","text":"b"}]}]}`, "a\nb", nil},
		{"responses cut short", protocolResponses, `{"output_text":"a","incomplete_details":{"reason":"max_output_tokens"}}`, "", refusedOutputLimit},
		{"chat", protocolChat, `{"choices":[{"message":{"content":"a"},"finish_reason":"stop"}]}`, "a", nil},
		{"chat cut short", protocolChat, `{"choices":[{"message":{"content":"a"},"finish_reason":"length"}]}`, "", refusedOutputLimit},
		{"chat without choices", protocolChat, `{"choices":[]}`, "", nil},
		{"anthropic", protocolAnthropic, `{"content":[{"type":"thinking","text":"no"},{"type":"text","text":"a"}],"stop_reason":"end_turn"}`, "a", nil},
		{"anthropic cut short", protocolAnthropic, `{"content":[{"type":"text","text":"a"}],"stop_reason":"max_tokens"}`, "", refusedOutputLimit},
		{"fields of another type", protocolAnthropic, `{"content":"a"}`, "", nil},
		{"not JSON", protocolChat, `<html>`, "", refusedAnswerEncoding},
		{"protocol generation does not call", protocolGemini, `{}`, "", refusedProvider},
	} {
		if got, err := answerText(test.protocol, []byte(test.answer)); got != test.want || !errors.Is(err, test.err) {
			t.Errorf("%s = %q %v, want %q %v", test.name, got, err, test.want, test.err)
		}
	}
}

func TestWithoutFence(t *testing.T) {
	for value, want := range map[string]string{
		"plain":                   "plain",
		"```\na\n```":             "a\n",
		" ```go\r\n\ta\n```\n":    "\ta\n",
		"```a b\nx\n```":          "```a b\nx\n```",
		"```x```":                 "```x```",
		"```":                     "```",
		"```go\na\n```\nand more": "```go\na\n```\nand more",
	} {
		if got := withoutFence(value); got != want {
			t.Errorf("withoutFence(%q) = %q, want %q", value, got, want)
		}
	}
}
