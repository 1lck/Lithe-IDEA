package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// ToolchainConsumerPreferenceSource names the scope that supplied or forwarded
// a resolved consumer tool preference.
type ToolchainConsumerPreferenceSource struct {
	Kind      string  `json:"kind"`
	Directory string  `json:"directory,omitempty"`
	Consumer  *string `json:"consumer,omitempty"`
}

// ToolchainConsumerPreferenceRequest is the payload of
// toolchains.resolveConsumerPreferences.
type ToolchainConsumerPreferenceRequest struct {
	Document  json.RawMessage `json:"document"`
	Directory string          `json:"directory"`
	Consumer  string          `json:"consumer,omitempty"`
	Tool      string          `json:"tool"`
	Fixed     *ToolchainFixed `json:"fixed,omitempty"`
}

// ToolchainConsumerPreferences is the resolved inert input returned by
// toolchains.resolveConsumerPreferences without native I/O or launch authority.
type ToolchainConsumerPreferences struct {
	Fixed       *ToolchainFixed                     `json:"fixed"`
	Source      ToolchainConsumerPreferenceSource   `json:"source"`
	Inheritance []ToolchainConsumerPreferenceSource `json:"inheritance"`
	Stored      json.RawMessage                     `json:"stored"`
}

func validPreferenceSourceKind(kind string) bool {
	switch kind {
	case "run", "consumer", "directory", "workspace", "automatic":
		return true
	}
	return false
}

func validPreferenceInheritanceKind(kind string) bool {
	switch kind {
	case "consumer", "directory", "workspace":
		return true
	}
	return false
}

// ToolchainConsumerPreferenceValue is the value written by
// toolchains.editConsumerPreferences. Set either Fixed or Inherit, never both.
// Passing a nil *ToolchainConsumerPreferenceValue removes only that scope's
// override (encoded on the wire as `"value": null`).
type ToolchainConsumerPreferenceValue struct {
	Fixed   *ToolchainFixed
	Inherit string
}

// MarshalJSON encodes Fixed as a fixed selection object and Inherit as
// {"inherit": ...}, rejecting ambiguous values before crossing the C ABI.
func (v ToolchainConsumerPreferenceValue) MarshalJSON() ([]byte, error) {
	if v.Fixed != nil && v.Inherit != "" {
		return nil, errors.New("toolchain consumer preference value cannot set both fixed and inherit")
	}
	if v.Fixed != nil {
		return json.Marshal(v.Fixed)
	}
	if v.Inherit != "" {
		return json.Marshal(struct {
			Inherit string `json:"inherit"`
		}{Inherit: v.Inherit})
	}
	return []byte("{}"), nil
}

// ToolchainConsumerPreferenceEditRequest is the payload of
// toolchains.editConsumerPreferences. Value intentionally omits omitempty so
// nil serializes as explicit `"value": null` to reset that scope.
type ToolchainConsumerPreferenceEditRequest struct {
	Document  json.RawMessage                   `json:"document"`
	Directory string                            `json:"directory"`
	Consumer  string                            `json:"consumer,omitempty"`
	Tool      string                            `json:"tool"`
	Value     *ToolchainConsumerPreferenceValue `json:"value"`
}

// ToolchainConsumerPreferenceEdit is the validated document and resolved
// preference returned by toolchains.editConsumerPreferences.
type ToolchainConsumerPreferenceEdit struct {
	Document    json.RawMessage
	Preferences ToolchainConsumerPreferences
}

func validateConsumerPreferences(command string, raw json.RawMessage) (ToolchainConsumerPreferences, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return ToolchainConsumerPreferences{}, newParseError(command, command+" returned no preferences", "")
	}
	var preferences ToolchainConsumerPreferences
	if err := json.Unmarshal(raw, &preferences); err != nil {
		return ToolchainConsumerPreferences{}, newParseError(command, command+" returned invalid preferences", err.Error())
	}
	if !validPreferenceSourceKind(preferences.Source.Kind) {
		return ToolchainConsumerPreferences{}, newParseError(command, fmt.Sprintf("%s returned invalid source kind %q", command, preferences.Source.Kind), "")
	}
	if preferences.Fixed != nil && (preferences.Fixed.Home != "") == (preferences.Fixed.Executable != "") {
		return ToolchainConsumerPreferences{}, newParseError(command, command+" returned an invalid fixed selection", "")
	}
	for i, step := range preferences.Inheritance {
		if !validPreferenceInheritanceKind(step.Kind) {
			return ToolchainConsumerPreferences{}, newParseError(command, fmt.Sprintf("%s returned invalid inheritance kind %q at index %d", command, step.Kind, i), "")
		}
	}
	preferences.Inheritance = nonNil(preferences.Inheritance)
	if len(bytes.TrimSpace(preferences.Stored)) == 0 {
		preferences.Stored = json.RawMessage("null")
	}
	return preferences, nil
}

// ResolveToolchainConsumerPreferences delegates consumer-scoped tool preference
// resolution and symbolic workspace inheritance to Rust Core's pure payload
// command toolchains.resolveConsumerPreferences.
func (c *Client) ResolveToolchainConsumerPreferences(ctx context.Context, request ToolchainConsumerPreferenceRequest) (ToolchainConsumerPreferences, error) {
	const command = "toolchains.resolveConsumerPreferences"
	doc := request.Document
	if len(bytes.TrimSpace(doc)) == 0 {
		doc = json.RawMessage("null")
	}
	payload := ToolchainConsumerPreferenceRequest{
		Document:  doc,
		Directory: request.Directory,
		Consumer:  request.Consumer,
		Tool:      request.Tool,
		Fixed:     request.Fixed,
	}
	var result toolchainOutcome
	if err := c.Execute(ctx, command, payload, &result); err != nil {
		return ToolchainConsumerPreferences{}, err
	}
	if err := result.failure(command); err != nil {
		return ToolchainConsumerPreferences{}, err
	}
	return validateConsumerPreferences(command, result.Preferences)
}

// EditToolchainConsumerPreferences delegates editing or resetting one exact
// consumer/directory tool preference to Rust Core's pure payload command
// toolchains.editConsumerPreferences without performing native writes.
func (c *Client) EditToolchainConsumerPreferences(ctx context.Context, request ToolchainConsumerPreferenceEditRequest) (ToolchainConsumerPreferenceEdit, error) {
	const command = "toolchains.editConsumerPreferences"
	doc := request.Document
	if len(bytes.TrimSpace(doc)) == 0 {
		doc = json.RawMessage("null")
	}
	payload := ToolchainConsumerPreferenceEditRequest{
		Document:  doc,
		Directory: request.Directory,
		Consumer:  request.Consumer,
		Tool:      request.Tool,
		Value:     request.Value,
	}
	var result toolchainOutcome
	if err := c.Execute(ctx, command, payload, &result); err != nil {
		return ToolchainConsumerPreferenceEdit{}, err
	}
	if err := result.failure(command); err != nil {
		return ToolchainConsumerPreferenceEdit{}, err
	}
	if len(bytes.TrimSpace(result.Edit)) == 0 {
		return ToolchainConsumerPreferenceEdit{}, newParseError(command, "toolchains.editConsumerPreferences returned no edit", "")
	}
	var edit struct {
		Document    json.RawMessage `json:"document"`
		Preferences json.RawMessage `json:"preferences"`
	}
	if err := json.Unmarshal(result.Edit, &edit); err != nil {
		return ToolchainConsumerPreferenceEdit{}, newParseError(command, "toolchains.editConsumerPreferences returned invalid edit", err.Error())
	}
	if trimmed := bytes.TrimSpace(edit.Document); len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return ToolchainConsumerPreferenceEdit{}, newParseError(command, "toolchains.editConsumerPreferences returned invalid document", "")
	}
	preferences, err := validateConsumerPreferences(command, edit.Preferences)
	if err != nil {
		return ToolchainConsumerPreferenceEdit{}, err
	}
	return ToolchainConsumerPreferenceEdit{
		Document:    edit.Document,
		Preferences: preferences,
	}, nil
}
