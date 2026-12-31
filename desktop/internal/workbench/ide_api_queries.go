package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/winpath"
)

const (
	ideDiagnostics = "lithe_diagnostics"
	ideDefinition  = "lithe_definition"
	ideReferences  = "lithe_references"
	// Bound native storage reads before crossing the ABI. Core separately caps
	// the encoded response, whose escaped size depends on the upstream text.
	ideDiagnosticFieldBytes = 4096
)

// An older Core rejects the entire connection if any tool is unknown. Only
// advertise implemented queries that the linked catalog can validate.
func ideAPIExposureForCatalog(catalog core.IDEHostCatalogResult) ([]core.IDEToolExposure, error) {
	exposure := ideAPIToolExposure()
	for _, raw := range catalog.Tools {
		var tool struct{ Name string }
		if err := json.Unmarshal(raw, &tool); err != nil {
			return nil, err
		}
		switch tool.Name {
		case ideDiagnostics, ideDefinition, ideReferences:
			exposure = append(exposure, core.IDEToolExposure{Name: tool.Name})
		}
	}
	return exposure, nil
}

// The helper gets Core's projection of these observations, never native keys,
// editor snapshots, raw language-server events or the project root.
type ideQueryItem struct {
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Severity int    `json:"severity,omitempty"`
	Message  string `json:"message,omitempty"`
	Source   string `json:"source,omitempty"`
	Code     string `json:"code,omitempty"`
}

type ideQueryResult struct {
	Items          []ideQueryItem `json:"items"`
	Truncated      bool           `json:"truncated,omitempty"`
	Available      bool           `json:"available,omitempty"`
	Building       bool           `json:"building,omitempty"`
	LanguageServer bool           `json:"languageServer,omitempty"`
}

// ideQueryScope is captured and rechecked on the window thread. Between the
// two turns only immutable snapshots and concurrent stores may be read.
type ideQueryScope struct {
	project    *project
	root       string
	trust      uint64
	sets       []*plugindiag.Set
	generation uint64
	building   bool
	file       string
	document   *document
	revision   int
	text       rope.Rope
	uri        string
	server     *pluginServer
	service    *pluginservice.Service
}

func (a *App) ideAPICodeQuery(ctx context.Context, conn *ideAPIConnection, name string, q core.IDECodeQuery) any {
	start := a.ideAPIOnProject(ctx, conn, func(p *project) any {
		if p.remote != nil || p.standalone {
			return ideAPIFailure("NOT_SUPPORTED", "Code queries require a local project")
		}
		if !p.trust.allowed() {
			return ideAPIFailure("PERMISSION_DENIED", "Code queries require a trusted project")
		}
		scope := ideQueryScope{project: p, root: p.root, trust: p.trust.revision}
		if q.Path != "" {
			scope.file = filepath.Join(p.root, filepath.FromSlash(q.Path))
		}
		if name == ideDiagnostics {
			scope.generation = a.problems.generation
			scope.sets = a.pluginDiagnosticSets()
			scope.building = p.build.operation != nil
			return scope
		}
		if name != ideDefinition && name != ideReferences || scope.file == "" {
			return ideAPIFailure("NOT_SUPPORTED", "Unknown code query")
		}
		d := p.docs.byPath(scope.file)
		if d == nil {
			return scope
		}
		if d.view == nil || d.virtual || d.scratch || d.large || d.caretView().IsComposing() {
			return ideAPIFailure("NOT_READY", "The document is not available for navigation")
		}
		scope.document, scope.revision, scope.text = d, d.view.Revision(), d.view.TextSnapshot()
		if server, ok := a.semanticServer(d); ok {
			if !server.isReady() || server.preparingProject || !a.semanticDocumentReady(d) || d.sync.pluginID != server.session.PluginID {
				return ideAPIFailure("NOT_READY", "Wait for the language server to synchronize this document")
			}
			scope.server, scope.service, scope.generation, scope.uri = server, a.plugins, d.sync.generation, d.sync.uri
		} else if a.languageServerStarting(d.languageID) {
			return ideAPIFailure("NOT_READY", "The language server is starting")
		}
		return scope
	})
	scope, ok := start.(ideQueryScope)
	if !ok {
		return start
	}
	var result any
	if name == ideDiagnostics {
		result = a.idePublishedDiagnostics(ctx, scope, q)
	} else {
		result = a.ideNavigation(ctx, scope, q, name)
	}
	return a.ideAPIOnProject(ctx, conn, func(p *project) any {
		if p != scope.project || !p.trust.allowed() || p.trust.revision != scope.trust {
			return ideAPIFailure("WORKSPACE_CLOSED", "The authorized workspace changed")
		}
		if name == ideDiagnostics {
			if a.problems.generation != scope.generation || (p.build.operation != nil) != scope.building {
				return ideAPIFailure("NOT_READY", "Diagnostics changed during the query")
			}
		} else if !scope.current(a, p) {
			return ideAPIFailure("NOT_READY", "The document or its language session changed during the query")
		}
		return result
	})
}

func (s ideQueryScope) current(a *App, p *project) bool {
	d := p.docs.byPath(s.file)
	if d != s.document {
		return false
	}
	if d == nil {
		return true
	}
	if d.view == nil || d.view.Revision() != s.revision || !d.view.TextSnapshot().Same(s.text) {
		return false
	}
	server, _ := a.semanticServer(d)
	return server == s.server && (server == nil || (server.isReady() && !server.preparingProject &&
		a.semanticDocumentReady(d) && d.sync.generation == s.generation && d.sync.uri == s.uri))
}

func (r *ideQueryResult) diagnosticField(text string) string {
	if len(text) <= ideDiagnosticFieldBytes {
		return text
	}
	r.Truncated = true
	end := ideDiagnosticFieldBytes
	for !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end]
}

// Read only the requested severity from each publisher, in the stable owner
// order used by Problems. Stop at the first extra match, even in a large project.
func (a *App) idePublishedDiagnostics(ctx context.Context, s ideQueryScope, q core.IDECodeQuery) any {
	out := ideQueryResult{Items: []ideQueryItem{}, Building: s.building, Available: len(s.sets) > 0}
	for _, set := range s.sets {
		for _, file := range set.Files() {
			if ctx.Err() != nil {
				return ideAPITimeout()
			}
			if s.file != "" && !winpath.Equal(file, s.file) {
				continue
			}
			records := set.ForFile(file, plugindiag.Severity(q.Severity), q.Limit-len(out.Items)+1)
			if len(records) == 0 {
				continue
			}
			identity, err := a.kernel.ResolvePluginDocumentIdentity(ctx, s.root, file, "auto")
			if err != nil {
				return a.ideQueryError(ctx, err)
			}
			if identity == nil {
				out.Truncated = true
				continue
			}
			for _, record := range records {
				if len(out.Items) == q.Limit {
					out.Truncated = true
					return out
				}
				out.Items = append(out.Items, ideQueryItem{
					Path: identity.RelativePath, Line: record.Line, Column: record.Column, Severity: int(record.Severity),
					Message: out.diagnosticField(record.Message), Source: out.diagnosticField(record.Source), Code: out.diagnosticField(record.Code),
				})
			}
		}
	}
	return out
}

func (a *App) ideNavigation(ctx context.Context, s ideQueryScope, q core.IDECodeQuery, name string) any {
	text := s.text
	if s.document == nil {
		// Workspace reads are bounded and reject links in any component. Never
		// silently search a truncated prefix, or open a tab to start a server.
		file, err := a.kernel.ReadWorkspaceFile(ctx, s.root, q.Path, nil)
		if err != nil {
			if ctx.Err() != nil {
				return ideAPITimeout()
			}
			a.backgroundFailedIn(ctx, "ide_query_read", documentLogError(err))
			return ideAPIFailure("NOT_AVAILABLE", "Cannot read this file inside the authorized project")
		}
		if file.IsTruncated || file.Text == nil {
			return ideAPIFailure("NOT_AVAILABLE", "Open the complete text document in the IDE first")
		}
		text = rope.FromString(*file.Text)
	}
	if _, err := editorview.OffsetOfSnapshot(text, q.Line, q.Column); err != nil {
		return ideAPIFailure("INVALID_ARGUMENTS", "Use a valid line and UTF-16 column inside this document")
	}
	kind := semanticKind(pluginSemanticDefinition)
	if name == ideReferences {
		kind = pluginSemanticReferences
	}
	position := core.PluginDocumentPosition{Line: q.Line, UTF16Column: q.Column}
	var locations []core.PluginSemanticLocation
	var err error
	if s.server != nil {
		locations, err = s.service.QueryLanguageLocations(ctx, s.server.session, string(kind), s.uri, position)
	} else {
		if text.Len() > maxBuiltinNavigationBytes {
			return ideAPIFailure("NOT_AVAILABLE", "The document is too large for file-local navigation")
		}
		locations, err = a.kernel.BuiltinNavigation(ctx, core.LspBuiltinNavigationRequest{
			FilePath: s.file, Text: text.String(), Position: position, Method: kind.method(),
		})
	}
	if err != nil {
		return a.ideQueryError(ctx, err)
	}
	out := ideQueryResult{Items: []ideQueryItem{}, LanguageServer: s.server != nil}
	if len(locations) > q.CandidateLimit {
		out.Truncated = true
		locations = locations[:q.CandidateLimit]
	}
	// Repeated references commonly share a target file. Resolve each identity once.
	resolved := make(map[string]*core.PluginDocumentIdentity)
	var canonicalRoot string
	var checkedRoot bool
	for _, target := range locations {
		if ctx.Err() != nil {
			return ideAPITimeout()
		}
		if target.FilePath == "" {
			out.Truncated = true
			continue
		}
		identity, known := resolved[target.FilePath]
		if !known {
			identity, err = a.kernel.ResolvePluginDocumentIdentity(ctx, s.root, target.FilePath, "auto")
			if err != nil {
				return a.ideQueryError(ctx, err)
			}
			// clangd may canonicalize a header path even when the source URI
			// uses the original project alias (e.g. /var on macOS). Resolve
			// only the authorized root, never a server-supplied target.
			if identity == nil && !checkedRoot {
				checkedRoot = true
				canonicalRoot, err = resolveSymlinkAlias(s.root)
				if err != nil {
					return a.ideQueryError(ctx, err)
				}
			}
			if identity == nil && canonicalRoot != "" && !winpath.Equal(canonicalRoot, s.root) {
				identity, err = a.kernel.ResolvePluginDocumentIdentity(ctx, canonicalRoot, target.FilePath, "auto")
				if err != nil {
					return a.ideQueryError(ctx, err)
				}
			}
			resolved[target.FilePath] = identity
		}
		if identity == nil {
			out.Truncated = true
			continue
		}
		out.Items = append(out.Items, ideQueryItem{
			Path: identity.RelativePath, Line: target.Range.Start.Line, Column: target.Range.Start.UTF16Column,
		})
	}
	return out
}

func (a *App) ideQueryError(ctx context.Context, err error) any {
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return ideAPITimeout()
	}
	a.backgroundFailedIn(ctx, "ide_code_query", documentLogError(err))
	if errors.Is(err, context.DeadlineExceeded) {
		return ideAPITimeout()
	}
	return ideAPIFailure("OPERATION_FAILED", "Check the language service and retry the query")
}
