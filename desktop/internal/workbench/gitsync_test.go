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
)

// syncFixture opens a repository that tracks a local bare origin on the log tab, and
// returns a second clone that publishes commits to that origin.
func syncFixture(t *testing.T) (h *harness, p *project, dir, other string) {
	t.Helper()
	dir, other = syncRepositories(t)
	h, p = openGitLogFixture(t, dir)
	return h, p, dir, other
}

func syncRepositories(t *testing.T) (dir, other string) {
	t.Helper()
	dir = newTestRepository(t)
	gitRun(t, dir, "commit", "-am", "second")
	bare := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, dir, "clone", "--bare", dir, bare)
	gitRun(t, dir, "remote", "add", "origin", bare)
	gitRun(t, dir, "fetch", "origin")
	gitRun(t, dir, "branch", "-u", "origin/main", "main")
	other = filepath.Join(t.TempDir(), "other")
	gitRun(t, dir, "clone", bare, other)
	return dir, other
}

func openGitLogFixture(t *testing.T, dir string) (*harness, *project) {
	t.Helper()
	h := newHarness(t, gitKernel{core.NewClient()})
	h.app.delays = logDelays{}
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
	return h, p
}

func (h *harness) awaitLogReady(p *project) {
	h.t.Helper()
	h.await("Git log", func() bool { return p.log.started && !p.log.loading && p.log.current != "" })
}

func publishCommit(t *testing.T, clone, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(clone, name), []byte(name+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, clone, "add", name)
	gitRun(t, clone, "commit", "-m", name)
	gitRun(t, clone, "push", "origin", "HEAD")
}

func TestLogFetchAllRefreshesTheReferences(t *testing.T) {
	h, p, dir, other := syncFixture(t)
	publishCommit(t, other, "fetched.txt")
	h.app.fetchAll(p, surfaceButton)
	if !p.log.sync.active() {
		t.Fatal("no operation is shown while the fetch runs")
	}
	h.settle()
	h.settle()
	if p.log.sync.active() || h.app.notice != h.app.text.Sync.Fetched {
		t.Fatalf("after the fetch: busy %v, notice %q", p.log.sync.active(), h.app.notice)
	}
	if got := gitRun(t, dir, "rev-list", "--count", "main..origin/main"); got != "1" {
		t.Fatalf("commits fetched = %q, want 1", got)
	}
}

func TestLogFetchOptionsFetchOneRemoteAndReportAFailure(t *testing.T) {
	h, p, _, _ := syncFixture(t)
	h.app.openFetchOptions(p)
	h.settle()
	s := &p.log.sync
	s.onlyRemote = true
	s.remote.SetText("missing")
	h.settle()
	h.app.submitFetchOptions(p)
	h.settle()
	h.settle()
	if s.dialog != syncDialogNone || s.active() {
		t.Fatalf("dialog %v busy %v after submitting", s.dialog, s.active())
	}
	if !strings.HasPrefix(h.app.notice, strings.SplitN(h.app.text.Sync.FetchFailed("\x00"), "\x00", 2)[0]) {
		t.Fatalf("notice = %q, want a fetch failure", h.app.notice)
	}
	h.app.openFetchOptions(p)
	h.settle()
	s.onlyRemote = true
	s.remote.SetText("origin")
	s.tags = 1
	h.app.submitFetchOptions(p)
	h.settle()
	h.settle()
	if h.app.notice != h.app.text.Sync.Fetched {
		t.Fatalf("notice = %q, want the fetch to succeed for origin", h.app.notice)
	}
}

func TestLogUpdateBranchFastForwardsAndAsksWhenDiverged(t *testing.T) {
	h, p, dir, other := syncFixture(t)
	h.app.updateCurrentBranch(p, surfaceButton)
	h.settle()
	h.settle()
	if want := h.app.text.Sync.UpToDate("main"); h.app.notice != want {
		t.Fatalf("notice = %q, want %q", h.app.notice, want)
	}

	publishCommit(t, other, "one.txt")
	h.app.updateCurrentBranch(p, surfaceButton)
	h.settle()
	h.settle()
	if want := h.app.text.Sync.Updated("main"); h.app.notice != want {
		t.Fatalf("notice = %q, want %q", h.app.notice, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "one.txt")); err != nil {
		t.Fatalf("the update did not bring the commit: %v", err)
	}

	publishCommit(t, other, "two.txt")
	if err := os.WriteFile(filepath.Join(dir, "mine.txt"), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "mine.txt")
	gitRun(t, dir, "commit", "-m", "mine")
	h.app.updateCurrentBranch(p, surfaceButton)
	h.settle()
	h.settle()
	s := &p.log.sync
	if s.dialog != syncDialogDiverged || s.preflight.Ahead != 1 || s.preflight.Behind != 1 {
		t.Fatalf("dialog %v preflight %+v, want the diverged question for 1/1", s.dialog, s.preflight)
	}
	h.app.resolveDiverged(p, core.GitPullRebase)
	h.settle()
	h.settle()
	if got := gitRun(t, dir, "rev-list", "--count", "origin/main..main"); got != "1" {
		t.Fatalf("local commits over the upstream after the rebase = %q, want 1", got)
	}
}

func TestLogShowChangesOpensTheCommitToolWindow(t *testing.T) {
	h, _, _, _ := syncFixture(t)
	h.app.showChanges()
	h.settle()
	if !h.app.chrome.isOpen(catalogIndex[itemCommit]) {
		t.Fatal("the Commit tool window is not open")
	}
}

func TestLogFetchOptionsShowTheRepositoryConfigurationWithoutWritingIt(t *testing.T) {
	h, p, dir, _ := syncFixture(t)
	gitRun(t, dir, "config", "lithe.fetch.prune", "false")
	gitRun(t, dir, "config", "lithe.fetch.tags", "none")
	gitRun(t, dir, "config", "lithe.fetch.submodules", "no")
	configPath := filepath.Join(dir, ".git", "config")
	before, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	h.app.openFetchOptions(p)
	s := &p.log.sync
	if !s.settingsLoading {
		t.Fatal("the dialog does not wait for the repository's configuration")
	}
	h.settle()
	h.settle()
	if s.settingsLoading || !s.keepStale || s.onlyRemote {
		t.Fatalf("loading %v keepStale %v onlyRemote %v, want the configured prune off", s.settingsLoading, s.keepStale, s.onlyRemote)
	}
	options := s.fetchOptions()
	if options.Prune || options.Tags != core.GitFetchTagsNone || options.Submodules != core.GitFetchSubmodulesNo {
		t.Fatalf("options = %+v, want what lithe.fetch.* selects", options)
	}
	after, err := os.ReadFile(configPath)
	if err != nil || string(before) != string(after) {
		t.Fatalf("opening the dialog changed the configuration: %v", err)
	}
}

func TestSyncProgressKeepsOnlyTheLatestPhaseOfTheRunningOperation(t *testing.T) {
	h, p, _, _ := syncFixture(t)
	s := &p.log.sync
	run := &syncRun{operation: "git_fetch", label: "Fetching", cancel: func() {}, relay: &syncProgressRelay{}}
	other := &syncRun{operation: "git_push", label: "Pushing", cancel: func() {}, relay: &syncProgressRelay{}}
	s.runs = []*syncRun{run, other}
	percent := func(v int) *int { return &v }
	h.app.postSyncProgress(p, run, core.GitProgress{Stage: "counting", Percent: percent(10)})
	h.app.postSyncProgress(p, run, core.GitProgress{Stage: "receiving", Percent: percent(42)})
	h.settle()
	if !run.hasProgress || run.progress.Stage != "receiving" || *run.progress.Percent != 42 {
		t.Fatalf("progress = %+v, want the latest phase", run.progress)
	}
	if got, want := h.app.syncProgressWords(run), h.app.text.Sync.Progress("receiving", 42); got == "" || got != want {
		t.Fatalf("status words = %q, want %q", got, want)
	}
	if other.hasProgress {
		t.Fatal("the fetch's phase shows on the push")
	}
	// A phase that arrives after the operation ended is dropped.
	s.finish(run)
	h.app.postSyncProgress(p, run, core.GitProgress{Stage: "writing"})
	h.settle()
	if run.progress.Stage != "receiving" || other.hasProgress {
		t.Fatal("a late phase was taken after its operation ended")
	}
	s.finish(other)
}

func TestLogUpdateSelectedBranchFastForwardsWithoutCheckingItOut(t *testing.T) {
	h, p, dir, other := syncFixture(t)
	h.app.reduceChrome(core.SetChromeOpen(itemGit, true))
	h.settleChain()
	gitRun(t, dir, "branch", "--track", "side", "origin/main")
	publishCommit(t, other, "side.txt")
	h.app.loadLog(p)
	h.settle()
	h.settle()
	side, ok := p.log.findReference("refs/heads/side")
	if !ok || side.UpstreamShortName != "origin/main" {
		t.Fatalf("side = %+v (%v), want a branch tracking origin/main", side, ok)
	}
	p.log.refSelected = side.FullName
	h.settle()
	h.clickNamed(h.app.text.Git.UpdateBranch)
	h.settle()
	h.settle()
	if want := h.app.text.Sync.Updated("side"); h.app.notice != want {
		t.Fatalf("notice = %q, want %q", h.app.notice, want)
	}
	if got := gitRun(t, dir, "rev-parse", "side"); got != gitRun(t, dir, "rev-parse", "origin/main") {
		t.Fatal("side was not fast-forwarded to its upstream")
	}
	if got := gitRun(t, dir, "branch", "--show-current"); got != "main" {
		t.Fatalf("the update checked out %q", got)
	}
}

func TestLogNewAndDeleteBranchFromTheBranchesPane(t *testing.T) {
	h, p, dir, _ := syncFixture(t)
	h.app.reduceChrome(core.SetChromeOpen(itemGit, true))
	h.settleChain()
	h.clickNamed(h.app.text.Git.NewBranch)
	h.settle()
	b := &h.app.branch
	if b.dialog != branchDialogCreate || b.target.ShortName != "main" {
		t.Fatalf("dialog %v from %+v, want the create dialog from main", b.dialog, b.target)
	}
	b.name.SetText("topic")
	b.checkout = false
	h.settle()
	h.app.submitCreate(p)
	h.settle()
	h.settle()
	if got := gitRun(t, dir, "branch", "--list", "topic"); !strings.Contains(got, "topic") {
		t.Fatalf("no topic branch: %q", got)
	}
	topic, ok := p.log.findReference("refs/heads/topic")
	if !ok {
		t.Fatal("the log did not list the new branch")
	}
	v := &h.app.logView
	i := slices.IndexFunc(v.refItems, func(r logRefRow) bool { return r.kind == logRefReference && r.short == "topic" })
	if i < 0 {
		t.Fatal("the reference pane does not show topic")
	}
	h.click(center(h.topHit(v.refs.RowID(i))))
	h.settleChain()
	if p.log.reference != topic.FullName || p.log.referenceLabel != "topic" || p.log.refSelected != topic.FullName {
		t.Fatalf("after clicking topic: ref=%q label=%q selected=%q", p.log.reference, p.log.referenceLabel, p.log.refSelected)
	}

	h.clickNamed(h.app.text.Git.DeleteBranch)
	h.settle()
	if b.dialog != branchDialogDelete || b.target.FullName != topic.FullName {
		t.Fatalf("dialog %v for %+v, want the delete confirmation of topic", b.dialog, b.target)
	}
	h.click(center(h.popupHit(h.app.text.Branch.DeleteButton)))
	h.settleChain()
	if p.log.err != nil {
		t.Fatalf("log err after deleting filtered branch: %v", p.log.err)
	}
	if p.log.reference != "" || p.log.referenceLabel != "" || p.log.refSelected != "" {
		t.Fatalf("after deleting topic: ref=%q label=%q selected=%q, want all cleared", p.log.reference, p.log.referenceLabel, p.log.refSelected)
	}
	if len(p.log.commits) == 0 {
		t.Fatal("the log cleared commits after deleting the filtered branch")
	}
	if _, ok := p.log.findReference("refs/heads/main"); !ok {
		t.Fatal("the reference pane lost main after deleting the filtered branch")
	}

	// Renaming the filtered current branch keeps the log on the renamed reference.
	mainIdx := slices.IndexFunc(v.refItems, func(r logRefRow) bool { return r.kind == logRefReference && r.short == "main" })
	if mainIdx < 0 {
		t.Fatal("the reference pane does not show main")
	}
	h.click(center(h.topHit(v.refs.RowID(mainIdx))))
	h.settleChain()
	if p.log.reference != "refs/heads/main" {
		t.Fatalf("after clicking main: ref=%q, want refs/heads/main", p.log.reference)
	}
	h.logRefMenu("main")
	h.click(center(h.popupHit(h.app.text.Branch.Rename)))
	h.settle()
	if b.dialog != branchDialogRename || b.target.FullName != "refs/heads/main" {
		t.Fatalf("dialog %v for %+v, want the rename dialog of main", b.dialog, b.target)
	}
	b.name.SetText("trunk")
	h.settle()
	h.app.submitRename(p)
	h.settleChain()
	if p.log.err != nil {
		t.Fatalf("log err after renaming filtered branch: %v", p.log.err)
	}
	if p.log.reference != "refs/heads/trunk" || p.log.referenceLabel != "trunk" || p.log.refSelected != "refs/heads/trunk" {
		t.Fatalf("after renaming main: ref=%q label=%q selected=%q", p.log.reference, p.log.referenceLabel, p.log.refSelected)
	}

	// If a filtered reference disappears outside the UI, reloading the log falls back to all
	// references instead of failing git.historyPage and wiping the reference pane.
	gitRun(t, dir, "branch", "ext")
	h.app.setLogReference(p, "refs/heads/ext", "ext")
	h.settleChain()
	gitRun(t, dir, "branch", "-D", "ext")
	h.app.loadLog(p)
	h.settleChain()
	if p.log.err != nil {
		t.Fatalf("log err after external branch deletion: %v", p.log.err)
	}
	if p.log.reference != "" || p.log.referenceLabel != "" {
		t.Fatalf("after external deletion: ref=%q label=%q, want cleared", p.log.reference, p.log.referenceLabel)
	}
	if len(p.log.commits) == 0 {
		t.Fatal("the log has no commits after external deletion fallback")
	}
}

func TestFetchReadyRejectsWhitespaceOnlyRemote(t *testing.T) {
	var s syncState
	s.onlyRemote = true
	s.remote.SetText("   \t ")
	if s.fetchReady() {
		t.Fatal("fetchReady accepted whitespace-only remote name")
	}
	s.remote.SetText(" origin ")
	if !s.fetchReady() {
		t.Fatal("fetchReady rejected trimmed non-empty remote name")
	}
	s.settingsLoading = true
	if s.fetchReady() {
		t.Fatal("fetchReady accepted dialog while settings are still loading")
	}
}

func (h *harness) updateLogBranch(p *project) {
	h.t.Helper()
	h.app.updateCurrentBranch(p, surfaceButton)
	h.await("current branch update", func() bool { return !p.log.sync.active() })
}

func TestLogUpdateBranchBlockers(t *testing.T) {
	t.Run("no upstream", func(t *testing.T) {
		dir := newTestRepository(t)
		// A remote alone does not identify an upstream branch. Trying to
		// fetch it would hide Core's missing-upstream explanation.
		gitRun(t, dir, "remote", "add", "configured", t.TempDir())
		gitRun(t, dir, "config", "branch.main.remote", "configured")
		h, p, log := openGitLogHarnessWithKernel(t, gitKernel{core.NewClient()}, dir)
		h.updateLogBranch(p)
		if h.app.notice != h.app.text.Sync.NoUpstream("main") || !log.hasRejected("git_update_branch", "no_upstream") {
			t.Fatalf("missing upstream was not reported and logged, notice %q", h.app.notice)
		}
	})
	t.Run("upstream pruned by fetch", func(t *testing.T) {
		dir, other := syncRepositories(t)
		gitRun(t, other, "push", "origin", "HEAD:obsolete")
		gitRun(t, dir, "fetch", "origin")
		gitRun(t, dir, "branch", "-u", "origin/obsolete")
		gitRun(t, other, "push", "origin", "--delete", "obsolete")
		h, p, log := openGitLogHarnessWithKernel(t, gitKernel{core.NewClient()}, dir)
		before := gitRun(t, dir, "rev-parse", "HEAD")
		h.updateLogBranch(p)
		if got := gitRun(t, dir, "rev-parse", "HEAD"); got != before || !log.hasRejected("git_update_branch", "no_upstream") {
			t.Fatalf("pruned upstream: got %s, want %s, notice %q", got, before, h.app.notice)
		}
	})
	t.Run("unrelated tracked changes", func(t *testing.T) {
		dir, other := syncRepositories(t)
		publishCommit(t, other, "remote.txt")
		if err := os.WriteFile(filepath.Join(dir, "changed.txt"), []byte("dirty\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h, p, log := openGitLogHarnessWithKernel(t, gitKernel{core.NewClient()}, dir)
		h.updateLogBranch(p)
		if got := gitRun(t, dir, "rev-list", "--count", "HEAD..origin/main"); got != "1" {
			t.Fatalf("behind = %q, want 1 after fetch without integration", got)
		}
		want := i18n.SharedFormat(h.app.language(), "desktop.sync.localChanges", map[string]string{"name": "main"})
		if h.app.notice != want || !log.hasRejected("git_update_branch", "local_changes") {
			t.Fatalf("local changes were not reported and logged, notice %q, want %q", h.app.notice, want)
		}
	})
}

func TestLogUpdateBranchRechecksConfirmedUpstream(t *testing.T) {
	for _, change := range []string{"advance", "replace with same counts", "amend locally", "advance on excluded remote"} {
		t.Run(change, func(t *testing.T) {
			dir, other := syncRepositories(t)
			upstream := "origin/main"
			if change == "advance on excluded remote" {
				// Pull tracks a differently named branch on a remote excluded from
				// Fetch All. The default and push remote cannot be fetched.
				upstream = "source/release"
				gitRun(t, other, "checkout", "-b", "release")
				gitRun(t, other, "push", "origin", "HEAD")
				gitRun(t, dir, "remote", "rename", "origin", "source")
				gitRun(t, dir, "fetch", "source")
				gitRun(t, dir, "branch", "-u", upstream, "main")
				gitRun(t, dir, "config", "pull.ff", "only")
				gitRun(t, dir, "config", "remote.source.skipFetchAll", "true")
				gitRun(t, dir, "remote", "add", "origin", t.TempDir())
				gitRun(t, dir, "config", "branch.main.pushRemote", "origin")
			}
			publishCommit(t, other, "remote.txt")
			commitFile(t, dir, "mine.txt", "mine")
			before := gitRun(t, dir, "rev-parse", "HEAD")
			h, p, log := openGitLogHarnessWithKernel(t, gitKernel{core.NewClient()}, dir)
			h.updateLogBranch(p)
			if s := &p.log.sync; s.dialog != syncDialogDiverged || s.preflight.Upstream != upstream {
				t.Fatalf("expected a question about %s, got dialog %v, preflight %+v, notice %q", upstream, s.dialog, s.preflight, h.app.notice)
			}
			switch change {
			case "amend locally":
				gitRun(t, dir, "commit", "--amend", "-m", "new local tip")
				before = gitRun(t, dir, "rev-parse", "HEAD")
			case "replace with same counts":
				gitRun(t, other, "commit", "--amend", "-m", "replacement")
				gitRun(t, other, "push", "--force-with-lease", "origin", "main")
			default:
				publishCommit(t, other, "next.txt")
			}
			h.app.resolveDiverged(p, core.GitPullRebase)
			h.await("confirmation rechecked", func() bool { return !p.log.sync.active() })
			if got, want := gitRun(t, dir, "rev-parse", upstream), gitRun(t, other, "rev-parse", "HEAD"); got != want {
				t.Fatalf("confirmation fetched %s, want %s at %s", got, upstream, want)
			}
			if got := gitRun(t, dir, "rev-parse", "HEAD"); got != before || !log.hasRejected("git_pull", "state_changed") {
				t.Fatalf("changed history was not rejected, HEAD %s, want %s, notice %q", got, before, h.app.notice)
			}
		})
	}
}

type currentUpdateKernel struct {
	gitKernel
	beforePreflight *blockingGate
	beforeWrite     *blockingGate
	omitTarget      bool
	plan            core.GitUpdatePlan
	requests        []core.GitUpdatePlanInspectRequest
	pulls           []core.GitPullStrategy
}

func (k *currentUpdateKernel) GitPullPreflight(ctx context.Context, root string) (core.GitPullPreflight, error) {
	if err := k.beforePreflight.SignalAndWait(ctx); err != nil {
		return core.GitPullPreflight{}, err
	}
	pre, err := k.gitKernel.GitPullPreflight(ctx, root)
	if k.omitTarget {
		pre.UpdateTarget = core.GitUpdateTarget{}
	}
	return pre, err
}

func (k *currentUpdateKernel) GitUpdatePlanInspect(ctx context.Context, req core.GitUpdatePlanInspectRequest) (core.GitUpdatePlan, error) {
	k.requests = append(k.requests, req)
	if k.plan.Step != "" {
		return k.plan, nil
	}
	return k.gitKernel.GitUpdatePlanInspect(ctx, req)
}

func (k *currentUpdateKernel) GitPullReviewed(ctx context.Context, root string, strategy core.GitPullStrategy, target core.GitUpdateTarget) error {
	k.pulls = append(k.pulls, strategy)
	if err := k.beforeWrite.SignalAndWait(ctx); err != nil {
		return err
	}
	return k.gitKernel.GitPullReviewed(ctx, root, strategy, target)
}

func TestLogUpdateBranchBindsNewlyCurrentSelection(t *testing.T) {
	dir, other := syncRepositories(t)
	gitRun(t, dir, "branch", "--track", "side", "origin/main")
	gitRun(t, dir, "config", "pull.ff", "false")
	gitRun(t, dir, "config", "remote.origin.skipFetchAll", "true")
	publishCommit(t, other, "newly-current.txt")
	h, p := openGitLogFixture(t, dir)
	side, ok := p.log.findReference("refs/heads/side")
	if !ok || side.IsCurrent {
		t.Fatalf("expected a noncurrent selection, got %+v", side)
	}
	// The log is stale. The route from the live worktree must use the
	// foreground update, including its fetch scope and reviewed write.
	gitRun(t, dir, "checkout", "side")
	before := gitRun(t, dir, "rev-parse", "HEAD")
	h.app.updateBranchAt(p, dir, side, surfaceButton)
	h.await("update for newly current side branch", func() bool { return !p.log.sync.active() })
	if got, want := gitRun(t, dir, "show", "-s", "--format=%P", "side"), before+" "+gitRun(t, other, "rev-parse", "HEAD"); got != want {
		t.Fatalf("side merge parents %q, want %q, notice %q", got, want, h.app.notice)
	}
}

// Pause at the write call, after all Go reads and any history snapshot.
// The actual write must still be bound to the preflight the user saw.
func TestLogUpdateBranchBindsReviewedTarget(t *testing.T) {
	t.Run("checkout changes before the write", func(t *testing.T) {
		dir, other := syncRepositories(t)
		publishCommit(t, other, "remote.txt")
		before := gitRun(t, dir, "rev-parse", "HEAD")
		k := &currentUpdateKernel{gitKernel: gitKernel{core.NewClient()}, beforeWrite: newBlockingGate(t)}
		h, p, log := openGitLogHarnessWithKernel(t, k, dir)
		h.app.updateCurrentBranch(p, surfaceButton)
		k.beforeWrite.AwaitStarted(t, "branch update")
		gitRun(t, dir, "checkout", "-b", "replacement")
		gitRun(t, dir, "branch", "-u", "origin/main", "replacement")
		k.beforeWrite.Release()
		h.await("replacement checkout protected", func() bool { return !p.log.sync.active() })
		for _, ref := range []string{"replacement", "main"} {
			if got := gitRun(t, dir, "rev-parse", ref); got != before || !log.hasRejected("git_update_branch", "state_changed") {
				t.Fatalf("%s moved or checkout change was not reported, got %s, want %s, notice %q", ref, got, before, h.app.notice)
			}
		}
	})
	for _, change := range []string{"server only", "tracking ref", "local head"} {
		t.Run(change+" changes after the confirmation fetch", func(t *testing.T) {
			dir, other := syncRepositories(t)
			publishCommit(t, other, "reviewed.txt")
			commitFile(t, dir, "local.txt", "local")
			k := &currentUpdateKernel{gitKernel: gitKernel{core.NewClient()}, beforeWrite: newBlockingGate(t)}
			h, p, log := openGitLogHarnessWithKernel(t, k, dir)
			h.updateLogBranch(p)
			if p.log.sync.dialog != syncDialogDiverged {
				t.Fatalf("expected strategy choice, notice %q", h.app.notice)
			}
			approved := gitRun(t, dir, "rev-parse", "@{upstream}")
			h.app.resolveDiverged(p, core.GitPullMerge)
			k.beforeWrite.AwaitStarted(t, "confirmed update")
			if change == "local head" {
				gitRun(t, dir, "commit", "--amend", "-m", "amended")
			} else {
				publishCommit(t, other, "unreviewed.txt")
				if change == "tracking ref" {
					gitRun(t, dir, "fetch", "origin")
				}
			}
			local := gitRun(t, dir, "rev-parse", "HEAD")
			k.beforeWrite.Release()
			h.await("confirmed update completed", func() bool { return !p.log.sync.active() })
			if change == "server only" {
				if got, want := gitRun(t, dir, "show", "-s", "--format=%P", "HEAD"), local+" "+approved; got != want || gitRun(t, dir, "rev-parse", "@{upstream}") != approved {
					t.Fatalf("expected only approved parents %q, got %q, notice %q", want, got, h.app.notice)
				}
				return
			}
			if got := gitRun(t, dir, "rev-parse", "HEAD"); got != local || !log.hasRejected("git_pull", "state_changed") {
				t.Fatalf("stale update after %s change, got %s, want %s, notice %q", change, got, local, h.app.notice)
			}
		})
	}
}

func TestLogUpdateBranchRejectsMissingTarget(t *testing.T) {
	for _, stage := range []string{"linear", "diverged"} {
		t.Run(stage, func(t *testing.T) {
			dir, other := syncRepositories(t)
			publishCommit(t, other, "remote.txt")
			if stage == "diverged" {
				commitFile(t, dir, "local.txt", "local")
			}
			k := &currentUpdateKernel{gitKernel: gitKernel{core.NewClient()}, omitTarget: true}
			h, p, log := openGitLogHarnessWithKernel(t, k, dir)
			before := gitRun(t, dir, "rev-parse", "HEAD")
			h.updateLogBranch(p)
			if got := gitRun(t, dir, "rev-parse", "HEAD"); got != before || len(k.pulls) != 0 || p.log.sync.dialog != syncDialogNone || !log.hasRejected("git_update_branch", "state_changed") {
				t.Fatalf("%s update used an unbound target, HEAD %s, want %s, notice %q", stage, got, before, h.app.notice)
			}
		})
	}
}

func TestLogUpdateBranchFollowsCorePlan(t *testing.T) {
	dir, other := syncRepositories(t)
	k := &currentUpdateKernel{gitKernel: gitKernel{core.NewClient()}}
	h, p, log := openGitLogHarnessWithKernel(t, k, dir)
	publishCommit(t, other, "linear.txt")
	k.plan = core.GitUpdatePlan{Step: core.GitUpdatePlanStepBlocked, Blocker: core.GitUpdatePlanBlockerNotFastForward}
	h.updateLogBranch(p)
	if len(k.pulls) != 0 || !log.hasRejected("git_update_branch", "not_fast_forward") {
		t.Fatalf("ignored Core blocker on a linear branch, pulls %v", k.pulls)
	}
	k.plan = core.GitUpdatePlan{Step: core.GitUpdatePlanStepPull, Strategy: core.GitPullMerge}
	h.updateLogBranch(p)
	if len(k.requests) != 2 || !k.requests[1].Interactive || k.requests[1].ExplicitSource || k.requests[1].Strategy != "" || k.requests[1].Confirmation != nil || !slices.Equal(k.pulls, []core.GitPullStrategy{core.GitPullMerge}) {
		t.Fatalf("did not follow Core's strategy, requests %+v, pulls %v", k.requests, k.pulls)
	}

	k.plan = core.GitUpdatePlan{}
	publishCommit(t, other, "diverged.txt")
	commitFile(t, dir, "mine.txt", "mine")
	h.updateLogBranch(p)
	s := &p.log.sync
	if s.dialog != syncDialogDiverged {
		t.Fatalf("dialog %v, want strategy choice", s.dialog)
	}
	reviewed := s.preflight
	// Closing this dialog opens the next question synchronously.
	s.ask(func() {
		s.dialog, s.preflight, s.branch, s.root = syncDialogDiverged, core.GitPullPreflight{Upstream: "other/main"}, "side", other
	})
	k.plan = core.GitUpdatePlan{Step: core.GitUpdatePlanStepPull, Strategy: core.GitPullMerge}
	h.app.resolveDiverged(p, core.GitPullRebase)
	h.await("confirmed branch update", func() bool { return !s.active() })
	if len(k.requests) != 4 || !k.requests[3].Interactive || k.requests[3].Confirmation == nil || *k.requests[3].Confirmation != (core.GitUpdatePlanConfirmation{Preflight: reviewed, Strategy: core.GitPullRebase}) {
		t.Fatalf("missing original preflight and choice, requests %+v", k.requests)
	}
	if !slices.Equal(k.pulls, []core.GitPullStrategy{core.GitPullMerge, core.GitPullMerge}) || h.app.notice != h.app.text.Sync.Merged("main") || s.branch != "side" {
		t.Fatalf("confirmation used the wrong plan or dialog, pulls %v, notice %q, next branch %q", k.pulls, h.app.notice, s.branch)
	}
}

func TestLogUpdateBranchRejectsMalformedPlan(t *testing.T) {
	for _, tc := range []struct {
		plan   core.GitUpdatePlan
		detail string
	}{
		{core.GitUpdatePlan{Step: "unknownStep"}, "unknownStep"},
		{core.GitUpdatePlan{Step: core.GitUpdatePlanStepPull}, "strategy"},
	} {
		t.Run(tc.detail, func(t *testing.T) {
			k := &currentUpdateKernel{gitKernel: gitKernel{core.NewClient()}, plan: tc.plan}
			h, p, log := openGitLogHarnessWithKernel(t, k, newTestRepository(t))
			h.updateLogBranch(p)
			if len(k.pulls) != 0 {
				t.Fatalf("malformed plan started pull %v", k.pulls)
			}
			log.mu.Lock()
			defer log.mu.Unlock()
			for _, e := range log.events {
				detail, _ := e.fields["error"].(string)
				if e.event == operationFailedEvent && e.fields["operation"] == "git_update_branch" && strings.Contains(detail, tc.detail) {
					return
				}
			}
			t.Fatalf("expected update failure log with %q", tc.detail)
		})
	}
}

// The selected branch need not change when a user redirects its upstream.
// Do not integrate another remote's cached commit after fetching the first.
func TestLogUpdateBranchRejectsRedirectedFetch(t *testing.T) {
	for _, mode := range []string{
		"another remote", "same tracking ref", "different fetch destination", "same destination display name",
		"restored destination with same display name", "same display name", "local source", "new upstream",
	} {
		t.Run(mode, func(t *testing.T) {
			dir, other := syncRepositories(t)
			before := gitRun(t, dir, "rev-parse", "HEAD")
			gitRun(t, dir, "remote", "add", "mirror", other)
			if mode == "same display name" {
				// A branch and a tag can feed the same tracking ref and
				// display the same name, even at exactly the same commit.
				publishCommit(t, other, "original.txt")
				origin := gitRun(t, dir, "remote", "get-url", "origin")
				gitRun(t, origin, "update-ref", "refs/heads/refs/tags/release", "HEAD")
				gitRun(t, origin, "update-ref", "refs/tags/release", "HEAD")
				gitRun(t, dir, "config", "remote.origin.fetch", "+refs/heads/refs/tags/release:refs/remotes/origin/main")
				gitRun(t, dir, "config", "branch.main.merge", "refs/heads/refs/tags/release")
			} else if mode == "same tracking ref" {
				publishCommit(t, other, "original.txt")
				gitRun(t, dir, "config", "remote.mirror.fetch", "+refs/heads/*:refs/remotes/origin/*")
			} else {
				commitFile(t, other, "cached.txt", "not fetched by this update")
				gitRun(t, dir, "fetch", "mirror")
			}
			commitFile(t, other, "unfetched.txt", "latest")
			switch mode {
			case "restored destination with same display name":
				gitRun(t, dir, "update-ref", "-d", "refs/remotes/origin/main")
			case "local source":
				gitRun(t, dir, "branch", "source")
				gitRun(t, dir, "branch", "-u", "source")
			case "new upstream":
				gitRun(t, dir, "branch", "--unset-upstream")
			}
			k := &currentUpdateKernel{gitKernel: gitKernel{core.NewClient()}, beforePreflight: newBlockingGate(t)}
			h, p, log := openGitLogHarnessWithKernel(t, k, dir)
			h.app.updateCurrentBranch(p, surfaceButton)
			k.beforePreflight.AwaitStarted(t, "preflight after fetch")
			switch mode {
			case "different fetch destination":
				// Keep the remote and source unchanged, but redirect the
				// tracking ref to an unrelated cached commit after Fetch.
				gitRun(t, dir, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/mirror/*")
			case "same destination display name", "restored destination with same display name":
				// Both mappings display as origin/main. Only the full
				// destination distinguishes the new tag from the fetched ref.
				gitRun(t, dir, "config", "remote.origin.fetch", "+refs/heads/*:refs/tags/origin/*")
				gitRun(t, dir, "update-ref", "-d", "refs/remotes/origin/main")
				gitRun(t, dir, "update-ref", "refs/tags/origin/main", "refs/remotes/mirror/main")
			case "same display name":
				gitRun(t, dir, "config", "remote.origin.fetch", "+refs/tags/release:refs/remotes/origin/main")
				gitRun(t, dir, "config", "branch.main.merge", "refs/tags/release")
			default:
				gitRun(t, dir, "config", "branch.main.remote", "mirror")
				gitRun(t, dir, "config", "branch.main.merge", "refs/heads/main")
			}
			k.beforePreflight.Release()
			h.await("redirected upstream detected", func() bool { return !p.log.sync.active() })
			if got := gitRun(t, dir, "rev-parse", "HEAD"); got != before || len(k.pulls) != 0 || !log.hasRejected("git_update_branch", "state_changed") {
				t.Fatalf("integrated an unreviewed upstream: got %s, want %s, pulls %v, notice %q", got, before, k.pulls, h.app.notice)
			}
		})
	}
}

func TestLogUpdateBranchUsesCustomFetchDestination(t *testing.T) {
	dir, other := syncRepositories(t)
	gitRun(t, dir, "config", "remote.origin.fetch", "+refs/heads/main:refs/remotes/team/review")
	gitRun(t, dir, "fetch", "origin")
	publishCommit(t, other, "incoming.txt")
	h, p := openGitLogFixture(t, dir)
	h.updateLogBranch(p)
	if got, want := gitRun(t, dir, "rev-parse", "HEAD"), gitRun(t, other, "rev-parse", "HEAD"); got != want {
		t.Fatalf("custom tracking destination: got %s, want %s, notice %q", got, want, h.app.notice)
	}
}

func TestLogUpdateBranchFetchesMissingTrackingRef(t *testing.T) {
	dir, other := syncRepositories(t)
	gitRun(t, dir, "update-ref", "-d", "refs/remotes/origin/main")
	publishCommit(t, other, "available.txt")
	h, p := openGitLogFixture(t, dir)
	h.updateLogBranch(p)
	if got, want := gitRun(t, dir, "rev-parse", "HEAD"), gitRun(t, other, "rev-parse", "HEAD"); got != want {
		t.Fatalf("missing tracking ref not restored: got %s, want %s, notice %q", got, want, h.app.notice)
	}
}

func TestLogUpdateBranchRejectsExternalCheckout(t *testing.T) {
	dir, other := syncRepositories(t)
	publishCommit(t, other, "remote.txt")
	before := gitRun(t, dir, "rev-parse", "HEAD")
	k := &currentUpdateKernel{gitKernel: gitKernel{core.NewClient()}, beforePreflight: newBlockingGate(t)}
	h, p, log := openGitLogHarnessWithKernel(t, k, dir)
	h.app.updateCurrentBranch(p, surfaceButton)
	k.beforePreflight.AwaitStarted(t, "pull preflight")
	gitRun(t, dir, "checkout", "-b", "external")
	gitRun(t, dir, "branch", "-u", "origin/main", "external")
	k.beforePreflight.Release()
	h.await("external checkout detected", func() bool { return !p.log.sync.active() })
	if got := gitRun(t, dir, "rev-parse", "external"); got != before || len(k.pulls) != 0 || !log.hasRejected("git_update_branch", "state_changed") {
		t.Fatalf("external branch was not protected, tip %s, want %s, pulls %v, notice %q", got, before, k.pulls, h.app.notice)
	}
}

func TestLogUpdateBranchPreservesPullSemantics(t *testing.T) {
	t.Run("local upstream needs no remote", func(t *testing.T) {
		dir := newTestRepository(t)
		gitRun(t, dir, "commit", "-am", "second")
		gitRun(t, dir, "checkout", "-b", "source")
		commitFile(t, dir, "incoming.txt", "incoming")
		gitRun(t, dir, "checkout", "main")
		gitRun(t, dir, "branch", "-u", "source")
		h, p := openGitLogFixture(t, dir)
		h.updateLogBranch(p)
		if got, want := gitRun(t, dir, "rev-parse", "HEAD"), gitRun(t, dir, "rev-parse", "source"); got != want {
			t.Fatalf("HEAD %s, want local upstream %s, notice %q", got, want, h.app.notice)
		}
	})
	t.Run("rebase drops rewritten upstream commits", func(t *testing.T) {
		dir, other := syncRepositories(t)
		commitFile(t, dir, "mine.txt", "mine")
		gitRun(t, dir, "config", "pull.rebase", "true")
		gitRun(t, other, "checkout", "-b", "replacement", "HEAD^")
		commitFile(t, other, "replacement.txt", "new upstream")
		gitRun(t, other, "push", "--force-with-lease", "origin", "HEAD:main")
		h, p := openGitLogFixture(t, dir)
		h.updateLogBranch(p)
		if got := gitRun(t, dir, "rev-list", "--count", "origin/main..HEAD"); got != "1" || gitRun(t, dir, "show", "HEAD:changed.txt") != "first" || gitRun(t, dir, "rev-parse", "HEAD^") != gitRun(t, other, "rev-parse", "HEAD") {
			t.Fatalf("only the local commit should follow the replacement upstream, log %q, notice %q", gitRun(t, dir, "log", "--format=%s"), h.app.notice)
		}
	})
	t.Run("pull.ff false creates a merge commit", func(t *testing.T) {
		h, p, dir, other := syncFixture(t)
		before := gitRun(t, dir, "rev-parse", "HEAD")
		gitRun(t, dir, "config", "pull.ff", "false")
		publishCommit(t, other, "linear.txt")
		h.updateLogBranch(p)
		if got, want := gitRun(t, dir, "show", "-s", "--format=%P", "HEAD"), before+" "+gitRun(t, other, "rev-parse", "HEAD"); got != want {
			t.Fatalf("merge parents %q, want %q, notice %q", got, want, h.app.notice)
		}
	})
	t.Run("recursive pull checks out populated submodules", func(t *testing.T) {
		dir, other := syncRepositories(t)
		module := t.TempDir()
		gitRun(t, module, "init")
		commitFile(t, module, "source.txt", "first")
		gitRun(t, dir, "-c", "protocol.file.allow=always", "submodule", "add", module, "dep")
		gitRun(t, dir, "commit", "-m", "add submodule")
		gitRun(t, dir, "push", "origin", "HEAD")
		gitRun(t, other, "pull", "--ff-only")
		commitFile(t, module, "source.txt", "second")
		want := gitRun(t, module, "rev-parse", "HEAD")
		gitRun(t, other, "update-index", "--cacheinfo", "160000,"+want+",dep")
		gitRun(t, other, "commit", "-m", "advance submodule")
		gitRun(t, other, "push", "origin", "HEAD")
		gitRun(t, dir, "config", "submodule.recurse", "true")
		dep := filepath.Join(dir, "dep")
		gitRun(t, dep, "config", "protocol.file.allow", "always")
		h, p := openGitLogFixture(t, dir)
		h.updateLogBranch(p)
		if got, link := gitRun(t, dep, "rev-parse", "HEAD"), gitRun(t, dir, "rev-parse", "HEAD:dep"); got != want || link != want {
			t.Fatalf("submodule checkout %s, gitlink %s, want %s, notice %q", got, link, want, h.app.notice)
		}
	})
}
