package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

func branchOrganizationTestRepo(t *testing.T) string {
	t.Helper()
	dir := newTestRepository(t)
	gitRun(t, dir, "commit", "-am", "second")
	gitRun(t, dir, "remote", "add", "origin", t.TempDir())
	gitRun(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitRun(t, dir, "update-ref", "refs/remotes/origin/z-team/feature", "HEAD")
	// More than 5 local branches ensure recent references (limit 5) do not already prioritize zebra/*.
	for _, name := range []string{"alpha", "beta-1", "beta-2", "beta-3", "gamma", "zebra/task-1", "zebra/task-2"} {
		gitRun(t, dir, "branch", name)
	}
	gitRun(t, dir, "tag", "v1.0")
	gitRun(t, dir, "tag", "release/v2.0")
	return dir
}

func newBranchOrgTestStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return store.At(dir), dir
}

func requireSharedText(t *testing.T, h *harness, key string) string {
	t.Helper()
	text := i18n.Shared(h.app.language(), key)
	if text == "" {
		t.Fatalf("shared i18n key %q is not defined", key)
	}
	return text
}

func logVisibleRefLabels(h *harness) []string {
	labels := make([]string, 0, len(h.app.logView.refItems))
	for _, r := range h.app.logView.refItems {
		labels = append(labels, r.label)
	}
	return labels
}

func nodeIndex(nodes []core.ReferenceTreeNode, name string) int {
	return slices.IndexFunc(nodes, func(n core.ReferenceTreeNode) bool { return n.Name == name })
}

func assertNodeBefore(t *testing.T, nodes []core.ReferenceTreeNode, first, second string) {
	t.Helper()
	i := nodeIndex(nodes, first)
	j := nodeIndex(nodes, second)
	if i < 0 || j < 0 {
		t.Fatalf("missing nodes (%q=%d, %q=%d) in %+v", first, i, second, j, nodes)
	}
	if i >= j {
		t.Fatalf("node %q (index %d) is not before %q (index %d)", first, i, second, j)
	}
}

func assertChildOrder(t *testing.T, nodes []core.ReferenceTreeNode, folderName, wantFirst, wantSecond string) {
	t.Helper()
	idx := slices.IndexFunc(nodes, func(n core.ReferenceTreeNode) bool { return n.Name == folderName && n.Reference == nil })
	if idx < 0 {
		t.Fatalf("folder %q missing from nodes %+v", folderName, nodes)
	}
	children := nodes[idx].Children
	if len(children) < 2 || children[0].Name != wantFirst || children[1].Name != wantSecond {
		t.Fatalf("folder %q children = %+v, want [%q, %q, ...]", folderName, children, wantFirst, wantSecond)
	}
}

func TestBranchOrganizationFavoritePrioritizesAndPersists(t *testing.T) {
	dir := branchOrganizationTestRepo(t)
	prefs, prefsDir := newBranchOrgTestStore(t)
	h := newHarnessWithOptions(t, Options{
		Kernel:    gitKernel{core.NewClient()},
		Store:     prefs,
		Languages: []string{"en-US"},
	})
	h.open(dir)
	h.settle()

	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("branch popup loaded", func() bool { return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading })

	// Before pinning, unprioritized leaf "gamma" sorts before unprioritized folder "zebra".
	assertNodeBefore(t, h.app.branch.sections[0].nodes, "gamma", "zebra")

	// Fold Recent and expand zebra folder to target zebra/task-2.
	h.click(center(h.popupHit(h.app.text.Branch.Recent)))
	h.click(center(h.popupHit("zebra")))
	h.click(center(h.branchRow("zebra/task-2")))

	addFav := requireSharedText(t, h, "desktop.branch.addToFavorites")
	h.click(center(h.popupHit(addFav)))
	h.await("zebra/task-2 persisted and prioritized", func() bool {
		nodes := h.app.branch.sections[0].nodes
		zIdx, gIdx := nodeIndex(nodes, "zebra"), nodeIndex(nodes, "gamma")
		return zIdx >= 0 && gIdx >= 0 && zIdx < gIdx
	})
	if !h.app.branch.open || h.app.branch.menu != "" {
		t.Fatalf("after adding favorite: popup open=%v menu=%q, want popup open and row menu closed", h.app.branch.open, h.app.branch.menu)
	}
	assertChildOrder(t, h.app.branch.sections[0].nodes, "zebra", "task-2", "task-1")

	favoritesHeading := requireSharedText(t, h, "desktop.branch.favorites")
	if !h.shows(favoritesHeading) {
		t.Fatalf("branch popup does not display %q section after adding favorite", favoritesHeading)
	}

	// Wait until branch-organization.json is saved, then reopen in a fresh harness.
	h.await("branch-organization.json saved", func() bool {
		_, err := os.Stat(filepath.Join(prefsDir, "branch-organization.json"))
		return err == nil
	})
	h.settle()

	h2 := newHarnessWithOptions(t, Options{
		Kernel:    gitKernel{core.NewClient()},
		Store:     store.At(prefsDir),
		Languages: []string{"en-US"},
	})
	h2.open(dir)
	h2.settle()
	h2.click(center(h2.hitLabeled(h2.app.text.Title.BranchMenu)))
	h2.await("reopened branch popup loaded", func() bool { return h2.app.branch.open && h2.app.branch.loaded && !h2.app.branch.loading })
	assertNodeBefore(t, h2.app.branch.sections[0].nodes, "zebra", "gamma")
	assertChildOrder(t, h2.app.branch.sections[0].nodes, "zebra", "task-2", "task-1")
	if !h2.shows(favoritesHeading) {
		t.Fatalf("reopened branch popup lost %q section", favoritesHeading)
	}

	// Unfavorite zebra/task-2 from the Favorites row menu and verify natural order returns.
	h2.click(center(h2.branchRow("zebra/task-2")))
	removeFav := requireSharedText(t, h2, "desktop.branch.removeFromFavorites")
	h2.click(center(h2.popupHit(removeFav)))
	h2.await("zebra/task-2 unpinned", func() bool {
		nodes := h2.app.branch.sections[0].nodes
		zIdx, gIdx := nodeIndex(nodes, "zebra"), nodeIndex(nodes, "gamma")
		return zIdx >= 0 && gIdx >= 0 && gIdx < zIdx
	})
	if h2.shows(favoritesHeading) {
		t.Fatalf("branch popup still shows %q after removing last favorite", favoritesHeading)
	}
}

func TestBranchOrganizationGroupByPrefixAndFavoritesOnly(t *testing.T) {
	dir := branchOrganizationTestRepo(t)
	prefs, _ := newBranchOrgTestStore(t)
	h := newHarnessWithOptions(t, Options{
		Kernel:    gitKernel{core.NewClient()},
		Store:     prefs,
		Languages: []string{"en-US"},
	})
	p := h.openLog(t, dir)

	// Toggle Show Only Favorites on when empty -> localized empty state.
	settingsBtn := h.hitLabeled(h.app.text.Git.BranchSettings)
	h.click(center(settingsBtn))
	favOnlyLabel := requireSharedText(t, h, "desktop.branch.favoritesOnly")
	groupLabel := requireSharedText(t, h, "desktop.branch.groupByPrefix")
	h.click(center(h.popupHit(favOnlyLabel)))
	h.settle()

	noFavs := requireSharedText(t, h, "desktop.branch.noFavorites")
	if !h.shows(noFavs) {
		t.Fatalf("log reference pane does not show %q when favorites filter is empty", noFavs)
	}

	// Turn Show Only Favorites back off and turn Group by Prefix off -> flat short names without folders.
	h.click(center(h.hitLabeled(h.app.text.Git.BranchSettings)))
	h.click(center(h.popupHit(favOnlyLabel)))
	h.settle()
	h.click(center(h.hitLabeled(h.app.text.Git.BranchSettings)))
	h.click(center(h.popupHit(groupLabel)))
	h.settle()

	labels := logVisibleRefLabels(h)
	if !slices.Contains(labels, "zebra/task-1") || !slices.Contains(labels, "zebra/task-2") {
		t.Fatalf("ungrouped log labels = %q, want flat zebra/task-1 and zebra/task-2", labels)
	}
	if slices.Contains(labels, "zebra") {
		t.Fatalf("ungrouped log labels still contain folder row %q: %q", "zebra", labels)
	}

	// Open Branch Popup and verify Group by Prefix persisted as off (flat rows), plus Favorites-only filter.
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("branch popup loaded", func() bool { return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading })

	// Flat local rows show zebra/task-2 directly without expanding zebra folder.
	h.branchRow("zebra/task-2")

	// Pin zebra/task-2 and tag release/v2.0 via Branch Popup (fold Recent/Local first so Tags sits in viewport).
	h.click(center(h.branchRow("zebra/task-2")))
	h.click(center(h.popupHit(requireSharedText(t, h, "desktop.branch.addToFavorites"))))
	h.settle()
	h.click(center(h.popupHit(h.app.text.Branch.Recent)))
	h.click(center(h.popupHit(h.app.text.Branch.Local)))
	h.settle()
	h.click(center(h.branchRow("release/v2.0")))
	h.click(center(h.popupHit(requireSharedText(t, h, "desktop.branch.addToFavorites"))))
	h.await("two favorites applied", func() bool {
		nodes := h.app.branch.sections[0].nodes
		zIdx, gIdx := nodeIndex(nodes, "zebra"), nodeIndex(nodes, "gamma")
		return zIdx >= 0 && gIdx >= 0 && zIdx < gIdx
	})

	// Turn Group by Prefix back ON in Branch Popup, then toggle Show Only Favorites ON.
	h.click(center(h.popupHit(groupLabel)))
	h.click(center(h.popupHit(favOnlyLabel)))
	h.settle()

	// Non-favorite "gamma" must be filtered out while favorited folders "zebra"/"release" and rows remain visible.
	hasMenuItem := func(name string) bool {
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Role == gfx.RoleMenuItem && hit.Label == name {
				return true
			}
		}
		return false
	}
	hasFolderButton := func(name string) bool {
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Role == gfx.RoleButton && hit.Label == name {
				return true
			}
		}
		return false
	}
	if hasMenuItem("gamma") {
		t.Fatal("favorites-only branch popup still shows non-favorite gamma")
	}
	if !hasFolderButton("zebra") || !hasFolderButton("release") {
		t.Fatal("grouped favorites-only branch popup is missing prefix folders zebra/release")
	}
	if !hasMenuItem("zebra/task-2") {
		t.Fatal("favorites-only branch popup does not show favorite zebra/task-2")
	}
	if !hasMenuItem("release/v2.0") {
		t.Fatal("favorites-only branch popup does not show favorite tag release/v2.0")
	}

	// Search inside favorites-only mode narrows to matching favorites only.
	h.typeInto(h.app.text.Branch.Search, func() {}, "v2.0")
	if hasMenuItem("zebra/task-2") || !hasMenuItem("release/v2.0") {
		t.Fatalf("search inside favorites-only failed: zebra/task-2=%v release/v2.0=%v", hasMenuItem("zebra/task-2"), hasMenuItem("release/v2.0"))
	}

	// Clear search, close popup, and enable Show Only Favorites in Git Log as well.
	h.app.branch.search.SetText("")
	h.key(gfx.KeyEscape)
	h.click(center(h.hitLabeled(h.app.text.Git.BranchSettings)))
	h.click(center(h.popupHit(favOnlyLabel)))
	h.settle()
	labels = logVisibleRefLabels(h)
	if slices.Contains(labels, "gamma") || !slices.Contains(labels, "task-2") || !slices.Contains(labels, "v2.0") {
		t.Fatalf("favorites-only log labels = %q, want task-2 and v2.0 without gamma", labels)
	}
	_ = p
}

func TestBranchOrganizationSyncsBetweenPopupLogAndMultiRepo(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alphaDir := filepath.Join(parent, "alpha")
	betaDir := filepath.Join(parent, "beta")
	for _, name := range []string{"a-first", "b-1", "b-2", "b-3", "m-mid", "z-pinned"} {
		gitRun(t, alphaDir, "branch", name)
		gitRun(t, betaDir, "branch", name)
	}

	h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
	p := h.openWorkspaceFolder(parent)
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h.app.layout.gitTab = gitTabLog
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.click(center(h.button(itemGit)))
	}
	h.await("multi-repo log and nested refs ready", func() bool {
		return !p.log.loading && len(p.log.sections[0].refs) > 0 && len(p.nested.references) > 0
	})

	// Pin z-pinned in alpha via Git Log context menu.
	h.logRefMenu("z-pinned")
	h.click(center(h.popupHit(requireSharedText(t, h, "desktop.branch.addToFavorites"))))
	h.await("alpha log reprojected with z-pinned prioritized", func() bool {
		nodes := p.log.sections[0].nodes
		zIdx, mIdx := nodeIndex(nodes, "z-pinned"), nodeIndex(nodes, "m-mid")
		return zIdx >= 0 && mIdx >= 0 && zIdx < mIdx
	})

	// Beta's nested references must remain unaffected (m-mid before z-pinned).
	betaID := repositoryID(t, p, "beta")
	assertNodeBefore(t, p.nested.references[betaID].sections[0].nodes, "m-mid", "z-pinned")

	// Opening Branch Popup -> alpha subpanel must already reflect z-pinned prioritized without re-pinning.
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("workspace popup open", func() bool { return h.app.branch.open })
	alphaRow := h.popupHit(i18n.SharedFormat(h.app.language(), "desktop.branch.repositoryPanel", map[string]string{"repository": "alpha", "branch": "main"}))
	h.click(center(alphaRow))
	h.await("alpha branch subpanel loaded", func() bool { return h.app.branch.repoOpen && h.app.branch.loaded && !h.app.branch.loading })
	assertNodeBefore(t, h.app.branch.sections[0].nodes, "z-pinned", "m-mid")

	// Toggle z-pinned in alpha's subpanel (highest layer, distinct from Common Branches) -> alpha's Git Log must immediately follow.
	var zRow gfx.Rect
	var zLayer uint16
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Role == gfx.RoleMenuItem && hit.Label == "z-pinned" && (zRow.Width == 0 || hit.Layer > zLayer) {
			zRow, zLayer = hit.Bounds, hit.Layer
		}
	}
	if zRow.Width == 0 {
		t.Fatal("alpha subpanel has no z-pinned row")
	}
	h.click(center(zRow))
	h.click(center(h.popupHit(requireSharedText(t, h, "desktop.branch.removeFromFavorites"))))
	h.await("alpha log reprojected back to natural order", func() bool {
		nodes := p.log.sections[0].nodes
		zIdx, mIdx := nodeIndex(nodes, "z-pinned"), nodeIndex(nodes, "m-mid")
		return zIdx >= 0 && mIdx >= 0 && mIdx < zIdx
	})
}

func TestBranchOrganizationRenameAndDeleteCleanup(t *testing.T) {
	dir := branchOrganizationTestRepo(t)
	remoteDir := t.TempDir()
	gitRun(t, remoteDir, "init", "--bare")
	gitRun(t, dir, "remote", "set-url", "origin", remoteDir)
	gitRun(t, dir, "push", "origin", "HEAD:refs/heads/remote-fav")
	gitRun(t, dir, "fetch", "origin")
	// Switch to gamma so renaming exercises the active-branch Core path before switching back to delete it.
	gitRun(t, dir, "switch", "gamma")
	prefs, prefsDir := newBranchOrgTestStore(t)
	h := newHarnessWithOptions(t, Options{
		Kernel:    gitKernel{core.NewClient()},
		Store:     prefs,
		Languages: []string{"en-US"},
	})
	p := h.openLog(t, dir)
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Favorite local branch "gamma", tag "v1.0", and remote branch "origin/remote-fav".
	h.logRefMenu("gamma")
	h.click(center(h.popupHit(requireSharedText(t, h, "desktop.branch.addToFavorites"))))
	h.logRefMenu("v1.0")
	h.click(center(h.popupHit(requireSharedText(t, h, "desktop.branch.addToFavorites"))))
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("branch popup loaded for remote favorite", func() bool { return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading })
	h.click(center(h.popupHit(h.app.text.Branch.Recent)))
	h.click(center(h.popupHit(h.app.text.Branch.Local)))
	h.click(center(h.popupHit("origin")))
	h.click(center(h.branchRow("origin/remote-fav")))
	h.click(center(h.popupHit(requireSharedText(t, h, "desktop.branch.addToFavorites"))))
	h.click(center(h.popupHit(h.app.text.Branch.Recent)))
	h.click(center(h.popupHit(h.app.text.Branch.Local)))
	h.key(gfx.KeyEscape)
	h.await("favorites persisted before rename/delete", func() bool {
		loaded, loadErr := loadBranchOrganization(prefs, dir)
		return loadErr == nil && loaded.favorites["refs/heads/gamma"] && loaded.favorites["refs/tags/v1.0"] && loaded.favorites["refs/remotes/origin/remote-fav"]
	})
	h.settle()

	// Rename checked-out branch "gamma" -> "renamed-gamma" via Git Log ref menu.
	h.logRefMenu("gamma")
	h.click(center(h.popupHit(h.app.text.Branch.Rename)))
	h.typeInto(h.app.text.Branch.BranchName, func() { h.app.branch.name.SetText("") }, "renamed-gamma")
	h.click(center(h.popupHit(h.app.text.Branch.RenameButton)))
	h.await("branch renamed and favorite migrated", func() bool {
		_, ok := p.log.findReference("refs/heads/renamed-gamma")
		return !h.app.branch.busy && !p.log.loading && ok
	})

	// Open Branch Popup, verify "renamed-gamma" is present & still favorited, then check out "main" before deleting it.
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("branch popup loaded after rename", func() bool { return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading })
	if !h.shows("renamed-gamma") || !h.app.branchFavorite(p, dir, "refs/heads/renamed-gamma") {
		t.Fatal("renamed branch missing or favorite not migrated")
	}
	h.click(center(h.branchRow("main")))
	h.click(center(h.popupHit(h.app.text.Branch.Checkout)))
	h.await("checked out main before deleting renamed-gamma", func() bool {
		return !h.app.branch.busy && currentBranch(t, dir) == "main"
	})
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("branch popup reloaded on main", func() bool { return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading })

	// Delete renamed-gamma and tag v1.0.
	h.click(center(h.branchRow("renamed-gamma")))
	h.click(center(h.popupHit(h.app.text.Branch.Delete)))
	h.click(center(h.popupHit(h.app.text.Branch.DeleteButton)))
	h.await("renamed-gamma deleted", func() bool {
		return !h.app.branch.busy && !p.log.loading && gitRun(t, dir, "branch", "--list", "renamed-gamma") == ""
	})
	if h.app.branch.open {
		h.key(gfx.KeyEscape)
	}
	h.app.layout.gitTab = gitTabLog
	h.app.invalidator.Invalidate()
	h.settle()

	h.logRefMenu("v1.0")
	h.click(center(h.popupHit(h.app.text.Branch.Delete)))
	h.click(center(h.popupHit(requireSharedText(t, h, "desktop.tags.delete"))))
	h.await("tag v1.0 deleted", func() bool {
		return !h.app.branch.busy && !p.log.loading && gitRun(t, dir, "tag", "--list", "v1.0") == ""
	})

	// Delete remote branch "origin/remote-fav" via Branch Popup and confirm favorite pruned.
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("branch popup loaded for remote delete", func() bool { return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading })
	h.click(center(h.branchRow("origin/remote-fav")))
	h.click(center(h.popupHit(h.app.text.Branch.Delete)))
	h.click(center(h.popupHit(h.app.text.Branch.DeleteButton)))
	h.await("remote branch deleted and favorite pruned", func() bool {
		loaded, loadErr := loadBranchOrganization(prefs, dir)
		return !h.app.branch.busy && !h.app.branch.loading && loadErr == nil &&
			gitRun(t, dir, "branch", "-r", "--list", "origin/remote-fav") == "" &&
			!loaded.favorites["refs/remotes/origin/remote-fav"]
	})
	if h.app.branch.open {
		h.key(gfx.KeyEscape)
	}
	h.app.layout.gitTab = gitTabLog
	h.app.invalidator.Invalidate()
	h.settle()

	// Turn Show Only Favorites ON in Git Log -> all deleted favorites were pruned, so empty message appears.
	_ = prefsDir
	h.click(center(h.hitLabeled(h.app.text.Git.BranchSettings)))
	h.click(center(h.popupHit(requireSharedText(t, h, "desktop.branch.favoritesOnly"))))
	h.settle()
	if !h.shows(requireSharedText(t, h, "desktop.branch.noFavorites")) {
		t.Fatal("deleted favorites were not pruned from branch organization")
	}
}

func seedBranchOrgForTest(t *testing.T, prefs *store.Store, root string, favs []string, groupByPrefix bool, now time.Time) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, full := range favs {
		if loadErr, saveErr := saveBranchOrganizationFavorite(ctx, prefs, root, full, true, now, nextBranchOrgSeq()); loadErr != nil || saveErr != nil {
			t.Fatalf("seed favorite %q: loadErr=%v saveErr=%v", full, loadErr, saveErr)
		}
	}
	if !groupByPrefix {
		if loadErr, saveErr := saveBranchOrganizationGroupByPrefix(ctx, prefs, root, false, now, nextBranchOrgSeq()); loadErr != nil || saveErr != nil {
			t.Fatalf("seed groupByPrefix: loadErr=%v saveErr=%v", loadErr, saveErr)
		}
	}
}

func TestBranchOrganizationPersistenceBoundsAndRecovery(t *testing.T) {
	prefs, _ := newBranchOrgTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Sequence guards drop out-of-order older favorite and groupByPrefix writes.
	root := filepath.Join(t.TempDir(), "repo")
	olderFavSeq := nextBranchOrgSeq()
	newerFavSeq := nextBranchOrgSeq()
	olderGroupSeq := nextBranchOrgSeq()
	newerGroupSeq := nextBranchOrgSeq()
	now := time.Unix(2000, 0)
	if _, saveErr := saveBranchOrganizationFavorite(ctx, prefs, root, "refs/heads/newer", true, now, newerFavSeq); saveErr != nil {
		t.Fatalf("newer favorite save: %v", saveErr)
	}
	if _, saveErr := saveBranchOrganizationFavorite(ctx, prefs, root, "refs/heads/newer", false, now.Add(-time.Second), olderFavSeq); saveErr != nil {
		t.Fatalf("older favorite save: %v", saveErr)
	}
	if _, saveErr := saveBranchOrganizationGroupByPrefix(ctx, prefs, root, false, now, newerGroupSeq); saveErr != nil {
		t.Fatalf("newer groupByPrefix save: %v", saveErr)
	}
	if _, saveErr := saveBranchOrganizationGroupByPrefix(ctx, prefs, root, true, now.Add(-time.Second), olderGroupSeq); saveErr != nil {
		t.Fatalf("older groupByPrefix save: %v", saveErr)
	}
	loaded, err := loadBranchOrganization(prefs, root)
	if err != nil {
		t.Fatalf("loadBranchOrganization: %v", err)
	}
	if !loaded.favorites["refs/heads/newer"] || loaded.groupByPrefix {
		t.Fatalf("stale sequence overwrote newer state: %+v", loaded)
	}

	// 2. Per-repository favorite limit rejects exceeding entries and repository count cap prunes oldest entries.
	atLimit := make([]string, branchOrgMaxFavoritesPerRepo)
	for i := 0; i < branchOrgMaxFavoritesPerRepo; i++ {
		atLimit[i] = "refs/heads/branch-" + strconv.Itoa(i)
	}
	seedAll := map[string]savedBranchOrganization{
		root: {Favorites: atLimit, UpdatedAt: now.Add(time.Second)},
	}
	for i := 0; i < branchOrgMaxRepos-1; i++ {
		repo := filepath.Join(t.TempDir(), "repo-"+strconv.Itoa(i))
		grouped := false
		seedAll[repo] = savedBranchOrganization{GroupByPrefix: &grouped, UpdatedAt: now.Add(time.Duration(i+10) * time.Second)}
	}
	if err := prefs.Save(branchOrgFile, seedAll); err != nil {
		t.Fatalf("seed bounds file: %v", err)
	}
	if _, saveErr := saveBranchOrganizationFavorite(ctx, prefs, root, "refs/heads/branch-overflow", true, now.Add(2*time.Second), nextBranchOrgSeq()); saveErr != nil {
		t.Fatalf("overflow saveBranchOrganizationFavorite: %v", saveErr)
	}
	capped, err := loadBranchOrganization(prefs, root)
	if err != nil {
		t.Fatalf("load capped favorites: %v", err)
	}
	if len(capped.favorites) != branchOrgMaxFavoritesPerRepo || capped.favorites["refs/heads/branch-overflow"] {
		t.Fatalf("favorites len = %d overflow=%v, want %d without overflow", len(capped.favorites), capped.favorites["refs/heads/branch-overflow"], branchOrgMaxFavoritesPerRepo)
	}

	for i := 0; i < 4; i++ {
		repo := filepath.Join(t.TempDir(), "extra-repo-"+strconv.Itoa(i))
		if _, saveErr := saveBranchOrganizationGroupByPrefix(ctx, prefs, repo, false, now.Add(time.Duration(branchOrgMaxRepos+i+20)*time.Second), nextBranchOrgSeq()); saveErr != nil {
			t.Fatalf("save extra repo %d: %v", i, saveErr)
		}
	}
	var stored map[string]savedBranchOrganization
	if found, loadErr := prefs.Load(branchOrgFile, &stored); loadErr != nil || !found {
		t.Fatalf("Load branch-organization.json failed: found=%v err=%v", found, loadErr)
	}
	if len(stored) != branchOrgMaxRepos {
		t.Fatalf("stored repo count = %d, want %d", len(stored), branchOrgMaxRepos)
	}

	// 3. Corrupted JSON falls back cleanly to defaults and records background_failed + action surface.
	dir := branchOrganizationTestRepo(t)
	corruptPrefs, corruptDir := newBranchOrgTestStore(t)
	if writeErr := os.WriteFile(filepath.Join(corruptDir, branchOrgFile), []byte("{corrupt"), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:    gitKernel{core.NewClient()},
		Store:     corruptPrefs,
		Languages: []string{"en-US"},
	})
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	h.openLog(t, dir)
	h.settle()

	var sawLoadFail bool
	logger.mu.Lock()
	for _, ev := range logger.events {
		if ev.Event == backgroundFailedEvent && ev.Level == core.LevelWarn && ev.Fields["operation"] == "branch_organization_load" {
			sawLoadFail = true
		}
	}
	logger.mu.Unlock()
	if !sawLoadFail {
		t.Fatal("expected backgroundFailed(branch_organization_load) when branch-organization.json is corrupt")
	}

	resetRecordedLog(logger)
	h.logRefMenu("gamma")
	h.click(center(h.popupHit(requireSharedText(t, h, "desktop.branch.addToFavorites"))))
	h.settle()
	if actions := recordedPerformedActions(logger); !slices.Contains(actions, [2]string{"git.branch.favorite", string(surfaceContextMenu)}) {
		t.Fatalf("performed actions = %v, want git.branch.favorite on context_menu", actions)
	}
}

type failingGitRefsKernel struct {
	Kernel
}

func (k failingGitRefsKernel) GitReferences(ctx context.Context, root string) (core.GitReferences, error) {
	return core.GitReferences{}, errors.New("simulated git references failure")
}

type gatedGitRefsKernel struct {
	Kernel
	mu      sync.Mutex
	started chan struct{}
	release chan struct{}
	failErr error
}

func (k *gatedGitRefsKernel) arm(started, release chan struct{}, failErr error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.started = started
	k.release = release
	k.failErr = failErr
}

func (k *gatedGitRefsKernel) GitReferences(ctx context.Context, root string) (core.GitReferences, error) {
	k.mu.Lock()
	started, release, failErr := k.started, k.release, k.failErr
	k.mu.Unlock()
	if started != nil {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return core.GitReferences{}, ctx.Err()
		}
	}
	if failErr != nil {
		return core.GitReferences{}, failErr
	}
	return k.Kernel.GitReferences(ctx, root)
}

func TestBranchOrganizationPreservesDiskFavoritesAcrossEarlyToggleAndGitFailure(t *testing.T) {
	dir := branchOrganizationTestRepo(t)
	prefs, _ := newBranchOrgTestStore(t)
	now := time.Unix(3000, 0)

	// Pre-seed disk favorites before opening the project.
	seedBranchOrgForTest(t, prefs, dir, []string{"refs/heads/gamma"}, true, now)

	// Part A: When GitReferences fails on initial log load, disk branch-organization prefs still populate
	// and toggling Group by Prefix preserves disk favorites instead of wiping them with defaultBranchOrgPrefs.
	h := newHarnessWithOptions(t, Options{
		Kernel:    failingGitRefsKernel{gitKernel{core.NewClient()}},
		Store:     prefs,
		Languages: []string{"en-US"},
	})
	p := h.openLog(t, dir)
	h.settle()
	if !h.app.branchFavorite(p, dir, "refs/heads/gamma") {
		t.Fatal("disk favorite missing after failed initial GitReferences read")
	}
	h.click(center(h.hitLabeled(h.app.text.Git.BranchSettings)))
	h.click(center(h.popupHit(requireSharedText(t, h, "desktop.branch.groupByPrefix"))))
	h.settle()

	afterFailureToggle, err := loadBranchOrganization(prefs, dir)
	if err != nil {
		t.Fatalf("load after git failure toggle: %v", err)
	}
	if !afterFailureToggle.favorites["refs/heads/gamma"] || afterFailureToggle.groupByPrefix {
		t.Fatalf("disk prefs corrupted after toggle following Git failure: %+v", afterFailureToggle)
	}

	// Part B: Toggling Group by Prefix before initial background load completes neither wipes disk
	// favorites nor prevents the landing load from populating favorites into memory.
	prefs2, _ := newBranchOrgTestStore(t)
	seedBranchOrgForTest(t, prefs2, dir, []string{"refs/heads/gamma"}, true, now)
	h2 := newHarnessWithOptions(t, Options{
		Kernel:    gitKernel{core.NewClient()},
		Store:     prefs2,
		Languages: []string{"en-US"},
	})
	p2 := h2.openLog(t, dir)
	h2.settle()
	h2.app.branchOrg = nil
	h2.app.branchOrgGen = nil
	h2.app.branchOrgProjectGen = nil
	plan := h2.app.prepareBranchOrgRead(p2, dir)
	diskLoaded, loadErr := plan.loadFavorites()
	if loadErr != nil {
		t.Fatalf("plan.loadFavorites: %v", loadErr)
	}
	// Simulate early Group by Prefix toggle before plan lands.
	h2.app.toggleBranchGroupByPrefix(p2, dir, surfaceButton)
	h2.settle()
	h2.app.applyLoadedBranchOrganization(p2, dir, diskLoaded, loadErr, plan)
	if !h2.app.branchFavorite(p2, dir, "refs/heads/gamma") || h2.app.branchGroupByPrefix(p2, dir) {
		t.Fatalf("early toggle + late load merged wrongly: fav=%v group=%v", h2.app.branchFavorite(p2, dir, "refs/heads/gamma"), h2.app.branchGroupByPrefix(p2, dir))
	}
	reloaded, err := loadBranchOrganization(prefs2, dir)
	if err != nil || !reloaded.favorites["refs/heads/gamma"] || reloaded.groupByPrefix {
		t.Fatalf("early toggle overwrote disk prefs: err=%v reloaded=%+v", err, reloaded)
	}

	// Part C: Concurrent favorite change while loadLogWithReferenceFailure is in-flight reprojects the
	// newly landed refs (instead of stale/empty refs before load) and failed loads never resurrect stale sections.
	prefs3, _ := newBranchOrgTestStore(t)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	gated := &gatedGitRefsKernel{Kernel: gitKernel{core.NewClient()}}
	h3 := newHarnessWithOptions(t, Options{
		Kernel:    gated,
		Store:     prefs3,
		Languages: []string{"en-US"},
	})
	h3.open(dir)
	p3 := h3.app.project
	gated.arm(started, release, nil)
	h3.app.layout.gitTab = gitTabLog
	h3.app.loadLog(p3)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for in-flight GitReferences")
	}
	h3.app.toggleBranchFavorite(p3, dir, core.GitReference{FullName: "refs/heads/zebra/task-2", ShortName: "zebra/task-2", Kind: "local"}, surfaceContextMenu)
	close(release)
	h3.await("in-flight log load finishes with newly landed refs reprojected", func() bool {
		if p3.log.loading || p3.log.err != nil {
			return false
		}
		nodes := p3.log.sections[0].nodes
		zIdx, gIdx := nodeIndex(nodes, "zebra"), nodeIndex(nodes, "gamma")
		return zIdx >= 0 && gIdx >= 0 && zIdx < gIdx
	})

	// Failed subsequent reload after in-flight favorite change leaves sections cleared, not resurrected.
	failStarted := make(chan struct{}, 1)
	failRelease := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-failRelease:
		default:
			close(failRelease)
		}
	})
	gated.arm(failStarted, failRelease, errors.New("reload failed"))
	h3.app.loadLog(p3)
	select {
	case <-failStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for gated reload GitReferences")
	}
	h3.app.toggleBranchFavorite(p3, dir, core.GitReference{FullName: "refs/heads/gamma", ShortName: "gamma", Kind: "local"}, surfaceContextMenu)
	close(failRelease)
	h3.await("failed reload settles without stale sections", func() bool {
		return !p3.log.loading && p3.log.err != nil
	})
	h3.settle()
	if len(p3.log.sections[0].refs) != 0 || len(p3.log.sections[0].nodes) != 0 {
		t.Fatalf("failed reload resurrected stale sections: %+v", p3.log.sections[0])
	}
}

func TestBranchOrganizationBusyGatingAndConcurrencyOrdering(t *testing.T) {
	dir := branchOrganizationTestRepo(t)
	prefs, _ := newBranchOrgTestStore(t)
	h := newHarnessWithOptions(t, Options{
		Kernel:    gitKernel{core.NewClient()},
		Store:     prefs,
		Languages: []string{"en-US"},
	})
	p := h.openLog(t, dir)
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h.settle()

	findTopHit := func(role gfx.Role, label string) gfx.Hit {
		var found gfx.Hit
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Role == role && hit.Label == label && (found.Label == "" || hit.Layer > found.Layer) {
				found = hit
			}
		}
		if found.Label == "" {
			t.Fatalf("missing hit (%v, %q)", role, label)
		}
		return found
	}

	// 1. Busy state disables Git Log ref-menu Favorite action & Branch Settings Group by Prefix,
	// as well as Branch Popup toolbar Group by Prefix & row-menu Favorite action.
	h.app.branch.busy = true
	t.Cleanup(func() {
		h.app.branch.busy = false
		p.log.sync.busy = false
	})
	h.logRefMenu("gamma")
	if hit := findTopHit(gfx.RoleMenuItem, requireSharedText(t, h, "desktop.branch.addToFavorites")); !hit.Disabled {
		t.Fatal("Git Log ref menu favorite item should be disabled while branch.busy is true")
	}
	h.key(gfx.KeyEscape)
	h.click(center(h.hitLabeled(h.app.text.Git.BranchSettings)))
	if hit := findTopHit(gfx.RoleMenuItem, requireSharedText(t, h, "desktop.branch.groupByPrefix")); !hit.Disabled {
		t.Fatal("Branch Settings Group by Prefix should be disabled while branch.busy is true")
	}
	h.key(gfx.KeyEscape)

	h.app.branch.busy = false
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("branch popup loaded for busy check", func() bool { return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading })
	p.log.sync.busy = true
	h.app.invalidator.Invalidate()
	h.settle()
	if hit := findTopHit(gfx.RoleButton, requireSharedText(t, h, "desktop.branch.groupByPrefix")); !hit.Disabled {
		t.Fatal("Branch Popup Group by Prefix toggle should be disabled while sync.busy is true")
	}
	h.click(center(h.branchRow("alpha")))
	if hit := findTopHit(gfx.RoleMenuItem, requireSharedText(t, h, "desktop.branch.addToFavorites")); !hit.Disabled {
		t.Fatal("Branch Popup row favorite item should be disabled while sync.busy is true")
	}
	p.log.sync.busy = false
	h.key(gfx.KeyEscape)

	// 2. Atomic delta writers + pre-assigned op sequences avoid clobbering across concurrent operations:
	// - delete/prune starting before a later favorite add on a different branch must not drop the added branch;
	// - stale favorite add on a branch starting before rename/delete must not resurrect old name on disk.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pDir, _ := newBranchOrgTestStore(t)
	now := time.Unix(4000, 0)
	repo := filepath.Join(t.TempDir(), "concurrent-repo")

	seedSeq := nextBranchOrgSeq()
	if _, saveErr := saveBranchOrganizationFavorite(ctx, pDir, repo, "refs/heads/keep", true, now, seedSeq); saveErr != nil {
		t.Fatalf("seed keep: %v", saveErr)
	}
	staleAddOldSeq := nextBranchOrgSeq()
	pruneSeq := nextBranchOrgSeq()
	addOtherSeq := nextBranchOrgSeq()
	renameSeq := nextBranchOrgSeq()

	// Later add on "added" lands BEFORE earlier prune of "keep": prune must keep "added" intact.
	if _, saveErr := saveBranchOrganizationFavorite(ctx, pDir, repo, "refs/heads/added", true, now.Add(time.Second), addOtherSeq); saveErr != nil {
		t.Fatalf("save added: %v", saveErr)
	}
	if _, saveErr := pruneBranchOrganizationFavorites(ctx, pDir, repo, []string{"refs/heads/keep"}, now.Add(2*time.Second), pruneSeq); saveErr != nil {
		t.Fatalf("prune keep: %v", saveErr)
	}
	// Rename old -> renamed (with ensureNew=true), then deliver staleAddOldSeq afterward: old must not resurrect.
	if _, saveErr := renameBranchOrganizationFavorite(ctx, pDir, repo, "refs/heads/old", "refs/heads/renamed", now.Add(3*time.Second), renameSeq, true); saveErr != nil {
		t.Fatalf("rename old -> renamed: %v", saveErr)
	}
	if _, saveErr := saveBranchOrganizationFavorite(ctx, pDir, repo, "refs/heads/old", true, now, staleAddOldSeq); saveErr != nil {
		t.Fatalf("stale add old: %v", saveErr)
	}

	got, loadErr := loadBranchOrganization(pDir, repo)
	if loadErr != nil {
		t.Fatalf("load concurrent repo: %v", loadErr)
	}
	if got.favorites["refs/heads/keep"] || !got.favorites["refs/heads/added"] || got.favorites["refs/heads/old"] || !got.favorites["refs/heads/renamed"] {
		t.Fatalf("concurrent delta/sequence state incorrect: %+v", got.favorites)
	}
}
