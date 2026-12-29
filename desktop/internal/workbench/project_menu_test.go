package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/gitmetadata"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/vivaui/viva/gfx"
)

func TestProjectMenuRemovesRecentRecordWithoutOpeningOrDeleting(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(map[bool]string{false: "existing", true: "missing"}[missing], func(t *testing.T) {
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			h.open(t.TempDir())
			p := h.app.project
			path := filepath.Join(t.TempDir(), "RecentProject")
			if !missing {
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			}
			entries := append([]core.RecentProject{{Path: path, LastOpenedAt: 123}}, h.app.recent...)
			h.seedRecent(entries)
			h.clickNamed(h.app.text.Title.ProjectMenu)
			h.settle()
			hit, ok := h.findPageHit(h.app.text.Welcome.MenuRemove)
			if !ok {
				t.Fatal("recent project has no remove X")
			}
			h.click(center(hit.Bounds))
			h.settle()
			if h.app.project != p || !h.app.title.projectOpen {
				t.Fatal("removing recent switched project or closed menu")
			}
			if slices.ContainsFunc(h.app.recent, func(entry core.RecentProject) bool { return entry.Path == path }) {
				t.Fatal("recent record remains")
			}
			var saved []core.RecentProject
			if _, err := h.store.Load(recentFile, &saved); err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(saved, func(entry core.RecentProject) bool { return entry.Path == path }) {
				t.Fatal("removed record was not persisted")
			}
			if !missing {
				if info, err := os.Stat(path); err != nil || !info.IsDir() {
					t.Fatalf("project folder was removed: %v", err)
				}
			}
			h.clickNamed(h.app.text.Title.CloseProject)
			h.settle()
			if h.app.project != nil {
				t.Fatal("open project's X no longer closes it")
			}
			if !slices.ContainsFunc(h.app.recent, func(entry core.RecentProject) bool { return entry.Path == p.root }) {
				t.Fatal("closing project also erased recent record")
			}
		})
	}
}

// seedTabsRecent waits for every tab in the window to finish recent-list writes, stores
// entries, and reloads every tab's in-memory recent list so multi-tab menu assertions do not
// race with the file watcher.
func seedTabsRecent(h *harness, entries []core.RecentProject) {
	h.t.Helper()
	h.settleTabs()
	if h.app.sessions != nil {
		for _, tab := range h.app.sessions.list {
			tab := tab
			h.await("prior tab recent refresh", func() bool { return !tab.recentWrites.refreshing })
		}
	}
	h.seedRecent(entries)
	if h.app.sessions != nil {
		for _, tab := range h.app.sessions.list {
			if tab != h.app {
				tab.loadRecent()
			}
		}
	}
	h.settleTabs()
}

// The project menu's first section belongs to the window, not to the active tab: every
// project open in the window is listed there and choosing one switches the visible tab.
func TestProjectMenuListsEveryOpenTabAndSwitches(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	h.app.openProject(beta)
	h.settleTabs()
	// Without recents in the store or in memory, alpha can only be listed by Current
	// Workspace; the old menu that listed just the active project would not offer it anywhere.
	seedTabsRecent(h, []core.RecentProject{})

	h.clickNamed(h.app.text.Title.ProjectMenu)
	h.settleTabs()
	if !h.shows(h.shared("desktop.title.currentWorkspace")) {
		t.Fatal("the project menu does not name the current workspace section")
	}
	h.menuItemHit("alpha")
	h.menuItemHit("beta")

	h.press(h.menuItemHit("alpha"))
	h.settleTabs()
	if h.app.sessions.active != h.app {
		t.Fatal("choosing alpha in the current workspace did not show its tab")
	}
}

// Recents are for switching between windows and closed projects. A project open in another
// tab of this window is already in the current workspace section and must not appear twice.
func TestProjectMenuRecentsExcludeEveryProjectOpenInWindow(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	h.app.openProject(beta)
	h.settleTabs()
	outside := filepath.Join(t.TempDir(), "outside")
	h.app.recent = []core.RecentProject{{Path: alpha}, {Path: beta}, {Path: outside}}

	var buf [chromeMenuRecents]int
	got := make([]string, 0, len(h.app.menuRecents(&buf)))
	for _, index := range h.app.menuRecents(&buf) {
		got = append(got, h.app.recent[index].Path)
	}
	if !slices.Equal(got, []string{outside}) {
		t.Fatalf("recents = %v, want only %q", got, outside)
	}
}

// An editor-only tab shares the window's tab strip, so Current Workspace lists its document
// by file name and switches to it like a project tab. Its parent folder is still not the open
// project, so a recent project rooted there stays available.
func TestProjectMenuListsStandaloneDocumentInCurrentWorkspace(t *testing.T) {
	root := t.TempDir()
	alpha, beta := filepath.Join(root, "alpha"), filepath.Join(root, "beta")
	doc := filepath.Join(root, "docs", "notes.md")
	for _, dir := range []string{alpha, beta, filepath.Dir(doc)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(doc, []byte("# Notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	t.Cleanup(func() { h.disposeTabs() })
	h.open(alpha)
	h.app.openStandaloneFile(doc)
	h.settleTabs()
	h.app.settings.ProjectOpenDestination = settingswindow.ProjectOpenThisWindow
	h.app.openProject(beta)
	h.settleTabs()

	h.clickNamed(h.app.text.Title.ProjectMenu)
	h.settle()
	h.menuItemHit("notes.md")
	h.menuItemHit("beta")

	h.press(h.menuItemHit("notes.md"))
	h.settleTabs()
	if h.app.sessions.active.project == nil || !h.app.sessions.active.project.standalone {
		t.Fatal("choosing the standalone document did not show its tab")
	}
	if h.app.sessions.active.project.docs.byPath(doc) == nil {
		t.Fatal("the standalone tab does not show the document")
	}

	h.app.recent = []core.RecentProject{{Path: filepath.Dir(doc)}, {Path: beta}}
	var buf [chromeMenuRecents]int
	got := make([]string, 0, len(h.app.menuRecents(&buf)))
	for _, index := range h.app.menuRecents(&buf) {
		got = append(got, h.app.recent[index].Path)
	}
	if !slices.Equal(got, []string{filepath.Dir(doc)}) {
		t.Fatalf("recents = %v, want the standalone document's parent folder and not the open beta tab", got)
	}
}

// A standalone tab opened with a second file shows the active file name in Current Workspace,
// and duplicate recent paths never panic Viva's sibling key check when the project menu paints.
func TestProjectMenuStandaloneActiveFileAndDuplicateKeys(t *testing.T) {
	root := t.TempDir()
	alpha, beta := filepath.Join(root, "alpha"), filepath.Join(root, "beta")
	docsDir := filepath.Join(root, "docs")
	first := filepath.Join(docsDir, "first.md")
	second := filepath.Join(docsDir, "second.txt")
	dup := filepath.Join(root, "outside")
	for _, dir := range []string{alpha, beta, docsDir, dup} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(first, []byte("# First\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("second\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	t.Cleanup(func() { h.disposeTabs() })
	h.open(alpha)
	h.app.openStandaloneFile(first)
	h.settleTabs()
	standaloneTab := h.app.sessions.active
	standaloneTab.openFile(standaloneTab.project, second)
	h.await("second standalone document active", func() bool {
		d := standaloneTab.selectedEditorDocument()
		return d != nil && d.path == second
	})

	h.app.settings.ProjectOpenDestination = settingswindow.ProjectOpenThisWindow
	h.app.openProject(beta)
	h.settleTabs()
	active := h.app.sessions.active
	// Duplicate recent paths plus the standalone tab's parent folder must render without duplicate
	// Viva sibling keys under -tags dev.
	active.recent = []core.RecentProject{{Path: docsDir}, {Path: dup}, {Path: dup}}
	t.Cleanup(func() { active.recent = nil })
	h.clickNamed(h.app.text.Title.ProjectMenu)
	h.settleTabs()
	h.menuItemHit("second.txt")
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Role == gfx.RoleMenuItem && hit.Label == "first.md" && !hit.IsLabel {
			t.Fatal("Current Workspace still showed the previous standalone filename instead of the active document")
		}
	}
}

type recentMenuBranchKernel struct {
	*testKernel
	statusCalls atomic.Int32
	recentPaths map[string]bool
}

// Opening the active project can still refresh its own Git state. Only the
// recent paths must not issue full status scans merely to label menu entries.
func (k *recentMenuBranchKernel) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	if !k.recentPaths[root] {
		return k.testKernel.GitStatus(ctx, root)
	}
	k.statusCalls.Add(1)
	return core.GitStatus{}, errors.New("menu performed a full git status scan")
}

func (k *recentMenuBranchKernel) GitStatusWithIgnored(ctx context.Context, root string) (core.GitStatus, error) {
	return k.GitStatus(ctx, root)
}

func TestProjectMenuReadsRecentBranchesWithoutFullGitStatus(t *testing.T) {
	normal, worktree, detached, invalid, missing := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	makeHead := func(root, head string) {
		t.Helper()
		if err := os.Mkdir(filepath.Join(root, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".git", "HEAD"), []byte(head), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	makeHead(normal, "ref: refs/heads/feature/menu\n")
	makeHead(detached, strings.Repeat("a", 40)+"\n")
	makeHead(invalid, strings.Repeat("x", gitmetadata.MetadataLimit+1))
	relative, err := filepath.Rel(worktree, filepath.Join(normal, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: "+relative+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel := &recentMenuBranchKernel{
		testKernel:  &testKernel{Client: core.NewClient()},
		recentPaths: map[string]bool{normal: true, worktree: true, detached: true, invalid: true, missing: true},
	}
	h := newHarness(t, kernel)
	h.open(t.TempDir())
	log := &treeRecordingLog{}
	h.app.logSink = log
	t.Cleanup(func() { h.app.logSink = nil })
	h.seedRecent([]core.RecentProject{
		{Path: normal}, {Path: worktree}, {Path: detached}, {Path: invalid}, {Path: missing},
	})
	h.clickNamed(h.app.text.Title.ProjectMenu)
	h.await("recent menu checkout metadata", func() bool {
		branches := h.app.title.branches
		return len(h.app.title.reading) == 0 &&
			branches[normal] == "feature/menu" && branches[worktree] == "feature/menu" &&
			branches[detached] == "aaaaaaaa" &&
			branches[invalid] == "" && branches[missing] == ""
	})
	h.settle()
	if !h.shows("feature/menu") || !h.shows("aaaaaaaa") {
		t.Fatal("project menu did not render resolved recent branches")
	}
	if got := kernel.statusCalls.Load(); got != 0 {
		t.Fatalf("GitStatus calls = %d, want none for recent project branches", got)
	}
	log.mu.Lock()
	defer log.mu.Unlock()
	found := false
	for _, event := range log.events {
		if event.Event == "app.background.operation_failed" && event.Fields["operation"] == "workspace_recent_branch" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("oversized recent HEAD was ignored without a background diagnostic")
	}
}

type menuBranchCancelKernel struct {
	*testKernel
	started  chan struct{}
	release  chan struct{}
	once     sync.Once
	calls    atomic.Int32
	canceled atomic.Bool
}

func (k *menuBranchCancelKernel) GitCheckoutBranch(ctx context.Context, text string) (string, error) {
	if strings.Contains(text, "stale-menu-branch") {
		k.calls.Add(1)
		k.once.Do(func() { close(k.started) })
		select {
		case <-ctx.Done():
			k.canceled.Store(true)
			return "", ctx.Err()
		case <-k.release:
			return "stale-menu-branch", nil
		}
	}
	return k.testKernel.GitCheckoutBranch(ctx, text)
}

func TestProjectMenuDeduplicatesAndDiscardsStaleBranchOnProjectSwitch(t *testing.T) {
	recent := t.TempDir()
	if err := os.Mkdir(filepath.Join(recent, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(recent, ".git", "HEAD"), []byte("ref: refs/heads/stale-menu-branch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	k := &menuBranchCancelKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		started:    make(chan struct{}),
		release:    make(chan struct{}),
	}
	var released bool
	t.Cleanup(func() {
		if !released {
			close(k.release)
		}
	})
	h := newHarness(t, k)
	h.open(t.TempDir())
	h.seedRecent([]core.RecentProject{{Path: recent}})
	h.app.openProjectMenu()
	select {
	case <-k.started:
	case <-time.After(5 * time.Second):
		t.Fatal("menu branch read did not start")
	}
	// Re-opening the menu while a read for recent is in flight must not start a duplicate read.
	h.app.openProjectMenu()
	if got := k.calls.Load(); got != 1 {
		t.Fatalf("GitCheckoutBranch calls = %d, want 1 while read is in flight", got)
	}
	// Switching projects cancels the previous project's read and discards its answer.
	h.app.openProjectHere(t.TempDir())
	close(k.release)
	released = true
	h.settle()
	if !k.canceled.Load() {
		t.Fatal("switching projects did not cancel the previous menu branch read")
	}
	if len(h.app.title.reading) != 0 || h.app.title.branches[recent] != "" {
		t.Fatalf("stale branch state leaked across project switch: reading=%v branches=%v", h.app.title.reading, h.app.title.branches)
	}
}
