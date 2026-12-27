package agents

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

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

// AnalyzeComposer finds the word around the caret and what its first character asks for. A caret that
// is not between two characters of text is in no word.
func AnalyzeComposer(text string, cursor int) ComposerAnalysis {
	none := ComposerAnalysis{ReplaceStart: cursor, ReplaceEnd: cursor}
	if cursor < 0 || cursor > len(text) || cursor < len(text) && !utf8.RuneStart(text[cursor]) {
		return none
	}
	word := text[:cursor]
	if at := strings.LastIndexFunc(word, unicode.IsSpace); at >= 0 {
		_, size := utf8.DecodeRuneInString(word[at:])
		word = word[at+size:]
	}
	trigger, size := utf8.DecodeRuneInString(word)
	var kind string
	switch trigger {
	case '/':
		kind = "command"
	case '$', '¥':
		kind = "resource"
	case '@':
		kind = "file"
	default:
		return none
	}
	end := len(text)
	if at := strings.IndexFunc(text[cursor:], unicode.IsSpace); at >= 0 {
		end = cursor + at
	}
	return ComposerAnalysis{Active: true, TriggerKind: &kind, ReplaceStart: cursor - len(word), ReplaceEnd: end, Query: word[size:]}
}

// ReconcileReferences keeps the references text still has as a word, each once.
func ReconcileReferences(text string, references []ComposerReference) []ComposerReference {
	type identity struct{ kind, id string }
	words, seen := strings.Fields(text), map[identity]bool{}
	kept := []ComposerReference{}
	for _, reference := range references {
		prefix, of := "$", identity{reference.Kind, reference.ID}
		if reference.Kind == "command" {
			prefix = "/"
		}
		if !seen[of] && slices.Contains(words, prefix+reference.Name) {
			seen[of] = true
			kept = append(kept, reference)
		}
	}
	return kept
}

func (c *Client) ComposerSuggest(ctx context.Context, request ComposerSuggestRequest) (ComposerSuggestResult, error) {
	var out ComposerSuggestResult
	err := c.core.Execute(ctx, "agents.composerSuggest", request, &out)
	return out, err
}

// Valid says whether an agent can offer the item.
func (i ComposerItem) Valid() bool {
	return ComposerReference{Kind: i.Kind, ID: i.ID, Name: i.Name}.Valid() &&
		len(i.Description) <= 1024 && len(i.ArgumentHint) <= 256 && len(i.Source) <= 64
}

// Valid says whether the name can be written as one word after a / or $.
func (r ComposerReference) Valid() bool {
	return slices.Contains([]string{"command", "skill", "mcp"}, r.Kind) && r.ID != "" && len(r.ID) <= 256 &&
		r.Name != "" && len(r.Name) <= 128 && r.Name[0] != '/' && r.Name[0] != '$' &&
		!strings.ContainsFunc(r.Name, func(letter rune) bool { return unicode.IsSpace(letter) || unicode.IsControl(letter) })
}
