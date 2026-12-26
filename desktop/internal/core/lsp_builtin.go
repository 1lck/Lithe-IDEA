package core

import "context"

// BuiltinCompletionDefaultDetail is the English detail sentinel returned by Rust
// Core's lsp.builtinCompletions command (rust/crates/text/src/symbols.rs) so the
// host can localize it through shared/i18n without duplicating the literal.
const BuiltinCompletionDefaultDetail = "Current file symbol"

// LspBuiltinCompletionRequest asks Core for prefix-matching identifier completions
// from a single in-memory document snapshot when no language server is available.
type LspBuiltinCompletionRequest struct {
	FilePath string                 `json:"filePath"`
	Text     string                 `json:"text"`
	Position PluginDocumentPosition `json:"position"`
}

// BuiltinCompletions invokes Core's pure payload command lsp.builtinCompletions.
// Core returns at most 80 deterministically ordered items with replacement ranges
// in zero-based UTF-16 coordinates and excludes keywords and exact prefix matches.
func (c *Client) BuiltinCompletions(ctx context.Context, request LspBuiltinCompletionRequest) ([]PluginSemanticCompletionItem, error) {
	var response struct {
		Items []PluginSemanticCompletionItem `json:"items"`
	}
	if err := c.Execute(ctx, "lsp.builtinCompletions", request, &response); err != nil {
		return nil, err
	}
	return nonNil(response.Items), nil
}

// LspBuiltinHoverRequest asks Core for lightweight current-symbol hover text
// from a single in-memory document snapshot when no language server is available.
type LspBuiltinHoverRequest struct {
	FilePath string                 `json:"filePath"`
	Text     string                 `json:"text"`
	Position PluginDocumentPosition `json:"position"`
}

// BuiltinHover invokes Core's pure payload command lsp.builtinHover.
// Core returns nil when the cursor is not on an identifier or rests on a
// language keyword, and otherwise returns Markdown containing the identifier
// together with its zero-based UTF-16 range.
func (c *Client) BuiltinHover(ctx context.Context, request LspBuiltinHoverRequest) (*PluginSemanticHover, error) {
	var response struct {
		Hover *PluginSemanticHover `json:"hover"`
	}
	if err := c.Execute(ctx, "lsp.builtinHover", request, &response); err != nil {
		return nil, err
	}
	return response.Hover, nil
}

// LspBuiltinNavigationRequest asks Core for lightweight current-file navigation
// locations (definition, declaration, typeDefinition, implementation, or references)
// from a single in-memory document snapshot when no language server is available.
type LspBuiltinNavigationRequest struct {
	FilePath string                 `json:"filePath"`
	Text     string                 `json:"text"`
	Position PluginDocumentPosition `json:"position"`
	Method   string                 `json:"method"`
}

// BuiltinNavigation invokes Core's pure payload command lsp.builtinNavigation.
// Core returns at most 200 current-file identifier occurrences in document order:
// textDocument/definition, textDocument/declaration, and textDocument/typeDefinition
// prefer declaration-looking occurrences; textDocument/implementation excludes the
// occurrence at the cursor; other methods (such as textDocument/references) return
// every matching occurrence. Returns an empty non-nil slice when the cursor is not
// on an identifier or rests on a language keyword.
func (c *Client) BuiltinNavigation(ctx context.Context, request LspBuiltinNavigationRequest) ([]PluginSemanticLocation, error) {
	var response struct {
		Locations []PluginSemanticLocation `json:"locations"`
	}
	if err := c.Execute(ctx, "lsp.builtinNavigation", request, &response); err != nil {
		return nil, err
	}
	return nonNil(response.Locations), nil
}
