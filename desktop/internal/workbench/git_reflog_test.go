package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestReflogFindsACommitLostToAReset drives the Reflog dialog against a real repository: a hard
// reset leaves a commit that only the reflog keeps, the dialog marks it, the filter keeps only
// it, and New Branch and Reset open their dialogs on its commit.
func TestReflogFindsACommitLostToAReset(t *testing.T) {
	requireTestGit(t)
	dir := newTestRepository(t)
	gitRun(t, dir, "checkout", "--", "changed.txt")
	commitFile(t, dir, "kept.txt", "kept")
	commitFile(t, dir, "lost.txt", "lost")
	lost := gitRun(t, dir, "rev-parse", "HEAD")
	gitRun(t, dir, "reset", "-q", "--hard", "HEAD~1")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	s := &p.reflog
	if !h.app.canOpenGitReflog(p) {
		t.Fatal("the dialog cannot be opened on a repository")
	}
	h.app.openGitReflog(p, surfacePalette)
	h.await("the reflog read", func() bool { return !s.loading })
	h.settle()
	if !s.open || s.loadErr != "" || len(s.reflog.Entries) < 3 {
		t.Fatalf("dialog opened with %+v, %q", s.reflog, s.loadErr)
	}
	if got := s.reflog.Entries[0]; got.Action != "reset" || !got.Referenced {
		t.Fatalf("newest entry = %+v, want the referenced reset", got)
	}
	if got := s.reflog.Entries[1]; got.OID != lost || got.Subject != "lost" || got.Referenced {
		t.Fatalf("second entry = %+v, want the lost commit", got)
	}
	if s.lostCount() != 1 {
		t.Fatalf("lost count = %d, want 1", s.lostCount())
	}

	s.selected = 0
	s.lostOnly = true
	h.settle()
	if shown := s.visible(); len(shown) != 1 || s.reflog.Entries[shown[0]].OID != lost {
		t.Fatalf("lost only shows %v", shown)
	}
	if _, ok := s.selectedEntry(); ok {
		t.Fatal("an entry the filter hides is still chosen")
	}

	s.selected = 1
	entry, ok := s.selectedEntry()
	if !ok {
		t.Fatal("the lost commit is not chosen")
	}
	h.app.loadGitReflog(p)
	h.await("the reflog read again", func() bool { return !s.loading })
	if s.selected != 1 {
		t.Fatalf("refresh chose %d, want the lost commit kept chosen", s.selected)
	}

	h.app.runGitReflogAction(p, entry, gitReflogNewBranch)
	h.settle()
	if s.open {
		t.Fatal("the dialog stayed open after New Branch")
	}
	if b := &h.app.branch; b.dialog != branchDialogCreate || b.target.FullName != lost {
		t.Fatalf("New Branch opened %v on %q, want the create dialog on %s", b.dialog, b.target.FullName, lost)
	}
	h.app.leaveBranches()

	h.app.openGitReflog(p, surfacePalette)
	h.await("the reflog read for reset", func() bool { return !s.loading })
	h.app.runGitReflogAction(p, entry, gitReflogReset)
	if r := p.gitHistory.reset; !r.open || r.revision != lost || r.root != s.root {
		t.Fatalf("reset dialog = %+v, want it open on %s", r, lost)
	}
}
