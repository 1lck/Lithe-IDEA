package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const linkedRootsManifest = `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.linked-roots",
  "displayName": "Linked Roots Fixture",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"buildSystems": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["process.build"],
  "activationEvents": ["onBuildSystem:fixture-linked"],
  "languages": [],
  "buildSystems": [{
    "id": "fixture-linked",
    "displayName": "Fixture Build",
    "detection": {"markers": ["fixture.build"], "nesting": "outermost"},
    "invocation": {"executables": [{"kind": "command", "command": "fixture-build"}]},
    "tasks": [{"id": "build", "displayName": "Fixture Task", "group": "build", "scopes": ["workspace", "project"], "arguments": ["build"]}]
  }]
}`

func openLinkedRootsProject(t *testing.T, files ...string) (*harness, *project, string, string) {
	t.Helper()
	storeDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(storeDir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	preferences := store.At(storeDir)
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, "dev.lithe.test.linked-roots", "1.0.0")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(linkedRootsManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pluginstate.New(preferences).SetEnabled("dev.lithe.test.linked-roots", true); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeTreeFiles(t, root, files...)
	h := newHarnessWithOptions(t, Options{
		Kernel:       &testKernel{Client: core.NewClient()},
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        preferences,
		Languages:    []string{"en-US"},
	})
	h.open(root)
	p := h.app.project
	if p == nil {
		t.Fatal("the project did not open")
	}
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	h.awaitBuildDetection(p)
	h.settle()
	return h, p, root, pluginRoot
}

func expandProjectTreeFolders(t *testing.T, h *harness, p *project, folders ...string) {
	t.Helper()
	for _, rel := range folders {
		node := p.tree.find(rel)
		if node == nil {
			t.Fatalf("project tree folder %q not found", rel)
		}
		if !node.expanded {
			h.app.toggleFolder(p, node)
		}
		awaitDocumentState(t, h, func() bool { return node.listed && node.expanded })
		h.settle()
	}
}

func projectTreeRowBounds(t *testing.T, h *harness, p *project, relPath string) gfx.Rect {
	t.Helper()
	for _, hit := range h.driver.Snapshot().Hits {
		if ref, ok := p.tree.rowRefs[hit.ID]; ok && ref.path == relPath {
			return hit.Bounds
		}
	}
	t.Fatalf("project tree row %q was not painted", relPath)
	return gfx.Rect{}
}

// buildWindowLabelBounds is where value is painted outside the project tree's rows, whose
// compact folder rows can show the same path, such as nested/sub.
func buildWindowLabelBounds(h *harness, p *project, value string) gfx.Rect {
	snapshot := h.driver.Snapshot()
	inTreeRow := func(b gfx.Rect) bool {
		x, y := b.X+b.Width/2, b.Y+b.Height/2
		for _, hit := range snapshot.Hits {
			if _, ok := p.tree.rowRefs[hit.ID]; ok && x >= hit.Bounds.X && x < hit.Bounds.Right() && y >= hit.Bounds.Y && y < hit.Bounds.Bottom() {
				return true
			}
		}
		return false
	}
	for _, label := range snapshot.Labels {
		if label.Value == value && !inTreeRow(label.Bounds) {
			return label.Bounds
		}
	}
	return gfx.Rect{}
}

func rightClickProjectTreePath(t *testing.T, h *harness, p *project, relPath string) {
	t.Helper()
	bounds := projectTreeRowBounds(t, h, p, relPath)
	h.rightClickAt(bounds)
}

func TestBuildLinkedRootsAddAndUnlinkFromProjectTreeAndBuildWindow(t *testing.T) {
	h, p, root, pluginRoot := openLinkedRootsProject(t, "fixture.build", "nested/sub/fixture.build", "nested/sub/notes.txt")
	if got := len(p.build.instances); got != 1 || p.build.instances[0].Root != "." {
		t.Fatalf("initial detected instances = %+v, want only root", p.build.instances)
	}

	expandProjectTreeFolders(t, h, p, "nested", "nested/sub")
	addLabel := i18n.SharedFormat(h.app.language(), "desktop.build.addProject", map[string]string{"name": "Fixture Build"})
	unlinkLabel := i18n.SharedFormat(h.app.language(), "desktop.build.unlinkProject", map[string]string{"name": "Fixture Build"})

	// Root marker is already detected, so Add is hidden.
	rightClickProjectTreePath(t, h, p, "fixture.build")
	if h.hasPopupItem(addLabel) || h.hasPopupItem(unlinkLabel) {
		t.Fatalf("root marker should not offer add/unlink actions")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Non-marker file offers neither action.
	rightClickProjectTreePath(t, h, p, "nested/sub/notes.txt")
	if h.hasPopupItem(addLabel) || h.hasPopupItem(unlinkLabel) {
		t.Fatalf("non-marker file should not offer add/unlink actions")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Nested marker hidden by outermost nesting offers "Add as Fixture Build Project".
	rightClickProjectTreePath(t, h, p, "nested/sub/fixture.build")
	if !h.hasPopupItem(addLabel) {
		t.Fatalf("nested marker menu missing %q", addLabel)
	}
	h.click(center(h.popupHit(addLabel)))
	awaitStateWithin(t, h, 10*time.Second, "linked root to be detected", func() bool {
		return !p.build.loading && !p.build.optionSaving && len(p.build.instances) == 2
	})
	h.settle()

	if !h.app.chrome.isOpen(h.app.chrome.index[itemBuild]) {
		t.Fatalf("Build tool window did not open after linking")
	}
	selected := p.selectedBuildInstance()
	if selected == nil || selected.ID != "fixture-linked:nested/sub" || !selected.Linked {
		t.Fatalf("selected build instance = %+v, want linked nested/sub", selected)
	}

	// Reopening the workspace with the same store retains the linked instance.
	reopened := newHarnessWithOptions(t, Options{
		Kernel:       &testKernel{Client: core.NewClient()},
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        h.app.store,
		Languages:    []string{"en-US"},
	})
	reopened.open(root)
	p2 := reopened.app.project
	reopened.awaitBuildDetection(p2)
	if len(p2.build.instances) != 2 || p2.build.instances[1].ID != "fixture-linked:nested/sub" || !p2.build.instances[1].Linked {
		t.Fatalf("reopened instances = %+v, want preserved linked instance", p2.build.instances)
	}

	// Right-clicking the linked instance group row in the Build window unlinks it.
	h.settle()
	detailBounds := buildWindowLabelBounds(h, p, "nested/sub")
	if detailBounds.Width == 0 || detailBounds.Height == 0 {
		t.Fatal("linked instance detail label nested/sub not visible in Build window")
	}
	h.rightClickAt(detailBounds)
	if !h.hasPopupItem(unlinkLabel) {
		t.Fatalf("Build group context menu missing %q", unlinkLabel)
	}
	h.click(center(h.popupHit(unlinkLabel)))
	awaitStateWithin(t, h, 10*time.Second, "linked root to be unlinked", func() bool {
		return !p.build.loading && !p.build.optionSaving && len(p.build.instances) == 1
	})
	if p.build.instances[0].ID != "fixture-linked:." || p.build.instances[0].Linked {
		t.Fatalf("remaining instance = %+v, want unlinked root", p.build.instances[0])
	}
}

func TestBuildLinkedRootsHidesAddWhenModuleAlreadyInOuterModel(t *testing.T) {
	h, p, _, _ := openLinkedRootsProject(t, "fixture.build", "included/fixture.build", "orphan/fixture.build")
	expandProjectTreeFolders(t, h, p, "included")
	expandProjectTreeFolders(t, h, p, "orphan")

	h.app.post(func(a *App) {
		p.build.instances[0].modelLoaded = true
		p.build.instances[0].Model = core.BuildModel{
			Projects: []core.BuildProject{
				{ID: "root", Path: ".", Name: "root"},
				{ID: "included", Path: "included", Name: "included", ParentID: "root"},
			},
		}
	})
	h.settle()

	addLabel := i18n.SharedFormat(h.app.language(), "desktop.build.addProject", map[string]string{"name": "Fixture Build"})

	// A marker whose directory matches an already-loaded module in the outer reactor hides Add.
	rightClickProjectTreePath(t, h, p, "included/fixture.build")
	if h.hasPopupItem(addLabel) {
		t.Fatalf("module already loaded by outer reactor should hide %q", addLabel)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// An unaggregated marker directory still offers Add.
	rightClickProjectTreePath(t, h, p, "orphan/fixture.build")
	if !h.hasPopupItem(addLabel) {
		t.Fatalf("unaggregated nested marker should offer %q", addLabel)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// A non-root multi-module instance also hides Add for modules already loaded in its model
	// (Core reports BuildProject.Path relative to workspace root, not relative to instance.Root).
	h.app.post(func(a *App) {
		p.build.instances = []buildInstance{{
			BuildInstance: core.BuildInstance{
				ID:            "fixture-linked:services/api",
				BuildSystemID: "fixture-linked",
				DisplayName:   "Fixture Build",
				Root:          "services/api",
			},
			modelLoaded: true,
			Model: core.BuildModel{
				Projects: []core.BuildProject{
					{ID: "api", Path: "services/api", Name: "api"},
					{ID: "core", Path: "services/api/core", Name: "core", ParentID: "api"},
				},
			},
		}}
	})
	h.settle()
	if actions := p.build.fileLinkActions("services/api/core/fixture.build"); len(actions) != 0 {
		t.Fatalf("non-root outer module should hide Add on services/api/core, got %+v", actions)
	}
	if actions := p.build.fileLinkActions("services/api/orphan/fixture.build"); len(actions) != 1 || actions[0].unlink {
		t.Fatalf("unaggregated sibling under non-root instance should offer Add, got %+v", actions)
	}
}

func TestBuildLinkedRootsBypassesDeepNestingAndIgnoredPaths(t *testing.T) {
	deep := "a/b/c/d/e/f/g/h/fixture.build"
	hidden := ".hidden/sub/fixture.build"
	h, p, _, _ := openLinkedRootsProject(t, deep, hidden)
	if len(p.build.instances) != 0 {
		t.Fatalf("expected 0 auto-detected instances for deep/hidden markers, got %+v", p.build.instances)
	}

	expandProjectTreeFolders(t, h, p, "a", "a/b", "a/b/c", "a/b/c/d", "a/b/c/d/e", "a/b/c/d/e/f", "a/b/c/d/e/f/g", "a/b/c/d/e/f/g/h")
	addLabel := i18n.SharedFormat(h.app.language(), "desktop.build.addProject", map[string]string{"name": "Fixture Build"})
	rightClickProjectTreePath(t, h, p, deep)
	if !h.hasPopupItem(addLabel) {
		t.Fatalf("8-level nested marker missing %q", addLabel)
	}
	h.click(center(h.popupHit(addLabel)))
	awaitStateWithin(t, h, 10*time.Second, "deep linked root to be detected", func() bool {
		return !p.build.loading && !p.build.optionSaving && len(p.build.instances) == 1
	})
	if p.build.instances[0].ID != "fixture-linked:a/b/c/d/e/f/g/h" {
		t.Fatalf("detected instances = %+v", p.build.instances)
	}

	// Hidden directories can also be linked directly.
	h.app.post(func(a *App) {
		a.editBuildLinkedRoot(p, "fixture-linked", "Fixture Build", ".hidden/sub", core.BuildLinkedRootsActionLink)
	})
	awaitStateWithin(t, h, 10*time.Second, "hidden linked root to be detected", func() bool {
		return !p.build.loading && !p.build.optionSaving && len(p.build.instances) == 2
	})
	var roots []string
	for _, inst := range p.build.instances {
		roots = append(roots, inst.Root)
	}
	if !slices.Equal(roots, []string{".hidden/sub", "a/b/c/d/e/f/g/h"}) {
		t.Fatalf("linked roots = %v", roots)
	}
}

func TestBuildToolbarAddButtonAndPickerValidation(t *testing.T) {
	deep := "a/b/c/d/e/f/g/h/fixture.build"
	h, p, root, _ := openLinkedRootsProject(t, deep, "other/notes.txt")
	if len(p.build.instances) != 0 {
		t.Fatalf("expected 0 auto-detected instances, got %+v", p.build.instances)
	}
	h.app.post(func(a *App) { a.openToolWindow(itemBuild) })
	h.settle()

	addTip := h.shared("desktop.build.addBuildProject")
	// Unrecognized file shows a notice without modifying instances.
	unrecognized := filepath.Join(root, "other", "notes.txt")
	if err := h.driver.QueueOpenFiles([]string{unrecognized}, nil); err != nil {
		t.Fatal(err)
	}
	h.clickNamed(addTip)
	awaitStateWithin(t, h, 5*time.Second, "unrecognized build file notification", func() bool {
		return len(h.app.notifications.list) == 1
	})
	if h.app.notifications.list[0].text != h.shared("desktop.build.unrecognizedBuildFile") {
		t.Fatalf("notification = %q, want %q", h.app.notifications.list[0].text, h.shared("desktop.build.unrecognizedBuildFile"))
	}

	// File outside workspace shows outside-workspace notice.
	outside := filepath.Join(t.TempDir(), "fixture.build")
	if err := os.WriteFile(outside, []byte{}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.QueueOpenFiles([]string{outside}, nil); err != nil {
		t.Fatal(err)
	}
	h.clickNamed(addTip)
	awaitStateWithin(t, h, 5*time.Second, "outside workspace notification", func() bool {
		return len(h.app.notifications.list) == 2
	})
	if h.app.notifications.list[0].text != h.shared("desktop.build.outsideWorkspace") {
		t.Fatalf("notification = %q, want %q", h.app.notifications.list[0].text, h.shared("desktop.build.outsideWorkspace"))
	}

	// Valid deeply nested marker links the root cleanly.
	valid := filepath.Join(root, filepath.FromSlash(deep))
	if err := h.driver.QueueOpenFiles([]string{valid}, nil); err != nil {
		t.Fatal(err)
	}
	h.clickNamed(addTip)
	awaitStateWithin(t, h, 10*time.Second, "picked deep marker to be linked", func() bool {
		return !p.build.loading && !p.build.optionSaving && len(p.build.instances) == 1
	})
	if p.build.instances[0].ID != "fixture-linked:a/b/c/d/e/f/g/h" || !p.build.instances[0].Linked {
		t.Fatalf("picked instance = %+v, want linked deep root", p.build.instances[0])
	}

	// Toolbar + button on the non-empty Build window rejects an already-linked marker.
	h.settle()
	if err := h.driver.QueueOpenFiles([]string{valid}, nil); err != nil {
		t.Fatal(err)
	}
	h.clickNamed(addTip)
	awaitStateWithin(t, h, 5*time.Second, "already linked notification", func() bool {
		return len(h.app.notifications.list) == 3
	})
	if h.app.notifications.list[0].text != h.shared("desktop.build.alreadyLinked") {
		t.Fatalf("notification = %q, want %q", h.app.notifications.list[0].text, h.shared("desktop.build.alreadyLinked"))
	}
}

func TestProjectTreeBatchAddAndUnlinkBuildProjects(t *testing.T) {
	m1 := "nested/mod1/fixture.build"
	m2 := "nested/mod2/fixture.build"
	h, p, _, _ := openLinkedRootsProject(t, "fixture.build", m1, m2)
	expandProjectTreeFolders(t, h, p, "nested", "nested/mod1", "nested/mod2")

	// Mark both nested marker files together.
	h.app.post(func(a *App) {
		a.treeModifiedClick(p, p.tree.find(m1), ui.Primary)
		a.treeModifiedClick(p, p.tree.find(m2), ui.Primary)
	})
	awaitDocumentState(t, h, func() bool { return len(p.tree.batchTargets()) == 2 })
	h.settle()

	addBatchLabel := i18n.SharedFormat(h.app.language(), "desktop.build.addProjectsBatch", map[string]string{"count": "2", "name": "Fixture Build"})
	unlinkBatchLabel := i18n.SharedFormat(h.app.language(), "desktop.build.unlinkProjectsBatch", map[string]string{"count": "2", "name": "Fixture Build"})

	rightClickProjectTreePath(t, h, p, m2)
	if !h.hasPopupItem(addBatchLabel) {
		t.Fatalf("batch context menu missing %q", addBatchLabel)
	}
	h.click(center(h.popupHit(addBatchLabel)))
	awaitStateWithin(t, h, 10*time.Second, "both batch roots to be linked", func() bool {
		return !p.build.loading && !p.build.optionSaving && len(p.build.instances) == 3
	})
	h.settle()

	if got := p.build.localLinkedRoots["fixture-linked"]; !slices.Equal(got, []string{"nested/mod1", "nested/mod2"}) {
		t.Fatalf("localLinkedRoots after batch add = %v", got)
	}

	// Both rows stay marked after batch add, so batch context menu offers Unlink for both.
	if got := len(p.tree.batchTargets()); got != 2 {
		t.Fatalf("batchTargets after add = %d, want 2", got)
	}
	rightClickProjectTreePath(t, h, p, m1)
	if !h.hasPopupItem(unlinkBatchLabel) {
		t.Fatalf("batch context menu missing %q", unlinkBatchLabel)
	}
	h.click(center(h.popupHit(unlinkBatchLabel)))
	awaitStateWithin(t, h, 10*time.Second, "both batch roots to be unlinked", func() bool {
		return !p.build.loading && !p.build.optionSaving && len(p.build.instances) == 1
	})
	if len(p.build.localLinkedRoots) != 0 {
		t.Fatalf("localLinkedRoots after batch unlink = %v, want empty", p.build.localLinkedRoots)
	}
}

func TestRenameAndMoveFolderRelocatesBuildLinkedRoots(t *testing.T) {
	h, p, _, _ := openLinkedRootsProject(t, "nested/group/sub/fixture.build", "archive/keep.txt")
	h.app.post(func(a *App) {
		a.editBuildLinkedRoot(p, "fixture-linked", "Fixture Build", "nested/group/sub", core.BuildLinkedRootsActionLink)
	})
	awaitStateWithin(t, h, 10*time.Second, "initial nested link", func() bool {
		return !p.build.loading && !p.build.optionSaving && len(p.build.instances) == 1
	})

	// Rename ancestor folder "nested/group" -> "nested/renamed".
	expandProjectTreeFolders(t, h, p, "nested")
	h.app.post(func(a *App) {
		a.commitTreeMove(p, "nested/group", "nested/renamed")
	})
	awaitStateWithin(t, h, 10*time.Second, "linked root to relocate after rename", func() bool {
		return !p.build.loading && !p.build.optionSaving &&
			slices.Equal(p.build.localLinkedRoots["fixture-linked"], []string{"nested/renamed/sub"}) &&
			len(p.build.instances) == 1 && p.build.instances[0].Root == "nested/renamed/sub"
	})

	// Cut-paste "nested/renamed" into "archive" folder.
	awaitDocumentState(t, h, func() bool { return p.tree.find("nested/renamed") != nil && p.tree.find("archive") != nil })
	h.app.post(func(a *App) {
		a.treeCut(p, p.tree.find("nested/renamed"))
		a.treePaste(p, p.tree.find("archive"))
	})
	awaitStateWithin(t, h, 10*time.Second, "linked root to relocate after cut-paste", func() bool {
		return !p.build.loading && !p.build.optionSaving &&
			slices.Equal(p.build.localLinkedRoots["fixture-linked"], []string{"archive/renamed/sub"}) &&
			len(p.build.instances) == 1 && p.build.instances[0].Root == "archive/renamed/sub"
	})
}

func TestBuildOptionsLinkedProjectsSectionAndStaleCleanup(t *testing.T) {
	h, p, root, _ := openLinkedRootsProject(t,
		"fixture.build",
		"nested/active/fixture.build",
		"nested/deleted/fixture.build",
		"nested/team-only/fixture.build",
	)
	if err := os.MkdirAll(filepath.Join(root, ".lithe", "build"), 0o700); err != nil {
		t.Fatal(err)
	}
	teamOptions := `{"version":1,"systems":{},"linkedRoots":{"fixture-linked":["nested/team-only"]}}`
	if err := os.WriteFile(filepath.Join(root, ".lithe", "build", "options.json"), []byte(teamOptions), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.post(func(a *App) {
		a.applyBuildLinkedRootEdits(p, []buildLinkEdit{
			{systemID: "fixture-linked", displayName: "Fixture Build", root: "nested/active", action: core.BuildLinkedRootsActionLink},
			{systemID: "fixture-linked", displayName: "Fixture Build", root: "nested/deleted", action: core.BuildLinkedRootsActionLink},
		}, nil)
	})
	awaitStateWithin(t, h, 10*time.Second, "linked roots active and deleted", func() bool {
		return !p.build.loading && !p.build.optionSaving && len(p.build.instances) == 4
	})

	// Delete nested/deleted on disk and reload build detection so it becomes stale/missing.
	if err := os.RemoveAll(filepath.Join(root, "nested", "deleted")); err != nil {
		t.Fatal(err)
	}
	h.app.post(func(a *App) { a.reloadBuildSystems(p) })
	h.awaitBuildDetection(p)
	h.settle()

	h.app.post(func(a *App) { a.openToolWindow(itemBuild) })
	h.settle()
	h.clickNamed(h.shared("desktop.build.ignoredPaths"))
	awaitStateWithin(t, h, 5*time.Second, "build options dialog loaded", func() bool {
		return p.build.options.open && p.build.options.ignored.loaded
	})
	h.settle()

	if !h.shows(h.shared("desktop.build.linkedProjects")) {
		t.Fatal("Build Options dialog did not render Linked Projects heading")
	}
	for _, want := range []string{"nested/active", "nested/deleted", "nested/team-only", h.shared("desktop.build.linkedRootMissing")} {
		if !h.shows(want) {
			t.Fatalf("Build Options dialog missing %q", want)
		}
	}

	// Click the Unlink button on the stale "nested/deleted" row (middle row by sorted order).
	unlinkButtons := 0
	var deletedBtn gfx.Rect
	deletedBounds := h.labelBounds("nested/deleted")
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == h.shared("desktop.build.unlinkAction") && !hit.IsLabel {
			unlinkButtons++
			if center(hit.Bounds).Y >= deletedBounds.Y-10 && center(hit.Bounds).Y <= deletedBounds.Y+40 {
				deletedBtn = hit.Bounds
			}
		}
	}
	if unlinkButtons != 2 {
		t.Fatalf("expected 2 Unlink buttons for the 2 local entries (not team-only), got %d", unlinkButtons)
	}
	if deletedBtn.Width == 0 {
		t.Fatal("could not locate Unlink button on nested/deleted row")
	}
	h.click(center(deletedBtn))
	awaitStateWithin(t, h, 10*time.Second, "stale linked root to be unlinked from dialog", func() bool {
		return !p.build.loading && !p.build.optionSaving &&
			slices.Equal(p.build.localLinkedRoots["fixture-linked"], []string{"nested/active"})
	})
	h.settle()
	if h.shows("nested/deleted") {
		t.Fatal("unlinked stale root nested/deleted is still shown in Build Options dialog")
	}
}

func TestEditorBannerForUnlinkedBuildFile(t *testing.T) {
	f1 := "nested/sub1/fixture.build"
	f2 := "nested/sub2/fixture.build"
	h, p, root, _ := openLinkedRootsProject(t, "fixture.build", f1, f2)
	addLabel := i18n.SharedFormat(h.app.language(), "desktop.build.addProject", map[string]string{"name": "Fixture Build"})
	bannerMsg := i18n.SharedFormat(h.app.language(), "desktop.build.unlinkedFileBanner", map[string]string{
		"file": "fixture.build",
		"name": "Fixture Build",
	})

	// Opening an already-detected root marker hides the banner.
	h.app.post(func(a *App) { a.openFile(p, filepath.Join(root, "fixture.build")) })
	awaitDocumentState(t, h, func() bool { return len(p.docs.list) == 1 })
	h.settle()
	if h.shows(bannerMsg) {
		t.Fatal("already-detected root marker should not show unlinked banner")
	}

	// Opening an unlinked nested marker shows the banner and Dismiss hides it for the file.
	h.app.post(func(a *App) { a.openFile(p, filepath.Join(root, filepath.FromSlash(f1))) })
	awaitDocumentState(t, h, func() bool { return len(p.docs.list) == 2 })
	h.settle()
	if !h.shows(bannerMsg) {
		t.Fatalf("unlinked marker %s did not show banner %q", f1, bannerMsg)
	}
	if _, ok := h.findPageHit(addLabel); !ok {
		t.Fatalf("editor banner missing action button %q", addLabel)
	}
	h.clickNamed(h.shared("desktop.build.dismissBanner"))
	h.settle()
	if h.shows(bannerMsg) {
		t.Fatal("banner stayed visible after Dismiss")
	}

	// Opening a second unlinked nested marker shows the banner again; clicking Add links it and clears the banner.
	h.app.post(func(a *App) { a.openFile(p, filepath.Join(root, filepath.FromSlash(f2))) })
	awaitDocumentState(t, h, func() bool { return len(p.docs.list) == 3 })
	h.settle()
	if !h.shows(bannerMsg) {
		t.Fatalf("second unlinked marker %s did not show banner", f2)
	}
	h.clickNamed(addLabel)
	awaitStateWithin(t, h, 10*time.Second, "banner add to link root", func() bool {
		return !p.build.loading && !p.build.optionSaving && len(p.build.instances) == 2
	})
	h.settle()
	if h.shows(bannerMsg) {
		t.Fatal("banner stayed visible after linking the project")
	}
	if p.build.instances[1].ID != "fixture-linked:nested/sub2" {
		t.Fatalf("linked instances = %+v", p.build.instances)
	}
}

func TestBackToBackFolderRenamesRelocateBothWithoutDropping(t *testing.T) {
	h, p, _, _ := openLinkedRootsProject(t, "fixture.build", "groupA/sub/fixture.build", "groupB/sub/fixture.build")
	h.app.post(func(a *App) {
		a.applyBuildLinkedRootEdits(p, []buildLinkEdit{
			{systemID: "fixture-linked", displayName: "Fixture Build", root: "groupA/sub", action: core.BuildLinkedRootsActionLink},
			{systemID: "fixture-linked", displayName: "Fixture Build", root: "groupB/sub", action: core.BuildLinkedRootsActionLink},
		}, nil)
	})
	awaitStateWithin(t, h, 10*time.Second, "two group roots linked", func() bool {
		return !p.build.loading && !p.build.optionSaving &&
			slices.Equal(p.build.localLinkedRoots["fixture-linked"], []string{"groupA/sub", "groupB/sub"}) &&
			len(p.build.instances) == 3
	})

	h.app.post(func(a *App) {
		a.commitTreeMove(p, "groupA", "renamedA")
		a.commitTreeMove(p, "groupB", "renamedB")
	})
	awaitStateWithin(t, h, 10*time.Second, "both back-to-back folder renames relocated", func() bool {
		if p.build.loading || p.build.optionSaving || len(p.build.pendingLocalWrites) != 0 {
			return false
		}
		if !slices.Equal(p.build.localLinkedRoots["fixture-linked"], []string{"renamedA/sub", "renamedB/sub"}) {
			return false
		}
		return len(p.build.instances) == 3 &&
			p.build.instances[1].Root == "renamedA/sub" &&
			p.build.instances[2].Root == "renamedB/sub"
	})
}
