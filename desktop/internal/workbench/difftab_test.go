package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// openDiffTab opens the Diff tab of path, a change of the project's repository, and waits for
// what it reads.
func openDiffTab(t *testing.T, h *harness, p *project, path string) *diffTab {
	t.Helper()
	d := h.app.openDiff(p, changeOf(t, p, path), surfaceButton)
	if d == nil {
		t.Fatalf("no Diff tab opened for %s", path)
	}
	h.await("the diff of "+path, func() bool { return !d.loading })
	h.settle()
	return d
}

func TestDiffTabOpenSelectedSourceLine(t *testing.T) {
	checkDiffTabOpenSelectedSourceLine(t, newHarness(t, &gitKernel{Client: core.NewClient()}), nil)
}

func checkDiffTabOpenSelectedSourceLine(t *testing.T, h *harness, capture func(string)) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(newTestRepository(t))
	if err != nil {
		t.Fatal(err)
	}
	commitLongFile(t, dir, numberedLines(40), func(lines []string) []string {
		lines[24] = "review this line"
		return lines
	})
	p := h.openCommit(dir)
	tab := openDiffTab(t, h, p, "long.txt")
	var opened *document
	for _, split := range []bool{true, false} {
		h.app.selectDiff(p, tab.id)
		h.app.setDiffMode(p, tab, split, false)
		h.redraw()
		h.settle()
		oldSide := tab.after
		if split {
			oldSide = tab.before
		}
		focusDiffSideForTest(t, h, oldSide)
		oldRows := strings.Split(oldSide.view.TextSnapshot().String(), "\n")
		removed := slices.Index(oldRows, "line 25")
		if removed < 0 {
			t.Fatalf("missing removed line in %q", oldRows)
		}
		oldSide.view.GoToLine(removed + 1)
		if err := h.driver.Key(gfx.KeyF4, 0); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if p.selectedDiff(p.docs.group) != tab {
			t.Fatalf("split=%v: removed row moved away from the Diff", split)
		}
		focusDiffSideForTest(t, h, tab.after)
		rows := strings.Split(tab.after.view.TextSnapshot().String(), "\n")
		row := slices.Index(rows, "review this line")
		if row < 0 || row == 24 {
			t.Fatalf("expected folded diff with target in view, got %q", rows)
		}
		tab.after.view.GoToLine(row + 1)
		if line := tab.sourceLine(tab.after); line != 25 {
			t.Fatalf("split=%v source line=%d, status=%q commit=%q staged=%v loading=%v", split, line, tab.change.Status, tab.commit, tab.staged, tab.loading)
		}
		mode := "unified"
		if split {
			mode = "split"
		}
		if capture != nil {
			capture(mode + "-diff")
		}
		if err := h.driver.Key(gfx.KeyF4, 0); err != nil {
			t.Fatal(err)
		}
		h.settleUntil("source editor selected by F4", func() bool { return p.selectedDocument(p.docs.group) != nil })
		doc := p.selectedDocument(p.docs.group)
		if doc.path != filepath.Join(dir, "long.txt") || opened != nil && doc != opened {
			t.Fatalf("split=%v: F4 did not select the expected source tab", split)
		}
		if line, _ := doc.view.Caret(); line != 24 {
			t.Fatalf("split=%v: opened line %d, want 25", split, line+1)
		}
		if capture != nil {
			capture(mode + "-source")
		}
		opened = doc
		doc.view.GoToLine(1)
		h.app.selectDiff(p, tab.id)
		h.redraw()
		focusDiffSideForTest(t, h, tab.after)
		tab.after.view.GoToLine(row + 1)
		h.clickShared("git.openFile")
		h.settle()
		if line, _ := doc.view.Caret(); p.selectedDocument(p.docs.group) != doc || line != 24 {
			t.Fatalf("%s toolbar returned to line %d, want original editor at line 25", mode, line+1)
		}
	}

	history := h.app.openCommitDiff(p, dir, "HEAD", core.GitCommitFile{Path: "long.txt", Status: "A"})
	h.settleUntil("historical file", func() bool { return history != nil && history.after != nil && !history.loading })
	focusDiffSideForTest(t, h, history.after)
	if err := h.driver.Key(gfx.KeyF4, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.selectedDiff(p.docs.group) != history {
		t.Fatal("F4 left the historical comparison")
	}
}

func TestDiffTabOpenSelectedDeletedFile(t *testing.T) {
	dir := newTestRepository(t)
	if err := os.Remove(filepath.Join(dir, "changed.txt")); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	tab := openDiffTab(t, h, p, "changed.txt")
	h.app.setDiffMode(p, tab, true, true)
	h.redraw()
	focusDiffSideForTest(t, h, tab.before)
	generation := tab.openFileGen
	if err := h.driver.Key(gfx.KeyF4, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.selectedDiff(p.docs.group) != tab || len(p.docs.locations) != 0 || tab.openFileGen != generation {
		t.Fatal("opening a deleted file started source navigation")
	}
}

// editorGroups counts the tab groups of the editor area, leaving out the tool window's.
func editorGroups(p *project) int {
	n := 0
	for _, g := range p.terms.bench.Groups {
		if g.ID != toolGroup {
			n++
		}
	}
	return n
}

// diffBlocks counts the differences of the tab that carry a block.
func diffBlocks(d *diffTab) int {
	blocks := 0
	if d.layout != nil {
		for _, f := range d.layout.fragments {
			if f.block != nil {
				blocks++
			}
		}
	}
	return blocks
}

// diffFolds are the folded runs of unchanged lines of the tab.
func diffFolds(d *diffTab) []diffFold {
	if d.layout == nil {
		return nil
	}
	return d.layout.folds
}

// commitLongFile commits long.txt with lines, then writes it again as change makes them.
func commitLongFile(t *testing.T, dir string, lines []string, change func([]string) []string) {
	t.Helper()
	write := func(lines []string) {
		if err := os.WriteFile(filepath.Join(dir, "long.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(lines)
	gitRun(t, dir, "add", "long.txt")
	gitRun(t, dir, "commit", "-m", "long")
	write(change(slices.Clone(lines)))
}

// numberedLines are n lines "line 1" to "line n".
func numberedLines(n int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	return lines
}

func TestDiffTabStagesAndRollsBackABlock(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)

	d := openDiffTab(t, h, p, "changed.txt")
	if d.plan == nil || len(d.plan.Blocks) != 1 || d.file == nil {
		t.Fatalf("diff = %+v, want a tab with one block", d)
	}
	if blocks := diffBlocks(d); blocks != 1 || d.after == nil || d.before != nil {
		t.Fatalf("unified diff has %d blocks, editors %v and %v; want one block in one editor", blocks, d.before, d.after)
	}
	lang := h.app.language()
	if !h.shows("changed.txt") {
		t.Error("the Diff tab does not show the file's name")
	}
	if _, ok := h.findPageHit(i18n.Shared(lang, "git.diff.unified")); !ok {
		t.Error("the Diff tab has no button of the unified view")
	}

	// The checkbox of the block, in the gap before the editor, stages it.
	block := i18n.SharedFormat(lang, "desktop.gitReview.blockN", map[string]string{"n": "1"})
	h.clickNamed(block + " " + i18n.Shared(lang, "git.diff.includeBlock"))
	if got := gitRun(t, dir, "diff", "--cached", "--name-only"); got != "changed.txt" {
		t.Fatalf("staged files after the toggle = %q, want changed.txt", got)
	}
	if !d.plan.Blocks[0].Checked {
		t.Fatalf("the reloaded plan does not show the block as staged: %+v", d.plan.Blocks)
	}

	h.app.toggleDiffBlock(p, d, d.plan.Blocks[0])
	h.settle()
	h.settle()
	if got := gitRun(t, dir, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("staged files after the second toggle = %q, want none", got)
	}
	// Its rollback asks first, in the toolbar, and rolls the block back on the user's word.
	h.clickNamed(block + " " + i18n.Shared(lang, "git.diff.rollbackHunk"))
	if d.confirm != d.plan.Blocks[0].ID {
		t.Fatalf("the rollback did not ask to confirm: %q", d.confirm)
	}
	h.clickNamed(i18n.Shared(lang, "git.rollback.confirm"))
	if got := gitRun(t, dir, "status", "--porcelain"); got != "" {
		t.Fatalf("status after the rollback = %q, want clean", got)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "changed.txt"))
	if string(data) != "first\n" {
		t.Fatalf("file after the block rollback = %q, want the committed text", data)
	}
}

func TestDiffTabSplitViewAnchorsBlocksOnRows(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	d := openDiffTab(t, h, p, "changed.txt")
	h.app.setDiffMode(p, d, true, d.whole)
	h.settle()
	if diffBlocks(d) != 1 || d.before == nil || d.after == nil {
		t.Fatalf("split view has %d blocks, editors %v and %v; want one block in two editors", diffBlocks(d), d.before, d.after)
	}
	for _, f := range d.layout.fragments {
		if f.block != nil && f.before.empty() && f.after.empty() {
			t.Fatalf("split block %+v has no lines on either side", f)
		}
	}
	// The before editor shows the version of HEAD, the after editor the working tree's.
	if before, after := d.layout.before.text, d.layout.after.text; !strings.Contains(string(before), "first") || strings.Contains(string(after), "first") {
		t.Fatalf("before side %q, after side %q", before, after)
	}
	if !p.diffs.split {
		t.Fatal("the next Diff tab does not open side by side after the switch")
	}
}

// The Diff tab is a tab of the editor area like a file's: it is selected in its group, is not
// opened twice for one change, splits off into a group of its own and closes with its group.
func TestDiffTabIsAnEditorTab(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.app.openFile(p, filepath.Join(dir, "changed.txt"))
	h.settle()

	d := openDiffTab(t, h, p, "changed.txt")
	member := diffMember(d.id)
	g := p.terms.bench.GroupOf(member)
	if g == nil || g.Selected != member || len(g.Members) != 2 {
		t.Fatalf("the Diff tab is not the selected tab beside the file: %+v", g)
	}
	if h.app.focus != (focusTarget{diff: d.id}) {
		t.Fatalf("focus %+v, want the Diff tab", h.app.focus)
	}
	if again := h.app.openDiff(p, changeOf(t, p, "changed.txt"), surfaceButton); again != d || len(p.diffs.list) != 1 {
		t.Fatalf("opening the change again made another tab: %d tabs", len(p.diffs.list))
	}
	h.await("the diff read again", func() bool { return !d.loading })

	first := g.ID
	h.app.dropTab(member, dropTarget{kind: dropSplit, group: first, edge: edgeRight})
	h.settle()
	g = p.terms.bench.GroupOf(member)
	if g == nil || g.ID == first || editorGroups(p) != 2 {
		t.Fatalf("after the split the Diff tab is in %+v of %d groups", g, editorGroups(p))
	}
	if _, ok := h.findPageHit(i18n.Shared(h.app.language(), "git.diff.unified")); !ok {
		t.Fatal("the split-off group does not show the Diff tab")
	}

	h.app.closeDiffTab(p, d.id)
	h.settle()
	if p.terms.bench.GroupOf(member) != nil || len(p.diffs.list) != 0 || editorGroups(p) != 1 {
		t.Fatalf("after closing, %d tabs in %d groups", len(p.diffs.list), editorGroups(p))
	}
}

// A long file folds the unchanged lines between its differences; the user steps through the
// differences, opens a fold, shows the whole file and steps to the next changed file.
func TestDiffTabFoldsAndStepsThroughDifferences(t *testing.T) {
	dir := newTestRepository(t)
	commitLongFile(t, dir, numberedLines(40), func(lines []string) []string {
		lines[4], lines[34] = "line five", "line thirty-five"
		return lines
	})
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)

	d := openDiffTab(t, h, p, "long.txt")
	if d.file == nil || d.differences() != 2 || d.current != 0 {
		t.Fatalf("diff has %d differences, at %d; want 2, at the first", d.differences(), d.current)
	}
	folds := diffFolds(d)
	if len(folds) == 0 {
		t.Fatalf("no fold over the unchanged lines: %+v", d.layout)
	}
	label := i18n.SharedFormat(h.app.language(), "native.lldUnchangedLines", map[string]string{"arg1": fmt.Sprint(folds[0].hidden)})
	if !h.shows(label) && !h.shows(i18n.SharedFormat(h.app.language(), "git.diff.differences", map[string]string{"count": "2"})) {
		t.Errorf("the Diff tab shows neither the fold %q nor the count of differences", label)
	}

	d.step(1)
	if d.current != 1 {
		t.Fatalf("after the next difference the tab stands at %d", d.current)
	}
	d.step(1)
	if d.current != 1 {
		t.Fatalf("the next difference went past the last to %d", d.current)
	}

	h.app.revealDiff(d, folds[0].at, diffReveal{all: true})
	if len(diffFolds(d)) != len(folds)-1 {
		t.Fatalf("opening a fold left %d of %d folds", len(diffFolds(d)), len(folds))
	}
	h.app.setDiffMode(p, d, d.split, true)
	if len(diffFolds(d)) != 0 || !p.diffs.whole {
		t.Fatalf("the whole file still folds %d runs", len(diffFolds(d)))
	}
	h.app.setDiffMode(p, d, true, false)
	if len(diffFolds(d)) == 0 || d.differences() != 2 {
		t.Fatalf("side by side, folded: %d folds, %d differences", len(diffFolds(d)), d.differences())
	}

	if len(d.files) != 2 {
		t.Fatalf("the tab steps through %d files, want long.txt and changed.txt", len(d.files))
	}
	by := 1
	if d.fileIndex() == 1 {
		by = -1
	}
	h.app.stepFile(p, d, by)
	h.await("the next file's diff", func() bool { return !d.loading })
	if d.change.Path != "changed.txt" || d.file == nil || len(p.diffs.list) != 1 {
		t.Fatalf("the next file is %q in %d tabs", d.change.Path, len(p.diffs.list))
	}
}

// TestDiffTabShowsTheDifferenceRightAfterTheFoldToggle switches a long file between folded and
// whole and back with the toolbar button, and wants the difference shown after the click alone:
// the jump from the top to the middle of the file used to leave the rows blank until the
// pointer moved.
func TestDiffTabShowsTheDifferenceRightAfterTheFoldToggle(t *testing.T) {
	dir := newTestRepository(t)
	lines := numberedLines(300)
	lines[200] = "line two hundred and one"
	commitLongFile(t, dir, numberedLines(300), func(changed []string) []string {
		changed[200] = lines[200]
		return changed
	})
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	d := openDiffTab(t, h, p, "long.txt")
	if d.whole || !h.shows(lines[200]) {
		t.Fatalf("the folded diff does not show the difference %q", lines[200])
	}
	toggle := i18n.Shared(h.app.language(), "native.collapseUnchangedFragments")
	for _, whole := range []bool{true, false, true} {
		h.clickNamed(toggle)
		if d.whole != whole {
			t.Fatalf("after the click the diff is whole %v, want %v", d.whole, whole)
		}
		if !h.shows(lines[200]) || !h.shows(lines[199]) {
			t.Fatalf("whole %v: the difference %q and the line above it are not shown after the click", whole, lines[200])
		}
	}
}

// Side by side the two editors scroll in step: scrolled past lines the working tree inserted,
// the before side stands that many lines higher than the after side.
func TestDiffTabSidesScrollInStep(t *testing.T) {
	dir := newTestRepository(t)
	commitLongFile(t, dir, numberedLines(300), func(lines []string) []string {
		inserted := make([]string, 50)
		for i := range inserted {
			inserted[i] = fmt.Sprintf("inserted %d", i+1)
		}
		return slices.Insert(lines, 100, inserted...)
	})
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	d := openDiffTab(t, h, p, "long.txt")
	h.app.setDiffMode(p, d, true, true)
	h.app.invalidator.Invalidate()
	h.settle()
	if d.before == nil || d.after == nil || d.differences() != 1 {
		t.Fatalf("split diff has editors %v and %v and %d differences", d.before, d.after, d.differences())
	}
	if diffCount := i18n.SharedFormat(h.app.language(), "git.diff.differences", map[string]string{"count": "1"}); !h.shows(diffCount) {
		t.Fatalf("split diff with 1 difference does not show %q", diffCount)
	}
	lineH := d.after.view.LineHeight()
	if lineH <= 0 {
		t.Fatal("the after editor was not painted")
	}
	d.after.view.SetScrollOffset(0, 250*lineH)
	h.app.invalidator.Invalidate()
	h.settle()
	h.settle()
	_, before := d.before.view.ScrollOffset()
	_, after := d.after.view.ScrollOffset()
	if after != 250*lineH || before != after-50*lineH {
		t.Fatalf("after side at %v, before side at %v; want the before side 50 lines higher", after/lineH, before/lineH)
	}
	// The user scrolls the before side back: the after side follows it.
	d.before.view.SetScrollOffset(0, 120*lineH)
	h.app.invalidator.Invalidate()
	h.settle()
	h.settle()
	if _, after := d.after.view.ScrollOffset(); after != 170*lineH {
		t.Fatalf("after side at %v following the before side at 120, want 170", after/lineH)
	}
}

// TestDiffTabFindsIgnoresWhitespaceAndEditsTheWorkingCopy: side by side, the find bar finds
// text on either side, whatever its case. Ignoring whitespace drops a change that only
// re-indents and reads the file without a block plan; then, with the file open, an edit on
// the right side goes into the file's document.
func TestDiffTabFindsIgnoresWhitespaceAndEditsTheWorkingCopy(t *testing.T) {
	dir := newTestRepository(t)
	commitLongFile(t, dir, numberedLines(20), func(lines []string) []string {
		lines[2], lines[10] = "    line 3", "line eleven Ⱥ"
		return lines
	})
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.app.openFile(p, filepath.Join(dir, "long.txt"))
	h.settle()

	d := openDiffTab(t, h, p, "long.txt")
	if d.differences() != 2 {
		t.Fatalf("the diff has %d differences, want the indent and the word", d.differences())
	}

	h.app.setDiffMode(p, d, true, false)
	h.settle()
	d.find.open = true
	find := func(query string, want *editorview.View) {
		t.Helper()
		d.find.field.SetText(query)
		h.app.refreshDiffFind(p, d)
		h.await("the matches of "+query, func() bool { return !d.find.pending })
		if m := d.find.matches; len(m) != 1 || m[0].view != want {
			t.Fatalf("the find bar found %+v for %q, want one match in %p", m, query, want)
		}
	}
	find("ELEVEN", d.after.view)
	find("line 11", d.before.view)
	// Ⱥ lowercases to ⱥ, which takes a byte more; Core folds case on the text as it is.
	find("ⱥ", d.after.view)
	h.app.stepDiffFind(d, 1)
	if d.find.current != 0 {
		t.Fatalf("stepping past the only match went to %d", d.find.current)
	}
	d.closeDiffFind()

	// The side stays read only while the block plan stages and rolls back blocks of the file on disk.
	if d.plan == nil || d.after == nil || !d.after.view.ReadOnly() {
		t.Fatalf("with a block plan (%v) the side is editable", d.plan != nil)
	}

	h.app.setDiffWhitespace(p, d, true)
	h.await("the diff without whitespace", func() bool { return !d.loading })
	h.settle()
	if !d.ignoreSpace || d.differences() != 1 {
		t.Fatalf("ignoring whitespace: %v, %d differences, want only the word", d.ignoreSpace, d.differences())
	}
	if d.after == nil || d.after.view.ReadOnly() {
		t.Fatal("without a block plan the working copy's side is read only while its file is open")
	}
	if !d.after.view.ApplyEdit(editorview.Edit{StartLine: 0, EndLine: 0, Text: "// edited\n"}, true) {
		t.Fatal("the edit did not apply to the side")
	}
	doc := p.docs.byPath(filepath.Join(dir, "long.txt"))
	if text, _ := doc.view.Text(); !strings.HasPrefix(string(text), "// edited\nline 1\n") {
		t.Fatalf("the document did not get the side's edit: %q", text[:min(len(text), 30)])
	}
	focusDiffSideForTest(t, h, d.after)
	d.after.view.GoToLine(12)
	if err := h.driver.Key(gfx.KeyF4, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if line, _ := doc.view.Caret(); p.selectedDocument(p.docs.group) != doc || line != 11 || !doc.dirty() {
		t.Fatalf("F4 from live buffer selected line %d, want the dirty editor at line 12", line+1)
	}
}

// Issue #2793 in the Diff tab: with a query in the find bar, typing in the editable working
// copy's side used to search again and select the first match, so the caret jumped away and the
// next keystroke overwrote the match. An edit refreshes the marks and the count only; Next then
// lands on the first match after the caret, not on the first match of the side.
func TestDiffTabFindKeepsTheSelectionWhileTheSideIsEdited(t *testing.T) {
	dir := newTestRepository(t)
	commitLongFile(t, dir, numberedLines(20), func(lines []string) []string {
		lines[2], lines[10], lines[15] = "    line 3", "line eleven", "line sixteen eleven"
		return lines
	})
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.app.openFile(p, filepath.Join(dir, "long.txt"))
	h.settle()
	d := openDiffTab(t, h, p, "long.txt")
	h.app.setDiffMode(p, d, true, false)
	h.app.setDiffWhitespace(p, d, true)
	h.await("the diff without whitespace", func() bool { return !d.loading })
	h.settle()
	if d.after == nil || d.after.view.ReadOnly() {
		t.Fatal("the working copy's side is read only")
	}
	after := d.after.view

	d.find.open = true
	d.find.field.SetText("eleven")
	h.app.refreshDiffFind(p, d)
	h.await("the matches of eleven", func() bool { return !d.find.pending && len(d.find.matches) == 2 })
	match := d.find.matches[0]
	// A new query still selects its match.
	if start, end := after.Selection(); match.view != after || start != match.start || end != match.end {
		t.Fatalf("query selection = %d..%d in %p, want %d..%d in %p", start, end, after, match.start, match.end, match.view)
	}

	h.click(center(h.hit(d.after.hit)))
	h.settleChain()
	if got := h.driver.Snapshot().Focused; got != d.after.hit {
		t.Fatalf("focused control = %v, want the working copy's side %v", got, d.after.hit)
	}
	// The caret goes between the two matches, so the first match after it is the second one.
	caret := strings.Index(after.TextSnapshot().String(), "line 12\n")
	if caret < 0 {
		t.Fatal("the side does not show line 12")
	}
	after.SetSelection(caret, caret)
	if err := h.driver.Type("x"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	caret += len("x")
	h.await("the matches after typing", func() bool {
		return !d.find.pending && d.find.diffFindCurrent(d.find.field.Text(), d.diffFindViews())
	})
	if got := after.TextSnapshot().String(); !strings.Contains(got, "\nxline 12\n") {
		t.Fatalf("the side did not get the typed text: %q", got)
	}
	if start, end := after.Selection(); start != caret || end != caret {
		t.Fatalf("typing moved the side's selection to %d..%d, want caret %d", start, end, caret)
	}
	if len(d.find.matches) != 2 {
		t.Fatalf("matches after typing = %d, want 2", len(d.find.matches))
	}

	h.app.stepDiffFind(d, 1)
	match = d.find.matches[1]
	if start, end := after.Selection(); start != match.start || end != match.end {
		t.Fatalf("next after typing = %d..%d, want the match after the caret %d..%d", start, end, match.start, match.end)
	}
	h.app.stepDiffFind(d, -1)
	match = d.find.matches[0]
	if start, end := after.Selection(); start != match.start || end != match.end {
		t.Fatalf("previous after next = %d..%d, want the first match %d..%d", start, end, match.start, match.end)
	}

	// Past the side's last match, Next wraps across both sides to the before side's first match
	// and Previous goes to the nearest match before the caret, not to the side's own first.
	d.find.field.SetText("line 2")
	h.app.refreshDiffFind(p, d)
	h.await("the matches of line 2", func() bool { return !d.find.pending && len(d.find.matches) == 3 })
	if d.find.matches[0].view == after || d.find.matches[2].view != after {
		t.Fatal("line 2 does not match on both sides")
	}
	typeAtEnd := func() {
		t.Helper()
		end := len(after.TextSnapshot().String())
		after.SetSelection(end, end)
		if err := h.driver.Type("x"); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
		h.await("the matches after typing at the end", func() bool {
			return !d.find.pending && d.find.diffFindCurrent(d.find.field.Text(), d.diffFindViews())
		})
	}
	for _, step := range []struct {
		by   int
		want int
	}{{1, 0}, {-1, 2}} {
		typeAtEnd()
		h.app.stepDiffFind(d, step.by)
		match = d.find.matches[step.want]
		if start, end := match.view.Selection(); start != match.start || end != match.end || d.find.current != step.want {
			t.Fatalf("step %d after typing at the end = match %d (%d..%d), want match %d %d..%d", step.by, d.find.current, start, end, step.want, match.start, match.end)
		}
	}
}

func TestDiffSettingsMenuUsesExistingWhitespaceAndCloseActions(t *testing.T) {
	root := newTestRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openCommit(root)
	tab := openDiffTab(t, h, p, "changed.txt")
	h.clickNamed(h.shared("native.diffSettings"))
	if !tab.settingsOpen {
		t.Fatal("the settings menu did not open")
	}
	h.clickNamed(h.shared("git.diff.ignoreWhitespace"))
	h.await("whitespace diff", func() bool { return !tab.loading && tab.ignoreSpace })
	h.clickNamed(h.shared("native.diffSettings"))
	h.clickNamed(h.shared("desktop.diff.keepWhitespace"))
	h.await("whitespace restored", func() bool { return !tab.loading && !tab.ignoreSpace })
	h.clickNamed(h.shared("native.diffSettings"))
	h.clickNamed(h.shared("native.closeDiff"))
	h.settleChain()
	if len(p.diffs.list) != 0 {
		t.Fatal("Close diff kept the tab alive")
	}
}

func TestDiffTabUntrackedFileDoesNotEditOrAutosaveOnOpenAndReload(t *testing.T) {
	dir := newTestRepository(t)
	cases := []struct {
		name string
		body string
	}{
		{name: "untracked_lf.txt", body: "alpha\nbeta\n"},
		{name: "untracked_crlf.txt", body: "alpha\r\nbeta\r\n"},
	}
	for _, tc := range cases {
		if err := os.WriteFile(filepath.Join(dir, tc.name), []byte(tc.body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openCommit(dir)

	for _, tc := range cases {
		fullPath := filepath.Join(dir, tc.name)
		tab := openDiffTab(t, h, p, tc.name)
		h.await("tabless document for "+tc.name, func() bool { return p.docs.byPath(fullPath) != nil })
		h.settle()

		doc := p.docs.byPath(fullPath)
		if doc == nil || !doc.tabless {
			t.Fatalf("%s: expected tabless document, got %+v", tc.name, doc)
		}
		for round := range 3 {
			if doc.dirty() {
				t.Fatalf("%s round %d: document became dirty with %q", tc.name, round, doc.view.TextSnapshot().String())
			}
			if doc.autoSaveTimer != nil {
				t.Fatalf("%s round %d: autosave was scheduled without user edits", tc.name, round)
			}
			if got := doc.view.TextSnapshot().String(); got != tc.body {
				t.Fatalf("%s round %d: document text = %q, want %q", tc.name, round, got, tc.body)
			}
			diskBytes, err := os.ReadFile(fullPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(diskBytes) != tc.body {
				t.Fatalf("%s round %d: file on disk changed to %q, want %q", tc.name, round, string(diskBytes), tc.body)
			}
			h.app.reloadDiffsOfPath(p, fullPath)
			h.await("reloaded diff for "+tc.name, func() bool { return !tab.loading })
			h.settle()
		}

		h.app.closeDiffTab(p, tab.id)
		h.settle()
		if p.docs.byPath(fullPath) != nil {
			t.Fatalf("%s: closing an unedited diff tab left its tabless document open", tc.name)
		}
	}
}

func TestDiffTabFindShortcutOpensAndClosesSearchBar(t *testing.T) {
	dir := newTestRepository(t)
	commitLongFile(t, dir, numberedLines(20), func(lines []string) []string {
		lines[10] = "line eleven needle"
		return lines
	})
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	// Keep a regular document open alongside the Diff tab so the window shortcut must
	// target the active Diff tab rather than the background document.
	h.app.openFile(p, filepath.Join(dir, "long.txt"))
	h.settle()
	doc := p.docs.byPath(filepath.Join(dir, "long.txt"))
	if doc == nil {
		t.Fatal("expected long.txt document to be open")
	}

	tab := openDiffTab(t, h, p, "long.txt")
	if tab.find.open {
		t.Fatal("diff find bar should start closed")
	}

	// Primary+F must open the active Diff tab's find bar even when focus is not inside a diff editor.
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
		t.Fatalf("Primary+F handled=%v err=%v", handled, err)
	}
	h.settle()
	if !tab.find.open {
		t.Fatal("Primary+F did not open the Diff tab find bar")
	}
	if doc.find.open {
		t.Fatal("Primary+F opened the background document find bar instead of the active Diff tab")
	}

	if err := h.driver.Type("needle"); err != nil {
		t.Fatal(err)
	}
	h.settleUntil("typed Diff query selects its only match", func() bool {
		return !tab.find.pending && len(tab.find.matches) == 1 && tab.after.view.SelectedText() == "needle"
	})

	// Escape in the Diff find field closes the find bar.
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if tab.find.open {
		t.Fatal("Escape did not close the Diff tab find bar")
	}
}

func focusDiffSideForTest(t *testing.T, h *harness, e *diffEditor) {
	t.Helper()
	if e == nil {
		t.Fatal("nil diff editor")
	}
	bounds := h.hit(e.hit)
	h.click(center(bounds))
	h.settle()
	if got := h.driver.Snapshot().Focused; got != e.hit {
		var gotLabel string
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.ID == got {
				gotLabel = hit.Label
			}
		}
		t.Fatalf("focused control = %v (%q) after clicking %v (bounds=%+v), want diff editor hit %v (%q)", got, gotLabel, center(bounds), bounds, e.hit, e.label)
	}
}

func TestDiffTabEditorShortcutsCopyAndSelectAll(t *testing.T) {
	dir := newTestRepository(t)
	commitLongFile(t, dir, numberedLines(20), func(lines []string) []string {
		lines[2] = "    line 3"
		lines[10] = "line eleven needle"
		return lines
	})
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	docPath := filepath.Join(dir, "long.txt")
	h.app.openFile(p, docPath)
	h.settle()
	doc := p.docs.byPath(docPath)
	if doc == nil {
		t.Fatal("expected long.txt document to be open")
	}

	d := openDiffTab(t, h, p, "long.txt")
	h.app.setDiffMode(p, d, true, true)
	h.app.invalidator.Invalidate()
	h.settle()
	// Ignore whitespace so the right side has no block plan and mirrors edits to doc.
	h.app.setDiffWhitespace(p, d, true)
	h.await("whitespace-ignored writable diff", func() bool { return !d.loading })
	h.settle()
	if d.before == nil || d.after == nil || !d.before.view.ReadOnly() || d.after.view.ReadOnly() {
		t.Fatalf("unexpected diff editor read-only state: before=%v after=%v", d.before, d.after)
	}

	// Copy selected text from the right (after) diff editor.
	focusDiffSideForTest(t, h, d.after)
	afterText := d.after.view.TextSnapshot().String()
	needleStart := strings.Index(afterText, "needle")
	if needleStart < 0 {
		t.Fatalf("missing needle in after text %q", afterText)
	}
	d.after.view.SetSelection(needleStart, needleStart+len("needle"))
	h.driver.SetClipboard("")
	handled, err := h.driver.ShortcutChord(primaryModifier(), 'c')
	if err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !handled {
		t.Fatal("Primary+C on right diff editor was not handled")
	}
	if got := h.driver.Clipboard(); got != "needle" {
		t.Fatalf("right diff editor copied %q, want %q", got, "needle")
	}

	// Copy selected text from the left (before) diff editor.
	focusDiffSideForTest(t, h, d.before)
	beforeText := d.before.view.TextSnapshot().String()
	elevenStart := strings.Index(beforeText, "line 11")
	if elevenStart < 0 {
		t.Fatalf("missing line 11 in before text %q", beforeText)
	}
	d.before.view.SetSelection(elevenStart, elevenStart+len("line 11"))
	h.driver.SetClipboard("")
	handled, err = h.driver.ShortcutChord(primaryModifier(), 'c')
	if err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !handled {
		t.Fatal("Primary+C on left diff editor was not handled")
	}
	if got := h.driver.Clipboard(); got != "line 11" {
		t.Fatalf("left diff editor copied %q, want %q", got, "line 11")
	}

	// Primary+A selects all text in the focused left diff editor.
	handled, err = h.driver.ShortcutChord(primaryModifier(), 'a')
	if err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !handled {
		t.Fatal("Primary+A on left diff editor was not handled")
	}
	if got := d.before.view.SelectedText(); got != beforeText {
		t.Fatalf("Primary+A selected %d bytes, want %d", len(got), len(beforeText))
	}

	// Primary+V on read-only left diff editor must not alter its text.
	h.driver.SetClipboard("INSERTED")
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := d.before.view.TextSnapshot().String(); got != beforeText {
		t.Fatalf("Primary+V modified read-only before editor: %q", got)
	}

	// Primary+Z on writable right diff editor undoes via the underlying document.
	focusDiffSideForTest(t, h, d.after)
	d.after.view.SetSelection(needleStart, needleStart)
	if err := h.driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !strings.Contains(doc.view.TextSnapshot().String(), "Xneedle") {
		t.Fatalf("typing in writable after editor did not mirror to document: %q", doc.view.TextSnapshot().String())
	}
	handled, err = h.driver.ShortcutChord(primaryModifier(), 'z')
	if err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !handled {
		t.Fatal("Primary+Z on writable after editor was not handled")
	}
	if got := doc.view.TextSnapshot().String(); got != afterText {
		t.Fatalf("Primary+Z did not undo mirrored edit on document: got %q, want %q", got, afterText)
	}
	if got := d.after.view.TextSnapshot().String(); got != afterText {
		t.Fatalf("Primary+Z did not sync after editor with document: got %q, want %q", got, afterText)
	}
}

func TestDiffTabFindPopulatesSelectedText(t *testing.T) {
	dir := newTestRepository(t)
	longLine := strings.Repeat("x", searchSelectionMaxBytes+16)
	lines := numberedLines(20)
	lines[18] = longLine
	commitLongFile(t, dir, lines, func(next []string) []string {
		next[10] = "line eleven afterToken"
		return next
	})
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)

	d := openDiffTab(t, h, p, "long.txt")
	h.app.setDiffMode(p, d, true, true)
	h.app.invalidator.Invalidate()
	h.settle()

	// Right side selection populates Cmd/Ctrl+F and selects the query so typing replaces it.
	focusDiffSideForTest(t, h, d.after)
	afterText := d.after.view.TextSnapshot().String()
	tokenStart := strings.Index(afterText, "afterToken")
	if tokenStart < 0 {
		t.Fatalf("missing afterToken in %q", afterText)
	}
	d.after.view.SetSelection(tokenStart, tokenStart+len("afterToken"))
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
		t.Fatalf("Primary+F handled=%v err=%v", handled, err)
	}
	h.settleChain()
	h.await("afterToken matches", func() bool { return !d.find.pending && len(d.find.matches) == 1 })
	if !d.find.open || d.find.field.Text() != "afterToken" {
		t.Fatalf("after selection find open=%v query=%q, want %q", d.find.open, d.find.field.Text(), "afterToken")
	}
	if err := h.driver.Type("line 11"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("replaced query matches", func() bool { return !d.find.pending && d.find.field.Text() == "line 11" && len(d.find.matches) == 1 })

	// Left side selection populates Primary+F even when the find bar is already open.
	focusDiffSideForTest(t, h, d.before)
	beforeText := d.before.view.TextSnapshot().String()
	leftStart := strings.Index(beforeText, "line 10")
	if leftStart < 0 {
		t.Fatalf("missing line 10 in %q", beforeText)
	}
	d.before.view.SetSelection(leftStart, leftStart+len("line 10"))
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
		t.Fatalf("Primary+F on left editor handled=%v err=%v", handled, err)
	}
	h.settleChain()
	h.await("left selection matches", func() bool { return !d.find.pending && d.find.field.Text() == "line 10" && len(d.find.matches) == 2 })

	// Reopening Primary+F when the selection is merely the current case-insensitive match keeps the query.
	d.find.field.SetText("LINE 10")
	h.app.refreshDiffFind(p, d)
	h.await("case-insensitive match selected", func() bool { return !d.find.pending && len(d.find.matches) == 2 })
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
		t.Fatalf("Primary+F on current match handled=%v err=%v", handled, err)
	}
	h.settleChain()
	if got := d.find.field.Text(); got != "LINE 10" {
		t.Fatalf("reopening on current match overwrote query with %q, want %q", got, "LINE 10")
	}

	// Multi-line and over-limit selections keep the previous query.
	d.before.view.SetSelection(0, len("line 1\nline 2"))
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
		t.Fatalf("Primary+F on multi-line handled=%v err=%v", handled, err)
	}
	h.settleChain()
	if got := d.find.field.Text(); got != "LINE 10" {
		t.Fatalf("multi-line selection overwrote query with %q, want %q", got, "LINE 10")
	}
	longStart := strings.Index(beforeText, longLine)
	if longStart < 0 {
		t.Fatalf("missing longLine in before text")
	}
	d.before.view.SetSelection(longStart, longStart+len(longLine))
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
		t.Fatalf("Primary+F on over-limit selection handled=%v err=%v", handled, err)
	}
	h.settleChain()
	if got := d.find.field.Text(); got != "LINE 10" {
		t.Fatalf("over-limit selection overwrote query with %q, want %q", got, "LINE 10")
	}

	// With a selection left on the left side, focusing the right side with an empty selection
	// must NOT pull the left side's stale selection.
	lineTwoStart := strings.Index(beforeText, "line 2")
	d.before.view.SetSelection(lineTwoStart, lineTwoStart+len("line 2"))
	focusDiffSideForTest(t, h, d.after)
	d.after.view.SetSelection(0, 0)
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
		t.Fatalf("Primary+F on empty right selection handled=%v err=%v", handled, err)
	}
	h.settleChain()
	if got := d.find.field.Text(); got != "LINE 10" {
		t.Fatalf("empty right selection pulled stale left selection %q, want %q", got, "LINE 10")
	}

	// Clicking the toolbar Find button after selecting in the left editor still uses lastFocused's selection.
	d.closeDiffFind()
	h.settle()
	focusDiffSideForTest(t, h, d.before)
	d.before.view.SetSelection(lineTwoStart, lineTwoStart+len("line 2"))
	h.clickShared("desktop.diffFind.open")
	h.settleChain()
	h.await("toolbar open matches", func() bool { return !d.find.pending && len(d.find.matches) == 4 })
	if got := d.find.field.Text(); got != "line 2" {
		t.Fatalf("toolbar Find button query=%q, want %q", got, "line 2")
	}

	// Reopening when lastFocused moved to the right side with an empty selection and focus has
	// left the editor (e.g. inside the find field) must NOT fall back to the stale left selection.
	focusDiffSideForTest(t, h, d.after)
	d.after.view.SetSelection(0, 0)
	d.find.field.SetText("keepQuery")
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
		t.Fatalf("Primary+F handled=%v err=%v", handled, err)
	}
	h.settleChain()
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if got := d.find.field.Text(); got != "keepQuery" {
		t.Fatalf("find-field reopen with empty lastFocused pulled stale left selection %q, want %q", got, "keepQuery")
	}

	// Local History diff tabs have no diffFindBar and must not open hidden find state on Primary+F.
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	d.commit = localHistoryDiffKey
	focusDiffSideForTest(t, h, d.after)
	if result, handled := h.app.diffShortcut(gfx.KeyEvent{Target: d.after.hit, Text: "f", Modifiers: primaryModifier()}); handled || result.Handled || d.find.open {
		t.Fatalf("local history diff should ignore diffFindChord: handled=%v result=%+v find.open=%v", handled, result, d.find.open)
	}
}
