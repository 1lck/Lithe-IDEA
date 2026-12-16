package workbench

import (
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares what the Commit and plugin VCS tool windows show of local ChangeLists:
// the bar over the change list that picks the active list and creates, renames or deletes one,
// the "Move to ChangeList" submenus, and the create/rename/delete dialogs. Git state and actions
// are in changelists.go; plugin VCS provider wiring is in vcs_changelists.go.

// changeListPickerWidth is the width of the list picker of the bar.
const changeListPickerWidth = 220

// changeListUI binds a shared ChangeList bar and modal dialog to either Git or a plugin VCS target.
type changeListUI struct {
	state         *changeListState
	busy          bool
	pickerHelp    string
	deleteDesc    string
	unavailable   string
	onActivate    func(id string)
	onOpenDialog  func(dialog changeListDialog, move []core.ChangeListFile)
	onCloseDialog func()
	onSubmitName  func()
	onRemove      func()
}

// changeListName is how a list is shown: the default one by its translated name.
func (a *App) changeListName(list core.ChangeList) string {
	if list.ID == changeListDefaultID || list.Name == "" {
		return a.text.Commit.ChangeList
	}
	return list.Name
}

// changeListNameByID is how the list id is shown.
func (a *App) changeListNameByID(p *project, id string) string {
	return a.changeListNameByState(&p.lists, id)
}

// changeListNameByState formats the display label of list id from l.
func (a *App) changeListNameByState(l *changeListState, id string) string {
	list, ok := l.list(id)
	if !ok {
		list = core.ChangeList{ID: id}
	}
	return a.changeListName(list)
}

func (a *App) gitChangeListUI(p *project) changeListUI {
	lang := a.language()
	return changeListUI{
		state:       &p.lists,
		busy:        p.commit.busy,
		pickerHelp:  i18n.Shared(lang, "native.stageAllAndCommitUseTheCurrentChangeList"),
		deleteDesc:  i18n.Shared(lang, "native.filesReturnToTheDefaultChangeListAndMayBeIncludedByStageAllTheirGitStagingStateIsUnchanged"),
		unavailable: i18n.Shared(lang, "git.changelists.unavailable"),
		onActivate:  func(id string) { a.activateChangeList(p, id) },
		onOpenDialog: func(dialog changeListDialog, move []core.ChangeListFile) {
			l := &p.lists
			l.dialog, l.nameError, l.move = dialog, "", nil
			l.target = l.activeID()
			l.name.SetText("")
			switch dialog {
			case changeListCreate:
				l.move = move
			case changeListRename:
				if list, ok := l.list(l.target); ok {
					l.name.SetText(list.Name)
				}
			}
		},
		onCloseDialog: func() { a.closeChangeListDialog(p) },
		onSubmitName:  func() { a.submitChangeListName(p) },
		onRemove:      func() { a.removeChangeList(p) },
	}
}

// drawChangeListBar declares the bar over the Git change list: the active list, the buttons that
// create, rename and delete one, and why the lists cannot be used when they cannot. Whether a
// commit updates the parent repositories' references is a commit option (drawCommitOptions),
// so the bar fits a narrow tool window.
func (a *App) drawChangeListBar(p *project) {
	a.drawChangeListBarFor(a.gitChangeListUI(p))
}

// drawChangeListBarFor renders the shared ChangeList bar for cfg.
func (a *App) drawChangeListBarFor(cfg changeListUI) {
	l := cfg.state
	if _, ok := a.kernel.(changeListKernel); !ok || l == nil || l.hidden {
		return
	}
	lang, busy := a.language(), cfg.busy
	active := l.activeID()
	ids := make([]string, 0, len(l.state.Lists))
	for _, list := range l.state.Lists {
		ids = append(ids, list.ID)
	}
	if len(ids) == 0 {
		ids = []string{changeListDefaultID}
	}
	if l.pick == "" || !slices.Contains(ids, l.pick) {
		l.pick = active
	}
	unusable := !l.read || l.failed != nil
	ui.Row().Height(logToolbarHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(4).PadX(6).Children(func() {
		ui.Select(&l.pick, ids, func(id string) string { return a.changeListNameByState(l, id) }).
			Label(cfg.pickerHelp).Width(changeListPickerWidth).Shrink(1).MinWidth(0).Disabled(busy || unusable)
		if picked := l.pick; picked != active {
			l.pick = active // shown again once Core activated the list picked
			ui.After(func() { cfg.onActivate(picked) })
		}
		if a.gitIconButton(i18n.Shared(lang, "native.newChangeList"), icons.Plus, false, busy || unusable) {
			ui.After(func() { cfg.onOpenDialog(changeListCreate, nil) })
		}
		fixed := busy || unusable || active == changeListDefaultID
		if a.gitIconButton(i18n.Shared(lang, "native.renameChangeList"), icons.Pencil, false, fixed) {
			ui.After(func() { cfg.onOpenDialog(changeListRename, nil) })
		}
		if a.gitIconButton(i18n.Shared(lang, "native.deleteChangeList"), icons.Trash2, false, fixed) {
			ui.After(func() { cfg.onOpenDialog(changeListDelete, nil) })
		}
	})
	if l.failed != nil {
		ui.Paragraph(cfg.unavailable, 3).
			FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger).PadX(8)
	}
}

// changeListMenuItems adds the "Move to ChangeList" submenu of change to menu: every other
// list, then a new list that takes it.
func (a *App) changeListMenuItems(p *project, change core.GitChange, menu *ui.MenuItems) {
	a.changeListMenuItemsFor(&p.lists, p.changeListOf(change), menu, false,
		func(id string) { a.moveToChangeList(p, []core.GitChange{change}, id) },
		func() { a.openChangeListDialog(p, changeListCreate, []core.GitChange{change}) },
	)
}

// changeListMenuItemsFor adds the "Move to ChangeList" submenu for a single change or selection.
func (a *App) changeListMenuItemsFor(l *changeListState, current string, menu *ui.MenuItems, disabled bool, onMove func(id string), onCreate func()) {
	if _, ok := a.kernel.(changeListKernel); !ok || l == nil || !l.read || l.failed != nil || l.hidden {
		return
	}
	lang := a.language()
	menu.Sub(i18n.Shared(lang, "native.moveToChangeList"), func(sub *ui.MenuItems) {
		others := 0
		for _, list := range l.state.Lists {
			if list.ID == current {
				continue
			}
			others++
			id := list.ID
			if sub.Item(a.changeListName(list)).Disabled(disabled).Clicked() {
				ui.After(func() { onMove(id) })
			}
		}
		if others > 0 {
			sub.Separator()
		}
		if sub.Item(i18n.Shared(lang, "native.newChangeList")).Disabled(disabled).Clicked() {
			ui.After(onCreate)
		}
	})
}

// changeListBatchMenuFor declares the batch "Move N Selected to Change List" submenu.
func (a *App) changeListBatchMenuFor(l *changeListState, count int, menu *ui.MenuItems, disabled bool, onMove func(id string)) {
	if _, ok := a.kernel.(changeListKernel); !ok || l == nil || !l.read || l.failed != nil || l.hidden || count <= 0 {
		return
	}
	lang := a.language()
	menu.Sub(i18n.SharedFormat(lang, "desktop.changelists.moveSelected", map[string]string{"count": strconv.Itoa(count)}), func(sub *ui.MenuItems) {
		for _, list := range l.state.Lists {
			id := list.ID
			if sub.Item(a.changeListName(list)).Disabled(disabled).Clicked() {
				ui.After(func() { onMove(id) })
			}
		}
	})
}

// drawChangeListDialog declares the dialog of the lists that is open: the name of a list
// being created or renamed, or the confirmation that deletes one.
func (a *App) drawChangeListDialog(p *project) {
	a.drawChangeListDialogFor(a.gitChangeListUI(p))
}

// drawChangeListDialogFor renders the shared ChangeList create/rename/delete modal for cfg.
func (a *App) drawChangeListDialogFor(cfg changeListUI) {
	l := cfg.state
	if l == nil {
		return
	}
	lang := a.language()
	cancel := i18n.Shared(lang, "desktop.git.cancel")
	switch l.dialog {
	case changeListCreate, changeListRename:
		title := i18n.Shared(lang, "native.newChangeList")
		if l.dialog == changeListRename {
			title = i18n.Shared(lang, "native.renameChangeList")
		}
		label := i18n.Shared(lang, "native.name")
		ready := !l.running && l.name.Text() != ""
		open, submitted := true, false
		closed := ui.Modal(&open, title, ui.ModalSpec{Width: 380}, func() {
			ui.Column().FillWidth().Gap(8).Children(func() {
				submitted = ui.TextField(&l.name, label, label).FillWidth().AutoFocus().Disabled(l.running).Submitted()
				if l.nameError != "" {
					ui.Paragraph(l.nameError, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
				}
			})
		}, func() {
			if ui.Button(cancel).Outline().Clicked() {
				ui.After(cfg.onCloseDialog)
			}
			if ui.Button(i18n.Shared(lang, "ui.save")).Primary().Disabled(!ready).Clicked() {
				ui.After(cfg.onSubmitName)
			}
		})
		if submitted && ready {
			ui.After(cfg.onSubmitName)
		}
		if closed {
			ui.After(cfg.onCloseDialog)
		}
	case changeListDelete:
		open := true
		spec := ui.ModalSpec{
			Description: cfg.deleteDesc,
			Width:       420,
		}
		closed := ui.Modal(&open, i18n.Shared(lang, "native.deleteChangeList.variant2"), spec, func() {
			ui.Text(a.changeListNameByState(l, l.target)).Weight(gfx.WeightMedium)
		}, func() {
			if ui.Button(cancel).Outline().Clicked() {
				ui.After(cfg.onCloseDialog)
			}
			if ui.Button(i18n.Shared(lang, "git.delete")).Danger().Disabled(l.running).Clicked() {
				ui.After(cfg.onRemove)
			}
		})
		if closed {
			ui.After(cfg.onCloseDialog)
		}
	}
}
