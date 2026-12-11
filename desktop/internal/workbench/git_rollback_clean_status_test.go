package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type rollbackStatusGate struct {
	sampled chan core.GitStatus
	done    chan (<-chan struct{})
	release func()
}

func holdTwoRollbackStatuses(k *rollbackDiffKernel, newerError error) (rollbackStatusGate, rollbackStatusGate) {
	firstRelease, secondRelease := make(chan struct{}), make(chan struct{})
	first := rollbackStatusGate{make(chan core.GitStatus, 1), make(chan (<-chan struct{}), 1), sync.OnceFunc(func() { close(firstRelease) })}
	second := rollbackStatusGate{make(chan core.GitStatus, 1), make(chan (<-chan struct{}), 1), sync.OnceFunc(func() { close(secondRelease) })}
	var reads atomic.Int32
	k.readStatus = func(ctx context.Context, root string) (core.GitStatus, error) {
		read := reads.Add(1)
		status, err := k.Client.GitStatus(ctx, root)
		if err != nil || read > 2 {
			return status, err
		}
		gate, release := first, firstRelease
		if read == 2 {
			gate, release = second, secondRelease
		}
		gate.done <- ctx.Done()
		gate.sampled <- status
		select {
		case <-release:
		case <-ctx.Done():
			return core.GitStatus{}, ctx.Err()
		}
		if read == 2 && newerError != nil {
			return core.GitStatus{}, newerError
		}
		return status, nil
	}
	return first, second
}

func (g rollbackStatusGate) waitUntilPosted(t *testing.T, h *harness) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	select {
	case done := <-g.done:
		// App.background cancels the request context after it posts the result.
		select {
		case <-done:
			if err := h.driver.Pump(); err != nil {
				t.Fatalf("applying the posted Git status: %v", err)
			}
		case <-ctx.Done():
			t.Fatal("the released Git status did not finish")
		}
	case <-ctx.Done():
		t.Fatal("no Git status request context")
	}
}

func TestFileGitMenuDiffRollbackUsesSupersedingCleanStatus(t *testing.T) {
	for _, order := range []string{"newer-first", "older-first", "newer-error"} {
		t.Run(order, func(t *testing.T) {
			h := newHarness(t, &rollbackDiffKernel{gitKernel: gitKernel{Client: core.NewClient()}})
			checkSupersedingCleanRollback(t, h, false, order, nil)
		})
	}
}

func TestWorktreeRollbackUsesSupersedingCleanStatus(t *testing.T) {
	for _, order := range []string{"newer-first", "older-first", "newer-error"} {
		t.Run(order, func(t *testing.T) {
			h := newHarness(t, &rollbackDiffKernel{gitKernel: gitKernel{Client: core.NewClient()}})
			checkSupersedingCleanRollback(t, h, true, order, nil)
		})
	}
}

func checkSupersedingCleanRollback(t *testing.T, h *harness, linked bool, order string, capture func(string)) {
	t.Helper()
	k := h.app.kernel.(*rollbackDiffKernel)
	var readErr error
	if order == "newer-error" {
		readErr = errors.New("test superseding status failed")
	}
	first, second := holdTwoRollbackStatuses(k, readErr)
	defer first.release()
	defer second.release()

	var p *project
	var d *diffTab
	var root string
	file, restoredText := rollbackDiffPath, "before f.txt\n"
	if linked {
		main, worktree := newWorktreeRepository(t)
		root, file, restoredText = worktree, "changed.txt", "first\n"
		k.statusRoot = root
		if err := os.WriteFile(filepath.Join(root, file), []byte("linked first edit\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.openWorktrees(t, main)
		p = h.app.project
		h.selectWorktreeAt(t, root)
		h.clickNamed(h.app.text.Worktrees.Changes)
		c := h.awaitWorktreeChanges("linked first edit", root, stagedAs(file, false))
		d = h.app.openDiffIn(p, root, c[0], surfaceButton)
		if d == nil {
			t.Fatal("no Diff for the linked change")
		}
		h.await("linked Diff to load", func() bool { return !d.loading })
	} else {
		var alias string
		root, alias = newFileMenuRollbackRepository(t)
		k.statusRoot = alias
		p, d = openFileMenuRollbackDiff(t, h, root, alias)
	}
	h.app.closeGitObservation(p)
	h.settle()
	initialGen := d.gen
	if d.err != "" || d.differences() != 1 {
		t.Fatalf("initial Diff: differences=%d, error=%q", d.differences(), d.err)
	}
	if linked {
		h.rightClickNamed(file)
		h.clickNamed(h.shared("git.rollback"))
		if p.review.rollback.root != root {
			t.Fatalf("rollback targets %q, want %q", p.review.rollback.root, root)
		}
	} else {
		openFileMenuRollback(h)
	}
	confirmRollbackUntilStatus(t, h, p, first.sampled)
	if linked {
		h.app.loadWorktreeChanges(p, root)
	} else {
		// A reload replaces the held read; an automatic read would wait for it (loadGit).
		h.app.reloadGit(p)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	select {
	case status := <-second.sampled:
		if status.RepositoryRoot == "" || status.Branch == "" || status.Changes == nil || len(status.Changes) != 0 {
			t.Fatalf("the newer post-restore read is not a complete clean snapshot: %+v", status)
		}
	case <-ctx.Done():
		t.Fatal("the newer Git status was not sampled")
	}

	if order == "newer-first" {
		second.release()
		second.waitUntilPosted(t, h)
		if linked {
			h.awaitWorktreeChanges("the newer clean linked Changes to publish", root, func(c []core.GitChange) bool { return len(c) == 0 })
		} else {
			h.await("the newer clean project status to publish", func() bool {
				return p.git.isRepository() && len(p.git.status.Changes) == 0
			})
		}
		first.release()
	} else {
		first.release()
		first.waitUntilPosted(t, h)
		if d.gen != initialGen || k.blockReads.Load() != 0 {
			t.Error("the original Diff loaded before the newer status arrived")
		}
		second.release()
	}
	h.await("the original Diff to refresh", func() bool { return d.gen > initialGen && !d.loading })
	h.settleChain()
	if capture != nil {
		capture("after-clean-status")
	}

	expectTreeFileBytes(t, root, file, restoredText)
	head := gitRun(t, root, "rev-parse", "HEAD:"+file)
	index := gitRun(t, root, "rev-parse", ":"+file)
	disk := gitRun(t, root, "hash-object", "--", file)
	if index != head || disk != head || gitRun(t, root, "status", "--short") != "" {
		t.Errorf("rollback bytes HEAD=%s, index=%s, disk=%s; want a clean checkout", head, index, disk)
	}
	empty := h.shows(h.shared("git.diff.noDifferences"))
	t.Logf("%s: Diff %d generation=%d->%d, differences=%d, empty=%v, error=%q, block reads=%d; HEAD=%s index=%s disk=%s",
		order, d.id, initialGen, d.gen, d.differences(), empty, d.err, k.blockReads.Load(), head, index, disk)
	if p.selectedDiff(p.docs.group) != d || len(p.diffs.list) != 1 || d.gen != initialGen+1 {
		t.Error("expected exactly one refresh of the original Diff")
	}
	if readErr != nil {
		if k.blockReads.Load() != 1 {
			t.Error("a failed newer status did not fall back to the normal Diff read")
		}
		if linked {
			if p.worktrees.changes[root].err != readErr {
				t.Error("the linked Changes error was lost")
			}
		} else if !h.shows(readErr.Error()) {
			t.Error("the project status error was lost")
		}
	} else if d.err != "" || d.differences() != 0 || !empty || k.blockReads.Load() != 0 {
		t.Error("the original Diff did not show a clean rollback")
	}
}

func TestRollbackStatusRejectsOtherSources(t *testing.T) {
	for _, mode := range []string{"before-write", "other-checkout", "other-session", "revoked", "retrusted"} {
		t.Run(mode, func(t *testing.T) {
			a, p := &App{}, &project{}
			p.trust.codeAllowed.Store(true)
			status := core.GitStatus{RepositoryRoot: ".", Branch: "main", Changes: []core.GitChange{}}
			previous := p.newGitStatusRead("checkout")
			previous.generation = p.gitStatusGeneration.Add(1)
			p.gitStatusRead = &previous
			a.finishGitStatusRead(p, &previous, &status, p.currentGitStatusRead, nil)
			p.git = gitState{loaded: true, status: status}

			rollback := p.newGitStatusRead("checkout")
			rollback.generation = p.gitStatusGeneration.Add(1)
			if mode != "before-write" {
				next := p.newGitStatusRead("checkout")
				next.generation = p.gitStatusGeneration.Add(1)
				p.gitStatusRead = &next
				switch mode {
				case "other-checkout":
					next.root = "other-checkout"
				case "other-session":
					next.session = "other-session"
				case "revoked":
					p.trust.codeAllowed.Store(false)
				case "retrusted":
					p.trust.revision++
				}
				a.finishGitStatusRead(p, &next, &status, p.currentGitStatusRead, nil)
			}
			calls := 0
			a.finishGitStatusRead(p, &rollback, nil, p.currentGitStatusRead, func(root string, result *core.GitStatus) {
				calls++
				if root != "checkout" || result != nil {
					t.Errorf("completion used %q, %+v", root, result)
				}
			})
			if calls != 1 {
				t.Fatalf("completion ran %d times, want one", calls)
			}
		})
	}
}

func TestRollbackStatusWaitCompletesOnce(t *testing.T) {
	for _, published := range []bool{false, true} {
		name := "pending-replacement"
		if published {
			name = "published-replacement"
		}
		t.Run(name, func(t *testing.T) {
			a, p := &App{}, &project{}
			p.trust.codeAllowed.Store(true)
			request := func() *gitStatusRead {
				read := p.newGitStatusRead("checkout")
				read.generation = p.gitStatusGeneration.Add(1)
				p.gitStatusRead = &read
				return &read
			}
			rollback, joined := request(), request()
			status := core.GitStatus{RepositoryRoot: ".", Branch: "main", Changes: []core.GitChange{}}
			var want *core.GitStatus
			if published {
				want = &status
			}
			origin := operation{id: "rollback"}
			a.op = origin
			calls := 0
			a.finishGitStatusRead(p, rollback, nil, p.currentGitStatusRead, func(root string, result *core.GitStatus) {
				calls++
				if root != "checkout" || result != want || a.op != origin {
					t.Errorf("completion used %q, %+v under operation %+v", root, result, a.op)
				}
			})
			if calls != 0 {
				t.Fatal("completion ran before the joined read finished")
			}
			a.op = operation{id: "refresh"}
			replacement := request()
			if published {
				a.finishGitStatusRead(p, replacement, &status, p.currentGitStatusRead, nil)
			}
			a.finishGitStatusRead(p, joined, nil, p.currentGitStatusRead, nil)
			if calls != 1 {
				t.Fatalf("completion ran %d times after its joined read, want one", calls)
			}
			if !published {
				a.finishGitStatusRead(p, replacement, &status, p.currentGitStatusRead, nil)
			}
			if calls != 1 || a.op.id != "refresh" {
				t.Errorf("completion ran %d times, current operation=%+v", calls, a.op)
			}
		})
	}
}
