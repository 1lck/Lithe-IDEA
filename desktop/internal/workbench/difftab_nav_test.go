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

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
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
