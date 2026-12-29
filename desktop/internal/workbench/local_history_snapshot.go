package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// Before an operation that may overwrite or remove many files at once — deleting from the
// project tree, a Git update, checkout, hard reset or rollback — local history snapshots the
// files it may change, as one batch Core groups under one operation id (history.snapshotBatch,
// #2631). Core works out which files a Git operation changes; the host only names the
// operation, so the batch shows as one event in a folder's local history.

// localHistorySnapshotTimeout bounds the disk work of one batch once earlier writes finish.
const localHistorySnapshotTimeout = 20 * time.Second

// historySnapshot snapshots, before an operation, the project-relative paths (folders give
// their files) and the files vcs says the operation changes. It runs on the operation's
// background job, never on the window thread, and only logs a failure: a snapshot that cannot
// be taken never stops the operation. Its zero value does nothing.
type historySnapshot func(ctx context.Context, reason string, paths []string, vcs *core.HistorySnapshotVcs)

// take runs s when it is set.
func (s historySnapshot) take(ctx context.Context, reason string, paths []string, vcs *core.HistorySnapshotVcs) {
	if s != nil {
		s(ctx, reason, paths, vcs)
	}
}

// prepareHistorySnapshot reads, on the window thread, what a batch of the project's local
// history needs — where it lives and the user's settings as they are now — and returns the
// snapshot an operation's background job takes. It is nil for a project that keeps no local
// history: a single file, a remote workspace (see localHistoryJob) or a client without Core's
// local history. Every operation that takes one is the user's, so the batch names the user.
func (a *App) prepareHistorySnapshot(p *project) historySnapshot {
	kernel, ok := a.kernel.(localHistoryKernel)
	if !ok || p == nil || p.standalone || p.remote != nil {
		return nil
	}
	root, policy := p.root, a.settings.LocalHistory.Policy()
	storage, ok := a.localHistoryDirectory(root)
	if !ok {
		return nil
	}
	return func(ctx context.Context, reason string, paths []string, vcs *core.HistorySnapshotVcs) {
		a.takeCheckoutHistoryBatch(ctx, kernel, root, storage, reason, paths, vcs, policy)
	}
}

// checkoutHistorySnapshot snapshots files before a branch update that may target either the
// opened project/nested repo or an external linked worktree checkout.
type checkoutHistorySnapshot func(ctx context.Context, checkoutRoot, reason string, vcs *core.HistorySnapshotVcs)

// take runs s when it is set.
func (s checkoutHistorySnapshot) take(ctx context.Context, checkoutRoot, reason string, vcs *core.HistorySnapshotVcs) {
	if s != nil {
		s(ctx, checkoutRoot, reason, vcs)
	}
}

// prepareCheckoutHistorySnapshot prepares a pre-update snapshot callback that routes linked
// worktree checkouts to their own workspace root and local history store while keeping
// project and nested-repository updates under p.root.
func (a *App) prepareCheckoutHistorySnapshot(p *project, repoRoot string) checkoutHistorySnapshot {
	kernel, ok := a.kernel.(localHistoryKernel)
	if !ok || p == nil || p.standalone || p.remote != nil || a.store == nil {
		return nil
	}
	projectRoot, storeDir, policy := p.root, a.store.Dir(), a.settings.LocalHistory.Policy()
	return func(ctx context.Context, checkoutRoot, reason string, vcs *core.HistorySnapshotVcs) {
		workspaceRoot := projectRoot
		if checkoutRoot != "" && !sameCanonicalPath(projectRoot, checkoutRoot) {
			inProjectRepo := repoRoot != "" && sameCanonicalPath(repoRoot, checkoutRoot)
			if inProjectRepo {
				_, repoInsideProject := workspaceRelativeFile(projectRoot, repoRoot)
				_, projectInsideRepo := workspaceRelativeFile(repoRoot, projectRoot)
				if !repoInsideProject && !projectInsideRepo {
					inProjectRepo = false
				}
			}
			if !inProjectRepo {
				workspaceRoot = checkoutRoot
			}
		}
		storage := localHistoryDirectoryAt(storeDir, workspaceRoot)
		a.takeCheckoutHistoryBatch(ctx, kernel, workspaceRoot, storage, reason, nil, vcs, policy)
	}
}

func (a *App) takeCheckoutHistoryBatch(ctx context.Context, kernel localHistoryKernel, workspaceRoot, storage, reason string, paths []string, vcs *core.HistorySnapshotVcs, policy core.HistoryPolicy) {
	if len(paths) == 0 && vcs == nil {
		return
	}
	run := reserveLocalHistoryWrite(storage)
	err := run(ctx, func() error {
		snapshotCtx, cancel := context.WithTimeout(ctx, localHistorySnapshotTimeout)
		defer cancel()
		_, err := kernel.SnapshotHistoryBatch(snapshotCtx, workspaceRoot, storage, reason, paths, vcs, historyByUser, policy)
		return err
	})
	// log-exempt: 用户取消：项目关闭或删除操作已取消，不记为后台失败。
	if err != nil && !errors.Is(err, context.Canceled) {
		a.backgroundFailedIn(ctx, "local_history_snapshot", err)
	}
}

func sameCanonicalPath(a, b string) bool {
	if sameProjectRoot(a, b) {
		return true
	}
	realA, errA := filepath.EvalSymlinks(a)
	realB, errB := filepath.EvalSymlinks(b)
	// log-exempt: 预期的缺失：未创建或已移除的目录无法解析符号链接，回退为不匹配并由目标根目录承载快照。
	if errA != nil || errB != nil {
		return false
	}
	return sameProjectRoot(realA, realB)
}

// historyPaths is paths, absolute, as project-relative paths, leaving out those outside the
// project at root.
func historyPaths(root string, paths []string) []string {
	relative := make([]string, 0, len(paths))
	for _, path := range paths {
		if rel, inside := projectRelative(root, path); inside && rel != "" {
			relative = append(relative, rel)
		}
	}
	return relative
}

// changedHistoryPaths is the files of changes, relative to the repository at repository, as
// project-relative paths: what a rollback of changes puts back.
func changedHistoryPaths(root, repository string, changes []core.GitChange) []string {
	paths := make([]string, 0, len(changes))
	for _, change := range changes {
		paths = append(paths, filepath.Join(repository, filepath.FromSlash(change.Path)))
	}
	return historyPaths(root, paths)
}

// pullSnapshot is what an update of the repository at repository from upstream changes: the
// files upstream changed since it and the checked out branch parted, and the uncommitted
// changes. Callers fetch the remote first so upstream reflects the latest remote commits.
func pullSnapshot(repository, upstream string) *core.HistorySnapshotVcs {
	return &core.HistorySnapshotVcs{RepositoryRoot: repository, Target: upstream, MergeBase: true, WorkingChanges: true}
}

// pullFetchOptions returns fetch options scoped to remote when non-empty, or nil for all
// remotes so a pull refreshes remote-tracking refs before taking its pre-update snapshot.
func pullFetchOptions(remote string) *core.GitFetchOptions {
	if remote == "" {
		return nil
	}
	options := core.DefaultGitFetchOptions()
	options.Remote = &remote
	return &options
}

// remoteNameForReference matches a remote-tracking reference ("refs/remotes/<remote>/<branch>")
// against the configured remotes of root, preferring the longest matching remote name so names
// containing "/" stay unambiguous. It returns "" when none matches or remotes cannot be read.
func remoteNameForReference(ctx context.Context, pk pullKernel, root string, ref core.GitReference) string {
	const prefix = "refs/remotes/"
	if !strings.HasPrefix(ref.FullName, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(ref.FullName, prefix)
	remotes, err := pk.GitRemotes(ctx, root)
	if err != nil {
		// log-exempt: 回退为抓取全部远端：此处仅用于缩小 pull 前的 fetch 范围，不丢失快照或拉取语义。
		return ""
	}
	best := ""
	for _, r := range remotes {
		if r.Name != "" && strings.HasPrefix(rest, r.Name+"/") && len(r.Name) > len(best) {
			best = r.Name
		}
	}
	return best
}

// checkoutSnapshot is what a checkout of target in mode changes in the repository at
// repository: the files that differ between the checked out commit and target, and, when
// the checkout discards local changes or stashes and restores them, the uncommitted changes.
func checkoutSnapshot(repository, target string, mode core.CheckoutMode) *core.HistorySnapshotVcs {
	return &core.HistorySnapshotVcs{RepositoryRoot: repository, Target: target, WorkingChanges: mode != core.CheckoutPlain}
}

// createBranchSnapshot is what creating a branch from start in the repository at repository
// changes: nothing when the new branch is not checked out, and otherwise what a plain checkout
// of start changes, because Git checks the new branch out at start. A start without a full
// name is the commit already checked out, which changes nothing.
func createBranchSnapshot(repository string, start core.GitReference, checkout bool) *core.HistorySnapshotVcs {
	if !checkout || start.FullName == "" {
		return nil
	}
	return checkoutSnapshot(repository, start.FullName, core.CheckoutPlain)
}
