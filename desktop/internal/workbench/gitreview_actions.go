package workbench

import (
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// openChange opens what a double click on a change of the Commit window shows: the Diff of a
// file, or the listing of a summarized untracked directory. surface is where the user asked.
func (a *App) openChange(p *project, change core.GitChange, surface actionSurface) {
	if strings.HasSuffix(change.Path, "/") {
		a.openUntracked(p, change.Path)
		return
	}
	if files := p.commitDiffFiles(change); files != nil {
		a.openWorkingDiff(p, p.git.repositoryRoot(p.root), change, files, diffOrigin{treeOrder: true}, surface)
		return
	}
	a.openDiff(p, change, surface)
}

// changeMenuItems are the Git actions of one change of the Commit window. They apply to the
// change the menu was opened for, never to a row index, which moves when the status reloads.
func (a *App) changeMenuItems(p *project, change core.GitChange) func(*ui.MenuItems) {
	return func(menu *ui.MenuItems) {
		menu.WidthRange(220, 320)
		if sel := p.selectedChanges(); len(sel) > 1 && p.lists.marked[change.Path] && !p.lists.hidden {
			a.changeListBatchMenu(p, sel, menu)
			return
		}
		if _, ok := a.reviewKernel(); !ok {
			a.changeListMenuItems(p, change, menu)
			return
		}
		lang := a.language()
		folder := strings.HasSuffix(change.Path, "/")
		full := filepath.Join(p.git.repositoryRoot(p.root), filepath.FromSlash(strings.TrimSuffix(change.Path, "/")))
		deleted := strings.ContainsRune(change.Status, 'D')
		if !folder && !deleted && menu.Item(i18n.Shared(lang, "desktop.files.open")).Clicked() {
			ui.After(func() {
				a.performed("git.change.open", surfaceContextMenu)
				a.openFile(p, full)
			})
		}
		if folder {
			if menu.Item(i18n.Shared(lang, "desktop.gitReview.untrackedMenu")).Clicked() {
				ui.After(func() { a.openUntracked(p, change.Path) })
			}
		} else if menu.Item(i18n.Shared(lang, "git.showDiff")).Clicked() {
			ui.After(func() { a.openChange(p, change, surfaceContextMenu) })
		}
		tracked := !change.Untracked && change.Status != "??" && !strings.HasSuffix(change.Status, "A") && !strings.HasPrefix(change.Status, "A")
		if !folder && tracked && menu.Item(i18n.Shared(lang, "git.blame.annotate")).Clicked() {
			ui.After(func() { a.openBlame(p, change.Path) })
		}
		menu.Separator()
		if menu.Item(i18n.Shared(lang, "vcs.commitFiles.commitFiles")).Icon(a.actionIcon(actionicons.Commit)).Disabled(p.commit.busy || p.commit.stagingActive() || !canPrepareProjectCommitChanges(p, []core.GitChange{change})).Clicked() {
			ui.After(func() {
				a.prepareCommitSelection(p, p.git.repositoryRoot(p.root), []core.GitChange{change}, true, surfaceContextMenu)
			})
		}
		untracked := change.Untracked || change.Status == "??"
		if menu.Item(a.changeStagingLabel(change)).Disabled(p.commit.busy || !change.CanToggleStaging).Clicked() {
			ui.After(func() { a.stageChange(p, change) })
		}
		if untracked {
			if menu.Item(i18n.Shared(lang, "desktop.git.excludeLocally")).Clicked() {
				ui.After(func() { a.excludeLocally(p, change) })
			}
			if menu.Item(i18n.Shared(lang, "git.addToGitignore")).Clicked() {
				ui.After(func() { a.addToGitignore(p, change) })
			}
		}
		a.changeListMenuItems(p, change, menu)
		menu.Separator()
		if menu.Item(i18n.Shared(lang, "git.rollback")).Destructive().Clicked() {
			ui.After(func() { a.openRollback(p, []core.GitChange{change}) })
		}
		rel, inside := projectRelative(p.root, full)
		if !deleted && inside && rel != "" && menu.Item(i18n.Shared(lang, "desktop.files.delete")).Clicked() {
			ui.After(func() { a.openTreeRemoval(p, []string{rel}) })
		}
		menu.Separator()
		// The placeholder path of a remote workspace's file is nothing the file manager can show.
		if !deleted && p.remote == nil && menu.Item(revealLabel(lang)).Clicked() {
			ui.After(func() {
				a.performed("git.change.reveal", surfaceContextMenu)
				a.revealPath(full)
			})
		}
		a.copyPathMenu(menu, full, true, "git.change")
	}
}

func (a *App) changeStagingLabel(change core.GitChange) string {
	lang := a.language()
	switch {
	case change.Untracked || change.Status == "??":
		return i18n.Shared(lang, "vcs.commitFiles.addToVcs")
	case stagesChange(change):
		return i18n.Shared(lang, "desktop.files.stage")
	default:
		return i18n.Shared(lang, "desktop.files.unstage")
	}
}
