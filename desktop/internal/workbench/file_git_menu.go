package workbench

import (
	"slices"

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
// the editor's, and nil otherwise. Menu items use the status and paths of the file's checkout.
func (a *App) fileGitMenu(p *project, menu *ui.MenuItems, full string, d *document) {
	session, ok := p.fileGitMenuSession()
	if !ok || full == "" {
		return
	}
	request := fileGitMenuRequest{project: p, path: full, open: menu.GetOpen(), session: session}
	lookup := a.fileGitLookup
	if lookup == nil || lookup.request != request {
		ui.After(func() { a.loadFileGitMenu(request) })
		return
	}
	lookup.seen = true
	if lookup.file == nil || lookup.file.Menu == nil {
		return
	}
	repoID, root, rel, ok := p.repositoryForGitFile(lookup.file, lookup.ownRoot, session)
	if !ok {
		return
	}
	// Preserve the original project-checkout rollback scope. The resolved
	// menu can also reach nested checkouts and paths unavailable to that menu.
	projectFile := false
	var editorRoot, statusRoot string
	if p.isOwnID(repoID) {
		statusRoot = p.git.repositoryRoot(p.root)
		legacyPath, inside := gitRelativePath(statusRoot, full)
		projectFile = inside && legacyPath == rel
		if projectFile && statusRoot != root {
			editorRoot = statusRoot
		}
	}
	lang := a.language()
	menuState := lookup.file.Menu
	actions := menuState.Actions
	hasChange := menuState.Change != nil
	menu.Sub(i18n.Shared(lang, "desktop.files.gitSubmenu"), func(sub *ui.MenuItems) {
		sub.WidthRange(220, 300)
		if hasChange {
			change := *menuState.Change
			if actions.StageAndCommit {
				if sub.Item(i18n.Shared(lang, "desktop.files.stageAndCommit")).Icon(a.actionIcon(actionicons.Commit)).Clicked() {
					ui.After(func() {
						a.performed("git.contextMenu.stageAndCommit", surfaceContextMenu)
						a.stageFileChange(p, repoID, root, change, true, true)
					})
				}
			}
			if actions.Stage {
				if sub.Item(i18n.Shared(lang, "desktop.files.stage")).Clicked() {
					ui.After(func() {
						a.performed("git.contextMenu.stage", surfaceContextMenu)
						a.stageFileChange(p, repoID, root, change, true, false)
					})
				}
			} else if actions.Unstage {
				if sub.Item(i18n.Shared(lang, "desktop.files.unstage")).Clicked() {
					ui.After(func() {
						a.performed("git.contextMenu.unstage", surfaceContextMenu)
						a.stageFileChange(p, repoID, root, change, false, false)
					})
				}
			}
			if actions.ShowDiff {
				if sub.Item(i18n.Shared(lang, "desktop.files.showDiff")).Icon(a.actionIcon(actionicons.Diff)).Clicked() {
					ui.After(func() {
						source := fileMenuDiffSource{repoID: repoID, session: session, editorRoot: editorRoot, root: root}
						if !source.current(p, root) {
							return
						}
						if statusRoot != "" && statusRoot != root {
							source.statusRoot = statusRoot
						}
						a.openWorkingDiff(p, root, change, diffFileChanges(p.changesOf(repoID)), diffOrigin{
							fileMenu: &source, hideRollback: !projectFile,
						}, surfaceContextMenu)
					})
				}
			}
			if actions.StageAndCommit || actions.Stage || actions.Unstage || actions.ShowDiff {
				sub.Separator()
			}
		}
		if actions.Annotate {
			if d != nil && (projectFile || d.annotate.active) {
				blameLabel := i18n.Shared(lang, "git.blame.annotate")
				if d.annotate.active {
					blameLabel = i18n.Shared(lang, "git.blame.hide")
				}
				if sub.Item(blameLabel).Clicked() {
					ui.After(func() { a.toggleBlameAnnotate(p, d, surfaceContextMenu) })
				}
			} else if sub.Item(i18n.Shared(lang, "git.blame.annotate")).Clicked() {
				ui.After(func() { a.openBlameIn(p, root, rel) })
			}
		}
		if sub.Item(i18n.Shared(lang, "desktop.files.showHistory")).Icon(a.actionIcon(actionicons.History)).Clicked() {
			ui.After(func() { a.showFileHistory(p, repoID, rel) })
		}
		if d != nil {
			if sub.Item(i18n.Shared(lang, "desktop.editorMenu.lineHistory")).Clicked() {
				ui.After(func() { a.startLineHistoryIn(p, d, root, rel, surfaceContextMenu) })
			}
			// Gutter markers are populated from the project's own repository.
			if projectFile {
				line, _ := d.view.CaretUTF16()
				a.gitHunkMenu(p, d, sub, line)
			}
		}
		a.gitFileCompareMenu(p, sub, repoID, root, rel, session)
		if actions.Rollback && hasChange && projectFile {
			change := *menuState.Change
			sub.Separator()
			if sub.Item(i18n.Shared(lang, "git.rollback")).Icon(a.actionIcon(actionicons.Revert)).Destructive().Clicked() {
				ui.After(func() { a.openRollback(p, []core.GitChange{change}) })
			}
		}
	}).Icon(a.actionIcon(actionicons.Vcs))
}

// gitHunkMenu declares the submenu of the change marker that covers the zero-based line of d:
// show what it replaced, stage it, or revert it, as the marker's popover does. A line no marker
// covers shows none.
func (a *App) gitHunkMenu(p *project, d *document, menu *ui.MenuItems, line int) {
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
			ui.After(func() {
				a.performed("git.gutter.peek", surfaceContextMenu)
				a.openGitGutterPeek(p, d, h, line)
			})
		}
		if sub.Item(i18n.Shared(lang, "desktop.git.gutter.stage")).Disabled(d.dirty()).Clicked() {
			ui.After(func() { a.stageGitGutter(p, d, h) })
		}
		if sub.Item(i18n.Shared(lang, "desktop.git.gutter.revert")).Icon(a.actionIcon(actionicons.Revert)).Clicked() {
			ui.After(func() { a.revertGitGutter(p, d, surfaceContextMenu) })
		}
	})
}

// localCompareBranches collects all local branch references in order.
func localCompareBranches(references []core.GitReference) []core.GitReference {
	var branches []core.GitReference
	for _, r := range references {
		if r.Kind == "local" {
			branches = append(branches, r)
		}
	}
	return branches
}

// compareBranchSubmenu declares the Compare with Branch submenu for root (and exact path rel
// when non-empty). When branches exceeds gitMenuBranches, it appends Other Branches… to open
// a searchable picker across all local branches.
func (a *App) compareBranchSubmenu(p *project, sub *ui.MenuItems, root, rel, session string, hasSession bool, branches []core.GitReference) {
	if len(branches) == 0 || root == "" {
		return
	}
	lang := a.language()
	inlineCount := min(len(branches), gitMenuBranches)
	sub.Sub(i18n.Shared(lang, "desktop.files.compareBranch"), func(branchMenu *ui.MenuItems) {
		if len(branches) > gitMenuBranches {
			if branchMenu.Item(i18n.Shared(lang, "desktop.contextMenu.otherBranches")).Clicked() {
				all := slices.Clone(branches)
				ui.After(func() {
					a.performed("git.contextMenu.compareOtherBranches", surfaceContextMenu)
					a.openCompareBranchPicker(p, root, rel, session, hasSession, all)
				})
			}
			branchMenu.Separator()
		}
		for _, r := range branches[:inlineCount] {
			ref := r
			if branchMenu.Item(ref.ShortName).Clicked() {
				ui.After(func() {
					if rel != "" {
						a.compareReferencesAtWithSurface(p, root, ref, nil, surfaceContextMenu, rel)
						return
					}
					a.compareReferencesAtWithSurface(p, root, ref, nil, surfaceContextMenu)
				})
			}
		}
	})
}

// gitCompareMenu declares the repository-wide compare submenu: each local branch of the log's
// repository, and the working tree's differences with it.
func (a *App) gitCompareMenu(p *project, sub *ui.MenuItems) {
	session, ok := p.gitSession()
	if !ok {
		return
	}
	branches := localCompareBranches(p.log.refs.References)
	a.compareBranchSubmenu(p, sub, p.logRepositoryRoot(), "", session, true, branches)
}

// gitFileCompareMenu lists the local branches of the file's checkout.
func (a *App) gitFileCompareMenu(p *project, sub *ui.MenuItems, repoID, root, rel, session string) {
	var references []core.GitReference
	if repoID == p.logRepoID() && !p.log.loading {
		references = p.log.refs.References
	} else if cached, found := p.nested.references[repoID]; found && cached.err == nil {
		for i := range cached.sections {
			references = append(references, cached.sections[i].refs...)
		}
	}
	branches := localCompareBranches(references)
	a.compareBranchSubmenu(p, sub, root, rel, session, true, branches)
}

// showFileHistory narrows the Git Log to the file in its repository. Repository selection
// also leaves combined history, where the same relative path could name files in other roots.
func (a *App) showFileHistory(p *project, repoID, rel string) {
	a.performed("git.showFileHistory", surfaceContextMenu)
	a.layout.gitTab = gitTabLog
	if !a.chrome.isOpen(catalogIndex[itemGit]) {
		a.reduceChrome(core.SetChromeOpen(itemGit, true))
	}
	if p.logReads.retired || rel == "" {
		return
	}
	root := p.rootOf(repoID)
	if root == "" {
		return
	}
	a.performed("git.log.fileHistory", surfaceButton)
	a.setLogRepo(p, repoID, "", "")
	l := &p.log
	if !l.started {
		a.loadLog(p)
	}
	if l.fileHistoryRoot != root || l.path != rel {
		l.setGraph(core.Graph{})
	}
	l.path, l.fileHistoryRoot = rel, root
	a.logView.pathField.SetText(rel)
	if !l.loading {
		a.reproject(p, 0)
	}
}
