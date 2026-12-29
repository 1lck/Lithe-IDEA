package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// intp returns the address of one-based diff line n, as Core reports a side's line.
func intp(n int) *int { return &n }

func TestHunksOfGroupsDiffLinesIntoChanges(t *testing.T) {
	file := core.GitDiffFile{Lines: []core.GitDiffLine{
		{LineType: "context", Content: "a", OldLine: intp(1), NewLine: intp(1)},
		{LineType: "removed", Content: "b", OldLine: intp(2)},
		{LineType: "added", Content: "B", NewLine: intp(2)},
		{LineType: "context", Content: "c", OldLine: intp(3), NewLine: intp(3)},
		{LineType: "removed", Content: "d", OldLine: intp(4)},
		{LineType: "context", Content: "e", OldLine: intp(5), NewLine: intp(4)},
		{LineType: "added", Content: "f", NewLine: intp(5)},
		{LineType: "added", Content: "g", NewLine: intp(6)},
		{LineType: "context", Content: "h", OldLine: intp(6), NewLine: intp(7)},
	}}
	hunks := hunksOf(file)
	if len(hunks) != 3 {
		t.Fatalf("got %d changes, want 3: %+v", len(hunks), hunks)
	}
	modified := hunks[0]
	if modified.kind != editorview.GutterModified ||
		modified.change.OriginalStart != 2 || modified.change.OriginalEnd != 3 ||
		modified.change.ModifiedStart != 2 || modified.change.ModifiedEnd != 3 ||
		len(modified.change.OriginalLines) != 1 || modified.change.OriginalLines[0] != "b" ||
		len(modified.change.ModifiedLines) != 1 || modified.change.ModifiedLines[0] != "B" {
		t.Fatalf("modified change %+v", modified)
	}
	deleted := hunks[1]
	if deleted.kind != editorview.GutterDeleted ||
		deleted.change.OriginalStart != 4 || deleted.change.OriginalEnd != 5 ||
		deleted.change.ModifiedStart != 4 || deleted.change.ModifiedEnd != 4 ||
		len(deleted.change.ModifiedLines) != 0 {
		t.Fatalf("deleted change %+v", deleted)
	}
	added := hunks[2]
	if added.kind != editorview.GutterAdded ||
		added.change.ModifiedStart != 5 || added.change.ModifiedEnd != 7 ||
		added.change.OriginalStart != 6 || added.change.OriginalEnd != 6 {
		t.Fatalf("added change %+v", added)
	}
}

func TestHunkDecorationAndClickUseZeroBasedLines(t *testing.T) {
	hunks := []gitHunk{
		{kind: editorview.GutterModified, change: core.GutterChange{ModifiedStart: 3, ModifiedEnd: 5}},
		{kind: editorview.GutterDeleted, change: core.GutterChange{ModifiedStart: 8, ModifiedEnd: 8}},
	}
	if got := hunks[0].decoration(); got.StartLine != 2 || got.EndLine != 3 {
		t.Fatalf("modified decoration %+v", got)
	}
	if got := hunks[1].decoration(); got.StartLine != 7 || got.EndLine != 0 {
		t.Fatalf("deleted decoration %+v", got)
	}
	for _, tc := range []struct {
		line int
		kind editorview.GutterKind
		want int
	}{
		{2, editorview.GutterModified, 0},
		{3, editorview.GutterModified, 0},
		{4, editorview.GutterModified, -1},
		{7, editorview.GutterDeleted, 1},
		{7, editorview.GutterModified, -1},
	} {
		h, ok := gitHunkAt(hunks, tc.line, tc.kind)
		if tc.want < 0 {
			if ok {
				t.Fatalf("line %d of kind %v found %+v", tc.line, tc.kind, h)
			}
			continue
		}
		if !ok || h.kind != hunks[tc.want].kind ||
			h.change.ModifiedStart != hunks[tc.want].change.ModifiedStart ||
			h.change.ModifiedEnd != hunks[tc.want].change.ModifiedEnd {
			t.Fatalf("line %d of kind %v found %+v, want %+v", tc.line, tc.kind, h, hunks[tc.want])
		}
	}
}

func TestGitRelativePathRejectsOutsideTheRepository(t *testing.T) {
	root := "/work/repo"
	for _, tc := range []struct {
		file string
		want string
		ok   bool
	}{
		{"/work/repo/a/b.go", "a/b.go", true},
		{"/work/repo/a.go", "a.go", true},
		{"/work/repo/..foo", "..foo", true},
		{"/work/repo/..env/bar.go", "..env/bar.go", true},
		{"/work/repo", "", false},
		{"/work/repo/..", "", false},
		{"/work/repo/../other/a.go", "", false},
		{"/work/other/a.go", "", false},
	} {
		got, ok := gitRelativePath(root, tc.file)
		if got != tc.want || ok != tc.ok {
			t.Errorf("gitRelativePath(%q) = %q, %v; want %q, %v", tc.file, got, ok, tc.want, tc.ok)
		}
	}
}

func TestRelativeGitTimeWordsTheAge(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		age  time.Duration
		want string
	}{
		{30 * time.Second, "just now"},
		{5 * time.Minute, "5 min ago"},
		{3 * time.Hour, "3 h ago"},
		{2 * 24 * time.Hour, "2 d ago"},
		{3 * 30 * 24 * time.Hour, "3 mo ago"},
		{2 * 365 * 24 * time.Hour, "2 y ago"},
	} {
		if got := relativeGitTime(i18n.English, now, now.Add(-tc.age)); got != tc.want {
			t.Errorf("age %v = %q, want %q", tc.age, got, tc.want)
		}
	}
}

// TestGitGutterStepsThroughChangesAndWraps: the next and previous change shortcuts move the
// caret to the first line of the change after or before it, open that change's peek, and wrap
// around the file at either end.
func TestGitGutterStepsThroughChangesAndWraps(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("line\n", 20)), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, path)
	h.settle()
	d := p.docs.byPath(path)
	d.gutter.hunks = []gitHunk{
		{kind: editorview.GutterAdded, change: core.GutterChange{ModifiedStart: 3, ModifiedEnd: 5}},
		{kind: editorview.GutterDeleted, change: core.GutterChange{ModifiedStart: 9, ModifiedEnd: 9}},
		{kind: editorview.GutterModified, change: core.GutterChange{ModifiedStart: 15, ModifiedEnd: 16}},
	}
	caretLine := func() int { line, _ := d.view.CaretUTF16(); return line }
	step := func(id string, want int) {
		t.Helper()
		h.app.runShortcut(id, nil, nil)
		if got := caretLine(); got != want {
			t.Fatalf("%s moved the caret to line %d, want %d", id, got, want)
		}
		if !d.gutter.peekOpen || d.gutter.peek == nil || d.gutter.peek.change.ModifiedStart != want+1 {
			t.Fatalf("%s opened the peek %+v, want the change at line %d", id, d.gutter.peek, want)
		}
	}
	step("git.gutter.next", 2)
	step("git.gutter.next", 8)
	step("git.gutter.next", 14)
	step("git.gutter.next", 2)
	step("git.gutter.previous", 14)
	step("git.gutter.previous", 8)

	d.gutter.hunks, d.gutter.peek, d.gutter.peekOpen = nil, nil, false
	h.app.runShortcut("git.gutter.next", nil, nil)
	if d.gutter.peekOpen || caretLine() != 8 {
		t.Fatalf("a file without changes moved to line %d, peek open %v", caretLine(), d.gutter.peekOpen)
	}
}

// TestGitGutterPeekAnchorsBelowChangedLine checks that clicking a gutter marker anchors the peek
// popover directly below the changed line and aligned near the code column rather than floating
// near the top-center of the editor, and widens enough to show the full original line.
func TestGitGutterPeekAnchorsBelowChangedLine(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "version.go")
	var lines []string
	for i := 1; i <= 25; i++ {
		if i == 14 {
			lines = append(lines, "\tfor line := range strings.SplitSeq(vivaManifest, \"\\n\") {")
		} else {
			lines = append(lines, "\tlineContent := \"placeholder\"")
		}
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, path)
	h.settle()
	d := p.docs.byPath(path)

	origLine := "\tfor _, line := range strings.Split(vivaManifest, \"\\n\") {"
	hunk := gitHunk{
		kind: editorview.GutterModified,
		change: core.GutterChange{
			OriginalStart: 14,
			OriginalEnd:   15,
			ModifiedStart: 14,
			ModifiedEnd:   15,
			OriginalLines: []string{origLine},
			ModifiedLines: []string{"\tfor line := range strings.SplitSeq(vivaManifest, \"\\n\") {"},
		},
	}
	d.gutter.hunks = []gitHunk{hunk}
	d.view.SetGutterDecorations([]editorview.GutterDecoration{hunk.decoration()})
	h.redraw()

	lineTop := d.view.LineTop(13)
	lineBottom := d.view.LineTop(14)
	if lineBottom <= lineTop {
		t.Fatalf("expected painted line 14 geometry, got top=%v bottom=%v", lineTop, lineBottom)
	}
	h.click(gfx.Point{X: d.lastArea.X + 3, Y: lineTop + d.view.LineHeight()/2})
	h.settle()

	prevHit, ok := h.findPageHit(h.shared("desktop.git.gutter.previous"))
	if !ok {
		t.Fatal("gutter peek did not open after clicking the gutter marker")
	}
	if prevHit.Bounds.Y < lineBottom || prevHit.Bounds.Y >= lineBottom+24 {
		t.Fatalf("peek toolbar Y=%v, want directly below line 14 (bottom=%v); editor top=%v",
			prevHit.Bounds.Y, lineBottom, d.lastArea.Y)
	}
	if prevHit.Bounds.X > d.lastArea.X+120 {
		t.Fatalf("peek toolbar X=%v is centered/far right of gutter (editor X=%v)", prevHit.Bounds.X, d.lastArea.X)
	}
	// Verify the full original line is rendered without ellipsis truncation.
	wantExpanded := "    for _, line := range strings.Split(vivaManifest, \"\\n\") {"
	var foundLabel bool
	for _, lbl := range h.driver.Snapshot().Labels {
		if strings.Contains(lbl.Value, "strings.Split(vivaManifest") {
			foundLabel = true
			if lbl.Value != wantExpanded && lbl.Value != origLine {
				t.Fatalf("original line was truncated or mangled: %q", lbl.Value)
			}
			if lbl.Bounds.Width <= 300 {
				t.Fatalf("original line label width=%v too narrow (<=300)", lbl.Bounds.Width)
			}
		}
	}
	if !foundLabel {
		t.Fatal("did not find full original line label in peek popover")
	}
}

// TestGitGutterPeekSwitchesTogglesAndFollowsStep checks clicking a second marker switches the
// open peek directly to that marker, clicking the active marker toggles it closed, and stepping
// or deletion markers anchor to the target line.
func TestGitGutterPeekSwitchesTogglesAndFollowsStep(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("line\n", 30)), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, path)
	h.settle()
	d := p.docs.byPath(path)

	hunks := []gitHunk{
		{
			kind: editorview.GutterModified,
			change: core.GutterChange{
				OriginalStart: 4, OriginalEnd: 5,
				ModifiedStart: 4, ModifiedEnd: 5,
				OriginalLines: []string{"old-line-4"},
			},
		},
		{
			kind: editorview.GutterDeleted,
			change: core.GutterChange{
				OriginalStart: 18, OriginalEnd: 19,
				ModifiedStart: 18, ModifiedEnd: 18,
				OriginalLines: []string{"deleted-above-18"},
			},
		},
	}
	d.gutter.hunks = hunks
	d.view.SetGutterDecorations([]editorview.GutterDecoration{hunks[0].decoration(), hunks[1].decoration()})
	h.redraw()

	// Click marker 1 (line 4, zero-based 3).
	h.click(gfx.Point{X: d.lastArea.X + 3, Y: d.view.LineTop(3) + d.view.LineHeight()/2})
	h.settle()
	prev1, ok := h.findPageHit(h.shared("desktop.git.gutter.previous"))
	if !ok {
		t.Fatal("peek did not open on marker 1")
	}
	if prev1.Bounds.Y < d.view.LineTop(4) || prev1.Bounds.Y >= d.view.LineTop(4)+24 {
		t.Fatalf("marker 1 peek Y=%v, want below line 4 bottom=%v", prev1.Bounds.Y, d.view.LineTop(4))
	}

	// Click marker 2 (deletion wedge at top of line 18, zero-based 17) while marker 1 is open.
	h.click(gfx.Point{X: d.lastArea.X + 3, Y: d.view.LineTop(17) + 2})
	h.settle()
	if !d.gutter.peekOpen || d.gutter.peek == nil || d.gutter.peek.change.ModifiedStart != 18 {
		t.Fatalf("clicking marker 2 did not switch peek to line 18: open=%v peek=%+v", d.gutter.peekOpen, d.gutter.peek)
	}
	prev2, ok := h.findPageHit(h.shared("desktop.git.gutter.previous"))
	if !ok {
		t.Fatal("marker 2 peek was dismissed when switching directly from marker 1")
	}
	delAnchorBottom := d.view.LineTop(17) + 2
	if prev2.Bounds.Y < delAnchorBottom || prev2.Bounds.Y >= delAnchorBottom+24 {
		t.Fatalf("deletion marker peek Y=%v, want below deletion wedge bottom=%v", prev2.Bounds.Y, delAnchorBottom)
	}

	// Click marker 2 again: toggles closed.
	h.click(gfx.Point{X: d.lastArea.X + 3, Y: d.view.LineTop(17) + 2})
	h.settle()
	if d.gutter.peekOpen {
		t.Fatal("clicking active gutter marker should toggle peek closed")
	}
	if _, ok := h.findPageHit(h.shared("desktop.git.gutter.previous")); ok {
		t.Fatal("peek remained visible after toggle close")
	}

	// Step via shortcut back to marker 1: opens anchored below line 4.
	h.app.runShortcut("git.gutter.next", nil, nil)
	h.settle()
	prevStep, ok := h.findPageHit(h.shared("desktop.git.gutter.previous"))
	if !ok || prevStep.Bounds.Y < d.view.LineTop(4) || prevStep.Bounds.Y >= d.view.LineTop(4)+24 {
		t.Fatalf("git.gutter.next peek ok=%v Y=%v, want below line 4 bottom=%v", ok, prevStep.Bounds.Y, d.view.LineTop(4))
	}

	// Clicking editor text dismisses the open peek, and clicking marker 1 again reopens it.
	h.click(gfx.Point{X: d.view.TextLeft() + 20, Y: d.view.LineTop(0) + d.view.LineHeight()/2})
	h.settle()
	if d.gutter.peekOpen {
		t.Fatal("clicking editor text should dismiss open gutter peek")
	}
	h.click(gfx.Point{X: d.lastArea.X + 3, Y: d.view.LineTop(3) + d.view.LineHeight()/2})
	h.settle()
	if !d.gutter.peekOpen {
		t.Fatal("clicking marker 1 after dismissing via editor text should reopen peek")
	}
}

func TestGitGutterAndTreeStatusWorkOnSymlinkedWorkspace(t *testing.T) {
	requireTestGit(t)
	sandbox, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks(TempDir): %v", err)
	}
	realRepo := filepath.Join(sandbox, "real-repo")
	realSub := filepath.Join(realRepo, "sub")
	realNestedVcs := filepath.Join(realSub, "nested", ".fakevcs")
	realDoubleDotDir := filepath.Join(realSub, "..env")
	for _, dir := range []string{realNestedVcs, realDoubleDotDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, realRepo, "init")
	gitRun(t, realRepo, "symbolic-ref", "HEAD", "refs/heads/main")
	writeFile := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	changedReal := filepath.Join(realSub, "changed.txt")
	doubleDotReal := filepath.Join(realDoubleDotDir, "secret.txt")
	writeFile(changedReal, "base\n")
	writeFile(doubleDotReal, "old-secret\n")
	gitRun(t, realRepo, "add", "sub/changed.txt", "sub/..env/secret.txt")
	gitRun(t, realRepo, "commit", "-m", "initial")
	writeFile(changedReal, "modified\n")
	writeFile(doubleDotReal, "new-secret\n")

	linkSub := filepath.Join(sandbox, "links", "ws")
	createWorkbenchSymlinkOrSkip(t, realSub, linkSub)

	// 1. Symlinked subdirectory inside a Git repository, including a ..env directory and
	// a nested plugin VCS root so refreshGitGutter routes via refreshVcsRoutedGutter ->
	// refreshGitRepositoryGutter.
	h := newHarness(t, gitKernel{Client: core.NewClient()})
	h.app.setPluginTools(nil, []vcsWindow{{
		PluginID:    "dev.lithe.test.vcs",
		Vcs:         "fakevcs",
		DisplayName: "Fake VCS",
		Manifest:    json.RawMessage(vcsFixtureManifest),
	}})
	h.open(linkSub)
	p := h.app.project
	h.awaitWithin(20*time.Second, "git status and vcs detection loaded on symlinked workspace", func() bool {
		return p.git.isRepository() && p.vcs.detected && !p.vcs.detecting
	})

	if got := p.git.tree["changed.txt"]; got != "M" {
		t.Fatalf("p.git.tree[changed.txt] = %q, want M (tree=%+v, repoRoot=%q)", got, p.git.tree, p.git.status.RepositoryRoot)
	}
	if got := p.git.tree["..env/secret.txt"]; got != "M" {
		t.Fatalf("p.git.tree[..env/secret.txt] = %q, want M (tree=%+v)", got, p.git.tree)
	}
	if got := p.git.tree["..env"]; got != "M" {
		t.Fatalf("p.git.tree[..env] = %q, want M (tree=%+v)", got, p.git.tree)
	}

	underRoot := changesUnderNodes(p, []*treeNode{{path: "", dir: true}})
	if len(underRoot) != 2 {
		t.Fatalf("changesUnderNodes(root) = %+v, want 2 changes", underRoot)
	}
	underDoubleDot := changesUnderNodes(p, []*treeNode{{path: "..env", dir: true}})
	if len(underDoubleDot) != 1 || underDoubleDot[0].Path != "sub/..env/secret.txt" {
		t.Fatalf("changesUnderNodes(..env) = %+v, want [sub/..env/secret.txt]", underDoubleDot)
	}

	changedLink := filepath.Join(linkSub, "changed.txt")
	h.app.openFile(p, changedLink)
	h.settleChain()
	dChanged := p.docs.byPath(changedLink)
	h.await("symlinked changed.txt gutter loaded via refreshVcsRoutedGutter", func() bool {
		return dChanged != nil && dChanged.gutter.provider == nil && len(dChanged.gutter.hunks) == 1
	})

	doubleDotLink := filepath.Join(linkSub, "..env", "secret.txt")
	h.app.openFile(p, doubleDotLink)
	h.settleChain()
	dSecret := p.docs.byPath(doubleDotLink)
	h.await("symlinked ..env/secret.txt gutter loaded", func() bool {
		return dSecret != nil && dSecret.gutter.provider == nil && len(dSecret.gutter.hunks) == 1
	})

	h.app.selectDocument(p, dChanged.id)
	h.settleChain()
	h.app.stageGitGutter(p, dChanged, dChanged.gutter.hunks[0])
	h.await("staged hunk from symlinked workspace clears gutter markers", func() bool {
		change, ok := p.git.changeAt("sub/changed.txt")
		return ok && change.Staged && !change.Worktree && len(dChanged.gutter.hunks) == 0
	})

	// 2. Symlinked repository root (Status.RepositoryRoot == ".") with a document opened via
	// its canonical repository path still resolves gutter markers.
	linkRepo := filepath.Join(sandbox, "links", "repo-link")
	createWorkbenchSymlinkOrSkip(t, realRepo, linkRepo)
	hRepo := newHarness(t, gitKernel{Client: core.NewClient()})
	hRepo.open(linkRepo)
	pRepo := hRepo.app.project
	hRepo.awaitWithin(20*time.Second, "git status loaded on symlinked repo root", func() bool {
		return pRepo.git.isRepository()
	})
	hRepo.app.openFile(pRepo, doubleDotReal)
	hRepo.settleChain()
	dCanonical := pRepo.docs.byPath(doubleDotReal)
	hRepo.await("canonical ..env/secret.txt gutter loaded under symlinked repo root", func() bool {
		return dCanonical != nil && len(dCanonical.gutter.hunks) == 1
	})
}

func TestProjectGitRelativePathAndTreeStatusUseCachedAliasesWithoutFS(t *testing.T) {
	// Purely non-existent synthetic paths prove gitRelativePath and treeStatusPrefixWithAliases
	// rely only on cached project/repository aliases and never touch the filesystem.
	virtualBase := "/virtual"
	if runtime.GOOS == "windows" {
		virtualBase = `Z:\virtual`
	}
	linkWS := filepath.Join(virtualBase, "links", "ws")
	realRepo := filepath.Join(virtualBase, "real", "repo")
	realSub := filepath.Join(realRepo, "sub")
	aliases := gitPathAliases{
		projectRoot:      linkWS,
		canonicalProject: realSub,
		repoRoot:         realRepo,
		canonicalRepo:    realRepo,
	}
	status := core.GitStatus{
		RepositoryRoot: realRepo,
		Changes: []core.GitChange{
			{Path: "sub/changed.txt", Status: " M"},
			{Path: "sub/..env/secret.txt", Status: "A "},
		},
	}
	p := &project{
		root: linkWS,
		git: gitState{
			loaded:  true,
			status:  status,
			aliases: aliases,
			tree:    newTreeStatusWithAliases(linkWS, aliases, status),
		},
	}
	if p.git.tree["changed.txt"] != "M" || p.git.tree["..env/secret.txt"] != "A" || p.git.tree["..env"] != "A" {
		t.Fatalf("unexpected cached-alias tree index: %+v", p.git.tree)
	}
	if got, ok := p.gitRelativePath(filepath.Join(linkWS, "..env", "secret.txt")); !ok || got != "sub/..env/secret.txt" {
		t.Fatalf("p.gitRelativePath(alias) = %q, %v; want sub/..env/secret.txt, true", got, ok)
	}
	if got, ok := p.gitRelativePath(linkWS); !ok || got != "sub" {
		t.Fatalf("p.gitRelativePath(projectRoot) = %q, %v; want sub, true", got, ok)
	}
	if got, ok := p.gitRelativePath(filepath.Join(virtualBase, "links", "outside.txt")); ok || got != "" {
		t.Fatalf("p.gitRelativePath(outside) = %q, %v; want empty, false", got, ok)
	}
}
