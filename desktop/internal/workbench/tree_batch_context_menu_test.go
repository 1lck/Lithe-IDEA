package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func searchMatchPaths(matches []core.WorkspaceSearchMatch) []string {
	seen := make(map[string]bool, len(matches))
	paths := make([]string, 0, len(matches))
	for _, m := range matches {
		if !seen[m.Path] {
			seen[m.Path] = true
			paths = append(paths, m.Path)
		}
	}
	slices.Sort(paths)
	return paths
}

func TestProjectTreeBatchMenuFindInSelectedScopeFiltersFilesAndDirectories(t *testing.T) {
	root := t.TempDir()
	for rel, content := range map[string]string{
		"a.txt":            "first needle\n",
		"sub/b.txt":        "second needle\n",
		"sub/nested/d.txt": "third needle\n",
		"other/c.txt":      "outside needle\n",
	} {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	log := &treeRecordingLog{}
	h.app.logSink = log
	t.Cleanup(func() { h.app.logSink = nil })
	h.app.searchView.delay = 0
	p := h.openTree(t, root)

	h.app.treeModifiedClick(p, p.tree.find("a.txt"), ui.Primary)
	h.app.treeModifiedClick(p, p.tree.find("sub"), ui.Primary)
	h.settle()
	if got := len(p.tree.batchTargets()); got != 2 {
		t.Fatalf("batchTargets = %d, want 2", got)
	}

	findLabel := h.shared("desktop.contextMenu.findInSelectedScope")
	rightClickProjectTreePath(t, h, p, "sub")
	if !h.hasPopupItem(findLabel) {
		t.Fatalf("project tree batch menu missing %q", findLabel)
	}
	h.popupClick(findLabel)
	h.settleChain()

	if !h.app.chrome.isOpen(catalogIndex[itemFind]) {
		t.Fatal("Find tool window did not open after Find in Selected Scope")
	}
	if n := countPerformed(log, "workspace.search.openInScope"); n != 1 {
		t.Fatalf("workspace.search.openInScope log count = %d, want 1", n)
	}
	if h.app.searchView.scopeMode != "custom" {
		t.Fatalf("scopeMode = %q, want custom", h.app.searchView.scopeMode)
	}
	if got := h.app.searchView.scope.Text(); got != "a.txt, sub" {
		t.Fatalf("scope field = %q, want %q", got, "a.txt, sub")
	}

	h.app.searchView.query.SetText("needle")
	h.app.invalidator.Invalidate()
	h.settleChain()
	awaitStateWithin(t, h, 10*time.Second, "scoped project search results and counts", func() bool {
		return !p.search.loading && !p.search.running && p.search.countCancel == nil &&
			len(p.search.matches) == 3 && p.search.counts != nil && p.search.counts.Occurrences == 3 && p.search.counts.Files == 3
	})
	wantPaths := []string{"a.txt", "sub/b.txt", "sub/nested/d.txt"}
	if got := searchMatchPaths(p.search.matches); !slices.Equal(got, wantPaths) {
		t.Fatalf("scoped search matched paths = %v, want %v", got, wantPaths)
	}

	// Replace preview from the same view must honor the same selected ScopePaths.
	h.app.previewProjectReplace(p, p.search.want, "found")
	awaitStateWithin(t, h, 10*time.Second, "scoped replace preview", func() bool {
		return p.replace.open && !p.replace.loading
	})
	replacePaths := make([]string, 0, len(p.replace.files))
	for _, f := range p.replace.files {
		replacePaths = append(replacePaths, f.Path)
	}
	slices.Sort(replacePaths)
	if !slices.Equal(replacePaths, wantPaths) {
		t.Fatalf("scoped replace preview paths = %v, want %v", replacePaths, wantPaths)
	}
	h.app.closeProjectReplace(p)

	// Editing the custom scope text switches back to ScopeExpression.
	h.app.searchView.scope.SetText("other")
	h.app.invalidator.Invalidate()
	h.settleChain()
	awaitStateWithin(t, h, 10*time.Second, "edited ScopeExpression search results", func() bool {
		return !p.search.loading && !p.search.running && len(p.search.matches) == 1
	})
	if got := searchMatchPaths(p.search.matches); !slices.Equal(got, []string{"other/c.txt"}) {
		t.Fatalf("edited scope matched paths = %v, want [other/c.txt]", got)
	}

	// Switching scopeMode back to project searches all 4 files again.
	h.app.searchView.scopeMode = "project"
	h.app.invalidator.Invalidate()
	h.settleChain()
	awaitStateWithin(t, h, 10*time.Second, "project-wide search results", func() bool {
		return !p.search.loading && !p.search.running && len(p.search.matches) == 4
	})
	wantAll := []string{"a.txt", "other/c.txt", "sub/b.txt", "sub/nested/d.txt"}
	if got := searchMatchPaths(p.search.matches); !slices.Equal(got, wantAll) {
		t.Fatalf("project-wide search matched paths = %v, want %v", got, wantAll)
	}
}

func TestProjectTreeBatchMenuFindInSelectedScopePreservesSpecialPathCharacters(t *testing.T) {
	root := t.TempDir()
	for rel, content := range map[string]string{
		"a,b.txt":     "marker in comma file\n",
		"!bang.txt":   "marker in bang file\n",
		"outside.txt": "marker outside\n",
	} {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	log := &treeRecordingLog{}
	h.app.logSink = log
	t.Cleanup(func() { h.app.logSink = nil })
	h.app.searchView.delay = 0
	p := h.openTree(t, root)

	h.app.treeModifiedClick(p, p.tree.find("!bang.txt"), ui.Primary)
	h.app.treeModifiedClick(p, p.tree.find("a,b.txt"), ui.Primary)
	h.settle()

	rightClickProjectTreePath(t, h, p, "a,b.txt")
	h.popupClick(h.shared("desktop.contextMenu.findInSelectedScope"))
	h.settleChain()

	h.app.searchView.query.SetText("marker")
	h.app.invalidator.Invalidate()
	h.settleChain()
	awaitStateWithin(t, h, 10*time.Second, "special-character scoped search", func() bool {
		return !p.search.loading && !p.search.running && len(p.search.matches) == 2
	})
	want := []string{"!bang.txt", "a,b.txt"}
	if got := searchMatchPaths(p.search.matches); !slices.Equal(got, want) {
		t.Fatalf("special-character scoped search matched = %v, want %v", got, want)
	}

	// Wildcards ('*', '?') also stay verbatim in ScopePaths until the user edits the scope field.
	h.app.openFindInFilesInScope(p, []string{"dir/*glob?.txt", "!dir/a,b.txt"}, false)
	if expr, key := h.app.searchView.activeScope(); expr != "" || key != "dir/*glob?.txt\x00!dir/a,b.txt" {
		t.Fatalf("activeScope for wildcards = (%q, %q), want verbatim ScopePaths key", expr, key)
	}
	h.app.searchView.scope.SetText("dir/*.go")
	if expr, key := h.app.searchView.activeScope(); expr != "dir/*.go" || key != "" {
		t.Fatalf("activeScope after manual edit = (%q, %q), want ScopeExpression fallback", expr, key)
	}
}

func TestProjectTreeBatchMenuCommitFilesStagesSelectedAndOpensCommit(t *testing.T) {
	dir := newTestRepository(t)
	writeTreeFiles(t, dir, "a.txt", "sub/b.txt", "outside.txt")
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-m", "second")
	writeTreeFiles(t, dir, "a.txt", "sub/b.txt", "sub/c.txt", "outside.txt")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("modified a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "b.txt"), []byte("staged part of b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "sub/b.txt")
	if err := os.WriteFile(filepath.Join(dir, "sub", "b.txt"), []byte("modified b again\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "outside.txt"), []byte("modified outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	log := &treeRecordingLog{}
	h.app.logSink = log
	t.Cleanup(func() { h.app.logSink = nil })
	p := h.openTree(t, dir)
	h.settleUntil("initial git status", func() bool {
		return p.git.loaded && p.git.isRepository() && len(p.git.status.Changes) >= 4
	})

	h.app.treeModifiedClick(p, p.tree.find("a.txt"), ui.Primary)
	h.app.treeModifiedClick(p, p.tree.find("sub"), ui.Primary)
	h.settle()

	rightClickProjectTreePath(t, h, p, "sub")
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	commitLabel := i18n.SharedFormat(h.app.language(), "desktop.contextMenu.commitFiles", map[string]string{"count": "3"})
	hit, ok := h.popupHitEntry(commitLabel)
	if !ok || hit.Disabled {
		t.Fatalf("Git batch menu %q hit = (%v, %+v), want enabled", commitLabel, ok, hit)
	}

	h.click(center(hit.Bounds))
	h.settleUntil("batch staging and status reload", func() bool {
		return !p.commit.stagingActive() &&
			gitRun(t, dir, "diff", "--cached", "--name-only") == "a.txt\nsub/b.txt\nsub/c.txt" &&
			gitRun(t, dir, "diff", "--name-only") == "outside.txt"
	})
	if n := countPerformed(log, "git.contextMenu.commitFiles"); n != 1 {
		t.Fatalf("git.contextMenu.commitFiles log count = %d, want 1", n)
	}

	if !h.app.chrome.isOpen(catalogIndex[itemCommit]) || h.app.layout.commitTab != commitTabChanges {
		t.Fatalf("Commit tool window state = (open=%v tab=%v), want open on Changes",
			h.app.chrome.isOpen(catalogIndex[itemCommit]), h.app.layout.commitTab)
	}
	if err := h.driver.Type("batch commit message"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := p.commit.message(); got != "batch commit message" {
		t.Fatalf("commit message after Commit N Files = %q, want focused input to receive %q", got, "batch commit message")
	}
	if got := gitRun(t, dir, "diff", "--cached", "--name-only"); got != "a.txt\nsub/b.txt\nsub/c.txt" {
		t.Fatalf("staged files = %q, want a.txt, sub/b.txt, sub/c.txt only", got)
	}
	if got := gitRun(t, dir, "diff", "--name-only"); !strings.Contains(got, "outside.txt") {
		t.Fatalf("outside.txt unstaged diff = %q, want outside.txt left unstaged", got)
	}
}

func TestProjectTreeBatchMenuCommitSingularAndAlreadyStagedBehavior(t *testing.T) {
	dir := newTestRepository(t)
	writeTreeFiles(t, dir, "clean.txt", "dirty.txt", "staged.txt", "outside.txt")
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-m", "second")
	if err := os.WriteFile(filepath.Join(dir, "dirty.txt"), []byte("dirty\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "staged.txt"), []byte("staged\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "outside.txt"), []byte("outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "staged.txt", "outside.txt")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openTree(t, dir)
	h.settleUntil("initial git status", func() bool {
		return p.git.loaded && p.git.isRepository() && len(p.git.status.Changes) >= 3
	})

	// Singular label for 1 changed file among 2 marked tree items (clean.txt + dirty.txt).
	h.app.treeModifiedClick(p, p.tree.find("clean.txt"), ui.Primary)
	h.app.treeModifiedClick(p, p.tree.find("dirty.txt"), ui.Primary)
	h.settle()
	rightClickProjectTreePath(t, h, p, "dirty.txt")
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	singular := h.shared("desktop.contextMenu.commitFile")
	if !h.hasPopupItem(singular) {
		t.Fatalf("Git batch menu missing singular %q", singular)
	}
	h.popupClick(singular)
	h.settleUntil("singular commit staging completed", func() bool {
		return !p.commit.stagingActive() && gitRun(t, dir, "diff", "--cached", "--name-only") == "dirty.txt\noutside.txt\nstaged.txt"
	})
	h.settle()

	// Re-open the Project tool window before continuing with tree batch menu checks.
	if !h.app.chrome.isOpen(catalogIndex[itemProject]) {
		h.click(center(h.button(itemProject)))
	}
	h.app.reduceTreeSelection(p, core.ChooseRow("dirty.txt"))
	h.app.treeModifiedClick(p, p.tree.find("staged.txt"), ui.Primary)
	h.settle()
	if got := len(p.tree.batchTargets()); got != 2 {
		t.Fatalf("batchTargets after selecting dirty.txt and staged.txt = %d, want 2", got)
	}

	// When all selected files are already staged, Commit N Files keeps them staged (never unstages).
	rightClickProjectTreePath(t, h, p, "staged.txt")
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	twoLabel := i18n.SharedFormat(h.app.language(), "desktop.contextMenu.commitFiles", map[string]string{"count": "2"})
	if !h.hasPopupItem(twoLabel) {
		t.Fatalf("Git batch menu missing %q", twoLabel)
	}
	h.popupClick(twoLabel)
	h.settleChain()
	if got := gitRun(t, dir, "diff", "--cached", "--name-only"); got != "dirty.txt\noutside.txt\nstaged.txt" {
		t.Fatalf("already-staged Commit N Files changed index to %q", got)
	}

	// Disabled while commit is busy.
	if !h.app.chrome.isOpen(catalogIndex[itemProject]) {
		h.click(center(h.button(itemProject)))
	}
	p.commit.busy = true
	h.settle()
	rightClickProjectTreePath(t, h, p, "staged.txt")
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	hit, ok := h.popupHitEntry(twoLabel)
	if !ok || !hit.Disabled {
		t.Fatalf("busy state %q hit = (%v, %+v), want disabled", twoLabel, ok, hit)
	}
	p.commit.busy = false

	// Unstageable non-staged entries (e.g. directory summary without toggleable staging) are filtered out.
	filtered := committableBatchChanges([]core.GitChange{
		{Path: "dir/", CanToggleStaging: false, Staged: false},
		{Path: "keep.txt", CanToggleStaging: false, Staged: true},
	})
	if len(filtered) != 1 || filtered[0].Path != "keep.txt" {
		t.Fatalf("committableBatchChanges = %+v, want only staged keep.txt", filtered)
	}
}

func TestProjectTreeBatchMenuGitStageAndUnstageDisabledWhileCommitBusy(t *testing.T) {
	dir := newTestRepository(t)
	writeTreeFiles(t, dir, "dirty.txt", "staged.txt")
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-m", "second")
	if err := os.WriteFile(filepath.Join(dir, "dirty.txt"), []byte("dirty\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "staged.txt"), []byte("staged\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "staged.txt")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	log := &treeRecordingLog{}
	h.app.logSink = log
	t.Cleanup(func() { h.app.logSink = nil })
	p := h.openTree(t, dir)
	h.settleUntil("initial git status", func() bool {
		return p.git.loaded && p.git.isRepository() && len(p.git.status.Changes) >= 2
	})

	h.app.treeModifiedClick(p, p.tree.find("dirty.txt"), ui.Primary)
	h.app.treeModifiedClick(p, p.tree.find("staged.txt"), ui.Primary)
	h.settle()

	commitLabel := i18n.SharedFormat(h.app.language(), "desktop.contextMenu.commitFiles", map[string]string{"count": "2"})
	stageLabel := h.shared("git.diff.stage")
	unstageLabel := h.shared("git.diff.unstage")
	gitMenuLabel := h.shared("desktop.files.gitSubmenu")

	p.commit.busy = true
	h.settle()
	rightClickProjectTreePath(t, h, p, "staged.txt")
	h.popupClick(gitMenuLabel)
	for _, label := range []string{commitLabel, stageLabel, unstageLabel} {
		hit, ok := h.popupHitEntry(label)
		if !ok || !hit.Disabled {
			t.Fatalf("busy state %q hit = (%v, %+v), want disabled", label, ok, hit)
		}
	}

	// Clicking disabled Stage/Unstage must neither emit performed logs nor alter the index.
	stageHit, _ := h.popupHitEntry(stageLabel)
	h.click(center(stageHit.Bounds))
	unstageHit, _ := h.popupHitEntry(unstageLabel)
	h.click(center(unstageHit.Bounds))
	h.settleChain()
	if n := countPerformed(log, "git.stageAll"); n != 0 {
		t.Fatalf("git.stageAll log count while busy = %d, want 0", n)
	}
	if n := countPerformed(log, "git.unstageAll"); n != 0 {
		t.Fatalf("git.unstageAll log count while busy = %d, want 0", n)
	}
	if got := gitRun(t, dir, "diff", "--cached", "--name-only"); got != "staged.txt" {
		t.Fatalf("staged files while busy = %q, want staged.txt only", got)
	}

	for range 2 {
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
	}
	h.settle()

	p.commit.busy = false
	h.settle()
	rightClickProjectTreePath(t, h, p, "staged.txt")
	h.popupClick(gitMenuLabel)
	for _, label := range []string{commitLabel, stageLabel, unstageLabel} {
		hit, ok := h.popupHitEntry(label)
		if !ok || hit.Disabled {
			t.Fatalf("idle state %q hit = (%v, %+v), want enabled", label, ok, hit)
		}
	}

	stageHit, _ = h.popupHitEntry(stageLabel)
	h.click(center(stageHit.Bounds))
	h.settleUntil("batch stage completed", func() bool {
		return !p.commit.stagingActive() && gitRun(t, dir, "diff", "--cached", "--name-only") == "dirty.txt\nstaged.txt"
	})
	if n := countPerformed(log, "git.stageAll"); n != 1 {
		t.Fatalf("git.stageAll log count = %d, want 1", n)
	}

	rightClickProjectTreePath(t, h, p, "staged.txt")
	h.popupClick(gitMenuLabel)
	if h.hasPopupItem(stageLabel) {
		t.Fatalf("fully staged batch menu unexpectedly shows %q", stageLabel)
	}
	unstageHit, ok := h.popupHitEntry(unstageLabel)
	if !ok || unstageHit.Disabled {
		t.Fatalf("fully staged batch menu %q hit = (%v, %+v), want enabled", unstageLabel, ok, unstageHit)
	}
	h.click(center(unstageHit.Bounds))
	h.settleUntil("batch unstage completed", func() bool {
		return !p.commit.stagingActive() && gitRun(t, dir, "diff", "--cached", "--name-only") == ""
	})
	if n := countPerformed(log, "git.unstageAll"); n != 1 {
		t.Fatalf("git.unstageAll log count = %d, want 1", n)
	}
}

func TestProjectTreeBatchMenuGitHidesStageAndLeadingSeparatorForNonToggleableChanges(t *testing.T) {
	requireTestGit(t)
	base := t.TempDir()
	upstream := filepath.Join(base, "upstream-submod")
	initNestedTestRepo(t, upstream, "submod.txt", "initial submod")
	gitRun(t, upstream, "checkout", "--", "submod.txt")

	parent := filepath.Join(base, "parent")
	initNestedTestRepo(t, parent, "clean.txt", "initial parent")
	gitRun(t, parent, "checkout", "--", "clean.txt")
	gitRun(t, parent, "-c", "protocol.file.allow=always", "submodule", "add", "-q", upstream, "submod")
	gitRun(t, parent, "commit", "-m", "add submodule")
	if err := os.WriteFile(filepath.Join(parent, "submod", "submod.txt"), []byte("dirty submod\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openTree(t, parent)
	h.settleUntil("submodule git status", func() bool {
		return p.git.loaded && p.git.isRepository() && len(p.git.status.Changes) == 1
	})
	only := p.git.status.Changes[0]
	if only.Staged || only.CanToggleStaging {
		t.Fatalf("submodule change = %+v, want !Staged && !CanToggleStaging", only)
	}

	h.app.treeModifiedClick(p, p.tree.find("clean.txt"), ui.Primary)
	h.app.treeModifiedClick(p, p.tree.find("submod"), ui.Primary)
	h.settle()

	rightClickProjectTreePath(t, h, p, "submod")
	h.popupClick(h.shared("desktop.files.gitSubmenu"))

	rollbackLabel := h.shared("git.rollback")
	moveLabel := h.shared("native.moveToChangeList")
	wantItems := []string{rollbackLabel, moveLabel}
	if got := h.topMenuItems(); !slices.Equal(got, wantItems) {
		t.Fatalf("Git submenu items for !Staged && !CanToggleStaging = %q, want %q", got, wantItems)
	}

	rollbackHit, ok := h.popupHitEntry(rollbackLabel)
	if !ok {
		t.Fatalf("missing %q hit", rollbackLabel)
	}
	moveHit, ok := h.popupHitEntry(moveLabel)
	if !ok {
		t.Fatalf("missing %q hit", moveLabel)
	}
	var submenuBounds gfx.Rect
	foundContainer := false
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Role == gfx.RoleMenu && hit.Layer == rollbackHit.Layer {
			submenuBounds = hit.Bounds
			foundContainer = true
			break
		}
	}
	if !foundContainer {
		t.Fatalf("missing RoleMenu container hit on submenu layer %d", rollbackHit.Layer)
	}
	topInset := rollbackHit.Bounds.Y - submenuBounds.Y
	bottomInset := (submenuBounds.Y + submenuBounds.Height) - (moveHit.Bounds.Y + moveHit.Bounds.Height)
	if topInset != bottomInset {
		t.Fatalf("unexpected leading separator space above Rollback: topInset=%v bottomInset=%v (menu=%+v rollback=%+v move=%+v)",
			topInset, bottomInset, submenuBounds, rollbackHit.Bounds, moveHit.Bounds)
	}

	// Dismiss open menus before checking staged non-toggleable entry.
	for range 2 {
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
	}
	h.settle()

	// A staged non-toggleable entry can be committed, so Commit 1 File… and the separator above
	// Rollback stay visible, while Stage and Unstage are both omitted.
	p.git.status.Changes = []core.GitChange{{Path: "submod", Staged: true, CanToggleStaging: false}}
	rightClickProjectTreePath(t, h, p, "submod")
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	commitOneLabel := h.shared("desktop.contextMenu.commitFile")
	wantStagedItems := []string{commitOneLabel, rollbackLabel, moveLabel}
	if got := h.topMenuItems(); !slices.Equal(got, wantStagedItems) {
		t.Fatalf("Git submenu items for Staged && !CanToggleStaging = %q, want %q", got, wantStagedItems)
	}
	commitHit, ok := h.popupHitEntry(commitOneLabel)
	if !ok {
		t.Fatalf("missing %q hit", commitOneLabel)
	}
	rollbackHit, ok = h.popupHitEntry(rollbackLabel)
	if !ok {
		t.Fatalf("missing %q hit", rollbackLabel)
	}
	if gap := rollbackHit.Bounds.Y - (commitHit.Bounds.Y + commitHit.Bounds.Height); gap <= 0 {
		t.Fatalf("missing separator gap between %q and %q: gap=%v", commitOneLabel, rollbackLabel, gap)
	}

	if got := stagingPaths([]core.GitChange{
		{Path: "submod", CanToggleStaging: false, Staged: false, Worktree: true},
		{Path: "keep.txt", CanToggleStaging: false, Staged: true},
		{Path: "staged.txt", CanToggleStaging: true, Staged: true, Worktree: false},
	}); len(got) != 0 {
		t.Fatalf("stagingPaths with no stageable entries = %v, want empty", got)
	}
	if got, want := stagingPaths([]core.GitChange{
		{Path: "partly.txt", CanToggleStaging: true, Staged: true, Worktree: true},
		{Path: "new.txt", OriginalPath: "old.txt", CanToggleStaging: true, Staged: false, Worktree: true},
	}), []string{"partly.txt", "old.txt", "new.txt"}; !slices.Equal(got, want) {
		t.Fatalf("stagingPaths = %v, want %v", got, want)
	}
}
