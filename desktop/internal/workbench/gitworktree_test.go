package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// newWorktreeRepository is newTestRepository with a linked worktree on the branch feature,
// checked out beside it. It returns the repository and the linked checkout's canonical path,
// the path Git lists it by.
func newWorktreeRepository(t *testing.T) (string, string) {
	t.Helper()
	dir := newTestRepository(t)
	linked := filepath.Join(t.TempDir(), "feature-checkout")
	gitRun(t, dir, "worktree", "add", "-b", "feature", linked)
	resolved, err := filepath.EvalSymlinks(linked)
	if err != nil {
		t.Fatal(err)
	}
	return dir, resolved
}

func TestOwnCheckoutRootAcceptsTheCanonicalCurrentWorktree(t *testing.T) {
	p := &project{root: filepath.Join(string(filepath.Separator), "link", "repo")}
	p.git.status.RepositoryRoot = "."
	p.worktrees.list = []core.GitWorktree{
		{Path: filepath.Join(string(filepath.Separator), "real", "repo"), IsCurrent: true},
		{Path: filepath.Join(string(filepath.Separator), "linked", "repo")},
	}
	if !p.ownCheckoutRoot(filepath.Join(string(filepath.Separator), "real", "repo")) {
		t.Fatal("the canonical current worktree is not the project's checkout")
	}
	if !p.ownCheckoutRoot(filepath.Join(string(filepath.Separator), "link", "repo")) {
		t.Fatal("the status repository root is not the project's checkout")
	}
	if p.ownCheckoutRoot(filepath.Join(string(filepath.Separator), "linked", "repo")) {
		t.Fatal("a linked worktree is the project's checkout")
	}
}

// openWorktrees opens dir and shows the Worktrees tab of the Git tool window until the
// worktrees and their changes have been read.
func (h *harness) openWorktrees(t *testing.T, dir string) *worktreeState {
	t.Helper()
	h.open(dir)
	p := h.app.project
	if p == nil || !p.git.isRepository() {
		t.Fatalf("the project is not a loaded repository: %+v", p)
	}
	h.app.layout.gitTab = gitTabWorktrees
	h.app.invalidator.Invalidate()
	h.settle()
	w := &p.worktrees
	if !w.started {
		h.click(center(h.button(itemGit)))
		h.settle()
	}
	if !w.started {
		t.Fatal("the Worktrees tab is not shown")
	}
	h.await("the worktrees and their changes", func() bool { return w.loaded && w.countsKnown })
	return w
}

// selectWorktreeAt shows the details of the worktree registered at path, as a click on its
// row does.
func (h *harness) selectWorktreeAt(t *testing.T, path string) {
	t.Helper()
	p := h.app.project
	if _, ok := p.worktrees.find(path); !ok {
		t.Fatalf("no worktree at %s in %+v", path, p.worktrees.list)
	}
	h.app.selectWorktree(p, path)
	h.app.invalidator.Invalidate()
	h.settle()
}

// awaitWorktreeWrite waits until the write in flight finished and the list was read again.
func (h *harness) awaitWorktreeWrite(what string, w *worktreeState, done func() bool) {
	h.t.Helper()
	h.await(what, func() bool { return !w.busy && !w.loading && w.countsKnown && done() })
}

// The Worktrees item of the Git tools menu shows the Worktrees tab instead of a dialog.
func TestGitToolsMenuShowsTheWorktreesTab(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openLog(t, dir)
	lang := h.app.language()

	h.clickNamed(i18n.Shared(lang, "desktop.gitReview.menuLabel"))
	h.settle()
	h.clickNamed(i18n.Shared(lang, "git.worktrees"))
	h.settle()
	if h.app.layout.gitTab != gitTabWorktrees || !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		t.Fatalf("tab %d, Git tool window open %v; want the Worktrees tab shown", h.app.layout.gitTab, h.app.chrome.isOpen(catalogIndex[itemGit]))
	}
	if p.review.tools.open {
		t.Fatal("the menu opened the tools dialog")
	}
	h.await("the worktrees", func() bool { return p.worktrees.started && p.worktrees.loaded })
	// The Git actions menu is in the tool window's header, so it stays on every tab.
	if _, ok := h.findPageHit(h.app.text.Git.Actions); !ok {
		t.Fatal("the Worktrees tab hides the Git actions menu of the header")
	}
}

func TestWorktreesListThePrimaryAndTheLinkedCheckouts(t *testing.T) {
	dir, linked := newWorktreeRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	w := h.openWorktrees(t, dir)
	text := &h.app.text.Worktrees
	if len(w.list) != 2 {
		t.Fatalf("worktrees = %+v, want the primary and the linked one", w.list)
	}
	h.await("the linked worktree's row", func() bool {
		return h.shows(filepath.Base(linked)) && h.shows(text.BranchOf("feature")) && h.shows(text.Count(2))
	})
	current, ok := w.find(w.selected)
	if !ok || !current.IsPrimary || !current.IsCurrent {
		t.Fatalf("the selection is %q, want the open primary worktree", w.selected)
	}
	// The primary worktree carries the repository; its removal is offered with the reason it
	// cannot be done.
	h.await("why the primary worktree cannot be removed", func() bool {
		_, ok := h.findPageHit(text.RemovePrimary)
		return ok
	})
	if w.counts[current.Path] == 0 {
		t.Fatalf("counts = %v, want the primary worktree's modified file counted", w.counts)
	}
	// Core derives the states: the primary worktree's change outranks its being the open one.
	if got := w.statusOf(current); got != core.GitWorktreeModified {
		t.Fatalf("the primary worktree's state = %q, want modified", got)
	}
	if other, _ := w.find(linked); w.statusOf(other) != core.GitWorktreeAvailable {
		t.Fatalf("the linked worktree's state = %q, want available", w.statusOf(other))
	}
}

func TestWorktreesRemoveACleanLinkedCheckout(t *testing.T) {
	dir, linked := newWorktreeRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	w := h.openWorktrees(t, dir)
	text := &h.app.text.Worktrees
	h.selectWorktreeAt(t, linked)

	h.clickNamed(text.Remove)
	h.settle()
	if w.dialog != worktreeDialogRemove || w.target.Path != linked {
		t.Fatalf("dialog = %v for %q, want the removal of %q", w.dialog, w.target.Path, linked)
	}
	h.clickNamed(text.RemoveButton)
	h.awaitWorktreeWrite("the removal", w, func() bool { return len(w.list) == 1 })
	if w.dialog != worktreeDialogNone {
		t.Fatalf("dialog = %v after the removal, want none", w.dialog)
	}
	if _, err := os.Stat(linked); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the checkout is still there: %v", err)
	}
}

func TestWorktreesRemovalOfAChangedCheckoutAsksToForce(t *testing.T) {
	dir, linked := newWorktreeRepository(t)
	if err := os.WriteFile(filepath.Join(linked, "draft.txt"), []byte("draft\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, gitKernel{core.NewClient()})
	w := h.openWorktrees(t, dir)
	text := &h.app.text.Worktrees
	h.selectWorktreeAt(t, linked)

	h.clickNamed(text.Remove)
	h.settle()
	h.clickNamed(text.RemoveButton)
	h.await("Git's refusal under review", func() bool { return !w.busy && w.dialog == worktreeDialogReview })
	if w.refusal == "" {
		t.Fatal("the review shows no reason")
	}
	h.settle()
	h.clickNamed(text.ReviewForce)
	h.settle()
	if w.dialog != worktreeDialogForce {
		t.Fatalf("dialog = %v, want the forced removal's confirmation", w.dialog)
	}
	h.clickNamed(text.ForceButton)
	h.awaitWorktreeWrite("the forced removal", w, func() bool { return len(w.list) == 1 })
	if _, err := os.Stat(linked); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the checkout is still there: %v", err)
	}
}

func TestWorktreesLockAndUnlock(t *testing.T) {
	dir, linked := newWorktreeRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	w := h.openWorktrees(t, dir)
	text := &h.app.text.Worktrees
	h.selectWorktreeAt(t, linked)
	locked := func(want bool) func() bool {
		return func() bool {
			worktree, ok := w.find(linked)
			return ok && worktree.IsLocked == want
		}
	}

	h.clickNamed(text.Lock)
	h.awaitWorktreeWrite("the lock", w, locked(true))
	h.await("the removal blocked by the lock", func() bool {
		_, ok := h.findPageHit(text.RemoveLocked)
		return ok
	})
	h.clickNamed(text.Unlock)
	h.awaitWorktreeWrite("the unlock", w, locked(false))
}

func TestWorktreesCreateANewBranchBesideTheRepository(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	w := h.openWorktrees(t, dir)
	p := h.app.project
	text := &h.app.text.Worktrees

	h.clickNamed(text.New)
	h.await("the references", func() bool { return w.create.refsLoaded })
	if w.create.reference != "refs/heads/main" {
		t.Fatalf("reference = %q, want the current branch", w.create.reference)
	}
	w.create.name.SetText("topic/new thing")
	h.app.invalidator.Invalidate()
	h.settle()
	root := p.git.repositoryRoot(p.root)
	want := w.create.result.SuggestedDestination
	if filepath.Dir(want) != filepath.Dir(root) || !strings.HasPrefix(filepath.Base(want), filepath.Base(root)+"-") {
		t.Fatalf("suggestion = %q, want a checkout beside %q named after it", want, root)
	}
	if got := w.create.destination.Text(); got != want {
		t.Fatalf("destination = %q, want the suggestion %q", got, want)
	}
	t.Cleanup(func() { _ = os.RemoveAll(want) })

	h.clickNamed(text.Create)
	h.awaitWorktreeWrite("the creation", w, func() bool { return len(w.list) == 2 })
	created, ok := w.find(w.selected)
	if !ok || created.IsPrimary || created.Branch != "refs/heads/"+w.create.result.Branch.CleanedName {
		t.Fatalf("selected %+v, want the new worktree on its new branch", created)
	}
}

// The creation preview is Core's: the client sends the dialog's inputs and gets the
// suggestion, which the destination follows until the user edits it.
func TestWorktreeCreationPreviewFollowsTheSuggestionUntilEdited(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := core.NewClient()
	root := filepath.Join(t.TempDir(), "app")
	input := core.GitWorktreeCreationInput{
		Root: root, Mode: core.GitWorktreeNewBranch, Kind: "local", Name: "feature/login",
		References: []core.GitReference{{FullName: "refs/heads/main", ShortName: "main", Kind: "local", IsCurrent: true}},
	}
	got, err := client.GitWorktreeCreationPreview(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(filepath.Dir(root), "app-login")
	if got.SuggestedDestination != want || got.Destination != want || !got.DestinationIsAbsolute || !got.Ready {
		t.Fatalf("preview = %+v, want the ready suggestion %q", got, want)
	}
	if got.Reference == nil || *got.Reference != "refs/heads/main" || got.Branch == nil || got.Branch.CleanedName != "feature/login" {
		t.Fatalf("preview = %+v, want the current branch held and the name kept", got)
	}
	edited := filepath.Join(t.TempDir(), "elsewhere")
	input.Name, input.Destination, input.LastSuggestion = "feature/other", edited, want
	if got, err = client.GitWorktreeCreationPreview(ctx, input); err != nil {
		t.Fatal(err)
	}
	if got.Destination != edited || got.SuggestedDestination != filepath.Join(filepath.Dir(root), "app-other") {
		t.Fatalf("preview = %+v, want the edited destination kept beside a new suggestion", got)
	}
}

func TestWorktreeFailureTextFollowsTheCode(t *testing.T) {
	text := i18n.For(i18n.English).Worktrees
	for _, tc := range []struct {
		code     core.ErrorCode
		removing bool
		want     string
	}{
		{core.CodeGitWorktreePrimary, true, text.RemovePrimary},
		{core.CodeGitWorktreePrimary, false, text.LockPrimary},
		{core.CodeGitWorktreeCurrent, true, text.RemoveCurrent},
		{core.CodeGitWorktreeLocked, true, text.RemoveLocked},
		{core.GitWorktreeBlockedMissing, true, text.RemovePrunable},
		{core.GitWorktreeBlockedMissing, false, text.LockPrunable},
		{core.CodeProcessFailed, true, text.Failed("fatal: refused")},
	} {
		err := &core.Error{Code: tc.code, Message: "fatal: refused"}
		if got := worktreeFailureText(&text, tc.removing, err); got != tc.want {
			t.Errorf("worktreeFailureText(%s, %v) = %q, want %q", tc.code, tc.removing, got, tc.want)
		}
	}
	if got := worktreeFailureText(&text, true, errors.New("plain")); got != text.Failed("plain") {
		t.Errorf("a plain error reads %q", got)
	}
}

// A row shows the state Core derived from the registration until the changes are counted,
// then the one Core derived with them; the blocked writes are named by the reasons Core gave.
func TestWorktreeRowFollowsCoreStatesAndReasons(t *testing.T) {
	text := i18n.For(i18n.English).Worktrees
	w := core.GitWorktree{
		Path: "/work/app-feature", Status: core.GitWorktreeAvailable,
		Actions: core.GitWorktreeActions{
			Remove: core.GitWorktreeAction{Reason: core.GitWorktreeBlockedMissing},
			Lock:   core.GitWorktreeAction{Allowed: true},
		},
	}
	var ws worktreeState
	if got := ws.statusOf(w); got != core.GitWorktreeAvailable {
		t.Fatalf("uncounted state = %q, want the registration's", got)
	}
	ws.statuses = map[string]string{w.Path: core.GitWorktreeModified}
	if got := ws.statusOf(w); got != core.GitWorktreeModified {
		t.Fatalf("counted state = %q, want modified", got)
	}
	if got := worktreeRemoveBlocked(&text, w); got != text.RemovePrunable {
		t.Errorf("removal blocked by %q, want %q", got, text.RemovePrunable)
	}
	if got := worktreeLockBlocked(&text, w); got != "" {
		t.Errorf("lock blocked by %q, want none", got)
	}
}

// awaitWorktreeChanges waits until the changes of the worktree at path were read with no write
// in flight and done accepts them, and returns them.
func (h *harness) awaitWorktreeChanges(what, path string, done func([]core.GitChange) bool) []core.GitChange {
	h.t.Helper()
	var changes []core.GitChange
	h.await(what, func() bool {
		entry := h.app.project.worktrees.changes[path]
		if entry == nil || entry.loading || entry.busy || entry.err != nil {
			return false
		}
		changes = entry.changes
		return done(changes)
	})
	return changes
}

// stagedAs reports that the changes are the one at name, staged or not as staged says.
func stagedAs(name string, staged bool) func([]core.GitChange) bool {
	return func(changes []core.GitChange) bool {
		return len(changes) == 1 && changes[0].Path == name && changes[0].Staged == staged
	}
}

// changeAt is the change at name among changes.
func changeAt(t *testing.T, changes []core.GitChange, name string) core.GitChange {
	t.Helper()
	for _, change := range changes {
		if change.Path == name {
			return change
		}
	}
	t.Fatalf("no change at %s in %+v", name, changes)
	return core.GitChange{}
}

// The Changes tab stages and unstages in the checkout it shows, not in the open project's.
func TestWorktreeChangesStageAndUnstageInTheirCheckout(t *testing.T) {
	dir, linked := newWorktreeRepository(t)
	if err := os.WriteFile(filepath.Join(linked, "draft.txt"), []byte("draft\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, gitKernel{core.NewClient()})
	h.openWorktrees(t, dir)
	commit := h.app.text.Commit
	h.selectWorktreeAt(t, linked)
	h.clickNamed(h.app.text.Worktrees.Changes)
	h.awaitWorktreeChanges("the linked checkout's change", linked, stagedAs("draft.txt", false))

	h.clickNamed(commit.StageFile("draft.txt"))
	h.awaitWorktreeChanges("the staged file", linked, stagedAs("draft.txt", true))
	if got := gitRun(t, linked, "diff", "--cached", "--name-only"); got != "draft.txt" {
		t.Fatalf("the linked checkout's index has %q, want draft.txt", got)
	}
	if got := gitRun(t, dir, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("the primary checkout's index has %q, want nothing", got)
	}
	h.clickNamed(commit.UnstageFile("draft.txt"))
	h.awaitWorktreeChanges("the unstaged file", linked, stagedAs("draft.txt", false))

	// The list's checkbox stages everything; the toolbar unstages it again.
	h.clickNamed(h.app.text.Worktrees.LocalChanges)
	h.awaitWorktreeChanges("everything staged", linked, stagedAs("draft.txt", true))
	h.clickNamed(commit.UnstageAll)
	h.awaitWorktreeChanges("everything unstaged", linked, stagedAs("draft.txt", false))
	if got := gitRun(t, linked, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("the linked checkout's index has %q after unstaging all, want nothing", got)
	}
}

// A worktree's context menu selects it and acts on it: it copies its path and locks it, as the
// details header's buttons do.
func TestWorktreeRowMenuSelectsAndActsOnTheWorktree(t *testing.T) {
	dir, linked := newWorktreeRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	w := h.openWorktrees(t, dir)
	text := &h.app.text.Worktrees

	h.await("the linked worktree's row", func() bool { return h.shows(filepath.Base(linked)) })
	h.rightClickAt(h.labelBounds(filepath.Base(linked)))
	if w.selected != linked {
		t.Fatalf("selected %q, want the right-clicked %q", w.selected, linked)
	}
	h.click(center(h.popupHit(text.CopyPath)))
	if got := h.driver.Clipboard(); got != linked {
		t.Fatalf("the clipboard holds %q, want %q", got, linked)
	}
	h.rightClickAt(h.labelBounds(filepath.Base(linked)))
	h.click(center(h.popupHit(text.Lock)))
	h.awaitWorktreeWrite("the lock", w, func() bool {
		worktree, ok := w.find(linked)
		return ok && worktree.IsLocked
	})
}

// The diff and the rollback of a change of another worktree read and write that checkout.
func TestWorktreeChangesShowTheDiffAndRollBackInTheirCheckout(t *testing.T) {
	dir, linked := newWorktreeRepository(t)
	for name, value := range map[string]string{"changed.txt": "linked\n", "draft.txt": "draft\n"} {
		if err := os.WriteFile(filepath.Join(linked, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, gitKernel{core.NewClient()})
	h.openWorktrees(t, dir)
	p, lang := h.app.project, h.app.language()
	h.selectWorktreeAt(t, linked)
	h.clickNamed(h.app.text.Worktrees.Changes)
	changes := h.awaitWorktreeChanges("the linked checkout's changes", linked, func(c []core.GitChange) bool { return len(c) == 2 })

	// draft.txt exists only in the linked checkout, so its diff can only be read there.
	d := h.app.openDiffIn(p, linked, changeAt(t, changes, "draft.txt"), surfaceButton)
	if d == nil {
		t.Fatal("no Diff tab opened for the linked checkout's change")
	}
	h.await("the diff", func() bool { return !d.loading })
	if d.err != "" || d.root != linked || d.file == nil {
		t.Fatalf("diff in %q: err %q, file %v; want draft.txt read from %q", d.root, d.err, d.file != nil, linked)
	}
	h.app.closeDiffTab(p, d.id)
	d = h.app.openDiffIn(p, linked, changeAt(t, changes, "changed.txt"), surfaceButton)
	h.await("the linked modification Diff", func() bool { return !d.loading })
	if d.err != "" || d.differences() != 1 {
		t.Fatalf("linked Diff started with %d differences and error %q", d.differences(), d.err)
	}
	gen := d.gen

	p.lists.selected = "changed.txt"
	h.rightClickNamed("changed.txt")
	h.clickNamed(i18n.Shared(lang, "git.rollback"))
	h.settle()
	if !p.review.rollback.open || p.review.rollback.root != linked {
		t.Fatalf("rollback %+v, want the confirmation for %q", p.review.rollback, linked)
	}
	h.clickNamed(i18n.Shared(lang, "git.rollback.confirm"))
	h.awaitWorktreeChanges("the rollback", linked, func(c []core.GitChange) bool {
		return len(c) == 1 && c[0].Path == "draft.txt"
	})
	if p.lists.selected != "changed.txt" {
		t.Fatalf("the linked worktree rollback changed the Commit selection to %q", p.lists.selected)
	}
	h.await("the original linked Diff to reload", func() bool { return d.gen > gen && !d.loading })
	if p.selectedDiff(p.docs.group) != d || d.err != "" || d.differences() != 0 {
		t.Fatalf("linked rollback Diff: %d differences, %q, want the original clean tab", d.differences(), d.err)
	}

	for root, want := range map[string]string{linked: "first\n", dir: "second\n"} {
		if got, err := os.ReadFile(filepath.Join(root, "changed.txt")); err != nil || string(got) != want {
			t.Fatalf("changed.txt in %s = %q, %v; want %q", root, got, err, want)
		}
	}
}

// rightClickNamed opens the context menu of the element named name.
func (h *harness) rightClickNamed(name string) {
	h.t.Helper()
	point := center(h.pageHit(name).Bounds)
	if err := h.driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		h.t.Fatal(err)
	}
	h.settle()
}

// The History tab of a linked checkout lays its commits out on the lanes of the Git graph,
// with the merge on its own row and the merged branch on a lane beside the first parent's.
func TestWorktreeHistoryDrawsTheGraphOfItsCheckout(t *testing.T) {
	dir, linked := newWorktreeRepository(t)
	gitRun(t, linked, "switch", "-c", "side")
	if err := os.WriteFile(filepath.Join(linked, "side.txt"), []byte("side\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, linked, "add", "side.txt")
	gitRun(t, linked, "commit", "-m", "side work")
	gitRun(t, linked, "switch", "feature")
	gitRun(t, linked, "commit", "--allow-empty", "-m", "feature work")
	gitRun(t, linked, "merge", "--no-ff", "-m", "merge side", "side")
	h := newHarness(t, gitKernel{core.NewClient()})
	h.openWorktrees(t, dir)
	h.selectWorktreeAt(t, linked)
	h.clickNamed(h.app.text.Worktrees.History)
	history := &h.app.project.worktrees.history
	h.await("the linked checkout's history and graph", func() bool {
		return history.loaded && !history.loading && len(history.graph.Rows) == len(history.commits)
	})
	rows := history.graph.Rows
	if len(rows) != 4 || history.commits[0].Subject != "merge side" {
		t.Fatalf("the history has %d graph rows for %d commits starting with %q, want 4 starting with the merge",
			len(rows), len(history.commits), history.commits[0].Subject)
	}
	lanes := map[int]bool{}
	for i, row := range rows {
		if row.CommitHash != history.commits[i].Hash {
			t.Fatalf("graph row %d is commit %s, want %s", i, row.CommitHash, history.commits[i].Hash)
		}
		lanes[row.Lane] = true
	}
	if len(lanes) < 2 {
		t.Fatalf("the graph keeps every commit on lanes %v, want the merged branch on its own lane", lanes)
	}
	if !h.app.worktreeView.graphed || !h.shows("merge side") {
		t.Fatalf("the History tab does not draw the graph rows (graphed %v)", h.app.worktreeView.graphed)
	}
}

// A linked checkout commits what is staged in it from its Changes tab, with a message of its
// own; the project's checkout and its Commit draft are left as they were.
func TestWorktreeChangesCommitInTheirCheckout(t *testing.T) {
	dir, linked := newWorktreeRepository(t)
	if err := os.WriteFile(filepath.Join(linked, "draft.txt"), []byte("draft\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, gitKernel{core.NewClient()})
	h.openWorktrees(t, dir)
	p, commit := h.app.project, h.app.text.Commit
	p.commit.editor.Insert("The project's draft")
	h.selectWorktreeAt(t, linked)
	h.clickNamed(h.app.text.Worktrees.Changes)
	h.awaitWorktreeChanges("the linked checkout's change", linked, stagedAs("draft.txt", false))
	h.clickNamed(commit.StageFile("draft.txt"))
	h.awaitWorktreeChanges("the staged file", linked, stagedAs("draft.txt", true))

	target := p.worktreeCommit(linked)
	if target.state == &p.commit || p.canCommitWorktree(linked, target.state) {
		t.Fatal("the linked checkout shares the project's draft or commits without a message")
	}
	target.state.editor.Insert("Linked work")
	h.settle()
	if !p.canCommitWorktree(linked, target.state) {
		t.Fatalf("the commit is off with draft.txt staged and the message %q", target.state.message())
	}
	h.sendNamed(commit.Commit)
	h.awaitWithin(gitTimeout, "the linked checkout's commit", func() bool { return !target.state.busy })
	if got := gitRun(t, linked, "log", "-1", "--format=%s"); got != "Linked work" {
		t.Fatalf("last commit of the linked checkout = %q, want Linked work", got)
	}
	h.awaitWorktreeChanges("the clean checkout", linked, func(c []core.GitChange) bool { return len(c) == 0 })
	if got := gitRun(t, dir, "log", "-1", "--format=%s"); got != "initial" {
		t.Fatalf("the project's checkout moved to %q", got)
	}
	if got := gitRun(t, linked, "show", "--name-only", "--format=", "HEAD"); got != "draft.txt" {
		t.Fatalf("the commit took %q, want draft.txt", got)
	}
	if target.state.message() != "" || p.commit.message() != "The project's draft" {
		t.Fatalf("messages after the commit: linked %q, project %q", target.state.message(), p.commit.message())
	}
}

// The project's own checkout commits from the Worktrees tab as the Commit tool window does,
// with its draft; a push from a linked checkout shows its review over the workbench.
func TestWorktreeChangesShareTheProjectsCommit(t *testing.T) {
	dir, linked := newWorktreeRepository(t)
	if err := os.WriteFile(filepath.Join(linked, "draft.txt"), []byte("draft\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, gitKernel{core.NewClient()})
	w := h.openWorktrees(t, dir)
	p, commit := h.app.project, h.app.text.Commit
	var primary string
	for _, worktree := range w.list {
		if worktree.IsCurrent {
			primary = worktree.Path
		}
	}
	if primary == "" || p.worktreeCommit(primary).state != &p.commit {
		t.Fatalf("the project's checkout %q does not commit with the project's draft", primary)
	}
	if p.worktreeCommit(linked).state == &p.commit {
		t.Fatal("the linked checkout commits with the project's draft")
	}

	h.selectWorktreeAt(t, linked)
	h.clickNamed(h.app.text.Worktrees.Changes)
	h.awaitWorktreeChanges("the linked checkout's change", linked, stagedAs("draft.txt", false))
	h.clickNamed(commit.StageFile("draft.txt"))
	h.awaitWorktreeChanges("the staged file", linked, stagedAs("draft.txt", true))
	target := p.worktreeCommit(linked)
	target.state.editor.Insert("Publish linked work")
	h.settle()
	h.sendNamed(commit.CommitAndPush)
	push := &p.review.workspacePush
	h.awaitWithin(reviewTimeout, "the Push Commits dialog", func() bool { return !target.state.busy && push.open && push.reviewed })
	if got := gitRun(t, linked, "log", "-1", "--format=%s"); got != "Publish linked work" {
		t.Fatalf("last commit of the linked checkout = %q, want the one Commit and Push made", got)
	}
	if got := gitRun(t, primary, "log", "-1", "--format=%s"); got == "Publish linked work" {
		t.Fatal("the linked checkout's commit landed in the project's checkout")
	}
	if len(push.bindings) != 1 || push.rootOf(commitRepositoryID) != linked {
		t.Fatalf("the Push Commits dialog reviews %+v, want the linked checkout", push.bindings)
	}
	h.clickNamed(i18n.Shared(h.app.language(), "desktop.gitReview.cancel"))
	if push.open {
		t.Fatal("cancel left the Push Commits dialog open")
	}
}
