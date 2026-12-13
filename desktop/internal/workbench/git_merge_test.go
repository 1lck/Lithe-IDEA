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
	h.await("three-pane clean layout", func() bool {
		s := p.gitHistory.conflicts.selection
		d := p.docs.byPath(path)
		return s != nil && d != nil && s.merge.cleanActive() && s.merge.fresh(d) && s.merge.unresolvedCount() == 2
	})
	d := p.docs.byPath(path)
	s := p.gitHistory.conflicts.selection
	cv := s.merge.clean.view
	cleanInitial := crlf("heading\norig\nbetween\nb\n自动合并\n")
	if got := cv.TextSnapshot().String(); got != cleanInitial {
		t.Fatalf("clean centre text = %q, want %q (no Git markers)", got, cleanInitial)
	}
	if strings.Contains(cv.TextSnapshot().String(), "<<<<<<<") {
		t.Fatal("clean centre text must not contain Git conflict markers")
	}

	h.settleChain()
	h.clickNamed("Conflict 2 " + h.shared("desktop.gitMerge.acceptTheirs"))
	h.await("one conflict", func() bool {
		return s.merge.unresolvedCount() == 1 && !s.applying
	})
	want := crlf("heading\norig\nbetween\nc\n自动合并\n")
	if got := cv.TextSnapshot().String(); got != want {
		t.Fatalf("after theirs = %q, want %q", got, want)
	}

	h.settleChain()
	h.clickNamed("Conflict 1 " + h.shared("desktop.gitMerge.acceptOurs"))
	h.await("both accepted", func() bool {
		return s.merge.unresolvedCount() == 0 && !s.applying
	})
	resolved := crlf("heading\nleft\nbetween\nc\n自动合并\n")
	if got := cv.TextSnapshot().String(); got != resolved {
		t.Fatalf("result = %q, want %q", got, resolved)
	}
	// Working file on disk is still untouched until Save.
	if data, err := os.ReadFile(path); err != nil || string(data) != original {
		t.Fatalf("unexpected save before clicking Save: %q, %v", data, err)
	}

	// Undo restores clean text and conflict counts step by step.
	if !cv.Undo() || cv.TextSnapshot().String() != want || !cv.Undo() || cv.TextSnapshot().String() != cleanInitial {
		t.Fatal("each acceptance must be a single undo step")
	}
	s.merge.syncGitMergeCleanState()
	if s.merge.unresolvedCount() != 2 {
		t.Fatalf("unresolved after undo = %d, want 2", s.merge.unresolvedCount())
	}

	// Stale edit rejection when user edits while an acceptance is in flight.
	h.app.acceptGitMerge(p, d, s, []int{0}, gitMergeOurs)
	if !s.applying {
		t.Fatal("edit preparation did not start")
	}
	if err := cv.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: 0}, Text: "manual\r\n"}}); err != nil {
		t.Fatal(err)
	}
	h.await("stale edit rejected", func() bool { return !s.applying })
	if got := cv.TextSnapshot().String(); got != "manual\r\n"+cleanInitial {
		t.Fatalf("stale edit replaced manual work: %q", got)
	}

	// Resolve all and Save writes clean marker-free text to disk.
	h.settleChain()
	h.clickNamed(h.shared("desktop.gitMerge.acceptAllOurs"))
	h.await("all ours accepted", func() bool { return s.merge.unresolvedCount() == 0 && !s.applying })
	h.settleChain()
	h.clickNamed(h.shared("ui.save"))
	h.await("saved clean result", func() bool { return !d.saving && !d.dirty() })
	wantDisk := "manual\r\n" + oursFull
	if data, err := os.ReadFile(path); err != nil || string(data) != wantDisk {
		t.Fatalf("saved disk text = %q, want %q, err=%v", data, wantDisk, err)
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
		return s != nil && d != nil && s.merge.cleanActive() && s.merge.fresh(d) && s.merge.unresolvedCount() == 2
	})
	d := p.docs.byPath(path)
	s := p.gitHistory.conflicts.selection
	cv := s.merge.clean.view
	if got := cv.TextSnapshot().String(); got != base {
		t.Fatalf("clean centre text = %q, want %q", got, base)
	}
	if got := s.merge.resolvable(); got != 2 {
		t.Fatalf("resolvable = %d, want 2", got)
	}
	h.settleChain()
	h.clickNamed(h.shared("desktop.gitMerge.ignoreWhitespace"))
	h.await("whitespace relayout", func() bool { return s.merge.ignoreWhitespace && s.merge.fresh(d) })
	h.settleChain()
	h.clickNamed(i18n.SharedFormat(h.app.language(), "desktop.gitMerge.resolveSimple", map[string]string{"count": "2"}))
	h.await("simple conflicts resolved", func() bool { return s.merge.unresolvedCount() == 0 && !s.applying })
	want := "top\nbeta\nmid\nspace  \nend\n"
	if got := cv.TextSnapshot().String(); got != want {
		t.Fatalf("after resolve simple = %q, want %q", got, want)
	}
	if !cv.Undo() || cv.TextSnapshot().String() != base {
		t.Fatal("resolve simple must be one undo step")
	}
}

func TestGitMergeStagedMarkersFallbackAndFailedRelayout(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "staged.txt")
	content := "top\n<<<<<<< ours\nleft\n=======\nright\n>>>>>>> theirs\nbottom\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	// No index versions (staged file with markers): GitConflictVersions fails, falling back to
	// marker-only layout so Accept All Ours/Theirs still works.
	k := &operationConflictKernel{
		testKernel: conflictTestKernel(root),
		operation:  core.GitOperation{Kind: "merge"},
		markers:    []string{"staged.txt"},
	}
	h := newHarnessWithLanguages(t, k, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	p := h.openCommit(root)
	h.await("staged markers", func() bool { return len(p.gitHistory.markerPaths) == 1 })
	h.settleChain()
	h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
	h.clickNamed("staged.txt")
	h.await("marker-only layout", func() bool {
		s := p.gitHistory.conflicts.selection
		d := p.docs.byPath(path)
		return s != nil && d != nil && s.merge.failed && s.merge.fresh(d) && len(s.merge.layout.Blocks) == 1
	})
	d := p.docs.byPath(path)
	s := p.gitHistory.conflicts.selection
	// A failed relayout must mark the state not fresh so stale byte offsets cannot be applied.
	s.merge.layoutFailed = true
	if s.merge.fresh(d) {
		t.Fatal("fresh() must return false when layoutFailed is true")
	}
	s.merge.layoutFailed = false
	h.settleChain()
	h.clickNamed(h.shared("desktop.gitMerge.acceptAllTheirs"))
	h.await("staged marker accepted", func() bool { return !s.applying && d.view.TextSnapshot().String() == "top\nright\nbottom\n" })
}
