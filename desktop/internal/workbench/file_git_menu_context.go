package workbench

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type gitFileMenuResolver interface {
	GitRepositoryRoot(context.Context, string) (string, error)
	ResolveGitFileMenu(context.Context, string, string, []core.GitPendingStaging) (*core.GitFileMenuContext, error)
}

// fileGitMenuRequest binds a lookup to the file, the open menu and the workspace that asked for it.
type fileGitMenuRequest struct {
	project *project
	path    string
	open    *bool
	session string
}

type fileGitMenuRevision struct {
	status  uint64
	nested  uint64
	staging uint64
}

type fileGitMenuLookup struct {
	request    fileGitMenuRequest
	seen       bool
	cancel     context.CancelFunc
	loading    bool
	generation uint64
	revision   fileGitMenuRevision
	file       *core.GitFileMenuContext
	ownRoot    string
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

func (p *project) fileGitMenuRevision() fileGitMenuRevision {
	return fileGitMenuRevision{
		status:  p.git.revision,
		nested:  p.nested.statusRevision,
		staging: p.commit.stagingRevision,
	}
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
	resolver, ok := a.kernel.(gitFileMenuResolver)
	if !ok || !a.currentFileGitMenu(request) {
		return
	}
	if lookup := a.fileGitLookup; lookup != nil && lookup.request == request {
		return
	}
	a.clearFileGitMenu()
	owner := core.SnapshotRemoteWorkspace(request.project.ctx)
	if logRemoteSession(owner) != request.session {
		return
	}
	lookup := &fileGitMenuLookup{request: request}
	a.fileGitLookup = lookup
	a.startFileGitMenuLookup(resolver, lookup, owner)
}

// refreshFileGitMenuIfOpen reloads an open file menu when repository status or
// queued staging advances on the window thread. Lookups already in flight observe
// the bumped revision on completion and chain their own refresh.
func (a *App) refreshFileGitMenuIfOpen(p *project) {
	lookup := a.fileGitLookup
	if lookup == nil || lookup.request.project != p || lookup.loading {
		return
	}
	if lookup.revision != p.fileGitMenuRevision() {
		a.refreshFileGitMenu(lookup)
	}
}

func (a *App) refreshFileGitMenu(lookup *fileGitMenuLookup) {
	resolver, ok := a.kernel.(gitFileMenuResolver)
	if !ok || lookup == nil || a.fileGitLookup != lookup || !a.currentFileGitMenu(lookup.request) {
		return
	}
	owner := core.SnapshotRemoteWorkspace(lookup.request.project.ctx)
	if logRemoteSession(owner) != lookup.request.session {
		return
	}
	if lookup.cancel != nil {
		lookup.cancel()
		lookup.cancel = nil
	}
	a.startFileGitMenuLookup(resolver, lookup, owner)
}

func (a *App) startFileGitMenuLookup(resolver gitFileMenuResolver, lookup *fileGitMenuLookup, owner context.Context) {
	p := lookup.request.project
	root := p.root
	_, discoveredOwn := p.nested.own()
	checkOwn := p.git.isRepository() && (!discoveredOwn || lookup.request.session != p.nested.discoveredSession)
	pending := p.pendingGitStaging()
	rev := p.fileGitMenuRevision()
	lookup.generation++
	gen := lookup.generation
	lookup.loading = true
	lookup.revision = rev
	lookup.cancel = a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		ctx = core.WithRemoteWorkspace(ctx, core.RemoteWorkspaceOf(owner))
		file, err := resolver.ResolveGitFileMenu(ctx, root, lookup.request.path, pending)
		if err != nil {
			// log-exempt: 用户取消：菜单关闭、切换文件或关闭项目都会取消这次查询。
			if !errors.Is(err, context.Canceled) {
				a.backgroundFailedIn(ctx, "git_resolve_file_context", err)
			}
			return func(a *App) {
				if a.fileGitLookup == lookup && lookup.generation == gen {
					lookup.loading = false
					lookup.file = nil
					lookup.ownRoot = ""
					if a.currentFileGitMenu(lookup.request) && p.fileGitMenuRevision() != lookup.revision {
						a.refreshFileGitMenu(lookup)
					}
				}
			}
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
		return func(a *App) {
			if a.fileGitLookup != lookup || lookup.generation != gen {
				return
			}
			lookup.loading = false
			if !a.currentFileGitMenu(lookup.request) {
				return
			}
			lookup.file = file
			lookup.ownRoot = ownRoot
			if p.fileGitMenuRevision() != lookup.revision {
				a.refreshFileGitMenu(lookup)
			}
		}
	})
}

func (a *App) clearFileGitMenu() {
	if lookup := a.fileGitLookup; lookup != nil {
		if lookup.cancel != nil {
			lookup.cancel()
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
func (p *project) repositoryForGitFile(file *core.GitFileMenuContext, ownRoot, session string) (id, root, rel string, ok bool) {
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
