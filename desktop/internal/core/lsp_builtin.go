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
