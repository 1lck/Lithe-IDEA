package core

import (
	"context"
	"slices"
)

const (
	maxKeymapContextKeys     = 12
	maxKeymapContextKeyBytes = 4096
)

// KeymapParsedContext is the portable truth table returned by keymap.parseContext.
// Keys are sorted in ascending ASCII order and Values has length 1<<len(Keys),
// with Keys[0] supplying the least significant bit of the lookup index.
type KeymapParsedContext struct {
	Keys   []string `json:"keys"`
	Values []bool   `json:"values"`
}

func keymapContextKeyCharValid(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_' || b == '.'
}

// Valid reports whether p satisfies Core's canonical compiled-table invariants.
func (p KeymapParsedContext) Valid() bool {
	if len(p.Keys) > maxKeymapContextKeys || len(p.Values) != 1<<len(p.Keys) {
		return false
	}
	for i, key := range p.Keys {
		if len(key) == 0 || len(key) > maxKeymapContextKeyBytes {
			return false
		}
		if i > 0 && p.Keys[i-1] >= key {
			return false
		}
		for j := 0; j < len(key); j++ {
			if !keymapContextKeyCharValid(key[j]) {
				return false
			}
		}
	}
	return true
}

// Match evaluates a validated truth table synchronously using lookup for each key.
// It returns ok=false when the table shape is invalid so callers can fail closed.
func (p KeymapParsedContext) Match(lookup func(key string) bool) (matches bool, ok bool) {
	if len(p.Keys) > maxKeymapContextKeys || len(p.Values) != 1<<len(p.Keys) {
		return false, false
	}
	index := 0
	if lookup != nil {
		for bit, key := range p.Keys {
			if lookup(key) {
				index |= 1 << bit
			}
		}
	}
	return p.Values[index], true
}

// IsConstantTrue reports whether p is valid and evaluates to true for every key assignment.
func (p KeymapParsedContext) IsConstantTrue() bool {
	return p.Valid() && !slices.Contains(p.Values, false)
}

// KeymapContextError is a syntax or budget diagnostic reported by keymap.parseContext.
// ByteOffset is a zero-based UTF-8 byte offset in the original expression.
type KeymapContextError struct {
	Code       string `json:"code"`
	ByteOffset int    `json:"byteOffset"`
}

// KeymapParseContextResponse contains either a compiled truth table or a diagnostic.
// Exactly one of Parsed and Error is non-nil on valid Core responses.
type KeymapParseContextResponse struct {
	Parsed *KeymapParsedContext `json:"parsed"`
	Error  *KeymapContextError  `json:"error"`
}

// ParseKeymapContext compiles a bounded boolean shortcut context expression via Core's
// pure payload command keymap.parseContext.
func (c *Client) ParseKeymapContext(ctx context.Context, expression string) (KeymapParseContextResponse, error) {
	const command = "keymap.parseContext"
	var response KeymapParseContextResponse
	err := c.Execute(ctx, command, struct {
		Expression string `json:"expression"`
	}{Expression: expression}, &response)
	if err != nil {
		return KeymapParseContextResponse{}, err
	}
	if (response.Parsed == nil) == (response.Error == nil) {
		return KeymapParseContextResponse{}, newParseError(command, "keymap.parseContext returned an invalid response shape", "")
	}
	if response.Parsed != nil {
		response.Parsed.Keys = nonNil(response.Parsed.Keys)
		response.Parsed.Values = nonNil(response.Parsed.Values)
		if !response.Parsed.Valid() {
			return KeymapParseContextResponse{}, newParseError(command, "keymap.parseContext returned an invalid truth table", "")
		}
	}
	if response.Error != nil {
		if response.Error.Code == "" || response.Error.ByteOffset < 0 {
			return KeymapParseContextResponse{}, newParseError(command, "keymap.parseContext returned an invalid diagnostic", "")
		}
	}
	return response, nil
}

// EvaluateKeymapContext evaluates a precompiled truth table via Core's pure payload command
// keymap.evaluateContext. Malformed tables are forwarded so Core rejects them with invalid_request.
func (c *Client) EvaluateKeymapContext(ctx context.Context, parsed KeymapParsedContext, values map[string]bool) (bool, error) {
	const command = "keymap.evaluateContext"
	if values == nil {
		values = map[string]bool{}
	}
	payload := struct {
		Parsed  KeymapParsedContext `json:"parsed"`
		Context map[string]bool     `json:"context"`
	}{
		Parsed: KeymapParsedContext{
			Keys:   nonNil(slices.Clone(parsed.Keys)),
			Values: nonNil(slices.Clone(parsed.Values)),
		},
		Context: values,
	}
	var response struct {
		Matches bool `json:"matches"`
	}
	if err := c.Execute(ctx, command, payload, &response); err != nil {
		return false, err
	}
	return response.Matches, nil
}
