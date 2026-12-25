package workbench

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// A later reload must not record its before-text while the earlier reload is still writing
// that same text as its result. Core keeps the first of two consecutive identical snapshots.
func TestLocalHistoryWritesFinishInObservationOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &project{root: "project", ctx: t.Context()}
		a := &App{project: p, store: store.At(t.TempDir()), kernel: &testKernel{Client: core.NewClient()}}
		a.chat = a.newAgentChat()
		release := make(chan struct{})
		a.localHistoryJob(p, func(ctx context.Context, _ localHistoryKernel, _, _ string, _ core.HistoryPolicy) error {
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		secondRan := false
		a.localHistoryJob(p, func(context.Context, localHistoryKernel, string, string, core.HistoryPolicy) error {
			secondRan = true
			return nil
		})
		synctest.Wait()
		if secondRan {
			t.Error("the second history write ran before the first finished")
		}
		close(release)
		synctest.Wait()
		if !secondRan {
			t.Error("the second history write waited for a window callback")
		}
		a.drain()
		if p.tree.pendingWrites != 0 {
			t.Fatalf("pending history writes = %d", p.tree.pendingWrites)
		}
	})
}

// TestLocalHistoryNamesTheUserForARollbackInLithe rolls back an open, unchanged file: the
// reload that follows names the user, who ran the rollback, and a later change on disk still
// names an external program.
func TestLocalHistoryNamesTheUserForARollbackInLithe(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	path := filepath.Join(dir, "changed.txt")
	h.app.openFile(p, path)
	h.settle()
	d := p.docs.byPath(path)
	if d == nil || d.dirty() {
		t.Fatalf("the file did not open clean: %+v", d)
	}
	h.app.openRollback(p, []core.GitChange{changeOf(t, p, "changed.txt")})
	h.app.post(func(*App) {})
	h.settle()
	h.app.runRollback(p)
	h.settleChain()
	awaitDocumentState(t, h, func() bool { data, _ := d.view.Text(); return string(data) == "first\n" })
	actors := awaitHistoryActors(t, h, p.root, "changed.txt", "externalChange", "first\n")
	if got := actors["first\n"]; got == nil || got.Kind != core.HistoryActorUser {
		t.Fatalf("the text the rollback put back was caused by %+v, want the user", got)
	}

	if err := os.WriteFile(path, []byte("outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { data, _ := d.view.Text(); return string(data) == "outside\n" })
	actors = awaitHistoryActors(t, h, p.root, "changed.txt", "externalChange", "outside\n")
	if got := actors["outside\n"]; got == nil || got.Kind != core.HistoryActorExternalProgram {
		t.Fatalf("a change made outside Lithe was caused by %+v, want an external program", got)
	}
	if len(p.docs.hostWrites.written) != 0 || p.docs.hostWrites.running != 0 {
		t.Fatalf("host writes left behind: %+v", p.docs.hostWrites)
	}
}

// TestLocalHistoryTellsAnOperationsWriteFromAnotherPrograms has another program change an open
// file while an operation of Lithe runs, then the operation write it: the reload of the other
// program's text, seen while the operation ran, names an external program, and the reload of
// the bytes the operation left names the user.
func TestLocalHistoryTellsAnOperationsWriteFromAnotherPrograms(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root, d := openNote(t, h, "alpha")
	p := h.app.project
	release := make(chan struct{})
	cancel := h.app.backgroundHostWrite(p, 10*time.Second, func(ctx context.Context) func(*App) {
		select {
		case <-release:
		case <-ctx.Done():
			return nil
		}
		if err := os.WriteFile(d.path, []byte("lithe"), 0o600); err != nil {
			t.Error(err)
		}
		return nil
	})
	defer cancel()
	if err := os.WriteFile(d.path, []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { data, _ := d.view.Text(); return string(data) == "other" })
	if len(p.docs.hostWrites.deferred) != 1 {
		t.Fatalf("the reload during the operation was not held back: %+v", p.docs.hostWrites)
	}
	close(release)
	awaitDocumentState(t, h, func() bool { data, _ := d.view.Text(); return string(data) == "lithe" })
	actors := awaitHistoryActors(t, h, root, "note.txt", "externalChange", "other", "lithe")
	if got := actors["other"]; got == nil || got.Kind != core.HistoryActorExternalProgram {
		t.Fatalf("the other program's text was caused by %+v, want an external program", got)
	}
	if got := actors["lithe"]; got == nil || got.Kind != core.HistoryActorUser {
		t.Fatalf("the operation's text was caused by %+v, want the user", got)
	}
}
