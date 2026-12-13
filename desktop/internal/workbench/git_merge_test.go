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
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func strPtr(s string) *string { return &s }

func TestGitMergeCoreLayout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	k := core.NewClient()
	for _, tc := range []struct {
		name, text, ours, theirs string
		wantBlocks               int
	}{
		{"diff3", "前\r\n<<<<<<< HEAD\r\n我的\r\n\r\n||||||| base\r\nold\r\n=======\r\n🙂\r\n>>>>>>> branch", "我的\r\n\r\n", "🙂\r\n", 1},
		{"delete", "<<<<<<< HEAD\n=======\nline\n>>>>>>> branch\n", "", "line\n", 1},
		{"empty right", "<<<<<<< HEAD\nline\n=======\n>>>>>>> branch\n", "line\n", "", 1},
		{"missing divider", "<<<<<<< HEAD\nleft\n>>>>>>> other\n", "", "", 0},
		{"orphan trailing", twoGitConflicts + "<<<<<<< unfinished\n", "", "", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			layout, err := k.MergeLayout(ctx, core.MergeLayoutRequest{
				Ours:   tc.ours,
				Theirs: tc.theirs,
				Result: tc.text,
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(layout.Blocks) != tc.wantBlocks {
				t.Fatalf("blocks = %d (%+v), want %d", len(layout.Blocks), layout.Blocks, tc.wantBlocks)
			}
			if tc.wantBlocks != 1 {
				return
			}
			b := layout.Blocks[0]
			if tc.text[b.Ours.Bytes[0]:b.Ours.Bytes[1]] != tc.ours || tc.text[b.Theirs.Bytes[0]:b.Theirs.Bytes[1]] != tc.theirs {
				t.Fatalf("wrong side ranges %+v", b)
			}
		})
	}
}

func TestGitMergeDialogAcceptAndUndo(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "merge.txt")
	crlf := func(text string) string { return strings.ReplaceAll(text, "\n", "\r\n") }
	original := crlf(twoGitConflicts + "自动合并\n")
	oursFull := crlf("heading\nleft\nbetween\na\n自动合并\n")
	theirsFull := crlf("heading\nright\nbetween\nc\n自动合并\n")
	baseFull := crlf("heading\norig\nbetween\nb\n自动合并\n")
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	k := &operationConflictKernel{
		testKernel: conflictTestKernel(root),
		operation:  core.GitOperation{Kind: "merge", ConflictedPaths: []string{"merge.txt"}},
		versions: map[string]core.GitConflictVersions{
			"merge.txt": {Base: strPtr(baseFull), Ours: strPtr(oursFull), Theirs: strPtr(theirsFull)},
		},
	}
	h := newHarnessWithLanguages(t, k, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	p := h.openCommit(root)
	h.await("conflicted file", func() bool { return len(p.gitHistory.operation.ConflictedPaths) == 1 })
	h.settleChain()
	h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
	h.clickNamed("merge.txt")
	h.await("three-pane layout", func() bool {
		s := p.gitHistory.conflicts.selection
		d := p.docs.byPath(path)
		return s != nil && d != nil && s.merge.loaded && s.merge.fresh(d) && len(s.merge.layout.Blocks) == 2
	})
	d := p.docs.byPath(path)
	d.gitConflicts.debounce = -1
	h.settleChain()
	h.clickNamed("Conflict 2 " + h.shared("desktop.gitMerge.acceptTheirs"))
	h.await("one conflict", func() bool {
		s := p.gitHistory.conflicts.selection
		return s != nil && s.merge.fresh(d) && len(s.merge.layout.Blocks) == 1
	})
	want := crlf("heading\n<<<<<<< ours\nleft\n=======\nright\n>>>>>>> theirs\nbetween\nc\n自动合并\n")
	if got := d.view.TextSnapshot().String(); got != want {
		t.Fatalf("after theirs = %q", got)
	}
	h.settleChain()
	h.clickNamed("Conflict 1 " + h.shared("desktop.gitMerge.acceptOurs"))
	h.await("both accepted", func() bool {
		s := p.gitHistory.conflicts.selection
		return s != nil && s.merge.fresh(d) && len(s.merge.layout.Blocks) == 0 && !d.gitConflicts.pending && len(d.gitConflicts.lines) == 0
	})
	if got := d.view.TextSnapshot().String(); got != crlf("heading\nleft\nbetween\nc\n自动合并\n") || !d.dirty() {
		t.Fatalf("result = %q", got)
	}
	if !d.view.Undo() || d.view.TextSnapshot().String() != want || !d.view.Undo() || d.view.TextSnapshot().String() != original {
		t.Fatal("each acceptance must be a single undo step")
	}
	h.await("undo layout", func() bool {
		s := p.gitHistory.conflicts.selection
		return s != nil && s.merge.fresh(d) && len(s.merge.layout.Blocks) == 2
	})
	s := p.gitHistory.conflicts.selection
	h.app.acceptGitMerge(p, d, s, []int{0}, gitMergeOurs)
	if !s.applying {
		t.Fatal("edit preparation did not start")
	}
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: 0}, Text: "manual\r\n"}}); err != nil {
		t.Fatal(err)
	}
	h.await("stale edit rejected", func() bool { return !s.applying && !d.gitConflicts.pending })
	if got := d.view.TextSnapshot().String(); got != "manual\r\n"+original {
		t.Fatalf("stale edit replaced manual work: %q", got)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != original {
		t.Fatalf("unexpected save: %q, %v", data, err)
	}
}

func TestGitMergeResolveSimpleAndIgnoreWhitespace(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "simple.txt")
	base := "top\nalpha\nmid\nspace\nend\n"
	ours := "top\nalpha\nmid\nspace  \nend\n"
	theirs := "top\nbeta\nmid\nspace\nend\n"
	result := "top\n<<<<<<< ours\nalpha\n=======\nbeta\n>>>>>>> theirs\nmid\n<<<<<<< ours\nspace  \n=======\nspace\n>>>>>>> theirs\nend\n"
	if err := os.WriteFile(path, []byte(result), 0600); err != nil {
		t.Fatal(err)
	}
	k := &operationConflictKernel{
		testKernel: conflictTestKernel(root),
		operation:  core.GitOperation{Kind: "merge", ConflictedPaths: []string{"simple.txt"}},
		versions: map[string]core.GitConflictVersions{
			"simple.txt": {Base: strPtr(base), Ours: strPtr(ours), Theirs: strPtr(theirs)},
		},
	}
	h := newHarnessWithLanguages(t, k, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	p := h.openCommit(root)
	h.await("conflicted file", func() bool { return len(p.gitHistory.operation.ConflictedPaths) == 1 })
	h.settleChain()
	h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
	h.clickNamed("simple.txt")
	h.await("initial layout", func() bool {
		s := p.gitHistory.conflicts.selection
		d := p.docs.byPath(path)
		return s != nil && d != nil && s.merge.loaded && s.merge.fresh(d) && len(s.merge.layout.Blocks) == 2
	})
	d := p.docs.byPath(path)
	s := p.gitHistory.conflicts.selection
	if got := s.merge.resolvable(); got != 2 {
		// Both blocks are one-sided against base (block 0 only theirs changed; block 1 only ours changed).
		t.Fatalf("resolvable = %d, want 2", got)
	}
	h.settleChain()
	h.clickNamed(h.shared("desktop.gitMerge.ignoreWhitespace"))
	h.await("whitespace relayout", func() bool { return s.merge.ignoreWhitespace && s.merge.fresh(d) })
	h.settleChain()
	h.clickNamed(i18n.SharedFormat(h.app.language(), "desktop.gitMerge.resolveSimple", map[string]string{"count": "2"}))
	h.await("simple conflicts resolved", func() bool { return s.merge.fresh(d) && len(s.merge.layout.Blocks) == 0 })
	want := "top\nbeta\nmid\nspace  \nend\n"
	if got := d.view.TextSnapshot().String(); got != want {
		t.Fatalf("after resolve simple = %q, want %q", got, want)
	}
	if !d.view.Undo() || d.view.TextSnapshot().String() != result {
		t.Fatal("resolve simple must be one undo step")
	}
}
