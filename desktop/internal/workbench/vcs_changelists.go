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
	if t.root.Path != "" {
		return t.root.Path
	}
	if p != nil {
		return p.root
	}
	return ""
}

func vcsChangeListFiles(root string, changes []core.VcsChange) []core.ChangeListFile {
	files := make([]core.ChangeListFile, 0, len(changes))
	for _, change := range changes {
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
	if state == nil {
		return false
	}
	if _, ok := a.kernel.(changeListKernel); !ok {
		return true
	}
	l := &state.lists
	return l.read && l.failed == nil && (!l.inUse() || l.projected == l.statusGen)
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

func (r *vcsRootView) changeListChanges(listID string) []*core.VcsChange {
	if r.status == nil {
		return nil
	}
	var out []*core.VcsChange
	for index := range r.status.Changes {
		change := &r.status.Changes[index]
		if vcsSection(change) == vcsSectionConflicts {
			continue
		}
		if r.changeListOf(change) == listID {
			out = append(out, change)
		}
	}
	return out
}

func (r *vcsRootView) allIncluded(changes []*core.VcsChange) bool {
	if len(changes) == 0 {
		return false
	}
	for _, change := range changes {
		if !r.included(change) {
			return false
		}
	}
	return true
}

func (r *vcsRootView) activeIncludedCount() int {
	if r.status == nil {
		return 0
	}
	count := 0
	for index := range r.status.Changes {
		change := &r.status.Changes[index]
		if vcsSection(change) != vcsSectionConflicts && r.inActiveChangeList(change) && r.included(change) {
			count++
		}
	}
	return count
}

func (r *vcsRootView) selectablePaths() []string {
	if r.status == nil {
		return nil
	}
	paths := make([]string, 0, len(r.rows))
	for _, row := range r.rows {
		if row.change >= 0 && row.change < len(r.status.Changes) {
			paths = append(paths, r.status.Changes[row.change].Path)
		}
	}
	return paths
}

func (r *vcsRootView) selectedMovableChanges() []core.VcsChange {
	if r.status == nil {
		return nil
	}
	paths := r.lists.batchTargets
	if len(paths) == 0 && len(r.lists.marked) > 0 {
		for at := range r.lists.marked {
			paths = append(paths, at)
		}
	}
	if len(paths) == 0 && r.lists.selected != "" {
		paths = []string{r.lists.selected}
	}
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

func (a *App) syncVcsChangeListSettings(p *project, t vcsTarget) {
	if t.state == nil {
		return
	}
	hidden := a.settings.HideChangeLists
	if hidden == t.state.lists.hidden {
		return
	}
	if hidden {
		t.state.lists.clearSelection()
		t.state.selected = ""
		t.state.lists.closeDialog()
	}
	t.state.lists.hidden = hidden
	t.state.collectRows()
	a.invalidator.Invalidate()
}

func (a *App) queueVcsChangeLists(p *project, t vcsTarget, job changeListJob) {
	if t.state == nil {
		return
	}
	l := &t.state.lists
	if job.action == nil && job.then == nil {
		for _, waiting := range l.queue {
			if waiting.action == nil && waiting.then == nil {
				return
			}
		}
	}
	l.queue = append(l.queue, job)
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
	files := vcsChangeListFiles(root, statusChanges)
	spec := vcsChangeListStore(t.window.Vcs, root)
	statusGen, s := l.statusGen, a.store
	l.running = true
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		answer, err := reduceStoredChangeListsAt(ctx, s, spec, kernel, files, job)
		return func(a *App) {
			l.running = false
			if !p.stillShows(t) {
				return
			}
			if errors.Is(err, errChangeListsMoved) && job.retries < changeListRetries {
				job.retries++
				l.queue = append([]changeListJob{job}, l.queue...)
				a.nextVcsChangeListJob(p, t)
				return
			}
			a.applyVcsChangeLists(p, t, root, statusGen, job, answer, err)
			if job.then != nil {
				job.then(a, err)
			}
			a.nextVcsChangeListJob(p, t)
		}
	})
}

func (a *App) applyVcsChangeLists(p *project, t vcsTarget, root string, statusGen int, job changeListJob, answer changeListAnswer, err error) {
	l := &t.state.lists
	if err != nil {
		if job.action == nil {
			l.failed, l.members, l.scope = err, nil, nil
			a.operationFailed("vcs_changelists", documentLogError(err))
			t.state.collectRows()
			a.invalidator.Invalidate()
		}
		return
	}
	l.read, l.root, l.failed, l.state = true, root, nil, answer.state
	l.pick = l.activeID()
	if statusGen != l.statusGen || root != vcsChangeListRoot(p, t) {
		return
	}
	l.members, l.scope, l.projected = nil, answer.scope, statusGen
	if t.state.status != nil && len(answer.members) == len(t.state.status.Changes) {
		l.members = make(map[string]string, len(answer.members))
		for i := range t.state.status.Changes {
			l.members[t.state.status.Changes[i].Path] = answer.members[i]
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
	if t.state == nil || id == t.state.lists.activeID() {
		return
	}
	t.state.lists.clearSelection()
	t.state.selected = ""
	t.view.reset()
	a.vcsChangeListAction(p, t, "vcs.changelists.activate", surfaceButton, core.ChangeListAction{Type: "activate", ID: id}, nil, nil)
}

func (a *App) moveVcsToChangeList(p *project, t vcsTarget, changes []core.VcsChange, id string, surface actionSurface) {
	if t.state == nil || len(changes) == 0 {
		return
	}
	t.state.lists.clearSelection()
	t.state.selected = ""
	if t.view.checks != nil || t.view.checking {
		t.view.reset()
	}
	files := vcsChangeListFiles(vcsChangeListRoot(p, t), changes)
	a.vcsChangeListAction(p, t, "vcs.changelists.move", surface, core.ChangeListAction{Type: "move", ID: id, Files: &files}, nil, nil)
}

func (a *App) openVcsChangeListDialog(p *project, t vcsTarget, dialog changeListDialog, move []core.VcsChange) {
	if t.state == nil {
		return
	}
	l := &t.state.lists
	l.dialog, l.nameError, l.move = dialog, "", nil
	l.target = l.activeID()
	l.name.SetText("")
	switch dialog {
	case changeListCreate:
		if len(move) > 0 {
			l.move = vcsChangeListFiles(vcsChangeListRoot(p, t), move)
		}
	case changeListRename:
		if list, ok := l.list(l.target); ok {
			l.name.SetText(list.Name)
		}
	}
}

func (a *App) closeVcsChangeListDialog(t vcsTarget) {
	if t.state != nil {
		t.state.lists.closeDialog()
	}
}

func (a *App) submitVcsChangeListName(p *project, t vcsTarget) {
	if t.state == nil {
		return
	}
	l := &t.state.lists
	name := l.name.Text()
	done := func(a *App, err error) {
		var kernelErr *core.Error
		switch {
		case err == nil:
			a.closeVcsChangeListDialog(t)
		case errors.As(err, &kernelErr) && kernelErr.Code == core.CodeInvalidRequest:
			l.nameError = i18n.Shared(a.language(), "git.changelists.invalidName")
		default:
			l.nameError = err.Error()
			a.operationFailed("vcs_changelists", documentLogError(err))
		}
	}
	if l.dialog == changeListRename {
		a.vcsChangeListAction(p, t, "vcs.changelists.rename", surfaceButton, core.ChangeListAction{Type: "rename", ID: l.target, Name: name}, nil, done)
		return
	}
	id, move := newChangeListID(), l.move
	var follow func(core.ChangeListState) *core.ChangeListAction
	if len(move) > 0 {
		follow = func(core.ChangeListState) *core.ChangeListAction {
			files := move
			return &core.ChangeListAction{Type: "move", ID: id, Files: &files}
		}
	}
	a.vcsChangeListAction(p, t, "vcs.changelists.create", surfaceButton, core.ChangeListAction{Type: "create", ID: id, Name: name}, follow, done)
}

func (a *App) removeVcsChangeList(p *project, t vcsTarget) {
	if t.state == nil {
		return
	}
	l := &t.state.lists
	if t.view.checks != nil || t.view.checking {
		t.view.reset()
	}
	a.vcsChangeListAction(p, t, "vcs.changelists.remove", surfaceButton, core.ChangeListAction{Type: "remove", ID: l.target}, nil, func(a *App, err error) {
		a.closeVcsChangeListDialog(t)
		if err != nil {
			a.vcsChangeListFailed(err)
		}
	})
}

func (a *App) clickVcsChangeRow(p *project, t vcsTarget, change core.VcsChange, mods gfx.Modifiers) {
	if t.state == nil {
		return
	}
	l := &t.state.lists
	action := core.ChooseRow(change.Path)
	switch {
	case mods&ui.Primary != 0:
		action = core.ToggleRow(change.Path)
	case mods&gfx.ModifierShift != 0:
		action = core.ExtendRow(change.Path)
	}
	rows := t.state.selectablePaths()
	selection := l.rowSelection()
	ctx, cancel := context.WithTimeout(context.Background(), kernelCallTimeout)
	defer cancel()
	result, err := a.kernel.ReduceRowSelection(ctx, rows, selection, action)
	if err != nil {
		a.operationFailed("changes_selection", err)
		a.notifyError(a.text.Errors.Core(err.Error()))
		return
	}
	if result.Rejection != "" {
		return
	}
	l.selected = ""
	if result.Selection.Selected != nil {
		l.selected = *result.Selection.Selected
	}
	t.state.selected = l.selected
	l.marked = nil
	if len(result.Selection.Marked) > 0 {
		l.marked = make(map[string]bool, len(result.Selection.Marked))
		for _, at := range result.Selection.Marked {
			l.marked[at] = true
		}
	}
	l.anchor = result.Selection.Anchor
	l.batchTargets = result.Targets
}

func (a *App) vcsChangeListUI(p *project, t vcsTarget) changeListUI {
	lang := a.language()
	return changeListUI{
		state:       &t.state.lists,
		busy:        t.view.isBusy() || t.view.checks != nil || t.view.rollback != nil,
		pickerHelp:  i18n.Shared(lang, "desktop.vcs.changelists.scopeHelp"),
		deleteDesc:  i18n.Shared(lang, "desktop.vcs.changelists.deleteDescription"),
		unavailable: i18n.Shared(lang, "desktop.vcs.changelists.unavailable"),
		onActivate:  func(id string) { a.activateVcsChangeList(p, t, id) },
		onOpenDialog: func(dialog changeListDialog, move []core.ChangeListFile) {
			a.openVcsChangeListDialog(p, t, dialog, nil)
			if dialog == changeListCreate && len(move) > 0 {
				t.state.lists.move = move
			}
		},
		onCloseDialog: func() { a.closeVcsChangeListDialog(t) },
		onSubmitName:  func() { a.submitVcsChangeListName(p, t) },
		onRemove:      func() { a.removeVcsChangeList(p, t) },
	}
}

func (a *App) drawVcsChangeListBar(p *project, t vcsTarget) {
	if _, ok := a.kernel.(changeListKernel); !ok || t.state == nil || t.state.lists.hidden {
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
	busy := t.view.isBusy() || t.view.checks != nil || t.view.rollback != nil
	if sel := t.state.selectedMovableChanges(); len(sel) > 1 && t.state.lists.marked[change.Path] {
		a.changeListBatchMenuFor(&t.state.lists, len(sel), menu, busy, func(id string) {
			a.moveVcsToChangeList(p, t, sel, id, surfaceContextMenu)
		})
		return
	}
	a.changeListMenuItemsFor(&t.state.lists, t.state.changeListOf(&change), menu, busy,
		func(id string) { a.moveVcsToChangeList(p, t, []core.VcsChange{change}, id, surfaceContextMenu) },
		func() { a.openVcsChangeListDialog(p, t, changeListCreate, []core.VcsChange{change}) },
	)
}
