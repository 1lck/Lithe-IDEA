package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// newWorkspaceFolder is a folder that is no repository itself holding one repository per name,
// each on main with the commit "initial <name>" and the modified file <name>.txt, not staged.
func newWorkspaceFolder(t *testing.T, names ...string) string {
	t.Helper()
	requireTestGit(t)
	parent := t.TempDir()
	for _, name := range names {
		dir := filepath.Join(parent, filepath.FromSlash(name))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "init")
		gitRun(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
		fileName := filepath.Base(name) + ".txt"
		file := filepath.Join(dir, fileName)
		if err := os.WriteFile(file, []byte("first\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", fileName)
		gitRun(t, dir, "commit", "-m", "initial "+filepath.Base(name))
		if err := os.WriteFile(file, []byte("second\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return parent
}

// openWorkspaceFolder opens dir, a folder holding repositories, and waits until its repositories
// and their changes were read.
func (h *harness) openWorkspaceFolder(dir string) *project {
	h.t.Helper()
	h.app.delays = logDelays{}
	h.app.openProject(dir)
	h.settleUntil("reading the nested repositories", func() bool {
		p := h.app.project
		return p != nil && p.workspaceMode() && p.nested.grouped
	})
	p := h.app.project
	if p.git.isRepository() {
		h.t.Fatalf("the project folder is a repository itself: %+v", p.git.status)
	}
	return p
}

// repositoryID is Core's ID of the nested repository named name.
func repositoryID(t *testing.T, p *project, name string) string {
	t.Helper()
	for _, repo := range p.nested.repos {
		if repo.name == name {
			return repo.id
		}
	}
	t.Fatalf("no nested repository named %q in %+v", name, p.nested.repos)
	return ""
}

// The branch popup of a folder holding repositories lists them as IDEA does, each with its branch;
// the panel a row opens beside it lists that repository's branches, and a checkout there switches
// that repository alone.
func TestWorkspaceBranchPopupChecksOutInTheRepositoryOfItsPanel(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alpha, beta := filepath.Join(parent, "alpha"), filepath.Join(parent, "beta")
	gitRun(t, beta, "branch", "other")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	if got := p.titleBranch(); got != "main" {
		t.Fatalf("title bar branch = %q, want the first repository's main", got)
	}

	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	b := &h.app.branch
	if !b.open {
		t.Fatal("the branch popup did not open for a folder holding repositories")
	}
	lang := h.app.language()
	repoRow := func(name, branch string) string {
		return i18n.SharedFormat(lang, "desktop.branch.repositoryPanel", map[string]string{"repository": name, "branch": branch})
	}
	for _, name := range []string{"alpha", "beta"} {
		if _, ok := h.findPageHit(repoRow(name, "main")); !ok {
			t.Fatalf("the popup has no row %q", repoRow(name, "main"))
		}
	}
	if b.repoOpen {
		t.Fatal("a repository panel is open before a row was clicked")
	}

	row := h.popupHit(repoRow("beta", "main"))
	h.click(center(row))
	if !b.repoOpen || filepath.Base(b.repo) != "beta" || !b.loaded || b.err != nil {
		t.Fatalf("after clicking beta: panel open %v on %q, loaded %v, err %v", b.repoOpen, b.repo, b.loaded, b.err)
	}
	if want := i18n.SharedFormat(lang, "desktop.branch.localIn", map[string]string{"repository": "beta"}); !h.shows(want) {
		t.Fatalf("the panel does not show %q", want)
	}
	other := h.branchRow("other")
	if other.X < row.X+row.Width {
		t.Fatalf("branch row at x %v, repository row ends at %v; want the panel beside the row", other.X, row.X+row.Width)
	}

	h.click(center(other))
	if b.menu == "" {
		t.Fatal("clicking the branch row did not open its menu")
	}
	h.clickNamed(h.app.text.Branch.Checkout)
	if got := currentBranch(t, beta); got != "other" {
		t.Fatalf("beta is on %q, want other", got)
	}
	if got := currentBranch(t, alpha); got != "main" {
		t.Fatalf("alpha is on %q, want it left on main", got)
	}
	betaID := repositoryID(t, p, "beta")
	h.settleUntil("reading beta's new branch", func() bool { return p.branchOf(betaID) == "other" })
}

// The Paths filter of a folder holding repositories lists them under Roots; a click walks that
// repository's history, and the writes of the log act on it.
func TestWorkspaceLogRootsWalkTheChosenRepository(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	alphaID, betaID := repositoryID(t, p, "alpha"), repositoryID(t, p, "beta")
	h.app.layout.gitTab = gitTabLog
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.click(center(h.button(itemGit)))
	}
	h.settleUntil("alpha's history", func() bool { return p.logRepoID() == alphaID && !p.log.loading && len(p.log.graph.Rows) == 1 })
	if !h.shows("initial alpha") {
		t.Fatal("the log does not show alpha's commit")
	}
	for _, id := range []string{alphaID, betaID} {
		if _, ok := p.repositorySlot(id); !ok {
			t.Fatalf("repository %q has no color slot for the log's strip", id)
		}
	}

	g := h.app.text.Git
	// The chip is the first control of that name; the window's path bar below shares it.
	h.click(center(h.hitLabeled(g.FilterPaths)))
	if p.log.popover != logPopoverPath {
		t.Fatalf("popover %v after clicking the Paths chip, want the Paths filter", p.log.popover)
	}
	if roots := i18n.Shared(h.app.language(), "desktop.nested.roots"); !h.shows(roots) {
		t.Fatalf("the Paths filter has no %q section", roots)
	}
	h.clickNamed("beta")
	h.settleUntil("beta's history", func() bool { return p.logRepoID() == betaID && !p.log.loading && len(p.log.graph.Rows) == 1 })
	if p.log.popover != logPopoverNone {
		t.Fatalf("popover %v after choosing a root, want it closed", p.log.popover)
	}
	if !h.shows("initial beta") {
		t.Fatal("the log does not show beta's commit")
	}
	if got := filepath.Base(p.logRepositoryRoot()); got != "beta" {
		t.Fatalf("the log's writes act on %q, want beta", got)
	}
	if got := p.titleBranch(); got != "main" {
		t.Fatalf("title bar branch = %q, want beta's main", got)
	}
}

// Opening a folder that is not a repository itself—whether it holds nested repositories or is
// empty—must never query Git references at the non-repository folder root or leave failed commands
// in the Git console.
func TestNonRepositoryFolderDoesNotQueryRootReferencesInGitConsole(t *testing.T) {
	assertNoFailedConsoleRecords := func(t *testing.T, h *harness) {
		t.Helper()
		for _, r := range h.app.gitConsole.Snapshot().Records {
			if r.Error != "" || (r.Exited && r.ExitCode != 0 && !r.ExpectedExit) {
				t.Fatalf("unexpected failed Git console record: root=%q args=%v exit=%d err=%q", r.Root, r.Arguments, r.ExitCode, r.Error)
			}
		}
	}

	t.Run("nested repositories", func(t *testing.T) {
		parent := newWorkspaceFolder(t, "alpha", "beta")
		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		p := h.openWorkspaceFolder(parent)
		alphaID := repositoryID(t, p, "alpha")
		h.app.layout.gitTab = gitTabLog
		if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
			h.click(center(h.button(itemGit)))
		}
		h.settleUntil("alpha's history", func() bool {
			return p.logRepoID() == alphaID && !p.log.loading && len(p.log.graph.Rows) == 1
		})
		assertNoFailedConsoleRecords(t, h)
	})

	t.Run("empty folder", func(t *testing.T) {
		requireTestGit(t)
		empty := t.TempDir()
		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		h.app.delays = logDelays{}
		h.open(empty)
		h.app.layout.gitTab = gitTabLog
		if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
			h.click(center(h.button(itemGit)))
		}
		h.settle()
		p := h.app.project
		if !h.shows(h.app.text.Git.NotRepository) {
			t.Fatalf("expected %q on empty folder log tab", h.app.text.Git.NotRepository)
		}
		// Refreshing the log on a non-repository folder must also stay silent.
		h.app.loadLog(p)
		h.settle()
		assertNoFailedConsoleRecords(t, h)
	})

	t.Run("initialized later", func(t *testing.T) {
		requireTestGit(t)
		dir := t.TempDir()
		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		h.app.delays = logDelays{}
		h.open(dir)
		h.app.layout.gitTab = gitTabLog
		if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
			h.click(center(h.button(itemGit)))
		}
		h.settle()
		assertNoFailedConsoleRecords(t, h)

		gitRun(t, dir, "init")
		gitRun(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
		if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("hello\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "readme.txt")
		gitRun(t, dir, "commit", "-m", "late init")

		p := h.app.project
		h.app.loadGit(p)
		h.settleUntil("late repository history", func() bool {
			return p.git.isRepository() && !p.log.loading && len(p.log.graph.Rows) == 1
		})
		if !h.shows("late init") {
			t.Fatal("the log did not load after the folder became a Git repository")
		}
		assertNoFailedConsoleRecords(t, h)
	})
}

// The Commit tool window of a folder holding repositories groups the changes by repository, and
// its Commit button commits the staged changes of each.
func TestWorkspaceCommitCommitsEveryNestedRepository(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	h.click(center(h.button(itemCommit)))
	for _, name := range []string{"alpha", "beta", "alpha.txt", "beta.txt"} {
		if !h.shows(name) {
			t.Fatalf("the Commit window does not show %q", name)
		}
	}
	if want := h.app.text.Status.Changes(2); !h.shows(want) {
		t.Fatalf("the status bar does not count the nested repositories' changes as %q", want)
	}

	h.clickNamed(h.app.text.Commit.ChangeList)
	h.settleUntil("staging both repositories", func() bool { return p.nestedStagedCount() == 2 })
	h.clickNamed(h.app.text.Commit.MessageLabel)
	if err := h.driver.Type("Change both"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !p.canCommit() {
		t.Fatalf("the commit button is disabled with %d staged changes and message %q", p.nestedStagedCount(), p.commit.message())
	}
	h.clickNamed(h.app.text.Commit.Commit)
	h.settle()
	for _, name := range []string{"alpha", "beta"} {
		if got := gitRun(t, filepath.Join(parent, name), "log", "-1", "--format=%s"); got != "Change both" {
			t.Fatalf("last commit of %s = %q, want the typed message", name, got)
		}
	}
	h.settleUntil("reading the committed repositories", func() bool { return p.nestedStagedCount() == 0 })
}

func initNestedTestRepo(t *testing.T, dir, fileName, commitMsg string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "init")
	gitRun(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	file := filepath.Join(dir, fileName)
	if err := os.WriteFile(file, []byte("first\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", fileName)
	gitRun(t, dir, "commit", "-m", commitMsg)
	if err := os.WriteFile(file, []byte("second\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func nestedRepoIDs(p *project) []string {
	ids := make([]string, len(p.nested.repos))
	for i, repo := range p.nested.repos {
		ids[i] = repo.id
	}
	return ids
}

// A parent repository whose .gitignore ignores test/ must exclude independent nested
// repositories under test/ from Commit, Branches, and Git Log, while preserving tracked Git
// submodules and the parent's own changes.
func TestWorkspaceParentGitignorePrunesIndependentSubReposKeepsSubmoduleAndChanges(t *testing.T) {
	requireTestGit(t)
	base := t.TempDir()
	upstream := filepath.Join(base, "upstream-submod")
	initNestedTestRepo(t, upstream, "submod.txt", "initial submod")
	gitRun(t, upstream, "checkout", "--", "submod.txt")

	parent := filepath.Join(base, "parent")
	initNestedTestRepo(t, parent, "parent.txt", "initial parent")
	gitRun(t, parent, "-c", "protocol.file.allow=always", "submodule", "add", "-q", upstream, "test/submod")
	gitRun(t, parent, "commit", "-m", "add submodule")

	// Modify parent.txt and test/submod/submod.txt, and create independent sub-repos under test/.
	if err := os.WriteFile(filepath.Join(parent, "parent.txt"), []byte("parent dirty\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "test", "submod", "submod.txt"), []byte("submod dirty\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	initNestedTestRepo(t, filepath.Join(parent, "test", "sub1"), "sub1.txt", "initial sub1")
	initNestedTestRepo(t, filepath.Join(parent, "test", "sub2"), "sub2.txt", "initial sub2")
	if err := os.WriteFile(filepath.Join(parent, ".gitignore"), []byte("test/\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	h.app.delays = logDelays{}
	h.open(parent)
	p := h.app.project
	h.settleUntil("parent repository and submodule discovery", func() bool {
		return p.git.isRepository() && p.indexing.loaded && p.nested.grouped
	})

	if got := nestedRepoIDs(p); !slices.Equal(got, []string{"test/submod"}) {
		t.Fatalf("nested repos = %v, want only tracked submodule [test/submod]", got)
	}

	// Commit panel shows parent's change and tracked submodule, never sub1/sub2.
	h.click(center(h.button(itemCommit)))
	h.settle()
	for _, want := range []string{"parent.txt", "test/submod", "submod.txt"} {
		if !h.shows(want) {
			t.Fatalf("Commit panel does not show %q", want)
		}
	}
	for _, unwanted := range []string{"test/sub1", "test/sub2", "sub1.txt", "sub2.txt"} {
		if h.shows(unwanted) {
			t.Fatalf("Commit panel unexpectedly shows gitignored independent repo item %q", unwanted)
		}
	}

	// Branches popup lists tracked submodule, never sub1/sub2.
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	lang := h.app.language()
	repoRow := func(name, branch string) string {
		return i18n.SharedFormat(lang, "desktop.branch.repositoryPanel", map[string]string{"repository": name, "branch": branch})
	}
	if _, ok := h.findPageHit(repoRow("test/submod", "main")); !ok {
		t.Fatalf("Branches popup missing tracked submodule row %q", repoRow("test/submod", "main"))
	}
	for _, excluded := range []string{"test/sub1", "test/sub2"} {
		if _, ok := h.findPageHit(repoRow(excluded, "main")); ok {
			t.Fatalf("Branches popup unexpectedly lists %q", excluded)
		}
	}
	h.app.closeBranches()
	h.settle()

	// Git Log reference pane and Paths filter list tracked submodule, never sub1/sub2.
	h.app.layout.gitTab = gitTabLog
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.click(center(h.button(itemGit)))
	}
	h.settleUntil("parent log and nested references", func() bool {
		return !p.log.loading && len(p.log.graph.Rows) > 0 && p.nested.references != nil
	})
	if !slices.Contains(p.nested.others, "test/submod") {
		t.Fatalf("Git Log others = %v, want test/submod", p.nested.others)
	}
	for _, excluded := range []string{"test/sub1", "test/sub2"} {
		if slices.Contains(p.nested.others, excluded) {
			t.Fatalf("Git Log others unexpectedly contains %q: %v", excluded, p.nested.others)
		}
	}
}

// Manually excluding a directory via directory exclusions must re-discover repositories and
// remove sub-repos under it from Commit, Branches, and Git Log; cancelling the exclusion must
// bring them back. Pre-existing stored exclusions must also apply even if indexing finishes after
// initial Git status discovery.
func TestWorkspaceDirectoryExclusionAndCancellationRefreshRepositories(t *testing.T) {
	parent := newWorkspaceFolder(t, "test/sub1", "test/sub2", "visible")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	h.settleUntil("indexing loaded", func() bool { return p.indexing.loaded })

	if got := nestedRepoIDs(p); !slices.Equal(got, []string{"visible", "test/sub1", "test/sub2"}) {
		t.Fatalf("initial nested repos = %v, want [visible test/sub1 test/sub2]", got)
	}

	// Open Commit and Git Log so we observe live panel updates.
	h.click(center(h.button(itemCommit)))
	h.settle()
	h.app.layout.gitTab = gitTabLog
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.click(center(h.button(itemGit)))
	}
	h.settleUntil("initial log loaded", func() bool {
		return p.logRepoID() == "visible" && !p.log.loading && len(p.log.graph.Rows) > 0
	})

	// Exclude "test": test/sub1 and test/sub2 must disappear from nested repos, Commit, Branches, and Git Log.
	h.app.excludeFromSearch(p, "test", false)
	h.settleUntil("excluded test/sub1 and test/sub2 removed from repositories", func() bool {
		return p.indexing.status.ExcludedDirectories["test"] == "manual" &&
			slices.Equal(nestedRepoIDs(p), []string{"visible"}) &&
			p.nested.grouped &&
			len(p.nested.groups.Groups) == 1 &&
			p.logRepoID() == "visible" &&
			!p.log.loading
	})
	if h.shows("sub1.txt") || h.shows("sub2.txt") {
		t.Fatal("Commit panel still shows files from excluded test/sub1 or test/sub2")
	}
	if !h.shows("visible.txt") {
		t.Fatal("Commit panel lost visible.txt after excluding test")
	}
	if !h.shows("initial visible") {
		t.Fatal("Git Log does not show visible repository after excluding test")
	}
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	lang := h.app.language()
	repoRow := func(name, branch string) string {
		return i18n.SharedFormat(lang, "desktop.branch.repositoryPanel", map[string]string{"repository": name, "branch": branch})
	}
	if _, ok := h.findPageHit(repoRow("test/sub1", "main")); ok {
		t.Fatal("Branches popup still lists excluded test/sub1")
	}
	h.app.closeBranches()
	h.settle()

	// Cancel exclusion on "test": test/sub1 and test/sub2 must reappear.
	h.app.excludeFromSearch(p, "test", true)
	h.settleUntil("restored test/sub1 and test/sub2 after cancelling exclusion", func() bool {
		_, stillExcluded := p.indexing.status.ExcludedDirectories["test"]
		return !stillExcluded &&
			slices.Equal(nestedRepoIDs(p), []string{"visible", "test/sub1", "test/sub2"}) &&
			p.nested.grouped &&
			len(p.nested.groups.Groups) == 3 &&
			slices.Contains(p.nested.others, "test/sub1") &&
			slices.Contains(p.nested.others, "test/sub2")
	})
	if h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.click(center(h.button(itemGit)))
		h.settle()
	}
	if !h.shows("sub1.txt") || !h.shows("sub2.txt") {
		t.Fatal("Commit panel did not restore sub1.txt/sub2.txt after cancelling exclusion")
	}

	// Reopening with pre-stored exclusion must also converge with excluded sub-repos pruned.
	h2 := newHarnessWithOptions(t, Options{Kernel: &gitKernel{Client: core.NewClient()}, Store: h.store, Languages: []string{"zh-Hans"}})
	if err := h2.store.Save(directoryRulesName(parent), directoryRulesFile{
		Root:              parent,
		Rules:             json.RawMessage(`{"marks":{"test":"excluded"}}`),
		CustomTypesSeeded: true,
	}); err != nil {
		t.Fatal(err)
	}
	p2 := h2.openWorkspaceFolder(parent)
	h2.settleUntil("cold open with stored exclusion converged", func() bool {
		return p2.indexing.loaded &&
			p2.indexing.status.ExcludedDirectories["test"] == "manual" &&
			slices.Equal(nestedRepoIDs(p2), []string{"visible"}) &&
			p2.nested.grouped
	})
}

// Toggling the GitIgnore indexing setting or modifying .gitignore must refresh repository discovery.
func TestWorkspaceGitIgnoreToggleAndFileChangeRefreshRepositories(t *testing.T) {
	requireTestGit(t)
	parent := t.TempDir()
	initNestedTestRepo(t, parent, "parent.txt", "initial parent")
	initNestedTestRepo(t, filepath.Join(parent, "test", "sub1"), "sub1.txt", "initial sub1")
	initNestedTestRepo(t, filepath.Join(parent, "visible"), "visible.txt", "initial visible")
	gitignorePath := filepath.Join(parent, ".gitignore")
	if err := os.WriteFile(gitignorePath, []byte("test/\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	h.app.delays = logDelays{}
	h.open(parent)
	p := h.app.project
	h.settleUntil("indexing loaded with gitignore pruning test/sub1", func() bool {
		return p.git.isRepository() && p.indexing.loaded && slices.Equal(nestedRepoIDs(p), []string{"visible"}) && p.nested.grouped
	})

	// 1. Disabling GitIgnore indexing brings test/sub1 into repositories.
	h.app.setGitIgnoreIndexing(p, false)
	h.settleUntil("test/sub1 discovered when GitIgnore indexing disabled", func() bool {
		return !p.indexing.gitIgnore &&
			slices.Equal(nestedRepoIDs(p), []string{"visible", "test/sub1"}) &&
			p.nested.grouped
	})

	// 2. Re-enabling GitIgnore indexing prunes test/sub1 again.
	h.app.setGitIgnoreIndexing(p, true)
	h.settleUntil("test/sub1 pruned when GitIgnore indexing re-enabled", func() bool {
		return p.indexing.gitIgnore &&
			slices.Equal(nestedRepoIDs(p), []string{"visible"}) &&
			p.nested.grouped
	})

	// 3. Editing and saving .gitignore to remove test/ refreshes repository discovery.
	h.app.openFile(p, gitignorePath)
	h.settle()
	doc := p.docs.byPath(gitignorePath)
	if doc == nil {
		t.Fatalf("failed to open .gitignore: %q", h.app.notice)
	}
	if err := doc.view.ApplyEdits([]editorview.TextEdit{{
		Range: editorview.Range{Start: 0, End: doc.view.TextSnapshot().Len()},
		Text:  "# empty\n",
	}}); err != nil {
		t.Fatal(err)
	}
	h.app.saveDocument(p, doc.id)
	h.settleUntil("test/sub1 discovered after saving .gitignore without test/", func() bool {
		return slices.Equal(nestedRepoIDs(p), []string{"visible", "test/sub1"}) && p.nested.grouped
	})

	// 4. External watch notification for .gitignore with test/ restored prunes test/sub1 again.
	if err := os.WriteFile(gitignorePath, []byte("test/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	slot := &documentWatch{}
	slot.finish(&batchSearchWatch{names: []string{".gitignore"}}, nil)
	slot.state()
	replaceSearchWatchForTest(p, slot)
	p.search.watchReady, p.search.watchAvailable = true, true
	h.app.drainProjectSearchWatch(p, slot)
	h.settleUntil("test/sub1 pruned after .gitignore watch event", func() bool {
		return slices.Equal(nestedRepoIDs(p), []string{"visible"}) && p.nested.grouped
	})
}

// Updating the shared directory rules file refreshes repository discovery, while safe mode keeps
// repository discovery disabled even after indexing configuration finishes.
func TestWorkspaceSharedRulesChangeAndSafeModeGuard(t *testing.T) {
	parent := newWorkspaceFolder(t, "test/sub1", "visible")
	sharedDir := filepath.Join(parent, ".lithe")
	if err := os.MkdirAll(sharedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sharedFile := filepath.Join(sharedDir, "directories.json")
	if err := os.WriteFile(sharedFile, []byte(`{"schemaVersion":1,"rules":{"marks":{}}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	if err := h.store.Save(directoryRulesName(parent), directoryRulesFile{
		Root:                parent,
		Rules:               core.EmptyDirectoryRules(),
		SharedConfigEnabled: true,
		SharedConfigPath:    defaultSharedDirectoryRulesPath,
		CustomTypesSeeded:   true,
	}); err != nil {
		t.Fatal(err)
	}
	p := h.openWorkspaceFolder(parent)
	h.settleUntil("indexing loaded with shared config", func() bool {
		return p.indexing.loaded && slices.Equal(nestedRepoIDs(p), []string{"visible", "test/sub1"}) && p.nested.grouped
	})

	if err := os.WriteFile(sharedFile, []byte(`{"schemaVersion":1,"rules":{"marks":{"test":"excluded"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	slot := &documentWatch{}
	slot.finish(&batchSearchWatch{names: []string{".lithe/directories.json"}}, nil)
	slot.state()
	replaceSearchWatchForTest(p, slot)
	p.search.watchReady, p.search.watchAvailable = true, true
	h.app.drainProjectSearchWatch(p, slot)
	h.settleUntil("test/sub1 pruned after shared directory rules change", func() bool {
		return p.indexing.status.ExcludedDirectories["test"] == "manual" &&
			slices.Equal(nestedRepoIDs(p), []string{"visible"}) &&
			p.nested.grouped
	})

	// Deleting or renaming the whole .lithe directory may report only ".lithe"; shared rules
	// should still reload and clear stale manual exclusions.
	if err := os.RemoveAll(sharedDir); err != nil {
		t.Fatal(err)
	}
	removeSlot := &documentWatch{}
	removeSlot.finish(&batchSearchWatch{names: []string{".lithe"}}, nil)
	removeSlot.state()
	replaceSearchWatchForTest(p, removeSlot)
	h.app.drainProjectSearchWatch(p, removeSlot)
	h.settleUntil("test/sub1 restored after .lithe directory removal event", func() bool {
		return p.indexing.status.ExcludedDirectories["test"] == "" &&
			slices.Equal(nestedRepoIDs(p), []string{"visible", "test/sub1"}) &&
			p.nested.grouped
	})

	// Opening an untrusted workspace installs indexing without running Git repository discovery.
	hSafe := newHarness(t, &gitKernel{Client: core.NewClient()})
	hSafe.app.openProjectWithTrust(parent, false)
	hSafe.settleUntil("untrusted indexing loaded", func() bool {
		return hSafe.app.project != nil && hSafe.app.project.indexing.loaded
	})
	if got := hSafe.app.project.nested.repos; len(got) != 0 {
		t.Fatalf("safe mode discovered nested repositories %v, want none", got)
	}
}

func TestWorkspaceLogDropsFileHistoryOutsideItsRepository(t *testing.T) {
	root := newWorkspaceFolder(t, "alpha", "beta")
	for _, repo := range []string{"alpha", "beta"} {
		checkout := filepath.Join(root, repo)
		commitHistoryFile(t, checkout, "config.go", "package "+repo+"\n", "config in "+repo)
		commitHistoryFile(t, checkout, "config.go.bak", "backup\n", "backup in "+repo)
	}
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openWorkspaceFolder(root)
	alpha, beta := repositoryID(t, p, "alpha"), repositoryID(t, p, "beta")
	g := h.app.text.Git

	h.app.showFileHistory(p, alpha, "config.go")
	h.wantHistorySubjects(p, "config in alpha")
	h.openHistoryPaths()
	h.clickNamed("beta")
	h.wantHistorySubjects(p, "backup in beta", "config in beta", "initial beta")
	if p.logRepoID() != beta || p.log.path != "" {
		t.Fatalf("the log walked %q with Paths %q, want beta without Paths", p.logRepoID(), p.log.path)
	}

	h.app.showFileHistory(p, beta, "config.go")
	h.wantHistorySubjects(p, "config in beta")
	h.openHistoryPaths()
	h.clickNamed(h.shared("desktop.nested.rootsAll"))
	h.waitForFileHistory(p)
	if !p.walksSeveral() || p.log.path != "" || len(p.log.graph.Rows) != 6 {
		t.Fatalf("combined history retained the file scope: merged %t, path %q, rows %d", p.walksSeveral(), p.log.path, len(p.log.graph.Rows))
	}
	h.clickNamed(g.Cancel)

	h.openHistoryPaths()
	h.typeInto(g.PathTitle, func() { h.app.logView.pathField.SetText("") }, "CONFIG")
	h.clickNamed(g.Apply)
	h.openHistoryPaths()
	h.clickNamed("alpha")
	h.wantHistorySubjects(p, "backup in alpha", "config in alpha")
	if p.logRepoID() != alpha || p.log.path != "CONFIG" {
		t.Fatalf("the log walked %q with Paths %q, want alpha with the manual query", p.logRepoID(), p.log.path)
	}
}
