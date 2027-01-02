package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/app"
)

// A flood of changed paths turns into one full rescan instead of an unbounded list.
func TestGitObservationFloodBecomesFullRescan(t *testing.T) {
	a := &App{}
	p := &project{root: t.TempDir()}
	for i := 0; i <= gitObserveMaxPaths; i++ {
		a.addGitPath(p, "x")
	}
	if !p.observe.full || len(p.observe.paths) != 0 {
		t.Fatalf("flood = full %v, %d paths; want a full rescan with no paths", p.observe.full, len(p.observe.paths))
	}
}

// An index-only metadata write refreshes the status but not the history, so staging does not
// refresh the blame; a commit or ref move does both; a repository move restarts the watch.
func TestGitScopeSeparatesIndexFromHistory(t *testing.T) {
	cases := []struct {
		name   string
		events []core.GitMetadataEvent
		want   gitChangeScope
	}{
		{"index only", []core.GitMetadataEvent{{Kind: "metadata", IndexOnly: true}}, gitChangeScope{status: true}},
		{"commit", []core.GitMetadataEvent{{Kind: "metadata"}}, gitChangeScope{status: true, history: true}},
		{"ignore rule", []core.GitMetadataEvent{{Kind: "ignoreRule"}}, gitChangeScope{status: true, history: true, nestedStructural: true, ignoreRule: true}},
		{"repository moved", []core.GitMetadataEvent{{Kind: "context"}}, gitChangeScope{restart: true}},
		{"nothing relevant", []core.GitMetadataEvent{{Kind: "ignored"}}, gitChangeScope{}},
		{"classification failed", nil, gitChangeScope{status: true, history: true, nestedStructural: true, ignoreRule: true}},
		{"rescan requested", nil, gitChangeScope{status: true, history: true, nestedStructural: true, ignoreRule: true}},
	}
	for _, tc := range cases {
		err := error(nil)
		if tc.name == "classification failed" {
			err = errTest
		}
		if got := gitScopeOf(tc.events, err); got != tc.want {
			t.Errorf("%s: scope = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// classifyMetadataEffects asks Core what each observed Git metadata path can change, as the window
// asks it for a local workspace.
func classifyMetadataEffects(t *testing.T, metadata core.GitMetadataContext, paths ...string) []core.GitMetadataPathEffects {
	t.Helper()
	effects, err := core.NewClient().GitClassifyMetadataEffects(t.Context(), core.GitMetadataEffectsContext{
		GitDirectory:       metadata.GitDirectory,
		GitCommonDirectory: metadata.GitCommonDirectory,
	}, paths, workspacePathPlatform(true))
	if err != nil {
		t.Fatalf("git.classifyMetadataEffects(%v): %v", paths, err)
	}
	if len(effects) != len(paths) {
		t.Fatalf("git.classifyMetadataEffects(%v) answered %d paths, want %d", paths, len(effects), len(paths))
	}
	return effects
}

// metadataAffects reports whether any observed Git metadata path can change the checkout's
// repositories or Git's ignore evaluation.
func metadataAffects(t *testing.T, metadata core.GitMetadataContext, paths ...string) (repositories, ignoreRules bool) {
	t.Helper()
	for _, effect := range classifyMetadataEffects(t, metadata, paths...) {
		repositories = repositories || effect.AffectsRepositories
		ignoreRules = ignoreRules || effect.AffectsIgnoreRules
	}
	return repositories, ignoreRules
}

func TestGitMetadataEffectsComeFromCore(t *testing.T) {
	meta := core.GitMetadataContext{
		RepositoryRoot:     "/repo",
		GitDirectory:       "/repo/.git/worktrees/wt",
		GitCommonDirectory: "/repo/.git",
	}
	cases := []struct {
		name         string
		path         string
		repositories bool
		ignoreRules  bool
	}{
		{"common info exclude", "/repo/.git/info/exclude", true, true},
		{"common info dir", "/repo/.git/info", true, true},
		{"common config", "/repo/.git/config", true, true},
		{"common config worktree", "/repo/.git/config.worktree", true, true},
		{"worktree config worktree", "/repo/.git/worktrees/wt/config.worktree", true, true},
		{"worktree HEAD", "/repo/.git/worktrees/wt/HEAD", true, true},
		{"worktree index", "/repo/.git/worktrees/wt/index", true, false},
		{"worktree index lock", "/repo/.git/worktrees/wt/index.lock", true, false},
		{"refs heads main", "/repo/.git/refs/heads/main", false, false},
		{"objects entry", "/repo/.git/objects/ab/cdef", false, false},
		{"worktrees dir", "/repo/.git/worktrees/other", true, false},
		{"modules dir", "/repo/.git/modules/sub", true, false},
		{"parent traversal config", "/repo/.git/../config", false, false},
		{"parent dir", "/repo", false, false},
		{"dotdot prefix filename", "/repo/.git/..config", false, false},
		{"dotdot prefix dir", "/repo/.git/..work/config", false, false},
	}
	for _, tc := range cases {
		effect := classifyMetadataEffects(t, meta, tc.path)[0]
		if effect.AffectsRepositories != tc.repositories || effect.AffectsIgnoreRules != tc.ignoreRules {
			t.Errorf("%s (%s): repositories=%v ignoreRules=%v, want %v/%v",
				tc.name, tc.path, effect.AffectsRepositories, effect.AffectsIgnoreRules, tc.repositories, tc.ignoreRules)
		}
	}
}

var errTest = errorString("classify failed")

type errorString string

func (e errorString) Error() string { return string(e) }

// newTrackedTestRepository initializes a local repository on branch tracking a bare origin remote,
// with one pushed commit and one unpushed local commit (Ahead == 1). When packRefs is true, it
// packs all refs and prunes loose directories so refs/remotes does not exist when the repo opens.
func newTrackedTestRepository(t *testing.T, branch string, packRefs bool) (repoDir, bareDir string) {
	t.Helper()
	requireTestGit(t)
	bareDir = filepath.Join(t.TempDir(), "remote.git")
	if err := os.MkdirAll(bareDir, 0o700); err != nil {
		t.Fatal(err)
	}
	gitRun(t, bareDir, "init", "--bare")
	gitRun(t, bareDir, "symbolic-ref", "HEAD", "refs/heads/"+branch)

	repoDir = t.TempDir()
	gitRun(t, repoDir, "init")
	gitRun(t, repoDir, "symbolic-ref", "HEAD", "refs/heads/"+branch)
	writeWorktreeFile(t, repoDir, "tracked.txt", "first\n")
	gitRun(t, repoDir, "add", "tracked.txt")
	gitRun(t, repoDir, "commit", "-m", "initial")
	gitRun(t, repoDir, "remote", "add", "origin", bareDir)
	gitRun(t, repoDir, "push", "-u", "origin", branch)

	writeWorktreeFile(t, repoDir, "tracked.txt", "second\n")
	gitRun(t, repoDir, "add", "tracked.txt")
	gitRun(t, repoDir, "commit", "-m", "local ahead")
	if packRefs {
		gitRun(t, repoDir, "pack-refs", "--all", "--prune")
	}
	return repoDir, bareDir
}

// awaitGitWatchesInstalled waits until every scheduled Git metadata watch has completed
// installation and drained its initial ready state so external Git commands race nothing.
func awaitGitWatchesInstalled(h *harness, p *project) {
	h.t.Helper()
	h.settleUntil("all Git metadata watches installed", func() bool {
		if p.observe.metadata == nil || len(p.observe.watches) == 0 {
			return false
		}
		for _, slot := range p.observe.watches {
			slot.mu.Lock()
			installed := (slot.watch != nil || slot.err != nil) && !slot.ready
			slot.mu.Unlock()
			if !installed {
				return false
			}
		}
		return !p.observe.running
	})
	h.settleChain()
}

// An external git push writes refs/remotes/<remote>/<branch>; the metadata watch must trigger a
// status refresh so Ahead clears without a working-tree change, activation, or manual refresh.
func TestGitStatusUpdatesAheadAfterExternalPush(t *testing.T) {
	dir, _ := newTrackedTestRepository(t, "main", false)
	h, p := openObservedRepository(t, dir, quickWorktreePace)
	awaitGitWatchesInstalled(h, p)
	reportWorktreeChanges(h, p)

	if p.git.status.Ahead != 1 || p.git.status.Behind != 0 {
		t.Fatalf("initial ahead/behind = %d/%d, want 1/0", p.git.status.Ahead, p.git.status.Behind)
	}

	gitRun(t, dir, "push")
	h.settleUntil("ahead count to clear after external push", func() bool {
		return p.git.status.Ahead == 0 && p.git.status.Behind == 0
	})
}

// A slashed branch in a packed-refs repository has no refs/remotes directory at open time;
// an external push creates refs/remotes/origin/<branch> and must still refresh Ahead.
func TestGitStatusUpdatesAheadAfterExternalPushOnSlashedBranchWithPackedRefs(t *testing.T) {
	dir, _ := newTrackedTestRepository(t, "feature/demo", true)
	looseRemote := filepath.Join(dir, ".git", "refs", "remotes", "origin", "feature", "demo")
	if _, err := os.Stat(looseRemote); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be pruned before open, got stat err = %v", looseRemote, err)
	}
	if err := os.RemoveAll(filepath.Join(dir, ".git", "refs", "remotes")); err != nil {
		t.Fatal(err)
	}
	h, p := openObservedRepository(t, dir, quickWorktreePace)
	awaitGitWatchesInstalled(h, p)
	reportWorktreeChanges(h, p)

	if p.git.status.Ahead != 1 || p.git.status.Behind != 0 {
		t.Fatalf("initial ahead/behind = %d/%d, want 1/0", p.git.status.Ahead, p.git.status.Behind)
	}

	gitRun(t, dir, "push")
	h.settleUntil("ahead count to clear on slashed branch after external push", func() bool {
		return p.git.status.Ahead == 0 && p.git.status.Behind == 0
	})
}

// An external git fetch updates refs/remotes/<remote>/<branch> and must refresh Behind.
func TestGitStatusUpdatesBehindAfterExternalFetch(t *testing.T) {
	dir, bareDir := newTrackedTestRepository(t, "main", false)
	h, p := openObservedRepository(t, dir, quickWorktreePace)
	awaitGitWatchesInstalled(h, p)
	reportWorktreeChanges(h, p)

	if p.git.status.Behind != 0 {
		t.Fatalf("initial behind = %d, want 0", p.git.status.Behind)
	}

	peerDir := t.TempDir()
	gitRun(t, peerDir, "clone", bareDir, "peer")
	peer := filepath.Join(peerDir, "peer")
	writeWorktreeFile(t, peer, "remote.txt", "from peer\n")
	gitRun(t, peer, "add", "remote.txt")
	gitRun(t, peer, "commit", "-m", "remote commit")
	gitRun(t, peer, "push", "origin", "main")

	gitRun(t, dir, "fetch", "origin")
	h.settleUntil("behind count to update after external fetch", func() bool {
		return p.git.status.Behind == 1
	})
}

// A linked worktree shares refs/ under GitCommonDirectory; an external push inside it must
// clear Ahead via that shared refs tree watch.
func TestGitStatusUpdatesAheadAfterExternalPushInLinkedWorktree(t *testing.T) {
	mainDir, _ := newTrackedTestRepository(t, "main", false)
	wtDir := filepath.Join(t.TempDir(), "linked-wt")
	gitRun(t, mainDir, "worktree", "add", "-b", "wt/topic", wtDir)
	gitRun(t, wtDir, "push", "-u", "origin", "wt/topic")
	writeWorktreeFile(t, wtDir, "tracked.txt", "worktree edit\n")
	gitRun(t, wtDir, "add", "tracked.txt")
	gitRun(t, wtDir, "commit", "-m", "worktree ahead")

	h, p := openObservedRepository(t, wtDir, quickWorktreePace)
	awaitGitWatchesInstalled(h, p)
	reportWorktreeChanges(h, p)

	if p.observe.metadata == nil || p.observe.metadata.GitDirectory == p.observe.metadata.GitCommonDirectory {
		t.Fatalf("expected linked worktree distinct GitDirectory/GitCommonDirectory, got %+v", p.observe.metadata)
	}
	if p.git.status.Ahead != 1 || p.git.status.Behind != 0 {
		t.Fatalf("initial ahead/behind = %d/%d, want 1/0", p.git.status.Ahead, p.git.status.Behind)
	}

	gitRun(t, wtDir, "push")
	h.settleUntil("ahead count to clear after external push in linked worktree", func() bool {
		return p.git.status.Ahead == 0 && p.git.status.Behind == 0
	})
}

func TestLocalGitWatchTargetsIncludesRecursiveRefsTree(t *testing.T) {
	t.Run("normal repository with refs directory", func(t *testing.T) {
		root := t.TempDir()
		gitDir := filepath.Join(root, ".git")
		refsDir := filepath.Join(gitDir, "refs")
		if err := os.MkdirAll(refsDir, 0o700); err != nil {
			t.Fatal(err)
		}
		got := localGitWatchTargets(core.GitWatchContext{
			RepositoryRoot:     root,
			GitDirectory:       gitDir,
			GitCommonDirectory: gitDir,
		})
		want := []gitWatchTarget{{dir: gitDir}, {dir: refsDir, tree: true}}
		if !slices.Equal(got, want) {
			t.Fatalf("targets = %+v, want %+v", got, want)
		}
	})

	t.Run("linked worktree watches private gitdir common dir and shared refs tree", func(t *testing.T) {
		root := t.TempDir()
		commonDir := filepath.Join(root, "main", ".git")
		gitDir := filepath.Join(commonDir, "worktrees", "linked")
		refsDir := filepath.Join(commonDir, "refs")
		if err := os.MkdirAll(gitDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(refsDir, 0o700); err != nil {
			t.Fatal(err)
		}
		got := localGitWatchTargets(core.GitWatchContext{
			RepositoryRoot:     filepath.Join(root, "linked"),
			GitDirectory:       gitDir,
			GitCommonDirectory: commonDir,
		})
		want := []gitWatchTarget{{dir: gitDir}, {dir: commonDir}, {dir: refsDir, tree: true}}
		if !slices.Equal(got, want) {
			t.Fatalf("targets = %+v, want %+v", got, want)
		}
	})

	t.Run("repository without refs directory or with non-directory refs skips refs target", func(t *testing.T) {
		root := t.TempDir()
		gitDir := filepath.Join(root, ".git")
		if err := os.MkdirAll(gitDir, 0o700); err != nil {
			t.Fatal(err)
		}
		got := localGitWatchTargets(core.GitWatchContext{
			RepositoryRoot:     root,
			GitDirectory:       gitDir,
			GitCommonDirectory: "",
		})
		want := []gitWatchTarget{{dir: gitDir}}
		if !slices.Equal(got, want) {
			t.Fatalf("missing refs targets = %+v, want %+v", got, want)
		}
		if err := os.WriteFile(filepath.Join(gitDir, "refs"), []byte("not a dir"), 0o600); err != nil {
			t.Fatal(err)
		}
		got = localGitWatchTargets(core.GitWatchContext{
			RepositoryRoot:     root,
			GitDirectory:       gitDir,
			GitCommonDirectory: gitDir,
		})
		if !slices.Equal(got, want) {
			t.Fatalf("file refs targets = %+v, want %+v", got, want)
		}
	})
}

func TestCoreClassifiesRemoteTrackingRefsAsMetadata(t *testing.T) {
	client := core.NewClient()
	normal := core.GitMetadataContext{
		WorkspaceRoot:      "workspace/main",
		RepositoryRoot:     "workspace/main",
		GitDirectory:       "workspace/main/.git",
		GitCommonDirectory: "workspace/main/.git",
	}
	linked := core.GitMetadataContext{
		WorkspaceRoot:      "workspace/linked",
		RepositoryRoot:     "workspace/linked",
		GitDirectory:       "workspace/main/.git/worktrees/linked",
		GitCommonDirectory: "workspace/main/.git",
	}
	for _, tc := range []struct {
		name      string
		meta      core.GitMetadataContext
		paths     []string
		wantScope gitChangeScope
	}{
		{
			name: "normal remote tracking and nested branches",
			meta: normal,
			paths: []string{
				"workspace/main/.git/refs",
				"workspace/main/.git/refs/remotes/origin/main",
				"workspace/main/.git/refs/remotes/origin/feature/demo",
				"workspace/main/.git/refs/heads/feature/demo",
			},
			wantScope: gitChangeScope{status: true, history: true},
		},
		{
			name: "linked worktree shared remote tracking refs",
			meta: linked,
			paths: []string{
				"workspace/main/.git/refs/remotes/origin/wt/topic",
				"workspace/main/.git/refs/heads/main",
			},
			wantScope: gitChangeScope{status: true, history: true},
		},
		{
			name:      "linked worktree own index remains index-only",
			meta:      linked,
			paths:     []string{"workspace/main/.git/worktrees/linked/index"},
			wantScope: gitChangeScope{status: true, history: false},
		},
	} {
		events, err := client.GitClassifyMetadataChanges(t.Context(), tc.meta, tc.paths)
		if err != nil {
			t.Fatalf("%s: GitClassifyMetadataChanges failed: %v", tc.name, err)
		}
		if len(events) != len(tc.paths) {
			t.Fatalf("%s: len(events) = %d, want %d", tc.name, len(events), len(tc.paths))
		}
		for i, ev := range events {
			if ev.Kind != "metadata" {
				t.Fatalf("%s: path %q classified as %q, want metadata", tc.name, tc.paths[i], ev.Kind)
			}
		}
		if got := gitScopeOf(events, nil); got != tc.wantScope {
			t.Fatalf("%s: scope = %+v, want %+v", tc.name, got, tc.wantScope)
		}
	}
}

type stubGitDirWatch struct {
	mu      sync.Mutex
	wake    func()
	pending app.DirectoryChanges
	closed  bool
}

func (w *stubGitDirWatch) push(changes app.DirectoryChanges) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	if changes.Resync {
		w.pending = app.DirectoryChanges{Resync: true}
	} else {
		w.pending.Names = append(w.pending.Names, changes.Names...)
	}
	wake := w.wake
	w.mu.Unlock()
	if wake != nil {
		wake()
	}
}

func (w *stubGitDirWatch) Changes(buf []string) app.DirectoryChanges {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := app.DirectoryChanges{
		Names:  append(buf[:0], w.pending.Names...),
		Resync: w.pending.Resync,
	}
	w.pending = app.DirectoryChanges{}
	return out
}

func (w *stubGitDirWatch) Close() {
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
}

func (w *stubGitDirWatch) isClosed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

type recordingClassifyKernel struct {
	*testKernel
	mu      sync.Mutex
	batches [][]string
}

func (k *recordingClassifyKernel) GitClassifyMetadataChanges(ctx context.Context, metadata core.GitMetadataContext, paths []string) ([]core.GitMetadataEvent, error) {
	k.mu.Lock()
	k.batches = append(k.batches, slices.Clone(paths))
	k.mu.Unlock()
	return k.testKernel.GitClassifyMetadataChanges(ctx, metadata, paths)
}

func (k *recordingClassifyKernel) recordedPaths() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []string
	for _, b := range k.batches {
		out = append(out, b...)
	}
	return out
}

func TestGitObservationBatchesPathsUntilClassification(t *testing.T) {
	k := &recordingClassifyKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h, p, _, gitDir, _ := newObservationStubHarness(t, k)
	paths := []string{filepath.Join(gitDir, "index.lock"), filepath.Join(gitDir, "HEAD")}
	// Two separate wakes before the window drains the debounce completion.
	for _, path := range paths {
		h.app.addGitPath(p, path)
		h.app.scheduleGitObservation(p)
	}
	h.settleUntil("metadata batch classified", func() bool { return !p.observe.running })
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.batches) != 1 || !slices.Equal(k.batches[0], paths) {
		t.Fatalf("metadata batches = %v, want one batch containing %v", k.batches, paths)
	}
}

func TestGitHeadUpdatesTitleWhileStatusIsBusy(t *testing.T) {
	t.Run("success", func(t *testing.T) { checkGitHeadDuringStatus(t, nil) })
	t.Run("failure", func(t *testing.T) { checkGitHeadDuringStatus(t, errTest) })
}

func checkGitHeadDuringStatus(t *testing.T, statusErr error) {
	t.Helper()
	old := core.GitStatus{RepositoryRoot: ".", Branch: "main", Ahead: 2, Behind: 1}
	k := &delayedCheckoutKernel{
		testKernel: &testKernel{Client: core.NewClient(), status: old},
		started:    make(chan struct{}), release: make(chan struct{}),
	}
	logger := &treeRecordingLog{}
	gate := &gitStatusGate{Kernel: k, requests: make(chan chan gitStatusAnswer, 2)}
	kernel := struct {
		*gitStatusGate
		gitObserveKernel
	}{gate, k}
	h := newHarnessWithOptions(t, Options{Kernel: kernel, Logs: logger, Store: newBuildReloadStore(t)})
	release := sync.OnceFunc(func() { close(k.release) })
	t.Cleanup(release)
	h.app.openProject(t.TempDir())
	p := h.app.project
	t.Cleanup(p.cancel)
	gate.next(t) <- gitStatusAnswer{status: old}
	h.await("initial status", func() bool { return p.git.branch() == "main" })
	// A linked worktree's HEAD can be outside the project and the common directory.
	dir := t.TempDir()
	p.observe.metadata = &core.GitMetadataContext{
		RepositoryRoot: p.root, WorkspaceRoot: p.root, GitDirectory: dir, GitCommonDirectory: t.TempDir(),
	}
	watch := &stubGitDirWatch{}
	slot := &documentWatch{watch: watch}
	p.observe.watches = map[string]*documentWatch{dir: slot}
	h.app.loadGit(p)
	running := gate.next(t)
	switchBranch := func(branch string) {
		t.Helper()
		writeWorktreeFile(t, dir, "HEAD", "ref: refs/heads/"+branch+"\n")
		watch.push(app.DirectoryChanges{Names: []string{"HEAD"}})
		h.app.drainGitWatch(p, gitWatchTarget{dir: dir}, slot)
	}
	switchBranch("old-branch")
	awaitSignal(t, "first HEAD read", k.started)
	switchBranch("topic/two")
	release()
	h.await("new branch on screen with status held", func() bool {
		button, ok := h.findPageHit(h.app.text.Title.BranchMenu)
		return p.gitRead.pending && ok && button.Value == "topic/two"
	})
	if ahead, behind := p.titleTracking(); ahead != 0 || behind != 0 || p.git.branch() != "main" {
		t.Fatalf("title reused old counts or changed the status: %d/%d, branch %q", ahead, behind, p.git.branch())
	}
	running <- gitStatusAnswer{status: old, err: statusErr}
	h.await("follow-up status read", func() bool { return !p.gitRead.pending })
	if statusErr != nil && !hasFailedEvent(logger, backgroundFailedEvent, "git_status") {
		t.Fatal("the earlier status failure was not logged")
	}
	if got := p.titleBranch(); got != "topic/two" {
		t.Fatalf("earlier read reverted the title to %q", got)
	}
	gate.next(t) <- gitStatusAnswer{status: core.GitStatus{RepositoryRoot: ".", Branch: "latest", Behind: 3}}
	h.await("authoritative status", func() bool { return p.titleBranch() == "latest" })
	if ahead, behind := p.titleTracking(); ahead != 0 || behind != 3 {
		t.Fatalf("latest tracking = %d/%d, want 0/3", ahead, behind)
	}
}

func TestGitHeadPreviewFollowsRepositoryOwnership(t *testing.T) {
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(parent, "sub")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "alias")
	createWorkbenchSymlinkOrSkip(t, child, link)
	k := &testKernel{Client: core.NewClient(), status: core.GitStatus{RepositoryRoot: parent, Branch: "parent"}}
	h := newHarness(t, k)
	h.open(link)
	h.settle()
	p := h.app.project
	dir := t.TempDir()
	p.observe.metadata = &core.GitMetadataContext{RepositoryRoot: parent, GitDirectory: dir}
	writeWorktreeFile(t, dir, "HEAD", "ref: refs/heads/parent-next\n")
	h.app.previewGitHead(p)
	h.await("parent preview", func() bool { return p.titleBranch() == "parent-next" })
	// An already running status discovers a new repository at the project root.
	childStatus := core.GitStatus{RepositoryRoot: ".", Branch: "child"}
	g := h.app.newGitState(t.Context(), p.root, false, childStatus, nil)
	h.app.setGit(p, g, p.gitStatusGeneration.Load())
	h.app.previewGitHead(p)
	h.settle()
	if got := p.titleBranch(); got != "child" {
		t.Fatalf("parent watch replaced the child's branch with %q", got)
	}
	p.observe.metadata.RepositoryRoot = child
	writeWorktreeFile(t, dir, "HEAD", "ref: refs/heads/child-next\n")
	h.app.previewGitHead(p)
	h.await("child preview through a symlink", func() bool { return p.titleBranch() == "child-next" })
}

func TestGitHeadResyncDiscardsPendingPreview(t *testing.T) {
	k := &delayedCheckoutKernel{
		testKernel: &testKernel{Client: core.NewClient(), status: core.GitStatus{RepositoryRoot: ".", Branch: "main"}},
		started:    make(chan struct{}), release: make(chan struct{}),
	}
	h, p, _, _, _ := newObservationStubHarness(t, k)
	release := sync.OnceFunc(func() { close(k.release) })
	t.Cleanup(release)
	dir := t.TempDir()
	p.observe.metadata.GitDirectory = dir
	p.observe.openWatch = func(string, bool, func()) (documentDirectoryWatch, error) { return &stubGitDirWatch{}, nil }
	watch := &stubGitDirWatch{}
	slot := &documentWatch{watch: watch}
	p.observe.watches[dir] = slot
	writeWorktreeFile(t, dir, "HEAD", "ref: refs/heads/old-branch\n")
	watch.push(app.DirectoryChanges{Names: []string{"HEAD"}})
	h.app.drainGitWatch(p, gitWatchTarget{dir: dir}, slot)
	awaitSignal(t, "HEAD read", k.started)
	watch.push(app.DirectoryChanges{Resync: true})
	h.app.drainGitWatch(p, gitWatchTarget{dir: dir}, slot)
	release()
	h.await("superseded HEAD read", func() bool { return p.observe.readingHead == nil })
	if got := p.titleBranch(); got != "main" {
		t.Fatalf("old HEAD published %q after resync", got)
	}
}

type gitWatchCall struct {
	dir  string
	tree bool
}

func newObservationStubHarness(t *testing.T, kernel Kernel) (*harness, *project, string, string, string) {
	t.Helper()
	h := newHarness(t, kernel)
	root := t.TempDir()
	h.open(root)
	h.settle()
	p := h.app.project
	gitDir := filepath.Join(root, ".git")
	refsDir := filepath.Join(gitDir, "refs")
	p.observe.metadata = &core.GitMetadataContext{
		RepositoryRoot:     root,
		GitDirectory:       gitDir,
		GitCommonDirectory: gitDir,
		WorkspaceRoot:      root,
	}
	p.observe.watches = make(map[string]*documentWatch)
	return h, p, root, gitDir, refsDir
}

func TestDrainGitWatchJoinsTreePathsAndPreservesTreeOnResync(t *testing.T) {
	k := &recordingClassifyKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h, p, _, _, refsDir := newObservationStubHarness(t, k)
	var mu sync.Mutex
	var calls []gitWatchCall
	var watches []*stubGitDirWatch
	p.observe.openWatch = func(dir string, tree bool, wake func()) (documentDirectoryWatch, error) {
		w := &stubGitDirWatch{wake: wake}
		mu.Lock()
		calls = append(calls, gitWatchCall{dir: dir, tree: tree})
		watches = append(watches, w)
		mu.Unlock()
		return w, nil
	}

	h.app.startGitWatch(p, gitWatchTarget{dir: refsDir, tree: true})
	awaitGitWatchesInstalled(h, p)

	mu.Lock()
	first := watches[0]
	mu.Unlock()
	first.push(app.DirectoryChanges{Names: []string{"remotes/origin/feature/demo"}})
	wantPath := filepath.Join(refsDir, "remotes", "origin", "feature", "demo")
	h.settleUntil("classified tree watch path", func() bool {
		return !p.observe.running && slices.Contains(k.recordedPaths(), wantPath)
	})

	first.push(app.DirectoryChanges{Resync: true})
	h.settleUntil("resync closes previous watch and reopens tree watch", func() bool {
		mu.Lock()
		n := len(watches)
		mu.Unlock()
		return n == 2 && first.isClosed()
	})
	awaitGitWatchesInstalled(h, p)

	mu.Lock()
	gotCalls := slices.Clone(calls)
	mu.Unlock()
	wantCalls := []gitWatchCall{{dir: refsDir, tree: true}, {dir: refsDir, tree: true}}
	if !slices.Equal(gotCalls, wantCalls) {
		t.Fatalf("watch calls = %+v, want %+v", gotCalls, wantCalls)
	}
}

func TestDrainGitWatchFallsBackOnceOnErrWatchTooLarge(t *testing.T) {
	h, p, _, gitDir, refsDir := newObservationStubHarness(t, &testKernel{Client: core.NewClient()})
	headsDir := filepath.Join(refsDir, "heads")
	remotesDir := filepath.Join(refsDir, "remotes")
	if err := os.MkdirAll(headsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(remotesDir, 0o700); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var calls []gitWatchCall
	var commonWatch *stubGitDirWatch
	p.observe.openWatch = func(dir string, tree bool, wake func()) (documentDirectoryWatch, error) {
		mu.Lock()
		calls = append(calls, gitWatchCall{dir: dir, tree: tree})
		mu.Unlock()
		switch dir {
		case refsDir, remotesDir:
			return nil, app.ErrWatchTooLarge
		case gitDir:
			w := &stubGitDirWatch{wake: wake}
			mu.Lock()
			commonWatch = w
			mu.Unlock()
			return w, nil
		default:
			return &stubGitDirWatch{wake: wake}, nil
		}
	}

	h.app.startGitWatch(p, gitWatchTarget{dir: gitDir})
	h.app.startGitWatch(p, gitWatchTarget{dir: refsDir, tree: true})
	h.settleUntil("ErrWatchTooLarge fallback installs heads and stops", func() bool {
		return p.observe.refsTooLarge && p.observe.watches[refsDir] == nil &&
			p.observe.watches[headsDir] != nil && p.observe.watches[remotesDir] != nil &&
			!p.observe.running
	})
	awaitGitWatchesInstalled(h, p)

	// A subsequent "refs" notification on the common directory must not re-attempt refsDir.
	mu.Lock()
	cw := commonWatch
	mu.Unlock()
	cw.push(app.DirectoryChanges{Names: []string{"refs"}})
	h.settleUntil("common dir refs event processed", func() bool {
		return !p.observe.running && len(p.observe.paths) == 0
	})

	mu.Lock()
	gotCalls := slices.Clone(calls)
	mu.Unlock()
	refsAttempts := 0
	remotesAttempts := 0
	headsAttempts := 0
	for _, c := range gotCalls {
		switch c.dir {
		case refsDir:
			refsAttempts++
			if !c.tree {
				t.Fatalf("expected refsDir call with tree=true, got %+v", c)
			}
		case remotesDir:
			remotesAttempts++
			if !c.tree {
				t.Fatalf("expected remotesDir call with tree=true, got %+v", c)
			}
		case headsDir:
			headsAttempts++
			if c.tree {
				t.Fatalf("expected headsDir call with tree=false, got %+v", c)
			}
		}
	}
	if refsAttempts != 1 || remotesAttempts != 1 || headsAttempts != 1 {
		t.Fatalf("unexpected watch attempts (refs=%d remotes=%d heads=%d): %+v", refsAttempts, remotesAttempts, headsAttempts, gotCalls)
	}
}

func TestDrainGitWatchWatchesLateCreatedRefsDirectory(t *testing.T) {
	h, p, _, gitDir, refsDir := newObservationStubHarness(t, &testKernel{Client: core.NewClient()})
	if err := os.MkdirAll(gitDir, 0o700); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var calls []gitWatchCall
	var commonWatch *stubGitDirWatch
	p.observe.openWatch = func(dir string, tree bool, wake func()) (documentDirectoryWatch, error) {
		mu.Lock()
		calls = append(calls, gitWatchCall{dir: dir, tree: tree})
		w := &stubGitDirWatch{wake: wake}
		if dir == gitDir {
			commonWatch = w
		}
		mu.Unlock()
		return w, nil
	}

	h.app.startGitWatch(p, gitWatchTarget{dir: gitDir})
	awaitGitWatchesInstalled(h, p)

	if err := os.MkdirAll(refsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	cw := commonWatch
	mu.Unlock()
	cw.push(app.DirectoryChanges{Names: []string{"refs"}})
	h.settleUntil("late refs tree watch installed", func() bool {
		return p.observe.watches[refsDir] != nil && !p.observe.refsPending
	})
	awaitGitWatchesInstalled(h, p)

	mu.Lock()
	gotCalls := slices.Clone(calls)
	mu.Unlock()
	if !slices.Contains(gotCalls, gitWatchCall{dir: refsDir, tree: true}) {
		t.Fatalf("expected recursive watch on %q, got %+v", refsDir, gotCalls)
	}
}
