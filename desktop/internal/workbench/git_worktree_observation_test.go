package workbench

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
)

// An edit to a file of the working tree writes no Git metadata, so the metadata watches never
// see it (#2797). These tests change a tracked file of a clean repository and wait for the
// Changes the Commit tool window lists to name it, with no refresh pressed.

// quickWorktreePace keeps the behavioral tests short; the production pace has its own tests.
var quickWorktreePace = worktreePace{quiet: time.Millisecond, interval: 10 * time.Millisecond}

// newCleanTestRepository is a repository on main with one committed file, tracked.txt, and
// nothing changed.
func newCleanTestRepository(t *testing.T) string {
	t.Helper()
	requireTestGit(t)
	dir := t.TempDir()
	gitRun(t, dir, "init")
	gitRun(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	writeWorktreeFile(t, dir, "tracked.txt", "first\n")
	gitRun(t, dir, "add", "tracked.txt")
	gitRun(t, dir, "commit", "-m", "initial")
	return dir
}

// writeWorktreeFile writes name in dir as another program would, outside the window.
func writeWorktreeFile(t *testing.T, dir, name, value string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

// openObservedRepository opens dir and waits until its Git metadata is watched and the first
// status lists no change.
func openObservedRepository(t *testing.T, dir string, pace worktreePace) (*harness, *project) {
	t.Helper()
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	h.app.worktreePace = pace
	h.open(dir)
	p := h.app.project
	h.settleUntil("the watched repository", func() bool {
		return p.git.isRepository() && p.observe.metadata != nil && !p.observe.running
	})
	h.settleChain()
	if len(p.git.status.Changes) != 0 {
		t.Fatalf("a clean repository lists changes: %+v", p.git.status.Changes)
	}
	return h, p
}

// reportWorktreeChanges replaces the watch of the project folder with one that reported names,
// and hands them to the window. With no names it only silences the native watch.
func reportWorktreeChanges(h *harness, p *project, names ...string) {
	slot := &documentWatch{}
	slot.finish(&batchSearchWatch{names: names}, nil)
	slot.state() // A watch installed before, not a new registration.
	replaceSearchWatchForTest(p, slot)
	p.search.watchReady, p.search.watchAvailable = true, true
	if len(names) != 0 {
		h.app.drainProjectSearchWatch(p, slot)
	}
}

func listsChange(p *project, path string) bool {
	_, ok := p.git.changeAt(path)
	return ok
}

// A file another program writes reaches the Changes through the watch of the project folder.
func TestGitStatusFollowsAWatchedWorkingTreeChange(t *testing.T) {
	dir := newCleanTestRepository(t)
	h, p := openObservedRepository(t, dir, quickWorktreePace)

	writeWorktreeFile(t, dir, "tracked.txt", "second\n")
	writeWorktreeFile(t, dir, "added.txt", "new\n")
	reportWorktreeChanges(h, p, "tracked.txt", "added.txt")
	h.settleUntil("the externally changed files among the changes", func() bool {
		return listsChange(p, "tracked.txt") && listsChange(p, "added.txt")
	})
}

// A file saved in the editor reaches the Changes without waiting for the folder watch.
func TestGitStatusFollowsASaveInTheEditor(t *testing.T) {
	dir := newCleanTestRepository(t)
	h, p := openObservedRepository(t, dir, quickWorktreePace)
	reportWorktreeChanges(h, p)
	path := filepath.Join(dir, "tracked.txt")
	h.app.openFile(p, path)
	h.settle()
	doc := p.docs.byPath(path)
	if doc == nil {
		t.Fatalf("tracked.txt did not open: %q", h.app.notice)
	}
	if err := doc.view.ApplyEdits([]editorview.TextEdit{{
		Range: editorview.Range{Start: 0, End: doc.view.TextSnapshot().Len()},
		Text:  "edited\n",
	}}); err != nil {
		t.Fatal(err)
	}
	h.app.saveDocument(p, doc.id)
	h.settleUntil("the saved file among the changes", func() bool { return listsChange(p, "tracked.txt") })
}

// The Changes follow the working tree while the window is in the background too. When healthy
// workspace and Git metadata watches cover the repository root, activating the window skips a
// blind status scan; when the workspace watch is unavailable, activation falls back to reading
// the status once more so unreported changes are still picked up.
func TestGitStatusFollowsTheBackgroundAndReadsOnActivation(t *testing.T) {
	dir := newCleanTestRepository(t)
	h, p := openObservedRepository(t, dir, quickWorktreePace)

	h.config.OnFocusLost()
	writeWorktreeFile(t, dir, "tracked.txt", "second\n")
	reportWorktreeChanges(h, p, "tracked.txt")
	h.settleUntil("the change made in the background among the changes", func() bool {
		return listsChange(p, "tracked.txt")
	})

	// With healthy workspace and metadata watches covering the repo root, activating the window
	// must not blindly re-run git status.
	reportWorktreeChanges(h, p)
	writeWorktreeFile(t, dir, "unreported.txt", "new\n")
	h.config.OnActivate()
	h.settle()
	if listsChange(p, "unreported.txt") {
		t.Fatal("activation ran a blind git status even though workspace and metadata watches were healthy")
	}

	// Once the workspace watch is degraded/unavailable, activating the window falls back to
	// reading Git status and picks up the unreported change.
	p.search.watchAvailable = false
	h.config.OnFocusLost()
	h.config.OnActivate()
	h.settleUntil("the unreported change among the changes", func() bool { return listsChange(p, "unreported.txt") })
}

// A metadata change is not held behind a read waiting for the working tree to be quiet.
func TestGitStatusDoesNotHoldAMetadataChangeBehindTheWorkingTree(t *testing.T) {
	dir := newCleanTestRepository(t)
	h, p := openObservedRepository(t, dir, worktreePace{quiet: time.Hour, interval: time.Hour})

	writeWorktreeFile(t, dir, "tracked.txt", "second\n")
	reportWorktreeChanges(h, p, "tracked.txt")
	if p.observe.hurry == nil {
		t.Fatal("no read waits for the working tree")
	}
	gitRun(t, dir, "add", "tracked.txt")
	h.settleUntil("the change staged outside the window", func() bool {
		return listsChange(p, "tracked.txt") && p.git.stagedCount() == 1
	})
}

// heldGitStatusKernel holds one status read, once Git has answered it, until release is closed.
type heldGitStatusKernel struct {
	gitKernel
	hold    atomic.Bool
	held    chan struct{}
	release chan struct{}
}

func (k *heldGitStatusKernel) gitStatus(ctx context.Context, root string, read func(context.Context, string) (core.GitStatus, error)) (core.GitStatus, error) {
	status, err := read(ctx, root)
	if k.hold.CompareAndSwap(true, false) {
		k.held <- struct{}{}
		select {
		case <-k.release:
		case <-ctx.Done():
			return core.GitStatus{}, ctx.Err()
		}
	}
	return status, err
}

func (k *heldGitStatusKernel) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	return k.gitStatus(ctx, root, k.gitKernel.GitStatus)
}

func (k *heldGitStatusKernel) GitStatusWithIgnored(ctx context.Context, root string) (core.GitStatus, error) {
	return k.gitStatus(ctx, root, k.gitKernel.GitStatusWithIgnored)
}

// A working-tree change reported while a status read runs is not read alongside it, and not lost:
// it is read once that read has answered (#2864).
func TestGitStatusReadsAWorkingTreeChangeReportedDuringARead(t *testing.T) {
	dir := newCleanTestRepository(t)
	h, p := openObservedRepository(t, dir, quickWorktreePace)
	k := &heldGitStatusKernel{gitKernel: *h.app.kernel.(*gitKernel), held: make(chan struct{}, 1), release: make(chan struct{})}
	h.app.kernel = k
	release := sync.OnceFunc(func() { close(k.release) })
	defer release()
	k.hold.Store(true)
	h.app.reloadGit(p)
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-k.held:
	case <-timer.C:
		t.Fatal("the status read did not start")
	}

	writeWorktreeFile(t, dir, "tracked.txt", "second\n")
	reportWorktreeChanges(h, p, "tracked.txt")
	release()
	h.settleUntil("the change reported during the read among the changes", func() bool {
		return listsChange(p, "tracked.txt")
	})
}

// simulateWorktreeReads models the reads the window schedules for working-tree changes at the
// given times, with reads that take no time: a wait begins at the first change after the last
// read, and each change that arrives before its read is due moves the read.
func simulateWorktreeReads(pace worktreePace, changes []int64) []int64 {
	var reads []int64
	var readAt int64
	for i := 0; i < len(changes); {
		start := changes[i]
		var earliest int64
		if readAt != 0 {
			earliest = readAt + int64(pace.interval)
		}
		deadline := pace.deadline(start, earliest)
		last := changes[i]
		for i++; i < len(changes) && changes[i] < pace.due(last, earliest, deadline); i++ {
			last = changes[i]
		}
		readAt = pace.due(last, earliest, deadline)
		reads = append(reads, readAt)
	}
	return reads
}

// changesEvery is a change every step from start until end.
func changesEvery(start, step, end time.Duration) []int64 {
	var changes []int64
	for at := start; at < end; at += step {
		changes = append(changes, int64(at))
	}
	return changes
}

// A lone change is read once the tree is quiet; a tree that keeps changing, whether faster or
// slower than it goes quiet, is read at most once per interval, and its last change is read.
func TestWorktreePaceReadsAtOnceAndBoundsSteadyWrites(t *testing.T) {
	pace := defaultWorktreePace
	start := int64(10 * time.Second)
	if reads := simulateWorktreeReads(pace, []int64{start}); len(reads) != 1 || reads[0] != start+int64(pace.quiet) {
		t.Fatalf("a lone change is read at %v, want once at %v", reads, start+int64(pace.quiet))
	}
	cases := []struct {
		name string
		step time.Duration
	}{
		{"a build writing without pause", 20 * time.Millisecond},
		{"a program logging every half second", 500 * time.Millisecond},
	}
	for _, tc := range cases {
		changes := changesEvery(time.Second, tc.step, 21*time.Second)
		reads := simulateWorktreeReads(pace, changes)
		for i := 1; i < len(reads); i++ {
			if gap := time.Duration(reads[i] - reads[i-1]); gap < pace.interval {
				t.Fatalf("%s: reads %v apart, want at least %v", tc.name, gap, pace.interval)
			}
		}
		if limit := int(20*time.Second/pace.interval) + 1; len(reads) > limit {
			t.Fatalf("%s: %d reads in 20s, want at most %d", tc.name, len(reads), limit)
		}
		if last := changes[len(changes)-1]; reads[len(reads)-1] < last {
			t.Fatalf("%s: the change at %v is never read", tc.name, time.Duration(last))
		}
	}
}

// A wait for a quiet working tree ends at once, reading nothing, for a metadata change or when
// the project closes.
func TestWorktreeWaitEndsForAMetadataChangeOrClose(t *testing.T) {
	long := worktreePace{quiet: time.Hour, interval: time.Hour}
	var changed atomic.Int64
	changed.Store(gitObserveNow())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hurry := make(chan struct{})
	close(hurry)
	if waitForQuietWorktree(ctx, long, &changed, 0, hurry) {
		t.Fatal("a metadata change left the wait to read")
	}
	closed, closeProject := context.WithCancel(ctx)
	closeProject()
	if waitForQuietWorktree(closed, long, &changed, 0, make(chan struct{})) {
		t.Fatal("a closed project still read")
	}
}

// A linked worktree shares info/exclude with its main checkout, which may lie outside the open
// workspace. Watching the shared info directory picks up in-place edits to info/exclude and
// survives directory replacement without relying on blind activation rescans.
func TestLinkedWorktreeDetectsInPlaceExcludeEditAndReplacement(t *testing.T) {
	// Git installations need not ship a template containing info/exclude.
	// The test needs an existing file so the first edit is an in-place write.
	t.Setenv("GIT_TEMPLATE_DIR", t.TempDir())
	mainDir := newCleanTestRepository(t)
	info := filepath.Join(mainDir, ".git", "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		t.Fatal(err)
	}
	writeWorktreeFile(t, info, "exclude", "# initial\n")
	siblingParent := t.TempDir()
	worktreeDir := filepath.Join(siblingParent, "linked-wt")
	gitRun(t, mainDir, "worktree", "add", "-b", "wt-exclude", worktreeDir)

	h, p := openObservedRepository(t, worktreeDir, quickWorktreePace)
	infoDir := filepath.Join(gitCommonDirectory(p.observe.metadata), "info")
	// Linux watches individual tree nodes by default. Request the real
	// recursive workspace watch explicitly before asserting full coverage.
	// Platforms that already registered it reuse the existing watch.
	h.app.startProjectSearchWatch(p)
	h.settleUntil("shared info watch active", func() bool {
		slot := p.observe.watches[infoDir]
		return slot != nil && slot.active()
	})
	h.settleUntil("workspace and Git watches cover the linked repository", func() bool {
		return p.worktreeWatchCoversRepository() && p.observe.watches[infoDir].active()
	})
	writeWorktreeFile(t, worktreeDir, "notes.tmp", "draft\n")
	reportWorktreeChanges(h, p, "notes.tmp")
	h.settleUntil("untracked notes.tmp listed in linked worktree changes", func() bool {
		return listsChange(p, "notes.tmp")
	})

	// Edit the main checkout's .git/info/exclude in place while the linked worktree is open.
	excludePath := filepath.Join(infoDir, "exclude")
	existing, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(excludePath, append(existing, []byte("\n*.tmp\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	h.settleUntil("notes.tmp ignored after in-place info/exclude edit", func() bool {
		return !listsChange(p, "notes.tmp")
	})

	// Replace the shared info directory wholesale and verify subsequent in-place edits are still watched.
	if err := os.RemoveAll(infoDir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(infoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(excludePath, []byte("# reset\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.settleUntil("notes.tmp reappears after info directory replacement", func() bool {
		return listsChange(p, "notes.tmp") && p.observe.watches[infoDir] != nil && p.observe.watches[infoDir].active()
	})

	// An in-place edit inside the newly created info directory is picked up by the re-installed watch.
	if err := os.WriteFile(excludePath, []byte("*.tmp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.settleUntil("notes.tmp ignored again after editing replaced info/exclude", func() bool {
		return !listsChange(p, "notes.tmp")
	})
}
