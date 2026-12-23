package workbench

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// changeOf is the status entry of path in the project's Git status.
func changeOf(t testing.TB, p *project, path string) core.GitChange {
	t.Helper()
	for _, change := range p.git.status.Changes {
		if change.Path == path {
			return change
		}
	}
	t.Fatalf("status has no change for %s: %+v", path, p.git.status.Changes)
	return core.GitChange{}
}

func TestBlockLine(t *testing.T) {
	for id, want := range map[string]int{"line-2": 2, "line-0": 0, "line-123": 123} {
		if got, ok := blockLine(id); !ok || got != want {
			t.Errorf("blockLine(%q) = %d, %v; want %d", id, got, ok, want)
		}
	}
	for _, id := range []string{"", "line-", "hunk-1", "line-x"} {
		if _, ok := blockLine(id); ok {
			t.Errorf("blockLine(%q) succeeded, want a refusal", id)
		}
	}
}

func TestRollbackDialogRestoresTheChange(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.app.openRollback(p, []core.GitChange{changeOf(t, p, "changed.txt")})
	h.app.post(func(*App) {})
	h.settle()
	if !h.shows(i18n.Shared(h.app.language(), "git.rollback.title")) {
		t.Fatal("the rollback confirmation is not shown")
	}
	h.app.runRollback(p)
	h.settle()
	h.settle()
	if got := gitRun(t, dir, "status", "--porcelain"); got != "" {
		t.Fatalf("status after the rollback = %q, want clean", got)
	}
	if p.review.rollback.open {
		t.Fatal("the rollback dialog stayed open")
	}
}

func TestRollbackToolbarTargetsTheSelectedChange(t *testing.T) {
	dir := newTwoChangeRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)

	h.clickNamed("changed.txt")
	h.clickNamed(i18n.Shared(h.app.language(), "git.rollback.title"))

	changes := p.review.rollback.changes
	if len(changes) != 1 || changes[0].Path != "changed.txt" {
		t.Fatalf("the rollback targets %+v, want changed.txt alone", changes)
	}

	h.app.runRollback(p)
	h.settle()
	h.settle()
	if got := gitRun(t, dir, "status", "--porcelain"); strings.Contains(got, "changed.txt") || !strings.Contains(got, "other.txt") || strings.Count(got, "\n") != 0 {
		t.Fatalf("status after the rollback = %q, want other.txt alone", got)
	}
	if p.lists.selected != "" || len(p.lists.marked) != 0 || len(p.lists.batchTargets) != 0 {
		t.Fatalf("the rolled back selection remains selected=%q marked=%v targets=%v", p.lists.selected, p.lists.marked, p.lists.batchTargets)
	}
}

func TestBlameDialogListsEveryLine(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.app.openBlame(p, "changed.txt")
	h.settle()
	b := &p.review.blame
	if b.err != "" || len(b.lines) != 1 || len(b.text) != 1 || b.text[0] != "second" {
		t.Fatalf("blame = %+v, want one uncommitted line of the saved text", b)
	}
	if !b.lines[0].Uncommitted() {
		t.Fatalf("blame line = %+v, want it uncommitted", b.lines[0])
	}
}

func TestPushDialogReviewsAndPushes(t *testing.T) {
	dir := newTestRepository(t)
	bare := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, dir, "clone", "--bare", dir, bare)
	gitRun(t, dir, "remote", "add", "origin", bare)
	gitRun(t, dir, "push", "-u", "origin", "main")
	gitRun(t, dir, "commit", "-am", "ahead")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)

	h.app.openPush(p, surfaceButton)
	h.settle()
	s := &p.review.push
	if s.err != "" || !s.hasPrev || len(s.preview.Commits) != 1 || !s.canPush() {
		t.Fatalf("push dialog = %+v, want a reviewed single commit", s)
	}
	if !h.shows("origin/main") {
		t.Fatal("the push dialog does not show its destination")
	}
	h.app.submitPush(p)
	for range 4 {
		h.settle()
	}
	if s.open || s.busy {
		t.Fatalf("push dialog after the push = open %v busy %v, want it closed", s.open, s.busy)
	}
	if got := gitRun(t, bare, "log", "-1", "--format=%s", "main"); got != "ahead" {
		t.Fatalf("remote tip = %q, want the pushed commit", got)
	}
}

func TestPushDialogWithoutRemoteReportsIt(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.app.openPush(p, surfaceButton)
	h.settle()
	s := &p.review.push
	if s.err == "" || s.canPush() {
		t.Fatalf("push dialog without a remote = %+v, want an error and no push", s)
	}
}

func TestPushDialogTagsDropdownUsesPushWording(t *testing.T) {
	cases := []struct {
		locale      string
		forbidFetch bool
	}{
		{locale: "zh-Hans", forbidFetch: true},
		{locale: "en-US", forbidFetch: false},
	}
	for _, tc := range cases {
		t.Run(tc.locale, func(t *testing.T) {
			dir := newTestRepository(t)
			bare := filepath.Join(t.TempDir(), "origin.git")
			gitRun(t, dir, "clone", "--bare", dir, bare)
			gitRun(t, dir, "remote", "add", "origin", bare)
			gitRun(t, dir, "push", "-u", "origin", "main")
			gitRun(t, dir, "commit", "-am", "ahead")

			h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{tc.locale})
			p := h.openCommit(dir)
			h.app.openPush(p, surfaceButton)
			h.awaitWithin(reviewTimeout, "the push review", func() bool { return p.review.push.hasPrev && !p.review.push.loading })
			h.settleChain()

			lang := h.app.language()
			wantNone := i18n.Shared(lang, "git.pushDialog.tagsNone")
			if wantNone == "" {
				t.Fatalf("missing git.pushDialog.tagsNone translation for %s", tc.locale)
			}
			if !h.shows(wantNone) {
				t.Fatalf("push dialog does not show push tag option %q", wantNone)
			}
			if tc.forbidFetch {
				fetchNone := i18n.Shared(lang, "desktop.sync.tagsNone")
				if fetchNone == wantNone {
					t.Fatalf("push tag option %q must differ from fetch wording %q", wantNone, fetchNone)
				}
				if h.shows(fetchNone) {
					t.Fatalf("push dialog incorrectly shows fetch wording %q", fetchNone)
				}
			}

			tagSelect, ok := topmostPageHit(h, i18n.Shared(lang, "git.pushDialog.pushTags"), gfx.RoleCombobox)
			if !ok {
				t.Fatalf("missing push tags combobox %q", i18n.Shared(lang, "git.pushDialog.pushTags"))
			}
			h.click(center(tagSelect.Bounds))
			for _, key := range []string{"git.pushDialog.tagsNone", "git.pushDialog.tagsReachable", "git.pushDialog.tagsAll"} {
				option := i18n.Shared(lang, key)
				if !h.shows(option) {
					t.Fatalf("push tags menu missing option %s (%q)", key, option)
				}
			}
		})
	}
}

func TestRepositoriesDialogListsTheRepository(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)

	h.app.openTools(p)
	h.settle()
	tools := &p.review.tools
	if tools.err != "" || len(tools.repositories) == 0 {
		t.Fatalf("repositories dialog = %+v, want the project's repository", tools)
	}
	h.app.closeTools(p)
	h.settle()
	if tools.open {
		t.Fatal("the dialog stayed open")
	}
}

func TestUntrackedDirectoryListingStagesAFile(t *testing.T) {
	dir := newTestRepository(t)
	bulk := filepath.Join(dir, "bulk")
	if err := os.MkdirAll(filepath.Join(bulk, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 101 {
		name := filepath.Join(bulk, "f"+string(rune('a'+i%26))+strings.Repeat("x", i/26)+".txt")
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	summary := changeOf(t, p, "bulk/")
	if summary.UntrackedFileCount < 100 {
		t.Fatalf("summary = %+v, want a summarized directory", summary)
	}
	h.app.openChange(p, summary, surfaceButton)
	h.settle()
	u := &p.review.untracked
	if u.err != "" || len(u.changes) == 0 {
		t.Fatalf("untracked listing = %+v, want its files", u)
	}
	first := u.changes[0]
	h.app.stageUntracked(p, first)
	h.settle()
	h.settle()
	if got := gitRun(t, dir, "diff", "--cached", "--name-only"); !strings.Contains(got, strings.TrimSuffix(first.Path, "/")) {
		t.Fatalf("staged after the listing's stage = %q, want %q", got, first.Path)
	}
}

func TestBlameDialogReadsSymlinkTargetInsteadOfTargetFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires permission to create symlinks")
	}
	requireTestGit(t)
	dir := t.TempDir()
	gitRun(t, dir, "init")
	gitRun(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	if err := os.WriteFile(filepath.Join(dir, "A.txt"), []byte("first\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "keep.txt"), []byte("keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "A.txt", "sub/keep.txt")
	gitRun(t, dir, "commit", "-m", "commit targets")

	for link, target := range map[string]string{
		"shortcut.txt": "A.txt",
		"broken.txt":   "missing.txt",
		"dirlink":      "sub",
	} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "add", "shortcut.txt", "broken.txt", "dirlink")
	gitRun(t, dir, "commit", "-m", "track symlinks")
	linkCommit := gitRun(t, dir, "rev-parse", "HEAD")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openTree(t, dir)
	h.settleUntil("the repository status and tracked symlink", func() bool {
		return p.git.isRepository() && p.tree.find("shortcut.txt") != nil
	})

	// Open annotations for the tracked symlink through the Project Tree Git submenu.
	h.rightClickAt(h.treeRowHit("shortcut.txt").Bounds)
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	h.popupClick(h.shared("git.blame.annotate"))
	h.settleUntil("blame dialog loaded", func() bool {
		return p.review.blame.open && !p.review.blame.loading
	})
	b := &p.review.blame
	if b.err != "" || len(b.lines) != 1 || b.lines[0].Hash != linkCommit || !slices.Equal(b.text, []string{"A.txt"}) {
		t.Fatalf("clean tracked symlink blame = {err:%q lines:%+v text:%q}, want link commit %s with text [\"A.txt\"]", b.err, b.lines, b.text, linkCommit)
	}
	if !h.shows("A.txt") || h.shows("first") {
		t.Fatalf("blame dialog shows target file text instead of symlink target")
	}

	// Uncommitted edits to the target file must not replace the tracked symlink's blamed text.
	if err := os.WriteFile(filepath.Join(dir, "A.txt"), []byte("second\nthird\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.openBlame(p, "shortcut.txt")
	h.settleUntil("symlink blame after target edit", func() bool { return !p.review.blame.loading })
	if b.err != "" || len(b.lines) != 1 || b.lines[0].Hash != linkCommit || !slices.Equal(b.text, []string{"A.txt"}) {
		t.Fatalf("symlink blame after target edit = {err:%q lines:%+v text:%q}, want [\"A.txt\"]", b.err, b.lines, b.text)
	}

	// Regular file control still shows its own uncommitted lines.
	h.app.openBlame(p, "A.txt")
	h.settleUntil("regular file blame", func() bool { return !p.review.blame.loading })
	if b.err != "" || len(b.lines) != 2 || !slices.Equal(b.text, []string{"second", "third"}) {
		t.Fatalf("regular file blame = {err:%q lines:%+v text:%q}, want [\"second\", \"third\"]", b.err, b.lines, b.text)
	}

	// Dangling and directory symlinks still blame their own link target string without failing.
	for link, wantTarget := range map[string]string{
		"broken.txt": "missing.txt",
		"dirlink":    "sub",
	} {
		h.app.openBlame(p, link)
		h.settleUntil("special symlink blame "+link, func() bool { return !p.review.blame.loading })
		if b.err != "" || len(b.lines) != 1 || b.lines[0].Hash != linkCommit || !slices.Equal(b.text, []string{wantTarget}) {
			t.Fatalf("%s blame = {err:%q lines:%+v text:%q}, want [%q]", link, b.err, b.lines, b.text, wantTarget)
		}
	}

	// Retargeting a tracked symlink in the working tree shows the new link target as uncommitted.
	if err := os.Remove(filepath.Join(dir, "shortcut.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("B.txt", filepath.Join(dir, "shortcut.txt")); err != nil {
		t.Fatal(err)
	}
	h.app.openBlame(p, "shortcut.txt")
	h.settleUntil("retargeted symlink blame", func() bool { return !p.review.blame.loading })
	if b.err != "" || len(b.lines) != 1 || !b.lines[0].Uncommitted() || !slices.Equal(b.text, []string{"B.txt"}) {
		t.Fatalf("retargeted symlink blame = {err:%q lines:%+v text:%q}, want uncommitted [\"B.txt\"]", b.err, b.lines, b.text)
	}
}
