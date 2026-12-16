package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func createVcsChangeListViaUI(t *testing.T, h *harness, state *vcsRootView, name string) {
	t.Helper()
	h.click(center(h.pageHit(h.shared("native.newChangeList")).Bounds))
	nameField := h.pageHit(h.shared("native.name"))
	h.sendClick(center(nameField.Bounds))
	if err := h.driver.Type(name); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.clickNamed(h.shared("ui.save"))
	awaitStateWithin(t, h, 20*time.Second, "VCS ChangeList "+name+" created", func() bool {
		return state.lists.dialog == changeListNoDialog &&
			slices.ContainsFunc(state.lists.state.Lists, func(l core.ChangeList) bool { return l.Name == name })
	})
}

func TestVcsChangeListsGroupAndCommitOnlyActiveList(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "conflicts": 0,
	}
	h, root, p, view, state := setupVcsFixtureWorkspace(t, caps)
	if err := h.driver.Resize(1280, 1500); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.app.settings.SkipCommitMessageChecks = true

	var workingCopy string
	for _, candidate := range p.vcs.detection.Roots {
		if candidate.ID == view.root {
			workingCopy = candidate.Path
		}
	}

	// Create ChangeList "Later" via the VCS ChangeList toolbar.
	createVcsChangeListViaUI(t, h, state, "Later")
	if !h.shows("Later") {
		t.Fatal("new VCS ChangeList section Later is not shown")
	}

	// Move src/gone.txt to the "Later" ChangeList via its context submenu.
	h.rightClickNamed("src/gone.txt")
	h.popupRest(h.shared("native.moveToChangeList"))
	h.popupClick("Later")
	awaitStateWithin(t, h, 20*time.Second, "src/gone.txt moved to Later", func() bool {
		return state.changeListOf(state.change("src/gone.txt")) != changeListDefaultID &&
			!h.shows(h.shared("native.unversionedFiles")) &&
			h.shows(h.app.text.Commit.ChangeList+h.shared("git.changelists.activeSuffix"))
	})

	// Persistence must use the VCS-scoped store file and never collide with Git ChangeList storage.
	vcsStored, err := loadChangeListsAt(h.store, vcsChangeListStore("fakevcs", workingCopy))
	if err != nil || !sameChangeLists(vcsStored, state.lists.state) {
		t.Fatalf("stored VCS changelists = %+v, %v; want %+v", vcsStored, err, state.lists.state)
	}
	if _, err := os.Stat(h.store.Path(changeListsFile(workingCopy))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected isolated VCS store file, got git store err=%v", err)
	}

	// Committing while the default list is active must only check in src/main.txt.
	h.sendClick(center(h.pageHit(h.app.text.Commit.MessageLabel).Bounds))
	if err := h.driver.Type("Commit active VCS changelist only"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.click(center(h.vcsCommitButton("notes.txt")))
	awaitStateWithin(t, h, 20*time.Second, "active VCS changelist checkin finished", func() bool {
		return view.busy == "" && state.change("src/main.txt") == nil
	})
	got := readVcsFixtureRequest(t, root, "checkin.json")
	if !slices.Equal(got.Paths, []string{"src/main.txt"}) || got.Message != "Commit active VCS changelist only" {
		t.Fatalf("first checkin request = %+v, want only [src/main.txt]", got)
	}
	if state.change("src/gone.txt") == nil {
		t.Fatal("src/gone.txt in inactive Later ChangeList was unexpectedly committed")
	}

	// Switch active ChangeList to "Later" via the ChangeList picker and commit src/gone.txt.
	pickerHit := h.pageHit(h.shared("desktop.vcs.changelists.scopeHelp"))
	h.click(center(pickerHit.Bounds))
	h.popupClick("Later")
	awaitStateWithin(t, h, 20*time.Second, "Later ChangeList activated", func() bool {
		return h.shows("Later" + h.shared("git.changelists.activeSuffix"))
	})

	h.sendClick(center(h.pageHit(h.app.text.Commit.MessageLabel).Bounds))
	if err := h.driver.Type("Commit Later VCS changelist"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.click(center(h.vcsCommitButton("notes.txt")))
	awaitStateWithin(t, h, 20*time.Second, "Later VCS changelist checkin finished", func() bool {
		return view.busy == "" && state.change("src/gone.txt") == nil
	})
	got = readVcsFixtureRequest(t, root, "checkin.json")
	if !slices.Equal(got.Paths, []string{"src/gone.txt"}) || got.Message != "Commit Later VCS changelist" {
		t.Fatalf("second checkin request = %+v, want only [src/gone.txt]", got)
	}
}

func TestVcsChangeListsRenameDeleteAndDuplicateNameRejection(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "conflicts": 0,
	}
	h, _, p, view, state := setupVcsFixtureWorkspace(t, caps)
	if err := h.driver.Resize(1280, 1500); err != nil {
		t.Fatal(err)
	}
	h.settle()

	createVcsChangeListViaUI(t, h, state, "Later")

	// Duplicate name keeps the dialog open with Core's invalidName message.
	h.click(center(h.pageHit(h.shared("native.newChangeList")).Bounds))
	h.sendClick(center(h.pageHit(h.shared("native.name")).Bounds))
	if err := h.driver.Type("Later"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.clickNamed(h.shared("ui.save"))
	awaitStateWithin(t, h, 20*time.Second, "duplicate ChangeList name rejected", func() bool {
		return state.lists.nameError == h.shared("git.changelists.invalidName")
	})
	if state.lists.dialog != changeListCreate || len(state.lists.state.Lists) != 2 {
		t.Fatalf("duplicate name mutated lists or closed dialog: dialog=%d lists=%+v", state.lists.dialog, state.lists.state.Lists)
	}
	h.clickNamed(h.shared("desktop.git.cancel"))
	h.settle()

	// Move src/gone.txt into "Later", explicitly uncheck it, then activate and rename "Later" -> "Batch".
	target := p.vcsTargetOfRoot(vcsFixtureID, h.app.vcsWindowsShown()[0], p.vcs.detection.Roots[0])
	var laterID string
	for _, list := range state.lists.state.Lists {
		if list.Name == "Later" {
			laterID = list.ID
			break
		}
	}
	h.app.post(func(a *App) {
		state.include = map[string]bool{"src/gone.txt": false}
		a.moveVcsToChangeList(p, target, []core.VcsChange{*state.change("src/gone.txt")}, laterID, surfaceContextMenu)
	})
	awaitStateWithin(t, h, 20*time.Second, "src/gone.txt moved to Later", func() bool {
		return state.changeListOf(state.change("src/gone.txt")) == laterID
	})

	h.click(center(h.pageHit(h.shared("desktop.vcs.changelists.scopeHelp")).Bounds))
	h.popupClick("Later")
	awaitStateWithin(t, h, 20*time.Second, "Later activated for rename", func() bool {
		return state.lists.activeID() == laterID
	})

	h.click(center(h.pageHit(h.shared("native.renameChangeList")).Bounds))
	h.app.post(func(*App) { state.lists.name.SetText("Batch") })
	h.settle()
	h.clickNamed(h.shared("ui.save"))
	awaitStateWithin(t, h, 20*time.Second, "Batch ChangeList renamed", func() bool {
		return state.lists.dialog == changeListNoDialog && h.shows("Batch"+h.shared("git.changelists.activeSuffix"))
	})

	// Delete "Batch": files return to default, active resets to default, checkbox exclusion stays intact.
	h.click(center(h.pageHit(h.shared("native.deleteChangeList")).Bounds))
	h.clickNamed(h.shared("git.delete"))
	awaitStateWithin(t, h, 20*time.Second, "Batch ChangeList deleted", func() bool {
		return !state.lists.inUse() && state.lists.dialog == changeListNoDialog && view.busy == ""
	})
	if state.lists.activeID() != changeListDefaultID || state.changeListOf(state.change("src/gone.txt")) != changeListDefaultID {
		t.Fatalf("after delete active=%q goneList=%q, want default", state.lists.activeID(), state.changeListOf(state.change("src/gone.txt")))
	}
	if state.included(state.change("src/gone.txt")) {
		t.Fatal("deleting ChangeList unexpectedly altered file commit checkbox state")
	}
}

func TestVcsChangeListsPreservesRenamedFileAndIsolatesCopiedFile(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "conflicts": 0,
	}
	h, root, p, _, state := setupVcsFixtureWorkspace(t, caps, func(r string) {
		changes := []map[string]any{
			{"path": "src/old_a.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
			{"path": "src/source_b.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
		}
		raw, err := json.Marshal(changes)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(r, ".fakevcs", "changes.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	})
	if err := h.driver.Resize(1280, 1500); err != nil {
		t.Fatal(err)
	}
	h.settle()

	createVcsChangeListViaUI(t, h, state, "FeatureA")
	createVcsChangeListViaUI(t, h, state, "FeatureB")
	var idA, idB string
	for _, list := range state.lists.state.Lists {
		switch list.Name {
		case "FeatureA":
			idA = list.ID
		case "FeatureB":
			idB = list.ID
		}
	}
	target := p.vcsTargetOfRoot(vcsFixtureID, h.app.vcsWindowsShown()[0], p.vcs.detection.Roots[0])
	h.app.post(func(a *App) {
		a.moveVcsToChangeList(p, target, []core.VcsChange{*state.change("src/old_a.txt")}, idA, surfaceContextMenu)
		a.moveVcsToChangeList(p, target, []core.VcsChange{*state.change("src/source_b.txt")}, idB, surfaceContextMenu)
	})
	awaitStateWithin(t, h, 20*time.Second, "initial assignments placed", func() bool {
		return state.changeListOf(state.change("src/old_a.txt")) == idA &&
			state.changeListOf(state.change("src/source_b.txt")) == idB
	})

	// Simulate provider status reporting src/old_a.txt renamed -> src/new_a.txt, and src/copy_b.txt copied from src/source_b.txt.
	prevGen := state.lists.statusGen
	h.app.post(func(a *App) {
		oldA := "src/old_a.txt"
		sourceB := "src/source_b.txt"
		state.status = &core.VcsStatusReply{
			Head: state.status.Head,
			Changes: []core.VcsChange{
				{Path: "src/new_a.txt", OldPath: &oldA, Status: "renamed"},
				{Path: "src/source_b.txt", Status: "modified"},
				{Path: "src/copy_b.txt", OldPath: &sourceB, Status: "copied"},
			},
		}
		state.lists.statusGen++
		a.queueVcsChangeLists(p, target, changeListJob{})
	})
	awaitStateWithin(t, h, 20*time.Second, "renamed and copied paths reduced", func() bool {
		return state.lists.projected > prevGen &&
			state.change("src/new_a.txt") != nil &&
			state.changeListOf(state.change("src/new_a.txt")) == idA
	})
	if got := state.changeListOf(state.change("src/source_b.txt")); got != idB {
		t.Fatalf("copy source moved to %q, want %q", got, idB)
	}
	if got := state.changeListOf(state.change("src/copy_b.txt")); got != changeListDefaultID {
		t.Fatalf("copied file placed in %q, want default %q", got, changeListDefaultID)
	}
	_ = root
}

func TestVcsChangeListsBatchMultiSelectMove(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "conflicts": 0,
	}
	h, _, p, _, state := setupVcsFixtureWorkspace(t, caps)
	if err := h.driver.Resize(1280, 1500); err != nil {
		t.Fatal(err)
	}
	h.settle()

	createVcsChangeListViaUI(t, h, state, "BatchTarget")
	var batchID string
	for _, list := range state.lists.state.Lists {
		if list.Name == "BatchTarget" {
			batchID = list.ID
			break
		}
	}

	target := p.vcsTargetOfRoot(vcsFixtureID, h.app.vcsWindowsShown()[0], p.vcs.detection.Roots[0])
	// Plain click conflict.txt, then Shift-click src/main.txt: all 4 rows are marked by Core rowSelection,
	// while selectedMovableChanges() excludes conflict.txt and keeps the 3 non-conflict changes.
	h.app.post(func(a *App) {
		a.clickVcsChangeRow(p, target, *state.change("conflict.txt"), 0)
		a.clickVcsChangeRow(p, target, *state.change("src/main.txt"), gfx.ModifierShift)
	})
	awaitStateWithin(t, h, 20*time.Second, "batch range selected", func() bool {
		return len(state.selectedMovableChanges()) == 3 && state.lists.marked["src/gone.txt"]
	})
	if len(state.selectedMovableChanges()) != 3 {
		t.Fatalf("selectedMovableChanges = %+v, want 3 non-conflict files", state.selectedMovableChanges())
	}

	// Context menu on marked non-conflict row must offer batch move for the 3 movable files (excluding conflict.txt).
	h.rightClickNamed("src/gone.txt")
	moveBatchLabel := i18n.SharedFormat(h.app.language(), "desktop.changelists.moveSelected", map[string]string{"count": "3"})
	if !h.hasPopupMenuItem(moveBatchLabel) {
		t.Fatalf("row context menu missing %q: %v", moveBatchLabel, h.topMenuItems())
	}
	h.popupRest(moveBatchLabel)
	h.popupClick("BatchTarget")
	awaitStateWithin(t, h, 20*time.Second, "3 selected non-conflict files moved", func() bool {
		return state.changeListOf(state.change("notes.txt")) == batchID &&
			state.changeListOf(state.change("src/gone.txt")) == batchID &&
			state.changeListOf(state.change("src/main.txt")) == batchID
	})
	if state.lists.members["conflict.txt"] == batchID {
		t.Fatal("conflict.txt was unexpectedly assigned to BatchTarget")
	}
}

func TestVcsChangeListsUnreadableStoreFailsClosed(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "conflicts": 0,
	}
	h, _, _, _, state := setupVcsFixtureWorkspace(t, caps)
	if err := h.driver.Resize(1280, 1500); err != nil {
		t.Fatal(err)
	}
	h.settle()

	corruptPath := h.store.Path(vcsChangeListsFile("fakevcs", h.app.project.vcs.detection.Roots[0].Path))
	if err := os.WriteFile(corruptPath, []byte("{corrupt json"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.click(center(h.pageHit(h.shared("desktop.gitReview.refresh")).Bounds))
	awaitStateWithin(t, h, 20*time.Second, "corrupt VCS changelists failed closed", func() bool {
		return state.lists.failed != nil && !h.app.vcsListsReady(state)
	})

	h.sendClick(center(h.pageHit(h.app.text.Commit.MessageLabel).Bounds))
	if err := h.driver.Type("Blocked commit"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.showsWrapped(h.shared("desktop.vcs.changelists.unavailable")) {
		t.Fatal("VCS ChangeList bar does not show unavailable error banner")
	}
	if !h.pageHit(h.app.text.Commit.Commit).Disabled {
		t.Fatal("Commit button remained enabled despite unreadable VCS changelists")
	}
	if got, err := os.ReadFile(corruptPath); err != nil || string(got) != "{corrupt json" {
		t.Fatalf("corrupt VCS changelist store was overwritten: %q, %v", got, err)
	}
}

func TestVcsChangeListsHideSettingRestoresFlatViewAndPreservesStore(t *testing.T) {
	caps := map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0, "conflicts": 0,
	}
	h, root, p, view, state := setupVcsFixtureWorkspace(t, caps)
	if err := h.driver.Resize(1280, 1500); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.app.settings.SkipCommitMessageChecks = true

	createVcsChangeListViaUI(t, h, state, "Later")
	target := p.vcsTargetOfRoot(vcsFixtureID, h.app.vcsWindowsShown()[0], p.vcs.detection.Roots[0])
	var laterID string
	for _, list := range state.lists.state.Lists {
		if list.Name == "Later" {
			laterID = list.ID
			break
		}
	}
	h.app.post(func(a *App) {
		a.moveVcsToChangeList(p, target, []core.VcsChange{*state.change("src/gone.txt")}, laterID, surfaceContextMenu)
	})
	awaitStateWithin(t, h, 20*time.Second, "src/gone.txt moved before hide setting", func() bool {
		return state.changeListOf(state.change("src/gone.txt")) == laterID
	})

	// Hide ChangeLists from settings: bar disappears, flat sections return, and versioned changes across lists commit together.
	h.app.post(func(a *App) { a.setHideChangeLists(true) })
	awaitStateWithin(t, h, 20*time.Second, "flat sections restored when hidden", func() bool {
		return state.lists.hidden && !h.shows("Later") && h.shows(h.shared("native.unversionedFiles"))
	})
	if _, ok := h.findPageHit(h.shared("native.newChangeList")); ok {
		t.Fatal("ChangeList toolbar button remained visible while HideChangeLists=true")
	}

	// Re-show ChangeLists: persisted "Later" ChangeList and assignment reappear intact.
	h.app.post(func(a *App) { a.setHideChangeLists(false) })
	awaitStateWithin(t, h, 20*time.Second, "grouped ChangeLists restored", func() bool {
		return !state.lists.hidden && h.shows("Later") && state.changeListOf(state.change("src/gone.txt")) == laterID
	})

	// While hidden, committing takes both src/gone.txt and src/main.txt together.
	h.app.post(func(a *App) { a.setHideChangeLists(true) })
	h.settle()
	h.sendClick(center(h.pageHit(h.app.text.Commit.MessageLabel).Bounds))
	if err := h.driver.Type("Commit flat changes"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.click(center(h.vcsCommitButton("notes.txt")))
	awaitStateWithin(t, h, 20*time.Second, "flat checkin finished", func() bool {
		return view.busy == "" && state.change("src/main.txt") == nil && state.change("src/gone.txt") == nil
	})
	got := readVcsFixtureRequest(t, root, "checkin.json")
	if !slices.Equal(got.Paths, []string{"src/gone.txt", "src/main.txt"}) {
		t.Fatalf("flat checkin paths = %v, want [src/gone.txt src/main.txt]", got.Paths)
	}
}

type blockingVcsCheckKernel struct {
	*testKernel
	gate *blockingGate
}

func (k *blockingVcsCheckKernel) GitCommitChecks(ctx context.Context, req core.GitCommitChecksRequest) (core.GitCommitChecksResult, error) {
	if req.Message != nil && k.gate != nil {
		if err := k.gate.SignalAndWait(ctx); err != nil {
			return core.GitCommitChecksResult{}, err
		}
	}
	return k.testKernel.GitCommitChecks(ctx, req)
}

func TestVcsChangeListsPreCommitCheckInvalidatedOnActiveListSwitch(t *testing.T) {
	gate := newBlockingGate(t)
	kernel := &blockingVcsCheckKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		gate:       gate,
	}
	h := newVcsDisabledHarness(t, kernel, []string{"en-US"}, nil)
	p, view, state := openVcsDisabledTarget(t, h)
	if err := h.driver.Resize(1280, 1500); err != nil {
		t.Fatal(err)
	}
	h.settle()
	var workingCopy string
	for _, candidate := range p.vcs.detection.Roots {
		if candidate.ID == view.root {
			workingCopy = candidate.Path
		}
	}

	h.app.settings.SkipCommitMessageChecks = false
	createVcsChangeListViaUI(t, h, state, "Other")
	var otherID string
	for _, list := range state.lists.state.Lists {
		if list.Name == "Other" {
			otherID = list.ID
			break
		}
	}
	target := p.vcsTargetOfRoot(vcsFixtureID, h.app.vcsWindowsShown()[0], p.vcs.detection.Roots[0])
	h.app.post(func(a *App) {
		a.moveVcsToChangeList(p, target, []core.VcsChange{*state.change("src/gone.txt")}, otherID, surfaceContextMenu)
	})
	awaitStateWithin(t, h, 20*time.Second, "src/gone.txt moved to Other", func() bool {
		return state.changeListOf(state.change("src/gone.txt")) == otherID
	})

	h.app.post(func(*App) { view.message.SetText("bad subject without blank\nbody line") })
	h.settle()
	h.sendClick(center(h.vcsCommitButton("notes.txt")))
	gate.AwaitStarted(t, "pre-commit message check blocked")

	// Switching the active ChangeList while pre-commit checks are running must cancel and discard stale check results.
	h.app.post(func(a *App) { a.activateVcsChangeList(p, target, otherID) })
	awaitStateWithin(t, h, 20*time.Second, "Other ChangeList activated", func() bool {
		return state.lists.activeID() == otherID
	})
	gate.Release()
	h.settle()

	if view.checking || view.checks != nil || view.busy != "" {
		t.Fatalf("stale pre-commit check survived active ChangeList switch: checking=%v checks=%+v busy=%q", view.checking, view.checks, view.busy)
	}
	if _, err := os.Stat(filepath.Join(workingCopy, ".fakevcs", "checkin.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("provider checkin unexpectedly ran after active ChangeList switch, err=%v", err)
	}
	_ = ui.Primary
}

func TestVcsChangeListsLeaveInstalledPackageUnchanged(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	prefs, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "vcs-wc")
	spec := vcsChangeListStore("fakevcs", root)
	installedpackagetest.Outside(t, prefs.Path(spec.file))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := core.NewClient()
	files := []core.ChangeListFile{{Root: root, Path: "src/main.txt"}}
	id := "list-1"
	answer, err := reduceStoredChangeListsAt(ctx, prefs, spec, client, files, changeListJob{
		action: &core.ChangeListAction{Type: "create", ID: id, Name: "Later"},
		follow: func(core.ChangeListState) *core.ChangeListAction {
			move := []core.ChangeListFile{{Root: root, Path: "src/main.txt"}}
			return &core.ChangeListAction{Type: "move", ID: id, Files: &move}
		},
	})
	if err != nil {
		t.Fatalf("reduceStoredChangeListsAt failed: %v", err)
	}
	if len(answer.state.Lists) != 2 || len(answer.members) != 1 || answer.members[0] != id {
		t.Fatalf("unexpected answer = %+v", answer)
	}
	loaded, err := loadChangeListsAt(prefs, spec)
	if err != nil || !sameChangeLists(loaded, answer.state) {
		t.Fatalf("loaded = %+v (%v), want %+v", loaded, err, answer.state)
	}
}
