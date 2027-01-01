package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
)

// A desktop linked to a pre-query Core must still serve the original 11 tools.
// Use the linked checkout's independent fixture to select the expected contract.
func ideQueryFixture(t *testing.T) bool {
	t.Helper()
	_, err := os.Stat(contractfixture.CoreFixture("ide-api/code-queries.json"))
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return true
}

type queryReply struct {
	Diagnostics []struct {
		Path, Severity, Message, Code, Source string
		Line, Column                          int
	}
	Locations []struct {
		Path         string
		Line, Column int
	}
	Origin, State string
	Verified      *bool
	Truncated     bool
	Error         core.IDEFailure
}

func callIDEQuery(t *testing.T, request func(string, any) json.RawMessage, tool string, args map[string]any, wantError string) queryReply {
	t.Helper()
	raw := request("tools/call", map[string]any{"name": tool, "arguments": args})
	var envelope struct {
		IsError           bool
		StructuredContent queryReply
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.IsError != (wantError != "") || envelope.StructuredContent.Error.Code != wantError {
		t.Fatalf("%s: wanted error %q, got %s", tool, wantError, raw)
	}
	t.Logf("%s calls=1 resultBytes=%d", tool, len(raw))
	return envelope.StructuredContent
}

func TestIDEAPIPublishedDiagnostics(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p, _ := ideAPIProject(t, h)
	request := connectIDEAPIClient(t, h, p, core.IDEPermissions{})
	if !ideQueryFixture(t) {
		callIDEQuery(t, request, ideDiagnostics, map[string]any{}, "NOT_SUPPORTED")
		return
	}
	empty := callIDEQuery(t, request, ideDiagnostics, map[string]any{}, "")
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
	result := callIDEQuery(t, request, ideDiagnostics, map[string]any{"path": "src/main.example"}, "")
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
	warnings := callIDEQuery(t, request, ideDiagnostics, map[string]any{"severity": "warning"}, "")
	if len(warnings.Diagnostics) != 1 || warnings.Diagnostics[0].Message != "unused" {
		t.Fatalf("warnings=%+v", warnings)
	}
	page := callIDEQuery(t, request, ideDiagnostics, map[string]any{"limit": 1}, "")
	if len(page.Diagnostics) != 1 || page.Diagnostics[0] != d || !page.Truncated {
		t.Fatalf("limited=%+v", page)
	}
	h.app.beginBuildOperation(p, "build", "fixture", "", nil)
	building := callIDEQuery(t, request, ideDiagnostics, map[string]any{"severity": "all"}, "")
	if building.State != "building" || building.Verified == nil || *building.Verified || len(building.Diagnostics) != 3 {
		t.Fatalf("building=%+v", building)
	}
	p.trust.codeAllowed.Store(false)
	callIDEQuery(t, request, ideDiagnostics, map[string]any{}, "PERMISSION_DENIED")
}

func TestIDEAPIFileLocalQueries(t *testing.T) {
	p, request := startIDEAPIClient(t, core.IDEPermissions{})
	if !ideQueryFixture(t) {
		callIDEQuery(t, request, ideDefinition, map[string]any{"path": "a", "line": 1, "column": 1}, "NOT_SUPPORTED")
		return
	}
	source := "let service = 1\nprint(service)\n😀 service\n"
	if err := os.WriteFile(filepath.Join(p.root, "示例.txt"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"path": "示例.txt", "line": 3, "column": 4}
	defs := callIDEQuery(t, request, ideDefinition, args, "")
	if defs.Origin != "fileLocal" || len(defs.Locations) != 1 || defs.Locations[0].Path != "示例.txt" || defs.Locations[0].Line != 1 || defs.Locations[0].Column != 5 {
		t.Fatalf("definition=%+v", defs)
	}
	refs := callIDEQuery(t, request, ideReferences, args, "")
	if refs.Origin != "fileLocal" || len(refs.Locations) != 3 || refs.Locations[2].Column != 4 || len(p.docs.list) != 0 {
		t.Fatalf("references=%+v, tabs=%d", refs, len(p.docs.list))
	}
	args["column"] = 2
	callIDEQuery(t, request, ideReferences, args, "INVALID_ARGUMENTS")
	args["path"] = "../private.txt"
	callIDEQuery(t, request, ideDefinition, args, "INVALID_ARGUMENTS")
	callIDEQuery(t, request, ideDiagnostics, map[string]any{"limit": 101}, "INVALID_ARGUMENTS")
	callIDEQuery(t, request, ideDiagnostics, map[string]any{"execute": true}, "INVALID_ARGUMENTS")
}

func TestIDEAPIClangdQueries(t *testing.T) {
	if !ideQueryFixture(t) {
		t.Skip("the linked Core predates IDE code queries")
	}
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
	request := connectIDEAPIClient(t, h, p, core.IDEPermissions{})
	line, column := d.caretView().CaretUTF16()
	diag := callIDEQuery(t, request, ideDiagnostics, map[string]any{"path": "main.c"}, "")
	if len(diag.Diagnostics) != 1 || diag.Diagnostics[0].Line != 4 || !strings.Contains(diag.Diagnostics[0].Message, "missing") {
		t.Fatalf("clangd diagnostics=%+v", diag)
	}
	args := map[string]any{"path": "main.c", "line": 2, "column": 23}
	defs := callIDEQuery(t, request, ideDefinition, args, "")
	if defs.Origin != "languageServer" || len(defs.Locations) != 1 || defs.Locations[0].Path != "lib.h" || defs.Locations[0].Line != 1 || defs.Locations[0].Column != 5 {
		t.Fatalf("clangd definition=%+v", defs)
	}
	refs := callIDEQuery(t, request, ideReferences, args, "")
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
	if page := callIDEQuery(t, request, ideReferences, args, ""); len(page.Locations) != 1 || !page.Truncated {
		t.Fatalf("bounded references=%+v", page)
	}
	outside := callIDEQuery(t, request, ideDefinition, map[string]any{"path": "main.c", "line": 7, "column": 24}, "")
	if len(outside.Locations) != 0 || !outside.Truncated || outside.Origin != "languageServer" {
		t.Fatalf("project boundary=%+v", outside)
	}
	if l, c := d.caretView().CaretUTF16(); l != line || c != column {
		t.Fatalf("caret moved from (%d,%d) to (%d,%d)", line, column, l, c)
	}
	h.app.closeProject()
	awaitStateWithin(t, h, 10*time.Second, "close the authorized project", func() bool { return h.app.project == nil })
	h.settle()
	callIDEQuery(t, request, ideDiagnostics, map[string]any{}, "CONNECTION_FAILED")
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

func TestIDEAPIRejectChangedDocument(t *testing.T) {
	k := &changingIDEKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, k)
	p, conn := ideAPIProject(t, h)
	_, d := openSyncDocumentText(t, h, p.root, "fixture.txt", "let service = 1\nprint(service)\n")
	k.app, k.doc = h.app, d
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	reply := make(chan any, 1)
	go func() {
		reply <- h.app.ideAPICodeQuery(ctx, conn, ideDefinition, core.IDECodeQuery{Path: "fixture.txt", Line: 1, Column: 7, Limit: 20, CandidateLimit: 80})
	}()
	result := awaitValueWithin(t, h, 6*time.Second, reply, "stale navigation answer")
	if ideAPIFailureCode(result) != "NOT_READY" || !d.dirty() {
		t.Fatalf("stale query=%+v dirty=%t", result, d.dirty())
	}
}
