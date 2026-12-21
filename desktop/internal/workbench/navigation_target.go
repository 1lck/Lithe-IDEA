package workbench

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func navigationTargetPlatform() string {
	if runtime.GOOS == "windows" {
		return "windows"
	}
	return "posix"
}

// navigationWorkspaceRoot returns the workspace root passed to Core's navigation target
// classifier. Standalone windows have no workspace, so Core accepts any target file.
func navigationWorkspaceRoot(p *project) string {
	if p == nil || p.standalone {
		return ""
	}
	return p.root
}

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

func (a *App) classifyNavigationTargetWithRoot(ctx context.Context, kernel editorKernel, registry *syntax.Registry, workspaceRoot, resolvedWorkspaceRoot string, target core.PluginSemanticLocation, sourceLanguageID string) (core.NavigationTargetClassificationResult, error) {
	if kernel == nil {
		return core.NavigationTargetClassificationResult{}, errors.New("navigation target classifier unavailable")
	}
	cleanPath := filepath.Clean(target.FilePath)
	resolvedPath, err := resolveRealPath(cleanPath)
	if err != nil {
		return core.NavigationTargetClassificationResult{}, err
	}
	languageID, _, _ := a.resolvePathLanguage(ctx, registry, cleanPath)
	resolvedLanguageID := languageID
	if resolvedPath != cleanPath {
		resolvedLanguageID = ""
		if resolvedPath != "" {
			resolvedLanguageID, _, _ = a.resolvePathLanguage(ctx, registry, resolvedPath)
		}
	}
	return kernel.ClassifyNavigationTarget(ctx, core.NavigationTargetClassificationRequest{
		Platform:              navigationTargetPlatform(),
		WorkspaceRoot:         workspaceRoot,
		ResolvedWorkspaceRoot: resolvedWorkspaceRoot,
		Path:                  cleanPath,
		ResolvedPath:          resolvedPath,
		SourceLanguageID:      sourceLanguageID,
		LanguageID:            languageID,
		ResolvedLanguageID:    resolvedLanguageID,
		IsReadOnly:            target.IsReadOnly,
	})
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
	kernel, _ := a.kernel.(editorKernel)
	registry := a.syntaxRegistry()
	workspaceRoot := navigationWorkspaceRoot(p)
	a.semantics.navGen++
	gen := a.semantics.navGen
	owner := p.ctx
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		var resolvedWorkspaceRoot string
		var resolveErr error
		if workspaceRoot != "" {
			resolvedWorkspaceRoot, resolveErr = resolveRealPath(workspaceRoot)
		}
		var result core.NavigationTargetClassificationResult
		err := resolveErr
		if err == nil {
			result, err = a.classifyNavigationTargetWithRoot(ctx, kernel, registry, workspaceRoot, resolvedWorkspaceRoot, target, sourceLanguageID)
		}
		return func(a *App) {
			if a.project != p || a.semantics.navGen != gen || owner.Err() != nil {
				return
			}
			if err != nil {
				// log-exempt: 用户取消：项目关闭或被新的导航请求取代时取消目标分类。
				if errors.Is(err, context.Canceled) {
					return
				}
				a.operationFailed("lsp_navigation_target", err)
				a.notifyError(i18n.Shared(a.language(), "desktop.semantics.operationFailed"))
				return
			}
			if result.Classification == core.NavigationTargetRejected {
				a.operationRejected("plugin_navigation", "target_outside_workspace")
				a.notifyError(i18n.Shared(a.language(), "desktop.semantics.targetRejected"))
				return
			}
			a.openFileAtPositionWithReadOnly(p, target.FilePath, line, col, rightSplit, result.IsReadOnly)
		}
	})
}
