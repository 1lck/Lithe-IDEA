package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type fileGitMenuReply struct {
	file *core.GitFileMenuContext
	err  error
}

type pendingFileGitContext struct {
	ctx                 context.Context
	session, root, path string
	pendingStaging      []core.GitPendingStaging
	reply               chan fileGitMenuReply
}

type gatedFileGitContextKernel struct {
	gitKernel
	started chan pendingFileGitContext
	ownRoot chan [2]string
	stop    <-chan struct{}
}

func (k gatedFileGitContextKernel) ResolveGitFileMenu(ctx context.Context, root, path string, pendingStaging []core.GitPendingStaging) (*core.GitFileMenuContext, error) {
	call := pendingFileGitContext{
		ctx:            ctx,
		session:        logRemoteSession(ctx),
		root:           root,
		path:           path,
		pendingStaging: slices.Clone(pendingStaging),
		reply:          make(chan fileGitMenuReply, 1),
	}
	select {
	case k.started <- call:
	case <-k.stop:
		return nil, context.Canceled
	}
	// Deliberately allow an answer after cancellation, as a Core call can finish
	// at the same time that the request is cancelled.
	select {
	case reply := <-call.reply:
		return reply.file, reply.err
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
			defer func() {
				a.clearFileGitMenu()
				cancel()
				a.wait()
			}()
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
			resolved := &core.GitFileMenuContext{Root: p.nested.discovered[0].Path, Path: "new.txt", Menu: &core.GitFileMenu{}}
			current.reply <- fileGitMenuReply{file: resolved}
			old.reply <- fileGitMenuReply{file: &core.GitFileMenuContext{Root: filepath.Join(root, "repo"), Path: "old.txt", Menu: &core.GitFileMenu{}}}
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
	file := &core.GitFileMenuContext{Root: filepath.ToSlash(root), Path: "file.txt", Menu: &core.GitFileMenu{}}
	if _, _, _, ok := p.repositoryForGitFile(file, "", session); ok {
		t.Fatal("a status path alone was accepted without a confirmed root")
	}
	id, repoRoot, rel, ok := p.repositoryForGitFile(file, filepath.ToSlash(root), session)
	if !ok || id != p.ownID() || repoRoot != root || rel != file.Path {
		t.Fatalf("own file resolved to %q, %q, %q, %t", id, repoRoot, rel, ok)
	}
	file = &core.GitFileMenuContext{Root: filepath.ToSlash(other), Path: "file.txt", Menu: &core.GitFileMenu{}}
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

func TestFileGitMenuForwardsPendingStagingAndRefreshesOnRevisionChange(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	kernel := gatedFileGitContextKernel{
		started: make(chan pendingFileGitContext, 2),
		ownRoot: make(chan [2]string, 2),
		stop:    ctx.Done(),
	}
	root := t.TempDir()
	repoPath := filepath.Join(root, "repo")
	p := &project{
		root: root,
		ctx:  ctx,
		git:  gitState{loaded: true, status: core.GitStatus{RepositoryRoot: "."}},
	}
	p.trust.codeAllowed.Store(true)
	p.nested.discovered = []core.WorkspaceRepository{{
		ID: "repo", Path: filepath.ToSlash(repoPath), Role: core.RepositoryNested,
	}}
	p.commit.stagingRunning = true
	p.commit.stagingCurrent = &stagingOp{root: repoPath, stage: true, paths: []string{"old.txt", "new.txt"}}
	p.commit.stagingQueue = []stagingOp{{root: repoPath, stage: false, all: true, paths: []string{"ignored-because-all"}}}
	a := &App{kernel: kernel, project: p}
	defer func() {
		a.clearFileGitMenu()
		cancel()
		a.wait()
	}()

	drainPending := func() {
		t.Helper()
		for {
			a.tasks.mu.Lock()
			pending := a.tasks.pending
			a.tasks.pending = nil
			a.tasks.mu.Unlock()
			if len(pending) == 0 {
				return
			}
			for _, apply := range pending {
				apply(a)
			}
		}
	}
	awaitCall := func() pendingFileGitContext {
		t.Helper()
		select {
		case call := <-kernel.started:
			return call
		case <-ctx.Done():
			t.Fatal("timed out waiting for ResolveGitFileMenu")
			return pendingFileGitContext{}
		}
	}

	open := true
	req := fileGitMenuRequest{project: p, path: filepath.Join(repoPath, "new.txt"), open: &open}
	a.loadFileGitMenu(req)

	call1 := awaitCall()
	wantPending1 := []core.GitPendingStaging{
		{Root: repoPath, Stage: true, Paths: []string{"old.txt", "new.txt"}},
		{Root: repoPath, Stage: false, All: true},
	}
	if !reflect.DeepEqual(call1.pendingStaging, wantPending1) {
		t.Fatalf("pendingStaging = %+v, want %+v", call1.pendingStaging, wantPending1)
	}

	a.enqueueStaging(p, stagingOp{root: repoPath, stage: true, paths: []string{"new.txt"}})

	firstResolved := &core.GitFileMenuContext{
		Root: filepath.ToSlash(repoPath),
		Path: "new.txt",
		Menu: &core.GitFileMenu{Tracked: true, Actions: core.GitFileMenuActions{Stage: true}},
	}
	call1.reply <- fileGitMenuReply{file: firstResolved}

	if err := a.tasks.running.WaitContext(ctx); err != nil {
		t.Fatal(err)
	}
	drainPending()
	call2 := awaitCall()

	lookup := a.fileGitLookup
	if lookup == nil || lookup.file != firstResolved || !lookup.loading {
		t.Fatalf("refresh cleared prior file or loading flag: %+v", lookup)
	}
	wantPending2 := []core.GitPendingStaging{
		{Root: repoPath, Stage: true, Paths: []string{"old.txt", "new.txt"}},
		{Root: repoPath, Stage: false, All: true},
		{Root: repoPath, Stage: true, Paths: []string{"new.txt"}},
	}
	if !reflect.DeepEqual(call2.pendingStaging, wantPending2) {
		t.Fatalf("refresh pendingStaging = %+v, want %+v", call2.pendingStaging, wantPending2)
	}

	call2.reply <- fileGitMenuReply{err: errors.New("status failed")}
	if err := a.tasks.running.WaitContext(ctx); err != nil {
		t.Fatal(err)
	}
	drainPending()
	if lookup.loading || lookup.file != nil {
		t.Fatalf("failed refresh exposed stale actions: loading=%v file=%+v", lookup.loading, lookup.file)
	}

	p.commit.stagingCurrent = nil
	p.commit.stagingQueue = nil
	p.commit.stagingRunning = false
	p.commit.stagingRevision++
	a.refreshFileGitMenuIfOpen(p)
	call3 := awaitCall()
	if len(call3.pendingStaging) != 0 {
		t.Fatalf("expected empty pendingStaging after drain, got %+v", call3.pendingStaging)
	}
	updatedResolved := &core.GitFileMenuContext{
		Root: filepath.ToSlash(repoPath),
		Path: "new.txt",
		Menu: &core.GitFileMenu{Tracked: true, Actions: core.GitFileMenuActions{Unstage: true}},
	}
	call3.reply <- fileGitMenuReply{file: updatedResolved}
	if err := a.tasks.running.WaitContext(ctx); err != nil {
		t.Fatal(err)
	}
	drainPending()
	if lookup.loading || lookup.file != updatedResolved {
		t.Fatalf("settled refresh got loading=%v file=%+v, want updated", lookup.loading, lookup.file)
	}
	p.git.revision++
	a.refreshFileGitMenuIfOpen(p)
	call4 := awaitCall()
	if lookup.file != updatedResolved || !lookup.loading {
		t.Fatalf("status refresh interrupted the open menu: %+v", lookup)
	}
	call4.reply <- fileGitMenuReply{err: errors.New("status failed")}
	if err := a.tasks.running.WaitContext(ctx); err != nil {
		t.Fatal(err)
	}
	drainPending()
	if lookup.loading || lookup.file != nil {
		t.Fatalf("status failure restored an outdated Unstage action: %+v", lookup)
	}
}

func TestFileGitMenuLookupDropsLateAnswerAndSettlesErrors(t *testing.T) {
	for _, scene := range []string{"menu closed", "file changed", "trust revoked", "error settles", "canceled stays unresolved"} {
		t.Run(scene, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			kernel := gatedFileGitContextKernel{
				started: make(chan pendingFileGitContext, 2),
				ownRoot: make(chan [2]string, 2),
				stop:    ctx.Done(),
			}
			root := t.TempDir()
			repoPath := filepath.Join(root, "repo")
			p := &project{root: root, ctx: ctx}
			p.trust.codeAllowed.Store(true)
			p.nested.discovered = []core.WorkspaceRepository{{
				ID: "repo", Path: filepath.ToSlash(repoPath), Role: core.RepositoryNested,
			}}
			a := &App{kernel: kernel, project: p}
			defer func() {
				a.clearFileGitMenu()
				cancel()
				a.wait()
			}()

			open := true
			oldPath := filepath.Join(repoPath, "bulk", "item-001.txt")
			req := fileGitMenuRequest{project: p, path: oldPath, open: &open}
			a.loadFileGitMenu(req)

			var call pendingFileGitContext
			select {
			case call = <-kernel.started:
			case <-ctx.Done():
				t.Fatal("timed out waiting for ResolveGitFileMenu")
			}

			lookup := a.fileGitLookup
			if lookup == nil || !lookup.loading {
				t.Fatalf("unexpected lookup state before reply: %+v", lookup)
			}

			resolved := &core.GitFileMenuContext{
				Root: filepath.ToSlash(repoPath),
				Path: "bulk/item-001.txt",
				Menu: &core.GitFileMenu{
					Change:  &core.GitChange{Path: "bulk/item-001.txt", Status: "??", Untracked: true, CanToggleStaging: true},
					Actions: core.GitFileMenuActions{StageAndCommit: true, Stage: true, ShowDiff: true, Rollback: true},
				},
			}
			switch scene {
			case "menu closed":
				open = false
				a.finishFileGitMenuPaint()
				select {
				case <-call.ctx.Done():
				default:
					t.Fatal("closing the menu did not cancel ResolveGitFileMenu")
				}
				call.reply <- fileGitMenuReply{file: resolved}
			case "file changed":
				newReq := fileGitMenuRequest{project: p, path: filepath.Join(repoPath, "bulk", "item-002.txt"), open: &open}
				a.loadFileGitMenu(newReq)
				select {
				case <-call.ctx.Done():
				default:
					t.Fatal("switching the file did not cancel ResolveGitFileMenu")
				}
				var replacement pendingFileGitContext
				select {
				case replacement = <-kernel.started:
				case <-ctx.Done():
					t.Fatal("timed out waiting for replacement ResolveGitFileMenu")
				}
				replacement.reply <- fileGitMenuReply{file: &core.GitFileMenuContext{
					Root: filepath.ToSlash(repoPath),
					Path: "bulk/item-002.txt",
					Menu: &core.GitFileMenu{},
				}}
				call.reply <- fileGitMenuReply{file: resolved}
			case "trust revoked":
				p.trust.codeAllowed.Store(false)
				call.reply <- fileGitMenuReply{file: resolved}
			case "error settles":
				call.reply <- fileGitMenuReply{err: errors.New("status failed")}
			case "canceled stays unresolved":
				call.reply <- fileGitMenuReply{err: context.Canceled}
			}

			if err := a.tasks.running.WaitContext(ctx); err != nil {
				t.Fatal(err)
			}
			for _, apply := range a.tasks.pending {
				apply(a)
			}
			a.tasks.pending = nil

			switch scene {
			case "menu closed":
				if a.fileGitLookup != nil {
					t.Fatalf("closed menu retained lookup %+v", a.fileGitLookup)
				}
			case "file changed":
				if a.fileGitLookup == nil || a.fileGitLookup.request.path != filepath.Join(repoPath, "bulk", "item-002.txt") || a.fileGitLookup.file.Path != "bulk/item-002.txt" {
					t.Fatalf("replacement lookup consumed stale result: %+v", a.fileGitLookup)
				}
			case "trust revoked":
				if lookup.loading || lookup.file != nil {
					t.Fatalf("revoked trust applied stale answer: %+v", lookup)
				}
			case "error settles":
				if lookup.loading || lookup.file != nil {
					t.Fatalf("non-cancel error did not settle cleanly: %+v", lookup)
				}
			case "canceled stays unresolved":
				if lookup.loading || lookup.file != nil {
					t.Fatalf("canceled lookup unexpectedly resolved: %+v", lookup)
				}
			}
		})
	}
}
