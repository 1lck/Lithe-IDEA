package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

func writeFakeVcsJSON(t *testing.T, root, name string, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".fakevcs", name), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestVcsConflictThreePaneMergeResolveAndClose(t *testing.T) {
	baseText := "heading\norig\nbetween\nb\n"
	conflictText := "heading\n<<<<<<< .mine\nleft\n=======\nright\n>>>>>>> .r12\nbetween\n<<<<<<< .mine\na\n=======\nc\n>>>>>>> .r12\n"
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "conflicts": 0,
	}
	h, root, p, view, state := setupVcsFixtureWorkspace(t, caps, func(root string) {
		if err := os.WriteFile(filepath.Join(root, "conflict.txt"), []byte(conflictText), 0o600); err != nil {
			t.Fatal(err)
		}
		writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
			{"path": "conflict.txt", "oldPath": nil, "status": "conflicted", "flags": []string{}},
			{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
		})
		writeFakeVcsJSON(t, root, "base_contents.json", map[string]any{
			"conflict.txt": map[string]any{"content": baseText, "binary": false},
		})
	})
	h.app.settings.DisableAutoSave = true
	// The Conflicts section exposes a Resolve… button when the provider supports conflicts.
	if !h.shows(h.shared("desktop.gitConflicts.resolve")) {
		t.Fatalf("expected %q button in VCS Conflicts section", h.shared("desktop.gitConflicts.resolve"))
	}

	h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
	h.await("VCS conflict dialog opened", func() bool { return p.gitHistory.conflicts.open })
	if h.shows(h.shared("desktop.gitConflicts.stagedTab")) {
		t.Fatal("VCS provider conflict dialog must not show Git Staged Markers tab")
	}

	h.clickNamed("conflict.txt")
	h.await("three-pane clean merge active", func() bool {
		s := p.gitHistory.conflicts.selection
		if s == nil {
			return false
		}
		d := p.docs.find(s.document)
		return d != nil && s.merge.cleanActive() && s.merge.fresh(d) && s.merge.unresolvedCount() == 2
	})

	s := p.gitHistory.conflicts.selection
	d := p.docs.find(s.document)
	conflictPath := d.path
	d.gitConflicts.debounce = -1
	cv := s.merge.clean.view
	if got := cv.TextSnapshot().String(); got != baseText {
		t.Fatalf("clean centre text = %q, want baseText %q", got, baseText)
	}
	if !h.shows(".mine") || !h.shows(".r12") {
		t.Fatalf("expected .mine and .r12 pane labels in merge view")
	}

	// Accept block 2 theirs, then block 1 ours, verify Undo restores count, then accept all ours.
	lang := h.app.language()
	c2Theirs := i18n.SharedFormat(lang, "desktop.gitMerge.conflictN", map[string]string{"n": "2"}) + " " + h.shared("desktop.gitMerge.acceptTheirs")
	c1Ours := i18n.SharedFormat(lang, "desktop.gitMerge.conflictN", map[string]string{"n": "1"}) + " " + h.shared("desktop.gitMerge.acceptOurs")
	h.settleChain()
	h.clickNamed(c2Theirs)
	h.await("one unresolved conflict left", func() bool { return s.merge.unresolvedCount() == 1 && !s.applying })
	h.settleChain()
	h.clickNamed(c1Ours)
	h.await("all blocks resolved", func() bool { return s.merge.unresolvedCount() == 0 && !s.applying })
	wantMerged := "heading\nleft\nbetween\nc\n"
	if got := cv.TextSnapshot().String(); got != wantMerged {
		t.Fatalf("merged clean text = %q, want %q", got, wantMerged)
	}
	if !cv.Undo() {
		t.Fatal("Undo failed")
	}
	s.merge.syncGitMergeCleanState()
	if s.merge.unresolvedCount() != 1 {
		t.Fatalf("unresolvedCount after Undo = %d, want 1", s.merge.unresolvedCount())
	}
	h.app.invalidator.Invalidate()
	h.settleChain()

	// Mark as Resolved must stay disabled before saving the clean result.
	if markHit := h.pageHit(h.shared("desktop.gitConflicts.markResolved")); !markHit.Disabled {
		t.Fatal("Mark as Resolved must remain disabled while merge edits are unsaved")
	}
	if allOursHit := h.pageHit(h.shared("desktop.gitMerge.acceptAllOurs")); allOursHit.Disabled {
		t.Fatal("Accept All Ours must be enabled after Undo reopened a conflict")
	}
	h.clickNamed(h.shared("desktop.gitMerge.acceptAllOurs"))
	h.await("all ours accepted", func() bool { return s.merge.unresolvedCount() == 0 && !s.applying })
	h.settleChain()
	h.clickNamed(h.shared("ui.save"))
	h.await("saved clean result", func() bool {
		return !d.dirty() && !s.merge.cleanDirty && d.gitConflicts.computed && !d.gitConflicts.pending &&
			d.gitConflicts.version == d.view.Revision() && len(d.gitConflicts.lines) == 0
	})
	wantDisk := "heading\nleft\nbetween\nc\n"
	if data, err := os.ReadFile(conflictPath); err != nil || string(data) != wantDisk {
		t.Fatalf("saved file = %q, %v; want %q", data, err, wantDisk)
	}

	h.settleChain()
	h.clickNamed(h.shared("desktop.gitConflicts.markResolved"))
	h.await("VCS resolve completed and dialog closed", func() bool {
		return !view.isBusy() && state.change("conflict.txt") == nil && !p.gitHistory.conflicts.open
	})
	req := readVcsFixtureRequest(t, root, "resolve.json")
	if !slices.Equal(req.Paths, []string{"conflict.txt"}) {
		t.Fatalf("resolve.json paths = %v, want [conflict.txt]", req.Paths)
	}
}

func TestVcsConflictRowContextMenuAndFileMenuPreselect(t *testing.T) {
	conflictText := "heading\n<<<<<<< .mine\nleft\n=======\nright\n>>>>>>> .r12\n"
	t.Run("RowAndFileMenusOpenAndPreselect", func(t *testing.T) {
		caps := map[string]int{
			"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "conflicts": 0,
		}
		h, root, p, _, _ := setupVcsFixtureWorkspace(t, caps, func(root string) {
			if err := os.WriteFile(filepath.Join(root, "conflict.txt"), []byte(conflictText), 0o600); err != nil {
				t.Fatal(err)
			}
			writeFakeVcsJSON(t, root, "base_contents.json", map[string]any{
				"conflict.txt": map[string]any{"content": "heading\norig\n", "binary": false},
			})
		})
		// Row context menu opens conflict dialog pre-selecting conflict.txt.
		h.rightClickNamed("conflict.txt")
		if !h.hasPopupMenuItem(h.shared("desktop.gitConflicts.resolve")) {
			t.Fatalf("row context menu missing Resolve…: %v", h.topMenuItems())
		}
		h.popupClick(h.shared("desktop.gitConflicts.resolve"))
		h.await("row context menu opened and preselected conflict.txt", func() bool {
			s := p.gitHistory.conflicts.selection
			if !p.gitHistory.conflicts.open || s == nil || s.path != "conflict.txt" {
				return false
			}
			d := p.docs.find(s.document)
			return d != nil && s.merge.cleanActive() && s.merge.fresh(d)
		})
		h.clickNamed(h.shared("desktop.gitReview.close"))
		h.settle()

		// Editor context menu -> Fake VCS submenu offers Resolve… and opens dialog pre-selecting conflict.txt.
		workingCopy := root
		if len(p.vcs.detection.Roots) > 0 {
			workingCopy = p.vcs.detection.Roots[0].Path
		}
		conflictPath := filepath.Join(workingCopy, "conflict.txt")
		h.app.openFile(p, conflictPath)
		h.await("conflict.txt opened in editor", func() bool {
			return p.selectedDocument(p.docs.group) != nil && p.selectedDocument(p.docs.group).path == conflictPath
		})
		h.settleChain()
		d := p.selectedDocument(p.docs.group)
		cell, ok := d.view.CaretRect()
		if !ok {
			t.Fatal("caret rect unavailable")
		}
		if err := h.driver.ClickButton(cell.X+20, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		h.popupClick("Fake VCS")
		h.settle()
		if !h.hasPopupMenuItem(h.shared("desktop.gitConflicts.resolve")) {
			t.Fatalf("file VCS submenu missing Resolve…: %v", h.topMenuItems())
		}
		h.popupClick(h.shared("desktop.gitConflicts.resolve"))
		h.await("file menu opened and preselected conflict.txt", func() bool {
			s := p.gitHistory.conflicts.selection
			return p.gitHistory.conflicts.open && s != nil && s.path == "conflict.txt" && s.merge.cleanActive()
		})
	})

	t.Run("GatedWithoutConflictsCapability", func(t *testing.T) {
		caps := map[string]int{
			"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0,
		}
		h, root, p, _, _ := setupVcsFixtureWorkspace(t, caps, func(root string) {
			if err := os.WriteFile(filepath.Join(root, "conflict.txt"), []byte(conflictText), 0o600); err != nil {
				t.Fatal(err)
			}
		})
		if h.shows(h.shared("desktop.gitConflicts.resolve")) {
			t.Fatal("VCS Conflicts section unexpectedly exposed Resolve… without conflicts capability")
		}
		h.rightClickNamed("conflict.txt")
		if h.hasPopupMenuItem(h.shared("desktop.gitConflicts.resolve")) {
			t.Fatalf("row menu unexpectedly offered Resolve… without conflicts capability: %v", h.topMenuItems())
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settle()

		conflictPath := filepath.Join(root, "conflict.txt")
		h.app.openFile(p, conflictPath)
		h.await("conflict.txt opened in editor", func() bool {
			return p.selectedDocument(p.docs.group) != nil && p.selectedDocument(p.docs.group).path == conflictPath
		})
		h.settleChain()
		d := p.selectedDocument(p.docs.group)
		cell, ok := d.view.CaretRect()
		if !ok {
			t.Fatal("caret rect unavailable")
		}
		if err := h.driver.ClickButton(cell.X+20, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if h.hasPopupMenuItem("Fake VCS") {
			h.popupClick("Fake VCS")
			h.settle()
			if h.hasPopupMenuItem(h.shared("desktop.gitConflicts.resolve")) {
				t.Fatalf("file VCS submenu unexpectedly offered Resolve… without conflicts capability: %v", h.topMenuItems())
			}
		}
	})
}

func TestVcsConflictEditorNavigationWithoutGitRepo(t *testing.T) {
	conflictText := "heading\n<<<<<<< .mine\nleft\n=======\nright\n>>>>>>> .r12\nbetween\n<<<<<<< .mine\na\n||||||| .r11\nb\n=======\nc\n>>>>>>> .r12\n"
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "conflicts": 0,
	}
	h, root, p, _, _ := setupVcsFixtureWorkspace(t, caps, func(root string) {
		if err := os.WriteFile(filepath.Join(root, "conflict.txt"), []byte(conflictText), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	h.app.settings.DisableAutoSave = true
	if p.git.isRepository() {
		t.Fatal("expected non-Git workspace")
	}
	conflictPath := filepath.Join(root, "conflict.txt")
	h.app.openFile(p, conflictPath)
	h.await("document opened", func() bool { return p.docs.byPath(conflictPath) != nil })
	d := p.docs.byPath(conflictPath)
	d.gitConflicts.debounce = -1
	h.await("non-Git VCS conflict scan finished", func() bool {
		return d.gitConflicts.computed && !d.gitConflicts.pending && len(d.gitConflicts.lines) == 2
	})
	h.settleChain()
	wantLabel := i18n.SharedFormat(h.app.language(), "desktop.gitConflicts.count", map[string]string{"count": "2"})
	if !h.shows(wantLabel) || !h.shows(h.shared("desktop.gitConflicts.next")) || !h.shows(h.shared("desktop.gitConflicts.previous")) {
		t.Fatalf("expected neutral editor conflict banner %q in non-Git VCS workspace", wantLabel)
	}
	if strings.Contains(wantLabel, "Git") {
		t.Fatalf("conflict navigation banner still mentions Git: %q", wantLabel)
	}

	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	d.view.GoToLine(0)
	h.clickNamed(h.shared("desktop.gitConflicts.next"))
	if line, _ := d.view.Caret(); line != 1 {
		t.Fatalf("first next conflict line = %d, want 1", line)
	}
	h.clickNamed(h.shared("desktop.gitConflicts.next"))
	if line, _ := d.view.Caret(); line != 7 {
		t.Fatalf("second next conflict line = %d, want 7", line)
	}
	h.clickNamed(h.shared("desktop.gitConflicts.previous"))
	if line, _ := d.view.Caret(); line != 1 {
		t.Fatalf("previous conflict line = %d, want 1", line)
	}
	wantNav := [][2]string{
		{"vcs.conflict.navigate", string(surfaceButton)},
		{"vcs.conflict.navigate", string(surfaceButton)},
		{"vcs.conflict.navigate", string(surfaceButton)},
	}
	if got := recordedPerformedActions(logger); !slices.Equal(got, wantNav) {
		t.Fatalf("VCS editor conflict navigation performed actions = %v, want %v", got, wantNav)
	}

	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: d.view.TextSnapshot().Len()}, Text: "resolved\n"}}); err != nil {
		t.Fatal(err)
	}
	h.await("conflict banner cleared after resolving markers", func() bool {
		return !d.gitConflicts.pending && len(d.gitConflicts.lines) == 0
	})
	h.settleChain()
	if h.shows(h.shared("desktop.gitConflicts.next")) {
		t.Fatal("conflict navigation remained visible after clearing markers")
	}
	data, err := os.ReadFile(conflictPath)
	if err != nil || string(data) != conflictText {
		t.Fatalf("conflict scan touched disk: %q, %v", data, err)
	}
}

func TestBuildConflictSidesFromBlocks(t *testing.T) {
	t.Run("TwoWayAndCRLFAndDiff3", func(t *testing.T) {
		k := core.NewClient()
		raw := "head\r\n<<<<<<< .mine\r\nleft\r\n||||||| .r11\r\norig\r\n=======\r\nright\r\n>>>>>>> .r12\r\nmid\r\n<<<<<<< .mine\r\n\r\n=======\r\ninserted\r\n>>>>>>> .r12\r\ntail\r\n"
		layout, err := k.MergeLayout(t.Context(), core.MergeLayoutRequest{Result: raw})
		if err != nil {
			t.Fatal(err)
		}
		ours, theirs, ok := buildConflictSidesFromBlocks(raw, layout.Blocks)
		if !ok {
			t.Fatal("expected buildConflictSidesFromBlocks to succeed")
		}
		wantOurs := "head\r\nleft\r\nmid\r\n\r\ntail\r\n"
		wantTheirs := "head\r\nright\r\nmid\r\ninserted\r\ntail\r\n"
		if ours != wantOurs || theirs != wantTheirs {
			t.Fatalf("ours=%q theirs=%q; want ours=%q theirs=%q", ours, theirs, wantOurs, wantTheirs)
		}
	})

	t.Run("MultibyteUnicodeAndEmojiAndEmptySide", func(t *testing.T) {
		k := core.NewClient()
		raw := "前导 🙂\n<<<<<<< .mine\n我的 🚀\n||||||| .r11\n旧版 🧩\n=======\n你的 🎉\n>>>>>>> .r12\n中间 中文\n<<<<<<< .mine\n=======\n新增 ✨\n>>>>>>> .r12\n结尾 🏁\n"
		layout, err := k.MergeLayout(t.Context(), core.MergeLayoutRequest{Result: raw})
		if err != nil {
			t.Fatal(err)
		}
		ours, theirs, ok := buildConflictSidesFromBlocks(raw, layout.Blocks)
		if !ok {
			t.Fatal("expected buildConflictSidesFromBlocks to succeed on multibyte Unicode/Emoji and empty side")
		}
		wantOurs := "前导 🙂\n我的 🚀\n中间 中文\n结尾 🏁\n"
		wantTheirs := "前导 🙂\n你的 🎉\n中间 中文\n新增 ✨\n结尾 🏁\n"
		if ours != wantOurs || theirs != wantTheirs {
			t.Fatalf("ours=%q theirs=%q; want ours=%q theirs=%q", ours, theirs, wantOurs, wantTheirs)
		}
	})

	t.Run("EmptyAndInvalidBlocks", func(t *testing.T) {
		if _, _, ok := buildConflictSidesFromBlocks("clean\n", nil); ok {
			t.Fatal("expected ok=false for empty blocks")
		}
		if _, _, ok := buildConflictSidesFromBlocks("abc", []core.MergeBlock{{
			Whole: core.MergeRange{Bytes: [2]int{0, 10}},
		}}); ok {
			t.Fatal("expected ok=false for out-of-bounds range")
		}
		if _, _, ok := buildConflictSidesFromBlocks("abcdef", []core.MergeBlock{
			{Whole: core.MergeRange{Bytes: [2]int{2, 4}}, Ours: core.MergeRange{Bytes: [2]int{2, 3}}, Theirs: core.MergeRange{Bytes: [2]int{3, 4}}},
			{Whole: core.MergeRange{Bytes: [2]int{3, 5}}, Ours: core.MergeRange{Bytes: [2]int{3, 4}}, Theirs: core.MergeRange{Bytes: [2]int{4, 5}}},
		}); ok {
			t.Fatal("expected ok=false for overlapping blocks")
		}
		for _, tc := range []struct {
			name  string
			block core.MergeBlock
		}{
			{"OursStartsBeforeWhole", core.MergeBlock{Whole: core.MergeRange{Bytes: [2]int{4, 10}}, Ours: core.MergeRange{Bytes: [2]int{2, 6}}, Theirs: core.MergeRange{Bytes: [2]int{6, 8}}}},
			{"OursEndsAfterWhole", core.MergeBlock{Whole: core.MergeRange{Bytes: [2]int{2, 8}}, Ours: core.MergeRange{Bytes: [2]int{4, 10}}, Theirs: core.MergeRange{Bytes: [2]int{5, 7}}}},
			{"TheirsStartsBeforeWhole", core.MergeBlock{Whole: core.MergeRange{Bytes: [2]int{4, 10}}, Ours: core.MergeRange{Bytes: [2]int{5, 7}}, Theirs: core.MergeRange{Bytes: [2]int{1, 6}}}},
			{"TheirsEndsAfterWhole", core.MergeBlock{Whole: core.MergeRange{Bytes: [2]int{2, 8}}, Ours: core.MergeRange{Bytes: [2]int{3, 5}}, Theirs: core.MergeRange{Bytes: [2]int{6, 10}}}},
		} {
			if _, _, ok := buildConflictSidesFromBlocks("0123456789ab", []core.MergeBlock{tc.block}); ok {
				t.Fatalf("%s: expected ok=false when non-empty side range leaves Whole", tc.name)
			}
		}
		// Empty side ranges (e.g. [0, 0]) remain valid even when outside Whole.
		ours, theirs, ok := buildConflictSidesFromBlocks("0123456789", []core.MergeBlock{{
			Whole:  core.MergeRange{Bytes: [2]int{4, 8}},
			Ours:   core.MergeRange{Bytes: [2]int{0, 0}},
			Theirs: core.MergeRange{Bytes: [2]int{5, 7}},
		}})
		if !ok || ours != "012389" || theirs != "01235689" {
			t.Fatalf("empty side outside Whole = (%q, %q, ok=%v), want (\"012389\", \"01235689\", true)", ours, theirs, ok)
		}
	})
}

func TestVcsConflictFallbacksAndLifecycle(t *testing.T) {
	t.Run("MarkerlessTreeConflictFallsBackToSingleEditorAndResolves", func(t *testing.T) {
		caps := map[string]int{
			"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "conflicts": 0,
		}
		h, _, p, view, state := setupVcsFixtureWorkspace(t, caps, func(root string) {
			if err := os.WriteFile(filepath.Join(root, "tree.txt"), []byte("plain file without markers\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
				{"path": "tree.txt", "oldPath": nil, "status": "modified", "flags": []string{"treeConflict"}},
			})
		})
		h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
		h.await("conflict dialog opened", func() bool { return p.gitHistory.conflicts.open })
		h.clickNamed("tree.txt")
		h.await("single-pane fallback ready", func() bool {
			s := p.gitHistory.conflicts.selection
			if s == nil {
				return false
			}
			d := p.docs.find(s.document)
			return d != nil && s.merge.failed && !s.merge.cleanActive() &&
				d.gitConflicts.computed && !d.gitConflicts.pending && len(d.gitConflicts.lines) == 0
		})
		if h.shows(h.shared("desktop.gitMerge.acceptAllOurs")) {
			t.Fatal("markerless conflict must not display three-pane merge toolbar")
		}
		if markHit := h.pageHit(h.shared("desktop.gitConflicts.markResolved")); markHit.Disabled {
			t.Fatal("Mark as Resolved should be enabled for clean markerless tree conflict")
		}
		h.clickNamed(h.shared("desktop.gitConflicts.markResolved"))
		h.await("tree conflict resolved and dialog closed", func() bool {
			return !view.isBusy() && state.change("tree.txt") == nil && !p.gitHistory.conflicts.open
		})
	})

	t.Run("BaseContentFailureDegradesGracefullyAndResolveFailureRetries", func(t *testing.T) {
		conflictText := "heading\n<<<<<<< .mine\nleft\n=======\nright\n>>>>>>> .r12\n"
		caps := map[string]int{
			"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "conflicts": 0,
		}
		h, root, p, view, state := setupVcsFixtureWorkspace(t, caps, func(root string) {
			if err := os.WriteFile(filepath.Join(root, "conflict.txt"), []byte(conflictText), 0o600); err != nil {
				t.Fatal(err)
			}
			writeFakeVcsJSON(t, root, "base_contents.json", map[string]any{
				"conflict.txt": map[string]any{"error": "base revision missing"},
			})
			if err := os.WriteFile(filepath.Join(root, ".fakevcs", "resolve_error.txt"), []byte("working copy locked"), 0o600); err != nil {
				t.Fatal(err)
			}
		})
		h.app.settings.DisableAutoSave = true

		h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
		h.clickNamed("conflict.txt")
		h.await("three-pane merge active even when baseContent fails", func() bool {
			s := p.gitHistory.conflicts.selection
			if s == nil {
				return false
			}
			d := p.docs.find(s.document)
			return d != nil && s.merge.cleanActive() && s.merge.fresh(d) && s.merge.versions.Base == nil
		})
		s := p.gitHistory.conflicts.selection
		d := p.docs.find(s.document)
		d.gitConflicts.debounce = -1
		h.settleChain()
		h.clickNamed(h.shared("desktop.gitMerge.acceptAllOurs"))
		h.await("ours accepted", func() bool { return s.merge.unresolvedCount() == 0 && !s.applying })
		h.settleChain()
		h.clickNamed(h.shared("ui.save"))
		h.await("saved clean result", func() bool {
			return !d.dirty() && !s.merge.cleanDirty && d.gitConflicts.computed && !d.gitConflicts.pending &&
				d.gitConflicts.version == d.view.Revision() && len(d.gitConflicts.lines) == 0
		})

		// First Mark as Resolved fails; dialog stays open, resolving/busy reset, and retry succeeds.
		h.settleChain()
		h.clickNamed(h.shared("desktop.gitConflicts.markResolved"))
		h.await("resolve failed and busy cleared", func() bool {
			return !view.isBusy() && !p.gitHistory.conflicts.resolving && view.failure != ""
		})
		if !p.gitHistory.conflicts.open {
			t.Fatal("conflict dialog closed despite resolve error")
		}

		if err := os.Remove(filepath.Join(root, ".fakevcs", "resolve_error.txt")); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		h.clickNamed(h.shared("desktop.gitConflicts.markResolved"))
		h.await("retry resolve succeeded and closed dialog", func() bool {
			return !view.isBusy() && state.change("conflict.txt") == nil && !p.gitHistory.conflicts.open
		})
	})

	t.Run("OpenDocBeforeDetectGitRefreshIsolationAndInvalidate", func(t *testing.T) {
		conflictText := "heading\n<<<<<<< .mine\nleft\n=======\nright\n>>>>>>> .r12\n"
		h := newVcsAndGitHarness(t, vcsFixtureManifest)
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, ".fakevcs"), 0o700); err != nil {
			t.Fatal(err)
		}
		conflictPath := filepath.Join(root, "conflict.txt")
		if err := os.WriteFile(conflictPath, []byte(conflictText), 0o600); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		p := h.app.project

		// Open conflict.txt before VCS root detection finishes; detectVcsRoots should trigger scan.
		h.app.openFile(p, conflictPath)
		h.await("document opened", func() bool { return p.docs.byPath(conflictPath) != nil })
		d := p.docs.byPath(conflictPath)
		d.gitConflicts.debounce = -1
		h.settle()
		h.app.reloadPluginLanguages()
		h.settleChain()
		h.await("VCS detected and document conflict scanned", func() bool {
			return p.vcs.detected && d.gitConflicts.computed && !d.gitConflicts.pending && len(d.gitConflicts.lines) == 1
		})

		// Seed VCS target state and open VCS conflict dialog; simulated Git refresh must not close it.
		window := vcsWindow{PluginID: "dev.lithe.test.provider-tests", Vcs: "fakevcs", DisplayName: "Fake VCS"}
		h.app.setPluginTools(nil, []vcsWindow{window})
		id := vcsItemID(&window)
		view := p.vcs.view(id)
		view.capabilities = map[string]int{core.VcsStatus: 0, core.VcsCapabilityConflicts: 0}
		view.rootView("").status = &core.VcsStatusReply{
			Changes: []core.VcsChange{{Path: "conflict.txt", Status: "conflicted"}},
		}
		view.rootView("").collectRows()
		target := p.vcsTargetOfRoot(id, &window, core.VcsRoot{ID: "", Vcs: "fakevcs", Path: root})
		h.app.showVcsConflicts(p, target, "", surfaceButton)
		if !p.gitHistory.conflicts.open || p.gitHistory.conflicts.isGit() {
			t.Fatal("expected VCS conflict dialog to open")
		}

		// Simulate loadGitOperation reset check when Git has no active operation.
		if p.gitHistory.conflicts.isGit() {
			p.gitHistory.conflicts.reset(p)
		}
		if !p.gitHistory.conflicts.open {
			t.Fatal("Git state refresh closed an open VCS conflict dialog")
		}

		// invalidateVcs must cleanly close and dispose the open VCS conflict dialog.
		h.app.invalidateVcs(p)
		if p.gitHistory.conflicts.open {
			t.Fatal("invalidateVcs left VCS conflict dialog open")
		}
	})
}

type gatedVcsMergeKernel struct {
	*testKernel
	mu       sync.Mutex
	gate     chan struct{}
	started  chan struct{}
	canceled chan struct{}
	finished chan struct{}
	failErr  error
}

func (k *gatedVcsMergeKernel) arm(t *testing.T) (started, canceled, finished chan struct{}, release func()) {
	t.Helper()
	k.mu.Lock()
	gate := make(chan struct{})
	started = make(chan struct{})
	canceled = make(chan struct{})
	finished = make(chan struct{})
	k.gate = gate
	k.started = started
	k.canceled = canceled
	k.finished = finished
	k.mu.Unlock()
	var once sync.Once
	release = func() {
		once.Do(func() { close(gate) })
	}
	t.Cleanup(release)
	return started, canceled, finished, release
}

func (k *gatedVcsMergeKernel) MergeLayout(ctx context.Context, request core.MergeLayoutRequest) (core.MergeLayout, error) {
	k.mu.Lock()
	gate := k.gate
	started := k.started
	canceled := k.canceled
	finished := k.finished
	failErr := k.failErr
	k.gate = nil
	k.failErr = nil
	k.mu.Unlock()
	if failErr != nil {
		return core.MergeLayout{}, failErr
	}
	if gate != nil {
		close(started)
		defer close(finished)
		select {
		case <-ctx.Done():
			close(canceled)
			// Hold until released so the test verifies late non-error delivery is also discarded.
			<-gate
		case <-gate:
		}
		return k.Client.MergeLayout(context.Background(), request)
	}
	return k.Client.MergeLayout(ctx, request)
}

func setupVcsConflictWorkspaceWithKernel(t *testing.T, kernel Kernel, extra ...func(root string)) (*harness, string, *project) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	preferences := store.At(dir)
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, "dev.lithe.test.provider-tests", "1.0.0")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(vcsFixtureManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.Open(executable)
	if err != nil {
		t.Fatal(err)
	}
	target, err := os.OpenFile(filepath.Join(installed, "provider"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		source.Close()
		t.Fatal(err)
	}
	_, copyErr := io.Copy(target, source)
	closeTargetErr := target.Close()
	closeSourceErr := source.Close()
	if copyErr != nil || closeTargetErr != nil || closeSourceErr != nil {
		t.Fatalf("copy provider: %v, close: %v, %v", copyErr, closeTargetErr, closeSourceErr)
	}
	if err := pluginstate.New(preferences).SetEnabled("dev.lithe.test.provider-tests", true); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:                  kernel,
		PluginKernel:            pluginservice.Kernel(&testKernel{Client: core.NewClient()}),
		PluginRoot:              pluginRoot,
		Store:                   preferences,
		Languages:               []string{"zh-Hans"},
		PluginInitializeTimeout: 60 * time.Second,
	})
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".fakevcs"), 0o700); err != nil {
		t.Fatal(err)
	}
	caps := map[string]int{"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "conflicts": 0}
	writeFakeVcsJSON(t, root, "capabilities.json", caps)
	for _, fn := range extra {
		fn(root)
	}
	h.open(root)
	if err := h.driver.Resize(1280, 1200); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project
	awaitStateWithin(t, h, 20*time.Second, "plugin VCS window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok
	})
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	awaitStateWithin(t, h, 60*time.Second, "provider status", func() bool {
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		state := view.roots[view.root]
		return state != nil && !state.loading && (state.status != nil || state.failure != "")
	})
	view := p.vcs.views[vcsFixtureID]
	state := view.roots[view.root]
	if state.failure != "" || view.failure != "" {
		t.Fatalf("provider status failed: %q %q", state.failure, view.failure)
	}
	h.settle()
	return h, root, p
}

func TestVcsConflictDialogFallbackNavigationLogsVcsAction(t *testing.T) {
	conflictText := "heading\n<<<<<<< .mine\nleft\n=======\nright\n>>>>>>> .r12\nbetween\n<<<<<<< .mine\na\n=======\nc\n>>>>>>> .r12\n"
	kernel := &gatedVcsMergeKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		failErr:    errors.New("simulated merge layout failure"),
	}
	h, _, p := setupVcsConflictWorkspaceWithKernel(t, kernel, func(root string) {
		if err := os.WriteFile(filepath.Join(root, "conflict.txt"), []byte(conflictText), 0o600); err != nil {
			t.Fatal(err)
		}
		writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
			{"path": "conflict.txt", "oldPath": nil, "status": "conflicted", "flags": []string{}},
		})
	})
	h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
	h.await("VCS conflict dialog opened", func() bool { return p.gitHistory.conflicts.open })
	h.clickNamed("conflict.txt")
	h.await("fallback editor with conflict markers ready", func() bool {
		s := p.gitHistory.conflicts.selection
		if s == nil || !s.merge.failed || s.merge.cleanActive() {
			return false
		}
		d := p.docs.find(s.document)
		return d != nil && d.gitConflicts.computed && !d.gitConflicts.pending && len(d.gitConflicts.lines) == 2
	})
	d := p.docs.find(p.gitHistory.conflicts.selection.document)
	d.view.GoToLine(0)
	h.settleChain()

	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	h.clickNamed(h.shared("desktop.gitConflicts.next"))
	if line, _ := d.view.Caret(); line != 1 {
		t.Fatalf("fallback dialog next conflict line = %d, want 1", line)
	}
	wantNav := [][2]string{{"vcs.conflict.navigate", string(surfaceButton)}}
	if got := recordedPerformedActions(logger); !slices.Equal(got, wantNav) {
		t.Fatalf("VCS conflict dialog fallback navigation actions = %v, want %v", got, wantNav)
	}
}

func TestVcsConflictRequestCancellationAndStaleDiscard(t *testing.T) {
	conflictA := "head\n<<<<<<< .mine\nleft-a\n=======\nright-a\n>>>>>>> .r12\n"
	conflictB := "head\n<<<<<<< .mine\nleft-b\n=======\nright-b\n>>>>>>> .r12\n"
	seedFiles := func(root string) {
		for name, text := range map[string]string{"a.txt": conflictA, "b.txt": conflictB} {
			if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
			{"path": "a.txt", "oldPath": nil, "status": "conflicted", "flags": []string{}},
			{"path": "b.txt", "oldPath": nil, "status": "conflicted", "flags": []string{}},
		})
		writeFakeVcsJSON(t, root, "base_contents.json", map[string]any{
			"a.txt": map[string]any{"content": "head\norig-a\n", "binary": false},
			"b.txt": map[string]any{"content": "head\norig-b\n", "binary": false},
		})
	}

	startGatedA := func(t *testing.T) (*harness, *project, *treeRecordingLog, *gitConflictSelection, chan struct{}, chan struct{}, func()) {
		t.Helper()
		kernel := &gatedVcsMergeKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h, _, p := setupVcsConflictWorkspaceWithKernel(t, kernel, seedFiles)
		logger := &treeRecordingLog{}
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })

		h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
		h.await("VCS conflict dialog opened", func() bool { return p.gitHistory.conflicts.open })

		started, canceled, finished, release := kernel.arm(t)
		h.sendNamed("a.txt")
		h.await("a.txt merge versions requested", func() bool {
			s := p.gitHistory.conflicts.selection
			return s != nil && s.path == "a.txt" && s.merge.requested
		})
		awaitTaskGroupSignal(t, started, "a.txt MergeLayout start")
		return h, p, logger, p.gitHistory.conflicts.selection, canceled, finished, release
	}

	t.Run("SwitchSelectionCancelsInFlightRequestAndDiscardsStaleResult", func(t *testing.T) {
		h, p, logger, s1, canceled, finished, release := startGatedA(t)

		h.sendNamed("b.txt")
		h.await("selection switched to b.txt", func() bool {
			s := p.gitHistory.conflicts.selection
			return s != nil && s.path == "b.txt"
		})
		awaitTaskGroupSignal(t, canceled, "a.txt MergeLayout cancellation")
		release()
		awaitTaskGroupSignal(t, finished, "late a.txt MergeLayout completion")

		h.await("b.txt three-pane merge active", func() bool {
			s := p.gitHistory.conflicts.selection
			if s == nil || s.path != "b.txt" {
				return false
			}
			d := p.docs.find(s.document)
			return d != nil && s.merge.cleanActive() && s.merge.fresh(d)
		})
		h.settle()

		if s1.merge.loaded || s1.merge.failed || s1.merge.ours != nil || s1.merge.theirs != nil || s1.merge.clean != nil || s1.merge.cancel != nil {
			t.Fatalf("superseded selection retained stale merge state: %+v", s1.merge)
		}
		s2 := p.gitHistory.conflicts.selection
		if s2 == nil || s2 == s1 || s2.path != "b.txt" || !s2.merge.cleanActive() {
			t.Fatalf("unexpected active selection after switch: %+v", s2)
		}
		if s2.merge.versions.Ours == nil || !strings.Contains(*s2.merge.versions.Ours, "left-b") {
			t.Fatalf("b.txt ours version corrupted by late a.txt result: %v", s2.merge.versions.Ours)
		}
		if fails := loggedEvents(logger, "app.background.operation_failed"); len(fails) != 0 {
			t.Fatalf("unexpected background failures on cancelled switch: %+v", fails)
		}
	})

	t.Run("DisposeProjectCancelsInFlightRequestAndDiscardsStaleResult", func(t *testing.T) {
		h, p, logger, s1, canceled, finished, release := startGatedA(t)

		h.app.disposeProject(p)
		awaitTaskGroupSignal(t, canceled, "disposeProject MergeLayout cancellation")
		release()
		awaitTaskGroupSignal(t, finished, "late a.txt MergeLayout completion after disposeProject")
		h.settle()

		if h.app.project != nil {
			t.Fatal("expected h.app.project to remain nil after disposeProject")
		}
		if p.gitHistory.conflicts.open || p.gitHistory.conflicts.selection != nil {
			t.Fatalf("disposeProject left conflict dialog state: open=%v selection=%+v", p.gitHistory.conflicts.open, p.gitHistory.conflicts.selection)
		}
		if s1.merge.loaded || s1.merge.failed || s1.merge.ours != nil || s1.merge.theirs != nil || s1.merge.clean != nil || s1.merge.cancel != nil {
			t.Fatalf("disposed selection retained stale merge state: %+v", s1.merge)
		}
		if fails := loggedEvents(logger, "app.background.operation_failed"); len(fails) != 0 {
			t.Fatalf("unexpected background failures on disposeProject: %+v", fails)
		}
	})
}
