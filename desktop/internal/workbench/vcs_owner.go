package workbench

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

type vcsOwnerKernel interface {
	VcsOwnerOf(context.Context, []string, []string, []string) ([]core.VcsFileOwner, error)
}

// vcsDetectionIDs extracts root and ambiguous directory ID slices from a VCS detection snapshot
// for Core vcs.ownerOf calls. Both returned slices are non-nil even on empty inputs.
func vcsDetectionIDs(detectedRoots []core.VcsRoot, ambiguous []core.VcsAmbiguous) (rootIDs, ambiguousIDs []string) {
	rootIDs = make([]string, 0, len(detectedRoots))
	for _, r := range detectedRoots {
		rootIDs = append(rootIDs, r.ID)
	}
	ambiguousIDs = make([]string, 0, len(ambiguous))
	for _, dir := range ambiguous {
		ambiguousIDs = append(ambiguousIDs, dir.ID)
	}
	return rootIDs, ambiguousIDs
}

// locateVcsOwner selects the current file's working copy without host-side nesting
// rules. Every detected VCS and ambiguous directory participates in Core's answer,
// so a nested provider or an unmapped root cannot be claimed by an enclosing one.
func (a *App) locateVcsOwner(p *project, t vcsTarget) {
	kernel, ok := a.kernel.(vcsOwnerKernel)
	d := p.selectedDocument(p.docs.group)
	if !ok || a.project != p || d == nil || d.virtual || d.scratch || t.view.locating || !p.vcs.detected {
		return
	}
	a.performed("vcs.locateOwner", surfaceButton)
	if p.vcs.detection.Truncated || d.path == "" {
		a.vcsOwnerMissing()
		return
	}
	workspaceRoot := p.root
	documentPath := d.path
	detectedRoots := slices.Clone(p.vcs.detection.Roots)
	roots, ambiguous := vcsDetectionIDs(detectedRoots, p.vcs.detection.Ambiguous)
	targetVcs := t.window.Vcs
	generation, previousRoot := p.vcs.generation, t.view.root
	t.view.locating = true
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		wsPath, canonicalDoc, inside, err := vcsWorkspaceRelativePath(workspaceRoot, documentPath)
		if err != nil {
			return a.finishVcsOwnerFailure(p, t, d, documentPath, generation, previousRoot, err)
		}
		if !inside {
			return a.finishVcsOwnerMissing(p, t, d, documentPath, generation, previousRoot)
		}
		owners, err := kernel.VcsOwnerOf(ctx, roots, ambiguous, []string{wsPath})
		if err != nil {
			return a.finishVcsOwnerFailure(p, t, d, documentPath, generation, previousRoot, err)
		}
		if len(owners) != 1 || owners[0].Root == nil {
			return a.finishVcsOwnerMissing(p, t, d, documentPath, generation, previousRoot)
		}
		index := slices.IndexFunc(detectedRoots, func(root core.VcsRoot) bool {
			return root.ID == *owners[0].Root && root.Vcs == targetVcs
		})
		if index < 0 {
			return a.finishVcsOwnerMissing(p, t, d, documentPath, generation, previousRoot)
		}
		root := detectedRoots[index]
		relative, ok, err := vcsRootRelativePath(root.Path, documentPath, canonicalDoc)
		if err != nil {
			return a.finishVcsOwnerFailure(p, t, d, documentPath, generation, previousRoot, err)
		}
		if !ok {
			return a.finishVcsOwnerMissing(p, t, d, documentPath, generation, previousRoot)
		}
		return func(a *App) {
			if !vcsOwnerAnswerCurrent(p, t, d, documentPath, generation, previousRoot) || t.view.isBusy() || t.view.checks != nil {
				return
			}
			t.view.selectRoot(root.ID)
			state := t.view.rootView(root.ID)
			state.lists.clearSelection()
			state.selected, state.lists.selected, state.lists.anchor = relative, relative, relative
		}
	})
}

func vcsOwnerAnswerCurrent(p *project, t vcsTarget, d *document, documentPath string, generation uint64, previousRoot string) bool {
	t.view.locating = false
	return p.vcs.generation == generation &&
		p.vcs.views[t.id] == t.view &&
		t.view.root == previousRoot &&
		p.selectedDocument(p.docs.group) == d &&
		d.path == documentPath
}

func (a *App) finishVcsOwnerFailure(p *project, t vcsTarget, d *document, documentPath string, generation uint64, previousRoot string, err error) func(*App) {
	return func(a *App) {
		if !vcsOwnerAnswerCurrent(p, t, d, documentPath, generation, previousRoot) {
			return
		}
		a.operationFailed("vcs_owner_of", documentLogError(err))
		a.notifyError(i18n.Shared(a.language(), "desktop.vcsOwner.failed"))
	}
}

func (a *App) finishVcsOwnerMissing(p *project, t vcsTarget, d *document, documentPath string, generation uint64, previousRoot string) func(*App) {
	return func(a *App) {
		if !vcsOwnerAnswerCurrent(p, t, d, documentPath, generation, previousRoot) {
			return
		}
		a.vcsOwnerMissing()
	}
}

// vcsWorkspaceRelativePath maps documentPath into workspaceRoot and also computes a
// canonical-directory document path (preserving the document filename itself when it is a
// symlink inside a working copy) so root-relative comparison succeeds against Core's
// canonicalized root paths. Runs on a background goroutine.
func vcsWorkspaceRelativePath(workspaceRoot, documentPath string) (wsSlash, canonicalDoc string, inside bool, err error) {
	cleanedDoc := filepath.Clean(documentPath)
	realWorkspace, wsErr := filepath.EvalSymlinks(workspaceRoot)
	if wsErr != nil {
		// log-exempt: 预期的缺失：工作区目录在磁盘上不存在时无法解析其符号链接别名，回退到词法路径比较。
		if !errors.Is(wsErr, fs.ErrNotExist) {
			return "", "", false, wsErr
		}
		realWorkspace = ""
	}
	if slash, ok := cleanRelativeSlash(workspaceRoot, cleanedDoc); ok {
		canonical := cleanedDoc
		if realWorkspace != "" {
			canonical = filepath.Join(realWorkspace, filepath.FromSlash(slash))
		}
		return slash, canonical, true, nil
	}
	if realWorkspace != "" && realWorkspace != workspaceRoot {
		if slash, ok := cleanRelativeSlash(realWorkspace, cleanedDoc); ok {
			return slash, cleanedDoc, true, nil
		}
	}
	// Resolve symlinked parent directories without dereferencing the leaf file itself so a
	// symlinked file tracked inside a working copy retains its working-copy relative path.
	resolvedDir, dirErr := resolveExistingDirSymlinks(filepath.Dir(cleanedDoc))
	if dirErr != nil {
		// log-exempt: 预期的缺失：文档所在目录链不存在时按工作区外未归属处理。
		if errors.Is(dirErr, fs.ErrNotExist) {
			return "", "", false, nil
		}
		return "", "", false, dirErr
	}
	resolvedDoc := filepath.Join(resolvedDir, filepath.Base(cleanedDoc))
	base := realWorkspace
	if base == "" {
		base = workspaceRoot
	}
	if slash, ok := cleanRelativeSlash(base, resolvedDoc); ok {
		return slash, resolvedDoc, true, nil
	}
	return "", "", false, nil
}

// resolveExistingDirSymlinks resolves symlinks on the deepest existing ancestor directory of
// dir and re-attaches any non-existent trailing path components.
func resolveExistingDirSymlinks(dir string) (string, error) {
	cur := filepath.Clean(dir)
	var suffix []string
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			parts := make([]string, 0, 1+len(suffix))
			parts = append(parts, resolved)
			for i := len(suffix) - 1; i >= 0; i-- {
				parts = append(parts, suffix[i])
			}
			return filepath.Join(parts...), nil
		}
		// log-exempt: 预期的缺失：向上回溯尚未创建或已删除的目录层级，直到定位到可解析符号链接的现有父目录。
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err
		}
		base := filepath.Base(cur)
		if base == "." || base == ".." {
			return "", err
		}
		suffix = append(suffix, base)
		cur = parent
	}
}

// vcsRootRelativePath computes a clean slash path relative to rootPath without ever leaving
// the working copy with ".." segments.
func vcsRootRelativePath(rootPath, documentPath, canonicalDoc string) (string, bool, error) {
	if rel, ok := cleanRelativeSlash(rootPath, documentPath); ok {
		return rel, true, nil
	}
	if canonicalDoc != "" && canonicalDoc != documentPath {
		if rel, ok := cleanRelativeSlash(rootPath, canonicalDoc); ok {
			return rel, true, nil
		}
	}
	realRoot, err := filepath.EvalSymlinks(rootPath)
	if err != nil {
		// log-exempt: 预期的缺失：工作副本根目录在磁盘上不存在时无法解析符号链接别名，交由调用方按未归属处理。
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	if canonicalDoc != "" {
		if rel, ok := cleanRelativeSlash(realRoot, canonicalDoc); ok {
			return rel, true, nil
		}
	}
	if rel, ok := cleanRelativeSlash(realRoot, documentPath); ok {
		return rel, true, nil
	}
	return "", false, nil
}

func (a *App) vcsOwnerMissing() {
	a.operationRejected("vcs_owner_of", "no_owner_for_provider")
	a.notifyInfo(i18n.Shared(a.language(), "desktop.vcsOwner.unowned"))
}
