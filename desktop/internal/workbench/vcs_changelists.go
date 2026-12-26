package workbench

import (
	"context"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file connects plugin VCS provider windows (vcs.go / vcs_view.go) to the host's
// shared ChangeLists storage, Core reducer (git.changelists), and row-selection reducer
// (workspace.rowSelection.reduce). Persistence is scoped by provider ID and working-copy root
// so each plugin VCS working copy keeps isolated ChangeLists independent of Git repositories.

func vcsChangeListRoot(p *project, t vcsTarget) string {
	root := t.root.Path
	if root == "" {
		root = p.root
	}
	return vcsChangeListRootKey(root)
}

func vcsChangeListFiles(root string, changes []core.VcsChange) []core.ChangeListFile {
	files := make([]core.ChangeListFile, 0, len(changes))
	for _, change := range changes {
		if vcsSection(&change) == vcsSectionConflicts {
			continue
		}
		oldPath := ""
		if change.OldPath != nil {
			oldPath = *change.OldPath
		}
		files = append(files, core.ChangeListFile{
			Root:         root,
			Path:         change.Path,
			OriginalPath: oldPath,
			IsCopy:       change.Status == "copied",
		})
	}
	return files
}

func (a *App) vcsListsReady(state *vcsRootView) bool {
	if state == nil || state.loading || state.failure != "" {
		return false
	}
	if _, ok := a.kernel.(changeListKernel); !ok {
		return true
	}
	l := &state.lists
	return l.read && l.failed == nil && !l.running && len(l.queue) == 0 && l.projected == l.statusGen
}

func (a *App) vcsChangeListsBusy(t vcsTarget) bool {
	return t.view.isBusy() || t.view.checks != nil || t.view.rollback != nil ||
		t.view.deleteModal != nil || !a.vcsListsReady(t.state)
}

func (a *App) currentVcsTarget(p *project, t vcsTarget) bool {
	return a.project == p && t.state != nil && t.view.root == t.root.ID && p.stillShows(t)
}

func (r *vcsRootView) changeListOf(change *core.VcsChange) string {
	if change == nil {
		return changeListDefaultID
	}
	if id, ok := r.lists.members[change.Path]; ok && r.lists.inUse() {
		return id
	}
	return changeListDefaultID
}

func (r *vcsRootView) inActiveChangeList(change *core.VcsChange) bool {
	if change == nil || !r.lists.inUse() {
		return true
	}
	return r.changeListOf(change) == r.lists.activeID()
}

func (r *vcsRootView) selectedMovableChanges() []core.VcsChange {
	if r.status == nil {
		return nil
	}
	paths := r.lists.selectedPaths()
	if len(paths) == 0 {
		return nil
	}
	chosen := make(map[string]bool, len(paths))
	for _, at := range paths {
		chosen[at] = true
	}
	var out []core.VcsChange
	for index := range r.status.Changes {
		change := r.status.Changes[index]
		if vcsSection(&change) != vcsSectionConflicts && chosen[change.Path] {
			out = append(out, change)
		}
	}
	return out
}

func (a *App) syncVcsChangeListSettings(view *vcsView, state *vcsRootView) {
	hidden := a.settings.HideChangeLists
	if state == nil || state.lists.hidden == hidden {
		return
	}
	if hidden {
		state.lists.clearSelection()
		state.selected = ""
		state.lists.resetDialog()
	}
	if view.roots[view.root] == state {
		view.reset()
	}
	state.lists.hidden = hidden
	state.collectRows()
	a.invalidator.Invalidate()
}

func (a *App) queueVcsChangeLists(p *project, t vcsTarget, job changeListJob) {
	if !p.stillShows(t) {
		return
	}
	t.state.lists.enqueue(job)
	a.nextVcsChangeListJob(p, t)
}

func (a *App) nextVcsChangeListJob(p *project, t vcsTarget) {
	l := &t.state.lists
	if l.running || len(l.queue) == 0 {
		return
	}
	job := l.queue[0]
	l.queue = l.queue[1:]
	kernel, ok := a.kernel.(changeListKernel)
	if !ok {
		l.read, l.failed, l.state = true, nil, defaultChangeLists()
		l.members, l.scope, l.projected = nil, nil, l.statusGen
		l.pick = l.activeID()
		t.state.collectRows()
		if job.then != nil {
			job.then(a, nil)
		}
		a.nextVcsChangeListJob(p, t)
		return
	}
	root := vcsChangeListRoot(p, t)
	var statusChanges []core.VcsChange
	if t.state.status != nil {
		statusChanges = t.state.status.Changes
	}
	spec := vcsChangeListStore(t.window.Vcs, root)
	statusGen, s := l.statusGen, a.store
	l.running = true
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		files := vcsChangeListFiles(root, statusChanges)
		answer, err := reduceStoredChangeListsAt(ctx, s, spec, kernel, files, job)
		// A commit acts on this projection. If Core made no edits, there was
		// no compare-and-save to catch another window moving a checked file.
		if err == nil && job.action == nil && job.then != nil {
			err = checkStoredChangeLists(s, spec, answer.state)
		}
		return func(a *App) {
			l.running = false
			if !p.stillShows(t) {
				l.queue = nil
				l.resetDialog()
				return
			}
			if errors.Is(err, errChangeListsMoved) && job.retries < changeListRetries {
				job.retries++
				l.queue = append([]changeListJob{job}, l.queue...)
				a.nextVcsChangeListJob(p, t)
				return
			}
			a.applyVcsChangeLists(t, root, files, statusGen, job, answer, err)
			if job.then != nil {
				job.then(a, err)
			}
			a.nextVcsChangeListJob(p, t)
		}
	})
}

func (a *App) applyVcsChangeLists(t vcsTarget, root string, files []core.ChangeListFile, statusGen int, job changeListJob, answer changeListAnswer, err error) {
	l := &t.state.lists
	if statusGen != l.statusGen {
		// refreshVcsStatus has already queued a projection for the newer status.
		return
	}
	if err != nil {
		if job.action == nil {
			// Keep the last known grouping visible. Clearing memberships would
			// make excluded files appear to move into the default list. The
			// failure disables check-in until a fresh projection succeeds.
			l.failed, l.scope = err, nil
			a.operationFailed("vcs_changelists", documentLogError(err))
			t.state.collectRows()
			a.invalidator.Invalidate()
		}
		return
	}
	l.read, l.root, l.failed, l.state = true, root, nil, answer.state
	l.pick = l.activeID()
	l.members, l.scope, l.projected = nil, answer.scope, statusGen
	if len(answer.members) > 0 {
		l.members = make(map[string]string, len(answer.members))
		for i, member := range answer.members {
			l.members[files[i].Path] = member
		}
	}
	t.state.collectRows()
	a.invalidator.Invalidate()
}

func (a *App) vcsChangeListFailed(err error) {
	a.notifyError(a.text.Commit.Failed(err.Error()))
	a.operationFailed("vcs_changelists", documentLogError(err))
}

func (a *App) vcsChangeListAction(p *project, t vcsTarget, operation string, surface actionSurface, action core.ChangeListAction, follow func(core.ChangeListState) *core.ChangeListAction, done func(a *App, err error)) {
	a.performed(operation, surface)
	a.queueVcsChangeLists(p, t, changeListJob{action: &action, follow: follow, then: func(a *App, err error) {
		if err != nil && done == nil {
			a.vcsChangeListFailed(err)
		}
		if done != nil {
			done(a, err)
		}
	}})
}

func (a *App) activateVcsChangeList(p *project, t vcsTarget, id string) {
	if !a.currentVcsTarget(p, t) || !a.vcsListsReady(t.state) || t.view.busy != "" || t.view.rollback != nil ||
		t.view.deleteModal != nil || t.state.lists.dialog != changeListNoDialog || t.state.lists.hidden || id == t.state.lists.activeID() {
		return
	}
	t.state.lists.clearSelection()
	t.state.selected = ""
	t.view.reset()
	a.vcsChangeListAction(p, t, "vcs.changelists.activate", surfaceButton, core.ChangeListAction{Type: "activate", ID: id}, nil, nil)
}

func (a *App) moveVcsToChangeList(p *project, t vcsTarget, changes []core.VcsChange, id string, surface actionSurface) {
	if !a.currentVcsTarget(p, t) || a.vcsChangeListsBusy(t) || t.state.lists.hidden || t.state.lists.dialog != changeListNoDialog {
		return
	}
	files := vcsChangeListFiles(vcsChangeListRoot(p, t), changes)
	if len(files) == 0 {
		return
	}
	t.state.lists.clearSelection()
	t.state.selected = ""
	a.vcsChangeListAction(p, t, "vcs.changelists.move", surface, core.ChangeListAction{Type: "move", ID: id, Files: &files}, nil, nil)
}

func (a *App) openVcsChangeListDialog(p *project, t vcsTarget, dialog changeListDialog, move []core.VcsChange) {
	if !a.currentVcsTarget(p, t) || a.vcsChangeListsBusy(t) || t.state.lists.hidden {
		return
	}
	var files []core.ChangeListFile
	if dialog == changeListCreate && len(move) != 0 {
		files = vcsChangeListFiles(vcsChangeListRoot(p, t), move)
		if len(files) == 0 {
			return
		}
	}
	t.state.lists.openDialog(dialog, files)
}

func (a *App) closeVcsChangeListDialog(t vcsTarget) {
	if t.state != nil {
		t.state.lists.closeDialog()
	}
}

func (a *App) submitVcsChangeListName(p *project, t vcsTarget) {
	if !a.currentVcsTarget(p, t) || a.vcsChangeListsBusy(t) || t.state.lists.hidden {
		return
	}
	l := &t.state.lists
	if l.dialog != changeListCreate && l.dialog != changeListRename {
		return
	}
	done := func(a *App, err error) {
		var kernelErr *core.Error
		switch {
		case err == nil:
			a.closeVcsChangeListDialog(t)
		case errors.As(err, &kernelErr) && kernelErr.Code == core.CodeInvalidRequest:
			l.nameError = i18n.Shared(a.language(), "git.changelists.invalidName")
			a.operationRejected("vcs_changelists", "invalid_name")
		default:
			l.nameError = err.Error()
			a.operationFailed("vcs_changelists", documentLogError(err))
		}
	}
	action, follow := l.nameAction()
	a.vcsChangeListAction(p, t, "vcs.changelists."+action.Type, surfaceButton, action, follow, done)
}

func (a *App) removeVcsChangeList(p *project, t vcsTarget) {
	if !a.currentVcsTarget(p, t) || a.vcsChangeListsBusy(t) || t.state.lists.hidden || t.state.lists.dialog != changeListDelete {
		return
	}
	l := &t.state.lists
	a.vcsChangeListAction(p, t, "vcs.changelists.remove", surfaceButton, core.ChangeListAction{Type: "remove", ID: l.target}, nil, func(a *App, err error) {
		a.closeVcsChangeListDialog(t)
		if err != nil {
			a.vcsChangeListFailed(err)
		}
	})
}

func (a *App) clickVcsChangeRow(p *project, t vcsTarget, change core.VcsChange, mods gfx.Modifiers) {
	if !a.currentVcsTarget(p, t) {
		return
	}
	a.selectChangeRow(&t.state.lists, t.state.paths, change.Path, mods)
	t.state.selected = t.state.lists.selected
}

func (a *App) vcsChangeListUI(p *project, t vcsTarget) changeListUI {
	lang := a.language()
	return changeListUI{
		state:         &t.state.lists,
		busy:          a.vcsChangeListsBusy(t),
		pickerHelp:    i18n.Shared(lang, "desktop.vcs.changelists.scopeHelp"),
		deleteDesc:    i18n.Shared(lang, "desktop.vcs.changelists.deleteDescription"),
		unavailable:   i18n.Shared(lang, "desktop.vcs.changelists.unavailable"),
		onActivate:    func(id string) { a.activateVcsChangeList(p, t, id) },
		onOpenDialog:  func(dialog changeListDialog) { a.openVcsChangeListDialog(p, t, dialog, nil) },
		onCloseDialog: func() { a.closeVcsChangeListDialog(t) },
		onSubmitName:  func() { a.submitVcsChangeListName(p, t) },
		onRemove:      func() { a.removeVcsChangeList(p, t) },
	}
}

func (a *App) drawVcsChangeListBar(p *project, t vcsTarget) {
	if _, ok := a.kernel.(changeListKernel); !ok || t.state == nil {
		return
	}
	if t.state.lists.hidden {
		if t.state.lists.failed != nil {
			a.panelMessage(i18n.Shared(a.language(), "desktop.vcs.changelists.unavailable"), a.theme.Danger)
		}
		return
	}
	ui.Part("vcs-changelist-bar")
	ui.Column().FillWidth().Shrink(0).Children(func() {
		a.drawChangeListBarFor(a.vcsChangeListUI(p, t))
	})
}

func (a *App) drawVcsChangeListDialog(p *project, t vcsTarget) {
	a.drawChangeListDialogFor(a.vcsChangeListUI(p, t))
}

func (a *App) vcsChangeListMenuItems(p *project, t vcsTarget, change core.VcsChange, menu *ui.MenuItems) {
	if t.state == nil || vcsSection(&change) == vcsSectionConflicts || t.state.lists.hidden {
		return
	}
	busy := a.vcsChangeListsBusy(t)
	if t.state.lists.marked[change.Path] {
		if sel := t.state.selectedMovableChanges(); len(sel) > 1 {
			a.changeListBatchMenuFor(&t.state.lists, len(sel), menu, busy, func(id string) {
				a.moveVcsToChangeList(p, t, sel, id, surfaceContextMenu)
			})
			return
		}
	}
	a.changeListMenuItemsFor(&t.state.lists, t.state.changeListOf(&change), menu, busy,
		func(id string) { a.moveVcsToChangeList(p, t, []core.VcsChange{change}, id, surfaceContextMenu) },
		func() { a.openVcsChangeListDialog(p, t, changeListCreate, []core.VcsChange{change}) },
	)
}
