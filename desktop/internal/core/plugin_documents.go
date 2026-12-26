package core

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
)

// PluginDocumentPosition is one position in a document: a zero-based LSP line
// and a zero-based UTF-16 code-unit column.
type PluginDocumentPosition struct {
	Line        int `json:"line"`
	UTF16Column int `json:"utf16Column"`
}

// PluginDocumentRange is a half-open range in a document.
type PluginDocumentRange struct {
	Start PluginDocumentPosition `json:"start"`
	End   PluginDocumentPosition `json:"end"`
}

// PluginTextChange is one LSP content change. A change without a range replaces
// the whole document.
type PluginTextChange struct {
	Range *PluginDocumentRange `json:"range,omitempty"`
	Text  string               `json:"text"`
}

// PluginDocumentSyncRequest opens a document or applies changes to one.
//
// Text and ContentChanges are both optional: sending changes without the full
// text keeps a large document off the wire for every keystroke, and Core replays
// them over the text it holds. Text that disagrees with the replay replaces the
// document instead.
type PluginDocumentSyncRequest struct {
	SessionID      string
	URI            string
	LanguageID     string
	Text           string
	ContentChanges []PluginTextChange
}

// PluginDocumentSync is Core's answer to one synchronization.
type PluginDocumentSync struct {
	// DocumentVersion is the version the session now holds. The first sync opens
	// the document at version 1 and later ones increase it.
	DocumentVersion int64 `json:"documentVersion"`
	// Changed is false when the text was already what the session held; the
	// version is preserved and no notification is sent.
	Changed bool `json:"changed"`
	// URI is the document identity the session resolved, which is what later
	// calls must use.
	URI string `json:"uri"`
}

// SyncPluginDocument opens a document in a session or applies changes to one.
func (c *Client) SyncPluginDocument(ctx context.Context, request PluginDocumentSyncRequest) (PluginDocumentSync, error) {
	body := struct {
		SessionID      string             `json:"sessionId"`
		URI            string             `json:"uri"`
		LanguageID     string             `json:"languageId"`
		Text           string             `json:"text,omitempty"`
		ContentChanges []PluginTextChange `json:"contentChanges,omitempty"`
	}{request.SessionID, request.URI, request.LanguageID, request.Text, request.ContentChanges}
	var response PluginDocumentSync
	if err := c.Execute(ctx, "lsp.syncDocument", body, &response); err != nil {
		return PluginDocumentSync{}, err
	}
	return response, nil
}

// SavePluginDocument reports a confirmed disk save with the exact text that was
// written. sent is false when the session holds no ready document for the URI or
// newer edits superseded the snapshot, which is not an error.
func (c *Client) SavePluginDocument(ctx context.Context, session, uri, text string) (sent bool, err error) {
	var response struct {
		Sent bool `json:"sent"`
	}
	if err := c.Execute(ctx, "lsp.saveDocument", struct {
		SessionID string `json:"sessionId"`
		URI       string `json:"uri"`
		Text      string `json:"text"`
	}{session, uri, text}, &response); err != nil {
		return false, err
	}
	return response.Sent, nil
}

// ClosePluginDocument closes a document in a session and clears its diagnostics.
func (c *Client) ClosePluginDocument(ctx context.Context, session, uri string) error {
	return c.Execute(ctx, "lsp.closeDocument", struct {
		SessionID string `json:"sessionId"`
		URI       string `json:"uri"`
	}{session, uri}, nil)
}

// PluginWorkspaceFileChangeKind names the filesystem transition forwarded to a
// language server through workspace/didChangeWatchedFiles.
type PluginWorkspaceFileChangeKind string

const (
	// PluginWorkspaceFileCreated reports a created file (LSP event type 1).
	PluginWorkspaceFileCreated PluginWorkspaceFileChangeKind = "created"
	// PluginWorkspaceFileChanged reports a modified file (LSP event type 2).
	PluginWorkspaceFileChanged PluginWorkspaceFileChangeKind = "changed"
	// PluginWorkspaceFileDeleted reports a deleted file (LSP event type 3).
	PluginWorkspaceFileDeleted PluginWorkspaceFileChangeKind = "deleted"
)

// PluginWorkspaceFileChange is one external file transition reported to Core's
// lsp.workspaceFilesChanged command. Set either URI or Path (never both); when
// Path is set, Core resolves it to a document URI using Platform (default "auto").
type PluginWorkspaceFileChange struct {
	URI      string
	Path     string
	Platform string
	Kind     PluginWorkspaceFileChangeKind
}

// MarshalJSON encodes uri as either an explicit URI string or a native path
// descriptor while rejecting ambiguous entries that specify both.
func (c PluginWorkspaceFileChange) MarshalJSON() ([]byte, error) {
	if c.URI != "" && c.Path != "" {
		return nil, errors.New("core: workspace file change cannot set both URI and Path")
	}
	if c.Path != "" {
		platform := c.Platform
		if platform == "" {
			platform = "auto"
		}
		return json.Marshal(struct {
			URI  NativeDocumentPath            `json:"uri"`
			Kind PluginWorkspaceFileChangeKind `json:"kind"`
		}{
			URI:  NativeDocumentPath{Path: c.Path, Platform: platform},
			Kind: c.Kind,
		})
	}
	return json.Marshal(struct {
		URI  string                        `json:"uri"`
		Kind PluginWorkspaceFileChangeKind `json:"kind"`
	}{
		URI:  c.URI,
		Kind: c.Kind,
	})
}

// NotifyPluginWorkspaceFilesChanged forwards ordered workspace file changes to
// one language-server session as workspace/didChangeWatchedFiles. Empty batches
// return immediately without calling Core.
func (c *Client) NotifyPluginWorkspaceFilesChanged(ctx context.Context, session string, changes []PluginWorkspaceFileChange) error {
	if len(changes) == 0 {
		return nil
	}
	return c.Execute(ctx, "lsp.workspaceFilesChanged", struct {
		SessionID string                      `json:"sessionId"`
		Changes   []PluginWorkspaceFileChange `json:"changes"`
	}{session, nonNil(changes)}, nil)
}

// PluginSemanticRequest is one typed semantic request. Operation is the contract's
// operation name rather than a raw LSP method, so Core decides which server
// feature answers it.
type PluginSemanticRequest struct {
	SessionID            string
	Operation            string
	URI                  string
	Position             *PluginDocumentPosition
	Diagnostics          []PluginDiagnostic
	CodeActionContext    json.RawMessage
	CompletionContext    json.RawMessage
	CompletionItem       json.RawMessage
	SignatureHelpContext json.RawMessage
	CodeAction           json.RawMessage
	InlayHint            json.RawMessage
	// NewName is the rename operation's replacement identifier.
	NewName string
	// Range is the range rangeFormatting, codeActions or inlayHints covers.
	Range *PluginDocumentRange
	// FormattingOptions is optional for formatting and rangeFormatting; Core fills unset
	// fields with its defaults.
	FormattingOptions *FormattingOptions
	// OperationID lets the caller register for the answer before the request is
	// sent; Core generates one when empty.
	OperationID string
	// Command is the executeCommand operation's `{command, arguments}` payload.
	Command json.RawMessage
	// Query is the workspaceSymbols operation's search text; the URI is empty for it.
	Query string
	// IncludeDeclaration is the references operation's LSP includeDeclaration; nil keeps Core's
	// default, true. The usages shown from a declaration set it to false.
	IncludeDeclaration *bool
}

// FormattingOptions is the LSP FormattingOptions Core accepts on formatting and
// rangeFormatting. TabSize must be 1-1024; a nil boolean keeps Core's default.
type FormattingOptions struct {
	TabSize                int   `json:"tabSize"`
	InsertSpaces           bool  `json:"insertSpaces"`
	TrimTrailingWhitespace *bool `json:"trimTrailingWhitespace,omitempty"`
	InsertFinalNewline     *bool `json:"insertFinalNewline,omitempty"`
	TrimFinalNewlines      *bool `json:"trimFinalNewlines,omitempty"`
}

// PluginDocumentURI asks Core to convert a native absolute path into the
// canonical file URI a session uses. Core owns the platform differences and
// percent-encoding; the host must not spell a file URI itself.
func (c *Client) PluginDocumentURI(ctx context.Context, path, platform string) (string, error) {
	if platform == "" {
		platform = "auto"
	}
	var response struct {
		URI string `json:"uri"`
	}
	if err := c.Execute(ctx, "lsp.documentUri", struct {
		Path     string `json:"path"`
		Platform string `json:"platform"`
	}{path, platform}, &response); err != nil {
		return "", err
	}
	return response.URI, nil
}

// documentPathBatch is how many URIs one lsp.documentPath request carries. Core refuses a larger
// request, so a longer list is answered in several calls.
const documentPathBatch = 1024

// DocumentPathPlatform is the path syntax Core resolves document URIs with on this host.
func DocumentPathPlatform() string {
	if runtime.GOOS == "windows" {
		return "windows"
	}
	return "posix"
}

// PluginDocumentPaths has Core resolve file URIs into the native absolute paths of platform.
// Core owns the rule; the host only opens what it answers. The answer has one entry per URI, in
// the same order, and a nil entry is a URI that names no local file there.
func (c *Client) PluginDocumentPaths(ctx context.Context, uris []string, platform string) ([]*string, error) {
	if len(uris) == 0 {
		return []*string{}, nil
	}
	paths := make([]*string, 0, len(uris))
	for start := 0; start < len(uris); start += documentPathBatch {
		end := min(start+documentPathBatch, len(uris))
		var response struct {
			Paths []*string `json:"paths"`
		}
		if err := c.Execute(ctx, "lsp.documentPath", struct {
			URIs     []string `json:"uris"`
			Platform string   `json:"platform"`
		}{uris[start:end], platform}, &response); err != nil {
			return nil, err
		}
		if len(response.Paths) != end-start {
			return nil, newParseError("lsp.documentPath", "core answered another number of paths than URIs", "")
		}
		paths = append(paths, response.Paths...)
	}
	return paths, nil
}

// pluginSemanticBody is the lsp.request payload.
type pluginSemanticBody struct {
	SessionID            string                  `json:"sessionId"`
	Operation            string                  `json:"operation"`
	URI                  string                  `json:"uri,omitempty"`
	Position             *PluginDocumentPosition `json:"position,omitempty"`
	Diagnostics          []PluginDiagnostic      `json:"diagnostics,omitempty"`
	CodeActionContext    json.RawMessage         `json:"codeActionContext,omitempty"`
	CompletionContext    json.RawMessage         `json:"completionContext,omitempty"`
	CompletionItem       json.RawMessage         `json:"completionItem,omitempty"`
	SignatureHelpContext json.RawMessage         `json:"signatureHelpContext,omitempty"`
	CodeAction           json.RawMessage         `json:"codeAction,omitempty"`
	InlayHint            json.RawMessage         `json:"inlayHint,omitempty"`
	NewName              string                  `json:"newName,omitempty"`
	Range                *PluginDocumentRange    `json:"range,omitempty"`
	FormattingOptions    *FormattingOptions      `json:"formattingOptions,omitempty"`
	OperationID          string                  `json:"operationId,omitempty"`
	Command              json.RawMessage         `json:"command,omitempty"`
	Query                string                  `json:"query,omitempty"`
	IncludeDeclaration   *bool                   `json:"includeDeclaration,omitempty"`
}

// RequestPluginSemantics submits a semantic request and returns Core's opaque
// operation ID. Completion and results arrive in the session's ordered events.
func (c *Client) RequestPluginSemantics(ctx context.Context, request PluginSemanticRequest) (string, error) {
	body := pluginSemanticBody{
		SessionID: request.SessionID, Operation: request.Operation, URI: request.URI,
		Position: request.Position, Diagnostics: request.Diagnostics,
		CodeActionContext: request.CodeActionContext, CompletionContext: request.CompletionContext,
		CompletionItem:       request.CompletionItem,
		SignatureHelpContext: request.SignatureHelpContext, CodeAction: request.CodeAction,
		InlayHint: request.InlayHint, NewName: request.NewName,
		Range: request.Range, FormattingOptions: request.FormattingOptions,
		OperationID: request.OperationID, Command: request.Command, Query: request.Query,
		IncludeDeclaration: request.IncludeDeclaration,
	}
	var response struct {
		OperationID string `json:"operationId"`
	}
	if err := c.Execute(ctx, "lsp.request", body, &response); err != nil {
		return "", err
	}
	return response.OperationID, nil
}

// PluginDocumentIdentity places a server document in its workspace. Path uses
// native separators; RelativePath is Core's slash-separated display identity.
type PluginDocumentIdentity struct {
	Path         string `json:"path"`
	RelativePath string `json:"relativePath"`
}

// ResolvePluginDocumentIdentity delegates URI parsing and lexical containment to
// Core. A nil document is an expected outside/unsupported identity, not an error.
func (c *Client) ResolvePluginDocumentIdentity(ctx context.Context, root, input, platform string) (*PluginDocumentIdentity, error) {
	var response struct {
		Document *PluginDocumentIdentity `json:"document"`
	}
	err := c.Execute(ctx, "lsp.documentIdentity", struct {
		WorkspaceRoot string `json:"workspaceRoot"`
		Input         string `json:"input"`
		Platform      string `json:"platform"`
	}{root, input, platform}, &response)
	return response.Document, err
}
