package workbench

import (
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
// the editor's, and nil otherwise. Menu items use the status and paths of the file's checkout.
func (a *App) fileGitMenu(c ui.C, p *project, menu *ui.MenuItems, full string, d *document) {
	session, ok := p.fileGitMenuSession()
	if !ok || full == "" {
		return
	}
	request := fileGitMenuRequest{project: p, path: full, open: menu.GetOpen(), session: session}
	lookup := a.fileGitLookup
	if lookup == nil || lookup.request != request {
		c.After(func() { a.loadFileGitMenu(request) })
		return
	}
	lookup.seen = true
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
	changes := p.changesOf(repoID)
	change, changed := gitChangeAt(changes, rel)
	underSummarized := false
	if !changed {
		if dir, covered := summarizedUntrackedParent(changes, rel); covered {
			underSummarized = true
			if lookup.untrackedResolved && lookup.untrackedRoot == root && lookup.untrackedPath == rel {
				if lookup.untrackedChange != nil {
					change, changed = *lookup.untrackedChange, true
				}
			} else {
				if !lookup.untrackedLoading {
					c.After(func() { a.loadFileGitMenuUntracked(lookup, root, rel, dir) })
				}
				return
			}
		}
	}
	tracked := !underSummarized && (!changed || (!change.Untracked && change.Status != "??" && !strings.HasPrefix(change.Status, "A")))
	menu.Sub(i18n.Shared(lang, "desktop.files.gitSubmenu"), func(sub *ui.MenuItems) {
		sub.WidthRange(220, 300)
		if changed {
			stage := stagesChange(change)
			if change.CanToggleStaging && stage && sub.Item(i18n.Shared(lang, "desktop.files.stageAndCommit")).Icon(a.actionIcon(actionicons.Commit)).Clicked() {
				c.After(func() {
					a.performed("git.contextMenu.stageAndCommit", surfaceContextMenu)
					a.stageFileChange(p, repoID, root, change, true)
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
						a.stageFileChange(p, repoID, root, change, false)
					})
				}
			}
			if sub.Item(i18n.Shared(lang, "desktop.files.showDiff")).Icon(a.actionIcon(actionicons.Diff)).Clicked() {
				c.After(func() {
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
			sub.Separator()
		}
		if tracked {
			if d != nil && (projectFile || d.annotate.active) {
				blameLabel := i18n.Shared(lang, "git.blame.annotate")
				if d.annotate.active {
					blameLabel = i18n.Shared(lang, "git.blame.hide")
				}
				if sub.Item(blameLabel).Clicked() {
					c.After(func() { a.toggleBlameAnnotate(p, d, surfaceContextMenu) })
				}
			} else if sub.Item(i18n.Shared(lang, "git.blame.annotate")).Clicked() {
				c.After(func() { a.openBlameIn(p, root, rel) })
			}
		}
		if sub.Item(i18n.Shared(lang, "desktop.files.showHistory")).Icon(a.actionIcon(actionicons.History)).Clicked() {
			c.After(func() { a.showFileHistory(p, repoID, rel) })
		}
		if d != nil {
			if sub.Item(i18n.Shared(lang, "desktop.editorMenu.lineHistory")).Clicked() {
				c.After(func() { a.startLineHistoryIn(p, d, root, rel, surfaceContextMenu) })
			}
			// Gutter markers are populated from the project's own repository.
			if projectFile {
				line, _ := d.view.CaretUTF16()
				a.gitHunkMenu(c, p, d, sub, line)
			}
		}
		a.gitFileCompareMenu(c, p, sub, repoID, root, rel)
		if changed && projectFile {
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

// gitFileCompareMenu lists the local branches of the file's checkout.
func (a *App) gitFileCompareMenu(c ui.C, p *project, sub *ui.MenuItems, repoID, root, rel string) {
	lang := a.language()
	var references []core.GitReference
	if repoID == p.logRepoID() && !p.log.loading {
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
