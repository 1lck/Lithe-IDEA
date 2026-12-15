package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func newCommitCompareRepository(t *testing.T) string {
	t.Helper()
	dir := newTestRepository(t)
	write := func(name, value string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("second.txt", "second file\n")
	gitRun(t, dir, "add", "second.txt")
	gitRun(t, dir, "commit", "-m", "second")
	write("notes.txt", "note\n")
	return dir
}

func requireCompareWithLocalLabel(t *testing.T, h *harness) string {
	t.Helper()
	label := h.shared("desktop.contextMenu.compareWithLocal")
	if label == "" {
		t.Fatal("missing shared i18n key desktop.contextMenu.compareWithLocal")
	}
	return label
}

func TestLogCommitMenuCompareWithLocalOpensReadOnlyDiffAgainstWorkingTree(t *testing.T) {
	dir := newCommitCompareRepository(t)
	logger := &treeRecordingLog{}
	h := newHarness(t, gitKernel{core.NewClient()})
	h.app.logSink = logger
	p := h.openLog(t, dir)
	if len(p.log.graph.Rows) != 2 {
		t.Fatalf("the log has %d rows, want 2", len(p.log.graph.Rows))
	}
	initial := p.log.graph.Rows[1].CommitHash

	h.logRowMenu("initial")
	label := requireCompareWithLocalLabel(t, h)
	item, ok := h.popupHitEntry(label)
	if !ok || item.Disabled {
		t.Fatalf("commit menu %q = (%+v, ok=%v), want enabled item", label, item, ok)
	}
	h.click(center(item.Bounds))
	h.await("the commit comparison", func() bool { return !p.log.comparing })
	h.settleChain()

	var d *diffTab
	for _, tab := range p.diffs.list {
		if tab.compare != nil {
			d = tab
			break
		}
	}
	if d == nil {
		t.Fatal("comparing commit with local opened no Diff tab")
	}
	if !d.readOnly() || !d.readsCheckout(p, p.git.repositoryRoot(p.root)) || d.err != "" {
		t.Fatalf("comparison Diff tab = %+v, want read-only checkout-backed tab with no error", d)
	}
	if d.compare.base != (core.GitReference{FullName: initial, ShortName: shortHash(initial)}) || d.compare.target != nil {
		t.Fatalf("comparison endpoints = %+v, want base %s and nil target", d.compare, initial)
	}
	paths := make([]string, len(d.files))
	for i, f := range d.files {
		paths[i] = f.Path
	}
	slices.Sort(paths)
	if !slices.Equal(paths, []string{"changed.txt", "notes.txt", "second.txt"}) {
		t.Fatalf("comparison files = %v, want changed.txt, notes.txt, and second.txt", paths)
	}
	if left, right := h.app.diffSideLabels(d); left != shortHash(initial) || right != h.shared("git.saved.worktree") {
		t.Fatalf("comparison Diff tab sides = (%q, %q), want (%q, %q)", left, right, shortHash(initial), h.shared("git.saved.worktree"))
	}
	if d.file == nil || d.err != "" {
		t.Fatalf("first comparison file %q read = (%+v, %q), want loaded diff", d.change.Path, d.file, d.err)
	}

	logger.mu.Lock()
	foundAction := slices.ContainsFunc(logger.events, func(ev core.LogEvent) bool {
		return ev.Event == "app.action.performed" &&
			ev.Fields["action"] == "git.compare" &&
			ev.Fields["surface"] == string(surfaceContextMenu)
	})
	logger.mu.Unlock()
	if !foundAction {
		t.Fatal("expected app.action.performed event for git.compare with context_menu surface")
	}

	// Triggering Compare with Local again for the same commit reuses the open Diff tab.
	h.logRowMenu("initial")
	h.click(center(h.popupHit(label)))
	h.await("reused commit comparison", func() bool { return !p.log.comparing })
	h.settleChain()
	if len(p.diffs.list) != 1 {
		t.Fatalf("opened %d Diff tabs, want 1 reused tab", len(p.diffs.list))
	}

	for d.change.Path != "notes.txt" {
		h.app.stepFile(p, d, 1)
	}
	h.await("the untracked comparison file diff", func() bool { return !d.loading })
	if !d.untracked() || d.file == nil || d.err != "" {
		t.Fatalf("untracked comparison file read = (%+v, %q), want loaded notes.txt diff", d.file, d.err)
	}
}

func TestLogCommitMenuCompareWithLocalNoDifferencesNotifiesWithoutOpeningTab(t *testing.T) {
	requireTestGit(t)
	dir := t.TempDir()
	gitRun(t, dir, "init")
	gitRun(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("clean\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "file.txt")
	gitRun(t, dir, "commit", "-m", "clean commit")

	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openLog(t, dir)
	h.logRowMenu("clean commit")
	label := requireCompareWithLocalLabel(t, h)
	h.click(center(h.popupHit(label)))
	h.await("clean commit comparison", func() bool { return !p.log.comparing })
	h.settleChain()

	if len(p.diffs.list) != 0 {
		t.Fatalf("clean HEAD comparison opened %d tabs, want 0", len(p.diffs.list))
	}
	if got, want := lastNotice(h), h.shared("git.diff.noDifferences"); got != want {
		t.Fatalf("last notification = %q, want %q", got, want)
	}
}

func TestLogCommitMenuCompareWithLocalDisabledForMultiSelectAndWhileComparing(t *testing.T) {
	h, p, _ := logWithTwoCommits(t)
	v := &h.app.logView
	v.chosen.Add(h.app.logCommitKey(0))
	v.chosen.Add(h.app.logCommitKey(1))
	h.settle()

	h.logRowMenu("initial")
	label := requireCompareWithLocalLabel(t, h)
	item, ok := h.popupHitEntry(label)
	if !ok || !item.Disabled {
		t.Fatalf("multi-select commit menu %q = (%+v, ok=%v), want disabled item", label, item, ok)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	v.chosen.Clear()
	p.log.comparing = true
	h.logRowMenu("initial")
	item, ok = h.popupHitEntry(label)
	if !ok || !item.Disabled {
		t.Fatalf("busy comparing commit menu %q = (%+v, ok=%v), want disabled item", label, item, ok)
	}
}

func TestLogCommitMenuCompareWithLocalUsesNestedRepositoryRoot(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	betaDir := filepath.Join(parent, "beta")
	if err := os.WriteFile(filepath.Join(betaDir, "beta-second.txt"), []byte("two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, betaDir, "add", "beta-second.txt")
	gitRun(t, betaDir, "commit", "-m", "second beta")
	if err := os.WriteFile(filepath.Join(betaDir, "beta-untracked.txt"), []byte("extra\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantBetaRoot, err := filepath.EvalSymlinks(betaDir)
	if err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	alphaID, betaID := repositoryID(t, p, "alpha"), repositoryID(t, p, "beta")
	h.app.layout.gitTab = gitTabLog
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.click(center(h.button(itemGit)))
	}
	h.settleUntil("alpha history and beta references", func() bool {
		_, read := p.nested.references[betaID]
		return p.logRepoID() == alphaID && !p.log.loading && len(p.log.graph.Rows) == 1 && read
	})

	lang, g := h.app.language(), h.app.text.Git.Repositories
	h.click(center(h.hitLabeled(g.Choose)))
	h.click(center(h.hitLabeled(i18n.SharedFormat(lang, "desktop.nested.rootToggle", map[string]string{"name": "beta"}))))
	h.settleUntil("both repositories in merged log", func() bool {
		return p.walksSeveral() && !p.log.loading && len(p.log.graph.Rows) == 3
	})
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	var initialBetaHash string
	for _, row := range p.log.graph.Rows {
		if c, ok := p.log.commit(row.CommitHash); ok && c.Subject == "initial beta" {
			_, initialBetaHash = p.logCommitAt(row.CommitHash)
			break
		}
	}
	if initialBetaHash == "" {
		t.Fatal("could not find initial beta commit hash in merged log")
	}

	h.logRowMenu("initial beta")
	label := requireCompareWithLocalLabel(t, h)
	h.click(center(h.popupHit(label)))
	h.await("nested repository comparison", func() bool { return !p.log.comparing })
	h.settleChain()

	d := comparisonTabAt(p, wantBetaRoot, initialBetaHash, "", "beta-second.txt")
	if d == nil {
		// Depending on file sorting, another changed file may open first while beta-second.txt is in d.files.
		for _, tab := range p.diffs.list {
			if tab.compare != nil {
				d = tab
				break
			}
		}
	}
	if d == nil || d.root != wantBetaRoot || d.compare == nil || d.compare.base.FullName != initialBetaHash {
		t.Fatalf("nested comparison tab = %+v, want root %q and base %q", d, wantBetaRoot, initialBetaHash)
	}
	paths := make([]string, len(d.files))
	for i, f := range d.files {
		paths[i] = f.Path
	}
	slices.Sort(paths)
	if !slices.Equal(paths, []string{"beta-second.txt", "beta-untracked.txt", "beta.txt"}) {
		t.Fatalf("nested comparison files = %v, want beta-second.txt, beta-untracked.txt, beta.txt", paths)
	}
}

type failingCommitCompareKernel struct {
	gitKernel
	err error
}

func (k *failingCommitCompareKernel) GitComparison(context.Context, string, core.GitReference, *core.GitReference, ...string) ([]core.GitComparisonFile, error) {
	return nil, k.err
}

func TestLogCommitMenuCompareWithLocalReportsFailureAndResetsComparing(t *testing.T) {
	dir := newCommitCompareRepository(t)
	fk := &failingCommitCompareKernel{
		gitKernel: gitKernel{core.NewClient()},
		err:       errors.New("comparison failed in test"),
	}
	h := newHarness(t, fk)
	p := h.openLog(t, dir)
	initial := p.log.graph.Rows[1].CommitHash

	h.logRowMenu("initial")
	label := requireCompareWithLocalLabel(t, h)
	h.click(center(h.popupHit(label)))
	h.await("failed commit comparison", func() bool { return !p.log.comparing })
	h.settleChain()

	if len(p.diffs.list) != 0 {
		t.Fatalf("failed comparison opened %d tabs, want 0", len(p.diffs.list))
	}
	if got := lastNotice(h); !strings.Contains(got, shortHash(initial)) {
		t.Fatalf("error notice = %q, want it to include commit short hash %q", got, shortHash(initial))
	}

	h.logRowMenu("initial")
	item, ok := h.popupHitEntry(label)
	if !ok || item.Disabled {
		t.Fatalf("commit menu %q after failure = (%+v, ok=%v), want re-enabled item", label, item, ok)
	}
}
