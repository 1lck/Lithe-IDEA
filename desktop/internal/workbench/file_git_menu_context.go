package workbench

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type gitFileContextResolver interface {
	GitRepositoryRoot(context.Context, string) (string, error)
	ResolveGitFileContext(context.Context, string, string) (*core.GitFileContext, error)
}

// fileGitMenuRequest binds a lookup to the file, the open menu and the workspace that asked for it.
type fileGitMenuRequest struct {
	project *project
	path    string
	open    *bool
	session string
}

type fileGitMenuLookup struct {
	request fileGitMenuRequest
	seen    bool
	cancel  context.CancelFunc
	file    *core.GitFileContext
	ownRoot string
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
		return func(a *App) {
			if a.fileGitLookup == lookup && a.currentFileGitMenu(request) {
				lookup.file, lookup.ownRoot = file, ownRoot
			}
		}
	})
}

func (a *App) clearFileGitMenu() {
	if lookup := a.fileGitLookup; lookup != nil {
		lookup.cancel()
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
