package workbench

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
)

type queryReply struct {
	Symbols []struct {
		Path, Name                string
		Line, Column, Kind, Depth int
	}
	Diagnostics []struct {
		Path, Severity, Message, Code, Source string
		Line, Column                          int
	}
	Locations []struct {
		Path         string
		Line, Column int
	}
	OperationID, Origin, State, Scope, FailureKind, Message string
	ExitCode                                                *int
	ErrorCount                                              int
	DocumentVersion                                         int64
	Verified                                                *bool
	Truncated                                               bool
	Error                                                   struct{ Code, Message string }
}

func callIDEQuery(t *testing.T, request func(string, any) json.RawMessage, tool string, args map[string]any, wantError string) queryReply {
	t.Helper()
	if tool != workspaceDiagnostics && tool != workspaceCheckChanges {
		args = maps.Clone(args)
		args["kind"] = tool
		tool = "symbols/query"
	}
	raw := request(tool, args)
	var reply queryReply
	if err := json.Unmarshal(raw, &reply); err != nil {
		t.Fatal(err)
	}
	if reply.Error.Code != wantError {
		t.Fatalf("%s: wanted error %q, got %s", tool, wantError, raw)
	}
	t.Logf("%s calls=1 resultBytes=%d", tool, len(raw))
	return reply
}

func TestWorkspaceActionPublishedDiagnostics(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p, _ := workspaceActionProject(t, h)
	request := connectWorkspaceActionClient(t, h, p)
	empty := callIDEQuery(t, request, workspaceDiagnostics, map[string]any{}, "")
	if empty.State != "unavailable" || empty.Verified == nil || *empty.Verified || len(empty.Diagnostics) != 0 {
		t.Fatalf("empty=%+v", empty)
	}
	col := 3
	set, err := buildDiagnosticsSet(p.root, "builder", []core.BuildDiagnostic{
		{Path: "src/main.example", Line: 17, Column: &col, Severity: "error", Message: "缺少参数"},
		{Path: "src/main.example", Line: 2, Severity: "warning", Message: "unused"},
		{Path: "src/other.example", Line: 3, Severity: "error", Message: "another error"},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.app.buildDiagnostics = map[string]*plugindiag.Set{"fixture": set}
	result := callIDEQuery(t, request, workspaceDiagnostics, map[string]any{"path": "src/main.example"}, "")
	if result.State != "snapshot" || result.Verified == nil || *result.Verified || len(result.Diagnostics) != 1 || result.Truncated {
		t.Fatalf("snapshot=%+v", result)
	}
	d := result.Diagnostics[0]
	if d.Path != "src/main.example" || d.Line != 17 || d.Column != 3 || d.Severity != "error" || d.Message != "缺少参数" || d.Source != "builder" {
		t.Fatalf("diagnostic=%+v", d)
	}
	// Changing the Problems view must not change the diagnostic snapshot.
	h.app.problems.hideErrors = true
	h.app.markProblemsChanged()
	warnings := callIDEQuery(t, request, workspaceDiagnostics, map[string]any{"severity": "warning"}, "")
	if len(warnings.Diagnostics) != 1 || warnings.Diagnostics[0].Message != "unused" {
		t.Fatalf("warnings=%+v", warnings)
	}
	page := callIDEQuery(t, request, workspaceDiagnostics, map[string]any{"limit": 1}, "")
	if len(page.Diagnostics) != 1 || page.Diagnostics[0] != d || !page.Truncated {
		t.Fatalf("limited=%+v", page)
	}
	h.app.beginBuildOperation(p, "build", "fixture", "", nil)
	building := callIDEQuery(t, request, workspaceDiagnostics, map[string]any{"severity": "all"}, "")
	if building.State != "building" || building.Verified == nil || *building.Verified || len(building.Diagnostics) != 3 {
		t.Fatalf("building=%+v", building)
	}
	p.trust.codeAllowed.Store(false)
	callIDEQuery(t, request, workspaceDiagnostics, map[string]any{}, "PERMISSION_DENIED")
}

func TestWorkspaceActionOperationDiagnosticsByID(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p, _ := workspaceActionProject(t, h)
	request := connectWorkspaceActionClient(t, h, p)

	// Simulate an execution that outlived the 5s wait and finished later with compiler errors.
	op := p.recordWorkspaceOperation("build", "Builder: compile", "")
	col := 12
	set, err := buildDiagnosticsSet(p.root, "Builder", []core.BuildDiagnostic{
		{Path: "src/App.java", Line: 8, Column: &col, Severity: "error", Message: "cannot find symbol"},
		{Path: "src/App.java", Line: 3, Severity: "warning", Message: "unused import"},
		{Path: "src/Helper.java", Line: 15, Severity: "error", Message: "incompatible types"},
	})
	if err != nil {
		t.Fatal(err)
	}
	op.diagnostics = set
	exitCode := 1
	op.settle("failed", &exitCode, 0, "")

	// operations/list exposes terminal summary fields so clients know to read operation diagnostics.
	var listReply struct {
		Operations []struct {
			OperationID string `json:"operationID"`
			State       string `json:"state"`
			FailureKind string `json:"failureKind"`
			ErrorCount  int    `json:"errorCount"`
		} `json:"operations"`
	}
	if err := json.Unmarshal(request("operations/list", nil), &listReply); err != nil {
		t.Fatal(err)
	}
	if len(listReply.Operations) != 1 || listReply.Operations[0].OperationID != op.ID ||
		listReply.Operations[0].FailureKind != "diagnostics" || listReply.Operations[0].ErrorCount != 2 {
		t.Fatalf("operations/list = %+v", listReply)
	}

	// diagnostics/read with operationID retrieves structured errors without re-running the task.
	allErrors := callIDEQuery(t, request, workspaceDiagnostics, map[string]any{"operationID": op.ID}, "")
	if allErrors.OperationID != op.ID || allErrors.State != "failed" || allErrors.FailureKind != "diagnostics" ||
		allErrors.ExitCode == nil || *allErrors.ExitCode != 1 || allErrors.ErrorCount != 2 ||
		len(allErrors.Diagnostics) != 2 || allErrors.Truncated {
		t.Fatalf("operation diagnostics = %+v", allErrors)
	}
	if allErrors.Diagnostics[0].Path != "src/App.java" || allErrors.Diagnostics[0].Line != 8 || allErrors.Diagnostics[0].Column != 12 {
		t.Fatalf("first diagnostic = %+v", allErrors.Diagnostics[0])
	}

	// Filtering by path, severity and limit preserves total errorCount and reports truncation accurately.
	filtered := callIDEQuery(t, request, workspaceDiagnostics, map[string]any{
		"operationID": op.ID, "path": "src/App.java", "severity": "warning",
	}, "")
	if filtered.ErrorCount != 2 || len(filtered.Diagnostics) != 1 || filtered.Diagnostics[0].Severity != "warning" || filtered.Truncated {
		t.Fatalf("filtered operation diagnostics = %+v", filtered)
	}
	limited := callIDEQuery(t, request, workspaceDiagnostics, map[string]any{
		"operationID": op.ID, "limit": 1,
	}, "")
	if limited.ErrorCount != 2 || len(limited.Diagnostics) != 1 || !limited.Truncated {
		t.Fatalf("limited operation diagnostics = %+v", limited)
	}

	// Newer execution expires the prior operationID; unknown IDs return NOT_FOUND.
	p.recordWorkspaceOperation("run", "Main", "cfg")
	callIDEQuery(t, request, workspaceDiagnostics, map[string]any{"operationID": op.ID}, "OPERATION_EXPIRED")
	callIDEQuery(t, request, workspaceDiagnostics, map[string]any{"operationID": "unknown-op"}, "NOT_FOUND")
	callIDEQuery(t, request, workspaceDiagnostics, map[string]any{"operationID": "   "}, "INVALID_ARGUMENTS")
}

func TestWorkspaceActionFileLocalQueries(t *testing.T) {
	p, request := startWorkspaceActionClient(t)
	source := "let service = 1\nprint(service)\n😀 service\n"
	if err := os.WriteFile(filepath.Join(p.root, "示例.txt"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"path": "示例.txt", "line": 3, "column": 4}
	defs := callIDEQuery(t, request, workspaceDefinition, args, "")
	if defs.Origin != "fileLocal" || len(defs.Locations) != 1 || defs.Locations[0].Path != "示例.txt" || defs.Locations[0].Line != 1 || defs.Locations[0].Column != 5 {
		t.Fatalf("definition=%+v", defs)
	}
	refs := callIDEQuery(t, request, workspaceReferences, args, "")
	if refs.Origin != "fileLocal" || len(refs.Locations) != 3 || refs.Locations[2].Column != 4 || len(p.docs.list) != 0 {
		t.Fatalf("references=%+v, tabs=%d", refs, len(p.docs.list))
	}
	args["column"] = 2
	callIDEQuery(t, request, workspaceReferences, args, "INVALID_ARGUMENTS")
	args["path"] = "../private.txt"
	callIDEQuery(t, request, workspaceDefinition, args, "INVALID_ARGUMENTS")
	callIDEQuery(t, request, workspaceDiagnostics, map[string]any{"limit": 101}, "INVALID_ARGUMENTS")
	callIDEQuery(t, request, workspaceDiagnostics, map[string]any{"execute": true}, "INVALID_ARGUMENTS")
}

func TestWorkspaceActionClangdQueries(t *testing.T) {
	h := clangdHarness(t)
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "outside.h"), []byte("int external(int x);\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "lib.h"), []byte("int plus(int x);\n"), 0600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p, d, _ := openClangdDocument(t, h, root, `#include "lib.h"
int f(void) { return plus(1); }
int g(void) { return plus(2); }
int h(void) { return missing; }
int shadow(int plus) { return plus; }
#include "../outside.h"
int j(void) { return external(3); }
`)
	awaitStateWithin(t, h, 10*time.Second, "synchronized source with an undeclared name", func() bool {
		return h.app.semanticDocumentReady(d) && problemMessagesContain(h.app, "missing")
	})
	request := connectWorkspaceActionClient(t, h, p)
	line, column := d.caretView().CaretUTF16()
	diag := callIDEQuery(t, request, workspaceDiagnostics, map[string]any{"path": "main.c"}, "")
	if len(diag.Diagnostics) != 1 || diag.Diagnostics[0].Line != 4 || !strings.Contains(diag.Diagnostics[0].Message, "missing") {
		t.Fatalf("clangd diagnostics=%+v", diag)
	}
	args := map[string]any{"path": "main.c", "line": 2, "column": 23}
	defs := callIDEQuery(t, request, workspaceDefinition, args, "")
	if defs.Origin != "languageServer" || len(defs.Locations) != 1 || defs.Locations[0].Path != "lib.h" || defs.Locations[0].Line != 1 || defs.Locations[0].Column != 5 {
		t.Fatalf("clangd definition=%+v", defs)
	}
	refs := callIDEQuery(t, request, workspaceReferences, args, "")
	seen := map[int]bool{}
	for _, row := range refs.Locations {
		if row.Path == "main.c" && row.Line == 5 {
			t.Fatalf("reference to an unrelated local parameter: %+v", row)
		}
		if row.Path == "main.c" && row.Column == 22 {
			if seen[row.Line] {
				t.Fatalf("repeated reference at %+v", row)
			}
			seen[row.Line] = true
		}
	}
	if refs.Origin != "languageServer" || !seen[2] || !seen[3] || len(p.docs.list) != 1 || h.app.semantics.definition.open {
		t.Fatalf("clangd references=%+v, tabs=%d", refs, len(p.docs.list))
	}
	args["limit"] = 1
	if page := callIDEQuery(t, request, workspaceReferences, args, ""); len(page.Locations) != 1 || !page.Truncated {
		t.Fatalf("bounded references=%+v", page)
	}
	outside := callIDEQuery(t, request, workspaceDefinition, map[string]any{"path": "main.c", "line": 7, "column": 24}, "")
	if len(outside.Locations) != 0 || !outside.Truncated || outside.Origin != "languageServer" {
		t.Fatalf("project boundary=%+v", outside)
	}
	if l, c := d.caretView().CaretUTF16(); l != line || c != column {
		t.Fatalf("caret moved from (%d,%d) to (%d,%d)", line, column, l, c)
	}
	h.app.closeProject()
	awaitStateWithin(t, h, 10*time.Second, "close the authorized project", func() bool { return h.app.project == nil })
	h.settle()
	callIDEQuery(t, request, workspaceDiagnostics, map[string]any{}, "WORKSPACE_CLOSED")
}

// Invalidate the source after the query has captured it but before Core replies.
type changingIDEKernel struct {
	*testKernel
	app *App
	doc *document
}

func (k *changingIDEKernel) BuiltinNavigation(ctx context.Context, r core.LspBuiltinNavigationRequest) ([]core.PluginSemanticLocation, error) {
	_, err := onWindow(k.app, ctx, func(*App) (bool, error) {
		return true, k.doc.view.ApplyEdits([]editorview.TextEdit{{Text: "// new revision\n"}})
	})
	if err != nil {
		return nil, err
	}
	return k.testKernel.BuiltinNavigation(ctx, r)
}

func TestWorkspaceActionRejectChangedDocument(t *testing.T) {
	k := &changingIDEKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, k)
	p, conn := workspaceActionProject(t, h)
	_, d := openSyncDocumentText(t, h, p.root, "fixture.txt", "let service = 1\nprint(service)\n")
	k.app, k.doc = h.app, d
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	reply := make(chan any, 1)
	go func() {
		reply <- h.app.readWorkspaceQuery(ctx, conn, workspaceDefinition, workspaceQuery{Path: "fixture.txt", Line: 1, Column: 7, Limit: 20, CandidateLimit: 80})
	}()
	result := awaitValueWithin(t, h, 6*time.Second, reply, "stale navigation answer")
	if workspaceActionFailureCode(result) != "NOT_READY" || !d.dirty() {
		t.Fatalf("stale query=%+v dirty=%t", result, d.dirty())
	}
}

func TestWorkspaceActionPublishedDiagnosticsSymlinkAlias(t *testing.T) {
	realRoot := filepath.Join(t.TempDir(), "real-project")
	aliasRoot := filepath.Join(t.TempDir(), "alias-project")
	if err := os.MkdirAll(filepath.Join(realRoot, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realRoot, "src", "main.c"), []byte("int x;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realRoot, aliasRoot); err != nil {
		t.Skipf("symlink unavailable on this host: %v", err)
	}
	canonicalRoot, err := filepath.EvalSymlinks(realRoot)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(aliasRoot)
	p := h.app.project
	p.trust.codeAllowed.Store(true)
	request := connectWorkspaceActionClient(t, h, p)

	// Publish diagnostics under the canonical target path while the workspace root
	// is opened via a symlink alias (as macOS /var -> /private/var).
	set, err := buildDiagnosticsSet(canonicalRoot, "builder", []core.BuildDiagnostic{
		{Path: "src/main.c", Line: 1, Severity: "error", Message: "aliased error"},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.app.buildDiagnostics = map[string]*plugindiag.Set{"fixture": set}

	filtered := callIDEQuery(t, request, workspaceDiagnostics, map[string]any{"path": "src/main.c"}, "")
	if filtered.State != "snapshot" || filtered.Truncated || len(filtered.Diagnostics) != 1 ||
		filtered.Diagnostics[0].Path != "src/main.c" || filtered.Diagnostics[0].Message != "aliased error" {
		t.Fatalf("symlink-aliased diagnostics = %+v", filtered)
	}
}
