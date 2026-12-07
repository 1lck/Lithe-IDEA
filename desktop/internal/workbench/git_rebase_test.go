package workbench

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type stubRebaseKernel struct {
	*testKernel
	sessionFn func(ctx context.Context, root string) (*core.RebaseSession, error)
	controlFn func(ctx context.Context, root string, session core.RebaseSession, action, amendMessage, expectedHead string) (*core.RebaseSession, error)
}

func (k *stubRebaseKernel) GitRebasePreview(context.Context, string, string) (core.RebasePreview, error) {
	return core.RebasePreview{}, nil
}

func (k *stubRebaseKernel) GitRebaseStart(context.Context, string, core.RebasePreview, []core.RebaseStep) (*core.RebaseSession, error) {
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
