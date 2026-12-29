package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/ui"
)

func openEditorFileWithCaretAndScroll(t *testing.T, h *harness, p *project, rel string, line, col int, scrollY float32) *document {
	t.Helper()
	d := openProjectFileAndWait(t, h, h.app, rel)
	d.view.GoToNavigation(line, col, false)
	d.view.SetScrollOffset(0, scrollY)
	h.settle()
	return d
}

func TestBranchCheckoutSavesAndRestoresEditorTabsCaretAndScroll(t *testing.T) {
	dir := newTestRepository(t)
	var lines []string
	for i := 1; i <= 200; i++ {
		lines = append(lines, "line content for testing scroll restoration")
	}
	longBody := strings.Join(lines, "\n") + "\n"
	for name, body := range map[string]string{
		"main_a.txt": longBody,
		"main_b.txt": "main b\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "add", "main_a.txt", "main_b.txt")
	gitRun(t, dir, "commit", "-m", "main files")

	gitRun(t, dir, "checkout", "-b", "feature")
	if err := os.WriteFile(filepath.Join(dir, "feat.txt"), []byte(longBody), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "feat.txt")
	gitRun(t, dir, "commit", "-m", "feature file")
	gitRun(t, dir, "checkout", "main")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	h.open(dir)
	h.settle()
	p := h.app.project

	docA := openEditorFileWithCaretAndScroll(t, h, p, "main_a.txt", 4, 3, 600)
	_ = openEditorFileWithCaretAndScroll(t, h, p, "main_b.txt", 0, 2, 0)
	h.app.selectDocument(p, docA.id)
	h.settle()
	_, wantScrollY := docA.view.ScrollOffset()

	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.click(center(h.branchRow("feature")))
	h.clickNamed(h.app.text.Branch.Checkout)
	h.await("switch to feature", func() bool { return p.git.branch() == "feature" })

	featDoc := openEditorFileWithCaretAndScroll(t, h, p, "feat.txt", 2, 1, 240)
	_ = featDoc

	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.click(center(h.branchRow("main")))
	h.clickNamed(h.app.text.Branch.Checkout)
	h.await("switch back to main", func() bool { return p.git.branch() == "main" })
	h.await("main branch tabs restored", func() bool {
		return p.docs.byPath(filepath.Join(dir, "main_a.txt")) != nil &&
			p.docs.byPath(filepath.Join(dir, "main_b.txt")) != nil &&
			p.docs.byPath(filepath.Join(dir, "feat.txt")) == nil
	})
	h.settle()

	restoredA := p.docs.byPath(filepath.Join(dir, "main_a.txt"))
	line, col := restoredA.view.CaretUTF16()
	_, gotScrollY := restoredA.view.ScrollOffset()
	if line != 4 || col != 3 {
		t.Fatalf("restored caret = (%d, %d), want (4, 3)", line, col)
	}
	if gotScrollY != wantScrollY {
		t.Fatalf("restored scrollY = %v, want %v", gotScrollY, wantScrollY)
	}
}

func makeConflictingSmartCheckoutRepo(t *testing.T, otherBranch string) string {
	t.Helper()
	dir := newTestRepository(t)
	if err := os.WriteFile(filepath.Join(dir, "changed.txt"), []byte("local modification\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "stash")
	gitRun(t, dir, "checkout", "-b", otherBranch)
	if err := os.WriteFile(filepath.Join(dir, "changed.txt"), []byte("other branch modification\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "commit", "-am", "other branch commit")
	gitRun(t, dir, "checkout", "main")
	gitRun(t, dir, "stash", "pop")
	return dir
}

func makeNumberedLines(count int, prefix string) string {
	lines := make([]string, 0, count)
	for i := 1; i <= count; i++ {
		lines = append(lines, prefix+" line "+strconv.Itoa(i))
	}
	return strings.Join(lines, "\n") + "\n"
}

func TestEditorSessionRestoresScrollAcrossRestart(t *testing.T) {
	prefsDir := t.TempDir()
	alpha := filepath.Join(t.TempDir(), "alpha")
	createProjectFiles(t, alpha, map[string]string{
		"long.txt": makeNumberedLines(220, "alpha"),
	})

	h1 := newSessionHarness(t, prefsDir, nil)
	h1.open(alpha)
	doc := openEditorFileWithCaretAndScroll(t, h1, h1.app.project, "long.txt", 12, 5, 580)
	_, wantScrollY := doc.view.ScrollOffset()
	if wantScrollY <= 0 {
		t.Fatalf("expected non-zero scrollY before restart, got %v", wantScrollY)
	}
	h1.config.OnFocusLost()
	h1.settleTabs()

	var saved map[string]savedEditorSession
	found, err := store.At(prefsDir).Load(editorSessionFile, &saved)
	if err != nil || !found {
		t.Fatalf("editor session not saved: found=%v err=%v", found, err)
	}
	sess := saved[alpha]
	if len(sess.Groups) != 1 || len(sess.Groups[0].Files) != 1 || !sess.Groups[0].Files[0].HasScroll || sess.Groups[0].Files[0].ScrollY != wantScrollY {
		t.Fatalf("saved editor session missing scroll state: %+v", sess)
	}
	h1.disposeTabs()

	h2 := newSessionHarness(t, prefsDir, nil)
	h2.open(alpha)
	h2.await("restored long.txt on reopen", func() bool {
		return h2.app.project != nil && h2.app.project.docs.byPath(filepath.Join(alpha, "long.txt")) != nil
	})
	h2.settleTabs()

	restored := h2.app.project.docs.byPath(filepath.Join(alpha, "long.txt"))
	line, col := restored.view.CaretUTF16()
	_, gotScrollY := restored.view.ScrollOffset()
	if line != 12 || col != 5 {
		t.Fatalf("restored caret = (%d, %d), want (12, 5)", line, col)
	}
	if gotScrollY != wantScrollY {
		t.Fatalf("restored scrollY = %v, want %v", gotScrollY, wantScrollY)
	}
}

func TestBranchContextPreservesSplitsPinnedTabsDirtyAndSkipsMissingFiles(t *testing.T) {
	prefsDir := t.TempDir()
	dir := newTestRepository(t)
	longText := makeNumberedLines(160, "context")
	for name, body := range map[string]string{
		"main_a.txt": longText,
		"main_b.txt": "main b\n",
		"main_c.txt": "main c\n",
		"shared.txt": "shared\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "add", "main_a.txt", "main_b.txt", "main_c.txt", "shared.txt")
	gitRun(t, dir, "commit", "-m", "main files")

	gitRun(t, dir, "checkout", "-b", "feature")
	for name, body := range map[string]string{
		"feat_keep.txt": "feature keep\n",
		"feat_gone.txt": "feature gone\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "add", "feat_keep.txt", "feat_gone.txt")
	gitRun(t, dir, "commit", "-m", "feature files")
	gitRun(t, dir, "checkout", "main")

	if err := os.WriteFile(filepath.Join(prefsDir, settingsFile), []byte(`{"theme":"dark","projectOpenDestination":"thisWindow","disableAutoSave":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newSessionHarness(t, prefsDir, func(o *Options) { o.Kernel = &gitKernel{Client: core.NewClient()} })
	h.open(dir)
	h.settle()
	p := h.app.project

	docA := openEditorFileWithCaretAndScroll(t, h, p, "main_a.txt", 3, 2, 340)
	docB := openEditorFileWithCaretAndScroll(t, h, p, "main_b.txt", 0, 1, 0)
	docC := openEditorFileWithCaretAndScroll(t, h, p, "main_c.txt", 0, 0, 0)
	sharedDoc := openEditorFileWithCaretAndScroll(t, h, p, "shared.txt", 0, 0, 0)

	leftGroup := p.terms.bench.GroupOf(documentMember(docA.id))
	if leftGroup == nil {
		t.Fatal("missing initial editor group for main_a.txt")
	}
	h.app.setTabPinned(p, leftGroup.ID, docA, true)
	h.settle()

	h.rightClickAt(h.tabHit(docC.name))
	h.clickNamed(h.shared("desktop.contextMenu.split"))
	h.clickNamed(h.shared("desktop.contextMenu.splitMoveRight"))
	h.settle()
	if editorGroups(p) != 2 {
		t.Fatalf("editor group count = %d, want 2", editorGroups(p))
	}
	h.app.selectDocument(p, docB.id)
	h.settle()

	h.app.selectDocument(p, sharedDoc.id)
	h.settle()
	h.click(center(h.topHit(sharedDoc.hit)))
	sharedDoc.view.GoToNavigation(0, 0, false)
	h.settle()
	if err := h.driver.Type("unsaved "); err != nil {
		t.Fatal(err)
	}
	h.app.selectDocument(p, docB.id)
	h.settle()
	if !sharedDoc.dirty() {
		t.Fatal("expected shared.txt to remain dirty before branch checkout")
	}

	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.click(center(h.branchRow("feature")))
	h.clickNamed(h.app.text.Branch.Checkout)
	h.await("switch to feature", func() bool { return p.git.branch() == "feature" })
	h.settle()

	// feature has no saved branch context on first visit, so existing tabs stay available while working there;
	// replace main's clean files with feature's files, switch back to main, then back to feature.
	for _, doc := range slices.Clone(p.docs.list) {
		if !doc.dirty() {
			h.app.removeDocument(p, doc)
		}
	}
	_ = openEditorFileWithCaretAndScroll(t, h, p, "feat_keep.txt", 0, 1, 0)
	_ = openEditorFileWithCaretAndScroll(t, h, p, "feat_gone.txt", 0, 2, 0)

	// Switch back to main via UI; clean feature files close and main's split + pinned + active + dirty shared tabs remain.
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("branch popup loaded", func() bool {
		return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading
	})
	h.settle()
	h.click(center(h.branchRow("main")))
	h.clickNamed(h.app.text.Branch.Checkout)
	h.await("switch back to main", func() bool { return p.git.branch() == "main" })
	h.await("main split context restored", func() bool {
		return p.docs.byPath(filepath.Join(dir, "main_a.txt")) != nil &&
			p.docs.byPath(filepath.Join(dir, "main_b.txt")) != nil &&
			p.docs.byPath(filepath.Join(dir, "main_c.txt")) != nil &&
			p.docs.byPath(filepath.Join(dir, "feat_keep.txt")) == nil
	})
	h.settleTabs()

	restoredA := p.docs.byPath(filepath.Join(dir, "main_a.txt"))
	restoredB := p.docs.byPath(filepath.Join(dir, "main_b.txt"))
	restoredC := p.docs.byPath(filepath.Join(dir, "main_c.txt"))
	restoredShared := p.docs.byPath(filepath.Join(dir, "shared.txt"))
	if restoredShared == nil || !restoredShared.dirty() {
		t.Fatal("expected dirty shared.txt tab to be preserved across branch switch")
	}
	gA := p.terms.bench.GroupOf(documentMember(restoredA.id))
	gC := p.terms.bench.GroupOf(documentMember(restoredC.id))
	if gA == nil || gC == nil || gA.ID == gC.ID {
		t.Fatalf("expected restored split groups, got gA=%+v gC=%+v", gA, gC)
	}
	if !gA.IsPinned(documentMember(restoredA.id)) {
		t.Fatal("expected main_a.txt pinned after branch context restore")
	}
	if gA.Selected != documentMember(restoredB.id) {
		t.Fatalf("expected main_b.txt selected in group A, got %q", gA.Selected)
	}

	// Undo dirty shared.txt before restarting harness.
	for restoredShared.view.Dirty() && restoredShared.view.Undo() {
	}
	h.settleTabs()
	h.disposeTabs()

	// Remove feat_gone.txt on feature branch so switching to feature skips the missing file without error toast.
	gitRun(t, dir, "checkout", "feature")
	gitRun(t, dir, "rm", "feat_gone.txt")
	gitRun(t, dir, "commit", "-m", "remove feat_gone")
	gitRun(t, dir, "checkout", "main")

	h2 := newSessionHarness(t, prefsDir, func(o *Options) { o.Kernel = &gitKernel{Client: core.NewClient()} })
	h2.open(dir)
	h2.settle()
	p2 := h2.app.project

	h2.click(center(h2.hitLabeled(h2.app.text.Title.BranchMenu)))
	h2.click(center(h2.branchRow("feature")))
	h2.clickNamed(h2.app.text.Branch.Checkout)
	h2.await("switch to feature after restart", func() bool { return p2.git.branch() == "feature" })
	h2.await("feat_keep.txt restored across restart and clean main files closed", func() bool {
		return p2.docs.byPath(filepath.Join(dir, "feat_keep.txt")) != nil &&
			p2.docs.byPath(filepath.Join(dir, "main_a.txt")) == nil &&
			p2.docs.byPath(filepath.Join(dir, "main_b.txt")) == nil &&
			p2.docs.byPath(filepath.Join(dir, "main_c.txt")) == nil
	})
	h2.settleTabs()
	if p2.docs.byPath(filepath.Join(dir, "feat_gone.txt")) != nil {
		t.Fatal("missing feat_gone.txt should not open")
	}
	for _, notice := range h2.app.notifications.list {
		if notice.kind == ui.ToastError || notice.kind == ui.ToastWarning {
			t.Fatalf("unexpected error/warning toast when skipping missing branch context file: %+v", notice)
		}
	}
}

func TestBranchCreateRenameDeleteAndRevisionCheckoutMaintainContext(t *testing.T) {
	prefsDir := t.TempDir()
	dir := newTestRepository(t)
	for name, body := range map[string]string{
		"main_only.txt":  "main only\n",
		"topic_only.txt": "topic only\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "add", "main_only.txt", "topic_only.txt")
	gitRun(t, dir, "commit", "-m", "initial branch files")
	firstRev := gitRun(t, dir, "rev-parse", "HEAD")

	if err := os.WriteFile(filepath.Join(prefsDir, settingsFile), []byte(`{"theme":"dark","projectOpenDestination":"thisWindow","disableAutoSave":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newSessionHarness(t, prefsDir, func(o *Options) { o.Kernel = &gitKernel{Client: core.NewClient()} })
	h.open(dir)
	h.settle()
	p := h.app.project
	_ = openEditorFileWithCaretAndScroll(t, h, p, "main_only.txt", 0, 2, 0)

	// 1. Create and checkout branch "topic": main's context is saved under "main".
	h.app.beginCreate(p, core.GitReference{FullName: "refs/heads/main", ShortName: "main", Kind: "local"})
	h.app.branch.name.SetText("topic")
	h.app.branch.checkout = true
	h.app.submitCreate(p)
	h.await("checkout newly created topic", func() bool { return p.git.branch() == "topic" })
	h.settleTabs()

	// Replace editor contents on topic with topic_only.txt.
	for _, doc := range slices.Clone(p.docs.list) {
		h.app.removeDocument(p, doc)
	}
	_ = openEditorFileWithCaretAndScroll(t, h, p, "topic_only.txt", 0, 1, 0)

	// 2. Rename "topic" -> "topic-renamed": migrates branch context key.
	h.app.beginRename(p, core.GitReference{FullName: "refs/heads/topic", ShortName: "topic", Kind: "local"})
	h.app.branch.name.SetText("topic-renamed")
	h.app.submitRename(p)
	h.await("branch renamed to topic-renamed", func() bool { return p.git.branch() == "topic-renamed" })
	h.settleTabs()

	// 3. Switch back to main via popup -> topic-renamed context saved, main_only.txt restores.
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("branch popup loaded", func() bool {
		return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading
	})
	h.settle()
	h.click(center(h.branchRow("main")))
	h.click(center(h.popupHit(h.app.text.Branch.Checkout)))
	h.await("switch to main", func() bool { return p.git.branch() == "main" })
	h.await("main_only.txt restored", func() bool {
		return p.docs.byPath(filepath.Join(dir, "main_only.txt")) != nil &&
			p.docs.byPath(filepath.Join(dir, "topic_only.txt")) == nil
	})
	h.settleTabs()

	var stored map[string]map[string]savedEditorSession
	if found, err := store.At(prefsDir).Load(branchContextFile, &stored); err != nil || !found {
		t.Fatalf("branch contexts missing after create/rename/switch: found=%v err=%v", found, err)
	}
	if _, hasTopic := stored[dir]["topic-renamed"]; !hasTopic {
		t.Fatalf("expected renamed context under topic-renamed, got %+v", stored[dir])
	}
	if _, hasMain := stored[dir]["main"]; !hasMain {
		t.Fatalf("expected main context saved on branch create+checkout, got %+v", stored[dir])
	}

	// 4. Delete local branch "topic-renamed" via popup -> its saved branch context entry is cleaned up.
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("branch popup loaded for delete", func() bool {
		return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading
	})
	h.settle()
	h.click(center(h.branchRow("topic-renamed")))
	h.click(center(h.popupHit(h.app.text.Branch.Delete)))
	h.click(center(h.popupHit(h.app.text.Branch.DeleteButton)))
	h.await("topic-renamed context removed", func() bool {
		var after map[string]map[string]savedEditorSession
		_, err := store.At(prefsDir).Load(branchContextFile, &after)
		if err != nil {
			return false
		}
		_, stillThere := after[dir]["topic-renamed"]
		return !stillThere
	})

	// 5. Detached revision checkout saves departing "main" context without storing a "detached" key.
	h.app.beginRevision()
	h.app.branch.revision.SetText(firstRev)
	h.app.submitRevision(p)
	h.await("detached checkout at revision", func() bool { return p.git.branch() == "detached" })
	h.settleTabs()

	stored = nil
	if found, err := store.At(prefsDir).Load(branchContextFile, &stored); err != nil || !found {
		t.Fatalf("branch contexts missing after detached checkout: found=%v err=%v", found, err)
	}
	if _, hasDetached := stored[dir]["detached"]; hasDetached {
		t.Fatalf("unexpected detached branch context entry stored: %+v", stored[dir])
	}
	if _, hasMain := stored[dir]["main"]; !hasMain {
		t.Fatalf("expected departing main context saved on revision checkout, got %+v", stored[dir])
	}
}

func TestBranchContextPerProjectAndProjectLimitsPruneOldest(t *testing.T) {
	prefs := store.At(t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	root := filepath.Join(t.TempDir(), "repo")
	sample := savedEditorSession{
		Groups: []savedEditorGroup{{ID: "group-1", Files: []savedEditorFile{{Path: "a.txt"}}, Selected: "a.txt"}},
	}
	baseTime := time.Unix(1000, 0)
	for i := 0; i < branchContextPerProjectLimit+4; i++ {
		name := "branch-" + strconv.Itoa(i)
		_, saveErr := writeBranchContext(ctx, prefs, root, name, sample, true, baseTime.Add(time.Duration(i)*time.Second), nextBranchContextSeq())
		if saveErr != nil {
			t.Fatalf("writeBranchContext(%s): %v", name, saveErr)
		}
	}

	var stored map[string]map[string]savedEditorSession
	if found, err := prefs.Load(branchContextFile, &stored); err != nil || !found {
		t.Fatalf("Load branch contexts failed: found=%v err=%v", found, err)
	}
	if got := len(stored[root]); got != branchContextPerProjectLimit {
		t.Fatalf("per-project branch context count = %d, want %d", got, branchContextPerProjectLimit)
	}
	if _, keptOld := stored[root]["branch-0"]; keptOld {
		t.Fatal("expected oldest branch context pruned when exceeding per-project limit")
	}
	if _, keptNewest := stored[root]["branch-"+strconv.Itoa(branchContextPerProjectLimit+3)]; !keptNewest {
		t.Fatal("expected newest branch context kept")
	}

	for i := 0; i < branchContextProjectLimit+3; i++ {
		proj := filepath.Join(t.TempDir(), "proj-"+strconv.Itoa(i))
		_, saveErr := writeBranchContext(ctx, prefs, proj, "main", sample, true, baseTime.Add(time.Duration(i)*time.Second), nextBranchContextSeq())
		if saveErr != nil {
			t.Fatalf("writeBranchContext(%s): %v", proj, saveErr)
		}
	}
	stored = nil
	if found, err := prefs.Load(branchContextFile, &stored); err != nil || !found {
		t.Fatalf("Load pruned project contexts failed: found=%v err=%v", found, err)
	}
	if got := len(stored); got != branchContextProjectLimit {
		t.Fatalf("project count = %d, want %d", got, branchContextProjectLimit)
	}
}

func TestSmartCheckoutRestoreConflictDialogEndToEnd(t *testing.T) {
	t.Run("OpenCommitAndResolveConflicts", func(t *testing.T) {
		dir := makeConflictingSmartCheckoutRepo(t, "other")
		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		p := h.openBranches(dir)

		h.click(center(h.branchRow("other")))
		h.clickNamed(h.app.text.Branch.Checkout)
		if h.app.branch.dialog != branchDialogConflict {
			t.Fatalf("dialog = %v, want conflict dialog", h.app.branch.dialog)
		}

		h.clickNamed(h.app.text.Branch.SmartCheckout)
		h.await("restore failure dialog opened on switched branch", func() bool {
			return p.git.branch() == "other" && h.app.branch.dialog == branchDialogRestoreFailure
		})
		h.settle()

		rf := h.app.branch.restoreFailure
		if !rf.switched || !slices.Equal(rf.conflictedPaths, []string{"changed.txt"}) || rf.stashRef == "" || rf.stashOID == "" {
			t.Fatalf("unexpected restoreFailure state: %+v", rf)
		}

		// Jump to Commit view via recovery button.
		h.clickNamed(h.shared("desktop.branch.restoreFailure.openCommit"))
		h.settle()
		if h.app.branch.dialog != branchDialogNone {
			t.Fatalf("expected restore failure dialog closed, got %v", h.app.branch.dialog)
		}
		if !p.historyOperationShown() || !h.shows(h.shared("desktop.gitConflicts.unresolvedTitle")) {
			t.Fatal("expected standalone unresolved conflicts banner in Commit tool window")
		}
		for _, forbidden := range []string{"git.continueMerge", "git.continueRebase", "git.continueCherryPick", "git.continueRevert", "git.skipCommit", "git.abort"} {
			if h.showsControl(h.shared(forbidden)) || h.shows(h.shared(forbidden)) {
				t.Fatalf("standalone conflict banner should not show sequential control %s (%q)", forbidden, h.shared(forbidden))
			}
		}

		// Open conflict resolver directly from banner, select changed.txt, accept ours, save, and mark resolved.
		h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
		h.await("conflict dialog opened", func() bool { return p.gitHistory.conflicts.open })
		h.settle()
		h.clickNamed("changed.txt")
		h.await("changed.txt loaded in conflict dialog", func() bool {
			return p.docs.byPath(filepath.Join(dir, "changed.txt")) != nil
		})
		h.settleChain()
		d := p.docs.byPath(filepath.Join(dir, "changed.txt"))
		if p.gitHistory.conflicts.selection == nil || !p.gitHistory.conflicts.selection.merge.cleanActive() {
			t.Fatalf("expected 3-pane merge active for changed.txt, selection=%+v", p.gitHistory.conflicts.selection)
		}

		h.clickNamed(h.shared("desktop.gitMerge.acceptAllOurs"))
		h.settle()
		h.clickNamed(h.shared("ui.save"))
		h.await("saved resolved merge output", func() bool {
			return !d.dirty() && !d.saving && d.gitConflicts.computed && !d.gitConflicts.pending && d.gitConflicts.version == d.view.Revision() && len(d.gitConflicts.lines) == 0
		})
		h.settle()
		h.clickNamed(h.shared("desktop.gitConflicts.markResolved"))
		h.await("conflict cleared and dialog closed", func() bool {
			return !p.gitHistory.conflicts.open && !p.historyOperationShown() && len(p.gitHistory.operation.ConflictedPaths) == 0
		})
	})

	t.Run("ViewStashesSelectsKeptAutoStash", func(t *testing.T) {
		dir := makeConflictingSmartCheckoutRepo(t, "other")
		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		p := h.openBranches(dir)

		h.click(center(h.branchRow("other")))
		h.clickNamed(h.app.text.Branch.Checkout)
		h.clickNamed(h.app.text.Branch.SmartCheckout)
		h.await("restore failure dialog opened", func() bool {
			return h.app.branch.dialog == branchDialogRestoreFailure && h.app.branch.restoreFailure.stashOID != ""
		})
		h.settle()
		wantOID := h.app.branch.restoreFailure.stashOID

		h.clickNamed(h.shared("desktop.branch.restoreFailure.viewStashes"))
		h.await("stashes loaded with kept auto-stash preselected", func() bool {
			return h.app.layout.commitTab == commitTabStash && p.stash.loaded && p.stash.selected == wantOID
		})
	})

	t.Run("ResolveConflictsPreselectsFirstFile", func(t *testing.T) {
		dir := makeConflictingSmartCheckoutRepo(t, "other")
		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		p := h.openBranches(dir)

		h.click(center(h.branchRow("other")))
		h.clickNamed(h.app.text.Branch.Checkout)
		h.clickNamed(h.app.text.Branch.SmartCheckout)
		h.await("restore failure dialog opened", func() bool {
			return h.app.branch.dialog == branchDialogRestoreFailure
		})
		h.settle()

		logger := &treeRecordingLog{}
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })

		h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
		h.await("conflict dialog opened with changed.txt auto-selected", func() bool {
			return p.gitHistory.conflicts.open && p.docs.byPath(filepath.Join(dir, "changed.txt")) != nil
		})
		actions := recordedPerformedActions(logger)
		want := [][2]string{{"git.conflict.show", string(surfaceButton)}}
		if !slices.Equal(actions, want) {
			t.Fatalf("performed actions = %v, want %v", actions, want)
		}
	})

	t.Run("ResolveMarkerPathsPreselectsFirstFile", func(t *testing.T) {
		dir := makeConflictingSmartCheckoutRepo(t, "other")
		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		p := h.openBranches(dir)

		h.click(center(h.branchRow("other")))
		h.clickNamed(h.app.text.Branch.Checkout)
		h.clickNamed(h.app.text.Branch.SmartCheckout)
		h.await("restore failure dialog opened", func() bool {
			return h.app.branch.dialog == branchDialogRestoreFailure
		})
		gitRun(t, dir, "add", "changed.txt")
		h.app.reloadGit(p)
		h.await("staged markerPaths ready without unmerged paths", func() bool {
			return len(p.gitHistory.operation.ConflictedPaths) == 0 &&
				slices.Equal(p.gitHistory.markerPaths, []string{"changed.txt"})
		})
		h.app.branch.restoreFailure.conflictedPaths = nil
		h.app.branch.restoreFailure.markerPaths = []string{"changed.txt"}
		h.settle()

		logger := &treeRecordingLog{}
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })

		h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
		h.await("conflict dialog opened on staged tab with changed.txt auto-selected", func() bool {
			return p.gitHistory.conflicts.open && p.gitHistory.conflicts.staged &&
				p.gitHistory.conflicts.selection != nil && p.gitHistory.conflicts.selection.path == "changed.txt" &&
				p.docs.byPath(filepath.Join(dir, "changed.txt")) != nil
		})
		actions := recordedPerformedActions(logger)
		want := [][2]string{{"git.conflict.show", string(surfaceButton)}}
		if !slices.Equal(actions, want) {
			t.Fatalf("performed actions = %v, want %v", actions, want)
		}
	})
}

func TestBranchContextSkipsSymlinksAndTraversalWithoutErrorToast(t *testing.T) {
	outside := t.TempDir()
	secretPath := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("outside secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	prefsDir := t.TempDir()
	dir := newTestRepository(t)
	gitRun(t, dir, "checkout", "-b", "feature")
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "keep.txt")
	gitRun(t, dir, "commit", "-m", "feature file")
	gitRun(t, dir, "checkout", "main")

	// Keep the links untracked. With core.symlinks=false, Git would check
	// them out as ordinary files containing the link targets on Windows.
	if err := os.Symlink(secretPath, filepath.Join(dir, "sym_file.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "sym_dir")); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	prefs := store.At(prefsDir)
	_, saveErr := writeBranchContext(ctx, prefs, dir, "feature", savedEditorSession{
		Groups: []savedEditorGroup{{
			ID:       "group-1",
			Selected: "sym_file.txt",
			Files: []savedEditorFile{
				{Path: "sym_file.txt"},
				{Path: "sym_dir/secret.txt"},
				{Path: "../outside.txt"},
				{Path: "missing.txt"},
				{Path: "keep.txt"},
			},
		}},
	}, true, time.Unix(2000, 0), nextBranchContextSeq())
	if saveErr != nil {
		t.Fatalf("writeBranchContext: %v", saveErr)
	}

	h := newSessionHarness(t, prefsDir, func(o *Options) { o.Kernel = &gitKernel{Client: core.NewClient()} })
	h.open(dir)
	h.settle()
	p := h.app.project

	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("branch popup loaded", func() bool {
		return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading
	})
	h.settle()
	h.click(center(h.branchRow("feature")))
	h.click(center(h.popupHit(h.app.text.Branch.Checkout)))
	h.await("switched to feature and opened keep.txt", func() bool {
		return p.git.branch() == "feature" && p.docs.byPath(filepath.Join(dir, "keep.txt")) != nil
	})
	h.settleTabs()

	for _, name := range []string{"sym_file.txt", "sym_dir"} {
		if _, err := os.Readlink(filepath.Join(dir, name)); err != nil {
			t.Fatalf("expected %s to remain a symlink after checkout: %v", name, err)
		}
	}
	for _, forbidden := range []string{
		filepath.Join(dir, "sym_file.txt"),
		filepath.Join(dir, "sym_dir", "secret.txt"),
		secretPath,
		filepath.Clean(filepath.Join(dir, "..", "outside.txt")),
	} {
		if p.docs.byPath(forbidden) != nil {
			t.Fatalf("forbidden symlink/traversal path %q was opened", forbidden)
		}
	}
	for _, notice := range h.app.notifications.list {
		if notice.kind == ui.ToastError || notice.kind == ui.ToastWarning {
			t.Fatalf("unexpected error/warning toast when filtering symlinks: %+v", notice)
		}
	}
}

func TestStandaloneStagedMarkersShowBannerAndResolveWhenOperationKindEmpty(t *testing.T) {
	dir := makeConflictingSmartCheckoutRepo(t, "other")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openBranches(dir)

	h.click(center(h.branchRow("other")))
	h.clickNamed(h.app.text.Branch.Checkout)
	h.clickNamed(h.app.text.Branch.SmartCheckout)
	h.await("restore failure dialog opened", func() bool {
		return p.git.branch() == "other" && h.app.branch.dialog == branchDialogRestoreFailure
	})
	h.clickNamed(h.shared("desktop.branch.restoreFailure.openCommit"))
	h.await("standalone conflict banner shown", func() bool {
		return h.app.branch.dialog == branchDialogNone && p.historyOperationShown()
	})

	// Externally stage the file while it still contains conflict markers (leaves operation.Kind == "" and ConflictedPaths empty, only markerPaths non-empty).
	gitRun(t, dir, "add", "changed.txt")
	h.app.reloadGit(p)
	h.await("staged markerPaths retained without operation kind", func() bool {
		return p.gitHistory.operation.Kind == "" &&
			len(p.gitHistory.operation.ConflictedPaths) == 0 &&
			slices.Equal(p.gitHistory.markerPaths, []string{"changed.txt"})
	})
	h.settle()
	if !p.historyOperationShown() {
		t.Fatal("expected Commit banner to remain visible when only staged conflict markers exist")
	}
	if !h.shows(h.shared("desktop.gitConflicts.unresolvedTitle")) {
		t.Fatal("expected standalone unresolved conflicts title when only markerPaths exist")
	}

	h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
	h.await("conflict dialog opened on staged markers tab", func() bool {
		return p.gitHistory.conflicts.open && p.gitHistory.conflicts.staged
	})
	if !h.shows("changed.txt") {
		t.Fatal("expected changed.txt listed in staged markers tab")
	}
}

func TestCheckoutAndRebaseSavesAndRestoresBranchContext(t *testing.T) {
	prefsDir := t.TempDir()
	dir := newTestRepository(t)
	gitRun(t, dir, "checkout", "--", "changed.txt")
	if err := os.WriteFile(filepath.Join(dir, "main_ctx.txt"), []byte("main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "main_ctx.txt")
	gitRun(t, dir, "commit", "-m", "main commit")

	gitRun(t, dir, "checkout", "-b", "topic")
	if err := os.WriteFile(filepath.Join(dir, "topic_ctx.txt"), []byte("topic\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "topic_ctx.txt")
	gitRun(t, dir, "commit", "-m", "topic commit")
	gitRun(t, dir, "checkout", "main")

	h := newSessionHarness(t, prefsDir, func(o *Options) { o.Kernel = &gitKernel{Client: core.NewClient()} })
	h.open(dir)
	h.settle()
	p := h.app.project

	_ = openEditorFileWithCaretAndScroll(t, h, p, "main_ctx.txt", 0, 3, 0)
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("branch popup loaded", func() bool {
		return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading
	})
	h.settle()
	h.click(center(h.branchRow("topic")))
	h.click(center(h.popupHit(h.app.text.Branch.Checkout)))
	h.await("switched to topic", func() bool { return p.git.branch() == "topic" })
	h.settleTabs()

	for _, doc := range slices.Clone(p.docs.list) {
		h.app.removeDocument(p, doc)
	}
	_ = openEditorFileWithCaretAndScroll(t, h, p, "topic_ctx.txt", 0, 1, 0)

	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("branch popup loaded", func() bool {
		return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading
	})
	h.settle()
	h.click(center(h.branchRow("main")))
	h.click(center(h.popupHit(h.app.text.Branch.Checkout)))
	h.await("switched back to main", func() bool {
		return p.git.branch() == "main" &&
			p.docs.byPath(filepath.Join(dir, "main_ctx.txt")) != nil &&
			p.docs.byPath(filepath.Join(dir, "topic_ctx.txt")) == nil
	})
	h.settleTabs()

	// Checkout and Rebase "topic" onto current branch "main" via Git Log ref menu:
	// should save "main" context and restore "topic" context cleanly.
	h.app.layout.gitTab = gitTabLog
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.click(center(h.button(itemGit)))
	}
	h.await("git log references loaded", func() bool {
		return p.log.started && slices.ContainsFunc(h.app.logView.refItems, func(r logRefRow) bool { return r.kind == logRefReference && r.short == "topic" })
	})
	h.settle()
	h.logRefMenu("topic")
	h.click(center(h.popupHit(h.shared("native.checkoutAndRebaseOntoCurrentBranch"))))
	h.settle()
	h.click(center(h.popupHit(h.shared("native.checkoutAndRebase"))))
	h.await("checked out and rebased topic restoring topic_ctx.txt", func() bool {
		return p.git.branch() == "topic" &&
			p.docs.byPath(filepath.Join(dir, "topic_ctx.txt")) != nil &&
			p.docs.byPath(filepath.Join(dir, "main_ctx.txt")) == nil
	})
	var stored map[string]map[string]savedEditorSession
	if found, err := store.At(prefsDir).Load(branchContextFile, &stored); err != nil || !found || len(stored[dir]["main"].Groups) == 0 {
		t.Fatalf("expected departing main branch context persisted on checkoutAndRebase, got %+v (err=%v)", stored, err)
	}
}
