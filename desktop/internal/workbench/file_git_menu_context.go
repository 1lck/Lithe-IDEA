package workbench

import (
	"context"
	"errors"
	"path"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type gitFileContextResolver interface {
	GitRepositoryRoot(context.Context, string) (string, error)
	ResolveGitFileContext(context.Context, string, string) (*core.GitFileContext, error)
}

type gitUntrackedDirectoryLister interface {
	GitUntrackedDirectory(context.Context, string, string) ([]core.GitChange, error)
}

// fileGitMenuRequest binds a lookup to the file, the open menu and the workspace that asked for it.
type fileGitMenuRequest struct {
	project *project
	path    string
	open    *bool
	session string
}

type fileGitMenuLookup struct {
	request           fileGitMenuRequest
	seen              bool
	cancel            context.CancelFunc
	untrackedCancel   context.CancelFunc
	file              *core.GitFileContext
	ownRoot           string
	untrackedLoading  bool
	untrackedResolved bool
	untrackedRoot     string
	untrackedPath     string
	untrackedChange   *core.GitChange
}

// fileGitMenuSession returns the trusted session whose Git state the menu can use.
// The project's own status can be available even when repository discovery fails.
func (p *project) fileGitMenuSession() (string, bool) {
	session, ok := p.gitSession()
	return session, ok && (p.git.isRepository() ||
		(session == p.nested.discoveredSession && len(p.nested.discovered) != 0))
}

// gitSession identifies the trusted Git host even when its status is unavailable.
func (p *project) gitSession() (string, bool) {
	if p.safeMode() {
		return "", false
	}
	session := ""
	if r := p.remote; r != nil {
		session = logRemoteSession(p.ctx)
		if r.closed || session == "" || session != r.session {
			return "", false
		}
	}
	return session, true
}

func (a *App) currentFileGitMenu(request fileGitMenuRequest) bool {
	if request.project != a.project || !*request.open {
		return false
	}
	session, ok := request.project.fileGitMenuSession()
	return ok && session == request.session
}

// loadFileGitMenu starts the project-owned read after the menu paint. Its result has the
// lifetime of that menu opening. Reopening the same file resolves it again.
func (a *App) loadFileGitMenu(request fileGitMenuRequest) {
	resolver, ok := a.kernel.(gitFileContextResolver)
	if !ok || !a.currentFileGitMenu(request) {
		return
	}
	if lookup := a.fileGitLookup; lookup != nil && lookup.request == request {
		return
	}
	a.clearFileGitMenu()
	p := request.project
	owner := core.SnapshotRemoteWorkspace(p.ctx)
	if logRemoteSession(owner) != request.session {
		return
	}
	lookup := &fileGitMenuLookup{request: request}
	a.fileGitLookup = lookup
	root := p.root
	_, discoveredOwn := p.nested.own()
	checkOwn := p.git.isRepository() && (!discoveredOwn || request.session != p.nested.discoveredSession)
	var ownSummaries []string
	if p.git.isRepository() {
		ownSummaries = summarizedUntrackedDirs(p.git.status.Changes)
	}
	var ownDiscoveredRoot string
	var nestedSummaries map[string][]string
	if request.session == p.nested.discoveredSession {
		if own, ok := p.nested.own(); ok {
			ownDiscoveredRoot = filepath.FromSlash(own.Path)
		}
		for _, repo := range p.nested.repos {
			if dirs := summarizedUntrackedDirs(repo.changes); len(dirs) > 0 {
				if nestedSummaries == nil {
					nestedSummaries = make(map[string][]string)
				}
				nestedSummaries[repo.root] = dirs
			}
		}
	}
	lister, _ := a.kernel.(gitUntrackedDirectoryLister)
	lookup.cancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		ctx = core.WithRemoteWorkspace(ctx, core.RemoteWorkspaceOf(owner))
		file, err := resolver.ResolveGitFileContext(ctx, root, request.path)
		if err != nil {
			// log-exempt: 用户取消：菜单关闭、切换文件或关闭项目都会取消这次查询。
			if !errors.Is(err, context.Canceled) {
				a.backgroundFailedIn(ctx, "git_resolve_file_context", err)
			}
			return nil
		}
		var ownRoot string
		if file != nil && checkOwn {
			// Status may name the workspace by an alias. Resolve its own checkout
			// afresh on the same host as the file, using the same session snapshot.
			confirmed, err := resolver.GitRepositoryRoot(ctx, root)
			// log-exempt: 用户取消：这两次查询由同一个菜单请求管理。
			if err == nil {
				ownRoot = confirmed
			} else if !errors.Is(err, context.Canceled) {
				a.backgroundFailedIn(ctx, "git_resolve_repository_root", err)
			}
		}
		var (
			resolvedRoot      string
			untrackedChange   *core.GitChange
			untrackedResolved bool
		)
		if file != nil {
			resolvedRoot = filepath.FromSlash(file.Root)
			var summaries []string
			if dirs, ok := nestedSummaries[resolvedRoot]; ok {
				summaries = dirs
			} else if (ownDiscoveredRoot != "" && resolvedRoot == ownDiscoveredRoot) ||
				(ownRoot != "" && resolvedRoot == filepath.FromSlash(ownRoot)) {
				summaries = ownSummaries
			}
			if dir, covered := summarizedUntrackedParentDir(summaries, file.Path); covered {
				if lister != nil {
					untrackedChange, untrackedResolved = lookupSummarizedUntrackedFile(ctx, a, lister, resolvedRoot, file.Path, dir)
				} else {
					untrackedResolved = true
				}
			}
		}
		return func(a *App) {
			if a.fileGitLookup == lookup && a.currentFileGitMenu(request) {
				lookup.file, lookup.ownRoot = file, ownRoot
				if untrackedResolved {
					lookup.untrackedResolved = true
					lookup.untrackedRoot = resolvedRoot
					lookup.untrackedPath = file.Path
					lookup.untrackedChange = untrackedChange
				}
			}
		}
	})
}

// loadFileGitMenuUntracked resolves a file covered by a summarized untracked directory when
// that status summary arrived after loadFileGitMenu started.
func (a *App) loadFileGitMenuUntracked(lookup *fileGitMenuLookup, root, rel, dir string) {
	if a.fileGitLookup != lookup || !a.currentFileGitMenu(lookup.request) || lookup.untrackedLoading {
		return
	}
	lister, ok := a.kernel.(gitUntrackedDirectoryLister)
	if !ok {
		lookup.untrackedResolved = true
		lookup.untrackedRoot = root
		lookup.untrackedPath = rel
		lookup.untrackedChange = nil
		return
	}
	p := lookup.request.project
	owner := core.SnapshotRemoteWorkspace(p.ctx)
	if logRemoteSession(owner) != lookup.request.session {
		return
	}
	lookup.untrackedLoading = true
	lookup.untrackedCancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		ctx = core.WithRemoteWorkspace(ctx, core.RemoteWorkspaceOf(owner))
		change, resolved := lookupSummarizedUntrackedFile(ctx, a, lister, root, rel, dir)
		return func(a *App) {
			if a.fileGitLookup != lookup {
				return
			}
			lookup.untrackedLoading = false
			if resolved && a.currentFileGitMenu(lookup.request) {
				lookup.untrackedResolved = true
				lookup.untrackedRoot = root
				lookup.untrackedPath = rel
				lookup.untrackedChange = change
			}
		}
	})
}

func lookupSummarizedUntrackedFile(ctx context.Context, a *App, lister gitUntrackedDirectoryLister, root, rel, dir string) (*core.GitChange, bool) {
	listed, err := lister.GitUntrackedDirectory(ctx, root, dir)
	if err != nil {
		// log-exempt: 用户取消：菜单关闭、切换文件或关闭项目都会取消这次查询。
		if errors.Is(err, context.Canceled) {
			return nil, false
		}
		a.backgroundFailedIn(ctx, "git_untracked_directory", err)
		return nil, true
	}
	for i := range listed {
		item := listed[i]
		if item.Path == rel && !strings.HasSuffix(item.Path, "/") {
			return &item, true
		}
	}
	return nil, true
}

func summarizedUntrackedDirs(changes []core.GitChange) []string {
	var dirs []string
	for _, change := range changes {
		if change.Untracked && change.UntrackedFileCount > 0 && strings.HasSuffix(change.Path, "/") {
			dirs = append(dirs, change.Path)
		}
	}
	return dirs
}

func summarizedUntrackedParent(changes []core.GitChange, rel string) (string, bool) {
	return summarizedUntrackedParentDir(summarizedUntrackedDirs(changes), rel)
}

func summarizedUntrackedParentDir(summaries []string, rel string) (string, bool) {
	if len(summaries) == 0 || rel == "" || strings.HasSuffix(rel, "/") {
		return "", false
	}
	for _, prefix := range summaries {
		if strings.HasPrefix(rel, prefix) {
			dir := path.Dir(rel)
			if dir == "." || dir == "" {
				return "", false
			}
			return dir + "/", true
		}
	}
	return "", false
}

func (a *App) clearFileGitMenu() {
	if lookup := a.fileGitLookup; lookup != nil {
		if lookup.cancel != nil {
			lookup.cancel()
		}
		if lookup.untrackedCancel != nil {
			lookup.untrackedCancel()
		}
		a.fileGitLookup = nil
	}
}

// finishFileGitMenuPaint releases the result and cancels work when the menu closes or its
// owner is no longer drawn (for example, when a tree row scrolls out of view).
func (a *App) finishFileGitMenuPaint() {
	if lookup := a.fileGitLookup; lookup != nil {
		if !lookup.seen || !a.currentFileGitMenu(lookup.request) {
			a.clearFileGitMenu()
			return
		}
		lookup.seen = false
	}
}

// repositoryForGitFile matches the file root against the current discovery or the
// project's independently resolved root. Other checkouts always need a discovery entry.
func (p *project) repositoryForGitFile(file *core.GitFileContext, ownRoot, session string) (id, root, rel string, ok bool) {
	if file == nil {
		return "", "", "", false
	}
	root = filepath.FromSlash(file.Root)
	if session == p.nested.discoveredSession {
		for _, repo := range p.nested.discovered {
			if filepath.FromSlash(repo.Path) == root &&
				(repo.Role != core.RepositoryWorkspace || p.git.isRepository()) {
				return repo.ID, root, file.Path, true
			}
		}
	}
	if ownRoot != "" && root == filepath.FromSlash(ownRoot) && p.git.isRepository() {
		return p.ownID(), root, file.Path, true
	}
	return "", "", "", false
}
