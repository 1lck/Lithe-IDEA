package workbench

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/draftstore"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func TestEditorFindToggleKeepsQueryScopeAndReplacement(t *testing.T) {
	h, p, d := essentialsDocument(t, "one one one")
	d.view.SetSelection(0, 7)
	d.find.debounce = -1
	h.app.openEditorFind(false, surfaceShortcut)
	d.find.query.SetText("one")
	d.find.selection = true
	h.app.refreshEditorFind(p, d)
	h.await("scoped matches", func() bool { return !d.find.pending && len(d.find.matches) == 2 })
	h.app.invalidator.Invalidate()
	h.settleChain()
	h.clickNamed(h.shared("desktop.editorFind.showReplace"))
	h.settleChain()
	if !d.find.replace || d.find.query.Text() != "one" || d.find.scope == nil || d.find.scope.End != 7 || !d.find.selection {
		t.Fatal("expanding replacement changed query or scope")
	}
	d.find.replacement.SetText("two")
	h.clickNamed(h.shared("desktop.editorFind.replaceOne"))
	h.await("replace one in selection", func() bool { return d.view.TextSnapshot().String() == "two one one" && !d.find.pending })
	d.view.Undo()
	h.settleChain()
	h.await("matches after undo", func() bool { return !d.find.pending && len(d.find.matches) == 2 })
	h.clickNamed(h.shared("desktop.editorFind.hideReplace"))
	h.settleChain()
	if d.find.replace || d.find.replacement.Text() != "two" || d.find.query.Text() != "one" {
		t.Fatal("collapsing replacement lost the fields")
	}
	h.clickNamed(h.shared("desktop.editorFind.showReplace"))
	h.settleChain()
	h.clickNamed(h.shared("desktop.editorFind.replaceAll"))
	h.await("replace all in selection", func() bool { return d.view.TextSnapshot().String() == "two two one" && !d.find.pending })
	d.view.Undo()
	if got := d.view.TextSnapshot().String(); got != "one one one" {
		t.Fatalf("selection replacement undo: %q", got)
	}
}

func essentialsDocument(t *testing.T, text string) (*harness, *project, *document) {
	t.Helper()
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	root := t.TempDir()
	path := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, path)
	h.settleChain()
	d := p.docs.byPath(path)
	if d == nil {
		t.Fatal("document did not open")
	}
	return h, p, d
}
func TestEditorEssentialsFindReplaceNativeFlow(t *testing.T) {
	h, p, d := essentialsDocument(t, "alpha 😀 alpha\nALPHA beta")
	d.view.SetSelection(0, 0)
	d.find.debounce = -1
	if _, err := h.driver.ShortcutChord(keymap.Primary, 'f'); err != nil {
		t.Fatal(err)
	}
	if !d.find.open {
		t.Fatal("find shortcut did not open the bar")
	}
	d.find.query.SetText("alpha")
	h.app.refreshEditorFind(p, d)
	h.await("Unicode matches", func() bool { return !d.find.pending && len(d.find.matches) == 3 })
	h.app.stepEditorFind(d, 1)
	start, end := d.view.Selection()
	if start != 11 || end != 16 {
		t.Fatalf("next match %d..%d", start, end)
	}
	h.app.openEditorFind(true, surfaceButton)
	d.find.replacement.SetText("omega")
	h.settleChain()
	h.clickNamed(h.shared("desktop.editorFind.replaceAll"))
	h.await("atomic replacement", func() bool { return d.view.TextSnapshot().String() == "omega 😀 omega\nomega beta" })
	d.view.Undo()
	if got := d.view.TextSnapshot().String(); got != "alpha 😀 alpha\nALPHA beta" {
		t.Fatalf("bulk undo: %q", got)
	}
	d.find.regex = true
	d.find.query.SetText("[")
	h.app.refreshEditorFind(p, d)
	h.await("invalid pattern", func() bool { return !d.find.pending && d.find.failure == "invalid_pattern" })
	if got := d.view.TextSnapshot().String(); got != "alpha 😀 alpha\nALPHA beta" {
		t.Fatal("invalid regex changed text")
	}
	h.app.closeEditorFind(d)
	if d.find.open || d.find.timer != nil || d.find.cancel != nil {
		t.Fatal("find retained resources")
	}
}
func TestEditorEssentialsFindRejectsLateReplacement(t *testing.T) {
	h, p, d := essentialsDocument(t, "one one")
	d.find.open = true
	before := d.view.TextSnapshot()
	baseline := d.view.SavedSnapshot()
	prepared, err := editorview.PrepareEdits(before, baseline, []editorview.TextEdit{{Range: editorview.Range{Start: 0, End: 3}, Text: "two"}})
	if err != nil {
		t.Fatal(err)
	}
	d.find.generation = 5
	h.app.insertForTest(d, "!")
	h.app.applyEditorFind(p, d, before, 5, true, core.EditorFindResult{Edits: []core.EditorReplacement{{EditorByteRange: core.EditorByteRange{Start: 0, End: 3}, Text: "two"}}}, prepared, nil)
	if got := d.view.TextSnapshot().String(); got != "one one!" {
		t.Fatalf("stale replacement overwrote edits: %q", got)
	}
}
func TestEditorRecoveryIgnoresDraftPendingRemovalOnReopen(t *testing.T) {
	h, p, d := essentialsDocument(t, "saved contents")
	stale := draftstore.Entry{Root: p.root, Path: d.path, Name: d.name, BaseHash: draftstore.Hash([]byte("prior baseline")), Text: "old checkpoint"}
	if err := h.app.recovery.store.Save(stale); err != nil {
		t.Fatal(err)
	}
	// Hold the queue at each stage of a clean close while reopening the file.
	// Use a separate writer so no background task can drain it.
	writer := &recoveryWriter{store: h.app.recovery.store, running: true, pending: make(map[string]checkpoint), limit: 2}
	a := &App{recovery: writer}
	a.flushCheckpoint(p, d, false)
	check := func(stage string, wantDraft bool) {
		t.Helper()
		got := a.prepareRecoveredDocument(t.Context(), p, d.path, []byte("saved contents"), nil)
		if got.err != nil || got.found != wantDraft || got.conflict != wantDraft {
			t.Fatalf("%s: found=%v conflict=%v err=%v, want draft conflict=%v", stage, got.found, got.conflict, got.err, wantDraft)
		}
	}
	check("queued removal", false)
	if removal, ok := writer.nextCheckpoint(); !ok || !removal.remove {
		t.Fatal("clean close did not queue draft removal")
	}
	check("removal in progress", false)
	a.enqueueCheckpoint(checkpoint{entry: draftstore.Entry{Root: p.root, Path: d.path + ".other"}, remove: true})
	if _, ok := writer.nextCheckpoint(); !ok {
		t.Fatal("missing removal for the other file")
	}
	check("different file", true)
}

func TestEditorEssentialsRecoveryRestartsAndProtectsChangedDisk(t *testing.T) {
	h, p, d := essentialsDocument(t, "disk baseline")
	h.app.insertForTest(d, " + unsaved 😀")
	h.app.flushCheckpoint(p, d, false)
	h.settleChain()
	storage := draftstore.New(h.store.Dir(), core.EditorRecoveryDecision{MaxDocumentBytes: 64 << 20, MaxStorageBytes: 256 << 20, MaxDocuments: 64})
	entry, found, err := storage.Load(p.root, d.path)
	if err != nil || !found || entry.Text != "disk baseline + unsaved 😀" {
		t.Fatalf("durable checkpoint: %+v %v %v", entry, found, err)
	}
	// A fresh view and a fresh storage owner simulate loss of the process, not normal close.
	if err = os.WriteFile(d.path, []byte("external change"), 0600); err != nil {
		t.Fatal(err)
	}
	restored := h.app.prepareRecoveredDocument(context.Background(), p, d.path, []byte("external change"), nil)
	h.app.removeDocument(p, d)
	h.settleChain() // remove may enqueue; the durable restored snapshot is already captured.
	h.app.placeDocument(p, d.path, d.name, restored.disk, nil, "")
	reopened := p.docs.byPath(d.path)
	h.app.applyRecoveredDocument(p, reopened, restored)
	if !reopened.conflicted || reopened.view.TextSnapshot().String() != entry.Text {
		t.Fatal("changed disk was not presented as a recovered conflict")
	}
	h.app.saveDocumentMode(p, reopened.id, saveAuto)
	h.settleChain()
	disk, err := os.ReadFile(d.path)
	if err != nil || string(disk) != "external change" {
		t.Fatalf("recovery overwrote external data: %q %v", disk, err)
	}
	// Resolve explicitly so the harness can finish a normal close.
	h.app.keepDocumentEditor(p, reopened)
	h.app.saveDocument(p, reopened.id)
	h.settleChain()
	_, found, err = storage.Load(p.root, d.path)
	if err != nil || found {
		t.Fatalf("saved checkpoint remains: %v %v", found, err)
	}
}
func TestEditorEssentialsScratchKeepsAndDiscardsAcrossOwners(t *testing.T) {
	h, p, _ := essentialsDocument(t, "base")
	h.app.newScratch(p)
	d := p.selectedDocument(p.docs.group)
	if d == nil || !d.scratch {
		t.Fatal("scratch missing")
	}
	h.app.insertForTest(d, "draft before a destination 😀")
	path := d.path
	h.app.closeDocument(p, d.id)
	h.settleChain()
	if p.docs.byPath(path) != nil {
		t.Fatal("close did not keep draft independently of tab")
	}
	h.app.openScratchList()
	h.settleChain()
	if len(h.app.drafts.entries) != 1 {
		t.Fatalf("scratch list %+v", h.app.drafts.entries)
	}
	h.app.drafts.open = false
	h.app.openScratch(p, path)
	h.settleChain()
	d = p.docs.byPath(path)
	if d == nil || d.view.TextSnapshot().String() != "draft before a destination 😀" {
		t.Fatal("reopened scratch lost content")
	}
	destination := filepath.Join(t.TempDir(), "saved.txt")
	h.app.chooseScratchPath = func(string, string) (string, error) { return destination, nil }
	h.app.saveScratchAs(p, d)
	h.settleChain()
	if p.docs.byPath(path) != nil || p.docs.byPath(destination) == nil {
		t.Fatal("Save As did not replace scratch with destination")
	}
	h.app.newScratch(p)
	d = p.selectedDocument(p.docs.group)
	h.app.insertForTest(d, "discard me")
	disk, err := os.ReadFile(destination)
	if err != nil || string(disk) != "draft before a destination 😀" {
		t.Fatalf("Save As: %q %v", disk, err)
	}
	h.app.discardScratch(p, d)
	h.settleChain()
	entries, err := h.app.recovery.store.List("", true)
	if err != nil || len(entries) != 0 {
		t.Fatalf("discard retained draft: %+v %v", entries, err)
	}
}
func TestOpenScratchWithNilRecoveryIsNoOp(t *testing.T) {
	h, p, _ := essentialsDocument(t, "base")
	h.app.recovery = nil
	h.app.openScratch(p, "scratch:missing")
	h.settleChain()
	if p.docs.byPath("scratch:missing") != nil {
		t.Fatal("openScratch opened a document without recovery store")
	}
}
func TestEditorEssentialsRecentFilesKeepEditOrderAndCaret(t *testing.T) {
	h, p, d := essentialsDocument(t, "first\nsecond")
	h.app.insertForTest(d, "!")
	path := filepath.Join(p.root, "other.txt")
	if err := os.WriteFile(path, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	h.app.openFile(p, path)
	h.settleChain()
	h.app.openRecentFiles(false)
	h.settleChain()
	if len(h.app.recentFiles.list) != 2 || h.app.recentFiles.list[0].Name != "other.txt" {
		t.Fatalf("open MRU %+v", h.app.recentFiles.list)
	}
	h.app.openRecentFiles(true)
	h.settleChain()
	if len(h.app.recentFiles.list) != 1 || h.app.recentFiles.list[0].Name != "notes.txt" {
		t.Fatalf("edit MRU %+v", h.app.recentFiles.list)
	}
	h.app.recentFiles.query.SetText("missing")
	h.app.queryRecentFiles(p)
	h.settleChain()
	if len(h.app.recentFiles.list) != 0 {
		t.Fatal("filter retained unmatched files")
	}
	h.app.recentFiles.open = false
}

func TestEditorEssentialsRecentFilesHoverPreservesSelection(t *testing.T) {
	assertRecentRowColor := func(t *testing.T, snap app.Snapshot, bounds gfx.Rect, want, forbid gfx.Color) {
		t.Helper()
		approx := func(a, b float32) bool { return math.Abs(float64(a-b)) <= 0.5 }
		var seen []gfx.Color
		for _, prim := range snap.Primitives {
			if prim.Kind != app.RectanglePrimitive {
				continue
			}
			if approx(prim.Bounds.X, bounds.X) && approx(prim.Bounds.Y, bounds.Y) &&
				approx(prim.Bounds.Width, bounds.Width) && approx(prim.Bounds.Height, bounds.Height) {
				seen = append(seen, prim.Color)
			}
		}
		if slices.Contains(seen, forbid) {
			t.Fatalf("recent row at %v painted forbidden color %v (seen=%v, want=%v)", bounds, forbid, seen, want)
		}
		if !slices.Contains(seen, want) {
			t.Fatalf("recent row at %v missing expected color %v (seen=%v)", bounds, want, seen)
		}
	}

	for _, look := range []struct {
		name  string
		theme themeChoice
	}{
		{"dark", themeDark},
		{"light", themeLight},
	} {
		t.Run(look.name, func(t *testing.T) {
			h, p, _ := essentialsDocument(t, "first\nsecond")
			h.app.setTheme(look.theme)
			other := filepath.Join(p.root, "other.txt")
			if err := os.WriteFile(other, []byte("other"), 0600); err != nil {
				t.Fatal(err)
			}
			h.app.openFile(p, other)
			h.settleChain()
			h.app.openRecentFiles(false)
			h.settleChain()
			if len(h.app.recentFiles.list) != 2 {
				t.Fatalf("recent files count = %d, want 2", len(h.app.recentFiles.list))
			}

			// Select the first row (via the list state, as keyboard navigation in the list does).
			h.app.post(func(a *App) { a.recentFiles.listState.Select(0) })
			h.redraw()
			h.settleChain()

			var selectedHit, unselectedHit gfx.Hit
			for _, hit := range h.driver.Snapshot().Hits {
				if hit.Role != gfx.RoleOption {
					continue
				}
				if hit.Selected {
					selectedHit = hit
				} else if unselectedHit.ID.IsZero() {
					unselectedHit = hit
				}
			}
			if selectedHit.ID.IsZero() || unselectedHit.ID.IsZero() {
				t.Fatalf("missing recent file hits: selected=%+v unselected=%+v", selectedHit, unselectedHit)
			}

			// Hovering the selected row must preserve Selection rather than overwriting with Hover.
			selCenter := center(selectedHit.Bounds)
			if err := h.driver.Move(selCenter.X, selCenter.Y); err != nil {
				t.Fatal(err)
			}
			h.settle()
			snap := h.driver.Snapshot()
			if snap.Hovered != selectedHit.ID {
				t.Fatalf("hovered = %v, want selected hit %v", snap.Hovered, selectedHit.ID)
			}
			assertRecentRowColor(t, snap, selectedHit.Bounds, h.app.colors.Selection, h.app.colors.Hover)

			// Hovering the unselected row applies Hover while the selected row keeps Selection.
			unselCenter := center(unselectedHit.Bounds)
			if err := h.driver.Move(unselCenter.X, unselCenter.Y); err != nil {
				t.Fatal(err)
			}
			h.settle()
			snap = h.driver.Snapshot()
			if snap.Hovered != unselectedHit.ID {
				t.Fatalf("hovered = %v, want unselected hit %v", snap.Hovered, unselectedHit.ID)
			}
			assertRecentRowColor(t, snap, unselectedHit.Bounds, h.app.colors.Hover, h.app.colors.Selection)
			assertRecentRowColor(t, snap, selectedHit.Bounds, h.app.colors.Selection, h.app.colors.Hover)

			h.app.recentFiles.open = false
		})
	}
}

func TestEditorEssentialsAutomaticRecoveryRequiresExplicitDecision(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	root := t.TempDir()
	path := filepath.Join(root, "recovered.txt")
	if err := os.WriteFile(path, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := h.app.recovery.store.Save(draftstore.Entry{Root: root, Path: path, Name: "recovered.txt", BaseHash: draftstore.Hash([]byte("before crash")), Text: "unsaved 😀"}); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	h.settleChain()
	p := h.app.project
	d := p.docs.byPath(path)
	if d == nil || !d.dirty() || !d.conflicted || !d.recoveredConflict {
		t.Fatal("startup did not restore a pending conflict")
	}
	h.await("initial native disk observation", func() bool { return !d.checkPending && !d.checking })
	if !d.conflicted {
		t.Fatal("watcher acknowledged recovery without user choice")
	}
	h.app.saveDocument(p, d.id)
	h.settleChain()
	disk, err := os.ReadFile(path)
	if err != nil || string(disk) != "external" {
		t.Fatalf("manual save bypassed conflict: %q %v", disk, err)
	}
	h.app.keepDocumentEditor(p, d)
	h.app.saveDocument(p, d.id)
	h.settleChain()
	disk, err = os.ReadFile(path)
	if err != nil || string(disk) != "unsaved 😀" || d.conflicted {
		t.Fatalf("explicit keep/save: %q %v", disk, err)
	}
}

func TestEditorEssentialsSelectionScopeFollowsBulkReplacement(t *testing.T) {
	h, p, d := essentialsDocument(t, "one one one")
	d.view.SetSelection(0, 7)
	d.find.debounce = -1
	h.app.openEditorFind(true, surfaceButton)
	d.find.selection = true
	d.find.query.SetText("one")
	d.find.replacement.SetText("a")
	h.app.refreshEditorFind(p, d)
	h.await("scoped matches", func() bool { return !d.find.pending && len(d.find.matches) == 2 })
	h.app.invalidator.Invalidate()
	h.settleChain()
	h.clickNamed(h.shared("desktop.editorFind.replaceAll"))
	h.await("scoped replacement", func() bool { return d.view.TextSnapshot().String() == "a a one" && !d.find.pending })
	if d.find.scope == nil || d.find.scope.Start != 0 || d.find.scope.End != 3 || d.find.failure != "" {
		t.Fatalf("scope after replacement: %+v failure=%s", d.find.scope, d.find.failure)
	}
}

func TestEditorEssentialsClosingProjectDropsDialogsAndStartsNewEditVisit(t *testing.T) {
	h, p, d := essentialsDocument(t, "first")
	h.app.insertForTest(d, "!")
	h.app.openRecentFiles(false)
	h.app.openScratchList()
	h.settleChain()
	h.app.closeProject()
	h.await("project closed", func() bool { return h.app.project == nil })
	if h.app.recentFiles.open || h.app.drafts.open || h.app.recentFiles.lastEdited != 0 {
		t.Fatal("closed project retained its dialogs or editing visit")
	}
	root := t.TempDir()
	path := filepath.Join(root, "second.txt")
	if err := os.WriteFile(path, []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p = h.app.project
	h.app.openFile(p, path)
	h.settleChain()
	d = p.docs.byPath(path)
	h.app.insertForTest(d, "!")
	h.app.saveDocument(p, d.id)
	h.settleChain()
	h.app.openRecentFiles(true)
	h.settleChain()
	if len(h.app.recentFiles.list) != 1 || h.app.recentFiles.list[0].Name != "second.txt" {
		t.Fatalf("new project edit visit: %+v", h.app.recentFiles.list)
	}
	h.app.recentFiles.open = false
}

func TestEditorEssentialsDiscardFromListWaitsForStorageAndClosesOpenScratch(t *testing.T) {
	h, p, _ := essentialsDocument(t, "base")
	h.app.newScratch(p)
	d := p.selectedDocument(p.docs.group)
	path := d.path
	h.app.insertForTest(d, "private draft")
	h.app.flushCheckpoint(p, d, false)
	h.settleChain()
	h.app.openScratchList()
	h.settleChain()
	h.clickNamed(h.shared("desktop.drafts.discard"))
	h.await("discard committed and list refreshed", func() bool { return !h.app.drafts.loading && len(h.app.drafts.entries) == 0 })
	if p.docs.byPath(path) != nil {
		t.Fatal("discard left the editable scratch open")
	}
	entries, err := h.app.recovery.store.List("", true)
	if err != nil || len(entries) != 0 {
		t.Fatalf("discard checkpoint remains: %+v %v", entries, err)
	}
	h.app.drafts.open = false
}

func TestEditorEssentialsOutsideProjectFileDoesNotFailRecentFiles(t *testing.T) {
	h, p, _ := essentialsDocument(t, "inside")
	outsideDir := t.TempDir()
	outsidePath := filepath.Join(outsideDir, "SpringApplication.java")
	if err := os.WriteFile(outsidePath, []byte("public class SpringApplication {}\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	h.app.openFile(p, outsidePath)
	h.settleChain()
	if p.docs.byPath(outsidePath) == nil {
		t.Fatal("outside dependency file did not open")
	}
	if strings.Contains(h.app.notice, i18n.Shared(h.app.language(), "desktop.recentFiles.failed")) {
		t.Fatalf("outside file triggered recent files failure notice: %q", h.app.notice)
	}
	h.app.openRecentFiles(false)
	h.settleChain()
	for _, entry := range h.app.recentFiles.list {
		if entry.Name == "SpringApplication.java" || strings.Contains(entry.Path, "..") {
			t.Fatalf("outside file leaked into recent files: %+v", h.app.recentFiles.list)
		}
	}
	if len(h.app.recentFiles.list) != 1 || h.app.recentFiles.list[0].Name != "notes.txt" {
		t.Fatalf("unexpected recent files list: %+v", h.app.recentFiles.list)
	}
	h.app.recentFiles.open = false
}

func TestEditorFindReopenUpdatesQueryFromSelection(t *testing.T) {
	longLine := strings.Repeat("x", searchSelectionMaxBytes+16)
	h, p, d := essentialsDocument(t, "alpha beta gamma alpha\nline two\n"+longLine)
	d.find.debounce = -1
	d.view.SetSelection(0, len("alpha"))
	if _, err := h.driver.ShortcutChord(keymap.Primary, 'f'); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("initial find matches", func() bool { return !d.find.pending && len(d.find.matches) == 2 })
	if !d.find.open || d.find.query.Text() != "alpha" {
		t.Fatalf("initial find open=%v query=%q", d.find.open, d.find.query.Text())
	}

	// Reopening Find with a new single-line selection while the bar is already open must
	// update the query, scope, matches, and focus/select the query field.
	betaStart := len("alpha ")
	betaEnd := betaStart + len("beta")
	d.view.SetSelection(betaStart, betaEnd)
	if _, err := h.driver.ShortcutChord(keymap.Primary, 'f'); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("updated find matches", func() bool { return !d.find.pending && d.find.query.Text() == "beta" && len(d.find.matches) == 1 })
	if d.find.scope == nil || d.find.scope.Start != betaStart || d.find.scope.End != betaEnd {
		t.Fatalf("updated scope = %+v, want %d..%d", d.find.scope, betaStart, betaEnd)
	}
	if got := h.focusedName(); got != h.shared("desktop.editorFind.find") {
		t.Fatalf("focused control = %q, want %q", got, h.shared("desktop.editorFind.find"))
	}
	// Query text must be selected so typing replaces it immediately.
	if err := h.driver.Type("gamma"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("typed replacement query matches", func() bool { return !d.find.pending && d.find.query.Text() == "gamma" && len(d.find.matches) == 1 })

	// Multi-line selection updates scope for "In Selection", keeps the previous query, and selects it.
	multiEnd := len("alpha beta gamma alpha\nline two")
	d.view.SetSelection(0, multiEnd)
	if _, err := h.driver.ShortcutChord(keymap.Primary, 'f'); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if d.find.query.Text() != "gamma" {
		t.Fatalf("multi-line selection changed query to %q, want %q", d.find.query.Text(), "gamma")
	}
	if d.find.scope == nil || d.find.scope.Start != 0 || d.find.scope.End != multiEnd {
		t.Fatalf("multi-line scope = %+v, want 0..%d", d.find.scope, multiEnd)
	}

	// Over-limit selection updates scope without replacing the query.
	longStart := len("alpha beta gamma alpha\nline two\n")
	longEnd := longStart + len(longLine)
	d.view.SetSelection(longStart, longEnd)
	if _, err := h.driver.ShortcutChord(keymap.Primary, 'f'); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if d.find.query.Text() != "gamma" {
		t.Fatalf("over-limit selection changed query to %q, want %q", d.find.query.Text(), "gamma")
	}
	if d.find.scope == nil || d.find.scope.Start != longStart || d.find.scope.End != longEnd {
		t.Fatalf("over-limit scope = %+v, want %d..%d", d.find.scope, longStart, longEnd)
	}

	// Switching to Replace when the editor selection is just the current find match must keep
	// a non-literal query (e.g., regex) and any active selection scope intact.
	d.find.regex = true
	d.find.selection = true
	scope := core.EditorByteRange{Start: 0, End: len("alpha beta")}
	d.find.scope = &scope
	d.find.query.SetText("a.*a")
	h.app.refreshEditorFind(p, d)
	h.await("regex match selected", func() bool { return !d.find.pending && len(d.find.matches) == 1 })
	h.app.openEditorFind(true, surfaceShortcut)
	h.settleChain()
	if got := d.find.query.Text(); got != "a.*a" {
		t.Fatalf("reopening replace on current match overwrote regex query: %q", got)
	}
	if d.find.scope == nil || *d.find.scope != scope {
		t.Fatalf("reopening replace on current match overwrote scope: %+v, want %+v", d.find.scope, scope)
	}

	// Editing the document at the same byte span before refreshEditorFind runs invalidates
	// the cached match revision, so reopening Find must pick up the new text at that span.
	d.find.selection = false
	d.find.regex = false
	d.find.query.SetText("alpha")
	h.app.refreshEditorFind(p, d)
	h.await("alpha match selected", func() bool { return !d.find.pending && len(d.find.matches) == 2 })
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: len("alpha")}, Text: "omega"}}); err != nil {
		t.Fatal(err)
	}
	d.view.SetSelection(0, len("omega"))
	h.app.openEditorFind(false, surfaceShortcut)
	h.settleChain()
	if got := d.find.query.Text(); got != "omega" {
		t.Fatalf("same-span edit before refresh kept stale query %q, want %q", got, "omega")
	}

	// Same-frame close + reopen must clear pending refocus so focus stays on the query field.
	h.app.closeEditorFind(d)
	h.app.openEditorFind(false, surfaceShortcut)
	h.settleChain()
	if !d.find.open || d.find.refocus {
		t.Fatalf("same-frame close+reopen state open=%v refocus=%v", d.find.open, d.find.refocus)
	}
	if got := h.focusedName(); got != h.shared("desktop.editorFind.find") {
		t.Fatalf("focus after same-frame close+reopen = %q, want %q", got, h.shared("desktop.editorFind.find"))
	}
	_ = p
}

// Issue #2793: with a query in the open find bar, typing or pasting in the editor used to
// re-run the search and select the next match, so the caret jumped away and the next
// keystroke overwrote that match. Editing the document refreshes highlights and the count
// only; moving to a match stays with the query, its options and explicit navigation.
func TestEditorFindDocumentEditsKeepEditorSelection(t *testing.T) {
	h, _, d := essentialsDocument(t, "alpha beta alpha gamma alpha")
	d.find.debounce = -1
	d.view.SetSelection(0, 0)
	if _, err := h.driver.ShortcutChord(keymap.Primary, 'f'); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if err := h.driver.Type("alpha"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("query matches", func() bool { return !d.find.pending && len(d.find.matches) == 3 })
	// A query change still moves to the match at the caret.
	if start, end := d.view.Selection(); start != 0 || end != len("alpha") {
		t.Fatalf("query selection = %d..%d, want 0..%d", start, end, len("alpha"))
	}

	h.click(center(h.hit(d.hit)))
	h.settleChain()
	if got := h.driver.Snapshot().Focused; got != d.hit {
		t.Fatalf("focused control = %v, want editor %v", got, d.hit)
	}
	caret := len("alpha beta ")
	d.view.SetSelection(caret, caret)

	if err := h.driver.Type("x"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	caret += len("x")
	h.await("matches after typing", func() bool { return !d.find.pending && d.find.key.version == d.view.Revision() })
	if got := d.view.TextSnapshot().String(); got != "alpha beta xalpha gamma alpha" {
		t.Fatalf("text after typing = %q", got)
	}
	if start, end := d.view.Selection(); start != caret || end != caret {
		t.Fatalf("typing moved the editor selection to %d..%d, want caret %d", start, end, caret)
	}
	if len(d.find.matches) != 3 {
		t.Fatalf("matches after typing = %d, want 3", len(d.find.matches))
	}

	h.driver.SetClipboard("yz")
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'v'); err != nil || !handled {
		t.Fatalf("paste: handled=%v err=%v", handled, err)
	}
	h.settleChain()
	caret += len("yz")
	h.await("matches after paste", func() bool { return !d.find.pending && d.find.key.version == d.view.Revision() })
	if got := d.view.TextSnapshot().String(); got != "alpha beta xyzalpha gamma alpha" {
		t.Fatalf("text after paste = %q", got)
	}
	if start, end := d.view.Selection(); start != caret || end != caret {
		t.Fatalf("paste moved the editor selection to %d..%d, want caret %d", start, end, caret)
	}

	// Explicit navigation from the edited position lands on the first match after the caret,
	// not one past it, and Previous lands on the match before the caret.
	h.app.stepEditorFind(d, 1)
	if start, end := d.view.Selection(); start != caret || end != caret+len("alpha") {
		t.Fatalf("next after edit = %d..%d, want %d..%d", start, end, caret, caret+len("alpha"))
	}
	h.app.stepEditorFind(d, -1)
	if start, end := d.view.Selection(); start != 0 || end != len("alpha") {
		t.Fatalf("previous after next = %d..%d, want 0..%d", start, end, len("alpha"))
	}
	d.view.SetSelection(caret, caret)
	if err := h.driver.Type("q"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("matches after second typing", func() bool { return !d.find.pending && d.find.key.version == d.view.Revision() })
	h.app.stepEditorFind(d, -1)
	if start, end := d.view.Selection(); start != 0 || end != len("alpha") {
		t.Fatalf("previous after edit = %d..%d, want 0..%d", start, end, len("alpha"))
	}
}

func TestEditorFindReplaceCurrentChangesTheSelectedMatchAfterAnEdit(t *testing.T) {
	h, _, d := essentialsDocument(t, "alpha beta alpha")
	d.find.debounce = -1
	d.view.SetSelection(0, 0)
	h.app.openEditorFind(true, surfaceShortcut)
	d.find.query.SetText("alpha")
	d.find.replacement.SetText("omega")
	h.settleChain()
	h.await("query matches", func() bool { return !d.find.pending && len(d.find.matches) == 2 })
	if start, end := d.view.Selection(); start != 0 || end != len("alpha") {
		t.Fatalf("query selection = %d..%d, want 0..%d", start, end, len("alpha"))
	}
	refreshed := func(what string) {
		t.Helper()
		h.settleChain()
		h.await(what, func() bool { return !d.find.pending && d.find.key.version == d.view.Revision() })
	}

	// Undo restores the selected first match; Replace current changes it, not the next one.
	h.click(center(h.hit(d.hit)))
	h.settleChain()
	d.view.SetSelection(0, len("alpha"))
	if err := h.driver.Type("o"); err != nil {
		t.Fatal(err)
	}
	refreshed("matches after typing over the match")
	d.view.Undo()
	refreshed("matches after undo")
	if start, end := d.view.Selection(); d.view.TextSnapshot().String() != "alpha beta alpha" || start != 0 || end != len("alpha") {
		t.Fatalf("undo left %q selected %d..%d", d.view.TextSnapshot().String(), start, end)
	}
	h.clickNamed(h.shared("desktop.editorFind.replaceOne"))
	h.await("replace the restored match", func() bool { return !d.find.pending && d.view.TextSnapshot().String() == "omega beta alpha" })
	h.await("matches after replacing", func() bool { return !d.find.pending && len(d.find.matches) == 1 })

	// With only a caret after an edit, Replace current first shows its match, then replaces it.
	h.click(center(h.hit(d.hit)))
	h.settleChain()
	d.view.SetSelection(len("omega "), len("omega "))
	if err := h.driver.Type("x"); err != nil {
		t.Fatal(err)
	}
	refreshed("matches after typing")
	h.clickNamed(h.shared("desktop.editorFind.replaceOne"))
	h.settleChain()
	if got := d.view.TextSnapshot().String(); got != "omega xbeta alpha" {
		t.Fatalf("the first Replace current after an edit changed the text to %q", got)
	}
	if start, end := d.view.Selection(); start != len("omega xbeta ") || end != len("omega xbeta alpha") {
		t.Fatalf("the first Replace current after an edit selected %d..%d", start, end)
	}
	h.clickNamed(h.shared("desktop.editorFind.replaceOne"))
	h.await("replace the shown match", func() bool { return !d.find.pending && d.view.TextSnapshot().String() == "omega xbeta omega" })
}

func TestEditorFindTypingOntoAZeroWidthMatchLeavesItUnvisited(t *testing.T) {
	h, _, d := essentialsDocument(t, "one two")
	d.find.debounce = -1
	d.view.SetSelection(0, 0)
	h.app.openEditorFind(true, surfaceShortcut)
	d.find.regex = true
	d.find.query.SetText(`\b`)
	d.find.replacement.SetText("|")
	h.settleChain()
	h.await("word boundaries", func() bool { return !d.find.pending && len(d.find.matches) == 4 })
	h.click(center(h.hit(d.hit)))
	h.settleChain()
	d.view.SetSelection(len("one"), len("one"))
	if err := h.driver.Type("x"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("boundaries after typing", func() bool { return !d.find.pending && d.find.key.version == d.view.Revision() })
	// The caret now sits on the boundary after "onex": the first Replace current shows that
	// match without inserting, and Next from there stays on it instead of skipping it.
	caret := len("onex")
	h.clickNamed(h.shared("desktop.editorFind.replaceOne"))
	h.settleChain()
	if got := d.view.TextSnapshot().String(); got != "onex two" {
		t.Fatalf("the first Replace current after typing changed the text to %q", got)
	}
	h.click(center(h.hit(d.hit)))
	h.settleChain()
	d.view.SetSelection(caret, caret)
	if err := h.driver.Type("y"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("boundaries after typing again", func() bool { return !d.find.pending && d.find.key.version == d.view.Revision() })
	caret += len("y")
	h.app.stepEditorFind(d, 1)
	if start, end := d.view.Selection(); start != caret || end != caret {
		t.Fatalf("next after typing onto a boundary = %d..%d, want %d..%d", start, end, caret, caret)
	}
}

func TestEditorFindEscapeClosesFromEditorAndReplacement(t *testing.T) {
	t.Run("replacement field", func(t *testing.T) {
		h, _, d := essentialsDocument(t, "alpha beta\nalpha")
		d.find.debounce = -1
		h.app.openEditorFind(true, surfaceShortcut)
		h.settleChain()
		h.click(center(h.hitLabeled(h.shared("desktop.editorFind.replace"))))
		h.settleChain()
		if got := h.focusedName(); got != h.shared("desktop.editorFind.replace") {
			t.Fatalf("focused control = %q, want %q", got, h.shared("desktop.editorFind.replace"))
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if d.find.open {
			t.Fatal("Escape in replacement field did not close find bar")
		}
		if got := h.driver.Snapshot().Focused; got != d.hit {
			t.Fatalf("focus after closing from replacement = %v, want editor %v", got, d.hit)
		}
	})

	t.Run("find bar option checkbox", func(t *testing.T) {
		h, _, d := essentialsDocument(t, "alpha beta\nalpha")
		d.find.debounce = -1
		if _, err := h.driver.ShortcutChord(keymap.Primary, 'f'); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		h.click(center(h.hitLabeled(h.shared("desktop.editorFind.case"))))
		h.settleChain()
		if got := h.focusedName(); got != h.shared("desktop.editorFind.case") {
			t.Fatalf("focused control = %q, want %q", got, h.shared("desktop.editorFind.case"))
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if d.find.open {
			t.Fatal("Escape on find option checkbox did not close find bar")
		}
		if got := h.driver.Snapshot().Focused; got != d.hit {
			t.Fatalf("focus after closing from checkbox = %v, want editor %v", got, d.hit)
		}
	})

	t.Run("multi-tab same group closes only active tab find bar", func(t *testing.T) {
		h, p, d1 := essentialsDocument(t, "alpha one")
		d1.find.debounce = -1
		if _, err := h.driver.ShortcutChord(keymap.Primary, 'f'); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if !d1.find.open {
			t.Fatal("d1 find bar did not open")
		}

		secondPath := filepath.Join(p.root, "second.txt")
		if err := os.WriteFile(secondPath, []byte("beta two"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.app.openFile(p, secondPath)
		h.settleChain()
		d2 := p.docs.byPath(secondPath)
		if d2 == nil || p.selectedDocument(p.docs.group) != d2 {
			t.Fatal("second tab did not become selected")
		}
		d2.find.debounce = -1
		if _, err := h.driver.ShortcutChord(keymap.Primary, 'f'); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if !d2.find.open {
			t.Fatal("d2 find bar did not open")
		}

		h.click(center(h.hitLabeled(h.shared("desktop.editorFind.case"))))
		h.settleChain()
		if got := h.focusedName(); got != h.shared("desktop.editorFind.case") {
			t.Fatalf("focused control = %q, want %q", got, h.shared("desktop.editorFind.case"))
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if d2.find.open {
			t.Fatal("Escape did not close active tab d2 find bar")
		}
		if !d1.find.open {
			t.Fatal("Escape closed inactive tab d1 find bar instead of active tab d2")
		}
		if got := h.driver.Snapshot().Focused; got != d2.hit {
			t.Fatalf("focus after closing d2 find bar = %v, want d2 editor %v", got, d2.hit)
		}
	})

	t.Run("editor body", func(t *testing.T) {
		h, _, d := essentialsDocument(t, "alpha beta\nalpha")
		d.find.debounce = -1
		if _, err := h.driver.ShortcutChord(keymap.Primary, 'f'); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		h.click(center(h.hit(d.hit)))
		h.settleChain()
		if got := h.driver.Snapshot().Focused; got != d.hit {
			t.Fatalf("focused control = %v, want editor %v", got, d.hit)
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if d.find.open {
			t.Fatal("Escape in editor body did not close find bar")
		}
		if got := h.driver.Snapshot().Focused; got != d.hit {
			t.Fatalf("focus after closing from editor = %v, want editor %v", got, d.hit)
		}
	})

	t.Run("multicaret clears extra carets before closing find", func(t *testing.T) {
		h, _, d := essentialsDocument(t, "alpha\nalpha\nalpha")
		d.find.debounce = -1
		if _, err := h.driver.ShortcutChord(keymap.Primary, 'f'); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		h.click(center(h.hit(d.hit)))
		h.settleChain()
		d.view.SetSelection(0, 0)
		d.view.CloneCaretBelow()
		if !d.view.HasExtraCarets() {
			t.Fatal("expected extra carets")
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if d.view.HasExtraCarets() {
			t.Fatal("first Escape did not clear extra carets")
		}
		if !d.find.open {
			t.Fatal("first Escape closed find bar while clearing extra carets")
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if d.find.open {
			t.Fatal("second Escape did not close find bar")
		}
		if got := h.driver.Snapshot().Focused; got != d.hit {
			t.Fatalf("focus after closing = %v, want editor %v", got, d.hit)
		}
	})

	t.Run("vim modes exit before closing find", func(t *testing.T) {
		h, _, d := essentialsDocument(t, "alpha\nbeta\n")
		h.app.setVimMode(true)
		d.find.debounce = -1
		h.settleChain()
		// Ctrl+F is Vim's page down in Normal mode, so on Linux and Windows the Primary+F
		// chord never reaches find; this case is about Escape, so it opens find directly.
		h.app.openEditorFind(false, surfaceShortcut)
		h.settleChain()
		if !d.find.open {
			t.Fatal("find did not open")
		}
		h.click(center(h.hit(d.hit)))
		h.settleChain()
		words := h.app.editorMessages()

		// Insert mode -> Normal mode, find stays open.
		if err := h.driver.Type("i"); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if got := d.view.VimStatus(); got != words.VimInsert {
			t.Fatalf("vim status = %q, want %q", got, words.VimInsert)
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if got := d.view.VimStatus(); got != words.VimNormal {
			t.Fatalf("vim status after Escape = %q, want %q", got, words.VimNormal)
		}
		if !d.find.open {
			t.Fatal("Escape exiting Vim Insert closed find bar prematurely")
		}

		// Visual mode -> Normal mode, find stays open.
		if err := h.driver.Type("v"); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if got := d.view.VimStatus(); got != words.VimVisual {
			t.Fatalf("vim status = %q, want %q", got, words.VimVisual)
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if got := d.view.VimStatus(); got != words.VimNormal {
			t.Fatalf("vim status after Visual Escape = %q, want %q", got, words.VimNormal)
		}
		if !d.find.open {
			t.Fatal("Escape exiting Vim Visual closed find bar prematurely")
		}

		// Search prompt -> Normal mode, find stays open.
		if err := h.driver.Type("/"); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if got := d.view.VimStatus(); got != "/" {
			t.Fatalf("vim status = %q, want /", got)
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if got := d.view.VimStatus(); got != words.VimNormal {
			t.Fatalf("vim status after Search Escape = %q, want %q", got, words.VimNormal)
		}
		if !d.find.open {
			t.Fatal("Escape exiting Vim Search closed find bar prematurely")
		}

		// Idle Normal mode -> Escape closes find bar and keeps focus on editor.
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		if d.find.open {
			t.Fatal("Escape in idle Vim Normal mode did not close find bar")
		}
		if got := h.driver.Snapshot().Focused; got != d.hit {
			t.Fatalf("focus after closing in Vim Normal = %v, want editor %v", got, d.hit)
		}
	})
}
