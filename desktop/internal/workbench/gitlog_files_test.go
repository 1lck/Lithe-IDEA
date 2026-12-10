package workbench

import (
	"context"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// openLogFiles opens a repository whose last commit changes two files in src and one at the
// top, shows the Git log with that commit selected, and waits for its changed files.
func (h *harness) openLogFiles(t *testing.T) (*project, string, string) {
	t.Helper()
	return h.openLogFilesWith(t, "src/a.txt", "src/b.txt", "top.txt")
}

// openLogFilesWith opens a repository whose last commit adds names, which are in src or at
// the top, shows the Git log with that commit selected, and waits for its changed files.
func (h *harness) openLogFilesWith(t *testing.T, names ...string) (*project, string, string) {
	t.Helper()
	dir := newTestRepository(t)
	initial := gitRun(t, dir, "rev-parse", "HEAD")
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, append([]string{"add"}, names...)...)
	gitRun(t, dir, "commit", "-m", "files")
	head := gitRun(t, dir, "rev-parse", "HEAD")
	h.app.delays = logDelays{}
	h.open(dir)
	h.app.reduceChrome(core.SetChromeOpen(itemGit, true))
	h.settleChain()
	p := h.app.project
	if p == nil || !p.git.isRepository() {
		t.Fatalf("the project is not a loaded repository: %+v", p)
	}
	h.app.layout.gitTab = gitTabLog
	h.settle()
	if !p.log.started {
		h.click(center(h.button(itemGit)))
		h.settle()
	}
	h.app.selectCommit(p, head)
	h.settle()
	h.settle()
	if p.log.filesState != logFilesReady || len(p.log.files) != len(names) {
		t.Fatalf("files %v of %q: %+v", p.log.filesState, head, p.log.files)
	}
	return p, head, initial
}

// logFileShown says the last frame drew a row of the changed files labelled label. The pane
// is short in the test window, so a row it drew can be scrolled out of the hits.
func (h *harness) logFileShown(label string) bool {
	for _, row := range h.app.logView.fileRows {
		if row.label == label {
			return true
		}
	}
	return false
}

// logFileArrow is the hit of the arrow of the folder row labelled label.
func (h *harness) logFileArrow(label string) (gfx.Hit, bool) {
	for _, name := range []string{"native.collapseDirectory", "native.expandDirectory"} {
		if hit, ok := h.findPageHit(i18n.Shared(h.app.language(), name) + " " + label); ok {
			return hit, true
		}
	}
	return gfx.Hit{}, false
}

// logFileHit is the hit of the changed file or folder row labelled label, and false when the
// frame did not declare it in view.
func (h *harness) logFileHit(label string) (gfx.Hit, bool) {
	return h.findPageHit(label)
}

func TestLogChangedFilesFoldersCollapse(t *testing.T) {
	h := newHarness(t, gitKernel{core.NewClient()})
	p, _, initial := h.openLogFiles(t)
	if _, ok := h.logFileHit("src"); !ok {
		t.Fatal("no row for the src folder")
	}
	if arrow, ok := h.logFileArrow("src"); !ok || !arrow.Expandable || !arrow.Expanded {
		t.Fatalf("src folder arrow %+v declared %v", arrow, ok)
	}
	for _, name := range []string{"src/a.txt", "src/b.txt", "top.txt"} {
		if !h.logFileShown(name) {
			t.Fatalf("no row for %s", name)
		}
	}
	file, _ := h.logFileHit("src/a.txt")
	h.click(center(file.Bounds))
	if h.app.logView.file != "src/a.txt" {
		t.Fatalf("selected file %q", h.app.logView.file)
	}

	arrow, _ := h.logFileArrow("src")
	h.click(center(arrow.Bounds))
	if !p.log.closedFolders["src"] {
		t.Fatalf("src is not closed: %v", p.log.closedFolders)
	}
	if h.logFileShown("src/a.txt") || h.logFileShown("src/b.txt") {
		t.Fatal("a closed folder still shows its files")
	}
	if !h.logFileShown("top.txt") {
		t.Fatal("closing src hid a file at the top")
	}
	if v := &h.app.logView; v.file != "" || v.folder != "src" {
		t.Fatalf("closing over the selected file selected file %q folder %q", v.file, v.folder)
	}

	// The keyboard opens the folder again and steps into it.
	folder, ok := h.logFileHit("src")
	if !ok {
		t.Fatal("the closed src folder has no row")
	}
	h.click(center(folder.Bounds))
	right := func() {
		if err := h.driver.Key(gfx.KeyRight, 0); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	right()
	if p.log.closedFolders["src"] {
		t.Fatal("Right did not open the folder")
	}
	right()
	if path := h.app.logView.file; path != "src/a.txt" && path != "src/b.txt" {
		t.Fatalf("Right on an open folder selected %q", path)
	}

	// Another commit starts with every folder open.
	arrow, _ = h.logFileArrow("src")
	h.click(center(arrow.Bounds))
	h.app.selectCommit(p, initial)
	h.settle()
	h.settle()
	if len(p.log.closedFolders) != 0 {
		t.Fatalf("a new commit kept the closed folders %v", p.log.closedFolders)
	}
}

// The changed-file lists group through Core: the top first, as "", then each folder before
// its subfolders, folders and files in the project tree's natural order.
func TestGroupLogFilesUsesCoreNaturalOrder(t *testing.T) {
	paths := []string{"b/x.go", "a.go", "b/c/y.go", "b/a.go", "v0.1.12/n", "v0.1.4/n", "file10.go", "file2.go"}
	got, err := groupLogFiles(context.Background(), core.NewClient(), paths)
	if err != nil {
		t.Fatal(err)
	}
	want := []logFolder{
		{dir: "", files: []int{1, 7, 6}},
		{dir: "b", files: []int{3, 0}},
		{dir: "b/c", files: []int{2}},
		{dir: "v0.1.4", files: []int{5}},
		{dir: "v0.1.12", files: []int{4}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("folders %+v, want %+v", got, want)
	}
	if !got[1].holds("b/a.go", func(i int) string { return paths[i] }) || got[1].holds("b/c/y.go", func(i int) string { return paths[i] }) {
		t.Fatalf("folder b holds %v", got[1].files)
	}
}

// logFileLabel is the label the last frame drew for a changed file or folder named name, over
// the splitter that ends the changed files. A name scrolled sideways starts left of the pane.
func (h *harness) logFileLabel(name string) (app.Label, bool) {
	bottom := h.logFilesSplit().Y
	for _, label := range h.driver.Snapshot().Labels {
		if label.Value == name && label.Bounds.Y < bottom {
			return label, true
		}
	}
	return app.Label{}, false
}

func TestLogChangedFilesScrollSideways(t *testing.T) {
	h := newHarness(t, gitKernel{core.NewClient()})
	long := "src/" + strings.Repeat("n", 160) + ".txt"
	p, _, initial := h.openLogFilesWith(t, long, "top.txt")
	h.settle()
	v := &h.app.logView
	left := h.logDetailsSplit().Right()
	right := left + v.detailWidth
	if v.files.RowWidth <= v.detailWidth {
		t.Fatalf("a name %v wide fits a list %v wide", v.files.RowWidth, v.detailWidth)
	}
	label, ok := h.logFileLabel(path.Base(long))
	if !ok || label.Bounds.Right() <= right {
		t.Fatalf("the long name is cut short: label %+v drawn %v, list ends at %v", label, ok, right)
	}
	if label.Bounds.Right()-left > v.files.RowWidth {
		t.Fatalf("the name ends at %v, past the measured width %v", label.Bounds.Right()-left, v.files.RowWidth)
	}

	row, ok := h.logFileHit(long)
	if !ok {
		t.Fatal("the long name's row is not shown")
	}
	at := center(row.Bounds)
	if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaX: 10000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if v.files.ScrollX() <= 0 {
		t.Fatalf("offset %v after scrolling to the end", v.files.ScrollX())
	}
	if label, ok = h.logFileLabel(path.Base(long)); !ok || label.Bounds.Right() > right+1 {
		t.Fatalf("scrolled to the end, the name ends at %v past the list's %v", label.Bounds.Right(), right)
	}

	// An up and down swipe is the list's vertical scroll, not a sideways one.
	before := v.files.ScrollX()
	if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaX: -2, DeltaY: 30, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if v.files.ScrollX() != before {
		t.Fatalf("an up and down swipe moved the list sideways to %v", v.files.ScrollX())
	}

	// Another commit starts at the left.
	h.app.selectCommit(p, initial)
	h.settle()
	h.settle()
	if v.files.ScrollX() != 0 {
		t.Fatalf("another commit kept the offset %v", v.files.ScrollX())
	}
}

func TestLogChangedFileCompareAndHistory(t *testing.T) {
	h := newHarness(t, gitKernel{core.NewClient()})
	p, head, _ := h.openLogFiles(t)
	g := h.app.text.Git
	if hit, ok := h.findPageHit(g.CompareChanges); ok && !hit.Disabled {
		t.Fatal("Compare is on with no file selected")
	}
	file, _ := h.logFileHit("top.txt")
	h.click(center(file.Bounds))
	h.clickNamed(g.CompareChanges)
	if len(p.diffs.list) != 1 {
		t.Fatalf("compare opened %d Diff tabs, want 1", len(p.diffs.list))
	}
	d := p.diffs.list[0]
	h.await("the commit's diff", func() bool { return !d.loading })
	if d.commit != head || d.change.Path != "top.txt" || d.err != "" || d.file == nil || !d.readOnly() {
		t.Fatalf("compare opened %+v", d)
	}
	if g := p.terms.bench.GroupOf(diffMember(d.id)); g == nil || g.Selected != diffMember(d.id) {
		t.Fatalf("the commit's diff is not the selected tab of an editor group: %+v", g)
	}
	if len(d.files) != 3 {
		t.Fatalf("the commit's diff steps through %d files, want the commit's 3", len(d.files))
	}
	if d.plan != nil {
		t.Fatal("a commit's change offers blocks to stage")
	}
	added := false
	for _, line := range d.file.Lines {
		added = added || (line.LineType == "added" && strings.Contains(line.Content, "top.txt"))
	}
	if !added {
		t.Fatalf("the diff does not add the file's line: %+v", d.file.Lines)
	}
	h.app.closeDiffTab(p, d.id)
	h.settle()

	h.clickNamed(g.FileHistory)
	h.settle()
	if p.log.path != "top.txt" || h.app.logView.pathField.Text() != "top.txt" {
		t.Fatalf("history filtered by %q, field %q", p.log.path, h.app.logView.pathField.Text())
	}
}

// heldCommitFiles is a kernel whose GitCommitFiles waits for its context to end and then tells
// which commit's read ended.
type heldCommitFiles struct {
	Kernel
	ended chan string
}

func (k heldCommitFiles) GitCommitFiles(ctx context.Context, _, commit string) ([]core.GitCommitFile, error) {
	<-ctx.Done()
	k.ended <- commit
	return nil, ctx.Err()
}

// A newer selection cancels the Git read of the commit it replaces, which would otherwise run
// on, showing as running in the Git console, for an answer nothing reads.
func TestLogSelectionCancelsTheReadOfTheCommitItReplaces(t *testing.T) {
	h := newHarness(t, gitKernel{core.NewClient()})
	p, head, initial := h.openLogFiles(t)
	held := heldCommitFiles{Kernel: h.app.kernel, ended: make(chan string, 2)}
	h.app.kernel = held
	const bound = 10 * time.Second
	wait := func(want string) {
		t.Helper()
		select {
		case got := <-held.ended:
			if got != want {
				t.Fatalf("the read of %q ended, want the read of %q", got, want)
			}
		case <-time.After(bound):
			t.Fatalf("the read of %q still runs %v after another selection replaced it", want, bound)
		}
	}
	h.app.selectCommit(p, initial)
	h.app.selectCommit(p, head)
	wait(initial)
	h.app.selectCommit(p, "")
	wait(head)
}

func makeFileHistoryRepository(t *testing.T) string {
	t.Helper()
	root := newTestRepository(t)
	commitHistoryFile(t, root, "config.go", "package sample\n", "create config")
	commitHistoryFile(t, root, "config.go.bak", "backup\n", "backup only")
	commitHistoryFile(t, root, "other/config.go", "package other\n", "other directory")
	commitHistoryFile(t, root, "config.go", "package sample\n\nconst enabled = true\n", "update config")
	return root
}

func commitHistoryFile(t *testing.T, root, name, content, subject string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "--literal-pathspecs", "add", "--", name)
	gitRun(t, root, "commit", "-m", subject)
}

func (h *harness) openHistoryMenu() {
	h.t.Helper()
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	h.popupClick(h.shared("desktop.files.showHistory"))
}

func (h *harness) waitForFileHistory(p *project) {
	h.t.Helper()
	h.settleUntil("the history projection", func() bool {
		return p.log.started && !p.log.loading && p.log.projStop == nil
	})
	if p.log.err != nil || p.log.projFailed {
		h.t.Fatalf("the Git Log failed: load %v, projection %v", p.log.err, p.log.projFailed)
	}
}

func (h *harness) wantHistorySubjects(p *project, subjects ...string) {
	h.t.Helper()
	h.waitForFileHistory(p)
	got := make([]string, 0, len(p.log.graph.Rows))
	for _, row := range p.log.graph.Rows {
		commit, ok := p.log.commit(row.CommitHash)
		if !ok {
			h.t.Fatalf("the projected row refers to an unloaded commit %q", row.CommitHash)
		}
		got = append(got, commit.Subject)
	}
	if !slices.Equal(got, subjects) {
		h.t.Fatalf("visible history = %q, want %q", got, subjects)
	}
}

func (h *harness) openHistoryPaths() {
	h.t.Helper()
	g := h.app.text.Git
	label := g.FilterPaths
	if value := h.app.project.log.path; value != "" {
		label = g.FilterValue(label, value)
	}
	h.click(center(h.hitLabeled(label)))
}

func TestGitLogFileHistoryKeepsOnlyExactPath(t *testing.T) {
	root := makeFileHistoryRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	h.app.delays = logDelays{}
	p := h.openTree(t, root)
	h.rightClickAt(h.treeRowHit("config.go").Bounds)
	h.openHistoryMenu()
	h.wantHistorySubjects(p, "update config", "create config")
	if h.app.logView.pathField.Text() != "config.go" {
		t.Fatal("file history did not prefill Paths")
	}

	h.app.refreshLog(p)
	h.wantHistorySubjects(p, "update config", "create config")
	h.app.setLogReference(p, "refs/heads/main", "main")
	h.wantHistorySubjects(p, "update config", "create config")

	g := h.app.text.Git
	h.openHistoryPaths()
	h.clickNamed(g.Apply)
	h.wantHistorySubjects(p, "update config", "other directory", "backup only", "create config")
	h.openHistoryPaths()
	h.typeInto(g.PathTitle, func() { h.app.logView.pathField.SetText("") }, "CONFIG")
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.wantHistorySubjects(p, "update config", "other directory", "backup only", "create config")
	h.openHistoryPaths()
	h.clickNamed(g.Clear)
	h.wantHistorySubjects(p, "update config", "other directory", "backup only", "create config", "initial")

	h.rightClickAt(h.treeRowHit("config.go").Bounds)
	h.openHistoryMenu()
	h.wantHistorySubjects(p, "update config", "create config")

	// Jumping to a commit excluded by file history releases the path scope.
	backup := gitRun(t, root, "rev-parse", "HEAD~2")
	h.app.showCommitInGitLog(p, backup)
	h.wantHistorySubjects(p, "update config", "other directory", "backup only", "create config", "initial")
	if p.log.selected != backup || h.app.logView.pathField.Text() != "" {
		t.Fatal("the jump did not select the hidden commit and clear Paths")
	}

	full := filepath.Join(root, "config.go")
	h.app.openFile(p, full)
	h.settleUntil("the open configuration file", func() bool { return p.docs.byPath(full) != nil })
	h.rightClickAt(h.tabHit("config.go"))
	h.openHistoryMenu()
	h.wantHistorySubjects(p, "update config", "create config")
	if p.log.selected != "" || p.log.filesState != logFilesIdle {
		t.Fatal("file history still shows details for the excluded backup commit")
	}

	h.openHistoryPaths()
	h.clickNamed(g.Apply)
	h.wantHistorySubjects(p, "update config", "other directory", "backup only", "create config")
	h.settleUntil("the editor body", func() bool { return editorRect(h, p.docs.byPath(full)).Width > 0 })
	h.rightClickAt(editorRect(h, p.docs.byPath(full)))
	h.openHistoryMenu()
	h.wantHistorySubjects(p, "update config", "create config")
}

func TestGitLogFileHistoryKeepsQuotedPathsDistinct(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows cannot create file names containing literal double quotes or backslashes")
	}
	root := newTestRepository(t)
	const lead = "\"lead.txt"
	commitHistoryFile(t, root, lead, "first\n", "leading quote")
	display := gitRun(t, root, "-c", "core.quotepath=false", "show", "--format=", "--name-only", "HEAD")
	if display == lead {
		t.Fatal("Git did not quote the fixture's display path")
	}
	cases := []struct{ file, subject string }{
		{lead, "leading quote"},
		{display, "literal display spelling"},
		{"in\"side.txt", "embedded quote"},
		{"tail\\", "trailing backslash"},
	}
	for _, tc := range cases[1:] {
		commitHistoryFile(t, root, tc.file, tc.subject+"\n", tc.subject)
	}
	h := newHarness(t, gitKernel{core.NewClient()})
	h.app.delays = logDelays{}
	p := h.openTree(t, root)
	for _, tc := range cases {
		h.rightClickAt(h.treeRowHit(tc.file).Bounds)
		h.openHistoryMenu()
		h.wantHistorySubjects(p, tc.subject)
	}
}

func TestGitLogFileHistorySkipsUnidentifiedPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating invalid UTF-8 argument bytes for the Git index requires Unix")
	}
	root := newTestRepository(t)
	const name = "replacement-\uFFFD.txt"
	const invalid = "replacement-\xff.txt"
	blob := gitRun(t, root, "rev-parse", "HEAD:changed.txt")
	gitRun(t, root, "update-index", "--add", "--cacheinfo", "100644,"+blob+","+invalid)
	gitRun(t, root, "commit", "-m", "unidentified name")
	commitHistoryFile(t, root, name, "valid UTF-8\n", "valid replacement name")
	gitRun(t, root, "update-index", "--force-remove", "--", name, invalid)
	gitRun(t, root, "commit", "-m", "remove both names")

	commitHistoryFile(t, root, name, "restored name\n", "restore valid name")
	h := newHarness(t, gitKernel{core.NewClient()})
	h.app.delays = logDelays{}
	p := h.openTree(t, root)
	h.rightClickAt(h.treeRowHit(name).Bounds)
	h.openHistoryMenu()
	h.wantHistorySubjects(p, "restore valid name", "remove both names", "valid replacement name")

	h.openHistoryPaths()
	h.clickNamed(h.app.text.Git.Apply)
	h.wantHistorySubjects(p, "restore valid name", "remove both names", "valid replacement name", "unidentified name")

	h.clickNamed("remove both names")
	h.settleUntil("both changed-file rows", func() bool { return p.log.filesState == logFilesReady })
	files := p.log.files
	if len(files) != 2 || files[0].Path != name || files[1].Path != name {
		t.Fatalf("the two Git paths did not share the display name %q: %+v", name, files)
	}
}

func TestGitLogFileHistoryUsesGitCase(t *testing.T) {
	root := newTestRepository(t)
	commitHistoryFile(t, root, "config.go", "package sample\n", "lowercase name")
	// Stage the alternate spelling without requiring a case-sensitive filesystem.
	blob := gitRun(t, root, "rev-parse", "HEAD:changed.txt")
	gitRun(t, root, "-c", "core.ignorecase=false", "update-index", "--add", "--cacheinfo", "100644,"+blob+",CONFIG.go")
	gitRun(t, root, "commit", "-m", "uppercase name")

	h := newHarness(t, gitKernel{core.NewClient()})
	h.app.delays = logDelays{}
	p := h.openTree(t, root)
	h.rightClickAt(h.treeRowHit("config.go").Bounds)
	h.openHistoryMenu()
	h.wantHistorySubjects(p, "lowercase name")
	h.openHistoryPaths()
	h.clickNamed(h.app.text.Git.Apply)
	h.wantHistorySubjects(p, "uppercase name", "lowercase name")
}

func TestGitLogFileHistoryFromRepositorySubdirectory(t *testing.T) {
	root := newTestRepository(t)
	commitHistoryFile(t, root, "sub/config.go", "package sample\n", "config in subdirectory")
	commitHistoryFile(t, root, "sub/config.go.bak", "backup\n", "backup in subdirectory")
	gitRun(t, root, "config", "diff.relative", "true")

	h := newHarness(t, gitKernel{core.NewClient()})
	folder := filepath.Join(root, "sub")
	p := h.openLog(t, folder)
	g := h.app.text.Git
	h.openHistoryPaths()
	h.typeInto(g.PathTitle, func() { h.app.logView.pathField.SetText("") }, "config.go")
	h.clickNamed(g.Apply)
	h.wantHistorySubjects(p, "backup in subdirectory", "config in subdirectory")

	h.rightClickAt(h.treeRowHit("config.go").Bounds)
	h.openHistoryMenu()
	h.wantHistorySubjects(p, "config in subdirectory")

	h.openHistoryPaths()
	h.clickNamed(g.Apply)
	h.wantHistorySubjects(p) // The manual value is now "sub/config.go"; Git displays "config.go".
}

func TestLogChangedFileHistoryKeepsSubdirectoryPaths(t *testing.T) {
	for _, tc := range []struct {
		relative string
		display  string
		files    []string
	}{
		{relative: "false", display: "sub/config.go", files: []string{"config.go", "sub/config.go"}},
		{relative: "true", display: "config.go", files: []string{"config.go"}},
	} {
		t.Run(tc.relative, func(t *testing.T) {
			root := newTestRepository(t)
			commitHistoryFile(t, root, "sub/config.go", "package child\n", "create sub config")
			commitHistoryFile(t, root, "config.go", "package sample\n", "only root config")
			commitHistoryFile(t, root, "sub/config.go.bak", "backup\n", "only sub backup")
			for _, name := range []string{"config.go", "sub/config.go"} {
				full := filepath.Join(root, filepath.FromSlash(name))
				if err := os.WriteFile(full, []byte("package sample\n\nconst enabled = true\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			gitRun(t, root, "add", "--", "config.go", "sub/config.go")
			gitRun(t, root, "commit", "-m", "update both config files")
			gitRun(t, root, "config", "diff.relative", tc.relative)

			h := newHarness(t, gitKernel{core.NewClient()})
			p := h.openLog(t, filepath.Join(root, "sub"))
			h.app.setLogReference(p, "refs/heads/main", "main")
			h.waitForFileHistory(p)
			repoID, reference := p.logRepoID(), p.log.reference
			h.rightClickAt(h.treeRowHit("config.go").Bounds)
			h.openHistoryMenu()
			h.wantHistorySubjects(p, "update both config files", "create sub config")

			h.clickNamed("update both config files")
			h.settleUntil("the selected commit files", func() bool { return p.log.filesState == logFilesReady })
			var paths []string
			for _, file := range p.log.files {
				paths = append(paths, file.Path)
			}
			if !slices.Equal(paths, tc.files) {
				t.Fatalf("the details displayed %q, want %q", paths, tc.files)
			}
			h.clickNamed(tc.display)
			clock := h.app.text.Git.FileHistory
			if h.pageHit(clock).Disabled {
				t.Fatalf("the clock is disabled for display path %q", tc.display)
			}
			h.clickNamed(clock)
			h.wantHistorySubjects(p, "update both config files", "only sub backup", "create sub config")
			if p.walksSeveral() || p.logRepoID() != repoID || p.log.reference != reference {
				t.Fatalf("history changed scope to repository %q and ref %q, want %q and %q", p.logRepoID(), p.log.reference, repoID, reference)
			}
			if p.log.path != tc.display || h.app.logView.pathField.Text() != tc.display {
				t.Fatalf("history used Paths %q (field %q), want display path %q", p.log.path, h.app.logView.pathField.Text(), tc.display)
			}
		})
	}
}

func TestGitLogFileHistoryContinuesFromAnEmptyPage(t *testing.T) {
	root := newTestRepository(t)
	commitHistoryFile(t, root, "config.go", "package sample\n", "config is on the next page")
	commitHistoryFile(t, root, "config.go.bak", "backup\n", "backup is on the first page")
	kernel := &filteredLogPagingKernel{gitKernel: gitKernel{core.NewClient()}}
	h := newHarness(t, kernel)
	h.app.delays = logDelays{}
	p := h.openTree(t, root)
	h.rightClickAt(h.treeRowHit("config.go").Bounds)
	h.openHistoryMenu()
	h.wantHistorySubjects(p)
	if got := kernel.continuations.Load(); got != 0 {
		t.Fatalf("the first page fetched %d continuation pages", got)
	}
	h.clickNamed(h.app.text.Git.LoadMore)
	h.wantHistorySubjects(p, "config is on the next page")
	if got := kernel.continuations.Load(); got != 1 {
		t.Fatalf("one click fetched %d continuation pages, want one", got)
	}
}

// A commit on another branch that moves the file away changes the exact path too, so file
// history over every reference lists it.
func TestGitLogFileHistoryListsRenamesAwayFromThePath(t *testing.T) {
	root := newTestRepository(t)
	commitHistoryFile(t, root, "config.go", "package sample\n", "create config")
	gitRun(t, root, "checkout", "-q", "-b", "archive")
	if err := os.MkdirAll(filepath.Join(root, "archive"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "mv", "config.go", "archive/config.go")
	gitRun(t, root, "commit", "-m", "move config away")
	gitRun(t, root, "checkout", "-q", "-")

	h := newHarness(t, gitKernel{core.NewClient()})
	h.app.delays = logDelays{}
	p := h.openTree(t, root)
	h.rightClickAt(h.treeRowHit("config.go").Bounds)
	h.openHistoryMenu()
	h.wantHistorySubjects(p, "move config away", "create config")
}

// After a case-only rename in the worktree that Git has not recorded, history follows the
// spelling Git still tracks.
func TestGitLogFileHistoryFollowsTheTrackedSpellingOfACaseRename(t *testing.T) {
	root := newTestRepository(t)
	commitHistoryFile(t, root, "config.go", "package sample\n", "create config")
	out, err := exec.Command("git", "-C", root, "config", "--get", "core.ignorecase").Output()
	if err != nil || strings.TrimSpace(string(out)) != "true" {
		t.Skip("the checkout is case sensitive")
	}
	if err := os.Rename(filepath.Join(root, "config.go"), filepath.Join(root, "Config.go")); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, gitKernel{core.NewClient()})
	h.app.delays = logDelays{}
	p := h.openTree(t, root)
	h.rightClickAt(h.treeRowHit("Config.go").Bounds)
	h.openHistoryMenu()
	h.wantHistorySubjects(p, "create config")
}
