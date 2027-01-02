package workbench

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/wslpath"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file gives a Project tool window row its context menu and the file operations it
// offers: New File and New Directory, the clipboard, Rename and Delete, the path actions, Open
// In (filetree_openin.go) and the Git submenu (file_git_menu.go). Core commits local create,
// rename and drag-move without replacing another entry. The window saves affected tabs first
// and updates their paths only after the change succeeds.

// treeRevealPath and treeCopyText are the system calls the menu makes. They are variables so a
// test can watch them without the host's Finder and clipboard.
var (
	treeRevealPath = app.RevealPath
	treeCopyText   = app.SetClipboardText
)

// treePromptKind is the dialog a tree row opened.
type treePromptKind uint8

const (
	treePromptNone treePromptKind = iota
	treePromptNewFile
	treePromptNewDirectory
	treePromptRename
)

// treePrompt is the New File, New Directory or Rename dialog of one row. name is its text
// field; err is a name the dialog rejected and shows under the field. Delete has its own dialog
// (treeRemovalDialog in filetree_batch.go).
type treePrompt struct {
	kind     treePromptKind
	open     bool
	busy     bool
	seq      uint64
	node     *treeNode
	name     string
	err      string
	template *newItemForm
}

// projectTreeMenu makes the name of row the label of that row and declares the row's context
// menu on it, so the menu opens from anywhere on the row, and any row but the root is dragged
// from anywhere on it too. The menu is laid out as the IDE's: New, the clipboard, find, rename
// and delete, opening, history and Git, reloading, and the folder's marks. New and Paste on a
// file act on its folder; any row but the root can be renamed or deleted. A file's Git items
// are the submenu the editor and its tab share (file_git_menu.go).
//
// A row of a remote workspace shares the same menu and file operations over its host session
// (remote_files.go), omitting only items that require this computer's file system (Local
// History, local search exclusions, Open With and the local file manager).
func (a *App) projectTreeMenu(p *project, row gfx.ID, n *treeNode, target ui.Box) {
	root := n == p.tree.root
	target.LabelFor(row)
	if !root {
		p.tree.rememberRow(row, n)
		target.DragSource(&a.dnd.tree)
	}
	if n.dir && !root {
		target.DropTarget(&a.dnd.tree, a.treeDragAccept, a.treeDragDrop)
	}
	// The virtual tree itself is a container. Only its rows carry a focus ID.
	if m := &p.tree.newMenu; m.open && n == p.tree.selected {
		ui.ContextMenuAt(target, &m.open, m.at, func(menu *ui.MenuItems) {
			a.treeNewEntries(p, menu, m.folder)
		})
		return
	}
	ui.ContextMenu(target, func(menu *ui.MenuItems) {
		if nodes := p.tree.batchTargets(); len(nodes) > 1 && p.tree.marked[n.path] {
			menu.WidthRange(220, 300)
			a.treeBatchMenu(p, menu, nodes)
			return
		}
		own := a.treeRowMenuItems(p, n)
		if n.dir {
			own(menu)
			return
		}
		a.withFileMenus(p, pluginservice.FileMenuProjectTree, filepath.Join(p.root, filepath.FromSlash(n.path)), menu, own)
	})
}

// treeRowMenuItems declares the window's entries of the context menu of row n.
func (a *App) treeRowMenuItems(p *project, n *treeNode) func(*ui.MenuItems) {
	language := a.language()
	root := n == p.tree.root
	return func(menu *ui.MenuItems) {
		menu.WidthRange(220, 300)
		full := filepath.Join(p.root, filepath.FromSlash(n.path))
		// New and Paste on a file act on the folder that holds it, as the IDE's do.
		folder := p.tree.newItemFolder(n)
		if folder != nil {
			a.treeNewMenu(p, menu, folder)
			if root && a.hasProjectStructure() && a.withCommandKeys(menu.Item(a.text.Commands.ProjectStructure), "project.structure").Clicked() {
				ui.After(func() { a.openProjectStructure(surfaceContextMenu) })
			}
			menu.Separator()
		}
		if !root {
			if menu.Item(i18n.Shared(language, "desktop.files.cut")).Icon(a.actionIcon(actionicons.Cut)).Clicked() {
				ui.After(func() { a.treeCut(p, n) })
			}
			if menu.Item(i18n.Shared(language, "desktop.files.copy")).Icon(a.actionIcon(actionicons.Copy)).Clicked() {
				ui.After(func() { a.treeCopy(p, n) })
			}
		}
		a.copyPathMenu(menu, full, !root, "workspace.tree")
		if folder != nil && a.treeClipboardHas(p) && menu.Item(i18n.Shared(language, "desktop.files.paste")).Icon(a.actionIcon(actionicons.Paste)).Clicked() {
			ui.After(func() { a.treePaste(p, folder) })
		}
		if !root && menu.Item(i18n.Shared(language, "desktop.files.duplicate")).Clicked() {
			ui.After(func() { a.duplicateTreeItem(p, n) })
		}
		menu.Separator()
		// Find in Files searches the whole project, as the IDE's entry does; it is offered on a
		// folder, where the IDE offers it.
		if n.dir {
			if menu.Item(i18n.Shared(language, "native.findInFiles")).Icon(a.actionIcon(actionicons.Search)).Clicked() {
				ui.After(func() {
					a.performed("workspace.search.open", surfaceContextMenu)
					a.openFindInFiles(p, false)
				})
			}
			if menu.Item(i18n.Shared(language, "desktop.command.replaceInFiles")).Icon(a.actionIcon(actionicons.Replace)).Clicked() {
				ui.After(func() {
					a.performed("workspace.replace.open", surfaceContextMenu)
					a.openFindInFiles(p, true)
				})
			}
		}
		if !root {
			if menu.Item(i18n.Shared(language, "desktop.files.rename")).Clicked() {
				ui.After(func() { a.openTreePrompt(p, treePromptRename, n) })
			}
			if menu.Item(i18n.Shared(language, "desktop.files.delete")).Icon(a.actionIcon(actionicons.Delete)).Clicked() {
				ui.After(func() { a.openTreeRemoval(p, []string{n.path}) })
			}
		}
		menu.Separator()
		if n.dir && n.nestedWorktree && !root && menu.Item(i18n.Shared(language, "desktop.files.openWorktreeInNewTab")).Icon(icons.GitBranch).Clicked() {
			ui.After(func() {
				a.performed("git.worktree.open", surfaceContextMenu)
				if p.remote != nil {
					a.openRemoteWorktree(p, full)
					return
				}
				a.openProjectThisWindow(full)
			})
		}
		if !n.dir && menu.Item(i18n.Shared(language, "desktop.files.open")).Clicked() {
			ui.After(func() {
				a.performed("workspace.tree.open", surfaceContextMenu)
				a.activateTreeNode(p, n)
			})
		}
		if !n.dir && menu.Item(i18n.Shared(language, "desktop.contextMenu.openInRightSplit")).Clicked() {
			ui.After(func() {
				a.performed("workspace.tree.openInRightSplit", surfaceContextMenu)
				a.openTreeNodeInRightSplit(p, n)
			})
		}
		a.openInMenu(p, menu, full, n.dir)
		menu.Separator()
		a.localHistoryMenu(p, menu, full, n.dir)
		if n.dir {
			a.treeFolderGitMenu(p, menu, full)
		} else {
			if !a.fileVcsMenu(p, menu, full, nil) {
				a.fileGitMenu(p, menu, full, nil)
			}
			a.treeFileCompareMenuItems(p, menu, full)
		}
		if menu.Item(i18n.Shared(language, "native.reloadFromDisk")).Icon(a.actionIcon(actionicons.Refresh)).Clicked() {
			ui.After(func() {
				a.performed("workspace.tree.refresh", surfaceContextMenu)
				a.refreshProjectTree(p)
			})
		}
		marks := p.remote == nil && n.dir && !root
		autoGit := root && p.indexing.loaded
		if marks || autoGit {
			menu.Separator()
		}
		if marks {
			a.directoryMarkMenu(p, n, menu, language)
		}
		if autoGit {
			if on := p.indexing.gitIgnore; menu.Item(i18n.Shared(language, "indexing.autoGit")).Checked(on).Clicked() {
				ui.After(func() { a.setGitIgnoreIndexing(p, !on) })
			}
		}
		if !n.dir && p.remote == nil && p.build.loaded {
			if actions := p.build.fileLinkActions(n.path); len(actions) > 0 {
				menu.Separator()
				busy := p.build.loading || p.build.optionSaving
				for _, act := range actions {
					act := act
					if act.unlink {
						label := i18n.SharedFormat(language, "desktop.build.unlinkProject", map[string]string{"name": act.displayName})
						if menu.Item(label).Disabled(busy).Clicked() {
							ui.After(func() {
								a.performed("build.project.unlink", surfaceContextMenu)
								a.editBuildLinkedRoot(p, act.systemID, act.displayName, act.root, core.BuildLinkedRootsActionUnlink)
							})
						}
					} else {
						label := i18n.SharedFormat(language, "desktop.build.addProject", map[string]string{"name": act.displayName})
						if menu.Item(label).Icon(a.actionIcon(actionicons.Add)).Disabled(busy).Clicked() {
							ui.After(func() {
								a.performed("build.project.link", surfaceContextMenu)
								a.editBuildLinkedRoot(p, act.systemID, act.displayName, act.root, core.BuildLinkedRootsActionLink)
							})
						}
					}
				}
			}
		}
	}
}

// openTreeNodeInRightSplit selects n in the tree and opens a file node in the editor group to
// the right of the active group, splitting right when none exists.
func (a *App) openTreeNodeInRightSplit(p *project, n *treeNode) {
	if a.project != p || p == nil || n == nil || n.dir {
		return
	}
	p.tree.selected = n
	a.openFileInRightSplit(p, filepath.Join(p.root, filepath.FromSlash(n.path)))
}

// treeFolderOf is the project-relative path of the folder of n: n itself for a folder, and the
// folder that holds it for a file, "" for one at the project root.
func treeFolderOf(n *treeNode) string {
	if n.dir {
		return n.path
	}
	if dir := path.Dir(n.path); dir != "." {
		return dir
	}
	return ""
}

// treeNewMenu presents enabled templates and the standard creation actions.
func (a *App) treeNewMenu(p *project, menu *ui.MenuItems, folder *treeNode) {
	item := menu.Sub(i18n.Shared(a.language(), "native.new"), func(sub *ui.MenuItems) {
		a.treeNewEntries(p, sub, folder)
	}).Icon(a.actionIcon(actionicons.Add))
	if len(a.newItemsOf(p)) > 0 {
		mods, key := a.treeNewChord()
		item.Keys(mods, key)
	}
}

func (a *App) treeNewEntries(p *project, sub *ui.MenuItems, folder *treeNode) {
	language := a.language()
	a.newItemMenu(p, sub, folder)
	if sub.Item(i18n.Shared(language, "desktop.files.newFile")).Clicked() {
		ui.After(func() { a.openTreePrompt(p, treePromptNewFile, folder) })
	}
	if sub.Item(i18n.Shared(language, "desktop.files.newDirectory")).Icon(a.actionIcon(actionicons.NewFolder)).Clicked() {
		ui.After(func() { a.openTreePrompt(p, treePromptNewDirectory, folder) })
	}
	if p.standalone {
		return
	}
	sub.Separator()
	scratch := sub.Item(a.text.Commands.NewScratch)
	if mods, _ := a.treeNewChord(); mods != gfx.ModifierMeta || len(a.newItemsOf(p)) == 0 {
		scratch = a.withCommandKeys(scratch, "editor.newScratch")
	}
	if scratch.Clicked() {
		ui.After(func() {
			a.performed("command.editor.newScratch", surfaceContextMenu)
			a.newScratch(p)
		})
	}
}

// treeFolderGitMenu declares the Git submenu of the folder at full: the changes of the repository
// that holds it, and the working tree's differences with a branch. It is a no-op for a folder no
// repository holds.
func (a *App) treeFolderGitMenu(p *project, menu *ui.MenuItems, full string) {
	if !p.hasRepository() {
		return
	}
	language := a.language()
	menu.Sub(i18n.Shared(language, "desktop.files.gitSubmenu"), func(sub *ui.MenuItems) {
		if sub.Item(i18n.Shared(language, "desktop.files.showRepositoryChanges")).Icon(a.actionIcon(actionicons.Diff)).Clicked() {
			ui.After(func() {
				a.performed("git.contextMenu.showRepositoryChanges", surfaceContextMenu)
				a.showRepositoryChangesOf(p, full)
			})
		}
		if p.git.isRepository() {
			a.gitCompareMenu(p, sub)
		}
	}).Icon(a.actionIcon(actionicons.Vcs))
}

// revealLabel is the menu label that shows a path in the platform's file manager.
func revealLabel(language i18n.Language) string {
	if runtime.GOOS == "windows" {
		return i18n.Shared(language, "desktop.files.revealInExplorer")
	}
	return i18n.Shared(language, "desktop.files.revealInFinder")
}

// revealPath shows full in the platform's file manager and says why when it cannot.
func (a *App) revealPath(full string) {
	if err := treeRevealPath(full); err != nil {
		a.operationFailed("project_tree_reveal", documentLogError(err))
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.files.revealFailed", map[string]string{"reason": treeErrorReason(err)}))
	}
}

// copyPathMenu declares the Copy Path / Reference submenu of a file or folder at full: its
// absolute path, its path relative to the project when relative is set, and its name. Every menu
// that copies a path uses it, so the items sit in one submenu everywhere, as in the IDE. surface
// prefixes the performed actions; an empty surface logs none.
func (a *App) copyPathMenu(menu *ui.MenuItems, full string, relative bool, surface string) {
	a.copyPathMenuWith(menu, full, relative, surface, nil)
}

// copyPathMenuWith is copyPathMenu with more declares the caller's own items after the
// submenu's, as the editor adds its source location.
func (a *App) copyPathMenuWith(menu *ui.MenuItems, full string, relative bool, surface string, more func(*ui.MenuItems)) {
	language := a.language()
	menu.Sub(i18n.Shared(language, "native.copyPathReference"), func(sub *ui.MenuItems) {
		if sub.Item(i18n.Shared(language, "native.copyPath")).Clicked() {
			ui.After(func() {
				if surface != "" {
					a.performed(surface+".copyPath", surfaceContextMenu)
				}
				a.copyTreePath(full, false)
			})
		}
		if relative && sub.Item(i18n.Shared(language, "native.copyRelativePath")).Clicked() {
			ui.After(func() {
				if surface != "" {
					a.performed(surface+".copyRelativePath", surfaceContextMenu)
				}
				a.copyTreePath(full, true)
			})
		}
		if sub.Item(i18n.Shared(language, "desktop.contextMenu.copyFileName")).Clicked() {
			ui.After(func() {
				if surface != "" {
					a.performed(surface+".copyFileName", surfaceContextMenu)
				}
				a.copyMenuText(filepath.Base(full))
			})
		}
		if more != nil {
			more(sub)
		}
	})
}

// copyTreePath copies a path to the clipboard, relative to the project when relative is set.
// The absolute path of a remote workspace's file is its path on the host.
func (a *App) copyTreePath(full string, relative bool) {
	text := full
	if p := a.project; p != nil {
		text = p.remoteHostPath(full)
		if relative {
			if rel, err := filepath.Rel(p.root, full); err == nil {
				text = filepath.ToSlash(rel)
			}
		}
	}
	a.copyMenuText(text)
}

// copyMenuText puts text on the clipboard for a menu's Copy item, and reports a clipboard that
// refused it.
func (a *App) copyMenuText(text string) {
	if err := treeCopyText(text); err != nil {
		a.operationFailed("clipboard_copy", err)
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.files.copyFailed", map[string]string{"reason": treeErrorReason(err)}))
	}
}

// openTreePrompt opens the dialog of one row with the text the next action starts from.
func (a *App) openTreePrompt(p *project, kind treePromptKind, n *treeNode) {
	p.tree.prompt = treePrompt{kind: kind, open: true, node: n}
	if kind == treePromptRename {
		p.tree.prompt.name = n.name
	}
}

// treePromptDialog declares the open New File, New Directory or Rename dialog. It applies
// nothing on its own: Enter, Create or Rename runs the action once the text is known, and
// closing the dialog cancels.
func (a *App) treePromptDialog(p *project) {
	pr := &p.tree.prompt
	if !pr.open || pr.node == nil {
		return
	}
	language := a.language()
	var title, confirm string
	switch pr.kind {
	case treePromptNewFile:
		title, confirm = i18n.Shared(language, "desktop.files.newFileTitle"), i18n.Shared(language, "desktop.files.create")
	case treePromptNewDirectory:
		title, confirm = i18n.Shared(language, "desktop.files.newDirectoryTitle"), i18n.Shared(language, "desktop.files.create")
	case treePromptRename:
		title, confirm = i18n.Shared(language, "desktop.files.renameTitle"), i18n.Shared(language, "desktop.files.renameAction")
	default:
		pr.open = false
		return
	}
	if pr.template != nil {
		title = i18n.SharedFormat(language, "desktop.newItem.title", map[string]string{"type": pr.template.action.Title})
	}
	open := pr.open
	writing := pr.busy && (pr.template == nil || pr.template.cancel == nil)
	closed := ui.Modal(&open, title, ui.ModalSpec{NoClose: writing, InitialFocus: treeItemField}, func() {
		label := i18n.Shared(language, "desktop.files.name")
		field := ui.TextField(&pr.name, label, label, ui.WithID(treeItemField)).FillWidth().Disabled(pr.busy)
		if pr.template != nil {
			field.OnKey(func(event gfx.KeyEvent) gfx.EventResult { return a.newItemKey(pr, event) })
			a.newItemVariants(p, pr)
		}
		submitted := field.Submitted()
		if pr.err != "" {
			ui.Wrap(pr.err).FontSize(12).Color(a.colors.Deleted)
		}
		if submitted && !pr.busy {
			ui.After(func() { a.submitTreePrompt(p) })
		}
	}, func() {
		if pr.busy && pr.template != nil {
			ui.Spinner().Size(16, 16)
		}
		if ui.Button(i18n.Shared(language, "desktop.files.cancel")).Outline().Disabled(writing).Clicked() && !writing {
			open = false
		}
		if ui.Button(confirm).Primary().Disabled(pr.busy).Clicked() {
			ui.After(func() { a.submitTreePrompt(p) })
		}
	})
	if (closed || !open) && !writing {
		a.cancelTreePrompt(p)
	}
}

// submitTreePrompt checks the typed name and runs the dialog's action. A name that cannot be
// used keeps the dialog open with the reason under the field.
func (a *App) submitTreePrompt(p *project) {
	pr := &p.tree.prompt
	if !pr.open || pr.node == nil {
		return
	}
	switch pr.kind {
	case treePromptNewFile, treePromptNewDirectory:
		a.createTreeItem(p)
	case treePromptRename:
		a.renameTreeItem(p)
	}
}

// treeItemName is the typed name of a new or renamed item, and why it cannot be used.
func (a *App) treeItemName(pr *treePrompt) (string, bool) {
	name := strings.TrimSpace(pr.name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		pr.err = i18n.Shared(a.language(), "desktop.files.invalidName")
		return "", false
	}
	return name, true
}

// createTreeItem makes the file or directory the New File dialog names in the row's folder
// through Core's workspace.createEntry without blocking the window thread or replacing an
// existing entry. A created file opens in a tab, as the old client opened it.
func (a *App) createTreeItem(p *project) {
	pr := &p.tree.prompt
	if pr.busy {
		return
	}
	name, ok := a.treeItemName(pr)
	if !ok || !pr.node.dir {
		return
	}
	if pr.template != nil {
		a.planTreeItem(p, name)
		return
	}
	if p.remote != nil {
		a.remoteCreateTreeItem(p, name)
		return
	}
	a.createLocalTreeItem(p, name, nil)
}

// createLocalTreeItem keeps name conflicts and the actual write under the same
// Core operation for empty files, directories and backend-proposed templates.
func (a *App) createLocalTreeItem(p *project, name string, text *string) {
	pr := &p.tree.prompt
	kind := pr.kind
	parent := pr.node.path
	var anchor *string
	if pr.template != nil {
		anchor = &parent
	}
	rel := path.Join(parent, name)
	if a.rejectTreeWrite(p, "project_tree_create", true, rel) {
		pr.err = a.notice
		return
	}
	entryKind := "directory"
	if kind == treePromptNewFile {
		entryKind = "file"
	}
	p.tree.promptSeq++
	seq := p.tree.promptSeq
	pr.busy, pr.err, pr.seq = true, "", seq
	a.performed("workspace.file.create", surfaceButton)
	p.tree.beginWrite()
	root, kernel := p.root, a.kernel
	a.background(p, 0, func(ctx context.Context) func(*App) {
		var entry core.WorkspaceEntry
		err := errors.ErrUnsupported
		if kernel != nil {
			entry, err = kernel.CreateWorkspaceEntry(ctx, core.WorkspaceEntryCreation{
				Root: root,
				Path: rel,
				Kind: entryKind,
				Text: text, CreateParentsFrom: anchor,
			})
		}
		return func(a *App) {
			defer p.tree.endWrite()
			pr := &p.tree.prompt
			samePrompt := pr.open && pr.seq == seq
			language := a.language()
			var refusal *core.Error
			switch {
			case errors.As(err, &refusal) && refusal.Code == core.CodeEntryExists:
				a.operationRejected("project_tree_create", "entry_exists")
				if samePrompt {
					pr.busy = false
					pr.err = i18n.Shared(language, "desktop.files.nameExists")
				} else {
					a.notify(i18n.Shared(language, "desktop.files.nameExists"))
				}
			case err != nil:
				if samePrompt {
					pr.busy = false
				}
				a.operationFailed("project_tree_create", documentLogError(err))
				a.notifyError(i18n.SharedFormat(language, "desktop.files.createFailed", map[string]string{"reason": treeErrorReason(err)}))
			default:
				if samePrompt {
					*pr = treePrompt{}
					if anchor != nil {
						// Start walking when the fresh parent listing arrives.
						p.tree.reveal, p.tree.revealAsked, p.tree.revealInEditor = rel, nil, kind == treePromptNewFile
						p.tree.show, p.tree.focusNode = nil, nil
					}
				}
				a.listTree(p, parent)
				if samePrompt && kind == treePromptNewFile {
					a.openFile(p, entry.FullPath)
				}
				a.loadGit(p)
				a.refreshActiveVcsStatuses(p)
			}
		}
	})
}

// renameTreeItem renames the row's file or folder, and moves the tabs of the open files below
// it to the new paths. The files are saved first, so a rename never loses an edit.
func (a *App) renameTreeItem(p *project) {
	pr := &p.tree.prompt
	language := a.language()
	name, ok := a.treeItemName(pr)
	if !ok {
		return
	}
	node := pr.node
	if node == p.tree.root || name == node.name {
		pr.open = false
		return
	}
	if p.remote != nil {
		a.remoteRenameTreeItem(p, node, name)
		return
	}
	oldRel := node.path
	newRel := path.Join(path.Dir(oldRel), name)
	if a.rejectTreeWrite(p, "project_tree_rename", true, oldRel, newRel) {
		pr.err = a.notice
		return
	}
	oldFull := filepath.Join(p.root, filepath.FromSlash(oldRel))
	newFull := filepath.Join(p.root, filepath.FromSlash(newRel))
	if oldInfo, err := os.Lstat(oldFull); err == nil {
		if newInfo, done := os.Lstat(newFull); done == nil && !os.SameFile(oldInfo, newInfo) {
			a.operationRejected("project_tree_rename", "entry_exists")
			pr.err = i18n.Shared(language, "desktop.files.nameExists")
			return
		}
	}
	pr.open = false
	a.performed("workspace.file.rename", surfaceButton)
	a.commitTreeMove(p, oldRel, newRel)
}

// The early name check is UI feedback only. Core decides whether the destination
// is still available when it commits the move, after any pending saves.
func (a *App) commitTreeMove(p *project, from, to string) {
	root, kernel := p.root, a.kernel
	source := filepath.Join(root, filepath.FromSlash(from))
	target := filepath.Join(root, filepath.FromSlash(to))
	rename := path.Dir(from) == path.Dir(to)
	op := "project_tree_move"
	if rename {
		op = "project_tree_rename"
	}
	if err := wslpath.CheckMove(source, target); err != nil {
		a.operationRejected(op, "cross_wsl_boundary")
		a.notifyError(i18n.Shared(a.language(), "desktop.files.crossBoundaryMove"))
		return
	}
	if a.shouldRouteTreeFileOps(p) {
		a.commitVcsAwareTreeMove(p, from, to, rename, op)
		return
	}
	p.tree.beginWrite()
	a.saveDocumentsThenOrAbort(p, a.documentsUnder(p, source), func() {
		if a.rejectTreeWrite(p, op, true, from, to) {
			p.tree.endWrite()
			return
		}
		a.background(p, 0, func(ctx context.Context) func(*App) {
			before, entry, err := executeDiskTreeMove(ctx, kernel, root, from, to, source, rename)
			return func(a *App) {
				defer p.tree.endWrite()
				if err != nil {
					a.treeFileMoveFailed(op, rename, err)
					return
				}
				a.applyCompletedTreeMove(p, from, source, entry, before, rename)
			}
		})
	}, p.tree.endWrite)
}

func executeDiskTreeMove(ctx context.Context, kernel Kernel, root, from, to, source string, rename bool) ([]byte, core.WorkspaceEntry, error) {
	if kernel == nil {
		return nil, core.WorkspaceEntry{}, errors.ErrUnsupported
	}
	var before []byte
	if rename {
		before = readForLocalHistory(source)
	}
	entry, err := kernel.RenameWorkspaceEntry(ctx, root, from, to)
	return before, entry, err
}

func (a *App) applyCompletedTreeMove(p *project, from, source string, entry core.WorkspaceEntry, before []byte, rename bool) {
	a.renamedLocalHistory(p, source, entry.FullPath, before, historyByUser)
	a.moveOpenDocuments(p, source, entry.FullPath)
	a.relocateDirectoryRules(p, from, entry.Path)
	a.relocateBuildLinkedRoots(p, from, entry.Path)
	a.listTree(p, treeDir(p, source))
	if !rename {
		a.listTree(p, treeDir(p, entry.FullPath))
	}
	a.loadGit(p)
	a.refreshActiveVcsStatuses(p)
}

// documentsUnder is the open files at target and, when target is a folder, below it.
func (a *App) documentsUnder(p *project, target string) []*document {
	prefix := target + string(filepath.Separator)
	var docs []*document
	for _, d := range p.docs.list {
		if d.virtual {
			continue
		}
		if d.path == target || strings.HasPrefix(d.path, prefix) {
			docs = append(docs, d)
		}
	}
	return docs
}

// saveDocumentsThen saves the documents one at a time and runs then when every save landed. A
// failed save or a conflicting disk copy stops the action: it must not be taken on content
// the window could not keep.
func (a *App) saveDocumentsThen(p *project, docs []*document, then func()) {
	a.saveDocumentsThenOrAbort(p, docs, then, func() {})
}

// saveDocumentsThenOrAbort is saveDocumentsThen with a callback for the failure path, so a caller
// that already reserved exclusive work can release it when the writes never start.
func (a *App) saveDocumentsThenOrAbort(p *project, docs []*document, then, abort func()) {
	for len(docs) > 0 {
		d := docs[0]
		docs = docs[1:]
		if a.project != p || p.docs.find(d.id) != d {
			continue
		}
		a.saveBeforeClose(p, d, func(ok bool) {
			if ok {
				a.saveDocumentsThenOrAbort(p, docs, then, abort)
			} else {
				abort()
			}
		})
		return
	}
	then()
}

// moveOpenDocuments moves the paths of the open files below oldPath to newPath, closes their
// language-server documents at the old URIs, re-resolves their syntax and language IDs, and opens
// them again at the new URIs. Watches are re-installed for every open file because a watch names
// the file's directory.
func (a *App) moveOpenDocuments(p *project, oldPath, newPath string) {
	docs := a.documentsUnder(p, oldPath)
	if len(docs) == 0 {
		return
	}
	for _, slot := range p.docs.watches {
		slot.close()
	}
	p.docs.watches = nil
	moved := make([]*document, 0, len(docs))
	for _, d := range docs {
		rel, err := filepath.Rel(oldPath, d.path)
		if err != nil {
			continue
		}
		a.closeDocumentInSession(p, d)
		a.clearDocumentInlayHints(d)
		d.view.ClearSemantic()
		a.semanticTokensDropped(d)
		d.path = filepath.Join(newPath, rel)
		d.name = filepath.Base(d.path)
		moved = append(moved, d)
	}
	a.detachMovedFileMenuDiffs(p)
	if p.remote == nil {
		for _, d := range p.docs.list {
			a.watchDocument(p, d)
		}
	}
	for _, d := range moved {
		a.schedulePluginDecorations(p, d, 0)
		a.refreshGitGutter(p, d)
		a.refreshInlineBlame(p, d)
		a.moveVcsDocumentAnnotate(p, d)
	}
	a.refreshMovedDocumentLanguages(p, moved)
	a.refreshOpenFilesSearchIfActive(p)
}

// refreshMovedDocumentLanguages re-resolves syntax grammars and language IDs for documents whose
// paths changed (rename or move), then restarts language-server sync and language-dependent
// features on the window thread.
func (a *App) refreshMovedDocumentLanguages(p *project, moved []*document) {
	if p == nil || len(moved) == 0 {
		return
	}
	type movedInput struct {
		id       int
		path     string
		large    bool
		snapshot rope.Rope
	}
	inputs := make([]movedInput, 0, len(moved))
	for _, d := range moved {
		if d.virtual || d.scratch || d.path == "" {
			continue
		}
		inputs = append(inputs, movedInput{
			id:       d.id,
			path:     d.path,
			large:    d.large,
			snapshot: d.view.TextSnapshot(),
		})
	}
	if len(inputs) == 0 {
		return
	}
	registry := a.syntaxRegistry()
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		type movedResolved struct {
			id         int
			path       string
			languageID string
			grammar    *syntax.Syntax
		}
		results := make([]movedResolved, 0, len(inputs))
		for _, in := range inputs {
			langID, grammar := a.resolveDocumentLanguage(ctx, registry, in.path, in.snapshot)
			if in.large {
				// Large documents keep syntax colouring without binding a language server.
				langID = ""
			}
			results = append(results, movedResolved{
				id:         in.id,
				path:       in.path,
				languageID: langID,
				grammar:    grammar,
			})
		}
		return func(a *App) {
			if a.project != p {
				return
			}
			for _, res := range results {
				d := p.docs.find(res.id)
				if d == nil || d.path != res.path {
					continue
				}
				langChanged := d.languageID != res.languageID
				grammarChanged := d.grammar != res.grammar
				if langChanged && d.sync.opened {
					a.closeDocumentInSession(p, d)
				}
				d.languageID = res.languageID
				d.grammar = res.grammar
				d.view.SetSyntax(res.grammar)
				if d.lens != nil {
					d.lens.SetSyntax(res.grammar)
				}
				if grammarChanged {
					a.resetDocumentDocComments(d)
				}
				if langChanged {
					d.folds.reset(a)
					d.folds.revision = -1
					a.clearDocumentInlayHints(d)
				}
				if !d.large {
					if res.languageID != "" && p.remote == nil {
						a.startPluginServer(res.languageID)
					}
					a.startDocumentSync(p, d)
					a.scheduleEditorActions(p, d)
					if a.plugins != nil && a.plugins.HasSemanticTokensProvider(p.root, d.path, d.languageID) {
						a.scheduleSemanticTokens(p, d, 0)
					}
				}
				if langChanged || grammarChanged {
					a.schedulePluginDecorations(p, d, 0)
				}
			}
		}
	})
}

// treeErrorReason is the system's reason for a failed file operation, without the path.
func treeErrorReason(err error) string {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err.Error()
	}
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		return linkErr.Err.Error()
	}
	return err.Error()
}

// directoryMarkMenu declares the "Mark Directory as ▸" submenu on a project folder,
// grouping built-in roles, custom folder modes, inline quick-color swatches, clear/restore
// automatic and the settings link under one clean second-level menu.
func (a *App) directoryMarkMenu(p *project, n *treeNode, menu *ui.MenuItems, language i18n.Language) {
	entry, hasMeta := p.indexing.presentation[n.path]
	rulesState := core.ParseDirectoryRules(p.indexing.rules)
	excluded := p.directoryExcluded(n.path)
	// Cancel Exclusion only reverses built-in "excluded" marks (user/shared/plugin) or VCS
	// (.gitignore) exclusions; custom-type exclusions, auto-excluded generated/worktree folders,
	// and nested worktrees are not canceled via Git include exceptions.
	canCancelExclusion := (hasMeta && entry.Excluded && ((entry.Role == "excluded" && entry.Source != "auto") || entry.Source == "vcs")) || (!hasMeta && excluded && !n.autoExcluded && !n.nestedWorktree)

	menu.Sub(i18n.Shared(language, "desktop.directoryMarks.menuTitle"), func(sub *ui.MenuItems) {
		sub.WidthRange(212, 320)
		sub.Label(i18n.Shared(language, "desktop.directoryMarks.settings.groupBuiltin"))
		builtinRoles := []struct {
			role  string
			icon  string
			label string
		}{
			{"sources", "sources", i18n.Shared(language, "desktop.directoryMarks.role.sources")},
			{"tests", "tests", i18n.Shared(language, "desktop.directoryMarks.role.tests")},
			{"resources", "resources", i18n.Shared(language, "desktop.directoryMarks.role.resources")},
			{"testResources", "resources", i18n.Shared(language, "desktop.directoryMarks.role.testResources")},
			{"generated", "generated", i18n.Shared(language, "desktop.directoryMarks.role.generated")},
		}
		for _, item := range builtinRoles {
			role := item.role
			checked := hasMeta && entry.Role == role
			if sub.Item(item.label).Icon(fileicons.ForDirectoryIconName(item.icon, a.colors.Dark)).Checked(checked).Clicked() {
				ui.After(func() { a.setDirectoryRole(p, n.path, role) })
			}
		}
		if canCancelExclusion {
			if sub.Item(i18n.Shared(language, "indexing.cancelExclusion")).Icon(fileicons.ForDirectoryIconName("excluded", a.colors.Dark)).Checked(true).Clicked() {
				ui.After(func() { a.excludeFromSearch(p, n.path, true) })
			}
		} else {
			if sub.Item(i18n.Shared(language, "desktop.directoryMarks.role.excluded")).Icon(fileicons.ForDirectoryIconName("excluded", a.colors.Dark)).Clicked() {
				ui.After(func() { a.excludeFromSearch(p, n.path, false) })
			}
		}

		if len(rulesState.CustomTypes) > 0 {
			sub.Separator()
			sub.Label(i18n.Shared(language, "desktop.directoryMarks.settings.groupCustom"))
			for _, ct := range rulesState.CustomTypes {
				customID := ct.ID
				checked := hasMeta && entry.Role == customID
				if sub.Item(ct.Name).Icon(a.directoryIconFor(p, ct.Icon)).Checked(checked).Clicked() {
					ui.After(func() { a.setDirectoryRole(p, n.path, customID) })
				}
			}
		}

		if pluginTypes := p.pluginDirectoryTypes(); len(pluginTypes) > 0 {
			sub.Separator()
			sub.Label(i18n.Shared(language, "desktop.directoryMarks.settings.groupPlugin"))
			for _, pt := range pluginTypes {
				pluginTypeID := pt.ID
				checked := hasMeta && entry.Role == pluginTypeID
				if sub.Item(pt.Name).Icon(fileicons.ForDirectoryIconName(pt.Icon, a.colors.Dark)).Checked(checked).Clicked() {
					ui.After(func() { a.setDirectoryRole(p, n.path, pluginTypeID) })
				}
			}
		}

		sub.Separator()
		sub.Label(i18n.Shared(language, "desktop.directoryMarks.quickColor"))
		swatches := directoryColorSwatchesFor(language)
		_, hasColorOverride := rulesState.Colors[n.path]
		sub.Content(30, func(surface *gfx.Canvas, bounds gfx.Rect, _ gfx.Theme) {
			const (
				dotSize = float32(16)
				dotGap  = float32(6)
				padX    = float32(10)
			)
			x := bounds.X + padX
			y := bounds.Y + (bounds.Height-dotSize)/2
			scope := sub.GetScope()
			for i, sw := range swatches {
				hex := sw.hex
				col, ok := parseHexColor(hex, 0xff)
				if !ok {
					continue
				}
				rect := gfx.Rect{X: x, Y: y, Width: dotSize, Height: dotSize}
				id := scope.At(1000 + i)
				surface.Hit(id, rect)
				borderWidth := float32(0)
				borderColor := col
				if (hasMeta && strings.EqualFold(entry.Color, hex)) || surface.Hovered() == id {
					borderWidth = 2
					borderColor = a.colors.Text
				}
				surface.RoundedBorder(rect, dotSize/2, borderWidth, borderColor, col)
				if surface.Clicked(id) {
					ui.After(func() { a.setDirectoryColor(p, n.path, hex) })
				}
				x += dotSize + dotGap
			}
			if hasColorOverride {
				rect := gfx.Rect{X: x, Y: y, Width: dotSize, Height: dotSize}
				id := scope.At(1000 + len(swatches))
				surface.Hit(id, rect)
				surface.RoundedBorder(rect, dotSize/2, 1, a.colors.Line, gfx.Color{})
				iconRect := gfx.Rect{X: rect.X + 3.5, Y: rect.Y + 3.5, Width: 11, Height: 11}
				surface.DrawIcon(icons.X, iconRect, a.colors.Subtle)
				if surface.Clicked(id) {
					ui.After(func() { a.setDirectoryColor(p, n.path, "") })
				}
			}
		})

		sub.Separator()
		if hasMeta && entry.Source == "user" {
			if entry.AutoFallbackRole != "" {
				fallbackLabel := directoryRoleDisplayName(language, entry.AutoFallbackRole, rulesState.CustomTypes)
				if sub.Item(i18n.SharedFormat(language, "desktop.directoryMarks.restoreAuto", map[string]string{"value": fallbackLabel})).Icon(icons.RotateCcw).Clicked() {
					ui.After(func() { a.clearDirectoryMark(p, n.path) })
				}
			} else {
				if sub.Item(i18n.Shared(language, "desktop.directoryMarks.clearMark")).Icon(icons.X).Clicked() {
					ui.After(func() { a.clearDirectoryMark(p, n.path) })
				}
			}
		}
		if sub.Item(i18n.Shared(language, "desktop.directoryMarks.openSettings")).Icon(icons.Settings).Clicked() {
			ui.After(func() { a.openDirectoryMarksSettings() })
		}
	})
}
