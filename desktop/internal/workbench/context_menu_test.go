package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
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

// popupHitEntry returns the topmost popup hit matching label.
func (h *harness) popupHitEntry(label string) (gfx.Hit, bool) {
	var found *gfx.Hit
	hits := h.driver.Snapshot().Hits
	for i := range hits {
		if hits[i].Label == label && !hits[i].IsLabel && (found == nil || hits[i].Layer > found.Layer) {
			found = &hits[i]
		}
	}
	if found == nil {
		return gfx.Hit{}, false
	}
	return *found, true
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

func TestEditorContextMenuAddToWatchesDuringDebugSession(t *testing.T) {
	h := debugHarness(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "debug.marker"), []byte("debug\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "tests"), 0o700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "tests", "debug_source.go")
	const code = "package tests\n\nfunc main() {\n    count := 42\n    missing := 0\n    _ = count + missing\n}\n"
	if err := os.WriteFile(source, []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	p := openDebugPanel(t, h, root)
	defer releaseLaunchedDebug(h, p)

	h.app.openFile(p, source)
	h.await("the open document", func() bool { return p.docs.byPath(source) != nil })
	d := p.docs.byPath(source)
	h.settleChain()

	selectRange := func(line, startCol, count int, want string) {
		t.Helper()
		h.click(center(h.topHit(d.hit)))
		d.view.GoToNavigation(line, startCol, false)
		h.redraw()
		for range count {
			if err := h.driver.Key(gfx.KeyRight, gfx.ModifierShift); err != nil {
				t.Fatal(err)
			}
		}
		h.settle()
		if got := d.view.SelectedText(); got != want {
			t.Fatalf("selected text = %q, want %q", got, want)
		}
	}
	openMoreRunDebug := func(insideSelection bool) {
		t.Helper()
		cell, ok := d.view.CaretRect()
		if !ok {
			t.Fatal("the editor has not painted")
		}
		x := cell.X + cell.Width/2
		if insideSelection {
			x = cell.X - cell.Width/2
		}
		if err := h.driver.ClickButton(x, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		h.settle()
		h.popupClick(h.shared("desktop.contextMenu.moreRunDebug"))
		h.settle()
	}
	closeMenus := func() {
		t.Helper()
		for range 4 {
			if !h.hasPopupItem(h.shared("native.editConfiguration")) && !h.hasPopupItem(h.shared("desktop.contextMenu.moreRunDebug")) {
				return
			}
			if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			h.settle()
		}
	}

	evalLabel := h.shared("native.evaluateExpression")
	watchLabel := h.shared("native.addToWatches")

	// 1. Before a debug session exists, neither debug expression action is offered.
	selectRange(3, 4, 5, "count")
	openMoreRunDebug(true)
	if h.hasPopupItem(evalLabel) || h.hasPopupItem(watchLabel) {
		t.Fatalf("More Run/Debug showed debug actions without an active session (eval=%v watch=%v)", h.hasPopupItem(evalLabel), h.hasPopupItem(watchLabel))
	}
	closeMenus()

	// Start and pause the fixture adapter on its initial stop with variables loaded.
	h.clickNamed(h.app.text.Debug.Start)
	awaitStateWithin(t, h, 30*time.Second, "the paused debuggee with its stack", func() bool {
		if p.debug.failure != "" {
			t.Fatalf("debug start failed: %s", p.debug.failure)
		}
		return p.debug.state == "paused" && len(p.debug.frames) == 2
	})

	// 2a. When paused with an empty selection, both items appear disabled.
	h.click(center(h.topHit(d.hit)))
	d.view.GoToNavigation(3, 4, false)
	h.redraw()
	openMoreRunDebug(false)
	if hit, ok := h.popupHitEntry(evalLabel); !ok || !hit.Disabled {
		t.Fatalf("empty selection Evaluate Expression = (%v, %+v), want present and disabled", ok, hit)
	}
	if hit, ok := h.popupHitEntry(watchLabel); !ok || !hit.Disabled {
		t.Fatalf("empty selection Add to Watches = (%v, %+v), want present and disabled", ok, hit)
	}
	closeMenus()

	// 2b. Whitespace-only selection keeps both items disabled.
	selectRange(3, 0, 4, "    ")
	openMoreRunDebug(true)
	if hit, ok := h.popupHitEntry(evalLabel); !ok || !hit.Disabled {
		t.Fatalf("whitespace selection Evaluate Expression = (%v, %+v), want present and disabled", ok, hit)
	}
	if hit, ok := h.popupHitEntry(watchLabel); !ok || !hit.Disabled {
		t.Fatalf("whitespace selection Add to Watches = (%v, %+v), want present and disabled", ok, hit)
	}
	closeMenus()

	// 3. Paused with valid selection (" count "), closed Debug panel on Console tab, and an
	// existing evaluate draft: Add to Watches trims the expression, opens Threads & Variables,
	// preserves the draft, and evaluates the watch immediately.
	p.debug.watch.input = "keep_draft"
	p.debug.section = debugSectionConsole
	if h.app.chrome.isOpen(catalogIndex[itemDebug]) {
		h.app.reduceChrome(core.ToggleChrome(itemDebug))
		h.settle()
	}
	selectRange(3, 3, 7, " count ")
	openMoreRunDebug(true)
	if hit, ok := h.popupHitEntry(watchLabel); !ok || hit.Disabled {
		t.Fatalf("paused selection Add to Watches = (%v, %+v), want enabled", ok, hit)
	}
	h.popupClick(watchLabel)
	awaitStateWithin(t, h, 20*time.Second, "the added watch to evaluate", func() bool {
		return len(p.debug.watch.entries) == 1 && p.debug.watch.entries[0].value == "42"
	})
	if got := p.debug.watch.entries[0]; got.expression != "count" || got.typeName != "int" || got.failure != "" {
		t.Fatalf("first watch = %+v, want count=42 int", got)
	}
	if !h.app.chrome.isOpen(catalogIndex[itemDebug]) {
		t.Fatal("Add to Watches did not open the Debug tool window")
	}
	if p.debug.section != debugSectionThreads {
		t.Fatalf("Debug section = %q, want %q", p.debug.section, debugSectionThreads)
	}
	if p.debug.watch.input != "keep_draft" {
		t.Fatalf("watch input = %q, want preserved draft %q", p.debug.watch.input, "keep_draft")
	}
	if !slices.Contains(p.debug.watch.history, "count") {
		t.Fatalf("watch history = %v, want count recorded", p.debug.watch.history)
	}

	// 4. While the debuggee is running, Evaluate Expression is disabled, Add to Watches stays
	// enabled, appends without evaluating yet, and evaluates on the next stop.
	h.clickNamed(h.app.text.Debug.Continue)
	awaitStateWithin(t, h, 20*time.Second, "the running debuggee", func() bool {
		return p.debug.state == "running" && len(p.debug.frames) == 0
	})
	selectRange(4, 4, 7, "missing")
	openMoreRunDebug(true)
	if hit, ok := h.popupHitEntry(evalLabel); !ok || !hit.Disabled {
		t.Fatalf("running Evaluate Expression = (%v, %+v), want present and disabled", ok, hit)
	}
	if hit, ok := h.popupHitEntry(watchLabel); !ok || hit.Disabled {
		t.Fatalf("running Add to Watches = (%v, %+v), want enabled", ok, hit)
	}
	h.popupClick(watchLabel)
	h.settle()
	if len(p.debug.watch.entries) != 2 || p.debug.watch.entries[1].expression != "missing" {
		t.Fatalf("watches while running = %+v, want second watch missing", p.debug.watch.entries)
	}
	if p.debug.watch.input != "keep_draft" {
		t.Fatalf("watch input while running = %q, want preserved draft %q", p.debug.watch.input, "keep_draft")
	}

	h.clickNamed(h.app.text.Debug.Pause)
	awaitStateWithin(t, h, 20*time.Second, "the watch evaluation on the next stop", func() bool {
		return p.debug.state == "paused" && len(p.debug.frames) == 2 &&
			len(p.debug.watch.entries) == 2 && p.debug.watch.entries[0].value == "42" && p.debug.watch.entries[1].failure != ""
	})
}

func TestEditorContextMenuEvaluateExpressionLogsContextMenuSurface(t *testing.T) {
	h := debugHarness(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "debug.marker"), []byte("debug\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "tests"), 0o700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "tests", "debug_source.go")
	const code = "package tests\n\nfunc main() {\n    count := 42\n    _ = count\n}\n"
	if err := os.WriteFile(source, []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	p := openDebugPanel(t, h, root)
	defer releaseLaunchedDebug(h, p)

	h.app.openFile(p, source)
	h.await("the open document", func() bool { return p.docs.byPath(source) != nil })
	d := p.docs.byPath(source)
	h.settleChain()

	h.clickNamed(h.app.text.Debug.Start)
	awaitStateWithin(t, h, 30*time.Second, "the paused debuggee with its stack", func() bool {
		if p.debug.failure != "" {
			t.Fatalf("debug start failed: %s", p.debug.failure)
		}
		return p.debug.state == "paused" && len(p.debug.frames) == 2
	})

	h.click(center(h.topHit(d.hit)))
	d.view.GoToNavigation(3, 4, false)
	h.redraw()
	for range len("count") {
		if err := h.driver.Key(gfx.KeyRight, gfx.ModifierShift); err != nil {
			t.Fatal(err)
		}
	}
	h.settle()
	if got := d.view.SelectedText(); got != "count" {
		t.Fatalf("selected text = %q, want %q", got, "count")
	}

	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	cell, ok := d.view.CaretRect()
	if !ok {
		t.Fatal("the editor has not painted")
	}
	if err := h.driver.ClickButton(cell.X-cell.Width/2, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.popupClick(h.shared("desktop.contextMenu.moreRunDebug"))
	h.settle()
	h.popupClick(h.shared("native.evaluateExpression"))
	awaitStateWithin(t, h, 20*time.Second, "the evaluated editor expression", func() bool {
		e := p.debug.watch.evaluated
		return e != nil && e.expression == "count" && e.value == "42" && e.typeName == "int"
	})

	want := [][2]string{{"debug.evaluate", string(surfaceContextMenu)}}
	if got := recordedPerformedActions(logger); !slices.Equal(got, want) {
		t.Fatalf("performed actions = %v, want %v", got, want)
	}
}

type failingEditorPrefsKernel struct {
	*testKernel
	fail atomic.Bool
}

func (k *failingEditorPrefsKernel) ResolveEditorPreferences(ctx context.Context, stored core.EditorStoredPreferences) (core.EditorPreferences, error) {
	if k.fail.Load() {
		return core.EditorPreferences{}, errors.New("resolve editor preferences failed")
	}
	return k.Client.ResolveEditorPreferences(ctx, stored)
}

func TestGutterMenuTogglesLineNumbersAndSyncsEditorPreferences(t *testing.T) {
	dir := newTestRepository(t)
	storeDir := t.TempDir()
	whitespaceOn := true
	if err := store.At(storeDir).Save(settingsFile, settings{
		Theme:             themeDark,
		EditorPreferences: core.EditorStoredPreferences{Whitespace: &whitespaceOn},
	}); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:    &gitKernel{Client: core.NewClient()},
		Store:     store.At(storeDir),
		Languages: []string{"en"},
	})
	sibling := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(storeDir),
		Languages: []string{"en"},
	})
	if !h.app.editorPreferences.LineNumbers || !sibling.app.editorPreferences.LineNumbers {
		t.Fatalf("initial LineNumbers = (%v, %v), want true", h.app.editorPreferences.LineNumbers, sibling.app.editorPreferences.LineNumbers)
	}
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	p := h.openCommit(dir)
	path := filepath.Join(p.root, "changed.txt")
	h.app.openFile(p, path)
	h.await("the open document", func() bool { return p.docs.byPath(path) != nil })
	d := p.docs.byPath(path)
	h.settle()
	d.view.GoToNavigation(0, 0, false)
	h.settle()
	beforeRect, ok := d.view.CaretRect()
	if !ok {
		t.Fatal("the editor has not painted")
	}

	showNumbersLabel := h.shared("desktop.contextMenu.showLineNumbers")
	if err := h.driver.ClickButton(beforeRect.X-24, beforeRect.Y+beforeRect.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.hasPopupItem(h.shared("desktop.git.settings.gutter")) {
		t.Fatalf("the gutter menu is missing %q", h.shared("desktop.git.settings.gutter"))
	}
	hit, ok := h.popupHitEntry(showNumbersLabel)
	if !ok || !hit.Checked || hit.Disabled {
		t.Fatalf("initial %q hit = (%v, %+v), want present, checked, and enabled", showNumbersLabel, ok, hit)
	}

	h.click(center(hit.Bounds))
	h.settle()
	if h.app.editorPreferences.LineNumbers {
		t.Fatal("LineNumbers stayed true after unchecking Show Line Numbers")
	}
	if got := h.app.settings.EditorPreferences.LineNumbers; got == nil || *got {
		t.Fatalf("stored LineNumbers = %v, want false", got)
	}
	if got := h.app.settings.EditorPreferences.Whitespace; got == nil || !*got {
		t.Fatalf("stored Whitespace = %v, want preserved true", got)
	}
	afterHide, ok := d.view.CaretRect()
	if !ok {
		t.Fatal("the editor did not repaint after hiding line numbers")
	}
	if afterHide.X >= beforeRect.X {
		t.Fatalf("caret X after hiding line numbers = %v, want < %v", afterHide.X, beforeRect.X)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := h.app.queueSettingsSave().wait(ctx); err != nil {
		t.Fatal(err)
	}
	var saved settings
	if _, err := store.At(storeDir).Load(settingsFile, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.EditorPreferences.LineNumbers == nil || *saved.EditorPreferences.LineNumbers {
		t.Fatalf("saved LineNumbers = %v, want false", saved.EditorPreferences.LineNumbers)
	}
	if saved.EditorPreferences.Whitespace == nil || !*saved.EditorPreferences.Whitespace {
		t.Fatalf("saved Whitespace = %v, want preserved true", saved.EditorPreferences.Whitespace)
	}
	sibling.app.drain()
	if sibling.app.editorPreferences.LineNumbers {
		t.Fatal("sibling workbench window did not receive hidden line numbers")
	}
	reloaded := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(storeDir),
		Languages: []string{"en"},
	})
	if reloaded.app.editorPreferences.LineNumbers || !reloaded.app.editorPreferences.Whitespace {
		t.Fatalf("reloaded prefs = %+v, want LineNumbers=false Whitespace=true", reloaded.app.editorPreferences)
	}

	// Re-open the gutter menu while line numbers are hidden (click inside the 24pt gutter).
	if err := h.driver.ClickButton(d.lastArea.X+12, afterHide.Y+afterHide.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	hit, ok = h.popupHitEntry(showNumbersLabel)
	if !ok || hit.Checked || hit.Disabled {
		t.Fatalf("hidden-numbers %q hit = (%v, %+v), want present, unchecked, and enabled", showNumbersLabel, ok, hit)
	}
	h.click(center(hit.Bounds))
	h.settle()
	if !h.app.editorPreferences.LineNumbers {
		t.Fatal("LineNumbers stayed false after re-checking Show Line Numbers")
	}
	if got := h.app.settings.EditorPreferences.LineNumbers; got == nil || !*got {
		t.Fatalf("stored LineNumbers after re-enable = %v, want true", got)
	}
	afterShow, ok := d.view.CaretRect()
	if !ok {
		t.Fatal("the editor did not repaint after showing line numbers")
	}
	if afterShow.X != beforeRect.X {
		t.Fatalf("caret X after restoring line numbers = %v, want %v", afterShow.X, beforeRect.X)
	}
	if err := h.app.queueSettingsSave().wait(ctx); err != nil {
		t.Fatal(err)
	}
	var resaved settings
	if _, err := store.At(storeDir).Load(settingsFile, &resaved); err != nil {
		t.Fatal(err)
	}
	if resaved.EditorPreferences.LineNumbers == nil || !*resaved.EditorPreferences.LineNumbers {
		t.Fatalf("resaved LineNumbers = %v, want true", resaved.EditorPreferences.LineNumbers)
	}
	sibling.app.drain()
	if !sibling.app.editorPreferences.LineNumbers {
		t.Fatal("sibling workbench window did not receive restored line numbers")
	}

	// Changing the same EditorPreferences setting from Settings reflects back into the gutter menu.
	falseVal := false
	storedOff := cloneStoredEditorPreferences(h.app.settings.EditorPreferences)
	storedOff.LineNumbers = &falseVal
	resolvedOff, err := core.NewClient().ResolveEditorPreferences(ctx, storedOff)
	if err != nil {
		t.Fatal(err)
	}
	h.app.settingsWindowOptions().SetEditorPreferences(storedOff, resolvedOff)
	h.await("settings window update applied to workbench", func() bool {
		return !h.app.editorPreferences.LineNumbers
	})
	h.settle()
	if err := h.driver.ClickButton(d.lastArea.X+12, afterHide.Y+afterHide.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	hit, ok = h.popupHitEntry(showNumbersLabel)
	if !ok || hit.Checked {
		t.Fatalf("after settings update %q hit = (%v, %+v), want unchecked", showNumbersLabel, ok, hit)
	}

	wantActions := [][2]string{
		{"editor.gutter.toggleLineNumbers", string(surfaceContextMenu)},
		{"editor.gutter.toggleLineNumbers", string(surfaceContextMenu)},
	}
	if got := recordedPerformedActions(logger); !slices.Equal(got, wantActions) {
		t.Fatalf("performed actions = %v, want %v", got, wantActions)
	}
}

func TestGutterMenuShowsLineNumbersInNonGitProjectAndStandaloneFile(t *testing.T) {
	t.Run("non_git_project", func(t *testing.T) {
		root := t.TempDir()
		path := filepath.Join(root, "main.txt")
		if err := os.WriteFile(path, []byte("hello\nworld\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en"})
		p := h.openTree(t, root)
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
		if err := h.driver.ClickButton(cell.X-24, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if !h.hasPopupItem(h.app.text.Commands.ToggleBreakpoint) {
			t.Fatal("non-git project gutter menu is missing Toggle Breakpoint")
		}
		if h.hasPopupItem(h.shared("desktop.git.settings.gutter")) || h.hasPopupItem(h.shared("desktop.editorMenu.lineHistory")) {
			t.Fatal("non-git project gutter menu unexpectedly showed Git items")
		}
		hit, ok := h.popupHitEntry(h.shared("desktop.contextMenu.showLineNumbers"))
		if !ok || !hit.Checked {
			t.Fatalf("non-git Show Line Numbers = (%v, %+v), want checked", ok, hit)
		}
		h.click(center(hit.Bounds))
		h.settle()
		if h.app.editorPreferences.LineNumbers {
			t.Fatal("non-git project toggle did not hide line numbers")
		}
	})

	t.Run("standalone_file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "notes.txt")
		if err := os.WriteFile(path, []byte("alpha\nbeta\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en"})
		h.app.openStandaloneFile(path)
		h.await("standalone editor opened", func() bool {
			return h.app.project != nil && h.app.project.docs.byPath(path) != nil
		})
		d := h.app.project.docs.byPath(path)
		h.settle()
		d.view.GoToNavigation(0, 0, false)
		h.settle()
		cell, ok := d.view.CaretRect()
		if !ok {
			t.Fatal("the editor has not painted")
		}
		if err := h.driver.ClickButton(cell.X-24, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if h.hasPopupItem(h.app.text.Commands.ToggleBreakpoint) || h.hasPopupItem(h.shared("desktop.git.settings.gutter")) {
			t.Fatal("standalone file gutter menu unexpectedly showed breakpoint or Git items")
		}
		hit, ok := h.popupHitEntry(h.shared("desktop.contextMenu.showLineNumbers"))
		if !ok || !hit.Checked {
			t.Fatalf("standalone Show Line Numbers = (%v, %+v), want checked", ok, hit)
		}
		h.click(center(hit.Bounds))
		h.settle()
		if h.app.editorPreferences.LineNumbers {
			t.Fatal("standalone toggle did not hide line numbers")
		}
		if err := h.driver.ClickButton(d.lastArea.X+12, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		h.settle()
		hit, ok = h.popupHitEntry(h.shared("desktop.contextMenu.showLineNumbers"))
		if !ok || hit.Checked {
			t.Fatalf("standalone hidden-numbers Show Line Numbers = (%v, %+v), want unchecked", ok, hit)
		}
		h.click(center(hit.Bounds))
		h.settle()
		if !h.app.editorPreferences.LineNumbers {
			t.Fatal("standalone toggle did not restore line numbers")
		}
	})
}

func TestGutterMenuLineNumbersResolveFailureLogsAndNotifies(t *testing.T) {
	kernel := &failingEditorPrefsKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithLanguages(t, kernel, []string{"en"})
	root := t.TempDir()
	path := filepath.Join(root, "main.txt")
	if err := os.WriteFile(path, []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := h.openTree(t, root)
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

	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })
	kernel.fail.Store(true)

	if err := h.driver.ClickButton(cell.X-24, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	hit, ok := h.popupHitEntry(h.shared("desktop.contextMenu.showLineNumbers"))
	if !ok {
		t.Fatal("missing Show Line Numbers menu item")
	}
	h.click(center(hit.Bounds))
	h.settle()

	if !h.app.editorPreferences.LineNumbers {
		t.Fatal("LineNumbers changed despite Core resolve failure")
	}
	if h.app.settings.EditorPreferences.LineNumbers != nil {
		t.Fatalf("stored LineNumbers = %v, want nil on resolve failure", h.app.settings.EditorPreferences.LineNumbers)
	}
	if wantNotice := h.shared("desktop.editorPrefs.failed"); h.app.notice != wantNotice {
		t.Fatalf("notice = %q, want %q", h.app.notice, wantNotice)
	}
	wantActions := [][2]string{{"editor.gutter.toggleLineNumbers", string(surfaceContextMenu)}}
	if got := recordedPerformedActions(logger); !slices.Equal(got, wantActions) {
		t.Fatalf("performed actions = %v, want %v", got, wantActions)
	}
	logger.mu.Lock()
	defer logger.mu.Unlock()
	foundFailed := false
	for _, ev := range logger.events {
		if ev.Event == operationFailedEvent && ev.Level == operationFailedLevel && ev.Fields["operation"] == "editor_line_numbers" {
			foundFailed = true
			break
		}
	}
	if !foundFailed {
		t.Fatalf("events = %+v, want %s with operation=editor_line_numbers", logger.events, operationFailedEvent)
	}
}

func TestVirtualDocumentGutterRightClickLeavesNoStaleGutterMenu(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en"})
	h.app.editor.docComments.scanDelay = -1
	p := h.openCommit(dir)

	openVirtual := func(t *testing.T, withDocBlock bool) *document {
		t.Helper()
		doc := pluginservice.VirtualDocument{
			URI:  "lithe-doc://fixture/Virtual.txt",
			Name: "Virtual.txt",
			Text: "alpha\nbeta\n",
		}
		if withDocBlock {
			doc = pluginservice.VirtualDocument{
				URI:  "lithe-doc://fixture/VirtualDoc.java",
				Name: "VirtualDoc.java",
				Text: sampleArrayListJava,
			}
		}
		if err := callOnWindowErr(h, "open virtual document", func(ctx context.Context) error {
			return (pluginWorkbench{app: h.app}).OpenVirtualDocument(ctx, p.root, doc)
		}); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		d := p.docs.byPath(doc.URI)
		if d == nil || !d.virtual {
			t.Fatalf("virtual document %q = %+v, want open virtual document", doc.URI, d)
		}
		if withDocBlock {
			h.await("virtual document doc block rendered", func() bool {
				return d.view.DocBlockCount() == 1 && d.view.ActiveDocBlockCount() == 1
			})
		}
		d.view.GoToNavigation(0, 0, false)
		h.settle()
		return d
	}

	gutterPoint := func(t *testing.T, d *document, lineOffset int) (float32, float32) {
		t.Helper()
		cell, ok := d.view.CaretRect()
		if !ok {
			t.Fatal("the virtual editor has not painted")
		}
		textLeft := d.view.TextLeft()
		if textLeft <= d.lastArea.X+8 {
			t.Fatalf("gutter width too narrow: lastArea.X=%v textLeft=%v", d.lastArea.X, textLeft)
		}
		return (d.lastArea.X + textLeft) / 2, cell.Y + float32(lineOffset)*d.view.LineHeight() + cell.Height/2
	}

	t.Run("without_doc_blocks", func(t *testing.T) {
		d := openVirtual(t, false)
		x, y := gutterPoint(t, d, 1)
		if err := h.driver.ClickButton(x, y, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if d.gutterMenu != nil {
			t.Fatalf("virtual document kept stale d.gutterMenu = %+v after gutter right-click", d.gutterMenu)
		}
		for _, label := range []string{
			h.shared("desktop.contextMenu.showLineNumbers"),
			h.app.text.Commands.ToggleBreakpoint,
			h.shared("desktop.editorMenu.lineHistory"),
		} {
			if h.hasPopupItem(label) {
				t.Fatalf("virtual document gutter right-click unexpectedly showed %q", label)
			}
		}
	})

	t.Run("with_doc_blocks", func(t *testing.T) {
		d := openVirtual(t, true)
		x, y := gutterPoint(t, d, 0)
		if err := h.driver.ClickButton(x, y, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if d.gutterMenu != nil {
			t.Fatalf("virtual document with doc blocks kept stale d.gutterMenu = %+v after gutter right-click", d.gutterMenu)
		}
		if !h.hasPopupItem(h.app.text.Commands.Find) {
			t.Fatal("expected virtual doc-comment context menu Find item")
		}
		for _, label := range []string{
			h.shared("desktop.contextMenu.showLineNumbers"),
			h.app.text.Commands.ToggleBreakpoint,
			h.shared("desktop.editorMenu.lineHistory"),
		} {
			if h.hasPopupItem(label) {
				t.Fatalf("virtual document gutter right-click unexpectedly showed %q", label)
			}
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if d.gutterMenu != nil {
			t.Fatalf("virtual document kept stale d.gutterMenu = %+v after closing menu", d.gutterMenu)
		}
	})
}
