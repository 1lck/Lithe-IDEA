package core

import (
	"context"
	"fmt"
)

// NavigationTargetClassification is Core's decision for a physical language-server jump target.
type NavigationTargetClassification string

const (
	NavigationTargetWorkspace        NavigationTargetClassification = "workspace"
	NavigationTargetExternalReadOnly NavigationTargetClassification = "externalReadOnly"
	NavigationTargetRejected         NavigationTargetClassification = "rejected"
)

// NavigationTargetClassificationRequest describes one physical jump target for
// lsp.classifyNavigationTarget. The host owns symlink resolution and path-to-language lookup.
type NavigationTargetClassificationRequest struct {
	Platform              string `json:"platform"`
	WorkspaceRoot         string `json:"workspaceRoot,omitempty"`
	ResolvedWorkspaceRoot string `json:"resolvedWorkspaceRoot,omitempty"`
	Path                  string `json:"path"`
	ResolvedPath          string `json:"resolvedPath,omitempty"`
	SourceLanguageID      string `json:"sourceLanguageID,omitempty"`
	LanguageID            string `json:"languageID,omitempty"`
	ResolvedLanguageID    string `json:"resolvedLanguageID,omitempty"`
	IsReadOnly            bool   `json:"isReadOnly,omitempty"`
}

// NavigationTargetClassificationResult is Core's classification and effective read-only state.
type NavigationTargetClassificationResult struct {
	Classification NavigationTargetClassification `json:"classification"`
	IsReadOnly     bool                           `json:"isReadOnly"`
}

// ClassifyNavigationTarget asks Core whether a physical language-server jump target belongs
// to the workspace, opens read-only outside the workspace, or must be rejected
// (lsp.classifyNavigationTarget). It computes purely over its payload and performs no filesystem I/O.
func (c *Client) ClassifyNavigationTarget(ctx context.Context, request NavigationTargetClassificationRequest) (NavigationTargetClassificationResult, error) {
	if request.Platform == "" {
		request.Platform = "auto"
	}
	var result NavigationTargetClassificationResult
	if err := c.Execute(ctx, "lsp.classifyNavigationTarget", request, &result); err != nil {
		return NavigationTargetClassificationResult{}, err
	}
	switch result.Classification {
	case NavigationTargetWorkspace, NavigationTargetExternalReadOnly, NavigationTargetRejected:
		return result, nil
	default:
		return NavigationTargetClassificationResult{}, newParseError("lsp.classifyNavigationTarget", fmt.Sprintf("unknown navigation target classification %q", result.Classification), "")
	}
}

// NavigationTarget is Core's zero-based line and UTF-16 column. A line-only
// request selects the content of the line instead of placing a caret.
type NavigationTarget struct {
	Line             int  `json:"line"`
	Column           int  `json:"column"`
	SelectsWholeLine bool `json:"selectsWholeLine"`
}

// ParseNavigationInput asks Core to validate and interpret a line:column input.
// A nil target means the input is invalid, not that the operation failed.
func (c *Client) ParseNavigationInput(ctx context.Context, input string) (*NavigationTarget, error) {
	var response struct {
		Target *NavigationTarget `json:"target"`
	}
	err := c.Execute(ctx, "editor.parseNavigationInput", struct {
		Text string `json:"text"`
	}{input}, &response)
	return response.Target, err
}

// DeclarationOrUsages asks Core whether a go-to-declaration gesture made at position in the
// document uri, whose definition answer is definitions, should show the usages of the
// declaration instead (lsp.declarationOrUsages). It is true when every definition is the
// gesture's own place: the caret is already on the declaration, as IntelliJ IDEA's Go to
// Declaration or Usages has it.
func (c *Client) DeclarationOrUsages(ctx context.Context, uri string, position PluginDocumentPosition, definitions []PluginSemanticLocation) (bool, error) {
	type place struct {
		URI   string              `json:"uri"`
		Range PluginDocumentRange `json:"range"`
	}
	places := make([]place, len(definitions))
	for i, definition := range definitions {
		places[i] = place{URI: definition.URI, Range: definition.Range}
	}
	var response struct {
		Action string `json:"action"`
	}
	err := c.Execute(ctx, "lsp.declarationOrUsages", struct {
		URI         string                 `json:"uri"`
		Position    PluginDocumentPosition `json:"position"`
		Definitions []place                `json:"definitions"`
	}{uri, position, places}, &response)
	return response.Action == "usages", err
}

// ImplementationOrDeclaration asks Core whether a go-to-implementation gesture made at position
// in the document uri, whose implementation answer is implementations, should open the symbol's
// declaration instead (lsp.implementationOrDeclaration). It is true when the answer is empty or
// is only the declaration whose header the gesture was made in, where showing the answer would
// leave the caret where it was.
func (c *Client) ImplementationOrDeclaration(ctx context.Context, uri string, position PluginDocumentPosition, implementations []PluginSemanticLocation) (bool, error) {
	type place struct {
		URI   string              `json:"uri"`
		Range PluginDocumentRange `json:"range"`
	}
	places := make([]place, len(implementations))
	for i, implementation := range implementations {
		places[i] = place{URI: implementation.URI, Range: implementation.Range}
	}
	var response struct {
		Action string `json:"action"`
	}
	err := c.Execute(ctx, "lsp.implementationOrDeclaration", struct {
		URI             string                 `json:"uri"`
		Position        PluginDocumentPosition `json:"position"`
		Implementations []place                `json:"implementations"`
	}{uri, position, places}, &response)
	return response.Action == "declaration", err
}
