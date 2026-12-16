package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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

	// Favorite local branch "gamma" and tag "v1.0".
	h.logRefMenu("gamma")
	h.click(center(h.popupHit(requireSharedText(t, h, "desktop.branch.addToFavorites"))))
	h.logRefMenu("v1.0")
	h.click(center(h.popupHit(requireSharedText(t, h, "desktop.branch.addToFavorites"))))
	h.await("favorites persisted before rename/delete", func() bool {
		_, err := os.Stat(filepath.Join(prefsDir, "branch-organization.json"))
		return err == nil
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

	// Turn Show Only Favorites ON in Git Log -> both deleted favorites were pruned, so empty message appears.
	h.click(center(h.hitLabeled(h.app.text.Git.BranchSettings)))
	h.click(center(h.popupHit(requireSharedText(t, h, "desktop.branch.favoritesOnly"))))
	h.settle()
	if !h.shows(requireSharedText(t, h, "desktop.branch.noFavorites")) {
		t.Fatal("deleted favorites were not pruned from branch organization")
	}
}

func TestBranchOrganizationPersistenceBoundsAndRecovery(t *testing.T) {
	prefs, _ := newBranchOrgTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Sequence guard drops out-of-order older save.
	root := filepath.Join(t.TempDir(), "repo")
	newerSeq := nextBranchOrgSeq()
	olderSeq := newerSeq - 1
	now := time.Unix(2000, 0)
	if _, saveErr := saveBranchOrganization(ctx, prefs, root, branchOrgPrefs{
		favorites:     map[string]bool{"refs/heads/newer": true},
		groupByPrefix: true,
	}, now, newerSeq); saveErr != nil {
		t.Fatalf("newer saveBranchOrganization: %v", saveErr)
	}
	if _, saveErr := saveBranchOrganization(ctx, prefs, root, branchOrgPrefs{
		favorites:     map[string]bool{"refs/heads/stale": true},
		groupByPrefix: false,
	}, now.Add(-time.Second), olderSeq); saveErr != nil {
		t.Fatalf("older saveBranchOrganization: %v", saveErr)
	}
	loaded, err := loadBranchOrganization(prefs, root)
	if err != nil {
		t.Fatalf("loadBranchOrganization: %v", err)
	}
	if !loaded.favorites["refs/heads/newer"] || loaded.favorites["refs/heads/stale"] || !loaded.groupByPrefix {
		t.Fatalf("stale sequence overwrote newer state: %+v", loaded)
	}

	// 2. Per-repository favorite limit and repository count cap prune deterministically.
	manyFavs := make(map[string]bool, branchOrgMaxFavoritesPerRepo+5)
	for i := 0; i < branchOrgMaxFavoritesPerRepo+5; i++ {
		manyFavs["refs/heads/branch-"+strconv.Itoa(i)] = true
	}
	if _, saveErr := saveBranchOrganization(ctx, prefs, root, branchOrgPrefs{
		favorites:     manyFavs,
		groupByPrefix: true,
	}, now.Add(time.Second), nextBranchOrgSeq()); saveErr != nil {
		t.Fatalf("save manyFavs: %v", saveErr)
	}
	capped, err := loadBranchOrganization(prefs, root)
	if err != nil {
		t.Fatalf("load capped favorites: %v", err)
	}
	if len(capped.favorites) != branchOrgMaxFavoritesPerRepo {
		t.Fatalf("favorites len = %d, want %d", len(capped.favorites), branchOrgMaxFavoritesPerRepo)
	}

	for i := 0; i < branchOrgMaxRepos+4; i++ {
		repo := filepath.Join(t.TempDir(), "repo-"+strconv.Itoa(i))
		if _, saveErr := saveBranchOrganization(ctx, prefs, repo, branchOrgPrefs{
			favorites:     map[string]bool{"refs/heads/main": true},
			groupByPrefix: true,
		}, now.Add(time.Duration(i+10)*time.Second), nextBranchOrgSeq()); saveErr != nil {
			t.Fatalf("save repo %d: %v", i, saveErr)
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
