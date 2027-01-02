package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// completionItems is Core's normalised completion list of a plugin. It keeps the LSP shape of the
// answer, so positions count in `character` and documentation has a kind, unlike the items of a
// language server's event.
type completionItems struct {
	Items []json.RawMessage `json:"items"`
}

type lspTextEdit struct {
	// Range is absent when the item offers Insert and Replace instead.
	Range   *lspRange `json:"range"`
	Insert  *lspRange `json:"insert"`
	NewText string    `json:"newText"`
}

type lspRange struct {
	Start lspPosition `json:"start"`
	End   lspPosition `json:"end"`
}

type lspPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

func (r lspRange) documentRange() core.PluginDocumentRange {
	return core.PluginDocumentRange{
		Start: core.PluginDocumentPosition{Line: r.Start.Line, UTF16Column: r.Start.Character},
		End:   core.PluginDocumentPosition{Line: r.End.Line, UTF16Column: r.End.Character},
	}
}

func (e lspTextEdit) textEdit() core.PluginTextEdit {
	edit := core.PluginTextEdit{NewText: e.NewText}
	switch {
	case e.Range != nil:
		edit.Range = e.Range.documentRange()
	case e.Insert != nil:
		edit.Range = e.Insert.documentRange()
	}
	return edit
}

// items are the candidates as the popup and the edit it applies take them.
func (c completionItems) items() ([]core.PluginSemanticCompletionItem, error) {
	items := make([]core.PluginSemanticCompletionItem, 0, len(c.Items))
	for _, raw := range c.Items {
		var wire struct {
			Label               string          `json:"label"`
			InsertText          string          `json:"insertText"`
			InsertTextFormat    int             `json:"insertTextFormat"`
			Kind                *int            `json:"kind"`
			Detail              string          `json:"detail"`
			SortText            string          `json:"sortText"`
			FilterText          string          `json:"filterText"`
			TextEdit            *lspTextEdit    `json:"textEdit"`
			AdditionalTextEdits []lspTextEdit   `json:"additionalTextEdits"`
			LabelDetails        json.RawMessage `json:"labelDetails"`
			Documentation       struct {
				Value string `json:"value"`
			} `json:"documentation"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			return nil, err
		}
		item := core.PluginSemanticCompletionItem{
			Label: wire.Label, InsertText: wire.InsertText, InsertTextFormat: wire.InsertTextFormat,
			Kind: wire.Kind, Detail: wire.Detail, Documentation: wire.Documentation.Value,
			SortText: wire.SortText, FilterText: wire.FilterText, LabelDetails: wire.LabelDetails,
		}
		if wire.TextEdit != nil {
			edit := wire.TextEdit.textEdit()
			item.TextEdit = &edit
		}
		for _, edit := range wire.AdditionalTextEdits {
			item.AdditionalTextEdits = append(item.AdditionalTextEdits, edit.textEdit())
		}
		items = append(items, item)
	}
	return items, nil
}

// DeclaredSnippets is the contributes.snippets of the enabled plugins.
type DeclaredSnippets struct {
	sources   []json.RawMessage
	languages map[string]bool
}

// Snippets collects the declared snippets, for SetSnippets.
func (snapshot InstalledSnapshot) Snippets() (*DeclaredSnippets, error) {
	declared := &DeclaredSnippets{languages: map[string]bool{}}
	var failures []error
	for _, plugin := range snapshot.catalog.Plugins {
		if len(plugin.Snippets) == 0 {
			continue
		}
		var served []struct {
			Languages []string `json:"languages"`
		}
		if err := json.Unmarshal(plugin.Snippets, &served); err != nil {
			failures = append(failures, err)
			continue
		}
		for _, snippet := range served {
			for _, language := range snippet.Languages {
				declared.languages[strings.ToLower(language)] = true
			}
		}
		declared.sources = append(declared.sources, plugin.Snippets)
	}
	return declared, errors.Join(failures...)
}

// SetSnippets offers these snippets, instead of the ones before, as completions.
func (s *Service) SetSnippets(declared *DeclaredSnippets) { s.snippets.Store(declared) }

func (s *Service) hasSnippets(languageID string) bool {
	if s == nil {
		return false
	}
	declared := s.snippets.Load()
	return declared != nil && declared.languages[strings.ToLower(languageID)]
}

// snippetCompletions asks Core for the declared snippets that fit what is typed before the caret.
func (s *Service) snippetCompletions(ctx context.Context, languageID string, line, column int, linePrefix string) ([]core.PluginSemanticCompletionItem, error) {
	if !s.hasSnippets(languageID) {
		return nil, nil
	}
	decoder, ok := s.kernel.(editorProviderDecoder)
	if !ok {
		return nil, errors.New("snippets need the Core that matches them")
	}
	decoded, err := decoder.DecodeEditorProviders(ctx, map[string]any{"kind": "snippetCompletions", "value": map[string]any{
		"languageID": languageID, "line": line, "character": column, "linePrefix": linePrefix,
		"sources": s.snippets.Load().sources,
	}})
	if err != nil {
		return nil, err
	}
	var offered completionItems
	if err := json.Unmarshal(decoded, &offered); err != nil {
		return nil, err
	}
	return offered.items()
}
