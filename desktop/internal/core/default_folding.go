package core

import "context"

// DefaultFoldingRequest asks Core which folding ranges a newly opened document collapses by
// default (editor.folding.defaultCollapsed). Ranges and Symbols are passed as the language server
// or plugin reported them, without filtering: Core classifies them with the LSP range kinds,
// start positions and symbol kinds alone.
type DefaultFoldingRequest struct {
	// Ranges are the document's folding ranges; never nil.
	Ranges []FoldingRange `json:"ranges"`
	// Symbols is the document symbol tree; nil when there is none, which leaves only imports.
	Symbols     []DocumentSymbol          `json:"symbols"`
	Preferences DefaultFoldingPreferences `json:"preferences"`
	// VisibleLines are the zero-based lines no collapsed range may hide: those of the carets and
	// the selection anchors.
	VisibleLines []int `json:"visibleLines,omitempty"`
}

// DefaultFoldingPreferences are the effective default-folding choices of EditorPreferences.
type DefaultFoldingPreferences struct {
	FoldImportsByDefault          bool `json:"foldImportsByDefault"`
	FoldMethodsByDefault          bool `json:"foldMethodsByDefault"`
	FoldNestedTypesByDefault      bool `json:"foldNestedTypesByDefault"`
	FoldTypesInFunctionsByDefault bool `json:"foldTypesInFunctionsByDefault"`
}

// DefaultFoldingPreferencesOf takes the default-folding choices out of resolved preferences.
func DefaultFoldingPreferencesOf(p EditorPreferences) DefaultFoldingPreferences {
	return DefaultFoldingPreferences{
		FoldImportsByDefault:          p.FoldImportsByDefault,
		FoldMethodsByDefault:          p.FoldMethodsByDefault,
		FoldNestedTypesByDefault:      p.FoldNestedTypesByDefault,
		FoldTypesInFunctionsByDefault: p.FoldTypesInFunctionsByDefault,
	}
}

// Any reports whether at least one category is chosen.
func (p DefaultFoldingPreferences) Any() bool {
	return p.FoldImportsByDefault || p.WantsSymbols()
}

// WantsSymbols reports whether a chosen category needs the document symbols: every one but
// imports does.
func (p DefaultFoldingPreferences) WantsSymbols() bool {
	return p.FoldMethodsByDefault || p.FoldNestedTypesByDefault || p.FoldTypesInFunctionsByDefault
}

// DefaultFold is one range to collapse, exactly as it appeared in the request.
type DefaultFold struct {
	StartLine int `json:"startLine"`
	EndLine   int `json:"endLine"`
}

// DefaultCollapsedFolds returns the ranges to collapse, ordered by first line, at most one per
// first line.
func (c *Client) DefaultCollapsedFolds(ctx context.Context, request DefaultFoldingRequest) ([]DefaultFold, error) {
	if request.Ranges == nil {
		request.Ranges = []FoldingRange{}
	}
	var result struct {
		Folds []DefaultFold `json:"folds"`
	}
	err := c.Execute(ctx, "editor.folding.defaultCollapsed", request, &result)
	return result.Folds, err
}
