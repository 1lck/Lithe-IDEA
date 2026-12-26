package workbench

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
)

const actionCaller = "dev.lithe.test.actions"

// Keep pumping the actual window until the native question or its result arrives.
func startWorkflowChoice(t *testing.T, h *harness, ask func(context.Context) (bool, error)) (context.CancelFunc, func() (bool, error)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	type result struct {
		value bool
		err   error
	}
	done := make(chan result, 1)
	go func() {
		value, err := ask(ctx)
		done <- result{value, err}
		h.app.post(func(*App) {})
	}()
	h.settleUntil("workspace question", func() bool { return len(h.app.prompts.queue) == 1 })
	return cancel, func() (bool, error) {
		t.Helper()
		defer cancel()
		h.await("workspace answer", func() bool { return len(done) != 0 })
		select {
		case got := <-done:
			return got.value, got.err
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
}

func TestWorkflowRequestTrustNeedsNativeConfirmation(t *testing.T) {
	h := trustHarness(t)
	root := trustFolder(t, "project")
	openAsking(t, h, root)
	h.clickShared("desktop.trust.previewSafeMode")
	p := awaitOpened(t, h, root)
	w := pluginWorkbench{app: h.app}
	ask := func(ctx context.Context) (bool, error) { return w.RequestTrust(ctx, root, actionCaller) }
	cancel, wait := startWorkflowChoice(t, h, ask)
	if !p.safeMode() || !strings.Contains(h.app.prompts.queue[0].text, actionCaller) {
		t.Fatal("the host did not identify the caller before asking for trust")
	}
	cancel()
	if trusted, err := wait(); trusted || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled trust = %v, %v", trusted, err)
	}
	h.await("withdrawn trust question", func() bool { return len(h.app.prompts.queue) == 0 && !p.trust.asking })
	_, wait = startWorkflowChoice(t, h, ask)
	h.clickShared("desktop.trust.stayInSafeMode")
	if trusted, err := wait(); trusted || err != nil || !p.safeMode() {
		t.Fatalf("refused trust = %v, %v", trusted, err)
	}
	_, wait = startWorkflowChoice(t, h, ask)
	h.clickShared("desktop.trust.trustProject")
	if trusted, err := wait(); !trusted || err != nil || p.safeMode() {
		t.Fatalf("confirmed trust = %v, %v", trusted, err)
	}
	if trusted, err := callOnWindow(h, "already trusted", ask); !trusted || err != nil || len(h.app.prompts.queue) != 0 {
		t.Fatalf("existing trust = %v, %v", trusted, err)
	}
}

func TestWorkflowTrustRejectsGenerationChangeDuringQuestion(t *testing.T) {
	h := trustHarness(t)
	root := trustFolder(t, "stale")
	openAsking(t, h, root)
	h.clickShared("desktop.trust.previewSafeMode")
	p := awaitOpened(t, h, root)
	w := pluginWorkbench{app: h.app}
	_, wait := startWorkflowChoice(t, h, func(ctx context.Context) (bool, error) {
		return w.RequestTrust(ctx, root, actionCaller)
	})
	p.pluginContext.Generation++
	h.clickShared("desktop.trust.trustProject")
	if trusted, err := wait(); trusted || hostErrorCode(err) != pluginservice.CodeContextExpired || !p.safeMode() {
		t.Fatalf("stale confirmation = %v, %v", trusted, err)
	}
}

func TestWorkflowOpenFolderConfirmsAndUsesIndependentTrust(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	h.app.sessions.options.trustEveryWorkspace = false
	w := pluginWorkbench{app: h.app}
	ask := func(ctx context.Context) (bool, error) { return w.OpenFolder(ctx, alpha, actionCaller, beta) }
	_, wait := startWorkflowChoice(t, h, ask)
	if prompt := h.app.prompts.queue[0]; prompt.text != beta || !strings.Contains(prompt.title, actionCaller) {
		t.Fatal("confirmation did not show the caller and destination")
	}
	h.clickShared("desktop.projectOpen.cancel")
	if opened, err := wait(); opened || err != nil || h.shownRoot() != alpha {
		t.Fatalf("cancelled navigation = %v, %v", opened, err)
	}
	for _, open := range []bool{false, true} {
		_, wait = startWorkflowChoice(t, h, ask)
		h.clickShared("native.openProject")
		h.settleUntil("destination trust decision", func() bool {
			tab := h.app.sessions.active
			return tab != h.app && tab.project == nil && len(tab.prompts.queue) == 1
		})
		if open {
			h.clickShared("desktop.trust.previewSafeMode")
		} else {
			h.clickShared("desktop.trust.dontOpen")
		}
		if opened, err := wait(); opened != open || err != nil || len(h.app.sessions.pluginOpens) != 0 {
			t.Fatalf("after destination choice = %v, %v; want %v", opened, err, open)
		}
	}
	if h.shownRoot() != beta || !h.app.sessions.active.project.safeMode() || h.app.project.root != alpha || h.app.project.safeMode() {
		t.Fatal("opening the destination replaced the source or inherited trust")
	}
}

func TestWorkflowFolderPickerCancellationAndWorkspaceChanges(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	w := pluginWorkbench{app: h.app}
	if err := h.driver.QueueOpenDirectory("", app.ErrCanceled); err != nil {
		t.Fatal(err)
	}
	opened, err := callOnWindow(h, "picker", func(ctx context.Context) (bool, error) {
		return w.OpenFolder(ctx, alpha, actionCaller, "")
	})
	if opened || err != nil || h.shownRoot() != alpha {
		t.Fatalf("dismissed picker = %v, %v", opened, err)
	}
	if err := callOnWindowErr(h, "stale changes", func(ctx context.Context) error {
		return w.ShowWorkspaceChanges(ctx, beta)
	}); hostErrorCode(err) != pluginservice.CodeContextExpired {
		t.Fatalf("wrong root = %v", err)
	}
	if err := callOnWindowErr(h, "workspace changes", func(ctx context.Context) error {
		return w.ShowWorkspaceChanges(ctx, alpha)
	}); err != nil || !h.app.chrome.isOpen(catalogIndex[itemCommit]) || h.app.layout.commitTab != commitTabChanges {
		t.Fatalf("workspace changes not shown: %v", err)
	}
}
