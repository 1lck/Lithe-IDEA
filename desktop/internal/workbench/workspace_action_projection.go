package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
)

// Internal positions are zero based. Public workspace positions are one
// based, in UTF-16 units, and paths are always slash-relative to the root.
type workspaceQuery struct {
	OperationID, Path, Query                                        string
	Line, Column, Severity, Limit, CandidateLimit, WaitMilliseconds int
}

var workspaceSeverities = [...]string{"all", "error", "warning", "information", "hint"}

func validWorkspaceFile(path string) bool {
	return path != "." && fs.ValidPath(path) && !strings.ContainsAny(path, "\\:\x00") && len(path) <= 4096
}

func (a *App) queryWorkspace(ctx context.Context, conn *workspaceAccess, method string, arguments json.RawMessage) any {
	var args struct {
		Context                               json.RawMessage
		OperationID, Path, Query, Kind        string
		Severity                              string
		Line, Column, Limit, WaitMilliseconds int
	}
	args.Limit = 20
	args.WaitMilliseconds = 2000
	args.Severity = "error"
	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.DisallowUnknownFields()
	invalid := func() any { return workspaceActionFailure("INVALID_ARGUMENTS", "Invalid workspace query") }
	if decoder.Decode(&args) != nil || args.Limit < 1 || args.Limit > 100 || args.WaitMilliseconds < 0 || args.WaitMilliseconds > 5000 || args.Path != "" && !validWorkspaceFile(args.Path) {
		return invalid()
	}
	if args.OperationID != "" && (method != workspaceDiagnostics || strings.TrimSpace(args.OperationID) == "") {
		return invalid()
	}
	q := workspaceQuery{
		OperationID: args.OperationID, Path: args.Path, Query: args.Query,
		Limit: args.Limit, CandidateLimit: args.Limit * 4, WaitMilliseconds: args.WaitMilliseconds, Severity: -1,
	}
	for i, s := range workspaceSeverities {
		if s == args.Severity {
			q.Severity = i
			break
		}
	}
	if q.Severity < 0 {
		return invalid()
	}
	if method == "symbols/query" {
		method = args.Kind
		switch method {
		case workspaceDefinition, workspaceReferences:
			if args.Line < 1 || args.Column < 1 || args.Path == "" {
				return invalid()
			}
			q.Line = args.Line - 1
			q.Column = args.Column - 1
		case workspaceOutline:
			if args.Path == "" {
				return invalid()
			}
		case workspaceSymbols:
			if strings.TrimSpace(args.Query) == "" {
				return invalid()
			}
		default:
			return invalid()
		}
	} else if method == workspaceCheckChanges && args.Path == "" {
		return invalid()
	}
	if method == workspaceDiagnostics && q.OperationID != "" {
		return a.workspaceOperationDiagnostics(ctx, conn, q)
	}
	result := a.readWorkspaceQuery(ctx, conn, method, q)
	switch value := result.(type) {
	case workspaceCheckResult:
		return a.projectWorkspaceDocumentCheck(ctx, value, q)
	case workspaceQueryResult:
		return a.projectWorkspaceQuery(ctx, method, value, q)
	default:
		return result
	}
}

func (a *App) projectWorkspaceQuery(ctx context.Context, method string, raw workspaceQueryResult, q workspaceQuery) any {
	kind := method
	if method == workspaceDiagnostics {
		kind = "diagnostics"
	}
	items := raw.Items
	if items == nil {
		items = []workspaceQueryItem{}
	}
	request := map[string]any{
		"operation":      "workspaceQueryProject",
		"kind":           kind,
		"limit":          q.Limit,
		"available":      raw.Available,
		"building":       raw.Building,
		"languageServer": raw.LanguageServer,
		"truncated":      raw.Truncated,
		"items":          items,
	}
	if kind == "diagnostics" {
		if q.Path != "" {
			request["path"] = q.Path
		}
		request["severity"] = workspaceSeverities[q.Severity]
	}
	var result map[string]any
	if err := a.kernel.PluginWorkflow(ctx, request, &result); err != nil {
		return a.workspaceProjectionFailure(ctx, err)
	}
	return result
}

func (a *App) projectWorkspaceDocumentCheck(ctx context.Context, raw workspaceCheckResult, q workspaceQuery) any {
	items := raw.Items
	if items == nil {
		items = []workspaceQueryItem{}
	}
	request := map[string]any{
		"operation":         "workspaceDocumentCheck",
		"path":              q.Path,
		"limit":             q.Limit,
		"available":         raw.Available,
		"pending":           raw.Pending,
		"building":          raw.Building,
		"diskMatches":       raw.DiskMatches,
		"documentVersion":   raw.DocumentVersion,
		"diagnosticVersion": raw.DiagnosticVersion,
		"truncated":         raw.Truncated,
		"items":             items,
	}
	var result map[string]any
	if err := a.kernel.PluginWorkflow(ctx, request, &result); err != nil {
		return a.workspaceProjectionFailure(ctx, err)
	}
	return result
}

func countDiagnosticErrors(set *plugindiag.Set) int {
	if set == nil {
		return 0
	}
	count := 0
	for _, d := range set.All() {
		if d.Severity == plugindiag.SeverityError {
			count++
		}
	}
	return count
}

// workspaceOperationDiagnostics reads structured diagnostics retained on one
// execution (including builds or runs that outlived the 5-second wait) without
// re-running the task.
func (a *App) workspaceOperationDiagnostics(ctx context.Context, conn *workspaceAccess, q workspaceQuery) any {
	type snapshot struct {
		status      map[string]any
		diagnostics *plugindiag.Set
	}
	reply := a.onWorkspaceProject(ctx, conn, func(p *project) any {
		op, failure := p.workspaceOperationByID(q.OperationID)
		if failure != nil {
			return failure
		}
		return snapshot{status: op.snapshot(), diagnostics: op.diagnostics}
	})
	captured, ok := reply.(snapshot)
	if !ok {
		return reply
	}
	return a.attachOperationDiagnostics(ctx, captured.status, captured.diagnostics, q.Path, plugindiag.Severity(q.Severity), q.Limit)
}

// attachOperationDiagnostics projects bounded diagnostics from one operation's
// retained diagnostic set through Rust Core under the shared 32 KiB JSON budget.
func (a *App) attachOperationDiagnostics(ctx context.Context, status map[string]any, set *plugindiag.Set, pathFilter string, severity plugindiag.Severity, limit int) any {
	out := workspaceQueryResult{Items: []workspaceQueryItem{}}
	errorCount := 0
	if set != nil {
		for _, d := range set.All() {
			if d.Severity == plugindiag.SeverityError {
				errorCount++
			}
			if pathFilter != "" && d.DisplayPath != pathFilter {
				continue
			}
			if severity != 0 && d.Severity != severity {
				continue
			}
			if len(out.Items) >= limit {
				out.Truncated = true
				continue
			}
			out.addDiagnostics(d.DisplayPath, []plugindiag.Diagnostic{d}, limit)
		}
	}
	status["errorCount"] = errorCount
	headerBytes, _ := json.Marshal(status)
	reserveBytes := min(len(headerBytes), 16*1024)
	request := map[string]any{
		"operation":    "workspaceQueryProject",
		"kind":         "operationDiagnostics",
		"severity":     workspaceSeverities[int(severity)],
		"limit":        limit,
		"truncated":    out.Truncated,
		"reserveBytes": reserveBytes,
		"items":        out.Items,
	}
	if pathFilter != "" {
		request["path"] = pathFilter
	}
	var projected struct {
		Diagnostics []map[string]any `json:"diagnostics"`
		Truncated   bool             `json:"truncated"`
	}
	if err := a.kernel.PluginWorkflow(ctx, request, &projected); err != nil {
		return a.workspaceProjectionFailure(ctx, err)
	}
	if projected.Diagnostics == nil {
		projected.Diagnostics = []map[string]any{}
	}
	status["diagnostics"] = projected.Diagnostics
	status["truncated"] = projected.Truncated
	return status
}
