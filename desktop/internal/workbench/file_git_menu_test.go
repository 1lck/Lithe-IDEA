package workbench

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// Both checkouts contain the same path. The file menu must use the right checkout even
// while the Git Log has selected another one.
func TestFileGitMenuUsesTheFilesRepository(t *testing.T) {
	for _, scene := range []struct {
		name, fileRepo, otherRepo, file string
		workspace, resolveRoot          bool
	}{
		{name: "repo-a", fileRepo: "repo-a", otherRepo: "repo-b", file: "tracked.txt", workspace: true, resolveRoot: true},
		{name: "repo-b", fileRepo: "repo-b", otherRepo: "repo-a", file: "tracked.txt", workspace: true},
		{name: "repo-b-dot-dot-file", fileRepo: "repo-b", otherRepo: "repo-a", file: "..notes.go", workspace: true},
		{name: "single-repo", fileRepo: "repo-b", otherRepo: "repo-a", file: "tracked.txt", resolveRoot: true},
	} {
		t.Run(scene.name, func(t *testing.T) {
			parent := newWorkspaceFolder(t, "repo-a", "repo-b")
			canonical, err := filepath.EvalSymlinks(parent)
			if err != nil {
				t.Fatal(err)
			}
			file := scene.file
			root, other := filepath.Join(canonical, scene.fileRepo), filepath.Join(canonical, scene.otherRepo)
			for _, name := range []string{scene.fileRepo, scene.otherRepo} {
				repo := filepath.Join(canonical, name)
				original := name + ".txt"
				gitRun(t, repo, "restore", original)
				gitRun(t, repo, "mv", original, file)
				gitRun(t, repo, "commit", "--amend", "--no-edit")
				gitRun(t, repo, "branch", "only-"+name)
				if err := os.WriteFile(filepath.Join(repo, file), []byte("modified in "+name+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			projectRoot := root
			if scene.workspace {
				projectRoot = parent
				if scene.resolveRoot {
					projectRoot = canonical
				}
				writeTreeFiles(t, parent, "outside.txt")
			}
			h := newHarness(t, &gitKernel{Client: core.NewClient()})
			logger := &treeRecordingLog{}
			h.app.logSink = logger
			h.app.delays = logDelays{}
			p := h.openTree(t, projectRoot)
			menuHas := func(label string) bool {
				return slices.ContainsFunc(h.driver.Snapshot().Hits, func(hit gfx.Hit) bool {
					return hit.Role == gfx.RoleMenuItem && !hit.IsLabel && hit.Label == label
				})
			}
			var repoID string
			if scene.workspace {
				h.settleUntil("the two Git repositories", func() bool {
					return p.nested.grouped && len(p.nested.repos) == 2
				})
				repoID = repositoryID(t, p, scene.fileRepo)
				otherID := repositoryID(t, p, scene.otherRepo)
				h.app.setLogRepo(p, otherID, "", "")
				h.settleUntil("the sibling history and the file's branch list", func() bool {
					cached, ok := p.nested.references[repoID]
					return p.logRepoID() == otherID && !p.log.loading && len(p.log.commits) == 1 &&
						ok && cached.err == nil && len(cached.sections[0].refs) > 0
				})
				h.rightClickAt(h.treeRowHit("outside.txt").Bounds)
				if menuHas(h.shared("desktop.files.gitSubmenu")) || !menuHas(h.shared("desktop.files.open")) {
					t.Fatal("expected a file context menu without Git outside both repositories")
				}
				if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
					t.Fatal(err)
				}
				h.settle()
				folder := p.tree.find(scene.fileRepo)
				if folder == nil {
					t.Fatalf("the project tree has no folder %q", scene.fileRepo)
				}
				h.app.toggleFolder(p, folder)
				h.settleUntil("the file in the project tree", func() bool {
					return p.tree.find(scene.fileRepo+"/"+file) != nil
				})
			} else {
				h.settleUntil("the single repository's status and references", func() bool {
					return p.git.isRepository() && len(p.git.status.Changes) == 1 &&
						!p.log.loading && len(p.log.refs.References) > 0
				})
				repoID = p.ownID()
			}

			openMenu := func() {
				t.Helper()
				h.rightClickAt(h.treeRowHit(file).Bounds)
				label := h.shared("desktop.files.gitSubmenu")
				if !menuHas(label) {
					t.Fatalf("the file menu for %s has no Git submenu (workspace %q, checkout %q)", scene.fileRepo, p.root, root)
				}
				h.popupClick(label)
			}
			openMenu()
			rollback := h.shared("git.rollback")
			if got := slices.Contains(h.topMenuItems(), rollback); got == scene.workspace {
				t.Errorf("file menu Rollback visible = %v, want %v", got, !scene.workspace)
			}
			if !scene.workspace {
				h.popupClick(rollback)
				confirm := p.review.rollback
				if !confirm.open || len(confirm.changes) != 1 || confirm.changes[0].Path != file ||
					confirm.root != p.git.repositoryRoot(p.root) {
					t.Fatalf("single-repository rollback confirmation = %+v, want just %s", confirm, file)
				}
				h.clickShared("desktop.gitReview.cancel")
				openMenu()
			}
			if !menuHas(h.shared("git.blame.annotate")) {
				t.Fatal("the tracked file has no Annotate action")
			}
			h.popupClick(h.shared("desktop.files.compareBranch"))
			if menuHas("only-" + scene.otherRepo) {
				t.Fatal("the file's compare menu contains a branch of the sibling repository")
			}
			h.popupClick("only-" + scene.fileRepo)
			h.settleUntil("the file's branch comparison", func() bool { return !p.log.comparing })
			i := slices.IndexFunc(p.diffs.list, func(tab *diffTab) bool { return tab.compare != nil })
			if i < 0 {
				t.Fatal("Compare with Branch did not open a Diff tab")
			}
			if diff := p.diffs.list[i]; diff.root != root || diff.change.Path != file {
				t.Fatalf("compared %q in %q, want %q in %q", diff.change.Path, diff.root, file, root)
			}

			openMenu()
			h.popupClick(h.shared("desktop.files.stageAndCommit"))
			h.settleUntil("staging the file", func() bool { return !p.commit.stagingActive() })
			if got := gitRun(t, root, "diff", "--cached", "--name-only"); got != file {
				t.Fatalf("staged in %s = %q, want %q", scene.fileRepo, got, file)
			}
			if got := gitRun(t, other, "diff", "--cached", "--name-only"); got != "" {
				t.Fatalf("staged in sibling %s = %q, want an empty index diff", scene.otherRepo, got)
			}
			if !h.app.chrome.isOpen(catalogIndex[itemCommit]) || (scene.workspace && p.nested.focus != repoID) {
				t.Fatal("Stage and Open Commit did not open the Commit tool window for the file's repository")
			}
			if !h.app.chrome.isOpen(catalogIndex[itemProject]) {
				h.click(center(h.button(itemProject)))
			}

			logger.mu.Lock()
			start := len(logger.events)
			logger.mu.Unlock()
			openMenu()
			h.popupClick(h.shared("desktop.files.showHistory"))
			h.settleUntil("the file's repository history", func() bool {
				return p.logRepoID() == repoID && !p.log.loading &&
					slices.ContainsFunc(p.log.commits, func(commit core.GitCommit) bool {
						return commit.Subject == "initial "+scene.fileRepo
					}) && h.shows("initial "+scene.fileRepo)
			})
			h.wantHistorySubjects(p, "initial "+scene.fileRepo)
			if got := h.app.logView.pathField.Text(); got != file {
				t.Fatalf("Git Log Paths prefilled %q, want %q", got, file)
			}
			logger.mu.Lock()
			var performed [][2]string
			for _, ev := range logger.events[start:] {
				if ev.Event == "app.action.performed" {
					action, _ := ev.Fields["action"].(string)
					surface, _ := ev.Fields["surface"].(string)
					performed = append(performed, [2]string{action, surface})
				}
			}
			logger.mu.Unlock()
			if want := [][2]string{{"git.showFileHistory", string(surfaceContextMenu)}}; !slices.Equal(performed, want) {
				t.Fatalf("Show History recorded actions %v, want %v", performed, want)
			}
		})
	}
}

// A nested checkout takes precedence over a containing checkout with a change at the
// same relative path. Read and write actions from the project tree keep that target.
func TestNestedFileGitMenuUsesTheFilesRepository(t *testing.T) {
	outer := newNestedRepositoryComparisonWorkspace(t)
	root := filepath.Join(outer, "B")
	const file = "..notes.go"
	gitRun(t, root, "mv", "z-target-B.txt", file)
	gitRun(t, root, "commit", "--amend", "--no-edit")
	if err := os.WriteFile(filepath.Join(outer, file), []byte("outer original\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, outer, "add", file)
	gitRun(t, outer, "commit", "-m", "track the same relative path")
	for repo, content := range map[string]string{outer: "outer change\n", root: "nested change\n"} {
		if err := os.WriteFile(filepath.Join(repo, file), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	h.app.delays = logDelays{}
	workspace := outer
	if runtime.GOOS != "windows" {
		workspace = filepath.Join(t.TempDir(), "workspace")
		if err := os.Symlink(outer, workspace); err != nil {
			t.Fatal(err)
		}
	}
	p := h.openTree(t, workspace)
	h.settleUntil("the outer and nested Git statuses", func() bool {
		return p.git.isRepository() && p.nested.grouped && len(p.nested.repos) == 1
	})
	folder := p.tree.find("B")
	if folder == nil {
		t.Fatal("the project tree has no B folder")
	}
	h.app.toggleFolder(p, folder)
	h.settleUntil("the nested file in the project tree", func() bool { return p.tree.find("B/"+file) != nil })
	openMenu := func() {
		t.Helper()
		for _, hit := range h.driver.Snapshot().Hits {
			if !hit.IsLabel && hit.Label == file && p.tree.rowRefs[hit.ID].path == "B/"+file {
				h.rightClickAt(hit.Bounds)
				h.popupClick(h.shared("desktop.files.gitSubmenu"))
				return
			}
		}
		t.Fatal("the nested file has no visible row")
	}

	openMenu()
	h.popupClick(h.shared("git.blame.annotate"))
	h.settleUntil("the nested file's blame", func() bool {
		return p.review.blame.open && !p.review.blame.loading
	})
	if blame := p.review.blame; blame.err != "" || !slices.Equal(blame.text, []string{"nested change"}) {
		t.Fatalf("blame text = %q, error = %q, want the nested file's text", blame.text, blame.err)
	}
	h.clickShared("desktop.gitReview.close")

	openMenu()
	h.popupClick(h.shared("desktop.files.showDiff"))
	if len(p.diffs.list) != 1 {
		t.Fatalf("Show Diff opened %d tabs, want one", len(p.diffs.list))
	}
	if diff := p.diffs.list[0]; diff.root != root || diff.change.Path != file || diff.err != "" || diff.file == nil {
		t.Fatalf("diff for %q in %q, error = %q, want the nested file's working tree diff", diff.change.Path, diff.root, diff.err)
	}

	openMenu()
	if actions := h.topMenuItems(); slices.Contains(actions, h.shared("git.rollback")) {
		t.Errorf("nested file Git actions = %v, want no new Rollback", actions)
	}
}

// A directory link in A leads to B. The tree and tab must use B even when
// the Git Log walks A and both repositories have an unstaged edit.
func TestFileGitMenuFollowsDirectoryLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires permission to create a directory symlink")
	}
	workspace := newWorkspaceFolder(t, "A", "B")
	root, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(root, "A"), filepath.Join(root, "B")
	gitRun(t, a, "branch", "only-A")
	gitRun(t, b, "branch", "only-B")
	link := filepath.Join(a, "linked-B")
	if err := os.Symlink(b, link); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(workspace)
	h.app.setLogRepo(p, repositoryID(t, p, "A"), "", "")
	h.settleUntil("branches of both repositories", func() bool {
		refs, ok := p.nested.references["B"]
		return !p.log.loading && len(p.log.refs.References) > 0 &&
			ok && refs.err == nil && len(refs.sections) > 0 && len(refs.sections[0].refs) > 0
	})
	for _, path := range []string{"A", "A/linked-B"} {
		h.settleUntil("the directory "+path, func() bool { return p.tree.find(path) != nil })
		h.app.toggleFolder(p, p.tree.find(path))
	}
	const alias = "A/linked-B/B.txt"
	h.settleUntil("the file reached through the link", func() bool { return p.tree.find(alias) != nil })

	openTreeMenu := func() { h.rightClickAt(h.treeRowHit("B.txt").Bounds) }
	full := filepath.Join(workspace, filepath.FromSlash(alias))
	h.app.openFile(p, full)
	h.settleUntil("the tab opened through the link", func() bool { return p.docs.byPath(full) != nil })
	openTabMenu := func() { h.rightClickAt(h.tabHit("B.txt")) }
	gitLabel := h.shared("desktop.files.gitSubmenu")
	stage := h.shared("desktop.files.stage")
	showDiff := h.shared("desktop.files.showDiff")
	for _, menu := range []struct {
		name string
		open func()
	}{{"tree", openTreeMenu}, {"tab", openTabMenu}} {
		menu.open()
		h.popupClick(gitLabel)
		actions := h.topMenuItems()
		if slices.Contains(actions, h.shared("git.rollback")) {
			t.Errorf("%s exposes a full-file rollback through the directory link", menu.name)
		}
		h.popupClick(h.shared("desktop.files.compareBranch"))
		branches := h.topMenuItems()
		if !slices.Contains(actions, stage) || !slices.Contains(actions, showDiff) ||
			!slices.Contains(branches, "only-B") || slices.Contains(branches, "only-A") {
			t.Errorf("%s actions = %v, branches = %v, want Stage, Show Diff and B's branches", menu.name, actions, branches)
		}
		for range 3 {
			if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
		}
		h.settle()
	}
	openTreeMenu()
	h.popupClick(gitLabel)
	h.popupClick(showDiff)
	if len(p.diffs.list) != 1 {
		t.Fatalf("Show Diff opened %d tabs, want one", len(p.diffs.list))
	}
	if diff := p.diffs.list[0]; diff.root != b || diff.change.Path != "B.txt" || diff.file == nil || diff.err != "" {
		t.Fatalf("diff for %q in %q, error = %q, want B.txt's working tree diff in %q", diff.change.Path, diff.root, diff.err, b)
	}
	number := i18n.SharedFormat(h.app.language(), "desktop.gitReview.blockN", map[string]string{"n": "1"})
	if _, found := h.findPageHit(number + " " + h.shared("git.diff.rollbackHunk")); found {
		t.Error("the newly reachable Diff offers hunk rollback through the directory link")
	}
	if _, found := h.findPageHit(number + " " + h.shared("git.diff.includeBlock")); !found {
		t.Error("the Diff no longer offers to stage the unstaged hunk")
	}
	openTabMenu()
	h.popupClick(gitLabel)
	h.popupClick(stage)
	h.settleUntil("the staging operation to finish", func() bool { return !p.commit.stagingActive() })
	if got := gitRun(t, b, "diff", "--cached", "--name-only"); got != "B.txt" {
		t.Fatalf("B's index has %q, want B.txt", got)
	}
	if got := gitRun(t, a, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("A's index has %q, want no changes", got)
	}

	// Retarget the same link and reopen the same tab's menu. A prior answer
	// for its unchanged display path must not be used for the new opening.
	writeTreeFiles(t, a, "B.txt")
	gitRun(t, a, "add", "B.txt")
	gitRun(t, a, "commit", "-m", "track B.txt in A")
	replace := filepath.Join(a, "new-target")
	if err := os.Symlink(a, replace); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replace, link); err != nil {
		t.Fatal(err)
	}
	openTabMenu()
	h.popupClick(gitLabel)
	h.popupClick(h.shared("desktop.files.compareBranch"))
	got := h.topMenuItems()
	if !slices.Contains(got, "only-A") || slices.Contains(got, "only-B") {
		t.Fatalf("after retargeting the directory link the same tab shows branches %v, want A's branches", got)
	}
}

// A file symlink belongs to the repository tracking the link itself. A directory link
// into an undiscovered checkout cannot lend that checkout the current workspace's menu.
func TestFileGitMenuKeepsFinalLinkAndRejectsEscapingDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires permission to create symlinks")
	}
	workspace := newWorkspaceFolder(t, "A", "B")
	root, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(root, "A"), filepath.Join(root, "B")
	gitRun(t, a, "branch", "only-A")
	gitRun(t, b, "branch", "only-B")
	if err := os.Symlink(filepath.Join(b, "B.txt"), filepath.Join(a, "shortcut.txt")); err != nil {
		t.Fatal(err)
	}
	gitRun(t, a, "add", "shortcut.txt")
	gitRun(t, a, "commit", "-m", "track the file link")
	outside := newWorkspaceFolder(t, "outside")
	if err := os.Symlink(filepath.Join(outside, "outside"), filepath.Join(a, "escape")); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(workspace)
	h.app.setLogRepo(p, repositoryID(t, p, "A"), "", "")
	h.settleUntil("A's branch list", func() bool {
		return !p.log.loading && len(p.log.refs.References) > 0
	})
	h.settleUntil("A in the project tree", func() bool { return p.tree.find("A") != nil })
	h.app.toggleFolder(p, p.tree.find("A"))
	h.settleUntil("the tracked link", func() bool { return p.tree.find("A/shortcut.txt") != nil })
	h.rightClickAt(h.treeRowHit("shortcut.txt").Bounds)
	gitLabel := h.shared("desktop.files.gitSubmenu")
	h.popupClick(gitLabel)
	h.popupClick(h.shared("desktop.files.compareBranch"))
	got := h.topMenuItems()
	if !slices.Contains(got, "only-A") || slices.Contains(got, "only-B") {
		t.Fatalf("the tracked file link shows branches %v, want A's branches", got)
	}
	for range 3 {
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
	}
	escaped := filepath.Join(workspace, "A", "escape", "outside.txt")
	h.app.openFile(p, escaped)
	h.settleUntil("the document opened explicitly", func() bool { return p.docs.byPath(escaped) != nil })
	h.rightClickAt(h.tabHit("outside.txt"))
	if got := h.topMenuItems(); len(got) == 0 || slices.Contains(got, gitLabel) {
		t.Fatalf("escaping directory's tab menu = %v, want the menu without Git", got)
	}
}

// A workspace may itself be an alias of a repository subdirectory.
func TestFileGitMenuOpenedSubfolderLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires permission to create a directory symlink")
	}
	workspace := newWorkspaceFolder(t, "A")
	a := filepath.Join(workspace, "A")
	root, err := filepath.EvalSymlinks(a)
	if err != nil {
		t.Fatal(err)
	}
	writeTreeFiles(t, root, "src/inside.txt")
	gitRun(t, root, "add", "src/inside.txt")
	gitRun(t, root, "commit", "-m", "track the file in src")
	if err := os.WriteFile(filepath.Join(root, "src", "inside.txt"), []byte("edited in src\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "opened")
	if err := os.Symlink(filepath.Join(root, "src"), alias); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openTree(t, alias)
	h.settleUntil("the containing repository", func() bool { return p.git.isRepository() && len(p.nested.discovered) == 1 })
	h.rightClickAt(h.treeRowHit("inside.txt").Bounds)
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	if actions := h.topMenuItems(); slices.Contains(actions, h.shared("git.rollback")) {
		t.Errorf("aliased workspace Git actions = %v, want no newly exposed Rollback", actions)
	}
	h.popupClick(h.shared("desktop.files.showDiff"))
	if len(p.diffs.list) != 1 {
		t.Fatalf("Show Diff opened %d tabs, want one", len(p.diffs.list))
	}
	diff := p.diffs.list[0]
	if diff.root != root || diff.change.Path != "src/inside.txt" || diff.file == nil || diff.err != "" {
		t.Fatalf("Show Diff used %q in %q, error = %q, want src/inside.txt in %q", diff.change.Path, diff.root, diff.err, root)
	}
}

func TestFileGitMenuStagingSharesCommitQueueThroughRootAlias(t *testing.T) {
	const file = "f.txt"
	parent := fileMenuDiffTestRoot(t)
	root, alias := filepath.Join(parent, "real"), filepath.Join(parent, "project-link")
	fileMenuDiffRepository(t, root, file)
	fileMenuDiffLink(t, root, alias)
	kernel := &controlledCommitKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
	h := newHarnessWithOptions(t, fileMenuDiffOptions(t, kernel, "dark", "en-US"))
	p := h.openTree(t, alias)
	h.settleUntil("the change under the repository root link", func() bool {
		change, ok := p.git.changeAt(file)
		return ok && change.Worktree && !change.Staged
	})
	if got := p.git.repositoryRoot(p.root); got != alias {
		t.Fatalf("status root = %q, want the project link %q", got, alias)
	}
	h.rightClickAt(h.treeRowHit(file).Bounds)
	h.popupClick(h.shared("desktop.files.gitSubmenu"))

	// Hold the file menu write before it reaches the index. The Commit checkbox
	// must already show the stage and accept a second click behind that write.
	started, release := make(chan struct{}), make(chan struct{})
	releaseWrite := sync.OnceFunc(func() { close(release) })
	defer releaseWrite()
	kernel.mu.Lock()
	kernel.stageStarted, kernel.stageRelease = started, release
	kernel.mu.Unlock()
	h.sendClick(center(h.popupHit(h.shared("desktop.files.stageAndCommit"))))
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the file menu GitStage")
	}
	unstage := h.app.text.Commit.UnstageFile(file)
	h.await("the checked Commit checkbox while file menu staging is in flight", func() bool {
		_, shown := h.findPageHit(unstage)
		return shown
	})
	h.sendNamed(unstage)
	h.pageHit(h.app.text.Commit.StageFile(file))

	releaseWrite()
	h.settleUntil("both staging writes to finish", func() bool { return !p.commit.stagingActive() })
	if got := gitRun(t, root, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("index paths after the queued unstage = %q, want none", got)
	}
	if got := gitRun(t, root, "diff", "--name-only"); got != file {
		t.Fatalf("working-tree paths after the queued unstage = %q, want %q", got, file)
	}
}

// An unreadable sibling can stop the repository scan without stopping Git status
// or ownership resolution for a file in the project's own checkout.
func TestFileGitMenuKeepsOwnRepositoryWhenDiscoveryFails(t *testing.T) {
	for _, spelling := range []string{"canonical", "system-alias", "directory-link"} {
		t.Run(spelling, func(t *testing.T) {
			checkFileGitMenuWithUnreadableSibling(t, spelling)
		})
	}
}

func checkFileGitMenuWithUnreadableSibling(t *testing.T, spelling string) {
	t.Helper()
	workspace := newWorkspaceFolder(t, "Own", "Own/Nested")
	root := filepath.Join(workspace, "Own")
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	switch spelling {
	case "canonical":
		root = canonical
	case "system-alias":
		if root == canonical {
			t.Skip("the system temp directory already uses canonical spelling")
		}
	case "directory-link":
		if runtime.GOOS == "windows" {
			t.Skip("requires permission to create a directory symlink")
		}
		root = filepath.Join(t.TempDir(), "project-link")
		if err := os.Symlink(canonical, root); err != nil {
			t.Fatal(err)
		}
	}
	writeTreeFiles(t, root, "unreadable/sibling.txt")
	locked := filepath.Join(root, "unreadable")
	t.Cleanup(func() {
		if err := os.Chmod(locked, 0o700); err != nil {
			t.Error(err)
		}
	})
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadDir(locked); !errors.Is(err, os.ErrPermission) {
		if err == nil {
			t.Skip("fixture requires enforced Unix directory permissions")
		}
		t.Fatalf("read locked directory: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	kernel := gitKernel{Client: core.NewClient()}
	if _, err := kernel.DiscoverWorkspaceRepositories(ctx, root); err == nil {
		t.Fatal("repository discovery unexpectedly succeeded with an unreadable directory")
	}
	nestedFile := filepath.Join(root, "Nested", "Nested.txt")
	resolved, err := kernel.ResolveGitFileContext(ctx, root, nestedFile)
	if err != nil || resolved == nil || filepath.FromSlash(resolved.Root) != filepath.Join(canonical, "Nested") {
		t.Fatalf("the hidden repository's file resolved to %+v, error %v", resolved, err)
	}

	h := newHarness(t, kernel)
	p := h.openTree(t, root)
	h.settleUntil("own checkout status lists Own.txt", func() bool {
		_, changed := p.git.changeAt("Own.txt")
		return p.git.isRepository() && changed
	})
	nested := p.tree.find("Nested")
	if nested == nil {
		t.Fatal("the project tree has no Nested folder")
	}
	h.app.toggleFolder(p, nested)
	h.settleUntil("the nested file is visible", func() bool { return p.tree.find("Nested/Nested.txt") != nil })
	h.openTreeFileTab(p, nestedFile)
	ownFile := filepath.Join(root, "Own.txt")
	h.openTreeFileTab(p, ownFile)

	git := h.shared("desktop.files.gitSubmenu")
	rollback := h.shared("git.rollback")
	menus := []struct {
		name   string
		bounds func() gfx.Rect
		own    bool
		apply  bool
	}{
		{"own tree row", func() gfx.Rect { return h.treeRowHit("Own.txt").Bounds }, true, false},
		{"own editor tab", func() gfx.Rect { return h.tabHit("Own.txt") }, true, true},
		{"undiscovered tree row", func() gfx.Rect { return h.treeRowHit("Nested.txt").Bounds }, false, false},
		{"undiscovered editor tab", func() gfx.Rect { return h.tabHit("Nested.txt") }, false, false},
	}
	checkMenus := func(trusted bool) {
		t.Helper()
		for _, menu := range menus {
			wantGit := trusted && menu.own
			h.rightClickAt(menu.bounds())
			if items := h.topMenuItems(); slices.Contains(items, git) != wantGit {
				t.Errorf("%s Git submenu present = %t, want %t (items: %v)", menu.name, !wantGit, wantGit, items)
			} else if wantGit {
				h.popupClick(git)
				h.popupClick(rollback)
				confirm := p.review.rollback
				if !confirm.open || len(confirm.changes) != 1 || confirm.changes[0].Path != "Own.txt" || confirm.root != p.git.repositoryRoot(root) {
					t.Fatalf("%s opened the wrong rollback confirmation: %+v", menu.name, confirm)
				}
				if menu.apply {
					h.clickShared("git.rollback.confirm")
					h.settleUntil("the original rollback completed", func() bool { return !p.review.rollback.busy })
					body, err := os.ReadFile(ownFile)
					if err != nil || string(body) != "first\n" {
						t.Fatalf("rolled-back Own.txt = %q, error %v", body, err)
					}
					if got := gitRun(t, root, "diff", "--cached", "--name-only"); got != "" {
						t.Fatalf("the index contains staged changes: %q", got)
					}
					if got := gitRun(t, filepath.Dir(nestedFile), "diff", "--name-only"); got != "Nested.txt" {
						t.Fatalf("the nested working tree has changed: %q", got)
					}
				} else {
					h.clickShared("desktop.gitReview.cancel")
				}
				continue
			}
			if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			h.settle()
		}
	}
	checkMenus(true)
	h.app.applyProjectTrust(p, false)
	h.settle()
	checkMenus(false)
}

// Files under a wholly untracked directory summarized by git status must still offer single-file
// staging and Diff (without Annotate), while ignored files under that directory and tracked files
// under a prefix-sharing sibling directory keep their own eligibility.
func TestFileGitMenuResolvesFilesInSummarizedUntrackedDirectory(t *testing.T) {
	for _, scene := range []struct {
		name      string
		workspace bool
	}{
		{name: "single-repo", workspace: false},
		{name: "multi-repo-workspace", workspace: true},
	} {
		t.Run(scene.name, func(t *testing.T) {
			var projectRoot, repoRoot, siblingRoot string
			if scene.workspace {
				parent := newWorkspaceFolder(t, "repo-a", "repo-b")
				canonical, err := filepath.EvalSymlinks(parent)
				if err != nil {
					t.Fatal(err)
				}
				projectRoot = canonical
				siblingRoot = filepath.Join(canonical, "repo-a")
				repoRoot = filepath.Join(canonical, "repo-b")
			} else {
				dir := newTestRepository(t)
				canonical, err := filepath.EvalSymlinks(dir)
				if err != nil {
					t.Fatal(err)
				}
				projectRoot = canonical
				repoRoot = canonical
			}

			if err := os.WriteFile(filepath.Join(repoRoot, ".gitignore"), []byte("*.ignored\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			writeTreeFiles(t, repoRoot, "bulk-other/tracked.txt")
			gitRun(t, repoRoot, "add", ".gitignore", "bulk-other/tracked.txt")
			gitRun(t, repoRoot, "commit", "-m", "track ignore and prefix sibling")

			bulkDir := filepath.Join(repoRoot, "bulk")
			if err := os.MkdirAll(filepath.Join(bulkDir, "a-sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(bulkDir, "a-sub", "deep.txt"), []byte("deep content\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(bulkDir, "a-skip.ignored"), []byte("ignored\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			for i := 1; i <= 101; i++ {
				name := fmt.Sprintf("item-%03d.txt", i)
				body := fmt.Sprintf("content item-%03d\n", i)
				if err := os.WriteFile(filepath.Join(bulkDir, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			h := newHarness(t, &gitKernel{Client: core.NewClient()})
			h.app.delays = logDelays{}
			p := h.openTree(t, projectRoot)

			var repoID, treePrefix string
			if scene.workspace {
				h.settleUntil("both workspace repositories", func() bool {
					return p.nested.grouped && len(p.nested.repos) == 2
				})
				otherID := repositoryID(t, p, "repo-a")
				repoID = repositoryID(t, p, "repo-b")
				treePrefix = "repo-b/"
				h.app.setLogRepo(p, otherID, "", "")
				h.settleUntil("repo-a selected in Git Log", func() bool {
					return p.logRepoID() == otherID && !p.log.loading
				})
			} else {
				repoID = p.ownID()
			}

			h.settleUntil("bulk/ summarized in Git status", func() bool {
				c, ok := gitChangeAt(p.changesOf(repoID), "bulk/")
				return ok && c.Untracked && c.UntrackedFileCount > 100
			})

			expand := func(rel string) {
				t.Helper()
				h.settleUntil("tree folder "+rel, func() bool { return p.tree.find(rel) != nil })
				h.app.toggleFolder(p, p.tree.find(rel))
			}
			if scene.workspace {
				expand("repo-b")
			}
			expand(treePrefix + "bulk-other")
			h.settleUntil("bulk-other/tracked.txt in tree", func() bool {
				return p.tree.find(treePrefix+"bulk-other/tracked.txt") != nil
			})

			menuHas := func(label string) bool {
				return slices.ContainsFunc(h.driver.Snapshot().Hits, func(hit gfx.Hit) bool {
					return hit.Role == gfx.RoleMenuItem && !hit.IsLabel && hit.Label == label
				})
			}
			closeMenus := func() {
				t.Helper()
				for range 3 {
					if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
						t.Fatal(err)
					}
				}
				h.settle()
			}
			openTreeGitSubmenu := func(rowLabel string) []string {
				t.Helper()
				h.rightClickAt(h.treeRowHit(rowLabel).Bounds)
				h.settleChain()
				gitLabel := h.shared("desktop.files.gitSubmenu")
				if !menuHas(gitLabel) {
					t.Fatalf("%s menu has no Git submenu; top items=%v", rowLabel, h.topMenuItems())
				}
				h.popupClick(gitLabel)
				return h.topMenuItems()
			}

			stageCommit := h.shared("desktop.files.stageAndCommit")
			stage := h.shared("desktop.files.stage")
			unstage := h.shared("desktop.files.unstage")
			showDiff := h.shared("desktop.files.showDiff")
			annotate := h.shared("git.blame.annotate")
			rollback := h.shared("git.rollback")

			// Check prefix-sharing sibling directory first while bulk/ is collapsed so tracked.txt is in view.
			trackedActions := openTreeGitSubmenu("tracked.txt")
			if !slices.Contains(trackedActions, annotate) ||
				slices.Contains(trackedActions, stage) ||
				slices.Contains(trackedActions, showDiff) {
				t.Fatalf("bulk-other/tracked.txt actions = %v, want Annotate only", trackedActions)
			}
			closeMenus()

			// Collapse bulk-other and expand bulk/ and bulk/a-sub/ so top children are in view.
			h.app.toggleFolder(p, p.tree.find(treePrefix+"bulk-other"))
			h.settle()
			expand(treePrefix + "bulk")
			expand(treePrefix + "bulk/a-sub")
			h.settleUntil("bulk children visible in tree", func() bool {
				return p.tree.find(treePrefix+"bulk/a-sub/deep.txt") != nil &&
					p.tree.find(treePrefix+"bulk/a-skip.ignored") != nil &&
					p.tree.find(treePrefix+"bulk/item-001.txt") != nil
			})

			for _, row := range []string{"item-001.txt", "deep.txt"} {
				actions := openTreeGitSubmenu(row)
				if !slices.Contains(actions, stageCommit) || !slices.Contains(actions, stage) || !slices.Contains(actions, showDiff) {
					t.Errorf("%s Git actions = %v, want stageAndCommit, stage, and showDiff", row, actions)
				}
				if slices.Contains(actions, annotate) {
					t.Errorf("%s Git actions = %v, must not offer Annotate on an untracked file", row, actions)
				}
				if gotRollback := slices.Contains(actions, rollback); gotRollback == scene.workspace {
					t.Errorf("%s Rollback visible = %v, want %v", row, gotRollback, !scene.workspace)
				}
				closeMenus()
			}

			ignoredActions := openTreeGitSubmenu("a-skip.ignored")
			for _, forbidden := range []string{stageCommit, stage, showDiff, rollback, annotate} {
				if slices.Contains(ignoredActions, forbidden) {
					t.Errorf("ignored file a-skip.ignored unexpectedly offers %q (actions=%v)", forbidden, ignoredActions)
				}
			}
			closeMenus()

			// Open Diff for bulk/item-001.txt via file menu.
			openTreeGitSubmenu("item-001.txt")
			h.popupClick(showDiff)
			h.settleUntil("diff tab for bulk/item-001.txt", func() bool {
				d := p.selectedDiff(p.docs.group)
				return d != nil && d.change.Path == "bulk/item-001.txt" && !d.loading
			})
			diff := p.selectedDiff(p.docs.group)
			if diff.err != "" || diff.file == nil || diff.differences() == 0 {
				t.Fatalf("diff for bulk/item-001.txt = err:%q file:%v diffs:%d", diff.err, diff.file != nil, diff.differences())
			}
			if diff.after == nil || !strings.Contains(diff.after.view.TextSnapshot().String(), "content item-001") {
				t.Fatalf("diff text does not show bulk/item-001.txt body")
			}

			// Stage only bulk/item-001.txt via file menu.
			openTreeGitSubmenu("item-001.txt")
			h.popupClick(stage)
			h.settleUntil("single-file staging finishes", func() bool {
				return !p.commit.stagingActive() && gitRun(t, repoRoot, "diff", "--cached", "--name-only") == "bulk/item-001.txt"
			})
			if scene.workspace {
				if got := gitRun(t, siblingRoot, "diff", "--cached", "--name-only"); got != "" {
					t.Fatalf("sibling repo staged %q, want empty", got)
				}
			}
			if got := gitRun(t, repoRoot, "status", "--porcelain", "--", "bulk/item-002.txt"); got != "?? bulk/item-002.txt" {
				t.Fatalf("bulk/item-002.txt status = %q, want untracked", got)
			}

			stagedActions := openTreeGitSubmenu("item-001.txt")
			if !slices.Contains(stagedActions, unstage) || slices.Contains(stagedActions, stage) {
				t.Errorf("staged bulk/item-001.txt actions = %v, want Unstage without Stage", stagedActions)
			}
			closeMenus()
		})
	}
}

func TestFileGitMenuReflectsInFlightOptimisticStaging(t *testing.T) {
	const file = "f.txt"
	parent := fileMenuDiffTestRoot(t)
	root := filepath.Join(parent, "real")
	fileMenuDiffRepository(t, root, file)
	projectRoot := root
	if runtime.GOOS != "windows" {
		alias := filepath.Join(parent, "project-link")
		fileMenuDiffLink(t, root, alias)
		projectRoot = alias
	}
	kernel := &controlledCommitKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
	h := newHarnessWithOptions(t, fileMenuDiffOptions(t, kernel, "dark", "en-US"))
	p := h.openTree(t, projectRoot)
	h.settleUntil("unstaged change", func() bool {
		change, ok := p.git.changeAt(file)
		return ok && change.Worktree && !change.Staged
	})

	started, release := make(chan struct{}), make(chan struct{})
	releaseWrite := sync.OnceFunc(func() { close(release) })
	defer releaseWrite()
	kernel.mu.Lock()
	kernel.stageStarted, kernel.stageRelease = started, release
	kernel.mu.Unlock()

	h.click(center(h.button(itemCommit)))
	h.await("Stage checkbox in Commit", func() bool {
		_, ok := h.findPageHit(h.app.text.Commit.StageFile(file))
		return ok
	})
	h.sendNamed(h.app.text.Commit.StageFile(file))
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for blocked GitStage")
	}

	h.sendClick(center(h.button(itemProject)))
	h.await("file row in Project tree while GitStage is blocked", func() bool {
		return slices.ContainsFunc(h.driver.Snapshot().Hits, func(hit gfx.Hit) bool {
			return !hit.IsLabel && hit.Label == file
		})
	})

	gitLabel := h.shared("desktop.files.gitSubmenu")
	stageCommit := h.shared("desktop.files.stageAndCommit")
	stage := h.shared("desktop.files.stage")
	unstage := h.shared("desktop.files.unstage")

	openTreeGitSubmenuWhileBlocked := func() []string {
		t.Helper()
		pt := center(h.treeRowHit(file).Bounds)
		if err := h.driver.ClickButton(pt.X, pt.Y, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		h.await("Git submenu item while GitStage is blocked", func() bool {
			return slices.Contains(h.topMenuItems(), gitLabel)
		})
		h.sendClick(center(h.popupHit(gitLabel)))
		h.await("populated Git submenu while GitStage is blocked", func() bool {
			items := h.topMenuItems()
			return slices.Contains(items, unstage) || slices.Contains(items, stage)
		})
		return h.topMenuItems()
	}

	actions := openTreeGitSubmenuWhileBlocked()
	if !slices.Contains(actions, unstage) || slices.Contains(actions, stage) || slices.Contains(actions, stageCommit) {
		t.Fatalf("blocked in-flight stage menu actions = %v, want Unstage without Stage/StageAndCommit", actions)
	}

	h.sendClick(center(h.popupHit(unstage)))
	reopened := openTreeGitSubmenuWhileBlocked()
	if !slices.Contains(reopened, stage) || !slices.Contains(reopened, stageCommit) || slices.Contains(reopened, unstage) {
		t.Fatalf("reopened menu after queued unstage = %v, want Stage and StageAndCommit without Unstage", reopened)
	}

	h.app.writeStaging(p, true, []string{file})
	h.await("open submenu refreshes to Unstage after queued stage", func() bool {
		items := h.topMenuItems()
		return slices.Contains(items, unstage) && !slices.Contains(items, stage) && !slices.Contains(items, stageCommit)
	})

	h.app.writeStaging(p, false, []string{file})
	h.await("open submenu refreshes back to Stage after queued unstage", func() bool {
		items := h.topMenuItems()
		return slices.Contains(items, stage) && slices.Contains(items, stageCommit) && !slices.Contains(items, unstage)
	})
	for range 3 {
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
	}

	releaseWrite()
	h.settleUntil("all queued staging writes finish", func() bool { return !p.commit.stagingActive() })
	if got := gitRun(t, root, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("final index paths = %q, want empty", got)
	}
	if got := gitRun(t, root, "diff", "--name-only"); got != file {
		t.Fatalf("final worktree paths = %q, want %q", got, file)
	}
}

func TestFileGitMenuStagedRenameSupportsAnnotateUnstageAndRollback(t *testing.T) {
	for _, action := range []string{"rollback", "unstage"} {
		t.Run(action, func(t *testing.T) {
			root := newTestRepository(t)
			if err := os.WriteFile(filepath.Join(root, "old.txt"), []byte("old content\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gitRun(t, root, "add", "old.txt")
			gitRun(t, root, "commit", "-m", "track old.txt")
			gitRun(t, root, "mv", "old.txt", "new.txt")

			h := newHarness(t, &gitKernel{Client: core.NewClient()})
			h.app.delays = logDelays{}
			p := h.openTree(t, root)
			h.settleUntil("staged rename in repository and tree", func() bool {
				return p.git.isRepository() && p.tree.find("new.txt") != nil
			})

			h.rightClickAt(h.treeRowHit("new.txt").Bounds)
			h.popupClick(h.shared("desktop.files.gitSubmenu"))
			actions := h.topMenuItems()

			annotate := h.shared("git.blame.annotate")
			unstage := h.shared("desktop.files.unstage")
			stage := h.shared("desktop.files.stage")
			stageCommit := h.shared("desktop.files.stageAndCommit")
			showDiff := h.shared("desktop.files.showDiff")
			rollback := h.shared("git.rollback")

			for _, want := range []string{annotate, unstage, showDiff, rollback} {
				if !slices.Contains(actions, want) {
					t.Fatalf("staged rename menu = %v, missing %q", actions, want)
				}
			}
			for _, forbid := range []string{stage, stageCommit} {
				if slices.Contains(actions, forbid) {
					t.Fatalf("staged rename menu = %v, unexpectedly contains %q", actions, forbid)
				}
			}

			switch action {
			case "rollback":
				h.popupClick(rollback)
				confirm := p.review.rollback
				if !confirm.open || len(confirm.changes) != 1 || confirm.changes[0].Path != "new.txt" || confirm.changes[0].OriginalPath != "old.txt" {
					t.Fatalf("rollback confirmation = %+v, want staged rename new.txt <- old.txt", confirm)
				}
				h.clickShared("git.rollback.confirm")
				h.settleUntil("staged rename rollback finishes", func() bool {
					_, stillChanged := p.git.changeAt("new.txt")
					return !p.review.rollback.open && !p.review.rollback.busy && !stillChanged
				})
				if _, err := os.Stat(filepath.Join(root, "new.txt")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("new.txt still exists after rollback: err=%v", err)
				}
				body, err := os.ReadFile(filepath.Join(root, "old.txt"))
				if err != nil || string(body) != "old content\n" {
					t.Fatalf("restored old.txt = %q, err=%v; want %q", body, err, "old content\n")
				}
				if got := gitRun(t, root, "diff", "--cached", "--name-only"); got != "" {
					t.Fatalf("index still contains staged changes after rename rollback: %q", got)
				}
			case "unstage":
				h.popupClick(unstage)
				h.settleUntil("staged rename unstage finishes", func() bool {
					return !p.commit.stagingActive() && gitRun(t, root, "diff", "--cached", "--name-only") == ""
				})
				if got := gitRun(t, root, "status", "--porcelain", "--", "old.txt", "new.txt"); !strings.Contains(got, "D old.txt") || !strings.Contains(got, "?? new.txt") {
					t.Fatalf("status after unstaging rename = %q, want unstaged deletion of old.txt and untracked new.txt", got)
				}
			}
		})
	}
}

func TestFileGitMenuHidesActionsForTopLevelAndDirectoryIgnoredFiles(t *testing.T) {
	root := newTestRepository(t)
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*.ignored\nignored_dir/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "add", ".gitignore")
	gitRun(t, root, "commit", "-m", "add ignore rules")
	writeTreeFiles(t, root, "root.ignored", "ignored_dir/sub/inside.txt")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	h.app.delays = logDelays{}
	p := h.openTree(t, root)
	h.settleUntil("repository status and ignored_dir in tree", func() bool {
		return p.git.isRepository() && p.tree.find("root.ignored") != nil && p.tree.find("ignored_dir") != nil
	})
	h.app.toggleFolder(p, p.tree.find("ignored_dir"))
	h.settleUntil("ignored_dir/sub in tree", func() bool { return p.tree.find("ignored_dir/sub") != nil })
	if sub := p.tree.find("ignored_dir/sub"); !sub.expanded {
		h.app.toggleFolder(p, sub)
	}
	h.settleUntil("ignored_dir/sub/inside.txt visible in tree", func() bool {
		return slices.ContainsFunc(h.driver.Snapshot().Hits, func(hit gfx.Hit) bool {
			return !hit.IsLabel && hit.Label == "inside.txt" && h.treeRowOwned(hit.ID)
		})
	})

	forbidden := []string{
		h.shared("desktop.files.stage"),
		h.shared("desktop.files.stageAndCommit"),
		h.shared("desktop.files.unstage"),
		h.shared("desktop.files.showDiff"),
		h.shared("git.blame.annotate"),
		h.shared("git.rollback"),
	}
	for _, rowLabel := range []string{"root.ignored", "inside.txt"} {
		h.rightClickAt(h.treeRowHit(rowLabel).Bounds)
		h.popupClick(h.shared("desktop.files.gitSubmenu"))
		actions := h.topMenuItems()
		for _, item := range forbidden {
			if slices.Contains(actions, item) {
				t.Errorf("%s unexpectedly offers %q (actions=%v)", rowLabel, item, actions)
			}
		}
		for range 3 {
			if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
		}
		h.settle()
	}
}
