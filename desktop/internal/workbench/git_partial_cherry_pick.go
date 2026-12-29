package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

var errPartialCherryPickUnsavedDocs = errors.New("partial cherry-pick unsaved documents")

// partialCherryPickState holds the modal state for file-level partial cherry-picking of one
// commit without committing. Core owns commit diff export, forward-check validation, and
// token-guarded application via git.patchExport / git.patchPreview / git.patchApply.
type partialCherryPickState struct {
	open, loading, checking, applying bool
	generation                        uint64
	cancel                            context.CancelFunc
	root, revision, parent, subject   string
	files                             []core.GitPatchFile
	selected                          map[string]bool
	stage                             bool
	patch                             string
	preview                           core.GitPatchPreviewResponse
	err                               string
	list                              ui.ListState
}

func partialCherryPickFileKey(file core.GitPatchFile) string {
	if file.OriginalPath != nil {
		return *file.OriginalPath + "\x00" + file.Path
	}
	return file.Path
}

func (s *partialCherryPickState) selectedCount() int {
	count := 0
	for _, file := range s.files {
		if s.selected[partialCherryPickFileKey(file)] {
			count++
		}
	}
	return count
}

func (s *partialCherryPickState) previewReady() bool {
	return s.preview.Applicable && s.preview.ExpectedState != nil && *s.preview.ExpectedState != ""
}

// selectedPaths returns the repository-relative literal paths for Core export. Returning nil
// tells Core to export the entire commit; callers must ensure selectedCount() > 0 first.
func (s *partialCherryPickState) selectedPaths() []string {
	if s.selectedCount() == len(s.files) {
		return nil
	}
	paths := make([]string, 0, len(s.files))
	for _, file := range s.files {
		if !s.selected[partialCherryPickFileKey(file)] {
			continue
		}
		if file.OriginalPath != nil && *file.OriginalPath != "" {
			paths = append(paths, *file.OriginalPath)
		}
		paths = append(paths, file.Path)
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

func applyPartialCherryPickPreselect(files []core.GitPatchFile, preselect []string) map[string]bool {
	selected := make(map[string]bool, len(files))
	if preselect == nil {
		for _, file := range files {
			selected[partialCherryPickFileKey(file)] = true
		}
		return selected
	}
	wanted := make(map[string]bool, len(preselect))
	for _, path := range preselect {
		if path != "" {
			wanted[path] = true
		}
	}
	for _, file := range files {
		if wanted[file.Path] {
			selected[partialCherryPickFileKey(file)] = true
		}
	}
	return selected
}

func commitFileIdentity(file core.GitCommitFile) string {
	if file.LiteralPath != "" {
		return file.LiteralPath
	}
	return file.Path
}

func (a *App) selectedLogCommit(p *project) (root string, commit core.GitCommit, ok bool) {
	if p == nil || p.log.selected == "" {
		return "", core.GitCommit{}, false
	}
	root, hash := p.logCommitAt(p.log.selected)
	commit, ok = p.log.commit(p.log.selected)
	if !ok && p.log.detail != nil && p.log.detail.Commit.Hash != "" {
		commit, ok = p.log.detail.Commit, true
	}
	if ok && commit.Hash == "" {
		commit.Hash = hash
	}
	return root, commit, ok && commit.Hash != ""
}

func (a *App) canPartialCherryPickLogSelection(p *project) bool {
	if !a.gitPatchAvailable(p) || p.log.filesState != logFilesReady || len(p.log.files) == 0 {
		return false
	}
	_, _, ok := a.selectedLogCommit(p)
	if !ok {
		return false
	}
	v := &a.logView
	if v.file != "" {
		return slices.ContainsFunc(p.log.files, func(f core.GitCommitFile) bool { return f.Path == v.file })
	}
	if v.folder != "" {
		i := slices.IndexFunc(p.log.folders, func(folder logFolder) bool { return folder.dir == v.folder })
		return i >= 0 && len(p.log.folders[i].files) > 0
	}
	return false
}

func (a *App) partialCherryPickLogSelection(p *project, surface actionSurface) {
	if !a.canPartialCherryPickLogSelection(p) {
		return
	}
	root, commit, ok := a.selectedLogCommit(p)
	if !ok {
		return
	}
	v := &a.logView
	var preselect []string
	if v.file != "" {
		if i := slices.IndexFunc(p.log.files, func(f core.GitCommitFile) bool { return f.Path == v.file }); i >= 0 {
			preselect = []string{commitFileIdentity(p.log.files[i])}
		}
	} else if v.folder != "" {
		if i := slices.IndexFunc(p.log.folders, func(folder logFolder) bool { return folder.dir == v.folder }); i >= 0 {
			for _, idx := range p.log.folders[i].files {
				if idx >= 0 && idx < len(p.log.files) {
					preselect = append(preselect, commitFileIdentity(p.log.files[idx]))
				}
			}
		}
	}
	if len(preselect) == 0 {
		return
	}
	a.beginPartialCherryPick(p, root, commit, preselect, surface)
}

func (a *App) beginPartialCherryPick(p *project, root string, commit core.GitCommit, preselect []string, surface actionSurface) {
	if !a.gitPatchAvailable(p) || commit.Hash == "" {
		return
	}
	a.performed("git.log.partialCherryPick", surface)
	if len(commit.ParentHashes) == 0 {
		// Core's commits source compares two commit revisions and cannot export an initial root commit.
		a.operationRejected("git_partial_cherry_pick", "root_commit_unsupported")
		a.notifyInfo(i18n.Shared(a.language(), "desktop.gitHistory.partialCherryPickRootCommit"))
		return
	}
	kernel := a.kernel.(gitPatchKernel)
	a.closePartialCherryPick(p)
	s := &p.gitHistory.partialCherryPick
	s.generation++
	gen := s.generation
	*s = partialCherryPickState{
		open:       true,
		loading:    true,
		generation: gen,
		root:       root,
		revision:   commit.Hash,
		parent:     commit.ParentHashes[0],
		subject:    commit.Subject,
	}
	preselectCopy := slices.Clone(preselect)
	req := core.GitPatchExportRequest{
		Root:           root,
		Source:         core.GitPatchCommits,
		BaseRevision:   s.parent,
		TargetRevision: s.revision,
		MetadataOnly:   true,
	}
	s.cancel = a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		exported, err := kernel.GitPatchExport(ctx, req)
		a.logGitPatchFailure(ctx, "git_partial_cherry_pick_files", err)
		return func(a *App) {
			s := &p.gitHistory.partialCherryPick
			if !s.open || s.generation != gen {
				return
			}
			s.loading, s.cancel = false, nil
			if gitPatchCancelled(err) {
				return
			}
			if err != nil {
				s.err = a.gitPatchReason(err)
				return
			}
			s.files = exported.Files
			s.selected = applyPartialCherryPickPreselect(exported.Files, preselectCopy)
			if s.selectedCount() > 0 {
				a.checkPartialCherryPick(p)
			}
		}
	})
}

func (a *App) closePartialCherryPick(p *project) {
	if p == nil {
		return
	}
	s := &p.gitHistory.partialCherryPick
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	*s = partialCherryPickState{generation: s.generation + 1}
}

func (a *App) setPartialCherryPickFile(p *project, key string, checked bool) {
	s := &p.gitHistory.partialCherryPick
	if !s.open || s.loading || s.applying {
		return
	}
	if s.selected == nil {
		s.selected = make(map[string]bool, len(s.files))
	}
	s.selected[key] = checked
	a.checkPartialCherryPick(p)
	if canvas := ui.Canvas(); canvas != nil {
		canvas.RequestFrame()
	}
}

func (a *App) setAllPartialCherryPickFiles(p *project, selected bool) {
	s := &p.gitHistory.partialCherryPick
	if !s.open || s.loading || s.applying || len(s.files) == 0 {
		return
	}
	if s.selected == nil {
		s.selected = make(map[string]bool, len(s.files))
	}
	for _, file := range s.files {
		s.selected[partialCherryPickFileKey(file)] = selected
	}
	a.checkPartialCherryPick(p)
}

func (a *App) checkPartialCherryPick(p *project) {
	s := &p.gitHistory.partialCherryPick
	kernel, ok := a.kernel.(gitPatchKernel)
	if !ok || !s.open || s.loading || s.applying {
		return
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.generation++
	gen := s.generation
	// Changing selected files or staging option immediately revokes the prior Apply token.
	s.patch = ""
	s.preview = core.GitPatchPreviewResponse{}
	s.err = ""
	if s.selectedCount() == 0 {
		s.checking = false
		return
	}
	target := core.GitPatchWorktree
	if s.stage {
		target = core.GitPatchIndexAndWorktree
	}
	exportReq := core.GitPatchExportRequest{
		Root:           s.root,
		Source:         core.GitPatchCommits,
		Paths:          s.selectedPaths(),
		BaseRevision:   s.parent,
		TargetRevision: s.revision,
	}
	s.checking = true
	s.cancel = a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		exported, err := kernel.GitPatchExport(ctx, exportReq)
		if err != nil {
			a.logGitPatchFailure(ctx, "git_partial_cherry_pick_export", err)
			return func(a *App) {
				s := &p.gitHistory.partialCherryPick
				if !s.open || s.generation != gen {
					return
				}
				s.checking, s.cancel = false, nil
				if !gitPatchCancelled(err) {
					s.err = a.gitPatchReason(err)
				}
			}
		}
		if exported.Patch == "" {
			return func(a *App) {
				s := &p.gitHistory.partialCherryPick
				if !s.open || s.generation != gen {
					return
				}
				s.checking, s.cancel = false, nil
				s.err = i18n.Shared(a.language(), "desktop.gitHistory.partialCherryPickEmptySelection")
			}
		}
		preview, err := kernel.GitPatchPreview(ctx, core.GitPatchPreviewRequest{
			Root:    s.root,
			Patch:   exported.Patch,
			Target:  target,
			Reverse: false,
		})
		a.logGitPatchFailure(ctx, "git_partial_cherry_pick_preview", err)
		return func(a *App) {
			s := &p.gitHistory.partialCherryPick
			if !s.open || s.generation != gen {
				return
			}
			s.checking, s.cancel = false, nil
			if gitPatchCancelled(err) {
				return
			}
			if err != nil {
				s.err = a.gitPatchReason(err)
				return
			}
			s.patch = exported.Patch
			s.preview = preview
			if !preview.Applicable {
				a.operationRejected("git_partial_cherry_pick_preview", "not_applicable")
			}
		}
	})
}

// unsavedInPartialCherryPickRepo performs a synchronous in-memory check before launching background
// apply: lexical projectRelative plus nested repository alias matching without UI-thread disk I/O.
func (p *project) unsavedInPartialCherryPickRepo(root string) bool {
	if p.unsavedInRepository(root) {
		return true
	}
	for _, d := range p.docs.list {
		if d.virtual || !d.dirty() {
			continue
		}
		if owner, _ := p.nestedOwner(d.path); owner != nil && owner.root == root {
			return true
		}
	}
	return false
}

func (p *project) dirtyDocumentPaths() []string {
	var paths []string
	for _, d := range p.docs.list {
		if !d.virtual && d.dirty() {
			paths = append(paths, d.path)
		}
	}
	return paths
}

func hasUnsavedInCanonicalRoot(root string, dirtyPaths []string) bool {
	if root == "" || len(dirtyPaths) == 0 {
		return false
	}
	canonicalRoot := canonicalEvalPath(root)
	for _, path := range dirtyPaths {
		if _, inside := projectRelative(canonicalRoot, canonicalEvalPath(path)); inside {
			return true
		}
	}
	return false
}

func canonicalEvalPath(path string) string {
	cur := filepath.Clean(path)
	var suffix []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return resolved
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(path)
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}

func (a *App) applyPartialCherryPick(p *project) {
	s := &p.gitHistory.partialCherryPick
	kernel, ok := a.kernel.(gitPatchKernel)
	if !ok || !s.open || s.loading || s.checking || s.applying || !a.gitPatchAvailable(p) || s.selectedCount() == 0 || !s.previewReady() {
		return
	}
	a.performed("git.partialCherryPick.apply", surfaceButton)
	if p.unsavedInPartialCherryPickRepo(s.root) {
		s.err = i18n.Shared(a.language(), "desktop.gitPatch.unsaved")
		s.preview.ExpectedState = nil
		a.operationRejected("git_partial_cherry_pick_apply", "unsaved_documents")
		return
	}
	target := core.GitPatchWorktree
	if s.stage {
		target = core.GitPatchIndexAndWorktree
	}
	request := core.GitPatchApplyRequest{
		Root:          s.root,
		Patch:         s.patch,
		Target:        target,
		Reverse:       false,
		ExpectedState: *s.preview.ExpectedState,
	}
	dirtyPaths := p.dirtyDocumentPaths()
	revision := s.revision
	appliedCount := len(s.preview.Files)
	if appliedCount == 0 {
		appliedCount = s.selectedCount()
	}
	s.applying, s.err = true, ""
	s.preview.ExpectedState = nil
	a.backgroundHostWrite(p, gitTimeout, func(ctx context.Context) func(*App) {
		var err error
		if hasUnsavedInCanonicalRoot(request.Root, dirtyPaths) {
			err = errPartialCherryPickUnsavedDocs
		} else {
			_, err = kernel.GitPatchApply(ctx, request)
			a.logGitPatchFailure(ctx, "git_partial_cherry_pick_apply", err)
		}
		return func(a *App) {
			s := &p.gitHistory.partialCherryPick
			s.applying = false
			if errors.Is(err, errPartialCherryPickUnsavedDocs) {
				s.err = i18n.Shared(a.language(), "desktop.gitPatch.unsaved")
				a.operationRejected("git_partial_cherry_pick_apply", "unsaved_documents")
				return
			}
			// A failed or cancelled native write can still have modified worktree files.
			a.afterHistoryWrite(p, request.Root)
			a.reloadDiffs(p, request.Root)
			for _, d := range p.docs.list {
				if !d.virtual && !d.scratch {
					d.checkPending = true
				}
			}
			a.scheduleDocumentChecks(p)
			if gitPatchCancelled(err) {
				return
			}
			if err != nil {
				s.err = a.gitPatchReason(err)
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.gitHistory.partialCherryPickFailed", map[string]string{"reason": s.err}))
				return
			}
			a.closePartialCherryPick(p)
			a.notifySuccess(i18n.SharedFormat(a.language(), "desktop.gitHistory.partialCherryPicked", map[string]string{
				"hash":  shortHash(revision),
				"count": strconv.Itoa(appliedCount),
			}))
		}
	})
}
