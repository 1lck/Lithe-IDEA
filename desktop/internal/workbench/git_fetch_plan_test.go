package workbench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

type fetchPlanTestKernel struct {
	gitKernel
	planCalls  atomic.Int32
	fetchCalls atomic.Int32
	planFn     func(ctx context.Context, options core.GitFetchOptions, root string) (core.GitFetchPlan, error)
	settingsFn func(ctx context.Context, root string) (core.GitFetchSettings, error)
}

func (k *fetchPlanTestKernel) GitFetchSettingsOf(ctx context.Context, root string) (core.GitFetchSettings, error) {
	if k.settingsFn != nil {
		return k.settingsFn(ctx, root)
	}
	return k.gitKernel.GitFetchSettingsOf(ctx, root)
}

func (k *fetchPlanTestKernel) GitFetchPlan(ctx context.Context, options core.GitFetchOptions, root string) (core.GitFetchPlan, error) {
	k.planCalls.Add(1)
	if k.planFn != nil {
		return k.planFn(ctx, options, root)
	}
	return k.gitKernel.GitFetchPlan(ctx, options, root)
}

func (k *fetchPlanTestKernel) GitFetch(ctx context.Context, root string, options *core.GitFetchOptions) error {
	k.fetchCalls.Add(1)
	return k.gitKernel.GitFetch(ctx, root, options)
}

func newFetchPlanHarness(t *testing.T) (*harness, *project, string, *fetchPlanTestKernel, *treeRecordingLog) {
	t.Helper()
	requireTestGit(t)
	dir := newTestRepository(t)
	gitRun(t, dir, "commit", "-am", "second")
	initRepoWithBareOrigin(t, dir)
	kernel := &fetchPlanTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	h.app.delays = logDelays{}
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	h.app.openProject(dir)
	p := h.app.project
	h.app.layout.gitTab = gitTabLog
	h.await("repository status", func() bool { return p.git.loaded })
	if !p.git.isRepository() {
		t.Fatalf("fixture did not load a repository: %v", p.git.err)
	}
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.sendClick(center(h.button(itemGit)))
	}
	h.awaitLogReady(p)
	return h, p, dir, kernel, logger
}

func TestFetchOptionsInvalidCombinationKeepsDialogOpenAndSkipsGitFetch(t *testing.T) {
	h, p, _, kernel, logger := newFetchPlanHarness(t)
	h.app.openFetchOptions(p)
	s := &p.log.sync
	h.await("fetch settings loaded", func() bool { return s.dialog == syncDialogFetch && !s.settingsLoading })
	s.keepStale = true
	s.tags = 3 // core.GitFetchTagsPrune without prune
	h.redraw()
	h.settle()

	h.sendClick(center(syncDialogControlHit(t, h, gfx.RoleButton, h.app.text.Sync.FetchButton).Bounds))
	h.redraw()
	if s.dialog != syncDialogFetch || s.active() {
		t.Fatalf("after invalid fetch options: dialog=%v busy=%v, want dialog kept open and idle", s.dialog, s.active())
	}
	if !strings.Contains(s.fetchPlanErr, "Tag pruning requires pruning stale references") {
		t.Fatalf("fetchPlanErr = %q, want tag pruning error", s.fetchPlanErr)
	}
	if got := kernel.fetchCalls.Load(); got != 0 {
		t.Fatalf("GitFetch calls = %d, want 0", got)
	}
	if got := kernel.planCalls.Load(); got != 1 {
		t.Fatalf("GitFetchPlan calls = %d, want 1", got)
	}
	if !hasRejectedEvent(logger, "git_fetch_plan", "invalid_options") {
		t.Fatalf("expected operation_rejected git_fetch_plan/invalid_options, got %+v", loggedEvents(logger, operationRejectedEvent))
	}

	h.sendClick(center(syncDialogControlHit(t, h, gfx.RoleCheckbox, h.app.text.Sync.Prune).Bounds))
	h.redraw()
	if s.keepStale {
		t.Fatal("clicking Prune checkbox did not clear keepStale")
	}
	if s.fetchPlanErr != "" {
		t.Fatalf("fetchPlanErr = %q after toggling Prune, want cleared", s.fetchPlanErr)
	}

	h.sendClick(center(syncDialogControlHit(t, h, gfx.RoleButton, h.app.text.Sync.FetchButton).Bounds))
	h.await("fetch finished", func() bool {
		return s.dialog == syncDialogNone && !s.active() && h.app.notice == h.app.text.Sync.Fetched
	})
	if got := kernel.fetchCalls.Load(); got != 1 {
		t.Fatalf("GitFetch calls = %d, want 1", got)
	}
	if got := kernel.planCalls.Load(); got != 3 {
		t.Fatalf("GitFetchPlan calls = %d, want 3 (invalid + valid pre-submit + repo plan)", got)
	}
}

func TestFetchOptionsInvalidRemoteNameKeepsDialogOpenAndClearsOnEdit(t *testing.T) {
	h, p, _, kernel, logger := newFetchPlanHarness(t)
	h.app.openFetchOptions(p)
	s := &p.log.sync
	h.await("fetch settings loaded", func() bool { return s.dialog == syncDialogFetch && !s.settingsLoading })
	s.onlyRemote = true
	h.redraw()

	for _, bad := range []string{"--upload-pack=evil", "https://example.invalid/repo", "origin main", "origin.lock"} {
		beforeRejected := len(loggedEvents(logger, operationRejectedEvent))
		s.remote.SetText(bad)
		s.fetchPlanErr = ""
		h.redraw()
		h.app.submitFetchOptions(p)
		if s.dialog != syncDialogFetch || s.active() {
			t.Fatalf("remote %q: dialog=%v busy=%v, want kept open and idle", bad, s.dialog, s.active())
		}
		if s.fetchPlanErr == "" {
			t.Fatalf("remote %q: expected inline fetchPlanErr", bad)
		}
		if got := kernel.fetchCalls.Load(); got != 0 {
			t.Fatalf("remote %q: GitFetch calls = %d, want 0", bad, got)
		}
		events := loggedEvents(logger, operationRejectedEvent)
		if len(events) <= beforeRejected {
			t.Fatalf("remote %q: expected operation_rejected event", bad)
		}
		last := events[len(events)-1]
		if last.Fields["operation"] != "git_fetch_plan" || last.Fields["reason"] != "invalid_options" {
			t.Fatalf("remote %q: rejected event = %+v, want git_fetch_plan/invalid_options", bad, last)
		}
	}

	s.remote.SetText("origi")
	h.redraw()
	remoteHit := syncDialogControlHit(t, h, gfx.RoleTextField, h.app.text.Sync.RemoteName)
	h.sendClick(center(remoteHit.Bounds))
	if err := h.driver.Type("n"); err != nil {
		t.Fatalf("type into remote field: %v", err)
	}
	h.redraw()
	if s.fetchPlanErr != "" {
		t.Fatalf("fetchPlanErr = %q after typing in remote field, want cleared", s.fetchPlanErr)
	}
	if s.remote.Text() != "origin" {
		t.Fatalf("remote text = %q, want origin", s.remote.Text())
	}
	h.sendClick(center(syncDialogControlHit(t, h, gfx.RoleButton, h.app.text.Sync.FetchButton).Bounds))
	h.await("fetch succeeded", func() bool {
		return s.dialog == syncDialogNone && !s.active() && h.app.notice == h.app.text.Sync.Fetched
	})
	if got := kernel.fetchCalls.Load(); got != 1 {
		t.Fatalf("GitFetch calls = %d, want 1", got)
	}
}

func TestFetchOptionsRepositoryPlanRejectsUnconfiguredAndSkippedRemotesBeforeGitFetch(t *testing.T) {
	t.Run("unconfigured_remote", func(t *testing.T) {
		h, p, _, kernel, _ := newFetchPlanHarness(t)
		h.app.openFetchOptions(p)
		s := &p.log.sync
		h.await("fetch settings loaded", func() bool { return s.dialog == syncDialogFetch && !s.settingsLoading })
		s.onlyRemote = true
		s.remote.SetText("missing")
		h.redraw()
		h.app.submitFetchOptions(p)
		h.await("fetch failed", func() bool { return s.dialog == syncDialogNone && !s.active() && h.app.notice != "" })
		if got := kernel.fetchCalls.Load(); got != 0 {
			t.Fatalf("GitFetch calls = %d, want 0 when repo plan fails", got)
		}
		if got := kernel.planCalls.Load(); got != 2 {
			t.Fatalf("GitFetchPlan calls = %d, want 2 (pre-submit + repo plan)", got)
		}
		if !strings.Contains(h.app.notice, "Fetch remote is not configured") {
			t.Fatalf("notice = %q, want unconfigured remote message", h.app.notice)
		}
	})

	t.Run("all_remotes_skipped", func(t *testing.T) {
		h, p, dir, kernel, _ := newFetchPlanHarness(t)
		configPath := filepath.Join(dir, ".git", "config")
		existing, err := os.ReadFile(configPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(configPath, append(existing, []byte("\n[remote \"origin\"]\n\tskipFetchAll = true\n")...), 0o600); err != nil {
			t.Fatal(err)
		}
		h.app.openFetchOptions(p)
		s := &p.log.sync
		h.await("fetch settings loaded", func() bool { return s.dialog == syncDialogFetch && !s.settingsLoading })
		s.onlyRemote = false
		h.redraw()
		h.app.submitFetchOptions(p)
		h.await("fetch failed", func() bool { return s.dialog == syncDialogNone && !s.active() && h.app.notice != "" })
		if got := kernel.fetchCalls.Load(); got != 0 {
			t.Fatalf("GitFetch calls = %d, want 0 when all remotes are skipped", got)
		}
		if got := kernel.planCalls.Load(); got != 2 {
			t.Fatalf("GitFetchPlan calls = %d, want 2 (pre-submit + repo plan)", got)
		}
		if !strings.Contains(h.app.notice, "No configured remote is enabled for Fetch") {
			t.Fatalf("notice = %q, want skipped remote message", h.app.notice)
		}
	})
}

func TestFetchOptionsPlannerUnexpectedErrorAndCancellationLogging(t *testing.T) {
	t.Run("unexpected_error_logs_operation_failed", func(t *testing.T) {
		h, p, _, kernel, logger := newFetchPlanHarness(t)
		kernel.planFn = func(context.Context, core.GitFetchOptions, string) (core.GitFetchPlan, error) {
			return core.GitFetchPlan{}, context.DeadlineExceeded
		}
		h.app.openFetchOptions(p)
		s := &p.log.sync
		h.await("fetch settings loaded", func() bool { return s.dialog == syncDialogFetch && !s.settingsLoading })
		h.app.submitFetchOptions(p)
		if s.dialog != syncDialogFetch || s.active() {
			t.Fatalf("dialog=%v busy=%v, want kept open and idle", s.dialog, s.active())
		}
		if s.fetchPlanErr == "" {
			t.Fatal("expected inline fetchPlanErr on DeadlineExceeded")
		}
		if got := kernel.fetchCalls.Load(); got != 0 {
			t.Fatalf("GitFetch calls = %d, want 0", got)
		}
		if !hasFailedEvent(logger, operationFailedEvent, "git_fetch_plan") {
			t.Fatalf("expected operation_failed git_fetch_plan, got %+v", loggedEvents(logger, operationFailedEvent))
		}
		if hasRejectedEvent(logger, "git_fetch_plan", "invalid_options") {
			t.Fatal("unexpected operation_rejected for DeadlineExceeded")
		}
	})

	t.Run("project_cancellation_is_silent", func(t *testing.T) {
		h, p, _, kernel, logger := newFetchPlanHarness(t)
		kernel.planFn = func(context.Context, core.GitFetchOptions, string) (core.GitFetchPlan, error) {
			p.cancel()
			return core.GitFetchPlan{}, context.Canceled
		}
		h.app.openFetchOptions(p)
		s := &p.log.sync
		h.await("fetch settings loaded", func() bool { return s.dialog == syncDialogFetch && !s.settingsLoading })
		beforeFailed := len(loggedEvents(logger, operationFailedEvent))
		beforeRejected := len(loggedEvents(logger, operationRejectedEvent))
		h.app.submitFetchOptions(p)
		if got := kernel.fetchCalls.Load(); got != 0 {
			t.Fatalf("GitFetch calls = %d, want 0", got)
		}
		if len(loggedEvents(logger, operationFailedEvent)) != beforeFailed {
			t.Fatalf("unexpected operation_failed on project cancellation: %+v", loggedEvents(logger, operationFailedEvent))
		}
		if len(loggedEvents(logger, operationRejectedEvent)) != beforeRejected {
			t.Fatalf("unexpected operation_rejected on project cancellation: %+v", loggedEvents(logger, operationRejectedEvent))
		}
	})
}

func TestFetchOptionsSettingsErrorAndCancellationLogging(t *testing.T) {
	t.Run("timeout_logs_background_failed", func(t *testing.T) {
		h, p, _, kernel, logger := newFetchPlanHarness(t)
		kernel.settingsFn = func(context.Context, string) (core.GitFetchSettings, error) {
			return core.GitFetchSettings{}, context.DeadlineExceeded
		}
		h.app.openFetchOptions(p)
		s := &p.log.sync
		h.await("fetch settings failed", func() bool { return s.dialog == syncDialogFetch && !s.settingsLoading })
		if s.keepStale {
			t.Fatal("keepStale = true after settings read failure, want false")
		}
		wantNote := h.app.text.Sync.SettingsFailed(syncReason(context.DeadlineExceeded))
		if s.settingsNote != wantNote {
			t.Fatalf("settingsNote = %q, want %q", s.settingsNote, wantNote)
		}
		if !hasFailedEvent(logger, backgroundFailedEvent, "git_fetch_settings") {
			t.Fatalf("expected %s git_fetch_settings, got %+v", backgroundFailedEvent, loggedEvents(logger, backgroundFailedEvent))
		}
		for _, ev := range loggedEvents(logger, backgroundFailedEvent) {
			if ev.Fields["operation"] == "git_fetch_settings" && ev.Level != backgroundFailedLevel {
				t.Fatalf("git_fetch_settings level = %v, want %v", ev.Level, backgroundFailedLevel)
			}
		}
		if hasFailedEvent(logger, operationFailedEvent, "git_fetch_settings") {
			t.Fatalf("unexpected %s for background git_fetch_settings fallback: %+v", operationFailedEvent, loggedEvents(logger, operationFailedEvent))
		}
	})

	t.Run("project_cancellation_is_silent", func(t *testing.T) {
		h, p, _, kernel, logger := newFetchPlanHarness(t)
		kernel.settingsFn = func(context.Context, string) (core.GitFetchSettings, error) {
			p.cancel()
			return core.GitFetchSettings{}, context.Canceled
		}
		h.app.openFetchOptions(p)
		s := &p.log.sync
		h.await("fetch settings settled", func() bool { return s.dialog == syncDialogFetch && !s.settingsLoading })
		if s.settingsNote != "" {
			t.Fatalf("settingsNote = %q on project cancellation, want empty", s.settingsNote)
		}
		if countFailures(logger, "git_fetch_settings") != 0 {
			t.Fatalf("cancelled settings read logged a failure: %+v", loggedEvents(logger, backgroundFailedEvent))
		}
	})
}

// The log can refresh the operation state while the Fetch dialog reads its
// defaults. Control the two replies independently of the Git process.
type fetchRefreshKernel struct {
	fetchPlanTestKernel
	stateFn func(context.Context) error
}

func (k *fetchRefreshKernel) GitOperationState(ctx context.Context, _ string) (core.GitOperation, error) {
	return core.GitOperation{}, k.stateFn(ctx)
}

func TestFetchRefreshCancellationLogging(t *testing.T) {
	for _, tc := range []struct {
		name       string
		stateFirst bool
		stateErr   error
	}{
		{name: "state_first", stateFirst: true},
		{name: "settings_first"},
		{name: "state_timeout", stateErr: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Only the first reply observes project cancellation immediately.
			// The other waits for that reply, bounded even on test failure.
			first, second := newBlockingGate(t), newBlockingGate(t)
			replies, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			wait := func(ctx context.Context, leads bool) error {
				if leads {
					defer second.Release()
					return first.SignalAndWait(ctx)
				}
				if err := second.SignalAndWait(replies); err != nil {
					return err
				}
				return ctx.Err()
			}
			k := &fetchRefreshKernel{fetchPlanTestKernel: fetchPlanTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}}
			k.stateFn = func(ctx context.Context) error {
				err := wait(ctx, tc.stateFirst)
				if tc.stateErr != nil && err == context.Canceled {
					return tc.stateErr
				}
				return err
			}
			k.settingsFn = func(ctx context.Context, _ string) (core.GitFetchSettings, error) {
				return core.GitFetchSettings{}, wait(ctx, !tc.stateFirst)
			}
			h := newHarness(t, k)
			h.open(t.TempDir())
			h.settleChain()
			p := h.app.project
			p.git = gitState{loaded: true, status: core.GitStatus{RepositoryRoot: p.root, Branch: "main"}}
			logger := &treeRecordingLog{}
			h.app.logSink = logger
			h.app.loadGitOperation(p)
			h.app.openFetchOptions(p)
			first.AwaitStarted(t, "first read")
			second.AwaitStarted(t, "second read")
			p.cancel()
			h.settle()
			if s := &p.log.sync; s.settingsLoading || s.settingsNote != "" || countFailures(logger, "git_fetch_settings") != 0 {
				t.Fatalf("cancelled settings read did not finish silently: loading=%t note=%q", s.settingsLoading, s.settingsNote)
			}
			if got := hasFailedEvent(logger, backgroundFailedEvent, "git_operation_state"); got != (tc.stateErr != nil) || hasFailedEvent(logger, operationFailedEvent, "git_operation_state") {
				t.Fatalf("state failure logged=%t for %v, events: %+v", got, tc.stateErr, loggedEvents(logger, backgroundFailedEvent))
			}
		})
	}
}

func TestFetchOptionsCancelAndReopenClearsPlanError(t *testing.T) {
	h, p, _, _, _ := newFetchPlanHarness(t)
	h.app.openFetchOptions(p)
	s := &p.log.sync
	h.await("fetch settings loaded", func() bool { return s.dialog == syncDialogFetch && !s.settingsLoading })
	s.keepStale = true
	s.tags = 3
	h.app.submitFetchOptions(p)
	if s.fetchPlanErr == "" {
		t.Fatal("expected fetchPlanErr after invalid submission")
	}
	h.redraw()
	h.sendClick(center(syncDialogControlHit(t, h, gfx.RoleButton, h.app.text.Branch.Cancel).Bounds))
	h.redraw()
	if s.dialog != syncDialogNone || s.fetchPlanErr != "" {
		t.Fatalf("after Cancel: dialog=%v fetchPlanErr=%q, want closed and cleared", s.dialog, s.fetchPlanErr)
	}

	h.app.openFetchOptions(p)
	h.await("fetch settings reloaded", func() bool { return s.dialog == syncDialogFetch && !s.settingsLoading })
	s.keepStale = true
	s.tags = 3
	h.app.submitFetchOptions(p)
	if s.fetchPlanErr == "" {
		t.Fatal("expected fetchPlanErr before Escape dismiss")
	}
	h.redraw()
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatalf("press Escape: %v", err)
	}
	h.redraw()
	if s.dialog != syncDialogNone || s.fetchPlanErr != "" {
		t.Fatalf("after Escape: dialog=%v fetchPlanErr=%q, want closed and cleared", s.dialog, s.fetchPlanErr)
	}

	s.fetchPlanErr = "stale"
	h.app.openFetchOptions(p)
	if s.fetchPlanErr != "" {
		t.Fatalf("openFetchOptions left stale fetchPlanErr=%q", s.fetchPlanErr)
	}
}
