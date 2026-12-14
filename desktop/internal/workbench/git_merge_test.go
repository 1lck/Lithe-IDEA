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

func openThreePaneCleanMerge(t *testing.T, root, name, raw, base, ours, theirs string) (*harness, *project, *document, *gitConflictSelection) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	k := &operationConflictKernel{
		testKernel: conflictTestKernel(root),
		operation:  core.GitOperation{Kind: "merge", ConflictedPaths: []string{name}},
		versions: map[string]core.GitConflictVersions{
			name: {Base: strPtr(base), Ours: strPtr(ours), Theirs: strPtr(theirs)},
		},
	}
	h := newHarnessWithLanguages(t, k, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	p := h.openCommit(root)
	h.await("conflicted file", func() bool { return len(p.gitHistory.operation.ConflictedPaths) == 1 })
	h.settleChain()
	h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
	h.clickNamed(name)
	h.await("three-pane clean layout", func() bool {
		s := p.gitHistory.conflicts.selection
		d := p.docs.byPath(path)
		return s != nil && d != nil && s.merge.cleanActive() && s.merge.fresh(d)
	})
	d := p.docs.byPath(path)
	s := p.gitHistory.conflicts.selection
	return h, p, d, s
}

func TestGitMergeManualEditAndOpenInEditor(t *testing.T) {
	base := "heading\norig\nend\n"
	ours := "heading\nleft\nend\n"
	theirs := "heading\nright\nend\n"
	raw := "heading\n<<<<<<< ours\nleft\n=======\nright\n>>>>>>> theirs\nend\n"

	t.Run("ManualEditEnablesSave", func(t *testing.T) {
		h, _, _, s := openThreePaneCleanMerge(t, t.TempDir(), "merge.txt", raw, base, ours, theirs)
		cv := s.merge.clean.view
		if err := cv.ApplyEdits([]editorview.TextEdit{{
			Range: editorview.Range{Start: 0, End: cv.TextSnapshot().Len()},
			Text:  "heading\nmanual resolution\nend\n",
		}}); err != nil {
			t.Fatal(err)
		}
		h.app.invalidator.Invalidate()
		h.settle()
		saveHit := h.pageHit(h.shared("ui.save"))
		if saveHit.Disabled {
			t.Fatalf("Save button disabled after manual edit in clean pane (unresolvedCount=%d, cleanDirty=%v)",
				s.merge.unresolvedCount(), s.merge.cleanDirty)
		}
	})

	t.Run("OpenInEditorAppliesUnsavedCleanEdits", func(t *testing.T) {
		h, _, d, s := openThreePaneCleanMerge(t, t.TempDir(), "merge.txt", raw, base, ours, theirs)
		h.settleChain()
		h.clickNamed("Conflict 1 " + h.shared("desktop.gitMerge.acceptOurs"))
		h.await("accepted ours", func() bool { return s.merge.unresolvedCount() == 0 && !s.applying })
		h.settleChain()

		h.clickNamed(h.shared("desktop.gitConflicts.openEditor"))
		h.settleChain()
		if got := d.view.TextSnapshot().String(); got != ours || strings.Contains(got, "<<<<<<<") {
			t.Fatalf("Open in Editor did not apply clean merge edits: got=%q want=%q", got, ours)
		}
	})

	t.Run("OpenInEditorKeepsDialogAndCleanEditsWhenBlocked", func(t *testing.T) {
		h, p, d, s := openThreePaneCleanMerge(t, t.TempDir(), "merge.txt", raw, base, ours, theirs)
		h.settleChain()
		h.clickNamed("Conflict 1 " + h.shared("desktop.gitMerge.acceptOurs"))
		h.await("accepted ours", func() bool { return s.merge.unresolvedCount() == 0 && !s.applying })
		d.conflicted = true
		beforeDoc := d.view.TextSnapshot().String()
		h.settleChain()

		h.clickNamed(h.shared("desktop.gitConflicts.openEditor"))
		h.settleChain()
		if !p.gitHistory.conflicts.open || p.gitHistory.conflicts.selection != s {
			t.Fatalf("expected conflict dialog and selection to stay open when clean apply is blocked")
		}
		if got := s.merge.clean.view.TextSnapshot().String(); got != ours {
			t.Fatalf("clean merge edits lost when Open in Editor was blocked: got=%q want=%q", got, ours)
		}
		if got := d.view.TextSnapshot().String(); got != beforeDoc {
			t.Fatalf("d.view mutated despite d.conflicted=true: got=%q want=%q", got, beforeDoc)
		}
	})

	t.Run("MarkResolvedBlockedWhileCleanDirtyOrConflicted", func(t *testing.T) {
		h, p, d, s := openThreePaneCleanMerge(t, t.TempDir(), "merge.txt", raw, base, ours, theirs)
		d.gitConflicts.debounce = -1
		h.settleChain()
		h.clickNamed("Conflict 1 " + h.shared("desktop.gitMerge.acceptOurs"))
		h.await("accepted ours", func() bool { return s.merge.unresolvedCount() == 0 && !s.applying })
		h.settleChain()
		h.clickNamed(h.shared("ui.save"))
		h.await("saved and rescanned", func() bool {
			return !d.dirty() && !s.merge.cleanDirty && d.gitConflicts.computed && !d.gitConflicts.pending && d.gitConflicts.version == d.view.Revision()
		})
		if !h.app.gitConflictResolvable(p, d) {
			t.Fatal("expected Mark as Resolved to be enabled right after clean Save")
		}

		cv := s.merge.clean.view
		if err := cv.ApplyEdits([]editorview.TextEdit{{
			Range: editorview.Range{Start: 0, End: cv.TextSnapshot().Len()},
			Text:  "heading\nedited after save\nend\n",
		}}); err != nil {
			t.Fatal(err)
		}
		h.app.invalidator.Invalidate()
		h.settle()
		if !s.merge.cleanDirty || h.app.gitConflictResolvable(p, d) {
			t.Fatalf("expected Mark as Resolved to be disabled when cleanDirty=%v", s.merge.cleanDirty)
		}
		if markHit := h.pageHit(h.shared("desktop.gitConflicts.markResolved")); !markHit.Disabled {
			t.Fatal("Mark as Resolved UI button must be disabled while clean buffer has unsaved edits")
		}
	})

	t.Run("ApplyAndSaveRespectsDocumentConflicted", func(t *testing.T) {
		h, p, d, s := openThreePaneCleanMerge(t, t.TempDir(), "merge.txt", raw, base, ours, theirs)
		h.settleChain()
		h.clickNamed("Conflict 1 " + h.shared("desktop.gitMerge.acceptOurs"))
		h.await("accepted ours", func() bool { return s.merge.unresolvedCount() == 0 && !s.applying })
		d.conflicted = true
		before := d.view.TextSnapshot().String()
		h.app.applyAndSaveGitMerge(p, d, s)
		h.settle()
		if got := d.view.TextSnapshot().String(); got != before {
			t.Fatalf("applyAndSaveGitMerge overwrote d.view despite d.conflicted=true (got %q)", got)
		}
	})
}

func TestGitMergeManualEditAcrossBlockBoundary(t *testing.T) {
	t.Run("EditSpanningBlockStart", func(t *testing.T) {
		base := "head-line\norig0\nmid\norig1\nend\n"
		ours := "head-line\nleft0\nmid\nleft1\nend\n"
		theirs := "head-line\nright0\nmid\nright1\nend\n"
		raw := "head-line\n<<<<<<< ours\nleft0\n=======\nright0\n>>>>>>> theirs\nmid\n<<<<<<< ours\nleft1\n=======\nright1\n>>>>>>> theirs\nend\n"

		_, _, _, s := openThreePaneCleanMerge(t, t.TempDir(), "boundary.txt", raw, base, ours, theirs)
		cv := s.merge.clean.view
		b0Before := s.merge.blocks[0].resultBytes
		delStart := strings.Index(cv.TextSnapshot().String(), "line\nor")
		delEnd := delStart + len("line\nor")
		if err := cv.ApplyEdits([]editorview.TextEdit{{
			Range: editorview.Range{Start: delStart, End: delEnd},
			Text:  "",
		}}); err != nil {
			t.Fatal(err)
		}
		s.merge.syncGitMergeCleanState()
		b0After := s.merge.blocks[0].resultBytes
		if b0After[0] != delStart || b0After[1] != delStart+len("ig0\n") {
			t.Fatalf("block[0].resultBytes after cross-boundary edit: before=%v after=%v",
				b0Before, b0After)
		}
	})

	t.Run("InsertAtEmptyBaseBlock", func(t *testing.T) {
		base := "head\nend\n"
		ours := "head\nleft\nend\n"
		theirs := "head\nright\nend\n"
		raw := "head\n<<<<<<< ours\nleft\n=======\nright\n>>>>>>> theirs\nend\n"

		h, p, d, s := openThreePaneCleanMerge(t, t.TempDir(), "emptybase.txt", raw, base, ours, theirs)
		cv := s.merge.clean.view
		if s.merge.blocks[0].resultBytes != [2]int{5, 5} {
			t.Fatalf("expected empty base block at [5, 5], got %v", s.merge.blocks[0].resultBytes)
		}
		if err := cv.ApplyEdits([]editorview.TextEdit{{
			Range: editorview.Range{Start: 5, End: 5},
			Text:  "typed\n",
		}}); err != nil {
			t.Fatal(err)
		}
		s.merge.syncGitMergeCleanState()
		h.app.acceptGitMerge(p, d, s, []int{0}, gitMergeOurs)
		h.await("accept after typing at empty block", func() bool { return !s.applying })
		got := cv.TextSnapshot().String()
		if got != ours {
			t.Fatalf("accepting ours after typing at empty block left typed text: got=%q want=%q", got, ours)
		}
	})
}

func TestGitMergeSnapshotUndoAndHorizontalScroll(t *testing.T) {
	t.Run("UndoRestoresUnresolvedWhenAcceptedTextEqualsBaseText", func(t *testing.T) {
		base := "keep\n"
		ours := "keep\n"
		theirs := "change\n"
		raw := "<<<<<<< ours\nkeep\n=======\nchange\n>>>>>>> theirs\n"

		h, p, d, s := openThreePaneCleanMerge(t, t.TempDir(), "samebase.txt", raw, base, ours, theirs)
		cv := s.merge.clean.view
		h.app.acceptGitMerge(p, d, s, []int{0}, gitMergeOurs)
		h.await("accept identical to base", func() bool { return s.merge.unresolvedCount() == 0 && !s.applying })

		if !cv.Undo() {
			t.Fatalf("cv.Undo() returned false when accepted text equaled baseText")
		}
		s.merge.syncGitMergeCleanState()
		if s.merge.unresolvedCount() != 1 {
			t.Fatalf("after Undo, unresolvedCount = %d, want 1", s.merge.unresolvedCount())
		}
		if !cv.Redo() {
			t.Fatalf("cv.Redo() returned false")
		}
		s.merge.syncGitMergeCleanState()
		if s.merge.unresolvedCount() != 0 {
			t.Fatalf("after Redo, unresolvedCount = %d, want 0", s.merge.unresolvedCount())
		}
	})

	t.Run("SnapshotsKeyedByStateIDWithoutFullTextCopy", func(t *testing.T) {
		base := "heading\n" + strings.Repeat("line\n", 100) + "orig\nend\n"
		ours := "heading\n" + strings.Repeat("line\n", 100) + "left\nend\n"
		theirs := "heading\n" + strings.Repeat("line\n", 100) + "right\nend\n"
		raw := "heading\n" + strings.Repeat("line\n", 100) + "<<<<<<< ours\nleft\n=======\nright\n>>>>>>> theirs\nend\n"

		_, _, _, s := openThreePaneCleanMerge(t, t.TempDir(), "mem.txt", raw, base, ours, theirs)
		cv := s.merge.clean.view
		for i := range 5 {
			if err := cv.ApplyEdits([]editorview.TextEdit{{
				Range: editorview.Range{Start: 0, End: 0},
				Text:  string(rune('a' + i)),
			}}); err != nil {
				t.Fatal(err)
			}
			s.merge.syncGitMergeCleanState()
		}
		if len(s.merge.snapshots) < 6 {
			t.Fatalf("expected >= 6 snapshots recorded, got %d", len(s.merge.snapshots))
		}
		var _ map[uint64]gitMergeSnapshot = s.merge.snapshots
	})

	t.Run("HorizontalScrollDoesNotCrossBetweenSides", func(t *testing.T) {
		longLeft := strings.Repeat("L", 300)
		longRight := strings.Repeat("R", 300)
		longBase := strings.Repeat("B", 300)
		base := longBase + "\nend\n"
		ours := longLeft + "\nend\n"
		theirs := longRight + "\nend\n"
		raw := "<<<<<<< ours\n" + longLeft + "\n=======\n" + longRight + "\n>>>>>>> theirs\nend\n"

		h, _, d, s := openThreePaneCleanMerge(t, t.TempDir(), "hscroll.txt", raw, base, ours, theirs)
		if err := h.driver.Resize(1000, 700); err != nil {
			t.Fatal(err)
		}
		h.settle()

		m := &s.merge
		m.ours.view.SetScrollOffset(120, 0)
		h.app.syncGitMergeScroll(d, s, 400)
		tx, _ := m.theirs.view.ScrollOffset()
		cx, _ := m.clean.view.ScrollOffset()
		if tx != 0 || cx != 0 {
			t.Fatalf("scrolling ours horizontally affected other panes: theirs=%.1f clean=%.1f", tx, cx)
		}
	})
}
