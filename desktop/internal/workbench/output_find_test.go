package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui/textview"
)

func TestOutputFindMapMatchesAndOverlaySpans(t *testing.T) {
	snap := outputFindSnapshot{
		start:    10,
		revision: 3,
		lines: []string{
			"[INFO] io.quarkus.resteasy:resteasy-jackson",
			"中文 resteasy line",
			"next line",
		},
	}
	joined, starts := joinOutputSnapshot(snap)
	// Match 0 & 1 on line 10, Match 2 spans newline from line 11 ("line") into line 12 ("next").
	first1 := strings.Index(snap.lines[0], "resteasy")
	first2 := strings.LastIndex(snap.lines[0], "resteasy")
	multiStart := starts[1] + strings.Index(snap.lines[1], "line")
	multiEnd := starts[2] + len("next")
	ranges := []core.EditorByteRange{
		{Start: starts[0] + first1, End: starts[0] + first1 + len("resteasy")},
		{Start: starts[0] + first2, End: starts[0] + first2 + len("resteasy")},
		{Start: multiStart, End: multiEnd},
	}
	if string(joined[ranges[2].Start:ranges[2].End]) != "line\nnext" {
		t.Fatalf("unexpected multiline slice %q", string(joined[ranges[2].Start:ranges[2].End]))
	}

	matches, byLine := mapOutputFindMatches(snap, starts, ranges)
	if len(matches) != 3 {
		t.Fatalf("matches len = %d, want 3", len(matches))
	}
	if matches[0] != (outputFindMatch{line: 10, from: first1, to: first1 + len("resteasy")}) {
		t.Fatalf("match[0] = %+v", matches[0])
	}
	if matches[2] != (outputFindMatch{line: 11, from: strings.Index(snap.lines[1], "line"), to: len(snap.lines[1])}) {
		t.Fatalf("match[2] = %+v", matches[2])
	}
	if len(byLine[10]) != 2 || len(byLine[11]) != 1 || len(byLine[12]) != 1 {
		t.Fatalf("unexpected byLine distribution: %+v", byLine)
	}
	if byLine[12][0] != (outputFindLineRange{from: 0, to: len("next"), matchIndex: 2}) {
		t.Fatalf("line 12 segment = %+v", byLine[12][0])
	}

	defaultColor := gfx.RGB24(0xDFE1E5)
	linkColor := gfx.RGB24(0x548AF7)
	matchBg := gfx.RGB24(0x2E436E)
	currentBg := gfx.RGB24(0xE0A33B)

	// Plain line overlay: creates one span per hit, using currentBg for currentMatch.
	plain := overlayOutputFindSpans(len(snap.lines[0]), nil, defaultColor, byLine[10], 1, matchBg, currentBg, nil)
	if len(plain) != 2 || plain[0].Background != matchBg || plain[1].Background != currentBg || plain[0].Color != defaultColor {
		t.Fatalf("plain overlay = %+v", plain)
	}

	// Styled line with an ANSI color span and a link span overlapping the first match.
	base := []textview.Span{
		{From: 1, To: 5, Color: gfx.RGB24(0x70AEFF), Bold: true},
		{From: first1 - 3, To: first1 + len("resteasy"), Color: linkColor, Link: true},
	}
	styled := overlayOutputFindSpans(len(snap.lines[0]), base, defaultColor, byLine[10], 0, matchBg, currentBg, nil)
	var sawLinkHighlight, sawSecondHit bool
	for _, s := range styled {
		if s.From == first1 && s.To == first1+len("resteasy") {
			if !s.Link || s.Color != linkColor || s.Background != currentBg {
				t.Fatalf("link+hit span lost attributes: %+v", s)
			}
			sawLinkHighlight = true
		}
		if s.From == first2 && s.To == first2+len("resteasy") && s.Background == matchBg && s.Color == defaultColor {
			sawSecondHit = true
		}
	}
	if !sawLinkHighlight || !sawSecondHit {
		t.Fatalf("styled overlay missing expected segments: %+v", styled)
	}
}

func showRunConsoleWithFile(t *testing.T, logText, fileText string) (*harness, *project, *runEntry, *document) {
	t.Helper()
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	root := t.TempDir()
	path := filepath.Join(root, "App.java")
	if err := os.WriteFile(path, []byte(fileText), 0600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, path)
	h.settleChain()
	doc := p.docs.byPath(path)
	if doc == nil {
		t.Fatal("document did not open")
	}
	run := &runEntry{id: "run-1", label: "Maven", output: newOutputBuffer(runOutputMaxLines, runOutputBytes)}
	run.find.debounce = -1
	h.app.post(func(a *App) {
		chunk, err := newOutputDecoder(a.kernel, a.outputEncodingPolicy()).decode(logText)
		if err != nil {
			t.Fatal(err)
		}
		run.output.apply(chunk)
		p.build.runs = append(p.build.runs, run)
		p.build.view = run.id
		if !a.chrome.isOpen(catalogIndex[itemRun]) {
			a.reduceChrome(core.SetChromeOpen(itemRun, true))
		}
		a.invalidator.Invalidate()
	})
	h.settleChain()
	return h, p, run, doc
}

func TestRunConsoleFindRoutesPrimaryFByFocusedRegion(t *testing.T) {
	logText := "[INFO] +- io.quarkus:resteasy-jackson:3.40.1\n" +
		"[INFO] +- io.quarkus.resteasy:resteasy-client:3.40.1\n"
	h, p, run, doc := showRunConsoleWithFile(t, logText, "class App {\n  String resteasy = \"demo\";\n}\n")
	doc.find.debounce = -1

	// Drag-select a token in the Run console log area, then press Primary+F.
	tokenStart := strings.Index(logText, "resteasy")
	from := consolePoint(t, run, 0, tokenStart)
	to := consolePoint(t, run, 0, tokenStart+len("resteasy"))
	h.drag(from, to)
	h.settleChain()
	if got := run.console.Text(); got != "resteasy" {
		t.Fatalf("console selection = %q, want %q", got, "resteasy")
	}

	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
		t.Fatalf("Primary+F in log area: handled=%v, err=%v", handled, err)
	}
	h.settleChain()
	h.await("run find matches", func() bool { return !run.find.pending && len(run.find.matches) == 3 })

	if !run.find.open {
		t.Fatal("Primary+F in log area did not open Run console find bar")
	}
	if doc.find.open {
		t.Fatal("Primary+F in log area wrongly opened editor find bar")
	}
	if got := run.find.query.Text(); got != "resteasy" {
		t.Fatalf("prefilled query = %q, want %q", got, "resteasy")
	}
	if got := h.focusedName(); got != h.shared("desktop.runFind.field") {
		t.Fatalf("focused control = %q, want %q", got, h.shared("desktop.runFind.field"))
	}

	// Pressing Primary+F again while focused inside the Run find bar keeps it in Run find.
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
		t.Fatalf("second Primary+F in Run find bar: handled=%v, err=%v", handled, err)
	}
	h.settleChain()
	if doc.find.open || h.focusedName() != h.shared("desktop.runFind.field") {
		t.Fatalf("second Primary+F escaped Run find bar: docOpen=%v focused=%q", doc.find.open, h.focusedName())
	}

	// Pressing Primary+Shift+F inside the Run console still opens Find in Files.
	if handled, err := h.driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'f'); err != nil || !handled {
		t.Fatalf("Primary+Shift+F in Run console: handled=%v, err=%v", handled, err)
	}
	h.settleChain()
	if !h.app.chrome.isOpen(catalogIndex[itemFind]) {
		t.Fatal("Primary+Shift+F did not open Find in Files")
	}

	// Refocus the Run find field, then press Escape: closes the bar and restores focus to the log area.
	h.click(center(h.hitLabeled(h.shared("desktop.runFind.field"))))
	h.settleChain()
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if run.find.open {
		t.Fatal("Escape did not close Run console find bar")
	}
	if got := h.driver.Snapshot().Focused; got != run.find.returnFocus || got.IsZero() {
		t.Fatalf("focus after closing Run find = %v, want log view %v", got, run.find.returnFocus)
	}

	// Clicking the editor and pressing Primary+F opens the editor find bar, not Run find.
	h.click(center(h.hit(doc.hit)))
	h.settleChain()
	if _, err := h.driver.ShortcutChord(keymap.Primary, 'f'); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if !doc.find.open || run.find.open {
		t.Fatalf("Primary+F in editor: docOpen=%v runOpen=%v", doc.find.open, run.find.open)
	}
	_ = p
}

func TestRunConsoleFindStepsAndRevealsOffscreenMatches(t *testing.T) {
	var text strings.Builder
	for i := range 200 {
		if i == 2 || i == 150 || i == 195 {
			text.WriteString("line " + strconv.Itoa(i) + " NEEDLE match\n")
		} else {
			text.WriteString("line " + strconv.Itoa(i) + " ordinary output\n")
		}
	}
	h, run := showRunConsole(t, text.String())
	run.find.debounce = -1

	// Click into the log view (currently scrolled to bottom) and press Primary+F.
	h.click(consolePoint(t, run, 195, 2))
	h.settleChain()
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if err := h.driver.Type("needle"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("case-insensitive needle matches", func() bool { return !run.find.pending && len(run.find.matches) == 3 })
	h.settleChain()

	// Initial query jumps to match 0 (line 2, which was off-screen at the top).
	if run.find.current != 0 || !h.shows("line 2 NEEDLE match") {
		t.Fatalf("initial match=%d, line 2 visible=%v", run.find.current, h.shows("line 2 NEEDLE match"))
	}

	// Enter advances to match 1 (line 150) and reveals it.
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if run.find.current != 1 || !h.shows("line 150 NEEDLE match") {
		t.Fatalf("after Enter match=%d, line 150 visible=%v", run.find.current, h.shows("line 150 NEEDLE match"))
	}

	// Next button advances to match 2 (line 195); Next again wraps to 0 (line 2).
	h.clickNamed(h.shared("desktop.editorFind.next"))
	h.settleChain()
	if run.find.current != 2 || !h.shows("line 195 NEEDLE match") {
		t.Fatalf("after Next match=%d, line 195 visible=%v", run.find.current, h.shows("line 195 NEEDLE match"))
	}
	h.clickNamed(h.shared("desktop.editorFind.next"))
	h.settleChain()
	if run.find.current != 0 || !h.shows("line 2 NEEDLE match") {
		t.Fatalf("after wrap Next match=%d, line 2 visible=%v", run.find.current, h.shows("line 2 NEEDLE match"))
	}

	// Shift+Enter in the query field steps backward to match 2.
	h.click(center(h.hitLabeled(h.shared("desktop.runFind.field"))))
	h.settleChain()
	if err := h.driver.Key(gfx.KeyEnter, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if run.find.current != 2 {
		t.Fatalf("after Shift+Enter match=%d, want 2", run.find.current)
	}

	// Toggle Match Case inside the options popover: lowercase "needle" has 0 matches.
	h.clickNamed(h.shared("native.searchOptions"))
	h.settleChain()
	h.click(center(h.popupHit(h.shared("desktop.editorFind.case"))))
	h.settleChain()
	h.await("case-sensitive zero matches", func() bool { return !run.find.pending && run.find.matchCase && len(run.find.matches) == 0 })

	// Toggle Regex and enter invalid pattern "[": shows invalidPattern error without crashing.
	h.click(center(h.popupHit(h.shared("desktop.editorFind.regex"))))
	h.settleChain()
	h.click(center(h.hitLabeled(h.shared("desktop.runFind.field"))))
	h.settleChain()
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("["); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("invalid regex error", func() bool { return !run.find.pending && run.find.failure == "invalid_pattern" })
	if !h.shows(h.shared("desktop.editorFind.invalidPattern")) {
		t.Fatal("invalid regex error message not shown in Run find bar")
	}

	// Pressing Escape on a non-textfield find bar control (Next/Previous/Close/Options) closes the bar.
	h.click(center(h.hitLabeled(h.shared("desktop.editorFind.close"))))
	h.settleChain()
	if run.find.open {
		t.Fatal("Close button did not close Run find bar")
	}
}

func TestRunConsoleFindStreamingAndClear(t *testing.T) {
	h, run := showRunConsole(t, "alpha one\nalpha two\n")
	run.find.debounce = -1
	h.app.openOutputFind(&run.find, &run.console, gfx.ID{}, surfaceButton)
	run.find.query.SetText("alpha")
	h.settleChain()
	h.await("initial two matches", func() bool { return !run.find.pending && len(run.find.matches) == 2 })

	// Step to second match so anchor is on line 1.
	h.app.stepOutputFind(&run.find, &run.console, 1)
	if run.find.current != 1 {
		t.Fatalf("current = %d, want 1", run.find.current)
	}

	// Append streaming output containing another match: total becomes 3, anchor stays at match 1.
	h.app.post(func(a *App) {
		chunk, err := newOutputDecoder(a.kernel, a.outputEncodingPolicy()).decode("other line\nalpha three\n")
		if err != nil {
			t.Fatal(err)
		}
		run.output.apply(chunk)
	})
	h.settleChain()
	h.await("streaming update", func() bool { return !run.find.pending && len(run.find.matches) == 3 })
	if run.find.current != 1 {
		t.Fatalf("streaming append shifted current match to %d, want 1", run.find.current)
	}

	// Clear drops output and resets matches while keeping the find bar open and closable.
	h.clickNamed(i18n.Shared(h.app.language(), "git.console.clear"))
	h.settleChain()
	if len(run.find.matches) != 0 || !run.find.open {
		t.Fatalf("after clear matches=%d open=%v, want 0 and true", len(run.find.matches), run.find.open)
	}
	if !h.shows("0/0") {
		t.Fatal("0/0 count not shown after clearing output")
	}
}

func TestRunConsoleFindToolbarButtonAndContextMenu(t *testing.T) {
	h, run := showRunConsole(t, "first line\nsecond line\n")
	checkConsoleFindControls(t, h, &run.console, run.output.start, &run.find)
}

func TestWorkflowOutputConsoleFindToolbarButtonAndContextMenu(t *testing.T) {
	h, output := showWorkflowOutputConsole(t)
	checkConsoleFindControls(t, h, &output.view, output.buffer.start, &output.find)
}

func checkConsoleFindControls(t *testing.T, h *harness, view *textview.View, first int, find *outputFind) {
	t.Helper()
	find.debounce = -1
	line, ok := view.RowRect(first)
	if !ok {
		t.Fatal("first line is not on screen")
	}
	h.click(center(line))
	consoleFocus := h.driver.Snapshot().Focused

	// Open and close via the right-side console toolbar Find toggle.
	h.clickNamed(h.shared("desktop.editorFind.find"))
	h.settleChain()
	if !find.open || h.focusedName() != h.shared("desktop.runFind.field") {
		t.Fatalf("toolbar Find: open=%v, focused=%q, want the query field", find.open, h.focusedName())
	}
	h.clickNamed(h.shared("desktop.editorFind.find"))
	h.settleChain()
	if find.open {
		t.Fatal("toolbar Find toggle did not close console find bar")
	}

	// A secondary click from the toolbar should restore the console, not
	// the toolbar button or the temporary menu item, when Find closes.
	line, ok = view.RowRect(first)
	if !ok {
		t.Fatal("first line disappeared after toggling Find")
	}
	h.rightClickAt(line)
	h.click(center(h.popupHit(h.shared("desktop.editorFind.find"))))
	h.settleChain()
	if !find.open || h.focusedName() != h.shared("desktop.runFind.field") {
		t.Fatalf("context menu Find: open=%v, focused=%q, want the query field", find.open, h.focusedName())
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if got := h.driver.Snapshot().Focused; find.open || got.IsZero() || got != consoleFocus {
		t.Fatalf("Escape after context menu Find: open=%v, focus=%v, want console %v", find.open, got, consoleFocus)
	}
}

func showWorkflowOutputConsole(t *testing.T) (*harness, *pluginOutput) {
	t.Helper()
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	root := t.TempDir()
	h.open(root)
	p := h.app.project
	w := pluginWorkbench{app: h.app}
	for _, update := range []pluginservice.OutputUpdate{
		{ID: "out", Name: "Results", Action: "create"},
		{ID: "out", Action: "append", Lines: []string{"build started", "error: missing token", "done"}, MaxLines: 4000, MaxBytes: 512 * 1024},
		{ID: "out", Action: "show"},
	} {
		if err := callOnWindowErr(h, "output", func(ctx context.Context) error { return w.UpdateOutput(ctx, root, update) }); err != nil {
			t.Fatal(err)
		}
	}
	h.settleChain()
	return h, p.workflow.outputs[0]
}

func TestWorkflowOutputConsoleFindWithPrimaryF(t *testing.T) {
	h, output := showWorkflowOutputConsole(t)
	output.find.debounce = -1

	pt, ok := output.view.PointOf(textview.Point{Line: output.buffer.start + 1, Byte: 0})
	if !ok {
		t.Fatal("plugin output line 1 is not on screen")
	}
	h.click(pt)
	h.settleChain()
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
		t.Fatalf("Primary+F in plugin output console: handled=%v, err=%v", handled, err)
	}
	h.settleChain()
	if err := h.driver.Type("error"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("plugin output find match", func() bool { return !output.find.pending && len(output.find.matches) == 1 })
	if !output.find.open || !h.shows("1/1") {
		t.Fatalf("plugin output find open=%v shows1/1=%v", output.find.open, h.shows("1/1"))
	}
}

func TestDebugConsoleFindClosesOnEscapeWhileRunShowsOutput(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)

	// Keep Run docked alongside Debug and actively showing workflow output so
	// closeOutputFindOnEscape must fall through instead of returning early on Run.
	h.moveChromeTo(itemRun, zoneBottomRight)
	w := pluginWorkbench{app: h.app}
	for _, update := range []pluginservice.OutputUpdate{
		{ID: "out", Name: "Results", Action: "create"},
		{ID: "out", Action: "append", Lines: []string{"workflow output"}, MaxLines: 4000, MaxBytes: 512 * 1024},
		{ID: "out", Action: "show"},
	} {
		if err := callOnWindowErr(h, "output", func(ctx context.Context) error { return w.UpdateOutput(ctx, p.root, update) }); err != nil {
			t.Fatal(err)
		}
	}
	h.settleChain()
	if !h.app.chrome.isOpen(catalogIndex[itemRun]) || !p.runShowsOutput() {
		t.Fatalf("expected Run open and showing workflow output, runOpen=%v runShowsOutput=%v",
			h.app.chrome.isOpen(catalogIndex[itemRun]), p.runShowsOutput())
	}

	p.debug.section = debugSectionConsole
	h.app.deliverDebugProcessOutput(p, p.debug.activeSession(), buildprocess.Stdout, "alpha first\nalpha second\n")
	awaitStateWithin(t, h, 10*time.Second, "debug console output", func() bool {
		return strings.Contains(debugConsoleText(p), "alpha second")
	})
	h.settleChain()

	c := p.debug.console
	if c == nil {
		t.Fatal("expected active debug console")
	}
	c.find.debounce = -1

	line, ok := c.view.RowRect(c.output.start)
	if !ok {
		t.Fatal("debug console line 0 is not on screen")
	}
	h.click(center(line))
	h.settleChain()
	consoleFocus := h.driver.Snapshot().Focused
	if consoleFocus.IsZero() {
		t.Fatal("expected clicking debug console line to focus console view")
	}

	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
		t.Fatalf("Primary+F in debug console: handled=%v, err=%v", handled, err)
	}
	h.settleChain()
	if !c.find.open || h.focusedName() != h.shared("desktop.runFind.field") {
		t.Fatalf("debug console find open=%v focused=%q, want query field", c.find.open, h.focusedName())
	}
	if err := h.driver.Type("alpha"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("debug console find matches", func() bool { return !c.find.pending && len(c.find.matches) == 2 })

	// 1. Escape on a non-textfield find bar control closes Debug Console find and restores focus.
	for i := 0; i < 6 && !slices.Contains(c.find.controls, h.driver.Snapshot().Focused); i++ {
		if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
	}
	if !slices.Contains(c.find.controls, h.driver.Snapshot().Focused) {
		t.Fatalf("expected Tab to focus a non-textfield debug find control, focused=%v controls=%v",
			h.driver.Snapshot().Focused, c.find.controls)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if c.find.open {
		t.Fatal("pressing Escape on non-textfield control did not close Debug Console find bar")
	}
	if got := h.driver.Snapshot().Focused; got.IsZero() || got != consoleFocus {
		t.Fatalf("focus after closing Debug Console find = %v, want %v", got, consoleFocus)
	}

	// 2. Escape on the empty-selection console view while find bar is open also closes it.
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
		t.Fatalf("reopen Primary+F in debug console: handled=%v, err=%v", handled, err)
	}
	h.settleChain()
	line, ok = c.view.RowRect(c.output.start)
	if !ok {
		t.Fatal("debug console line 0 missing after reopen")
	}
	h.click(center(line))
	h.settleChain()
	if c.view.Has() {
		t.Fatal("expected empty selection in debug console before pressing Escape")
	}
	if got := h.driver.Snapshot().Focused; got != c.find.returnFocus {
		t.Fatalf("focused=%v, want returnFocus=%v", got, c.find.returnFocus)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if c.find.open {
		t.Fatal("pressing Escape on empty-selection Debug Console view did not close find bar")
	}

	// 3. When text is selected in the console view while find is open, first Escape clears the
	// selection without closing find, and second Escape closes the find bar.
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
		t.Fatalf("reopen Primary+F before selection check: handled=%v, err=%v", handled, err)
	}
	h.settleChain()
	from, ok := c.view.PointOf(textview.Point{Line: c.output.start, Byte: 0})
	if !ok {
		t.Fatal("debug console line 0 point unavailable")
	}
	to, ok := c.view.PointOf(textview.Point{Line: c.output.start, Byte: len("alpha")})
	if !ok {
		t.Fatal("debug console line 0 end point unavailable")
	}
	h.drag(from, to)
	h.settleChain()
	if !c.view.Has() || h.driver.Snapshot().Focused != c.find.returnFocus {
		t.Fatalf("expected console selection and focus on returnFocus, has=%v focused=%v want=%v",
			c.view.Has(), h.driver.Snapshot().Focused, c.find.returnFocus)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if c.view.Has() || !c.find.open {
		t.Fatalf("first Escape with selection: has=%v open=%v, want false and true", c.view.Has(), c.find.open)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if c.find.open {
		t.Fatal("second Escape on empty-selection Debug Console view did not close find bar")
	}
}
