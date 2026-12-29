package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/documentio"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// This file keeps the state and the actions of the Git review features that the Commit tool
// window and the Git menu open: the Push dialog, the stash and repository tools, the blame
// annotations, the listing of a summarized untracked directory and the rollback confirmation.
// The Diff of a file is a tab of the editor area, kept in difftab.go. Core decides everything
// about Git (which destination a push goes to, what a rollback runs); this file sequences the
// calls and keeps what the dialogs show. gitreview_diff_view.go and gitreview_tools_view.go
// declare the dialogs.

const (
	// reviewTimeout bounds one read or write of a review dialog.
	reviewTimeout = gitTimeout
	// blameFileLimit is the most bytes of a file the blame dialog reads for its text.
	blameFileLimit = 4 << 20
	// reviewDialogWidth and reviewDialogHeight size the wide dialogs.
	reviewDialogWidth  = 860
	reviewDialogHeight = 560
	reviewRowHeight    = 20
)

// gitReviewKernel is what the review dialogs ask of the kernel. The real client answers all of
// it; a window whose kernel does not simply offers none of these features.
type gitReviewKernel interface {
	GitDiff(ctx context.Context, request core.GitDiffRequest) ([]core.GitDiffFile, error)
	PlanDiffBlocks(ctx context.Context, target core.DiffBlockTarget) (core.DiffBlockPlan, error)
	ApplyDiffBlock(ctx context.Context, plan core.DiffBlockPlan, target core.DiffBlockTarget, blockID string, action core.DiffBlockAction) error
	GitBlame(ctx context.Context, root, path string) ([]core.GitBlameLine, error)
	GitUntrackedDirectory(ctx context.Context, root, directory string) ([]core.GitChange, error)
	GitStage(ctx context.Context, root string, paths []string) error
	GitRollbackPlan(ctx context.Context, changes []core.GitChange, deleteAdded bool) ([]core.GitRollbackStep, error)
	GitRollbackPrepare(ctx context.Context, root string, changes []core.GitChange, deleteAdded bool) ([]core.GitRollbackStep, error)
	GitRunRollbackStep(ctx context.Context, root string, step core.GitRollbackStep) error
	GitStashes(ctx context.Context, root string) ([]core.GitStash, error)
	GitStashPush(ctx context.Context, root, message string, includeUntracked bool) error
	GitStashApply(ctx context.Context, root string, stash core.GitStash) error
	GitStashPop(ctx context.Context, root string, stash core.GitStash) error
	GitStashDrop(ctx context.Context, root string, stash core.GitStash) error
	GitStashDiff(ctx context.Context, root string, stash core.GitStash) ([]core.GitDiffFile, error)
	GitComparison(ctx context.Context, root string, base core.GitReference, target *core.GitReference, pathspecs ...string) ([]core.GitComparisonFile, error)
	GitExactComparison(ctx context.Context, root string, base core.GitReference, target *core.GitReference, paths ...string) ([]core.GitComparisonFile, error)
	GitPushPreviewOf(ctx context.Context, root string, branch core.GitReference, tags core.GitPushTags, target core.PushTargetChoice) (core.GitPushPreview, error)
	GitPush(ctx context.Context, root string, preview core.GitPushPreview, tags core.GitPushTags, target core.PushTargetChoice, force, noVerify bool) error
	DiscoverWorkspaceRepositories(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error)
	changedFileGrouper
}

// reviewKernel is the window's kernel as the review dialogs use it.
func (a *App) reviewKernel() (gitReviewKernel, bool) {
	k, ok := a.kernel.(gitReviewKernel)
	return k, ok
}

// gitReview is the state of a project's review dialogs. It is reset when the project closes.
type gitReview struct {
	push      pushState
	tools     toolsState
	blame     blameState
	untracked untrackedState
	rollback  rollbackState
	// workspacePush is the Push Commits dialog Commit and Push opens (gitpush_workspace.go).
	workspacePush workspacePushState
}

// reviewReason is the line of err to show: Git's own first line when Core gave one.
func reviewReason(err error) string {
	var e *core.Error
	if errors.As(err, &e) && e.Message != "" {
		return e.Message
	}
	return err.Error()
}

// reviewFailed words a failed review operation for the user and logs it.
func (a *App) reviewFailed(p *project, operation string, err error) {
	logErr := err
	if p != nil {
		logErr = p.logError(err)
	}
	a.notifyError(i18n.SharedFormat(a.language(), "desktop.gitReview.operationFailed", map[string]string{"reason": reviewReason(err)}))
	a.operationFailed(operation, logErr)
}

// --- Blame ---

// blameState is the open annotation dialog: the blame of every line, with the file's text.
type blameState struct {
	open        bool
	loading     bool
	isProvider  bool
	gen         int
	path        string
	err         string
	lines       []core.GitBlameLine
	displayRevs []string
	dateTexts   []string
	text        []string
	list        ui.ListState
}

// openBlame opens the annotations of a tracked file of the project, with the text read from
// the saved file: on this computer, or on the host of a remote workspace.
func (a *App) openBlame(p *project, relative string) {
	a.openBlameIn(p, p.git.repositoryRoot(p.root), relative)
}

func (a *App) openBlameIn(p *project, root, relative string) {
	kernel, ok := a.reviewKernel()
	if !ok {
		return
	}
	b := &p.review.blame
	*b = blameState{open: true, loading: true, gen: b.gen + 1, path: relative, list: b.list}
	gen := b.gen
	disk := filepath.Join(root, filepath.FromSlash(relative))
	readText := readBlameText
	if host := a.remoteDocuments(p); host != nil {
		readText = func(ctx context.Context, file string) ([]string, error) { return remoteBlameText(ctx, host, file) }
	}
	a.performed("git.blame.open", surfaceContextMenu)
	a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		lines, err := kernel.GitBlame(ctx, root, relative)
		var text []string
		if err == nil {
			text, err = readText(ctx, disk)
		}
		return func(a *App) {
			b := &p.review.blame
			if !b.open || b.gen != gen {
				return
			}
			b.loading = false
			if err != nil {
				reason, ok := a.remoteDocumentReason(err)
				if !ok {
					if errors.Is(err, documentio.ErrSymbolicLink) || errors.Is(err, documentio.ErrNotRegular) {
						reason = a.documentReason(err)
					} else {
						reason = reviewReason(err)
					}
				}
				b.err = i18n.SharedFormat(a.language(), "desktop.gitReview.blameFailed", map[string]string{"reason": reason})
				a.operationFailed("git_blame", p.logError(documentLogError(err)))
				return
			}
			b.lines, b.text = lines, text
		}
	})
}

// readBlameText reads the lines of the saved object the blame refers to, bounded in size.
// For a symbolic link, Git blames the link target text itself rather than the target file.
func readBlameText(_ context.Context, file string) ([]string, error) {
	data, err := documentio.ReadFilePrefix(file, blameFileLimit)
	if errors.Is(err, documentio.ErrSymbolicLink) {
		target, linkErr := os.Readlink(file)
		if linkErr != nil {
			return nil, linkErr
		}
		return blameTextBytes([]byte(filepath.ToSlash(target))), nil
	}
	if err != nil {
		return nil, err
	}
	return blameTextBytes(data), nil
}

// remoteBlameText is readBlameText on the host of a remote workspace. A file larger than the
// limit shows the annotations without its text, since the host sends a file whole or not at all.
func remoteBlameText(ctx context.Context, host *remoteDocuments, file string) ([]string, error) {
	data, err := host.readBlame(ctx, file, blameFileLimit)
	switch {
	case errors.Is(err, errTooLarge):
		// log-exempt: 预期的缺失：文件超过注解读取上限，注解照常显示，只是没有行内容。
		return nil, nil
	case err != nil:
		return nil, err
	}
	return blameTextBytes(data), nil
}

func blameTextBytes(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	if len(data) > blameFileLimit {
		data = data[:blameFileLimit]
	}
	return blameTextLines(data)
}

// blameTextLines splits the text of a blamed file into its lines.
func blameTextLines(data []byte) []string {
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// blameDate is the date a blame line was authored on, in the viewer's time zone.
func blameDate(line core.GitBlameLine) string {
	if line.AuthorTime <= 0 {
		return ""
	}
	return time.Unix(line.AuthorTime, 0).Format("2006-01-02")
}

// --- Untracked directories ---

// untrackedState is the open listing of a summarized untracked directory. trail holds the
// directories entered, the last being the one listed.
type untrackedState struct {
	open    bool
	loading bool
	staging bool
	gen     int
	trail   []string
	err     string
	changes []core.GitChange
	list    ui.ListState
}

func (u *untrackedState) busy() bool {
	return u.loading || u.staging
}

// openUntracked lists the one level of the summarized directory directory ("dir/").
func (a *App) openUntracked(p *project, directory string) {
	u := &p.review.untracked
	if u.staging {
		return
	}
	*u = untrackedState{open: true, gen: u.gen + 1, trail: []string{directory}, list: u.list}
	a.loadUntracked(p)
}

// closeUntracked closes the listing unless a file is currently being staged.
func (a *App) closeUntracked(p *project) {
	u := &p.review.untracked
	if u.staging {
		return
	}
	u.open, u.loading = false, false
	u.gen++
}

// loadUntracked reads the directory the dialog stands in.
func (a *App) loadUntracked(p *project) {
	kernel, ok := a.reviewKernel()
	u := &p.review.untracked
	if !ok || !u.open || u.staging || len(u.trail) == 0 {
		return
	}
	u.loading, u.gen = true, u.gen+1
	gen, directory, root := u.gen, u.trail[len(u.trail)-1], p.git.repositoryRoot(p.root)
	a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		changes, err := kernel.GitUntrackedDirectory(ctx, root, directory)
		return func(a *App) {
			u := &p.review.untracked
			if !u.open || u.gen != gen {
				return
			}
			u.loading = false
			if err != nil {
				u.err = reviewReason(err)
				a.operationFailed("git_untracked_directory", err)
				return
			}
			u.err, u.changes = "", changes
		}
	})
}

// enterUntracked descends into a subdirectory summary, and leaveUntracked goes back up.
func (a *App) enterUntracked(p *project, directory string) {
	u := &p.review.untracked
	if !u.open || u.busy() {
		return
	}
	u.trail = append(u.trail, directory)
	a.loadUntracked(p)
}

func (a *App) leaveUntracked(p *project) {
	u := &p.review.untracked
	if !u.open || u.busy() || len(u.trail) <= 1 {
		return
	}
	u.trail = u.trail[:len(u.trail)-1]
	a.loadUntracked(p)
}

// stageUntracked stages one path of the listing and reads the project's status again.
func (a *App) stageUntracked(p *project, change core.GitChange) {
	kernel, ok := a.reviewKernel()
	u := &p.review.untracked
	if !ok || !u.open || u.busy() {
		return
	}
	root := p.git.repositoryRoot(p.root)
	u.staging = true
	gen := u.gen
	a.performed("git.stage", surfaceButton)
	a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		err := kernel.GitStage(ctx, root, change.StagingPaths())
		return func(a *App) {
			u := &p.review.untracked
			u.staging = false
			a.reloadGit(p)
			if err != nil {
				a.reviewFailed(p, "git_stage", err)
				return
			}
			if u.open && u.gen == gen {
				a.loadUntracked(p)
			}
		}
	})
}

// --- Rollback ---

// rollbackState is the open rollback confirmation of one or more changes.
type rollbackState struct {
	open bool
	busy bool
	// root is the checkout the changes are in: the project's repository or another of its
	// worktrees.
	root               string
	changes            []core.GitChange
	deleteAdded        bool
	planned            bool
	plannedDeleteAdded bool
	plannedSteps       []core.GitRollbackStep
	// console says the rollback shows the Console tab of the Git tool window: it was asked
	// for outside the Git tool window, in the Commit tool window or a Diff tab.
	console bool
}

// planGitRollback runs Core's pure git.rollbackPlan check before opening or updating the
// confirmation dialog. On failure it logs and notifies once and leaves dialog state untouched.
func (a *App) planGitRollback(p *project, changes []core.GitChange, deleteAdded bool) ([]core.GitRollbackStep, bool) {
	kernel, ok := a.reviewKernel()
	if !ok {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	steps, err := kernel.GitRollbackPlan(ctx, changes, deleteAdded)
	if err != nil {
		logErr := err
		if p != nil {
			logErr = p.logError(err)
		}
		a.operationFailed("git_rollback_plan", logErr)
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.gitReview.operationFailed", map[string]string{"reason": reviewReason(err)}))
		return nil, false
	}
	return steps, true
}

// openRollback asks for confirmation before changes of the project's repository are rolled
// back, as the Commit tool window and the Diff tabs ask.
func (a *App) openRollback(p *project, changes []core.GitChange) {
	if p == nil || p.review.rollback.busy {
		return
	}
	if a.openRollbackIn(p, p.git.repositoryRoot(p.root), changes) {
		p.review.rollback.console = true
	}
}

// openRollbackIn asks for confirmation before changes of the checkout at root are rolled back.
// It returns true only when it opens or replaces the rollback confirmation dialog.
func (a *App) openRollbackIn(p *project, root string, changes []core.GitChange) bool {
	if _, ok := a.reviewKernel(); !ok || p == nil || len(changes) == 0 || p.review.rollback.busy {
		return false
	}
	normalized, ok := a.normalizeGitChanges(p, root, changes)
	if !ok || len(normalized) == 0 {
		return false
	}
	steps, ok := a.planGitRollback(p, normalized, false)
	if !ok {
		return false
	}
	p.review.rollback = rollbackState{
		open:               true,
		root:               root,
		changes:            normalized,
		planned:            true,
		plannedDeleteAdded: false,
		plannedSteps:       steps,
	}
	return true
}

// setRollbackDeleteAdded updates the rollback dialog's deleteAdded choice and refreshes its
// Core rollback plan. On planning failure it keeps the previous flag and plan unchanged.
func (a *App) setRollbackDeleteAdded(p *project, deleteAdded bool) {
	if p == nil {
		return
	}
	r := &p.review.rollback
	if !r.open || r.busy {
		return
	}
	if r.deleteAdded == deleteAdded && r.planned && r.plannedDeleteAdded == deleteAdded {
		return
	}
	steps, ok := a.planGitRollback(p, r.changes, deleteAdded)
	if !ok {
		return
	}
	r.deleteAdded = deleteAdded
	r.planned = true
	r.plannedDeleteAdded = deleteAdded
	r.plannedSteps = steps
}

// closeRollbackDialog dismisses the rollback confirmation when no rollback is running.
func (a *App) closeRollbackDialog(p *project) {
	if p == nil || p.review.rollback.busy {
		return
	}
	p.review.rollback = rollbackState{}
}

// runRollback closes the confirmation dialog, has Core plan the rollback of the confirmed
// changes, runs its steps in the background, and reports the result through notifications.
func (a *App) runRollback(p *project) {
	if p == nil {
		return
	}
	r := &p.review.rollback
	kernel, ok := a.reviewKernel()
	if !ok || !r.open || r.busy {
		return
	}
	if r.planned {
		if r.plannedDeleteAdded != r.deleteAdded {
			steps, ok := a.planGitRollback(p, r.changes, r.deleteAdded)
			if !ok {
				return
			}
			r.plannedDeleteAdded = r.deleteAdded
			r.plannedSteps = steps
		}
		if len(r.plannedSteps) == 0 {
			return
		}
	}
	r.busy = true
	r.open = false
	changes, deleteAdded, root := r.changes, r.deleteAdded, r.root
	session, trusted := p.gitSession()
	a.performed("git.rollback", surfaceButton)
	if r.console {
		a.showGitConsole(itemCommit)
	}
	snapshot, rolled := a.prepareHistorySnapshot(p), changedHistoryPaths(p.root, root, changes)
	a.backgroundHostWrite(p, reviewTimeout, func(ctx context.Context) func(*App) {
		snapshot.take(ctx, "beforeVcsRollback", rolled, nil)
		steps, err := kernel.GitRollbackPrepare(ctx, root, changes, deleteAdded)
		for i := 0; err == nil && i < len(steps); i++ {
			err = kernel.GitRunRollbackStep(ctx, root, steps[i])
		}
		return func(a *App) {
			p.review.rollback = rollbackState{}
			if err == nil && p.ownCheckoutRoot(root) {
				p.lists.discardSelection(changes)
			}
			current, ok := p.gitSession()
			if err == nil && trusted && ok && current == session {
				a.reloadRestoredDiffs(p, root, session, changes)
			} else {
				a.checkoutWritten(p, root)
				a.reloadDiffs(p, root)
			}
			if err != nil {
				a.reviewFailed(p, "git_rollback", err)
			} else {
				a.notifySuccess(i18n.Shared(a.language(), "desktop.gitReview.rollbackDone"))
			}
		}
	})
}
