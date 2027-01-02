package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func TestWorkspaceDiagnosticsReachProblemsAndRejectLateBufferEvents(t *testing.T) {
	h := newHarnessWithEmptyPluginService(t)
	root := t.TempDir()
	path := filepath.Join(root, "dependency.txt")
	if err := os.WriteFile(path, []byte("dependency"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	uri, err := h.app.kernel.PluginDocumentURI(t.Context(), path, "auto")
	if err != nil {
		t.Fatal(err)
	}
	const owner = "dev.lithe.test.diagnostics"
	server := &pluginServer{project: h.app.project, session: &pluginservice.LanguageSession{PluginID: owner}}
	h.app.pluginServers = map[string]*pluginServer{owner: server}
	t.Cleanup(func() { h.app.pluginServers = nil })
	severity := int(plugindiag.SeverityError)
	event := core.PluginDiagnosticsEvent{
		URI:         uri,
		Diagnostics: []core.PluginDiagnostic{{Message: "missing argument", Severity: &severity}},
	}
	h.app.applyServerDiagnostics(server, event)
	openProblemsPanel(t, h)
	h.clickNamed(problemsTab(h, true, 1))
	awaitProblems(t, h)
	problemsDiagnosticRow(t, h, "missing argument")
	if h.app.project.docs.byPath(path) != nil || len(h.app.diagnosticsOnLine(owner, path, 0)) != 1 {
		t.Fatal("the unopened file should have one diagnostic without opening an editor")
	}
	if h.app.pluginProblemCount() != 1 || len(h.app.documentMarkers(path)) != 1 {
		t.Fatal("the status bar and markers should include the published problem")
	}
	h.app.applyServerDiagnostics(server, core.PluginDiagnosticsEvent{URI: uri})
	version := int64(1)
	event.Version = &version
	h.app.applyServerDiagnostics(server, event)
	awaitProblems(t, h)
	if h.app.problems.projectCount != 0 || h.app.pluginProblemCount() != 0 || len(h.app.diagnosticsOnLine(owner, path, 0)) != 0 {
		t.Fatal("a late buffer event restored withdrawn workspace diagnostics")
	}
}

func TestWorkspaceDiagnosticsRejectQueuedVersionsAfterAnEdit(t *testing.T) {
	h, _, d, server, _ := openDocumentForSyncTest(t)
	version := int64(1)
	event := core.PluginDiagnosticsEvent{
		URI:         d.sync.uri,
		Version:     &version,
		Diagnostics: []core.PluginDiagnostic{{Message: "original"}},
	}
	h.app.applyServerDiagnostics(server, event)
	if h.app.pluginProblemCount() != 1 {
		t.Fatal("the current buffer version was dropped")
	}
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Text: "edited"}}); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return !d.sync.running })
	h.app.applyServerDiagnostics(server, event)
	if h.app.pluginProblemCount() != 0 || len(h.app.diagnosticsOnLine(server.session.PluginID, d.path, 0)) != 0 {
		t.Fatal("a diagnostic for the previous revision survived the edit")
	}
}

func TestWorkspaceDiagnosticsWaitForChangeResult(t *testing.T) {
	for _, scenario := range []string{"change failed", "stale only", "current version", "withdrawn"} {
		t.Run(scenario, func(t *testing.T) {
			h, _, d, server, sk := openDocumentForSyncTest(t)
			sk.setWaitCtx(true)
			if scenario == "change failed" {
				sk.changeErr = errors.New("change failed")
			}
			if err := d.view.ApplyEdits([]editorview.TextEdit{{Text: "edited"}}); err != nil {
				t.Fatal(err)
			}
			awaitValueWithin(t, h, 3*time.Second, sk.changeStarted, "blocked Change")
			publish := func(version int64, message string) {
				h.app.applyServerDiagnostics(server, core.PluginDiagnosticsEvent{
					URI:         d.sync.uri,
					Version:     &version,
					Diagnostics: []core.PluginDiagnostic{{Message: message}},
				})
			}
			publish(1, "stale")
			if scenario == "current version" || scenario == "withdrawn" {
				publish(2, "current")
				if scenario == "withdrawn" {
					h.app.applyServerDiagnostics(server, core.PluginDiagnosticsEvent{URI: d.sync.uri})
				}
			}
			if h.app.pluginProblemCount() != 0 || len(h.app.diagnosticsOnLine(server.session.PluginID, d.path, 0)) != 0 {
				t.Fatal("a queued diagnostic was visible before Change returned")
			}
			sk.release()
			awaitDocumentState(t, h, func() bool { return !d.sync.running })
			got := h.app.diagnosticsOnLine(server.session.PluginID, d.path, 0)
			if scenario == "current version" {
				if h.app.pluginProblemCount() != 1 || len(got) != 1 || got[0].Message != "current" {
					t.Fatalf("the accepted version was lost: %+v", got)
				}
			} else if h.app.pluginProblemCount() != 0 || len(got) != 0 {
				t.Fatalf("unexpected diagnostics after %s: %+v", scenario, got)
			}
		})
	}
}

func TestDocumentMarkers(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	set := plugindiag.NewSet()
	if err := set.Replace("/w/A.java", []plugindiag.Diagnostic{
		{FileKey: "/w/A.java", Line: 2, Column: 4, EndLine: 2, EndColumn: 9, Severity: plugindiag.SeverityError, Message: "unused"},
		{FileKey: "/w/A.java", Line: 5, Column: 0, EndLine: 7, EndColumn: 3, Severity: plugindiag.SeverityInformation, Message: "spans lines"},
	}); err != nil {
		t.Fatal(err)
	}
	h.app.pluginDiagnostics = map[string]*plugindiag.Set{"java": set}

	markers := h.app.documentMarkers("/w/A.java")
	if len(markers) != 2 {
		t.Fatalf("markers = %+v", markers)
	}
	// A single-line diagnostic underlines the range the server reported.
	if markers[0].Line != 2 || markers[0].Start != 4 || markers[0].End != 9 {
		t.Fatalf("first marker = %+v", markers[0])
	}
	if markers[0].Severity != editorview.MarkerError {
		t.Fatalf("first severity = %d", markers[0].Severity)
	}
	// A diagnostic that spans lines underlines its first cell: the view draws one row
	// at a time.
	if markers[1].Line != 5 || markers[1].Start != 0 || markers[1].End != 1 {
		t.Fatalf("second marker = %+v", markers[1])
	}
	if markers[1].Severity != editorview.MarkerInfo {
		t.Fatalf("second severity = %d", markers[1].Severity)
	}

	if other := h.app.documentMarkers("/w/B.java"); len(other) != 0 {
		t.Fatalf("another file had markers: %+v", other)
	}
}

func TestDocumentMarkersWithoutAStore(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	if markers := h.app.documentMarkers("/w/A.java"); markers != nil {
		t.Fatalf("markers = %+v", markers)
	}
}

func TestPluginDocumentResolver(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "src", "Main.java")
	if err := os.WriteFile(path, []byte("class Main {}"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	resolve := h.app.pluginDocumentResolver()

	// Core may report a URI or a bare path; both place the same document. A relative
	// path is a workspace-relative identity, not an absolute one.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	uri, err := core.NewClient().PluginDocumentURI(ctx, path, "auto")
	if err != nil {
		t.Fatal(err)
	}
	for _, uri := range []string{uri, path, "src/Main.java"} {
		key, display, ok := resolve(uri)
		if !ok {
			t.Fatalf("%q did not resolve", uri)
		}
		if key != path {
			t.Fatalf("%q resolved to %q, want %q", uri, key, path)
		}
		if display != "src/Main.java" {
			t.Fatalf("%q displayed as %q", uri, display)
		}
	}

	// A document outside the workspace has no identity the problems list can open.
	if _, _, ok := resolve("file:///elsewhere/Other.java"); ok {
		t.Fatal("a document outside the workspace resolved")
	}
	if _, _, ok := resolve(""); ok {
		t.Fatal("an empty identity resolved")
	}
}

func TestStatusBarShowsProblemCount(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	index := -1
	for i := range catalog {
		if catalog[i].id == itemLSP {
			index = i
			break
		}
	}
	if index < 0 {
		t.Fatal("the status bar has no language item")
	}
	// Without diagnostics the item keeps saying that no server has started.
	if got := h.app.chromeStatusText(index); got != h.app.text.Status.LSPNotStarted {
		t.Fatalf("text = %q", got)
	}

	set := plugindiag.NewSet()
	if err := set.Replace("/w/A.java", []plugindiag.Diagnostic{
		{FileKey: "/w/A.java", Line: 0, Column: 0, EndLine: 0, EndColumn: 1, Severity: plugindiag.SeverityError, Message: "a"},
		{FileKey: "/w/A.java", Line: 1, Column: 0, EndLine: 1, EndColumn: 1, Severity: plugindiag.SeverityWarning, Message: "b"},
	}); err != nil {
		t.Fatal(err)
	}
	h.app.pluginDiagnostics = map[string]*plugindiag.Set{"java": set}
	if got, want := h.app.chromeStatusText(index), h.app.text.Status.Problems(2); got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
	// One problem has its own wording, so the count is not "1 problems".
	if err := set.Replace("/w/A.java", []plugindiag.Diagnostic{
		{FileKey: "/w/A.java", Line: 0, Column: 0, EndLine: 0, EndColumn: 1, Severity: plugindiag.SeverityError, Message: "a"},
	}); err != nil {
		t.Fatal(err)
	}
	if got, want := h.app.chromeStatusText(index), h.app.text.Status.Problems(1); got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
	if h.app.pluginProblemCount() != 1 {
		t.Fatalf("count = %d", h.app.pluginProblemCount())
	}
	// A server that fixed everything puts the item back to its idle text.
	set.ClearAll()
	if got := h.app.chromeStatusText(index); got != h.app.text.Status.LSPNotStarted {
		t.Fatalf("text = %q", got)
	}
}

func TestApplyPluginDiagnosticsWithoutAProject(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	// A window with no plugin stack ignores diagnostics instead of storing markers
	// for a document it cannot place.
	h.app.applyPluginDiagnostics("java", core.PluginDiagnosticsEvent{URI: "file:///a.java"})
	if h.app.pluginDiagnostics != nil {
		t.Fatalf("diagnostics = %v", h.app.pluginDiagnostics)
	}
}
