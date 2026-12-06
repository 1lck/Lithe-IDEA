package workbench

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type pendingFileGitContext struct {
	ctx                 context.Context
	session, root, path string
	reply               chan *core.GitFileContext
}

type gatedFileGitContextKernel struct {
	gitKernel
	started chan pendingFileGitContext
	ownRoot chan [2]string
	stop    <-chan struct{}
}

func (k gatedFileGitContextKernel) ResolveGitFileContext(ctx context.Context, root, path string) (*core.GitFileContext, error) {
	call := pendingFileGitContext{ctx, logRemoteSession(ctx), root, path, make(chan *core.GitFileContext, 1)}
	select {
	case k.started <- call:
	case <-k.stop:
		return nil, context.Canceled
	}
	// Deliberately allow an answer after cancellation, as a Core call can finish
	// at the same time that the request is cancelled.
	select {
	case reply := <-call.reply:
		return reply, nil
	case <-k.stop:
		return nil, context.Canceled
	}
}

func (k gatedFileGitContextKernel) GitRepositoryRoot(ctx context.Context, root string) (string, error) {
	select {
	case k.ownRoot <- [2]string{logRemoteSession(ctx), root}:
		return filepath.ToSlash(root), nil
	case <-k.stop:
		return "", context.Canceled
	}
}

func TestFileGitMenuDropsLateOwnership(t *testing.T) {
	for _, change := range []string{"file", "workspace", "remote session", "trust"} {
		t.Run(change, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			kernel := gatedFileGitContextKernel{started: make(chan pendingFileGitContext, 2), ownRoot: make(chan [2]string, 2), stop: ctx.Done()}
			root := t.TempDir()
			newProject := func(root string) *project {
				p := &project{root: root, ctx: ctx}
				p.trust.codeAllowed.Store(true)
				p.nested.discovered = []core.WorkspaceRepository{{
					ID: "repo", Path: filepath.ToSlash(filepath.Join(root, "repo")), Role: core.RepositoryNested,
				}}
				return p
			}
			p := newProject(root)
			session := ""
			if change == "remote session" {
				session = "old-session"
				binding := core.NewRemoteWorkspace(root, "/host/project", nil)
				binding.Attach(session)
				p.ctx = core.WithRemoteWorkspace(ctx, binding)
				p.remote = &remoteProject{binding: binding, session: session}
				p.nested.discoveredSession = session
			}
			a := &App{kernel: kernel, project: p}
			getCall := func() pendingFileGitContext {
				t.Helper()
				select {
				case call := <-kernel.started:
					return call
				case <-ctx.Done():
					t.Fatal("menu did not start its Git lookup")
					return pendingFileGitContext{}
				}
			}
			open := true
			oldPath := filepath.Join(root, "repo", "old.txt")
			oldRequest := fileGitMenuRequest{project: p, path: oldPath, open: &open, session: session}
			a.loadFileGitMenu(oldRequest)
			old := getCall()
			if old.session != session || old.root != root || old.path != oldPath {
				t.Fatalf("lookup got session %q, workspace %q, path %q", old.session, old.root, old.path)
			}
			newPath := oldPath
			switch change {
			case "file":
				newPath = filepath.Join(root, "repo", "new.txt")
			case "workspace":
				p = newProject(t.TempDir())
				a.project = p
				newPath = filepath.Join(p.root, "repo", "old.txt")
				a.finishFileGitMenuPaint()
			case "remote session":
				session = "new-session"
				p.remote.session = session
				p.remote.binding.Attach(session)
				if _, ok := p.fileGitMenuSession(); ok {
					t.Fatal("the replacement session could use the previous discovery")
				}
				a.finishFileGitMenuPaint()
				p.nested.discoveredSession = session
				p.git = gitState{loaded: true, status: core.GitStatus{RepositoryRoot: "."}}
			case "trust":
				p.trust.codeAllowed.Store(false)
				a.finishFileGitMenuPaint()
				a.loadFileGitMenu(oldRequest)
				if a.fileGitLookup != nil {
					t.Fatal("safe mode started a lookup")
				}
				p.trust.codeAllowed.Store(true)
			}

			newRequest := fileGitMenuRequest{project: p, path: newPath, open: &open, session: session}
			a.loadFileGitMenu(newRequest)
			current := getCall()
			if current.session != session || current.root != p.root || current.path != newPath {
				t.Fatalf("replacement lookup got session %q, workspace %q, path %q", current.session, current.root, current.path)
			}
			select {
			case <-old.ctx.Done():
			default:
				t.Fatal("replaced lookup was not cancelled")
			}
			resolved := &core.GitFileContext{Root: p.nested.discovered[0].Path, Path: "new.txt"}
			current.reply <- resolved
			old.reply <- &core.GitFileContext{Root: filepath.Join(root, "repo"), Path: "old.txt"}
			if err := a.tasks.running.WaitContext(ctx); err != nil {
				t.Fatal(err)
			}
			for _, apply := range a.tasks.pending {
				apply(a)
			}
			if lookup := a.fileGitLookup; lookup == nil || lookup.file != resolved {
				t.Fatalf("menu consumed the superseded answer: %+v", lookup)
			}
			if change == "remote session" {
				select {
				case call := <-kernel.ownRoot:
					if call != [2]string{session, p.root} || a.fileGitLookup.ownRoot != filepath.ToSlash(p.root) {
						t.Fatalf("own root lookup used %q, want current session %q and root %q", call, session, p.root)
					}
				default:
					t.Fatal("the current session did not resolve its own repository")
				}
			}
			a.clearFileGitMenu()
		})
	}
}

func TestFileGitMenuRequiresCurrentDiscoveryForOtherRoots(t *testing.T) {
	root := t.TempDir()
	p := &project{root: root, git: gitState{loaded: true, status: core.GitStatus{RepositoryRoot: "."}}}
	p.trust.codeAllowed.Store(true)
	binding := core.NewRemoteWorkspace(root, "/host/project", nil)
	binding.Attach("current")
	p.ctx = core.WithRemoteWorkspace(context.Background(), binding)
	p.remote = &remoteProject{binding: binding, session: "current"}
	other := filepath.Join(root, "nested")
	p.nested.discovered = []core.WorkspaceRepository{{
		ID: "nested", Path: filepath.ToSlash(other), Role: core.RepositoryNested,
	}}
	p.nested.discoveredSession = "previous"

	session, ok := p.fileGitMenuSession()
	if !ok || session != "current" {
		t.Fatalf("the trusted session with its own status is unavailable: %q, %t", session, ok)
	}
	file := &core.GitFileContext{Root: filepath.ToSlash(root), Path: "file.txt"}
	if _, _, _, ok := p.repositoryForGitFile(file, "", session); ok {
		t.Fatal("a status path alone was accepted without a confirmed root")
	}
	id, repoRoot, rel, ok := p.repositoryForGitFile(file, filepath.ToSlash(root), session)
	if !ok || id != p.ownID() || repoRoot != root || rel != file.Path {
		t.Fatalf("own file resolved to %q, %q, %q, %t", id, repoRoot, rel, ok)
	}
	file = &core.GitFileContext{Root: filepath.ToSlash(other), Path: "file.txt"}
	if _, _, _, ok := p.repositoryForGitFile(file, filepath.ToSlash(root), session); ok {
		t.Fatal("a different checkout used a previous session's discovery")
	}
	if _, _, _, ok := p.repositoryForGitFile(nil, filepath.ToSlash(root), session); ok {
		t.Fatal("an unresolved file used the project's own Git status")
	}

	p.nested.discoveredSession = session
	if id, _, _, ok := p.repositoryForGitFile(file, filepath.ToSlash(root), session); !ok || id != "nested" {
		t.Fatalf("the current discovery's nested checkout resolved to %q, %t", id, ok)
	}
}
