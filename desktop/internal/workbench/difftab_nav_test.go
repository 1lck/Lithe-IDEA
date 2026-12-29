package workbench

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginlsp"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

type gitSemanticTestKernel struct {
	*gitKernel
	mu       sync.Mutex
	requests []core.PluginSemanticRequest
	next     int
}

func (k *gitSemanticTestKernel) RequestPluginSemantics(_ context.Context, request core.PluginSemanticRequest) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.next++
	k.requests = append(k.requests, request)
	return fmt.Sprintf("diff-op-%d", k.next), nil
}

func (k *gitSemanticTestKernel) requestCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.requests)
}

func (k *gitSemanticTestKernel) request(index int) core.PluginSemanticRequest {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.requests[index]
}

func newGitJavaLongFile(count int) []string {
	lines := make([]string, count)
	for i := range lines {
		lines[i] = fmt.Sprintf("// padding line %d", i+1)
	}
	return lines
}

func TestDiffTabJumpToSourceOpensWorkingFileAtCursorPosition(t *testing.T) {
	t.Run("folded unified and split with context menu command palette and F4", func(t *testing.T) {
		dir := newTestRepository(t)
		base := newGitJavaLongFile(45)
		base[24] = "int originalValue = 1;"
		if err := os.WriteFile(filepath.Join(dir, "Main.java"), []byte(strings.Join(base, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "Main.java")
		gitRun(t, dir, "commit", "-m", "initial")

		work := append([]string(nil), base...)
		work[24] = "int renamedTargetValue = 42;"
		if err := os.WriteFile(filepath.Join(dir, "Main.java"), []byte(strings.Join(work, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		p := h.openCommit(dir)
		d := openDiffTab(t, h, p, "Main.java")
		if d.whole {
			t.Fatal("expected folded initial diff")
		}

		// Locate the added line in the folded unified pane (pane line != working line 24).
		addedPaneLine := findDiffPaneLine(t, d.after, "renamedTargetValue")
		if addedPaneLine == 24 {
			t.Fatalf("unexpected folded addedPaneLine = %d (want folded != 24)", addedPaneLine)
		}

		wantCol := strings.Index("int renamedTargetValue = 42;", "TargetValue")
		d.after.view.GoToNavigation(addedPaneLine, wantCol, false)
		h.settle()

		// 1. Trigger Jump to Source via shortcuts.OpenSelected (F4).
		if err := h.driver.Key(gfx.KeyF4, 0); err != nil {
			t.Fatalf("F4 key: %v", err)
		}
		h.settleChain()
		mainPath := filepath.Join(dir, "Main.java")
		h.await("Main.java opened via F4", func() bool {
			doc := p.selectedDocument(p.docs.group)
			return doc != nil && doc.path == mainPath && !doc.tabless
		})
		doc := p.selectedDocument(p.docs.group)
		gotLine, gotCol := doc.view.CaretUTF16()
		if gotLine != 24 || gotCol != wantCol {
			t.Fatalf("F4 landed at (%d, %d), want (24, %d)", gotLine, gotCol, wantCol)
		}

		// Move caret in the open editor and verify git.openFile preserves that caret while jumpToSource jumps.
		doc.view.GoToNavigation(2, 1, false)
		h.settle()
		h.app.selectDiff(p, d.id)
		h.redraw()
		h.settle()
		h.clickShared("git.openFile")
		h.settleChain()
		gotLine, gotCol = doc.view.CaretUTF16()
		if gotLine != 2 || gotCol != 1 {
			t.Fatalf("git.openFile overwrote open document caret to (%d, %d), want (2, 1)", gotLine, gotCol)
		}

		// 2. Back to Diff tab in split folded mode: right-click context menu Jump to Source on context row of before pane.
		h.app.selectDiff(p, d.id)
		h.app.setDiffMode(p, d, true, false)
		h.redraw()
		h.settle()
		if d.before == nil {
			t.Fatal("expected before side in split mode")
		}
		ctxPaneLine := findDiffPaneLine(t, d.before, "padding line 27")
		d.before.view.GoToNavigation(ctxPaneLine, 3, false)
		d.lastFocused = d.before
		h.settle()
		rect, ok := d.before.view.CaretRect()
		if !ok {
			t.Fatal("before caret rect unavailable")
		}
		if err := h.driver.ClickButton(rect.X+1, rect.Y+rect.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		h.settle()
		h.clickShared("git.jumpToSource")
		h.settleChain()
		gotLine, gotCol = doc.view.CaretUTF16()
		if gotLine != 26 || gotCol != 3 {
			t.Fatalf("context menu Jump to Source landed at (%d, %d), want (26, 3)", gotLine, gotCol)
		}

		// 3. Removed row in split before pane jumps to the replacement working line at column 0 via command palette action.
		h.app.selectDiff(p, d.id)
		h.redraw()
		h.settle()
		removedPaneLine := findDiffPaneLine(t, d.before, "originalValue")
		d.before.view.GoToNavigation(removedPaneLine, 6, false)
		d.lastFocused = d.before
		h.settle()
		var jumpCmd *command
		for _, cmd := range h.app.commands() {
			if cmd.id == "diff.jumpToSource" {
				c := cmd
				jumpCmd = &c
				break
			}
		}
		if jumpCmd == nil || !jumpCmd.runnable() {
			t.Fatalf("diff.jumpToSource command missing or disabled: %+v", jumpCmd)
		}
		h.app.startCommand(*jumpCmd, surfacePalette)
		h.settleChain()
		gotLine, gotCol = doc.view.CaretUTF16()
		if gotLine != 24 || gotCol != 0 {
			t.Fatalf("command diff.jumpToSource from removed row landed at (%d, %d), want (24, 0)", gotLine, gotCol)
		}
	})

	t.Run("commit diff jump to source opens working file", func(t *testing.T) {
		dir := newTestRepository(t)
		lines := newGitJavaLongFile(15)
		lines[6] = "int commitLineSeven = 7;"
		if err := os.WriteFile(filepath.Join(dir, "Main.java"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "Main.java")
		gitRun(t, dir, "commit", "-m", "commit line 7")
		commitHash := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))

		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		h.open(dir)
		p := h.app.project
		cd := h.app.openCommitDiff(p, dir, commitHash, core.GitCommitFile{Path: "Main.java", Status: "A"})
		if cd == nil {
			t.Fatal("openCommitDiff returned nil")
		}
		h.await("commit diff loaded", func() bool { return !cd.loading && cd.after != nil })
		cd.after.view.GoToNavigation(6, 5, false)
		h.settle()

		if err := h.driver.Key(gfx.KeyF4, 0); err != nil {
			t.Fatalf("F4 in commit diff: %v", err)
		}
		h.settleChain()
		mainPath := filepath.Join(dir, "Main.java")
		h.await("Main.java opened from commit diff", func() bool {
			doc := p.selectedDocument(p.docs.group)
			return doc != nil && doc.path == mainPath
		})
		gotLine, gotCol := p.selectedDocument(p.docs.group).view.CaretUTF16()
		if gotLine != 6 || gotCol != 5 {
			t.Fatalf("commit diff F4 landed at (%d, %d), want (6, 5)", gotLine, gotCol)
		}
	})
}

func TestDiffTabCtrlClickAndShortcutsSemanticNavigation(t *testing.T) {
	dir := newTestRepository(t)
	base := newGitJavaLongFile(45)
	base[24] = "    TargetItem oldField = null;"
	if err := os.WriteFile(filepath.Join(dir, "Main.java"), []byte(strings.Join(base, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(dir, "Target.java")
	if err := os.WriteFile(targetPath, []byte("class Target {\n    void targetMethod() {}\n    int marker = 1;\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	implPath := filepath.Join(dir, "Impl.java")
	if err := os.WriteFile(implPath, []byte("class Impl {\n    void run() {}\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "Main.java", "Target.java", "Impl.java")
	gitRun(t, dir, "commit", "-m", "initial java files")

	work := append([]string(nil), base...)
	work[24] = "    TargetItem activeField = null; // commentSymbol"
	mainPath := filepath.Join(dir, "Main.java")
	if err := os.WriteFile(mainPath, []byte(strings.Join(work, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	kernel := &gitSemanticTestKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
	canvas := &gfx.Canvas{}
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, map[string]string{"theme": "dark"}); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithDriver(t, Options{Kernel: kernel, Store: prefs, Languages: []string{"en-US"}}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 960, 600
		driver, err := app.NewDriver(config, canvas)
		if err != nil {
			return nil, nil, err
		}
		return driver, driver.Close, nil
	})
	service, err := pluginservice.Open(kernel, h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	h.app.semantics.hoverDelay = 60_000_000_000

	p := h.openCommit(dir)
	mainURI := "file://" + filepath.ToSlash(mainPath)
	tracker := pluginlsp.New(&closeRecordKernel{}, "fake")
	if _, err := tracker.Open(context.Background(), pluginlsp.Document{URI: mainURI, LanguageID: "java", Text: strings.Join(work, "\n") + "\n"}); err != nil {
		t.Fatal(err)
	}
	server := &pluginServer{
		session: &pluginservice.LanguageSession{
			PluginID:  "test",
			Session:   pluginbackend.Session{ID: "fake"},
			Documents: tracker,
		},
		project:    p,
		cancel:     func() {},
		done:       make(chan struct{}),
		buildReady: true,
		features:   map[string]bool{featureImplementation: true},
	}
	h.app.pluginServerMu.Lock()
	h.app.pluginServers = map[string]*pluginServer{"test": server}
	h.app.pluginServerLanguages = map[string]string{"java": "test"}
	h.app.pluginServerMu.Unlock()

	// Ensure Main.java is NOT already open as a document tab before opening the diff tab.
	if p.docs.byPath(mainPath) != nil {
		t.Fatal("Main.java unexpectedly already open")
	}

	diff := openDiffTab(t, h, p, "Main.java")
	h.await("diff language resolved", func() bool { return diff.languageID == "java" && diff.after != nil })
	h.await("diff syntax tokens ready", func() bool {
		for _, tok := range diff.after.view.SyntaxLine(nil, findDiffPaneLine(t, diff.after, "activeField")) {
			if strings.HasPrefix(tok.Name.String(), "comment") {
				return true
			}
		}
		return false
	})

	addedPaneLine := findDiffPaneLine(t, diff.after, "activeField")
	removedPaneLine := findDiffPaneLine(t, diff.after, "oldField")
	if addedPaneLine == 24 {
		t.Fatalf("expected folded unified pane line != 24, got %d", addedPaneLine)
	}
	symCol := strings.Index("    TargetItem activeField = null; // commentSymbol", "activeField") + 2
	commentCol := strings.Index("    TargetItem activeField = null; // commentSymbol", "commentSymbol") + 2

	pointAt := func(paneLine, col int) gfx.Point {
		diff.after.view.GoToNavigation(paneLine, col, false)
		h.settle()
		rect, ok := diff.after.view.CaretRect()
		if !ok {
			t.Fatalf("caret rect unavailable at (%d, %d)", paneLine, col)
		}
		return gfx.Point{X: rect.X + 1, Y: rect.Y + rect.Height/2}
	}

	symPoint := pointAt(addedPaneLine, symCol)
	commentPoint := pointAt(addedPaneLine, commentCol)
	removedPoint := pointAt(removedPaneLine, strings.Index("    TargetItem oldField = null;", "oldField")+2)

	// 1. Modifier+Hover underlines symbol on working line, does NOT underline removed line or comment.
	modKey := linkModifierTestKey()
	if err := h.driver.KeyDown(modKey, ""); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Move(symPoint.X, symPoint.Y); err != nil {
		t.Fatal(err)
	}
	if got := hoveredLinkUnderlines(canvas); len(got) != 1 {
		t.Fatalf("hover underline count on added symbol = %d, want 1", len(got))
	}
	if err := h.driver.Move(removedPoint.X, removedPoint.Y); err != nil {
		t.Fatal(err)
	}
	if got := hoveredLinkUnderlines(canvas); len(got) != 0 {
		t.Fatalf("removed line unexpectedly underlined: %v", got)
	}
	if err := h.driver.Move(commentPoint.X, commentPoint.Y); err != nil {
		t.Fatal(err)
	}
	if got := hoveredLinkUnderlines(canvas); len(got) != 0 {
		t.Fatalf("comment symbol unexpectedly underlined: %v", got)
	}

	// 2. Ctrl+Click (or Cmd+Click on macOS) lazily loads tabless doc, syncs it, and submits Definition at working line 24.
	if err := h.driver.Move(symPoint.X, symPoint.Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Click(symPoint.X, symPoint.Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.KeyUp(modKey, ""); err != nil {
		t.Fatal(err)
	}
	h.await("lazy tabless doc and definition request", func() bool { return kernel.requestCount() >= 1 })
	req0 := kernel.request(0)
	if req0.Operation != pluginSemanticDefinition || req0.Position == nil {
		t.Fatalf("req0 = %+v, want definition with position", req0)
	}
	if req0.Position.Line != 24 || req0.Position.UTF16Column < strings.Index("    TargetItem activeField", "activeField") {
		t.Fatalf("definition position = %+v, want working line 24 and activeField column", req0.Position)
	}
	doc := p.docs.byPath(mainPath)
	if doc == nil || !doc.tabless {
		t.Fatalf("expected lazy tabless doc for Main.java, got %+v", doc)
	}

	// Deliver definition target and verify Target.java opens at exact target location.
	h.app.applyPluginSemanticEvent(server, core.BackendEvent{
		Type:        pluginSemanticCompleted,
		OperationID: "diff-op-1",
		Method:      pluginMethodDefinition,
		Result:      locationsResult(t, locationAt(targetPath, 2, 8)),
	})
	h.settleChain()
	h.await("Target.java opened from diff Ctrl+Click", func() bool {
		sel := p.selectedDocument(p.docs.group)
		return sel != nil && sel.path == targetPath
	})
	gotLine, gotCol := p.selectedDocument(p.docs.group).view.CaretUTF16()
	if gotLine != 2 || gotCol != 8 {
		t.Fatalf("Target.java caret = (%d, %d), want (2, 8)", gotLine, gotCol)
	}

	// 3. Return to Diff tab, place caret on activeField, and test Go to Implementation shortcut & Ctrl+Alt+Click.
	h.app.selectDiff(p, diff.id)
	h.redraw()
	diff.after.view.GoToNavigation(addedPaneLine, symCol, false)
	h.settle()
	if handled, err := h.driver.ShortcutChord(primaryModifier()|gfx.ModifierAlt, 'b'); err != nil || !handled {
		t.Fatalf("implementation shortcut handled=%v err=%v", handled, err)
	}
	h.await("implementation request submitted from diff view", func() bool { return kernel.requestCount() >= 2 })
	req1 := kernel.request(1)
	if req1.Operation != pluginSemanticImplementation || req1.Position == nil || req1.Position.Line != 24 {
		t.Fatalf("req1 = %+v, want implementation at line 24", req1)
	}
	// Verify semanticPositionCurrent keeps this requireCaret=true answer valid despite folded pane line!
	h.app.applyPluginSemanticEvent(server, core.BackendEvent{
		Type:        pluginSemanticCompleted,
		OperationID: "diff-op-2",
		Method:      pluginMethodImplementation,
		Result:      locationsResult(t, locationAt(implPath, 1, 9)),
	})
	h.settleChain()
	h.await("Impl.java opened from diff Go to Implementation shortcut", func() bool {
		sel := p.selectedDocument(p.docs.group)
		return sel != nil && sel.path == implPath
	})
	gotLine, gotCol = p.selectedDocument(p.docs.group).view.CaretUTF16()
	if gotLine != 1 || gotCol != 9 {
		t.Fatalf("Impl.java caret = (%d, %d), want (1, 9)", gotLine, gotCol)
	}

	// 4. Test Go to Definition shortcut (shortcuts.Declaration) from diff view.
	h.app.selectDiff(p, diff.id)
	h.redraw()
	diff.after.view.GoToNavigation(addedPaneLine, symCol, false)
	h.settle()
	declChord := h.app.settings.Keymap.Effective(shortcuts.All()[slices.IndexFunc(shortcuts.All(), func(a shortcuts.Action) bool { return a.ID == shortcuts.Declaration })])[0]
	if declChord.Char != 0 {
		if handled, err := h.driver.ShortcutChord(declChord.Modifiers, rune(declChord.Char)); err != nil || !handled {
			t.Fatalf("Declaration chord (%+v) handled=%v err=%v", declChord, handled, err)
		}
	} else if err := h.driver.Key(declChord.Key, declChord.Modifiers); err != nil {
		t.Fatalf("Declaration key (%+v): %v", declChord, err)
	}
	h.await("definition request from Declaration shortcut", func() bool { return kernel.requestCount() >= 3 })
	if req2 := kernel.request(2); req2.Operation != pluginSemanticDefinition || req2.Position == nil || req2.Position.Line != 24 {
		t.Fatalf("req2 = %+v, want definition at line 24", req2)
	}

	// Verify navigation history recorded the diff cursor location when jumping to Target.java.
	if loc, ok := h.app.navigationLocation(p); !ok || loc.Document != mainPath || loc.Line != 24 {
		t.Fatalf("navigationLocation on diff tab = (%+v, %v), want %q line 24", loc, ok, mainPath)
	}

	// 5. Context menu Go to Implementation item works from diff editor.
	rect, ok := diff.after.view.CaretRect()
	if !ok {
		t.Fatal("diff caret rect unavailable")
	}
	if err := h.driver.ClickButton(rect.X+1, rect.Y+rect.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.shows(h.shared("desktop.contextMenu.goToDefinition")) || !h.shows(h.shared("desktop.contextMenu.goToImplementation")) {
		t.Fatalf("diff context menu missing Go to Definition / Go to Implementation items: %v", h.driver.Snapshot().Labels)
	}
	h.clickShared("desktop.contextMenu.goToImplementation")
	h.await("implementation request from diff context menu", func() bool { return kernel.requestCount() >= 4 })
	if req3 := kernel.request(3); req3.Operation != pluginSemanticImplementation || req3.Position == nil || req3.Position.Line != 24 {
		t.Fatalf("req3 = %+v, want implementation at line 24", req3)
	}

	// 6. Ctrl+Alt+Click (Cmd+Alt+Click on macOS) asks for implementation.
	if err := h.driver.KeyDown(modKey, ""); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.KeyDown(gfx.KeyAltLeft, ""); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Click(symPoint.X, symPoint.Y); err != nil {
		t.Fatal(err)
	}
	_ = h.driver.KeyUp(gfx.KeyAltLeft, "")
	_ = h.driver.KeyUp(modKey, "")
	h.await("implementation request from Ctrl+Alt+Click", func() bool { return kernel.requestCount() >= 5 })
	if req4 := kernel.request(4); req4.Operation != pluginSemanticImplementation || req4.Position == nil || req4.Position.Line != 24 {
		t.Fatalf("req4 = %+v, want implementation at line 24", req4)
	}

	// 7. Unrelated editor semantic/edit shortcuts must NOT route via pluginSemanticHit/d.lens on a focused Diff pane.
	if doc.lens != nil {
		t.Fatalf("expected tabless doc.lens == nil, got %+v", doc.lens)
	}
	beforeUnrelated := kernel.requestCount()
	diff.after.view.GoToNavigation(addedPaneLine, symCol, false)
	h.settle()
	for _, chord := range []struct {
		name string
		key  gfx.Key
		ch   rune
		mod  gfx.Modifiers
	}{
		{"completion", gfx.KeySpace, 0, gfx.ModifierControl},
		{"codeActions", gfx.KeyEnter, 0, gfx.ModifierAlt},
	} {
		if err := h.driver.Key(chord.key, chord.mod); err != nil {
			t.Fatalf("%s key: %v", chord.name, err)
		}
		h.settle()
	}
	for _, actionID := range []string{shortcuts.Rename, shortcuts.SuperDeclaration, shortcuts.References, shortcuts.QuickDocumentation} {
		if idx := slices.IndexFunc(shortcuts.All(), func(a shortcuts.Action) bool { return a.ID == actionID }); idx >= 0 {
			for _, ch := range h.app.settings.Keymap.Effective(shortcuts.All()[idx]) {
				if ch.Char != 0 {
					_, _ = h.driver.ShortcutChord(ch.Modifiers, rune(ch.Char))
				} else if ch.Key != gfx.KeyUnknown {
					_ = h.driver.Key(ch.Key, ch.Modifiers)
				}
				h.settle()
			}
		}
	}
	if got := kernel.requestCount(); got != beforeUnrelated {
		t.Fatalf("unrelated shortcuts sent %d unexpected LSP requests from focused Diff pane", got-beforeUnrelated)
	}
	if h.app.semantics.completion.open || h.app.semantics.codeActions.open || h.app.semantics.hover.open {
		t.Fatalf("unexpected semantic popup opened from Diff pane: completion=%v codeActions=%v hover=%v",
			h.app.semantics.completion.open, h.app.semantics.codeActions.open, h.app.semantics.hover.open)
	}

	// 8. Multi-target definition popup supports keyboard navigation (Down/Up/Enter/Escape) and dismisses on scroll.
	h.app.triggerDiffSemanticNavigation(p, diff, diff.after, false, pluginSemanticDefinition, addedPaneLine, symCol, true)
	h.await("multi-target definition request", func() bool { return kernel.requestCount() > beforeUnrelated })
	h.settle()
	multiOp := fmt.Sprintf("diff-op-%d", kernel.requestCount())
	h.app.applyPluginSemanticEvent(server, core.BackendEvent{
		Type:        pluginSemanticCompleted,
		OperationID: multiOp,
		Method:      pluginMethodDefinition,
		Result:      locationsResult(t, locationAt(targetPath, 1, 4), locationAt(implPath, 1, 4)),
	})
	if !h.app.semantics.definition.open || len(h.app.semantics.definition.targets) != 2 {
		t.Fatalf("expected 2-target definition popup open, got %+v", h.app.semantics.definition)
	}
	if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if h.app.semantics.definition.selected != 1 {
		t.Fatalf("popup selected after Down = %d, want 1", h.app.semantics.definition.selected)
	}
	if err := h.driver.Key(gfx.KeyUp, 0); err != nil {
		t.Fatal(err)
	}
	if h.app.semantics.definition.selected != 0 {
		t.Fatalf("popup selected after Up = %d, want 0", h.app.semantics.definition.selected)
	}
	// Scroll dismisses the popup and clears any hovered link underline.
	if err := h.driver.KeyDown(modKey, ""); err != nil {
		t.Fatal(err)
	}
	_ = h.driver.Move(symPoint.X, symPoint.Y)
	_ = h.driver.KeyUp(modKey, "")
	diff.after.input.Scroll(gfx.ScrollEvent{DeltaY: -12})
	if h.app.semantics.definition.open {
		t.Fatal("scrolling Diff editor did not dismiss definition popup")
	}
	if h.app.linkHover.view != nil {
		t.Fatal("scrolling Diff editor did not clear hovered link underline")
	}

	// Open popup again and confirm Escape closes it.
	prevReqs := kernel.requestCount()
	h.app.triggerDiffSemanticNavigation(p, diff, diff.after, false, pluginSemanticDefinition, addedPaneLine, symCol, true)
	h.await("multi-target definition request before Escape", func() bool { return kernel.requestCount() > prevReqs })
	h.settle()
	h.app.applyPluginSemanticEvent(server, core.BackendEvent{
		Type:        pluginSemanticCompleted,
		OperationID: fmt.Sprintf("diff-op-%d", kernel.requestCount()),
		Method:      pluginMethodDefinition,
		Result:      locationsResult(t, locationAt(targetPath, 1, 4), locationAt(implPath, 1, 6)),
	})
	if !h.app.semantics.definition.open {
		t.Fatal("expected definition popup open before Escape")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if h.app.semantics.definition.open {
		t.Fatal("Escape did not dismiss definition popup from Diff editor")
	}

	// Open popup again and confirm second item with Down + Enter.
	prevReqs = kernel.requestCount()
	h.app.triggerDiffSemanticNavigation(p, diff, diff.after, false, pluginSemanticDefinition, addedPaneLine, symCol, true)
	h.await("multi-target definition request before Down+Enter", func() bool { return kernel.requestCount() > prevReqs })
	h.settle()
	h.app.applyPluginSemanticEvent(server, core.BackendEvent{
		Type:        pluginSemanticCompleted,
		OperationID: fmt.Sprintf("diff-op-%d", kernel.requestCount()),
		Method:      pluginMethodDefinition,
		Result:      locationsResult(t, locationAt(targetPath, 1, 4), locationAt(implPath, 1, 6)),
	})
	if !h.app.semantics.definition.open {
		t.Fatal("expected definition popup open before Down+Enter")
	}
	if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("Impl.java opened from multi-target Enter", func() bool {
		sel := p.selectedDocument(p.docs.group)
		return sel != nil && sel.path == implPath
	})

	// Return to Diff tab and verify closing it releases the lazily loaded tabless Main.java document.
	h.app.selectDiff(p, diff.id)
	h.redraw()
	h.settle()
	h.app.closeDiffTab(p, diff.id)
	h.settle()
	if p.docs.byPath(mainPath) != nil {
		t.Fatal("closing diff tab did not release idle lazy tabless document")
	}
}

func TestDiffTabStepFileReleasesTablessAndDeletedDisablesJump(t *testing.T) {
	dir := newTestRepository(t)
	mainLines := newGitJavaLongFile(45)
	mainLines[24] = "    TargetItem oldField = null;"
	mainPath := filepath.Join(dir, "Main.java")
	secondPath := filepath.Join(dir, "Second.java")
	deletedPath := filepath.Join(dir, "Deleted.java")
	for path, body := range map[string]string{
		mainPath:    strings.Join(mainLines, "\n") + "\n",
		secondPath:  "class Second {}\n",
		deletedPath: "class Deleted {}\n",
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "add", "Main.java", "Second.java", "Deleted.java")
	gitRun(t, dir, "commit", "-m", "three files")

	workMain := append([]string(nil), mainLines...)
	workMain[24] = "    TargetItem activeField = null;"
	if err := os.WriteFile(mainPath, []byte(strings.Join(workMain, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secondPath, []byte("class Second { int changed = 1; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(deletedPath); err != nil {
		t.Fatal(err)
	}

	kernel := &gitSemanticTestKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	service, err := pluginservice.Open(kernel, h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	p := h.openCommit(dir)

	tracker := pluginlsp.New(&closeRecordKernel{}, "fake")
	server := &pluginServer{
		session:    &pluginservice.LanguageSession{PluginID: "test", Session: pluginbackend.Session{ID: "fake"}, Documents: tracker},
		project:    p,
		cancel:     func() {},
		done:       make(chan struct{}),
		buildReady: true,
	}
	h.app.pluginServerMu.Lock()
	h.app.pluginServers = map[string]*pluginServer{"test": server}
	h.app.pluginServerLanguages = map[string]string{"java": "test"}
	h.app.pluginServerMu.Unlock()

	// 1. Deleted working-tree file disables Jump to Source and diff.jumpToSource command.
	delDiff := openDiffTab(t, h, p, "Deleted.java")
	if delDiff.canJumpToSource(p) {
		t.Fatal("deleted working-tree diff unexpectedly allowed canJumpToSource")
	}
	for _, cmd := range h.app.commands() {
		if cmd.id == "diff.jumpToSource" && cmd.runnable() {
			t.Fatal("diff.jumpToSource command unexpectedly enabled on deleted working-tree diff")
		}
	}
	h.app.closeDiffTab(p, delDiff.id)
	h.settle()

	// 2. Active working-tree diff exposes shortcut badge on diff.jumpToSource and releases lazy tabless doc on stepFile.
	diff := openDiffTab(t, h, p, "Main.java")
	wantShortcut := h.app.settings.Keymap.Label(h.app.text, shortcuts.OpenSelected)
	foundJumpCmd := false
	for _, cmd := range h.app.commands() {
		if cmd.id == "diff.jumpToSource" {
			foundJumpCmd = true
			if !cmd.runnable() || cmd.shortcut != wantShortcut {
				t.Fatalf("diff.jumpToSource cmd = %+v, want enabled with shortcut %q", cmd, wantShortcut)
			}
		}
	}
	if !foundJumpCmd {
		t.Fatal("diff.jumpToSource command missing from palette")
	}

	addedLine := findDiffPaneLine(t, diff.after, "activeField")
	diff.after.view.GoToNavigation(addedLine, strings.Index("    TargetItem activeField", "activeField")+1, false)
	h.settle()
	if !h.app.triggerDiffSemanticNavigation(p, diff, diff.after, false, pluginSemanticDefinition, addedLine, strings.Index("    TargetItem activeField", "activeField")+1, false) {
		t.Fatal("failed to trigger semantic navigation on Main.java diff")
	}
	h.await("lazy tabless doc loaded for Main.java", func() bool {
		d := p.docs.byPath(mainPath)
		return d != nil && d.tabless
	})

	// Step to next file and ensure Main.java's idle tabless doc is released.
	idx := diff.fileIndex()
	delta := 1
	if idx == len(diff.files)-1 {
		delta = -1
	}
	h.app.stepFile(p, diff, delta)
	h.await("stepFile loaded next file", func() bool { return !diff.loading && diff.change.Path != "Main.java" })
	if p.docs.byPath(mainPath) != nil {
		t.Fatal("stepFile did not release idle lazy tabless document for previous diff file")
	}
}

func TestDiffTabLoadDiffGrammarErrorLogsSafelyUnderRace(t *testing.T) {
	dir := newTestRepository(t)
	mainPath := filepath.Join(dir, "Main.java")
	if err := os.WriteFile(mainPath, []byte("class Main {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "Main.java")
	gitRun(t, dir, "commit", "-m", "initial")
	if err := os.WriteFile(mainPath, []byte("class Main { int x = 1; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	pluginsPath := filepath.Join(t.TempDir(), "plugins")
	kernel := &gitKernel{Client: core.NewClient()}
	h := newHarness(t, kernel)
	service, err := pluginservice.Open(kernel, h.store, pluginsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(pluginsPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pluginsPath, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service

	p := h.openCommit(dir)
	d := openDiffTab(t, h, p, "Main.java")
	h.app.performed("test.ui.action", surfaceButton)
	h.await("loadDiffGrammar completed after Installed error", func() bool {
		return d.languageID == "java" && !d.hasLangServer
	})
}

func TestDiffTabComparisonDeletedFileJumpToSource(t *testing.T) {
	dir := newTestRepository(t)
	keepPath := filepath.Join(dir, "Keep.java")
	delPath := filepath.Join(dir, "DeleteLocal.java")
	if err := os.WriteFile(keepPath, []byte("class Keep { int v = 1; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(delPath, []byte("class DeleteLocal {\n  int field = 1;\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "Keep.java", "DeleteLocal.java")
	gitRun(t, dir, "commit", "-m", "base commit")
	baseHash := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))

	gitRun(t, dir, "checkout", "-b", "topic")
	if err := os.WriteFile(keepPath, []byte("class Keep { int v = 2; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "rm", "DeleteLocal.java")
	gitRun(t, dir, "commit", "-am", "topic deletes DeleteLocal")
	gitRun(t, dir, "checkout", "main")

	// Modify Keep.java and delete DeleteLocal.java in the local working tree.
	if err := os.WriteFile(keepPath, []byte("class Keep { int v = 3; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(delPath); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openLog(t, dir)

	stepToFile := func(d *diffTab, targetPath string) {
		t.Helper()
		targetIdx := slices.IndexFunc(d.files, func(c core.GitChange) bool { return c.Path == targetPath })
		if targetIdx < 0 {
			t.Fatalf("%q missing from comparison files %+v", targetPath, d.files)
		}
		for d.change.Path != targetPath {
			cur := d.fileIndex()
			if cur < 0 {
				t.Fatalf("current file %q missing from %+v", d.change.Path, d.files)
			}
			delta := 1
			if targetIdx < cur {
				delta = -1
			}
			h.app.stepFile(p, d, delta)
		}
		h.await(targetPath+" comparison diff", func() bool { return !d.loading && d.file != nil })
	}

	// 1. Compare commit against local working tree (target == nil, t.commit != "").
	h.app.compareCommitWithLocal(p, dir, baseHash)
	h.await("commit vs worktree comparison", func() bool { return !p.log.comparing })
	h.settleChain()
	workDiff := comparisonTabAt(p, p.git.repositoryRoot(p.root), baseHash, "", p.diffs.list[0].change.Path)
	if workDiff == nil {
		t.Fatal("missing comparison diff tab against working tree")
	}
	stepToFile(workDiff, "DeleteLocal.java")
	h.app.setDiffMode(p, workDiff, true, false)
	h.redraw()
	h.settle()
	if !strings.Contains(workDiff.change.Status, "D") {
		t.Fatalf("worktree comparison DeleteLocal.java status = %q, want D", workDiff.change.Status)
	}
	if workDiff.canJumpToSource(p) {
		t.Fatal("deleted file in worktree comparison unexpectedly allowed canJumpToSource")
	}
	if workDiff.canJumpToSide(p, true) || workDiff.canJumpToSide(p, false) {
		t.Fatalf("deleted file in worktree comparison allowed canJumpToSide (before=%v, after=%v)",
			workDiff.canJumpToSide(p, true), workDiff.canJumpToSide(p, false))
	}
	if workDiff.canNavigateWorkingFile(p) {
		t.Fatal("deleted file in worktree comparison unexpectedly allowed canNavigateWorkingFile")
	}
	if hit, ok := h.findPageHit(h.shared("git.openFile")); !ok || !hit.Disabled {
		t.Fatalf("git.openFile button = (%+v, ok=%v), want disabled", hit, ok)
	}
	for _, cmd := range h.app.commands() {
		if cmd.id == "diff.jumpToSource" && cmd.runnable() {
			t.Fatal("diff.jumpToSource command unexpectedly enabled for deleted file in worktree comparison")
		}
	}
	for _, side := range []struct {
		name string
		ed   *diffEditor
	}{{"before", workDiff.before}, {"after", workDiff.after}} {
		if side.ed == nil {
			t.Fatalf("missing %s diff editor in split mode", side.name)
		}
		pt := center(h.hit(side.ed.hit))
		if err := h.driver.ClickButton(pt.X, pt.Y, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if hit := popupMenuItemHit(t, h, h.shared("git.jumpToSource")); !hit.Disabled {
			t.Fatalf("%s pane Jump to Source menu item unexpectedly enabled on deleted worktree comparison", side.name)
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	if err := h.driver.Key(gfx.KeyF4, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if p.docs.byPath(delPath) != nil {
		t.Fatal("F4 opened non-existent deleted file from worktree comparison")
	}

	// Modified file in the same worktree comparison allows Jump to Source (while keeping semantic navigation off).
	stepToFile(workDiff, "Keep.java")
	h.settle()
	if !workDiff.canJumpToSource(p) || !workDiff.canJumpToSide(p, true) || !workDiff.canJumpToSide(p, false) {
		t.Fatal("modified file in worktree comparison disallowed Jump to Source")
	}
	if workDiff.canNavigateWorkingFile(p) {
		t.Fatal("read-only worktree comparison unexpectedly allowed canNavigateWorkingFile")
	}
	if hit, ok := h.findPageHit(h.shared("git.openFile")); !ok || hit.Disabled {
		t.Fatalf("git.openFile button on modified file = (%+v, ok=%v), want enabled", hit, ok)
	}
	h.app.closeDiffTab(p, workDiff.id)
	h.settle()

	// 2. Compare reference against reference (main vs topic): deleted file aligns with Open File disabled, modified file allows Jump to Source.
	mainRef := core.GitReference{FullName: "refs/heads/main", ShortName: "main", Kind: "local", IsCurrent: true}
	topicRef := core.GitReference{FullName: "refs/heads/topic", ShortName: "topic", Kind: "local"}
	h.app.compareReferencesAt(p, p.logRepositoryRoot(), mainRef, &topicRef)
	h.await("ref vs ref comparison", func() bool { return !p.log.comparing })
	h.settleChain()
	refDiff := comparisonTab(p, "refs/heads/main", "refs/heads/topic", p.diffs.list[0].change.Path)
	if refDiff == nil {
		t.Fatal("missing ref vs ref comparison diff tab")
	}
	stepToFile(refDiff, "DeleteLocal.java")
	h.settle()
	if !strings.Contains(refDiff.change.Status, "D") {
		t.Fatalf("ref comparison DeleteLocal.java status = %q, want D", refDiff.change.Status)
	}
	if refDiff.canJumpToSource(p) || refDiff.canJumpToSide(p, true) || refDiff.canJumpToSide(p, false) {
		t.Fatal("deleted file in ref comparison unexpectedly allowed Jump to Source while git.openFile is disabled")
	}
	if hit, ok := h.findPageHit(h.shared("git.openFile")); !ok || !hit.Disabled {
		t.Fatalf("git.openFile button on ref comparison deleted file = (%+v, ok=%v), want disabled", hit, ok)
	}

	stepToFile(refDiff, "Keep.java")
	h.settle()
	if !refDiff.canJumpToSource(p) || !refDiff.canJumpToSide(p, true) || !refDiff.canJumpToSide(p, false) {
		t.Fatal("modified file in ref comparison disallowed Jump to Source")
	}
	if refDiff.canNavigateWorkingFile(p) {
		t.Fatal("ref comparison unexpectedly allowed canNavigateWorkingFile")
	}
}

func findDiffPaneLine(t *testing.T, e *diffEditor, substring string) int {
	t.Helper()
	for i, line := range strings.Split(e.view.TextSnapshot().String(), "\n") {
		if strings.Contains(line, substring) {
			return i
		}
	}
	t.Fatalf("diff pane does not contain %q", substring)
	return -1
}

func diffByteOffsetAtUTF16(t *testing.T, view *editorview.View, line, col int) int {
	t.Helper()
	lines := strings.Split(view.TextSnapshot().String(), "\n")
	if line < 0 || line >= len(lines) {
		t.Fatalf("line %d out of range [0, %d)", line, len(lines))
	}
	offset := 0
	for i := range line {
		offset += len(lines[i]) + 1
	}
	units := 0
	for byteInLine, r := range lines[line] {
		if units == col {
			return offset + byteInLine
		}
		if r > 0xffff {
			units += 2
		} else {
			units++
		}
	}
	if units == col {
		return offset + len(lines[line])
	}
	t.Fatalf("UTF-16 column %d out of range on line %d (%q)", col, line, lines[line])
	return -1
}

func waitDiffGrammarGate(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
		t.Fatalf("timed out waiting for %s", what)
	}
}

func pumpDiffFrame(t *testing.T, h *harness) {
	t.Helper()
	h.app.invalidator.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatalf("Pump: %v", err)
	}
}

func TestDiffTabAsyncGrammarPreservesEditorStateAndJumpToSource(t *testing.T) {
	t.Run("unified commit diff keeps caret selection direction focus scroll and F4 target", func(t *testing.T) {
		dir := newTestRepository(t)
		lines := newGitJavaLongFile(60)
		lines[6] = "return commitLineSeven; // " + strings.Repeat("wideToken ", 20)
		mainPath := filepath.Join(dir, "Main.java")
		if err := os.WriteFile(mainPath, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "Main.java")
		gitRun(t, dir, "commit", "-m", "commit line 7")
		commitHash := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))

		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		started := make(chan struct{}, 1)
		release := make(chan struct{})
		var releaseOnce, gateOnce sync.Once
		unlock := func() { releaseOnce.Do(func() { close(release) }) }
		defer unlock()
		h.app.diffGrammarResolver = func(ctx context.Context, registry *syntax.Registry, path string) (string, *syntax.Syntax, bool) {
			if path == "Main.java" {
				blocked := false
				gateOnce.Do(func() { blocked = true })
				if blocked {
					select {
					case started <- struct{}{}:
					default:
					}
					select {
					case <-release:
					case <-ctx.Done():
						return "", nil, false
					}
				}
			}
			return h.app.resolvePathLanguage(ctx, registry, path)
		}

		h.open(dir)
		p := h.app.project
		cd := h.app.openCommitDiff(p, dir, commitHash, core.GitCommitFile{Path: "Main.java", Status: "A"})
		if cd == nil {
			t.Fatal("openCommitDiff returned nil")
		}
		h.await("commit diff loaded", func() bool { return !cd.loading && cd.after != nil })
		waitDiffGrammarGate(t, started, "Main.java grammar lookup started")
		pumpDiffFrame(t, h)

		if cd.grammar != nil || cd.after.grammar != nil {
			t.Fatalf("expected nil grammar before release, got tab=%v editor=%v", cd.grammar, cd.after.grammar)
		}
		origAfter, origAfterView := cd.after, cd.after.view

		h.sendClick(center(h.hit(cd.after.hit)))
		if got := h.driver.Snapshot().Focused; got != cd.after.hit || !cd.after.focused || cd.lastFocused != cd.after {
			t.Fatalf("after focus mismatch: focused=%v hit=%v after.focused=%v lastFocused=%p after=%p",
				got, cd.after.hit, cd.after.focused, cd.lastFocused, cd.after)
		}

		// Backward selection: anchor > active, caret at (6, 5).
		anchor := diffByteOffsetAtUTF16(t, cd.after.view, 6, 17)
		active := diffByteOffsetAtUTF16(t, cd.after.view, 6, 5)
		if !cd.after.view.SetSelection(anchor, active) {
			t.Fatal("SetSelection failed")
		}
		pumpDiffFrame(t, h)
		cd.after.view.SetScrollOffset(48, 24)
		pumpDiffFrame(t, h)
		wantX, wantY := cd.after.view.ScrollOffset()
		if wantX <= 0 || wantY <= 0 {
			t.Fatalf("expected non-zero scroll offsets before grammar arrives, got (%v, %v)", wantX, wantY)
		}
		if gotLine, gotCol := cd.after.view.CaretUTF16(); gotLine != 6 || gotCol != 5 {
			t.Fatalf("caret before grammar = (%d, %d), want (6, 5)", gotLine, gotCol)
		}

		unlock()
		h.await("java diff grammar loaded", func() bool {
			return cd.grammar != nil && cd.grammar.Language().ID == "java"
		})
		h.awaitKeywordHighlight(cd.after.view, 6)
		pumpDiffFrame(t, h)

		if cd.after != origAfter || cd.after.view != origAfterView {
			t.Fatalf("diff editor replaced on async grammar: got (%p, %p), want (%p, %p)",
				cd.after, cd.after.view, origAfter, origAfterView)
		}
		if cd.after.grammar != cd.grammar {
			t.Fatalf("after.grammar = %v, want %v", cd.after.grammar, cd.grammar)
		}
		if gotAnchor, gotActive := cd.after.view.SelectionOffsets(); gotAnchor != anchor || gotActive != active {
			t.Fatalf("selection = (%d, %d), want (%d, %d) (backward)", gotAnchor, gotActive, anchor, active)
		}
		if gotLine, gotCol := cd.after.view.CaretUTF16(); gotLine != 6 || gotCol != 5 {
			t.Fatalf("caret after grammar = (%d, %d), want (6, 5)", gotLine, gotCol)
		}
		if got := h.driver.Snapshot().Focused; got != origAfter.hit || !cd.after.focused || cd.lastFocused != origAfter {
			t.Fatalf("focus lost after grammar: focused=%v hit=%v after.focused=%v lastFocused=%p orig=%p",
				got, origAfter.hit, cd.after.focused, cd.lastFocused, origAfter)
		}
		if gotX, gotY := cd.after.view.ScrollOffset(); gotX != wantX || gotY != wantY {
			t.Fatalf("scroll after grammar = (%v, %v), want (%v, %v)", gotX, gotY, wantX, wantY)
		}

		if err := h.driver.Key(gfx.KeyF4, 0); err != nil {
			t.Fatalf("F4 key: %v", err)
		}
		h.settleChain()
		h.await("Main.java opened from commit diff", func() bool {
			doc := p.selectedDocument(p.docs.group)
			return doc != nil && doc.path == mainPath
		})
		if gotLine, gotCol := p.selectedDocument(p.docs.group).view.CaretUTF16(); gotLine != 6 || gotCol != 5 {
			t.Fatalf("commit diff F4 landed at (%d, %d), want (6, 5)", gotLine, gotCol)
		}
	})

	t.Run("split diff keeps both sides state deleted line F4 mapping and focus", func(t *testing.T) {
		dir := newTestRepository(t)
		base := newGitJavaLongFile(60)
		base[24] = "return originalValue; // " + strings.Repeat("old ", 20)
		mainPath := filepath.Join(dir, "Main.java")
		if err := os.WriteFile(mainPath, []byte(strings.Join(base, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "Main.java")
		gitRun(t, dir, "commit", "-m", "initial")

		work := append([]string(nil), base...)
		work[24] = "return updatedValue; // " + strings.Repeat("new ", 20)
		if err := os.WriteFile(mainPath, []byte(strings.Join(work, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		started := make(chan struct{}, 1)
		release := make(chan struct{})
		var releaseOnce, gateOnce sync.Once
		unlock := func() { releaseOnce.Do(func() { close(release) }) }
		defer unlock()
		h.app.diffGrammarResolver = func(ctx context.Context, registry *syntax.Registry, path string) (string, *syntax.Syntax, bool) {
			if path == "Main.java" {
				blocked := false
				gateOnce.Do(func() { blocked = true })
				if blocked {
					select {
					case started <- struct{}{}:
					default:
					}
					select {
					case <-release:
					case <-ctx.Done():
						return "", nil, false
					}
				}
			}
			return h.app.resolvePathLanguage(ctx, registry, path)
		}

		p := h.openCommit(dir)
		p.diffs.split = true
		p.diffs.whole = true
		d := h.app.openDiff(p, changeOf(t, p, "Main.java"), surfaceButton)
		if d == nil {
			t.Fatal("no Diff tab opened for Main.java")
		}
		h.await("split diff loaded", func() bool { return !d.loading && d.before != nil && d.after != nil })
		waitDiffGrammarGate(t, started, "Main.java grammar lookup started")
		pumpDiffFrame(t, h)

		origBefore, origBeforeView := d.before, d.before.view
		origAfter, origAfterView := d.after, d.after.view
		removedPaneLine := findDiffPaneLine(t, d.before, "originalValue")
		addedPaneLine := findDiffPaneLine(t, d.after, "updatedValue")

		h.sendClick(center(h.hit(d.before.hit)))
		if got := h.driver.Snapshot().Focused; got != d.before.hit || !d.before.focused || d.lastFocused != d.before {
			t.Fatalf("before focus mismatch: focused=%v hit=%v before.focused=%v lastFocused=%p before=%p",
				got, d.before.hit, d.before.focused, d.lastFocused, d.before)
		}

		// Backward selection on before side, forward selection on after side.
		bAnchor := diffByteOffsetAtUTF16(t, d.before.view, removedPaneLine, 16)
		bActive := diffByteOffsetAtUTF16(t, d.before.view, removedPaneLine, 6)
		if !d.before.view.SetSelection(bAnchor, bActive) {
			t.Fatal("before SetSelection failed")
		}
		aAnchor := diffByteOffsetAtUTF16(t, d.after.view, addedPaneLine, 2)
		aActive := diffByteOffsetAtUTF16(t, d.after.view, addedPaneLine, 12)
		if !d.after.view.SetSelection(aAnchor, aActive) {
			t.Fatal("after SetSelection failed")
		}
		pumpDiffFrame(t, h)
		d.before.view.SetScrollOffset(36, 200)
		pumpDiffFrame(t, h)
		pumpDiffFrame(t, h)
		wantBX, wantBY := d.before.view.ScrollOffset()
		wantAX, wantAY := d.after.view.ScrollOffset()
		if wantBY <= 0 || wantAY <= 0 {
			t.Fatalf("expected non-zero vertical scroll offsets, got before=(%v,%v) after=(%v,%v)", wantBX, wantBY, wantAX, wantAY)
		}

		unlock()
		h.await("java split diff grammar loaded", func() bool {
			return d.grammar != nil && d.grammar.Language().ID == "java"
		})
		h.awaitKeywordHighlight(d.before.view, removedPaneLine)
		h.awaitKeywordHighlight(d.after.view, addedPaneLine)
		pumpDiffFrame(t, h)

		if d.before != origBefore || d.before.view != origBeforeView {
			t.Fatalf("before editor replaced: got (%p, %p), want (%p, %p)", d.before, d.before.view, origBefore, origBeforeView)
		}
		if d.after != origAfter || d.after.view != origAfterView {
			t.Fatalf("after editor replaced: got (%p, %p), want (%p, %p)", d.after, d.after.view, origAfter, origAfterView)
		}
		if d.before.grammar != d.grammar || d.after.grammar != d.grammar {
			t.Fatalf("side grammars mismatch: before=%v after=%v tab=%v", d.before.grammar, d.after.grammar, d.grammar)
		}
		if gotA, gotB := d.before.view.SelectionOffsets(); gotA != bAnchor || gotB != bActive {
			t.Fatalf("before selection = (%d, %d), want (%d, %d) (backward)", gotA, gotB, bAnchor, bActive)
		}
		if gotA, gotB := d.after.view.SelectionOffsets(); gotA != aAnchor || gotB != aActive {
			t.Fatalf("after selection = (%d, %d), want (%d, %d) (forward)", gotA, gotB, aAnchor, aActive)
		}
		if gotBX, gotBY := d.before.view.ScrollOffset(); gotBX != wantBX || gotBY != wantBY {
			t.Fatalf("before scroll = (%v, %v), want (%v, %v)", gotBX, gotBY, wantBX, wantBY)
		}
		if gotAX, gotAY := d.after.view.ScrollOffset(); gotAX != wantAX || gotAY != wantAY {
			t.Fatalf("after scroll = (%v, %v), want (%v, %v)", gotAX, gotAY, wantAX, wantAY)
		}
		if got := h.driver.Snapshot().Focused; got != origBefore.hit || !d.before.focused || d.lastFocused != origBefore {
			t.Fatalf("before focus lost: focused=%v hit=%v before.focused=%v lastFocused=%p orig=%p",
				got, origBefore.hit, d.before.focused, d.lastFocused, origBefore)
		}

		// F4 from removed line on before side maps to replacement line 24 column 0.
		if err := h.driver.Key(gfx.KeyF4, 0); err != nil {
			t.Fatalf("F4 key: %v", err)
		}
		h.settleChain()
		h.await("Main.java opened from split diff", func() bool {
			doc := p.selectedDocument(p.docs.group)
			return doc != nil && doc.path == mainPath
		})
		if gotLine, gotCol := p.selectedDocument(p.docs.group).view.CaretUTF16(); gotLine != 24 || gotCol != 0 {
			t.Fatalf("split diff F4 from removed line landed at (%d, %d), want (24, 0)", gotLine, gotCol)
		}
	})

	t.Run("editable working copy keeps document syntax on right side while updating left side", func(t *testing.T) {
		dir := newTestRepository(t)
		base := newGitJavaLongFile(40)
		base[10] = "return beforeEdit;"
		mainPath := filepath.Join(dir, "Main.java")
		if err := os.WriteFile(mainPath, []byte(strings.Join(base, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "Main.java")
		gitRun(t, dir, "commit", "-m", "initial")

		work := append([]string(nil), base...)
		work[10] = "return afterEdit;"
		if err := os.WriteFile(mainPath, []byte(strings.Join(work, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		p := h.openCommit(dir)
		h.app.openFile(p, mainPath)
		h.settle()
		doc := p.docs.byPath(mainPath)
		if doc == nil || doc.grammar == nil || doc.grammar.Language().ID != "java" {
			t.Fatalf("expected open java document, got %+v", doc)
		}
		javaGrammar := doc.grammar

		started := make(chan struct{}, 1)
		release := make(chan struct{})
		var releaseOnce, gateOnce sync.Once
		unlock := func() { releaseOnce.Do(func() { close(release) }) }
		defer unlock()
		h.app.diffGrammarResolver = func(ctx context.Context, registry *syntax.Registry, path string) (string, *syntax.Syntax, bool) {
			if path == "Main.java" {
				blocked := false
				gateOnce.Do(func() { blocked = true })
				if blocked {
					select {
					case started <- struct{}{}:
					default:
					}
					select {
					case <-release:
					case <-ctx.Done():
						return "", nil, false
					}
				}
				return "toml", registry.Syntax("toml"), true
			}
			return h.app.resolvePathLanguage(ctx, registry, path)
		}

		p.diffs.split = true
		p.diffs.whole = true
		p.diffs.ignoreSpace = true
		d := h.app.openDiff(p, changeOf(t, p, "Main.java"), surfaceButton)
		if d == nil {
			t.Fatal("no Diff tab opened for Main.java")
		}
		h.await("editable split diff loaded", func() bool { return !d.loading && d.before != nil && d.after != nil })
		waitDiffGrammarGate(t, started, "Main.java grammar lookup started")
		pumpDiffFrame(t, h)

		if d.after.view.ReadOnly() {
			t.Fatal("expected editable working copy on right side")
		}
		if d.after.grammar != javaGrammar || d.before.grammar != nil {
			t.Fatalf("initial grammars: before=%v after=%v, want nil and java", d.before.grammar, d.after.grammar)
		}
		origBefore, origBeforeView := d.before, d.before.view
		origAfter, origAfterView := d.after, d.after.view

		h.sendClick(center(h.hit(d.after.hit)))
		aAnchor := diffByteOffsetAtUTF16(t, d.after.view, 10, 12)
		aActive := diffByteOffsetAtUTF16(t, d.after.view, 10, 4)
		if !d.after.view.SetSelection(aAnchor, aActive) {
			t.Fatal("after SetSelection failed")
		}
		bAnchor := diffByteOffsetAtUTF16(t, d.before.view, 10, 2)
		bActive := diffByteOffsetAtUTF16(t, d.before.view, 10, 8)
		if !d.before.view.SetSelection(bAnchor, bActive) {
			t.Fatal("before SetSelection failed")
		}
		pumpDiffFrame(t, h)
		d.after.view.SetScrollOffset(0, 96)
		pumpDiffFrame(t, h)
		pumpDiffFrame(t, h)
		wantAX, wantAY := d.after.view.ScrollOffset()
		wantBX, wantBY := d.before.view.ScrollOffset()

		unlock()
		h.await("toml diff grammar delivered", func() bool {
			return d.grammar != nil && d.grammar.Language().ID == "toml"
		})
		pumpDiffFrame(t, h)

		if d.before != origBefore || d.before.view != origBeforeView {
			t.Fatalf("before editor replaced: got (%p, %p), want (%p, %p)", d.before, d.before.view, origBefore, origBeforeView)
		}
		if d.after != origAfter || d.after.view != origAfterView {
			t.Fatalf("after editor replaced: got (%p, %p), want (%p, %p)", d.after, d.after.view, origAfter, origAfterView)
		}
		if d.before.grammar != d.grammar || d.before.grammar.Language().ID != "toml" {
			t.Fatalf("before.grammar = %v, want toml", d.before.grammar)
		}
		if d.after.grammar != javaGrammar || d.after.view.ReadOnly() {
			t.Fatalf("after working copy grammar/readonly changed: grammar=%v readOnly=%v", d.after.grammar, d.after.view.ReadOnly())
		}
		if gotA, gotB := d.before.view.SelectionOffsets(); gotA != bAnchor || gotB != bActive {
			t.Fatalf("before selection = (%d, %d), want (%d, %d)", gotA, gotB, bAnchor, bActive)
		}
		if gotA, gotB := d.after.view.SelectionOffsets(); gotA != aAnchor || gotB != aActive {
			t.Fatalf("after selection = (%d, %d), want (%d, %d)", gotA, gotB, aAnchor, aActive)
		}
		if gotBX, gotBY := d.before.view.ScrollOffset(); gotBX != wantBX || gotBY != wantBY {
			t.Fatalf("before scroll = (%v, %v), want (%v, %v)", gotBX, gotBY, wantBX, wantBY)
		}
		if gotAX, gotAY := d.after.view.ScrollOffset(); gotAX != wantAX || gotAY != wantAY {
			t.Fatalf("after scroll = (%v, %v), want (%v, %v)", gotAX, gotAY, wantAX, wantAY)
		}
		if got := h.driver.Snapshot().Focused; got != origAfter.hit || !d.after.focused || d.lastFocused != origAfter {
			t.Fatalf("after focus lost: focused=%v hit=%v after.focused=%v", got, origAfter.hit, d.after.focused)
		}

		// Edits on the reused right side still mirror into the backing document.
		if !d.after.view.ApplyEdit(editorview.Edit{StartLine: 0, EndLine: 0, Text: "// mirrored\n"}, true) {
			t.Fatal("ApplyEdit on right side failed")
		}
		if text, _ := doc.view.Text(); !strings.HasPrefix(string(text), "// mirrored\n") {
			t.Fatalf("document did not receive mirrored edit: %q", text[:min(len(text), 30)])
		}

		// Mapping Main.java to yaml updates both reused sides in place (toml/java -> yaml).
		h.app.diffGrammarResolver = nil
		h.app.setGlobalFileTypeMappings([]core.FileTypeMapping{{Pattern: "Main.java", LanguageID: "yaml"}})
		h.app.refreshOpenDocumentLanguages(p)
		h.settle()
		if d.before != origBefore || d.after != origAfter {
			t.Fatal("refreshOpenDocumentLanguages replaced diff editors instead of updating syntax in place")
		}
		if d.before.grammar == nil || d.before.grammar.Language().ID != "yaml" || d.after.grammar == nil || d.after.grammar.Language().ID != "yaml" {
			t.Fatalf("expected yaml grammar after mapping refresh, got before=%v after=%v", d.before.grammar, d.after.grammar)
		}
		if doc.grammar == nil || doc.grammar.Language().ID != "yaml" {
			t.Fatalf("expected doc.grammar yaml after mapping refresh, got %v", doc.grammar)
		}

		// Resolving to a nil grammar clears syntax in place on the non-document side without replacing the view.
		h.app.diffGrammarResolver = func(context.Context, *syntax.Registry, string) (string, *syntax.Syntax, bool) {
			return "plaintext", nil, true
		}
		d.grammarPath = ""
		h.app.loadDiffGrammar(p, d)
		h.settle()
		if d.before != origBefore || d.before.view != origBeforeView {
			t.Fatal("nil grammar update replaced before editor")
		}
		if d.before.grammar != nil {
			t.Fatalf("expected before.grammar nil after nil grammar update, got %v", d.before.grammar)
		}
		if d.after.grammar == nil || d.after.grammar.Language().ID != "yaml" {
			t.Fatalf("expected after working copy to retain yaml doc grammar, got %v", d.after.grammar)
		}
	})

	t.Run("stale grammar callback ignored after file switch and tab close", func(t *testing.T) {
		dir := newTestRepository(t)
		firstPath := filepath.Join(dir, "First.java")
		secondPath := filepath.Join(dir, "Second.go")
		if err := os.WriteFile(firstPath, []byte("public class First {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(secondPath, []byte("package main\nfunc main() {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "First.java", "Second.go")
		gitRun(t, dir, "commit", "-m", "two files")
		if err := os.WriteFile(firstPath, []byte("public class First { int x = 1; }\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(secondPath, []byte("package main\nfunc main() { _ = 1 }\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		started1 := make(chan struct{}, 1)
		release1 := make(chan struct{})
		var release1Once, gate1Once sync.Once
		unlock1 := func() { release1Once.Do(func() { close(release1) }) }
		defer unlock1()

		started2 := make(chan struct{}, 1)
		release2 := make(chan struct{})
		var release2Once, gate2Once sync.Once
		unlock2 := func() { release2Once.Do(func() { close(release2) }) }
		defer unlock2()

		var useSecondGate sync.Mutex
		secondGateActive := false
		h.app.diffGrammarResolver = func(ctx context.Context, registry *syntax.Registry, path string) (string, *syntax.Syntax, bool) {
			if path == "First.java" {
				useSecondGate.Lock()
				second := secondGateActive
				useSecondGate.Unlock()
				if !second {
					blocked := false
					gate1Once.Do(func() { blocked = true })
					if blocked {
						select {
						case started1 <- struct{}{}:
						default:
						}
						select {
						case <-release1:
						case <-ctx.Done():
							return "", nil, false
						}
					}
				} else {
					blocked := false
					gate2Once.Do(func() { blocked = true })
					if blocked {
						select {
						case started2 <- struct{}{}:
						default:
						}
						select {
						case <-release2:
						case <-ctx.Done():
							return "", nil, false
						}
					}
				}
			}
			return h.app.resolvePathLanguage(ctx, registry, path)
		}

		p := h.openCommit(dir)
		d := h.app.openDiff(p, changeOf(t, p, "First.java"), surfaceButton)
		if d == nil {
			t.Fatal("no Diff tab opened for First.java")
		}
		h.await("First.java diff loaded", func() bool { return !d.loading && d.after != nil })
		waitDiffGrammarGate(t, started1, "First.java grammar lookup started")

		delta := 1
		if d.fileIndex() == len(d.files)-1 {
			delta = -1
		}
		h.app.stepFile(p, d, delta)
		h.await("switched to Second.go with go grammar", func() bool {
			return d.change.Path == "Second.go" && !d.loading && d.after != nil && d.grammar != nil && d.grammar.Language().ID == "go"
		})
		h.awaitKeywordHighlight(d.after.view, 0)
		secondAfter := d.after
		secondGrammar := d.grammar

		unlock1()
		h.settle()
		if d.change.Path != "Second.go" || d.languageID != "go" || d.grammar != secondGrammar || d.after != secondAfter || d.after.grammar != secondGrammar {
			t.Fatalf("stale First.java callback corrupted Second.go tab: path=%q lang=%q grammar=%v after=%p wantAfter=%p afterGrammar=%v",
				d.change.Path, d.languageID, d.grammar, d.after, secondAfter, d.after.grammar)
		}

		// Tab close while grammar lookup is in flight drops callback safely.
		useSecondGate.Lock()
		secondGateActive = true
		useSecondGate.Unlock()
		d2 := h.app.openDiff(p, changeOf(t, p, "First.java"), surfaceButton)
		if d2 == nil {
			t.Fatal("no second Diff tab opened for First.java")
		}
		h.await("d2 loaded", func() bool { return !d2.loading && d2.after != nil })
		waitDiffGrammarGate(t, started2, "d2 First.java grammar lookup started")
		h.app.closeDiffTab(p, d2.id)
		unlock2()
		h.settle()
		if p.diffs.find(d2.id) != nil || d2.before != nil || d2.after != nil || d2.grammar != nil {
			t.Fatalf("closed tab mutated by stale callback: found=%v before=%p after=%p grammar=%v",
				p.diffs.find(d2.id), d2.before, d2.after, d2.grammar)
		}
	})
}

func TestDiffTabStepFileClearsLinkHover(t *testing.T) {
	dir := newTestRepository(t)
	firstPath := filepath.Join(dir, "First.java")
	secondPath := filepath.Join(dir, "Second.go")
	if err := os.WriteFile(firstPath, []byte("public class First {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secondPath, []byte("package main\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "First.java", "Second.go")
	gitRun(t, dir, "commit", "-m", "two files")
	if err := os.WriteFile(firstPath, []byte("public class First { int x = 1; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secondPath, []byte("package main\nfunc main() { _ = 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	p.diffs.split = true
	d := h.app.openDiff(p, changeOf(t, p, "First.java"), surfaceButton)
	if d == nil {
		t.Fatal("no Diff tab opened for First.java")
	}
	h.await("First.java split diff loaded", func() bool { return !d.loading && d.before != nil && d.after != nil })

	// Hover on the before side, then step to Second.go.
	h.app.linkHover.view = d.before.view
	delta := 1
	if d.fileIndex() == len(d.files)-1 {
		delta = -1
	}
	h.app.stepFile(p, d, delta)
	if h.app.linkHover.view != nil {
		t.Fatalf("stepFile kept linkHover.view pointing at closed before editor: %p", h.app.linkHover.view)
	}
	h.await("Second.go split diff loaded", func() bool {
		return d.change.Path == "Second.go" && !d.loading && d.before != nil && d.after != nil
	})

	// Hover on the after side, then step back to First.java.
	h.app.linkHover.view = d.after.view
	h.app.stepFile(p, d, -delta)
	if h.app.linkHover.view != nil {
		t.Fatalf("stepFile kept linkHover.view pointing at closed after editor: %p", h.app.linkHover.view)
	}
	h.await("First.java reloaded", func() bool {
		return d.change.Path == "First.java" && !d.loading && d.after != nil
	})
}

func TestDiffTabSamePathGrammarRefreshKeepsCurrentGrammar(t *testing.T) {
	dir := newTestRepository(t)
	lines := newGitJavaLongFile(20)
	mainPath := filepath.Join(dir, "Main.java")
	if err := os.WriteFile(mainPath, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "Main.java")
	gitRun(t, dir, "commit", "-m", "initial")
	lines[5] = "return changedValue;"
	if err := os.WriteFile(mainPath, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	p.diffs.split = true
	d := h.app.openDiff(p, changeOf(t, p, "Main.java"), surfaceButton)
	if d == nil {
		t.Fatal("no Diff tab opened for Main.java")
	}
	h.await("initial java diff grammar loaded", func() bool {
		return !d.loading && d.before != nil && d.after != nil && d.grammar != nil && d.grammar.Language().ID == "java"
	})
	origBefore, origAfter := d.before, d.after
	javaGrammar := d.grammar

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce, gateOnce sync.Once
	unlock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unlock()
	h.app.diffGrammarResolver = func(ctx context.Context, registry *syntax.Registry, path string) (string, *syntax.Syntax, bool) {
		if path == "Main.java" {
			blocked := false
			gateOnce.Do(func() { blocked = true })
			if blocked {
				select {
				case started <- struct{}{}:
				default:
				}
				select {
				case <-release:
				case <-ctx.Done():
					return "", nil, false
				}
			}
			return "yaml", registry.Syntax("yaml"), true
		}
		return h.app.resolvePathLanguage(ctx, registry, path)
	}

	h.app.refreshOpenDocumentLanguages(p)
	waitDiffGrammarGate(t, started, "same-path refresh grammar lookup started")

	if d.grammar != javaGrammar {
		t.Fatalf("refreshOpenDocumentLanguages cleared tab grammar before lookup completed: got %v, want java", d.grammar)
	}
	h.app.presentDiff(d)
	if d.before.grammar != javaGrammar || d.after.grammar != javaGrammar {
		t.Fatalf("presentDiff during in-flight refresh flashed unhighlighted grammar: before=%v after=%v, want java",
			d.before.grammar, d.after.grammar)
	}

	unlock()
	h.await("yaml diff grammar delivered", func() bool {
		return d.grammar != nil && d.grammar.Language().ID == "yaml"
	})
	if d.before != origBefore || d.after != origAfter {
		t.Fatal("same-path grammar refresh replaced diff editors")
	}
	if d.before.grammar == nil || d.before.grammar.Language().ID != "yaml" ||
		d.after.grammar == nil || d.after.grammar.Language().ID != "yaml" {
		t.Fatalf("side grammars after refresh = (before=%v, after=%v), want yaml", d.before.grammar, d.after.grammar)
	}
}

func TestDiffTabReusedEditorUpdatesSideLabel(t *testing.T) {
	dir := newTestRepository(t)
	lines := newGitJavaLongFile(12)
	mainPath := filepath.Join(dir, "Main.java")
	if err := os.WriteFile(mainPath, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "Main.java")
	gitRun(t, dir, "commit", "-m", "initial")
	lines[3] = "return updatedValue;"
	if err := os.WriteFile(mainPath, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	p.diffs.split = true
	d := h.app.openDiff(p, changeOf(t, p, "Main.java"), surfaceButton)
	if d == nil {
		t.Fatal("no Diff tab opened for Main.java")
	}
	h.await("initial split diff loaded", func() bool {
		return !d.loading && d.plan != nil && d.before != nil && d.after != nil
	})
	pumpDiffFrame(t, h)

	hitLabel := func(id gfx.ID) string {
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.ID == id {
				return hit.Label
			}
		}
		return ""
	}
	origBefore := d.before
	wantHead := h.shared("native.head") + " Main.java"
	wantIndex := h.shared("git.diff.indexVersion") + " Main.java"
	if d.before.label != wantHead || hitLabel(d.before.hit) != wantHead {
		t.Fatalf("initial before label = (%q, hit=%q), want %q", d.before.label, hitLabel(d.before.hit), wantHead)
	}

	// Ignoring whitespace drops the block plan, so the left label changes from HEAD to Index.
	h.app.setDiffWhitespace(p, d, true)
	h.await("whitespace-ignored diff reloaded", func() bool {
		return !d.loading && d.plan == nil && d.file != nil
	})
	pumpDiffFrame(t, h)
	if d.before != origBefore {
		t.Fatal("setDiffWhitespace replaced before editor instead of reusing it")
	}
	if d.before.label != wantIndex || hitLabel(d.before.hit) != wantIndex {
		t.Fatalf("whitespace-ignored before label = (%q, hit=%q), want %q", d.before.label, hitLabel(d.before.hit), wantIndex)
	}

	// Restoring whitespace mode brings the block plan and HEAD label back.
	h.app.setDiffWhitespace(p, d, false)
	h.await("whitespace-sensitive diff reloaded", func() bool {
		return !d.loading && d.plan != nil && d.file != nil
	})
	pumpDiffFrame(t, h)
	if d.before != origBefore {
		t.Fatal("restoring whitespace mode replaced before editor instead of reusing it")
	}
	if d.before.label != wantHead || hitLabel(d.before.hit) != wantHead {
		t.Fatalf("restored before label = (%q, hit=%q), want %q", d.before.label, hitLabel(d.before.hit), wantHead)
	}
}

type gitBuiltinNavigationKernel struct {
	*gitKernel
	mu    sync.Mutex
	calls int
}

func (k *gitBuiltinNavigationKernel) BuiltinNavigation(ctx context.Context, request core.LspBuiltinNavigationRequest) ([]core.PluginSemanticLocation, error) {
	k.mu.Lock()
	k.calls++
	k.mu.Unlock()
	return k.gitKernel.BuiltinNavigation(ctx, request)
}

func (k *gitBuiltinNavigationKernel) callCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.calls
}

func TestDiffTabBuiltinDefinitionFallbackWithoutPlugins(t *testing.T) {
	dir := newTestRepository(t)
	mainPath := filepath.Join(dir, "Main.swift")
	if err := os.WriteFile(mainPath, []byte("let rocketFuel = 1\nlet oldValue = 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "Main.swift")
	gitRun(t, dir, "commit", "-m", "initial swift file")
	if err := os.WriteFile(mainPath, []byte("let rocketFuel = 1\nlet next = rocketFuel\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	kernel := &gitBuiltinNavigationKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	if h.app.plugins != nil {
		t.Fatal("expected harness without plugin service")
	}
	p := h.openCommit(dir)
	diff := openDiffTab(t, h, p, "Main.swift")
	h.await("diff loaded", func() bool { return !diff.loading && diff.after != nil })

	addedPaneLine := findDiffPaneLine(t, diff.after, "next = rocketFuel")
	symCol := strings.Index("let next = rocketFuel", "rocketFuel") + 2
	diff.after.view.GoToNavigation(addedPaneLine, symCol, false)
	h.settle()

	if h.app.triggerDiffSemanticNavigation(p, diff, diff.after, false, pluginSemanticImplementation, addedPaneLine, symCol, true) {
		t.Fatal("implementation navigation accepted without plugins")
	}
	if p.docs.byPath(mainPath) != nil {
		t.Fatal("implementation navigation opened tabless document without plugins")
	}

	if !h.app.triggerDiffSemanticNavigation(p, diff, diff.after, false, pluginSemanticDefinition, addedPaneLine, symCol, true) {
		t.Fatal("definition navigation rejected without plugins")
	}
	h.await("built-in definition jumped from diff tab", func() bool {
		sel := p.selectedDocument(p.docs.group)
		if sel == nil || sel.path != mainPath {
			return false
		}
		line, col := sel.view.CaretUTF16()
		return line == 0 && col == 4
	})
	if got := kernel.callCount(); got != 1 {
		t.Fatalf("BuiltinNavigation calls = %d, want 1", got)
	}
}
