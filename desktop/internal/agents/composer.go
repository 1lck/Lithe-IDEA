package agents

import "context"

// ComposerItem is a CLI or library candidate. Identity and display metadata are
// opaque; the desktop presents Core's ranking without interpreting the source.
type ComposerItem struct {
	Kind         string `json:"kind"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	ArgumentHint string `json:"argumentHint,omitempty"`
	Source       string `json:"source,omitempty"`
}

type ComposerReference struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ComposerAnalysis positions, like match spans, are UTF-8 bytes, end exclusive.
type ComposerAnalysis struct {
	Active       bool    `json:"active"`
	TriggerKind  *string `json:"triggerKind"`
	ReplaceStart int     `json:"replaceStart"`
	ReplaceEnd   int     `json:"replaceEnd"`
	Query        string  `json:"query"`
}

type ComposerSuggestion struct {
	ComposerItem
	MatchSpans [][2]int `json:"matchSpans"`
	InsertText string   `json:"insertText"`
}

type ComposerSuggestRequest struct {
	Text    string `json:"text"`
	Cursor  int    `json:"cursor"`
	Session string `json:"session,omitempty"`
	Agent   string `json:"agent,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

type ComposerSuggestResult struct {
	Analysis ComposerAnalysis     `json:"analysis"`
	Source   string               `json:"source"`
	Items    []ComposerSuggestion `json:"items"`
}

func (c *Client) ComposerAnalyze(ctx context.Context, text string, cursor int) (ComposerAnalysis, error) {
	var out ComposerAnalysis
	err := c.core.Execute(ctx, "agents.composerAnalyze", map[string]any{"text": text, "cursor": cursor}, &out)
	return out, err
}

func (c *Client) ComposerSuggest(ctx context.Context, request ComposerSuggestRequest) (ComposerSuggestResult, error) {
	var out ComposerSuggestResult
	err := c.core.Execute(ctx, "agents.composerSuggest", request, &out)
	return out, err
}

func (c *Client) ComposerReconcile(ctx context.Context, text string, references []ComposerReference) ([]ComposerReference, error) {
	if references == nil {
		references = []ComposerReference{}
	}
	var out struct {
		References []ComposerReference `json:"references"`
	}
	err := c.core.Execute(ctx, "agents.composerReconcile", map[string]any{"text": text, "references": references}, &out)
	return out.References, err
}
