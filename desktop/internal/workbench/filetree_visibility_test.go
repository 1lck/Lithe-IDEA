package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// makeNestedWorktreeRepo creates a real Git repository with a linked worktree checked out
// inside `.claude/worktrees/feature-a`, `.git/info/exclude` ignoring `.claude/worktrees/`,
// plus metadata-hidden `.lithe/config.json` and `.DS_Store`.
func makeNestedWorktreeRepo(t *testing.T) (repoRoot, worktreePath string) {
	t.Helper()
	repoRoot = newTestRepository(t)
	writeTreeFiles(t, repoRoot,
		"src/main.go",
		".claude/settings.local.json",
		".lithe/config.json",
		".DS_Store",
	)
	gitRun(t, repoRoot, "add", "src/main.go")
	gitRun(t, repoRoot, "commit", "-m", "initial")

	worktreePath = filepath.Join(repoRoot, ".claude", "worktrees", "feature-a")
	if err := os.MkdirAll(filepath.Dir(worktreePath), 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repoRoot, "worktree", "add", "-b", "feat/nested-tree", worktreePath)
	writeTreeFiles(t, worktreePath, "src/feature.go")
	if err := os.WriteFile(filepath.Join(repoRoot, ".git", "info", "exclude"), []byte(".claude/worktrees/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return repoRoot, worktreePath
}

// Nested linked Git worktrees stay browsable in place with a distinct worktree presentation,
// hide their internal `.git` pointer by default, and offer "Open Worktree in New Tab" from
// the project tree context menu.
func TestProjectTreeShowsNestedWorktreesAndOpensInNewTab(t *testing.T) {
	repoRoot, worktreePath := makeNestedWorktreeRepo(t)
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	t.Cleanup(func() { h.disposeTabs() })
	p := h.openTree(t, repoRoot)

	// Default view hides .git, .lithe and .DS_Store, while keeping .claude browsable.
	if p.tree.find(".git") != nil || p.tree.find(".lithe") != nil || p.tree.find(".DS_Store") != nil {
		t.Fatalf("metadata entries leaked into default tree: git=%v lithe=%v ds=%v",
			p.tree.find(".git") != nil, p.tree.find(".lithe") != nil, p.tree.find(".DS_Store") != nil)
	}
	claude := p.tree.find(".claude")
	if claude == nil {
		t.Fatal(".claude missing from default tree")
	}
	h.app.toggleFolder(p, claude)
	awaitStateWithin(t, h, 8*time.Second, ".claude/worktrees listed", func() bool {
		return treeIdle(p) && p.tree.find(".claude/worktrees") != nil
	})
	wtContainer := p.tree.find(".claude/worktrees")
	h.app.toggleFolder(p, wtContainer)
	awaitStateWithin(t, h, 8*time.Second, "nested worktree feature-a listed and styled", func() bool {
		n := p.tree.find(".claude/worktrees/feature-a")
		entry, ok := p.indexing.presentation[".claude/worktrees/feature-a"]
		return treeIdle(p) && !p.tree.rowsDirty && n != nil && n.nestedWorktree && n.autoExcluded &&
			ok && entry.Role == "worktree" && entry.Source == "worktree" && entry.Icon == "worktree" && entry.Tag == "worktree" && entry.Excluded
	})

	// Expanding the nested worktree browses its files in place while keeping its `.git` file hidden.
	wtNode := p.tree.find(".claude/worktrees/feature-a")
	h.app.toggleFolder(p, wtNode)
	awaitStateWithin(t, h, 8*time.Second, "nested worktree children listed", func() bool {
		return treeIdle(p) && p.tree.find(".claude/worktrees/feature-a/src") != nil
	})
	if p.tree.find(".claude/worktrees/feature-a/.git") != nil {
		t.Fatal("nested worktree .git pointer should remain hidden by default")
	}
	wtSrc := p.tree.find(".claude/worktrees/feature-a/src")
	h.app.toggleFolder(p, wtSrc)
	awaitStateWithin(t, h, 8*time.Second, "nested worktree file listed", func() bool {
		return treeIdle(p) && p.tree.find(".claude/worktrees/feature-a/src/feature.go") != nil
	})

	// Right-clicking the nested worktree offers "Open Worktree in New Tab" and opens it in a new tab.
	h.rightClickNamed("feature-a")
	h.popupClick(h.shared("desktop.files.openWorktreeInNewTab"))
	settleTabsUntil(h, "nested worktree to open in a new tab", func() bool {
		active := h.app.sessions.active
		if active == nil || active == h.app || active.project == nil {
			return false
		}
		got, err1 := filepath.EvalSymlinks(active.project.root)
		want, err2 := filepath.EvalSymlinks(worktreePath)
		return err1 == nil && err2 == nil && got == want
	})
}

// The Project tree's View Options menu independently controls excluded directories (on by
// default) and metadata-hidden files/directories (off by default).
func TestProjectTreeViewOptionsToggleExcludedAndHidden(t *testing.T) {
	repoRoot, _ := makeNestedWorktreeRepo(t)
	writeTreeFiles(t, repoRoot, ".worktrees/scratch/a.txt", "manual-excluded/b.txt")

	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, repoRoot)
	h.await("indexing loaded", func() bool { return p.indexing.loaded })
	h.app.excludeFromSearch(p, "manual-excluded", false)
	awaitStateWithin(t, h, 8*time.Second, "manual exclusion applied", func() bool {
		entry, ok := p.indexing.presentation["manual-excluded"]
		return ok && entry.Excluded && p.tree.find(".worktrees") != nil
	})
	if !h.app.showExcludedDirectories() || h.app.showHiddenFiles() {
		t.Fatalf("default options: showExcluded=%v showHidden=%v", h.app.showExcludedDirectories(), h.app.showHiddenFiles())
	}

	// Turn OFF Show Excluded Directories through the View Options menu.
	h.click(center(h.treeAction(treeActionOptions).Bounds))
	h.popupClick(h.shared("desktop.files.showExcludedDirectories"))
	awaitStateWithin(t, h, 8*time.Second, "excluded directories hidden", func() bool {
		return treeIdle(p) && !h.app.showExcludedDirectories() &&
			p.tree.find("manual-excluded") == nil &&
			p.tree.find(".worktrees") == nil &&
			p.tree.find("src") != nil
	})

	// Turn ON Show Hidden Files while Show Excluded Directories remains OFF: metadata appears,
	// excluded directories stay hidden.
	h.click(center(h.treeAction(treeActionOptions).Bounds))
	h.popupClick(h.shared("desktop.files.showHiddenFiles"))
	awaitStateWithin(t, h, 8*time.Second, "hidden metadata shown independently", func() bool {
		gitNode := p.tree.find(".git")
		litheNode := p.tree.find(".lithe")
		dsNode := p.tree.find(".DS_Store")
		return treeIdle(p) && h.app.showHiddenFiles() &&
			gitNode != nil && gitNode.hidden &&
			litheNode != nil && litheNode.hidden &&
			dsNode != nil && dsNode.hidden &&
			p.tree.find("manual-excluded") == nil &&
			p.tree.find(".worktrees") == nil
	})

	// Expanding a hidden metadata folder lists its contents as hidden.
	h.app.toggleFolder(p, p.tree.find(".lithe"))
	awaitStateWithin(t, h, 8*time.Second, ".lithe contents listed", func() bool {
		cfg := p.tree.find(".lithe/config.json")
		return treeIdle(p) && cfg != nil && cfg.hidden
	})

	// Turn Show Excluded Directories back ON and Show Hidden Files back OFF.
	h.click(center(h.treeAction(treeActionOptions).Bounds))
	h.popupClick(h.shared("desktop.files.showExcludedDirectories"))
	awaitStateWithin(t, h, 8*time.Second, "excluded directories restored", func() bool {
		return treeIdle(p) && h.app.showExcludedDirectories() &&
			p.tree.find("manual-excluded") != nil &&
			p.tree.find(".worktrees") != nil
	})
	h.click(center(h.treeAction(treeActionOptions).Bounds))
	h.popupClick(h.shared("desktop.files.showHiddenFiles"))
	awaitStateWithin(t, h, 8*time.Second, "hidden metadata hidden again", func() bool {
		return treeIdle(p) && !h.app.showHiddenFiles() &&
			p.tree.find(".git") == nil &&
			p.tree.find(".lithe") == nil &&
			p.tree.find(".DS_Store") == nil
	})
}
