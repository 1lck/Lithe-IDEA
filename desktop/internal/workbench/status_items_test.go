package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func TestToggleLineEndingNormalizesLoneCRAndForcesFullLSPSync(t *testing.T) {
	cases := []struct {
		name         string
		initial      string
		wantFirst    string
		wantSecond   string
		wantFullSync bool
	}{
		{
			name:         "lone CR only toggles to CRLF then LF",
			initial:      "a\rb\rc",
			wantFirst:    "a\r\nb\r\nc",
			wantSecond:   "a\nb\nc",
			wantFullSync: true,
		},
		{
			name:         "lone CR before LF normalizes all breaks to CRLF then LF",
			initial:      "a\rb\nc",
			wantFirst:    "a\r\nb\r\nc",
			wantSecond:   "a\nb\nc",
			wantFullSync: true,
		},
		{
			name:         "CRLF before lone CR normalizes all breaks to LF then CRLF",
			initial:      "a\r\nb\rc",
			wantFirst:    "a\nb\nc",
			wantSecond:   "a\r\nb\r\nc",
			wantFullSync: true,
		},
		{
			name:         "trailing lone CR converts to CRLF then LF",
			initial:      "a\r",
			wantFirst:    "a\r\n",
			wantSecond:   "a\n",
			wantFullSync: true,
		},
		{
			name:         "LF keeps incremental sync",
			initial:      "a\nb",
			wantFirst:    "a\r\nb",
			wantSecond:   "a\nb",
			wantFullSync: false,
		},
		{
			name:         "CRLF keeps incremental sync",
			initial:      "a\r\nb",
			wantFirst:    "a\nb",
			wantSecond:   "a\r\nb",
			wantFullSync: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			_, d := openNote(t, h, tc.initial)
			service, err := pluginservice.Open(&testKernel{Client: core.NewClient()}, h.store, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			h.app.plugins = service
			d.sync.full = false
			d.sync.pending = []core.PluginTextChange{{Text: "stale"}}

			h.app.toggleLineEnding(d)
			if got := d.view.TextSnapshot().String(); got != tc.wantFirst {
				t.Fatalf("after first toggle text = %q, want %q", got, tc.wantFirst)
			}
			if tc.wantFullSync {
				if !d.sync.full || len(d.sync.pending) != 0 {
					t.Fatalf("sync state after lone-CR toggle = full:%v pending:%d, want full:true pending:0", d.sync.full, len(d.sync.pending))
				}
			} else if d.sync.full || len(d.sync.pending) != 2 {
				t.Fatalf("sync state after %s toggle = full:%v pending:%d, want full:false pending:2", tc.name, d.sync.full, len(d.sync.pending))
			}

			h.app.toggleLineEnding(d)
			if got := d.view.TextSnapshot().String(); got != tc.wantSecond {
				t.Fatalf("after second toggle text = %q, want %q", got, tc.wantSecond)
			}
		})
	}
}

func TestToggleReadOnlySyncsEditableSourcePreview(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("zero\none\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, path)
	h.settle()
	d := p.docs.byPath(path)
	if d == nil || d.tabless {
		t.Fatal("the file did not open in a tab")
	}
	h.app.pluginDiagnostics = map[string]*plugindiag.Set{"demo": problemSet(t,
		plugindiag.Diagnostic{FileKey: path, DisplayPath: "a.txt", Line: 0, Column: 0, Severity: plugindiag.SeverityError, Message: "broken"},
	)}
	h.app.markProblemsChanged()
	h.app.problems.show, h.app.problems.project = true, true
	openProblemsPanel(t, h)
	preview := &h.app.problems.preview
	h.clickNamed(problemsRowNamed(t, h, problemsDiagnosticRow(t, h, "broken")))
	awaitDocumentState(t, h, func() bool { return preview.view != nil && preview.doc == d })
	if d.view.ReadOnly() || preview.view.ReadOnly() {
		t.Fatalf("initial readOnly = doc:%v preview:%v, want false/false", d.view.ReadOnly(), preview.view.ReadOnly())
	}

	h.app.toggleReadOnly(d)
	if !d.view.ReadOnly() || !preview.view.ReadOnly() {
		t.Fatalf("after locking readOnly = doc:%v preview:%v, want true/true", d.view.ReadOnly(), preview.view.ReadOnly())
	}
	h.click(center(h.hit(preview.hit)))
	preview.view.GoToLine(1)
	if err := h.driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := d.view.TextSnapshot().String(); got != "zero\none\n" || d.dirty() {
		t.Fatalf("typing in locked preview changed document to %q (dirty=%v)", got, d.dirty())
	}
	if got := preview.view.TextSnapshot().String(); got != "zero\none\n" {
		t.Fatalf("typing in locked preview changed preview text to %q", got)
	}

	h.app.toggleReadOnly(d)
	if d.view.ReadOnly() || preview.view.ReadOnly() {
		t.Fatalf("after unlocking readOnly = doc:%v preview:%v, want false/false", d.view.ReadOnly(), preview.view.ReadOnly())
	}
	d.view.ApplyEdit(editorview.Edit{Text: "// "}, true)
	if got := preview.view.TextSnapshot().String(); got != "// zero\none\n" {
		t.Fatalf("edit in unlocked document did not mirror into preview: %q", got)
	}
	h.click(center(h.hit(preview.hit)))
	preview.view.GoToLine(2)
	if err := h.driver.Type("Y"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := d.view.TextSnapshot().String(); got != "// zero\nYone\n" {
		t.Fatalf("typing in unlocked preview = %q, want %q", got, "// zero\nYone\n")
	}

	// The same lock applies when a language server classifies a clean document
	// while its editable preview is still bound.
	h.saveAndWait(t, p, d)
	if d.dirty() || preview.view == nil || preview.doc != d {
		t.Fatal("saving did not preserve the editable preview")
	}
	h.app.openFileAtPositionWithReadOnly(p, path, 0, 0, false, true)
	if !d.view.ReadOnly() || !preview.view.ReadOnly() {
		t.Fatalf("navigation readOnly = doc:%v preview:%v, want true/true", d.view.ReadOnly(), preview.view.ReadOnly())
	}
	h.app.toggleReadOnly(d)
	if !d.view.ReadOnly() || !preview.view.ReadOnly() {
		t.Fatal("the status toggle unlocked a target the language server marked read-only")
	}
}
