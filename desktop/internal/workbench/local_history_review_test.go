package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// failingComparer is the real kernel except that Core cannot compare two texts, as for texts over
// its limit.
type failingComparer struct{ *testKernel }

func (failingComparer) CompareTexts(context.Context, string, string) (core.GitDiffFile, error) {
	return core.GitDiffFile{}, errors.New("the texts are too large to compare")
}

func (failingComparer) CompareSelection(context.Context, string, string, int, int) (core.SelectionDiff, error) {
	return core.SelectionDiff{}, errors.New("the texts are too large to compare")
}

// openHistoryOf writes path, records the snapshots one and two of it, opens its local history
// and waits for the older snapshot, "one\n", to be read.
func openHistoryOf(t *testing.T, h *harness, path string, disk []byte) *localHistoryState {
	t.Helper()
	if err := os.WriteFile(path, disk, 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(filepath.Dir(path))
	p := h.app.project
	h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte("one\n"), after: []byte("two\n")}, historyByUser)
	h.settle()
	history := &p.history
	h.app.openLocalHistory(p, path)
	h.await("the snapshots", func() bool { return !history.loading && len(history.entries) == 2 })
	h.app.selectLocalHistory(p, 1)
	h.await("the older snapshot", func() bool {
		return history.ready && history.diff != nil && !history.diff.loading
	})
	if history.text != "one\n" {
		t.Fatalf("the text to restore is %q, want the older snapshot", history.text)
	}
	return history
}

// diffContents are the lines the window's Diff page shows, trimmed.
func diffContents(tab *diffTab) []string {
	if tab == nil || tab.file == nil {
		return nil
	}
	var out []string
	for _, line := range tab.file.Lines {
		out = append(out, strings.TrimSpace(line.Content))
	}
	return out
}

// TestLocalHistoryRestoresASnapshotCoreCannotCompare: when Core cannot compare the snapshot with
// the current text, the window says why and Restore still puts the snapshot back.
func TestLocalHistoryRestoresASnapshotCoreCannotCompare(t *testing.T) {
	h := newHarness(t, failingComparer{&testKernel{Client: core.NewClient()}})
	path := filepath.Join(t.TempDir(), "a.txt")
	history := openHistoryOf(t, h, path, []byte("two\n"))
	if !strings.Contains(history.failure, "too large to compare") {
		t.Fatalf("the window does not say why there is no comparison: %q", history.failure)
	}
	p := h.app.project
	h.app.restoreLocalHistory(p)
	h.await("the restored text", func() bool {
		d := p.docs.byPath(path)
		if d == nil {
			return false
		}
		data, _ := d.view.Text()
		return string(data) == "one\n"
	})
}

// TestLocalHistoryReadsAClosedFileAsTheEditorDoes compares snapshots of a closed file with its
// text on disk decoded as the editor opens it: UTF-16 compares as text. A current file that is not
// text still shows the snapshot, says why it is not compared and leaves Restore on.
func TestLocalHistoryReadsAClosedFileAsTheEditorDoes(t *testing.T) {
	t.Run("utf-16", func(t *testing.T) {
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		// "two\n" in UTF-16LE with its byte order mark.
		disk := []byte{0xff, 0xfe, 't', 0, 'w', 0, 'o', 0, '\n', 0}
		history := openHistoryOf(t, h, filepath.Join(t.TempDir(), "wide.txt"), disk)
		if history.failure != "" {
			t.Fatalf("comparing with a UTF-16 file failed: %s", history.failure)
		}
		got := diffContents(history.diff)
		if !slices.Contains(got, "one") || !slices.Contains(got, "two") || history.diff.file.IsBinary {
			t.Fatalf("lines %q, binary %v; want the snapshot against the decoded file", got, history.diff.file.IsBinary)
		}
	})
	t.Run("binary", func(t *testing.T) {
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		history := openHistoryOf(t, h, filepath.Join(t.TempDir(), "data.txt"), []byte{0, 1, 2, 0xff, 0})
		if history.failure == "" {
			t.Fatal("the window does not say the current file could not be read as text")
		}
		if got := diffContents(history.diff); !slices.Contains(got, "one") {
			t.Fatalf("the snapshot is not shown: %q", got)
		}
	})
}

// branchSnapshotTarget is the checkout target of every beforeVcsCheckout batch a snapshot was
// asked for.
type branchSnapshotTarget struct {
	mu      sync.Mutex
	targets []string
}

func (r *branchSnapshotTarget) snapshot() historySnapshot {
	return func(_ context.Context, reason string, _ []string, vcs *core.HistorySnapshotVcs) {
		if vcs == nil {
			return
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		r.targets = append(r.targets, reason+" "+vcs.Target)
	}
}

// historyReasons are the reasons of the snapshots Core keeps for the project-relative file rel.
func historyReasons(t *testing.T, h *harness, root, rel string) []string {
	t.Helper()
	storage, ok := h.app.localHistoryDirectory(root)
	if !ok {
		t.Fatal("no local history store")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entries, err := h.app.kernel.(localHistoryKernel).HistoryEntries(ctx, root, storage, rel)
	if err != nil {
		t.Fatal(err)
	}
	var reasons []string
	for _, entry := range entries {
		reasons = append(reasons, entry.Reason)
	}
	return reasons
}

// TestCreatingABranchKeepsTheFilesItsCheckoutChanges creates a branch from another one. Checked
// out, Git rewrites the files the start branch changes, so a beforeVcsCheckout batch keeps their
// text first; not checked out, nothing changes and no batch is taken.
func TestCreatingABranchKeepsTheFilesItsCheckoutChanges(t *testing.T) {
	for _, checkout := range []bool{true, false} {
		name := map[bool]string{true: "checkout", false: "no-checkout"}[checkout]
		t.Run(name, func(t *testing.T) {
			dir := newTestRepository(t)
			gitRun(t, dir, "checkout", "--", "changed.txt")
			gitRun(t, dir, "checkout", "-b", "other")
			if err := os.WriteFile(filepath.Join(dir, "changed.txt"), []byte("other\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gitRun(t, dir, "commit", "-am", "other")
			gitRun(t, dir, "checkout", "main")
			h := newHarness(t, &gitKernel{Client: core.NewClient()})
			p := h.openBranches(dir)
			h.clickNamed(h.app.text.Branch.NewBranch)
			b := &h.app.branch
			i := slices.IndexFunc(b.refs.References, func(r core.GitReference) bool { return r.FullName == "refs/heads/other" })
			if i < 0 {
				t.Fatalf("no reference of other among %+v", b.refs.References)
			}
			b.target, b.checkout = b.refs.References[i], checkout
			h.typeInto(h.app.text.Branch.BranchName, func() { b.name.SetText("") }, "topic")
			h.clickNamed(h.app.text.Branch.Create)
			h.settleChain()
			if !slices.Contains(branchesOf(t, dir), "topic") {
				t.Fatalf("topic was not created: %v", branchesOf(t, dir))
			}
			if !checkout {
				if got := currentBranch(t, dir); got != "main" {
					t.Fatalf("current branch = %q, want main", got)
				}
				if reasons := historyReasons(t, h, p.root, "changed.txt"); slices.Contains(reasons, "beforeVcsCheckout") {
					t.Fatalf("a branch that is not checked out took a checkout snapshot: %v", reasons)
				}
				return
			}
			if got := currentBranch(t, dir); got != "topic" {
				t.Fatalf("current branch = %q, want topic", got)
			}
			if got := awaitHistory(t, h, p.root, "changed.txt", "beforeVcsCheckout")["beforeVcsCheckout"]; got != "first\n" {
				t.Fatalf("the snapshot holds %q, want the text before the checkout", got)
			}
		})
	}
}

// TestCommonBranchCreationSnapshotsBeforeItsCheckout creates a branch in every repository of a
// folder: each repository asks for a beforeVcsCheckout batch of its start reference before Git
// checks the new branch out, and none when it is not checked out.
func TestCommonBranchCreationSnapshotsBeforeItsCheckout(t *testing.T) {
	for _, checkout := range []bool{true, false} {
		parent := newWorkspaceFolder(t, "alpha", "beta")
		kernel := &gitKernel{Client: core.NewClient()}
		w := commonWrite{operation: core.WorkspaceBranchCreate, name: "topic", checkout: checkout}
		for _, id := range []string{"alpha", "beta"} {
			w.repos = append(w.repos, workspaceRepository{id: id, name: id, root: filepath.Join(parent, id)})
			w.plan.Steps = append(w.plan.Steps, core.WorkspaceBranchStep{Repository: id,
				Reference: core.GitReference{FullName: "refs/heads/main", ShortName: "main", Kind: "local"}})
		}
		var recorder branchSnapshotTarget
		w = runCommonSteps(context.Background(), kernel, recorder.snapshot(), w, core.CheckoutPlain)
		if w.err != nil {
			t.Fatalf("checkout %v: %v", checkout, w.err)
		}
		want := []string(nil)
		if checkout {
			want = []string{"beforeVcsCheckout refs/heads/main", "beforeVcsCheckout refs/heads/main"}
		}
		if !slices.Equal(recorder.targets, want) {
			t.Fatalf("checkout %v: batches %q, want %q", checkout, recorder.targets, want)
		}
	}
}

// TestCreateBranchSnapshot: no batch without a checkout or a start reference, else a plain
// checkout of the start.
func TestCreateBranchSnapshot(t *testing.T) {
	start := core.GitReference{FullName: "refs/heads/other"}
	if createBranchSnapshot("/repo", start, false) != nil || createBranchSnapshot("/repo", core.GitReference{}, true) != nil {
		t.Fatal("a batch without a checkout or a start reference")
	}
	got := createBranchSnapshot("/repo", start, true)
	if got == nil || got.RepositoryRoot != "/repo" || got.Target != "refs/heads/other" || got.WorkingChanges || got.MergeBase {
		t.Fatalf("batch %+v, want a plain checkout of other", got)
	}
}
