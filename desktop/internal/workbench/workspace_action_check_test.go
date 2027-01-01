package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
)

func TestWorkspaceActionCheckUnavailable(t *testing.T) {
	p, request := startWorkspaceActionClient(t)
	args := map[string]any{"path": "closed.c"}
	if err := os.WriteFile(filepath.Join(p.root, "closed.c"), []byte("int f;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	result := callIDEQuery(t, request, workspaceCheckChanges, args, "")
	if result.State != "unavailable" || result.Verified == nil || *result.Verified || len(p.docs.list) != 0 {
		t.Fatalf("unopened document: %+v, tabs=%d", result, len(p.docs.list))
	}
	args["waitMilliseconds"] = 5001
	callIDEQuery(t, request, workspaceCheckChanges, args, "INVALID_ARGUMENTS")
	p.trust.codeAllowed.Store(false)
	callIDEQuery(t, request, workspaceCheckChanges, map[string]any{"path": "closed.c"}, "PERMISSION_DENIED")
}

// The request immediately follows the external write. Do not wait for a file
// watcher or the Problems window to catch up before invoking the real client.
func TestWorkspaceActionCheckChanges(t *testing.T) {
	h := clangdHarness(t)
	root := t.TempDir()
	h.open(root)
	const good = "int f(void) {\n  return 1;\n}\n"
	p, d, path := openClangdDocument(t, h, root, good)
	awaitStateWithin(t, h, 10*time.Second, "initial clangd publication", func() bool {
		return h.app.semanticDocumentReady(d) && d.sync.publication != nil
	})
	request := connectWorkspaceActionClient(t, h, p)
	args := map[string]any{"path": "main.c", "waitMilliseconds": 3000}
	check := func(want string, verified bool) queryReply {
		t.Helper()
		r := callIDEQuery(t, request, workspaceCheckChanges, args, "")
		if r.State != want || r.Scope != "document" || r.Verified == nil || *r.Verified != verified {
			t.Fatalf("want state %s, verified %v: %+v", want, verified, r)
		}
		return r
	}
	initial := check("clean", true)
	if initial.DocumentVersion < 1 || len(initial.Diagnostics) != 0 {
		t.Fatalf("initial=%+v", initial)
	}
	bad := strings.Replace(good, "return 1", "return missing_external", 1)
	if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	failed := check("errors", true)
	if failed.DocumentVersion <= initial.DocumentVersion || len(failed.Diagnostics) != 1 ||
		failed.Diagnostics[0].Path != "main.c" || failed.Diagnostics[0].Line != 2 ||
		!strings.Contains(failed.Diagnostics[0].Message, "missing_external") {
		t.Fatalf("external error: %+v", failed)
	}
	if err := os.WriteFile(path, []byte(good), 0600); err != nil {
		t.Fatal(err)
	}
	fixed := check("clean", true)
	if fixed.DocumentVersion <= failed.DocumentVersion || len(fixed.Diagnostics) != 0 {
		t.Fatalf("fixed=%+v", fixed)
	}
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Text: "// keep unsaved\n"}}); err != nil {
		t.Fatal(err)
	}
	check("unavailable", false)
	if !d.dirty() || !d.view.TextSnapshot().EqualBytes([]byte("// keep unsaved\n"+good)) {
		t.Fatal("checking discarded the editor's unsaved text")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != good {
		t.Fatalf("check wrote the document: %v", err)
	}
}

func TestDocumentCheckSignalLifetime(t *testing.T) {
	var s documentSync
	first := s.nextChange()
	if s.nextChange() != first {
		t.Fatal("one waiter channel per generation expected")
	}
	s.publication = &documentPublication{version: 1}
	s.reset()
	select {
	case <-first:
	default:
		t.Fatal("session reset did not release readers")
	}
	if s.publication != nil || s.nextChange() == first {
		t.Fatal("old publication survived a reset")
	}
	s.signalChange()
}

func TestWorkspaceActionSymbolsAndOutline(t *testing.T) {
	h := clangdHarness(t)
	root := t.TempDir()
	h.open(root)
	p, d, _ := openClangdDocument(t, h, root, "int named_symbol(void) { return 2; }\nint another(void) { return named_symbol(); }\n")
	awaitStateWithin(t, h, 10*time.Second, "clangd symbol capabilities", func() bool {
		server, ready := h.app.semanticServer(d)
		return ready && h.app.semanticDocumentReady(d) && server.features[featureDocumentSymbols] && server.features[featureWorkspaceSymbols]
	})
	request := connectWorkspaceActionClient(t, h, p)
	args := map[string]any{"path": "main.c", "limit": 1}
	one := callIDEQuery(t, request, workspaceOutline, args, "")
	if len(one.Symbols) != 1 || !one.Truncated || one.Symbols[0].Path != "main.c" || one.Symbols[0].Name != "named_symbol" || one.Symbols[0].Line != 1 || one.Symbols[0].Column != 5 {
		t.Fatalf("file outline: %+v", one)
	}
	found := callIDEQuery(t, request, workspaceSymbols, map[string]any{"query": "named_symbol"}, "")
	if len(found.Symbols) != 1 || found.Symbols[0].Name != "named_symbol" || found.Symbols[0].Path != "main.c" || found.Symbols[0].Line != 1 || found.Symbols[0].Column != 5 {
		t.Fatalf("workspace symbols: %+v", found)
	}
	callIDEQuery(t, request, workspaceSymbols, map[string]any{"query": " "}, "INVALID_ARGUMENTS")
	callIDEQuery(t, request, workspaceOutline, map[string]any{"path": "../other"}, "INVALID_ARGUMENTS")
}

func TestWorkspaceActionOutlineDepthAndLimit(t *testing.T) {
	tree := []core.DocumentSymbol{{Name: "Parent", Kind: 5, Children: []core.DocumentSymbol{
		{Name: "first", Kind: 6}, {Name: "second", Kind: 6},
	}}}
	page := workspaceOutlineRows("example", tree, 2)
	if !page.Truncated || len(page.Items) != 2 || page.Items[0].Depth != 0 || page.Items[1].Depth != 1 || page.Items[1].Name != "first" {
		t.Fatalf("page=%+v", page)
	}
}
