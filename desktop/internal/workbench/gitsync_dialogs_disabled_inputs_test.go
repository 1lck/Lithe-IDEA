package workbench

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// blockingSyncDialogsKernel intercepts Git sync operations so tests can hold p.log.sync.busy
// deterministically and assert no secondary sync operation starts while a sync is in flight.
type blockingSyncDialogsKernel struct {
	*gitKernel
	mu               sync.Mutex
	fetchGate        *blockingGate
	fetchCalls       atomic.Int32
	pullCalls        atomic.Int32
	pullFromCalls    atomic.Int32
	pushUpdateCalls  atomic.Int32
	skipBlockedFetch bool
}

func (k *blockingSyncDialogsKernel) setFetchGate(gate *blockingGate) {
	k.mu.Lock()
	k.fetchGate = gate
	k.mu.Unlock()
}

func (k *blockingSyncDialogsKernel) GitFetch(ctx context.Context, root string, options *core.GitFetchOptions) error {
	k.fetchCalls.Add(1)
	k.mu.Lock()
	gate := k.fetchGate
	skip := k.skipBlockedFetch
	k.mu.Unlock()
	if gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return err
		}
		if skip {
			return nil
		}
	}
	return k.gitKernel.GitFetch(ctx, root, options)
}

func (k *blockingSyncDialogsKernel) GitPull(ctx context.Context, root string, strategy core.GitPullStrategy) error {
	k.pullCalls.Add(1)
	return k.gitKernel.GitPull(ctx, root, strategy)
}

func (k *blockingSyncDialogsKernel) GitPullFrom(ctx context.Context, root string, source core.GitReference, strategy core.GitPullStrategy) error {
	k.pullFromCalls.Add(1)
	return k.gitKernel.GitPullFrom(ctx, root, source, strategy)
}

func (k *blockingSyncDialogsKernel) GitPushUpdate(ctx context.Context, root string, request core.GitPushUpdateRequest) (core.GitPushUpdateResult, error) {
	k.pushUpdateCalls.Add(1)
	return k.gitKernel.GitPushUpdate(ctx, root, request)
}

func syncDialogControlHit(t testing.TB, h *harness, role gfx.Role, label string) gfx.Hit {
	t.Helper()
	hits := h.driver.Snapshot().Hits
	for i := len(hits) - 1; i >= 0; i-- {
		hit := hits[i]
		if hit.Role == role && !hit.IsLabel && !hit.Offscreen && hit.Label == label {
			return hit
		}
	}
	t.Fatalf("no %v hit labeled %q found", role, label)
	return gfx.Hit{}
}

func initRepoWithBareOrigin(t *testing.T, dir string) string {
	t.Helper()
	requireTestGit(t)
	bare := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, dir, "clone", "--bare", dir, bare)
	gitRun(t, dir, "remote", "add", "origin", bare)
	gitRun(t, dir, "fetch", "origin")
	gitRun(t, dir, "branch", "-u", "origin/main", "main")
	return bare
}

func startBlockedSync(t *testing.T, h *harness, p *project, k *blockingSyncDialogsKernel, root string) *blockingGate {
	t.Helper()
	gate := newBlockingGate(t)
	k.setFetchGate(gate)
	h.app.post(func(a *App) {
		a.runSyncAt(p, root, "git_fetch", a.text.Sync.Fetching(), a.text.Sync.FetchFailed,
			func(ctx context.Context, kernel Kernel, target string) (func(*App), error) {
				return func(a *App) { a.notifySuccess(a.text.Sync.Fetched) }, kernel.GitFetch(ctx, target, nil)
			})
	})
	pumpBusyFrame(t, h)
	gate.AwaitStarted(t, "blocked GitFetch")
	pumpBusyFrame(t, h)
	if !p.log.sync.busy {
		t.Fatal("expected p.log.sync.busy to be true while GitFetch is blocked")
	}
	return gate
}

func releaseBlockedSync(t *testing.T, h *harness, p *project, k *blockingSyncDialogsKernel, gate *blockingGate) {
	t.Helper()
	k.setFetchGate(nil)
	gate.Release()
	h.await("sync operation settled", func() bool { return !p.log.sync.busy })
	pumpBusyFrame(t, h)
}

func newSyncDialogsHarness(t *testing.T) (*harness, *project, *blockingSyncDialogsKernel, string) {
	t.Helper()
	requireTestGit(t)
	dir := newTestRepository(t)
	gitRun(t, dir, "commit", "-am", "second")
	initRepoWithBareOrigin(t, dir)
	kernel := &blockingSyncDialogsKernel{
		gitKernel:        &gitKernel{Client: core.NewClient()},
		skipBlockedFetch: true,
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	h.app.delays = logDelays{}
	p := h.openLog(t, dir)
	return h, p, kernel, dir
}

func TestGitSyncDialogsDisabledInputsWhileBusy(t *testing.T) {
	t.Run("fetch_dialog_disables_inputs_and_guards_submit_while_busy", func(t *testing.T) {
		h, p, kernel, dir := newSyncDialogsHarness(t)
		s, syncText, branchText := &p.log.sync, h.app.text.Sync, h.app.text.Branch

		h.app.post(func(a *App) { a.openFetchOptions(p) })
		h.await("fetch dialog defaults loaded", func() bool { return s.dialog == syncDialogFetch && !s.settingsLoading })
		h.app.post(func(a *App) {
			s.onlyRemote = true
			s.remote.SetText("origin")
		})
		pumpBusyFrame(t, h)

		if !s.fetchReady() {
			t.Fatal("expected fetchReady to be true while idle with remote set")
		}
		for _, ctrl := range []struct {
			role  gfx.Role
			label string
		}{
			{gfx.RoleCheckbox, syncText.AllRemotes},
			{gfx.RoleTextField, syncText.RemoteName},
			{gfx.RoleCheckbox, syncText.Prune},
			{gfx.RoleCombobox, syncText.Submodules},
			{gfx.RoleCombobox, syncText.Tags},
			{gfx.RoleButton, syncText.FetchButton},
		} {
			if hit := syncDialogControlHit(t, h, ctrl.role, ctrl.label); hit.Disabled {
				t.Fatalf("idle %q (%v) unexpectedly disabled", ctrl.label, ctrl.role)
			}
		}

		// Remember field focus before disabling so we verify focused->disabled drops focus cleanly.
		remoteHit := syncDialogControlHit(t, h, gfx.RoleTextField, syncText.RemoteName)
		h.sendClick(center(remoteHit.Bounds))
		priorFocus := h.driver.Snapshot().Focused
		if priorFocus != remoteHit.ID {
			t.Fatalf("focused = %v, want remote field %v", priorFocus, remoteHit.ID)
		}

		gate := startBlockedSync(t, h, p, kernel, dir)
		defer releaseBlockedSync(t, h, p, kernel, gate)
		beforeFetchCalls := kernel.fetchCalls.Load()

		if s.dialog != syncDialogFetch {
			t.Fatalf("dialog = %v, want syncDialogFetch", s.dialog)
		}
		if s.fetchReady() {
			t.Fatal("fetchReady returned true while sync is busy")
		}
		for _, ctrl := range []struct {
			role  gfx.Role
			label string
		}{
			{gfx.RoleCheckbox, syncText.AllRemotes},
			{gfx.RoleTextField, syncText.RemoteName},
			{gfx.RoleCheckbox, syncText.Prune},
			{gfx.RoleCombobox, syncText.Submodules},
			{gfx.RoleCombobox, syncText.Tags},
			{gfx.RoleButton, syncText.FetchButton},
		} {
			if hit := syncDialogControlHit(t, h, ctrl.role, ctrl.label); !hit.Disabled {
				t.Errorf("busy %q (%v) remained enabled", ctrl.label, ctrl.role)
			}
		}
		if hit := syncDialogControlHit(t, h, gfx.RoleButton, branchText.Cancel); hit.Disabled {
			t.Error("busy fetch Cancel button should remain enabled so user can return to status bar")
		}

		if hit := syncDialogControlHit(t, h, gfx.RoleTextField, syncText.RemoteName); hit.Disabled {
			assertDisabledControlRejectsEdits(t, h, syncText.RemoteName, priorFocus, func() string { return s.remote.Text() }, "origin")
		}
		h.sendClick(center(syncDialogControlHit(t, h, gfx.RoleCheckbox, syncText.AllRemotes).Bounds))
		h.sendClick(center(syncDialogControlHit(t, h, gfx.RoleCheckbox, syncText.Prune).Bounds))
		h.sendClick(center(syncDialogControlHit(t, h, gfx.RoleButton, syncText.FetchButton).Bounds))
		pumpBusyFrame(t, h)
		if !s.onlyRemote || s.keepStale || s.dialog != syncDialogFetch {
			t.Errorf("busy fetch controls mutated state: onlyRemote=%v keepStale=%v dialog=%v", s.onlyRemote, s.keepStale, s.dialog)
		}
		// Direct submitFetchOptions while busy must keep the dialog open and skip GitFetch.
		h.app.post(func(a *App) { a.submitFetchOptions(p) })
		pumpBusyFrame(t, h)
		if s.dialog != syncDialogFetch {
			t.Errorf("submitFetchOptions closed dialog while busy (dialog=%v)", s.dialog)
		}
		if got := kernel.fetchCalls.Load(); got != beforeFetchCalls {
			t.Errorf("GitFetch called %d times while busy, want %d", got, beforeFetchCalls)
		}

		releaseBlockedSync(t, h, p, kernel, gate)
		if !s.fetchReady() {
			t.Fatal("expected fetchReady to return true once sync settled")
		}
		for _, ctrl := range []struct {
			role  gfx.Role
			label string
		}{
			{gfx.RoleCheckbox, syncText.AllRemotes},
			{gfx.RoleTextField, syncText.RemoteName},
			{gfx.RoleCheckbox, syncText.Prune},
			{gfx.RoleCombobox, syncText.Submodules},
			{gfx.RoleCombobox, syncText.Tags},
			{gfx.RoleButton, syncText.FetchButton},
		} {
			if hit := syncDialogControlHit(t, h, ctrl.role, ctrl.label); hit.Disabled {
				t.Errorf("recovered %q (%v) stayed disabled after sync finished", ctrl.label, ctrl.role)
			}
		}

		// Verify Enter after remote field becomes disabled never starts a second GitFetch, and
		// Cancel dismisses the dialog cleanly while the background sync keeps running.
		remoteHit = syncDialogControlHit(t, h, gfx.RoleTextField, syncText.RemoteName)
		h.sendClick(center(remoteHit.Bounds))
		gate2 := startBlockedSync(t, h, p, kernel, dir)
		defer releaseBlockedSync(t, h, p, kernel, gate2)
		beforeEnterCalls := kernel.fetchCalls.Load()
		focusedBeforeEnter := h.driver.Snapshot().Focused
		cancelID := syncDialogControlHit(t, h, gfx.RoleButton, branchText.Cancel).ID
		if focusedBeforeEnter == remoteHit.ID {
			t.Errorf("disabled remote field kept focus %v before Enter", focusedBeforeEnter)
		}
		if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatalf("press Enter while busy: %v", err)
		}
		pumpBusyFrame(t, h)
		if got := kernel.fetchCalls.Load(); got != beforeEnterCalls {
			t.Errorf("Enter while busy triggered GitFetch (%d -> %d)", beforeEnterCalls, got)
		}
		if s.dialog == syncDialogFetch {
			h.sendClick(center(syncDialogControlHit(t, h, gfx.RoleButton, branchText.Cancel).Bounds))
			pumpBusyFrame(t, h)
		} else if focusedBeforeEnter != cancelID {
			t.Errorf("Enter while busy closed fetch dialog unexpectedly (focused=%v, cancelID=%v)", focusedBeforeEnter, cancelID)
		}
		if s.dialog != syncDialogNone || !s.busy {
			t.Fatalf("Cancel while busy: dialog=%v busy=%v, want syncDialogNone with background sync still running", s.dialog, s.busy)
		}
	})

	t.Run("pull_dialog_disables_selects_and_pull_button_while_busy", func(t *testing.T) {
		requireTestGit(t)
		parent := newWorkspaceFolder(t, "alpha", "beta")
		alpha := filepath.Join(parent, "alpha")
		beta := filepath.Join(parent, "beta")
		initRepoWithBareOrigin(t, alpha)
		initRepoWithBareOrigin(t, beta)

		kernel := &blockingSyncDialogsKernel{
			gitKernel:        &gitKernel{Client: core.NewClient()},
			skipBlockedFetch: true,
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		h.app.delays = logDelays{}
		p := h.openWorkspaceFolder(parent)
		s, pull, pullText, branchText := &p.log.sync, &p.log.sync.pull, h.app.text.Sync.Pull, h.app.text.Branch

		h.app.post(func(a *App) { a.openPullDialog(p) })
		h.await("pull dialog loaded", func() bool { return s.dialog == syncDialogPull && !pull.loading })
		pumpBusyFrame(t, h)

		controls := []struct {
			role  gfx.Role
			label string
		}{
			{gfx.RoleCombobox, pullText.Repository},
			{gfx.RoleCombobox, pullText.Remote},
			{gfx.RoleCombobox, pullText.RemoteBranch},
			{gfx.RoleCombobox, pullText.Strategy},
			{gfx.RoleButton, pullText.Button},
		}
		for _, ctrl := range controls {
			if hit := syncDialogControlHit(t, h, ctrl.role, ctrl.label); hit.Disabled {
				t.Fatalf("idle %q (%v) unexpectedly disabled", ctrl.label, ctrl.role)
			}
		}

		origRepo, origRemote, origBranch, origStrategy := pull.repo, pull.remote, pull.branch, pull.strategy
		gate := startBlockedSync(t, h, p, kernel, alpha)
		defer releaseBlockedSync(t, h, p, kernel, gate)

		for _, ctrl := range controls {
			if hit := syncDialogControlHit(t, h, ctrl.role, ctrl.label); !hit.Disabled {
				t.Errorf("busy %q (%v) remained enabled", ctrl.label, ctrl.role)
			}
		}
		if hit := syncDialogControlHit(t, h, gfx.RoleButton, branchText.Cancel); hit.Disabled {
			t.Error("busy pull Cancel button should remain enabled")
		}
		for _, ctrl := range controls {
			h.sendClick(center(syncDialogControlHit(t, h, ctrl.role, ctrl.label).Bounds))
		}
		h.app.post(func(a *App) { a.submitPull(p) })
		pumpBusyFrame(t, h)

		if pull.repo != origRepo || pull.remote != origRemote || pull.branch != origBranch || pull.strategy != origStrategy {
			t.Errorf("busy pull selections mutated: got (%d,%d,%d,%d), want (%d,%d,%d,%d)",
				pull.repo, pull.remote, pull.branch, pull.strategy, origRepo, origRemote, origBranch, origStrategy)
		}
		if s.dialog != syncDialogPull {
			t.Errorf("pull dialog closed while busy (dialog=%v)", s.dialog)
		}
		if got := kernel.pullFromCalls.Load(); got != 0 {
			t.Errorf("GitPullFrom called %d times while busy, want 0", got)
		}

		releaseBlockedSync(t, h, p, kernel, gate)
		for _, ctrl := range controls {
			if hit := syncDialogControlHit(t, h, ctrl.role, ctrl.label); hit.Disabled {
				t.Errorf("recovered %q (%v) stayed disabled after sync finished", ctrl.label, ctrl.role)
			}
		}
	})

	t.Run("diverged_dialog_disables_actions_and_guards_resolve_while_busy", func(t *testing.T) {
		h, p, kernel, dir := newSyncDialogsHarness(t)
		s, syncText, branchText := &p.log.sync, h.app.text.Sync, h.app.text.Branch

		h.app.post(func(a *App) {
			s.dialog = syncDialogDiverged
			s.branch = "main"
			s.root = dir
			s.preflight = core.GitPullPreflight{Upstream: "origin/main", Ahead: 1, Behind: 1, Diverged: true}
		})
		pumpBusyFrame(t, h)

		for _, label := range []string{syncText.Merge, syncText.Rebase} {
			if hit := syncDialogControlHit(t, h, gfx.RoleButton, label); hit.Disabled {
				t.Fatalf("idle diverged %q unexpectedly disabled", label)
			}
		}

		gate := startBlockedSync(t, h, p, kernel, dir)
		defer releaseBlockedSync(t, h, p, kernel, gate)

		for _, label := range []string{syncText.Merge, syncText.Rebase} {
			if hit := syncDialogControlHit(t, h, gfx.RoleButton, label); !hit.Disabled {
				t.Errorf("busy diverged %q remained enabled", label)
			}
		}
		if hit := syncDialogControlHit(t, h, gfx.RoleButton, branchText.Cancel); hit.Disabled {
			t.Error("busy diverged Cancel button should remain enabled")
		}
		h.sendClick(center(syncDialogControlHit(t, h, gfx.RoleButton, syncText.Merge).Bounds))
		h.sendClick(center(syncDialogControlHit(t, h, gfx.RoleButton, syncText.Rebase).Bounds))
		h.app.post(func(a *App) {
			a.resolveDiverged(p, core.GitPullMerge)
			a.resolveDiverged(p, core.GitPullRebase)
		})
		pumpBusyFrame(t, h)

		if s.dialog != syncDialogDiverged {
			t.Errorf("diverged dialog closed while busy (dialog=%v)", s.dialog)
		}
		if got := kernel.pullCalls.Load(); got != 0 {
			t.Errorf("GitPull called %d times while busy, want 0", got)
		}

		releaseBlockedSync(t, h, p, kernel, gate)
		for _, label := range []string{syncText.Merge, syncText.Rebase} {
			if hit := syncDialogControlHit(t, h, gfx.RoleButton, label); hit.Disabled {
				t.Errorf("recovered diverged %q stayed disabled after sync finished", label)
			}
		}
	})

	t.Run("push_rejected_dialog_disables_strategy_buttons_while_busy", func(t *testing.T) {
		h, p, kernel, dir := newSyncDialogsHarness(t)
		s, branchText := &p.log.sync, h.app.text.Branch
		lang := h.app.language()
		mergeLabel := i18n.Shared(lang, "desktop.pushUpdate.merge")
		rebaseLabel := i18n.Shared(lang, "desktop.pushUpdate.rebase")

		h.app.post(func(a *App) {
			s.dialog = syncDialogPushRejected
			s.pushUpdate = pushUpdateState{
				push: rejectedPush{root: dir, branch: "main", upstream: "origin/main"},
				plan: core.GitPushUpdatePlan{
					Strategies:      []core.GitPullStrategy{core.GitPullMerge, core.GitPullRebase},
					DefaultStrategy: core.GitPullRebase,
				},
			}
		})
		pumpBusyFrame(t, h)

		for _, label := range []string{mergeLabel, rebaseLabel} {
			if hit := syncDialogControlHit(t, h, gfx.RoleButton, label); hit.Disabled {
				t.Fatalf("idle push-rejected %q unexpectedly disabled", label)
			}
		}

		gate := startBlockedSync(t, h, p, kernel, dir)
		defer releaseBlockedSync(t, h, p, kernel, gate)
		hookCalled := false
		h.app.post(func(a *App) { s.done = func(*App, error) { hookCalled = true } })

		for _, label := range []string{mergeLabel, rebaseLabel} {
			if hit := syncDialogControlHit(t, h, gfx.RoleButton, label); !hit.Disabled {
				t.Errorf("busy push-rejected %q remained enabled", label)
			}
		}
		if hit := syncDialogControlHit(t, h, gfx.RoleButton, branchText.Cancel); hit.Disabled {
			t.Error("busy push-rejected Cancel button should remain enabled")
		}
		h.sendClick(center(syncDialogControlHit(t, h, gfx.RoleButton, mergeLabel).Bounds))
		h.sendClick(center(syncDialogControlHit(t, h, gfx.RoleButton, rebaseLabel).Bounds))
		pumpBusyFrame(t, h)

		if s.dialog != syncDialogPushRejected {
			t.Errorf("push-rejected dialog closed while busy (dialog=%v)", s.dialog)
		}
		if s.done == nil {
			t.Error("push-rejected completion hook was cleared while busy")
		}
		if got := kernel.pushUpdateCalls.Load(); got != 0 {
			t.Errorf("GitPushUpdate called %d times while busy, want 0", got)
		}

		releaseBlockedSync(t, h, p, kernel, gate)
		if !hookCalled {
			t.Error("expected completion hook to run when sync settled")
		}
		for _, label := range []string{mergeLabel, rebaseLabel} {
			if hit := syncDialogControlHit(t, h, gfx.RoleButton, label); hit.Disabled {
				t.Errorf("recovered push-rejected %q stayed disabled after sync finished", label)
			}
		}
	})
}

func TestGitSyncDialogAndBusyGuards(t *testing.T) {
	performedActions := func(sink *updatePlanLogSink, start int) []string {
		sink.mu.Lock()
		defer sink.mu.Unlock()
		var actions []string
		for _, ev := range sink.events[start:] {
			if ev.event == "app.action.performed" {
				if action, _ := ev.fields["action"].(string); action != "" {
					actions = append(actions, action)
				}
			}
		}
		return actions
	}
	eventCount := func(sink *updatePlanLogSink) int {
		sink.mu.Lock()
		defer sink.mu.Unlock()
		return len(sink.events)
	}

	t.Run("submitPull_ignored_when_dialog_not_open", func(t *testing.T) {
		h, p, kernel, _ := newSyncDialogsHarness(t)
		logger := &updatePlanLogSink{}
		h.app.logSink = logger
		s := &p.log.sync

		h.app.post(func(a *App) { a.openPullDialog(p) })
		h.await("pull dialog loaded", func() bool { return s.dialog == syncDialogPull && !s.pull.loading })
		if _, _, _, ok := s.pull.selection(); !ok {
			t.Fatal("expected valid pull selection before closing dialog")
		}
		h.app.post(func(a *App) { s.dialog = syncDialogNone })
		pumpBusyFrame(t, h)

		var prevOp, gotOp operation
		startEvents := eventCount(logger)
		beforePullFrom := kernel.pullFromCalls.Load()
		beforeFetch := kernel.fetchCalls.Load()

		h.app.post(func(a *App) {
			prevOp = a.op
			a.submitPull(p)
			gotOp = a.op
		})
		pumpBusyFrame(t, h)
		defer func() {
			if s.busy {
				h.await("unexpected submitPull settled", func() bool { return !s.busy })
			}
		}()

		if s.busy {
			t.Errorf("submitPull started sync while dialog=%v", s.dialog)
		}
		if gotOp != prevOp {
			t.Errorf("submitPull mutated op from %+v to %+v while dialog closed", prevOp, gotOp)
		}
		if got := performedActions(logger, startEvents); len(got) != 0 {
			t.Errorf("submitPull emitted app.action.performed %v while dialog closed", got)
		}
		if got := kernel.fetchCalls.Load(); got != beforeFetch {
			t.Errorf("submitPull called GitFetch %d -> %d while dialog closed", beforeFetch, got)
		}
		if got := kernel.pullFromCalls.Load(); got != beforePullFrom {
			t.Errorf("submitPull called GitPullFrom %d -> %d while dialog closed", beforePullFrom, got)
		}
	})

	t.Run("confirmPushUpdate_ignored_when_dialog_not_open", func(t *testing.T) {
		h, p, kernel, dir := newSyncDialogsHarness(t)
		logger := &updatePlanLogSink{}
		h.app.logSink = logger
		s := &p.log.sync

		sentinelCalled := false
		h.app.post(func(a *App) {
			s.dialog = syncDialogNone
			s.done = func(*App, error) { sentinelCalled = true }
			s.pushUpdate = pushUpdateState{
				push: rejectedPush{root: dir, branch: "main", upstream: "origin/main"},
				plan: core.GitPushUpdatePlan{
					Strategies:      []core.GitPullStrategy{core.GitPullMerge, core.GitPullRebase},
					DefaultStrategy: core.GitPullMerge,
				},
			}
		})
		pumpBusyFrame(t, h)

		var prevOp, gotOp operation
		startEvents := eventCount(logger)
		beforePushUpdate := kernel.pushUpdateCalls.Load()

		h.app.post(func(a *App) {
			prevOp = a.op
			a.confirmPushUpdate(p, core.GitPullMerge)
			gotOp = a.op
		})
		pumpBusyFrame(t, h)
		defer func() {
			if s.busy {
				h.await("unexpected confirmPushUpdate settled", func() bool { return !s.busy })
			}
		}()

		if s.busy {
			t.Errorf("confirmPushUpdate started sync while dialog=%v", s.dialog)
		}
		if s.done == nil {
			t.Error("confirmPushUpdate cleared s.done while dialog closed")
		} else {
			s.done(h.app, nil)
			if !sentinelCalled {
				t.Error("confirmPushUpdate overwrote s.done while dialog closed")
			}
		}
		if gotOp != prevOp {
			t.Errorf("confirmPushUpdate mutated op from %+v to %+v while dialog closed", prevOp, gotOp)
		}
		if got := performedActions(logger, startEvents); len(got) != 0 {
			t.Errorf("confirmPushUpdate emitted app.action.performed %v while dialog closed", got)
		}
		if got := kernel.pushUpdateCalls.Load(); got != beforePushUpdate {
			t.Errorf("confirmPushUpdate called GitPushUpdate %d -> %d while dialog closed", beforePushUpdate, got)
		}
	})

	t.Run("fetchAllAt_and_updateCurrentBranchAt_skip_side_effects_while_busy", func(t *testing.T) {
		h, p, kernel, dir := newSyncDialogsHarness(t)
		logger := &updatePlanLogSink{}
		h.app.logSink = logger

		gate := startBlockedSync(t, h, p, kernel, dir)
		defer releaseBlockedSync(t, h, p, kernel, gate)

		var prevOp, gotOp operation
		startEvents := eventCount(logger)
		beforeFetch := kernel.fetchCalls.Load()

		h.app.post(func(a *App) {
			prevOp = a.op
			a.fetchAllAt(p, dir, surfaceButton)
			a.updateCurrentBranchAt(nil, dir, "", surfaceButton)
			a.updateCurrentBranchAt(p, dir, "main", surfaceButton)
			gotOp = a.op
		})
		pumpBusyFrame(t, h)

		if gotOp != prevOp {
			t.Errorf("busy fetchAllAt/updateCurrentBranchAt mutated op from %+v to %+v", prevOp, gotOp)
		}
		if got := performedActions(logger, startEvents); len(got) != 0 {
			t.Errorf("busy fetchAllAt/updateCurrentBranchAt emitted app.action.performed %v", got)
		}
		if got := kernel.fetchCalls.Load(); got != beforeFetch {
			t.Errorf("busy fetchAllAt/updateCurrentBranchAt called GitFetch %d -> %d", beforeFetch, got)
		}
	})
}
