package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logwindow"
	"github.com/vivaui/viva/gfx"
)

type updatePlanTestKernel struct {
	gitKernel
	fetchCalls      atomic.Int32
	pullCalls       atomic.Int32
	snapshotMu      sync.Mutex
	snapshotStorage []string
}

func (k *updatePlanTestKernel) SnapshotHistoryBatch(ctx context.Context, workspaceRoot, storageRoot, reason string, paths []string, vcs *core.HistorySnapshotVcs, actor *core.HistoryActor, policy core.HistoryPolicy) (core.HistorySnapshotBatch, error) {
	k.snapshotMu.Lock()
	k.snapshotStorage = append(k.snapshotStorage, storageRoot)
	k.snapshotMu.Unlock()
	return k.gitKernel.SnapshotHistoryBatch(ctx, workspaceRoot, storageRoot, reason, paths, vcs, actor, policy)
}

func (k *updatePlanTestKernel) GitFetch(ctx context.Context, root string, options *core.GitFetchOptions) error {
	k.fetchCalls.Add(1)
	return k.gitKernel.GitFetch(ctx, root, options)
}

func (k *updatePlanTestKernel) GitPullFrom(ctx context.Context, root string, source core.GitReference, strategy core.GitPullStrategy) error {
	k.pullCalls.Add(1)
	return k.gitKernel.GitPullFrom(ctx, root, source, strategy)
}

type recordedUpdatePlanEvent struct {
	op     string
	level  core.LogLevel
	event  string
	fields map[string]any
}

type updatePlanLogSink struct {
	logwindow.Source
	mu     sync.Mutex
	events []recordedUpdatePlanEvent
}

func (l *updatePlanLogSink) Emit(level core.LogLevel, event, op string, fields map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, recordedUpdatePlanEvent{op: op, level: level, event: event, fields: fields})
}

func (l *updatePlanLogSink) hasRejected(operation, reason string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, ev := range l.events {
		if ev.event != operationRejectedEvent || ev.op == "" {
			continue
		}
		if ev.fields["operation"] == operation && ev.fields["reason"] == reason {
			return true
		}
	}
	return false
}

func openGitLogHarnessWithKernel(t *testing.T, kernel Kernel, dir string) (*harness, *project, *updatePlanLogSink) {
	t.Helper()
	logger := &updatePlanLogSink{}
	h := newHarness(t, kernel)
	h.app.delays = logDelays{}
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
	return h, p, logger
}

// linkedWorktreeSyncFixture builds a bare origin, a main clone on main, a linked worktree
// checked out on feature (outside main), and an independent clone to push remote commits.
func linkedWorktreeSyncFixture(t *testing.T) (dir, wtFeature, otherFeature string) {
	t.Helper()
	seed := newTestRepository(t)
	if err := os.WriteFile(filepath.Join(seed, "feature.txt"), []byte("v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, seed, "add", "feature.txt")
	gitRun(t, seed, "commit", "-m", "initial")

	bare := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, seed, "clone", "--bare", seed, bare)

	dir = filepath.Join(t.TempDir(), "main-repo")
	gitRun(t, seed, "clone", bare, dir)
	gitRun(t, dir, "checkout", "-b", "feature")
	gitRun(t, dir, "push", "-u", "origin", "feature")
	gitRun(t, dir, "checkout", "main")

	wtRaw := filepath.Join(t.TempDir(), "wt-feature")
	gitRun(t, dir, "worktree", "add", wtRaw, "feature")
	resolvedWT, err := filepath.EvalSymlinks(wtRaw)
	if err != nil {
		t.Fatal(err)
	}
	wtFeature = resolvedWT

	otherFeature = filepath.Join(t.TempDir(), "other-feature")
	gitRun(t, seed, "clone", "-b", "feature", bare, otherFeature)
	return dir, wtFeature, otherFeature
}

func TestUpdateBranchAtRoutesLinkedWorktreeCheckoutThroughCorePlan(t *testing.T) {
	t.Run("linked_worktree_fast_forwards_and_snapshots_checkout", func(t *testing.T) {
		dir, wtFeature, otherFeature := linkedWorktreeSyncFixture(t)
		if err := os.WriteFile(filepath.Join(otherFeature, "feature.txt"), []byte("v2\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, otherFeature, "add", "feature.txt")
		gitRun(t, otherFeature, "commit", "-m", "v2")
		gitRun(t, otherFeature, "push", "origin", "HEAD")

		h, p, _ := openGitLogHarnessWithKernel(t, &updatePlanTestKernel{gitKernel: gitKernel{core.NewClient()}}, dir)
		featureRef, ok := p.log.findReference("refs/heads/feature")
		if !ok || featureRef.IsCurrent || featureRef.UpstreamShortName != "origin/feature" {
			t.Fatalf("feature ref = %+v (ok=%v), want non-current local branch tracking origin/feature", featureRef, ok)
		}

		h.app.updateBranchAt(p, dir, featureRef, surfaceContextMenu)
		h.await("linked worktree branch update finishes", func() bool { return !p.log.sync.active() })

		if want := h.app.text.Sync.Updated("feature"); h.app.notice != want {
			t.Fatalf("notice = %q, want %q", h.app.notice, want)
		}
		gotBytes, err := os.ReadFile(filepath.Join(wtFeature, "feature.txt"))
		if err != nil || string(gotBytes) != "v2\n" {
			t.Fatalf("wt-feature feature.txt = %q (err=%v), want v2", string(gotBytes), err)
		}
		if got, want := gitRun(t, wtFeature, "rev-parse", "HEAD"), gitRun(t, otherFeature, "rev-parse", "HEAD"); got != want {
			t.Fatalf("wt-feature HEAD = %s, want %s", got, want)
		}
		if got := gitRun(t, dir, "branch", "--show-current"); got != "main" {
			t.Fatalf("main clone switched to %q", got)
		}
		if saved := awaitHistory(t, h, wtFeature, "feature.txt", "beforeVcsUpdate")["beforeVcsUpdate"]; saved != "v1\n" {
			t.Fatalf("wt-feature beforeVcsUpdate = %q, want v1", saved)
		}
		storageMain, ok := h.app.localHistoryDirectory(dir)
		if !ok {
			t.Fatal("missing main local history directory")
		}
		mainEntries, err := core.NewClient().HistoryEntries(t.Context(), dir, storageMain, "feature.txt")
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(mainEntries, func(e core.HistoryEntry) bool { return e.Reason == "beforeVcsUpdate" }) {
			t.Fatalf("main repo history unexpectedly recorded linked worktree beforeVcsUpdate: %+v", mainEntries)
		}
	})

	t.Run("linked_worktree_local_changes_blocked_and_logged", func(t *testing.T) {
		dir, wtFeature, otherFeature := linkedWorktreeSyncFixture(t)
		if err := os.WriteFile(filepath.Join(otherFeature, "remote-only.txt"), []byte("remote\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, otherFeature, "add", "remote-only.txt")
		gitRun(t, otherFeature, "commit", "-m", "remote-only")
		gitRun(t, otherFeature, "push", "origin", "HEAD")

		if err := os.WriteFile(filepath.Join(wtFeature, "feature.txt"), []byte("dirty local\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		beforeHead := gitRun(t, wtFeature, "rev-parse", "HEAD")

		h, p, logger := openGitLogHarnessWithKernel(t, &updatePlanTestKernel{gitKernel: gitKernel{core.NewClient()}}, dir)
		featureRef, ok := p.log.findReference("refs/heads/feature")
		if !ok {
			t.Fatal("missing feature ref")
		}
		h.app.updateBranchAt(p, dir, featureRef, surfaceContextMenu)
		h.await("blocked linked worktree update finishes", func() bool { return !p.log.sync.active() })

		if got := gitRun(t, wtFeature, "rev-parse", "HEAD"); got != beforeHead {
			t.Fatalf("wt-feature HEAD moved to %s despite local changes", got)
		}
		if want := i18n.SharedFormat(h.app.language(), "desktop.sync.localChanges", map[string]string{"name": "feature"}); h.app.notice != want {
			t.Fatalf("notice = %q, want %q", h.app.notice, want)
		}
		if !logger.hasRejected("git_update_branch", "local_changes") {
			t.Fatalf("missing operation_rejected(git_update_branch, local_changes); events=%+v", logger.events)
		}
	})

	t.Run("linked_worktree_diverged_blocked_not_fast_forward", func(t *testing.T) {
		dir, wtFeature, otherFeature := linkedWorktreeSyncFixture(t)
		publishCommit(t, otherFeature, "upstream-div.txt")
		if err := os.WriteFile(filepath.Join(wtFeature, "local-div.txt"), []byte("local\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, wtFeature, "add", "local-div.txt")
		gitRun(t, wtFeature, "commit", "-m", "local-div")
		beforeHead := gitRun(t, wtFeature, "rev-parse", "HEAD")

		h, p, logger := openGitLogHarnessWithKernel(t, &updatePlanTestKernel{gitKernel: gitKernel{core.NewClient()}}, dir)
		featureRef, ok := p.log.findReference("refs/heads/feature")
		if !ok {
			t.Fatal("missing feature ref")
		}
		h.app.updateBranchAt(p, dir, featureRef, surfaceContextMenu)
		h.await("diverged linked worktree update finishes", func() bool { return !p.log.sync.active() })

		if p.log.sync.dialog != syncDialogNone {
			t.Fatalf("non-current linked worktree opened diverged dialog %v", p.log.sync.dialog)
		}
		if got := gitRun(t, wtFeature, "rev-parse", "HEAD"); got != beforeHead {
			t.Fatalf("wt-feature HEAD moved to %s on diverged non-interactive update", got)
		}
		if want := i18n.SharedFormat(h.app.language(), "desktop.sync.notFastForward", map[string]string{"name": "feature"}); h.app.notice != want {
			t.Fatalf("notice = %q, want %q", h.app.notice, want)
		}
		if !logger.hasRejected("git_update_branch", "not_fast_forward") {
			t.Fatalf("missing operation_rejected(git_update_branch, not_fast_forward); events=%+v", logger.events)
		}
	})

	t.Run("no_upstream_blocks_via_core_route_before_fetch", func(t *testing.T) {
		dir, _, _ := linkedWorktreeSyncFixture(t)
		gitRun(t, dir, "branch", "orphan")
		kernel := &updatePlanTestKernel{gitKernel: gitKernel{core.NewClient()}}
		h, p, logger := openGitLogHarnessWithKernel(t, kernel, dir)
		orphanRef, ok := p.log.findReference("refs/heads/orphan")
		if !ok || orphanRef.UpstreamShortName != "" {
			t.Fatalf("orphan ref = %+v (ok=%v)", orphanRef, ok)
		}
		beforeFetches := kernel.fetchCalls.Load()

		h.app.updateBranchAt(p, dir, orphanRef, surfaceContextMenu)
		h.await("no-upstream update finishes", func() bool { return !p.log.sync.active() })

		if after := kernel.fetchCalls.Load(); after != beforeFetches {
			t.Fatalf("GitFetch called %d times on noUpstream route, want 0", after-beforeFetches)
		}
		if want := h.app.text.Sync.NoUpstream("orphan"); h.app.notice != want {
			t.Fatalf("notice = %q, want %q", h.app.notice, want)
		}
		if !logger.hasRejected("git_update_branch", "no_upstream") {
			t.Fatalf("missing operation_rejected(git_update_branch, no_upstream); events=%+v", logger.events)
		}
	})

	t.Run("unchecked_out_branch_fast_forwards_in_place", func(t *testing.T) {
		dir, wtFeature, otherFeature := linkedWorktreeSyncFixture(t)
		_ = wtFeature
		gitRun(t, dir, "branch", "--track", "side", "origin/feature")
		publishCommit(t, otherFeature, "side-in-place.txt")

		h, p, _ := openGitLogHarnessWithKernel(t, &updatePlanTestKernel{gitKernel: gitKernel{core.NewClient()}}, dir)
		sideRef, ok := p.log.findReference("refs/heads/side")
		if !ok || sideRef.IsCurrent {
			t.Fatalf("side ref = %+v (ok=%v)", sideRef, ok)
		}
		h.app.updateBranchAt(p, dir, sideRef, surfaceContextMenu)
		h.await("unchecked-out branch update finishes", func() bool { return !p.log.sync.active() })

		if want := h.app.text.Sync.Updated("side"); h.app.notice != want {
			t.Fatalf("notice = %q, want %q", h.app.notice, want)
		}
		if got, want := gitRun(t, dir, "rev-parse", "side"), gitRun(t, otherFeature, "rev-parse", "HEAD"); got != want {
			t.Fatalf("side = %s, want %s", got, want)
		}
	})

	t.Run("stale_non_current_branch_checked_out_in_current_worktree_opens_diverged_dialog", func(t *testing.T) {
		dir, _, otherFeature := linkedWorktreeSyncFixture(t)
		gitRun(t, dir, "branch", "-u", "origin/feature", "main")
		publishCommit(t, otherFeature, "stale-remote.txt")
		if err := os.WriteFile(filepath.Join(dir, "stale-local.txt"), []byte("local\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "stale-local.txt")
		gitRun(t, dir, "commit", "-m", "stale-local")

		h, p, _ := openGitLogHarnessWithKernel(t, &updatePlanTestKernel{gitKernel: gitKernel{core.NewClient()}}, dir)
		mainRef, ok := p.log.findReference("refs/heads/main")
		if !ok {
			t.Fatal("missing main ref")
		}
		// Simulate stale UI state where IsCurrent is false even though main is checked out in dir.
		mainRef.IsCurrent = false
		h.app.updateBranchAt(p, dir, mainRef, surfaceContextMenu)
		h.await("stale non-current diverged update finishes", func() bool { return !p.log.sync.active() })

		if p.log.sync.dialog != syncDialogDiverged || p.log.sync.branch != "main" {
			t.Fatalf("dialog = %v branch = %q, want syncDialogDiverged for main", p.log.sync.dialog, p.log.sync.branch)
		}
	})
}

func TestSubmitPullAndRunRefPullGateThroughCoreUpdatePlan(t *testing.T) {
	t.Run("submitPull_blocked_by_local_changes", func(t *testing.T) {
		dir, _, otherFeature := linkedWorktreeSyncFixture(t)
		gitRun(t, dir, "branch", "-u", "origin/main", "main")
		publishCommit(t, otherFeature, "remote-new.txt")
		if err := os.WriteFile(filepath.Join(dir, "feature.txt"), []byte("dirty tracked change\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		beforeHead := gitRun(t, dir, "rev-parse", "HEAD")

		kernel := &updatePlanTestKernel{gitKernel: gitKernel{core.NewClient()}}
		h, p, logger := openGitLogHarnessWithKernel(t, kernel, dir)
		h.app.openPullDialog(p)
		h.await("pull dialog loaded", func() bool { return !p.log.sync.pull.loading })

		beforePulls := kernel.pullCalls.Load()
		h.app.submitPull(p)
		h.await("submitPull finishes", func() bool { return !p.log.sync.active() })

		if after := kernel.pullCalls.Load(); after != beforePulls {
			t.Fatalf("GitPullFrom called %d times despite local changes", after-beforePulls)
		}
		if got := gitRun(t, dir, "rev-parse", "HEAD"); got != beforeHead {
			t.Fatalf("HEAD moved to %s despite local changes", got)
		}
		if want := i18n.SharedFormat(h.app.language(), "desktop.sync.localChanges", map[string]string{"name": "origin/main"}); h.app.notice != want {
			t.Fatalf("notice = %q, want %q", h.app.notice, want)
		}
		if !logger.hasRejected("git_pull", "local_changes") {
			t.Fatalf("missing operation_rejected(git_pull, local_changes); events=%+v", logger.events)
		}
	})

	t.Run("runRefPull_blocked_by_local_changes", func(t *testing.T) {
		dir, _, otherFeature := linkedWorktreeSyncFixture(t)
		publishCommit(t, otherFeature, "remote-refpull.txt")
		if err := os.WriteFile(filepath.Join(dir, "feature.txt"), []byte("dirty tracked change\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		beforeHead := gitRun(t, dir, "rev-parse", "HEAD")

		kernel := &updatePlanTestKernel{gitKernel: gitKernel{core.NewClient()}}
		h, p, logger := openGitLogHarnessWithKernel(t, kernel, dir)
		beforePulls := kernel.pullCalls.Load()
		p.gitHistory.integrate = historyIntegrateState{
			open:      true,
			root:      dir,
			operation: refPullRebase,
			reference: core.GitReference{FullName: "refs/remotes/origin/feature", ShortName: "origin/feature", Kind: "remote"},
		}
		h.app.runRefIntegration(p)
		h.await("runRefPull finishes", func() bool { return !p.log.sync.active() })

		if after := kernel.pullCalls.Load(); after != beforePulls {
			t.Fatalf("GitPullFrom called %d times despite local changes", after-beforePulls)
		}
		if got := gitRun(t, dir, "rev-parse", "HEAD"); got != beforeHead {
			t.Fatalf("HEAD moved to %s despite local changes", got)
		}
		if want := i18n.SharedFormat(h.app.language(), "desktop.sync.localChanges", map[string]string{"name": "origin/feature"}); h.app.notice != want {
			t.Fatalf("notice = %q, want %q", h.app.notice, want)
		}
		if !logger.hasRejected("git_pull", "local_changes") {
			t.Fatalf("missing operation_rejected(git_pull, local_changes); events=%+v", logger.events)
		}
	})

	t.Run("submitPull_ffOnly_blocked_when_diverged", func(t *testing.T) {
		dir, _, otherFeature := linkedWorktreeSyncFixture(t)
		gitRun(t, dir, "branch", "-u", "origin/feature", "main")
		publishCommit(t, otherFeature, "upstream-ff.txt")
		gitRun(t, dir, "fetch", "origin")
		if err := os.WriteFile(filepath.Join(dir, "local-ff.txt"), []byte("local\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "local-ff.txt")
		gitRun(t, dir, "commit", "-m", "local-ff")
		beforeHead := gitRun(t, dir, "rev-parse", "HEAD")

		kernel := &updatePlanTestKernel{gitKernel: gitKernel{core.NewClient()}}
		h, p, logger := openGitLogHarnessWithKernel(t, kernel, dir)
		h.app.openPullDialog(p)
		h.await("pull dialog loaded", func() bool { return !p.log.sync.pull.loading })
		p.log.sync.pull.strategy = slices.Index(pullStrategies, core.GitPullFastForward)
		if p.log.sync.pull.strategy < 0 {
			t.Fatal("missing ffOnly pull strategy")
		}

		beforePulls := kernel.pullCalls.Load()
		h.app.submitPull(p)
		h.await("submitPull ffOnly finishes", func() bool { return !p.log.sync.active() })

		if after := kernel.pullCalls.Load(); after != beforePulls {
			t.Fatalf("GitPullFrom called %d times on diverged ffOnly pull", after-beforePulls)
		}
		if got := gitRun(t, dir, "rev-parse", "HEAD"); got != beforeHead {
			t.Fatalf("HEAD moved to %s on blocked ffOnly pull", got)
		}
		if want := i18n.SharedFormat(h.app.language(), "desktop.sync.notFastForward", map[string]string{"name": "origin/feature"}); h.app.notice != want {
			t.Fatalf("notice = %q, want %q", h.app.notice, want)
		}
		if !logger.hasRejected("git_pull", "not_fast_forward") {
			t.Fatalf("missing operation_rejected(git_pull, not_fast_forward); events=%+v", logger.events)
		}
	})

	t.Run("explicit_source_succeeds_without_configured_upstream", func(t *testing.T) {
		dir, _, otherFeature := linkedWorktreeSyncFixture(t)
		publishCommit(t, otherFeature, "explicit-one.txt")
		// main has no configured upstream, yet pulling explicit origin/feature must succeed.
		h, p, _ := openGitLogHarnessWithKernel(t, &updatePlanTestKernel{gitKernel: gitKernel{core.NewClient()}}, dir)
		h.app.openPullDialog(p)
		h.await("pull dialog loaded", func() bool { return !p.log.sync.pull.loading })
		p.log.sync.pull.strategy = slices.Index(pullStrategies, core.GitPullMerge)
		branchIdx := slices.IndexFunc(p.log.sync.pull.pickedBranches(), func(r core.GitReference) bool {
			return r.FullName == "refs/remotes/origin/feature"
		})
		if branchIdx < 0 {
			t.Fatal("missing origin/feature in pull branches")
		}
		p.log.sync.pull.branch = branchIdx

		h.app.submitPull(p)
		h.await("submitPull explicit source finishes", func() bool { return !p.log.sync.active() })

		if want := h.app.text.Sync.Updated("origin/feature"); h.app.notice != want {
			t.Fatalf("notice = %q, want %q", h.app.notice, want)
		}
		if _, err := os.Stat(filepath.Join(dir, "explicit-one.txt")); err != nil {
			t.Fatalf("explicit pull did not bring file: %v", err)
		}

		publishCommit(t, otherFeature, "explicit-two.txt")
		h.app.runRefPull(p, historyIntegrateState{
			root:      dir,
			operation: refPullRebase,
			reference: core.GitReference{FullName: "refs/remotes/origin/feature", ShortName: "origin/feature", Kind: "remote"},
		})
		h.await("runRefPull explicit source finishes", func() bool { return !p.log.sync.active() })
		if want := h.app.text.Sync.Updated("origin/feature"); h.app.notice != want {
			t.Fatalf("notice after runRefPull = %q, want %q", h.app.notice, want)
		}
		if _, err := os.Stat(filepath.Join(dir, "explicit-two.txt")); err != nil {
			t.Fatalf("runRefPull did not bring file: %v", err)
		}
	})
}

func TestUpdateBranchCommandDisabledOnDetachedHead(t *testing.T) {
	dir := newTestRepository(t)
	gitRun(t, dir, "checkout", "--detach", "HEAD")

	h := newHarness(t, gitKernel{core.NewClient()})
	h.app.delays = logDelays{}
	h.app.openProject(dir)
	p := h.app.project
	h.await("git status loaded", func() bool { return p.git.loaded })
	if got := p.git.branch(); got != "detached" {
		t.Fatalf("p.git.branch() = %q, want detached", got)
	}

	var found command
	for _, cmd := range h.app.commands() {
		if cmd.id == "git.updateBranch" {
			found = cmd
			break
		}
	}
	if found.id == "" {
		t.Fatal("missing git.updateBranch command")
	}
	if found.enabled {
		t.Fatalf("git.updateBranch enabled = true on detached HEAD (log.current=%q, git.branch=%q)", p.log.current, p.git.branch())
	}

	h.app.updateCurrentBranch(p, surfacePalette)
	if p.log.sync.active() {
		t.Fatal("updateCurrentBranch started sync on detached HEAD")
	}

	// Simulate an external detach detected by repository status before the log view reloads.
	p.log.current = "main"
	if got := currentUpdateBranchName(p); got != "" {
		t.Fatalf("currentUpdateBranchName with stale log.current on detached HEAD = %q, want empty", got)
	}
}

type gatedRefsUpdatePlanKernel struct {
	gitKernel
	gate chan struct{}
	once sync.Once
}

func (k *gatedRefsUpdatePlanKernel) release() {
	k.once.Do(func() { close(k.gate) })
}

func (k *gatedRefsUpdatePlanKernel) GitReferences(ctx context.Context, root string) (core.GitReferences, error) {
	select {
	case <-k.gate:
		return k.gitKernel.GitReferences(ctx, root)
	case <-ctx.Done():
		return core.GitReferences{}, ctx.Err()
	}
}

func TestLogMenuUpdateBranchMatchesCurrentBranchState(t *testing.T) {
	openMenuItem := func(t *testing.T, h *harness, p *project) gfx.Hit {
		t.Helper()
		h.clickNamed(h.app.text.Git.Actions)
		if p.log.popover != logPopoverMenu {
			t.Fatalf("popover = %v after clicking %q, want logPopoverMenu", p.log.popover, h.app.text.Git.Actions)
		}
		hit, ok := h.popupHitEntry(h.app.text.Git.UpdateBranch)
		if !ok {
			t.Fatalf("missing menu item %q", h.app.text.Git.UpdateBranch)
		}
		return hit
	}
	closeMenu := func(t *testing.T, h *harness, p *project) {
		t.Helper()
		if p.log.popover != logPopoverMenu {
			return
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if p.log.popover != logPopoverNone {
			t.Fatalf("popover = %v after Escape, want logPopoverNone", p.log.popover)
		}
	}

	t.Run("enabled_before_log_loads_when_repository_has_branch", func(t *testing.T) {
		dir := newTestRepository(t)
		gitRun(t, dir, "commit", "-am", "second")
		bare := filepath.Join(t.TempDir(), "origin.git")
		gitRun(t, dir, "clone", "--bare", dir, bare)
		gitRun(t, dir, "remote", "add", "origin", bare)
		gitRun(t, dir, "fetch", "origin")
		gitRun(t, dir, "branch", "-u", "origin/main", "main")
		other := filepath.Join(t.TempDir(), "other")
		gitRun(t, dir, "clone", bare, other)
		publishCommit(t, other, "before-log-update.txt")

		kernel := &gatedRefsUpdatePlanKernel{
			gitKernel: gitKernel{core.NewClient()},
			gate:      make(chan struct{}),
		}

		h := newHarness(t, kernel)
		defer kernel.release()
		h.app.delays = logDelays{}
		h.app.openProject(dir)
		p := h.app.project
		h.app.layout.gitTab = gitTabLog
		h.await("repository status", func() bool { return p.git.loaded })
		if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
			h.sendClick(center(h.button(itemGit)))
		}
		h.await("git actions button shown", func() bool {
			_, ok := h.findPageHit(h.app.text.Git.Actions)
			return ok
		})
		if p.log.current != "" || p.git.branch() != "main" {
			t.Fatalf("precondition failed: log.current=%q git.branch=%q", p.log.current, p.git.branch())
		}

		h.sendNamed(h.app.text.Git.Actions)
		h.await("log menu opened", func() bool {
			if p.log.popover != logPopoverMenu {
				return false
			}
			_, ok := h.popupHitEntry(h.app.text.Git.UpdateBranch)
			return ok
		})
		hit, ok := h.popupHitEntry(h.app.text.Git.UpdateBranch)
		if !ok {
			t.Fatalf("missing menu item %q", h.app.text.Git.UpdateBranch)
		}
		if hit.Disabled {
			t.Fatalf("Update Current Branch disabled while log.current=%q and git.branch=%q", p.log.current, p.git.branch())
		}
		h.sendClick(center(hit.Bounds))
		h.await("updateCurrentBranch from Git menu finishes", func() bool {
			return !p.log.sync.active() && h.app.notice == h.app.text.Sync.Updated("main")
		})
		kernel.release()
		h.awaitLogReady(p)
		if got, want := gitRun(t, dir, "rev-parse", "HEAD"), gitRun(t, other, "rev-parse", "HEAD"); got != want {
			t.Fatalf("HEAD = %s, want %s after menu update", got, want)
		}
	})

	t.Run("disabled_on_detached_head_and_busy_while_enabled_on_branch", func(t *testing.T) {
		dir := newTestRepository(t)
		h, p, _ := openGitLogHarnessWithKernel(t, gitKernel{core.NewClient()}, dir)
		if p.log.current != "main" || p.git.branch() != "main" {
			t.Fatalf("initial branch state: log.current=%q git.branch=%q", p.log.current, p.git.branch())
		}

		// Enabled on a checked-out branch when idle.
		if hit := openMenuItem(t, h, p); hit.Disabled {
			t.Fatalf("Update Current Branch unexpectedly disabled on %q", p.log.current)
		}
		closeMenu(t, h, p)

		// Another operation leaves it available; the update of the same branch does not.
		run := &syncRun{root: p.logRepositoryRoot(), operation: "git_push", cancel: func() {}}
		p.log.sync.runs = []*syncRun{run}
		h.settle()
		if hit := openMenuItem(t, h, p); hit.Disabled {
			t.Fatal("Update Current Branch waits for a push")
		}
		closeMenu(t, h, p)
		run.operation, run.label = "git_update_branch", h.app.text.Sync.Updating("main")
		h.settle()
		if hit := openMenuItem(t, h, p); !hit.Disabled {
			t.Fatal("Update Current Branch can be started twice")
		}
		closeMenu(t, h, p)
		p.log.sync.runs = nil
		h.settle()

		// External detach with stale log.current == "main" before log reloads.
		gitRun(t, dir, "checkout", "--detach", "HEAD")
		h.app.reloadGit(p)
		h.await("detached git status", func() bool { return p.git.branch() == "detached" })
		p.log.current = "main"
		h.settle()
		hit := openMenuItem(t, h, p)
		if !hit.Disabled {
			t.Fatalf("Update Current Branch enabled on detached HEAD with stale log.current=%q", p.log.current)
		}
		h.click(center(hit.Bounds))
		h.settleChain()
		if p.log.sync.active() {
			t.Fatal("clicking disabled Update Current Branch started sync on detached HEAD")
		}
		closeMenu(t, h, p)

		// Literal "detached" in log.current must also keep the item disabled.
		p.log.current = "detached"
		h.settle()
		if hit := openMenuItem(t, h, p); !hit.Disabled {
			t.Fatalf("Update Current Branch enabled when log.current=%q", p.log.current)
		}
		closeMenu(t, h, p)

		// Reloaded log on detached HEAD (log.current == "") also keeps the item disabled.
		h.app.loadLog(p)
		h.await("reloaded log on detached HEAD", func() bool { return !p.log.loading && p.log.current == "" })
		h.settle()
		if hit := openMenuItem(t, h, p); !hit.Disabled {
			t.Fatalf("Update Current Branch enabled on reloaded detached HEAD (log.current=%q)", p.log.current)
		}
		closeMenu(t, h, p)
	})
}

func TestPrepareCheckoutHistorySnapshotKeepsProjectRootForSubdirectoryProject(t *testing.T) {
	repoDir := newTestRepository(t)
	subdir := filepath.Join(repoDir, "nested", "app")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(subdir, "tracked.txt")
	if err := os.WriteFile(file, []byte("v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repoDir, "add", "nested/app/tracked.txt")
	gitRun(t, repoDir, "commit", "-m", "initial subdir file")
	if err := os.WriteFile(file, []byte("v2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	kernel := &updatePlanTestKernel{gitKernel: gitKernel{core.NewClient()}}
	h := newHarness(t, kernel)
	h.app.openProject(subdir)
	p := h.app.project
	h.await("git repository loaded", func() bool { return p.git.loaded })

	snapshot := h.app.prepareCheckoutHistorySnapshot(p, repoDir)
	if snapshot == nil {
		t.Fatal("prepareCheckoutHistorySnapshot returned nil")
	}
	snapshot.take(t.Context(), repoDir, "beforeVcsUpdate", &core.HistorySnapshotVcs{RepositoryRoot: repoDir, WorkingChanges: true})

	kernel.snapshotMu.Lock()
	gotStorage := slices.Clone(kernel.snapshotStorage)
	kernel.snapshotMu.Unlock()
	if len(gotStorage) != 1 {
		t.Fatalf("SnapshotHistoryBatch calls = %d (%+v), want 1", len(gotStorage), gotStorage)
	}
	wantStorage := localHistoryDirectoryAt(h.app.store.Dir(), p.root)
	if gotStorage[0] != wantStorage {
		t.Fatalf("snapshot storage = %q, want %q for project subdirectory under repoRoot", gotStorage[0], wantStorage)
	}
}
