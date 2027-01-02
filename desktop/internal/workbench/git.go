package workbench

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// gitTimeout bounds one Git status read of the open project.
const gitTimeout = 30 * time.Second

type gitPathAliases struct {
	projectRoot      string
	canonicalProject string
	repoRoot         string
	canonicalRepo    string
}

// resolveSymlinkAlias resolves symlinks in path on a background goroutine, ignoring missing
// directories while returning real filesystem errors.
func resolveSymlinkAlias(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved, nil
	}
	// log-exempt: 预期的缺失：目录在磁盘上不存在时无法解析符号链接别名，回退到词法路径比较。
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return "", err
}

// resolveGitPathAliases resolves the canonical paths of projectRoot and repositoryRoot off the
// UI thread so paint frames and path mappings never call EvalSymlinks.
func resolveGitPathAliases(projectRoot, repositoryRoot string) (gitPathAliases, error) {
	aliases := gitPathAliases{
		projectRoot: projectRoot,
		repoRoot:    repositoryRoot,
	}
	canonicalProject, err := resolveSymlinkAlias(projectRoot)
	if err != nil {
		return aliases, err
	}
	aliases.canonicalProject = canonicalProject
	switch {
	case repositoryRoot == "":
	case repositoryRoot == ".":
		aliases.canonicalRepo = canonicalProject
	case filepath.IsAbs(repositoryRoot):
		canonicalRepo, err := resolveSymlinkAlias(repositoryRoot)
		if err != nil {
			return aliases, err
		}
		aliases.canonicalRepo = canonicalRepo
	}
	return aliases, nil
}

func (a *App) newGitState(ctx context.Context, projectRoot string, remote bool, status core.GitStatus, err error) gitState {
	g := gitState{loaded: true, status: status, err: err}
	if !remote && err == nil {
		aliases, aliasErr := resolveGitPathAliases(projectRoot, status.RepositoryRoot)
		if aliasErr != nil {
			// log-exempt: 用户取消：取消或替换 Git 状态读取后不再记录路径别名解析失败。
			if !errors.Is(ctx.Err(), context.Canceled) {
				a.backgroundFailedIn(ctx, "git_path_aliases", documentLogError(aliasErr))
			}
		}
		g.aliases = aliases
	}
	return g
}

// gitState is what the window knows about the open project's Git repository. The shell
// only shows the branch in the title bar and the number of changes in the status bar, so
// it keeps nothing but the kernel's status answer.
type gitState struct {
	revision uint64
	// loaded is set once the kernel answered, whether it succeeded or failed.
	loaded bool
	// safeMode is set, with loaded, when the status was not read because the project is in safe
	// mode: Core runs no Git there (#2208), and the Git views offer to trust the project.
	safeMode bool
	// remoteAbove is set, with loaded, when a remote workspace's folder lies inside a repository
	// that starts above it on the host, which a remote workspace does not show yet
	// (remoteRepositoryAbove).
	remoteAbove bool
	status      core.GitStatus
	err         error
	aliases     gitPathAliases
	// tree is the same answer indexed for the project tree, which colors the rows of the
	// changed paths. It is rebuilt whenever the status is replaced.
	tree treeStatus
}

// loadGit asks the kernel for the Git status of p and keeps the answer in p.git. The
// answer is dropped when the project closes or a newer status read starts. The status
// is read again on every repository change, too often for the console, so its queries belong
// to no category.
//
// While a read of p runs, loadGit starts none: that read's answer is published, and one read
// follows it for whatever changed since it started (gitReadFinished). Changes that keep coming
// faster than a read takes would otherwise start a read before each answer arrives, so every
// answer would be dropped and the Changes would not move until the changes stopped (#2864).
// Safe mode still applies at once, and stops the read that runs (readGit).
// Note: 单飞读取的原因见 .agents/notes/implemented/bug-fix/2026-12-10-git-status-single-flight-and-fewer-processes.md
func (a *App) loadGit(p *project) {
	if p.gitRead.generation != 0 && !p.safeMode() {
		p.gitRead.pending = true
		return
	}
	a.readGit(p, false, core.AutomaticRefresh, nil)
}

// gitReadFlight is the status read of a project that runs.
type gitReadFlight struct {
	// generation is the running read's (gitStatusRead.generation); zero while none runs.
	generation uint64
	// cancel stops the running read, whose answer a newer read replaces.
	cancel context.CancelFunc
	// pending asks for one read once the running one is answered (loadGit).
	pending bool
}

// gitReadFinished ends the running read of p once its answer is applied, and starts the read
// asked for meanwhile. A read of working-tree changes is paced from here, when the last read
// ended, so it does not wait on a read that runs (scheduleGitObservation).
func (a *App) gitReadFinished(p *project, generation uint64) {
	if p.gitRead.generation != generation {
		// A newer read stopped this one and runs in its place.
		return
	}
	pending := p.gitRead.pending
	p.gitRead = gitReadFlight{}
	if p.ctx != nil && p.ctx.Err() != nil {
		// A queued refresh cannot outlive its project.
		return
	}
	p.observe.readAt = gitObserveNow()
	if pending {
		a.loadGit(p)
	}
	a.scheduleGitObservation(p)
}

// reloadGit is loadGit after a Git operation the user ran, or the Changes refresh the user
// asked for: the console records its queries when it records reloads (GitQueryReload).
func (a *App) reloadGit(p *project) {
	a.reloadGitWithStatus(p, nil)
}

// gitStatusCompletion receives an accepted post-write snapshot on the window thread.
// A nil status leaves the operation without proof of a clean path.
type gitStatusCompletion func(readRoot string, status *core.GitStatus)

// gitStatusRead records the source and completion of a project or worktree status
// request. Only the publisher can give it a snapshot.
type gitStatusRead struct {
	root, session string
	trusted       bool
	trustRevision uint64
	generation    uint64
	completed     bool
	status        *core.GitStatus
	waiters       []func()
}

func (p *project) newGitStatusRead(root string) gitStatusRead {
	session, trusted := p.gitSession()
	return gitStatusRead{root: root, session: session, trusted: trusted, trustRevision: p.trust.revision}
}

func (p *project) currentGitStatusRead() *gitStatusRead {
	read := p.gitStatusRead
	if read != nil && read.generation == p.gitStatusGeneration.Load() {
		return read
	}
	return nil
}

func (read *gitStatusRead) sameSource(p *project, other *gitStatusRead) bool {
	session, trusted := p.gitSession()
	return other != nil && read.root == other.root &&
		trusted && read.trusted && other.trusted && session == read.session && session == other.session &&
		p.trust.revision == read.trustRevision && p.trust.revision == other.trustRevision
}

// finishGitStatusRead completes a rollback from the currently accepted read of its
// source. If that read is still running, wait for it once, within its Git timeout.
// A further replacement may supply an accepted result, but cannot extend the wait.
func (a *App) finishGitStatusRead(p *project, read *gitStatusRead, status *core.GitStatus, current func() *gitStatusRead, done gitStatusCompletion) {
	read.completed, read.status = true, status
	waiters := read.waiters
	read.waiters = nil
	for _, resume := range waiters {
		resume()
	}
	if done == nil {
		return
	}
	op := a.op
	notify := func(result *gitStatusRead) {
		var observed *core.GitStatus
		if result != nil && result.completed && read.sameSource(p, result) {
			observed = result.status
		}
		a.within(op, func(*App) { done(read.root, observed) })
	}
	// The current request is this read or one that started later on the same
	// project or Worktrees Changes entry. Its old cached Changes are not a result.
	next := current()
	if next != nil && !next.completed && read.sameSource(p, next) {
		next.waiters = append(next.waiters, func() { notify(current()) })
		return
	}
	notify(next)
}

// gitIgnoredStatusKernel extends the kernel with Git status that also reports ignored paths.
// Kernels that do not implement it keep the ordinary status; the tree then colors ignored
// directories from indexing and leaves individual ignored files uncolored.
type gitIgnoredStatusKernel interface {
	GitStatusWithIgnored(ctx context.Context, root string) (core.GitStatus, error)
}

func (a *App) reloadGitWithStatus(p *project, done gitStatusCompletion) {
	a.readGit(p, true, func(ctx context.Context) context.Context {
		return core.WithQueryCategory(core.AutomaticRefresh(ctx), core.GitQueryReload)
	}, done)
}

// readGit reads the status of p under the context policy gives its request. userAsked marks a
// read the user asked for, a refresh or the reload after a Git operation: its failure is the
// user's operation failing. A read the window starts on its own (loadGit), such as the first one
// after the project opens, fails as background work.
func (a *App) readGit(p *project, userAsked bool, policy func(context.Context) context.Context, done gitStatusCompletion) {
	read := p.newGitStatusRead(p.root)
	read.generation = p.gitStatusGeneration.Add(1)
	p.gitStatusRead = &read
	// This read replaces the one that runs, whose answer would be dropped: stop its Git, and
	// let this read cover what was asked for meanwhile.
	if p.gitRead.cancel != nil {
		p.gitRead.cancel()
	}
	p.gitRead = gitReadFlight{}
	if p.safeMode() {
		// The repository's configuration can name a program Git runs while it reads the status
		// (core.fsmonitor), so safe mode reads none until the project is trusted
		// (applyProjectTrust).
		a.setGit(p, gitState{loaded: true, safeMode: true}, read.generation)
		a.finishGitStatusRead(p, &read, nil, p.currentGitStatusRead, done)
		return
	}
	kernel, root := a.kernel, p.root
	remote := p.remote != nil
	p.gitRead.generation = read.generation
	p.gitRead.cancel = a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		var status core.GitStatus
		var err error
		if ignored, ok := kernel.(gitIgnoredStatusKernel); ok {
			status, err = ignored.GitStatusWithIgnored(policy(ctx), root)
		} else {
			status, err = kernel.GitStatus(policy(ctx), root)
		}
		g := a.newGitState(ctx, root, remote, status, err)
		return func(a *App) {
			// Deferred first, so it runs last: the read that follows starts after this answer is
			// published, and cannot drop it.
			defer a.gitReadFinished(p, read.generation)
			// log-exempt: 用户取消：项目关闭时保留上次状态，通知等待者本次读取没有结果。
			if p.ctx != nil && p.ctx.Err() != nil && errors.Is(err, context.Canceled) {
				a.finishGitStatusRead(p, &read, nil, p.currentGitStatusRead, done)
				return
			}
			wasRepo := p.git.isRepository()
			switch {
			case core.IsGitUntrustedWorkspace(err):
				// The trust was withdrawn while the read was on its way: Core ran no Git, and the
				// views show safe mode rather than a failure.
				g = gitState{loaded: true, safeMode: true}
			case err == nil && remoteRepositoryAbove(p, status):
				g = gitState{loaded: true, remoteAbove: true}
			}
			// A failed read from before HEAD changed should still be reported,
			// but keep the working snapshot until the queued refresh answers.
			head := p.observe.head
			keepSnapshot := g.err != nil && head != nil && read.generation == head.statusGeneration &&
				read.generation == p.gitStatusGeneration.Load()
			accepted := !keepSnapshot && a.setGit(p, g, read.generation)
			var observed *core.GitStatus
			if accepted && g.isRepository() {
				observed = &status
			}
			defer a.finishGitStatusRead(p, &read, observed, p.currentGitStatusRead, done)
			if !accepted && !keepSnapshot {
				return
			}
			if g.safeMode {
				a.backgroundFailed("git_status_safe_mode", err)
				return
			}
			if g.remoteAbove {
				if p.awaitsRemoteLogRoots() {
					a.loadNestedRepos(p)
				}
				// log-exempt: 预期的缺失：远程工作区的文件夹在更上层的仓库里，Git 视图说明原因，不是失败。
				return
			}
			if err != nil {
				if userAsked {
					a.operationFailed("git_status", err)
				} else {
					a.backgroundFailed("git_status", err)
				}
				a.notifyError(a.text.Git.Failed(err.Error()))
				return
			}
			a.gitStatusPublished(p)
			if !wasRepo && p.git.isRepository() {
				a.refreshInlineBlames(p)
				a.refreshBlameAnnotates(p)
			}
			// Load or clear the log once GitStatus determines whether p.root is a repository.
			if p.git.isRepository() != wasRepo && p.log.started && !p.walksSeveral() && p.logRepo() == nil {
				a.loadLog(p)
			}
		}
	})
}

// gitStatusPublished reads again what a new status of p can change. Whoever publishes the status
// runs it: a read the status of a branch write or a sync superseded is dropped with these reads.
// Blame annotations follow HEAD/history moves (finishGitObservation) and file saves rather than
// every working-tree/index status refresh, avoiding redundant GitBlame subprocess storms.
func (a *App) gitStatusPublished(p *project) {
	for _, d := range p.docs.list {
		a.scheduleGitDocumentConflicts(p, d, false)
	}
	a.refreshGitGutters(p)
	session := logRemoteSession(core.SnapshotRemoteWorkspace(p.ctx))
	switch {
	case !p.nested.hasDiscovery(session):
		if !p.nested.discovering || p.nested.discoveringSession != session {
			a.loadNestedRepos(p)
		}
	case len(p.nested.repos) > 0:
		if p.nested.discovering && p.nested.discoveringSession == session {
			p.nested.statusRefreshPending = true
		} else {
			a.refreshNestedRepoStatuses(p)
		}
	}
	a.loadRebaseSession(p)
	a.loadGitOperation(p)
	if p.vcs.detected && p.vcs.hasNonGitScope() {
		a.refreshGitTreeOwnership(p)
	}
}

// isRepository reports that the kernel answered and found a repository around the project.
func (g gitState) isRepository() bool {
	return g.loaded && g.err == nil && g.status.RepositoryRoot != ""
}

// branch is the checked-out branch, empty outside a repository or before the answer.
func (g gitState) branch() string {
	if !g.isRepository() {
		return ""
	}
	return g.status.Branch
}

// changeCount is the number of changed paths; ok is false while there is no repository
// status to count.
func (g gitState) changeCount() (count int, ok bool) {
	if !g.isRepository() {
		return 0, false
	}
	return len(g.status.Changes), true
}
