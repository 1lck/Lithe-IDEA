package workbench

import (
	"context"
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
	workspaceDiagnostics  = "diagnostics/read"
	workspaceCheckChanges = "diagnostics/checkDocument"
	workspaceOutline      = "document"
	workspaceSymbols      = "workspace"
	workspaceDefinition   = "definition"
	workspaceReferences   = "references"
	// Bound native storage reads. The query projection separately caps
	// the encoded response, whose escaped size depends on the upstream text.
	workspaceDiagnosticFieldBytes = 4096
)

type workspaceQueryItem struct {
	Name     string `json:"name,omitempty"`
	Kind     int    `json:"kind,omitempty"`
	Depth    int    `json:"depth,omitempty"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Severity int    `json:"severity,omitempty"`
	Message  string `json:"message,omitempty"`
	Source   string `json:"source,omitempty"`
	Code     string `json:"code,omitempty"`
}

type workspaceQueryResult struct {
	Items          []workspaceQueryItem `json:"items"`
	Truncated      bool                 `json:"truncated,omitempty"`
	Available      bool                 `json:"available,omitempty"`
	Building       bool                 `json:"building,omitempty"`
	LanguageServer bool                 `json:"languageServer,omitempty"`
}

// workspaceQueryScope is captured and rechecked on the window thread. Between the
// two turns only immutable snapshots and concurrent stores may be read.
type workspaceQueryScope struct {
	servers    []*pluginServer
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

func (a *App) readWorkspaceQuery(ctx context.Context, conn *workspaceAccess, name string, q workspaceQuery) any {
	start := a.onWorkspaceProject(ctx, conn, func(p *project) any {
		if p.remote != nil || p.standalone {
			return workspaceActionFailure("NOT_SUPPORTED", "Code queries require a local project")
		}
		if !p.trust.allowed() {
			return workspaceActionFailure("PERMISSION_DENIED", "Code queries require a trusted project")
		}
		scope := workspaceQueryScope{project: p, root: p.root, trust: p.trust.revision}
		if q.Path != "" {
			scope.file = filepath.Join(p.root, filepath.FromSlash(q.Path))
		}
		if name == workspaceDiagnostics {
			scope.generation = a.problems.generation
			scope.sets = a.pluginDiagnosticSets()
			scope.building = p.build.operation != nil
			return scope
		}
		if name == workspaceSymbols {
			scope.servers = a.querySymbolServers(p)
			if len(scope.servers) == 0 || a.plugins == nil {
				return workspaceActionFailure("NOT_AVAILABLE", "No ready project symbol index")
			}
			scope.service = a.plugins
			return scope
		}
		if name == workspaceCheckChanges && scope.file != "" {
			scope.document = p.docs.byPath(scope.file)
			if !canCheckDiskDocument(scope.document) {
				return unavailableDocumentCheck()
			}
			scope.server, _ = a.semanticServer(scope.document)
			if scope.server == nil {
				if a.languageServerStarting(scope.document.languageID) {
					return pendingDocumentCheck()
				}
				return unavailableDocumentCheck()
			}
			scope.generation = scope.document.sync.generation
			scope.text = scope.document.view.TextSnapshot()
			return scope
		}
		if name != workspaceDefinition && name != workspaceReferences && name != workspaceOutline || scope.file == "" {
			return workspaceActionFailure("NOT_SUPPORTED", "Unknown code query")
		}
		d := p.docs.byPath(scope.file)
		if d == nil && name == workspaceOutline {
			return workspaceActionFailure("NOT_AVAILABLE", "Open this document to query its outline")
		}
		if d == nil {
			return scope
		}
		if d.view == nil || d.virtual || d.scratch || d.large || d.caretView().IsComposing() {
			return workspaceActionFailure("NOT_READY", "The document is not available for navigation")
		}
		scope.document, scope.revision, scope.text = d, d.view.Revision(), d.view.TextSnapshot()
		if server, ok := a.semanticServer(d); ok {
			if !server.isReady() || server.preparingProject || !a.semanticDocumentReady(d) || d.sync.pluginID != server.session.PluginID {
				return workspaceActionFailure("NOT_READY", "Wait for the language server to synchronize this document")
			}
			if name == workspaceOutline && !server.features[featureDocumentSymbols] {
				return workspaceActionFailure("NOT_SUPPORTED", "The language session has no document symbols")
			}
			scope.server, scope.service, scope.generation, scope.uri = server, a.plugins, d.sync.generation, d.sync.uri
		} else if a.languageServerStarting(d.languageID) {
			return workspaceActionFailure("NOT_READY", "The language server is starting")
		} else if name == workspaceOutline {
			return workspaceActionFailure("NOT_AVAILABLE", "No language session for this document")
		}
		return scope
	})
	scope, ok := start.(workspaceQueryScope)
	if !ok {
		return start
	}
	if name == workspaceCheckChanges {
		return a.workspaceCheckDiskChanges(ctx, conn, scope, q)
	}
	var result any
	if name == workspaceDiagnostics {
		result = a.workspacePublishedDiagnostics(ctx, scope, q)
	} else if name == workspaceSymbols {
		result = a.workspaceSymbols(ctx, scope, q)
	} else if name == workspaceOutline {
		result = a.workspaceDocumentOutline(ctx, scope, q)
	} else {
		result = a.workspaceNavigation(ctx, scope, q, name)
	}
	return a.onWorkspaceProject(ctx, conn, func(p *project) any {
		if p != scope.project || !p.trust.allowed() || p.trust.revision != scope.trust {
			return workspaceActionFailure("WORKSPACE_CLOSED", "The authorized workspace changed")
		}
		if name == workspaceDiagnostics {
			if a.problems.generation != scope.generation || (p.build.operation != nil) != scope.building {
				return workspaceActionFailure("NOT_READY", "Diagnostics changed during the query")
			}
		} else if name == workspaceSymbols {
			if !scope.symbolServersCurrent(a, p) {
				return workspaceActionFailure("NOT_READY", "The project symbol sessions changed during the query")
			}
		} else if !scope.current(a, p) {
			return workspaceActionFailure("NOT_READY", "The document or its language session changed during the query")
		}
		return result
	})
}

func (s workspaceQueryScope) current(a *App, p *project) bool {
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

func (r *workspaceQueryResult) diagnosticField(text string) string {
	if len(text) <= workspaceDiagnosticFieldBytes {
		return text
	}
	r.Truncated = true
	end := workspaceDiagnosticFieldBytes
	for !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end]
}

// Read only the requested severity from each publisher, in the stable owner
// order used by Problems. Stop at the first extra match, even in a large project.
func (a *App) workspacePublishedDiagnostics(ctx context.Context, s workspaceQueryScope, q workspaceQuery) any {
	out := workspaceQueryResult{Items: []workspaceQueryItem{}, Building: s.building, Available: len(s.sets) > 0}
	resolve := a.workspaceLocationResolver(ctx, s.root)
	wantBase := ""
	if s.file != "" {
		wantBase = filepath.Base(s.file)
	}
	for _, set := range s.sets {
		for _, file := range set.Files() {
			if ctx.Err() != nil {
				return workspaceActionTimeout()
			}
			if wantBase != "" && !winpath.Equal(filepath.Base(file), wantBase) {
				continue
			}
			records := set.ForFile(file, plugindiag.Severity(q.Severity), q.Limit-len(out.Items)+1)
			if len(records) == 0 {
				continue
			}
			identity, err := resolve(file)
			if err != nil {
				return a.workspaceQueryError(ctx, err)
			}
			if identity == nil {
				if s.file == "" {
					out.Truncated = true
				}
				continue
			}
			if q.Path != "" && identity.RelativePath != q.Path {
				continue
			}
			if out.addDiagnostics(identity.RelativePath, records, q.Limit) {
				return out
			}
		}
	}
	return out
}

// addDiagnostics reports whether an extra matching row was omitted.
func (out *workspaceQueryResult) addDiagnostics(path string, records []plugindiag.Diagnostic, limit int) bool {
	for _, record := range records {
		if len(out.Items) == limit {
			out.Truncated = true
			return true
		}
		out.Items = append(out.Items, workspaceQueryItem{
			Path: path, Line: record.Line, Column: record.Column, Severity: int(record.Severity),
			Message: out.diagnosticField(record.Message), Source: out.diagnosticField(record.Source), Code: out.diagnosticField(record.Code),
		})
	}
	return false
}

func (a *App) workspaceNavigation(ctx context.Context, s workspaceQueryScope, q workspaceQuery, name string) any {
	text := s.text
	if s.document == nil {
		// Workspace reads are bounded and reject links in any component. Never
		// silently search a truncated prefix, or open a tab to start a server.
		file, err := a.kernel.ReadWorkspaceFile(ctx, s.root, q.Path, nil)
		if err != nil {
			if ctx.Err() != nil {
				return workspaceActionTimeout()
			}
			a.backgroundFailedIn(ctx, "ide_query_read", documentLogError(err))
			return workspaceActionFailure("NOT_AVAILABLE", "Cannot read this file inside the authorized project")
		}
		if file.IsTruncated || file.Text == nil {
			return workspaceActionFailure("NOT_AVAILABLE", "Open the complete text document in the IDE first")
		}
		text = rope.FromString(*file.Text)
	}
	if _, err := editorview.OffsetOfSnapshot(text, q.Line, q.Column); err != nil {
		return workspaceActionFailure("INVALID_ARGUMENTS", "Use a valid line and UTF-16 column inside this document")
	}
	kind := semanticKind(pluginSemanticDefinition)
	if name == workspaceReferences {
		kind = pluginSemanticReferences
	}
	position := core.PluginDocumentPosition{Line: q.Line, UTF16Column: q.Column}
	var locations []core.PluginSemanticLocation
	var err error
	if s.server != nil {
		locations, err = s.service.QueryLanguageLocations(ctx, s.server.session, string(kind), s.uri, position)
	} else {
		if text.Len() > maxBuiltinNavigationBytes {
			return workspaceActionFailure("NOT_AVAILABLE", "The document is too large for file-local navigation")
		}
		locations, err = a.kernel.BuiltinNavigation(ctx, core.LspBuiltinNavigationRequest{
			FilePath: s.file, Text: text.String(), Position: position, Method: kind.method(),
		})
	}
	if err != nil {
		return a.workspaceQueryError(ctx, err)
	}
	out := workspaceQueryResult{Items: []workspaceQueryItem{}, LanguageServer: s.server != nil}
	if len(locations) > q.CandidateLimit {
		out.Truncated = true
		locations = locations[:q.CandidateLimit]
	}
	resolve := a.workspaceLocationResolver(ctx, s.root)
	for _, target := range locations {
		if ctx.Err() != nil {
			return workspaceActionTimeout()
		}
		if target.FilePath == "" {
			out.Truncated = true
			continue
		}
		identity, err := resolve(target.FilePath)
		if err != nil {
			return a.workspaceQueryError(ctx, err)
		}
		if identity == nil {
			out.Truncated = true
			continue
		}
		out.Items = append(out.Items, workspaceQueryItem{
			Path: identity.RelativePath, Line: target.Range.Start.Line, Column: target.Range.Start.UTF16Column,
		})
	}
	return out
}

// A server may use raw paths for navigation and URIs for symbols.
// Resolve each once per request, with the same project boundary for both.
func (a *App) workspaceLocationResolver(ctx context.Context, root string) func(string) (*core.PluginDocumentIdentity, error) {
	resolved := make(map[string]*core.PluginDocumentIdentity)
	var canonicalRoot string
	var checkedRoot bool
	return func(path string) (*core.PluginDocumentIdentity, error) {
		if path == "" {
			return nil, nil
		}
		var err error
		identity, known := resolved[path]
		if !known {
			identity, err = a.kernel.ResolvePluginDocumentIdentity(ctx, root, path, "auto")
			if err != nil {
				return nil, err
			}
			// clangd may canonicalize a header path even when the source URI
			// uses the original project alias (e.g. /var on macOS). Resolve
			// only the authorized root, never a server-supplied target.
			if identity == nil && !checkedRoot {
				checkedRoot = true
				canonicalRoot, err = resolveSymlinkAlias(root)
				if err != nil {
					return nil, err
				}
			}
			if identity == nil && canonicalRoot != "" && !winpath.Equal(canonicalRoot, root) {
				identity, err = a.kernel.ResolvePluginDocumentIdentity(ctx, canonicalRoot, path, "auto")
				if err != nil {
					return nil, err
				}
			}
			resolved[path] = identity
		}

		return identity, nil
	}
}

func (a *App) workspaceQueryError(ctx context.Context, err error) any {
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return workspaceActionTimeout()
	}
	a.backgroundFailedIn(ctx, "ide_code_query", documentLogError(err))
	if errors.Is(err, context.DeadlineExceeded) {
		return workspaceActionTimeout()
	}
	return workspaceActionFailure("OPERATION_FAILED", "Check the language service and retry the query")
}
