package workbench

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// This file runs the workspace-wide Git sync actions of a project folder holding several
// repositories: fetching every repository, updating every repository's checked-out branch, and
// opening the multi-repository Push Commits dialog from the branch popup. Each action reuses the
// log tab's sync progress bar, cancellation, authentication context, and post-sync refresh.

// workspaceSyncFailure records one repository's failure during a workspace-wide fetch or update.
type workspaceSyncFailure struct {
	name string
	err  error
}

// runWorkspaceSync runs work across the repositories of a workspace in the background, sharing
// the sync progress bar, Cancel button, and authentication context with single-repository sync.
// After work finishes, every repository's status and the open log are read again.
func (a *App) runWorkspaceSync(p *project, operation, label string,
	work func(ctx context.Context, kernel Kernel) (func(*App), error)) {
	s := &p.log.sync
	if s.busy {
		return
	}
	op, cancel := context.WithCancel(p.ctx)
	relay := &syncProgressRelay{}
	s.busy, s.label, s.cancel = true, label, cancel
	s.relay, s.progress, s.hasProgress = relay, core.GitProgress{}, false
	a.autoFetchSyncStarted(p)
	kernel := a.kernel
	// Each repository call bounds itself by syncTimeout so a folder with many repositories is not
	// cut short while still obeying the user's Cancel button.
	a.backgroundHostWrite(p, 0, func(ctx context.Context) func(*App) {
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		defer context.AfterFunc(op, stop)()
		ctx = core.WithGitProgress(ctx, func(progress core.GitProgress) { a.postSyncProgress(p, relay, progress) })
		done, err := work(a.gitAuthentication(ctx), kernel)
		return func(a *App) {
			s := &p.log.sync
			s.busy, s.cancel, s.relay, s.hasProgress = false, nil, nil, false
			cancel()
			a.commonWritten(p)
			if hook := s.done; hook != nil {
				s.done = nil
				hook(a, err)
			}
			a.autoFetchSyncEnded(p, err)
			switch {
			case err == nil:
				if done != nil {
					done(a)
				}
			case errors.Is(err, context.Canceled):
				a.notifyInfo(a.text.Sync.Cancelled)
			case core.IsAuthenticationFailure(err):
				a.notifyError(a.text.Sync.AuthFailed(syncReason(err)))
				a.operationFailed(operation, err)
			default:
				a.operationFailed(operation, err)
			}
		}
	})
}

// openWorkspacePushAll opens the multi-repository Push Commits dialog for every repository in
// the workspace folder, pre-checking every repository that is ready to push.
func (a *App) openWorkspacePushAll(p *project, surface actionSurface) {
	repos := p.workspaceRepositories()
	if len(repos) == 0 {
		return
	}
	bindings := make([]core.WorkspaceCommitRepository, len(repos))
	names := make(map[string]string, len(repos))
	for i, repo := range repos {
		bindings[i] = core.WorkspaceCommitRepository{ID: repo.id, Root: repo.root}
		names[repo.id] = repo.name
	}
	a.openWorkspacePush(p, bindings, names, nil, surface)
}

// fetchAllWorkspace fetches every remote of every repository in the workspace folder.
// Cancellation or an authentication failure stops the run; other per-repository errors are
// collected so remaining repositories still fetch.
func (a *App) fetchAllWorkspace(p *project, surface actionSurface) {
	repos := p.workspaceRepositories()
	if len(repos) == 0 || p.log.sync.busy {
		return
	}
	a.performed("git.workspace.fetch", surface)
	a.runWorkspaceSync(p, "git_workspace_fetch", a.text.Sync.Fetching(),
		func(ctx context.Context, kernel Kernel) (func(*App), error) {
			var failed []workspaceSyncFailure
			for _, repo := range repos {
				repoCtx, cancel := context.WithTimeout(ctx, syncTimeout)
				err := kernel.GitFetch(repoCtx, repo.root, nil)
				cancel()
				if err != nil {
					if errors.Is(err, context.Canceled) || core.IsAuthenticationFailure(err) {
						return nil, err
					}
					failed = append(failed, workspaceSyncFailure{name: repo.name, err: err})
				}
			}
			return func(a *App) {
				lang := a.language()
				if len(failed) == 0 {
					a.notifySuccess(i18n.Shared(lang, "desktop.sync.workspaceFetched"))
					return
				}
				a.notifyError(i18n.SharedFormat(lang, "desktop.sync.workspaceFetchFailed", map[string]string{
					"repositories": formatWorkspaceSyncFailures(lang, failed),
				}))
				a.operationFailed("git_workspace_fetch", joinWorkspaceSyncErrors(failed))
			}, nil
		})
}

// updateWorkspaceProject fetches and updates the checked-out branch of every repository in the
// workspace folder. Repositories without an upstream or already up to date are skipped; diverged
// branches without a configured pull strategy and per-repository errors are collected without
// blocking the remaining repositories.
func (a *App) updateWorkspaceProject(p *project, surface actionSurface) {
	repos := p.workspaceRepositories()
	if len(repos) == 0 || p.log.sync.busy {
		return
	}
	a.performed("git.workspace.updateProject", surface)
	snapshot := a.prepareHistorySnapshot(p)
	label := i18n.Shared(a.language(), "desktop.sync.updatingProject")
	a.runWorkspaceSync(p, "git_workspace_update", label,
		func(ctx context.Context, kernel Kernel) (func(*App), error) {
			var updated []string
			var diverged []string
			var failed []workspaceSyncFailure
			for _, repo := range repos {
				repoCtx, cancel := context.WithTimeout(ctx, syncTimeout)
				outcome, err := updateWorkspaceRepository(repoCtx, kernel, snapshot, repo.root)
				cancel()
				if err != nil {
					if errors.Is(err, context.Canceled) || core.IsAuthenticationFailure(err) {
						return nil, err
					}
					failed = append(failed, workspaceSyncFailure{name: repo.name, err: err})
					continue
				}
				switch outcome {
				case workspaceRepoUpdated:
					updated = append(updated, repo.name)
				case workspaceRepoDiverged:
					diverged = append(diverged, repo.name)
				}
			}
			return func(a *App) {
				a.finishWorkspaceUpdate(updated, diverged, failed)
			}, nil
		})
}

type workspaceRepoUpdateOutcome int

const (
	workspaceRepoUnchanged workspaceRepoUpdateOutcome = iota
	workspaceRepoUpdated
	workspaceRepoDiverged
)

func updateWorkspaceRepository(ctx context.Context, kernel Kernel, snapshot historySnapshot, root string) (workspaceRepoUpdateOutcome, error) {
	if err := kernel.GitFetch(ctx, root, nil); err != nil {
		return workspaceRepoUnchanged, err
	}
	pre, err := kernel.GitPullPreflight(ctx, root)
	if err != nil {
		return workspaceRepoUnchanged, err
	}
	switch {
	case pre.Upstream == "", pre.IsUpToDate():
		return workspaceRepoUnchanged, nil
	case pre.Diverged && pre.ConfiguredStrategy == "":
		return workspaceRepoDiverged, nil
	}
	strategy := pre.ConfiguredStrategy
	if strategy == "" {
		strategy = core.GitPullFastForward
	}
	snapshot.take(ctx, "beforeVcsUpdate", nil, pullSnapshot(root, pre.Upstream))
	if err := kernel.GitPull(ctx, root, strategy); err != nil {
		return workspaceRepoUnchanged, err
	}
	return workspaceRepoUpdated, nil
}

func (a *App) finishWorkspaceUpdate(updated, diverged []string, failed []workspaceSyncFailure) {
	lang := a.language()
	sep := i18n.Shared(lang, "desktop.branch.repositorySeparator")
	switch {
	case len(failed) > 0 && len(diverged) > 0:
		a.notifyError(i18n.SharedFormat(lang, "desktop.sync.workspaceUpdateMixed", map[string]string{
			"failed":   formatWorkspaceSyncFailures(lang, failed),
			"diverged": strings.Join(diverged, sep),
		}))
		a.operationFailed("git_workspace_update", joinWorkspaceSyncErrors(failed))
	case len(failed) > 0:
		a.notifyError(i18n.SharedFormat(lang, "desktop.sync.workspaceUpdateFailed", map[string]string{
			"repositories": formatWorkspaceSyncFailures(lang, failed),
		}))
		a.operationFailed("git_workspace_update", joinWorkspaceSyncErrors(failed))
	case len(diverged) > 0:
		a.notify(i18n.SharedFormat(lang, "desktop.sync.workspaceUpdateDiverged", map[string]string{
			"repositories": strings.Join(diverged, sep),
		}))
		a.operationFailed("git_workspace_update", fmt.Errorf("diverged branches in %s", strings.Join(diverged, ", ")))
	case len(updated) > 0:
		a.notifySuccess(i18n.SharedFormat(lang, "desktop.sync.workspaceUpdated", map[string]string{
			"repositories": strings.Join(updated, sep),
		}))
	default:
		a.notifyInfo(i18n.Shared(lang, "desktop.sync.workspaceUpToDate"))
	}
}

func formatWorkspaceSyncFailures(lang i18n.Language, failed []workspaceSyncFailure) string {
	parts := make([]string, len(failed))
	for i, f := range failed {
		parts[i] = i18n.SharedFormat(lang, "desktop.sync.workspaceRepositoryFailure", map[string]string{
			"repository": f.name,
			"reason":     syncReason(f.err),
		})
	}
	return strings.Join(parts, i18n.Shared(lang, "desktop.branch.repositorySeparator"))
}

func joinWorkspaceSyncErrors(failed []workspaceSyncFailure) error {
	errs := make([]error, len(failed))
	for i, f := range failed {
		errs[i] = fmt.Errorf("%s: %w", f.name, f.err)
	}
	return errors.Join(errs...)
}
