package workbench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/gfx"
)

func TestLineOperationKeys(t *testing.T) {
	primary := gfx.ModifierControl
	cases := []struct {
		name  string
		event gfx.KeyEvent
		want  core.LineEditOperation
		ok    bool
	}{
		{"move up", gfx.KeyEvent{Key: gfx.KeyUp, Modifiers: gfx.ModifierAlt}, core.MoveLineUp, true},
		{"move down", gfx.KeyEvent{Key: gfx.KeyDown, Modifiers: gfx.ModifierAlt}, core.MoveLineDown, true},
		{"copy up", gfx.KeyEvent{Key: gfx.KeyUp, Modifiers: gfx.ModifierAlt | gfx.ModifierShift}, core.CopyLineUp, true},
		{"copy down", gfx.KeyEvent{Key: gfx.KeyDown, Modifiers: gfx.ModifierAlt | gfx.ModifierShift}, core.CopyLineDown, true},
		{"comment", gfx.KeyEvent{Text: "/", Modifiers: primary}, core.ToggleLineComment, true},
		{"delete", gfx.KeyEvent{Text: "K", Modifiers: primary | gfx.ModifierShift}, core.DeleteLine, true},
		{"plain arrow", gfx.KeyEvent{Key: gfx.KeyDown}, "", false},
		{"release", gfx.KeyEvent{Key: gfx.KeyDown, Modifiers: gfx.ModifierAlt, Release: true}, "", false},
	}
	for _, tc := range cases {
		got, ok := lineOperationFor(tc.event, primary)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: got %q %v", tc.name, got, ok)
		}
	}
}

func TestLineOperationsThroughCore(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "main.go")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, path)
	h.settle()
	doc := p.docs.byPath(path)
	if doc == nil {
		t.Fatal("document did not open")
	}
	awaitDocumentState(t, h, func() bool { return doc.view.Owns(h.driver.Snapshot().Focused) })
	doc.view.SetSelection(5, 5) // inside "two"
	run := func(op core.LineEditOperation) {
		t.Helper()
		h.app.runLineOperation(p, doc, op)
		h.settle()
	}
	run(core.MoveLineDown)
	if got := doc.view.TextSnapshot().String(); got != "one\nthree\ntwo\n" {
		t.Fatalf("move down = %q", got)
	}
	run(core.ToggleLineComment)
	if got := doc.view.TextSnapshot().String(); got != "one\nthree\n// two\n" {
		t.Fatalf("comment = %q", got)
	}
	run(core.DeleteLine)
	if got := doc.view.TextSnapshot().String(); got != "one\nthree\n" {
		t.Fatalf("delete = %q", got)
	}
	doc.view.Undo()
	if got := doc.view.TextSnapshot().String(); got != "one\nthree\n// two\n" {
		t.Fatalf("undo = %q", got)
	}
	doc.view.SetSelection(0, 0)
	run(core.MoveLineUp) // first line: a no-op
	if got := doc.view.TextSnapshot().String(); got != "one\nthree\n// two\n" {
		t.Fatalf("no-op = %q", got)
	}
}

func TestLineOperationShortcutRouting(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "main.go")
	const source = "one\n\nthree"
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, path)
	h.settle()
	doc := p.docs.byPath(path)
	if doc == nil {
		t.Fatal("document did not open")
	}
	awaitDocumentState(t, h, func() bool { return doc.view.Owns(h.driver.Snapshot().Focused) })
	up := gfx.KeyEvent{Target: doc.hit, Key: gfx.KeyUp, Modifiers: gfx.ModifierAlt}
	down := gfx.KeyEvent{Target: doc.hit, Key: gfx.KeyDown, Modifiers: gfx.ModifierAlt}
	comment := gfx.KeyEvent{Target: doc.hit, Text: "/", Modifiers: primaryModifier()}
	for _, tc := range []struct {
		start, end int
		event      gfx.KeyEvent
	}{
		{0, 0, up},
		{2, 2, up},
		{1, 3, up},
		{4, 4, comment},
		{len(source), len(source), down},
		{len(source) - 2, len(source) - 2, down},
	} {
		doc.view.SetSelection(tc.start, tc.end)
		if result, handled := h.app.lineEditKey(p, doc, tc.event); handled || result.Handled || result.Repaint {
			t.Fatalf("focused editor consumed no-op at [%d,%d]", tc.start, tc.end)
		}
		if result := h.app.documentKey(p, doc, tc.event); result.Handled || result.Repaint {
			t.Fatalf("documentKey consumed no-op at [%d,%d]: %+v", tc.start, tc.end, result)
		}
		if gotStart, gotEnd := doc.view.Selection(); gotStart != tc.start || gotEnd != tc.end {
			t.Fatalf("no-op changed selection from [%d,%d] to [%d,%d]", tc.start, tc.end, gotStart, gotEnd)
		}
		if result := h.app.lineEditShortcut(tc.event); result.Handled || result.Repaint {
			t.Fatalf("global shortcut consumed no-op at [%d,%d]", tc.start, tc.end)
		}
	}
	h.settle()
	if doc.view.Undo() {
		t.Fatal("no-op added an undo record")
	}
	doc.view.SetSelection(1, 1)
	if result := h.app.lineEditShortcut(down); !result.Handled {
		t.Fatal("move onto empty neighbor was refused")
	}
	h.settle()
	if got := doc.view.TextSnapshot().String(); got != "\none\nthree" {
		t.Fatalf("move onto empty neighbor = %q", got)
	}
	if !doc.view.Undo() || doc.view.TextSnapshot().String() != source {
		t.Fatal("move should undo in a single step")
	}
	if result, handled := h.app.lineEditKey(p, doc, comment); !handled || !result.Handled {
		t.Fatal("focused editor refused comment")
	}
	h.settle()
	if got := doc.view.TextSnapshot().String(); got != "// one\n\nthree" {
		t.Fatalf("comment = %q", got)
	}
}

func TestLineEditWindowMatchesDocument(t *testing.T) {
	client := core.NewClient()
	for _, tc := range []struct {
		name, prefix, selected, suffix string
	}{
		{"empty neighbor", "head\nprev\non", "", "e\n\nthree\nend"},
		{"mixed endings", "丙\nprev\r\n😀", "", "x\r\nnext\r\nthree\nend"},
		{"ends at line start", "head\nprev\n", "😀a\r\n中\n", "third\nfourth\nend"},
		{"terminal newline", "head\nprev\none\n", "", ""},
		{"last without newline", "head\nprev\none\n", "😀", ""},
		{"blank lines", "head\nprev\n", " \r\n\t\r\n", "😀\nnext\nend"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			source := tc.prefix + tc.selected + tc.suffix
			v := editorview.New(editorview.Config{Content: editorview.Prepare([]byte(source))})
			t.Cleanup(v.Close)
			start, end := len(tc.prefix), len(tc.prefix)+len(tc.selected)
			if !v.SetSelection(end, start) {
				t.Fatal("cannot set selection")
			}
			in, ok := v.LineEditInput()
			if !ok || in.StartByte() == 0 {
				t.Fatal("expected a local window with nonzero origin")
			}
			base := utf16Length(source[:in.StartByte()])
			for _, op := range []core.LineEditOperation{core.ToggleLineComment, core.DeleteLine, core.DuplicateLine, core.MoveLineUp, core.MoveLineDown, core.CopyLineUp, core.CopyLineDown} {
				req := core.LineEditRequest{Operation: op, Source: source, SelectionStart: utf16Length(tc.prefix), SelectionLength: utf16Length(tc.selected)}
				if op == core.ToggleLineComment {
					token := "//"
					req.CommentToken = &token
				}
				want, err := client.LineEdit(ctx, req)
				if err != nil {
					t.Fatalf("%s document: %v", op, err)
				}
				req.Source, req.SelectionStart, req.SelectionLength = in.Source, in.SelectionStart, in.SelectionLength
				applies, err := client.CanApplyLineEdit(ctx, req)
				if err != nil || applies != want.Applied {
					t.Fatalf("%s availability = %v, %v; want %v", op, applies, err, want.Applied)
				}
				got, err := client.LineEdit(ctx, req)
				if got.Applied {
					got.ReplacedStart += base
					got.SelectionStart += base
				}
				if err != nil || got != want {
					t.Fatalf("%s window = %+v, %v; document = %+v", op, got, err, want)
				}
			}
		})
	}
}

// Measure the complete request path, including extracting a window near EOF,
// deciding whether to consume the key and computing the background result.
func BenchmarkCurrentLineEditWindow(b *testing.B) {
	for _, size := range []struct {
		name  string
		lines int
	}{{"100KiB", 9310}, {"1MiB", 95326}, {"8MiB", 762600}} {
		b.Run(size.name, func(b *testing.B) {
			client := core.NewClient()
			const line = "0123456789\n"
			v := editorview.New(editorview.Config{Content: editorview.Prepare([]byte(strings.Repeat(line, size.lines)))})
			b.Cleanup(v.Close)
			pos := (size.lines - 2) * len(line)
			if !v.SetSelection(pos, pos) {
				b.Fatal("invalid caret")
			}
			token := "//"
			b.ReportAllocs()
			for b.Loop() {
				in, ok := v.LineEditInput()
				if !ok || len(in.Source) != 3*len(line) {
					b.Fatal("unexpected window")
				}
				req := core.LineEditRequest{Operation: core.ToggleLineComment, Source: in.Source, SelectionStart: in.SelectionStart, SelectionLength: in.SelectionLength, CommentToken: &token}
				if applies, err := client.CanApplyLineEdit(b.Context(), req); err != nil || !applies {
					b.Fatalf("availability = %v, %v", applies, err)
				}
				if got, err := client.LineEdit(b.Context(), req); err != nil || !got.Applied {
					b.Fatalf("edit = %+v, %v", got, err)
				}
			}
		})
	}
}

func TestEditorContextMenuRunsLineOperation(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	root := t.TempDir()
	path := filepath.Join(root, "main.go")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, path)
	h.settle()
	doc := p.docs.byPath(path)
	awaitDocumentState(t, h, func() bool { return doc.view.Owns(h.driver.Snapshot().Focused) })
	var at gfx.Point
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.ID == doc.hit {
			at = center(hit.Bounds)
		}
	}
	if err := h.driver.ClickButton(at.X, at.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.shows("Go To") || !h.shows("Code") {
		t.Fatalf("the context menu did not open: %v", h.driver.Snapshot().Labels)
	}
	doc.view.SetSelection(5, 5)
	h.clickNamed("Code")
	h.clickNamed("Delete Line")
	h.settle()
	if got := doc.view.TextSnapshot().String(); got != "one\nthree\n" {
		t.Fatalf("text = %q", got)
	}
}
