package workbench

import (
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// This file is the Git submenu of one file, which the project tree, an editor tab and the editor
// share (the file half of matrix id git-explorer-context-actions, plus the blame, comparison,
// rollback and history actions the Git tool window already runs). Each item applies to the file
// the menu was opened for: a changed file can be committed, staged and compared first, a file the
// repository does not track shows no blame, and a file without a change shows no rollback. The
// editor's menu adds the history of the caret's lines and the change marker under the caret.

// gitMenuBranches bounds the branches the compare submenu lists.
const gitMenuBranches = 30

// fileGitMenu declares the Git submenu of the file at full. d is the file's editor when the menu is
// the editor's, and nil otherwise. The file is found in the status by its path below the
// repository root, so a project inside a repository finds its files too. It is a no-op outside
// the project's repository.
func (a *App) fileGitMenu(c ui.C, p *project, menu *ui.MenuItems, full string, d *document) {
	if !p.git.isRepository() {
		return
	}
	rel, ok := gitRelativePath(p.git.repositoryRoot(p.root), full)
	if !ok {
		return
	}
	lang := a.language()
	change, changed := p.git.changeAt(rel)
	tracked := !changed || (!change.Untracked && change.Status != "??" && !strings.HasPrefix(change.Status, "A"))
	menu.Sub(i18n.Shared(lang, "desktop.files.gitSubmenu"), func(sub *ui.MenuItems) {
		sub.WidthRange(220, 300)
		if changed {
			stage := !change.Staged || change.Worktree
			if change.CanToggleStaging && stage && sub.Item(i18n.Shared(lang, "desktop.files.stageAndCommit")).Icon(a.actionIcon(actionicons.Commit)).Clicked() {
				c.After(func() {
					a.performed("git.contextMenu.stageAndCommit", surfaceContextMenu)
					a.stageChangeAndShowCommit(p, change)
				})
			}
			if change.CanToggleStaging {
				item := i18n.Shared(lang, "desktop.files.stage")
				if !stage {
					item = i18n.Shared(lang, "desktop.files.unstage")
				}
				if sub.Item(item).Clicked() {
					c.After(func() {
						a.performed("git.contextMenu.stage", surfaceContextMenu)
						a.stageChange(p, change)
					})
				}
			}
			if sub.Item(i18n.Shared(lang, "desktop.files.showDiff")).Icon(a.actionIcon(actionicons.Diff)).Clicked() {
				c.After(func() { a.openDiff(p, change, surfaceContextMenu) })
			}
			sub.Separator()
		}
		if tracked {
			if d != nil {
				blameLabel := i18n.Shared(lang, "git.blame.annotate")
				if d.annotate.active {
					blameLabel = i18n.Shared(lang, "git.blame.hide")
				}
				if sub.Item(blameLabel).Clicked() {
					c.After(func() { a.toggleBlameAnnotate(p, d, surfaceContextMenu) })
				}
			} else if sub.Item(i18n.Shared(lang, "git.blame.annotate")).Clicked() {
				c.After(func() { a.openBlame(p, rel) })
			}
		}
		if sub.Item(i18n.Shared(lang, "desktop.files.showHistory")).Icon(a.actionIcon(actionicons.History)).Clicked() {
			c.After(func() { a.showFileHistory(p, rel) })
		}
		if d != nil {
			if sub.Item(i18n.Shared(lang, "desktop.editorMenu.lineHistory")).Clicked() {
				c.After(func() { a.startLineHistory(p, d, surfaceContextMenu) })
			}
			line, _ := d.view.CaretUTF16()
			a.gitHunkMenu(c, p, d, sub, line)
		}
		a.gitFileCompareMenu(c, p, sub, full)
		if changed {
			sub.Separator()
			if sub.Item(i18n.Shared(lang, "git.rollback")).Icon(a.actionIcon(actionicons.Revert)).Destructive().Clicked() {
				c.After(func() { a.openRollback(p, []core.GitChange{change}) })
			}
		}
	}).Icon(a.actionIcon(actionicons.Vcs))
}

// gitHunkMenu declares the submenu of the change marker that covers the zero-based line of d:
// show what it replaced, stage it, or revert it, as the marker's popover does. A line no marker
// covers shows none.
func (a *App) gitHunkMenu(c ui.C, p *project, d *document, menu *ui.MenuItems, line int) {
	if d.virtual || !a.gitGutterEnabled() {
		return
	}
	h, ok := gitHunkAtLine(d.gutter.hunks, line)
	if !ok {
		return
	}
	lang := a.language()
	menu.Sub(i18n.Shared(lang, "desktop.contextMenu.gitChange"), func(sub *ui.MenuItems) {
		if sub.Item(i18n.Shared(lang, "desktop.contextMenu.showGitChange")).Icon(a.actionIcon(actionicons.Diff)).Clicked() {
			c.After(func() {
				a.performed("git.gutter.peek", surfaceContextMenu)
				a.openGitGutterPeek(p, d, h, line)
			})
		}
		if sub.Item(i18n.Shared(lang, "desktop.git.gutter.stage")).Disabled(d.dirty()).Clicked() {
			c.After(func() { a.stageGitGutter(p, d, h) })
		}
		if sub.Item(i18n.Shared(lang, "desktop.git.gutter.revert")).Icon(a.actionIcon(actionicons.Revert)).Clicked() {
			c.After(func() { a.revertGitGutter(p, d, surfaceContextMenu) })
		}
	})
}

// repositoryOwningFile is the repository that tracks the file at full: the deepest nested
// repository containing it, or the project's own repository.
func (p *project) repositoryOwningFile(full string) (id, root string, ok bool) {
	if owner := p.nestedOwner(full); owner != "" {
		repo, found := p.nested.repo(owner)
		if !found {
			return "", "", false
		}
		return repo.id, repo.root, true
	}
	if !p.git.isRepository() {
		return "", "", false
	}
	root = p.git.repositoryRoot(p.root)
	if _, inside := gitRelativePath(root, full); !inside {
		return "", "", false
	}
	return p.ownID(), root, true
}

// gitCompareMenu declares the repository-wide compare submenu: each local branch of the log's
// repository, and the working tree's differences with it.
func (a *App) gitCompareMenu(c ui.C, p *project, sub *ui.MenuItems) {
	lang := a.language()
	var branches []core.GitReference
	for _, r := range p.log.refs.References {
		if r.Kind == "local" && len(branches) < gitMenuBranches {
			branches = append(branches, r)
		}
	}
	if len(branches) == 0 {
		return
	}
	sub.Sub(i18n.Shared(lang, "desktop.files.compareBranch"), func(branchMenu *ui.MenuItems) {
		for _, r := range branches {
			ref := r
			if branchMenu.Item(ref.ShortName).Clicked() {
				c.After(func() { a.compareReferences(p, ref, nil) })
			}
		}
	})
}

// gitFileCompareMenu declares the compare submenu of the file at full: each local branch of the
// repository that tracks it, and the file's differences with that branch.
func (a *App) gitFileCompareMenu(c ui.C, p *project, sub *ui.MenuItems, full string) {
	lang := a.language()
	repoID, root, ok := p.repositoryOwningFile(full)
	if !ok {
		return
	}
	rel, ok := gitRelativePath(root, full)
	if !ok {
		return
	}
	var references []core.GitReference
	if repoID == p.logRepoID() {
		references = p.log.refs.References
	} else if cached, found := p.nested.references[repoID]; found && cached.err == nil {
		for i := range cached.sections {
			references = append(references, cached.sections[i].refs...)
		}
	}
	var branches []core.GitReference
	for _, r := range references {
		if r.Kind == "local" && len(branches) < gitMenuBranches {
			branches = append(branches, r)
		}
	}
	if len(branches) == 0 {
		return
	}
	sub.Sub(i18n.Shared(lang, "desktop.files.compareBranch"), func(branchMenu *ui.MenuItems) {
		for _, r := range branches {
			ref := r
			if branchMenu.Item(ref.ShortName).Clicked() {
				c.After(func() { a.compareReferencesAt(p, root, ref, nil, rel) })
			}
		}
	})
}

// showFileHistory shows the Git tool window's Log tab narrowed to the commits that changed the file
// at rel, which is relative to the repository root.
func (a *App) showFileHistory(p *project, rel string) {
	a.performed("git.showFileHistory", surfaceContextMenu)
	a.layout.gitTab = gitTabLog
	if !a.chrome.isOpen(catalogIndex[itemGit]) {
		a.reduceChrome(core.SetChromeOpen(itemGit, true))
	}
	a.showLogFileHistory(p, filepath.ToSlash(rel))
}
