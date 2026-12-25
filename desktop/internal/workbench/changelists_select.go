package workbench

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file is the selection of the Commit window's change rows (matrix id
// git-local-changelists): a plain click selects a row, a Cmd or Ctrl click adds or removes a row
// from the batch, and a Shift click selects the rows between the anchor and the clicked row. The
// batch moves the changes it holds to a change list together and scopes the toolbar rollback; it
// is dropped when the active list changes and when the changes move, so a result read for another
// list is never applied to these rows.

// selectedPaths are the paths the selection holds. The batch targets win; without marks it is the
// selected row alone.
func (p *project) selectedPaths() []string { return p.lists.selectedPaths() }

func (l *changeListState) selectedPaths() []string {
	paths := l.batchTargets
	if len(paths) == 0 && len(l.marked) > 0 {
		for at := range l.marked {
			paths = append(paths, at)
		}
	}
	if len(paths) == 0 && l.selected != "" {
		paths = []string{l.selected}
	}
	return paths
}

// selectedChanges are the changes of the project's status whose paths the selection holds, in the
// order the status lists them.
func (p *project) selectedChanges() []core.GitChange {
	paths := p.selectedPaths()
	if len(paths) == 0 {
		return nil
	}
	chosen := make(map[string]bool, len(paths))
	for _, at := range paths {
		chosen[at] = true
	}
	var out []core.GitChange
	for _, change := range p.git.status.Changes {
		if chosen[change.Path] {
			out = append(out, change)
		}
	}
	return out
}

// rollbackChanges are the active ChangeList's changes the toolbar rollback asks about, as Core
// picks them from the staged changes and the row selection (git.rollbackTargets). The answer is
// empty only when the active list is, so the toolbar asks once per click, never per paint.
func (a *App) rollbackChanges(p *project) ([]core.GitChange, error) {
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	return a.kernel.GitRollbackTargets(ctx, p.activeChanges(), p.lists.rowSelection())
}

// openToolbarRollback asks for confirmation before the changes the toolbar rollback asks about
// are rolled back.
func (a *App) openToolbarRollback(p *project) {
	changes, err := a.rollbackChanges(p)
	if err != nil {
		a.operationFailed("git_rollback_targets", err)
		a.notifyError(a.text.Errors.Core(err.Error()))
		return
	}
	a.openRollback(p, changes)
}

// rowSelection is the selection of the change rows as Core's row selection takes it.
func (l *changeListState) rowSelection() core.RowSelection {
	selection := core.RowSelection{Anchor: l.anchor}
	if l.selected != "" {
		selection.Selected = new(l.selected)
	}
	for at := range l.marked {
		selection.Marked = append(selection.Marked, at)
	}
	return selection
}

// clearChangeListSelection drops the selected row, the batch marks, their targets and the anchor.
func (l *changeListState) clearSelection() {
	l.selected = ""
	l.marked = nil
	l.batchTargets = nil
	l.anchor = ""
}

// discardSelection drops the successfully rolled back paths from the selection and keeps any
// other rows the user picked.
func (l *changeListState) discardSelection(changes []core.GitChange) {
	if len(changes) == 0 {
		return
	}
	gone := make(map[string]bool, len(changes))
	for _, change := range changes {
		gone[change.Path] = true
	}
	l.keepSelection(func(path string) bool { return !gone[path] })
}

// keepSelection drops stale paths both after Git rollback and provider status refresh.
func (l *changeListState) keepSelection(keep func(string) bool) {
	if !keep(l.selected) {
		l.selected = ""
	}
	for path := range l.marked {
		if !keep(path) {
			delete(l.marked, path)
		}
	}
	if len(l.marked) == 0 {
		l.marked = nil
	}
	kept := l.batchTargets[:0]
	for _, path := range l.batchTargets {
		if keep(path) {
			kept = append(kept, path)
		}
	}
	l.batchTargets = kept
	if len(kept) == 0 {
		l.batchTargets = nil
	}
	if !keep(l.anchor) {
		l.anchor = ""
	}
}

// clickChangeRow applies a click on the row of change with the modifiers it came with, as Core
// says (workspace.rowSelection.reduce over the changes in the order they show). A plain click
// selects the row and drops the marks; the row a double click opens is the review's business, not
// the selection's.
func (a *App) clickChangeRow(p *project, change core.GitChange, mods gfx.Modifiers) {
	a.selectChangeRow(&p.lists, p.selectableCommitPaths(), change.Path, mods)
}

func (a *App) selectChangeRow(l *changeListState, rows []string, path string, mods gfx.Modifiers) {
	action := core.ChooseRow(path)
	switch {
	case mods&ui.Primary != 0:
		action = core.ToggleRow(path)
	case mods&gfx.ModifierShift != 0:
		action = core.ExtendRow(path)
	}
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

// A range follows the displayed sections and omits files hidden by a fold. Only
// the workspace repository's changes support ChangeList multi-selection.
func (p *project) selectableCommitPaths() []string {
	f := &p.commit.files
	if f.data == nil || f.visible == nil {
		rows := make([]string, len(p.git.status.Changes))
		for i, change := range p.git.status.Changes {
			rows[i] = change.Path
		}
		return rows
	}
	rows := make([]string, 0, len(f.visible))
	for _, i := range f.visible {
		r := f.data.rows[i]
		section := &f.data.sections[r.section]
		if r.kind == commitFileLeaf && (section.repo == nil || section.repo.Role == core.RepositoryWorkspace) {
			rows = append(rows, section.changes[r.file].Path)
		}
	}
	return rows
}

// changeListBatchMenu declares the batch items of a selected change's menu: how many changes the
// move takes, then the lists to move them to.
func (a *App) changeListBatchMenu(p *project, changes []core.GitChange, menu *ui.MenuItems) {
	lang := a.language()
	if _, ok := a.reviewKernel(); ok {
		if menu.Item(i18n.Shared(lang, "vcs.commitFiles.commitFiles")).Icon(a.actionIcon(actionicons.Commit)).Disabled(!canOfferPrepareCommitSelection(p, changes)).Clicked() {
			selected := append([]core.GitChange(nil), changes...)
			ui.After(func() { a.prepareCommitSelection(p, p.git.repositoryRoot(p.root), selected, true, surfaceContextMenu) })
		}
		menu.Separator()
	}
	a.changeListBatchMenuFor(&p.lists, len(changes), menu, false, func(id string) {
		a.moveToChangeList(p, changes, id)
	})
}

// discardListResults drops what was read for the active list: the selection, the running message
// generation or plugin action, a message waiting for the user's word, and a diff still being read. A
// diff tab that was loading reads again, so its answer comes from the state the new list shows
// and the answer for the old one is never applied (loadDiff drops it by its generation).
func (a *App) discardListResults(p *project) {
	p.lists.clearSelection()
	a.cancelCommitGeneration(p)
	p.commit.ai.pending, p.commit.ai.hasPending = "", false
	p.commit.action.stop()
	for _, t := range p.diffs.list {
		if t.loading {
			a.loadDiff(p, t)
		}
	}
}
