package workbench

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

// newLayoutHarness makes a window whose preferences are in prefs, so a second window made on the
// same folder reads what the first remembered.
func newLayoutHarness(t *testing.T, prefs string) *harness {
	t.Helper()
	if err := os.WriteFile(filepath.Join(prefs, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return newHarnessWithOptions(t, Options{
		Kernel:    gitKernel{core.NewClient()},
		Store:     store.At(prefs),
		Languages: []string{"zh-Hans"},
	})
}

// savedLayout reads what the layout memory file holds.
func savedLayout(t *testing.T, prefs string) savedLayoutMemory {
	t.Helper()
	var saved savedLayoutMemory
	if _, err := store.At(prefs).Load(layoutMemoryFile, &saved); err != nil {
		t.Fatal(err)
	}
	return saved
}

func TestLayoutMemoryRestoresTreesWhenTheProjectReopens(t *testing.T) {
	dir := newTestRepository(t)
	for _, name := range []string{"a/b/inner.txt", "a/outer.txt", "c/other.txt"} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prefs := t.TempDir()

	h := newLayoutHarness(t, prefs)
	p := h.openLog(t, dir)
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	for _, path := range []string{"a", "a/b"} {
		var n *treeNode
		awaitDocumentState(t, h, func() bool { n = p.tree.find(path); return n != nil && treeIdle(p) })
		h.app.toggleFolder(p, n)
		h.settle()
	}
	var section logRefRow
	for _, r := range h.app.logView.refItems {
		if r.kind == logRefSection && r.open {
			section = r
			break
		}
	}
	if section.key == "" {
		t.Fatal("the reference pane shows no open section")
	}
	h.app.toggleLogRef(p, section, "")
	decorations := !p.log.decorations
	p.log.decorations = decorations
	h.settle()
	h.app.closeProject()
	h.settle()

	saved, ok := savedLayout(t, prefs).Projects[dir]
	if !ok {
		t.Fatalf("the layout memory keeps no state for %s", dir)
	}
	if got := fmt.Sprint(saved.Open[layoutTreeProject]); got != "[a a/b]" {
		t.Fatalf("saved open folders = %s, want [a a/b]", got)
	}

	again := newLayoutHarness(t, prefs)
	q := again.openLog(t, dir)
	awaitDocumentState(t, again, func() bool {
		n := q.tree.find("a/b")
		return n != nil && n.expanded && treeIdle(q)
	})
	if n := q.tree.find("a"); n == nil || !n.expanded {
		t.Fatal("the folder a did not open again")
	}
	if n := q.tree.find("c"); n == nil || n.expanded {
		t.Fatal("the folder c opened though it was closed")
	}
	if !q.log.collapsed[section.key] {
		t.Fatalf("the reference section %q did not stay closed", section.key)
	}
	if q.log.decorations != decorations {
		t.Fatalf("the log's decorations = %v, want %v", q.log.decorations, decorations)
	}
}

func TestLayoutMemoryKeepsResizedLogColumnsAndToolWindows(t *testing.T) {
	dir := newTestRepository(t)
	prefs := t.TempDir()

	h := newLayoutHarness(t, prefs)
	if err := h.driver.Resize(1400, 800); err != nil {
		t.Fatal(err)
	}
	h.openLog(t, dir)
	label := i18n.Shared(h.app.language(), "desktop.git.graph.resizeAuthorColumn")
	grip := h.pageHit(label).Bounds
	if got := h.app.logView.authorColumn(); got != logAuthorWidth {
		t.Fatalf("the author column starts %v wide, want %v", got, logAuthorWidth)
	}
	from := center(grip)
	h.drag(from, gfx.Point{X: from.X - 60, Y: from.Y})
	h.settle()
	want := float32(logAuthorWidth + 60)
	if got := h.app.logView.columns.author; got != want {
		t.Fatalf("the author column is %v wide after the drag, want %v", got, want)
	}
	if moved := h.pageHit(label).Bounds; moved.X != grip.X-60 {
		t.Fatalf("the author edge is at %v after the drag, want %v", moved.X, grip.X-60)
	}
	from = center(h.logSplitHit(false, 0))
	h.drag(from, gfx.Point{X: from.X, Y: from.Y + h.app.layout.frame.bottomH - 333})
	if got := h.app.layout.frame.bottomH; got != 333 {
		t.Fatalf("bottom height after drag = %v, want 333", got)
	}
	h.sendClick(center(h.pageHit(h.app.text.Git.Console).Bounds))
	closeWindowViaRequest(t, h)
	h.app.shutdownSessions()

	saved := savedLayout(t, prefs)
	if got := saved.Sizes[layoutGitLogAuthorWidth]; got != want {
		t.Fatalf("saved author width = %v, want %v", got, want)
	}
	if got := saved.Sizes[layoutShellBottom]; got != 333 {
		t.Fatalf("saved bottom tool window height = %v, want 333", got)
	}
	if got := saved.Tabs[layoutGitTab]; got != gitTabConsole {
		t.Fatalf("saved Git tab = %v, want the console", got)
	}

	again := newLayoutHarness(t, prefs)
	if err := again.driver.Resize(1400, 800); err != nil {
		t.Fatal(err)
	}
	again.app.delays = logDelays{}
	again.app.openStartupDocuments()
	again.await("workspace session to reopen the repository", func() bool {
		p := again.app.project
		return p != nil && sameProjectRoot(p.root, dir) && p.git.isRepository()
	})
	if got := again.app.layout.gitTab; got != gitTabConsole {
		t.Fatalf("restored Git tab = %v, want the console", got)
	}
	if !again.app.chrome.isOpen(catalogIndex[itemGit]) {
		again.click(center(again.button(itemGit)))
	}
	if got := again.app.layout.frame.bottomH; got != 333 {
		t.Fatalf("the bottom tool window opens %v high, want 333", got)
	}
	again.clickNamed(again.app.text.Git.Log)
	again.await("restored log columns", func() bool {
		_, ok := again.findPageHit(label)
		return ok
	})
	if got := again.app.logView.authorColumn(); got != want {
		t.Fatalf("the author column opens %v wide, want %v", got, want)
	}
}

func TestLayoutMemoryWritesKeepEachWindowsChanges(t *testing.T) {
	prefs := store.At(t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for i, key := range []string{layoutGitLogRefs, layoutGitLogFiles} {
		_, err := writeLayoutMemory(ctx, prefs, func(all *savedLayoutMemory) {
			if all.Sizes == nil {
				all.Sizes = map[string]float32{}
			}
			all.Sizes[key] = float32(100 + i)
		}, nextLayoutMemorySeq(), "")
		if err != nil {
			t.Fatal(err)
		}
	}
	start := time.Unix(1_700_000_000, 0)
	for i := range layoutMemoryProjectLimit + 2 {
		root := fmt.Sprintf("/project/%02d", i)
		saved := savedProjectLayout{SavedAt: start.Add(time.Duration(i) * time.Minute)}
		_, err := writeLayoutMemory(ctx, prefs, func(all *savedLayoutMemory) {
			if all.Projects == nil {
				all.Projects = map[string]savedProjectLayout{}
			}
			all.Projects[root] = saved
		}, nextLayoutMemorySeq(), root)
		if err != nil {
			t.Fatal(err)
		}
	}
	// A write that began before the last one of the same project is dropped.
	stale := nextLayoutMemorySeq()
	last := fmt.Sprintf("/project/%02d", layoutMemoryProjectLimit+1)
	if _, err := writeLayoutMemory(ctx, prefs, func(all *savedLayoutMemory) {
		all.Projects[last] = savedProjectLayout{SavedAt: start.Add(time.Hour), Flags: map[string]bool{"newer": true}}
	}, nextLayoutMemorySeq(), last); err != nil {
		t.Fatal(err)
	}
	if _, err := writeLayoutMemory(ctx, prefs, func(all *savedLayoutMemory) {
		all.Projects[last] = savedProjectLayout{SavedAt: start}
	}, stale, last); err != nil {
		t.Fatal(err)
	}

	var all savedLayoutMemory
	if _, err := prefs.Load(layoutMemoryFile, &all); err != nil {
		t.Fatal(err)
	}
	if all.Sizes[layoutGitLogRefs] != 100 || all.Sizes[layoutGitLogFiles] != 101 {
		t.Fatalf("sizes = %v, want both windows' sizes", all.Sizes)
	}
	if len(all.Projects) != layoutMemoryProjectLimit {
		t.Fatalf("the file keeps %d projects, want %d", len(all.Projects), layoutMemoryProjectLimit)
	}
	for _, gone := range []string{"/project/00", "/project/01"} {
		if _, ok := all.Projects[gone]; ok {
			t.Fatalf("the project closed longest ago, %s, is still kept", gone)
		}
	}
	if !all.Projects[last].Flags["newer"] {
		t.Fatal("an older write replaced the newer state of a project")
	}
}
