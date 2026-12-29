package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

func setupVcsChangeListWorkspace(t *testing.T, prepare ...func(string)) (*harness, string, *project, *vcsView, *vcsRootView) {
	t.Helper()
	h, root, p, view, state := setupVcsFixtureWorkspace(t, nil, prepare...)
	if err := h.driver.Resize(1280, 1500); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.await("initial ChangeLists", func() bool { return h.app.vcsListsReady(state) })
	return h, root, p, view, state
}

func createVcsChangeListViaUI(t *testing.T, h *harness, state *vcsRootView, name string) string {
	t.Helper()
	h.click(center(h.pageHit(h.shared("native.newChangeList")).Bounds))
	nameField := h.pageHit(h.shared("native.name"))
	h.sendClick(center(nameField.Bounds))
	if err := h.driver.Type(name); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.clickNamed(h.shared("ui.save"))
	h.await("create "+name, func() bool { return state.lists.dialog == changeListNoDialog && !state.lists.running })
	for _, list := range state.lists.state.Lists {
		if list.Name == name {
			return list.ID
		}
	}
	t.Fatalf("missing new ChangeList %q", name)
	return ""
}

func TestVcsChangeListsGroupAndCommitOnlyActiveList(t *testing.T) {
	h, root, _, view, state := setupVcsChangeListWorkspace(t)
	h.app.settings.SkipCommitMessageChecks = true
	workingCopy := state.lists.root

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
		return view.busy == "" && h.app.vcsListsReady(state) && state.change("src/main.txt") == nil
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
		return view.busy == "" && h.app.vcsListsReady(state) && state.change("src/gone.txt") == nil
	})
	got = readVcsFixtureRequest(t, root, "checkin.json")
	if !slices.Equal(got.Paths, []string{"src/gone.txt"}) || got.Message != "Commit Later VCS changelist" {
		t.Fatalf("second checkin request = %+v, want only [src/gone.txt]", got)
	}
}

func TestVcsChangeListsRenameDeleteAndDuplicateNameRejection(t *testing.T) {
	h, _, p, view, state := setupVcsChangeListWorkspace(t)

	laterID := createVcsChangeListViaUI(t, h, state, "Later")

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

	// Explicitly exclude a row, move it, then activate and rename its list.
	row := h.pageHit("src/gone.txt").Bounds
	for _, hit := range h.driver.Snapshot().Hits {
		at := center(hit.Bounds)
		if !hit.IsLabel && hit.Label == h.shared("native.includeInCommit") && row.Y <= at.Y && at.Y < row.Y+row.Height {
			h.click(at)
			break
		}
	}
	if state.included(state.change("src/gone.txt")) || state.activeIncluded != 1 {
		t.Fatalf("uncheck did not update the active list: %d files included", state.activeIncluded)
	}
	target := p.vcsTargetOfRoot(vcsFixtureID, h.app.vcsWindowsShown()[0], p.vcs.detection.Roots[0])
	h.app.post(func(a *App) {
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
	h, root, p, _, state := setupVcsChangeListWorkspace(t, func(r string) {
		changes := []map[string]any{
			{"path": "src/old_a.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
			{"path": "src/source_b.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
		}
		writeFakeVcsJSON(t, r, "changes.json", changes)
	})

	idA := createVcsChangeListViaUI(t, h, state, "FeatureA")
	idB := createVcsChangeListViaUI(t, h, state, "FeatureB")
	target := p.vcsTargetOfRoot(vcsFixtureID, h.app.vcsWindowsShown()[0], p.vcs.detection.Roots[0])
	h.app.post(func(a *App) {
		a.moveVcsToChangeList(p, target, []core.VcsChange{*state.change("src/old_a.txt")}, idA, surfaceContextMenu)
	})
	h.await("first assignment", func() bool { return state.changeListOf(state.change("src/old_a.txt")) == idA })
	h.app.post(func(a *App) {
		a.moveVcsToChangeList(p, target, []core.VcsChange{*state.change("src/source_b.txt")}, idB, surfaceContextMenu)
	})
	awaitStateWithin(t, h, 20*time.Second, "initial assignments placed", func() bool {
		return state.changeListOf(state.change("src/old_a.txt")) == idA &&
			state.changeListOf(state.change("src/source_b.txt")) == idB
	})

	// Have the provider report a rename and a copy through the normal status path.
	prevGen := state.lists.statusGen
	if err := os.WriteFile(filepath.Join(root, ".fakevcs", "reload_changes_on_status.txt"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
		{"path": "src/new_a.txt", "oldPath": "src/old_a.txt", "status": "renamed", "flags": []string{}},
		{"path": "src/source_b.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
		{"path": "src/copy_b.txt", "oldPath": "src/source_b.txt", "status": "copied", "flags": []string{}},
	})
	h.app.post(func(a *App) { a.refreshVcsStatus(p, target) })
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
}

func TestVcsChangeListsBatchMultiSelectMove(t *testing.T) {
	h, _, _, _, state := setupVcsChangeListWorkspace(t)

	batchID := createVcsChangeListViaUI(t, h, state, "BatchTarget")

	// Extend the range through a conflict. Only the three movable rows may appear
	// in the batch action, in the same order as in the list.
	h.clickNamed("conflict.txt")
	h.pressMouse(h.pageHit("src/main.txt").Bounds, gfx.PointerButtonPrimary, gfx.KeyShiftLeft)
	if len(state.lists.marked) != 4 || !state.lists.marked["src/gone.txt"] || len(state.selectedMovableChanges()) != 3 {
		t.Fatalf("selected rows = %v, movable = %+v", state.lists.marked, state.selectedMovableChanges())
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
	h, _, _, _, state := setupVcsChangeListWorkspace(t)
	later := createVcsChangeListViaUI(t, h, state, "Later")
	h.rightClickNamed("src/gone.txt")
	h.popupRest(h.shared("native.moveToChangeList"))
	h.popupClick("Later")
	h.settleUntil("initial assignments", func() bool {
		return state.lists.members["src/gone.txt"] == later && state.activeIncluded == 1
	})

	corruptPath := h.store.Path(vcsChangeListStore("fakevcs", h.app.project.vcs.detection.Roots[0].Path).file)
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
	if state.changeListOf(state.change("src/gone.txt")) != later || state.activeIncluded != 1 {
		t.Fatalf("read failure appeared to move the excluded change: members=%v included=%d", state.lists.members, state.activeIncluded)
	}
	if got, err := os.ReadFile(corruptPath); err != nil || string(got) != "{corrupt json" {
		t.Fatalf("corrupt VCS changelist store was overwritten: %q, %v", got, err)
	}
}

func TestVcsChangeListsHideSettingRestoresFlatViewAndPreservesStore(t *testing.T) {
	h, root, p, view, state := setupVcsChangeListWorkspace(t)
	h.app.settings.SkipCommitMessageChecks = true

	laterID := createVcsChangeListViaUI(t, h, state, "Later")
	target := p.vcsTargetOfRoot(vcsFixtureID, h.app.vcsWindowsShown()[0], p.vcs.detection.Roots[0])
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
		return view.busy == "" && h.app.vcsListsReady(state) && state.change("src/main.txt") == nil && state.change("src/gone.txt") == nil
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
	defer gate.Release()
	p, view, state := openVcsDisabledTarget(t, h)
	if err := h.driver.Resize(1280, 1500); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.await("initial ChangeLists", func() bool { return h.app.vcsListsReady(state) })
	workingCopy := state.lists.root

	h.app.settings.SkipCommitMessageChecks = false
	otherID := createVcsChangeListViaUI(t, h, state, "Other")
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

func TestVcsChangeListsGitToolbarPreservesRunningDialog(t *testing.T) {
	a, p := &App{}, &project{}
	a.openChangeListDialog(p, changeListCreate, nil)
	p.lists.name.SetText("Draft")
	p.lists.running = true
	a.gitChangeListUI(p).onOpenDialog(changeListDelete)
	if p.lists.dialog != changeListCreate || p.lists.name.Text() != "Draft" {
		t.Fatalf("toolbar replaced a running Git dialog: kind=%v, name=%q", p.lists.dialog, p.lists.name.Text())
	}
}

type vcsChangeListGateKernel struct {
	*testKernel
	create, project *blockingGate
}

func (k *vcsChangeListGateKernel) ReduceChangeLists(ctx context.Context, req core.ChangeListRequest) (core.ChangeListResult, error) {
	if req.Action != nil {
		var gate *blockingGate
		switch req.Action.Type {
		case "create":
			gate = k.create
		case "rememberRenames":
			gate = k.project
		}
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.ChangeListResult{}, err
		}
	}
	return k.testKernel.ReduceChangeLists(ctx, req)
}

func TestVcsChangeListsRunningDialogGuardsAndRetries(t *testing.T) {
	gate := newBlockingGate(t)
	h := newVcsDisabledHarness(t, &vcsChangeListGateKernel{testKernel: &testKernel{Client: core.NewClient()}, create: gate}, []string{"en-US"}, nil)
	defer gate.Release()
	p, view, state := openVcsDisabledTarget(t, h)
	target, ok := p.vcsTarget(vcsFixtureID, h.app.vcsWindowsShown()[0])
	if !ok || target.state != state {
		t.Fatal("missing active VCS target")
	}
	h.await("initial ChangeLists", func() bool { return h.app.vcsListsReady(state) })
	h.clickNamed(h.shared("native.newChangeList"))
	h.sendNamed(h.shared("native.name"))
	if err := h.driver.Type("Feature"); err != nil {
		t.Fatal(err)
	}
	h.sendNamed(h.shared("ui.save"))
	gate.AwaitStarted(t, "VCS ChangeList write")
	pumpBusyFrame(t, h)
	for _, key := range []string{"native.name", "desktop.git.cancel", "ui.save"} {
		if !h.pageHit(h.shared(key)).Disabled {
			t.Fatalf("enabled during list write: %s", key)
		}
	}
	if h.app.vcsListsReady(state) {
		t.Error("commit could use the previous list while a change was still being saved")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.app.post(func(a *App) {
		a.submitVcsChangeListName(p, target)
		a.openVcsChangeListDialog(p, target, changeListDelete, nil)
		a.removeVcsChangeList(p, target)
		a.closeVcsChangeListDialog(target)
	})
	pumpBusyFrame(t, h)
	l := &state.lists
	if !l.running || l.dialog != changeListCreate || l.name.Text() != "Feature" || len(l.queue) != 0 {
		t.Fatalf("running list write was replaced: running=%v dialog=%v name=%q queued=%d", l.running, l.dialog, l.name.Text(), len(l.queue))
	}

	// A second window saved another list between the first read and the write.
	spec := vcsChangeListStore(target.window.Vcs, vcsChangeListRoot(p, target))
	external := defaultChangeLists()
	external.Lists = append(external.Lists, core.ChangeList{ID: "external", Name: "Elsewhere"})
	external.Assignments[spec.root] = map[string]string{"src/main.txt": "external"}
	if err := store.At(h.store.Dir()).Save(spec.file, storedChangeLists{Version: changeListsVersion, Vcs: spec.vcs, Root: spec.root, State: external}); err != nil {
		t.Fatal(err)
	}
	gate.Release()
	h.await("list conflict retry", func() bool { return !l.running && l.dialog == changeListNoDialog })
	if gate.calls.Load() != 2 || len(l.state.Lists) != 3 || l.members["src/main.txt"] != "external" {
		t.Fatalf("lost external assignment or failed to retry: calls=%d, state=%+v, members=%v", gate.calls.Load(), l.state, l.members)
	}
	h.clickNamed(h.shared("native.newChangeList"))
	l.running = true // leaving the root must still discard an in-flight dialog
	view.selectRoot("different")
	l.running = false
	if l.dialog != changeListNoDialog {
		t.Fatal("the previous root kept its open list dialog")
	}
}

func TestVcsChangeListsCopyCommitExcludesSource(t *testing.T) {
	source, old := "source.txt", "old.txt"
	state := &vcsRootView{status: &core.VcsStatusReply{Changes: []core.VcsChange{
		{Path: source, Status: "modified"},
		{Path: "copy.txt", Status: "copied", OldPath: &source},
		{Path: "new.txt", Status: "renamed", OldPath: &old},
		{Path: "conflict.txt", Status: "conflicted"},
	}}}
	state.lists.state = defaultChangeLists()
	state.lists.state.Lists = append(state.lists.state.Lists, core.ChangeList{ID: "later", Name: "Later"})
	state.lists.members = map[string]string{source: "later"}
	state.include = map[string]bool{"conflict.txt": true}
	if got := state.commitPaths(); !slices.Equal(got, []string{"copy.txt", "new.txt", "old.txt"}) {
		t.Fatalf("commit would take a copy source from another list: %v", got)
	}
	if got := state.checkPaths(); !slices.Equal(got, []string{"copy.txt", "new.txt"}) {
		t.Fatalf("wrong check paths: %v", got)
	}
}

func TestVcsChangeListsRejectMalformedStoredState(t *testing.T) {
	root := t.TempDir()
	spec := vcsChangeListStore("fakevcs", root)
	s := store.At(t.TempDir())
	data, err := json.Marshal(map[string]any{"version": changeListsVersion, "vcs": spec.vcs, "root": root, "state": map[string]any{"lists": "invalid"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(spec.file), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reduceStoredChangeListsAt(t.Context(), s, spec, core.NewClient(), nil, changeListJob{}); err == nil {
		t.Fatal("structurally invalid stored state was treated as the default list")
	}
	if got, err := os.ReadFile(s.Path(spec.file)); err != nil || string(got) != string(data) {
		t.Fatalf("stored state changed: %s, %v", got, err)
	}
}

func TestVcsChangeListsCommitAnywayRechecksScope(t *testing.T) {
	h, root, p, view, state := setupVcsChangeListWorkspace(t)
	h.app.settings.SkipCommitMessageChecks = false
	createVcsChangeListViaUI(t, h, state, "Other")
	target, ok := p.vcsTarget(vcsFixtureID, h.app.vcsWindowsShown()[0])
	if !ok {
		t.Fatal("missing active VCS target")
	}
	draft := strings.Repeat("x", 73)
	h.app.post(func(a *App) {
		view.message.SetText(draft)
		a.commitVcs(p, target, surfaceButton)
	})
	h.await("pre-commit report", func() bool { return view.checks != nil })
	// While the report was open, another window moved one of the checked files.
	spec := vcsChangeListStore(target.window.Vcs, vcsChangeListRoot(p, target))
	stored, err := loadChangeListsAt(h.store, spec)
	if err != nil {
		t.Fatal(err)
	}
	stored.Assignments[spec.root] = map[string]string{"src/main.txt": stored.Lists[1].ID}
	if err := h.store.Save(spec.file, storedChangeLists{Version: changeListsVersion, Vcs: spec.vcs, Root: spec.root, State: stored}); err != nil {
		t.Fatal(err)
	}
	h.app.post(func(a *App) { a.refreshVcsStatus(p, target) })
	h.await("latest projection", func() bool {
		return h.app.vcsListsReady(state) && state.lists.members["src/main.txt"] == stored.Lists[1].ID
	})
	h.app.post(func(a *App) { a.commitVcsAnyway(p, target) })
	h.settleChain()
	if _, err := os.Stat(filepath.Join(root, ".fakevcs", "checkin.json")); !errors.Is(err, os.ErrNotExist) || view.message.Text() != draft {
		t.Fatalf("stale report sent a commit or discarded the draft: checkin=%v, draft=%q", err, view.message.Text())
	}

	// No explicit refresh: the final check must also catch an external move
	// on the direct route with all checks switched off.
	h.app.settings.SkipCommitMessageChecks = true
	stored.Assignments[spec.root]["src/gone.txt"] = stored.Lists[1].ID
	if err := store.At(h.store.Dir()).Save(spec.file, storedChangeLists{Version: changeListsVersion, Vcs: spec.vcs, Root: spec.root, State: stored}); err != nil {
		t.Fatal(err)
	}
	h.app.post(func(a *App) { a.commitVcs(p, target, surfaceButton) })
	h.settleChain()
	if _, err := os.Stat(filepath.Join(root, ".fakevcs", "checkin.json")); !errors.Is(err, os.ErrNotExist) || view.message.Text() != draft || state.activeIncluded != 0 {
		t.Fatalf("direct commit did not re-read the changed scope: checkin=%v, draft=%q, included=%d", err, view.message.Text(), state.activeIncluded)
	}
}

// Hold rememberRenames after the last stored assignment read, before Core
// returns the projection that would authorize check-in.
func holdVcsCommitProjection(t *testing.T, draft string) (*harness, vcsTarget, *blockingGate, string) {
	t.Helper()
	gate := newBlockingGate(t)
	h := newVcsDisabledHarness(t, &vcsChangeListGateKernel{testKernel: &testKernel{Client: core.NewClient()}, project: gate}, []string{"en-US"}, nil)
	t.Cleanup(gate.Release)
	p, view, state := openVcsDisabledTarget(t, h)
	target, ok := p.vcsTarget(vcsFixtureID, h.app.vcsWindowsShown()[0])
	if !ok {
		t.Fatal("missing active VCS target")
	}
	h.await("initial projection", func() bool { return h.app.vcsListsReady(state) })
	otherID := createVcsChangeListViaUI(t, h, state, "Other")

	h.app.post(func(a *App) {
		a.settings.SkipCommitMessageChecks = true
		view.message.SetText(draft)
		a.commitVcs(p, target, surfaceButton)
	})
	h.await("final assignment read", func() bool { return state.lists.running })
	gate.AwaitStarted(t, "commit projection")
	return h, target, gate, otherID
}

func TestVcsChangeListsCommitRechecksMoveDuringFinalProjection(t *testing.T) {
	const draft = "Keep my changes"
	h, target, gate, otherID := holdVcsCommitProjection(t, draft)

	// Another window moves a checked file while Core is placing the old lists.
	// There is no status refresh or change in working copy detection.
	other := store.At(h.store.Dir())
	spec := vcsChangeListStore(target.window.Vcs, vcsChangeListRoot(h.app.project, target))
	stored, err := loadChangeListsAt(other, spec)
	if err != nil {
		t.Fatal(err)
	}
	stored.Assignments[spec.root] = map[string]string{"src/main.txt": otherID}
	if err := other.Save(spec.file, storedChangeLists{Version: changeListsVersion, Vcs: spec.vcs, Root: spec.root, State: stored}); err != nil {
		t.Fatal(err)
	}

	gate.Release()
	h.settleChain()
	if _, err := os.Stat(filepath.Join(target.root.Path, ".fakevcs", "checkin.json")); !errors.Is(err, os.ErrNotExist) || target.view.message.Text() != draft {
		t.Fatalf("stale projection submitted a moved file or lost the draft: checkin=%v draft=%q", err, target.view.message.Text())
	}
	if !h.app.vcsListsReady(target.state) || target.state.lists.members["src/main.txt"] != otherID {
		t.Fatalf("did not reload the moved file: members=%v", target.state.lists.members)
	}
}

func TestVcsChangeListsCommitStopsWhenDetectionDropsRoot(t *testing.T) {
	const draft = "Keep this draft"
	h, target, gate, _ := holdVcsCommitProjection(t, draft)
	p, view, state := h.app.project, target.view, target.state
	// A new detection drops the only working copy. There is no replacement
	// root to trigger selectRoot.
	marker := filepath.Join(target.root.Path, ".fakevcs")
	if err := os.Rename(marker, marker+".hidden"); err != nil {
		t.Fatal(err)
	}
	h.app.post(func(a *App) { a.detectVcsRoots(p) })
	h.await("working copy no longer detected", func() bool {
		return !p.vcs.detecting && p.vcs.failure == "" && len(p.vcs.roots(target.window.Vcs)) == 0
	})
	// Keep the fixture's request recorder writable for a stale provider call.
	if err := os.Rename(marker+".hidden", marker); err != nil {
		t.Fatal(err)
	}
	gate.Release()
	h.settleChain()
	if _, err := os.Stat(filepath.Join(marker, "checkin.json")); !errors.Is(err, os.ErrNotExist) || view.message.Text() != draft {
		t.Fatalf("commit reached a removed working copy or lost the draft: checkin=%v draft=%q", err, view.message.Text())
	}
	if state.lists.running || len(state.lists.queue) != 0 || view.isBusy() {
		t.Fatal("removed working copy still has pending work")
	}

	// A deferred action captured by the old window cannot retry the commit.
	h.app.post(func(a *App) { a.commitVcs(p, target, surfaceButton) })
	h.settleChain()
	if _, err := os.Stat(filepath.Join(marker, "checkin.json")); !errors.Is(err, os.ErrNotExist) || view.message.Text() != draft {
		t.Fatalf("stale action retried commit: checkin=%v draft=%q", err, view.message.Text())
	}
}

func TestVcsChangeListsGroupedCheckboxAndScrolling(t *testing.T) {
	h, target := perfVcsChangeLists(t)
	state := target.state
	label := h.app.text.Commit.ChangeList + h.shared("git.changelists.activeSuffix")
	h.clickNamed(label)
	if got := state.commitPaths(); len(got) != 0 || !state.included(state.change("src/item-0001.txt")) {
		t.Fatalf("group uncheck changed the wrong files: %d active paths", len(got))
	}
	h.clickNamed(label)
	if got := len(state.commitPaths()); got != perfChangedFiles/2 {
		t.Fatalf("rechecking selected %d paths, want %d", got, perfChangedFiles/2)
	}
	state.lists.running = true
	pumpBusyFrame(t, h)
	if !h.pageHit(label).Disabled {
		t.Error("group checkbox remained enabled during list write")
	}
	state.lists.running = false
	pumpBusyFrame(t, h)
	h.clickNamed("src/item-0000.txt")
	at := center(h.pageHit("src/item-0000.txt").Bounds)
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == "src/item-0999.txt" {
			t.Fatal("created an offscreen control for the last of 1000 changes")
		}
	}
	for _, dy := range []float32{100000, -100000} {
		if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: dy, Precise: true}); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if dy > 0 && !h.shows("item-0999.txt") {
			t.Fatal("scrolling did not reach the last list")
		}
	}
	if !h.shows("item-0000.txt") || state.selected != "src/item-0000.txt" {
		t.Fatalf("lost selection after scrolling: %q", state.selected)
	}
}

func TestVcsChangeListsRefreshSupersedesPendingProjection(t *testing.T) {
	gate := newBlockingGate(t)
	h := newVcsDisabledHarness(t, &vcsChangeListGateKernel{testKernel: &testKernel{Client: core.NewClient()}, project: gate}, []string{"en-US"}, nil)
	defer gate.Release()
	p, _, state := openVcsDisabledTarget(t, h)
	target, ok := p.vcsTarget(vcsFixtureID, h.app.vcsWindowsShown()[0])
	if !ok {
		t.Fatal("missing active VCS target")
	}
	h.await("initial projection", func() bool { return h.app.vcsListsReady(state) })
	createVcsChangeListViaUI(t, h, state, "Other")
	h.app.post(func(a *App) {
		a.clickVcsChangeRow(p, target, *state.change("src/main.txt"), 0)
		a.refreshVcsStatus(p, target)
	})
	h.await("first refresh placement", func() bool { return state.lists.running })
	gate.AwaitStarted(t, "first projection")
	first := state.lists.statusGen
	if err := os.WriteFile(filepath.Join(target.root.Path, ".fakevcs", "reload_changes_on_status.txt"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFakeVcsJSON(t, target.root.Path, "changes.json", []map[string]any{
		{"path": "new.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
	})
	h.app.post(func(a *App) { a.refreshVcsStatus(p, target) })
	h.await("replacement status queued", func() bool { return state.lists.statusGen > first })
	if h.app.vcsListsReady(state) || len(state.lists.queue) != 1 || state.selected != "" || state.lists.selected != "" {
		t.Fatalf("new status reused the previous projection or selection: queued=%d, selected=%q", len(state.lists.queue), state.selected)
	}
	gate.Release()
	h.await("latest projection", func() bool { return h.app.vcsListsReady(state) })
	if gate.calls.Load() != 2 || len(state.lists.members) != 1 || state.lists.members["new.txt"] != changeListDefaultID {
		t.Fatalf("stale membership after a second refresh: calls=%d members=%v", gate.calls.Load(), state.lists.members)
	}
}

func TestVcsChangeListsStoreIdentity(t *testing.T) {
	root := t.TempDir()
	spec := vcsChangeListStore("vcs", root)
	for _, other := range []changeListStoreSpec{vcsChangeListStore("other", root), vcsChangeListStore("vcs", root+"A"), gitChangeListStore(root)} {
		if spec.file == other.file {
			t.Fatalf("two providers or roots share a store: %s", spec.file)
		}
	}
	if filepath.VolumeName(root) != "" {
		lower := vcsChangeListStore("vcs", "c:/Project")
		if lower != vcsChangeListStore("vcs", "C:/Project") || lower == vcsChangeListStore("vcs", "c:/project") {
			t.Fatal("drive case must normalize independently of directory case")
		}
	}
}

func TestVcsChangeListsRejectsStaleGroupClick(t *testing.T) {
	p := &project{}
	a := &App{project: p}
	target := p.vcsTargetForRoot(vcsFixtureID, &vcsWindow{Vcs: "testvcs"}, core.VcsRoot{Vcs: "testvcs"})
	state := target.state
	state.lists.read = true
	state.lists.state = defaultChangeLists()
	state.lists.state.Lists = append(state.lists.state.Lists, core.ChangeList{ID: "later", Name: "Later"})
	state.lists.members = map[string]string{"b": "later"}
	state.status = &core.VcsStatusReply{Changes: []core.VcsChange{{Path: "a", Status: "modified"}, {Path: "b", Status: "modified"}}}
	state.collectRows()

	// The deferred click targets "a". A re-projection can swap the files
	// without changing the header, its counters, or the provider status.
	uncheck := a.vcsIncludeClick(p, target, 0, false)
	state.lists.members = map[string]string{"a": "later"}
	state.collectRows()
	uncheck()
	if got := state.commitPaths(); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("old click changed the replacement group: %v", got)
	}

	// A status refresh can also replace a file without changing the header.
	uncheck = a.vcsIncludeClick(p, target, 0, false)
	uncheckRow := a.vcsIncludeClick(p, target, 1, false)
	state.statusVersion++
	state.status = &core.VcsStatusReply{Changes: []core.VcsChange{{Path: "c", Status: "modified"}, {Path: "a", Status: "modified"}}}
	state.collectRows()
	uncheck()
	uncheckRow()
	if got := state.commitPaths(); !slices.Equal(got, []string{"c"}) {
		t.Fatalf("old click changed the new status: %v", got)
	}
	a.vcsIncludeClick(p, target, 0, false)()
	if got := state.commitPaths(); len(got) != 0 {
		t.Fatalf("a current click did not uncheck the group: %v", got)
	}
}
