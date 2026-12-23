package core

import (
	"bytes"
	"context"
	"encoding/json"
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
	if len(result.Preferences) == 0 {
		return ToolchainConsumerPreferences{}, newParseError(command, "toolchains.resolveConsumerPreferences returned no preferences", "")
	}
	var preferences ToolchainConsumerPreferences
	if err := json.Unmarshal(result.Preferences, &preferences); err != nil {
		return ToolchainConsumerPreferences{}, newParseError(command, "toolchains.resolveConsumerPreferences returned invalid preferences", err.Error())
	}
	if !validPreferenceSourceKind(preferences.Source.Kind) {
		return ToolchainConsumerPreferences{}, newParseError(command, fmt.Sprintf("toolchains.resolveConsumerPreferences returned invalid source kind %q", preferences.Source.Kind), "")
	}
	if preferences.Fixed != nil && (preferences.Fixed.Home != "") == (preferences.Fixed.Executable != "") {
		return ToolchainConsumerPreferences{}, newParseError(command, "toolchains.resolveConsumerPreferences returned an invalid fixed selection", "")
	}
	for i, step := range preferences.Inheritance {
		if !validPreferenceInheritanceKind(step.Kind) {
			return ToolchainConsumerPreferences{}, newParseError(command, fmt.Sprintf("toolchains.resolveConsumerPreferences returned invalid inheritance kind %q at index %d", step.Kind, i), "")
		}
	}
	preferences.Inheritance = nonNil(preferences.Inheritance)
	if len(bytes.TrimSpace(preferences.Stored)) == 0 {
		preferences.Stored = json.RawMessage("null")
	}
	return preferences, nil
}
