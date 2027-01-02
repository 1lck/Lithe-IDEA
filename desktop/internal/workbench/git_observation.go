package workbench

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/gitmetadata"
	"github.com/vivaui/viva/app"
)

// This file watches the Git metadata of the open project: the repository's git directory,
// the common directory that linked worktrees share, and its refs tree (local branches and
// remote-tracking refs). Native watches only report paths; Core decides what a path means
// (a context change, an ignore rule, a metadata write, or an index-only write), and the
// window refreshes the status from that answer. Idle watches hold no timer, and closing the
// project releases them.
//
// An edit to a file of the working tree writes no Git metadata, so these watches never see it.
// The watch of the project folder and the editor's saves report such changes
// (observeWorktreeChange), whether the window is in front or not, and activating the window reads
// the status once more for a change a watch missed (resumeGitObservation).
// Note: 工作区变化的读取节奏见 .agents/notes/implemented/bug-fix/2026-12-08-git-status-follows-working-tree.md

const (
	// gitObserveDebounce coalesces the burst of writes one Git command makes.
	gitObserveDebounce = 150 * time.Millisecond
	// gitObserveMaxPaths is the most changed metadata paths kept for one classification. Beyond
	// it the change is handled as a full rescan. Workspace path classification and directory
	// checks read in pages and keep every path.
	gitObserveMaxPaths = 512
	// gitWorktreeQuiet is how long the working tree stays unchanged before its change is read: a
	// save, or the burst of files one tool writes, is read once and at once.
	gitWorktreeQuiet = 200 * time.Millisecond
	// gitWorktreeInterval is the least time between two reads of working-tree changes, and the
	// longest a change waits for a tree that never goes quiet. A build or a running program can
	// write without pause or every few hundred milliseconds, and each read runs Git over the whole
	// repository and the reads that follow a status (gitStatusPublished). Metadata changes are not
	// held by it.
	gitWorktreeInterval = 2 * time.Second
)

// worktreePace is how reads of working-tree changes are paced: quiet is gitWorktreeQuiet and
// interval is gitWorktreeInterval.
type worktreePace struct{ quiet, interval time.Duration }

var defaultWorktreePace = worktreePace{quiet: gitWorktreeQuiet, interval: gitWorktreeInterval}

// deadline is the latest a read of working-tree changes waiting since start begins: a tree that
// never goes quiet is read one interval after the wait began, and not sooner than earliest.
func (w worktreePace) deadline(start, earliest int64) int64 {
	return max(start+int64(w.interval), earliest)
}

// due is when a read of working-tree changes begins: once the tree has been quiet since its last
// change, no sooner than earliest and no later than deadline.
func (w worktreePace) due(last, earliest, deadline int64) int64 {
	return min(max(last+int64(w.quiet), earliest), deadline)
}

// gitObserveEpoch is the origin of the monotonic times the working-tree wait compares.
var gitObserveEpoch = time.Now()

// gitObserveNow is the monotonic time since gitObserveEpoch, in nanoseconds.
func gitObserveNow() int64 { return int64(time.Since(gitObserveEpoch)) }

// gitObserveKernel is what the metadata observation asks of the kernel.
type gitObserveKernel interface {
	GitWatchContextOf(ctx context.Context, root string) (core.GitWatchContext, bool, error)
	GitClassifyMetadataChanges(ctx context.Context, metadata core.GitMetadataContext, paths []string) ([]core.GitMetadataEvent, error)
	GitClassifyMetadataEffects(ctx context.Context, metadata core.GitMetadataEffectsContext, paths []string, platform string) ([]core.GitMetadataPathEffects, error)
}

// workspacePathPlatform is the path syntax Core classifies a workspace's watched paths with: a
// local workspace on a Windows host uses Windows rules, and every other workspace — a remote host,
// or a local host that is not Windows — uses POSIX rules.
func workspacePathPlatform(local bool) string {
	if local && runtime.GOOS == "windows" {
		return "windows"
	}
	return "posix"
}

// gitObservation is the Git metadata watch of the open project.
type gitObservation struct {
	// gen counts the starts; a resolution answered for an older start is dropped.
	gen      int
	metadata *core.GitMetadataContext
	watches  map[string]*documentWatch
	// head is the latest title preview. A single read serves it or its predecessor.
	head, readingHead *gitHeadPreview
	// paths holds changed paths in the observed workspace's syntax (POSIX on a remote
	// host). full asks for a rescan whatever the paths say.
	paths        []string
	full         bool
	nestedResync bool
	running      bool
	// revision counts the changes that can move history (commits, refs, HEAD or config), so
	// a consumer such as the inline blame refreshes on it and not on index writes.
	revision int
	// remote are a remote workspace's host watches of its metadata folders, in place of watches
	// (remote_git.go).
	remote map[string]*remoteGitWatch
	// worktree asks for a status read after a file of the working tree changed. It stays set
	// until a status read starts, which covers every change reported before it.
	worktree bool
	// worktreeAt is when the working tree last changed (gitObserveNow). Only the window thread
	// stores it; a read waiting for a quiet working tree loads it in the background.
	worktreeAt atomic.Int64
	// readAt is when the last status read of the project ended (gitObserveNow, gitReadFinished),
	// from which the next read of a working-tree change keeps gitWorktreeInterval: a read that
	// takes longer than the interval still leaves the interval free of reads.
	readAt int64
	// hurry is closed to end the wait of a running read for a quiet working tree when a metadata
	// change arrives: that read reads nothing and the next one takes both. nil while no read waits.
	hurry chan struct{}
	// refsTooLarge records that watching the shared refs directory exceeded the platform
	// tree-watch limit and fell back to refs/heads + refs/remotes.
	refsTooLarge bool
	// refsPending deduplicates background stat checks when a late-created refs directory appears.
	refsPending bool
	// infoStat is the FileInfo observed when the shared info directory watch was opened, so a
	// directory replacement can be distinguished from an in-place change.
	infoStat os.FileInfo
	// infoPending and infoRecheck deduplicate background stat checks when the shared info
	// directory is created, removed, or replaced.
	infoPending bool
	infoRecheck bool
	// openWatch overrides native directory/tree watch creation in deterministic package tests.
	openWatch func(dir string, tree bool, wake func()) (documentDirectoryWatch, error)
}

// gitWatchTarget is one local Git metadata directory to observe. When tree is true,
// subdirectories are observed recursively (for refs, covering nested local branches
// and refs/remotes/<remote>/...); otherwise only direct entries of dir are watched.
type gitWatchTarget struct {
	dir  string
	tree bool
}

func gitCommonDirectory(metadata *core.GitMetadataContext) string {
	if metadata == nil {
		return ""
	}
	if metadata.GitCommonDirectory != "" {
		return metadata.GitCommonDirectory
	}
	return metadata.GitDirectory
}

func isGitInfoDir(metadata *core.GitMetadataContext, target gitWatchTarget) bool {
	if target.tree {
		return false
	}
	common := gitCommonDirectory(metadata)
	return common != "" && target.dir == filepath.Join(common, "info")
}

// localGitWatchTargets returns the metadata directories to observe for a local repository.
// Watching the shared refs directory as a tree covers both local branches (refs/heads/...)
// and remote-tracking refs (refs/remotes/<remote>/...) without watching objects, logs, or
// other worktrees; watching the shared info directory covers direct edits to info/exclude even
// when a linked worktree's main checkout lies outside the open workspace.
func localGitWatchTargets(watch core.GitWatchContext) []gitWatchTarget {
	targets := []gitWatchTarget{{dir: watch.GitDirectory}}
	common := watch.GitCommonDirectory
	if common == "" {
		common = watch.GitDirectory
	}
	if common != watch.GitDirectory {
		targets = append(targets, gitWatchTarget{dir: common})
	}
	if common != "" {
		refs := filepath.Join(common, "refs")
		if info, err := os.Stat(refs); err == nil && info.IsDir() {
			targets = append(targets, gitWatchTarget{dir: refs, tree: true})
		}
		infoDir := filepath.Join(common, "info")
		if info, err := os.Stat(infoDir); err == nil && info.IsDir() {
			targets = append(targets, gitWatchTarget{dir: infoDir})
		}
	}
	return targets
}

func openGitDirectoryWatch(dir string, tree bool, wake func()) (documentDirectoryWatch, error) {
	var (
		watch *app.DirectoryWatch
		err   error
	)
	if tree {
		watch, err = app.WatchTree(dir, nil, wake)
	} else {
		watch, err = app.WatchDirectory(dir, wake)
	}
	if watch == nil {
		return nil, err
	}
	return watch, err
}

// startGitObservation resolves the metadata roots of the project in the background and
// installs their watches. The first answer rescans the status once. Finding the roots runs Git,
// so a project in safe mode is observed once it is trusted (applyProjectTrust). A remote
// workspace's Git runs on its host, which watches the metadata too, so it is observed while it
// has a session (remote_git.go).
func (a *App) startGitObservation(p *project) {
	a.startGitObservationWithFallback(p, false)
}

func (a *App) startGitObservationWithFallback(p *project, refreshWithoutWatch bool) {
	if p.safeMode() || p.observe.metadata != nil || p.observe.watches != nil || p.observe.remote != nil {
		return
	}
	remote := p.remote != nil
	if remote && (p.remote.closed || p.remote.session == "") {
		return
	}
	kernel, ok := a.kernel.(gitObserveKernel)
	if !ok {
		if refreshWithoutWatch {
			a.loadGit(p)
		}
		return
	}
	p.observe.gen++
	gen, root := p.observe.gen, p.root
	statusGen := p.gitStatusGeneration.Load()
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		watch, found, err := kernel.GitWatchContextOf(core.AutomaticRefresh(ctx), root)
		var (
			remoteDirs []string
			targets    []gitWatchTarget
		)
		if remote && found && err == nil {
			remoteDirs = remoteGitDirectories(watch)
		} else if found && err == nil {
			targets = localGitWatchTargets(watch)
		}
		return func(a *App) {
			o := &p.observe
			if a.project != p || o.gen != gen {
				return
			}
			if err != nil {
				a.backgroundFailed("git_metadata_watch", p.logError(documentLogError(err)))
			}
			if err != nil || !found {
				if refreshWithoutWatch && statusGen == p.gitStatusGeneration.Load() {
					a.loadGit(p)
				}
				return
			}
			o.metadata = &core.GitMetadataContext{
				RepositoryRoot:     watch.RepositoryRoot,
				GitDirectory:       watch.GitDirectory,
				GitCommonDirectory: watch.GitCommonDirectory,
				WorkspaceRoot:      p.root,
			}
			if remote {
				a.startRemoteGitWatches(p, remoteDirs)
			} else {
				o.watches = make(map[string]*documentWatch, len(targets))
				for _, target := range targets {
					a.startGitWatch(p, target)
				}
			}
			o.full = true
			a.scheduleGitObservation(p)
		}
	})
}

// startGitWatch installs the native watch of one metadata directory.
func (a *App) startGitWatch(p *project, target gitWatchTarget) {
	o := &p.observe
	if o.watches == nil {
		o.watches = make(map[string]*documentWatch)
	}
	if _, ok := o.watches[target.dir]; ok {
		return
	}
	open := o.openWatch
	if open == nil {
		open = openGitDirectoryWatch
	}
	slot := &documentWatch{}
	o.watches[target.dir] = slot
	a.tasks.running.Add(1)
	isInfo := isGitInfoDir(o.metadata, target)
	wake := func() {
		a.post(func(a *App) { a.drainGitWatch(p, target, slot) })
	}
	go func() {
		defer a.tasks.running.Done()
		var dirStat os.FileInfo
		if isInfo {
			if stat, statErr := os.Stat(target.dir); statErr == nil && stat.IsDir() {
				dirStat = stat
			}
		}
		watch, err := open(target.dir, target.tree, wake)
		slot.finishWithStat(watch, dirStat, err)
		wake()
	}()
}

// drainGitWatch takes the names a metadata directory reported and schedules their
// classification.
func (a *App) drainGitWatch(p *project, target gitWatchTarget, slot *documentWatch) {
	if a.project != p || p.observe.watches[target.dir] != slot {
		return
	}
	watch, ready, err := slot.state()
	if ready {
		// The watch was installed after the last status: one rescan covers the gap.
		p.observe.full = true
		if err == nil && isGitInfoDir(p.observe.metadata, target) {
			p.observe.infoStat = slot.fileInfo()
		}
		if err != nil {
			if isGitInfoDir(p.observe.metadata, target) && errors.Is(err, os.ErrNotExist) {
				slot.close()
				delete(p.observe.watches, target.dir)
				p.observe.infoStat = nil
			} else {
				a.backgroundFailed("git_metadata_watch", documentLogError(err))
				if target.tree && errors.Is(err, app.ErrWatchTooLarge) {
					if common := gitCommonDirectory(p.observe.metadata); common != "" && target.dir == filepath.Join(common, "refs") {
						p.observe.refsTooLarge = true
						slot.close()
						delete(p.observe.watches, target.dir)
						a.startGitRefFallbackWatches(p, target.dir)
					}
				}
			}
		}
	}
	if watch != nil {
		changes := watch.Changes(nil)
		ownDir := p.observe.metadata != nil && target.dir == p.observe.metadata.GitDirectory
		if changes.Resync {
			// Events were dropped or the directory was replaced: rescan and watch again.
			if ownDir {
				p.observe.head = nil
			}
			p.observe.full = true
			p.observe.nestedResync = true
			slot.close()
			delete(p.observe.watches, target.dir)
			if isGitInfoDir(p.observe.metadata, target) {
				p.observe.infoStat = nil
			}
			a.startGitWatch(p, target)
		} else {
			for _, name := range changes.Names {
				a.addGitPath(p, filepath.Join(target.dir, filepath.FromSlash(name)))
				if ownDir && name == "HEAD" {
					a.previewGitHead(p)
				}
				if !target.tree && name == "refs" && !p.observe.refsTooLarge && !p.observe.refsPending {
					if common := gitCommonDirectory(p.observe.metadata); common != "" && target.dir == common {
						refsDir := filepath.Join(common, "refs")
						if _, ok := p.observe.watches[refsDir]; !ok {
							a.startGitRefTreeIfDir(p, refsDir)
						}
					}
				}
				if !target.tree && name == "info" {
					if common := gitCommonDirectory(p.observe.metadata); common != "" && target.dir == common {
						a.refreshGitInfoWatch(p, filepath.Join(common, "info"))
					}
				}
			}
		}
	}
	a.scheduleGitObservation(p)
}

// A status started before this notification may still publish its changes. Only
// one started afterwards can settle the title, even if its answer beats the read.
type gitHeadPreview struct {
	statusGeneration uint64
	branch           string
}

// A folder can become its own repository while its parent's watch is still
// active. Compare only paths already resolved off the window thread.
func (p *project) watchesGitRoot(g gitState) bool {
	metadata := p.observe.metadata
	if metadata == nil || metadata.RepositoryRoot == "" || !g.isRepository() {
		return false
	}
	return metadata.RepositoryRoot == g.aliases.canonicalRepo || metadata.RepositoryRoot == g.repositoryRoot(p.root)
}

func (a *App) previewGitHead(p *project) {
	if p.remote != nil || p.safeMode() || !p.watchesGitRoot(p.git) || p.git.status.Branch == "" {
		return
	}
	o := &p.observe
	o.head = &gitHeadPreview{statusGeneration: p.gitStatusGeneration.Load(), branch: p.titleBranch()}
	if o.readingHead == nil {
		a.readGitHead(p)
	}
}

// Overlapping notices replace the pending read. Only the latest one can paint.
func (a *App) readGitHead(p *project) {
	o := &p.observe
	head, dir, kernel := o.head, o.metadata.GitDirectory, a.kernel
	o.readingHead = head
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		branch, err := gitmetadata.ReadHead(ctx, kernel, dir)
		if err != nil && !errors.Is(err, context.Canceled) {
			a.backgroundFailedIn(ctx, "git_metadata_watch", documentLogError(err))
		}
		return func(a *App) {
			if o.readingHead != head {
				return // observation stopped or restarted
			}
			o.readingHead = nil
			switch {
			case o.head == nil:
				return // a newer status has settled the title
			case o.head != head:
				a.readGitHead(p)
			case err != nil || branch == "":
				o.head = nil
			default:
				head.branch = branch
			}
		}
	})
}

// startGitRefFallbackWatches narrows watching to refs/heads (non-recursive) and refs/remotes
// when watching the entire refs directory exceeds the platform tree-watch limit (for example
// a repository with thousands of tag directories on Linux).
func (a *App) startGitRefFallbackWatches(p *project, refsDir string) {
	gen := p.observe.gen
	headsDir := filepath.Join(refsDir, "heads")
	remotesDir := filepath.Join(refsDir, "remotes")
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		var targets []gitWatchTarget
		if info, err := os.Stat(headsDir); err == nil && info.IsDir() {
			targets = append(targets, gitWatchTarget{dir: headsDir})
		}
		if info, err := os.Stat(remotesDir); err == nil && info.IsDir() {
			targets = append(targets, gitWatchTarget{dir: remotesDir, tree: true})
		}
		return func(a *App) {
			if a.project != p || p.observe.gen != gen || p.observe.watches == nil {
				return
			}
			for _, target := range targets {
				a.startGitWatch(p, target)
			}
		}
	})
}

// startGitRefTreeIfDir installs the recursive refs tree watch when a repository that had no
// refs directory at open time creates one later.
func (a *App) startGitRefTreeIfDir(p *project, refsDir string) {
	o := &p.observe
	o.refsPending = true
	gen := o.gen
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		info, err := os.Stat(refsDir)
		isDir := err == nil && info.IsDir()
		return func(a *App) {
			if a.project != p || p.observe.gen != gen {
				return
			}
			p.observe.refsPending = false
			if isDir && p.observe.watches != nil && !p.observe.refsTooLarge {
				a.startGitWatch(p, gitWatchTarget{dir: refsDir, tree: true})
			}
		}
	})
}

// refreshGitInfoWatch installs, replaces, or drops the non-recursive watch on the shared info
// directory when the common Git directory reports a change to "info".
func (a *App) refreshGitInfoWatch(p *project, infoDir string) {
	o := &p.observe
	if o.infoPending {
		o.infoRecheck = true
		return
	}
	o.infoPending = true
	gen := o.gen
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		stat, err := os.Stat(infoDir)
		isDir := err == nil && stat.IsDir()
		return func(a *App) {
			if a.project != p || p.observe.gen != gen {
				return
			}
			o := &p.observe
			o.infoPending = false
			if o.watches != nil {
				slot, hasSlot := o.watches[infoDir]
				if !isDir {
					if hasSlot {
						slot.close()
						delete(o.watches, infoDir)
						o.infoStat = nil
					}
				} else {
					needWatch := !hasSlot || slot.failed() || o.infoStat == nil || !os.SameFile(o.infoStat, stat)
					if needWatch {
						if hasSlot {
							slot.close()
							delete(o.watches, infoDir)
						}
						o.infoStat = stat
						a.startGitWatch(p, gitWatchTarget{dir: infoDir})
					}
				}
			}
			if o.infoRecheck {
				o.infoRecheck = false
				a.refreshGitInfoWatch(p, infoDir)
			}
		}
	})
}

// addGitPath keeps one changed path, or marks a full rescan when the flood is too large.
func (a *App) addGitPath(p *project, path string) {
	o := &p.observe
	if len(o.paths) >= gitObserveMaxPaths {
		o.full = true
		o.nestedResync = true
		o.paths = o.paths[:0]
		return
	}
	o.paths = append(o.paths, path)
}

// A metadata burst shares one fixed window from its first event. Take the
// paths at the end of that window so an early lock and the final rename can
// trigger a single status read. Sustained writes cannot postpone the deadline.
func (a *App) scheduleGitObservation(p *project) {
	o := &p.observe
	kernel, ok := a.kernel.(gitObserveKernel)
	if !ok || a.project != p || o.metadata == nil {
		return
	}
	metadataPending := o.full || len(o.paths) > 0
	if o.running {
		if o.hurry != nil && metadataPending {
			close(o.hurry)
			o.hurry = nil
		}
		return
	}
	// A working-tree change waits for the status read that runs; its end schedules the change
	// (gitReadFinished).
	if !metadataPending && (!o.worktree || p.gitRead.generation != 0) {
		return
	}
	o.running = true
	gen := o.gen
	var hurry chan struct{}
	if !metadataPending {
		hurry = make(chan struct{})
		o.hurry = hurry
	}
	pace, changed := a.worktreePace, &o.worktreeAt
	var earliest int64
	if o.readAt != 0 {
		earliest = o.readAt + int64(pace.interval)
	}
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		var ready bool
		if metadataPending {
			ready = waitVcsObservation(ctx, gitObserveDebounce, nil)
		} else {
			ready = waitForQuietWorktree(ctx, pace, changed, earliest, hurry)
		}
		cancelled := ctx.Err() != nil
		return func(a *App) {
			if o.gen != gen {
				return
			}
			if cancelled {
				o.running, o.hurry = false, nil
				return
			}
			if !metadataPending {
				// Metadata can arrive after the quiet wait but before this callback.
				a.finishGitObservation(p, gitChangeScope{status: ready && o.hurry != nil})
				return
			}
			a.classifyGitObservation(p, kernel)
		}
	})
}

func (a *App) classifyGitObservation(p *project, kernel gitObserveKernel) {
	o := &p.observe
	paths, full, worktree, nestedResync := o.paths, o.full, o.worktree, o.nestedResync
	o.paths, o.full, o.nestedResync = nil, false, false
	if len(paths) == 0 {
		a.finishGitObservation(p, gitChangeScope{status: true, history: true, nestedStructural: nestedResync, ignoreRule: nestedResync})
		return
	}
	// A newly installed watch may need a full read and also have reported
	// paths that invalidate ignore rules or require restarting observation.
	metadata, gen := *o.metadata, o.gen
	finish := func(scope gitChangeScope) func(*App) {
		return func(a *App) {
			if o.gen == gen {
				a.finishGitObservation(p, scope)
			}
		}
	}
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		watched := core.GitMetadataEffectsContext{
			GitDirectory:       metadata.GitDirectory,
			GitCommonDirectory: metadata.GitCommonDirectory,
		}
		binding := core.RemoteWorkspaceOf(ctx)
		boundPaths := paths
		if binding != nil {
			var err error
			boundPaths, err = remoteGitMetadataPaths(binding, &watched, paths)
			if err != nil {
				a.backgroundFailedIn(ctx, "git_metadata_changes", err)
				return finish(gitScopeOf(nil, err))
			}
		}
		events, err := kernel.GitClassifyMetadataChanges(ctx, metadata, boundPaths)
		if err != nil {
			a.backgroundFailedIn(ctx, "git_metadata_changes", err)
		}
		scope := gitScopeOf(events, err)
		scope.status = scope.status || full || worktree
		scope.history = scope.history || full
		effects, effectsErr := kernel.GitClassifyMetadataEffects(ctx, watched, paths, workspacePathPlatform(binding == nil))
		if effectsErr == nil && len(effects) != len(paths) {
			effectsErr = fmt.Errorf("Core classified %d of %d Git metadata paths", len(effects), len(paths))
		}
		if effectsErr != nil {
			a.backgroundFailedIn(ctx, "git_metadata_effects", effectsErr)
		}
		// A classification Core could not answer rescans conservatively.
		repositories, ignoreRules := effectsErr != nil, effectsErr != nil
		for _, effect := range effects {
			repositories = repositories || effect.AffectsRepositories
			ignoreRules = ignoreRules || effect.AffectsIgnoreRules
		}
		scope.nestedStructural = scope.nestedStructural || nestedResync || repositories
		scope.ignoreRule = scope.ignoreRule || nestedResync || ignoreRules
		return finish(scope)
	})
}

// waitForQuietWorktree waits for the time pace gives a read of working-tree changes, from changed,
// the last change, and earliest. It reports false, with no read to follow, when hurry is closed or
// ctx ends.
func waitForQuietWorktree(ctx context.Context, pace worktreePace, changed *atomic.Int64, earliest int64, hurry <-chan struct{}) bool {
	deadline := pace.deadline(gitObserveNow(), earliest)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-hurry:
			return false
		case <-timer.C:
		}
		wait := pace.due(changed.Load(), earliest, deadline) - gitObserveNow()
		if wait <= 0 {
			return true
		}
		timer.Reset(time.Duration(wait))
	}
}

// observeWorktreeChange asks for one status read after files of the working tree changed, which
// the metadata watches cannot see.
func (a *App) observeWorktreeChange(p *project) {
	o := &p.observe
	if a.project != p || o.metadata == nil {
		return
	}
	o.worktree = true
	o.worktreeAt.Store(gitObserveNow())
	a.scheduleGitObservation(p)
}

// sameOrWithin reports whether target equals dir or lies below dir.
func sameOrWithin(dir, target string) bool {
	if dir == "" || target == "" {
		return false
	}
	dir = filepath.Clean(dir)
	target = filepath.Clean(target)
	if dir == target {
		return true
	}
	return within(dir, target)
}

// workspaceTreeWatchHealthy reports whether a recursive workspace watch currently covers all of
// p.root without error, truncation, or excluded subdirectories.
func (p *project) workspaceTreeWatchHealthy() bool {
	if p == nil {
		return false
	}
	if p.remote != nil {
		return p.remoteWatching() && len(p.remote.watch.excludes) == 0
	}
	return p.search.watchReady && p.search.watchAvailable && p.search.watch.active()
}

// gitMetadataWatchHealthy reports whether every Git metadata watch for p is installed and active
// without hitting platform watch limits.
func (p *project) gitMetadataWatchHealthy() bool {
	if p == nil || p.observe.metadata == nil {
		return false
	}
	if p.remote != nil {
		if len(p.observe.remote) == 0 {
			return false
		}
		for _, w := range p.observe.remote {
			w.mu.Lock()
			ok := w.watching && !w.lost && !w.limited
			w.mu.Unlock()
			if !ok || w.limitReported {
				return false
			}
		}
		return true
	}
	if len(p.observe.watches) == 0 || p.observe.refsTooLarge || p.observe.refsPending || p.observe.infoPending {
		return false
	}
	for _, slot := range p.observe.watches {
		if !slot.active() {
			return false
		}
	}
	return true
}

// worktreeWatchCoversRepository reports whether active workspace and Git metadata watches cover
// the entire repository working tree, so window activation does not need a blind Git status poll.
func (p *project) worktreeWatchCoversRepository() bool {
	if !p.workspaceTreeWatchHealthy() || !p.gitMetadataWatchHealthy() {
		return false
	}
	repoRoot := p.observe.metadata.RepositoryRoot
	if repoRoot == "" {
		return false
	}
	if sameOrWithin(p.root, repoRoot) {
		return true
	}
	if p.git.aliases.canonicalProject != "" && p.git.aliases.canonicalRepo != "" {
		return sameOrWithin(p.git.aliases.canonicalProject, p.git.aliases.canonicalRepo)
	}
	return false
}

// resumeGitObservation runs fallback Git status and repository-discovery checks on window
// activation only when the workspace or Git metadata watches do not already cover the repository
// cleanly. When healthy recursive workspace and metadata watches cover the repository root,
// changes arrive through watch events with no blind scan.
func (a *App) resumeGitObservation() {
	if p := a.project; p != nil {
		if !p.worktreeWatchCoversRepository() {
			a.observeWorktreeChange(p)
		}
		if !p.workspaceTreeWatchHealthy() {
			a.resumeNestedRepoDiscovery(p)
		}
	}
}

// gitChangeScope is what a classification means for the window: the status must be read
// again, the history (commits, refs, HEAD, config) moved, the repository was replaced and
// must be resolved again, or repository topology / ignore rules changed.
type gitChangeScope struct {
	status, history, restart, nestedStructural, ignoreRule bool
}

// gitScopeOf maps Core's classification to a scope. A nil events slice is a full rescan
// request; a classification failure also rescans, as Core asks. An index-only write refreshes
// the status (staging changes it) but not the history.
func gitScopeOf(events []core.GitMetadataEvent, err error) gitChangeScope {
	if events == nil || err != nil {
		return gitChangeScope{status: true, history: true, nestedStructural: true, ignoreRule: true}
	}
	var scope gitChangeScope
	for _, e := range events {
		switch e.Kind {
		case "context":
			scope.restart = true
		case "ignoreRule":
			scope.status = true
			scope.history = true
			scope.nestedStructural = true
			scope.ignoreRule = true
		case "metadata":
			scope.status = true
			if !e.IndexOnly {
				scope.history = true
			}
		}
	}
	return scope
}

// finishGitObservation applies the scope of a classification, or of a working-tree change, to
// the window.
func (a *App) finishGitObservation(p *project, scope gitChangeScope) {
	o := &p.observe
	o.running, o.hurry = false, nil
	if a.project != p {
		return
	}
	if scope.restart {
		// The repository itself moved: resolve it again and watch its new roots.
		a.closeGitObservation(p)
		a.startGitObservation(p)
		if !p.safeMode() && !a.refreshGitIndexing(p) {
			a.loadNestedRepos(p)
		}
		return
	}
	indexingRefreshed := false
	if scope.ignoreRule && !p.safeMode() {
		indexingRefreshed = a.refreshGitIndexing(p)
	}
	if scope.nestedStructural && !p.safeMode() && !indexingRefreshed {
		a.loadNestedRepos(p)
	}
	if scope.history {
		o.revision++
		// The blame of a saved file follows HEAD: a commit, checkout or ref move changes it,
		// while an index write does not.
		a.refreshInlineBlames(p)
		a.refreshBlameAnnotates(p)
	}
	if scope.status {
		// The read starts after every working-tree change reported so far, or follows the read
		// that runs (loadGit).
		o.worktree = false
		a.loadGit(p)
	}
	a.scheduleGitObservation(p)
}

// closeGitObservation releases the metadata watches of the project.
func (a *App) closeGitObservation(p *project) {
	o := &p.observe
	for _, slot := range o.watches {
		slot.close()
	}
	stopRemoteGitWatches(p)
	o.gen++
	if o.hurry != nil {
		close(o.hurry)
	}
	o.running, o.hurry = false, nil
	o.head, o.readingHead = nil, nil
	o.watches, o.metadata, o.paths, o.full, o.nestedResync = nil, nil, nil, false, false
	o.worktree, o.refsTooLarge, o.refsPending = false, false, false
	o.infoPending, o.infoRecheck, o.infoStat = false, false, nil
}
