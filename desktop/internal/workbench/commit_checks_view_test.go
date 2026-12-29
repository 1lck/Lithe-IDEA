package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

func commitTemplateRepository(t *testing.T) string {
	t.Helper()
	dir := newTestRepository(t)
	path := filepath.Join(t.TempDir(), "template")
	if err := os.WriteFile(path, []byte("Summary\n\nDetails\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "config", "commit.template", path)
	return dir
}

func (h *harness) openMessageHistory(cs *commitState) {
	h.t.Helper()
	h.clickNamed(h.app.text.Commit.MessageLabel)
	if handled, err := h.driver.ShortcutChord(gfx.ModifierControl, 'm'); err != nil || !handled {
		h.t.Fatalf("Ctrl+M handled=%v err=%v", handled, err)
	}
	h.await("history choices", func() bool {
		_, ok := h.findPageHit("initial")
		return ok && cs.history.open && !cs.history.loading
	})
}

func TestCommitHistoryViewTemplateAndShortcut(t *testing.T) {
	dir := commitTemplateRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openCommit(dir)
	cs := &p.commit
	h.await("initial template", func() bool { return cs.history.loaded })
	if got := cs.message(); got != "Summary\n\nDetails" {
		t.Fatalf("prefill = %q, err=%v", got, cs.history.err)
	}
	h.openMessageHistory(cs)
	h.clickNamed("initial")
	if cs.history.open || cs.message() != "initial" {
		t.Fatalf("history selection = %q, open=%v", cs.message(), cs.history.open)
	}
	h.clickNamed(h.shared("desktop.commitHistory.button"))
	h.await("template choice", func() bool { _, ok := h.findPageHit(h.shared("desktop.commitHistory.template")); return ok })
	if cs.message() != "initial" {
		t.Fatal("refresh overwrote the selected message")
	}
	h.clickNamed(h.shared("desktop.commitHistory.template"))
	if cs.message() != "Summary\n\nDetails" {
		t.Fatalf("template selection = %q", cs.message())
	}
}

func TestCommitChecksViewOptionsCancelAndCommitAnyway(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openCommit(dir)
	h.stageAll(p)
	text := h.app.text.Commit
	h.clickNamed(text.Options)
	message := h.shared("desktop.commitChecks.checkMessage")
	h.clickNamed(message)
	if !h.app.settings.SkipCommitMessageChecks {
		t.Fatal("message check did not turn off")
	}
	h.clickNamed(message)
	h.clickNamed(h.shared("desktop.commitChecks.checkTodo"))
	h.clickNamed(h.shared("desktop.commitChecks.analyzeCode"))
	if s := h.app.settings; s.SkipCommitMessageChecks || !s.CommitCheckTODO || !s.CommitAnalyzeCode {
		t.Fatal("check preferences not applied")
	}
	h.clickNamed(text.Options)
	h.clickNamed(text.MessageLabel)
	draft := strings.Repeat("x", 73)
	if err := h.driver.Type(draft); err != nil {
		t.Fatal(err)
	}
	h.sendNamed(text.Commit)
	h.await("message warning", func() bool { return p.commit.checks != nil && !p.commit.busy })
	h.clickNamed(h.shared("desktop.commitChecks.cancel"))
	if p.commit.checks != nil || p.commit.message() != draft || gitRun(t, dir, "log", "-1", "--format=%s") != "initial" {
		t.Fatal("cancel lost the draft or wrote a commit")
	}
	h.sendNamed(text.Commit)
	h.await("second message warning", func() bool { return p.commit.checks != nil && !p.commit.busy })
	h.sendNamed(h.shared("desktop.commitChecks.commitAnyway"))
	h.awaitWithin(gitTimeout, "commit after warning", func() bool { return p.commit.checks == nil && !p.commit.busy })
	if got := gitRun(t, dir, "log", "-1", "--format=%s"); got != draft {
		t.Fatalf("committed %q", got)
	}
}

func TestCommitChecksViewLinkedHistoryAndLocation(t *testing.T) {
	dir, linked := newWorktreeRepository(t)
	path := filepath.Join(linked, "draft.txt")
	if err := os.WriteFile(path, []byte("first\n// TODO: review\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, linked, "add", "draft.txt")
	h := newHarness(t, gitKernel{core.NewClient()})
	h.openWorktrees(t, dir)
	p := h.app.project
	p.commit.editor.Insert("project draft")
	h.selectWorktreeAt(t, linked)
	h.clickNamed(h.app.text.Worktrees.Changes)
	h.awaitWorktreeChanges("linked staged file", linked, stagedAs("draft.txt", true))
	cs := p.worktreeCommit(linked).state
	h.openMessageHistory(cs)
	h.clickNamed("initial")
	h.clickNamed(h.app.text.Commit.Options)
	if _, ok := h.findPageHit(h.shared("desktop.commitChecks.analyzeCode")); ok {
		t.Fatal("project diagnostics offered for a linked worktree")
	}
	h.clickNamed(h.shared("desktop.commitChecks.checkTodo"))
	h.clickNamed(h.app.text.Commit.Options)
	h.sendNamed(h.app.text.Commit.Commit)
	h.await("linked TODO", func() bool { _, ok := h.findPageHit("draft.txt:2"); return ok })
	h.sendNamed("draft.txt:2")
	h.await("linked document", func() bool {
		d := p.docs.byPath(path)
		if d == nil {
			return false
		}
		line, _ := d.view.Caret()
		return line == 1 // Caret is zero-based, the report shows line 2.
	})
	if cs.checks != nil || cs.message() != "initial" || p.commit.message() != "project draft" {
		t.Fatal("navigation changed the drafts or left the report open")
	}
}
