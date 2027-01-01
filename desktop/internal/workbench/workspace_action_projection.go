package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"strings"
)

// Internal positions are zero based. Public workspace positions are one
// based, in UTF-16 units, and paths are always slash-relative to the root.
type workspaceQuery struct {
	Path, Query                                                     string
	Line, Column, Severity, Limit, CandidateLimit, WaitMilliseconds int
}

var workspaceSeverities = [...]string{"all", "error", "warning", "information", "hint"}

func validWorkspaceFile(path string) bool {
	return path != "." && fs.ValidPath(path) && !strings.ContainsAny(path, "\\:\x00") && len(path) <= 4096
}

func (a *App) queryWorkspace(ctx context.Context, conn *workspaceAccess, method string, arguments json.RawMessage) any {
	var args struct {
		Context                               json.RawMessage
		Path, Query, Kind, Severity           string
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
	q := workspaceQuery{Path: args.Path, Query: args.Query, Limit: args.Limit, CandidateLimit: args.Limit * 4, WaitMilliseconds: args.WaitMilliseconds, Severity: -1}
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
	result := a.readWorkspaceQuery(ctx, conn, method, q)
	switch value := result.(type) {
	case workspaceCheckResult:
		return checkedWorkspaceDocument(value, q)
	case workspaceQueryResult:
		return projectedWorkspaceQuery(method, value, q)
	default:
		return result
	}
}

func projectedWorkspaceQuery(kind string, raw workspaceQueryResult, q workspaceQuery) map[string]any {
	diagnostics := kind == workspaceDiagnostics || kind == workspaceCheckChanges
	symbols := kind == workspaceSymbols || kind == workspaceOutline
	rows := make([]map[string]any, 0, min(len(raw.Items), q.Limit))
	truncated := raw.Truncated
	budget := 32*1024 - 256
	type key struct {
		path, name   string
		line, column int
	}
	seen := make(map[key]bool)
	for _, item := range raw.Items {
		if !validWorkspaceFile(item.Path) || item.Line < 0 || item.Column < 0 || diagnostics && q.Path != "" && item.Path != q.Path {
			truncated = true
			continue
		}
		row := map[string]any{"path": item.Path, "line": item.Line + 1, "column": item.Column + 1}
		if diagnostics {
			if item.Severity <= 0 || item.Severity >= len(workspaceSeverities) || q.Severity != 0 && q.Severity != item.Severity {
				truncated = true
				continue
			}
			row["severity"] = workspaceSeverities[item.Severity]
			if item.Message != "" {
				row["message"] = item.Message
			}
			if item.Code != "" {
				row["code"] = item.Code
			}
			if item.Source != "" {
				row["source"] = item.Source
			}
		} else {
			id := key{item.Path, item.Name, item.Line, item.Column}
			if seen[id] {
				continue
			}
			seen[id] = true
			if symbols {
				row["name"], row["kind"], row["depth"] = item.Name, item.Kind, item.Depth
			}
		}
		encoded, err := json.Marshal(row)
		if err != nil || len(rows) >= q.Limit || len(encoded)+1 > budget {
			truncated = true
			break
		}
		budget -= len(encoded) + 1
		rows = append(rows, row)
	}
	if diagnostics {
		state := "snapshot"
		if raw.Building {
			state = "building"
		} else if !raw.Available && len(rows) == 0 {
			state = "unavailable"
		}
		return map[string]any{"diagnostics": rows, "state": state, "verified": false, "truncated": truncated}
	}
	if symbols {
		return map[string]any{"symbols": rows, "origin": "languageServer", "truncated": truncated}
	}
	origin := "fileLocal"
	if raw.LanguageServer {
		origin = "languageServer"
	}
	return map[string]any{"locations": rows, "origin": origin, "truncated": truncated}
}

// Only complete empty evidence for this exact disk text and editor version
// can verify a clean document. A snapshot never verifies the project.
func checkedWorkspaceDocument(raw workspaceCheckResult, q workspaceQuery) map[string]any {
	result := projectedWorkspaceQuery(workspaceCheckChanges, raw.workspaceQueryResult, q)
	result["scope"] = "document"
	rows := result["diagnostics"].([]map[string]any)
	state := "unavailable"
	switch {
	case raw.Pending || raw.Building:
		state = "checking"
	case !raw.Available || raw.DocumentVersion <= 0 || raw.DiagnosticVersion <= 0:
	case !raw.DiskMatches || raw.DocumentVersion != raw.DiagnosticVersion:
		state = "checking"
	case len(rows) > 0:
		state = "errors"
	case len(raw.Items) == 0 && result["truncated"] == false:
		state = "clean"
	}
	result["state"] = state
	if state == "clean" || state == "errors" {
		result["verified"] = true
		result["documentVersion"] = raw.DocumentVersion
	} else {
		result["diagnostics"] = []map[string]any{}
	}
	return result
}
