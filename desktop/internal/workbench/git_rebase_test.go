package workbench

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

type stubRebaseKernel struct {
	*testKernel
	previewFn     func(ctx context.Context, root, base string) (core.RebasePreview, error)
	planPreviewFn func(ctx context.Context, commits []core.RebaseCommit, steps []core.RebaseStep) (core.RebasePlanPreview, error)
	startFn       func(ctx context.Context, root string, preview core.RebasePreview, steps []core.RebaseStep) (*core.RebaseSession, error)
	sessionFn     func(ctx context.Context, root string) (*core.RebaseSession, error)
	controlFn     func(ctx context.Context, root string, session core.RebaseSession, action, amendMessage, expectedHead string) (*core.RebaseSession, error)
}

func (k *stubRebaseKernel) GitRebasePreview(ctx context.Context, root, base string) (core.RebasePreview, error) {
	if k.previewFn != nil {
		return k.previewFn(ctx, root, base)
	}
	return core.RebasePreview{}, nil
}

func (k *stubRebaseKernel) GitRebasePlanPreview(ctx context.Context, commits []core.RebaseCommit, steps []core.RebaseStep) (core.RebasePlanPreview, error) {
	if k.planPreviewFn != nil {
		return k.planPreviewFn(ctx, commits, steps)
	}
	return k.testKernel.Client.GitRebasePlanPreview(ctx, commits, steps)
}

func (k *stubRebaseKernel) GitRebaseStart(ctx context.Context, root string, preview core.RebasePreview, steps []core.RebaseStep) (*core.RebaseSession, error) {
	if k.startFn != nil {
		return k.startFn(ctx, root, preview, steps)
	}
	return nil, nil
}

func (k *stubRebaseKernel) GitRebaseSession(ctx context.Context, root string) (*core.RebaseSession, error) {
	if k.sessionFn != nil {
		return k.sessionFn(ctx, root)
	}
	return nil, nil
}

func (k *stubRebaseKernel) GitRebaseControl(ctx context.Context, root string, session core.RebaseSession, action, amendMessage, expectedHead string) (*core.RebaseSession, error) {
	if k.controlFn != nil {
		return k.controlFn(ctx, root, session, action, amendMessage, expectedHead)
	}
	return nil, nil
}

func TestOpenRebaseAmendOpensDialogAndClosesOnCancelOrConfirm(t *testing.T) {
	var gotAction, gotMessage, gotHead string
	kernel := &stubRebaseKernel{
		testKernel: &testKernel{},
		controlFn: func(_ context.Context, _ string, _ core.RebaseSession, action, amendMessage, expectedHead string) (*core.RebaseSession, error) {
			gotAction, gotMessage, gotHead = action, amendMessage, expectedHead
			return &core.RebaseSession{Status: "completed"}, nil
		},
	}
	h := newHarness(t, kernel)
	h.app.openProject(t.TempDir())
	p := h.app.project

	head := "abc1234"
	msg := "original commit message"
	p.rebase.session = &core.RebaseSession{
		Status:         "edit",
		Head:           &head,
		CurrentMessage: &msg,
		CanContinue:    true,
		CanAbort:       true,
	}

	h.app.openRebaseAmend(p)
	if !p.rebase.open {
		t.Fatal("openRebaseAmend left rebase dialog closed")
	}
	if p.rebase.editMode != rebaseEditAmend {
		t.Fatalf("editMode = %d, want rebaseEditAmend", p.rebase.editMode)
	}
	if got := p.rebase.message.Text(); got != msg {
		t.Fatalf("message = %q, want %q", got, msg)
	}

	h.app.cancelRebaseMessage(p)
	if p.rebase.open || p.rebase.editMode != rebaseEditNone {
		t.Fatalf("after cancel: open=%v editMode=%d, want false and rebaseEditNone", p.rebase.open, p.rebase.editMode)
	}

	h.app.openRebaseAmend(p)
	p.rebase.message.SetText("amended commit message")
	h.app.confirmRebaseMessage(p)
	h.settle()
	if p.rebase.open || p.rebase.editMode != rebaseEditNone {
		t.Fatalf("after confirm: open=%v editMode=%d, want false and rebaseEditNone", p.rebase.open, p.rebase.editMode)
	}
	if gotAction != "continue" || gotMessage != "amended commit message" || gotHead != head {
		t.Fatalf("control call = (%q, %q, %q), want (continue, amended commit message, %q)", gotAction, gotMessage, gotHead, head)
	}
}

func TestLoadRebaseSessionDropsStaleResponseAfterControl(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce, releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	kernel := &stubRebaseKernel{
		testKernel: &testKernel{},
		sessionFn: func(ctx context.Context, _ string) (*core.RebaseSession, error) {
			startOnce.Do(func() { close(started) })
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return &core.RebaseSession{Status: "edit"}, nil
		},
		controlFn: func(_ context.Context, _ string, _ core.RebaseSession, _, _, _ string) (*core.RebaseSession, error) {
			return &core.RebaseSession{Status: "completed"}, nil
		},
	}
	h := newHarness(t, kernel)
	h.app.openProject(t.TempDir())
	p := h.app.project
	p.git = gitState{loaded: true, status: core.GitStatus{RepositoryRoot: p.root}}
	p.rebase.session = &core.RebaseSession{Status: "edit", CanContinue: true}

	// Order: loadRebaseSession starts and blocks -> controlRebase completes -> stale load releases.
	h.app.loadRebaseSession(p)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for loadRebaseSession to start")
	}

	h.app.controlRebase(p, "continue")
	h.await("rebase control completion", func() bool {
		return !p.rebase.busy && p.rebase.session != nil && p.rebase.session.Status == "completed"
	})

	releaseOnce.Do(func() { close(release) })
	h.settle()
	if p.rebase.session == nil || p.rebase.session.Status != "completed" {
		t.Fatalf("stale loadRebaseSession overwrote session: %+v", p.rebase.session)
	}
}

func TestRebaseDialogValidatesDraftWithCorePlanPreviewAndDisablesStart(t *testing.T) {
	const (
		hashA = "1111111111111111111111111111111111111111"
		hashB = "2222222222222222222222222222222222222222"
	)
	commitA := core.RebaseCommit{Hash: hashA, Message: "First change\n"}
	commitB := core.RebaseCommit{Hash: hashB, Message: "Second change\n"}
	var (
		startCalls    atomic.Int32
		startMu       sync.Mutex
		gotStartSteps []core.RebaseStep
	)
	kernel := &stubRebaseKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		previewFn: func(context.Context, string, string) (core.RebasePreview, error) {
			return core.RebasePreview{
				Allowed: true,
				Commits: []core.RebaseCommit{commitA, commitB},
			}, nil
		},
		startFn: func(_ context.Context, _ string, _ core.RebasePreview, steps []core.RebaseStep) (*core.RebaseSession, error) {
			startMu.Lock()
			gotStartSteps = append([]core.RebaseStep(nil), steps...)
			startMu.Unlock()
			startCalls.Add(1)
			return &core.RebaseSession{Status: "completed"}, nil
		},
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	h.open(t.TempDir())
	p := h.app.project
	h.app.post(func(a *App) { a.beginRebaseFromHere(p, p.root, "0000000000000000000000000000000000000000") })
	h.await("rebase preview loaded", func() bool { return p.rebase.open && !p.rebase.previewBusy && p.rebase.planReady })
	h.settle()

	if p.rebase.plan.OutputCommitCount != 2 || p.rebase.plan.Issue != nil {
		t.Fatalf("initial plan = %+v, want count 2 and nil issue", p.rebase.plan)
	}
	startLabel := i18n.Shared(h.app.language(), "desktop.rebase.start")
	if h.pageHit(startLabel).Disabled {
		t.Fatalf("%q disabled = true for valid initial plan, want false", startLabel)
	}

	// Setting the first commit to fixup leaves no surviving preceding commit.
	h.app.post(func(a *App) { a.setRebaseAction(p, hashA, "fixup") })
	h.settle()
	if p.rebase.plan.Issue == nil || p.rebase.plan.Issue.Code != "missingPrecedingCommit" || p.rebase.plan.Issue.Hash == nil || *p.rebase.plan.Issue.Hash != hashA {
		t.Fatalf("plan issue = %+v, want missingPrecedingCommit on %s", p.rebase.plan.Issue, hashA)
	}
	if !h.pageHit(startLabel).Disabled {
		t.Fatalf("%q disabled = false for leading fixup, want true", startLabel)
	}
	h.app.post(func(a *App) { a.startRebase(p) })
	h.settle()
	if !p.rebase.open || startCalls.Load() != 0 {
		t.Fatalf("startRebase proceeded with invalid leading fixup: open=%v startCalls=%d", p.rebase.open, startCalls.Load())
	}
	if !hasRejectedEvent(logger, "git_rebase_start", "invalid_rebase_plan") {
		t.Fatalf("expected operation_rejected git_rebase_start/invalid_rebase_plan, got %+v", loggedEvents(logger, operationRejectedEvent))
	}

	// Moving the fixup commit down clears the issue and reduces resulting commit count to 1.
	h.app.post(func(a *App) { a.moveRebaseCommit(p, hashA, 1) })
	h.settle()
	if p.rebase.plan.Issue != nil || p.rebase.plan.OutputCommitCount != 1 {
		t.Fatalf("after reorder plan = %+v, want nil issue and count 1", p.rebase.plan)
	}
	if h.pageHit(startLabel).Disabled {
		t.Fatalf("%q disabled = true after fixing order, want false", startLabel)
	}

	// Opening squash derives Core's default combined message; confirming unchanged keeps Message nil.
	h.app.post(func(a *App) { a.openRebaseMessage(p, commitA, "squash") })
	h.settle()
	wantCombined := "Second change\n\nFirst change\n"
	if p.rebase.editDefault != wantCombined || p.rebase.message.Text() != wantCombined {
		t.Fatalf("squash default = (%q, %q), want %q", p.rebase.editDefault, p.rebase.message.Text(), wantCombined)
	}
	h.app.post(func(a *App) { a.confirmRebaseMessage(p) })
	h.settle()
	if _, hasOverride := p.rebase.messages[hashA]; hasOverride {
		t.Fatalf("unchanged squash message unexpectedly stored explicit override: %q", p.rebase.messages[hashA])
	}

	// Rewording the preceding commit dynamically updates the squash row's derived message.
	h.app.post(func(a *App) { a.openRebaseMessage(p, commitB, "reword") })
	h.settle()
	p.rebase.message.SetText("Updated second\n")
	h.app.post(func(a *App) { a.confirmRebaseMessage(p) })
	h.settle()
	if got := p.rebase.stepMessage(1, commitA); got != "Updated second\n\nFirst change\n" {
		t.Fatalf("derived squash stepMessage = %q, want %q", got, "Updated second\n\nFirst change\n")
	}

	// startRebase is ignored while the message editor is open.
	h.app.post(func(a *App) { a.openRebaseMessage(p, commitB, "reword") })
	h.settle()
	h.app.post(func(a *App) { a.startRebase(p) })
	h.settle()
	if !p.rebase.open || p.rebase.editMode != rebaseEditPlan || startCalls.Load() != 0 {
		t.Fatalf("startRebase proceeded while message editor open: open=%v editMode=%d startCalls=%d", p.rebase.open, p.rebase.editMode, startCalls.Load())
	}
	h.app.post(func(a *App) { a.cancelRebaseMessage(p) })
	h.settle()

	// Starting the rebase forwards Core's startSteps verbatim (reword keeps message, default squash stays nil).
	h.app.post(func(a *App) { a.startRebase(p) })
	h.await("rebase start completed", func() bool { return !p.rebase.busy && startCalls.Load() == 1 })
	startMu.Lock()
	steps := append([]core.RebaseStep(nil), gotStartSteps...)
	startMu.Unlock()
	if len(steps) != 2 {
		t.Fatalf("start steps len = %d, want 2", len(steps))
	}
	if steps[0].Hash != hashB || steps[0].Action != "reword" || steps[0].Message == nil || *steps[0].Message != "Updated second\n" {
		t.Fatalf("startSteps[0] = %+v, want reword hashB with explicit message", steps[0])
	}
	if steps[1].Hash != hashA || steps[1].Action != "squash" || steps[1].Message != nil {
		t.Fatalf("startSteps[1] = %+v, want squash hashA with nil message override", steps[1])
	}
}

func TestRebaseMessageEditorRejectsInvalidMessageViaCorePlanPreview(t *testing.T) {
	const (
		hashA = "1111111111111111111111111111111111111111"
		hashB = "2222222222222222222222222222222222222222"
	)
	commitA := core.RebaseCommit{Hash: hashA, Message: "First change\n"}
	commitB := core.RebaseCommit{Hash: hashB, Message: "Second change\n"}
	kernel := &stubRebaseKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		previewFn: func(context.Context, string, string) (core.RebasePreview, error) {
			return core.RebasePreview{
				Allowed: true,
				Commits: []core.RebaseCommit{commitA, commitB},
			}, nil
		},
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	h.open(t.TempDir())
	p := h.app.project
	h.app.post(func(a *App) { a.beginRebaseFromHere(p, p.root, "0000000000000000000000000000000000000000") })
	h.await("rebase preview loaded", func() bool { return p.rebase.open && !p.rebase.previewBusy && p.rebase.planReady })
	h.settle()

	// NUL byte in reword stays in editor with inline error without mutating the draft.
	h.app.post(func(a *App) { a.openRebaseMessage(p, commitA, "reword") })
	h.settle()
	p.rebase.message.SetText("bad\x00msg")
	h.app.post(func(a *App) { a.confirmRebaseMessage(p) })
	h.settle()
	if p.rebase.editMode != rebaseEditPlan || p.rebase.editErr == "" {
		t.Fatalf("NUL reword should stay in editor with editErr: mode=%d err=%q", p.rebase.editMode, p.rebase.editErr)
	}
	if p.rebase.actions[hashA] != "pick" {
		t.Fatalf("rejected NUL reword mutated action to %q, want pick", p.rebase.actions[hashA])
	}

	// Blank reword stays in editor with inline error without mutating the draft.
	p.rebase.message.SetText(" \n")
	h.app.post(func(a *App) { a.confirmRebaseMessage(p) })
	h.settle()
	if p.rebase.editMode != rebaseEditPlan || !strings.Contains(p.rebase.editErr, "non-empty") {
		t.Fatalf("blank reword = mode=%d err=%q, want editMode=plan and non-empty error", p.rebase.editMode, p.rebase.editErr)
	}

	// Typing in the message editor clears editErr directly on the changed callback.
	msgTitle := i18n.Shared(h.app.language(), "desktop.rebase.messageTitle")
	h.sendClick(center(h.pageHit(msgTitle).Bounds))
	if err := h.driver.Type("valid"); err != nil {
		t.Fatalf("type in rebase editor: %v", err)
	}
	h.settle()
	if p.rebase.editErr != "" {
		t.Fatalf("editErr = %q after typing, want cleared", p.rebase.editErr)
	}

	// Cancelling clears editor error, and squash on row 0 closes the editor so the user can reorder.
	h.app.post(func(a *App) { a.cancelRebaseMessage(p) })
	h.settle()
	h.app.post(func(a *App) { a.openRebaseMessage(p, commitA, "squash") })
	h.settle()
	h.app.post(func(a *App) { a.confirmRebaseMessage(p) })
	h.settle()
	if p.rebase.editMode != rebaseEditNone {
		t.Fatalf("leading squash should close editor to main list, got editMode=%d err=%q", p.rebase.editMode, p.rebase.editErr)
	}
	if p.rebase.actions[hashA] != "squash" || p.rebase.plan.Issue == nil || p.rebase.plan.Issue.Code != "missingPrecedingCommit" {
		t.Fatalf("leading squash state = action=%q issue=%+v, want squash + missingPrecedingCommit", p.rebase.actions[hashA], p.rebase.plan.Issue)
	}
	startLabel := i18n.Shared(h.app.language(), "desktop.rebase.start")
	if !h.pageHit(startLabel).Disabled {
		t.Fatalf("%q disabled = false for leading squash, want true", startLabel)
	}
}

func TestRebasePlanPreviewFailureFailsClosedAndLogs(t *testing.T) {
	const hashA = "1111111111111111111111111111111111111111"
	var startCalls atomic.Int32
	var failPreview atomic.Bool
	failPreview.Store(true)
	kernel := &stubRebaseKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		previewFn: func(context.Context, string, string) (core.RebasePreview, error) {
			return core.RebasePreview{
				Allowed: true,
				Commits: []core.RebaseCommit{{Hash: hashA, Message: "Only change\n"}},
			}, nil
		},
		planPreviewFn: func(ctx context.Context, commits []core.RebaseCommit, steps []core.RebaseStep) (core.RebasePlanPreview, error) {
			if failPreview.Load() {
				return core.RebasePlanPreview{}, errors.New("plan preview failed")
			}
			return core.NewClient().GitRebasePlanPreview(ctx, commits, steps)
		},
		startFn: func(context.Context, string, core.RebasePreview, []core.RebaseStep) (*core.RebaseSession, error) {
			startCalls.Add(1)
			return &core.RebaseSession{Status: "completed"}, nil
		},
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	h.open(t.TempDir())
	p := h.app.project
	h.app.post(func(a *App) { a.beginRebaseFromHere(p, p.root, "0000000000000000000000000000000000000000") })
	h.await("rebase preview loaded", func() bool { return p.rebase.open && !p.rebase.previewBusy })
	h.settle()

	if p.rebase.planReady || p.rebase.planErr != "plan preview failed" {
		t.Fatalf("plan state on error = ready=%v err=%q, want false and 'plan preview failed'", p.rebase.planReady, p.rebase.planErr)
	}
	startLabel := i18n.Shared(h.app.language(), "desktop.rebase.start")
	if !h.pageHit(startLabel).Disabled {
		t.Fatalf("%q disabled = false when plan preview failed, want true", startLabel)
	}
	if !hasFailedEvent(logger, backgroundFailedEvent, "git_rebase_plan_preview") {
		t.Fatalf("expected background_failed git_rebase_plan_preview, got %+v", loggedEvents(logger, backgroundFailedEvent))
	}

	// Opening squash without an existing override shows the preview error immediately in editErr.
	h.app.post(func(a *App) {
		a.openRebaseMessage(p, core.RebaseCommit{Hash: hashA, Message: "Only change\n"}, "squash")
	})
	h.settle()
	if p.rebase.editMode != rebaseEditPlan || p.rebase.editErr != "plan preview failed" {
		t.Fatalf("openRebaseMessage(squash) on preview error = mode=%d err=%q, want plan and 'plan preview failed'", p.rebase.editMode, p.rebase.editErr)
	}
	h.app.post(func(a *App) { a.cancelRebaseMessage(p) })
	h.settle()

	// Direct startRebase also fails closed and logs operation_failed without calling GitRebaseStart.
	h.app.post(func(a *App) { a.startRebase(p) })
	h.settle()
	if !p.rebase.open || startCalls.Load() != 0 {
		t.Fatalf("startRebase proceeded despite plan preview failure: open=%v startCalls=%d", p.rebase.open, startCalls.Load())
	}
	if !hasFailedEvent(logger, operationFailedEvent, "git_rebase_plan_preview") {
		t.Fatalf("expected operation_failed git_rebase_plan_preview, got %+v", loggedEvents(logger, operationFailedEvent))
	}

	// Existing squash override is preserved without overwriting editErr when preview fails.
	p.rebase.actions[hashA] = "squash"
	p.rebase.messages[hashA] = "kept override\n"
	h.app.post(func(a *App) {
		a.openRebaseMessage(p, core.RebaseCommit{Hash: hashA, Message: "Only change\n"}, "squash")
	})
	h.settle()
	if p.rebase.message.Text() != "kept override\n" || p.rebase.editErr != "" {
		t.Fatalf("openRebaseMessage(squash) with existing override = text=%q err=%q, want kept override and empty err", p.rebase.message.Text(), p.rebase.editErr)
	}
	h.app.post(func(a *App) { a.cancelRebaseMessage(p) })
	h.settle()

	// Closing the dialog prevents startRebase from firing even if preview recovers.
	failPreview.Store(false)
	h.app.post(func(a *App) {
		a.closeRebase(p)
		a.startRebase(p)
	})
	h.settle()
	if startCalls.Load() != 0 {
		t.Fatalf("startRebase proceeded while dialog closed: startCalls=%d", startCalls.Load())
	}
}
