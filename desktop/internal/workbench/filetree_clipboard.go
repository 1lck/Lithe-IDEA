package workbench

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileclipboard"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/wslpath"
	"github.com/vivaui/viva/app"
)

// Tests can control the native counter while Viva's driver owns a private clipboard.
var treeClipboardRevision = fileclipboard.Revision

// Local file lists are published through Viva, which owns CF_HDROP/file URLs. Remote
// placeholders are not local files and keep the remote workspace's private clipboard.
func (a *App) treeClipboardWrite(p *project, paths []string, cut bool, surface actionSurface) {
	if len(paths) == 0 {
		return
	}
	action := "workspace.file.copy"
	if cut {
		action = "workspace.file.cut"
	}
	if len(paths) > 1 {
		action += "Batch"
	}
	a.performed(action, surface)
	clip := treeClipboard{paths: slices.Clone(paths), cut: cut}
	if p.remote == nil {
		_, trackable := treeClipboardRevision()
		if cut && !trackable {
			// Keep the existing private cut when this platform cannot identify its write.
			p.tree.clip = clip
			return
		}
		full := make([]string, len(paths))
		for i, rel := range paths {
			full[i] = filepath.Join(p.root, filepath.FromSlash(rel))
		}
		if err := app.SetClipboardFiles(full); err != nil {
			a.operationFailed("clipboard_copy", err)
			a.notifyError(i18n.SharedFormat(a.language(), "desktop.files.copyFailed", map[string]string{"reason": treeErrorReason(err)}))
			return
		}
		clip.revision, clip.tracked = treeClipboardRevision()
	}
	p.tree.clip = clip
}

func treeNodePaths(nodes []*treeNode) []string {
	paths := make([]string, len(nodes))
	for i, node := range nodes {
		paths[i] = node.path
	}
	return paths
}

// Clipboard reads can wait on another application. Retain the project's write slot
// across reading, saving dirty cut documents and the actual copy, so close waits for it.
func (a *App) treePasteFrom(p *project, n *treeNode, surface actionSurface) {
	if n == nil {
		return
	}
	if p.remote != nil {
		a.remoteTreePaste(p, n, surface)
		return
	}
	dir := treeFolderOf(n)
	clip := p.tree.clip
	if dir != "" && a.rejectTreeWrite(p, "project_tree_paste", true, dir) {
		return
	}
	a.performed("workspace.file.paste", surface)
	p.tree.beginWrite()
	a.background(p, 0, func(ctx context.Context) func(*App) {
		before, beforeKnown := treeClipboardRevision()
		files, err := app.ClipboardFiles()
		after, afterKnown := treeClipboardRevision()
		return func(a *App) {
			if clip.cut && !clip.tracked && !beforeKnown {
				// Platforms without a write counter retain the pre-existing private cut.
				// It is never exported as a system copy with ambiguous move ownership.
				files = make([]string, len(clip.paths))
				for i, rel := range clip.paths {
					files[i] = filepath.Join(p.root, filepath.FromSlash(rel))
				}
				err = nil
			}
			if err != nil {
				defer p.tree.endWrite()
				if errors.Is(err, app.ErrNoFiles) {
					// log-exempt: 预期的缺失：文本、图片和空剪贴板没有可粘贴的文件。
					if p.tree.clip.revision == clip.revision && slices.Equal(p.tree.clip.paths, clip.paths) {
						p.tree.clip = treeClipboard{}
					}
					return
				}
				a.treePasteFailed(err)
				return
			}
			cutFiles := make([]string, len(clip.paths))
			for i, rel := range clip.paths {
				cutFiles[i] = filepath.Join(p.root, filepath.FromSlash(rel))
			}
			// An external clipboard replacement must never move the earlier cut paths.
			cut := clip.cut && slices.Equal(files, cutFiles) && (!clip.tracked ||
				(beforeKnown && afterKnown && before == clip.revision && after == before))
			if !cut && p.tree.clip.revision == clip.revision && slices.Equal(p.tree.clip.paths, clip.paths) {
				p.tree.clip = treeClipboard{}
			}
			var writePaths []string
			if dir != "" {
				writePaths = append(writePaths, dir)
			}
			if cut {
				writePaths = append(writePaths, clip.paths...)
			}
			if len(writePaths) > 0 && a.rejectTreeWrite(p, "project_tree_paste", true, writePaths...) {
				p.tree.endWrite()
				return
			}
			run := func() { a.commitTreePaste(p, dir, files, cut, clip) }
			if cut {
				_, docs := a.removalPaths(p, clip.paths)
				a.saveDocumentsThenOrAbort(p, docs, run, p.tree.endWrite)
			} else {
				run()
			}
		}
	})
}

type pastedTreeMove struct {
	from, to       string
	fromRel, toRel string
}

func (a *App) commitTreePaste(p *project, dir string, files []string, cut bool, clip treeClipboard) {
	if cut && a.shouldRouteTreeFileOps(p) {
		a.commitVcsAwareTreePaste(p, dir, files, clip)
		return
	}
	root, kernel, tree := p.root, a.kernel, &p.tree
	a.background(p, 0, func(ctx context.Context) func(*App) {
		moved, failed := executeDiskTreePaste(ctx, kernel, tree, root, dir, files, cut)
		return func(a *App) {
			a.finishTreePaste(p, dir, moved, failed, cut, clip)
		}
	})
}

func executeDiskTreePaste(ctx context.Context, kernel Kernel, tree *fileTree, root, dir string, files []string, cut bool) ([]pastedTreeMove, error) {
	var moved []pastedTreeMove
	var failed error
	for _, source := range files {
		if err := ctx.Err(); err != nil {
			failed = err
			break
		}
		if cut && filepath.Dir(source) == filepath.Join(root, filepath.FromSlash(dir)) {
			continue
		}
		var from string
		if cut {
			// Cut paths originate in this project's selection. Resolve the native path
			// before moving, so a conversion failure cannot leave a stale open tab.
			var err error
			from, err = filepath.Rel(root, source)
			if err != nil {
				failed = err
				continue
			}
		}
		entry, err := pasteTreeEntry(ctx, kernel, tree, root, dir, source, cut)
		if err != nil {
			failed = err
			continue
		}
		if cut {
			moved = append(moved, pastedTreeMove{from: source, to: entry.FullPath, fromRel: filepath.ToSlash(from), toRel: entry.Path})
		}
	}
	return moved, failed
}

func (a *App) finishTreePaste(p *project, dir string, moved []pastedTreeMove, failed error, cut bool, clip treeClipboard) {
	defer p.tree.endWrite()
	var roots []buildRootMove
	for _, move := range moved {
		a.moveOpenDocuments(p, move.from, move.to)
		a.relocateDirectoryRules(p, move.fromRel, move.toRel)
		roots = append(roots, buildRootMove{from: move.fromRel, to: move.toRel})
		a.listTree(p, path.Dir(move.fromRel))
	}
	if len(roots) > 0 {
		a.relocateBuildLinkedRootsBatch(p, roots)
	}
	if cut && p.tree.clip.cut && p.tree.clip.revision == clip.revision && slices.Equal(p.tree.clip.paths, clip.paths) {
		// A cut is consumed once, as before. Do not erase a newer Copy.
		p.tree.clip = treeClipboard{}
	}
	if failed != nil {
		a.treePasteFailed(failed)
	}
	a.listTree(p, dir)
	a.loadGit(p)
	a.refreshActiveVcsStatuses(p)
}

// Native I/O supplies facts; Core chooses each name and performs exclusive writes.
// Replan only after an actual collision, with a bounded retry budget.
func pasteTreeEntry(ctx context.Context, kernel Kernel, tree *fileTree, root, dir, source string, cut bool) (core.WorkspaceEntry, error) {
	if kernel == nil {
		return core.WorkspaceEntry{}, errors.ErrUnsupported
	}
	info, err := os.Lstat(source)
	if err != nil {
		return core.WorkspaceEntry{}, err
	}
	item := core.WorkspaceCopyItem{Name: filepath.Base(source), IsDirectory: info.IsDir()}
	var existing []string
	for attempt := 0; attempt < 512; attempt++ {
		names, err := kernel.PlanWorkspacePaste(ctx, []core.WorkspaceCopyItem{item}, existing, false)
		if err != nil {
			return core.WorkspaceEntry{}, err
		}
		if len(names) != 1 {
			return core.WorkspaceEntry{}, &core.Error{Code: core.CodeInvalidRequest, Command: "workspace.planPaste"}
		}
		target := path.Join(dir, names[0])
		var entry core.WorkspaceEntry
		if cut {
			if err := wslpath.CheckMove(source, filepath.Join(root, filepath.FromSlash(target))); err != nil {
				return core.WorkspaceEntry{}, err
			}
			rel, relErr := filepath.Rel(root, source)
			if relErr != nil {
				return core.WorkspaceEntry{}, relErr
			}
			entry, err = kernel.RenameWorkspaceEntry(ctx, root, filepath.ToSlash(rel), target)
		} else {
			if tree != nil && tree.reserveCopyTarget(target) != copyTargetReserved {
				existing = append(existing, names[0])
				continue
			}
			entry, err = kernel.CopyWorkspaceEntryFrom(ctx, root, filepath.Dir(source), filepath.Base(source), target)
			if tree != nil {
				tree.releaseCopyTarget(target)
			}
		}
		var refusal *core.Error
		if !errors.As(err, &refusal) || refusal.Code != core.CodeEntryExists {
			return entry, err
		}
		existing = append(existing, names[0])
	}
	return core.WorkspaceEntry{}, &core.Error{Code: core.CodeEntryExists, Command: "workspace.copyEntry"}
}

func (a *App) treePasteFailed(err error) {
	a.operationFailed("project_tree_paste", documentLogError(err))
	a.notifyError(i18n.SharedFormat(a.language(), "desktop.files.pasteFailed", map[string]string{"reason": treeErrorReason(err)}))
}
