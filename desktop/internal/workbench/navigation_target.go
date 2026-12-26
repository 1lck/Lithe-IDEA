package workbench

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteplaceholder"
)

// resolveRealPath resolves symlinks for path off the window thread. For a target path that
// does not yet exist on disk (no symlink along its missing suffix), it resolves the deepest
// existing ancestor and rejoins the missing components so symlinked roots like /var ->
// /private/var still match. Dangling symlinks and non-missing filesystem errors fail closed
// rather than returning an unverified lexical path.
func resolveRealPath(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	clean := filepath.Clean(path)
	resolved, err := filepath.EvalSymlinks(clean)
	if err == nil {
		return filepath.Clean(resolved), nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	var suffix []string
	cur := clean
	for {
		_, lerr := os.Lstat(cur)
		if lerr == nil {
			// The path exists (for example, a dangling symlink) even though EvalSymlinks
			// reported ErrNotExist; refuse to walk past it.
			return "", err
		}
		// log-exempt: 预期的缺失：目标文件尚未落盘，继续向上解析最近的已存在父目录。
		if !errors.Is(lerr, fs.ErrNotExist) {
			return "", lerr
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
		resolvedAncestor, aerr := filepath.EvalSymlinks(cur)
		if aerr == nil {
			parts := make([]string, 0, len(suffix)+1)
			parts = append(parts, filepath.Clean(resolvedAncestor))
			for i := len(suffix) - 1; i >= 0; i-- {
				parts = append(parts, suffix[i])
			}
			return filepath.Join(parts...), nil
		}
		// log-exempt: 预期的缺失：父目录也不存在，继续向上解析直到已存在的祖先目录。
		if !errors.Is(aerr, fs.ErrNotExist) {
			return "", aerr
		}
	}
}

// navigationWorkspace is a snapshot taken before the worker starts. Only a
// local workspace resolves symlinks here. Remote documents use POSIX host paths
// for classification and the host reader, which rejects links, for all I/O.
type navigationWorkspace struct {
	kernel         editorKernel
	registry       *syntax.Registry
	remote         *remoteDocuments
	root, platform string
}

func (a *App) navigationWorkspace(p *project) navigationWorkspace {
	kernel, _ := a.kernel.(editorKernel)
	w := navigationWorkspace{kernel: kernel, registry: a.syntaxRegistry(), remote: a.remoteDocuments(p), platform: core.DocumentPathPlatform()}
	if w.remote != nil {
		w.root, w.platform = w.remote.binding.RemoteRoot(), "posix"
	} else if !p.standalone {
		w.root = p.root
	}
	return w
}

func (w navigationWorkspace) resolveRoot() (string, error) {
	if w.remote != nil {
		return "", nil
	}
	return resolveRealPath(w.root)
}

func (a *App) classifyNavigationTarget(ctx context.Context, w navigationWorkspace, resolvedRoot string, target core.PluginSemanticLocation, sourceLanguageID string) (core.NavigationTargetClassificationResult, error) {
	if w.kernel == nil {
		return core.NavigationTargetClassificationResult{}, errors.New("navigation target classifier unavailable")
	}
	if err := ctx.Err(); err != nil {
		return core.NavigationTargetClassificationResult{}, err
	}
	local := filepath.Clean(target.FilePath)
	req := core.NavigationTargetClassificationRequest{
		Platform: w.platform, WorkspaceRoot: w.root, ResolvedWorkspaceRoot: resolvedRoot,
		Path: local, SourceLanguageID: sourceLanguageID, IsReadOnly: target.IsReadOnly,
	}
	var err error
	if w.remote == nil {
		req.ResolvedPath, err = resolveRealPath(local)
	} else {
		req.Path, _, _, err = w.remote.target(local)
	}
	if err != nil {
		return core.NavigationTargetClassificationResult{}, err
	}
	req.LanguageID, _, _ = a.resolvePathLanguage(ctx, w.registry, local)
	if req.ResolvedPath == local {
		req.ResolvedLanguageID = req.LanguageID
	} else if req.ResolvedPath != "" {
		req.ResolvedLanguageID, _, _ = a.resolvePathLanguage(ctx, w.registry, req.ResolvedPath)
	}
	return w.kernel.ClassifyNavigationTarget(ctx, req)
}

// Core diagnostic messages may include a file name even on a local workspace.
func navigationLogError(err error) error {
	var coreErr *core.Error
	if errors.As(err, &coreErr) {
		return &core.Error{Command: coreErr.Command, Code: coreErr.Code, Message: "navigation request failed"}
	}
	return documentLogError(err)
}

// openNavigationTargetWith enforces Core's lsp.classifyNavigationTarget policy before opening
// a physical jump target, keeping symlink and language lookups off the window thread.
func (a *App) openNavigationTargetWith(target core.PluginSemanticLocation, sourceLanguageID string, rightSplit bool) {
	p := a.project
	if p == nil {
		return
	}
	a.closePluginSemantics()
	line, col := int(target.Range.Start.Line), int(target.Range.Start.UTF16Column)
	if target.FilePath == "" {
		anchor := ""
		if rightSplit {
			anchor = activeEditorGroup(p)
		}
		a.openContentTargetWith(p, target.URI, line, col, rightSplit, anchor)
		return
	}
	a.openPhysicalNavigationTarget(p, target, sourceLanguageID, rightSplit)
}

// A file link arrives with just its URI. Resolve it in the same worker as
// classification, with one owner across both calls and virtual navigation.
func (a *App) openPhysicalNavigationTarget(p *project, target core.PluginSemanticLocation, sourceLanguageID string, rightSplit bool) {
	w := a.navigationWorkspace(p)
	request := newContentOpenRequest(p, rightSplit, activeEditorGroup(p))
	a.contentOpen = request
	request.cancel = a.background(p, documentPathTimeout, func(ctx context.Context) func(*App) {
		var result core.NavigationTargetClassificationResult
		var err error
		if target.FilePath == "" {
			var paths []string
			paths, err = a.documentPathsOn(ctx, []string{target.URI}, w.platform)
			if err == nil && len(paths) > 0 && paths[0] != "" {
				target.FilePath = paths[0]
				if w.remote != nil {
					var ok bool
					target.FilePath, ok = remoteplaceholder.LocalPath(w.remote.binding.LocalRoot(), w.root, paths[0])
					if !ok {
						err = errRemoteOutsideFolder
					}
				}
			}
		}
		if err == nil && target.FilePath != "" {
			var resolvedRoot string
			resolvedRoot, err = w.resolveRoot()
			if err == nil {
				result, err = a.classifyNavigationTarget(ctx, w, resolvedRoot, target, sourceLanguageID)
			}
		}
		return func(a *App) {
			if a.contentOpen != request {
				return
			}
			// Classification may start a second worker for the file read. Keep
			// the same owner until that read finishes or the user takes over.
			waiting := false
			defer func() {
				if !waiting && a.contentOpen == request {
					a.contentOpen = nil
				}
			}()
			if !request.current(a) {
				return
			}
			if err != nil {
				// log-exempt: 用户取消：项目关闭或被新的导航请求取代时取消目标分类。
				if errors.Is(err, context.Canceled) {
					return
				}
				a.operationFailed("lsp_navigation_target", navigationLogError(err))
				a.notifyError(i18n.Shared(a.language(), "desktop.semantics.operationFailed"))
				return
			}
			if target.FilePath == "" {
				a.operationRejected("plugin_navigation", "target_unavailable")
				a.notifyError(i18n.Shared(a.language(), "desktop.semantics.targetUnavailable"))
				return
			}
			if result.Classification == core.NavigationTargetRejected {
				a.operationRejected("plugin_navigation", "target_outside_workspace")
				a.notifyError(i18n.Shared(a.language(), "desktop.semantics.targetRejected"))
				return
			}
			path := filepath.Clean(target.FilePath)
			a.openFileAtPositionWithOptions(p, path, target.Range.Start.Line, target.Range.Start.UTF16Column, rightSplit, result.IsReadOnly, documentOpenOptions{
				stale: func() bool { return a.contentOpen != request || !request.current(a) },
			})
			if p.docs.opening[path] && a.contentOpen == request {
				waiting = true
				if p.docs.openWaiters == nil {
					p.docs.openWaiters = make(map[string][]func(*document, error))
				}
				p.docs.openWaiters[path] = append(p.docs.openWaiters[path], func(*document, error) {
					if a.contentOpen == request {
						a.contentOpen = nil
					}
				})
			}
		}
	})
}

// lockNavigationTarget applies the same policy to an open editor and its
// editable preview. Never strand unsaved work in a read-only document.
func (a *App) lockNavigationTarget(d *document) bool {
	if d.dirty() {
		a.rejectUnsavedNavigation()
		return false
	}
	if d.navigationReadOnly {
		return true
	}
	d.navigationReadOnly = true
	d.view.SetReadOnly(true)
	// A working-copy Diff also mirrors edits into this document. Return
	// it to the same read-only layout as a file without a writable editor.
	p := a.project
	for _, tab := range p.diffs.list {
		if diffWritable(tab) && p.docs.byPath(tab.documentPath(p)) == d {
			a.presentDiff(tab)
		}
	}
	a.syncSourcePreviewReadOnly(d)
	a.updateDocCommentReadOnly(d)
	return true
}

func (a *App) rejectUnsavedNavigation() {
	a.operationRejected("plugin_navigation", "target_unsaved")
	a.notifyError(i18n.Shared(a.language(), "desktop.semantics.targetUnsaved"))
}
