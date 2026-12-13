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
)

func TestGitMergeCoreRanges(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	k := core.NewClient()
	for _, tc := range []struct {
		name, text, ours, theirs string
		valid                    bool
	}{
		{"diff3", "前\r\n<<<<<<< HEAD\r\n我的\r\n\r\n||||||| base\r\nold\r\n=======\r\n🙂\r\n>>>>>>> branch", "我的\r\n\r\n", "🙂\r\n", true},
		{"delete", "<<<<<<< HEAD\n=======\nline\n>>>>>>> branch\n", "", "line\n", true},
		{"empty right", "<<<<<<< HEAD\nline\n=======\n>>>>>>> branch\n", "line\n", "", true},
		{"missing divider", "<<<<<<< HEAD\nleft\n>>>>>>> other\n", "", "", false},
		{"extra divider", "<<<<<<< HEAD\na\n=======\nb\n=======\nc\n>>>>>>> other\n", "", "", false},
		{"nested", "<<<<<<< outer\n<<<<<<< inner\na\n=======\nb\n>>>>>>> inner\n=======\nc\n>>>>>>> outer\n", "", "", false},
		{"orphan", twoGitConflicts + "<<<<<<< unfinished\n", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := []byte(tc.text)
			nav, err := k.FindEditorText(ctx, source, core.EditorFindRequest{Query: gitConflictQuery, Regex: true, CaseSensitive: true})
			if err != nil {
				t.Fatal(err)
			}
			blocks, err := findGitMergeBlocks(ctx, k, source, nav)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.valid {
				if len(blocks) != 0 {
					t.Fatalf("unsafe blocks: %+v", blocks)
				}
				return
			}
			if len(blocks) != 1 {
				t.Fatalf("blocks = %+v, navigation = %+v", blocks, nav)
			}
			b := blocks[0]
			if tc.text[b.ours.Start:b.ours.End] != tc.ours || tc.text[b.theirs.Start:b.theirs.End] != tc.theirs {
				t.Fatalf("wrong side ranges %+v", b)
			}
			nav.Truncated = true
			if partial, err := findGitMergeBlocks(ctx, k, source, nav); err != nil || len(partial) != 0 {
				t.Fatalf("truncated ranges = %+v, %v", partial, err)
			}
		})
	}
}

func TestGitMergeDialogAcceptAndUndo(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "merge.txt")
	crlf := func(text string) string { return strings.ReplaceAll(text, "\n", "\r\n") }
	original := crlf(twoGitConflicts + "自动合并\n")
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	k := &operationConflictKernel{testKernel: conflictTestKernel(root), operation: core.GitOperation{Kind: "merge", ConflictedPaths: []string{"merge.txt"}}}
	h := newHarnessWithLanguages(t, k, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	p := h.openCommit(root)
	h.await("conflicted file", func() bool { return len(p.gitHistory.operation.ConflictedPaths) == 1 })
	h.settleChain()
	h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
	h.clickNamed("merge.txt")
	h.await("merge ranges", func() bool { d := p.docs.byPath(path); return d != nil && d.currentGitMerge() != nil })
	d := p.docs.byPath(path)
	d.gitConflicts.debounce = -1
	h.settleChain()
	h.clickNamed(h.shared("desktop.gitConflicts.next"))
	h.clickNamed(h.shared("desktop.gitMerge.acceptTheirs"))
	h.await("one conflict", func() bool { return len(d.gitConflicts.blocks) == 1 })
	want := crlf("heading\n<<<<<<< ours\nleft\n=======\nright\n>>>>>>> theirs\nbetween\nc\n自动合并\n")
	if got := d.view.TextSnapshot().String(); got != want {
		t.Fatalf("after theirs = %q", got)
	}
	h.settleChain()
	h.clickNamed(h.shared("desktop.gitMerge.acceptOurs"))
	h.await("both accepted", func() bool { return !d.gitConflicts.pending && len(d.gitConflicts.lines) == 0 })
	if got := d.view.TextSnapshot().String(); got != crlf("heading\nleft\nbetween\nc\n自动合并\n") || !d.dirty() {
		t.Fatalf("result = %q", got)
	}
	if !d.view.Undo() || d.view.TextSnapshot().String() != want || !d.view.Undo() || d.view.TextSnapshot().String() != original {
		t.Fatal("each acceptance must be a single undo step")
	}
	h.await("undo scan", func() bool { return len(d.gitConflicts.blocks) == 2 })
	s := p.gitHistory.conflicts.selection
	b := d.currentGitMerge()
	h.app.acceptGitMerge(p, d, s, b, true)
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
