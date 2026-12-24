package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

type rollbackPlanToggleFailKernel struct {
	gitKernel
	failDeleteAdded bool
}

func (k *rollbackPlanToggleFailKernel) GitRollbackPlan(ctx context.Context, changes []core.GitChange, deleteAdded bool) ([]core.GitRollbackStep, error) {
	if k.failDeleteAdded && deleteAdded {
		return nil, &core.Error{Command: "git.rollbackPlan", Code: core.CodeInvalidRequest, Message: "plan rejected"}
	}
	return k.gitKernel.GitRollbackPlan(ctx, changes, deleteAdded)
}

type rollbackRenameRaceKernel struct {
	gitKernel
	onPrepared func()
}

func (k *rollbackRenameRaceKernel) GitRollbackPrepare(ctx context.Context, root string, changes []core.GitChange, deleteAdded bool) ([]core.GitRollbackStep, error) {
	steps, err := k.gitKernel.GitRollbackPrepare(ctx, root, changes, deleteAdded)
	if err == nil && k.onPrepared != nil {
		k.onPrepared()
	}
	return steps, err
}

func TestRollbackPlanUntrackedDisablesConfirmUntilDeleteAdded(t *testing.T) {
	t.Run("click toggles checkbox and enables confirm", func(t *testing.T) {
		dir := newTestRepository(t)
		untrackedPath := filepath.Join(dir, "loose.txt")
		if err := os.WriteFile(untrackedPath, []byte("keep me\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
		p := h.openCommit(dir)
		lang := h.app.language()
		confirmLabel := i18n.Shared(lang, "git.rollback.confirm")
		deleteAddedLabel := i18n.Shared(lang, "git.rollback.deleteAdded")
		hint := i18n.Shared(lang, "desktop.gitReview.rollbackNoSteps")
		rollbackDone := i18n.Shared(lang, "desktop.gitReview.rollbackDone")

		h.app.post(func(a *App) {
			a.openRollback(p, []core.GitChange{changeNamed(t, p, "loose.txt")})
		})
		pumpBusyFrame(t, h)
		if !p.review.rollback.open || !p.review.rollback.planned || len(p.review.rollback.plannedSteps) != 0 {
			t.Fatalf("rollback state = %+v, want open planned empty steps", p.review.rollback)
		}
		if hit := h.pageHit(confirmLabel); !hit.Disabled {
			t.Fatalf("confirm button %q disabled = false for untracked-only rollback with deleteAdded=false, want true", confirmLabel)
		}
		if !h.shows(hint) {
			t.Fatalf("expected no-steps hint %q to be shown", hint)
		}

		h.app.runRollback(p)
		h.settle()
		if !p.review.rollback.open {
			t.Fatal("runRollback closed dialog when planned steps were empty")
		}
		for _, n := range h.app.notifications.list {
			if n.text == rollbackDone {
				t.Fatalf("unexpected rollbackDone notification: %+v", n)
			}
		}

		h.sendClick(center(h.pageHit(deleteAddedLabel).Bounds))
		pumpBusyFrame(t, h)
		if !p.review.rollback.deleteAdded || !p.review.rollback.plannedDeleteAdded || len(p.review.rollback.plannedSteps) != 1 {
			t.Fatalf("rollback state after checking deleteAdded = %+v, want deleteAdded=true with 1 step", p.review.rollback)
		}
		if h.shows(hint) {
			t.Fatalf("expected no-steps hint %q hidden after checking deleteAdded", hint)
		}
		if hit := h.pageHit(confirmLabel); hit.Disabled {
			t.Fatalf("confirm button %q stayed disabled after checking deleteAdded", confirmLabel)
		}
		h.sendClick(center(h.pageHit(confirmLabel).Bounds))
		h.settleUntil("untracked rollback completes", func() bool { return !p.review.rollback.busy && !p.review.rollback.open })
		if _, err := os.Stat(untrackedPath); !os.IsNotExist(err) {
			t.Fatalf("loose.txt still exists after confirmed deleteAdded rollback: err=%v", err)
		}
	})

	t.Run("keyboard space toggles deleteAdded and refreshes plan", func(t *testing.T) {
		dir := newTestRepository(t)
		untrackedPath := filepath.Join(dir, "loose.txt")
		if err := os.WriteFile(untrackedPath, []byte("keep me\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
		p := h.openCommit(dir)
		lang := h.app.language()
		confirmLabel := i18n.Shared(lang, "git.rollback.confirm")
		deleteAddedLabel := i18n.Shared(lang, "git.rollback.deleteAdded")

		h.app.post(func(a *App) {
			a.openRollback(p, []core.GitChange{changeNamed(t, p, "loose.txt")})
		})
		pumpBusyFrame(t, h)
		// Focus the checkbox with Tab/click then toggle via Space.
		h.sendClick(center(h.pageHit(deleteAddedLabel).Bounds))
		pumpBusyFrame(t, h)
		if !p.review.rollback.deleteAdded {
			t.Fatal("deleteAdded did not turn true on initial click")
		}
		if err := h.driver.Key(gfx.KeySpace, 0); err != nil {
			t.Fatalf("press Space on deleteAdded checkbox: %v", err)
		}
		pumpBusyFrame(t, h)
		if p.review.rollback.deleteAdded || len(p.review.rollback.plannedSteps) != 0 {
			t.Fatalf("after Space toggle rollback = %+v, want deleteAdded=false and 0 planned steps", p.review.rollback)
		}
		if hit := h.pageHit(confirmLabel); !hit.Disabled {
			t.Fatalf("confirm button %q disabled = false after Space uncheck, want true", confirmLabel)
		}
	})
}

func TestRollbackPlanStagedAdditionKeepsConfirmEnabled(t *testing.T) {
	dir := newTestRepository(t)
	addedPath := filepath.Join(dir, "added.txt")
	if err := os.WriteFile(addedPath, []byte("new file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "added.txt")
	h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
	p := h.openCommit(dir)
	lang := h.app.language()
	confirmLabel := i18n.Shared(lang, "git.rollback.confirm")
	hint := i18n.Shared(lang, "desktop.gitReview.rollbackNoSteps")

	h.app.post(func(a *App) {
		a.openRollback(p, []core.GitChange{changeNamed(t, p, "added.txt")})
	})
	pumpBusyFrame(t, h)
	if len(p.review.rollback.plannedSteps) != 1 || p.review.rollback.plannedSteps[0].Operation != "unstage" {
		t.Fatalf("plannedSteps = %+v, want single unstage step", p.review.rollback.plannedSteps)
	}
	if h.shows(hint) {
		t.Fatalf("unexpected no-steps hint %q for staged addition", hint)
	}
	if hit := h.pageHit(confirmLabel); hit.Disabled {
		t.Fatalf("confirm button disabled for staged addition")
	}
	h.sendClick(center(h.pageHit(confirmLabel).Bounds))
	h.settleUntil("unstage rollback completes", func() bool { return !p.review.rollback.busy && !p.review.rollback.open })
	if got := gitRun(t, dir, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("staged diff after rollback = %q, want empty", got)
	}
	body, err := os.ReadFile(addedPath)
	if err != nil || string(body) != "new file\n" {
		t.Fatalf("added.txt = (%q, %v), want preserved content", string(body), err)
	}
}

func TestRollbackPlanRejectsInvalidSelectionBeforeOpening(t *testing.T) {
	dir := newTestRepository(t)
	logger := &treeRecordingLog{}
	h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })
	p := h.openCommit(dir)

	linkedRoot := filepath.Join(t.TempDir(), "linked")
	linkedChange := core.GitChange{Path: "linked.txt", Status: " M", Worktree: true, CanToggleStaging: true}
	h.app.openRollbackIn(p, linkedRoot, []core.GitChange{linkedChange})
	if !p.review.rollback.open || p.review.rollback.root != linkedRoot || p.review.rollback.console {
		t.Fatalf("initial linked rollback = %+v, want open linked dialog", p.review.rollback)
	}

	cases := []struct {
		name    string
		changes []core.GitChange
	}{
		{
			name:    "rename missing originalPath",
			changes: []core.GitChange{{Path: "new.txt", Status: "R "}},
		},
		{
			name: "overlapping rename source and sibling change",
			changes: []core.GitChange{
				{Path: "new.txt", OriginalPath: "old.txt", Status: "R "},
				{Path: "old.txt", Status: " M"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			beforeFailed := failedOpCount(logger, "git_rollback_plan")
			beforeToasts := errorNotificationCount(h.app)
			h.app.openRollback(p, tc.changes)
			if !p.review.rollback.open || p.review.rollback.root != linkedRoot || p.review.rollback.console ||
				len(p.review.rollback.changes) != 1 || p.review.rollback.changes[0].Path != linkedChange.Path {
				t.Fatalf("invalid openRollback mutated existing dialog: %+v", p.review.rollback)
			}
			if got := failedOpCount(logger, "git_rollback_plan") - beforeFailed; got != 1 {
				t.Fatalf("operation_failed(git_rollback_plan) delta = %d, want 1 (%+v)", got, loggedEvents(logger, operationFailedEvent))
			}
			if got := errorNotificationCount(h.app) - beforeToasts; got != 1 {
				t.Fatalf("ToastError delta = %d, want 1", got)
			}
		})
	}

	h.app.closeRollbackDialog(p)
	h.app.openRollback(p, []core.GitChange{{Path: "new.txt", Status: "R "}})
	if p.review.rollback.open {
		t.Fatalf("invalid openRollback opened dialog: %+v", p.review.rollback)
	}
	if status := gitRun(t, dir, "status", "--porcelain"); !strings.Contains(status, "changed.txt") {
		t.Fatalf("expected repo untouched, status=%q", status)
	}
}

func TestRollbackPlanToggleFailureKeepsPreviousChoice(t *testing.T) {
	dir := newTestRepository(t)
	if err := os.WriteFile(filepath.Join(dir, "loose.txt"), []byte("keep me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	logger := &treeRecordingLog{}
	kernel := &rollbackPlanToggleFailKernel{gitKernel: gitKernel{Client: core.NewClient()}, failDeleteAdded: true}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })
	p := h.openCommit(dir)

	h.app.openRollback(p, []core.GitChange{changeNamed(t, p, "loose.txt")})
	if !p.review.rollback.open || p.review.rollback.deleteAdded || len(p.review.rollback.plannedSteps) != 0 {
		t.Fatalf("initial rollback state = %+v, want open deleteAdded=false empty steps", p.review.rollback)
	}

	beforeFailed := failedOpCount(logger, "git_rollback_plan")
	beforeToasts := errorNotificationCount(h.app)
	h.app.setRollbackDeleteAdded(p, true)
	if p.review.rollback.deleteAdded || p.review.rollback.plannedDeleteAdded || len(p.review.rollback.plannedSteps) != 0 {
		t.Fatalf("failed setRollbackDeleteAdded mutated state: %+v", p.review.rollback)
	}
	if got := failedOpCount(logger, "git_rollback_plan") - beforeFailed; got != 1 {
		t.Fatalf("operation_failed(git_rollback_plan) delta = %d, want 1", got)
	}
	if got := errorNotificationCount(h.app) - beforeToasts; got != 1 {
		t.Fatalf("ToastError delta = %d, want 1", got)
	}
}

func TestRollbackPlanStagedRenamePreservesRenameSourcesGuard(t *testing.T) {
	dir := newTestRepository(t)
	oldPath := filepath.Join(dir, "old.txt")
	if err := os.WriteFile(oldPath, []byte("original\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "old.txt")
	gitRun(t, dir, "commit", "-qm", "add old")
	if err := os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte("old.txt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "mv", "old.txt", "new.txt")

	var writeErr error
	kernel := &rollbackRenameRaceKernel{
		gitKernel: gitKernel{Client: core.NewClient()},
		onPrepared: func() {
			writeErr = os.WriteFile(oldPath, []byte("ignored replacement\n"), 0o600)
		},
	}
	logger := &treeRecordingLog{}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })
	p := h.openCommit(dir)

	rename := changeNamed(t, p, "new.txt")
	h.app.openRollback(p, []core.GitChange{rename})
	if len(p.review.rollback.plannedSteps) != 1 || !slices.Equal(p.review.rollback.plannedSteps[0].RenameSources, []string{"old.txt"}) {
		t.Fatalf("plannedSteps = %+v, want renameSources=[old.txt]", p.review.rollback.plannedSteps)
	}
	h.app.runRollback(p)
	h.settleUntil("rename rollback finishes", func() bool { return !p.review.rollback.busy && !p.review.rollback.open })
	if writeErr != nil {
		t.Fatalf("inject ignored replacement: %v", writeErr)
	}
	got, err := os.ReadFile(oldPath)
	if err != nil {
		t.Fatalf("read old.txt: %v", err)
	}
	if string(got) != "ignored replacement\n" {
		t.Fatalf("old.txt = %q, want %q preserved", string(got), "ignored replacement\n")
	}
	if gotFailed := failedOpCount(logger, "git_rollback"); gotFailed != 1 {
		t.Fatalf("operation_failed(git_rollback) = %d, want 1", gotFailed)
	}
	if len(h.app.notifications.list) == 0 || !strings.Contains(h.app.notifications.list[0].text, "GIT_ROLLBACK_STALE_SELECTION") {
		t.Fatalf("notifications = %+v, want leading GIT_ROLLBACK_STALE_SELECTION", h.app.notifications.list)
	}
}
