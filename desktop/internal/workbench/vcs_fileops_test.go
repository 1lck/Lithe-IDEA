package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

func readVcsFileOpRequest(t *testing.T, root string) (kind string, paths []string, from, to, rootPath string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".fakevcs", "fileOperation.json"))
	if err != nil {
		t.Fatalf("read fileOperation.json: %v", err)
	}
	var req struct {
		Kind  string   `json:"kind"`
		Paths []string `json:"paths"`
		From  string   `json:"from"`
		To    string   `json:"to"`
		Root  struct {
			Path string `json:"path"`
		} `json:"root"`
	}
	if err := json.Unmarshal(data, &req); err != nil {
		t.Fatalf("decode fileOperation.json: %v", err)
	}
	return req.Kind, req.Paths, req.From, req.To, req.Root.Path
}

func setupFileOpsTreeWorkspace(t *testing.T, caps map[string]int, extra ...func(root string)) (*harness, string, *project) {
	t.Helper()
	h := providerTestsHarnessWith(t, vcsFixtureManifest)
	sandbox, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks(TempDir): %v", err)
	}
	root := filepath.Join(sandbox, "ws")
	if err := os.MkdirAll(filepath.Join(root, ".fakevcs"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeTreeFiles(t, root, "src/main.txt", "src/extra.txt", "notes.txt", "target/keep.txt")
	writeFakeVcsJSON(t, root, "capabilities.json", caps)
	writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
		{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
		{"path": "notes.txt", "oldPath": nil, "status": "unversioned", "flags": []string{}},
	})
	for _, fn := range extra {
		fn(root)
	}
	p := h.openTree(t, root)
	if err := h.driver.Resize(1280, 1200); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	h.awaitWithin(20*time.Second, "plugin VCS window and detection", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok && p.vcs.detected && !p.vcs.detecting
	})
	return h, root, p
}

func TestVcsFileOpsProjectTreeRenameAndDragMoveRouteThroughProvider(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "fileOperations": 0,
	}
	h, root, p := setupFileOpsTreeWorkspace(t, caps)
	_ = fakeTreeClipboardRevision(t)

	mainFull := filepath.Join(root, "src", "main.txt")
	h.app.openFile(p, mainFull)
	h.settleChain()
	doc := p.docs.byPath(mainFull)
	if doc == nil {
		t.Fatal("missing opened document for src/main.txt")
	}

	// 1. Rename tracked file in project tree (without pre-opening the VCS window).
	h.app.commitTreeMove(p, "src/main.txt", "src/renamed.txt")
	renamedFull := filepath.Join(root, "src", "renamed.txt")
	h.awaitWithin(60*time.Second, "provider move on rename", func() bool {
		if _, err := os.Stat(filepath.Join(root, ".fakevcs", "fileOperation.json")); err != nil {
			return false
		}
		_, err := os.Stat(renamedFull)
		return err == nil && p.tree.pendingWrites == 0
	})
	kind, _, from, to, _ := readVcsFileOpRequest(t, root)
	if kind != "move" || from != "src/main.txt" || to != "src/renamed.txt" {
		t.Fatalf("rename fileOperation = (%q, %q -> %q), want (move, src/main.txt -> src/renamed.txt)", kind, from, to)
	}
	if _, err := os.Stat(mainFull); !os.IsNotExist(err) {
		t.Fatalf("old path still exists after move: %v", err)
	}
	if doc.path != renamedFull {
		t.Fatalf("open document path = %q, want %q", doc.path, renamedFull)
	}

	// 2. Drag-style move across folders inside the same working copy.
	_ = os.Remove(filepath.Join(root, ".fakevcs", "fileOperation.json"))
	h.app.moveTreeItem(p, "src/renamed.txt", "target")
	movedFull := filepath.Join(root, "target", "renamed.txt")
	h.awaitWithin(30*time.Second, "provider move on folder drop", func() bool {
		_, err := os.Stat(movedFull)
		return err == nil && p.tree.pendingWrites == 0
	})
	kind, _, from, to, _ = readVcsFileOpRequest(t, root)
	if kind != "move" || from != "src/renamed.txt" || to != "target/renamed.txt" {
		t.Fatalf("move fileOperation = (%q, %q -> %q), want (move, src/renamed.txt -> target/renamed.txt)", kind, from, to)
	}
	if doc.path != movedFull {
		t.Fatalf("open document path after folder move = %q, want %q", doc.path, movedFull)
	}

	// 3. Cut + paste move on tracked file routes through fileOperation(move) and avoids collision.
	_ = os.Remove(filepath.Join(root, ".fakevcs", "fileOperation.json"))
	writeTreeFiles(t, root, "src/renamed.txt")
	h.app.treeClipboardWrite(p, []string{"target/renamed.txt"}, true, surfaceContextMenu)
	srcNode := p.tree.find("src")
	if srcNode == nil {
		t.Fatal("missing src tree node")
	}
	h.app.treePaste(p, srcNode)
	collisionFreeFull := filepath.Join(root, "src", "renamed copy.txt")
	h.awaitWithin(30*time.Second, "cut-paste move routed through provider without overwrite", func() bool {
		_, err := os.Stat(collisionFreeFull)
		return err == nil && p.tree.pendingWrites == 0
	})
	kind, _, from, to, _ = readVcsFileOpRequest(t, root)
	if kind != "move" || from != "target/renamed.txt" || to != "src/renamed copy.txt" {
		t.Fatalf("cut-paste fileOperation = (%q, %q -> %q), want (move, target/renamed.txt -> src/renamed copy.txt)", kind, from, to)
	}
}

func TestVcsFileOpsMoveFallbacksAndFailureNoDiskFallback(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "fileOperations": 0,
	}
	h, root, p := setupFileOpsTreeWorkspace(t, caps, func(root string) {
		if err := os.MkdirAll(filepath.Join(root, "nested_git", ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
		writeTreeFiles(t, root, "nested_git/sub.txt", "nested_git/sub/deep.txt", "src/cut_root.txt")
	})
	_ = fakeTreeClipboardRevision(t)

	// Ensure VCS status is loaded so notes.txt is known unversioned.
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.awaitWithin(60*time.Second, "provider status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		st := view.roots[view.root]
		return st != nil && !st.loading && st.status != nil
	})

	// 1. Unversioned file move uses disk rename, NOT fileOperation.
	h.app.moveTreeItem(p, "notes.txt", "target")
	h.await("unversioned file moved on disk", func() bool {
		_, err := os.Stat(filepath.Join(root, "target", "notes.txt"))
		return err == nil && p.tree.pendingWrites == 0
	})
	if _, err := os.Stat(filepath.Join(root, ".fakevcs", "fileOperation.json")); !os.IsNotExist(err) {
		t.Fatalf("unversioned move should not send fileOperation, err=%v", err)
	}

	// 2. Cross-root move (into nested .git root) falls back to disk move without fileOperation.
	h.app.moveTreeItem(p, "src/extra.txt", "nested_git")
	h.await("cross-root move finishes on disk", func() bool {
		_, err := os.Stat(filepath.Join(root, "nested_git", "extra.txt"))
		return err == nil && p.tree.pendingWrites == 0
	})
	if _, err := os.Stat(filepath.Join(root, ".fakevcs", "fileOperation.json")); !os.IsNotExist(err) {
		t.Fatalf("cross-root move should not send fileOperation, err=%v", err)
	}

	// 2b. Cut-paste inside a workspace with nested .git must still allow pasting into workspace root ""
	// (via outer provider) and within the same nested root directory "nested_git" (via disk).
	h.app.treeClipboardWrite(p, []string{"src/cut_root.txt"}, true, surfaceContextMenu)
	h.app.treePaste(p, p.tree.root)
	h.awaitWithin(30*time.Second, "cut-paste to workspace root succeeds despite nested root", func() bool {
		_, err := os.Stat(filepath.Join(root, "cut_root.txt"))
		return err == nil && p.tree.pendingWrites == 0
	})
	kind, _, from, to, _ := readVcsFileOpRequest(t, root)
	if kind != "move" || from != "src/cut_root.txt" || to != "cut_root.txt" {
		t.Fatalf("paste to workspace root fileOperation = (%q, %q -> %q), want (move, src/cut_root.txt -> cut_root.txt)", kind, from, to)
	}
	_ = os.Remove(filepath.Join(root, ".fakevcs", "fileOperation.json"))
	h.app.treeClipboardWrite(p, []string{"nested_git/sub/deep.txt"}, true, surfaceContextMenu)
	nestedNode := p.tree.find("nested_git")
	if nestedNode == nil {
		t.Fatal("missing nested_git tree node")
	}
	h.app.treePaste(p, nestedNode)
	h.await("cut-paste within nested root directory succeeds on disk", func() bool {
		_, err := os.Stat(filepath.Join(root, "nested_git", "deep.txt"))
		return err == nil && p.tree.pendingWrites == 0
	})
	if _, err := os.Stat(filepath.Join(root, ".fakevcs", "fileOperation.json")); !os.IsNotExist(err) {
		t.Fatalf("nested git cut-paste must not invoke outer fileOperation, err=%v", err)
	}

	// 3. Provider failure on tracked move MUST NOT fall back to disk rename.
	mainFull := filepath.Join(root, "src", "main.txt")
	h.app.openFile(p, mainFull)
	h.settleChain()
	doc := p.docs.byPath(mainFull)
	if err := os.WriteFile(filepath.Join(root, ".fakevcs", "fileOperation_error.txt"), []byte("vcs.workingCopy.locked|working copy is locked\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	h.app.commitTreeMove(p, "src/main.txt", "src/blocked.txt")
	h.awaitWithin(30*time.Second, "failed provider move finishes", func() bool {
		_, err := os.Stat(filepath.Join(root, ".fakevcs", "fileOperation.json"))
		return err == nil && p.tree.pendingWrites == 0
	})
	if _, err := os.Stat(mainFull); err != nil {
		t.Fatalf("source file missing after failed provider move: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "src", "blocked.txt")); !os.IsNotExist(err) {
		t.Fatalf("failed provider move must not fall back to disk rename: %v", err)
	}
	if doc.path != mainFull {
		t.Fatalf("open document path changed on failed move: %q", doc.path)
	}
	if !hasLoggedEvent(logger, operationFailedEvent, "project_tree_rename", "") {
		t.Fatalf("expected project_tree_rename failure log, got %+v", loggedEvents(logger, operationFailedEvent))
	}

	// 4. Safe mode must never start provider and performs normal disk move.
	_ = os.Remove(filepath.Join(root, ".fakevcs", "fileOperation.json"))
	_ = os.Remove(filepath.Join(root, ".fakevcs", "fileOperation_error.txt"))
	h.app.applyProjectTrust(p, false)
	h.app.commitTreeMove(p, "src/main.txt", "src/safe_moved.txt")
	h.await("safe mode disk rename", func() bool {
		_, err := os.Stat(filepath.Join(root, "src", "safe_moved.txt"))
		return err == nil && p.tree.pendingWrites == 0
	})
	if _, err := os.Stat(filepath.Join(root, ".fakevcs", "fileOperation.json")); !os.IsNotExist(err) {
		t.Fatalf("safe mode must not invoke fileOperation, err=%v", err)
	}
}

func TestVcsFileOpsProjectTreeDeleteRoutesTrackedAndProtectsFailuresAndNestedRoots(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "fileOperations": 0,
	}
	h, root, p := setupFileOpsTreeWorkspace(t, caps, func(root string) {
		writeTreeFiles(t, root, "src/other.txt", "ambig/inner.txt")
		if err := os.MkdirAll(filepath.Join(root, "ambig", ".fakevcs"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "ambig", ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
	})
	trashed := stubTreeTrash(t)
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	// 1. Deleting a directory containing an unmapped ambiguous root must be rejected cleanly.
	h.app.removeTreeItems(p, []string{"ambig"}, false)
	h.await("nested/ambiguous delete rejected", func() bool {
		return len(p.tree.removing) == 0 && p.tree.pendingWrites == 0 && h.app.notice != ""
	})
	if _, err := os.Stat(filepath.Join(root, "ambig", "inner.txt")); err != nil {
		t.Fatalf("ambiguous directory must remain intact: %v", err)
	}
	if len(*trashed) != 0 {
		t.Fatalf("rejected delete must not trash files: %v", *trashed)
	}

	// 2. Provider failure on tracked delete MUST NOT fall back to Trash or close open tab.
	mainFull := filepath.Join(root, "src", "main.txt")
	h.app.openFile(p, mainFull)
	h.settleChain()
	if err := os.WriteFile(filepath.Join(root, ".fakevcs", "fileOperation_error.txt"), []byte("vcs.outOfDate|out of date\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.removeTreeItems(p, []string{"src/main.txt", "notes.txt"}, false)
	h.awaitWithin(60*time.Second, "mixed batch delete finishes with tracked error and untracked trash", func() bool {
		_, err := os.Stat(filepath.Join(root, ".fakevcs", "fileOperation.json"))
		return err == nil && len(p.tree.removing) == 0 && p.tree.pendingWrites == 0
	})
	if _, err := os.Stat(mainFull); err != nil {
		t.Fatalf("tracked file deleted from disk despite provider failure: %v", err)
	}
	if p.docs.byPath(mainFull) == nil {
		t.Fatal("open tab for tracked file was closed despite provider delete failure")
	}
	if want := []string{filepath.Join(root, "notes.txt")}; !slices.Equal(*trashed, want) {
		t.Fatalf("trashed = %v, want only unversioned %v", *trashed, want)
	}

	// 3. Successful batch delete of multiple tracked files sends ONE batched fileOperation(delete)
	// and closes clean open tabs only after success.
	*trashed = nil
	_ = os.Remove(filepath.Join(root, ".fakevcs", "fileOperation.json"))
	_ = os.Remove(filepath.Join(root, ".fakevcs", "fileOperation_error.txt"))
	h.app.openTreeRemoval(p, []string{"src/main.txt"})
	h.settle()
	if !h.shows(h.shared("vcs.commitFiles.vcsDeleteWarning")) {
		t.Fatal("expected treeRemovalDialog to show vcsDeleteWarning for tracked plugin VCS target")
	}
	h.clickNamed(h.shared("desktop.files.cancel"))
	h.settle()

	h.app.removeTreeItems(p, []string{"src/main.txt", "src/other.txt"}, false)
	h.awaitWithin(30*time.Second, "batched provider delete succeeds", func() bool {
		_, err := os.Stat(filepath.Join(root, "src", "main.txt"))
		_, err2 := os.Stat(filepath.Join(root, "src", "other.txt"))
		return os.IsNotExist(err) && os.IsNotExist(err2) && len(p.tree.removing) == 0 && p.tree.pendingWrites == 0
	})
	kind, paths, _, _, _ := readVcsFileOpRequest(t, root)
	if kind != "delete" || !slices.Equal(paths, []string{"src/main.txt", "src/other.txt"}) {
		t.Fatalf("batched delete = (%q, %v), want (delete, [src/main.txt src/other.txt])", kind, paths)
	}
	if len(*trashed) != 0 {
		t.Fatalf("tracked files must not go to Trash: %v", *trashed)
	}
	if p.docs.byPath(mainFull) != nil {
		t.Fatal("clean open tab remained open after provider delete succeeded")
	}
}

func TestVcsFileOpsAddToVcsAndWindowDeleteMenus(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "fileOperations": 0,
	}
	h, root, p, view, state := setupVcsFixtureWorkspace(t, caps)
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h.settle()
	trashed := stubTreeTrash(t)
	h.app.settings.DisableAutoSave = true

	// 1. Unversioned row context menu exposes Add to VCS + Delete…; clicking Add to VCS runs fileOperation(add).
	h.rightClickNamed("notes.txt")
	if !h.hasPopupItem(h.shared("vcs.commitFiles.addToVcs")) {
		t.Fatal("expected Add to VCS in unversioned change row menu")
	}
	if !h.hasPopupItem(h.shared("vcs.commitFiles.deleteAction")) {
		t.Fatal("expected Delete… in unversioned change row menu")
	}
	h.click(center(h.menuItemHit(h.shared("vcs.commitFiles.addToVcs"))))
	h.awaitWithin(30*time.Second, "notes.txt added to VCS", func() bool {
		ch := state.change("notes.txt")
		return view.busy == "" && ch != nil && ch.Status == "added"
	})
	kind, paths, _, _, _ := readVcsFileOpRequest(t, root)
	if kind != "add" || !slices.Equal(paths, []string{"notes.txt"}) {
		t.Fatalf("add fileOperation = (%q, %v), want (add, [notes.txt])", kind, paths)
	}

	// 2. Tracked row Delete… opens confirmation with vcsDeleteWarning and blocks on dirty editor.
	mainFull := filepath.Join(root, "src", "main.txt")
	h.app.openFile(p, mainFull)
	h.settleChain()
	doc := p.docs.byPath(mainFull)
	if doc == nil {
		t.Fatal("expected src/main.txt to open")
	}
	h.app.focusDocument(doc.id)
	h.redraw()
	if err := h.driver.Type("// unsaved edit\n"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !doc.dirty() {
		t.Fatal("expected document to become dirty")
	}

	h.rightClickNamed("src/main.txt")
	h.click(center(h.menuItemHit(h.shared("vcs.commitFiles.deleteAction"))))
	h.settle()
	if !h.shows(h.shared("vcs.commitFiles.vcsDeleteWarning")) {
		t.Fatal("expected vcsDeleteWarning in tracked delete modal")
	}
	h.clickNamed(h.shared("ui.delete"))
	h.settle()
	if _, err := os.Stat(mainFull); err != nil {
		t.Fatalf("dirty document was deleted: %v", err)
	}
	if !h.shows(h.shared("desktop.vcs.fileOps.dirtyDocument")) && view.failure == "" {
		t.Fatal("expected dirty document refusal notice")
	}

	// Discard dirty flag (save cleanly) and retry tracked Delete….
	h.app.saveDocument(p, doc.id)
	h.await("document saved", func() bool { return !doc.dirty() })
	_ = os.Remove(filepath.Join(root, ".fakevcs", "fileOperation.json"))
	h.rightClickNamed("src/main.txt")
	h.click(center(h.menuItemHit(h.shared("vcs.commitFiles.deleteAction"))))
	h.settle()
	h.clickNamed(h.shared("ui.delete"))
	h.awaitWithin(30*time.Second, "tracked file deleted via provider", func() bool {
		_, err := os.Stat(mainFull)
		return view.busy == "" && os.IsNotExist(err)
	})
	kind, paths, _, _, _ = readVcsFileOpRequest(t, root)
	if kind != "delete" || !slices.Equal(paths, []string{"src/main.txt"}) {
		t.Fatalf("tracked delete fileOperation = (%q, %v), want (delete, [src/main.txt])", kind, paths)
	}
	if p.docs.byPath(mainFull) != nil {
		t.Fatal("clean open tab remained open after VCS Delete")
	}
	if len(*trashed) != 0 {
		t.Fatalf("tracked VCS delete must not move file to Trash: %v", *trashed)
	}
}

func TestVcsFileOpsFileVcsMenuAddAndWindowTrashDeleteAndFailureProtection(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "fileOperations": 0,
	}
	h, root, p, view, state := setupVcsFixtureWorkspace(t, caps, func(root string) {
		writeTreeFiles(t, root, "menu_untracked.txt")
		writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
			{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
			{"path": "notes.txt", "oldPath": nil, "status": "unversioned", "flags": []string{}},
			{"path": "menu_untracked.txt", "oldPath": nil, "status": "unversioned", "flags": []string{}},
		})
	})
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h.settle()
	trashed := stubTreeTrash(t)

	// 1. Editor fileVcsMenu exposes Add to VCS on unversioned file when fileOperations is negotiated.
	menuPath := filepath.Join(root, "menu_untracked.txt")
	h.app.openFile(p, menuPath)
	h.settleChain()
	d := p.docs.byPath(menuPath)
	if d == nil {
		t.Fatal("missing opened menu_untracked.txt")
	}
	h.app.selectDocument(p, d.id)
	h.app.focusDocument(d.id)
	h.redraw()
	cell, ok := d.view.CaretRect()
	if !ok {
		t.Fatal("caret unavailable")
	}
	h.driver.ClickButton(cell.X+20, cell.Y+cell.Height/2, gfx.PointerButtonSecondary)
	h.await("fileVcsMenu resolved to plugin", func() bool {
		return h.app.fileVcsLookup != nil && h.app.fileVcsLookup.outcome == fileVcsOutcomePlugin
	})
	h.popupClick("Fake VCS")
	h.click(center(h.menuItemHit(h.shared("vcs.commitFiles.addToVcs"))))
	h.awaitWithin(30*time.Second, "menu_untracked.txt added via fileVcsMenu", func() bool {
		ch := state.change("menu_untracked.txt")
		return view.busy == "" && ch != nil && ch.Status == "added"
	})
	kind, paths, _, _, _ := readVcsFileOpRequest(t, root)
	if kind != "add" || !slices.Equal(paths, []string{"menu_untracked.txt"}) {
		t.Fatalf("fileVcsMenu add = (%q, %v), want (add, [menu_untracked.txt])", kind, paths)
	}

	// 2. Unversioned row Delete… in VCS window shows trashWarning and moves to Trash.
	h.rightClickNamed("notes.txt")
	h.click(center(h.menuItemHit(h.shared("vcs.commitFiles.deleteAction"))))
	h.settle()
	if !h.shows(h.shared("desktop.vcs.fileOps.trashWarning")) {
		t.Fatal("expected trashWarning in unversioned delete modal")
	}
	h.clickNamed(h.shared("desktop.files.moveToTrash"))
	h.awaitWithin(30*time.Second, "notes.txt trashed from VCS window", func() bool {
		_, err := os.Stat(filepath.Join(root, "notes.txt"))
		return view.busy == "" && os.IsNotExist(err)
	})
	if len(*trashed) != 1 || !strings.HasSuffix((*trashed)[0], string(filepath.Separator)+"notes.txt") {
		t.Fatalf("trashed = %v, want notes.txt", *trashed)
	}

	// 3. Tracked Delete… failure in VCS window NEVER falls back to Trash or closes open tab.
	*trashed = nil
	mainFull := filepath.Join(root, "src", "main.txt")
	h.app.openFile(p, mainFull)
	h.settleChain()
	if err := os.WriteFile(filepath.Join(root, ".fakevcs", "fileOperation_error.txt"), []byte("vcs.workingCopy.locked|locked\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(root, ".fakevcs", "fileOperation.json"))
	h.rightClickNamed("src/main.txt")
	h.click(center(h.menuItemHit(h.shared("vcs.commitFiles.deleteAction"))))
	h.settle()
	h.clickNamed(h.shared("ui.delete"))
	h.awaitWithin(30*time.Second, "failed tracked delete finishes", func() bool {
		_, err := os.Stat(filepath.Join(root, ".fakevcs", "fileOperation.json"))
		return err == nil && view.busy == "" && view.failure != ""
	})
	if _, err := os.Stat(mainFull); err != nil {
		t.Fatalf("tracked file deleted from disk despite provider failure: %v", err)
	}
	if p.docs.byPath(mainFull) == nil {
		t.Fatal("clean open tab closed despite provider delete failure")
	}
	if len(*trashed) != 0 {
		t.Fatalf("failed tracked delete used Trash: %v", *trashed)
	}
}

func TestVcsFileOpsMenusHideActionsWithoutCapability(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0,
	}
	h, root, p, _, _ := setupVcsFixtureWorkspace(t, caps)
	_ = stubTreeTrash(t)

	// 1. Unversioned row in VCS window has Delete… (Trash), NOT Add to VCS.
	h.rightClickNamed("notes.txt")
	if h.hasPopupItem(h.shared("vcs.commitFiles.addToVcs")) {
		t.Fatal("Add to VCS must stay hidden when fileOperations capability is absent")
	}
	if !h.hasPopupItem(h.shared("vcs.commitFiles.deleteAction")) {
		t.Fatal("unversioned Delete… (Trash) should still be offered without fileOperations")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// 2. Tracked row in VCS window hides Delete… when fileOperations capability is absent.
	h.rightClickNamed("src/main.txt")
	if h.hasPopupItem(h.shared("vcs.commitFiles.deleteAction")) {
		t.Fatal("tracked Delete… must stay hidden when fileOperations capability is absent")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// 3. Unversioned file context menu in project tree / editor suppresses Add to VCS without fileOperations.
	notesFull := filepath.Join(root, "notes.txt")
	h.app.openFile(p, notesFull)
	h.settleChain()
	d := p.docs.byPath(notesFull)
	if d == nil {
		t.Fatal("expected notes.txt to open")
	}
	h.app.selectDocument(p, d.id)
	h.app.focusDocument(d.id)
	h.redraw()
	cell, ok := d.view.CaretRect()
	if !ok {
		t.Fatal("caret unavailable")
	}
	h.driver.ClickButton(cell.X+20, cell.Y+cell.Height/2, gfx.PointerButtonSecondary)
	h.await("fileVcsMenu lookup finished", func() bool {
		return h.app.fileVcsLookup != nil && h.app.fileVcsLookup.outcome == fileVcsOutcomePlugin
	})
	if h.hasPopupItem("Fake VCS") {
		h.popupClick("Fake VCS")
		if h.hasPopupItem(h.shared("vcs.commitFiles.addToVcs")) {
			t.Fatal("fileVcsMenu exposed Add to VCS without fileOperations capability")
		}
	}
}

func TestVcsFileOpsSymlinkedWorkspaceAndEnclosingRoot(t *testing.T) {
	sandbox, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks(TempDir): %v", err)
	}
	realParent := filepath.Join(sandbox, "real-parent")
	realSub := filepath.Join(realParent, "sub")
	linkParent := filepath.Join(sandbox, "link-parent")
	linkWS := filepath.Join(linkParent, "link-ws")
	if err := os.MkdirAll(filepath.Join(realParent, ".fakevcs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(linkParent, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTreeFiles(t, realSub, "inside.txt")
	writeFakeVcsJSON(t, realParent, "capabilities.json", map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "fileOperations": 0,
	})
	writeFakeVcsJSON(t, realParent, "changes.json", []map[string]any{
		{"path": "sub/inside.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
	})
	createWorkbenchSymlinkOrSkip(t, realSub, linkWS)

	h := providerTestsHarnessWith(t, vcsFixtureManifest)
	p := h.openTree(t, linkWS)
	if err := h.driver.Resize(1280, 1200); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	h.awaitWithin(20*time.Second, "enclosing root detected through symlinked workspace", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok && p.vcs.detected && !p.vcs.detecting && len(p.vcs.roots("fakevcs")) == 1
	})

	h.app.commitTreeMove(p, "inside.txt", "moved.txt")
	h.awaitWithin(60*time.Second, "enclosing root fileOperation move", func() bool {
		_, err := os.Stat(filepath.Join(realSub, "moved.txt"))
		return err == nil && p.tree.pendingWrites == 0
	})
	kind, _, from, to, opRoot := readVcsFileOpRequest(t, realParent)
	if kind != "move" || from != "sub/inside.txt" || to != "sub/moved.txt" {
		t.Fatalf("enclosing move = (%q, %q -> %q), want (move, sub/inside.txt -> sub/moved.txt)", kind, from, to)
	}
	if !strings.HasSuffix(opRoot, string(filepath.Separator)+"real-parent") && opRoot != realParent {
		t.Fatalf("enclosing root path = %q, want %q", opRoot, realParent)
	}

	// Symlinked workspace + enclosing root must still surface VCS delete warning in tree removal dialog.
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.awaitWithin(60*time.Second, "enclosing provider status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		st := view.roots[view.root]
		return st != nil && !st.loading && st.status != nil
	})
	h.app.post(func(*App) { h.app.openTreeRemoval(p, []string{"moved.txt"}) })
	h.redraw()
	h.await("tree delete modal shows vcsDeleteWarning for enclosing symlinked root", func() bool {
		return p.tree.removal.open && h.shows(h.shared("vcs.commitFiles.vcsDeleteWarning"))
	})
	h.clickNamed(h.shared("desktop.files.cancel"))
	h.settle()
}

func TestVcsFileOpsDotDotRepoNestedFailClosedAndFreshCreateStatus(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "fileOperations": 0,
	}
	h, root, p := setupFileOpsTreeWorkspace(t, caps, func(root string) {
		writeTreeFiles(t, root, "..repo/inner.txt")
		if err := os.MkdirAll(filepath.Join(root, "..repo", ".fakevcs"), 0o700); err != nil {
			t.Fatal(err)
		}
	})
	_ = fakeTreeClipboardRevision(t)
	// 1. Directory named "..repo" inside workspace is a nested root, NOT enclosing "..":
	// moving it through outer root must fail closed rather than escaping to outer provider or disk.
	h.app.commitTreeMove(p, "..repo", "..repo_moved")
	h.await("..repo move rejected", func() bool {
		return p.tree.pendingWrites == 0 && h.app.notice != ""
	})
	if _, err := os.Stat(filepath.Join(root, "..repo", "inner.txt")); err != nil {
		t.Fatalf("..repo moved despite nested root protection: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".fakevcs", "fileOperation.json")); !os.IsNotExist(err) {
		t.Fatalf("..repo move should fail before sending outer fileOperation, err=%v", err)
	}
	if !vcsIsEnclosingRootID("..") || !vcsIsEnclosingRootID("../..") || vcsIsEnclosingRootID("..repo") || vcsIsEnclosingRootID("../sub") {
		t.Fatal("vcsIsEnclosingRootID misclassified enclosing vs ..repo directory")
	}

	// 2. Creating a new unversioned file + immediately renaming it after status is already cached
	// MUST query fresh status and fall back to disk move without misclassifying as tracked.
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.awaitWithin(60*time.Second, "provider status loaded before new unversioned file", func() bool {
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		st := view.roots[view.root]
		return st != nil && !st.loading && st.status != nil
	})
	writeTreeFiles(t, root, "brand_new.txt")
	if err := os.WriteFile(filepath.Join(root, ".fakevcs", "reload_changes_on_status.txt"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
		{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
		{"path": "notes.txt", "oldPath": nil, "status": "unversioned", "flags": []string{}},
		{"path": "brand_new.txt", "oldPath": nil, "status": "unversioned", "flags": []string{}},
	})
	_ = os.Remove(filepath.Join(root, ".fakevcs", "fileOperation.json"))
	h.app.commitTreeMove(p, "brand_new.txt", "brand_new_renamed.txt")
	h.awaitWithin(30*time.Second, "brand_new.txt renamed on disk via fresh status", func() bool {
		_, err := os.Stat(filepath.Join(root, "brand_new_renamed.txt"))
		return err == nil && p.tree.pendingWrites == 0
	})
	if _, err := os.Stat(filepath.Join(root, ".fakevcs", "fileOperation.json")); !os.IsNotExist(err) {
		t.Fatalf("newly created unversioned file should not hit fileOperation(move), err=%v", err)
	}

	// 3. Simulated truncated root detection on cut-paste MUST fail closed and not move on disk.
	targetNode := p.tree.find("target")
	if targetNode == nil {
		t.Fatal("missing target node")
	}
	h.app.post(func(*App) {
		p.vcs.detection.Truncated = true
		h.app.notice = ""
	})
	h.redraw()
	_ = os.Remove(filepath.Join(root, ".fakevcs", "fileOperation.json"))
	h.app.treeClipboardWrite(p, []string{"src/main.txt"}, true, surfaceContextMenu)
	h.app.treePaste(p, targetNode)
	h.await("truncated cut-paste rejected fail-closed", func() bool {
		return p.tree.pendingWrites == 0 && h.app.notice != ""
	})
	if _, err := os.Stat(filepath.Join(root, "src", "main.txt")); err != nil {
		t.Fatalf("src/main.txt moved on disk despite truncated detection: %v", err)
	}
}
