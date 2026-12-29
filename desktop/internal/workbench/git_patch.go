package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/documentio"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// Git owns patch parsing, checks and reviewed-state validation. The desktop owns only
// native file I/O, background task lifetimes and the presentation of Core's result.
type gitPatchKernel interface {
	GitPatchExport(context.Context, core.GitPatchExportRequest) (core.GitPatchExportResponse, error)
	GitPatchPreview(context.Context, core.GitPatchPreviewRequest) (core.GitPatchPreviewResponse, error)
	GitPatchApply(context.Context, core.GitPatchApplyRequest) (core.GitPatchApplyResponse, error)
}

type gitPatchState struct {
	open, picking, exporting, checking, applying bool
	generation                                   uint64
	cancel                                       context.CancelFunc
	root, name, patch                            string
	stage, reverse                               bool
	preview                                      core.GitPatchPreviewResponse
	err                                          string
	list                                         ui.ListState
}

// gitPatchExportable reports whether a patch can be exported now. Exporting only reads, so it
// waits for the patch dialog's own work and never for a Git write.
func (a *App) gitPatchExportable(p *project) bool {
	_, ok := a.kernel.(gitPatchKernel)
	return ok && p != nil && p.remote == nil && p.hasRepository() && !p.git.safeMode &&
		!p.patch.picking && !p.patch.exporting && !p.patch.applying
}

// gitPatchAvailable reports whether a patch can be applied now. Beyond the patch dialog's own work
// it waits for the operations of the window that change files: the shelf and rollback, and those
// that may rewrite open documents. Core queues the Git writes that change the same checkout.
func (a *App) gitPatchAvailable(p *project) bool {
	return a.gitPatchExportable(p) && !p.shelf.busy && !p.review.rollback.busy && p.docs.hostWrites.running == 0
}

func (a *App) exportGitPatch(p *project, request core.GitPatchExportRequest, surface actionSurface) {
	if !a.gitPatchExportable(p) {
		return
	}
	a.performed("git.patch.export", surface)
	p.patch.exporting = true
	kernel := a.kernel.(gitPatchKernel)
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		result, err := kernel.GitPatchExport(ctx, request)
		a.logGitPatchFailure(ctx, "git_patch_export", err)
		return func(a *App) {
			if err != nil {
				p.patch.exporting = false
				if !gitPatchCancelled(err) {
					a.notifyError(i18n.SharedFormat(a.language(), "desktop.gitPatch.exportFailed", map[string]string{"reason": a.gitPatchReason(err)}))
				}
				return
			}
			if result.Patch == "" {
				p.patch.exporting = false
				a.notifyInfo(i18n.Shared(a.language(), "desktop.gitPatch.empty"))
				return
			}
			a.saveGitPatch(p, result.Patch)
		}
	})
}

func (a *App) exportCommitGitPatch(p *project, root string, commit core.GitCommit) {
	if len(commit.ParentHashes) == 0 {
		// Core's commits source accepts commit revisions, not an empty tree object.
		a.performed("git.patch.exportCommit", surfaceContextMenu)
		a.operationRejected("git_patch_export", "root_commit_unsupported")
		a.notifyInfo(i18n.Shared(a.language(), "desktop.gitPatch.rootCommit"))
		return
	}
	a.exportGitPatch(p, core.GitPatchExportRequest{Root: root, Source: core.GitPatchCommits,
		BaseRevision: commit.ParentHashes[0], TargetRevision: commit.Hash}, surfaceContextMenu)
}

func (a *App) saveGitPatch(p *project, patch string) {
	lang := a.language()
	options := app.SaveFileOptions{Title: i18n.Shared(lang, "desktop.gitPatch.exportTitle"),
		SuggestedName:    i18n.Shared(lang, "desktop.gitPatch.fileName"),
		DefaultExtension: "patch",
		Filters:          []app.FileFilter{{Name: i18n.Shared(lang, "desktop.gitPatch.fileFilter"), Pattern: "*.patch"}}}
	a.background(p, 0, func(ctx context.Context) func(*App) {
		path, err := app.SaveFile(options)
		if err == nil {
			err = ctx.Err()
		}
		if err == nil && path != "" {
			err = writeGitPatch(path, patch)
		}
		a.logGitPatchFailure(ctx, "git_patch_save", err)
		return func(a *App) {
			p.patch.exporting = false
			if gitPatchCancelled(err) || err == nil && path == "" {
				return
			}
			if err != nil {
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.gitPatch.exportFailed", map[string]string{"reason": a.gitPatchReason(err)}))
				return
			}
			a.notifySuccess(i18n.Shared(a.language(), "desktop.gitPatch.exported"))
		}
	})
}

// The output belongs to the user-selected file, never to the installed application.
// documentio performs an atomic guarded replacement and rejects links or a changed baseline.
func writeGitPatch(path, patch string) error {
	data := documentio.Bytes(patch)
	expected, err := documentio.ReadFileLimit(path, core.MaxPatchBytes)
	// log-exempt: 预期的缺失：新导出文件还不存在，使用排他创建。
	if errors.Is(err, os.ErrNotExist) {
		return documentio.WriteMissingText(path, data, core.MaxPatchBytes)
	}
	if err != nil {
		return err
	}
	return documentio.WriteGuardedText(path, data, documentio.Bytes(expected), nil, core.MaxPatchBytes)
}

func (a *App) chooseGitPatch(p *project, root string, surface actionSurface) {
	if !a.gitPatchAvailable(p) {
		return
	}
	a.performed("git.patch.open", surface)
	a.closeGitPatch(p)
	p.patch.picking = true
	gen := p.patch.generation
	options := app.OpenFileOptions{Title: i18n.Shared(a.language(), "desktop.gitPatch.applyTitle"),
		Filters: []app.FileFilter{{Name: i18n.Shared(a.language(), "desktop.gitPatch.fileFilter"), Pattern: "*.patch;*.diff"}}}
	a.background(p, 0, func(ctx context.Context) func(*App) {
		paths, err := app.OpenFiles(options)
		if err == nil {
			err = ctx.Err()
		}
		var patch, name string
		if err == nil && len(paths) > 0 {
			var data []byte
			data, err = documentio.ReadFileLimit(paths[0], core.MaxPatchBytes)
			if err == nil && !utf8.Valid(data) {
				err = errGitPatchEncoding
			}
			if err == nil {
				patch, name = string(data), filepath.Base(paths[0])
			}
		}
		a.logGitPatchFailure(ctx, "git_patch_read", err)
		return func(a *App) {
			if p.patch.generation != gen {
				return
			}
			p.patch.picking = false
			if gitPatchCancelled(err) || err == nil && len(paths) == 0 {
				return
			}
			if err != nil {
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.gitPatch.openFailed", map[string]string{"reason": a.gitPatchReason(err)}))
				return
			}
			a.openGitPatch(p, root, name, patch)
		}
	})
}

func (a *App) openGitPatch(p *project, root, name, patch string) {
	a.closeGitPatch(p)
	gen := p.patch.generation
	p.patch = gitPatchState{open: true, generation: gen, root: root, name: name, patch: patch}
	a.checkGitPatch(p)
}

func (a *App) closeGitPatch(p *project) {
	s := &p.patch
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.open, s.checking = false, false
	s.generation++
	s.patch = ""
	s.preview = core.GitPatchPreviewResponse{}
}

func (s *gitPatchState) previewRequest() core.GitPatchPreviewRequest {
	target := core.GitPatchWorktree
	if s.stage {
		target = core.GitPatchIndexAndWorktree
	}
	return core.GitPatchPreviewRequest{Root: s.root, Patch: s.patch, Target: target, Reverse: s.reverse}
}

func (a *App) checkGitPatch(p *project) {
	s := &p.patch
	kernel, ok := a.kernel.(gitPatchKernel)
	if !ok || !s.open || s.applying {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	s.generation++
	gen, request := s.generation, s.previewRequest()
	s.checking, s.err = true, ""
	// Rechecking or changing an option immediately revokes the old Apply token.
	s.preview = core.GitPatchPreviewResponse{}
	s.cancel = a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		preview, err := kernel.GitPatchPreview(ctx, request)
		a.logGitPatchFailure(ctx, "git_patch_preview", err)
		return func(a *App) {
			s := &p.patch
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
			s.preview = preview
			if !preview.Applicable {
				a.operationRejected("git_patch_preview", "not_applicable")
			}
		}
	})
}

func (a *App) applyGitPatch(p *project) {
	s := &p.patch
	kernel, ok := a.kernel.(gitPatchKernel)
	if !ok || !s.open || !a.gitPatchAvailable(p) || s.checking || !s.preview.Applicable || s.preview.ExpectedState == nil || *s.preview.ExpectedState == "" {
		return
	}
	if p.unsavedInRepository(s.root) {
		s.err = i18n.Shared(a.language(), "desktop.gitPatch.unsaved")
		s.preview.ExpectedState = nil
		a.operationRejected("git_patch_apply", "unsaved_documents")
		return
	}
	previewRequest := s.previewRequest()
	request := core.GitPatchApplyRequest{Root: previewRequest.Root, Patch: previewRequest.Patch,
		Target: previewRequest.Target, Reverse: previewRequest.Reverse, ExpectedState: *s.preview.ExpectedState}
	s.applying, s.err = true, ""
	s.preview.ExpectedState = nil
	a.performed("git.patch.apply", surfaceButton)
	a.backgroundHostWrite(p, gitTimeout, func(ctx context.Context) func(*App) {
		_, err := kernel.GitPatchApply(ctx, request)
		a.logGitPatchFailure(ctx, "git_patch_apply", err)
		return func(a *App) {
			s := &p.patch
			s.applying = false
			// A failed or cancelled native write can still have changed disk bytes.
			a.afterHistoryWrite(p, request.Root)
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
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.gitPatch.applyFailed", map[string]string{"reason": s.err}))
				return
			}
			a.closeGitPatch(p)
			a.notifySuccess(i18n.Shared(a.language(), "desktop.gitPatch.applied"))
		}
	})
}

var errGitPatchEncoding = errors.New("patch file is not UTF-8")

func gitPatchCancelled(err error) bool {
	// log-exempt: 用户取消：取消文件选择或预览不作为操作失败。
	return errors.Is(err, app.ErrCanceled) || errors.Is(err, context.Canceled)
}

func (a *App) gitPatchReason(err error) string {
	if errors.Is(err, errGitPatchEncoding) {
		return i18n.Shared(a.language(), "desktop.gitPatch.invalidEncoding")
	}
	if errors.Is(err, documentio.ErrTooLarge) {
		return i18n.Shared(a.language(), "desktop.gitPatch.tooLarge")
	}
	return reviewReason(documentLogError(err))
}

// Record failures before a project or preview can discard the UI result. Each I/O boundary
// calls this once; displaying that same failure does not emit a second terminal event.
func (a *App) logGitPatchFailure(ctx context.Context, operation string, err error) {
	if err != nil && !gitPatchCancelled(err) {
		a.operationFailedIn(ctx, operation, documentLogError(err))
	}
}
