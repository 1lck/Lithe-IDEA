package workbench

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// rightClickAt opens the context menu of whatever is laid out at the center of bounds.
func (h *harness) rightClickAt(bounds gfx.Rect) {
	h.t.Helper()
	point := center(bounds)
	if err := h.driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		h.t.Fatal(err)
	}
	h.settle()
}

// The menu of a change row in the Commit window stages the change and copies its path, as the
// old client's change list did.
func TestCommitChangeMenuStagesAndCopiesThePath(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)

	h.rightClickNamed("changed.txt")
	h.clickNamed(h.shared("native.copyPathReference"))
	h.clickNamed(h.shared("native.copyPath"))
	want := filepath.Join(p.git.repositoryRoot(p.root), "changed.txt")
	if got := h.driver.Clipboard(); got != want {
		t.Fatalf("the clipboard holds %q, want %q", got, want)
	}

	h.rightClickNamed("changed.txt")
	h.click(center(h.popupHit(h.shared("desktop.files.stage"))))
	h.await("the staged change", func() bool {
		return gitRun(t, dir, "diff", "--cached", "--name-only") == "changed.txt"
	})
}

// The terminal's menu selects everything the shell printed and copies it.
func TestTerminalMenuSelectsAllAndCopies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh")
	}
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.open(t.TempDir())
	term := busyTerminal(t, h, "printf 'menu-marker\\n'; read line")
	h.await("the shell's output", func() bool { return strings.Contains(term.view.RetainedText(1<<16), "menu-marker") })
	// Finish the output's paint before opening the panel: a late shell wake must not
	// hide a missing redraw in the operation that opens it.
	h.settle()

	if !h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
		h.click(center(h.button(itemTerminal)))
	}
	h.settle()
	if term.hit.IsZero() {
		t.Fatal("the terminal is not shown")
	}
	h.rightClickAt(h.topHit(term.hit))
	h.click(center(h.popupHit(h.shared("menu.selectAll"))))
	if !term.view.HasSelection() {
		t.Fatal("Select All selected nothing")
	}
	h.rightClickAt(h.topHit(term.hit))
	h.click(center(h.popupHit(h.shared("menu.copy"))))
	if got := h.driver.Clipboard(); !strings.Contains(got, "menu-marker") {
		t.Fatalf("the clipboard holds %q, want the shell's output", got)
	}

	// The shell waits in its own builtin, so the menu's Close asks nothing.
	h.rightClickAt(h.topHit(term.hit))
	h.click(center(h.popupHit(h.shared("terminal.contextClose"))))
	h.await("the closed terminal", func() bool { return h.app.project.terms.find(term.id) == nil })
}

func TestRunConsoleMenuCopiesTheChosenLineAndTheWholeOutput(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.open(t.TempDir())
	p := h.app.project
	run := &runEntry{id: "run-1", label: "Serve", output: newOutputBuffer(runOutputMaxLines, runOutputBytes)}
	chunk, err := newOutputDecoder(h.app.kernel, h.app.outputEncodingPolicy()).decode("first line\nsecond line\n")
	if err != nil {
		t.Fatal(err)
	}
	run.output.apply(chunk)
	p.build.runs = append(p.build.runs, run)
	p.build.view = run.id
	if !h.app.chrome.isOpen(catalogIndex[itemRun]) {
		h.app.reduceChrome(core.SetChromeOpen(itemRun, true))
	}
	h.settle()

	line, ok := run.console.RowRect(run.output.start + 1)
	if !ok {
		t.Fatal("the second line is not on screen")
	}
	h.rightClickAt(line)
	h.click(center(h.popupHit(h.shared("menu.copy"))))
	if got := h.driver.Clipboard(); got != "second line" {
		t.Fatalf("Copy put %q on the clipboard, want the chosen line", got)
	}
	h.rightClickAt(line)
	h.click(center(h.popupHit(h.shared("git.console.copyOutput"))))
	if got := h.driver.Clipboard(); got != "first line\nsecond line\n" {
		t.Fatalf("Copy Output put %q on the clipboard, want the whole output", got)
	}
}

func TestEditorCopyPathSubmenuKeepsAbsoluteAndRelativeActions(t *testing.T) {
	h := newHarness(t, gitKernel{core.NewClient()})
	root := newTestRepository(t)
	p := h.openTree(t, root)
	h.app.openFile(p, filepath.Join(root, "changed.txt"))
	h.settleChain()
	h.rightClickAt(h.tabHit("changed.txt"))
	h.clickNamed(h.shared("native.copyPathReference"))
	h.clickNamed(h.shared("native.copyRelativePath"))
	if got := h.driver.Clipboard(); got != "changed.txt" {
		t.Fatalf("copied relative path %q", got)
	}
}

// The gutter's menu of a line toggles a breakpoint there and then disables it, and offers the
// line's Git history and the switch of the Git gutter, as the IDE's gutter menu does.
func TestGutterMenuTogglesAndDisablesTheBreakpointOfItsLine(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	path := filepath.Join(p.root, "changed.txt")
	h.app.openFile(p, path)
	h.await("the open document", func() bool { return p.docs.byPath(path) != nil })
	d := p.docs.byPath(path)
	h.settle()
	d.view.GoToNavigation(0, 0, false)
	h.settle()
	cell, ok := d.view.CaretRect()
	if !ok {
		t.Fatal("the editor has not painted")
	}
	// The text starts at the caret's cell; the gutter with the line numbers is left of it.
	gutterMenu := func() {
		t.Helper()
		if err := h.driver.ClickButton(cell.X-24, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}

	gutterMenu()
	for _, key := range []string{"desktop.editorMenu.lineHistory", "desktop.git.settings.gutter"} {
		if !h.hasPopupItem(h.shared(key)) {
			t.Fatalf("the gutter menu has no %q", h.shared(key))
		}
	}
	h.click(center(h.popupHit(h.app.text.Commands.ToggleBreakpoint)))
	h.settle()
	if lines := p.debug.breakpoints[d.path]; len(lines) != 1 || lines[0].line != 1 || lines[0].disabled {
		t.Fatalf("breakpoints %+v, want one enabled on line 1", lines)
	}

	gutterMenu()
	h.click(center(h.popupHit(h.shared("debugger.disableBreakpoint"))))
	h.settle()
	if lines := p.debug.breakpoints[d.path]; len(lines) != 1 || !lines[0].disabled {
		t.Fatalf("breakpoints %+v, want the one on line 1 disabled", lines)
	}
}

// The Copy Path/Reference submenu of a tree row copies the file's name too, and Paste on a file
// pastes into the folder that holds it, as the IDE's do.
func TestProjectTreeCopiesTheNameAndPastesBesideAFile(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "a.txt", "b/c.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)

	h.rightClickNamed("a.txt")
	h.clickNamed(h.shared("native.copyPathReference"))
	h.clickNamed(h.shared("desktop.contextMenu.copyFileName"))
	if got := h.driver.Clipboard(); got != "a.txt" {
		t.Fatalf("copied name %q, want a.txt", got)
	}

	h.rightClickNamed("a.txt")
	h.click(center(h.popupHit(h.shared("desktop.files.copy"))))
	folder := p.tree.find("b")
	h.app.toggleFolder(p, folder)
	awaitDocumentState(t, h, func() bool { return folder.listed && p.tree.find("b/c.txt") != nil })
	h.settle()
	h.rightClickNamed("c.txt")
	h.click(center(h.popupHit(h.shared("desktop.files.paste"))))
	h.await("the copy beside c.txt", func() bool {
		_, err := os.Stat(filepath.Join(root, "b", "a.txt"))
		return err == nil
	})
}

// The menu of several marked tree rows copies the paths of all of them, one a line.
func TestProjectTreeBatchMenuCopiesEveryPath(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "a.txt", "b.txt", "c.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	h.app.treeModifiedClick(p, p.tree.find("a.txt"), ui.Primary)
	h.app.treeModifiedClick(p, p.tree.find("c.txt"), ui.Primary)
	h.settle()
	if got := len(p.tree.batchTargets()); got != 2 {
		t.Fatalf("%d rows are marked, want a.txt and c.txt", got)
	}

	count := map[string]string{"count": "2"}
	for _, tc := range []struct{ key, want string }{
		{"desktop.contextMenu.copyRelativePaths", "a.txt\nc.txt"},
		{"desktop.contextMenu.copyPaths", filepath.Join(p.root, "a.txt") + "\n" + filepath.Join(p.root, "c.txt")},
	} {
		h.rightClickNamed("c.txt")
		h.clickNamed(h.shared("native.copyPathReference"))
		h.clickNamed(i18n.SharedFormat(h.app.language(), tc.key, count))
		if got := h.driver.Clipboard(); got != tc.want {
			t.Fatalf("%s copied %q, want %q", tc.key, got, tc.want)
		}
	}
}

// The tab menu's Split submenu moves the tab into a new group beside its own.
func TestTabMenuSplitMovesTheTabIntoANewGroup(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	docs, group := h.openTabs(t, 2)
	p := h.app.project
	member := documentMember(docs[1].id)

	h.rightClickAt(h.tabHit(docs[1].name))
	h.clickNamed(h.shared("desktop.contextMenu.split"))
	h.clickNamed(h.shared("desktop.contextMenu.splitMoveRight"))
	h.settle()
	if g := p.terms.bench.GroupOf(member); g == nil || g.ID == group || editorGroups(p) != 2 {
		t.Fatalf("after Split and Move Right the tab is in %+v of %d groups", g, editorGroups(p))
	}
	if g := p.terms.bench.GroupOf(documentMember(docs[0].id)); g == nil || g.ID != group {
		t.Fatal("the split moved the other tab too")
	}
}

// The commit menu copies the clicked commit's message, opens New Branch on it, and checks it
// out, detached, as the IDE's log does.
func TestLogCommitMenuCopiesBranchesFromAndChecksOutTheClickedCommit(t *testing.T) {
	h, p, dir := logWithTwoCommits(t)
	initial := p.log.graph.Rows[1].CommitHash

	h.logRowMenu("initial")
	h.click(center(h.popupHit(h.shared("menu.copy"))))
	h.settle()
	h.click(center(h.popupHit(h.shared("git.log.copyCommitMessage"))))
	h.settle()
	if got := h.driver.Clipboard(); got != "initial" {
		t.Fatalf("copied message %q, want initial", got)
	}

	h.logRowMenu("initial")
	h.click(center(h.popupHit(h.shared("native.newBranch.variant2"))))
	h.settle()
	if b := &h.app.branch; b.dialog != branchDialogCreate || b.target.FullName != initial {
		t.Fatalf("New Branch opened dialog %v on %q, want the create dialog on %s", b.dialog, b.target.FullName, initial)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	h.logRowMenu("initial")
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.checkoutRevision"))))
	h.await("the detached checkout of initial", func() bool {
		return gitRun(t, dir, "rev-parse", "HEAD") == initial && gitRun(t, dir, "rev-parse", "--abbrev-ref", "HEAD") == "HEAD"
	})
}
