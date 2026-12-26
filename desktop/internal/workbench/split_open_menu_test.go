package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
)

func popupMenuItemHit(t *testing.T, h *harness, label string) gfx.Hit {
	t.Helper()
	var found *gfx.Hit
	hits := h.driver.Snapshot().Hits
	for i := range hits {
		if hits[i].Role == gfx.RoleMenuItem && hits[i].Label == label && !hits[i].IsLabel && (found == nil || hits[i].Layer > found.Layer) {
			found = &hits[i]
		}
	}
	if found == nil {
		t.Fatalf("the open menu has no item named %q", label)
		return gfx.Hit{}
	}
	return *found
}

func writeSplitOpenTestFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTabMenuMoveToRightGroupMovesTabWithoutDuplicating(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	docs, leftGroup := h.openTabs(t, 3)
	p := h.app.project

	// Create a right split holding docs[2] so leftGroup=[docs[0], docs[1]] | rightGroup=[docs[2]].
	h.rightClickAt(h.tabHit(docs[2].name))
	h.clickNamed(h.shared("desktop.contextMenu.split"))
	h.clickNamed(h.shared("desktop.contextMenu.splitMoveRight"))
	h.settle()
	if got := editorGroups(p); got != 2 {
		t.Fatalf("editor groups after initial split = %d, want 2", got)
	}
	right := p.terms.bench.GroupOf(documentMember(docs[2].id))
	if right == nil || right.ID == leftGroup {
		t.Fatalf("right group = %+v, want distinct from %s", right, leftGroup)
	}
	rightGroup := right.ID

	// Move docs[1] from leftGroup into the existing rightGroup.
	h.rightClickAt(h.tabHit(docs[1].name))
	h.clickNamed(h.shared("desktop.contextMenu.split"))
	moveLabel := h.shared("desktop.contextMenu.moveToRightGroup")
	if hit := popupMenuItemHit(t, h, moveLabel); hit.Disabled {
		t.Fatalf("%q is disabled for left group tab", moveLabel)
	}
	h.click(center(h.popupHit(moveLabel)))
	h.settle()

	if got := editorGroups(p); got != 2 {
		t.Fatalf("editor groups after Move to Right Group = %d, want 2", got)
	}
	gLeft := p.terms.bench.Group(leftGroup)
	gRight := p.terms.bench.Group(rightGroup)
	if gLeft == nil || !slices.Equal(gLeft.Members, []string{documentMember(docs[0].id)}) {
		t.Fatalf("left group members = %+v, want only %s", gLeft, documentMember(docs[0].id))
	}
	wantRight := []string{documentMember(docs[2].id), documentMember(docs[1].id)}
	if gRight == nil || !slices.Equal(gRight.Members, wantRight) || gRight.Selected != documentMember(docs[1].id) {
		t.Fatalf("right group = %+v, want %v with %s selected", gRight, wantRight, documentMember(docs[1].id))
	}
	if p.docs.group != rightGroup {
		t.Fatalf("focused group = %q, want %q", p.docs.group, rightGroup)
	}

	// Move the last remaining tab in leftGroup into rightGroup; leftGroup collapses cleanly.
	h.rightClickAt(h.tabHit(docs[0].name))
	h.clickNamed(h.shared("desktop.contextMenu.split"))
	if hit := popupMenuItemHit(t, h, h.shared("desktop.contextMenu.splitMoveRight")); !hit.Disabled {
		t.Fatal("Split and Move Right should be disabled on the sole tab of a group")
	}
	if hit := popupMenuItemHit(t, h, moveLabel); hit.Disabled {
		t.Fatalf("%q should be enabled on the sole tab when a right group exists", moveLabel)
	}
	h.click(center(h.popupHit(moveLabel)))
	h.settle()

	if got := editorGroups(p); got != 1 {
		t.Fatalf("editor groups after moving last tab = %d, want 1", got)
	}
	gRight = p.terms.bench.Group(rightGroup)
	wantAll := []string{documentMember(docs[2].id), documentMember(docs[1].id), documentMember(docs[0].id)}
	if gRight == nil || !slices.Equal(gRight.Members, wantAll) || gRight.Selected != documentMember(docs[0].id) {
		t.Fatalf("remaining right group = %+v, want %v", gRight, wantAll)
	}

	// With no group to the right, Move to Right Group is disabled.
	h.rightClickAt(h.tabHit(docs[0].name))
	h.clickNamed(h.shared("desktop.contextMenu.split"))
	if hit := popupMenuItemHit(t, h, moveLabel); !hit.Disabled {
		t.Fatalf("%q should be disabled when there is no group to the right", moveLabel)
	}
}

func TestProjectTreeOpenInRightSplitCreatesAndReusesRightGroup(t *testing.T) {
	root := t.TempDir()
	writeSplitOpenTestFiles(t, root, map[string]string{
		"a.txt": "alpha\n",
		"b.txt": "beta\n",
		"c.txt": "gamma\n",
	})
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)

	pathA := filepath.Join(root, "a.txt")
	pathB := filepath.Join(root, "b.txt")
	pathC := filepath.Join(root, "c.txt")

	h.app.openFile(p, pathA)
	h.await("a.txt opened", func() bool { return p.docs.byPath(pathA) != nil })
	h.settle()
	leftGroup := p.docs.group

	// Opening b.txt in right split from the project tree creates a right split when none exists.
	h.rightClickAt(h.treeRowHit("b.txt").Bounds)
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.openInRightSplit"))))
	h.await("b.txt opened in right split", func() bool { return p.docs.byPath(pathB) != nil })
	h.settle()

	if got := editorGroups(p); got != 2 || p.terms.layout == nil || p.terms.layout.leaf() || !p.terms.layout.row {
		t.Fatalf("layout = %+v (groups=%d), want 2 side-by-side groups", p.terms.layout, got)
	}
	docA := p.docs.byPath(pathA)
	docB := p.docs.byPath(pathB)
	gB := p.terms.bench.GroupOf(documentMember(docB.id))
	if gB == nil || gB.ID == leftGroup {
		t.Fatalf("b.txt group = %+v, want distinct right group from %s", gB, leftGroup)
	}
	rightGroup := gB.ID
	if gA := p.terms.bench.GroupOf(documentMember(docA.id)); gA == nil || gA.ID != leftGroup {
		t.Fatalf("a.txt group = %+v, want %s", gA, leftGroup)
	}

	// Re-focus the left group, then open c.txt in right split: it must reuse rightGroup rather than splitting again.
	h.app.selectDocument(p, docA.id)
	h.settle()
	if p.docs.group != leftGroup {
		t.Fatalf("focused group = %q, want %q", p.docs.group, leftGroup)
	}
	h.rightClickAt(h.treeRowHit("c.txt").Bounds)
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.openInRightSplit"))))
	h.await("c.txt opened in existing right group", func() bool { return p.docs.byPath(pathC) != nil })
	h.settle()

	if got := editorGroups(p); got != 2 {
		t.Fatalf("editor groups = %d, want 2 (reusing right group)", got)
	}
	docC := p.docs.byPath(pathC)
	if gC := p.terms.bench.GroupOf(documentMember(docC.id)); gC == nil || gC.ID != rightGroup || gC.Selected != documentMember(docC.id) {
		t.Fatalf("c.txt group = %+v, want selected in %s", gC, rightGroup)
	}
}

func TestProblemsOpenInRightSplitOpensDiagnosticAtLineAndColumn(t *testing.T) {
	root := t.TempDir()
	writeSplitOpenTestFiles(t, root, map[string]string{
		"a.txt": "alpha\n",
		"b.txt": "line zero\nline one target\nline two\n",
	})
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project

	pathA := filepath.Join(root, "a.txt")
	pathB := filepath.Join(root, "b.txt")
	h.app.openFile(p, pathA)
	h.await("a.txt opened", func() bool { return p.docs.byPath(pathA) != nil })
	h.settle()
	leftGroup := p.docs.group

	h.app.pluginDiagnostics = map[string]*plugindiag.Set{"test": problemSet(t,
		plugindiag.Diagnostic{
			FileKey: pathB, DisplayPath: "b.txt",
			Line: 1, Column: 3, EndLine: 1, EndColumn: 8,
			Severity: plugindiag.SeverityError, Message: "type mismatch",
		},
	)}
	h.app.markProblemsChanged()

	openProblemsPanel(t, h)
	h.clickNamed(problemsTab(h, true, 1))
	awaitProblems(t, h)

	diagKey := problemsDiagnosticRow(t, h, "type mismatch")
	// Enable preview and click the diagnostic row so opening b.txt also exercises promoting a tabless document.
	h.click(center(h.hitLabeled(h.shared("desktop.problems.showPreview"))))
	h.settle()
	h.clickNamed(problemsRowNamed(t, h, diagKey))
	h.await("problems preview opened tabless b.txt", func() bool { return p.docs.byPath(pathB) != nil })
	if doc := p.docs.byPath(pathB); doc == nil || !doc.tabless {
		t.Fatalf("expected tabless preview document for b.txt, got %+v", doc)
	}

	h.rightClickNamed(problemsRowNamed(t, h, diagKey))
	if !h.hasPopupItem(h.shared("git.jumpToSource")) {
		t.Fatalf("Problems row menu missing %q", h.shared("git.jumpToSource"))
	}
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.openInRightSplit"))))
	h.await("b.txt promoted into right split", func() bool {
		doc := p.docs.byPath(pathB)
		return doc != nil && !doc.tabless && editorGroups(p) == 2
	})
	h.settle()

	docB := p.docs.byPath(pathB)
	gB := p.terms.bench.GroupOf(documentMember(docB.id))
	if gB == nil || gB.ID == leftGroup {
		t.Fatalf("b.txt group = %+v, want right group distinct from %s", gB, leftGroup)
	}
	if line, col := docB.view.Caret(); line != 1 || col != 3 {
		t.Fatalf("b.txt caret = %d:%d, want 1:3", line, col)
	}
	if gA := p.terms.bench.GroupOf(documentMember(p.docs.byPath(pathA).id)); gA == nil || gA.ID != leftGroup {
		t.Fatalf("a.txt left group = %+v, want %s", gA, leftGroup)
	}
}

func TestReferencesOpenInRightSplitOpensUsageAtPosition(t *testing.T) {
	root := t.TempDir()
	writeSplitOpenTestFiles(t, root, map[string]string{
		"a.go": "package main\n\nfunc main() { target() }\n",
		"b.go": "package main\n\nfunc target() {}\n",
	})
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project

	pathA := filepath.Join(root, "a.go")
	pathB := filepath.Join(root, "b.go")
	h.app.openFile(p, pathA)
	h.await("a.go opened", func() bool { return p.docs.byPath(pathA) != nil })
	h.settle()
	leftGroup := p.docs.group

	targets := []core.PluginSemanticLocation{
		locationAt(pathB, 2, 5),
	}
	h.app.showReferences(p, targets, referenceQuery{}, "target")
	h.await("references rows and lines loaded", func() bool {
		s := &h.app.editor.refs
		return len(s.lines) == len(s.targets) && len(s.lines) > 0 && s.lines[0].Text != ""
	})
	h.settle()

	// Root "Usages" row must not have a file open context menu.
	h.rightClickNamed(h.app.referenceRowLabel(0))
	if h.hasPopupItem(h.shared("desktop.contextMenu.openInRightSplit")) {
		t.Fatal("root Usages row should not offer Open in Right Split")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	usageIdx := slices.IndexFunc(h.app.editor.refs.rows, func(r core.ReferenceRow) bool {
		return r.Kind == core.ReferenceRowUsage
	})
	if usageIdx < 0 {
		t.Fatalf("no usage row in %+v", h.app.editor.refs.rows)
	}
	h.rightClickNamed(h.app.referenceRowLabel(usageIdx))
	if !h.hasPopupItem(h.shared("git.jumpToSource")) {
		t.Fatalf("References row menu missing %q", h.shared("git.jumpToSource"))
	}
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.openInRightSplit"))))
	h.await("b.go opened in right split", func() bool {
		return p.docs.byPath(pathB) != nil && editorGroups(p) == 2
	})
	h.settle()

	docB := p.docs.byPath(pathB)
	gB := p.terms.bench.GroupOf(documentMember(docB.id))
	if gB == nil || gB.ID == leftGroup {
		t.Fatalf("b.go group = %+v, want distinct right group from %s", gB, leftGroup)
	}
	if line, col := docB.view.Caret(); line != 2 || col != 5 {
		t.Fatalf("b.go caret = %d:%d, want 2:5", line, col)
	}

	// Jump to Source from a file group row focuses b.go in the active group.
	h.app.selectDocument(p, p.docs.byPath(pathA).id)
	h.settle()
	fileIdx := slices.IndexFunc(h.app.editor.refs.rows, func(r core.ReferenceRow) bool {
		return r.Kind == core.ReferenceRowFile
	})
	if fileIdx < 0 {
		t.Fatalf("no file row in %+v", h.app.editor.refs.rows)
	}
	h.rightClickNamed(h.app.referenceRowLabel(fileIdx))
	h.click(center(h.popupHit(h.shared("git.jumpToSource"))))
	h.settle()
	if p.docs.group != gB.ID || p.selectedDocument(p.docs.group) != docB {
		t.Fatalf("Jump to Source focused group=%q doc=%v, want %q / b.go", p.docs.group, p.selectedDocument(p.docs.group), gB.ID)
	}
}

func TestRightEditorGroup(t *testing.T) {
	if got := rightEditorGroup(nil, "editor:1"); got != "" {
		t.Fatalf("nil layout = %q, want empty", got)
	}
	single := newLeaf("editor:1")
	if got := rightEditorGroup(single, "editor:1"); got != "" {
		t.Fatalf("single leaf = %q, want empty", got)
	}
	twoSide := &splitNode{id: 1, row: true, first: newLeaf("editor:1"), second: newLeaf("editor:2")}
	if got := rightEditorGroup(twoSide, "editor:1"); got != "editor:2" {
		t.Fatalf("A|B right of editor:1 = %q, want editor:2", got)
	}
	if got := rightEditorGroup(twoSide, "editor:2"); got != "" {
		t.Fatalf("A|B right of editor:2 = %q, want empty", got)
	}
	if got := rightEditorGroup(twoSide, "tool"); got != "" {
		t.Fatalf("A|B right of tool = %q, want empty", got)
	}
	twoStack := &splitNode{id: 1, row: false, first: newLeaf("editor:1"), second: newLeaf("editor:2")}
	if got := rightEditorGroup(twoStack, "editor:1"); got != "" {
		t.Fatalf("A/B right of editor:1 = %q, want empty", got)
	}
	threeRow := &splitNode{
		id: 2, row: true,
		first:  &splitNode{id: 1, row: true, first: newLeaf("editor:1"), second: newLeaf("editor:2")},
		second: newLeaf("editor:3"),
	}
	for group, want := range map[string]string{"editor:1": "editor:2", "editor:2": "editor:3", "editor:3": ""} {
		if got := rightEditorGroup(threeRow, group); got != want {
			t.Errorf("(A|B)|C right of %s = %q, want %q", group, got, want)
		}
	}
	grid := &splitNode{
		id: 3, row: true,
		first:  &splitNode{id: 1, row: false, first: newLeaf("editor:1"), second: newLeaf("editor:2")},
		second: &splitNode{id: 2, row: false, first: newLeaf("editor:3"), second: newLeaf("editor:4")},
	}
	for group, want := range map[string]string{"editor:1": "editor:3", "editor:2": "editor:3", "editor:3": "", "editor:4": ""} {
		if got := rightEditorGroup(grid, group); got != want {
			t.Errorf("(A/B)|(C/D) right of %s = %q, want %q", group, got, want)
		}
	}
	topSplitBottom := &splitNode{
		id: 2, row: false,
		first:  &splitNode{id: 1, row: true, first: newLeaf("editor:1"), second: newLeaf("editor:2")},
		second: newLeaf("editor:3"),
	}
	for group, want := range map[string]string{"editor:1": "editor:2", "editor:2": "", "editor:3": ""} {
		if got := rightEditorGroup(topSplitBottom, group); got != want {
			t.Errorf("(A|B)/C right of %s = %q, want %q", group, got, want)
		}
	}
}

func TestProblemsSeverityGroupHasNoOpenMenuAndSoleTabOpenInRightSplitIsSafe(t *testing.T) {
	root := t.TempDir()
	writeSplitOpenTestFiles(t, root, map[string]string{
		"a.txt": "alpha\n",
		"b.txt": "beta\n",
	})
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	pathA := filepath.Join(root, "a.txt")
	pathB := filepath.Join(root, "b.txt")

	h.app.openFile(p, pathA)
	h.await("a.txt opened", func() bool { return p.docs.byPath(pathA) != nil })
	h.settle()

	// Opening the sole open tab in right split keeps 1 group cleanly without errors.
	h.rightClickAt(h.treeRowHit("a.txt").Bounds)
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.openInRightSplit"))))
	h.settle()
	if got := editorGroups(p); got != 1 || p.docs.byPath(pathA) == nil {
		t.Fatalf("after sole-tab openInRightSplit: groups=%d doc=%v", got, p.docs.byPath(pathA))
	}

	// With two tabs in the sole group, Open in Right Split on a.txt splits it into a right group.
	h.app.openFile(p, pathB)
	h.await("b.txt opened", func() bool { return p.docs.byPath(pathB) != nil })
	h.settle()
	leftGroup := p.docs.group
	h.rightClickAt(h.treeRowHit("a.txt").Bounds)
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.openInRightSplit"))))
	h.settle()
	docA := p.docs.byPath(pathA)
	if got := editorGroups(p); got != 2 {
		t.Fatalf("after 2-tab openInRightSplit on a.txt: groups=%d, want 2", got)
	}
	if gA := p.terms.bench.GroupOf(documentMember(docA.id)); gA == nil || gA.ID == leftGroup {
		t.Fatalf("a.txt group = %+v, want right split distinct from %s", gA, leftGroup)
	}

	// Severity group row in Problems must not offer Jump to Source or Open in Right Split.
	h.app.pluginDiagnostics = map[string]*plugindiag.Set{"test": problemSet(t,
		plugindiag.Diagnostic{FileKey: pathB, DisplayPath: "b.txt", Line: 0, Column: 0, Severity: plugindiag.SeverityError, Message: "err"},
	)}
	h.app.markProblemsChanged()
	openProblemsPanel(t, h)
	h.clickNamed(problemsTab(h, true, 1))
	awaitProblems(t, h)

	// File group row in Problems offers Jump to Source and Open in Right Split.
	h.rightClickNamed(problemsRowNamed(t, h, "file:"+pathB))
	if !h.hasPopupItem(h.shared("git.jumpToSource")) || !h.hasPopupItem(h.shared("desktop.contextMenu.openInRightSplit")) {
		t.Fatal("Problems file group row missing Jump to Source or Open in Right Split")
	}
	h.click(center(h.popupHit(h.shared("git.jumpToSource"))))
	h.settle()
	if p.selectedDocument(p.docs.group) != p.docs.byPath(pathB) {
		t.Fatal("Jump to Source on Problems file node did not focus b.txt")
	}

	lang := h.app.language()
	h.clickNamed(h.shared("desktop.problems.viewOptions"))
	h.clickNamed(h.shared("desktop.problems.group.severity"))
	awaitProblems(t, h)
	h.rightClickNamed(problemsSeverityText(lang, 1) + " " + h.app.text.Status.Problems(1))
	if h.hasPopupItem(h.shared("desktop.contextMenu.openInRightSplit")) || h.hasPopupItem(h.shared("git.jumpToSource")) {
		t.Fatal("severity group row should not have file open context menu")
	}
}

func TestOpenInRightSplitPreservesLeftGroupActiveTab(t *testing.T) {
	root := t.TempDir()
	writeSplitOpenTestFiles(t, root, map[string]string{
		"a.txt": "alpha\n",
		"b.txt": "beta\n",
		"c.txt": "gamma\n",
	})
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	pathA := filepath.Join(root, "a.txt")
	pathB := filepath.Join(root, "b.txt")
	pathC := filepath.Join(root, "c.txt")

	h.app.openFile(p, pathA)
	h.await("a.txt opened", func() bool { return p.docs.byPath(pathA) != nil })
	h.app.openFile(p, pathB)
	h.await("b.txt opened", func() bool { return p.docs.byPath(pathB) != nil })
	docA := p.docs.byPath(pathA)
	h.app.selectDocument(p, docA.id)
	h.settle()
	leftGroup := p.docs.group
	if got := p.selectedDocument(leftGroup); got != docA {
		t.Fatalf("left group selected = %v, want a.txt before right split", got)
	}

	h.rightClickAt(h.treeRowHit("c.txt").Bounds)
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.openInRightSplit"))))
	h.await("c.txt opened in right split", func() bool { return p.docs.byPath(pathC) != nil })
	h.settle()

	if got := editorGroups(p); got != 2 {
		t.Fatalf("editor groups = %d, want 2", got)
	}
	docC := p.docs.byPath(pathC)
	gLeft := p.terms.bench.Group(leftGroup)
	if gLeft == nil || gLeft.Selected != documentMember(docA.id) {
		t.Fatalf("left group = %+v, want active tab preserved as %s (a.txt)", gLeft, documentMember(docA.id))
	}
	gRight := p.terms.bench.GroupOf(documentMember(docC.id))
	if gRight == nil || gRight.ID == leftGroup || gRight.Selected != documentMember(docC.id) {
		t.Fatalf("right group = %+v, want c.txt active in distinct right group", gRight)
	}
}

func TestOpenInRightSplitHandlesEmptyEditorBinaryViewerAndVirtualDocument(t *testing.T) {
	root := t.TempDir()
	writeSplitOpenTestFiles(t, root, map[string]string{
		"a.txt": "alpha\n",
	})
	pathA := filepath.Join(root, "a.txt")
	pathBin := filepath.Join(root, "data.bin")
	if err := os.WriteFile(pathBin, []byte{0x00, 0x01, 0x02, 0x03}, 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)

	// Opening in right split with no open tabs creates a single editor group cleanly.
	h.rightClickAt(h.treeRowHit("a.txt").Bounds)
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.openInRightSplit"))))
	h.await("a.txt opened from empty editor", func() bool { return p.docs.byPath(pathA) != nil })
	h.settle()
	if got := editorGroups(p); got != 1 {
		t.Fatalf("groups after opening from empty editor = %d, want 1", got)
	}
	leftGroup := p.docs.group

	// Binary files fall back to the hex viewer inside the newly created right group.
	h.rightClickAt(h.treeRowHit("data.bin").Bounds)
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.openInRightSplit"))))
	h.await("binary viewer opened in right split", func() bool {
		return p.viewers.byPath(pathBin) != nil && editorGroups(p) == 2
	})
	h.settle()
	binTab := p.viewers.byPath(pathBin)
	gRight := p.terms.bench.GroupOf(viewerMember(binTab.id))
	if gRight == nil || gRight.ID == leftGroup || gRight.Selected != viewerMember(binTab.id) {
		t.Fatalf("binary viewer group = %+v, want distinct right group from %s", gRight, leftGroup)
	}
	rightGroup := gRight.ID

	// Virtual URIs respect contentOpenRequest.rightSplit anchored at the left group.
	docA := p.docs.byPath(pathA)
	h.app.selectDocument(p, docA.id)
	h.settle()
	req := &contentOpenRequest{
		project: p, source: docA, sourceGroup: leftGroup, revision: docA.view.Revision(),
		rightSplit: true, anchorGroup: leftGroup, cancel: func() {},
	}
	h.app.contentOpen = req
	uri := "lithe-doc://fixture/VirtualDoc.txt"
	if err := callOnWindowErr(h, "open virtual in right split", func(ctx context.Context) error {
		ctx = context.WithValue(ctx, contentOpenKey{}, req)
		return (pluginWorkbench{app: h.app}).OpenVirtualDocument(ctx, p.root, pluginservice.VirtualDocument{
			URI: uri, Name: "VirtualDoc.txt", Text: "virtual content\n", Line: 0, Column: 8,
		})
	}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	vDoc := p.docs.byPath(uri)
	if vDoc == nil {
		t.Fatalf("virtual document %s did not open", uri)
	}
	if gV := p.terms.bench.GroupOf(documentMember(vDoc.id)); gV == nil || gV.ID != rightGroup || gV.Selected != documentMember(vDoc.id) {
		t.Fatalf("virtual doc group = %+v, want right group %s", gV, rightGroup)
	}
}
