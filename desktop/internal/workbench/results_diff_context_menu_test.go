package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
	"github.com/vivaui/viva/gfx"
)

func hasPopupMenuItem(h *harness, label string) bool {
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Role == gfx.RoleMenuItem && hit.Label == label && !hit.IsLabel {
			return true
		}
	}
	return false
}

func rightClickOption(t *testing.T, h *harness, label string) {
	t.Helper()
	var target *gfx.Hit
	hits := h.driver.Snapshot().Hits
	for i := len(hits) - 1; i >= 0; i-- {
		if hits[i].Role == gfx.RoleOption && hits[i].Label == label && !hits[i].IsLabel {
			target = &hits[i]
			break
		}
	}
	if target == nil {
		t.Fatalf("missing option row labeled %q", label)
	}
	h.rightClickAt(target.Bounds)
}

func rightClickDiffPane(t *testing.T, h *harness, ed *diffEditor) {
	t.Helper()
	rect, ok := ed.view.CaretRect()
	if !ok {
		t.Fatal("diff caret rect unavailable")
	}
	if err := h.driver.ClickButton(rect.X+1, rect.Y+rect.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
}

func TestProblemsContextMenuCopyCodeActionsAndExpandCollapse(t *testing.T) {
	f := newSemanticFixture(t)
	h, p := f.h, f.p
	f.server.features = map[string]bool{featureCodeActions: true}

	pathA := f.d.path
	pathB := filepath.Join(p.root, "B.java")
	if err := os.WriteFile(pathB, []byte("class B {\n  int broken = 1;\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h.app.pluginDiagnostics = map[string]*plugindiag.Set{
		f.server.session.PluginID: problemSet(t,
			plugindiag.Diagnostic{
				FileKey: pathA, DisplayPath: "A.java",
				Line: 0, Column: 0, Severity: plugindiag.SeverityWarning, Message: "warn in A",
			},
			plugindiag.Diagnostic{
				FileKey: pathB, DisplayPath: "B.java",
				Line: 1, Column: 6, Severity: plugindiag.SeverityError, Message: "err in B",
			},
		),
	}
	h.app.markProblemsChanged()

	openProblemsPanel(t, h)
	h.clickNamed(problemsTab(h, true, 2))
	awaitProblems(t, h)

	diagB := problemsDiagnosticRow(t, h, "err in B")
	h.rightClickNamed(problemsRowNamed(t, h, diagB))
	if !h.hasPopupItem(h.shared("menu.copy")) {
		t.Fatalf("Problems diagnostic row menu missing %q", h.shared("menu.copy"))
	}
	h.click(center(h.popupHit(h.shared("menu.copy"))))
	if got := h.driver.Clipboard(); got != "err in B" {
		t.Fatalf("clipboard after Copy diagnostic = %q, want %q", got, "err in B")
	}

	// File group row Copy copies DisplayPath and Collapse All / Expand All update Core tree rows.
	fileBKey := "file:" + pathB
	h.rightClickNamed(problemsRowNamed(t, h, fileBKey))
	h.click(center(h.popupHit(h.shared("menu.copy"))))
	if got := h.driver.Clipboard(); got != "B.java" {
		t.Fatalf("clipboard after Copy file group = %q, want %q", got, "B.java")
	}

	h.rightClickNamed(problemsRowNamed(t, h, fileBKey))
	h.click(center(h.popupHit(h.shared("outline.collapseAll"))))
	awaitProblems(t, h)
	if h.app.problems.rowOf(diagB) >= 0 {
		t.Fatalf("diagnostic %q still visible after Collapse All", diagB)
	}

	h.rightClickNamed(problemsRowNamed(t, h, fileBKey))
	h.click(center(h.popupHit(h.shared("outline.expandAll"))))
	awaitProblems(t, h)
	if h.app.problems.rowOf(diagB) < 0 {
		t.Fatalf("diagnostic %q still hidden after Expand All", diagB)
	}

	// Severity group row exposes Copy and Expand/Collapse All without Jump to Source or Code Actions.
	lang := h.app.language()
	h.clickNamed(h.shared("desktop.problems.viewOptions"))
	h.clickNamed(h.shared("desktop.problems.group.severity"))
	awaitProblems(t, h)
	sevLabel := problemsSeverityText(lang, 1) + " " + h.app.text.Status.Problems(1)
	h.rightClickNamed(sevLabel)
	if hasPopupMenuItem(h, h.shared("git.jumpToSource")) || hasPopupMenuItem(h, h.shared("desktop.editorMenu.codeActions")) {
		t.Fatal("severity group row must not offer Jump to Source or Code Actions")
	}
	h.click(center(h.popupHit(h.shared("menu.copy"))))
	if got := h.driver.Clipboard(); got != problemsSeverityText(lang, 1) {
		t.Fatalf("clipboard after Copy severity group = %q, want %q", got, problemsSeverityText(lang, 1))
	}

	// Ungrouped mode hides Expand/Collapse All while keeping Copy.
	h.clickNamed(h.shared("desktop.problems.viewOptions"))
	h.clickNamed(h.shared("desktop.problems.group.none"))
	awaitProblems(t, h)
	h.rightClickNamed(problemsRowNamed(t, h, diagB))
	if hasPopupMenuItem(h, h.shared("outline.expandAll")) || hasPopupMenuItem(h, h.shared("outline.collapseAll")) {
		t.Fatal("ungrouped Problems menu should omit Expand All / Collapse All")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Switch back to group by file, then test Code Actions on a read-only open doc (disabled)
	// and on closed B.java (opens B.java at diagnostic position and triggers codeAction).
	h.clickNamed(h.shared("desktop.problems.viewOptions"))
	h.clickNamed(h.shared("desktop.problems.group.file"))
	awaitProblems(t, h)

	f.d.view.SetReadOnly(true)
	diagA := problemsDiagnosticRow(t, h, "warn in A")
	h.rightClickNamed(problemsRowNamed(t, h, diagA))
	if hit := popupMenuItemHit(t, h, h.shared("desktop.editorMenu.codeActions")); !hit.Disabled {
		t.Fatal("Code Actions should be disabled for read-only document diagnostic")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	f.d.view.SetReadOnly(false)

	h.rightClickNamed(problemsRowNamed(t, h, diagB))
	if hit := popupMenuItemHit(t, h, h.shared("desktop.editorMenu.codeActions")); hit.Disabled {
		t.Fatal("Code Actions should be enabled for writable diagnostic in B.java")
	}
	h.click(center(h.popupHit(h.shared("desktop.editorMenu.codeActions"))))
	h.await("B.java opened and codeAction requested", func() bool {
		return p.docs.byPath(pathB) != nil && f.kernel.requestCount() >= 1
	})
	req := f.kernel.request(0)
	if req.Operation != string(pluginSemanticCodeActions) || req.Range == nil || req.Range.Start.Line != 1 || req.Range.Start.UTF16Column != 6 {
		t.Fatalf("codeAction request = %+v, want line 1 col 6", req)
	}
	payload, err := json.Marshal(map[string]any{"actions": []core.PluginSemanticCodeAction{{
		Title: "Fix B",
		Group: "quickfix",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	f.deliver(t, "op-1", pluginMethodCodeActions, payload)
	if !h.app.semantics.codeActions.open {
		t.Fatal("codeActions popup did not open after Problems -> Code Actions")
	}
}

func TestReferencesContextMenuCopyExcludeAndExpandCollapse(t *testing.T) {
	h, s := referencesFixture(t)
	p := h.app.project
	h.await("reference lines loaded", func() bool {
		return len(s.lines) == len(s.targets) && len(s.lines) > 0 && s.lines[0].Text != ""
	})
	h.settle()

	// Root row: Copy + Expand/Collapse All, no Jump to Source / Open in Right Split / Exclude.
	h.rightClickNamed(h.app.referenceRowLabel(0))
	if hasPopupMenuItem(h, h.shared("git.jumpToSource")) ||
		hasPopupMenuItem(h, h.shared("desktop.contextMenu.openInRightSplit")) ||
		hasPopupMenuItem(h, h.shared("desktop.contextMenu.excludeFromResults")) {
		t.Fatal("root Usages row must not offer navigation or Exclude from Results")
	}
	wantRoot := h.app.referenceRowLabel(0)
	h.click(center(h.popupHit(h.shared("menu.copy"))))
	if got := h.driver.Clipboard(); got != wantRoot {
		t.Fatalf("clipboard after Copy root row = %q, want %q", got, wantRoot)
	}

	// Collapse All / Expand All from context menu.
	h.rightClickNamed(h.app.referenceRowLabel(0))
	h.click(center(h.popupHit(h.shared("outline.collapseAll"))))
	h.settle()
	for _, r := range s.rows {
		if r.Kind == core.ReferenceRowUsage {
			t.Fatalf("usage row %q remained visible after Collapse All", r.Key)
		}
	}
	h.rightClickNamed(h.app.referenceRowLabel(0))
	h.click(center(h.popupHit(h.shared("outline.expandAll"))))
	h.settle()

	// Usage row Copy and Exclude from Results (single usage).
	usageIdx := -1
	for i, r := range s.rows {
		if r.Kind == core.ReferenceRowUsage {
			usageIdx = i
			break
		}
	}
	if usageIdx < 0 {
		t.Fatal("missing usage row")
	}
	targetIdx := s.rows[usageIdx].Shows
	wantLine := strings.TrimSpace(s.lines[targetIdx].Text)
	h.rightClickNamed(h.app.referenceRowLabel(usageIdx))
	h.click(center(h.popupHit(h.shared("menu.copy"))))
	if got := h.driver.Clipboard(); got != wantLine {
		t.Fatalf("clipboard after Copy usage = %q, want %q", got, wantLine)
	}

	beforeTargets := len(s.targets)
	h.rightClickNamed(h.app.referenceRowLabel(usageIdx))
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.excludeFromResults"))))
	h.settle()
	if len(s.targets) != beforeTargets-1 {
		t.Fatalf("targets len = %d after single-usage exclude, want %d", len(s.targets), beforeTargets-1)
	}

	// File group row Copy and Exclude from Results (whole file group).
	fileAKey := filepath.Join(p.root, "a.go")
	fileBKey := filepath.Join(p.root, "b.go")
	fileAIdx := s.rowOf("file:" + fileAKey)
	if fileAIdx < 0 {
		t.Fatalf("missing file row for a.go in %+v", s.rows)
	}
	h.rightClickNamed(h.app.referenceRowLabel(fileAIdx))
	h.click(center(h.popupHit(h.shared("menu.copy"))))
	if got := h.driver.Clipboard(); got != "a.go" {
		t.Fatalf("clipboard after Copy file row = %q, want %q", got, "a.go")
	}

	h.rightClickNamed(h.app.referenceRowLabel(fileAIdx))
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.excludeFromResults"))))
	h.settle()
	for _, loc := range s.locations {
		if loc.FileKey == fileAKey {
			t.Fatal("a.go references remained after excluding a.go file group")
		}
	}
	if len(s.targets) != 2 {
		t.Fatalf("targets len after excluding a.go = %d, want 2", len(s.targets))
	}

	// Excluding the last remaining file group clears results cleanly.
	fileBIdx := s.rowOf("file:" + fileBKey)
	if fileBIdx < 0 {
		t.Fatalf("missing file row for b.go in %+v", s.rows)
	}
	h.rightClickNamed(h.app.referenceRowLabel(fileBIdx))
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.excludeFromResults"))))
	h.settle()
	if len(s.targets) != 0 || len(s.rows) != 0 {
		t.Fatalf("expected empty references after excluding last file, got targets=%d rows=%d", len(s.targets), len(s.rows))
	}
}

func TestProjectSearchContextMenuCopyExcludeSplitAndExpandCollapse(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.searchView.delay = 0
	root := t.TempDir()
	pathA := filepath.Join(root, "alpha.go")
	pathB := filepath.Join(root, "beta.go")
	pathC := filepath.Join(root, "gamma.go")
	if err := os.WriteFile(pathA, []byte("package p\nconst one = \"needle\"\nconst two = \"needle\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pathB, []byte("package p\nconst three = \"needle\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pathC, []byte("package p\nconst other = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, pathC)
	h.await("gamma.go opened", func() bool { return p.docs.byPath(pathC) != nil })
	h.settle()
	leftGroup := p.docs.group

	h.click(center(h.button(itemFind)))
	if err := h.driver.Click(center(h.hit(searchQueryID)).X, center(h.hit(searchQueryID)).Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("needle"); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool {
		return !p.search.loading && len(p.search.matches) == 3 && len(p.search.presentation.Rows) > 0
	})
	h.settle()

	// Find beta.go match and test Copy, Open in Right Split, and Exclude from Results.
	betaMatchIdx := -1
	for i, m := range p.search.matches {
		if m.Path == "beta.go" {
			betaMatchIdx = i
			break
		}
	}
	if betaMatchIdx < 0 {
		t.Fatalf("missing beta.go match in %+v", p.search.matches)
	}
	betaLabel := searchMatchLabel(p.search.matches[betaMatchIdx])
	wantPreview := strings.TrimSpace(p.search.matches[betaMatchIdx].Preview)

	h.rightClickNamed(betaLabel)
	h.click(center(h.popupHit(h.shared("menu.copy"))))
	if got := h.driver.Clipboard(); got != wantPreview {
		t.Fatalf("clipboard after Copy search match = %q, want %q", got, wantPreview)
	}

	h.rightClickNamed(betaLabel)
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.openInRightSplit"))))
	h.await("beta.go opened in right split", func() bool {
		return p.docs.byPath(pathB) != nil && editorGroups(p) == 2
	})
	docB := p.docs.byPath(pathB)
	if gB := p.terms.bench.GroupOf(documentMember(docB.id)); gB == nil || gB.ID == leftGroup {
		t.Fatalf("beta.go group = %+v, want distinct right group from %s", gB, leftGroup)
	}

	// Exclude beta.go's single match; alpha.go matches stay and presentation updates.
	h.rightClickNamed(betaLabel)
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.excludeFromResults"))))
	h.await("beta.go excluded from search presentation", func() bool {
		return len(p.search.matches) == 2 && p.search.presentation.Files == 1
	})
	h.settle()

	// File group row: Copy copies relative path, Collapse All / Expand All fold/unfold, Exclude removes remaining file.
	rightClickOption(t, h, "alpha.go")
	h.click(center(h.popupHit(h.shared("menu.copy"))))
	if got := h.driver.Clipboard(); got != "alpha.go" {
		t.Fatalf("clipboard after Copy search group = %q, want %q", got, "alpha.go")
	}

	rightClickOption(t, h, "alpha.go")
	h.click(center(h.popupHit(h.shared("outline.collapseAll"))))
	h.await("search groups collapsed", func() bool {
		return len(p.search.presentation.Rows) == 1 && p.search.collapsed["alpha.go"]
	})
	rightClickOption(t, h, "alpha.go")
	h.click(center(h.popupHit(h.shared("outline.expandAll"))))
	h.await("search groups expanded", func() bool {
		return len(p.search.presentation.Rows) == 3 && !p.search.collapsed["alpha.go"]
	})

	rightClickOption(t, h, "alpha.go")
	h.click(center(h.popupHit(h.shared("desktop.contextMenu.excludeFromResults"))))
	h.await("all search matches excluded", func() bool {
		return len(p.search.matches) == 0 && len(p.search.presentation.Rows) == 0
	})
	h.settle()

	// Refreshing search clears exclusions and restores all 3 matches.
	h.click(center(h.hitLabeled(h.shared("ui.refresh"))))
	awaitDocumentState(t, h, func() bool {
		return !p.search.loading && len(p.search.matches) == 3 && len(p.search.presentation.Rows) == 5
	})

	// Regression check: collapsing a group before an in-flight exclusion commits must still replace matches atomically.
	restoredBetaIdx := -1
	for i, m := range p.search.matches {
		if m.Path == "beta.go" {
			restoredBetaIdx = i
			break
		}
	}
	if restoredBetaIdx < 0 {
		t.Fatalf("missing beta.go match after refresh in %+v", p.search.matches)
	}
	h.app.post(func(a *App) {
		a.excludeProjectSearchMatch(p, restoredBetaIdx)
		p.search.collapsed["alpha.go"] = true
		a.projectSearchPresentation(p)
	})
	h.await("concurrent collapse still commits search exclusion", func() bool {
		return len(p.search.matches) == 2 && p.search.pendingMatches == nil && len(p.search.presentation.Rows) == 1 && p.search.collapsed["alpha.go"]
	})
}

func TestDiffTabContextMenuCopySelectAllAndJumpToSource(t *testing.T) {
	dir := newTestRepository(t)
	filePath := filepath.Join(dir, "changed.txt")
	if err := os.WriteFile(filePath, []byte("before-line-1\nbefore-line-2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "changed.txt")
	gitRun(t, dir, "commit", "-m", "baseline")
	if err := os.WriteFile(filePath, []byte("after-line-1\nafter-line-2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	diff := openDiffTab(t, h, p, "changed.txt")
	h.app.setDiffMode(p, diff, true, diff.whole)
	h.redraw()
	h.settle()
	if diff.before == nil || diff.after == nil {
		t.Fatalf("expected split diff editors, got before=%v after=%v", diff.before, diff.after)
	}

	// Initially Copy is disabled with no selection; Select All and Jump to Source are enabled.
	diff.after.view.GoToNavigation(0, 1, false)
	diff.lastFocused = diff.after
	h.settle()
	rightClickDiffPane(t, h, diff.after)
	if hit := popupMenuItemHit(t, h, h.shared("menu.copy")); !hit.Disabled {
		t.Fatal("Diff Copy should be disabled when nothing is selected")
	}
	if hit := popupMenuItemHit(t, h, h.shared("menu.selectAll")); hit.Disabled {
		t.Fatal("Diff Select All should be enabled")
	}
	if hit := popupMenuItemHit(t, h, h.shared("git.jumpToSource")); hit.Disabled {
		t.Fatal("Diff Jump to Source should be enabled")
	}

	// Select All then Copy on after pane.
	h.click(center(h.popupHit(h.shared("menu.selectAll"))))
	h.settle()
	if diff.after.view.SelectedText() == "" {
		t.Fatal("Diff Select All on after pane selected nothing")
	}
	rightClickDiffPane(t, h, diff.after)
	if hit := popupMenuItemHit(t, h, h.shared("menu.copy")); hit.Disabled {
		t.Fatal("Diff Copy should be enabled after Select All")
	}
	h.click(center(h.popupHit(h.shared("menu.copy"))))
	if got := h.driver.Clipboard(); !strings.Contains(got, "after-line-1") || strings.Contains(got, "before-line-1") {
		t.Fatalf("clipboard after Copy on after pane = %q", got)
	}

	// Select All then Copy on before pane.
	diff.before.view.GoToNavigation(0, 1, false)
	diff.lastFocused = diff.before
	h.settle()
	rightClickDiffPane(t, h, diff.before)
	h.click(center(h.popupHit(h.shared("menu.selectAll"))))
	h.settle()
	rightClickDiffPane(t, h, diff.before)
	h.click(center(h.popupHit(h.shared("menu.copy"))))
	if got := h.driver.Clipboard(); !strings.Contains(got, "before-line-1") || strings.Contains(got, "after-line-1") {
		t.Fatalf("clipboard after Copy on before pane = %q", got)
	}

	// Jump to Source opens changed.txt in the editor.
	rightClickDiffPane(t, h, diff.after)
	h.click(center(h.popupHit(h.shared("git.jumpToSource"))))
	h.await("changed.txt opened from diff Jump to Source", func() bool {
		return p.docs.byPath(filePath) != nil
	})
}
