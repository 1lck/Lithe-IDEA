package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// gitStatusGate controls the completion order without sleeping or depending on Git speed.
// Its embedded kernel still serves the real headless workbench's other requests.
type gitStatusGate struct {
	Kernel
	requests chan chan gitStatusAnswer
}
type gitStatusAnswer struct {
	status core.GitStatus
	err    error
}

func (k *gitStatusGate) GitStatus(ctx context.Context, _ string) (core.GitStatus, error) {
	answer := make(chan gitStatusAnswer, 1)
	select {
	case k.requests <- answer:
	case <-ctx.Done():
		return core.GitStatus{}, ctx.Err()
	}
	select {
	case got := <-answer:
		return got.status, got.err
	case <-ctx.Done():
		return core.GitStatus{}, ctx.Err()
	}
}
func (k *gitStatusGate) next(t *testing.T) chan gitStatusAnswer {
	t.Helper()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case answer := <-k.requests:
		return answer
	case <-timer.C:
		t.Fatal("Git status request did not start")
		return nil
	}
}
func gitOrderHarness(t *testing.T) (*harness, *gitStatusGate) {
	t.Helper()
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	k := &gitStatusGate{Kernel: h.app.kernel, requests: make(chan chan gitStatusAnswer, 4)}
	h.app.kernel = k
	// Runs before harness cleanup, so assertion failures also release every pending read.
	t.Cleanup(h.app.project.cancel)
	return h, k
}
func gitOrderStatus(p *project, branch string, changes int) core.GitStatus {
	return core.GitStatus{RepositoryRoot: p.root, Branch: branch, Changes: make([]core.GitChange, changes)}
}
func assertGitOrder(t *testing.T, p *project, branch string, changes int) {
	t.Helper()
	count, ok := p.git.changeCount()
	if p.git.branch() != branch || count != changes || !ok {
		t.Fatalf("Git status = %q/%d (repository %v), want %q/%d", p.git.branch(), count, ok, branch, changes)
	}
}

func TestGitStatusLatestRequestWins(t *testing.T) {
	for _, staleError := range []bool{false, true} {
		name := "success"
		if staleError {
			name = "failure"
		}
		t.Run(name, func(t *testing.T) {
			h, k := gitOrderHarness(t)
			p := h.app.project
			h.app.loadGit(p)
			older := k.next(t)
			// An automatic read waits for the one that runs; a reload starts at once.
			h.app.reloadGit(p)
			newer := k.next(t)
			newer <- gitStatusAnswer{status: gitOrderStatus(p, "new", 2)}
			h.await("new status", func() bool { return p.git.branch() == "new" })
			answer := gitStatusAnswer{status: gitOrderStatus(p, "old", 1)}
			if staleError {
				answer.err = errors.New("old status failed")
			}
			older <- answer
			h.settle()
			assertGitOrder(t, p, "new", 2)
		})
	}
}

// A status read the window starts on its own, such as the first one after a project opens,
// fails as background work. A read the user asked for, a refresh or the reload after a Git
// operation, fails as the user's operation (#3067).
func TestGitStatusFailureNamesWhoAskedForTheRead(t *testing.T) {
	for _, userAsked := range []bool{false, true} {
		name := "automatic"
		if userAsked {
			name = "user"
		}
		t.Run(name, func(t *testing.T) {
			h, k := gitOrderHarness(t)
			logger := &treeRecordingLog{}
			h.app.logSink = logger
			p := h.app.project
			if userAsked {
				h.app.reloadGit(p)
			} else {
				h.app.loadGit(p)
			}
			k.next(t) <- gitStatusAnswer{err: errors.New("status failed")}
			h.await("failed status", func() bool { return p.git.err != nil })
			want, other := backgroundFailedEvent, operationFailedEvent
			if userAsked {
				want, other = other, want
			}
			logger.mu.Lock()
			defer logger.mu.Unlock()
			counts := map[string]int{}
			for _, event := range logger.events {
				if event.Fields["operation"] == "git_status" {
					counts[event.Event]++
				}
			}
			if counts[want] != 1 || counts[other] != 0 {
				t.Fatalf("git_status failures = %v, want one %s and no %s", counts, want, other)
			}
		})
	}
}

func TestGitStatusProjectCancellation(t *testing.T) {
	for _, userAsked := range []bool{false, true} {
		name := "automatic"
		if userAsked {
			name = "reload"
		}
		t.Run(name, func(t *testing.T) {
			h, k := gitOrderHarness(t)
			p := h.app.project
			logger := &treeRecordingLog{}
			h.app.logSink = logger
			p.git = gitState{loaded: true, status: gitOrderStatus(p, "kept", 2)}
			completions := 0
			h.app.readGit(p, userAsked, core.AutomaticRefresh, func(root string, status *core.GitStatus) {
				completions++
				if root != p.root || status != nil {
					t.Fatalf("cancelled read reported root=%q, status=%+v", root, status)
				}
			})
			k.next(t)
			// An automatic refresh arriving during this read would normally
			// start a second request as soon as the first one completes.
			h.app.loadGit(p)
			read := p.currentGitStatusRead()
			if read == nil || !p.gitRead.pending {
				t.Fatal("expected a current status read and a queued refresh")
			}
			p.cancel()
			h.settleChain()
			if n := countFailures(logger, "git_status"); n != 0 {
				t.Fatalf("project cancellation logged %d git_status failures", n)
			}
			if completions != 1 || !read.completed || read.status != nil || p.currentGitStatusRead() != read || p.gitRead.generation != 0 {
				t.Fatalf("cancelled read restarted or did not finish once: completions=%d, flight=%+v", completions, p.gitRead)
			}
			assertGitOrder(t, p, "kept", 2)
			if p.git.err != nil || h.notified(h.app.text.Git.Failed(context.Canceled.Error())) {
				t.Fatal("project cancellation published a failed Git status")
			}
		})
	}
}

func TestGitStatusCancellationWithoutProjectCloseStillReportsFailure(t *testing.T) {
	h, k := gitOrderHarness(t)
	p := h.app.project
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	h.app.loadGit(p)
	k.next(t) <- gitStatusAnswer{err: context.Canceled}
	h.await("status failure on a live project", func() bool { return errors.Is(p.git.err, context.Canceled) })
	if !hasFailedEvent(logger, backgroundFailedEvent, "git_status") {
		t.Fatal("an independent status failure was silently dropped")
	}
}

func TestGitStatusLatestFailureIsNotReplacedByOlderSuccess(t *testing.T) {
	h, k := gitOrderHarness(t)
	p := h.app.project
	h.app.loadGit(p)
	older := k.next(t)
	h.app.reloadGit(p)
	newer := k.next(t)
	failure := errors.New("latest status failed")
	newer <- gitStatusAnswer{err: failure}
	h.await("latest failure", func() bool { return p.git.err == failure })
	older <- gitStatusAnswer{status: gitOrderStatus(p, "old", 1)}
	h.settle()
	if p.git.err != failure || !p.git.loaded {
		t.Fatalf("latest failure was replaced: %+v", p.git)
	}
}

// gitStatusContexts is gitStatusGate that also hands the test the context of each status read,
// so it can see whether a read was stopped.
type gitStatusContexts struct {
	*gitStatusGate
	contexts chan context.Context
}

func (k gitStatusContexts) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	k.contexts <- ctx
	return k.gitStatusGate.GitStatus(ctx, root)
}

// runningGitStatus starts an automatic status read of the project and returns its answer and
// the channel its context closes when the read is stopped.
func runningGitStatus(t *testing.T) (*harness, *gitStatusGate, *project, chan gitStatusAnswer, <-chan struct{}) {
	t.Helper()
	h, k := gitOrderHarness(t)
	contexts := make(chan context.Context, 4)
	h.app.kernel = gitStatusContexts{k, contexts}
	p := h.app.project
	h.app.loadGit(p)
	answer := k.next(t)
	return h, k, p, answer, (<-contexts).Done()
}

func assertGitStatusStopped(t *testing.T, stopped <-chan struct{}) {
	t.Helper()
	select {
	case <-stopped:
	default:
		t.Fatal("the running status read was not stopped")
	}
}

// Reads the observation asks for while one runs wait for it: its answer is published, and one
// read follows for what changed meanwhile. Starting a read for each change would drop every
// answer while changes keep coming faster than a read takes (#2864).
func TestGitStatusObservationReadsWaitForTheRunningRead(t *testing.T) {
	h, k := gitOrderHarness(t)
	p := h.app.project
	h.app.loadGit(p)
	running := k.next(t)
	h.app.loadGit(p)
	h.app.loadGit(p)
	running <- gitStatusAnswer{status: gitOrderStatus(p, "running", 1)}
	h.await("the running read's status", func() bool { return p.git.branch() == "running" })
	following := k.next(t)
	following <- gitStatusAnswer{status: gitOrderStatus(p, "following", 2)}
	h.await("the following read's status", func() bool { return p.git.branch() == "following" })
	select {
	case <-k.requests:
		t.Fatal("more than one read followed the running one")
	default:
	}
	h.settle()
	assertGitOrder(t, p, "following", 2)
}

// A refresh the user asks for starts at once and stops the read that runs, whose answer it
// replaces, instead of leaving its Git to run on.
func TestGitStatusReloadStopsTheRunningRead(t *testing.T) {
	h, k, p, running, stopped := runningGitStatus(t)
	h.app.reloadGit(p)
	reload := k.next(t)
	assertGitStatusStopped(t, stopped)
	reload <- gitStatusAnswer{status: gitOrderStatus(p, "reload", 2)}
	running <- gitStatusAnswer{status: gitOrderStatus(p, "running", 1)}
	h.settle()
	assertGitOrder(t, p, "reload", 2)
}

// Entering safe mode while a read runs shows safe mode at once and stops that read's Git.
func TestGitStatusSafeModeStopsTheRunningRead(t *testing.T) {
	h, _, p, running, stopped := runningGitStatus(t)
	h.app.applyProjectTrust(p, false)
	assertGitStatusStopped(t, stopped)
	running <- gitStatusAnswer{status: gitOrderStatus(p, "running", 1)}
	h.settle()
	if !p.git.safeMode {
		t.Fatalf("Git status = %+v, want safe mode", p.git)
	}
}

func TestGitStatusOperationResultInvalidatesPendingRead(t *testing.T) {
	h, k := gitOrderHarness(t)
	p := h.app.project
	h.app.loadGit(p)
	older := k.next(t)
	// Branch writes and sync operations both publish through setGit.
	h.app.setGit(p, gitState{loaded: true, status: gitOrderStatus(p, "operation", 3)}, p.gitStatusGeneration.Add(1))
	older <- gitStatusAnswer{status: gitOrderStatus(p, "old", 1)}
	h.settle()
	assertGitOrder(t, p, "operation", 3)
}

// gitDiscoveryGate is gitStatusGate with a kernel that lists the workspace's repositories, so the
// nested repository status refresh a published status starts can be seen without blocking on it.
type gitDiscoveryGate struct {
	*gitStatusGate
	nestedRoot string
}

func (k gitDiscoveryGate) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	if k.nestedRoot != "" && root == k.nestedRoot {
		return core.GitStatus{RepositoryRoot: root, Branch: "main"}, nil
	}
	return k.gitStatusGate.GitStatus(ctx, root)
}
func (gitDiscoveryGate) DiscoverWorkspaceRepositories(context.Context, string) (core.WorkspaceRepositoriesResult, error) {
	return core.WorkspaceRepositoriesResult{}, nil
}
func (gitDiscoveryGate) SelectWorkspaceRepository(context.Context, []core.WorkspaceRepository, string) (core.WorkspaceRepositorySelection, error) {
	return core.WorkspaceRepositorySelection{}, nil
}
func (gitDiscoveryGate) GroupWorkspaceChanges(context.Context, []core.WorkspaceRepositoryChanges) (core.WorkspaceChangeGroups, error) {
	return core.WorkspaceChangeGroups{}, nil
}
func (gitDiscoveryGate) MergeWorkspaceStatuses(ctx context.Context, roots, previousRoots []string, outcomes []core.WorkspaceStatusOutcome) (core.WorkspaceStatusMergePlan, error) {
	return core.NewClient().MergeWorkspaceStatuses(ctx, roots, previousRoots, outcomes)
}

func TestGitStatusBranchAndSyncInvalidatePendingRead(t *testing.T) {
	for _, operation := range []string{"branch", "sync"} {
		t.Run(operation, func(t *testing.T) {
			h, k := gitOrderHarness(t)
			h.settleChain()
			p := h.app.project
			nestedRoot := filepath.Join(p.root, "nested")
			h.app.kernel = gitDiscoveryGate{gitStatusGate: k, nestedRoot: nestedRoot}
			// A branch write publishes its status only for a project already known to be a repository.
			h.app.setGit(p, gitState{loaded: true, status: gitOrderStatus(p, "last-known", 2)}, p.gitStatusGeneration.Add(1))
			h.settleChain()
			p.nested.discovered = []core.WorkspaceRepository{
				{Path: filepath.ToSlash(p.root), ID: ".", Name: p.name, Role: core.RepositoryWorkspace},
				{Path: filepath.ToSlash(nestedRoot), ID: "nested", Name: "nested", Role: core.RepositoryNested},
			}
			p.nested.discoveredOnce = true
			p.nested.repos = []nestedRepo{{id: "nested", name: "nested", root: nestedRoot}}
			h.app.loadGit(p)
			older := k.next(t)
			if operation == "branch" {
				h.app.runBranchWrite(p, "branch_checkout", func(reason string) string { return reason },
					func(context.Context, Kernel, string) error { return nil }, func(*App, core.GitStatus) {})
			} else {
				h.app.runSyncAt(p, p.root, "git_fetch", "fetch", func(reason string) string { return reason },
					func(context.Context, Kernel, string) (func(*App), error) { return nil, nil })
			}
			afterWrite := k.next(t)
			discoverReadings := p.nested.gen
			statusReadings := p.nested.statusGen
			afterWrite <- gitStatusAnswer{status: gitOrderStatus(p, "operation", 3)}
			h.await("operation status", func() bool { return p.git.branch() == "operation" })
			// The dropped read would have refreshed the markers, the nested repository statuses, and the
			// operation state; the status that superseded it does instead without re-running discovery.
			if p.nested.statusGen == statusReadings {
				t.Fatal("the operation's status did not refresh the nested repository statuses")
			}
			if p.nested.gen != discoverReadings {
				t.Fatal("the operation's status unexpectedly re-ran repository discovery")
			}
			older <- gitStatusAnswer{status: gitOrderStatus(p, "old", 1)}
			h.settle()
			assertGitOrder(t, p, "operation", 3)
		})
	}
}

func TestGitStatusClosedProjectCannotOverwriteReopenedProject(t *testing.T) {
	h, k := gitOrderHarness(t)
	old := h.app.project
	root := old.root
	h.app.loadGit(old)
	pending := k.next(t)
	// Queue the successful result, but close the project before applying it.
	pending <- gitStatusAnswer{status: gitOrderStatus(old, "stale", 1)}
	h.app.wait()
	h.app.closeProject()
	h.await("closed project", func() bool { return h.app.project == nil })
	h.app.kernel = &testKernel{Client: core.NewClient(), status: core.GitStatus{RepositoryRoot: root, Branch: "reopened", Changes: make([]core.GitChange, 2)}}
	h.open(root)
	if h.app.project == old {
		t.Fatal("reopen reused closed project")
	}
	assertGitOrder(t, h.app.project, "reopened", 2)
}

func TestGitStatusNewReadAfterOperationReadWins(t *testing.T) {
	for _, operation := range []string{"branch", "sync"} {
		for _, latestFirst := range []bool{false, true} {
			order := "operation-first"
			if latestFirst {
				order = "latest-first"
			}
			t.Run(operation+"/"+order, func(t *testing.T) {
				h, k := gitOrderHarness(t)
				p := h.app.project
				if operation == "branch" {
					h.app.runBranchWrite(p, "branch_checkout", func(reason string) string { return reason }, func(context.Context, Kernel, string) error { return nil }, func(*App, core.GitStatus) {})
				} else {
					h.app.runSyncAt(p, p.root, "git_fetch", "fetch", func(reason string) string { return reason }, func(context.Context, Kernel, string) (func(*App), error) { return nil, nil })
				}
				operationRead := k.next(t)
				h.app.loadGit(p)
				latestRead := k.next(t)
				if latestFirst {
					latestRead <- gitStatusAnswer{status: gitOrderStatus(p, "latest", 4)}
					h.await("latest status", func() bool { return p.git.branch() == "latest" })
					operationRead <- gitStatusAnswer{status: gitOrderStatus(p, "old-operation", 1)}
				} else {
					operationRead <- gitStatusAnswer{status: gitOrderStatus(p, "old-operation", 1)}
					h.await("operation completion", func() bool { return !h.app.branch.busy && !p.log.sync.active() })
					latestRead <- gitStatusAnswer{status: gitOrderStatus(p, "latest", 4)}
				}
				h.settle()
				assertGitOrder(t, p, "latest", 4)
			})
		}
	}
}

func TestGitStatusNestedBranchReadDoesNotInvalidateProject(t *testing.T) {
	h, k := gitOrderHarness(t)
	p := h.app.project
	h.app.loadGit(p)
	projectRead := k.next(t)
	h.app.branch.repo = t.TempDir()
	h.app.runBranchWrite(p, "branch_checkout", func(reason string) string { return reason }, func(context.Context, Kernel, string) error { return nil }, func(*App, core.GitStatus) {})
	nestedRead := k.next(t)
	nestedRead <- gitStatusAnswer{status: core.GitStatus{RepositoryRoot: h.app.branch.repo, Branch: "nested"}}
	h.await("nested branch completion", func() bool { return !h.app.branch.busy })
	projectRead <- gitStatusAnswer{status: gitOrderStatus(p, "project", 2)}
	h.settle()
	assertGitOrder(t, p, "project", 2)
}

func TestGitStatusOperationReadFailureKeepsLastPublishedState(t *testing.T) {
	for _, operation := range []string{"branch", "sync"} {
		t.Run(operation, func(t *testing.T) {
			h, k := gitOrderHarness(t)
			p := h.app.project
			h.app.setGit(p, gitState{loaded: true, status: gitOrderStatus(p, "last-known", 2)}, p.gitStatusGeneration.Add(1))
			h.settle()
			h.app.loadGit(p)
			older := k.next(t)
			done := false
			if operation == "branch" {
				h.app.runBranchWrite(p, "branch_checkout", func(reason string) string { return reason }, func(context.Context, Kernel, string) error { return nil }, func(*App, core.GitStatus) { done = true })
			} else {
				h.app.runSyncAt(p, p.root, "git_fetch", "fetch", func(reason string) string { return reason }, func(context.Context, Kernel, string) (func(*App), error) { return func(*App) { done = true }, nil })
			}
			afterWrite := k.next(t)
			afterWrite <- gitStatusAnswer{err: errors.New("post-write status failed")}
			h.await("operation read failure", func() bool { return !h.app.branch.busy && !p.log.sync.active() })
			// Preserve the existing operation outcome: branch requires the status to finish;
			// sync's successful work still calls done even when its refresh failed.
			if done != (operation == "sync") {
				t.Fatalf("%s done=%v", operation, done)
			}
			older <- gitStatusAnswer{status: gitOrderStatus(p, "old", 1)}
			h.settle()
			assertGitOrder(t, p, "last-known", 2)
		})
	}
}
