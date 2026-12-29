package workbench

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
)

// defaultFoldSource is A.java as it opens; lines are zero-based.
//
//	0 package demo;
//	2-3 two imports
//	5 public class A {
//	6-8 void first() { ... }
//	10-12 void second() { ... }
//	13 }
const defaultFoldSource = `package demo;

import java.util.List;
import java.util.Map;

public class A {
    void first() {
        work();
    }

    void second() {
        work();
    }
}
`

// defaultFoldRanges are the folding ranges a server reports for defaultFoldSource.
var defaultFoldRanges = []core.FoldingRange{
	{StartLine: 2, EndLine: 3, Kind: "imports"},
	{StartLine: 5, EndLine: 12},
	{StartLine: 6, EndLine: 7},
	{StartLine: 10, EndLine: 11},
}

// defaultFoldSymbols is the server's symbol tree for defaultFoldSource.
func defaultFoldSymbols(t *testing.T) json.RawMessage {
	return symbolsResult(t, symbolAt("A", 5, 5, 13, symbolAt("first", 6, 6, 8), symbolAt("second", 6, 10, 12)))
}

// newDefaultFoldFixture opens defaultFoldSource with a language server offering folding ranges
// and document symbols, with prefs as the effective editor preferences, and waits for the
// folding ranges request (op-1).
func newDefaultFoldFixture(t *testing.T, prefs core.EditorPreferences) *semanticFixture {
	t.Helper()
	kernel := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
	f := openSemanticFixtureText(t, newHarness(t, kernel), kernel, defaultFoldSource)
	// The document opened before prefs were set; treat them as the choices in force when it opened.
	f.h.app.editorPreferences = prefs
	f.d.folds.defaults.prefs = core.DefaultFoldingPreferencesOf(prefs)
	f.server.features = map[string]bool{featureFoldingRanges: true, featureDocumentSymbols: true}
	f.h.app.invalidator.Invalidate()
	f.waitForRequests(t, 1)
	if got := f.kernel.request(0).Operation; got != pluginSemanticFoldingRanges {
		t.Fatalf("first request = %q, want the folding ranges", got)
	}
	return f
}

func (f *semanticFixture) deliverFoldRanges(t *testing.T, operation string, ranges []core.FoldingRange) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"ranges": ranges})
	if err != nil {
		t.Fatal(err)
	}
	f.deliver(t, operation, "textDocument/foldingRange", data)
}

// awaitFolded waits for line's range to collapse. Core's answer collapses every picked range at
// once, so the others are collapsed by then too.
func (f *semanticFixture) awaitFolded(t *testing.T, line int) {
	t.Helper()
	f.h.await("default folding collapsed a range", func() bool { return f.d.view.Folded(line) })
}

func (f *semanticFixture) folded(lines ...int) map[int]bool {
	got := map[int]bool{}
	for _, line := range lines {
		got[line] = f.d.view.Folded(line)
	}
	return got
}

func TestDefaultFoldingCollapsesImportsOnceWithoutAskingForSymbols(t *testing.T) {
	f := newDefaultFoldFixture(t, core.EditorPreferences{FoldImportsByDefault: true})
	f.deliverFoldRanges(t, "op-1", defaultFoldRanges)
	f.awaitFolded(t, 2)
	if got := f.folded(2, 5, 6, 10); !got[2] || got[5] || got[6] || got[10] {
		t.Fatalf("folded = %v, want only the imports", got)
	}
	if got := f.kernel.requestCount(); got != 1 {
		t.Fatalf("requests = %d, want the folding ranges alone: imports need no symbols", got)
	}
	// The user opens the imports. A later answer for the same document leaves them open.
	f.d.view.ToggleFold(2)
	f.h.app.startDefaultFolds(f.p, f.d, defaultFoldRanges, f.d.view.Revision())
	f.h.settle()
	if f.d.view.Folded(2) {
		t.Fatal("default folding ran again and closed the imports the user opened")
	}
}

// A preference change leaves a document that was already open as it is, even when its first
// ranges arrive only after the change.
func TestDefaultFoldingKeepsTheChoicesOfWhenTheDocumentOpened(t *testing.T) {
	f := newDefaultFoldFixture(t, core.EditorPreferences{})
	f.h.app.editorPreferences = core.EditorPreferences{FoldImportsByDefault: true}
	f.deliverFoldRanges(t, "op-1", defaultFoldRanges)
	f.h.settle()
	if f.d.view.Folded(2) {
		t.Fatal("imports folded in a document opened while import folding was off")
	}
	if f.d.folds.defaults.phase != defaultFoldDone {
		t.Fatalf("phase = %d, want done", f.d.folds.defaults.phase)
	}
}

func TestDefaultFoldingCollapsesMethodsButKeepsTheCaretShown(t *testing.T) {
	f := newDefaultFoldFixture(t, core.EditorPreferences{FoldImportsByDefault: true, FoldMethodsByDefault: true})
	caret := f.d.view.TextSnapshot().LineStart(11)
	f.d.view.SetSelection(caret, caret)
	f.deliverFoldRanges(t, "op-1", defaultFoldRanges)
	f.waitForRequests(t, 2)
	if got := f.kernel.request(1).Operation; got != pluginSemanticDocumentSymbols {
		t.Fatalf("second request = %q, want the document symbols", got)
	}
	f.deliver(t, "op-2", pluginMethodDocumentSymbols, defaultFoldSymbols(t))
	f.awaitFolded(t, 6)
	// first() folds; second() holds the caret and stays open; the top-level class never folds.
	if got := f.folded(2, 5, 6, 10); !got[2] || got[5] || !got[6] || got[10] {
		t.Fatalf("folded = %v, want the imports and first()", got)
	}
	if anchor, active := f.d.view.SelectionOffsets(); anchor != caret || active != caret {
		t.Fatalf("selection moved to %d-%d", anchor, active)
	}
}

func TestDefaultFoldingReusesTheStructureSymbolsOfTheSameText(t *testing.T) {
	f := newDefaultFoldFixture(t, core.EditorPreferences{FoldMethodsByDefault: true})
	var symbols struct {
		Symbols []core.DocumentSymbol `json:"symbols"`
	}
	if err := json.Unmarshal(defaultFoldSymbols(t), &symbols); err != nil {
		t.Fatal(err)
	}
	f.h.app.editor.outline = outlineState{
		project: f.p, documentID: f.d.id, loaded: true, revision: f.d.view.Revision(), symbols: symbols.Symbols,
	}
	f.deliverFoldRanges(t, "op-1", defaultFoldRanges)
	f.awaitFolded(t, 6)
	if got := f.folded(2, 6, 10); got[2] || !got[6] || !got[10] {
		t.Fatalf("folded = %v, want the two methods", got)
	}
	if got := f.kernel.requestCount(); got != 1 {
		t.Fatalf("requests = %d, want no symbols request beside the Structure's", got)
	}
}

func TestDefaultFoldingSkipsAnEditedDocument(t *testing.T) {
	f := newDefaultFoldFixture(t, core.EditorPreferences{FoldImportsByDefault: true, FoldMethodsByDefault: true})
	// The user types before the server's ranges arrive: the answer for the opened text is
	// dropped, and ranges for the edited text start nothing.
	if !f.d.view.ApplyTextChange(editorview.PrepareTextChange(f.d.view.TextSnapshot(), "// note\n", 0)) {
		t.Fatal("edit failed")
	}
	f.h.app.startDefaultFolds(f.p, f.d, defaultFoldRanges, f.d.view.Revision())
	if f.d.folds.defaults.phase != defaultFoldDone {
		t.Fatalf("phase = %d, want done", f.d.folds.defaults.phase)
	}
	f.h.settle()
	if got := f.folded(3, 7, 11); got[3] || got[7] || got[11] {
		t.Fatalf("folded = %v, want nothing in an edited document", got)
	}
	if got := f.kernel.requestCount(); got != 1 {
		t.Fatalf("requests = %d, want no symbols request", got)
	}
}

func TestDefaultFoldingDoesNothingWithEveryCategoryOff(t *testing.T) {
	f := newDefaultFoldFixture(t, core.EditorPreferences{})
	// With nothing chosen the run ends as the ranges arrive, without asking Core.
	f.deliverFoldRanges(t, "op-1", defaultFoldRanges)
	if f.d.folds.defaults.phase != defaultFoldDone {
		t.Fatalf("phase = %d, want done", f.d.folds.defaults.phase)
	}
	f.h.settle()
	if got := f.folded(2, 6, 10); got[2] || got[6] || got[10] {
		t.Fatalf("folded = %v, want nothing", got)
	}
	if got := f.kernel.requestCount(); got != 1 {
		t.Fatalf("requests = %d, want no symbols request", got)
	}
}

func TestDefaultFoldingFallsBackToImportsWhenSymbolsFail(t *testing.T) {
	f := newDefaultFoldFixture(t, core.EditorPreferences{FoldImportsByDefault: true, FoldMethodsByDefault: true})
	f.deliverFoldRanges(t, "op-1", defaultFoldRanges)
	f.waitForRequests(t, 2)
	f.h.app.applyPluginSemanticEvent(f.server, core.BackendEvent{
		Type: pluginSemanticCompleted, OperationID: "op-2", Method: pluginMethodDocumentSymbols,
		Error: json.RawMessage(`{"code":-32603,"message":"internal"}`),
	})
	f.awaitFolded(t, 2)
	if got := f.folded(2, 6, 10); !got[2] || got[6] || got[10] {
		t.Fatalf("folded = %v, want the imports alone", got)
	}
}

func TestDefaultFoldingGivesUpOnSlowSymbolsAndLogsIt(t *testing.T) {
	f := newDefaultFoldFixture(t, core.EditorPreferences{FoldImportsByDefault: true, FoldMethodsByDefault: true})
	log := &faultLog{}
	f.h.app.logSink = log
	f.h.app.editor.defaultFolds.symbolsWait = time.Millisecond
	f.deliverFoldRanges(t, "op-1", defaultFoldRanges)
	f.awaitFolded(t, 2)
	if got := f.folded(2, 6, 10); !got[2] || got[6] || got[10] {
		t.Fatalf("folded = %v, want the imports alone", got)
	}
	log.mu.Lock()
	defer log.mu.Unlock()
	for _, event := range log.events {
		if event.event == backgroundFailedEvent && event.fields["operation"] == defaultFoldOperation {
			return
		}
	}
	t.Fatalf("no %s failure was logged: %v", defaultFoldOperation, log.events)
}

func TestDefaultFoldingFollowsAPluginProvidersRanges(t *testing.T) {
	f, k := newRegisteredProviderFixture(t, json.RawMessage(`{"foldingRange":{"function":"fixture.complete"}}`))
	f.h.app.editorPreferences = core.EditorPreferences{FoldImportsByDefault: true}
	prep := beginCompletionLanguageDiscovery(f)
	if !f.d.view.ApplyTextChange(editorview.PrepareTextChange(f.d.view.TextSnapshot(), "import a;\nimport b;\nimport c;\nrest", 0)) {
		t.Fatal("edit failed")
	}
	f.d.view.SetSelection(0, 0)
	// The fixture opens a one-line file; the text above stands for the file as it opened.
	f.d.folds.defaults.opened = f.d.view.Revision()
	f.h.app.finishPluginServerPreparation(prep, f.d.languageID, "", "", nil, nil)
	call := awaitValueWithin(t, f.h, 3*time.Second, k.requests, "folding provider")
	k.replyValue(call, json.RawMessage(`[{"startLine":0,"endLine":2,"kind":"imports"}]`))
	awaitStateWithin(t, f.h, 3*time.Second, "provider imports folded", func() bool { return f.d.view.Folded(0) })
}
